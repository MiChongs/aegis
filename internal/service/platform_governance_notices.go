package service

import (
	"context"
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

// ── 整改通知 ──

// noticeMaxDeadline 整改期限最长多久。
const noticeMaxDeadline = 180 * 24 * time.Hour

// CreateNotice 下发整改通知。
func (s *PlatformGovernanceService) CreateNotice(ctx context.Context, appID int64, input platformdomain.NoticeInput, actor platformdomain.Actor) (*platformdomain.Notice, error) {
	policy := s.Policy().Notice
	now := timeutil.NowUTC()
	title := strings.TrimSpace(input.Title)
	if length := utf8.RuneCountInString(title); length < 2 || length > 200 {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "通知标题需要 2 到 200 个字")
	}
	content := strings.TrimSpace(input.Content)
	if utf8.RuneCountInString(content) > 4000 {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "通知说明不能超过 4000 个字")
	}
	requirements := make([]string, 0, len(input.Items))
	for _, item := range input.Items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if utf8.RuneCountInString(item) > 1000 {
			return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "每条整改要求不能超过 1000 个字")
		}
		requirements = append(requirements, item)
	}
	if len(requirements) == 0 || len(requirements) > policy.MaxItems {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, fmt.Sprintf("整改要求需要 1 到 %d 条", policy.MaxItems))
	}
	deadline, err := resolveNoticeDeadline(input.DeadlineAt, input.DeadlineDays, policy.DefaultDays, now)
	if err != nil {
		return nil, err
	}
	escalation, err := validateNoticeEscalation(input.Escalation, title)
	if err != nil {
		return nil, err
	}
	if escalation != nil && platformdomain.StateRequiresDanger(platformdomain.ActionTargetState(escalation.Action)) {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "逾期升级只能是限制、冻结或停运")
	}
	name, key, ok, err := s.pg.GetAppIdentity(ctx, appID)
	if err != nil {
		return nil, err
	}
	if !ok {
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
		if c.Status == platformdomain.CaseStatusClosed {
			return nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "所选案件已结案")
		}
	} else {
		input.CaseID = nil
	}
	saved, err := s.pg.CreateGovernanceNotice(ctx, platformdomain.Notice{
		AppID: appID, CaseID: input.CaseID, Title: title, Content: content, DeadlineAt: deadline,
		Escalation: escalation, IssuedByAdminID: govAdminID(actor.AdminID), IssuedByName: actor.AdminName,
	}, requirements)
	if err != nil {
		return nil, err
	}
	if input.NotifyAdmins {
		body := fmt.Sprintf("请在 %s 前完成 %d 项整改并在治理中心逐条答复。", deadline.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04"), len(requirements))
		if escalation != nil {
			body += fmt.Sprintf("逾期未完成将被%s。", governanceStateName(platformdomain.ActionTargetState(escalation.Action)))
		}
		s.notifyApp(ctx, appID, key, appNotice{
			title:   fmt.Sprintf("应用「%s」收到平台整改通知：%s", name, title),
			content: body, level: notificationdomain.AdminLevelWarning,
			dedupe: fmt.Sprintf("governance:notice:%d", saved.ID),
		})
	}
	return saved, nil
}

// RespondNotice 应用逐条答复整改要求。
func (s *PlatformGovernanceService) RespondNotice(ctx context.Context, appID, noticeID int64, input platformdomain.NoticeResponseInput, adminID int64, adminName string) (*platformdomain.Notice, error) {
	if len(input.Items) == 0 {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "请至少答复一条整改要求")
	}
	items := make([]platformdomain.NoticeItemResponse, 0, len(input.Items))
	for _, item := range input.Items {
		response := strings.TrimSpace(item.Response)
		attachments, err := normalizeGovernanceAttachments(item.Attachments)
		if err != nil {
			return nil, err
		}
		if utf8.RuneCountInString(response) < 2 && len(attachments) == 0 {
			return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "每条答复需要说明整改情况或附上材料")
		}
		if utf8.RuneCountInString(response) > 4000 {
			return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "每条答复不能超过 4000 个字")
		}
		items = append(items, platformdomain.NoticeItemResponse{ID: item.ID, Response: response, Attachments: attachments})
	}
	saved, err := s.pg.RespondGovernanceNotice(ctx, pgrepo.NoticeResponseRecord{
		AppID: appID, NoticeID: noticeID, Items: items, AdminID: adminID, AdminName: adminName,
	})
	if err != nil {
		return nil, err
	}
	if saved == nil {
		existing, err := s.pg.GetGovernanceNotice(ctx, noticeID)
		if err != nil {
			return nil, err
		}
		if existing == nil || existing.AppID != appID {
			return nil, apperrors.New(errCodeGovNoticeNotFound, http.StatusNotFound, "整改通知不存在")
		}
		return nil, apperrors.New(errCodeGovNoticeState, http.StatusConflict, "整改通知已结束，不能再答复")
	}
	recipients := []int64{}
	if saved.IssuedByAdminID != nil {
		recipients = append(recipients, *saved.IssuedByAdminID)
	}
	if saved.Status == platformdomain.NoticeStatusSubmitted {
		s.notifyPlatform(ctx, recipients, fmt.Sprintf("应用「%s」已提交全部整改答复，等待验收", saved.AppName), saved.Title,
			notificationdomain.AdminLevelInfo, fmt.Sprintf("/platform/apps/%s?notice=%d", saved.AppKey, saved.ID),
			fmt.Sprintf("governance:notice:submitted:%d:%d", saved.ID, saved.UpdatedAt.Unix()))
	}
	s.resolveNoticeAttachments(ctx, saved)
	return saved, nil
}

