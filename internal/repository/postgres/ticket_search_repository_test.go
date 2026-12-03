package postgres

import (
	"strings"
	"testing"
	"time"

	ticketdomain "aegis/internal/domain/ticket"
)

func searchFor(input string) *ticketdomain.SearchQuery {
	return ticketdomain.ParseSearch(input, time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), time.UTC)
}

func searchClauses(input string, scope ticketdomain.Scope) (string, []any) {
	var args []any
	clauses := ticketSearchClauses(searchFor(input), scope, &args)
	return strings.Join(clauses, " AND "), args
}

func hasArg(args []any, want any) bool {
	for _, arg := range args {
		switch v := arg.(type) {
		case []string:
			if w, ok := want.([]string); ok && strings.Join(v, ",") == strings.Join(w, ",") {
				return true
			}
		default:
			if arg == want {
				return true
			}
		}
	}
	return false
}

func TestTicketSearchNumberKeywords(t *testing.T) {
	sql, args := searchClauses("476", ticketdomain.Scope{All: true})
	if !strings.Contains(sql, "t.id = $") || !hasArg(args, int64(476)) || !hasArg(args, "%476%") {
		t.Fatalf("476 应按编号精确匹配并模糊匹配文字：%s %v", sql, args)
	}
	if !strings.Contains(sql, "ru.public_id = $") || !strings.Contains(sql, "ru.number = $") {
		t.Fatalf("纯数字也应匹配提单人的对外 ID 与号码：%s", sql)
	}

	sql, args = searchClauses("#476", ticketdomain.Scope{All: true})
	if sql != "(t.id = $1)" || len(args) != 1 || args[0] != int64(476) {
		t.Fatalf("#476 只按编号找：%s %v", sql, args)
	}

	query := ticketdomain.ListQuery{Search: searchFor("476")}
	if order := ticketOrderBy(query, 0, ""); !strings.HasPrefix(order, "ORDER BY (t.id IN (476)) DESC, ") {
		t.Fatalf("编号完全相同的应排最前：%s", order)
	}
}

func TestTicketSearchEscapesLikeWildcards(t *testing.T) {
	_, args := searchClauses(`100%_off`, ticketdomain.Scope{All: true})
	if !hasArg(args, `%100\%\_off%`) {
		t.Fatalf("用户写的 %% 与 _ 应按字面匹配：%v", args)
	}
}

func TestTicketSearchNegation(t *testing.T) {
	sql, _ := searchClauses("-广告 -优先级:低", ticketdomain.Scope{All: true})
	if strings.Count(sql, "NOT COALESCE(") != 2 {
		t.Fatalf("排除词与排除条件都应取反且把 NULL 当不满足：%s", sql)
	}
}

func TestTicketSearchInternalNotesFollowPermission(t *testing.T) {
	// 能看全部内部备注：消息不加可见限制
	sql, _ := searchClauses("闪退", ticketdomain.Scope{All: true, InternalAll: true})
	if !strings.Contains(sql, "m.deleted_at IS NULL AND TRUE AND m.content ILIKE") {
		t.Fatalf("有全局内部备注权限时备注照常参与匹配：%s", sql)
	}
	// 只在 7 号应用有备注权限：其它单只搜对外消息，除非与我有关
	sql, args := searchClauses("闪退", ticketdomain.Scope{AppIDs: []int64{7, 8}, AdminID: 3, InternalAppIDs: []int64{7}})
	if !strings.Contains(sql, "(m.internal = FALSE OR (t.appid = ANY(") || !strings.Contains(sql, "t.assignee_admin_id = $") {
		t.Fatalf("备注只在有权限的应用或与我有关的单上匹配：%s", sql)
	}
	if !hasArg(args, int64(3)) {
		t.Fatalf("与我有关的判定要带上当前管理员：%v", args)
	}
	// in:content 只搜对外消息
	sql, _ = searchClauses("in:content 闪退", ticketdomain.Scope{All: true, InternalAll: true})
	if !strings.Contains(sql, "m.internal = FALSE AND m.content") || strings.Contains(sql, "t.title ILIKE") {
		t.Fatalf("in:content 只搜对话内容：%s", sql)
	}
	// in:title 不搜消息
	sql, _ = searchClauses("in:title 闪退", ticketdomain.Scope{All: true})
	if strings.Contains(sql, "ticket_messages") || !strings.Contains(sql, "t.title ILIKE") || strings.Contains(sql, "t.ticket_no") {
		t.Fatalf("in:title 只搜标题：%s", sql)
	}
}

