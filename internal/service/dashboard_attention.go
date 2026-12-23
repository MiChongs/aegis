package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	admindomain "aegis/internal/domain/admin"
	paymentdomain "aegis/internal/domain/payment"
	ticketdomain "aegis/internal/domain/ticket"
	pgrepo "aegis/internal/repository/postgres"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
)

// 工作台「待处理」：把各业务里等着管理员动手的队列汇到一处（docs/dashboard-attention.md）。
//
// 三条约定：
//   - 只给能处理的人看。每类队列挂一个「处理」权限点，按会话展开出的生效权限集（EffectivePermissions，
//     与真实判定同一段代码）算出可见的应用；工单与反馈沿用 TicketService.ResolveScope（含处理组）。
//   - 计数与点进去看到的列表一致。条件与目标页的筛选同一口径，能共用的直接用仓储层导出的同一段条件。
//   - 一类取数失败只标记这一类，其余照常返回。

// 待处理的分组
const (
	AttentionGroupDesk     = "desk"
	AttentionGroupTrade    = "trade"
	AttentionGroupGrant    = "grant"
	AttentionGroupSafety   = "safety"
	AttentionGroupPlatform = "platform"
)

// attentionItemLimit 每类队列带回的预览条数
const attentionItemLimit = 5

// attentionSourceTimeout 单类队列的取数时限
const attentionSourceTimeout = 3 * time.Second

// AttentionReport 待处理汇总。
type AttentionReport struct {
	GeneratedAt time.Time        `json:"generatedAt"`
	Queues      []AttentionQueue `json:"queues"`
	// Alerts 安全提醒：只是需要留意的量，不是一条条待办，不计入待处理总数（仅超管）
	Alerts []AttentionAlert `json:"alerts"`
}

// AttentionQueue 一类待处理队列。
type AttentionQueue struct {
	Key      string           `json:"key"`
	Group    string           `json:"group"`
	Count    int64            `json:"count"`
	Urgent   int64            `json:"urgent"`
	OldestAt *time.Time       `json:"oldestAt,omitempty"`
	Facets   map[string]int64 `json:"facets,omitempty"`
	Apps     []AttentionApp   `json:"apps"`
	Items    []AttentionItem  `json:"items"`
	// Failed 这一类取数失败（数字不可信，界面显示「—」）
	Failed bool `json:"failed,omitempty"`
}

// AttentionApp 队列在某个应用下的分布。
type AttentionApp struct {
	AppID    int64      `json:"appid"`
	AppKey   string     `json:"appKey"`
	Name     string     `json:"name"`
	Count    int64      `json:"count"`
	Urgent   int64      `json:"urgent"`
	OldestAt *time.Time `json:"oldestAt,omitempty"`
}

// AttentionItem 预览的一条。ID 是该业务自己的主键（工单为数字 ID，风控复核单为复核单 ID），前端据此拼深链。
type AttentionItem struct {
	ID       string     `json:"id"`
	AppID    int64      `json:"appid,omitempty"`
	AppKey   string     `json:"appKey,omitempty"`
	AppName  string     `json:"appName,omitempty"`
	Title    string     `json:"title"`
	Subtitle string     `json:"subtitle,omitempty"`
	At       time.Time  `json:"at"`
	DueAt    *time.Time `json:"dueAt,omitempty"`
	Urgent   bool       `json:"urgent,omitempty"`
}

// AttentionAlert 安全提醒（近 24 小时）。
type AttentionAlert struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
}

// AttentionFilter 请求方的应用范围：AppKey 只看一个应用，Owned 只看自己创建的应用，都不给为全部可见应用。
type AttentionFilter struct {
	AppKey string
	Owned  bool
}

// attentionPermScope 处理权限点的作用域
type attentionPermScope int

const (
	attentionScopeApp      attentionPermScope = iota // 应用作用域：按应用逐个判定
	attentionScopePlatform                           // 平台作用域：有则看全部应用
	attentionScopePersonal                           // 发给本人的待办，不看权限点
)

// attentionSpec 一类 SQL 队列。
type attentionSpec struct {
	key        string
	group      string
	permission string
	scope      attentionPermScope
	source     func(access *admindomain.AccessContext) pgrepo.AttentionSource
}

