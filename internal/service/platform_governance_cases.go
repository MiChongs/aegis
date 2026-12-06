package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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

// ── 治理案件 ──
//
// 立案时自动存一份应用指标快照：事后指标会变（被冻结后注册数自然归零），
// 案卷里要留的是「当时为什么判断它有问题」。

// CreateCase 立案。
func (s *PlatformGovernanceService) CreateCase(ctx context.Context, appID int64, input platformdomain.CaseInput, actor platformdomain.Actor) (*platformdomain.Case, error) {
	clean, err := validateCaseInput(input)
	if err != nil {
		return nil, err
	}
	_, _, ok, err := s.pg.GetAppIdentity(ctx, appID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.New(errCodeGovAppNotFound, http.StatusNotFound, "应用不存在")
	}
	item := platformdomain.Case{
		AppID: appID, Title: clean.Title, Category: clean.Category, Severity: clean.Severity,
		Source: platformdomain.CaseSourceManual, Summary: clean.Summary, PublicSummary: clean.PublicSummary,
		CreatedByAdminID: govAdminID(actor.AdminID), CreatedByName: actor.AdminName,
	}
	if key := strings.TrimSpace(input.SignalKey); key != "" {
		item.Source = platformdomain.CaseSourceSignal
		item.SignalKey = key
	}
	if input.AssignToMe && actor.AdminID > 0 {
		item.AssigneeAdminID = govAdminID(actor.AdminID)
		item.AssigneeName = actor.AdminName
	}
	if metrics, err := s.pg.ListGovernanceAppMetrics(ctx, nil, appID); err != nil {
		s.log.Warn("立案时读取应用指标失败", zap.Int64("appid", appID), zap.Error(err))
	} else if len(metrics) > 0 {
		item.MetricsSnapshot = metrics[0].Snapshot()
	}
	saved, err := s.pg.CreateGovernanceCase(ctx, item)
	if err != nil {
		if errors.Is(err, pgrepo.ErrGovernanceSignalCaseExists) {
			return nil, apperrors.New(errCodeGovSignalCaseExists, http.StatusConflict, "该应用就这个信号已有未结案件")
		}
		return nil, err
	}
	return saved, nil
}

// CreateCaseFromSignal 由异常信号一键立案：标题、类别、案情由信号生成。
func (s *PlatformGovernanceService) CreateCaseFromSignal(ctx context.Context, appID int64, kind string, assignToMe bool, actor platformdomain.Actor) (*platformdomain.Case, error) {
	signals, err := s.appSignals(ctx, appID)
	if err != nil {
		return nil, err
	}
	var signal *platformdomain.Signal
	for i := range signals {
		if signals[i].Kind == kind {
			signal = &signals[i]
			break
		}
	}
	if signal == nil {
		return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "该应用当前没有这个异常信号")
	}
	title := signalName(kind)
	severity := platformdomain.SeverityMedium
	if signal.Level == platformdomain.SignalLevelCritical {
		severity = platformdomain.SeverityHigh
	}
	return s.CreateCase(ctx, appID, platformdomain.CaseInput{
		Title: title, Category: platformdomain.SignalCategory(kind), Severity: severity,
		Summary: signal.Message, SignalKey: kind, AssignToMe: assignToMe,
	}, actor)
}

// UpdateCase 编辑案件（已结案的不能改）。
func (s *PlatformGovernanceService) UpdateCase(ctx context.Context, caseID int64, input platformdomain.CaseInput, actor platformdomain.Actor, scope []int64) (*platformdomain.Case, error) {
	current, err := s.getScopedCase(ctx, caseID, scope)
	if err != nil {
		return nil, err
	}
	if current.Status == platformdomain.CaseStatusClosed {
		return nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "已结案的案件不能编辑，需要先重新打开")
	}
	clean, err := validateCaseInput(input)
	if err != nil {
		return nil, err
	}
	changes := map[string]any{}
	if clean.Title != current.Title {
		changes["title"] = clean.Title
	}
	if clean.Category != current.Category {
		changes["category"] = clean.Category
	}
	if clean.Severity != current.Severity {
		changes["severity"] = clean.Severity
	}
	if clean.Summary != current.Summary {
		changes["summary"] = true
	}
	if clean.PublicSummary != current.PublicSummary {
		changes["publicSummary"] = true
	}
	saved, err := s.pg.UpdateGovernanceCase(ctx, caseID, clean, actor.AdminID, actor.AdminName, changes)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "案件已结案")
	}
	return saved, nil
}

