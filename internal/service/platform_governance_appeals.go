package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

// ── 治理申诉 ──
//
// 状态：pending（待受理）→ reviewing（审理中）⇄ need_info（待补充材料）→ approved / partial / rejected，
// 任何进行中的状态都可以由应用撤回（withdrawn）。
//
//   - 处理时限：提交与补充材料后按策略 slaHours 计时，要求补充期间暂停（due_at 置空）。
//   - 次数与冷却：EvaluateAppealEligibility 一个判据，应用侧按钮与这里的拒绝理由同源。
//   - 部分通过：ResolvePartialRelief 校验减轻措施，经 Apply 以 appeal_partial 落流水。
//   - 复审：初审驳回后窗口期内可申请一次；复审须持危险操作权限，且不能是初审裁决人。

// SubmitAppeal 被治理应用的管理员提交（初审）申诉。
func (s *PlatformGovernanceService) SubmitAppeal(ctx context.Context, appID int64, input platformdomain.AppealCreateInput, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	policy := s.Policy().Appeal
	content, err := validateAppealContent(input.Content, policy)
	if err != nil {
		return nil, err
	}
	attachments, err := normalizeGovernanceAttachments(input.Attachments)
	if err != nil {
		return nil, err
	}
	current, err := s.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, appID, 200)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	eligibility := platformdomain.EvaluateAppealEligibility(policy, *current, appeals, now)
	if !eligibility.CanSubmit {
		return nil, appealEligibilityError(eligibility)
	}
	due := now.Add(time.Duration(policy.SLAHours) * time.Hour)
	appeal, err := s.pg.CreateGovernanceAppeal(ctx, pgrepo.AppealCreateRecord{
		AppID: appID, StateSnapshot: current.State, CaseID: current.CaseID, Level: 1,
		Content: content, Attachments: attachments, AdminID: adminID, AdminName: adminName, DueAt: &due,
	})
	if err != nil {
		if errors.Is(err, pgrepo.ErrGovernanceAppealOpen) {
			return nil, apperrors.New(errCodeGovAppealPending, http.StatusConflict, "已有一份申诉正在办理，请等待处理结果")
		}
		return nil, err
	}
	s.applyLocalAppealStatus(appID, platformdomain.AppealStatusPending)
	s.notifyPlatform(ctx, nil,
		fmt.Sprintf("应用「%s」提交了治理申诉", appeal.AppName), governanceSnippet(content, 120),
		notificationdomain.AdminLevelWarning, fmt.Sprintf("/platform?tab=appeals&appeal=%d", appeal.ID),
		fmt.Sprintf("governance:appeal:new:%d", appeal.ID))
	s.resolveAppealAttachments(ctx, appeal)
	return appeal, nil
}

// EscalateAppeal 初审驳回后申请复审。
func (s *PlatformGovernanceService) EscalateAppeal(ctx context.Context, appID, parentAppealID int64, input platformdomain.AppealCreateInput, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	policy := s.Policy().Appeal
	content, err := validateAppealContent(input.Content, policy)
	if err != nil {
		return nil, err
	}
	attachments, err := normalizeGovernanceAttachments(input.Attachments)
	if err != nil {
		return nil, err
	}
	current, err := s.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, appID, 200)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	eligibility := platformdomain.EvaluateAppealEligibility(policy, *current, appeals, now)
	if !eligibility.CanEscalate || eligibility.EscalateAppealID == nil || *eligibility.EscalateAppealID != parentAppealID {
		return nil, apperrors.New(errCodeGovEscalateDenied, http.StatusConflict, "这份申诉不能申请复审：只有最近一次被驳回的初审、且在复审期限内才可以")
	}
	parent, err := s.pg.GetGovernanceAppeal(ctx, parentAppealID)
	if err != nil {
		return nil, err
	}
	if parent == nil || parent.AppID != appID {
		return nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "申诉不存在")
	}
	due := now.Add(time.Duration(policy.SLAHours) * time.Hour)
	appeal, err := s.pg.CreateGovernanceAppeal(ctx, pgrepo.AppealCreateRecord{
		AppID: appID, StateSnapshot: current.State, CaseID: current.CaseID, Level: 2, ParentAppealID: &parentAppealID,
		Content: content, Attachments: attachments, AdminID: adminID, AdminName: adminName, DueAt: &due,
	})
	if err != nil {
		if errors.Is(err, pgrepo.ErrGovernanceAppealOpen) {
			return nil, apperrors.New(errCodeGovEscalateDenied, http.StatusConflict, "已有一份申诉正在办理，或这份初审已经申请过复审")
		}
		return nil, err
	}
	s.applyLocalAppealStatus(appID, platformdomain.AppealStatusPending)
	s.notifyPlatform(ctx, nil,
		fmt.Sprintf("应用「%s」申请复审", appeal.AppName), governanceSnippet(content, 120),
		notificationdomain.AdminLevelWarning, fmt.Sprintf("/platform?tab=appeals&appeal=%d", appeal.ID),
		fmt.Sprintf("governance:appeal:new:%d", appeal.ID))
	s.resolveAppealAttachments(ctx, appeal)
	return appeal, nil
}