// attentionSpecs SQL 队列目录。工单、反馈与风控复核单另有专门的取数（见 collectTickets / collectRiskCases）。
func attentionSpecs() []attentionSpec {
	return []attentionSpec{
		{key: "number_application", group: AttentionGroupDesk, permission: "app:number:grant", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "user_number_applications a LEFT JOIN users u ON u.id = a.user_id",
					AppCol: "a.appid", Where: "a.status = 'pending' AND a.expires_at > NOW()",
					At: "a.created_at", Due: "a.expires_at",
					ID: "a.id", Title: "a.number", Subtitle: "COALESCE(u.account, '')",
				}
			}},
		{key: "order_unfulfilled", group: AttentionGroupTrade, permission: "payment:write", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					// 后台每 2 分钟自动补发一次，付款超过 30 分钟还没发出去说明自动补发没成功
					From: "payment_orders", AppCol: "appid",
					Where: pgrepo.UnfulfilledOrderWhere(1), Args: unfulfilledOrderArgs(),
					At: "COALESCE(paid_at, created_at)", Urgent: "COALESCE(paid_at, created_at) < NOW() - INTERVAL '30 minutes'",
					// 预览的 ID 用订单号：订单台按订单号搜索，深链直接带上它
					ID: "order_no", Title: "COALESCE(NULLIF(subject, ''), order_no)", Subtitle: "order_no || ' · ' || amount::text",
				}
			}},
		{key: "order_review", group: AttentionGroupTrade, permission: "payment:write", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				// 订单台「待人工处理」（status=review）没有「已处理」这一状态，标记后一直留在筛选里；
				// 这里只算近 30 天标记的，更早的已经过了渠道补单与用户查单的窗口
				return pgrepo.AttentionSource{
					From: "payment_orders", AppCol: "appid",
					Where: "review_reason IS NOT NULL AND status <> 'paid' AND review_at >= NOW() - INTERVAL '30 days'",
					At:    "COALESCE(review_at, created_at)",
					ID:    "order_no", Title: "COALESCE(NULLIF(subject, ''), order_no)",
					Subtitle: "order_no || ' · ' || amount::text || ' / ' || COALESCE(paid_amount::text, '')",
				}
			}},
		{key: "refund_abnormal", group: AttentionGroupTrade, permission: "payment:write", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				// 失败的退款额度已释放，之后没有再发起过才算待处理；处理中超过 24 小时多半是渠道没回调，要手动同步
				return pgrepo.AttentionSource{
					From: "payment_refunds f", AppCol: "f.appid",
					Where: `(f.status = 'failed' AND NOT EXISTS (SELECT 1 FROM payment_refunds n WHERE n.order_id = f.order_id AND n.id > f.id))
OR (f.status IN ('pending', 'processing') AND f.created_at < NOW() - INTERVAL '24 hours')`,
					At: "f.created_at", Urgent: "f.status = 'failed'",
					Facets: map[string]string{"stuck": "COUNT(*) FILTER (WHERE f.status <> 'failed')"},
					ID:     "f.refund_no", Title: "f.order_no",
					Subtitle: "f.amount::text || ' · ' || CASE WHEN f.status = 'failed' THEN '退款失败' ELSE '处理中超过 24 小时' END",
				}
			}},
		{key: "store_redemption", group: AttentionGroupTrade, permission: "app:points_store:fulfill", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "points_store_redemptions r LEFT JOIN users u ON u.id = r.user_id",
					AppCol: "r.appid", Where: "r.status = 'pending'", At: "r.created_at",
					ID: "r.id", Title: "r.item_title", Subtitle: "COALESCE(u.account, '')",
				}
			}},
		{key: "store_gift", group: AttentionGroupTrade, permission: "app:points_store:gift_review", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "points_store_gifts g LEFT JOIN users s ON s.id = g.sender_id LEFT JOIN users t ON t.id = g.recipient_id",
					AppCol: "g.appid", Where: "g.status = 'reviewing'", At: "g.created_at",
					ID: "g.id", Title: "g.item_title", Subtitle: "COALESCE(s.account, '') || ' → ' || COALESCE(t.account, '')",
				}
			}},
		{key: "lottery_fulfill", group: AttentionGroupGrant, permission: "app:lottery:fulfill", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "lottery_draws d LEFT JOIN lottery_activities a ON a.id = d.activity_id LEFT JOIN users u ON u.id = d.user_id",
					AppCol: "d.appid", Where: "d.status = 'pending'", At: "d.created_at",
					ID: "d.id", Title: "COALESCE(NULLIF(d.prize_name, ''), '奖品')",
					Subtitle: "COALESCE(a.name, '') || ' · ' || COALESCE(u.account, '')",
				}
			}},
		{key: "item_grant", group: AttentionGroupGrant, permission: "app:item_grant:fulfill", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "item_grant_records d LEFT JOIN item_grant_rules r ON r.id = d.rule_id LEFT JOIN users u ON u.id = d.user_id",
					AppCol: "d.appid", Where: "d.status IN ('pending', 'failed')", At: "d.created_at", Urgent: "d.status = 'failed'",
					ID: "d.id", Title: "COALESCE(r.name, d.record_no)", Subtitle: "COALESCE(u.account, '') || ' · ' || CASE WHEN d.status = 'failed' THEN '发放失败' ELSE '待人工处理' END",
				}
			}},
		{key: "promo_review", group: AttentionGroupGrant, permission: "app:promo:review", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "promo_submissions s LEFT JOIN promo_campaigns c ON c.id = s.campaign_id LEFT JOIN users u ON u.id = s.user_id",
					AppCol: "s.appid", Where: "s.status = 'pending'", At: "s.created_at",
					ID: "s.id", Title: "COALESCE(c.title, '')", Subtitle: "s.platform || ' · ' || COALESCE(u.account, '')",
				}
			}},
		{key: "level_reward", group: AttentionGroupGrant, permission: "app:level:reward", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "user_level_rewards w LEFT JOIN users u ON u.id = w.user_id",
					AppCol: "w.appid", Where: "w.status = 'failed'", At: "w.created_at", Urgent: "TRUE",
					ID: "w.id", Title: "'Lv.' || w.level::text || ' · ' || w.reward_key", Subtitle: "COALESCE(u.account, '')",
				}
			}},
		{key: "ban_appeal", group: AttentionGroupSafety, permission: "app:user:appeal:review", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "ban_appeals ap LEFT JOIN users u ON u.id = ap.user_id",
					AppCol: "ap.appid", Where: "ap.status IN ('pending', 'reviewing')", At: "ap.created_at",
					Facets: map[string]string{"suggested": "COUNT(*) FILTER (WHERE ap.model_verdict <> '')"},
					ID:     "ap.id", Title: "COALESCE(u.account, '')",
					Subtitle: "CASE ap.model_verdict WHEN 'approve' THEN '模型建议通过' WHEN 'reject' THEN '模型建议驳回' WHEN 'escalate' THEN '模型建议人工复核' ELSE '' END",
				}
			}},
		{key: "account_deletion", group: AttentionGroupSafety, permission: "app:user:deletion:review", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From: "account_deletion_requests d", AppCol: "d.appid", Where: "d.status = 'reviewing'", At: "d.created_at",
					ID: "d.id", Title: "d.account", Subtitle: "COALESCE(NULLIF(d.reason_text, ''), d.reason_code)",
				}
			}},
		{key: "crash_issue", group: AttentionGroupSafety, permission: "app:crash:resolve", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				// 同一类型、同一标题的报告是同一个问题，按问题计数；24 小时内第一次出现的算新问题
				return pgrepo.AttentionSource{
					From: `(SELECT appid, kind, title, COUNT(*) AS n, MIN(occurred_at) AS first_at, MAX(id) AS last_id
FROM app_crash_reports WHERE resolved_at IS NULL {app} GROUP BY appid, kind, title) c`,
					AppCol: "c.appid", AppFilterCol: "appid",
					At: "c.first_at", Urgent: "c.first_at > NOW() - INTERVAL '24 hours'",
					Facets: map[string]string{"reports": "SUM(c.n)"},
					ID:     "c.last_id", Title: "c.title", Subtitle: "c.kind || ' · ' || c.n::text || ' 份报告'",
					Order:  "7 DESC, c.n DESC, 5 ASC",
				}
			}},
		{key: "governance_appeal", group: AttentionGroupPlatform, permission: "platform:appeal:review", scope: attentionScopePlatform,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From: "app_governance_appeals ga", AppCol: "ga.appid", Where: "ga.status IN " + pgrepo.GovernanceAppealOpenStatuses,
					At: "ga.created_at", ID: "ga.id", Title: "LEFT(ga.content, 80)", Subtitle: "ga.submitted_by_name",
				}
			}},
		{key: "governance_notice_review", group: AttentionGroupPlatform, permission: "platform:app:govern", scope: attentionScopePlatform,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From: "app_governance_notices n", AppCol: "n.appid", Where: "n.status = 'submitted'",
					At: "n.updated_at", Due: "n.deadline_at", ID: "n.id", Title: "n.title", Subtitle: "''",
				}
			}},
		{key: "governance_notice_todo", group: AttentionGroupPlatform, permission: "app:governance:appeal", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				// 平台发给本应用的整改通知，等应用方提交材料；截止不足 3 天或已逾期算紧急
				return pgrepo.AttentionSource{
					From: "app_governance_notices n", AppCol: "n.appid", Where: "n.status IN ('open', 'overdue')",
					At: "n.created_at", Due: "n.deadline_at", Urgent: "n.deadline_at < NOW() + INTERVAL '3 days'",
					ID: "n.id", Title: "n.title", Subtitle: "''", Order: "6 ASC",
				}
			}},
		{key: "role_application", group: AttentionGroupPlatform, permission: "role_application:review", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:   "role_applications ra LEFT JOIN users u ON u.id = ra.user_id",
					AppCol: "ra.appid", Where: "ra.status = 'pending'", At: "ra.created_at",
					ID: "ra.id", Title: "ra.requested_role", Subtitle: "COALESCE(u.account, '')",
				}
			}},
		{key: "site_audit", group: AttentionGroupPlatform, permission: "site:audit", scope: attentionScopeApp,
			source: func(*admindomain.AccessContext) pgrepo.AttentionSource {
				// 用户提交或修改后的站点等待审核（审核页「站点审核」同一口径：audit_status = pending）
				return pgrepo.AttentionSource{
					From:   "sites st LEFT JOIN users u ON u.id = st.user_id",
					AppCol: "st.appid", Where: "st.audit_status = 'pending'", At: "st.updated_at",
					ID: "st.id", Title: "COALESCE(NULLIF(st.name, ''), st.url, '')", Subtitle: "COALESCE(u.account, '')",
				}
			}},
		{key: "org_invitation", group: AttentionGroupPlatform, scope: attentionScopePersonal,
			source: func(access *admindomain.AccessContext) pgrepo.AttentionSource {
				return pgrepo.AttentionSource{
					From:  "department_invitations i JOIN organizations o ON o.id = i.org_id LEFT JOIN departments d ON d.id = i.department_id LEFT JOIN admin_accounts a ON a.id = i.inviter_id",
					Where: "i.invitee_id = $1 AND i.status = 'pending' AND i.expires_at > NOW()", Args: []any{access.AdminID},
					At: "i.created_at", Due: "i.expires_at",
					ID: "i.id", Title: "COALESCE(d.name, o.name)", Subtitle: "COALESCE(NULLIF(a.display_name, ''), a.account, '')",
				}
			}},
	}
}

