package service

import (
	"strings"
	"testing"
	"time"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 新功能提议在提议页单独处理的集成测试：真实 Postgres。
//
// 走一遍「反馈台的列表、统计、按应用计数不含提议 → 处理人直接定为待做（投票就此结束）→ 定为未通过（工单不采纳、
// 理由发给提议人）→ 改回投票中（重开、重新开放七天）→ 定为已上线（工单已解决、说明发给提议人）→
// 已上线的改为已结束 → 普通反馈不能定阶段」，每一步核对 SQL 判定的阶段与 Go 判定一致。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestFeedbackProposalPhaseIntegration
func TestFeedbackProposalPhaseIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(33100)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'proposal-phase-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	svc := NewTicketService(zap.NewNop(), pg, nil, nil, NewStorageService(zap.NewNop(), pg, nil, "test"))
	sess := &authdomain.Session{UserID: insertTestUser(t, ctx, pool, appID, "ph-a", "0"), AppID: appID, Account: "ph-a"}
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ('ph-admin', 'x', '产品经理', TRUE) RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	admin := &admindomain.AccessContext{Session: admindomain.Session{AdminID: adminID, Account: "ph-admin", IsSuperAdmin: true}}

	categories, err := svc.FeedbackCategories(ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	var bug, feature FeedbackCategory
	for _, item := range categories {
		switch item.Key {
		case "feedback_bug":
			bug = item
		case "feedback_feature":
			feature = item
		}
	}
	// 开着排队：普通反馈入队，提议不入队
	if _, err := svc.SaveTicketQueuePolicy(ctx, admin, ticketdomain.QueuePolicy{AppID: appID, Enabled: true, Kinds: []string{"feedback"}}); err != nil {
		t.Fatal(err)
	}
	proposal, err := svc.CreateFeedback(ctx, sess, FeedbackCreateInput{CategoryID: feature.ID, Title: "倒数日", Content: "加一个倒数日"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := svc.CreateFeedback(ctx, sess, FeedbackCreateInput{CategoryID: bug.ID, Title: "闪退", Content: "打开就闪退"})
	if err != nil {
		t.Fatal(err)
	}
	id := proposal.ID
	var proposalQueued bool
	if err := pool.QueryRow(ctx, `SELECT queued_at IS NOT NULL FROM tickets WHERE id = $1`, id).Scan(&proposalQueued); err != nil || proposalQueued {
		t.Fatalf("提议不应入队：queued=%v %v", proposalQueued, err)
	}
	// 早先入过队的提议（排队上线前提交的）也不算在队列里
	if _, err := pool.Exec(ctx, `UPDATE tickets SET queued_at = created_at WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	queue, err := svc.TicketQueue(ctx, admin, appID, ticketdomain.KindFeedback, 20)
	if err != nil {
		t.Fatal(err)
	}
	if queue.Length != 1 || len(queue.Items) != 1 || queue.Items[0].ID != plain.ID {
		t.Fatalf("队列里只应有普通反馈，得到 length=%d items=%d", queue.Length, len(queue.Items))
	}

	// ── 反馈台不含提议 ──
	desk, err := svc.List(ctx, admin, ticketdomain.ListQuery{AppID: ptrInt64(appID), Kind: ticketdomain.KindFeedback, ExcludeProposals: true})
	if err != nil {
		t.Fatal(err)
	}
	if desk.Total != 1 || desk.Items[0].ID != plain.ID {
		t.Fatalf("反馈台只应看到普通反馈，得到 total=%d", desk.Total)
	}
	everything, err := svc.List(ctx, admin, ticketdomain.ListQuery{AppID: ptrInt64(appID), Kind: ticketdomain.KindFeedback})
	if err != nil || everything.Total != 2 {
		t.Fatalf("不排除时两条都在，得到 %v / %v", everything, err)
	}
	if stats, err := svc.Stats(ctx, admin, ptrInt64(appID), ticketdomain.KindFeedback, true); err != nil || stats.Total != 1 || stats.Open != 1 {
		t.Fatalf("反馈台统计不含提议，得到 %+v / %v", stats, err)
	}
	if stats, err := svc.Stats(ctx, admin, ptrInt64(appID), ticketdomain.KindFeedback, false); err != nil || stats.Total != 2 {
		t.Fatalf("不排除时统计两条，得到 %+v / %v", stats, err)
	}
	summaries, err := svc.AppSummaries(ctx, admin, ticketdomain.KindFeedback, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range summaries {
		if item.AppID == appID && (item.Total != 1 || item.Active != 1) {
			t.Fatalf("应用栏计数不含提议，得到 %+v", item)
		}
	}

	// phaseOf 读详情，同时核对库里与 Go 判定一致
	phaseOf := func(label string) *ticketdomain.Ticket {
		t.Helper()
		item, err := svc.Detail(ctx, admin, id, "")
		if err != nil {
			t.Fatal(err)
		}
		if item.Proposal == nil {
			t.Fatalf("%s：详情应带提议区块", label)
		}
		rows, _, _, err := pg.ListAdminProposals(ctx, ticketdomain.ProposalAdminQuery{AppID: ptrInt64(appID), Page: 1, Limit: 20}, ticketdomain.Scope{All: true}, timeNow())
		if err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			if rows[i].Ticket.ID == id && rows[i].SQLPhase != item.Proposal.Phase {
				t.Fatalf("%s：库里判定 %s，Go 判定 %s", label, rows[i].SQLPhase, item.Proposal.Phase)
			}
		}
		return item
	}
	set := func(phase, note string) *ticketdomain.Ticket {
		t.Helper()
		if err := svc.SetProposalPhase(ctx, admin, id, ticketdomain.ProposalPhaseCommand{Phase: phase, Note: note}); err != nil {
			t.Fatalf("改为 %s：%v", phase, err)
		}
		return phaseOf(phase)
	}
	lastMessage := func() string {
		t.Helper()
		messages, err := pg.ListTicketMessages(ctx, id, false, false)
		if err != nil || len(messages) == 0 {
			t.Fatalf("读消息：%v", err)
		}
		return messages[len(messages)-1].Content
	}
	if item := phaseOf("初始"); item.Proposal.Phase != ticketdomain.ProposalVoting || item.Proposal.Decided {
		t.Fatalf("新提议应在投票中，得到 %+v", item.Proposal)
	}
	if _, err := svc.ChangeStatus(ctx, admin, id, ticketdomain.StatusCommand{Status: ticketdomain.StatusResolved}); errCode(err) != 40974 {
		t.Fatalf("通用状态接口应拒绝提议：%v", err)
	}
	for _, status := range []string{ticketdomain.StatusPending, ticketdomain.StatusResolved} {
		if _, err := svc.ReplyByAdmin(ctx, admin, ticketdomain.ReplyCommand{TicketID: id, Content: "测试", NextStatus: status}); errCode(err) != 40974 {
			t.Fatalf("回复附带 %s 应在写消息前拒绝：%v", status, err)
		}
	}
	if lastMessage() == "测试" {
		t.Fatal("拒绝改状态后仍写入了回复")
	}
	if result, err := svc.Bulk(ctx, admin, ticketdomain.BulkCommand{IDs: []int64{id, plain.ID}, Action: "close"}); err != nil ||
		result.Succeeded != 1 || len(result.Failed) != 1 || result.Failed[0].ID != id {
		t.Fatalf("批量关闭应只处理普通反馈：%+v %v", result, err)
	}

	// ── 投票期内直接定为待做：投票就此结束，工单状态不动 ──
	item := set(ticketdomain.ProposalPlanned, "")
	if item.Proposal.Phase != ticketdomain.ProposalPlanned || !item.Proposal.Decided || item.Status != ticketdomain.StatusOpen ||
		item.Proposal.VotingEndsAt.After(timeNow()) {
		t.Fatalf("定为待做后应结束投票、工单不动，得到 status=%s %+v", item.Status, item.Proposal)
	}
	if _, err := svc.VoteProposal(ctx, sess, id, "unwant"); errCode(err) != errCodeProposalVotingClosed {
		t.Fatalf("定为待做后投票应得到 40986，得到 %v", err)
	}

	// ── 定为未通过：工单不采纳，理由发给提议人，不再公开 ──
	item = set(ticketdomain.ProposalDeclined, "和现有功能重复")
	if item.Proposal.Phase != ticketdomain.ProposalDeclined || !item.Proposal.Decided || item.Status != ticketdomain.StatusRejected || item.Proposal.Public {
		t.Fatalf("定为未通过后工单应不采纳且不公开，得到 status=%s %+v", item.Status, item.Proposal)
	}
	// 未通过理由随阶段事件保留。
	if events, err := pg.ListTicketEvents(ctx, id); err != nil || !hasEventSummary(events, "和现有功能重复") {
		t.Fatalf("未通过理由应记在阶段变化里：%v", err)
	}

	// ── 改回投票中：工单重开，投票重新开放七天 ──
	item = set(ticketdomain.ProposalVoting, "")
	if item.Proposal.Phase != ticketdomain.ProposalVoting || item.Proposal.Decided || item.Status != ticketdomain.StatusProcessing ||
		item.Proposal.VotingEndsAt.Before(timeNow().Add(ticketdomain.ProposalVotingPeriod-time.Minute)) {
		t.Fatalf("改回投票中应重开并重新开放七天，得到 status=%s %+v", item.Status, item.Proposal)
	}
	if _, err := svc.VoteProposal(ctx, sess, id, "want"); err != nil {
		t.Fatalf("重新开放后应能投票，得到 %v", err)
	}

	// ── 定为已上线：工单已解决，说明发给提议人 ──
	item = set(ticketdomain.ProposalDone, "已在 1.2.0 上线")
	if item.Proposal.Phase != ticketdomain.ProposalDone || item.Status != ticketdomain.StatusResolved || !item.Proposal.Public {
		t.Fatalf("定为已上线后工单应已解决并公开，得到 status=%s %+v", item.Status, item.Proposal)
	}
	if !strings.Contains(lastMessage(), "已在 1.2.0 上线") {
		t.Fatalf("解决说明应发给提议人，最后一条消息是 %q", lastMessage())
	}
	if _, err := svc.ReplyFeedback(ctx, sess, id, FeedbackReplyInput{Content: "谢谢"}); err != nil {
		t.Fatal(err)
	}
	if item := phaseOf("提议人追加回复"); item.Proposal.Phase != ticketdomain.ProposalDone {
		t.Fatal("提议人回复改变了已上线阶段")
	}

	event := svc.buildTicketEvent(ctx, item, ticketEventResolved, ticketActor{}, map[string]any{"solution": "已在 1.2.0 上线"})
	if !strings.Contains(event.UserTitle, "已上线") || !strings.Contains(event.UserSummary, "1.2.0") ||
		event.Vars["Status"] != "done" || !strings.Contains(event.Link, "tab=proposals") {
		t.Fatalf("提议通知应带阶段、说明和对应链接：%+v", event)
	}

	// ── 已上线改为已结束时直接清除解决时间 ──
	item = set(ticketdomain.ProposalClosed, "")
	if item.Proposal.Phase != ticketdomain.ProposalClosed || item.Status != ticketdomain.StatusClosed || item.ResolvedAt != nil {
		t.Fatalf("已上线改为已结束应关闭且清掉解决时间，得到 status=%s resolvedAt=%v %+v", item.Status, item.ResolvedAt, item.Proposal)
	}

	// ── 时间线记了阶段变化 ──
	events, err := pg.ListTicketEvents(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	phaseEvents := 0
	for _, event := range events {
		if event.Event == ticketdomain.EventStatusChanged || event.Event == ticketdomain.EventReopened {
			t.Fatalf("改阶段时出现工单状态事件：%+v", event)
		}
		if event.Event == ticketdomain.EventProposalPhase {
			phaseEvents++
		}
	}
	if phaseEvents != 5 {
		t.Fatalf("五次改阶段应记五条时间线，得到 %d", phaseEvents)
	}
	if item := set(ticketdomain.ProposalDone, "恢复上线"); item.Locked || item.ClosedAt != nil || item.Proposal.Phase != ticketdomain.ProposalDone {
		t.Fatalf("已结束改回已上线后应解除关闭标记：%+v", item)
	}
	if item := set(ticketdomain.ProposalDone, "恢复上线"); len(item.Events) != len(events)+1 {
		t.Fatal("重复提交相同阶段产生了额外事件")
	}

	// ── 普通反馈不能定阶段；阶段名不对拒绝 ──
	if err := svc.SetProposalPhase(ctx, admin, plain.ID, ticketdomain.ProposalPhaseCommand{Phase: ticketdomain.ProposalPlanned}); errCode(err) != errCodeProposalNotFound {
		t.Fatalf("普通反馈定阶段应得到 40480，得到 %v", err)
	}
	if err := svc.SetProposalPhase(ctx, admin, id, ticketdomain.ProposalPhaseCommand{Phase: "shipped"}); errCode(err) != 40000 {
		t.Fatalf("未知阶段应得到 40000，得到 %v", err)
	}
}

func hasEventSummary(events []ticketdomain.Event, text string) bool {
	for _, event := range events {
		if event.Event == ticketdomain.EventProposalPhase && strings.Contains(event.Summary, text) {
			return true
		}
	}
	return false
}

func TestProposalTimeline(t *testing.T) {
	actor := int64(8)
	events := []ticketdomain.Event{
		{Event: ticketdomain.EventStatusChanged, ActorID: &actor, ToValue: "resolved", Summary: "状态 待受理 → 已解决"},
		{Event: ticketdomain.EventProposalPhase, ActorID: &actor, Summary: "提议阶段 投票中 → 已上线"},
		{Event: ticketdomain.EventReopened, ActorID: &actor, ToValue: "processing", Summary: "状态 已解决 → 处理中"},
		{Event: ticketdomain.EventStatusChanged, ActorID: &actor, ToValue: "closed", Summary: "状态 处理中 → 已关闭：原因：重复"},
		{Event: ticketdomain.EventProposalPhase, ActorID: &actor, Summary: "提议阶段 已上线 → 已结束"},
		{Event: ticketdomain.EventReplied, Summary: "回复"},
	}
	for range 2 {
		got := proposalTimeline(events)
		if len(got) != 3 || got[0].Summary != "提议阶段 投票中 → 已上线" ||
			got[1].Summary != "提议阶段 已上线 → 已结束：原因：重复" || got[2].Summary != "回复" {
			t.Fatalf("历史阶段记录或说明有误：%+v", got)
		}
	}
}
