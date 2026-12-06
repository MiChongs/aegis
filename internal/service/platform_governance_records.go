package service

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	notificationdomain "aegis/internal/domain/notification"
	platformdomain "aegis/internal/domain/platform"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"
	"go.uber.org/zap"
)

// ── 违规记分 ──

// Credit 应用的信用分摘要。
func (s *PlatformGovernanceService) Credit(ctx context.Context, appID int64) (platformdomain.Credit, error) {
	strikes, _, err := s.pg.ListGovernanceStrikes(ctx, platformdomain.StrikeQuery{AppID: appID, Active: true, Page: 1, Limit: 500}, nil)
	if err != nil {
		return platformdomain.Credit{}, err
	}
	return platformdomain.ComputeCredit(strikes, s.Policy().Strike.Thresholds, timeutil.NowUTC()), nil
}

// CreateStrike 手动记分。
func (s *PlatformGovernanceService) CreateStrike(ctx context.Context, appID int64, input platformdomain.StrikeInput, actor platformdomain.Actor) (*platformdomain.Strike, error) {
	policy := s.Policy().Strike
	if input.Points <= 0 || input.Points > 100 {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "记分只能在 1 到 100 之间")
	}
	category := strings.TrimSpace(input.Category)
	if category == "" {
		category = platformdomain.CategoryOther
	}
	severity := strings.TrimSpace(input.Severity)
	if severity == "" {
		severity = platformdomain.SeverityMedium
	}
	if !platformdomain.ValidCategory(category) || !platformdomain.ValidSeverity(severity) {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "违规类别或严重度无效")
	}
	reason := strings.TrimSpace(input.Reason)
	if length := utf8.RuneCountInString(reason); length < 4 || length > 1000 {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "记分理由需要 4 到 1000 个字")
	}
	days := input.ValidityDays
	if days <= 0 {
		days = policy.ValidityDays
	}
	if days > 3650 {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "记分有效期不能超过 10 年")
	}
	if _, _, ok, err := s.pg.GetAppIdentity(ctx, appID); err != nil {
		return nil, err
	} else if !ok {
		return nil, apperrors.New(errCodeGovAppNotFound, http.StatusNotFound, "应用不存在")
	}
	if input.CaseID != nil && *input.CaseID > 0 {
		c, err := s.pg.GetGovernanceCase(ctx, *input.CaseID)
		if err != nil {
			return nil, err
		}
		if c == nil || c.AppID != appID {
			return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "所选案件不属于该应用")
		}
	} else {
		input.CaseID = nil
	}
	saved, err := s.pg.CreateGovernanceStrike(ctx, platformdomain.Strike{
		AppID: appID, CaseID: input.CaseID, Points: input.Points, Category: category, Severity: severity, Reason: reason,
		ExpiresAt:        timeutil.NowUTC().Add(time.Duration(days) * 24 * time.Hour),
		CreatedByAdminID: govAdminID(actor.AdminID), CreatedByName: actor.AdminName,
	})
	if err != nil {
		return nil, err
	}
	s.notifyApp(ctx, appID, saved.AppKey, appNotice{
		title:   fmt.Sprintf("应用「%s」被记违规分 %d 分", saved.AppName, saved.Points),
		content: fmt.Sprintf("%s\n%s 到期。", reason, saved.ExpiresAt.In(timeutil.DefaultLocation()).Format("2006-01-02")),
		level:   notificationdomain.AdminLevelWarning, dedupe: fmt.Sprintf("governance:strike:%d", saved.ID),
	})
	return saved, nil
}

// RevokeStrike 撤销记分（理由必填，留在记录上）。
func (s *PlatformGovernanceService) RevokeStrike(ctx context.Context, strikeID int64, reason string, actor platformdomain.Actor, scope []int64) (*platformdomain.Strike, error) {
	current, err := s.pg.GetGovernanceStrike(ctx, strikeID)
	if err != nil {
		return nil, err
	}
	if current == nil || !governanceAppInScope(scope, current.AppID) {
		return nil, apperrors.New(errCodeGovRecordNotFound, http.StatusNotFound, "记分不存在")
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) < 4 {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "撤销理由不能少于 4 个字")
	}
	saved, err := s.pg.RevokeGovernanceStrike(ctx, strikeID, reason, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusConflict, "这条记分已撤销")
	}
	s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
		title: fmt.Sprintf("应用「%s」的 %d 分违规记分已撤销", saved.AppName, saved.Points), content: reason,
		level: notificationdomain.AdminLevelSuccess, dedupe: fmt.Sprintf("governance:strike:revoke:%d", saved.ID),
	})
	return saved, nil
}

// ListStrikes 记分分页。
func (s *PlatformGovernanceService) ListStrikes(ctx context.Context, query platformdomain.StrikeQuery, scope []int64) (*platformdomain.StrikeListResult, error) {
	query.Page, query.Limit = normalizePaging(query.Page, query.Limit, 20, 100)
	items, total, err := s.pg.ListGovernanceStrikes(ctx, query, scope)
	if err != nil {
		return nil, err
	}
	return &platformdomain.StrikeListResult{Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: calcPages(total, query.Limit)}, nil
}