func unfulfilledOrderArgs() []any {
	return []any{paymentdomain.LegacyIntentMetaKeys(), paymentdomain.LegacyIntentTypes()}
}

// SetAttentionDeps 注入待处理汇总要用的服务（在 bootstrap 中调用）。
func (s *DashboardService) SetAttentionDeps(admin *AdminService, tickets *TicketService, risk *RiskService) {
	s.admin, s.tickets, s.risk = admin, tickets, risk
}

// Attention 当前管理员的待处理汇总。
func (s *DashboardService) Attention(ctx context.Context, access *admindomain.AccessContext, filter AttentionFilter) (*AttentionReport, error) {
	if access == nil {
		return nil, errors.New("管理员未认证")
	}
	var mcpKey int64
	if access.MCPKey != nil {
		mcpKey = access.MCPKey.KeyID
	}
	key := fmt.Sprintf("%d|%d|%s|%t", access.AdminID, mcpKey, filter.AppKey, filter.Owned)
	// 同一个人同时打开的几个页签会一起刷新，合并成一次取数；不做过期缓存，处理完回来就是新数字
	value, err, _ := s.attentionFlight.Do(key, func() (any, error) {
		return s.buildAttention(context.WithoutCancel(ctx), access, filter)
	})
	if err != nil {
		return nil, err
	}
	return value.(*AttentionReport), nil
}

