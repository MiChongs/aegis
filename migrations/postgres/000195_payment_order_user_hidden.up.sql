-- +migrate Up
-- 用户在「我的订单」里删除订单：只记下删除时间，订单本身与账务不动，管理端照常能查到。
-- 只有已过期、支付失败（以及已过有效期还没被置为过期）的订单能删（PaymentService.HideUserOrder）。
-- 删过的订单之后迟到付款变成已支付时，用户侧照常显示（查询条件 user_hidden_at IS NULL OR status = 'paid'）。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。
ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS user_hidden_at TIMESTAMPTZ;