// ReviewNotice 平台逐条验收。
func (s *PlatformGovernanceService) ReviewNotice(ctx context.Context, noticeID int64, input platformdomain.NoticeReviewInput, actor platformdomain.Actor, scope []int64) (*platformdomain.Notice, error) {
	if _, err := s.getScopedNotice(ctx, noticeID, scope); err != nil {
		return nil, err
	}
	if len(input.Items) == 0 {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "请至少验收一条")
	}
	reviews := make([]platformdomain.NoticeItemReview, 0, len(input.Items))
	for _, item := range input.Items {
		decision := strings.TrimSpace(item.Decision)
		note := strings.TrimSpace(item.Note)
		switch decision {
		case platformdomain.NoticeItemAccepted:
		case platformdomain.NoticeItemRejected:
			if utf8.RuneCountInString(note) < 2 {
				return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "退回的条目需要写明原因")
			}
		default:
			return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "验收结论只能是通过或退回")
		}
		reviews = append(reviews, platformdomain.NoticeItemReview{ID: item.ID, Decision: decision, Note: note})
	}
	saved, err := s.pg.ReviewGovernanceNotice(ctx, pgrepo.NoticeReviewRecord{
		NoticeID: noticeID, Items: reviews, AdminID: actor.AdminID, AdminName: actor.AdminName,
	})
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovNoticeState, http.StatusConflict, "整改通知已结束")
	}
	accepted, rejected := 0, 0
	for _, review := range reviews {
		if review.Decision == platformdomain.NoticeItemAccepted {
			accepted++
		} else {
			rejected++
		}
	}
	title := fmt.Sprintf("整改「%s」验收：通过 %d 条，退回 %d 条", saved.Title, accepted, rejected)
	level := notificationdomain.AdminLevelWarning
	if saved.Status == platformdomain.NoticeStatusAccepted {
		title = fmt.Sprintf("整改「%s」已全部通过验收", saved.Title)
		level = notificationdomain.AdminLevelSuccess
	}
	content := "请在治理中心查看验收意见。"
	if rejected > 0 {
		content = fmt.Sprintf("被退回的条目请在 %s 前重新答复。", saved.DeadlineAt.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04"))
	}
	s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
		title: title, content: content, level: level,
		dedupe: fmt.Sprintf("governance:notice:review:%d:%d", saved.ID, saved.UpdatedAt.Unix()),
	})
	s.resolveNoticeAttachments(ctx, saved)
	return saved, nil
}

// CancelNotice 撤销整改通知。
func (s *PlatformGovernanceService) CancelNotice(ctx context.Context, noticeID int64, reason string, actor platformdomain.Actor, scope []int64) (*platformdomain.Notice, error) {
	if _, err := s.getScopedNotice(ctx, noticeID, scope); err != nil {
		return nil, err
	}
	saved, err := s.pg.CancelGovernanceNotice(ctx, noticeID, strings.TrimSpace(reason), actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovNoticeState, http.StatusConflict, "整改通知已结束")
	}
	s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
		title: fmt.Sprintf("平台已撤销整改通知「%s」", saved.Title), content: "这份整改通知无需再答复。",
		level: notificationdomain.AdminLevelInfo, dedupe: fmt.Sprintf("governance:notice:cancel:%d", saved.ID),
	})
	s.resolveNoticeAttachments(ctx, saved)
	return saved, nil
}