func (s *DashboardService) buildAttention(ctx context.Context, access *admindomain.AccessContext, filter AttentionFilter) (*AttentionReport, error) {
	report := &AttentionReport{GeneratedAt: time.Now(), Queues: []AttentionQueue{}, Alerts: []AttentionAlert{}}

	// 请求方的应用范围：nil 为不限
	var narrow []int64
	switch {
	case strings.TrimSpace(filter.AppKey) != "":
		id, err := s.pg.AttentionAppIDByKey(ctx, strings.TrimSpace(filter.AppKey))
		if err != nil {
			return nil, err
		}
		narrow = []int64{id}
	case filter.Owned:
		ids, err := s.pg.AttentionOwnedAppIDs(ctx, access.AdminID)
		if err != nil {
			return nil, err
		}
		narrow = ids
	}
	narrowed := narrow != nil

	var snapshot admindomain.PermissionSnapshot
	if s.admin != nil {
		snapshot = s.admin.EffectivePermissions(ctx, access)
	} else if access.IsSuperAdmin {
		snapshot.All = true
	}

	specs := attentionSpecs()
	queues := make([]*AttentionQueue, 0, len(specs)+4)
	var tasks []func(context.Context, *AttentionQueue) error

	add := func(key, group string, run func(context.Context, *AttentionQueue) error) {
		queues = append(queues, &AttentionQueue{Key: key, Group: group, Apps: []AttentionApp{}, Items: []AttentionItem{}})
		tasks = append(tasks, run)
	}

	if s.tickets != nil {
		for _, kind := range []string{ticketdomain.KindTicket, ticketdomain.KindFeedback} {
			add(kind+"_open", AttentionGroupDesk, func(ctx context.Context, q *AttentionQueue) error {
				return s.collectTickets(ctx, access, kind, narrow, filter, q)
			})
		}
	}
	for _, spec := range specs {
		if spec.scope == attentionScopePersonal {
			// 发给本人的邀请不属于任何应用，按应用看时不出现
			if narrowed {
				continue
			}
			add(spec.key, spec.group, func(ctx context.Context, q *AttentionQueue) error {
				return s.collectSource(ctx, spec.source(access), pgrepo.AttentionScope{All: true}, q)
			})
			continue
		}
		scope, ok := attentionScopeFor(snapshot, spec.permission, spec.scope, narrow, narrowed)
		if !ok {
			continue
		}
		add(spec.key, spec.group, func(ctx context.Context, q *AttentionQueue) error {
			return s.collectSource(ctx, spec.source(access), scope, q)
		})
	}
	// 风控复核：平台权限看全部应用，应用权限只看授权给自己的应用
	if s.risk.Enabled() {
		scope, ok := attentionScopeFor(snapshot, "system:risk:case:review", attentionScopePlatform, narrow, narrowed)
		if !ok {
			scope, ok = attentionScopeFor(snapshot, "app:user:risk:review", attentionScopeApp, narrow, narrowed)
		}
		if ok {
			add("risk_case", AttentionGroupSafety, func(ctx context.Context, q *AttentionQueue) error {
				return s.collectRiskCases(ctx, scope, q)
			})
		}
	}
	// 组织审批：轮到我处理的，审批人由组织自己的流程指定，与平台权限无关
	if !narrowed {
		add("org_approval", AttentionGroupPlatform, func(ctx context.Context, q *AttentionQueue) error {
			return s.collectApprovals(ctx, access.AdminID, q)
		})
	}

	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for i := range queues {
		queue, run := queues[i], tasks[i]
		group.Go(func() error {
			tctx, cancel := context.WithTimeout(gctx, attentionSourceTimeout)
			defer cancel()
			if err := run(tctx, queue); err != nil {
				s.log.Warn("待处理取数失败", zap.String("queue", queue.Key), zap.Error(err))
				*queue = AttentionQueue{Key: queue.Key, Group: queue.Group, Apps: []AttentionApp{}, Items: []AttentionItem{}, Failed: true}
			}
			return nil
		})
	}
	_ = group.Wait()

	if err := s.fillAppMetas(ctx, queues); err != nil {
		s.log.Warn("待处理应用信息读取失败", zap.Error(err))
	}
	for _, queue := range queues {
		if queue.Count > 0 || queue.Failed {
			report.Queues = append(report.Queues, *queue)
		}
	}
	if access.IsSuperAdmin && !narrowed {
		report.Alerts = s.attentionAlerts(ctx)
	}
	return report, nil
}