// AppealEligibility 应用此刻的申诉资格（应用侧按钮状态用）。
func (s *PlatformGovernanceService) AppealEligibility(ctx context.Context, appID int64) (platformdomain.AppealEligibility, error) {
	current, err := s.Get(ctx, appID)
	if err != nil {
		return platformdomain.AppealEligibility{}, err
	}
	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, appID, 200)
	if err != nil {
		return platformdomain.AppealEligibility{}, err
	}
	return platformdomain.EvaluateAppealEligibility(s.Policy().Appeal, *current, appeals, timeutil.NowUTC()), nil
}

// AddAppAppealMessage 应用一方在申诉里补充说明或材料。待补充材料的申诉补充后回到办理中并重新计时。
func (s *PlatformGovernanceService) AddAppAppealMessage(ctx context.Context, appID, appealID int64, input platformdomain.AppealMessageInput, adminID int64, adminName string) (*platformdomain.AppealMessage, *platformdomain.Appeal, error) {
	appeal, err := s.pg.GetGovernanceAppeal(ctx, appealID)
	if err != nil {
		return nil, nil, err
	}
	if appeal == nil || appeal.AppID != appID {
		return nil, nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "申诉不存在")
	}
	if !platformdomain.AppealOpen(appeal.Status) {
		return nil, nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "申诉已结案，不能再补充")
	}
	content, attachments, err := s.validateAppealMessage(input)
	if err != nil {
		return nil, nil, err
	}
	rec := pgrepo.AppealMessageRecord{Message: platformdomain.AppealMessage{
		AppealID: appealID, Side: platformdomain.MessageSideApp, Kind: platformdomain.MessageKindMessage,
		AuthorAdminID: govAdminID(adminID), AuthorName: adminName, Content: content, Attachments: attachments,
	}}
	if appeal.Status == platformdomain.AppealStatusNeedInfo {
		rec.NextStatus = platformdomain.AppealStatusPending
		if appeal.AssigneeAdminID != nil {
			rec.NextStatus = platformdomain.AppealStatusReviewing
		}
		due := timeutil.NowUTC().Add(time.Duration(s.Policy().Appeal.SLAHours) * time.Hour)
		rec.ResetDueAt = &due
	}
	message, saved, err := s.pg.AddGovernanceAppealMessage(ctx, rec)
	if err != nil {
		return nil, nil, err
	}
	if message == nil {
		return nil, nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "申诉已结案，不能再补充")
	}
	var recipients []int64
	if saved.AssigneeAdminID != nil {
		recipients = []int64{*saved.AssigneeAdminID}
	}
	s.notifyPlatform(ctx, recipients, fmt.Sprintf("应用「%s」在申诉中补充了说明", saved.AppName), governanceSnippet(content, 120),
		notificationdomain.AdminLevelInfo, fmt.Sprintf("/platform?tab=appeals&appeal=%d", appealID),
		fmt.Sprintf("governance:appeal:msg:%d", message.ID))
	s.resolveMessageAttachments(ctx, message)
	s.resolveAppealAttachments(ctx, saved)
	return message, saved, nil
}