// AssignCase 承办：self 为真即由自己承办，否则取消承办。
func (s *PlatformGovernanceService) AssignCase(ctx context.Context, caseID int64, self bool, actor platformdomain.Actor, scope []int64) (*platformdomain.Case, error) {
	if _, err := s.getScopedCase(ctx, caseID, scope); err != nil {
		return nil, err
	}
	var assigneeID int64
	var assigneeName string
	if self {
		assigneeID, assigneeName = actor.AdminID, actor.AdminName
	}
	saved, err := s.pg.AssignGovernanceCase(ctx, caseID, assigneeID, assigneeName, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "案件已结案")
	}
	return saved, nil
}

// AddCaseNote 写一条案件备注。
func (s *PlatformGovernanceService) AddCaseNote(ctx context.Context, caseID int64, content string, actor platformdomain.Actor, scope []int64) (*platformdomain.CaseEvent, error) {
	current, err := s.getScopedCase(ctx, caseID, scope)
	if err != nil {
		return nil, err
	}
	content = strings.TrimSpace(content)
	if content == "" || utf8.RuneCountInString(content) > 4000 {
		return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "备注需要 1 到 4000 个字")
	}
	return s.pg.AddGovernanceCaseNote(ctx, caseID, current.AppID, content, actor.AdminID, actor.AdminName)
}

// AddEvidence 添加证据。metrics 类型由服务端取当下的应用指标，不接受客户端填写。
func (s *PlatformGovernanceService) AddEvidence(ctx context.Context, caseID int64, input platformdomain.EvidenceInput, actor platformdomain.Actor, scope []int64) (*platformdomain.Evidence, error) {
	current, err := s.getScopedCase(ctx, caseID, scope)
	if err != nil {
		return nil, err
	}
	item := platformdomain.Evidence{
		CaseID: caseID, AppID: current.AppID, Kind: strings.TrimSpace(input.Kind),
		Title: strings.TrimSpace(input.Title), VisibleToApp: input.VisibleToApp,
		CreatedByAdminID: govAdminID(actor.AdminID), CreatedByName: actor.AdminName,
	}
	if utf8.RuneCountInString(item.Title) > 200 {
		return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "证据标题不能超过 200 个字")
	}
	switch item.Kind {
	case platformdomain.EvidenceText:
		item.Content = strings.TrimSpace(input.Content)
		if item.Content == "" || utf8.RuneCountInString(item.Content) > 20000 {
			return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "文字证据需要 1 到 20000 个字")
		}
	case platformdomain.EvidenceLink:
		link := strings.TrimSpace(input.URL)
		parsed, err := url.Parse(link)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
			return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "链接必须是 http 或 https 地址")
		}
		item.URL = link
		item.Content = strings.TrimSpace(input.Content)
	case platformdomain.EvidenceFile:
		if input.Attachment == nil {
			return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "请先上传附件")
		}
		attachments, err := normalizeGovernanceAttachments([]platformdomain.Attachment{*input.Attachment})
		if err != nil {
			return nil, err
		}
		item.Attachment = &attachments[0]
		item.Content = strings.TrimSpace(input.Content)
		if item.Title == "" {
			item.Title = attachments[0].Name
		}
	case platformdomain.EvidenceMetrics:
		metrics, err := s.pg.ListGovernanceAppMetrics(ctx, nil, current.AppID)
		if err != nil {
			return nil, err
		}
		if len(metrics) == 0 {
			return nil, apperrors.New(errCodeGovAppNotFound, http.StatusNotFound, "应用不存在")
		}
		item.Content = formatMetricsEvidence(metrics[0])
		if item.Title == "" {
			item.Title = "应用指标快照 " + timeutil.NowUTC().In(timeutil.DefaultLocation()).Format("2006-01-02 15:04")
		}
	default:
		return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "证据类型只能是文字、链接、附件或指标快照")
	}
	saved, err := s.pg.AddGovernanceEvidence(ctx, item)
	if err != nil {
		return nil, err
	}
	s.resolveEvidenceAttachment(ctx, saved)
	return saved, nil
}