// attentionScopeFor 处理权限点 → 可见应用范围，再与请求方的范围取交集。
func attentionScopeFor(snapshot admindomain.PermissionSnapshot, permission string, kind attentionPermScope, narrow []int64, narrowed bool) (pgrepo.AttentionScope, bool) {
	scope := pgrepo.AttentionScope{}
	switch {
	case snapshot.All:
		scope.All = true
	case kind == attentionScopePlatform:
		scope.All = slices.Contains(snapshot.Global, permission)
	case slices.Contains(snapshot.AnyApp, permission):
		scope.All = true
	default:
		for raw, permissions := range snapshot.Apps {
			if !slices.Contains(permissions, permission) {
				continue
			}
			if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
				scope.AppIDs = append(scope.AppIDs, id)
			}
		}
		slices.Sort(scope.AppIDs)
	}
	if narrowed {
		if scope.All {
			scope = pgrepo.AttentionScope{AppIDs: append([]int64{}, narrow...)}
		} else {
			scope.AppIDs = slices.DeleteFunc(scope.AppIDs, func(id int64) bool { return !slices.Contains(narrow, id) })
		}
	}
	if scope.Empty() {
		return scope, false
	}
	return scope, true
}

// collectSource 跑一类 SQL 队列：按应用的计数 + 最该先看的几条。
func (s *DashboardService) collectSource(ctx context.Context, src pgrepo.AttentionSource, scope pgrepo.AttentionScope, q *AttentionQueue) error {
	counts, err := s.pg.AttentionCounts(ctx, src, scope)
	if err != nil {
		return err
	}
	for _, row := range counts {
		q.Count += row.Count
		q.Urgent += row.Urgent
		q.OldestAt = earlier(q.OldestAt, row.OldestAt)
		for key, value := range row.Facets {
			if q.Facets == nil {
				q.Facets = map[string]int64{}
			}
			q.Facets[key] += value
		}
		if src.AppCol != "" {
			q.Apps = append(q.Apps, AttentionApp{AppID: row.AppID, Count: row.Count, Urgent: row.Urgent, OldestAt: row.OldestAt})
		}
	}
	if q.Count == 0 {
		return nil
	}
	rows, err := s.pg.AttentionItems(ctx, src, scope, attentionItemLimit)
	if err != nil {
		return err
	}
	for _, row := range rows {
		q.Items = append(q.Items, AttentionItem{
			ID: row.ID, AppID: row.AppID, Title: row.Title, Subtitle: row.Subtitle, At: row.At, DueAt: row.DueAt, Urgent: row.Urgent,
		})
	}
	return nil
}

