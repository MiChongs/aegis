package service

import (
	"testing"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 工单排队（000183）：默认关闭（老行为不变）、开启后反馈入队、按会员档位定级（提前量 / 严格分级）、
// 用户侧位置与通道、开通会员后重新定级、置顶、领取下一张（并发安全）、自动派单按容量、出队触发器、
// 队列上限、开启时补队。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55433/postgres go test ./internal/service -run TestTicketQueueIntegration
func TestTicketQueueIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(32500)
	mustExec(t, ctx, pool, `INSERT INTO apps (id, name) VALUES ($1, 'ticket-queue-test') ON CONFLICT DO NOTHING`, appID)
	svc := NewTicketService(zap.NewNop(), pg, nil, nil, nil)

	newAdmin := func(account string, super bool) *admindomain.AccessContext {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ($1, 'x', $1, $2) RETURNING id`, account, super).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return &admindomain.AccessContext{Session: admindomain.Session{AdminID: id, Account: account, DisplayName: account, IsSuperAdmin: super}}
	}
	boss := newAdmin("tq-boss", true)
	agentA := newAdmin("tq-agent-a", false)
	agentB := newAdmin("tq-agent-b", false)

	// 档位：领航者（2 号位）与 SVIP
	var navigator, svip int64
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, '领航者') RETURNING id`, appID).Scan(&navigator); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO vip_tiers (appid, name) VALUES ($1, 'SVIP') RETURNING id`, appID).Scan(&svip); err != nil {
		t.Fatal(err)
	}
	grantTier := func(userID, tierID int64, no string) {
		mustExec(t, ctx, pool, `INSERT INTO vip_transactions (transaction_no, user_id, appid, plan_name, duration_days, pay_channel, expire_after, tier_id)
VALUES ($1, $2, $3, '会员', 30, 'admin', NOW() + INTERVAL '30 days', $4)`, no, userID, appID, tierID)
	}

	var category int64
	if err := pool.QueryRow(ctx, `SELECT id FROM ticket_categories WHERE appid = 0 AND key = 'feedback_bug'`).Scan(&category); err != nil {
		t.Fatal(err)
	}
	plainUser := insertTestUser(t, ctx, pool, appID, "tq-plain", "0")
	svipUser := insertTestUser(t, ctx, pool, appID, "tq-svip", "0")
	navUser := insertTestUser(t, ctx, pool, appID, "tq-nav", "0")
	lateUser := insertTestUser(t, ctx, pool, appID, "tq-late", "0")
	grantTier(svipUser, svip, "TQ-VT-1")
	grantTier(navUser, navigator, "TQ-VT-2")
	sessionOf := func(userID int64) *authdomain.Session {
		return &authdomain.Session{UserID: userID, AppID: appID, Account: "u"}
	}
	submit := func(userID int64, title string) *FeedbackDetail {
		t.Helper()
		detail, err := svc.CreateFeedback(ctx, sessionOf(userID), FeedbackCreateInput{CategoryID: category, Title: title, Content: title + "内容"})
		if err != nil {
			t.Fatalf("提交反馈 %s：%v", title, err)
		}
		return detail
	}
	queueOf := func(userID, id int64) *ticketdomain.QueueStatus {
		t.Helper()
		status, err := svc.FeedbackQueueStatus(ctx, sessionOf(userID), id)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	count := func(sql string, args ...any) int {
		var value int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}

	// ── 默认关闭：不入队，用户侧没有排队信息 ──
	before := submit(plainUser, "关闭时提交")
	if before.Queue != nil {
		t.Fatalf("未开启排队时不应下发 queue：%+v", before.Queue)
	}
	snapshot, err := svc.FeedbackQueueSnapshot(ctx, sessionOf(plainUser))
	if err != nil || snapshot.Enabled {
		t.Fatalf("未开启时概况应为关闭：%+v %v", snapshot, err)
	}

	// ── 权限与校验 ──
	if _, err := svc.SaveTicketQueuePolicy(ctx, agentA, ticketdomain.QueuePolicy{AppID: appID, Enabled: true}); errCode(err) != 40311 {
		t.Fatalf("没有工单配置权限不能改策略，得到 %v", err)
	}
	if _, err := svc.SaveTicketQueuePolicy(ctx, boss, ticketdomain.QueuePolicy{AppID: appID, Enabled: true, Kinds: []string{"feedback"},
		Levels: []ticketdomain.QueueLevel{{TierID: 999999}}}); errCode(err) != 40000 {
		t.Fatalf("别的应用的档位应拒绝，得到 %v", err)
	}

	// ── 开启（提前量）：已在待受理的那条被补进队列 ──
	policy, err := svc.SaveTicketQueuePolicy(ctx, boss, ticketdomain.QueuePolicy{
		AppID: appID, Enabled: true, Kinds: []string{"feedback"}, Mode: ticketdomain.QueueModeWeighted,
		Levels: []ticketdomain.QueueLevel{
			{TierID: navigator, Label: "领航者专属通道", BoostMinutes: 600},
			{TierID: svip, BoostMinutes: 300},
		},
		ShowPosition: true, ShowEstimate: true, AgentCapacity: 1, Notice: "工作日处理",
	})
	if err != nil || !policy.Configured || policy.Levels[1].TierName != "SVIP" {
		t.Fatalf("保存策略：%+v %v", policy, err)
	}
	backfilled := queueOf(plainUser, before.ID)
	if backfilled.State != ticketdomain.QueueStateQueued || backfilled.Position != 1 || backfilled.Level != "普通通道" {
		t.Fatalf("开启时应补进队列：%+v", backfilled)
	}

	plain2 := submit(plainUser, "普通第二条")
	svipOne := submit(svipUser, "SVIP")
	navOne := submit(navUser, "领航者")
	if navOne.Queue == nil || navOne.Queue.Position != 1 || navOne.Queue.Level != "领航者专属通道" || !navOne.Queue.Priority {
		t.Fatalf("领航者提前 10 小时应排第一：%+v", navOne.Queue)
	}
	if got := queueOf(svipUser, svipOne.ID); got.Position != 2 || got.Level != "SVIP" || got.Ahead != 1 || got.Length != 4 {
		t.Fatalf("SVIP 应排第二、通道名回落到档位名：%+v", got)
	}
	if got := queueOf(plainUser, plain2.ID); got.Position != 4 || got.Text != "正在排队中，前面还有 3 位" || got.Notice != "工作日处理" {
		t.Fatalf("普通第二条应排最后：%+v", got)
	}
	list, err := svc.ListFeedback(ctx, sessionOf(plainUser), nil, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list.Items {
		if item.Queue == nil || item.Queue.State != ticketdomain.QueueStateQueued {
			t.Fatalf("列表里在排的反馈应带 queue：%+v", item)
		}
	}

	// ── 开通会员后查看：换到会员通道，入队时刻不变 ──
	late := submit(lateUser, "后开会员")
	if late.Queue.Position != 5 {
		t.Fatalf("普通用户新提交应排第 5：%+v", late.Queue)
	}
	grantTier(lateUser, svip, "TQ-VT-3")
	if got := queueOf(lateUser, late.ID); got.Level != "SVIP" || got.Position != 3 {
		t.Fatalf("开通 SVIP 后应排到 SVIP 那一条之后：%+v", got)
	}

	// ── 管理端：列表名次、详情排队、按排队顺序排序、置顶 ──
	adminList, err := svc.List(ctx, boss, ticketdomain.ListQuery{AppID: ptrInt64(appID), Kind: "feedback", SortBy: "queue"})
	if err != nil || len(adminList.Items) != 5 || adminList.Items[0].ID != navOne.ID || adminList.Items[0].QueuePosition != 1 {
		t.Fatalf("按排队顺序排序：%+v %v", adminList, err)
	}
	if detail, err := svc.Detail(ctx, boss, plain2.ID, ""); err != nil || detail.Queue == nil || detail.Queue.Position != 5 {
		t.Fatalf("管理端详情应带排队：%+v %v", detail, err)
	}
	if _, err := svc.PinQueuedTicket(ctx, boss, plain2.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := queueOf(plainUser, plain2.ID); got.Position != 1 || !got.Pinned {
		t.Fatalf("置顶后应排第一：%+v", got)
	}
	overview, err := svc.TicketQueue(ctx, boss, appID, "feedback", 50)
	if err != nil || overview.Length != 5 || len(overview.Items) != 5 || overview.Items[0].ID != plain2.ID || !overview.Items[0].QueuePinned {
		t.Fatalf("队列视图：%+v %v", overview, err)
	}
	if len(overview.ByLevel) != 3 {
		t.Fatalf("应有三个通道在排：%+v", overview.ByLevel)
	}

	// ── 改成严格分级：领航者 > SVIP > 普通，置顶仍最先 ──
	if _, err := svc.SaveTicketQueuePolicy(ctx, boss, ticketdomain.QueuePolicy{
		AppID: appID, Enabled: true, Kinds: []string{"feedback"}, Mode: ticketdomain.QueueModeStrict,
		Levels:       []ticketdomain.QueueLevel{{TierID: navigator, Label: "领航者专属通道"}, {TierID: svip}},
		ShowPosition: true, AgentCapacity: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if got := queueOf(navUser, navOne.ID); got.Position != 2 {
		t.Fatalf("严格分级下领航者紧跟在置顶单之后：%+v", got)
	}
	if got := queueOf(plainUser, before.ID); got.Position != 5 {
		t.Fatalf("严格分级下普通单在所有会员之后：%+v", got)
	}

	// ── 领取下一张：处理组成员只领本组；两人同时领不会领到同一张 ──
	var groupID int64
	if err := pool.QueryRow(ctx, `INSERT INTO ticket_groups (appid, key, name) VALUES ($1, 'tq', '客服组') RETURNING id`, appID).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, ctx, pool, `INSERT INTO ticket_group_members (group_id, admin_id) VALUES ($1, $2), ($1, $3)`, groupID, agentA.AdminID, agentB.AdminID)
	if _, err := svc.ClaimQueuedTicket(ctx, agentA, appID, "feedback"); errCode(err) != errCodeTicketQueueEmpty {
		t.Fatalf("没有挂到本组的单时组员领不到，得到 %v", err)
	}
	claimed, err := svc.ClaimQueuedTicket(ctx, boss, appID, "feedback")
	if err != nil || claimed.ID != plain2.ID || claimed.Status != ticketdomain.StatusProcessing || claimed.AssigneeAdminID == nil {
		t.Fatalf("领取应拿到置顶那张：%+v %v", claimed, err)
	}
	if count(`SELECT COUNT(*) FROM tickets WHERE id = $1 AND queue_left_at IS NOT NULL AND NOT queue_pinned`, plain2.ID) != 1 {
		t.Fatal("出队应由触发器记下时刻并清掉置顶")
	}
	if got := queueOf(plainUser, plain2.ID); got.State != ticketdomain.QueueStateServing {
		t.Fatalf("出队后用户看到已安排处理：%+v", got)
	}
	if got := queueOf(navUser, navOne.ID); got.Position != 1 {
		t.Fatalf("领走一张后后面的往前挪：%+v", got)
	}

	// ── 自动派单：每人上限 1，两个组员各派一张 ──
	mustExec(t, ctx, pool, `UPDATE tickets SET group_id = $1 WHERE appid = $2 AND kind = 'feedback' AND status = 'open'`, groupID, appID)
	if _, err := svc.SaveTicketQueuePolicy(ctx, boss, ticketdomain.QueuePolicy{
		AppID: appID, Enabled: true, Kinds: []string{"feedback"}, Mode: ticketdomain.QueueModeStrict,
		Levels:       []ticketdomain.QueueLevel{{TierID: navigator}, {TierID: svip}},
		ShowPosition: true, AutoDispatch: true, AgentCapacity: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if got := count(`SELECT COUNT(*) FROM tickets WHERE appid = $1 AND assignee_admin_id = ANY($2)`, appID, []int64{agentA.AdminID, agentB.AdminID}); got != 2 {
		t.Fatalf("每人上限 1，应派出 2 张，实际 %d", got)
	}
	if got := queueOf(navUser, navOne.ID); got.State != ticketdomain.QueueStateServing {
		t.Fatalf("队首（领航者）应已被派出：%+v", got)
	}
	if n, err := svc.RunQueueDispatch(ctx); err != nil || n != 0 {
		t.Fatalf("都满了，再巡检不应多派：%d %v", n, err)
	}
	// 结掉一张腾出空位，巡检把下一张派出去
	mustExec(t, ctx, pool, `UPDATE tickets SET status = 'resolved' WHERE id = $1`, navOne.ID)
	if n, err := svc.RunQueueDispatch(ctx); err != nil || n != 1 {
		t.Fatalf("腾出一个空位应派 1 张：%d %v", n, err)
	}

	// ── 队列上限：满了拒收 ──
	mustExec(t, ctx, pool, `UPDATE ticket_queue_policies SET auto_dispatch = FALSE, max_length = 1 WHERE appid = $1`, appID)
	if waiting := count(`SELECT COUNT(*) FROM tickets WHERE appid = $1 AND status = 'open' AND assignee_admin_id IS NULL AND queued_at IS NOT NULL`, appID); waiting < 1 {
		t.Fatalf("还应有单在排，实际 %d", waiting)
	}
	if _, err := svc.CreateFeedback(ctx, sessionOf(svipUser), FeedbackCreateInput{CategoryID: category, Title: "满了", Content: "满了"}); errCode(err) != errCodeTicketQueueFull {
		t.Fatalf("队列满了应拒收，得到 %v", err)
	}
	snapshot, err = svc.FeedbackQueueSnapshot(ctx, sessionOf(svipUser))
	if err != nil || !snapshot.Enabled || !snapshot.Full || snapshot.Level != "SVIP" || len(snapshot.Channels) != 2 || !snapshot.Channels[1].Current {
		t.Fatalf("概况：%+v %v", snapshot, err)
	}

	// ── 关闭：用户侧不再显示排队 ──
	mustExec(t, ctx, pool, `UPDATE ticket_queue_policies SET enabled = FALSE WHERE appid = $1`, appID)
	if got := queueOf(plainUser, before.ID); got.State != "" {
		t.Fatalf("关闭后不应再有排队信息：%+v", got)
	}
}
