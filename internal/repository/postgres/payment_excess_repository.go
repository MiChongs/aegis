package postgres

import (
	"context"
	"fmt"

	paymentdomain "aegis/internal/domain/payment"
	walletdomain "aegis/internal/domain/wallet"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ExcessCredit 一笔订单多付金额的转入结果
type ExcessCredit struct {
	OrderNo       string
	AppID         int64
	UserID        int64
	Amount        decimal.Decimal
	TransactionNo string
}

// CreditPaymentOrderExcess 把已付款订单的多付金额（paid_amount - amount）作为本金充值记进用户钱包（单事务，恰好一次）。
//
// 锁序 payment_orders → users → wallets，与回调履约、余额付款同序。订单行加锁后按 excess_status 判定：
// 只有 none 的已付款、未退款、确有多付的订单会入账，入账后置为 credited；钱包流水另有幂等键 orderexcess:<订单号>。
// 订单没有归属用户、或用户已不在该应用时置为 no_user，后台不再重试。没有入账时返回 (nil, nil)。
func (r *Repository) CreditPaymentOrderExcess(ctx context.Context, orderID int64) (*ExcessCredit, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	var (
		appID                              int64
		userID                             *int64
		orderNo, subject, method, clientIP string
		status, refundStatus, excessStatus string
		amount                             decimal.Decimal
		paidAmount                         *decimal.Decimal
	)
	err = tx.QueryRow(ctx, `SELECT appid, user_id, order_no, subject, payment_method, COALESCE(client_ip, ''),
  status, refund_status, excess_status, amount, paid_amount
FROM payment_orders WHERE id = $1 FOR UPDATE`, orderID).Scan(
		&appID, &userID, &orderNo, &subject, &method, &clientIP,
		&status, &refundStatus, &excessStatus, &amount, &paidAmount)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	excess := paymentdomain.OverpaidExcess(amount, paidAmount)
	if status != "paid" || refundStatus != "none" || excessStatus != paymentdomain.ExcessNone || !excess.IsPositive() {
		return nil, nil
	}

	markNoUser := func() (*ExcessCredit, error) {
		if _, err := tx.Exec(ctx, `UPDATE payment_orders SET excess_status = $2, updated_at = NOW() WHERE id = $1`,
			orderID, paymentdomain.ExcessNoUser); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		tx = nil
		return nil, nil
	}
	if userID == nil || *userID <= 0 {
		return markNoUser()
	}
	var lockedUserID int64
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 AND appid = $2 FOR UPDATE`,
		*userID, appID).Scan(&lockedUserID); err != nil {
		if err == pgx.ErrNoRows {
			return markNoUser()
		}
		return nil, err
	}

	result, err := applyWalletChangeTx(ctx, tx, walletdomain.Change{
		UserID:         *userID,
		AppID:          appID,
		Type:           walletdomain.TxnTypeRecharge,
		Amount:         excess,
		RelatedOrderNo: orderNo,
		IdempotencyKey: paymentdomain.ExcessIdempotencyPrefix + orderNo,
		Title:          "多付金额转入余额",
		Remark: fmt.Sprintf("「%s」订单金额 %s，实付 %s", subject,
			amount.StringFixed(2), paidAmount.StringFixed(2)),
		ClientIP: clientIP,
		Metadata: map[string]any{
			"orderNo":       orderNo,
			"paymentMethod": method,
			"orderAmount":   amount.StringFixed(2),
			"paidAmount":    paidAmount.StringFixed(2),
			"reason":        "payment_overpaid",
		},
	})
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_orders SET excess_status = $2, excess_credited_at = NOW(), updated_at = NOW()
WHERE id = $1`, orderID, paymentdomain.ExcessCredited); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	tx = nil
	return &ExcessCredit{OrderNo: orderNo, AppID: appID, UserID: *userID, Amount: excess,
		TransactionNo: result.Transaction.TransactionNo}, nil
}

// ListPaymentOrdersWithPendingExcess 后台补转候选：已付款、未退款、多付了、还没转入余额的订单 ID（老单在前）。
func (r *Repository) ListPaymentOrdersWithPendingExcess(ctx context.Context, limit int) ([]int64, error) {
	if limit < 1 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `SELECT id FROM payment_orders
WHERE status = 'paid' AND excess_status = 'none' AND paid_amount > amount AND refund_status = 'none'
ORDER BY paid_at ASC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