// AddPlatformAppealMessage 平台一方回复、要求补充材料或写内部备注。
// 回复与要求补充会顺带受理（没有受理人时记为自己）。
func (s *PlatformGovernanceService) AddPlatformAppealMessage(ctx context.Context, appealID int64, input platformdomain.AppealMessageInput, actor platformdomain.Actor, scope []int64) (*platformdomain.AppealMessage, *platformdomain.Appeal, error) {
	appeal, err := s.getScopedAppeal(ctx, appealID, scope)
	if err != nil {
		return nil, nil, err
	}
	if !platformdomain.AppealOpen(appeal.Status) && !input.Internal {
		return nil, nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "申诉已结案，只能写内部备注")
	}
	if input.Internal && input.RequestInfo {
		return nil, nil, apperrors.New(errCodeGovMessageInvalid, http.StatusBadRequest, "要求补充材料的消息必须让申诉方看到")
	}
	content, attachments, err := s.validateAppealMessage(input)
	if err != nil {
		return nil, nil, err
	}
	if !input.Internal && appeal.AssigneeAdminID == nil {
		if claimed, err := s.pg.ClaimGovernanceAppeal(ctx, appealID, actor.AdminID, actor.AdminName); err != nil {
			return nil, nil, err
		} else if claimed != nil {
			appeal = claimed
		}
	}
	kind := platformdomain.MessageKindMessage
	rec := pgrepo.AppealMessageRecord{}
	if input.RequestInfo {
		kind = platformdomain.MessageKindRequestInfo
		rec.NextStatus = platformdomain.AppealStatusNeedInfo
		rec.ClearDueAt = true
	}
	rec.Message = platformdomain.AppealMessage{
		AppealID: appealID, Side: platformdomain.MessageSidePlatform, Kind: kind,
		AuthorAdminID: govAdminID(actor.AdminID), AuthorName: actor.AdminName,
		Content: content, Attachments: attachments, Internal: input.Internal,
	}
	var message *platformdomain.AppealMessage
	var saved *platformdomain.Appeal
	if !platformdomain.AppealOpen(appeal.Status) {
		// 已结案申诉的内部备注：不推进任何状态
		message, saved, err = s.pg.AddGovernanceAppealNote(ctx, rec.Message)
	} else {
		message, saved, err = s.pg.AddGovernanceAppealMessage(ctx, rec)
	}
	if err != nil {
		return nil, nil, err
	}
	if message == nil {
		return nil, nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "申诉状态已变化，请刷新后重试")
	}
	if !input.Internal {
		title := fmt.Sprintf("平台回复了应用「%s」的治理申诉", saved.AppName)
		level := notificationdomain.AdminLevelInfo
		if input.RequestInfo {
			title = fmt.Sprintf("平台要求应用「%s」补充申诉材料", saved.AppName)
			level = notificationdomain.AdminLevelWarning
		}
		s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
			title: title, content: governanceSnippet(content, 200), level: level,
			dedupe: fmt.Sprintf("governance:appeal:reply:%d", message.ID),
		})
	}
	s.resolveMessageAttachments(ctx, message)
	s.resolveAppealAttachments(ctx, saved)
	return message, saved, nil
}

// ClaimAppeal 受理申诉。
func (s *PlatformGovernanceService) ClaimAppeal(ctx context.Context, appealID int64, actor platformdomain.Actor, scope []int64) (*platformdomain.Appeal, error) {
	appeal, err := s.getScopedAppeal(ctx, appealID, scope)
	if err != nil {
		return nil, err
	}
	if !platformdomain.AppealOpen(appeal.Status) {
		return nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "申诉已结案")
	}
	claimed, err := s.pg.ClaimGovernanceAppeal(ctx, appealID, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if claimed == nil {
		return nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, fmt.Sprintf("申诉已由 %s 受理", appeal.AssigneeName))
	}
	s.resolveAppealAttachments(ctx, claimed)
	return claimed, nil
}

