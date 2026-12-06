package service

import (
	"context"
	"sort"
	"time"

	platformdomain "aegis/internal/domain/platform"
	"aegis/pkg/timeutil"
)

// ── 治理总览、单应用工作台、应用侧治理中心、异常信号、导出 ──

// governanceExportLimit 一次导出的最多行数。
const governanceExportLimit = 10000

// Dashboard 治理总览。tz 为浏览器时区（趋势按它分日），无效时回落到服务器默认时区。
func (s *PlatformGovernanceService) Dashboard(ctx context.Context, scope []int64, adminID int64, tz string) (*platformdomain.Dashboard, error) {
	if _, err := time.LoadLocation(tz); tz == "" || err != nil {
		tz = timeutil.DefaultLocation().String()
	}
	summary, err := s.pg.GetAppGovernanceSummary(ctx, scope)
	if err != nil {
		return nil, err
	}
	cases, err := s.pg.GovernanceCaseStats(ctx, scope, adminID)
	if err != nil {
		return nil, err
	}
	appeals, err := s.pg.GovernanceAppealStats(ctx, scope, adminID)
	if err != nil {
		return nil, err
	}
	notices, err := s.pg.GovernanceNoticeStats(ctx, scope)
	if err != nil {
		return nil, err
	}
	schedules, _, err := s.pg.ListGovernanceSchedules(ctx, platformdomain.ScheduleQuery{Status: platformdomain.ScheduleStatusPending, Page: 1, Limit: 6}, scope)
	if err != nil {
		return nil, err
	}
	trend, err := s.pg.GovernanceTrend(ctx, scope, 30, tz)
	if err != nil {
		return nil, err
	}
	expiring, err := s.pg.GovernanceExpiring(ctx, scope, 8)
	if err != nil {
		return nil, err
	}
	lowCredit, err := s.pg.GovernanceLowCredit(ctx, scope, 8)
	if err != nil {
		return nil, err
	}
	recent, _, err := s.pg.ListAppGovernanceActions(ctx, platformdomain.ActionQuery{Page: 1, Limit: 8})
	if err != nil {
		return nil, err
	}
	if scope != nil {
		filtered := recent[:0]
		for _, item := range recent {
			if governanceAppInScope(scope, item.AppID) {
				filtered = append(filtered, item)
			}
		}
		recent = filtered
	}
	watched, err := s.pg.CountWatchedGovernanceApps(ctx, scope)
	if err != nil {
		return nil, err
	}
	signals, err := s.Signals(ctx, scope)
	if err != nil {
		return nil, err
	}
	return &platformdomain.Dashboard{
		Summary: *summary, Cases: *cases, Appeals: *appeals, Notices: *notices, Schedules: schedules,
		Trend: trend, Expiring: expiring, LowCredit: lowCredit, Recent: recent, Signals: signals, Watched: watched,
	}, nil
}

// Signals 全站当前的异常信号（critical 在前，同级按比值大的在前）。
func (s *PlatformGovernanceService) Signals(ctx context.Context, scope []int64) ([]platformdomain.Signal, error) {
	metrics, err := s.pg.ListGovernanceAppMetrics(ctx, scope, 0)
	if err != nil {
		return nil, err
	}
	open, err := s.pg.OpenSignalCases(ctx)
	if err != nil {
		return nil, err
	}
	policy := s.Policy().Signals
	out := make([]platformdomain.Signal, 0, 8)
	for _, m := range metrics {
		for _, signal := range platformdomain.EvaluateSignals(m, policy) {
			if id, ok := open[m.AppID][signal.Kind]; ok {
				caseID := id
				signal.CaseID = &caseID
			}
			out = append(out, signal)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Level != out[j].Level {
			return out[i].Level == platformdomain.SignalLevelCritical
		}
		return out[i].Value/out[i].Threshold > out[j].Value/out[j].Threshold
	})
	return out, nil
}

