package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	ticketdomain "aegis/internal/domain/ticket"
)

// 工单搜索 → SQL。
//
// 解析在 domain/ticket/search.go（纯逻辑），这里只把解析结果翻译成 WHERE 片段、相关度与命中片段。
// 用户写下的值一律走占位符；拼进 SQL 的只有解析出的整数编号与会话里的管理员 ID。
//
// 内部备注只在「能看内部备注」的单上参与匹配（Scope.InternalAll / InternalAppIDs，或与我有关的单），
// 与详情接口 ActionSet.ViewInternal 同一个口径：搜得到就意味着点开看得到那条备注，不会借搜索探出别人的备注。

// ticketOverdueCondition 首响或解决已过期限（与「已超时」视图同口径）。
const ticketOverdueCondition = `((t.first_responded_at IS NULL AND t.first_response_due_at IS NOT NULL AND t.first_response_due_at < NOW())
			OR (t.resolved_at IS NULL AND t.resolve_due_at IS NOT NULL AND t.resolve_due_at < NOW()))`

// 对外可见附件（与列表的附件计数同口径：挂在内部备注与已撤回消息上的不算）
const ticketVisibleAttachmentExists = `EXISTS (SELECT 1 FROM ticket_attachments ta
		LEFT JOIN ticket_messages tm ON tm.id = ta.message_id
		WHERE ta.ticket_id = t.id AND COALESCE(tm.internal, FALSE) = FALSE AND tm.deleted_at IS NULL%s)`

func addTicketArg(args *[]any, value any) string {
	*args = append(*args, value)
	return "$" + strconv.Itoa(len(*args))
}

func ticketLikePattern(text string) string {
	return "%" + escapeLike(text) + "%"
}

func joinInt64(values []int64) string {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return strings.Join(parts, ",")
}

// ticketInternalVisible 当前管理员在这张单上能不能看内部备注。
func ticketInternalVisible(scope ticketdomain.Scope, args *[]any) string {
	if scope.InternalAll {
		return "TRUE"
	}
	parts := make([]string, 0, 2)
	if len(scope.InternalAppIDs) > 0 {
		parts = append(parts, "t.appid = ANY("+addTicketArg(args, scope.InternalAppIDs)+")")
	}
	parts = append(parts, ticketPersonalClause(scope, args))
	return "(" + strings.Join(parts, " OR ") + ")"
}

// ticketMessageCondition 关键词在哪些消息里找：对话内容（对外消息）与 / 或内部备注；"" 表示不搜消息。
func ticketMessageCondition(search *ticketdomain.SearchQuery, scope ticketdomain.Scope, args *[]any) string {
	content := search.SearchesField(ticketdomain.SearchFieldContent)
	note := search.SearchesField(ticketdomain.SearchFieldNote)
	switch {
	case content && note:
		vis := ticketInternalVisible(scope, args)
		if vis == "TRUE" {
			return "TRUE"
		}
		return "(m.internal = FALSE OR " + vis + ")"
	case content:
		return "m.internal = FALSE"
	case note:
		return "(m.internal = TRUE AND " + ticketInternalVisible(scope, args) + ")"
	default:
		return ""
	}
}

// ticketRequesterText 提单人的几种文字：显示名、账号、邮箱、联系方式。
func ticketRequesterText(p string) []string {
	return []string{
		"t.requester_name ILIKE " + p,
		"COALESCE(ru.account, ra.account, '') ILIKE " + p,
		"COALESCE(rp.email, ra.email, '') ILIKE " + p,
		"t.requester_contact ILIKE " + p,
	}
}

func negateClause(clause string, negate bool) string {
	if negate {
		return "NOT COALESCE(" + clause + ", FALSE)"
	}
	return clause
}