// ReleaseAppeal 把自己受理的申诉放回待受理队列。
func (s *PlatformGovernanceService) ReleaseAppeal(ctx context.Context, appealID int64, actor platformdomain.Actor, scope []int64) (*platformdomain.Appeal, error) {
	if _, err := s.getScopedAppeal(ctx, appealID, scope); err != nil {
		return nil, err
	}
	released, err := s.pg.ReleaseGovernanceAppeal(ctx, appealID, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if released == nil {
		return nil, apperrors.New(errCodeGovAppealState, http.StatusConflict, "只有当前受理人能放回进行中的申诉")
	}
	s.resolveAppealAttachments(ctx, released)
	return released, nil
}

// ReviewAppeal 裁决申诉：通过（默认一并解除）、部分通过（减轻措施）、驳回。
func (s *PlatformGovernanceService) ReviewAppeal(ctx context.Context, appealID int64, input platformdomain.AppealReviewInput, actor platformdomain.Actor, scope []int64) (*platformdomain.Appeal, error) {
	decision := strings.TrimSpace(strings.ToLower(input.Decision))
	switch decision {
	case platformdomain.AppealStatusApproved, platformdomain.AppealStatusPartial, platformdomain.AppealStatusRejected:
	default:
		return nil, apperrors.New(errCodeGovInvalidDecision, http.StatusBadRequest, "裁决结果只能是通过、部分通过或驳回")
	}
	appeal, err := s.getScopedAppeal(ctx, appealID, scope)
	if err != nil {
		return nil, err
	}
	if !platformdomain.AppealOpen(appeal.Status) {
		return nil, apperrors.New(errCodeGovInvalidDecision, http.StatusBadRequest, "该申诉已被处理")
	}
	if ok, reason := s.canReviewAppeal(ctx, *appeal, actor); !ok {
		if appeal.Level >= 2 && !actor.CanDanger {
			return nil, apperrors.New(errCodeGovNeedDangerPerm, http.StatusForbidden, reason)
		}
		return nil, apperrors.New(errCodeGovEscalateDenied, http.StatusConflict, reason)
	}
	note := strings.TrimSpace(input.Note)
	if decision != platformdomain.AppealStatusApproved && utf8.RuneCountInString(note) < 4 {
		return nil, apperrors.New(errCodeGovInvalidDecision, http.StatusBadRequest, "部分通过与驳回需要写明给申诉方的答复（不少于 4 个字）")
	}

	current, err := s.Get(ctx, appeal.AppID)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	var detail *platformdomain.PartialRelief
	restored := false
	switch decision {
	case platformdomain.AppealStatusApproved:
		restore := true
		if input.Restore != nil {
			restore = *input.Restore
		}
		// 先解除再裁决：反过来一旦解除失败，申诉已标记通过但应用还封着，
		// 被治理方看到的是"通过了却还是用不了"。
		if restore && !current.IsActive() {
			reason := note
			if reason == "" {
				reason = "申诉通过，平台解除治理"
			}
			if _, _, err := s.Apply(ctx, appeal.AppID, platformdomain.ActionInput{
				Action: platformdomain.ActionAppealApproved, Reason: reason, Note: input.InternalNote,
				CaseID: appeal.CaseID, NotifyAdmins: false,
			}, actor); err != nil {
				return nil, err
			}
			restored = true
		}
	case platformdomain.AppealStatusPartial:
		if input.Partial == nil {
			return nil, apperrors.New(errCodeGovPartialInvalid, http.StatusBadRequest, "部分通过需要给出减轻后的措施")
		}
		target, restrictions, endAt, err := platformdomain.ResolvePartialRelief(*current, *input.Partial, now)
		if err != nil {
			return nil, apperrors.New(errCodeGovPartialInvalid, http.StatusBadRequest, err.Error())
		}
		actionInput := platformdomain.ActionInput{
			Action: stateAction(target), Reason: note, Note: input.InternalNote, EndAt: endAt,
			RecordAs: platformdomain.ActionAppealPartial, CaseID: appeal.CaseID,
		}
		if target == platformdomain.StateRestricted {
			actionInput.Restrictions = &restrictions
		}
		if _, _, err := s.Apply(ctx, appeal.AppID, actionInput, actor); err != nil {
			return nil, err
		}
		detail = &platformdomain.PartialRelief{State: target, Restrictions: &restrictions, EndAt: endAt}
	}

	summary := decision
	if restored {
		summary = platformdomain.AppealStatusNone
	}
	reviewed, err := s.pg.ReviewGovernanceAppeal(ctx, pgrepo.AppealDecisionRecord{
		AppealID: appealID, Decision: decision, Note: note, InternalNote: input.InternalNote, Detail: detail,
		AdminID: actor.AdminID, AdminName: actor.AdminName, GovernanceAppealStatus: summary,
	})
	if err != nil {
		return nil, err
	}
	if reviewed == nil {
		return nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "申诉不存在或已被处理")
	}
	s.applyLocalAppealStatus(reviewed.AppID, summary)
	s.notifyAppealResult(ctx, *reviewed, restored)
	s.resolveAppealAttachments(ctx, reviewed)
	return reviewed, nil
}

