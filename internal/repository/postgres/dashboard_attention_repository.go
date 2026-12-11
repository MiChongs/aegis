package postgres

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 工作台「待处理」的通用取数。
//
// 每一类待处理队列用一份 AttentionSource 描述：从哪张表取、什么条件算待处理、什么算紧急、
// 预览行显示什么。计数与预览由同一段代码按管理员可见的应用范围执行，各队列只写 SQL 片段。
// 片段全部是代码里的常量，不拼接任何请求参数；请求带来的值（应用 ID、管理员 ID）一律走占位符。

// AttentionSource 一类待处理队列的取数描述。
type AttentionSource struct {
	// From FROM 之后的表与连接。含 {app} 时应用范围条件写在那里（子查询先按应用收窄再聚合），否则追加在 Where 后面
	From string
	// AppCol 外层的应用列；空表示这类待办不分应用（发给本人的邀请与审批）
	AppCol string
	// AppFilterCol {app} 处使用的应用列，空时与 AppCol 相同
	AppFilterCol string
	// Where 本队列自己的条件，占位符从 $1 起，取值在 Args
	Where string
	Args  []any
	// At 开始等待的时刻（「最久」按它算）
	At string
	// Due 截止时刻，没有截止的队列留空
	Due string
	// Urgent 紧急条件，空为 FALSE
	Urgent string
	// Facets 额外的聚合列（键 → 聚合表达式），例如「模型已给结论」的条数
	Facets map[string]string
	// ID / Title / Subtitle 预览行的主键、标题与补充说明，都要求非 NULL
	ID       string
	Title    string
	Subtitle string
	// Order 预览排序，空为紧急在前、等得最久在前
	Order string
}

// AttentionScope 计数范围：All 为全部应用，否则只算 AppIDs 里的应用。
type AttentionScope struct {
	All    bool
	AppIDs []int64
}

// Empty 范围里一个应用都没有（不分应用的队列不看这个）。
func (s AttentionScope) Empty() bool {
	return !s.All && len(s.AppIDs) == 0
}

// AttentionAppCount 某个应用下的计数。不分应用的队列 AppID 为 0。
type AttentionAppCount struct {
	AppID    int64
	Count    int64
	Urgent   int64
	OldestAt *time.Time
	Facets   map[string]int64
}

// AttentionItemRow 预览行。
type AttentionItemRow struct {
	ID       string
	AppID    int64
	Title    string
	Subtitle string
	At       time.Time
	DueAt    *time.Time
	Urgent   bool
}

// AttentionAppMeta 应用的展示信息。
type AttentionAppMeta struct {
	ID     int64
	AppKey string
	Name   string
}

// attentionQuery 拼出 FROM ... WHERE ... 部分，返回 SQL 与参数。
func attentionQuery(src AttentionSource, scope AttentionScope) (string, []any) {
	args := append([]any{}, src.Args...)
	// 队列条件整体加括号：条件里有顶层 OR 时，追加的应用范围才能约束到每一支
	where := "TRUE"
	if strings.TrimSpace(src.Where) != "" {
		where = "(" + src.Where + ")"
	}
	from := src.From
	appFilter := ""
	if src.AppCol != "" && !scope.All {
		col := src.AppFilterCol
		if col == "" {
			col = src.AppCol
		}
		args = append(args, scope.AppIDs)
		appFilter = fmt.Sprintf(" AND %s = ANY($%d)", col, len(args))
	}
	if strings.Contains(from, "{app}") {
		from = strings.ReplaceAll(from, "{app}", appFilter)
	} else {
		where += appFilter
	}
	return " FROM " + from + " WHERE " + where, args
}

func attentionUrgent(src AttentionSource) string {
	if strings.TrimSpace(src.Urgent) == "" {
		return "FALSE"
	}
	return src.Urgent
}

func attentionAppExpr(src AttentionSource) string {
	if src.AppCol == "" {
		return "0::bigint"
	}
	return src.AppCol
}