// ticketSearchClauses 搜索 → WHERE 片段（之间同时满足）。
func ticketSearchClauses(search *ticketdomain.SearchQuery, scope ticketdomain.Scope, args *[]any) []string {
	if search.Empty() {
		return nil
	}
	clauses := make([]string, 0, len(search.Terms)+len(search.Filters))
	msgCond := ""
	msgCondReady := false
	for _, term := range search.Terms {
		parts := make([]string, 0, 10)
		if term.ID > 0 && (term.IDOnly || !search.RestrictedFields()) {
			parts = append(parts, "t.id = "+addTicketArg(args, term.ID))
		}
		if term.Text != "" {
			p := addTicketArg(args, ticketLikePattern(term.Text))
			if !search.RestrictedFields() {
				parts = append(parts, "t.ticket_no ILIKE "+p)
			}
			if search.SearchesField(ticketdomain.SearchFieldTitle) {
				parts = append(parts, "t.title ILIKE "+p)
			}
			if search.SearchesField(ticketdomain.SearchFieldRequester) {
				parts = append(parts, ticketRequesterText(p)...)
				if term.ID > 0 {
					// 纯数字也可能是提单人的对外 ID 或用户号码
					parts = append(parts, "ru.public_id = "+addTicketArg(args, term.ID), "ru.number = "+addTicketArg(args, term.Text))
				}
			}
			if !msgCondReady {
				msgCond = ticketMessageCondition(search, scope, args)
				msgCondReady = true
			}
			if msgCond != "" {
				parts = append(parts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM ticket_messages m WHERE m.ticket_id = t.id AND m.deleted_at IS NULL AND %s AND m.content ILIKE %s)",
					msgCond, p))
			}
		}
		if len(parts) == 0 {
			continue
		}
		clauses = append(clauses, negateClause("("+strings.Join(parts, " OR ")+")", term.Negate))
	}
	for _, filter := range search.Filters {
		if clause := ticketSearchFilterClause(filter, scope, args); clause != "" {
			clauses = append(clauses, negateClause(clause, filter.Negate))
		}
	}
	return clauses
}

