package service

import (
	"context"
	"slices"
	"testing"

	admindomain "aegis/internal/domain/admin"
	paymentdomain "aegis/internal/domain/payment"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
)

// 工作台「待处理」：每类 SQL 队列的条件能在真实表结构上执行，计数口径与目标页一致，按应用范围裁剪。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestDashboardAttentionIntegration
func TestDashboardAttentionIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	repo := pgrepo.New(pool)

	var admin int64
	if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
		VALUES ('zz_att_admin', 'x', 'zz_att_admin', TRUE) RETURNING id`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	const appA, appB = int64(971001), int64(971002)
	for _, app := range []struct {
		id  int64
		key string
	}{{appA, "zzatta"}, {appB, "zzattb"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name, app_key, created_by) VALUES ($1, $2, $2, $3)`, app.id, app.key, admin); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM apps WHERE id = ANY($1)`, []int64{appA, appB})
		_, _ = pool.Exec(context.Background(), `DELETE FROM admin_accounts WHERE id = $1`, admin)
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
	}
	var user, late int64
	for _, row := range []struct {
		account string
		id      *int64
	}{{"zz_att_user", &user}, {"zz_att_late", &late}} {
		if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, password_hash, enabled) VALUES ($1, $2, 'x', TRUE) RETURNING id`, appA, row.account).Scan(row.id); err != nil {
			t.Fatal(err)
		}
	}

	// 短号申请：过期的不算（每人同时只能有一份待审核的申请，过期的那份记在另一个人名下）
	exec(`INSERT INTO user_number_applications (appid, user_id, number, status, expires_at) VALUES ($1, $2, '66', 'pending', NOW() + INTERVAL '1 day')`, appA, user)
	exec(`INSERT INTO user_number_applications (appid, user_id, number, status, expires_at) VALUES ($1, $2, '88', 'pending', NOW() - INTERVAL '1 hour')`, appA, late)

	// 订单：付了款、写了用途、没发的算待履约；已发的不算
	var config int64
	if err := pool.QueryRow(ctx, `INSERT INTO payment_configs (appid, payment_method, config_name) VALUES ($1, 'alipay', 'zz') RETURNING id`, appA).Scan(&config); err != nil {
		t.Fatal(err)
	}
	order := func(no, fulfillment, paidAgo string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO payment_orders (appid, user_id, config_id, order_no, subject, amount, payment_method, provider_type, status, paid_at, metadata, fulfillment_status)
VALUES ($1, $2, $3, $4, '会员', 9.9, 'alipay', 'alipay', 'paid', NOW() - $5::interval, '{"purpose":"vip"}', $6) RETURNING id`,
			appA, user, config, no, paidAgo, fulfillment).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	order("ZZATT-1", "none", "2 hours")
	order("ZZATT-2", "none", "5 minutes")
	order("ZZATT-3", "done", "1 day")
	retried := order("ZZATT-4", "done", "3 days")
	failedOnly := order("ZZATT-5", "done", "3 days")
	stuck := order("ZZATT-6", "done", "3 days")

	// 退款：失败后又发起过的不算；单独失败的算（紧急）；处理中超过 24 小时的算
	refund := func(orderID int64, no, status, ago string) {
		t.Helper()
		exec(`INSERT INTO payment_refunds (appid, order_id, order_no, refund_no, user_id, payment_method, amount, status, created_at)
VALUES ($1, $2, $3, $3, $4, 'alipay', 1, $5, NOW() - $6::interval)`, appA, orderID, no, user, status, ago)
	}
	refund(retried, "ZZATT-R1", "failed", "2 days")
	refund(retried, "ZZATT-R2", "success", "1 day")
	refund(failedOnly, "ZZATT-R3", "failed", "1 day")
	refund(stuck, "ZZATT-R4", "processing", "2 days")

	// 崩溃：同一类型同一标题合并成一个问题，已处理的不算
	crash := func(appID int64, id, title string, resolved bool) {
		t.Helper()
		exec(`INSERT INTO app_crash_reports (public_id, appid, report_id, kind, title, report, occurred_at, resolved_at)
VALUES ($1, $2, $1, 'java', $3, '', NOW() - INTERVAL '2 days', CASE WHEN $4 THEN NOW() ELSE NULL END)`, id, appID, title, resolved)
	}
	crash(appA, "zzatt-c1", "NPE", false)
	crash(appA, "zzatt-c2", "NPE", false)
	crash(appA, "zzatt-c3", "NPE", false)
	crash(appA, "zzatt-c4", "OOM", false)
	crash(appA, "zzatt-c5", "ANR", true)
	crash(appB, "zzatt-c6", "NPE", false)

	// 整改通知：截止不足 3 天的紧急
	exec(`INSERT INTO app_governance_notices (appid, title, deadline_at, status) VALUES ($1, '补充隐私政策', NOW() + INTERVAL '1 day', 'open')`, appA)
	exec(`INSERT INTO app_governance_notices (appid, title, deadline_at, status) VALUES ($1, '更新用户协议', NOW() + INTERVAL '10 days', 'open')`, appA)

	// 反馈：待受理的算，处理中的不算；新功能提议不算
	ticket := func(no, kind, status string, proposal bool) {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO tickets (ticket_no, kind, appid, requester_type, requester_admin_id, requester_name, title, status)
VALUES ($1, $2, $3, 'admin', $4, 'x', $1, $5) RETURNING id`, no, kind, appA, admin, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if proposal {
			exec(`INSERT INTO feedback_proposals (ticket_id, appid, voting_ends_at) VALUES ($1, $2, NOW() + INTERVAL '7 days')`, id, appA)
		}
	}
	ticket("ZZATT-T1", "feedback", "open", false)
	ticket("ZZATT-T2", "feedback", "open", false)
	ticket("ZZATT-T3", "feedback", "processing", false)
	ticket("ZZATT-T4", "feedback", "open", true)
	ticket("ZZATT-T5", "ticket", "open", false)
	// 首次响应已超时：一张待受理、一张处理中；紧急数只算待受理的那张
	exec(`UPDATE tickets SET first_response_due_at = NOW() - INTERVAL '1 hour' WHERE ticket_no IN ('ZZATT-T1', 'ZZATT-T3')`)

	svc := NewDashboardService(zap.NewNop(), repo)
	svc.SetAttentionDeps(nil, NewTicketService(zap.NewNop(), repo, nil, nil, nil), nil)
	access := &admindomain.AccessContext{Session: admindomain.Session{AdminID: admin, IsSuperAdmin: true}}
	report, err := svc.Attention(ctx, access, AttentionFilter{AppKey: "zzatta"})
	if err != nil {
		t.Fatal(err)
	}
	queues := map[string]AttentionQueue{}
	for _, queue := range report.Queues {
		if queue.Failed {
			t.Fatalf("%s 取数失败", queue.Key)
		}
		queues[queue.Key] = queue
	}

	if q := queues["feedback_open"]; q.Count != 2 || len(q.Items) != 2 || q.Items[0].Title != "ZZATT-T1" || q.Facets["unassigned"] != 3 {
		t.Fatalf("反馈待受理应为 2 条（不含处理中与提议），未指派 3 条：%+v", q)
	}
	if q := queues["feedback_open"]; q.Urgent != 1 || q.Apps[0].Urgent != 1 || !q.Items[0].Urgent || q.Items[1].Urgent {
		t.Fatalf("反馈紧急数只算待受理里超时的 1 条（处理中的超时单不算）：%+v", q)
	}
	if q := queues["ticket_open"]; q.Count != 1 || len(q.Apps) != 1 || q.Apps[0].AppKey != "zzatta" {
		t.Fatalf("工单待受理：%+v", q)
	}
	if q := queues["number_application"]; q.Count != 1 || len(q.Items) != 1 || q.Items[0].Title != "66" || q.Items[0].AppKey != "zzatta" {
		t.Fatalf("短号申请：%+v", q)
	}
	_, unfulfilledTotal, err := repo.ListPaymentOrdersByApp(ctx, appA, paymentdomain.OrderFilter{Status: paymentdomain.OrderFilterUnfulfilled}, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if q := queues["order_unfulfilled"]; q.Count != 2 || q.Count != unfulfilledTotal || q.Urgent != 1 {
		t.Fatalf("待履约应与订单台「待履约」同为 %d 条、超过 30 分钟 1 条：%+v", unfulfilledTotal, q)
	}
	if q := queues["refund_abnormal"]; q.Count != 2 || q.Urgent != 1 || q.Facets["stuck"] != 1 {
		t.Fatalf("退款异常：%+v", q)
	}
	if q := queues["crash_issue"]; q.Count != 2 || q.Facets["reports"] != 4 || len(q.Items) != 2 || q.Items[0].Title != "NPE" {
		t.Fatalf("崩溃应合并为 2 个问题、4 份报告，出现最多的在前：%+v", q)
	}
	if q := queues["governance_notice_todo"]; q.Count != 2 || q.Urgent != 1 || q.Items[0].Title != "补充隐私政策" {
		t.Fatalf("整改通知：%+v", q)
	}
	if len(report.Alerts) != 0 {
		t.Fatalf("按应用看时不带平台提醒：%+v", report.Alerts)
	}

	// 只看应用 B：A 的条目一条都不能出现
	other, err := svc.Attention(ctx, access, AttentionFilter{AppKey: "zzattb"})
	if err != nil {
		t.Fatal(err)
	}
	for _, queue := range other.Queues {
		if queue.Key != "crash_issue" || queue.Count != 1 {
			t.Fatalf("应用 B 只应有 1 个崩溃问题：%+v", queue)
		}
	}

	// 每类 SQL 队列在全部应用与指定应用两种范围下都能执行
	for _, spec := range attentionSpecs() {
		src := spec.source(access)
		for _, scope := range []pgrepo.AttentionScope{{All: true}, {AppIDs: []int64{appA, appB}}} {
			if _, err := repo.AttentionCounts(ctx, src, scope); err != nil {
				t.Fatalf("%s 计数：%v", spec.key, err)
			}
			if _, err := repo.AttentionItems(ctx, src, scope, 5); err != nil {
				t.Fatalf("%s 预览：%v", spec.key, err)
			}
		}
	}
}