// ExtendNotice 整改延期。
func (s *PlatformGovernanceService) ExtendNotice(ctx context.Context, noticeID int64, deadlineAt *time.Time, days int, actor platformdomain.Actor, scope []int64) (*platformdomain.Notice, error) {
	current, err := s.getScopedNotice(ctx, noticeID, scope)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	deadline, err := resolveNoticeDeadline(deadlineAt, days, s.Policy().Notice.DefaultDays, now)
	if err != nil {
		return nil, err
	}
	if !deadline.After(current.DeadlineAt) {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "新的截止时间必须晚于原截止时间")
	}
	saved, err := s.pg.ExtendGovernanceNotice(ctx, noticeID, deadline, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovNoticeState, http.StatusConflict, "整改通知已结束，不能延期")
	}
	s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
		title:   fmt.Sprintf("整改通知「%s」已延期", saved.Title),
		content: fmt.Sprintf("新的截止时间：%s", deadline.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04")),
		level:   notificationdomain.AdminLevelInfo, dedupe: fmt.Sprintf("governance:notice:extend:%d:%d", saved.ID, deadline.Unix()),
	})
	s.resolveNoticeAttachments(ctx, saved)
	return saved, nil
}

// ListNotices 整改通知分页。
func (s *PlatformGovernanceService) ListNotices(ctx context.Context, query platformdomain.NoticeQuery, scope []int64) (*platformdomain.NoticeListResult, error) {
	query.Page, query.Limit = normalizePaging(query.Page, query.Limit, 20, 100)
	items, total, err := s.pg.ListGovernanceNotices(ctx, query, scope)
	if err != nil {
		return nil, err
	}
	for i := range items {
		s.resolveNoticeAttachments(ctx, &items[i])
	}
	return &platformdomain.NoticeListResult{Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: calcPages(total, query.Limit)}, nil
}

// GetNotice 读取一份整改通知（平台侧）。
func (s *PlatformGovernanceService) GetNotice(ctx context.Context, noticeID int64, scope []int64) (*platformdomain.Notice, error) {
	item, err := s.getScopedNotice(ctx, noticeID, scope)
	if err != nil {
		return nil, err
	}
	s.resolveNoticeAttachments(ctx, item)
	return item, nil
}

// RunDueNotices 处理到期仍待整改的通知：有升级动作的执行升级，没有的标为逾期。
func (s *PlatformGovernanceService) RunDueNotices(ctx context.Context) (int, error) {
	processed, err := s.pg.ProcessDueGovernanceNotices(ctx, 50, func(notice platformdomain.Notice) pgrepo.NoticeEscalationOutcome {
		return s.escalateNotice(ctx, notice)
	})
	if err != nil {
		return 0, err
	}
	for _, notice := range processed {
		if notice.Status == platformdomain.NoticeStatusOverdue {
			s.notifyApp(ctx, notice.AppID, notice.AppKey, appNotice{
				title:   fmt.Sprintf("整改通知「%s」已逾期", notice.Title),
				content: "整改期限已过，仍有整改要求没有完成，请尽快答复。",
				level:   notificationdomain.AdminLevelWarning, dedupe: fmt.Sprintf("governance:notice:overdue:%d", notice.ID),
			})
		}
		var recipients []int64
		if notice.IssuedByAdminID != nil {
			recipients = []int64{*notice.IssuedByAdminID}
		}
		content := "整改期限已过，应用仍有未完成的整改要求。"
		if notice.Status == platformdomain.NoticeStatusEscalated {
			content = "整改期限已过，已按通知自动升级处置。"
		} else if notice.EscalationError != "" {
			content = "整改期限已过，自动升级没有执行：" + notice.EscalationError
		}
		s.notifyPlatform(ctx, recipients, fmt.Sprintf("应用「%s」整改逾期：%s", notice.AppName, notice.Title), content,
			notificationdomain.AdminLevelWarning, fmt.Sprintf("/platform/apps/%s?notice=%d", notice.AppKey, notice.ID),
			fmt.Sprintf("governance:notice:due:%d", notice.ID))
	}
	return len(processed), nil
}