// ticketSearchFilterClause 一个限定条件 → 一个片段（条件内的多个值任一命中）。
func ticketSearchFilterClause(f ticketdomain.SearchFilter, scope ticketdomain.Scope, args *[]any) string {
	parts := make([]string, 0, 4)
	me := strconv.FormatInt(scope.AdminID, 10)
	switch f.Key {
	case ticketdomain.SearchKeyStatus:
		if len(f.Values) > 0 {
			parts = append(parts, "t.status = ANY("+addTicketArg(args, f.Values)+")")
		}
	case ticketdomain.SearchKeyPriority:
		if len(f.Values) > 0 {
			parts = append(parts, "t.priority = ANY("+addTicketArg(args, f.Values)+")")
		}
	case ticketdomain.SearchKeySLA:
		if len(f.Values) > 0 {
			parts = append(parts, "t.sla_state = ANY("+addTicketArg(args, f.Values)+")")
		}
	case ticketdomain.SearchKeySource:
		if len(f.Values) > 0 {
			parts = append(parts, "t.source = ANY("+addTicketArg(args, f.Values)+")")
		}
	case ticketdomain.SearchKeyAssignee:
		if f.Me {
			parts = append(parts, "t.assignee_admin_id = "+me)
		}
		if f.None {
			parts = append(parts, "t.assignee_admin_id IS NULL")
		}
		for _, v := range f.Values {
			p := addTicketArg(args, ticketLikePattern(v))
			parts = append(parts, "(COALESCE(a.display_name, '') ILIKE "+p+" OR COALESCE(a.account, '') ILIKE "+p+" OR COALESCE(a.email, '') ILIKE "+p+")")
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				parts = append(parts, "t.assignee_admin_id = "+addTicketArg(args, id))
			}
		}
	case ticketdomain.SearchKeyRequester:
		if f.Me {
			parts = append(parts, "t.requester_admin_id = "+me)
		}
		for _, v := range f.Values {
			parts = append(parts, ticketRequesterText(addTicketArg(args, ticketLikePattern(v)))...)
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				p := addTicketArg(args, id)
				parts = append(parts, "t.requester_user_id = "+p, "t.requester_admin_id = "+p, "ru.public_id = "+p, "ru.number = "+addTicketArg(args, v))
			}
		}
	case ticketdomain.SearchKeyApp:
		if f.None {
			parts = append(parts, "t.appid = 0")
		}
		for _, v := range f.Values {
			p := addTicketArg(args, ticketLikePattern(v))
			parts = append(parts, "(COALESCE(ap.name, '') ILIKE "+p+" OR COALESCE(ap.app_key, '') ILIKE "+p+")")
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id >= 0 {
				parts = append(parts, "t.appid = "+addTicketArg(args, id))
			}
		}
	case ticketdomain.SearchKeyCategory:
		if f.None {
			parts = append(parts, "t.category_id IS NULL")
		}
		for _, v := range f.Values {
			p := addTicketArg(args, ticketLikePattern(v))
			parts = append(parts, "(COALESCE(c.name, '') ILIKE "+p+" OR COALESCE(c.key, '') ILIKE "+p+")")
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				parts = append(parts, "t.category_id = "+addTicketArg(args, id))
			}
		}
	case ticketdomain.SearchKeyGroup:
		if f.None {
			parts = append(parts, "t.group_id IS NULL")
		}
		for _, v := range f.Values {
			parts = append(parts, "COALESCE(g.name, '') ILIKE "+addTicketArg(args, ticketLikePattern(v)))
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				parts = append(parts, "t.group_id = "+addTicketArg(args, id))
			}
		}
	case ticketdomain.SearchKeyTag:
		if f.None {
			parts = append(parts, "COALESCE(cardinality(t.tags), 0) = 0")
		}
		for _, v := range f.Values {
			// 标签按整词比较、不区分大小写
			parts = append(parts, "EXISTS (SELECT 1 FROM unnest(t.tags) tg WHERE tg ILIKE "+addTicketArg(args, escapeLike(v))+")")
		}
	case ticketdomain.SearchKeyContact:
		for _, v := range f.Values {
			parts = append(parts, "t.requester_contact ILIKE "+addTicketArg(args, ticketLikePattern(v)))
		}
	case ticketdomain.SearchKeyPlatform, ticketdomain.SearchKeyVersion, ticketdomain.SearchKeyDevice:
		// 客户端信息在 metadata.client（反馈提交时写入：platform / version / device）
		for _, v := range f.Values {
			parts = append(parts, fmt.Sprintf("COALESCE(t.metadata->'client'->>'%s', '') ILIKE %s", f.Key, addTicketArg(args, ticketLikePattern(v))))
		}
	case ticketdomain.SearchKeyCreated, ticketdomain.SearchKeyUpdated, ticketdomain.SearchKeyResolved:
		column := map[string]string{
			ticketdomain.SearchKeyCreated:  "t.created_at",
			ticketdomain.SearchKeyUpdated:  "t.updated_at",
			ticketdomain.SearchKeyResolved: "t.resolved_at",
		}[f.Key]
		for _, r := range f.Times {
			bounds := make([]string, 0, 2)
			if r.From != nil {
				bounds = append(bounds, column+" >= "+addTicketArg(args, *r.From))
			}
			if r.To != nil {
				bounds = append(bounds, column+" < "+addTicketArg(args, *r.To))
			}
			if len(bounds) > 0 {
				parts = append(parts, "("+strings.Join(bounds, " AND ")+")")
			}
		}
	case ticketdomain.SearchKeyRating, ticketdomain.SearchKeyMessages, ticketdomain.SearchKeyID:
		column := map[string]string{
			ticketdomain.SearchKeyRating:   "t.rating",
			ticketdomain.SearchKeyMessages: "t.message_count",
			ticketdomain.SearchKeyID:       "t.id",
		}[f.Key]
		if f.None {
			parts = append(parts, column+" IS NULL")
		}
		for _, r := range f.Numbers {
			bounds := make([]string, 0, 2)
			if r.Min != nil {
				bounds = append(bounds, column+" >= "+addTicketArg(args, *r.Min))
			}
			if r.Max != nil {
				bounds = append(bounds, column+" <= "+addTicketArg(args, *r.Max))
			}
			if len(bounds) > 0 {
				parts = append(parts, "("+strings.Join(bounds, " AND ")+")")
			}
		}
	case ticketdomain.SearchKeyIs:
		for _, v := range f.Values {
			switch v {
			case "overdue":
				parts = append(parts, "(t.status IN ('open','processing','pending') AND "+ticketOverdueCondition+")")
			case "assigned":
				parts = append(parts, "t.assignee_admin_id IS NOT NULL")
			case "awaiting":
				// 等客服回复：最后一条是对方说的，且单还在进行中（与收件箱行首色条同口径）
				parts = append(parts, "(t.last_message_role = 'requester' AND t.status IN ('open','processing','pending'))")
			case "locked":
				parts = append(parts, "t.locked")
			case "queued":
				parts = append(parts, "("+ticketQueueWaiting+")")
			case "reopened":
				parts = append(parts, "t.reopened_count > 0")
			case "rated":
				parts = append(parts, "t.rating IS NOT NULL")
			case "watching":
				parts = append(parts, "EXISTS (SELECT 1 FROM ticket_watchers w WHERE w.ticket_id = t.id AND w.admin_id = "+me+")")
			}
		}
	case ticketdomain.SearchKeyHas:
		for _, v := range f.Values {
			switch v {
			case "image":
				parts = append(parts, fmt.Sprintf(ticketVisibleAttachmentExists, " AND ta.kind = 'image'"))
			case "file":
				parts = append(parts, fmt.Sprintf(ticketVisibleAttachmentExists, " AND ta.kind = 'file'"))
			case "attachment":
				parts = append(parts, fmt.Sprintf(ticketVisibleAttachmentExists, ""))
			case "rating":
				parts = append(parts, "t.rating IS NOT NULL")
			case "tag":
				parts = append(parts, "COALESCE(cardinality(t.tags), 0) > 0")
			case "reply":
				parts = append(parts, "EXISTS (SELECT 1 FROM ticket_messages m WHERE m.ticket_id = t.id AND m.author_type = 'agent' AND m.internal = FALSE AND m.deleted_at IS NULL)")
			case "note":
				parts = append(parts, "(EXISTS (SELECT 1 FROM ticket_messages m WHERE m.ticket_id = t.id AND m.internal = TRUE AND m.deleted_at IS NULL) AND "+
					ticketInternalVisible(scope, args)+")")
			}
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// ticketSearchScore 相关度：每个关键词命中在标题 8 分、单号 6 分、提单人 4 分；编号完全相同另由排序最前保证。
// 参数在调用处追加，只用于列表那一句。
func ticketSearchScore(search *ticketdomain.SearchQuery, args *[]any) string {
	if search.Empty() {
		return ""
	}
	parts := make([]string, 0, len(search.Terms))
	for _, term := range search.Terms {
		if term.Negate || term.Text == "" {
			continue
		}
		p := addTicketArg(args, ticketLikePattern(term.Text))
		parts = append(parts, fmt.Sprintf("(CASE WHEN t.title ILIKE %s THEN 8 ELSE 0 END"+
			" + CASE WHEN t.ticket_no ILIKE %s THEN 6 ELSE 0 END"+
			" + CASE WHEN t.requester_name ILIKE %s OR COALESCE(ru.account, ra.account, '') ILIKE %s THEN 4 ELSE 0 END)", p, p, p, p))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " + ")
}

// ticketSearchHitJoin 每张单取第一条命中关键词的消息（列表行显示命中的那句话，点开后定位到这条）。
// 返回 JOIN 片段与追加在 ticketColumns 之后的三列；没有可搜的消息时都为空。
func ticketSearchHitJoin(search *ticketdomain.SearchQuery, scope ticketdomain.Scope, args *[]any) (string, string) {
	terms := search.HighlightTerms()
	if len(terms) == 0 {
		return "", ""
	}
	cond := ticketMessageCondition(search, scope, args)
	if cond == "" {
		return "", ""
	}
	patterns := make([]string, len(terms))
	for i, term := range terms {
		patterns[i] = ticketLikePattern(term)
	}
	join := fmt.Sprintf(`
	LEFT JOIN LATERAL (SELECT m.id, m.content, m.internal FROM ticket_messages m
		WHERE m.ticket_id = t.id AND m.deleted_at IS NULL AND %s AND m.content ILIKE ANY(%s)
		ORDER BY m.id ASC LIMIT 1) hit ON TRUE`, cond, addTicketArg(args, patterns))
	return join, ", hit.id, hit.content, hit.internal"
}

// ticketSearchExactIDs 搜索里按编号找的那几张（排在最前）。
func ticketSearchExactIDs(search *ticketdomain.SearchQuery) []int64 {
	if search == nil {
		return nil
	}
	ids := make([]int64, 0, 2)
	for _, term := range search.Terms {
		if term.ID > 0 && !term.Negate {
			ids = append(ids, term.ID)
		}
	}
	return ids
}

// ─────────────── 取值建议 ───────────────

// SuggestTicketSearchValues 可见范围内某个键的常用取值（按出现次数排），给搜索框补全。
func (r *Repository) SuggestTicketSearchValues(ctx context.Context, query ticketdomain.SuggestQuery, scope ticketdomain.Scope) ([]ticketdomain.SearchSuggestion, error) {
	limit := query.Limit
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	args := make([]any, 0, 8)
	clauses := make([]string, 0, 6)
	if c := ticketScopeClause(scope, &args); c != "" {
		clauses = append(clauses, c)
	}
	if kind := strings.TrimSpace(query.Kind); kind != "" {
		clauses = append(clauses, "t.kind = "+addTicketArg(&args, kind))
	}
	if query.AppID != nil {
		clauses = append(clauses, "t.appid = "+addTicketArg(&args, *query.AppID))
	}
	prefix := strings.TrimSpace(query.Prefix)
	match := func(columns ...string) {
		if prefix == "" {
			return
		}
		p := addTicketArg(&args, ticketLikePattern(prefix))
		parts := make([]string, len(columns))
		for i, column := range columns {
			parts[i] = column + " ILIKE " + p
		}
		clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
	}

	var selectSQL, extraJoin, groupBy string
	switch query.Key {
	case ticketdomain.SearchKeyAssignee:
		clauses = append(clauses, "t.assignee_admin_id IS NOT NULL")
		match("COALESCE(a.display_name, '')", "COALESCE(a.account, '')", "COALESCE(a.email, '')")
		selectSQL = "COALESCE(a.account, ''), COALESCE(NULLIF(a.display_name, ''), a.account, ''), COALESCE(a.account, '')"
		groupBy = "a.id, a.account, a.display_name"
	case ticketdomain.SearchKeyRequester:
		match("t.requester_name", "COALESCE(ru.account, ra.account, '')", "COALESCE(rp.email, ra.email, '')")
		selectSQL = "COALESCE(NULLIF(ru.account, ''), NULLIF(ra.account, ''), t.requester_name), MAX(t.requester_name), MAX(COALESCE(rp.email, ra.email, ''))"
		groupBy = "1"
		clauses = append(clauses, "COALESCE(NULLIF(ru.account, ''), NULLIF(ra.account, ''), t.requester_name) <> ''")
	case ticketdomain.SearchKeyApp:
		match("COALESCE(ap.name, '')", "COALESCE(ap.app_key, '')")
		selectSQL = "t.appid::text, COALESCE(NULLIF(ap.name, ''), CASE WHEN t.appid = 0 THEN '平台内部' ELSE '应用 ' || t.appid END), COALESCE(ap.app_key, '')"
		groupBy = "t.appid, ap.name, ap.app_key"
	case ticketdomain.SearchKeyCategory:
		clauses = append(clauses, "t.category_id IS NOT NULL")
		match("COALESCE(c.name, '')", "COALESCE(c.key, '')")
		selectSQL = "t.category_id::text, COALESCE(c.name, ''), COALESCE(c.key, '')"
		groupBy = "t.category_id, c.name, c.key"
	case ticketdomain.SearchKeyGroup:
		clauses = append(clauses, "t.group_id IS NOT NULL")
		match("COALESCE(g.name, '')")
		selectSQL = "t.group_id::text, COALESCE(g.name, ''), ''"
		groupBy = "t.group_id, g.name"
	case ticketdomain.SearchKeyTag:
		extraJoin = " CROSS JOIN LATERAL unnest(t.tags) tg"
		match("tg")
		selectSQL = "tg, tg, ''"
		groupBy = "tg"
	case ticketdomain.SearchKeyPlatform, ticketdomain.SearchKeyVersion, ticketdomain.SearchKeyDevice:
		column := fmt.Sprintf("COALESCE(t.metadata->'client'->>'%s', '')", query.Key)
		clauses = append(clauses, column+" <> ''")
		match(column)
		selectSQL = column + ", " + column + ", ''"
		groupBy = "1"
	default:
		return []ticketdomain.SearchSuggestion{}, nil
	}
	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}
	args = append(args, limit)
	sql := "SELECT " + selectSQL + ", COUNT(*) " + ticketJoins + extraJoin + where +
		" GROUP BY " + groupBy + fmt.Sprintf(" ORDER BY COUNT(*) DESC, 2 ASC LIMIT $%d", len(args))
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ticketdomain.SearchSuggestion, 0, limit)
	for rows.Next() {
		var item ticketdomain.SearchSuggestion
		if err := rows.Scan(&item.Value, &item.Label, &item.Hint, &item.Count); err != nil {
			return nil, err
		}
		if item.Value == "" {
			continue
		}
		if item.Hint == item.Label {
			item.Hint = ""
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
