package service

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// ── 多付金额转入余额（docs/payment-review.md）──
//
// 付款人能改金额的渠道（爱发电自选金额最低 5 元）多付时，订单照常按订单金额履约，
// 多出来的部分作为本金充值记进用户钱包。两个触发点：
//
//	结单时：applyVerifiedResult 履约之后立刻转入
//	后台每 2 分钟：已付款、多付、还没转入的订单补转一次（结单那次失败了，或本功能上线前结单的订单）

const excessCreditBatch = 100

// creditOrderExcess 把一笔订单的多付金额转入余额；没有多付或已经处理过时什么也不做。
// 失败只记日志，由后台补转：多付部分不影响订单本身的结单与履约，不能让渠道因此重推。
func (s *PaymentService) creditOrderExcess(ctx context.Context, orderID int64, orderNo string) bool {
	credit, err := s.pg.CreditPaymentOrderExcess(ctx, orderID)
	if err != nil {
		s.log.Warn("credit overpaid excess to wallet failed",
			zap.String("orderNo", orderNo), zap.Int64("orderId", orderID), zap.Error(err))
		return false
	}
	if credit == nil {
		return false
	}
	s.log.Info("overpaid excess credited to wallet",
		zap.String("orderNo", credit.OrderNo), zap.Int64("appid", credit.AppID), zap.Int64("userId", credit.UserID),
		zap.String("amount", credit.Amount.StringFixed(2)), zap.String("walletTxn", credit.TransactionNo))
	return true
}

// creditPendingExcess 后台补转：已付款、多付、还没转入余额的订单逐笔转入。
func (s *PaymentService) creditPendingExcess() {
	if s.pg == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ids, err := s.pg.ListPaymentOrdersWithPendingExcess(ctx, excessCreditBatch)
	if err != nil {
		s.log.Warn("list orders with pending overpaid excess failed", zap.Error(err))
		return
	}
	done := 0
	for _, id := range ids {
		if s.creditOrderExcess(ctx, id, "") {
			done++
		}
	}
	if done > 0 {
		s.log.Info("credited pending overpaid excess", zap.Int("count", done))
	}
}
