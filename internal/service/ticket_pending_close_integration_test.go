package service

import (
	"testing"
	"time"

	admindomain "aegis/internal/domain/admin"
	authdomain "aegis/internal/domain/auth"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 等待中自动关闭（000204）：计时起点由触发器维护，到期且最后一条是处理人回复的反馈被关闭；
// 提单人回复过、处理人后来又回复、公开提议、普通工单都不关。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55491/postgres go test ./internal/service -run TestTicketPendingAutoCloseIntegration
func TestTicketPendingAutoCloseIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	pg := pgrepo.New(pool)
	const appID = int64(32200)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1, 'ticket-pending-test') ON CONFLICT DO NOTHING`, appID); err != nil {
		t.Fatal(err)
	}
	svc := NewTicketService(zap.NewNop(), pg, nil, nil, nil)
	userID := insertTestUser(t, ctx, pool, appID, "tp-user", "0")
	session := &authdomain.Session{UserID: userID, AppID: appID, Account: "tp-user"}
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ('tp-admin', 'x', '客服', TRUE) RETURNING id`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	admin := &admindomain.AccessContext{Session: admindomain.Session{AdminID: adminID, Account: "tp-admin", DisplayName: "客服", IsSuperAdmin: true}}

	newTicket := func(kind, title string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO tickets (kind, ticket_no, appid, requester_type, requester_user_id, requester_name, title, source)
VALUES ($1, $2, $3, 'user', $4, '用户', $5, 'app') RETURNING id`, kind, "TP-"+title, appID, userID, title).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	replyPending := func(id int64) {
		if _, err := svc.ReplyByAdmin(ctx, admin, ticketdomain.ReplyCommand{TicketID: id, Content: "请补充复现步骤", NextStatus: ticketdomain.StatusPending}); err != nil {
			t.Fatal(err)
		}
	}
	pendingSince := func(id int64) *time.Time {
		var at *time.Time
		if err := pool.QueryRow(ctx, `SELECT pending_since FROM tickets WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	// 把计时起点拨回 days 天前（只动 pending_since，不触发触发器）
	age := func(id int64, days int) {
		if _, err := pool.Exec(ctx, `UPDATE tickets SET pending_since = NOW() - make_interval(days => $2) WHERE id = $1`, id, days); err != nil {
			t.Fatal(err)
		}
	}
	status := func(id int64) (string, bool) {
		var value string
		var locked bool
		if err := pool.QueryRow(ctx, `SELECT status, locked FROM tickets WHERE id = $1`, id).Scan(&value, &locked); err != nil {
			t.Fatal(err)
		}
		return value, locked
	}

	// ── 触发器：进入等待中记起点，提单人回复后回到处理中、起点清空 ──
	expired := newTicket("feedback", "expired")
	if pendingSince(expired) != nil {
		t.Fatal("新反馈不应有等待起点")
	}
	replyPending(expired)
	if pendingSince(expired) == nil {
		t.Fatal("回复并设为等待中后应记下等待起点")
	}

	answered := newTicket("feedback", "answered")
	replyPending(answered)
	if _, err := svc.replyByRequester(ctx, session, ticketdomain.ReplyCommand{TicketID: answered, Content: "步骤如下"}, nil); err != nil {
		t.Fatal(err)
	}
	if s, _ := status(answered); s != ticketdomain.StatusProcessing || pendingSince(answered) != nil {
		t.Fatalf("提单人回复后应回到处理中且清空起点，得到 %s / %v", s, pendingSince(answered))
	}

	// ── 等待中处理人又回复：重新计时 ──
	refreshed := newTicket("feedback", "refreshed")
	replyPending(refreshed)
	age(refreshed, 5)
	if _, err := svc.ReplyByAdmin(ctx, admin, ticketdomain.ReplyCommand{TicketID: refreshed, Content: "再提醒一次"}); err != nil {
		t.Fatal(err)
	}
	if at := pendingSince(refreshed); at == nil || time.Since(*at) > time.Minute {
		t.Fatalf("等待中处理人再回复应重新计时，得到 %v", at)
	}

	// ── 内部备注不重新计时 ──
	noted := newTicket("feedback", "noted")
	replyPending(noted)
	age(noted, 4)
	if _, err := svc.ReplyByAdmin(ctx, admin, ticketdomain.ReplyCommand{TicketID: noted, Content: "内部讨论", Internal: true}); err != nil {
		t.Fatal(err)
	}

	// ── 未到期、普通工单、公开提议 ──
	fresh := newTicket("feedback", "fresh")
	replyPending(fresh)
	age(fresh, 2)
	internalTicket := newTicket("ticket", "internal")
	replyPending(internalTicket)
	age(internalTicket, 10)
	proposal := newTicket("feedback", "proposal")
	replyPending(proposal)
	age(proposal, 10)
	if _, err := pool.Exec(ctx, `INSERT INTO feedback_proposals (ticket_id, appid, voting_ends_at) VALUES ($1, $2, NOW())`, proposal, appID); err != nil {
		t.Fatal(err)
	}
	age(expired, 4)

	closed, err := svc.RunPendingAutoClose(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if closed != 2 {
		t.Fatalf("应关闭 2 条（到期的与只加了内部备注的），得到 %d", closed)
	}
	for _, id := range []int64{expired, noted} {
		if s, locked := status(id); s != ticketdomain.StatusClosed || !locked {
			t.Fatalf("工单 %d 应已关闭并锁定，得到 %s / %v", id, s, locked)
		}
		if pendingSince(id) != nil {
			t.Fatalf("工单 %d 关闭后应清空等待起点", id)
		}
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM ticket_events WHERE ticket_id = $1 AND actor_type = 'system' AND to_value = 'closed'`, expired).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("应记一条系统关闭事件，得到 %d", events)
	}
	for _, id := range []int64{refreshed, fresh, internalTicket, proposal} {
		if s, _ := status(id); s != ticketdomain.StatusPending {
			t.Fatalf("工单 %d 不应被关闭，得到 %s", id, s)
		}
	}
	if s, _ := status(answered); s != ticketdomain.StatusProcessing {
		t.Fatalf("提单人回复过的反馈不应被关闭，得到 %s", s)
	}

	// 再跑一遍不重复关闭
	if again, err := svc.RunPendingAutoClose(ctx, 100); err != nil || again != 0 {
		t.Fatalf("第二遍不应再关闭，得到 %d / %v", again, err)
	}
}
