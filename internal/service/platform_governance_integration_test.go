package service

import (
	"testing"
	"time"

	platformdomain "aegis/internal/domain/platform"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 平台治理第二期的端到端集成测试：真实 Postgres，跑全部迁移，再走一遍
// 「立案取证 → 整改通知（答复、退回、逾期自动升级）→ 应用侧治理中心 → 申诉多轮（受理、要求补充、补充、
// 部分通过）→ 再申诉被驳回 → 复审（初审人不能复审、另一人通过即解除）→ 结案记分 / 手动记分 / 撤销 →
// 计划治理到点执行与取消 → 关注与标签筛选 → 异常信号一键立案 → 总览与导出 → 人工解除时申诉随之结案」。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55461/postgres go test ./internal/service -run TestPlatformGovernanceIntegration
func TestPlatformGovernanceIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	svc := NewPlatformGovernanceService(zap.NewNop(), pg, nil)
	if err := svc.Initialize(ctx); err != nil {
		t.Fatal(err)
	}

	const appA, appB = int64(20500), int64(20501)
	for _, app := range []struct {
		id   int64
		name string
	}{{appA, "gov-a"}, {appB, "gov-b"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name, app_key) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, app.id, app.name, app.name+"-key"); err != nil {
			t.Fatal(err)
		}
	}
	newAdmin := func(account, name string, super bool) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ($1, 'x', $2, $3) RETURNING id`, account, name, super).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	reviewer1 := platformdomain.Actor{AdminID: newAdmin("gov-r1", "审核甲", true), AdminName: "审核甲", IsSuperAdmin: true, CanDanger: true}
	reviewer2 := platformdomain.Actor{AdminID: newAdmin("gov-r2", "审核乙", false), AdminName: "审核乙", CanDanger: true}
	appAdmin := newAdmin("gov-app", "应用管理员", false)
	if _, err := pool.Exec(ctx, `INSERT INTO admin_assignments (admin_id, role_key, appid) VALUES ($1, 'app_operator', $2)`, appAdmin, appA); err != nil {
		t.Fatal(err)
	}

	policy := platformdomain.DefaultPolicy()
	policy.Appeal.MaxPerEpisode = 2
	policy.Appeal.CooldownHours = 0
	policy.Appeal.SLAHours = 1
	if _, err := svc.SavePolicy(ctx, policy, reviewer1); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.GetPolicy(ctx); err != nil || got.Appeal.MaxPerEpisode != 2 || got.Meta == nil {
		t.Fatalf("策略应落库并带修改记录，得到 %+v %v", got, err)
	}

	// ── 立案取证 ──
	c, err := svc.CreateCase(ctx, appA, platformdomain.CaseInput{
		Title: "批量注册与刷量", Category: platformdomain.CategorySpam, Severity: platformdomain.SeverityMedium,
		Summary: "内部：同一网段大量注册", PublicSummary: "近期存在批量注册行为", AssignToMe: true,
	}, reviewer1)
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != platformdomain.CaseStatusOpen || c.AssigneeName != "审核甲" || c.MetricsSnapshot == nil {
		t.Fatalf("立案后应为调查中、由自己承办并带指标快照，得到 %+v", c)
	}
	if _, err := svc.AddEvidence(ctx, c.ID, platformdomain.EvidenceInput{Kind: "text", Title: "注册日志", Content: "同一 /24 网段 3 小时注册 800 个", VisibleToApp: true}, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddEvidence(ctx, c.ID, platformdomain.EvidenceInput{Kind: "link", URL: "https://internal.example/report/1"}, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddEvidence(ctx, c.ID, platformdomain.EvidenceInput{Kind: "metrics"}, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddEvidence(ctx, c.ID, platformdomain.EvidenceInput{Kind: "link", URL: "javascript:alert(1)"}, reviewer1, nil); err == nil {
		t.Fatal("非 http 链接不能作为证据")
	}
	if _, err := svc.AddCaseNote(ctx, c.ID, "先下整改通知", reviewer1, nil); err != nil {
		t.Fatal(err)
	}

	// ── 整改通知：答复、退回、逾期自动升级 ──
	notice, err := svc.CreateNotice(ctx, appA, platformdomain.NoticeInput{
		CaseID: &c.ID, Title: "清理批量注册账号", DeadlineDays: 3,
		Items:      []string{"清理异常账号", "接入注册验证码"},
		Escalation: &platformdomain.NoticeEscalation{Action: platformdomain.ActionFreeze, DurationSeconds: 86400},
	}, reviewer1)
	if err != nil {
		t.Fatal(err)
	}
	if detail, _ := svc.GetCaseDetail(ctx, c.ID, nil); detail.Case.Status != platformdomain.CaseStatusRectifying || len(detail.Evidence) != 3 {
		t.Fatalf("下发整改后案件应为整改中且有 3 条证据，得到 %+v", detail.Case)
	}
	first, second := notice.Items[0].ID, notice.Items[1].ID
	resp, err := svc.RespondNotice(ctx, appA, notice.ID, platformdomain.NoticeResponseInput{Items: []platformdomain.NoticeItemResponse{{ID: first, Response: "已清理 800 个"}}}, appAdmin, "应用管理员")
	if err != nil || resp.Status != platformdomain.NoticeStatusOpen {
		t.Fatalf("只答复一条时仍待整改，得到 %+v %v", resp, err)
	}
	if _, err := svc.RespondNotice(ctx, appB, notice.ID, platformdomain.NoticeResponseInput{Items: []platformdomain.NoticeItemResponse{{ID: second, Response: "别的应用"}}}, appAdmin, "x"); err == nil {
		t.Fatal("别的应用不能答复这份通知")
	}
	resp, err = svc.RespondNotice(ctx, appA, notice.ID, platformdomain.NoticeResponseInput{Items: []platformdomain.NoticeItemResponse{{ID: second, Response: "已接入"}}}, appAdmin, "应用管理员")
	if err != nil || resp.Status != platformdomain.NoticeStatusSubmitted {
		t.Fatalf("全部答复后待验收，得到 %+v %v", resp, err)
	}
	reviewed, err := svc.ReviewNotice(ctx, notice.ID, platformdomain.NoticeReviewInput{Items: []platformdomain.NoticeItemReview{
		{ID: first, Decision: "accepted"}, {ID: second, Decision: "rejected", Note: "验证码未生效"},
	}}, reviewer1, nil)
	if err != nil || reviewed.Status != platformdomain.NoticeStatusOpen {
		t.Fatalf("有退回条目时回到待整改，得到 %+v %v", reviewed, err)
	}
	// 让它到期：逾期巡检按通知预设冻结
	if _, err := pool.Exec(ctx, `UPDATE app_governance_notices SET deadline_at = NOW() - INTERVAL '1 minute' WHERE id = $1`, notice.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.RunDueNotices(ctx); err != nil || n != 1 {
		t.Fatalf("应处理 1 份逾期通知，得到 %d %v", n, err)
	}
	gov, _ := svc.Get(ctx, appA)
	if gov.State != platformdomain.StateFrozen || gov.CaseID == nil || *gov.CaseID != c.ID || gov.EndAt == nil {
		t.Fatalf("逾期应自动冻结并挂在案件上，得到 %+v", gov)
	}
	if d := svc.Decide(appA, platformdomain.CapabilityLogin); d.Allowed {
		t.Fatal("冻结后内存判定应立即生效")
	}
	if n, _ := svc.RunDueNotices(ctx); n != 0 {
		t.Fatal("同一份通知不能被升级两次")
	}
	escalated, _ := svc.GetNotice(ctx, notice.ID, nil)
	if escalated.Status != platformdomain.NoticeStatusEscalated || escalated.EscalatedActionID == nil {
		t.Fatalf("通知应标为已升级，得到 %+v", escalated)
	}

	// ── 应用侧治理中心：只有对外信息 ──
	center, err := svc.AppCenter(ctx, appA)
	if err != nil {
		t.Fatal(err)
	}
	if len(center.Cases) != 1 || len(center.Cases[0].Evidence) != 1 || center.Cases[0].PublicSummary == "" {
		t.Fatalf("应用只能看到对外说明与标为可见的证据，得到 %+v", center.Cases)
	}
	for _, item := range center.History {
		if item.Note != "" || item.OperatorIP != "" || item.OperatorAdminID != nil {
			t.Fatalf("应用侧流水不能带内部信息，得到 %+v", item)
		}
	}
	if !center.Eligibility.CanSubmit || center.Eligibility.Remaining != 2 {
		t.Fatalf("被冻结后可以申诉，剩 2 次，得到 %+v", center.Eligibility)
	}

	// ── 申诉：受理 → 要求补充 → 补充 → 部分通过 ──
	appeal, err := svc.SubmitAppeal(ctx, appA, platformdomain.AppealCreateInput{Content: "我们已经完成了全部清理，请复核"}, appAdmin, "应用管理员")
	if err != nil {
		t.Fatal(err)
	}
	if appeal.DueAt == nil || appeal.CaseID == nil || *appeal.CaseID != c.ID || appeal.MessageCount != 1 {
		t.Fatalf("申诉应带处理时限、挂上案件、陈述进对话，得到 %+v", appeal)
	}
	if _, err := svc.SubmitAppeal(ctx, appA, platformdomain.AppealCreateInput{Content: "再交一份试试看能不能"}, appAdmin, "应用管理员"); errCode(err) != errCodeGovAppealPending {
		t.Fatalf("已有进行中的申诉时不能再交，得到 %v", err)
	}
	if _, err := svc.ClaimAppeal(ctx, appeal.ID, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ClaimAppeal(ctx, appeal.ID, reviewer2, nil); errCode(err) != errCodeGovAppealState {
		t.Fatalf("已被他人受理不能抢，得到 %v", err)
	}
	_, afterRequest, err := svc.AddPlatformAppealMessage(ctx, appeal.ID, platformdomain.AppealMessageInput{Content: "请提供清理名单", RequestInfo: true}, reviewer1, nil)
	if err != nil || afterRequest.Status != platformdomain.AppealStatusNeedInfo || afterRequest.DueAt != nil {
		t.Fatalf("要求补充后待补充、计时暂停，得到 %+v %v", afterRequest, err)
	}
	if _, _, err := svc.AddPlatformAppealMessage(ctx, appeal.ID, platformdomain.AppealMessageInput{Content: "内部：名单要和风控核对", Internal: true}, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	_, afterSupply, err := svc.AddAppAppealMessage(ctx, appA, appeal.ID, platformdomain.AppealMessageInput{Content: "名单见附件说明"}, appAdmin, "应用管理员")
	if err != nil || afterSupply.Status != platformdomain.AppealStatusReviewing || afterSupply.DueAt == nil {
		t.Fatalf("补充后回到审理中并重新计时，得到 %+v %v", afterSupply, err)
	}
	appView, err := svc.GetAppAppealDetail(ctx, appA, appeal.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range appView.Messages {
		if m.Internal {
			t.Fatal("应用侧对话不能出现内部备注")
		}
		if m.Side == platformdomain.MessageSidePlatform && m.AuthorName != "平台" {
			t.Fatalf("平台一方在应用侧显示为「平台」，得到 %q", m.AuthorName)
		}
	}
	partialEnd := time.Now().Add(6 * time.Hour)
	decided, err := svc.ReviewAppeal(ctx, appeal.ID, platformdomain.AppealReviewInput{
		Decision: "partial", Note: "整改基本到位，先恢复登录与接口",
		Partial: &platformdomain.PartialRelief{State: platformdomain.StateRestricted, Restrictions: &platformdomain.Restrictions{BlockRegister: true}, EndAt: &partialEnd},
	}, reviewer1, nil)
	if err != nil || decided.Status != platformdomain.AppealStatusPartial || decided.Decision == nil {
		t.Fatalf("部分通过应落库减轻措施，得到 %+v %v", decided, err)
	}
	gov, _ = svc.Get(ctx, appA)
	if gov.State != platformdomain.StateRestricted || gov.Restrictions.BlockLogin || !gov.Restrictions.BlockRegister {
		t.Fatalf("部分通过后应只限制注册，得到 %+v", gov)
	}

	// ── 再申诉被驳回 → 次数用完 → 复审 ──
	second2, err := svc.SubmitAppeal(ctx, appA, platformdomain.AppealCreateInput{Content: "注册验证码也已经接入，请全部解除"}, appAdmin, "应用管理员")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReviewAppeal(ctx, second2.ID, platformdomain.AppealReviewInput{Decision: "rejected", Note: "验证码仍可绕过"}, reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	elig, _ := svc.AppealEligibility(ctx, appA)
	if elig.CanSubmit || elig.BlockedReason != platformdomain.AppealBlockLimit || !elig.CanEscalate || *elig.EscalateAppealID != second2.ID {
		t.Fatalf("两次用完后只能申请复审，得到 %+v", elig)
	}
	level2, err := svc.EscalateAppeal(ctx, appA, second2.ID, platformdomain.AppealCreateInput{Content: "请换一位审核人复核验证码情况"}, appAdmin, "应用管理员")
	if err != nil || level2.Level != 2 {
		t.Fatalf("应能申请复审，得到 %+v %v", level2, err)
	}
	if _, err := svc.EscalateAppeal(ctx, appA, second2.ID, platformdomain.AppealCreateInput{Content: "重复申请复审看看会不会"}, appAdmin, "应用管理员"); err == nil {
		t.Fatal("同一份初审只能复审一次")
	}
	if _, err := svc.ReviewAppeal(ctx, level2.ID, platformdomain.AppealReviewInput{Decision: "approved"}, reviewer1, nil); errCode(err) != errCodeGovEscalateDenied {
		t.Fatalf("初审裁决人不能复审，得到 %v", err)
	}
	if _, err := svc.ReviewAppeal(ctx, level2.ID, platformdomain.AppealReviewInput{Decision: "approved", Note: "复核确认已修复"}, reviewer2, nil); err != nil {
		t.Fatal(err)
	}
	gov, _ = svc.Get(ctx, appA)
	if !gov.IsActive() || svc.Snapshot(appA) != nil {
		t.Fatalf("复审通过即解除，得到 %+v", gov)
	}

	// ── 结案记分、手动记分、撤销 ──
	closed, strike, err := svc.CloseCase(ctx, c.ID, platformdomain.CaseCloseInput{Outcome: "violated", Note: "批量注册属实，已整改"}, reviewer1, nil)
	if err != nil || closed.Status != platformdomain.CaseStatusClosed || strike == nil || strike.Points != policy.Strike.Points.Medium {
		t.Fatalf("违规成立按严重度记分，得到 %+v %+v %v", closed, strike, err)
	}
	manual, err := svc.CreateStrike(ctx, appA, platformdomain.StrikeInput{Points: 15, Reason: "接口滥用超量调用"}, reviewer1)
	if err != nil {
		t.Fatal(err)
	}
	credit, _ := svc.Credit(ctx, appA)
	if credit.Score != 75 || credit.Recommendation != platformdomain.StateRestricted {
		t.Fatalf("记 25 分后信用 75、建议部分受限，得到 %+v", credit)
	}
	if _, err := svc.RevokeStrike(ctx, manual.ID, "误记，撤销", reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	if credit, _ = svc.Credit(ctx, appA); credit.Score != 90 {
		t.Fatalf("撤销后信用 90，得到 %+v", credit)
	}
	if _, err := svc.ReopenCase(ctx, c.ID, "发现新的批量注册", reviewer1, nil); err != nil {
		t.Fatal(err)
	}
	detail, _ := svc.GetCaseDetail(ctx, c.ID, nil)
	if detail.Case.Status != platformdomain.CaseStatusOpen || len(detail.Actions) < 2 || len(detail.Appeals) != 3 || len(detail.Strikes) != 1 || len(detail.Events) < 10 {
		t.Fatalf("案件详情应串起动作、申诉、记分与时间线，得到 状态 %s 动作 %d 申诉 %d 记分 %d 事件 %d",
			detail.Case.Status, len(detail.Actions), len(detail.Appeals), len(detail.Strikes), len(detail.Events))
	}

	// ── 计划治理 ──
	sched, err := svc.CreateSchedule(ctx, appA, platformdomain.ScheduleInput{
		ExecuteAt: time.Now().Add(10 * time.Minute),
		Action:    platformdomain.ActionInput{Action: platformdomain.ActionFreeze, Reason: "迁移窗口到期冻结", DurationSeconds: 3600},
	}, reviewer2)
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateSchedule(ctx, appA, platformdomain.ScheduleInput{
		ExecuteAt: time.Now().Add(20 * time.Minute),
		Action:    platformdomain.ActionInput{Action: platformdomain.ActionSuspend, Reason: "第二阶段停运"},
	}, reviewer2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSchedule(ctx, appA, platformdomain.ScheduleInput{
		ExecuteAt: time.Now().Add(10 * time.Minute),
		Action:    platformdomain.ActionInput{Action: platformdomain.ActionBan, Reason: "没有危险权限的预约"},
	}, platformdomain.Actor{AdminID: appAdmin, AdminName: "x"}); errCode(err) != errCodeGovNeedDangerPerm {
		t.Fatalf("预约封禁同样要危险操作权限，得到 %v", err)
	}
	if _, err := svc.CancelSchedule(ctx, other.ID, "不需要了", reviewer2, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE app_governance_schedules SET execute_at = NOW() - INTERVAL '1 second' WHERE id IN ($1, $2)`, sched.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.RunDueSchedules(ctx); err != nil || n != 1 {
		t.Fatalf("只执行待执行的那一条，得到 %d %v", n, err)
	}
	if gov, _ = svc.Get(ctx, appA); gov.State != platformdomain.StateFrozen || gov.EndAt == nil {
		t.Fatalf("计划到点应冻结一小时，得到 %+v", gov)
	}

	// ── 人工解除时进行中的申诉随之结案 ──
	open, err := svc.SubmitAppeal(ctx, appA, platformdomain.AppealCreateInput{Content: "新一段治理的第一次申诉"}, appAdmin, "应用管理员")
	if err != nil {
		t.Fatalf("新一段治理次数重新计：%v", err)
	}
	if _, _, err := svc.Apply(ctx, appA, platformdomain.ActionInput{Action: platformdomain.ActionRestore}, reviewer1); err != nil {
		t.Fatal(err)
	}
	if got, _ := pg.GetGovernanceAppeal(ctx, open.ID); got.Status != platformdomain.AppealStatusApproved {
		t.Fatalf("解除后申诉应随之结案，得到 %s", got.Status)
	}

	// ── 关注、标签与筛选 ──
	if _, err := svc.UpdateProfile(ctx, appA, platformdomain.ProfileInput{Watched: true, Tags: []string{"注册风险", "重点"}, Note: "持续观察"}, reviewer1); err != nil {
		t.Fatal(err)
	}
	if tags, _ := svc.ListTags(ctx, nil); len(tags) != 2 {
		t.Fatalf("应有 2 个标签，得到 %+v", tags)
	}
	watched, err := svc.Overview(ctx, platformdomain.OverviewQuery{Focus: platformdomain.FocusWatched}, nil)
	if err != nil || watched.Total != 1 || !watched.Items[0].Watched || watched.Items[0].CreditScore != 90 {
		t.Fatalf("关注筛选只有 gov-a，信用 90，得到 %+v %v", watched, err)
	}
	if tagged, _ := svc.Overview(ctx, platformdomain.OverviewQuery{Tag: "重点", SortBy: "credit"}, nil); tagged.Total != 1 {
		t.Fatalf("按标签筛选应命中 gov-a，得到 %d", tagged.Total)
	}
	if low, _ := svc.Overview(ctx, platformdomain.OverviewQuery{Focus: platformdomain.FocusCredit}, nil); low.Total != 0 {
		t.Fatalf("信用 90 不算偏低，得到 %d", low.Total)
	}

	// ── 异常信号一键立案 ──
	for i := 0; i < 60; i++ {
		if _, err := pool.Exec(ctx, `INSERT INTO users (appid, account, enabled) VALUES ($1, $2, TRUE)`, appB, "surge-"+time.Now().Format("150405.000000")+"-"+string(rune('a'+i%26))+string(rune('a'+i/26))); err != nil {
			t.Fatal(err)
		}
	}
	signals, err := svc.Signals(ctx, nil)
	if err != nil || len(signals) != 1 || signals[0].AppID != appB || signals[0].Kind != platformdomain.SignalRegisterSurge {
		t.Fatalf("gov-b 今日注册 60 人应触发注册突增，得到 %+v %v", signals, err)
	}
	signalCase, err := svc.CreateCaseFromSignal(ctx, appB, platformdomain.SignalRegisterSurge, false, reviewer1)
	if err != nil || signalCase.Source != platformdomain.CaseSourceSignal || signalCase.Category != platformdomain.CategorySpam {
		t.Fatalf("信号立案应带来源与类别，得到 %+v %v", signalCase, err)
	}
	if _, err := svc.CreateCaseFromSignal(ctx, appB, platformdomain.SignalRegisterSurge, false, reviewer1); errCode(err) != errCodeGovSignalCaseExists {
		t.Fatalf("同一信号同时只有一件未结案件，得到 %v", err)
	}
	if signals, _ = svc.Signals(ctx, nil); signals[0].CaseID == nil || *signals[0].CaseID != signalCase.ID {
		t.Fatal("信号应指向已立的案件")
	}

	// ── 总览、工作台、导出 ──
	dash, err := svc.Dashboard(ctx, nil, reviewer1.AdminID, "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	if len(dash.Trend) != 30 || dash.Cases.Open < 2 || dash.Watched != 1 || len(dash.Signals) != 1 || dash.Appeals.DecidedLast30d["partial"] != 1 {
		t.Fatalf("总览数字不对：趋势 %d 案件 %+v 关注 %d 信号 %d 申诉 %+v", len(dash.Trend), dash.Cases, dash.Watched, len(dash.Signals), dash.Appeals)
	}
	ws, err := svc.Workspace(ctx, appA)
	if err != nil || ws.App == nil || len(ws.Appeals) != 4 || len(ws.Notices) != 1 || !ws.Profile.Watched {
		t.Fatalf("工作台应取齐应用的全部治理记录，得到 %+v %v", ws, err)
	}
	actions, err := svc.ExportActions(ctx, platformdomain.ActionQuery{AppID: appA, Kind: "relief"})
	if err != nil || len(actions) < 3 {
		t.Fatalf("减轻类流水至少 3 条（部分通过、复审通过、人工解除），得到 %d %v", len(actions), err)
	}
	appeals, err := svc.ExportAppeals(ctx, platformdomain.AppealQuery{AppID: appA}, nil)
	if err != nil || len(appeals) != 4 {
		t.Fatalf("应导出 4 份申诉，得到 %d %v", len(appeals), err)
	}

	// 后台巡检整轮跑一遍不出错（提醒、超时、到期）
	svc.runJobs(ctx)
	if _, err := svc.RunExpiry(ctx); err != nil {
		t.Fatal(err)
	}
}