// escalateNotice 执行逾期升级。当前治理已经不轻于升级措施时不再执行，避免把更重的处置「降级」成升级动作。
func (s *PlatformGovernanceService) escalateNotice(ctx context.Context, notice platformdomain.Notice) pgrepo.NoticeEscalationOutcome {
	esc := notice.Escalation
	if esc == nil {
		return pgrepo.NoticeEscalationOutcome{}
	}
	current, err := s.Get(ctx, notice.AppID)
	if err != nil {
		return pgrepo.NoticeEscalationOutcome{Error: governanceErrorMessage(err)}
	}
	target := platformdomain.ActionTargetState(esc.Action)
	if platformdomain.StateSeverity(current.State) >= platformdomain.StateSeverity(target) {
		return pgrepo.NoticeEscalationOutcome{Error: "当前治理已不轻于升级措施，未重复执行"}
	}
	reason := strings.TrimSpace(esc.Reason)
	if utf8.RuneCountInString(reason) < 4 {
		reason = fmt.Sprintf("整改通知「%s」逾期未完成", notice.Title)
	}
	_, record, err := s.Apply(ctx, notice.AppID, platformdomain.ActionInput{
		Action: esc.Action, Reason: reason, DurationSeconds: esc.DurationSeconds, Restrictions: esc.Restrictions,
		RevokeSessions: esc.RevokeSessions, NotifyAdmins: true, CaseID: notice.CaseID, RecordAs: platformdomain.ActionEscalate,
	}, platformdomain.Actor{AdminName: "系统（整改逾期）"})
	if err != nil {
		s.log.Warn("整改逾期升级失败", zap.Int64("noticeId", notice.ID), zap.Error(err))
		return pgrepo.NoticeEscalationOutcome{Error: governanceErrorMessage(err)}
	}
	return pgrepo.NoticeEscalationOutcome{ActionID: &record.ID}
}

// remindNotices 截止前按策略提醒应用管理员一次。
func (s *PlatformGovernanceService) remindNotices(ctx context.Context) error {
	hours := s.Policy().Notice.RemindBeforeHours
	if hours <= 0 {
		return nil
	}
	items, err := s.pg.ListGovernanceNoticesToRemind(ctx, hours, 50)
	if err != nil {
		return err
	}
	for _, item := range items {
		marked, err := s.pg.MarkGovernanceNoticeReminded(ctx, item.ID)
		if err != nil {
			return err
		}
		if !marked {
			continue
		}
		content := fmt.Sprintf("截止时间：%s。", item.DeadlineAt.In(timeutil.DefaultLocation()).Format("2006-01-02 15:04"))
		if item.Escalation != nil {
			content += fmt.Sprintf("逾期未完成将被%s。", governanceStateName(platformdomain.ActionTargetState(item.Escalation.Action)))
		}
		s.notifyApp(ctx, item.AppID, item.AppKey, appNotice{
			title: fmt.Sprintf("整改通知「%s」即将到期", item.Title), content: content,
			level: notificationdomain.AdminLevelWarning, dedupe: fmt.Sprintf("governance:notice:remind:%d", item.ID),
		})
	}
	return nil
}

func (s *PlatformGovernanceService) getScopedNotice(ctx context.Context, noticeID int64, scope []int64) (*platformdomain.Notice, error) {
	item, err := s.pg.GetGovernanceNotice(ctx, noticeID)
	if err != nil {
		return nil, err
	}
	if item == nil || !governanceAppInScope(scope, item.AppID) {
		return nil, apperrors.New(errCodeGovNoticeNotFound, http.StatusNotFound, "整改通知不存在")
	}
	return item, nil
}

func resolveNoticeDeadline(deadlineAt *time.Time, days, defaultDays int, now time.Time) (time.Time, error) {
	var deadline time.Time
	switch {
	case deadlineAt != nil:
		deadline = deadlineAt.UTC()
	case days > 0:
		deadline = now.Add(time.Duration(days) * 24 * time.Hour)
	default:
		deadline = now.Add(time.Duration(defaultDays) * 24 * time.Hour)
	}
	if !deadline.After(now.Add(time.Hour)) {
		return time.Time{}, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "整改期限至少 1 小时")
	}
	if deadline.After(now.Add(noticeMaxDeadline)) {
		return time.Time{}, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "整改期限不能超过 180 天")
	}
	return deadline, nil
}

func validateNoticeEscalation(input *platformdomain.NoticeEscalation, title string) (*platformdomain.NoticeEscalation, error) {
	if input == nil || strings.TrimSpace(input.Action) == "" {
		return nil, nil
	}
	out := *input
	out.Action = strings.TrimSpace(strings.ToLower(out.Action))
	switch out.Action {
	case platformdomain.ActionRestrict:
		if out.Restrictions == nil || !out.Restrictions.Any() {
			return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "逾期升级为部分受限时至少勾选一项限制")
		}
	case platformdomain.ActionFreeze, platformdomain.ActionSuspend:
		out.Restrictions = nil
	default:
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "逾期升级只能是限制、冻结或停运")
	}
	if out.DurationSeconds < 0 || time.Duration(out.DurationSeconds)*time.Second > governanceMaxDuration {
		return nil, apperrors.New(errCodeGovNoticeInvalid, http.StatusBadRequest, "升级期限无效")
	}
	out.Reason = strings.TrimSpace(out.Reason)
	if utf8.RuneCountInString(out.Reason) < 4 {
		out.Reason = fmt.Sprintf("整改通知「%s」逾期未完成", title)
	}
	return &out, nil
}