// ── 计划治理 ──

// CreateSchedule 预约治理动作。用执行时刻的视角做一次预检（权限、理由、限制项、期限），
// 不合法的计划不让它进库等到点再失败。
func (s *PlatformGovernanceService) CreateSchedule(ctx context.Context, appID int64, input platformdomain.ScheduleInput, actor platformdomain.Actor) (*platformdomain.Schedule, error) {
	now := timeutil.NowUTC()
	executeAt := input.ExecuteAt.UTC()
	if !executeAt.After(now.Add(time.Minute)) {
		return nil, apperrors.New(errCodeGovScheduleInvalid, http.StatusBadRequest, "执行时间必须晚于当前时间至少 1 分钟")
	}
	if executeAt.After(now.Add(platformdomain.ScheduleMaxAhead)) {
		return nil, apperrors.New(errCodeGovScheduleInvalid, http.StatusBadRequest, "最多预约一年以内的治理")
	}
	action := strings.TrimSpace(strings.ToLower(input.Action.Action))
	switch action {
	case platformdomain.ActionRestrict, platformdomain.ActionFreeze, platformdomain.ActionSuspend,
		platformdomain.ActionBan, platformdomain.ActionArchive, platformdomain.ActionRestore:
	default:
		return nil, apperrors.New(errCodeGovScheduleInvalid, http.StatusBadRequest, "计划治理只支持限制、冻结、停运、封禁、归档与解除")
	}
	input.Action.Action = action
	input.Action.RecordAs = ""
	if input.Action.EndAt != nil {
		return nil, apperrors.New(errCodeGovScheduleInvalid, http.StatusBadRequest, "计划治理的期限请用时长表示，从执行时刻起算")
	}
	current, err := s.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	// 以「执行时刻、从正常状态出发」预检；到点时若状态已变，Apply 会再判一次
	probe := platformdomain.Governance{AppID: appID, State: platformdomain.StateActive, AppealStatus: platformdomain.AppealStatusNone}
	if action == platformdomain.ActionRestore {
		probe = *current
	}
	if _, err := planGovernanceAction(probe, action, input.Action, actor, executeAt); err != nil {
		return nil, err
	}
	if input.Action.CaseID != nil && *input.Action.CaseID > 0 {
		c, err := s.pg.GetGovernanceCase(ctx, *input.Action.CaseID)
		if err != nil {
			return nil, err
		}
		if c == nil || c.AppID != appID {
			return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "所选案件不属于该应用")
		}
	} else {
		input.Action.CaseID = nil
	}
	saved, err := s.pg.CreateGovernanceSchedule(ctx, platformdomain.Schedule{
		AppID: appID, CaseID: input.Action.CaseID, Input: input.Action, ExecuteAt: executeAt,
		ActorCanDanger: actor.CanDanger, CreatedByAdminID: govAdminID(actor.AdminID), CreatedByName: actor.AdminName,
	})
	if err != nil {
		return nil, err
	}
	if input.Action.NotifyAdmins {
		target := governanceStateName(platformdomain.ActionTargetState(action))
		s.notifyApp(ctx, appID, current.AppKey, appNotice{
			title: fmt.Sprintf("应用「%s」将于 %s 被平台%s", current.AppName,
				executeAt.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04"), target),
			content: strings.TrimSpace(input.Action.Reason), level: notificationdomain.AdminLevelWarning,
			dedupe: fmt.Sprintf("governance:schedule:%d", saved.ID),
		})
	}
	return saved, nil
}

// CancelSchedule 取消待执行的计划。
func (s *PlatformGovernanceService) CancelSchedule(ctx context.Context, scheduleID int64, reason string, actor platformdomain.Actor, scope []int64) (*platformdomain.Schedule, error) {
	current, err := s.pg.GetGovernanceSchedule(ctx, scheduleID)
	if err != nil {
		return nil, err
	}
	if current == nil || !governanceAppInScope(scope, current.AppID) {
		return nil, apperrors.New(errCodeGovRecordNotFound, http.StatusNotFound, "计划不存在")
	}
	saved, err := s.pg.CancelGovernanceSchedule(ctx, scheduleID, reason, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovScheduleState, http.StatusConflict, "只有待执行的计划能取消")
	}
	if current.CaseID != nil {
		_ = s.pg.AddGovernanceCaseEvent(ctx, platformdomain.CaseEvent{
			CaseID: *current.CaseID, AppID: current.AppID, Kind: platformdomain.CaseEventSchedule,
			ActorAdminID: govAdminID(actor.AdminID), ActorName: actor.AdminName, Content: "取消计划治理 " + strings.TrimSpace(reason),
			Data: map[string]any{"scheduleId": scheduleID, "status": platformdomain.ScheduleStatusCancelled},
		})
	}
	if current.Input.NotifyAdmins {
		s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
			title:   fmt.Sprintf("平台已取消对应用「%s」的计划治理", saved.AppName),
			content: "原定于 " + saved.ExecuteAt.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04") + " 执行的治理不再执行。",
			level:   notificationdomain.AdminLevelInfo, dedupe: fmt.Sprintf("governance:schedule:cancel:%d", saved.ID),
		})
	}
	return saved, nil
}

