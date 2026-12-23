package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	financedomain "aegis/internal/domain/finance"
	paymentdomain "aegis/internal/domain/payment"
	walletdomain "aegis/internal/domain/wallet"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 财务报表的数据访问。只做筛选与逐行取数，归日、分组与口径都在 financeengine。
// 金额在 SQL 里换成整数分（列是 NUMERIC(18,2)，乘 100 恒为整数）。

// orderPurposeColumns 推断订单用途需要的四列，配合 orderPurpose 使用
var orderPurposeColumns = fmt.Sprintf(`COALESCE(o.metadata->>'%s', ''), o.provider_type,
	COALESCE(o.metadata, '{}'::jsonb) ?| ARRAY[%s], COALESCE(o.metadata, '{}'::jsonb) ?| ARRAY[%s]`,
	paymentdomain.MetaKeyPurpose, sqlTextList(paymentdomain.VipPlanIDKeys), sqlTextList(paymentdomain.WalletPackageIDKeys))

func sqlTextList(keys []string) string { return "'" + strings.Join(keys, "','") + "'" }

// orderPurpose 与 paymentdomain.InferIntent 同一套判断：写明的用途 → 用途词 → 有套餐 → 有档位
func orderPurpose(purpose, providerType string, hasPlan, hasPackage bool) string {
	if p := paymentdomain.CanonicalPurpose(purpose); p != "" {
		return p
	}
	if p := paymentdomain.CanonicalPurpose(providerType); p != "" {
		return p
	}
	switch {
	case hasPlan:
		return paymentdomain.PurposeVipPurchase
	case hasPackage:
		return paymentdomain.PurposeWalletRecharge
	}
	return financedomain.PurposeGoods
}

func metaCents(raw string) financedomain.Cents {
	d, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return financedomain.FromDecimal(d)
}

// FinanceOrder 报表计算用的一笔已付款订单
type FinanceOrder struct {
	UserID         int64
	Method         string
	Currency       string
	ConfigID       int64
	Purpose        string
	Subject        string
	Amount         financedomain.Cents
	Paid           financedomain.Cents
	PromotionName  string
	PromotionCents financedomain.Cents
	CouponName     string
	CouponCents    financedomain.Cents
	CreatedAt      time.Time
	PaidAt         time.Time
}

// FinanceOrders 逐行给出 [start, end) 内付款的订单（含余额支付）
func (r *Repository) FinanceOrders(ctx context.Context, appID int64, start, end time.Time, fn func(FinanceOrder) error) error {
	query := fmt.Sprintf(`SELECT COALESCE(o.user_id, 0), o.payment_method, UPPER(COALESCE(o.currency, '')), COALESCE(o.config_id, 0),
	COALESCE(o.subject, ''), (o.amount * 100)::bigint, (COALESCE(o.paid_amount, o.amount) * 100)::bigint,
	COALESCE(o.metadata->>'%s', ''), COALESCE(o.metadata->>'%s', ''), COALESCE(o.metadata->>'%s', ''), COALESCE(o.metadata->>'%s', ''),
	o.created_at, o.paid_at, %s
FROM payment_orders o
WHERE o.appid = $1 AND o.status = 'paid' AND o.paid_at >= $2 AND o.paid_at < $3`,
		paymentdomain.MetaKeyPromotionName, paymentdomain.MetaKeyPromotionDiscount,
		paymentdomain.MetaKeyCouponName, paymentdomain.MetaKeyCouponDiscount, orderPurposeColumns)
	return r.reportStream(ctx, query, []any{appID, start, end}, func(rows pgx.Rows) error {
		var o FinanceOrder
		var promo, coupon, purpose, provider string
		var hasPlan, hasPackage bool
		if err := rows.Scan(&o.UserID, &o.Method, &o.Currency, &o.ConfigID, &o.Subject, &o.Amount, &o.Paid,
			&o.PromotionName, &promo, &o.CouponName, &coupon, &o.CreatedAt, &o.PaidAt,
			&purpose, &provider, &hasPlan, &hasPackage); err != nil {
			return err
		}
		o.PromotionCents, o.CouponCents = metaCents(promo), metaCents(coupon)
		o.Purpose = orderPurpose(purpose, provider, hasPlan, hasPackage)
		return fn(o)
	})
}

// FinanceRefund 报表计算用的一笔成功退款
type FinanceRefund struct {
	UserID   int64
	Method   string
	Currency string
	ConfigID int64
	Purpose  string
	Subject  string
	Amount   financedomain.Cents
	At       time.Time
}