// canReviewAppeal 当前管理员能否裁决这份申诉。复审必须持危险操作权限且不能是初审裁决人。
func (s *PlatformGovernanceService) canReviewAppeal(ctx context.Context, appeal platformdomain.Appeal, actor platformdomain.Actor) (bool, string) {
	if !platformdomain.AppealOpen(appeal.Status) {
		return false, "申诉已结案"
	}
	if appeal.Level < 2 {
		return true, ""
	}
	if !actor.CanDanger {
		return false, "复审需要超级管理员或平台危险操作权限"
	}
	if appeal.ParentAppealID != nil {
		parent, err := s.pg.GetGovernanceAppeal(ctx, *appeal.ParentAppealID)
		if err != nil {
			s.log.Warn("读取初审申诉失败", zap.Int64("appealId", *appeal.ParentAppealID), zap.Error(err))
			return false, "初审记录读取失败，请稍后重试"
		}
		if parent != nil && parent.ReviewAdminID != nil && *parent.ReviewAdminID == actor.AdminID {
			return false, "复审必须由另一位审核人处理，初审裁决人不能复审"
		}
	}
	return true, ""
}

// WithdrawAppeal 应用撤回进行中的申诉（该应用的任一管理员都可以撤回，申诉属于应用而不是个人）。
func (s *PlatformGovernanceService) WithdrawAppeal(ctx context.Context, appID, appealID int64, adminID int64, adminName string) (*platformdomain.Appeal, error) {
	appeal, err := s.pg.WithdrawGovernanceAppeal(ctx, appID, appealID, adminID, adminName)
	if err != nil {
		return nil, err
	}
	if appeal == nil {
		return nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "进行中的申诉不存在")
	}
	s.applyLocalAppealStatus(appeal.AppID, platformdomain.AppealStatusNone)
	s.resolveAppealAttachments(ctx, appeal)
	return appeal, nil
}

// ListAppeals 申诉列表。allowedAppIDs 为空表示不限范围。
func (s *PlatformGovernanceService) ListAppeals(ctx context.Context, query platformdomain.AppealQuery, allowedAppIDs []int64) (*platformdomain.AppealListResult, error) {
	query.Page, query.Limit = normalizePaging(query.Page, query.Limit, 20, 100)
	items, total, err := s.pg.ListGovernanceAppeals(ctx, query, allowedAppIDs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.resolveAppealAttachments(ctx, &items[i])
	}
	return &platformdomain.AppealListResult{
		Items:      items,
		Page:       query.Page,
		Limit:      query.Limit,
		Total:      total,
		TotalPages: calcPages(total, query.Limit),
	}, nil
}

// GetAppealDetail 申诉详情（平台侧）。
func (s *PlatformGovernanceService) GetAppealDetail(ctx context.Context, appealID int64, actor platformdomain.Actor, scope []int64) (*platformdomain.AppealDetail, error) {
	appeal, err := s.getScopedAppeal(ctx, appealID, scope)
	if err != nil {
		return nil, err
	}
	messages, err := s.pg.ListGovernanceAppealMessages(ctx, appealID, true)
	if err != nil {
		return nil, err
	}
	for i := range messages {
		s.resolveMessageAttachments(ctx, &messages[i])
	}
	governance, err := s.Get(ctx, appeal.AppID)
	if err != nil {
		return nil, err
	}
	all, err := s.pg.ListAppGovernanceAppeals(ctx, appeal.AppID, 50)
	if err != nil {
		return nil, err
	}
	history := make([]platformdomain.Appeal, 0, len(all))
	var parent *platformdomain.Appeal
	for i := range all {
		if all[i].ID == appeal.ID {
			continue
		}
		if appeal.ParentAppealID != nil && all[i].ID == *appeal.ParentAppealID {
			value := all[i]
			parent = &value
		}
		history = append(history, all[i])
	}
	var caseItem *platformdomain.Case
	if appeal.CaseID != nil {
		caseItem, err = s.pg.GetGovernanceCase(ctx, *appeal.CaseID)
		if err != nil {
			return nil, err
		}
	}
	credit, err := s.Credit(ctx, appeal.AppID)
	if err != nil {
		return nil, err
	}
	canReview, reason := s.canReviewAppeal(ctx, *appeal, actor)
	s.resolveAppealAttachments(ctx, appeal)
	if parent != nil {
		s.resolveAppealAttachments(ctx, parent)
	}
	return &platformdomain.AppealDetail{
		Appeal: *appeal, Messages: messages, Governance: *governance, Parent: parent, History: history,
		Case: caseItem, Credit: credit, CanReview: canReview, ReviewBlockedReason: reason,
	}, nil
}