// ListSchedules 计划分页。
func (s *PlatformGovernanceService) ListSchedules(ctx context.Context, query platformdomain.ScheduleQuery, scope []int64) (*platformdomain.ScheduleListResult, error) {
	query.Page, query.Limit = normalizePaging(query.Page, query.Limit, 20, 100)
	items, total, err := s.pg.ListGovernanceSchedules(ctx, query, scope)
	if err != nil {
		return nil, err
	}
	return &platformdomain.ScheduleListResult{Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: calcPages(total, query.Limit)}, nil
}

// RunDueSchedules 执行到点的计划。
func (s *PlatformGovernanceService) RunDueSchedules(ctx context.Context) (int, error) {
	done, err := s.pg.ProcessDueGovernanceSchedules(ctx, 50, func(item platformdomain.Schedule) pgrepo.ScheduleOutcome {
		actorID := int64(0)
		if item.CreatedByAdminID != nil {
			actorID = *item.CreatedByAdminID
		}
		name := strings.TrimSpace(item.CreatedByName)
		if name == "" {
			name = "系统"
		}
		_, record, err := s.Apply(ctx, item.AppID, item.Input, platformdomain.Actor{
			AdminID: actorID, AdminName: name + "（计划治理）", CanDanger: item.ActorCanDanger,
		})
		if err != nil {
			s.log.Warn("计划治理执行失败", zap.Int64("scheduleId", item.ID), zap.Error(err))
			return pgrepo.ScheduleOutcome{Error: governanceErrorMessage(err)}
		}
		return pgrepo.ScheduleOutcome{ActionID: &record.ID}
	})
	if err != nil {
		return 0, err
	}
	for _, item := range done {
		if item.Status != platformdomain.ScheduleStatusFailed {
			continue
		}
		var recipients []int64
		if item.CreatedByAdminID != nil {
			recipients = []int64{*item.CreatedByAdminID}
		}
		s.notifyPlatform(ctx, recipients, fmt.Sprintf("应用「%s」的计划治理执行失败", item.AppName), item.Error,
			notificationdomain.AdminLevelWarning, "/platform/apps/"+item.AppKey, fmt.Sprintf("governance:schedule:failed:%d", item.ID))
	}
	return len(done), nil
}

// ── 关注档案 ──

// GetProfile 读取应用的平台侧档案。
func (s *PlatformGovernanceService) GetProfile(ctx context.Context, appID int64) (*platformdomain.Profile, error) {
	return s.pg.GetGovernanceProfile(ctx, appID)
}

// UpdateProfile 修改关注、标签与内部备注。
func (s *PlatformGovernanceService) UpdateProfile(ctx context.Context, appID int64, input platformdomain.ProfileInput, actor platformdomain.Actor) (*platformdomain.Profile, error) {
	if _, _, ok, err := s.pg.GetAppIdentity(ctx, appID); err != nil {
		return nil, err
	} else if !ok {
		return nil, apperrors.New(errCodeGovAppNotFound, http.StatusNotFound, "应用不存在")
	}
	tags, err := normalizeGovernanceTags(input.Tags)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(input.WatchReason) > 500 || utf8.RuneCountInString(input.Note) > 10000 {
		return nil, apperrors.New(errCodeGovProfileInvalid, http.StatusBadRequest, "关注理由或备注过长")
	}
	return s.pg.UpsertGovernanceProfile(ctx, platformdomain.Profile{
		AppID: appID, Watched: input.Watched, WatchReason: input.WatchReason, Tags: tags, Note: input.Note,
	}, actor.AdminID, actor.AdminName)
}

// ListTags 全部标签。
func (s *PlatformGovernanceService) ListTags(ctx context.Context, scope []int64) ([]platformdomain.TagCount, error) {
	return s.pg.ListGovernanceTags(ctx, scope)
}

// normalizeGovernanceTags 去空白、去重（不区分大小写）、限制长度与个数。
func normalizeGovernanceTags(input []string) ([]string, error) {
	seen := map[string]bool{}
	out := make([]string, 0, len(input))
	for _, raw := range input {
		tag := strings.Join(strings.Fields(raw), " ")
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > 24 {
			return nil, apperrors.New(errCodeGovProfileInvalid, http.StatusBadRequest, "每个标签不能超过 24 个字")
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	if len(out) > 12 {
		return nil, apperrors.New(errCodeGovProfileInvalid, http.StatusBadRequest, "标签不能超过 12 个")
	}
	sort.Strings(out)
	return out, nil
}