func (s *PlatformGovernanceService) appSignals(ctx context.Context, appID int64) ([]platformdomain.Signal, error) {
	metrics, err := s.pg.ListGovernanceAppMetrics(ctx, nil, appID)
	if err != nil {
		return nil, err
	}
	if len(metrics) == 0 {
		return []platformdomain.Signal{}, nil
	}
	signals := platformdomain.EvaluateSignals(metrics[0], s.Policy().Signals)
	open, err := s.pg.OpenSignalCases(ctx)
	if err != nil {
		return nil, err
	}
	for i := range signals {
		if id, ok := open[appID][signals[i].Kind]; ok {
			caseID := id
			signals[i].CaseID = &caseID
		}
	}
	return signals, nil
}

// Workspace 平台侧单个应用的治理工作台。
func (s *PlatformGovernanceService) Workspace(ctx context.Context, appID int64) (*platformdomain.Workspace, error) {
	governance, err := s.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	overview, _, err := s.pg.ListAppGovernanceOverview(ctx, platformdomain.OverviewQuery{Page: 1, Limit: 1}, []int64{appID})
	if err != nil {
		return nil, err
	}
	var app *platformdomain.AppOverviewItem
	if len(overview) > 0 {
		app = &overview[0]
	}
	profile, err := s.pg.GetGovernanceProfile(ctx, appID)
	if err != nil {
		return nil, err
	}
	strikes, _, err := s.pg.ListGovernanceStrikes(ctx, platformdomain.StrikeQuery{AppID: appID, Page: 1, Limit: 100}, nil)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	credit := platformdomain.ComputeCredit(strikes, s.Policy().Strike.Thresholds, now)
	cases, _, err := s.pg.ListGovernanceCases(ctx, platformdomain.CaseQuery{AppID: appID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	notices, _, err := s.pg.ListGovernanceNotices(ctx, platformdomain.NoticeQuery{AppID: appID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	for i := range notices {
		s.resolveNoticeAttachments(ctx, &notices[i])
	}
	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, appID, 50)
	if err != nil {
		return nil, err
	}
	for i := range appeals {
		s.resolveAppealAttachments(ctx, &appeals[i])
	}
	schedules, _, err := s.pg.ListGovernanceSchedules(ctx, platformdomain.ScheduleQuery{AppID: appID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	actions, _, err := s.pg.ListAppGovernanceActions(ctx, platformdomain.ActionQuery{AppID: appID, Page: 1, Limit: 100})
	if err != nil {
		return nil, err
	}
	signals, err := s.appSignals(ctx, appID)
	if err != nil {
		return nil, err
	}
	eligibility := platformdomain.EvaluateAppealEligibility(s.Policy().Appeal, *governance, appeals, now)
	return &platformdomain.Workspace{
		Governance: *governance, App: app, Profile: *profile, Credit: credit, Strikes: strikes, Cases: cases,
		Notices: notices, Appeals: appeals, Schedules: schedules, Actions: actions, Signals: signals,
		Eligibility: eligibility,
	}, nil
}

// AppCenter 应用侧治理中心：只含对外信息。
func (s *PlatformGovernanceService) AppCenter(ctx context.Context, appID int64) (*platformdomain.AppCenter, error) {
	governance, err := s.Get(ctx, appID)
	if err != nil {
		return nil, err
	}
	now := timeutil.NowUTC()
	strikes, _, err := s.pg.ListGovernanceStrikes(ctx, platformdomain.StrikeQuery{AppID: appID, Page: 1, Limit: 100}, nil)
	if err != nil {
		return nil, err
	}
	credit := platformdomain.ComputeCredit(strikes, s.Policy().Strike.Thresholds, now)
	publicStrikes := make([]platformdomain.Strike, 0, len(strikes))
	for _, item := range strikes {
		publicStrikes = append(publicStrikes, item.ForApp())
	}

	cases, _, err := s.pg.ListGovernanceCases(ctx, platformdomain.CaseQuery{AppID: appID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	caseIDs := make([]int64, 0, len(cases))
	for _, item := range cases {
		caseIDs = append(caseIDs, item.ID)
	}
	evidence, err := s.pg.ListGovernanceEvidence(ctx, caseIDs, true)
	if err != nil {
		return nil, err
	}
	byCase := map[int64][]platformdomain.Evidence{}
	for i := range evidence {
		s.resolveEvidenceAttachment(ctx, &evidence[i])
		byCase[evidence[i].CaseID] = append(byCase[evidence[i].CaseID], evidence[i])
	}
	publicCases := make([]platformdomain.PublicCase, 0, len(cases))
	for _, item := range cases {
		// 应用只看得到写了对外说明、有可见证据或已经影响到它（处置、整改、记分）的案件；
		// 平台还在内部调查、什么都没对外的案件不出现在应用侧
		visible := item.PublicSummary != "" || len(byCase[item.ID]) > 0 || item.ActionCount > 0 ||
			item.OpenNotices > 0 || item.StrikePoints > 0 || item.Status == platformdomain.CaseStatusRectifying
		if !visible {
			continue
		}
		publicCases = append(publicCases, item.ForApp(byCase[item.ID]))
	}

	notices, _, err := s.pg.ListGovernanceNotices(ctx, platformdomain.NoticeQuery{AppID: appID, Page: 1, Limit: 50}, nil)
	if err != nil {
		return nil, err
	}
	publicNotices := make([]platformdomain.Notice, 0, len(notices))
	for i := range notices {
		s.resolveNoticeAttachments(ctx, &notices[i])
		publicNotices = append(publicNotices, notices[i].ForApp())
	}

	appeals, err := s.pg.ListAppGovernanceAppeals(ctx, appID, 50)
	if err != nil {
		return nil, err
	}
	eligibility := platformdomain.EvaluateAppealEligibility(s.Policy().Appeal, *governance, appeals, now)
	publicAppeals := make([]platformdomain.Appeal, 0, len(appeals))
	var pending *platformdomain.Appeal
	for i := range appeals {
		s.resolveAppealAttachments(ctx, &appeals[i])
		item := appeals[i].ForApp()
		publicAppeals = append(publicAppeals, item)
		if pending == nil && platformdomain.AppealOpen(item.Status) {
			value := item
			pending = &value
		}
	}

	schedules, _, err := s.pg.ListGovernanceSchedules(ctx, platformdomain.ScheduleQuery{AppID: appID, Status: platformdomain.ScheduleStatusPending, Page: 1, Limit: 20}, nil)
	if err != nil {
		return nil, err
	}
	publicSchedules := make([]platformdomain.Schedule, 0, len(schedules))
	for _, item := range schedules {
		// 只告知应用管理员「被通知过」的计划：平台没选择通知的预约属于内部安排
		if !item.Input.NotifyAdmins {
			continue
		}
		publicSchedules = append(publicSchedules, item.ForApp())
	}

	actions, _, err := s.pg.ListAppGovernanceActions(ctx, platformdomain.ActionQuery{AppID: appID, Page: 1, Limit: 50})
	if err != nil {
		return nil, err
	}
	history := make([]platformdomain.ActionRecord, 0, len(actions))
	for _, item := range actions {
		history = append(history, item.ForApp())
	}
	recent := history
	if len(recent) > 10 {
		recent = recent[:10]
	}

	public := *governance
	public.Evidence = nil
	public.OperatorAdminID = nil
	if public.OperatorName != "" {
		public.OperatorName = "平台"
	}
	return &platformdomain.AppCenter{
		Governance: public, Credit: credit, Strikes: publicStrikes, Cases: publicCases, Notices: publicNotices,
		Appeals: publicAppeals, Schedules: publicSchedules, History: history, Eligibility: eligibility,
		RecentActions: recent, PendingAppeal: pending, ServerTime: now,
	}, nil
}

// ExportActions 按筛选导出治理流水。
func (s *PlatformGovernanceService) ExportActions(ctx context.Context, query platformdomain.ActionQuery) ([]platformdomain.ActionRecord, error) {
	query.Page, query.Limit = 1, governanceExportLimit
	items, _, err := s.pg.ListAppGovernanceActions(ctx, query)
	return items, err
}

// ExportAppeals 按筛选导出申诉。
func (s *PlatformGovernanceService) ExportAppeals(ctx context.Context, query platformdomain.AppealQuery, scope []int64) ([]platformdomain.Appeal, error) {
	query.Page, query.Limit = 1, governanceExportLimit
	items, _, err := s.pg.ListGovernanceAppeals(ctx, query, scope)
	return items, err
}
