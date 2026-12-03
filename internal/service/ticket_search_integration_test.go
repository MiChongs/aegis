package service

import (
	"sort"
	"strings"
	"testing"

	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"
)

// 工单搜索（docs/ticket-search.md）对真实 Postgres 跑一遍：关键词、编号、各类条件、排除、内部备注可见范围、
// 命中片段、相关度排序、按状态分的命中数与取值建议。
//
// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestTicketSearchIntegration
func TestTicketSearchIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	repo := pgrepo.New(pool)

	var me, other int64
	for _, row := range []struct {
		account, name string
		id            *int64
	}{{"zz_ts_me", "搜索甲", &me}, {"zz_ts_other", "李四", &other}} {
		if err := pool.QueryRow(ctx, `INSERT INTO admin_accounts (account, password_hash, display_name, is_super_admin)
			VALUES ($1, 'x', $2, FALSE) RETURNING id`, row.account, row.name).Scan(row.id); err != nil {
			t.Fatal(err)
		}
	}
	const appA, appB = int64(971001), int64(971002)
	if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name, app_key, created_by) VALUES ($1, '远航测试', 'zz_ts_key_a', $3), ($2, '别的应用', 'zz_ts_key_b', $3)`,
		appA, appB, me); err != nil {
		t.Fatal(err)
	}
	var alice int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (appid, account, enabled) VALUES ($1, 'alice_ts', TRUE) RETURNING id`, appA).Scan(&alice); err != nil {
		t.Fatal(err)
	}
	var category int64
	if err := pool.QueryRow(ctx, `INSERT INTO ticket_categories (appid, key, name, kind) VALUES ($1, 'crash', '闪退问题', 'feedback') RETURNING id`, appA).Scan(&category); err != nil {
		t.Fatal(err)
	}

	type seed struct {
		no, title, status, priority string
		app                         int64
		user                        *int64
		assignee                    *int64
		tags                        []string
		rating                      *int
		client                      string
	}
	five, two := 5, 2
	seeds := []seed{
		{no: "ZZTS-1", title: "打开就闪退", status: "open", priority: "urgent", app: appA, user: &alice, tags: []string{"已回访"}, client: `{"platform":"android","version":"3.2.1","device":"Xiaomi 17 Pro Max"}`},
		{no: "ZZTS-2", title: "登录没反应", status: "processing", priority: "normal", app: appA, assignee: &me, client: `{"platform":"ios","version":"3.1.0","device":"iPhone"}`},
		{no: "ZZTS-3", title: "会员没到账", status: "resolved", priority: "high", app: appB, assignee: &other, rating: &five},
		{no: "ZZTS-4", title: "建议加夜间模式", status: "closed", priority: "low", app: appB, rating: &two},
	}
	ids := map[string]int64{}
	for _, s := range seeds {
		client := "{}"
		if s.client != "" {
			client = `{"client":` + s.client + `}`
		}
		tags := s.tags
		if tags == nil {
			tags = []string{}
		}
		var id int64
		requesterType, requesterName := "admin", "管理员代提"
		if s.user != nil {
			requesterType, requesterName = "user", "Alice 王"
		}
		var requesterAdmin *int64
		if s.user == nil {
			requesterAdmin = &other
		}
		if err := pool.QueryRow(ctx, `INSERT INTO tickets (ticket_no, kind, appid, requester_type, requester_user_id, requester_admin_id, requester_name,
				title, status, priority, assignee_admin_id, tags, rating, metadata, category_id, requester_contact)
			VALUES ($1, 'feedback', $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13::jsonb, $14, $15) RETURNING id`,
			s.no, s.app, requesterType, s.user, requesterAdmin, requesterName, s.title, s.status, s.priority, s.assignee, tags, s.rating, client,
			map[bool]*int64{true: &category, false: nil}[s.app == appA && s.user != nil], "13800001111").Scan(&id); err != nil {
			t.Fatalf("新建 %s：%v", s.no, err)
		}
		ids[s.no] = id
	}
	message := func(no, author, content string, internal bool) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO ticket_messages (ticket_id, author_type, internal, content) VALUES ($1, $2, $3, $4) RETURNING id`,
			ids[no], author, internal, content).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	message("ZZTS-1", "requester", "升级到 3.2.1 以后一打开就闪退，日志里是空指针", false)
	message("ZZTS-2", "requester", "点登录按钮没有任何反应", false)
	replyHit := message("ZZTS-2", "agent", "已经复现：登录接口偶发超时，和闪退无关", false)
	message("ZZTS-3", "requester", "付款成功但会员没到账", false)
	message("ZZTS-3", "agent", "内部：支付回调签名错，疑似渠道密钥过期", true)
	firstMsg := message("ZZTS-1", "agent", "收到，正在排查", false)
	if _, err := pool.Exec(ctx, `INSERT INTO ticket_attachments (ticket_id, message_id, file_name, storage_ref, kind) VALUES ($1, $2, 'a.png', 'storage://1/a', 'image')`,
		ids["ZZTS-1"], firstMsg); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO ticket_watchers (ticket_id, admin_id) VALUES ($1, $2)`, ids["ZZTS-4"], me); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM tickets WHERE ticket_no LIKE 'ZZTS-%'`)
		_, _ = pool.Exec(ctx, `DELETE FROM ticket_categories WHERE id = $1`, category)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, alice)
		_, _ = pool.Exec(ctx, `DELETE FROM apps WHERE id = ANY($1)`, []int64{appA, appB})
		_, _ = pool.Exec(ctx, `DELETE FROM admin_accounts WHERE id = ANY($1)`, []int64{me, other})
	})

	all := ticketdomain.Scope{All: true, AdminID: me, InternalAll: true}
	search := func(keyword string, scope ticketdomain.Scope, mutate ...func(*ticketdomain.ListQuery)) ([]ticketdomain.Ticket, ticketdomain.ListQuery) {
		t.Helper()
		query := ticketdomain.ListQuery{Kind: "feedback", Keyword: keyword, IncludeClosed: true, Limit: 50, TZ: "Asia/Shanghai"}
		for _, m := range mutate {
			m(&query)
		}
		normalizeTicketQuery(&query)
		items, total, err := repo.ListTickets(ctx, query, scope)
		if err != nil {
			t.Fatalf("搜索 %q：%v", keyword, err)
		}
		if int(total) != len(items) {
			t.Fatalf("搜索 %q：总数 %d 与条数 %d 不一致", keyword, total, len(items))
		}
		return items, query
	}
	nos := func(items []ticketdomain.Ticket) string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			if strings.HasPrefix(item.TicketNo, "ZZTS-") {
				out = append(out, item.TicketNo)
			}
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	expect := func(keyword, want string, scope ...ticketdomain.Scope) {
		t.Helper()
		s := all
		if len(scope) > 0 {
			s = scope[0]
		}
		items, _ := search(keyword, s)
		if got := nos(items); got != want {
			t.Errorf("搜索 %q 得到 [%s]，应为 [%s]", keyword, got, want)
		}
	}

	expect("闪退", "ZZTS-1,ZZTS-2")
	expect("闪退 -登录", "ZZTS-1")
	expect(`"一打开就闪退"`, "ZZTS-1")
	expect("in:title 闪退", "ZZTS-1")
	expect("#"+itoa64(ids["ZZTS-3"]), "ZZTS-3")
	expect("zzts-4", "ZZTS-4")
	expect("状态:进行中", "ZZTS-1,ZZTS-2")
	expect("is:done", "ZZTS-3,ZZTS-4")
	expect("优先级:紧急,高", "ZZTS-1,ZZTS-3")
	expect("-优先级:低 -优先级:中", "ZZTS-1,ZZTS-3")
	expect("受理人:我", "ZZTS-2")
	expect("受理人:无", "ZZTS-1,ZZTS-4")
	expect("受理人:李四", "ZZTS-3")
	expect("提单人:alice_ts", "ZZTS-1")
	expect("提单人:王", "ZZTS-1")
	expect("应用:远航", "ZZTS-1,ZZTS-2")
	expect("应用:zz_ts_key_b", "ZZTS-3,ZZTS-4")
	expect("分类:闪退问题", "ZZTS-1")
	expect("分类:无", "ZZTS-2,ZZTS-3,ZZTS-4")
	expect("标签:已回访", "ZZTS-1")
	expect("-标签:无", "ZZTS-1")
	expect("评分:<3", "ZZTS-4")
	expect("评分:无", "ZZTS-1,ZZTS-2")
	expect("has:image", "ZZTS-1")
	expect("has:reply", "ZZTS-1,ZZTS-2")
	expect("has:note", "ZZTS-3")
	expect("is:watching", "ZZTS-4")
	expect("is:awaiting", "")
	expect("版本:3.2 平台:android", "ZZTS-1")
	expect("设备:iphone", "ZZTS-2")
	expect("联系方式:1380000", "ZZTS-1,ZZTS-2,ZZTS-3,ZZTS-4")
	expect("创建:今天", "ZZTS-1,ZZTS-2,ZZTS-3,ZZTS-4")
	expect("创建:>30d", "")
	expect("状态:不存在 闪退", "ZZTS-1,ZZTS-2")

	// 内部备注：没有备注权限、与这张单也无关时搜不到它的备注
	expect("渠道密钥", "ZZTS-3")
	expect("渠道密钥", "", ticketdomain.Scope{All: true, AdminID: me})
	expect("渠道密钥", "ZZTS-3", ticketdomain.Scope{All: true, AdminID: me, InternalAppIDs: []int64{appB}})
	expect("渠道密钥", "ZZTS-3", ticketdomain.Scope{All: true, AdminID: other}) // 受理人本人
	expect("has:note", "", ticketdomain.Scope{All: true, AdminID: me})

	// 视图限制：普通关键词受状态限制，写了状态或按编号找时让位
	items, _ := search("会员", all, func(q *ticketdomain.ListQuery) { q.Statuses = []string{"open"}; q.IncludeClosed = false })
	if nos(items) != "" {
		t.Fatalf("普通关键词应受视图状态限制：%s", nos(items))
	}
	items, _ = search("会员 状态:已解决", all, func(q *ticketdomain.ListQuery) { q.Statuses = []string{"open"}; q.IncludeClosed = false })
	if nos(items) != "ZZTS-3" {
		t.Fatalf("写了状态时以搜索为准：%s", nos(items))
	}
	items, _ = search(itoa64(ids["ZZTS-4"]), all, func(q *ticketdomain.ListQuery) { q.Statuses = []string{"open"}; q.IncludeClosed = false })
	if len(items) == 0 || items[0].TicketNo != "ZZTS-4" {
		t.Fatalf("按编号找单不受视图限制，且这张排最前：%s", nos(items))
	}

	// 命中片段：关键词只在回复里出现时带出那条回复
	items, _ = search("复现", all)
	if len(items) != 1 || items[0].SearchHit == nil || items[0].SearchHit.MessageID != replyHit || !strings.Contains(items[0].SearchHit.Snippet, "复现") {
		t.Fatalf("命中片段不对：%+v", items)
	}
	items, _ = search("渠道密钥", all)
	if len(items) != 1 || items[0].SearchHit == nil || !items[0].SearchHit.Internal {
		t.Fatalf("命中在内部备注里要标出来：%+v", items)
	}

	// 相关度：标题命中的排在只有会话命中的前面
	items, _ = search("闪退", all, func(q *ticketdomain.ListQuery) { q.SortBy = "relevance" })
	if len(items) < 2 || items[0].TicketNo != "ZZTS-1" {
		t.Fatalf("标题命中应排前：%s", nos(items))
	}

	// 按状态分的命中数：不受视图状态限制
	_, query := search("闪退", all, func(q *ticketdomain.ListQuery) { q.Statuses = []string{"resolved"}; q.IncludeClosed = false })
	facets, err := repo.TicketSearchFacets(ctx, query, all)
	if err != nil {
		t.Fatal(err)
	}
	if facets.Statuses["open"] != 1 || facets.Statuses["processing"] != 1 || facets.Total != 2 {
		t.Fatalf("按状态分的命中数不对：%+v", facets)
	}

	// 导出走同一套搜索
	query = ticketdomain.ListQuery{Kind: "feedback", Keyword: "优先级:紧急 闪退", IncludeClosed: true, SortBy: "relevance"}
	normalizeTicketQuery(&query)
	exported, err := repo.ListTicketsForExport(ctx, query, all, 10)
	if err != nil || nos(exported) != "ZZTS-1" {
		t.Fatalf("导出应按搜索过滤：%s %v", nos(exported), err)
	}

	// 取值建议
	suggest := func(key, prefix string) []ticketdomain.SearchSuggestion {
		t.Helper()
		items, err := repo.SuggestTicketSearchValues(ctx, ticketdomain.SuggestQuery{Key: key, Prefix: prefix, Kind: "feedback"}, all)
		if err != nil {
			t.Fatalf("建议 %s：%v", key, err)
		}
		return items
	}
	if got := suggest(ticketdomain.SearchKeyAssignee, "李"); len(got) != 1 || got[0].Value != "zz_ts_other" || got[0].Label != "李四" {
		t.Fatalf("受理人建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyRequester, "alice"); len(got) != 1 || got[0].Value != "alice_ts" {
		t.Fatalf("提单人建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyApp, "远航"); len(got) != 1 || got[0].Value != itoa64(appA) || got[0].Count != 2 {
		t.Fatalf("应用建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyCategory, ""); len(got) != 1 || got[0].Label != "闪退问题" {
		t.Fatalf("分类建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyTag, "回访"); len(got) != 1 || got[0].Value != "已回访" {
		t.Fatalf("标签建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyVersion, "3."); len(got) != 2 {
		t.Fatalf("版本建议：%+v", got)
	}
	if got := suggest(ticketdomain.SearchKeyGroup, ""); len(got) != 0 {
		t.Fatalf("没有处理组时建议为空：%+v", got)
	}
	// 范围：只能看 appA 的人看不到 appB 的受理人
	scoped, err := repo.SuggestTicketSearchValues(ctx, ticketdomain.SuggestQuery{Key: ticketdomain.SearchKeyAssignee, Kind: "feedback"},
		ticketdomain.Scope{AdminID: other + 1000, AppIDs: []int64{appA}})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range scoped {
		if item.Value == "zz_ts_other" {
			t.Fatalf("建议不应越出可见范围：%+v", scoped)
		}
	}
}