// FinanceRefunds 逐行给出 [start, end) 内退款成功的退款单（含退回余额的）
func (r *Repository) FinanceRefunds(ctx context.Context, appID int64, start, end time.Time, fn func(FinanceRefund) error) error {
	query := `SELECT COALESCE(o.user_id, 0), o.payment_method, UPPER(COALESCE(o.currency, '')), COALESCE(o.config_id, 0), COALESCE(o.subject, ''),
	(f.amount * 100)::bigint, COALESCE(f.refunded_at, f.updated_at), ` + orderPurposeColumns + `
FROM payment_refunds f JOIN payment_orders o ON o.id = f.order_id
WHERE f.appid = $1 AND f.status = 'success' AND COALESCE(f.refunded_at, f.updated_at) >= $2 AND COALESCE(f.refunded_at, f.updated_at) < $3`
	return r.reportStream(ctx, query, []any{appID, start, end}, func(rows pgx.Rows) error {
		var x FinanceRefund
		var purpose, provider string
		var hasPlan, hasPackage bool
		if err := rows.Scan(&x.UserID, &x.Method, &x.Currency, &x.ConfigID, &x.Subject, &x.Amount, &x.At,
			&purpose, &provider, &hasPlan, &hasPackage); err != nil {
			return err
		}
		x.Purpose = orderPurpose(purpose, provider, hasPlan, hasPackage)
		return fn(x)
	})
}

// FinanceCreated 某渠道在区间内创建的订单
type FinanceCreated struct {
	Method   string
	Currency string
	ConfigID int64
	Created  int64
	Paid     int64
}