// SetEvidenceVisibility 切换证据对被治理应用是否可见。
func (s *PlatformGovernanceService) SetEvidenceVisibility(ctx context.Context, caseID, evidenceID int64, visible bool, scope []int64) (*platformdomain.Evidence, error) {
	if _, err := s.getScopedCase(ctx, caseID, scope); err != nil {
		return nil, err
	}
	saved, err := s.pg.SetGovernanceEvidenceVisibility(ctx, caseID, evidenceID, visible)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovRecordNotFound, http.StatusNotFound, "证据不存在")
	}
	s.resolveEvidenceAttachment(ctx, saved)
	return saved, nil
}

// DeleteEvidence 删除证据（时间线留痕）。
func (s *PlatformGovernanceService) DeleteEvidence(ctx context.Context, caseID, evidenceID int64, actor platformdomain.Actor, scope []int64) error {
	if _, err := s.getScopedCase(ctx, caseID, scope); err != nil {
		return err
	}
	ok, err := s.pg.DeleteGovernanceEvidence(ctx, caseID, evidenceID, actor.AdminID, actor.AdminName)
	if err != nil {
		return err
	}
	if !ok {
		return apperrors.New(errCodeGovRecordNotFound, http.StatusNotFound, "证据不存在")
	}
	return nil
}

// CloseCase 结案。违规成立时按严重度记分（可改分，0 表示不记分）；其余结论不记分。
func (s *PlatformGovernanceService) CloseCase(ctx context.Context, caseID int64, input platformdomain.CaseCloseInput, actor platformdomain.Actor, scope []int64) (*platformdomain.Case, *platformdomain.Strike, error) {
	current, err := s.getScopedCase(ctx, caseID, scope)
	if err != nil {
		return nil, nil, err
	}
	if current.Status == platformdomain.CaseStatusClosed {
		return nil, nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "案件已结案")
	}
	outcome := strings.TrimSpace(input.Outcome)
	switch outcome {
	case platformdomain.CaseOutcomeViolated, platformdomain.CaseOutcomeRectified, platformdomain.CaseOutcomeDismissed:
	default:
		return nil, nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "结案结论只能是违规成立、整改完成或不成立")
	}
	note := strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(note) < 4 {
		return nil, nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "结案说明不能少于 4 个字")
	}
	var strike *platformdomain.Strike
	policy := s.Policy().Strike
	points := 0
	if outcome == platformdomain.CaseOutcomeViolated {
		points = policy.Points.For(current.Severity)
	}
	if input.StrikePoints != nil {
		points = *input.StrikePoints
	}
	if points < 0 || points > 100 {
		return nil, nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "记分只能在 0 到 100 之间")
	}
	if points > 0 && outcome == platformdomain.CaseOutcomeDismissed {
		return nil, nil, apperrors.New(errCodeGovStrikeInvalid, http.StatusBadRequest, "违规不成立的案件不能记分")
	}
	if points > 0 {
		strike = &platformdomain.Strike{
			Points: points, Category: current.Category, Severity: current.Severity,
			Reason: current.Title, ExpiresAt: timeutil.NowUTC().Add(time.Duration(policy.ValidityDays) * 24 * time.Hour),
			CreatedByAdminID: govAdminID(actor.AdminID), CreatedByName: actor.AdminName,
		}
	}
	saved, savedStrike, err := s.pg.CloseGovernanceCase(ctx, caseID, outcome, note, strike, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, nil, err
	}
	if saved == nil {
		return nil, nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "案件已结案")
	}
	content := note
	if savedStrike != nil {
		content = fmt.Sprintf("%s\n本案记 %d 分，%s 到期。", note, savedStrike.Points,
			savedStrike.ExpiresAt.In(timeutil.DefaultLocation()).Format("2006-01-02"))
	}
	s.notifyApp(ctx, saved.AppID, saved.AppKey, appNotice{
		title:   fmt.Sprintf("平台治理案件「%s」已结案：%s", saved.Title, caseOutcomeName(outcome)),
		content: content, level: notificationdomain.AdminLevelInfo,
		dedupe: fmt.Sprintf("governance:case:closed:%d:%d", saved.ID, saved.UpdatedAt.Unix()),
	})
	return saved, savedStrike, nil
}

