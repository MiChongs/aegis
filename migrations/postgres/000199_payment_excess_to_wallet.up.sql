-- +migrate Up
-- 多付金额转入余额（docs/payment-review.md）。
--
-- 爱发电自选金额最低 5 元：1 元首单月卡、1 元余额充值的付款人只能付 5 元。订单按订单金额履约，
-- 多出来的部分记进用户在该应用的钱包（本金充值，流水幂等键 orderexcess:<订单号>）。
--
--   excess_status       none 未转入（或没有多付）/ credited 已转入 / manual 管理员已在别处补偿 / no_user 没有可转入的钱包
--   excess_credited_at  转入时间
--
-- 已付款、多付、还没转入的订单由后台每 2 分钟补转一次，包括本迁移之前结单的订单。
-- 迁移器每次启动都会重跑全部 *.up.sql，语句必须可重复执行。

ALTER TABLE payment_orders
    ADD COLUMN IF NOT EXISTS excess_status VARCHAR(16) NOT NULL DEFAULT 'none',
    ADD COLUMN IF NOT EXISTS excess_credited_at TIMESTAMPTZ NULL;

-- 还没转入的多付订单：付款之后管理员给这个用户加过、金额正好等于多付部分的余额，视为已经人工补偿，不再自动转入。
-- 上线前客服按单补过 4 元的几笔（1 元单付了 5 元）都是这样处理的。
UPDATE payment_orders o SET excess_status = 'manual'
WHERE o.status = 'paid' AND o.excess_status = 'none'
  AND o.paid_amount IS NOT NULL AND o.paid_amount > o.amount AND o.user_id IS NOT NULL
  AND EXISTS (
      SELECT 1 FROM wallet_transactions w
      WHERE w.user_id = o.user_id AND w.appid = o.appid
        AND w.type = 'admin_adjust' AND w.amount = o.paid_amount - o.amount
        AND w.created_at >= o.paid_at);

-- 后台补转只看已付款、多付、还没处理的订单，这类订单很少，用部分索引。
CREATE INDEX IF NOT EXISTS idx_payment_orders_excess_pending ON payment_orders (paid_at)
    WHERE status = 'paid' AND excess_status = 'none' AND paid_amount > amount;
