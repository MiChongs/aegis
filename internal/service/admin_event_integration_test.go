package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	admindomain "aegis/internal/domain/admin"
	paymentdomain "aegis/internal/domain/payment"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 管理端事件出口：触发器在真实表结构上产生事件，游标续读不漏不重，未提交的事务挡住后面的事件，
// 放行范围按权限、应用与本人裁剪，长轮询被新事件唤醒，清理后的旧游标标记截断。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAdminEventsIntegration
func TestAdminEventsIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	repo := pgrepo.New(pool)

	var root, plain int64
	for _, row := range []struct {
		account string
		super   bool
		id      *int64
	}{{"zz_evt_root", true, &root}, {"zz_evt_plain", false, &plain}} {
		if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
VALUES ($1, 'x', $1, $2) RETURNING id`, row.account, row.super).Scan(row.id); err != nil {
			t.Fatal(err)
		}
	}
	const appA, appB = int64(972001), int64(972002)
	for _, app := range []struct {
		id  int64
		key string
	}{{appA, "zzevta"}, {appB, "zzevtb"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name, app_key, created_by) VALUES ($1, $2, $2, $3)`, app.id, app.key, root); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
	}
	users := make([]int64, 6)
	for i := range users {
		if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, password_hash, enabled) VALUES ($1, $2, 'x', TRUE) RETURNING id`,
			appA, "zz_evt_u"+strconv.Itoa(i)).Scan(&users[i]); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(user int64, number string) string {
		return `INSERT INTO user_number_applications (appid, user_id, number, status, expires_at) VALUES (` +
			"972001, " + strconv.FormatInt(user, 10) + ", '" + number + "', 'pending', NOW() + INTERVAL '1 day') RETURNING id"
	}

	tickets := NewTicketService(zap.NewNop(), repo, nil, nil, nil)
	svc := NewAdminEventService(zap.NewNop(), repo, nil, tickets)
	rootAccess := &admindomain.AccessContext{Session: admindomain.Session{AdminID: root, IsSuperAdmin: true}}
	fetch := func(access *admindomain.AccessContext, req AdminEventRequest) *AdminEventPage {
		t.Helper()
		page, err := svc.Fetch(ctx, access, req)
		if err != nil {
			t.Fatalf("取事件 %v：%v", req.Types, err)
		}
		return page
	}
	names := func(page *AdminEventPage) []string {
		out := []string{}
		for _, event := range page.Events {
			out = append(out, event.Name)
		}
		return out
	}
	numbers := []string{"number_application.created"}

	// 不给游标只回当前位置
	head := fetch(rootAccess, AdminEventRequest{Types: numbers})
	if len(head.Events) != 0 || head.Cursor == "" {
		t.Fatalf("起始位置：%+v", head)
	}

	// 提交的申请产生一条事件；同一事务里提交后又改掉的、回滚的都没有
	exec(apply(users[0], "66"))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var changed int64
	if err := tx.QueryRow(ctx, apply(users[1], "67")).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE user_number_applications SET status = 'withdrawn' WHERE id = $1`, changed); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	tx, _ = pool.Begin(ctx)
	if _, err := tx.Exec(ctx, apply(users[2], "68")); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)

	page := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: head.Cursor})
	if len(page.Events) != 1 || page.HasMore {
		t.Fatalf("期望一条申请事件，得到 %+v", names(page))
	}
	var data map[string]any
	_ = json.Unmarshal(page.Events[0].Data, &data)
	if data["number"] != "66" || data["account"] != "zz_evt_u0" || int64(data["appid"].(float64)) != appA {
		t.Fatalf("事件内容不对：%v", data)
	}
	if again := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: page.Cursor}); len(again.Events) != 0 {
		t.Fatalf("续读不应重复：%v", names(again))
	}
	cursor := page.Cursor

	// 先开始、晚提交的事务挡住后面已提交的事件；它提交后两条按事务顺序一起出现
	early, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := early.Exec(ctx, apply(users[3], "70")); err != nil {
		t.Fatal(err)
	}
	exec(apply(users[4], "71"))
	if blocked := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: cursor}); len(blocked.Events) != 0 {
		t.Fatalf("未提交的事务之后的事件不应先出现：%v", names(blocked))
	} else {
		cursor = blocked.Cursor
	}
	if err := early.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	page = fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: cursor})
	if len(page.Events) != 2 {
		t.Fatalf("提交后期望两条，得到 %v", names(page))
	}
	var first, second map[string]any
	_ = json.Unmarshal(page.Events[0].Data, &first)
	_ = json.Unmarshal(page.Events[1].Data, &second)
	if first["number"] != "70" || second["number"] != "71" {
		t.Fatalf("顺序应按事务先后：%v %v", first["number"], second["number"])
	}

	// 回放下限越过游标：被跳过的事件让结果标记截断
	future := time.Now().Add(time.Hour)
	if floored := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: cursor, Since: &future}); !floored.Truncated || len(floored.Events) != 0 {
		t.Fatalf("回放下限跳过事件应标记截断：%+v", floored)
	}
	past := time.Now().Add(-time.Hour)
	if whole := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: cursor, Since: &past}); whole.Truncated || len(whole.Events) != 2 {
		t.Fatalf("回放下限没有跳过事件：%+v", whole)
	}

	// 分页：limit 1 时 hasMore，游标停在返回的最后一条
	paged := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: cursor, Limit: 1})
	if len(paged.Events) != 1 || !paged.HasMore || paged.Cursor != paged.Events[0].Cursor {
		t.Fatalf("分页：%+v", paged)
	}
	rest := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: paged.Cursor, Limit: 1})
	if len(rest.Events) != 1 || rest.HasMore || rest.Events[0].ID == paged.Events[0].ID {
		t.Fatalf("第二页：%+v", rest)
	}

	// 工单与反馈：同一事务登记为提议的反馈不产生事件
	ticketCursor := fetch(rootAccess, AdminEventRequest{Types: []string{"ticket.created,feedback.created"}}).Cursor
	ticket := func(no, kind string, proposal bool) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO tickets (ticket_no, kind, appid, requester_type, requester_admin_id, requester_name, title, status)