// AttentionCounts 按应用汇总一类队列的条数、紧急条数、最久时刻与额外聚合。
func (r *Repository) AttentionCounts(ctx context.Context, src AttentionSource, scope AttentionScope) ([]AttentionAppCount, error) {
	if src.AppCol != "" && scope.Empty() {
		return nil, nil
	}
	facetKeys := make([]string, 0, len(src.Facets))
	for key := range src.Facets {
		facetKeys = append(facetKeys, key)
	}
	sort.Strings(facetKeys)
	selects := []string{
		attentionAppExpr(src),
		"COUNT(*)",
		"COUNT(*) FILTER (WHERE " + attentionUrgent(src) + ")",
		"MIN(" + src.At + ")",
	}
	for _, key := range facetKeys {
		selects = append(selects, "COALESCE(("+src.Facets[key]+")::bigint, 0)")
	}
	body, args := attentionQuery(src, scope)
	rows, err := r.pool.Query(ctx, "SELECT "+strings.Join(selects, ", ")+body+" GROUP BY 1", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AttentionAppCount{}
	for rows.Next() {
		var item AttentionAppCount
		facets := make([]int64, len(facetKeys))
		dest := []any{&item.AppID, &item.Count, &item.Urgent, &item.OldestAt}
		for i := range facets {
			dest = append(dest, &facets[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if len(facetKeys) > 0 {
			item.Facets = make(map[string]int64, len(facetKeys))
			for i, key := range facetKeys {
				item.Facets[key] = facets[i]
			}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AttentionItems 一类队列里最该先看的几条。
func (r *Repository) AttentionItems(ctx context.Context, src AttentionSource, scope AttentionScope, limit int) ([]AttentionItemRow, error) {
	if src.AppCol != "" && scope.Empty() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 5
	}
	due := "NULL::timestamptz"
	if strings.TrimSpace(src.Due) != "" {
		due = src.Due
	}
	order := src.Order
	if strings.TrimSpace(order) == "" {
		order = "7 DESC, 5 ASC"
	}
	body, args := attentionQuery(src, scope)
	args = append(args, limit)
	query := fmt.Sprintf("SELECT (%s)::text, %s, %s, %s, %s, %s, (%s)%s ORDER BY %s LIMIT $%d",
		src.ID, attentionAppExpr(src), src.Title, src.Subtitle, src.At, due, attentionUrgent(src), body, order, len(args))
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AttentionItemRow{}
	for rows.Next() {
		var item AttentionItemRow
		if err := rows.Scan(&item.ID, &item.AppID, &item.Title, &item.Subtitle, &item.At, &item.DueAt, &item.Urgent); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AttentionAppMetas 一批应用的 appKey 与名称。
func (r *Repository) AttentionAppMetas(ctx context.Context, appIDs []int64) (map[int64]AttentionAppMeta, error) {
	out := make(map[int64]AttentionAppMeta, len(appIDs))
	if len(appIDs) == 0 {
		return out, nil
	}
	rows, err := r.pool.Query(ctx, `SELECT id, COALESCE(app_key, ''), name FROM apps WHERE id = ANY($1)`, appIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var meta AttentionAppMeta
		if err := rows.Scan(&meta.ID, &meta.AppKey, &meta.Name); err != nil {
			return nil, err
		}
		out[meta.ID] = meta
	}
	return out, rows.Err()
}

// AttentionAppIDByKey 按 appKey 找应用 ID，找不到返回 0。
func (r *Repository) AttentionAppIDByKey(ctx context.Context, appKey string) (int64, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `SELECT COALESCE((SELECT id FROM apps WHERE app_key = $1), 0)`, appKey).Scan(&id)
	return id, err
}

// AttentionOwnedAppIDs 管理员自己创建的应用。
func (r *Repository) AttentionOwnedAppIDs(ctx context.Context, adminID int64) ([]int64, error) {
	rows, err := r.pool.Query(ctx, `SELECT id FROM apps WHERE created_by = $1 ORDER BY id`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// UnfulfilledOrderWhere 订单台「待履约」筛选的条件（与 ListPaymentOrders 的 status=unfulfilled 同一条件），
// 占位符从 $first 起，依次是意味着「要发货」的 metadata 键与被老客户端写进 provider_type 的用途词。
func UnfulfilledOrderWhere(first int) string {
	return fmt.Sprintf(unfulfilledOrderCondition, first, first+1)
}

// GovernanceAppealOpenStatuses 平台治理申诉里需要平台处理的状态（待受理、处理中）。
// need_info 在等申诉方补充材料，平台这边暂时不用动手，不算在内。
const GovernanceAppealOpenStatuses = `('pending', 'reviewing')`