// GetAppAppealDetail 申诉详情（应用侧）：没有内部备注，平台一方显示为「平台」。
func (s *PlatformGovernanceService) GetAppAppealDetail(ctx context.Context, appID, appealID int64) (*platformdomain.AppAppealDetail, error) {
	appeal, err := s.pg.GetGovernanceAppeal(ctx, appealID)
	if err != nil {
		return nil, err
	}
	if appeal == nil || appeal.AppID != appID {
		return nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "申诉不存在")
	}
	messages, err := s.pg.ListGovernanceAppealMessages(ctx, appealID, false)
	if err != nil {
		return nil, err
	}
	out := make([]platformdomain.AppealMessage, 0, len(messages))
	for i := range messages {
		s.resolveMessageAttachments(ctx, &messages[i])
		out = append(out, messages[i].ForApp())
	}
	s.resolveAppealAttachments(ctx, appeal)
	detail := &platformdomain.AppAppealDetail{Appeal: appeal.ForApp(), Messages: out}
	if appeal.ParentAppealID != nil {
		parent, err := s.pg.GetGovernanceAppeal(ctx, *appeal.ParentAppealID)
		if err != nil {
			return nil, err
		}
		if parent != nil && parent.AppID == appID {
			s.resolveAppealAttachments(ctx, parent)
			value := parent.ForApp()
			detail.Parent = &value
		}
	}
	return detail, nil
}

// closeOpenAppealOnRestore 治理解除（人工或到期）时，把还在办的申诉随之结案。
func (s *PlatformGovernanceService) closeOpenAppealOnRestore(ctx context.Context, appID int64, actor platformdomain.Actor) {
	open, err := s.pg.GetOpenGovernanceAppeal(ctx, appID)
	if err != nil {
		s.log.Warn("读取进行中的申诉失败", zap.Int64("appid", appID), zap.Error(err))
		return
	}
	if open == nil {
		return
	}
	if _, err := s.pg.ReviewGovernanceAppeal(ctx, pgrepo.AppealDecisionRecord{
		AppealID: open.ID, Decision: platformdomain.AppealStatusApproved, Note: "平台已解除治理，申诉随之结案",
		AdminID: actor.AdminID, AdminName: actor.AdminName, GovernanceAppealStatus: platformdomain.AppealStatusNone,
	}); err != nil {
		s.log.Warn("治理解除后结案申诉失败", zap.Int64("appealId", open.ID), zap.Error(err))
	}
}

// remindOverdueAppeals 超过处理时限的申诉提醒受理人（没有受理人时提醒超级管理员），每份只提醒一次。
func (s *PlatformGovernanceService) remindOverdueAppeals(ctx context.Context) error {
	items, err := s.pg.ListOverdueGovernanceAppeals(ctx, 50)
	if err != nil {
		return err
	}
	for _, item := range items {
		marked, err := s.pg.MarkGovernanceAppealOverdueNotified(ctx, item.ID)
		if err != nil {
			return err
		}
		if !marked {
			continue
		}
		var recipients []int64
		if item.AssigneeAdminID != nil {
			recipients = []int64{*item.AssigneeAdminID}
		}
		s.notifyPlatform(ctx, recipients, fmt.Sprintf("应用「%s」的治理申诉已超过处理时限", item.AppName),
			governanceSnippet(item.Content, 120), notificationdomain.AdminLevelWarning,
			fmt.Sprintf("/platform?tab=appeals&appeal=%d", item.ID), fmt.Sprintf("governance:appeal:overdue:%d", item.ID))
	}
	return nil
}