// collectTickets 工单 / 反馈的待受理：计数取服务台应用栏的同一份汇总，预览取收件箱「待受理」视图最早的几条。
//
// 紧急数只数待受理里已超时的：应用汇总的 overdue 含处理中与等待中的单，拿它配待受理的条数会出现「17 项、超时 30」。
// 条件与收件箱「已超时」视图相同（OverdueOnly），只是状态限定为待受理。
func (s *DashboardService) collectTickets(ctx context.Context, access *admindomain.AccessContext, kind string, narrow []int64, filter AttentionFilter, q *AttentionQueue) error {
	excludeProposals := kind == ticketdomain.KindFeedback
	summaries, err := s.tickets.AppSummaries(ctx, access, kind, excludeProposals)
	if err != nil {
		return err
	}
	var unassigned, mine int64
	for _, item := range summaries {
		if narrow != nil && !slices.Contains(narrow, item.AppID) {
			continue
		}
		unassigned += item.Unassigned
		mine += item.Mine
		if item.Unaccepted == 0 {
			continue
		}
		q.Count += item.Unaccepted
		q.Apps = append(q.Apps, AttentionApp{AppID: item.AppID, AppKey: item.AppKey, Name: item.AppName, Count: item.Unaccepted})
	}
	q.Facets = map[string]int64{"unassigned": unassigned, "mine": mine}
	if q.Count == 0 {
		return nil
	}
	for i := range q.Apps {
		appID := q.Apps[i].AppID
		overdue, err := s.tickets.List(ctx, access, ticketdomain.ListQuery{
			AppID: &appID, Kind: kind, Statuses: []string{ticketdomain.StatusOpen}, OverdueOnly: true,
			Page: 1, Limit: 1, ExcludeProposals: excludeProposals,
		})
		if err != nil {
			return err
		}
		q.Apps[i].Urgent = overdue.Total
		q.Urgent += overdue.Total
	}
	now := time.Now()
	query := ticketdomain.ListQuery{
		Kind: kind, Statuses: []string{ticketdomain.StatusOpen}, SortBy: "created", SortDir: "asc",
		Page: 1, Limit: attentionItemLimit, ExcludeProposals: excludeProposals,
	}
	switch {
	case filter.Owned:
		query.Owned = true
	case len(narrow) == 1:
		appID := narrow[0]
		query.AppID = &appID
	}
	list, err := s.tickets.List(ctx, access, query)
	if err != nil {
		return err
	}
	for _, item := range list.Items {
		at := item.CreatedAt
		q.OldestAt = earlier(q.OldestAt, &at)
		q.Items = append(q.Items, AttentionItem{
			ID: strconv.FormatInt(item.ID, 10), AppID: item.AppID, Title: item.Title,
			Subtitle: strings.TrimSpace(item.TicketNo + " · " + item.RequesterName), At: item.CreatedAt,
			DueAt: item.FirstResponseDueAt, Urgent: ticketOverdue(item, now),
		})
	}
	return nil
}