// 处理权限点 → 可见应用范围，再与请求方的范围取交集。
func TestAttentionScopeFor(t *testing.T) {
	snapshot := admindomain.PermissionSnapshot{
		Global: []string{"platform:appeal:review"},
		Apps:   map[string][]string{"5": {"app:crash:resolve"}, "7": {"app:crash:resolve", "payment:write"}, "9": {"app:lottery:read"}},
		AnyApp: []string{"app:promo:review"},
	}
	cases := []struct {
		name       string
		permission string
		kind       attentionPermScope
		narrow     []int64
		wantAll    bool
		wantIDs    []int64
		wantOK     bool
	}{
		{"按应用授予", "app:crash:resolve", attentionScopeApp, nil, false, []int64{5, 7}, true},
		{"按应用授予再收窄", "app:crash:resolve", attentionScopeApp, []int64{7, 9}, false, []int64{7}, true},
		{"没有任何应用有", "app:lottery:fulfill", attentionScopeApp, nil, false, nil, false},
		{"任意应用都有", "app:promo:review", attentionScopeApp, nil, true, nil, true},
		{"任意应用都有再收窄", "app:promo:review", attentionScopeApp, []int64{9}, false, []int64{9}, true},
		{"平台权限", "platform:appeal:review", attentionScopePlatform, nil, true, nil, true},
		{"没有平台权限", "platform:app:govern", attentionScopePlatform, nil, false, nil, false},
		{"收窄到没有交集", "payment:write", attentionScopeApp, []int64{5}, false, nil, false},
	}
	for _, tc := range cases {
		scope, ok := attentionScopeFor(snapshot, tc.permission, tc.kind, tc.narrow, tc.narrow != nil)
		if ok != tc.wantOK || scope.All != tc.wantAll || !slices.Equal(scope.AppIDs, tc.wantIDs) {
			t.Fatalf("%s：得到 %+v ok=%v", tc.name, scope, ok)
		}
	}
	if scope, ok := attentionScopeFor(admindomain.PermissionSnapshot{All: true}, "payment:write", attentionScopeApp, []int64{3}, true); !ok || scope.All || !slices.Equal(scope.AppIDs, []int64{3}) {
		t.Fatalf("超管收窄到一个应用：%+v", scope)
	}
}