func (s *PlatformGovernanceService) notifyAppealResult(ctx context.Context, appeal platformdomain.Appeal, restored bool) {
	level := notificationdomain.AdminLevelSuccess
	var title string
	switch appeal.Status {
	case platformdomain.AppealStatusApproved:
		title = fmt.Sprintf("应用「%s」的治理申诉已通过", appeal.AppName)
		if !restored {
			title = fmt.Sprintf("应用「%s」的治理申诉已通过（限制暂未解除）", appeal.AppName)
		}
	case platformdomain.AppealStatusPartial:
		title = fmt.Sprintf("应用「%s」的治理申诉部分通过，限制已减轻", appeal.AppName)
		level = notificationdomain.AdminLevelInfo
	default:
		title = fmt.Sprintf("应用「%s」的治理申诉未通过", appeal.AppName)
		level = notificationdomain.AdminLevelWarning
	}
	content := strings.TrimSpace(appeal.ReviewNote)
	if content == "" {
		content = "审核方未填写说明。"
	}
	s.notifyApp(ctx, appeal.AppID, appeal.AppKey, appNotice{
		title: title, content: content, level: level,
		dedupe: fmt.Sprintf("governance:appeal:%d", appeal.ID),
	})
}

func (s *PlatformGovernanceService) getScopedAppeal(ctx context.Context, appealID int64, scope []int64) (*platformdomain.Appeal, error) {
	appeal, err := s.pg.GetGovernanceAppeal(ctx, appealID)
	if err != nil {
		return nil, err
	}
	if appeal == nil || !governanceAppInScope(scope, appeal.AppID) {
		return nil, apperrors.New(errCodeGovAppealNotFound, http.StatusNotFound, "申诉不存在")
	}
	return appeal, nil
}

func (s *PlatformGovernanceService) validateAppealMessage(input platformdomain.AppealMessageInput) (string, []platformdomain.Attachment, error) {
	content := strings.TrimSpace(input.Content)
	attachments, err := normalizeGovernanceAttachments(input.Attachments)
	if err != nil {
		return "", nil, err
	}
	if content == "" && len(attachments) == 0 {
		return "", nil, apperrors.New(errCodeGovMessageInvalid, http.StatusBadRequest, "消息内容不能为空")
	}
	if max := s.Policy().Appeal.MaxLength; utf8.RuneCountInString(content) > max {
		return "", nil, apperrors.New(errCodeGovMessageInvalid, http.StatusBadRequest, fmt.Sprintf("消息不能超过 %d 个字", max))
	}
	return content, attachments, nil
}

func validateAppealContent(raw string, policy platformdomain.AppealPolicy) (string, error) {
	content := strings.TrimSpace(raw)
	length := utf8.RuneCountInString(content)
	if length < policy.MinLength || length > policy.MaxLength {
		return "", apperrors.New(errCodeGovAppealContent, http.StatusBadRequest,
			fmt.Sprintf("申诉说明需要 %d 到 %d 个字", policy.MinLength, policy.MaxLength))
	}
	return content, nil
}

func appealEligibilityError(e platformdomain.AppealEligibility) error {
	switch e.BlockedReason {
	case platformdomain.AppealBlockNotGoverned:
		return apperrors.New(errCodeGovAppealNotApplicable, http.StatusBadRequest, e.Message)
	case platformdomain.AppealBlockOpen:
		return apperrors.New(errCodeGovAppealPending, http.StatusConflict, e.Message)
	case platformdomain.AppealBlockCooldown:
		message := e.Message
		if e.NextAllowedAt != nil {
			message = fmt.Sprintf("%s（%s 后可再次提交）", e.Message, e.NextAllowedAt.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04"))
		}
		return apperrors.New(errCodeGovAppealThrottled, http.StatusTooManyRequests, message)
	default:
		return apperrors.New(errCodeGovAppealThrottled, http.StatusTooManyRequests, e.Message)
	}
}

// stateAction 档位对应的动作。
func stateAction(state string) string {
	switch state {
	case platformdomain.StateRestricted:
		return platformdomain.ActionRestrict
	case platformdomain.StateFrozen:
		return platformdomain.ActionFreeze
	case platformdomain.StateSuspended:
		return platformdomain.ActionSuspend
	case platformdomain.StateBanned:
		return platformdomain.ActionBan
	case platformdomain.StateArchived:
		return platformdomain.ActionArchive
	default:
		return platformdomain.ActionRestore
	}
}

// governanceSnippet 通知正文里的摘要：去掉首尾空白，超长截断加省略号。
func governanceSnippet(value string, limit int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit]) + "…"
}

// govAdminID 管理员 ID 转可空指针（0 表示系统）。
func govAdminID(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}