// ticketOverdue 与仓储层 ticketOverdueCondition 同一判据：首次响应或解决的时限已过且还没做到。
func ticketOverdue(item ticketdomain.Ticket, now time.Time) bool {
	if item.FirstRespondedAt == nil && item.FirstResponseDueAt != nil && item.FirstResponseDueAt.Before(now) {
		return true
	}
	return item.ResolvedAt == nil && item.ResolveDueAt != nil && item.ResolveDueAt.Before(now)
}

// collectApprovals 待我审批的组织审批实例。
func (s *DashboardService) collectApprovals(ctx context.Context, adminID int64, q *AttentionQueue) error {
	total, items, err := s.pg.MyPendingApprovals(ctx, adminID, attentionItemLimit)
	if err != nil {
		return err
	}
	q.Count = total
	for _, item := range items {
		at := item.CreatedAt
		q.OldestAt = earlier(q.OldestAt, &at)
		q.Items = append(q.Items, AttentionItem{ID: item.UUID, Title: item.Summary, Subtitle: item.RequesterName, At: item.CreatedAt})
	}
	return nil
}

// riskCaseStats 风控服务 /v1/cases/stats 的响应里用到的部分
type riskCaseStats struct {
	Pending         int64            `json:"pending"`
	PendingByLevel  map[string]int64 `json:"pendingByLevel"`
	OldestPendingAt *time.Time       `json:"oldestPendingAt"`
}

type riskCaseRow struct {
	ID        int64     `json:"id"`
	AppID     int64     `json:"appId"`
	Scene     string    `json:"scene"`
	Account   string    `json:"account"`
	Score     int       `json:"score"`
	Reasons   []string  `json:"reasons"`
	CreatedAt time.Time `json:"createdAt"`
}

var attentionHTTP = &http.Client{Timeout: attentionSourceTimeout}

// collectRiskCases 风控复核单：风控服务没有按应用的分布，只给总数、高风险数与最近的待复核单。
func (s *DashboardService) collectRiskCases(ctx context.Context, scope pgrepo.AttentionScope, q *AttentionQueue) error {
	base, err := s.risk.AdminBaseURL(ctx)
	if err != nil {
		return err
	}
	if scope.All {
		return s.collectRiskCasesFrom(ctx, base+"/v1", q)
	}
	for _, id := range scope.AppIDs {
		if err := s.collectRiskCasesFrom(ctx, base+"/v1/apps/"+strconv.FormatInt(id, 10), q); err != nil {
			return err
		}
	}
	slices.SortStableFunc(q.Items, func(a, b AttentionItem) int { return a.At.Compare(b.At) })
	q.Items = q.Items[:min(len(q.Items), attentionItemLimit)]
	return nil
}