func TestTicketSearchFilters(t *testing.T) {
	scope := ticketdomain.Scope{All: true, AdminID: 9}
	cases := []struct {
		in   string
		want []string
	}{
		{"状态:进行中", []string{"t.status = ANY($1)"}},
		{"受理人:我,无", []string{"t.assignee_admin_id = 9", "t.assignee_admin_id IS NULL"}},
		{"受理人:12", []string{"a.display_name", "t.assignee_admin_id = $2"}},
		{"提单人:alice", []string{"t.requester_name ILIKE $1", "COALESCE(ru.account, ra.account, '') ILIKE $1"}},
		{"应用:无", []string{"t.appid = 0"}},
		{"分类:无", []string{"t.category_id IS NULL"}},
		{"标签:已回访", []string{"unnest(t.tags) tg WHERE tg ILIKE $1"}},
		{"标签:无", []string{"cardinality(t.tags)"}},
		{"创建:2026-11-01", []string{"t.created_at >= $1 AND t.created_at < $2"}},
		{"评分:<3", []string{"t.rating <= $1"}},
		{"评分:无", []string{"t.rating IS NULL"}},
		{"消息数:>10", []string{"t.message_count >= $1"}},
		{"is:overdue", []string{"t.first_response_due_at < NOW()"}},
		{"is:awaiting", []string{"t.last_message_role = 'requester'"}},
		{"is:queued", []string{"t.queued_at IS NOT NULL"}},
		{"is:watching", []string{"w.admin_id = 9"}},
		{"has:image", []string{"ta.kind = 'image'"}},
		{"has:reply", []string{"m.author_type = 'agent'"}},
		{"版本:3.2", []string{"t.metadata->'client'->>'version'"}},
	}
	for _, c := range cases {
		sql, _ := searchClauses(c.in, scope)
		for _, want := range c.want {
			if !strings.Contains(sql, want) {
				t.Errorf("%s 应包含 %q：%s", c.in, want, sql)
			}
		}
	}
}

func TestTicketSearchInvalidFilterIgnored(t *testing.T) {
	sql, _ := searchClauses("状态:不存在", ticketdomain.Scope{All: true})
	if sql != "" {
		t.Fatalf("值不合法的条件不该缩小结果：%s", sql)
	}
}

func TestTicketSearchRelevanceOrder(t *testing.T) {
	var args []any
	search := searchFor("闪退 -广告")
	score := ticketSearchScore(search, &args)
	if strings.Count(score, "CASE WHEN t.title ILIKE") != 1 {
		t.Fatalf("排除词不计分：%s", score)
	}
	order := ticketOrderBy(ticketdomain.ListQuery{Search: search, SortBy: "relevance"}, 0, score)
	if !strings.HasPrefix(order, "ORDER BY (("+score+")) DESC") && !strings.HasPrefix(order, "ORDER BY ("+score+") DESC") {
		t.Fatalf("相关度排序：%s", order)
	}
	if order := ticketOrderBy(ticketdomain.ListQuery{SortBy: "relevance"}, 0, ""); order != "ORDER BY t.updated_at DESC, t.id DESC" {
		t.Fatalf("没有关键词时相关度退回最近更新：%s", order)
	}
}

func TestTicketSearchHitJoin(t *testing.T) {
	var args []any
	join, columns := ticketSearchHitJoin(searchFor("闪退 \"无法登录\" -广告"), ticketdomain.Scope{All: true, InternalAll: true}, &args)
	if !strings.Contains(join, "LEFT JOIN LATERAL") || columns != ", hit.id, hit.content, hit.internal" {
		t.Fatalf("应取命中的第一条消息：%s", join)
	}
	if !hasArg(args, []string{"%无法登录%", "%闪退%"}) {
		t.Fatalf("命中模式只含要高亮的词、长的在前：%v", args)
	}
	if join, _ := ticketSearchHitJoin(searchFor("in:title 闪退"), ticketdomain.Scope{All: true}, &args); join != "" {
		t.Fatalf("只搜标题时不取消息：%s", join)
	}
	if join, _ := ticketSearchHitJoin(searchFor("状态:待受理"), ticketdomain.Scope{All: true}, &args); join != "" {
		t.Fatalf("没有关键词时不取消息：%s", join)
	}
}