VALUES ($1, $2, $3, 'admin', $4, 'x', $1, 'open') RETURNING id`, no, kind, appA, root).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if proposal {
			if _, err := tx.Exec(ctx, `INSERT INTO feedback_proposals (ticket_id, appid, voting_ends_at) VALUES ($1, $2, NOW() + INTERVAL '7 days')`, id, appA); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	ticket("ZZEVT-T1", "ticket", false)
	ticket("ZZEVT-T2", "feedback", false)
	ticket("ZZEVT-T3", "feedback", true)
	page = fetch(rootAccess, AdminEventRequest{Types: []string{"ticket.created", "feedback.created"}, Cursor: ticketCursor})
	if got := names(page); len(got) != 2 || got[0] != "ticket.created" || got[1] != "feedback.created" {
		t.Fatalf("工单事件：%v", got)
	}

	// 崩溃：同一问题只在第一份报告时产生事件；按应用限定
	crashCursor := fetch(rootAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}}).Cursor
	crash := func(appID int64, id, title string) {
		t.Helper()
		exec(`INSERT INTO app_crash_reports (public_id, appid, report_id, kind, title, report, occurred_at)
VALUES ($1, $2, $1, 'java', $3, '', NOW())`, id, appID, title)
	}
	crash(appA, "zzevt-c1", "NPE")
	crash(appA, "zzevt-c2", "NPE")
	crash(appA, "zzevt-c3", "OOM")
	crash(appB, "zzevt-c4", "NPE")
	if all := fetch(rootAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}, Cursor: crashCursor}); len(all.Events) != 3 {
		t.Fatalf("崩溃问题：%v", names(all))
	}
	if onlyA := fetch(rootAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}, Cursor: crashCursor, App: "zzevta"}); len(onlyA.Events) != 2 {
		t.Fatalf("按应用限定：%v", names(onlyA))
	}
	if byID := fetch(rootAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}, Cursor: crashCursor, App: "972002"}); len(byID.Events) != 1 {
		t.Fatalf("按应用 ID 限定：%v", names(byID))
	}

	// 退款：变成失败时产生一次，失败后再次更新不重复
	var config int64
	if err := pool.QueryRow(ctx, `INSERT INTO payment_configs (appid, payment_method, config_name) VALUES ($1, 'alipay', 'zz') RETURNING id`, appA).Scan(&config); err != nil {
		t.Fatal(err)
	}
	var orderID int64
	if err := pool.QueryRow(ctx, `INSERT INTO payment_orders (appid, user_id, config_id, order_no, subject, amount, payment_method, provider_type, status, paid_at, metadata, fulfillment_status)