// FinanceCreatedOrders 按渠道统计 [start, end) 内创建的订单与其中付款成功的
func (r *Repository) FinanceCreatedOrders(ctx context.Context, appID int64, start, end time.Time) ([]FinanceCreated, error) {
	var out []FinanceCreated
	err := r.reportStream(ctx, `SELECT o.payment_method, UPPER(COALESCE(o.currency, '')), COALESCE(o.config_id, 0),
	COUNT(*), COUNT(*) FILTER (WHERE o.status = 'paid')
FROM payment_orders o WHERE o.appid = $1 AND o.created_at >= $2 AND o.created_at < $3 AND o.payment_method <> '`+paymentdomain.MethodBalance+`'
GROUP BY 1, 2, 3`, []any{appID, start, end}, func(rows pgx.Rows) error {
		var x FinanceCreated
		if err := rows.Scan(&x.Method, &x.Currency, &x.ConfigID, &x.Created, &x.Paid); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// FinanceReturningPayers 给定用户里在 before 之前就付过款的（余额支付不算）
func (r *Repository) FinanceReturningPayers(ctx context.Context, appID int64, before time.Time, users []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(users))
	if len(users) == 0 {
		return out, nil
	}
	err := r.reportStream(ctx, `SELECT u.id FROM unnest($3::bigint[]) AS u(id)
WHERE EXISTS (SELECT 1 FROM payment_orders o WHERE o.user_id = u.id AND o.appid = $1 AND o.status = 'paid'
	AND o.payment_method <> '`+paymentdomain.MethodBalance+`' AND o.paid_at < $2)`,
		[]any{appID, before, users}, func(rows pgx.Rows) error {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out[id] = true
			return nil
		})
	return out, err
}

// FinanceWalletDay 某一天某类流水的合计
type FinanceWalletDay struct {
	Date  time.Time
	Type  string
	Out   bool
	Count int64
	Cash  financedomain.Cents
	Bonus financedomain.Cents
}

// FinanceWalletFlows 按调用方时区的日历日、流水类型与方向汇总 [start, end) 的钱包流水
func (r *Repository) FinanceWalletFlows(ctx context.Context, appID int64, start, end time.Time, tz string) ([]FinanceWalletDay, error) {
	var out []FinanceWalletDay
	err := r.reportStream(ctx, `SELECT (w.created_at AT TIME ZONE $4)::date, w.type, w.amount < 0, COUNT(*),
	(SUM(w.amount - w.bonus_amount) * 100)::bigint, (SUM(w.bonus_amount) * 100)::bigint
FROM wallet_transactions w WHERE w.appid = $1 AND w.created_at >= $2 AND w.created_at < $3
GROUP BY 1, 2, 3 ORDER BY 1`, []any{appID, start, end, tz}, func(rows pgx.Rows) error {
		var x FinanceWalletDay
		if err := rows.Scan(&x.Date, &x.Type, &x.Out, &x.Count, &x.Cash, &x.Bonus); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// FinanceWalletClosing at 时刻的用户余额合计：现在的余额减去 at 之后的流水。
// 冻结额计入余额 —— AI 调用的暂扣只在两列之间挪动，不写流水。
func (r *Repository) FinanceWalletClosing(ctx context.Context, appID int64, at time.Time) (cash, bonus financedomain.Cents, users int64, err error) {
	err = r.pool.QueryRow(ctx, `WITH now_ AS (
	SELECT COALESCE(SUM(balance + frozen), 0) AS total, COALESCE(SUM(bonus_balance + frozen_bonus), 0) AS bonus,
		COUNT(*) FILTER (WHERE balance + frozen > 0) AS users FROM user_wallets WHERE appid = $1
), later AS (
	SELECT COALESCE(SUM(amount), 0) AS total, COALESCE(SUM(bonus_amount), 0) AS bonus
	FROM wallet_transactions WHERE appid = $1 AND created_at >= $2
)
SELECT ((n.total - n.bonus - l.total + l.bonus) * 100)::bigint, ((n.bonus - l.bonus) * 100)::bigint, n.users FROM now_ n, later l`,
		appID, at).Scan(&cash, &bonus, &users)
	return
}

// FinanceAccounts 用户的账号与昵称
func (r *Repository) FinanceAccounts(ctx context.Context, appID int64, users []int64) (map[int64][2]string, error) {
	out := make(map[int64][2]string, len(users))
	if len(users) == 0 {
		return out, nil
	}
	err := r.reportStream(ctx, `SELECT u.id, COALESCE(u.account, ''), COALESCE(p.nickname, '')
FROM users u LEFT JOIN user_profiles p ON p.user_id = u.id WHERE u.appid = $1 AND u.id = ANY($2)`,
		[]any{appID, users}, func(rows pgx.Rows) error {
			var id int64
			var a, n string
			if err := rows.Scan(&id, &a, &n); err != nil {
				return err
			}
			out[id] = [2]string{a, n}
			return nil
		})
	return out, err
}

// FinanceConfigCurrencies 各支付配置里写明的币种（老订单没有币种列，按下单时的配置推断）
func (r *Repository) FinanceConfigCurrencies(ctx context.Context, appID int64) (map[int64]string, error) {
	out := map[int64]string{}
	err := r.reportStream(ctx, `SELECT id, UPPER(TRIM(COALESCE(config_data->>'currency', ''))) FROM payment_configs WHERE appid = $1`,
		[]any{appID}, func(rows pgx.Rows) error {
			var id int64
			var code string
			if err := rows.Scan(&id, &code); err != nil {
				return err
			}
			out[id] = code
			return nil
		})
	return out, err
}

// ── 明细 ──

// FinanceOrderRecords 按筛选条件逐行给出订单明细，新单在前，最多 limit 行
func (r *Repository) FinanceOrderRecords(ctx context.Context, appID int64, f paymentdomain.OrderFilter, limit int, fn func(financedomain.OrderRecord) error) error {
	where, args := paymentOrderWhere(appID, f)
	args = append(args, limit)
	query := fmt.Sprintf(`SELECT o.order_no, COALESCE(o.provider_order_no, ''), COALESCE(o.user_id, 0),
	COALESCE((SELECT u.account FROM users u WHERE u.id = o.user_id), ''), COALESCE(o.subject, ''), o.payment_method,
	UPPER(COALESCE(o.currency, '')), COALESCE(o.config_id, 0), o.status, o.refund_status, o.fulfillment_status,
	(o.amount * 100)::bigint, (COALESCE(o.paid_amount, CASE WHEN o.status = 'paid' THEN o.amount ELSE 0 END) * 100)::bigint,
	(o.refunded_amount * 100)::bigint, COALESCE(o.metadata->>'%s', ''), COALESCE(o.metadata->>'%s', ''),
	o.created_at, o.paid_at, %s
FROM payment_orders o`, paymentdomain.MetaKeyPromotionDiscount, paymentdomain.MetaKeyCouponDiscount, orderPurposeColumns) +
		where + fmt.Sprintf(" ORDER BY o.id DESC LIMIT $%d", len(args))
	return r.reportStream(ctx, query, args, func(rows pgx.Rows) error {
		var x financedomain.OrderRecord
		var promo, coupon, purpose, provider string
		var hasPlan, hasPackage bool
		if err := rows.Scan(&x.OrderNo, &x.ProviderOrderNo, &x.UserID, &x.Account, &x.Subject, &x.Method,
			&x.Currency, &x.ConfigID, &x.Status, &x.RefundStatus, &x.Fulfillment, &x.Amount, &x.Paid,
			&x.Refunded, &promo, &coupon, &x.CreatedAt, &x.PaidAt, &purpose, &provider, &hasPlan, &hasPackage); err != nil {
			return err
		}
		x.Discount = metaCents(promo) + metaCents(coupon)
		x.Original = x.Amount + x.Discount
		x.Purpose = orderPurpose(purpose, provider, hasPlan, hasPackage)
		return fn(x)
	})
}

// FinanceRefundRecords 按筛选条件逐行给出退款明细
func (r *Repository) FinanceRefundRecords(ctx context.Context, appID int64, q paymentdomain.RefundListQuery, limit int, fn func(financedomain.RefundRecord) error) error {
	where, args := paymentRefundWhere(appID, q)
	args = append(args, limit)
	query := `SELECT f.refund_no, f.order_no, COALESCE(f.provider_refund_no, ''), COALESCE(f.user_id, 0), COALESCE(u.account, ''),
	f.payment_method, UPPER(COALESCE(o.currency, '')), COALESCE(o.config_id, 0), (f.amount * 100)::bigint, f.status, f.reversal_status,
	COALESCE(f.reason, ''), COALESCE(f.operator, ''), f.created_at, f.refunded_at
FROM payment_refunds f LEFT JOIN payment_orders o ON o.id = f.order_id LEFT JOIN users u ON u.id = f.user_id` +
		where + fmt.Sprintf(" ORDER BY f.id DESC LIMIT $%d", len(args))
	return r.reportStream(ctx, query, args, func(rows pgx.Rows) error {
		var x financedomain.RefundRecord
		if err := rows.Scan(&x.RefundNo, &x.OrderNo, &x.ProviderRefundNo, &x.UserID, &x.Account, &x.Method, &x.Currency, &x.ConfigID,
			&x.Amount, &x.Status, &x.Reversal, &x.Reason, &x.Operator, &x.CreatedAt, &x.RefundedAt); err != nil {
			return err
		}
		return fn(x)
	})
}

// FinanceWalletRecords 按筛选条件逐行给出钱包流水。q.End 为闭区间（与流水列表一致）
func (r *Repository) FinanceWalletRecords(ctx context.Context, appID int64, q walletdomain.AdminListQuery, limit int, fn func(financedomain.WalletRecord) error) error {
	where, args := walletAdminWhere(appID, q)
	args = append(args, limit)
	query := `SELECT wt.transaction_no, wt.user_id, COALESCE(u.account, ''), wt.type, wt.title, (wt.amount * 100)::bigint,
	(wt.bonus_amount * 100)::bigint, (wt.balance_before * 100)::bigint, (wt.balance_after * 100)::bigint,
	COALESCE(wt.related_order_no, ''), COALESCE(wt.operator, ''), COALESCE(wt.remark, ''), wt.created_at
FROM wallet_transactions wt LEFT JOIN users u ON u.id = wt.user_id` + where + fmt.Sprintf(" ORDER BY wt.id DESC LIMIT $%d", len(args))
	return r.reportStream(ctx, query, args, func(rows pgx.Rows) error {
		var x financedomain.WalletRecord
		if err := rows.Scan(&x.TransactionNo, &x.UserID, &x.Account, &x.Type, &x.Title, &x.Amount, &x.Bonus, &x.Before, &x.After,
			&x.OrderNo, &x.Operator, &x.Remark, &x.CreatedAt); err != nil {
			return err
		}
		return fn(x)
	})
}

// FinanceVipRecords 逐行给出 [start, end) 内的会员开通记录。userID 为 0 表示全部用户
func (r *Repository) FinanceVipRecords(ctx context.Context, appID, userID int64, start, end *time.Time, limit int, fn func(financedomain.VipRecord) error) error {
	return r.reportStream(ctx, `SELECT v.transaction_no, v.user_id, COALESCE(u.account, ''), v.plan_name, v.duration_days, v.lifetime,
	v.pay_channel, (v.pay_amount * 100)::bigint, COALESCE(v.related_order_no, ''), v.created_at, v.revoked_at
FROM vip_transactions v LEFT JOIN users u ON u.id = v.user_id
WHERE v.appid = $1 AND ($2 = 0 OR v.user_id = $2) AND ($3::timestamptz IS NULL OR v.created_at >= $3) AND ($4::timestamptz IS NULL OR v.created_at < $4)
ORDER BY v.id DESC LIMIT $5`, []any{appID, userID, start, end, limit}, func(rows pgx.Rows) error {
		var x financedomain.VipRecord
		if err := rows.Scan(&x.TransactionNo, &x.UserID, &x.Account, &x.Plan, &x.Days, &x.Lifetime, &x.Channel, &x.Amount,
			&x.OrderNo, &x.CreatedAt, &x.RevokedAt); err != nil {
			return err
		}
		return fn(x)
	})
}

// ── 对账 ──

const reconcileSampleLimit = 50

// reconcileQueries 每项检查给出：订单号、退款单号、用户、涉及金额、应有金额、时间。
// $1 为应用，$2 为检查起点（余额与流水的两项按全量核对，不看起点）。
var reconcileQueries = map[string]string{
	financedomain.CheckReview: `SELECT o.order_no, '', o.user_id, COALESCE(o.paid_amount, 0), o.amount, COALESCE(o.review_at, o.created_at)
		FROM payment_orders o WHERE o.appid = $1 AND o.review_reason IS NOT NULL AND o.created_at >= $2`,
	financedomain.CheckExcess: `SELECT o.order_no, '', o.user_id, o.paid_amount - o.amount, NULL::numeric, o.paid_at
		FROM payment_orders o WHERE o.appid = $1 AND o.status = 'paid' AND o.excess_status IN ('none', 'no_user')
		AND o.paid_amount > o.amount AND o.refund_status = 'none' AND o.paid_at >= $2`,
	financedomain.CheckRefundStuck: `SELECT f.order_no, f.refund_no, f.user_id, f.amount, NULL::numeric, f.created_at
		FROM payment_refunds f WHERE f.appid = $1 AND f.status IN ('pending', 'processing') AND f.created_at < NOW() - INTERVAL '24 hours' AND f.created_at >= $2`,
	// 失败后又退成功的不再提示
	financedomain.CheckRefundFailed: `SELECT f.order_no, f.refund_no, f.user_id, f.amount, NULL::numeric, f.created_at
		FROM payment_refunds f WHERE f.appid = $1 AND f.status = 'failed' AND f.created_at >= $2
		AND NOT EXISTS (SELECT 1 FROM payment_refunds s WHERE s.order_id = f.order_id AND s.id > f.id AND s.status IN ('success', 'pending', 'processing'))`,
	financedomain.CheckReversalFailed: `SELECT f.order_no, f.refund_no, f.user_id, f.amount, NULL::numeric, COALESCE(f.refunded_at, f.created_at)
		FROM payment_refunds f WHERE f.appid = $1 AND f.status = 'success' AND f.reversal_status = 'failed' AND f.created_at >= $2`,
	financedomain.CheckRefundMismatch: `SELECT o.order_no, '', o.user_id, o.refunded_amount, s.total, COALESCE(o.paid_at, o.created_at)
		FROM payment_orders o CROSS JOIN LATERAL (SELECT COALESCE(SUM(f.amount), 0) AS total FROM payment_refunds f WHERE f.order_id = o.id AND f.status = 'success') s
		WHERE o.appid = $1 AND o.status = 'paid' AND o.paid_at >= $2 AND o.refunded_amount <> s.total`,
	financedomain.CheckRechargeMissing: `SELECT o.order_no, '', o.user_id, o.amount, NULL::numeric, o.paid_at
		FROM payment_orders o WHERE o.appid = $1 AND o.status = 'paid' AND o.fulfillment_status = 'done' AND o.user_id IS NOT NULL
		AND o.metadata->>'purpose' = 'wallet_recharge' AND o.paid_at >= $2
		AND NOT EXISTS (SELECT 1 FROM wallet_transactions w WHERE w.related_order_no = o.order_no AND w.type = 'recharge')`,
	financedomain.CheckDuplicate: `SELECT d.order_no, '', d.user_id, d.amount, NULL::numeric, d.paid_at FROM (
			SELECT o.order_no, o.user_id, o.amount, o.paid_at, o.refund_status,
				LAG(o.paid_at) OVER (PARTITION BY o.user_id, o.subject, o.amount, o.payment_method ORDER BY o.paid_at) AS prev
			FROM payment_orders o WHERE o.appid = $1 AND o.status = 'paid' AND o.user_id IS NOT NULL AND o.payment_method <> 'balance' AND o.paid_at >= $2
		) d WHERE d.prev IS NOT NULL AND d.paid_at - d.prev < INTERVAL '5 minutes' AND d.refund_status = 'none'`,
	financedomain.CheckWalletBalance: `SELECT '', '', w.user_id, w.balance + w.frozen, COALESCE(s.total, 0), w.updated_at
		FROM user_wallets w LEFT JOIN (SELECT t.user_id, SUM(t.amount) AS total FROM wallet_transactions t WHERE t.appid = $1 GROUP BY 1) s ON s.user_id = w.user_id
		WHERE w.appid = $1 AND $2::timestamptz IS NOT NULL AND w.balance + w.frozen <> COALESCE(s.total, 0)`,
	// 暂扣期间余额会在没有流水的情况下变小，差额不超过当时的冻结额无法从流水看出来，
	// 因此只核对单条流水自身：变动后 = 变动前 + 变动额
	financedomain.CheckWalletChain: `SELECT COALESCE(t.related_order_no, ''), '', t.user_id, t.balance_after, t.balance_before + t.amount, t.created_at
		FROM wallet_transactions t WHERE t.appid = $1 AND $2::timestamptz IS NOT NULL AND t.balance_after <> t.balance_before + t.amount`,
}

// FinanceReconcile 执行一项对账检查，返回命中数、涉及金额与最近的样本
func (r *Repository) FinanceReconcile(ctx context.Context, appID int64, key string, since time.Time) (count int64, amount financedomain.Cents, samples []financedomain.CheckSample, err error) {
	args := []any{appID, since}
	query, ok := reconcileQueries[key]
	if key == financedomain.CheckUnfulfilled {
		args = append(args, paymentdomain.LegacyIntentMetaKeys(), paymentdomain.LegacyIntentTypes())
		query, ok = `SELECT o.order_no, '', o.user_id, o.amount, NULL::numeric, o.paid_at FROM payment_orders o
			WHERE o.appid = $1 AND o.paid_at >= $2 AND `+fmt.Sprintf(unfulfilledOrderCondition, 3, 4), true
	}
	if !ok {
		return 0, 0, nil, fmt.Errorf("unknown reconcile check %q", key)
	}
	samples = make([]financedomain.CheckSample, 0, 8)
	err = r.reportStream(ctx, `WITH hit (order_no, refund_no, user_id, amount, expected, at) AS (`+query+`)
SELECT h.order_no, h.refund_no, COALESCE(h.user_id, 0), COALESCE(u.account, ''), (h.amount * 100)::bigint, (h.expected * 100)::bigint, h.at,
	COUNT(*) OVER (), (SUM(ABS(h.amount - COALESCE(h.expected, 0))) OVER () * 100)::bigint
FROM hit h LEFT JOIN users u ON u.id = h.user_id ORDER BY h.at DESC LIMIT `+fmt.Sprint(reconcileSampleLimit), args, func(rows pgx.Rows) error {
		var s financedomain.CheckSample
		if err := rows.Scan(&s.OrderNo, &s.RefundNo, &s.UserID, &s.Account, &s.Amount, &s.Expected, &s.At, &count, &amount); err != nil {
			return err
		}
		samples = append(samples, s)
		return nil
	})
	return
}

// FinanceStatementOrders 渠道账单对账用的平台订单：该渠道在 [start, end) 内付款的，加上账单里点名的单号
func (r *Repository) FinanceStatementOrders(ctx context.Context, appID int64, method string, start, end time.Time, numbers []string, fn func(financedomain.OrderRecord) error) error {
	return r.reportStream(ctx, `SELECT o.order_no, COALESCE(o.provider_order_no, ''), COALESCE(o.subject, ''), o.payment_method, o.status,
	(o.amount * 100)::bigint, (COALESCE(o.paid_amount, o.amount) * 100)::bigint, o.created_at, o.paid_at
FROM payment_orders o WHERE o.appid = $1 AND o.payment_method <> 'balance'
	AND ((o.payment_method = $2 AND o.status = 'paid' AND o.paid_at >= $3 AND o.paid_at < $4) OR o.order_no = ANY($5) OR o.provider_order_no = ANY($5))`,
		[]any{appID, method, start, end, numbers}, func(rows pgx.Rows) error {
			var x financedomain.OrderRecord
			if err := rows.Scan(&x.OrderNo, &x.ProviderOrderNo, &x.Subject, &x.Method, &x.Status, &x.Amount, &x.Paid, &x.CreatedAt, &x.PaidAt); err != nil {
				return err
			}
			return fn(x)
		})
}