func (s *DashboardService) collectRiskCasesFrom(ctx context.Context, prefix string, q *AttentionQueue) error {
	var stats riskCaseStats
	if err := s.riskGet(ctx, prefix+"/cases/stats", nil, &stats); err != nil {
		return err
	}
	if stats.Pending == 0 {
		return nil
	}
	q.Count += stats.Pending
	q.Urgent += stats.PendingByLevel["critical"] + stats.PendingByLevel["high"]
	q.OldestAt = earlier(q.OldestAt, stats.OldestPendingAt)
	params := url.Values{"status": {"pending"}, "limit": {strconv.Itoa(attentionItemLimit)}}
	var page struct {
		List []riskCaseRow `json:"list"`
	}
	if err := s.riskGet(ctx, prefix+"/cases", params, &page); err != nil {
		return err
	}
	for _, row := range page.List {
		q.Items = append(q.Items, AttentionItem{
			ID: strconv.FormatInt(row.ID, 10), AppID: row.AppID, Title: row.Scene,
			Subtitle: strings.TrimSpace(row.Account + " · " + strconv.Itoa(row.Score)), At: row.CreatedAt, Urgent: row.Score >= 60,
		})
	}
	return nil
}

func (s *DashboardService) riskGet(ctx context.Context, endpoint string, params url.Values, out any) error {
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Risk-Token", s.risk.InternalToken())
	req.Header.Set("X-Risk-Operator", "dashboard")
	resp, err := attentionHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return fmt.Errorf("风控服务响应无法解析：%w", err)
	}
	if resp.StatusCode != http.StatusOK || envelope.Code != http.StatusOK {
		return fmt.Errorf("风控服务返回 %d：%s", resp.StatusCode, envelope.Message)
	}
	return json.Unmarshal(envelope.Data, out)
}

// fillAppMetas 补齐分布与预览里的 appKey 与应用名，分布按条数从多到少。
func (s *DashboardService) fillAppMetas(ctx context.Context, queues []*AttentionQueue) error {
	ids := []int64{}
	for _, queue := range queues {
		for _, app := range queue.Apps {
			ids = append(ids, app.AppID)
		}
		for _, item := range queue.Items {
			if item.AppID > 0 {
				ids = append(ids, item.AppID)
			}
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	metas, err := s.pg.AttentionAppMetas(ctx, ids)
	for _, queue := range queues {
		for i := range queue.Apps {
			if meta, ok := metas[queue.Apps[i].AppID]; ok {
				queue.Apps[i].AppKey, queue.Apps[i].Name = meta.AppKey, meta.Name
			}
		}
		for i := range queue.Items {
			if meta, ok := metas[queue.Items[i].AppID]; ok {
				queue.Items[i].AppKey, queue.Items[i].AppName = meta.AppKey, meta.Name
			}
		}
		sort.SliceStable(queue.Apps, func(i, j int) bool {
			if queue.Apps[i].Count != queue.Apps[j].Count {
				return queue.Apps[i].Count > queue.Apps[j].Count
			}
			return queue.Apps[i].AppID < queue.Apps[j].AppID
		})
	}
	return err
}

// attentionAlerts 近 24 小时的防火墙拦截与登录失败（登录失败超过 10 次才算激增，与旧工作台同一门槛）。
func (s *DashboardService) attentionAlerts(ctx context.Context) []AttentionAlert {
	alerts := []AttentionAlert{}
	if count, err := s.pg.CountRecentFirewallBlocks(ctx, 24*time.Hour); err == nil && count > 0 {
		alerts = append(alerts, AttentionAlert{Type: "firewall_block", Count: count})
	}
	if count, err := s.pg.CountRecentLoginFailures(ctx, 24*time.Hour); err == nil && count > 10 {
		alerts = append(alerts, AttentionAlert{Type: "login_failed", Count: count})
	}
	return alerts
}

func earlier(current, candidate *time.Time) *time.Time {
	if candidate == nil {
		return current
	}
	if current == nil || candidate.Before(*current) {
		value := *candidate
		return &value
	}
	return current
}