VALUES ($1, $2, $3, 'ZZEVT-O1', '会员', 9.9, 'alipay', 'alipay', 'paid', NOW() - INTERVAL '2 hours', '{"purpose":"vip"}', 'none') RETURNING id`,
		appA, users[0], config).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	refundCursor := fetch(rootAccess, AdminEventRequest{Types: []string{"refund.failed"}}).Cursor
	exec(`INSERT INTO payment_refunds (appid, order_id, order_no, refund_no, user_id, payment_method, amount, status)
VALUES ($1, $2, 'ZZEVT-O1', 'ZZEVT-R1', $3, 'alipay', 1, 'processing')`, appA, orderID, users[0])
	exec(`UPDATE payment_refunds SET status = 'failed', error_message = '渠道拒绝' WHERE refund_no = 'ZZEVT-R1'`)
	exec(`UPDATE payment_refunds SET error_message = '渠道拒绝（重试）' WHERE refund_no = 'ZZEVT-R1'`)
	exec(`UPDATE payment_refunds SET status = 'failed' WHERE refund_no = 'ZZEVT-R1'`)
	if refunds := fetch(rootAccess, AdminEventRequest{Types: []string{"refund.failed"}, Cursor: refundCursor}); len(refunds.Events) != 1 {
		t.Fatalf("退款失败：%v", names(refunds))
	}

	// 未履约订单由后台循环补记，每单只记一次
	if n, err := repo.EmitUnfulfilledOrderEvents(ctx, paymentdomain.LegacyIntentMetaKeys(), paymentdomain.LegacyIntentTypes(), adminEventUnfulfilledAfter, adminEventRetention); err != nil || n != 1 {
		t.Fatalf("补记未履约订单：%d %v", n, err)
	}
	if n, err := repo.EmitUnfulfilledOrderEvents(ctx, paymentdomain.LegacyIntentMetaKeys(), paymentdomain.LegacyIntentTypes(), adminEventUnfulfilledAfter, adminEventRetention); err != nil || n != 0 {
		t.Fatalf("重复补记：%d %v", n, err)
	}
	epoch := time.Unix(0, 0)
	if orders := fetch(rootAccess, AdminEventRequest{Types: []string{"order.unfulfilled"}, Since: &epoch}); len(orders.Events) != 1 {
		t.Fatalf("未履约订单事件：%v", names(orders))
	}

	// 权限：没有处理权限的管理员订阅应用事件被拒；发给本人的事件只有本人看得到
	plainAccess := &admindomain.AccessContext{Session: admindomain.Session{AdminID: plain}}
	plainSvc := NewAdminEventService(zap.NewNop(), repo, nil, nil)
	_, err = plainSvc.Fetch(ctx, plainAccess, AdminEventRequest{Types: numbers})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != 40311 {
		t.Fatalf("无权限应被拒：%v", err)
	}
	if _, err := svc.Fetch(ctx, rootAccess, AdminEventRequest{Types: []string{"no.such"}}); !errors.As(err, &appErr) || appErr.Code != 40404 {
		t.Fatalf("未知事件类型：%v", err)
	}
	catalog, err := plainSvc.Catalog(ctx, plainAccess)
	if err != nil || len(catalog) != 1 || catalog[0].Name != "org.invitation_received" {
		t.Fatalf("无权限管理员的目录：%+v %v", catalog, err)
	}
	if full, _ := svc.Catalog(ctx, rootAccess); len(full) != len(adminEventTypes()) {
		t.Fatalf("超管目录应完整：%d", len(full))
	}
	exec(`SELECT admin_event_emit('org.invitation_received', NULL, 'zz-inv-1', '{"invitationId":1}'::jsonb, NULL, ARRAY[$1::bigint])`, plain)
	invites := []string{"org.invitation_received"}
	if mine := fetch(plainAccess, AdminEventRequest{Types: invites, Since: &epoch}); len(mine.Events) != 1 {
		t.Fatalf("本人邀请：%v", names(mine))
	}
	if others := fetch(rootAccess, AdminEventRequest{Types: invites, Since: &epoch}); len(others.Events) != 0 {
		t.Fatalf("别人的邀请不应可见：%v", names(others))
	}

	// 密钥限定了应用：只放行这些应用的事件，请求范围外的应用被拒
	keyAccess := &admindomain.AccessContext{Session: admindomain.Session{AdminID: root, IsSuperAdmin: true},
		MCPKey: &admindomain.MCPKeyScope{KeyID: 1, Permissions: []string{admindomain.MCPKeyAllPermissions}, AppIDs: []int64{appB}}}
	if scoped := fetch(keyAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}, Cursor: crashCursor}); len(scoped.Events) != 1 {
		t.Fatalf("密钥应用范围：%v", names(scoped))
	}
	if _, err := svc.Fetch(ctx, keyAccess, AdminEventRequest{Types: []string{"crash.issue_opened"}, App: "zzevta"}); !errors.As(err, &appErr) || appErr.Code != 40165 {
		t.Fatalf("密钥范围外的应用应被拒：%v", err)
	}

	// 长轮询：等待中提交的事件立即唤醒
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	svc.Start(runCtx)
	defer svc.Stop()
	time.Sleep(300 * time.Millisecond)
	waitFrom := fetch(rootAccess, AdminEventRequest{Types: numbers}).Cursor
	done := make(chan *AdminEventPage, 1)
	started := time.Now()
	go func() {
		page, err := svc.Fetch(ctx, rootAccess, AdminEventRequest{Types: numbers, Cursor: waitFrom, Wait: 10 * time.Second})
		if err != nil {
			t.Error(err)
		}
		done <- page
	}()
	time.Sleep(200 * time.Millisecond)
	exec(apply(users[5], "72"))
	select {
	case page := <-done:
		if page == nil || len(page.Events) != 1 {
			t.Fatalf("长轮询应拿到新事件：%+v", page)
		}
		if elapsed := time.Since(started); elapsed > 3*time.Second {
			t.Fatalf("长轮询唤醒太慢：%v", elapsed)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("长轮询没有被唤醒")
	}

	// 清理：过期事件删除后，落在清理位置之前的游标标记截断
	exec(`UPDATE admin_events SET occurred_at = NOW() - INTERVAL '8 days' WHERE name = 'number_application.created'`)
	if n, err := repo.PruneAdminEvents(ctx, time.Now().Add(-adminEventRetention)); err != nil || n == 0 {
		t.Fatalf("清理：%d %v", n, err)
	}
	stale := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: head.Cursor})
	if !stale.Truncated || stale.From == nil || *stale.From == head.Cursor || len(stale.Events) != 0 {
		t.Fatalf("旧游标应标记截断：%+v", stale)
	}
	if fresh := fetch(rootAccess, AdminEventRequest{Types: numbers, Cursor: stale.Cursor}); fresh.Truncated {
		t.Fatalf("清理位置之后的游标不应截断：%+v", fresh)
	}
	if _, err := svc.Fetch(ctx, rootAccess, AdminEventRequest{Types: numbers, Cursor: "abc"}); !errors.As(err, &appErr) || appErr.Code != 40000 {
		t.Fatalf("游标格式错误：%v", err)
	}
}