// ReopenCase 重新打开已结案件。
func (s *PlatformGovernanceService) ReopenCase(ctx context.Context, caseID int64, reason string, actor platformdomain.Actor, scope []int64) (*platformdomain.Case, error) {
	if _, err := s.getScopedCase(ctx, caseID, scope); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) < 4 {
		return nil, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "重新打开的理由不能少于 4 个字")
	}
	saved, err := s.pg.ReopenGovernanceCase(ctx, caseID, reason, actor.AdminID, actor.AdminName)
	if err != nil {
		return nil, err
	}
	if saved == nil {
		return nil, apperrors.New(errCodeGovCaseState, http.StatusConflict, "只有已结案的案件能重新打开")
	}
	return saved, nil
}

// ListCases 案件分页。
func (s *PlatformGovernanceService) ListCases(ctx context.Context, query platformdomain.CaseQuery, scope []int64) (*platformdomain.CaseListResult, error) {
	query.Page, query.Limit = normalizePaging(query.Page, query.Limit, 20, 100)
	items, total, err := s.pg.ListGovernanceCases(ctx, query, scope)
	if err != nil {
		return nil, err
	}
	return &platformdomain.CaseListResult{Items: items, Page: query.Page, Limit: query.Limit, Total: total, TotalPages: calcPages(total, query.Limit)}, nil
}

// GetCaseDetail 案件详情：时间线、证据与挂在案件下的一切。
func (s *PlatformGovernanceService) GetCaseDetail(ctx context.Context, caseID int64, scope []int64) (*platformdomain.CaseDetail, error) {
	item, err := s.getScopedCase(ctx, caseID, scope)
	if err != nil {
		return nil, err
	}
	events, err := s.pg.ListGovernanceCaseEvents(ctx, caseID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.pg.ListGovernanceEvidence(ctx, []int64{caseID}, false)
	if err != nil {
		return nil, err
	}
	for i := range evidence {
		s.resolveEvidenceAttachment(ctx, &evidence[i])
	}
	actions, _, err := s.pg.ListAppGovernanceActions(ctx, platformdomain.ActionQuery{CaseID: caseID, Page: 1, Limit: 100})
	if err != nil {
		return nil, err
	}
	notices, _, err := s.pg.ListGovernanceNotices(ctx, platformdomain.NoticeQuery{CaseID: caseID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	for i := range notices {
		s.resolveNoticeAttachments(ctx, &notices[i])
	}
	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, item.AppID, 50)
	if err != nil {
		return nil, err
	}
	caseAppeals := make([]platformdomain.Appeal, 0, len(appeals))
	for i := range appeals {
		if appeals[i].CaseID != nil && *appeals[i].CaseID == caseID {
			s.resolveAppealAttachments(ctx, &appeals[i])
			caseAppeals = append(caseAppeals, appeals[i])
		}
	}
	strikes, _, err := s.pg.ListGovernanceStrikes(ctx, platformdomain.StrikeQuery{AppID: item.AppID, Page: 1, Limit: 100}, nil)
	if err != nil {
		return nil, err
	}
	caseStrikes := make([]platformdomain.Strike, 0, 2)
	for _, strike := range strikes {
		if strike.CaseID != nil && *strike.CaseID == caseID {
			caseStrikes = append(caseStrikes, strike)
		}
	}
	schedules, _, err := s.pg.ListGovernanceSchedules(ctx, platformdomain.ScheduleQuery{AppID: item.AppID, Page: 1, Limit: 100}, nil)
	if err != nil {
		return nil, err
	}
	caseSchedules := make([]platformdomain.Schedule, 0, 2)
	for _, schedule := range schedules {
		if schedule.CaseID != nil && *schedule.CaseID == caseID {
			caseSchedules = append(caseSchedules, schedule)
		}
	}
	return &platformdomain.CaseDetail{
		Case: *item, Events: events, Evidence: evidence, Actions: actions, Notices: notices,
		Appeals: caseAppeals, Strikes: caseStrikes, Schedules: caseSchedules,
		SuggestedPoints: s.Policy().Strike.Points.For(item.Severity),
	}, nil
}

func (s *PlatformGovernanceService) getScopedCase(ctx context.Context, caseID int64, scope []int64) (*platformdomain.Case, error) {
	item, err := s.pg.GetGovernanceCase(ctx, caseID)
	if err != nil {
		return nil, err
	}
	if item == nil || !governanceAppInScope(scope, item.AppID) {
		return nil, apperrors.New(errCodeGovCaseNotFound, http.StatusNotFound, "案件不存在")
	}
	return item, nil
}

func validateCaseInput(input platformdomain.CaseInput) (platformdomain.CaseInput, error) {
	out := platformdomain.CaseInput{
		Title: strings.TrimSpace(input.Title), Category: strings.TrimSpace(input.Category),
		Severity: strings.TrimSpace(input.Severity), Summary: strings.TrimSpace(input.Summary),
		PublicSummary: strings.TrimSpace(input.PublicSummary), SignalKey: strings.TrimSpace(input.SignalKey),
		AssignToMe: input.AssignToMe,
	}
	if length := utf8.RuneCountInString(out.Title); length < 2 || length > 200 {
		return out, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "案件标题需要 2 到 200 个字")
	}
	if out.Category == "" {
		out.Category = platformdomain.CategoryOther
	}
	if !platformdomain.ValidCategory(out.Category) {
		return out, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "违规类别无效")
	}
	if out.Severity == "" {
		out.Severity = platformdomain.SeverityMedium
	}
	if !platformdomain.ValidSeverity(out.Severity) {
		return out, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "严重度无效")
	}
	if utf8.RuneCountInString(out.Summary) > 20000 || utf8.RuneCountInString(out.PublicSummary) > 4000 {
		return out, apperrors.New(errCodeGovCaseInvalid, http.StatusBadRequest, "案情说明过长")
	}
	return out, nil
}

func formatMetricsEvidence(m platformdomain.AppMetrics) string {
	return fmt.Sprintf("用户 %d（封禁或停用 %d）\n今日注册 %d，前 7 天共 %d\n今日登录成功 %d、失败 %d\n近 30 天已支付订单 %d、退款 %d",
		m.TotalUsers, m.BannedUsers, m.NewUsersToday, m.NewUsersPrev7, m.LoginSuccessToday, m.LoginFailureToday,
		m.PaidOrders30d, m.RefundedOrders30d)
}

func caseOutcomeName(outcome string) string {
	switch outcome {
	case platformdomain.CaseOutcomeViolated:
		return "违规成立"
	case platformdomain.CaseOutcomeRectified:
		return "整改完成"
	case platformdomain.CaseOutcomeDismissed:
		return "不成立"
	default:
		return outcome
	}
}

func signalName(kind string) string {
	for _, item := range platformdomain.SignalCatalog() {
		if item.Key == kind {
			return item.Name
		}
	}
	return kind
}
