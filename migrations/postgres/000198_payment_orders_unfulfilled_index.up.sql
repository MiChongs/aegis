-- +migrate Up
-- 工作台「待处理」与订单台「待履约」：已付款、没退款、还没发放的订单按应用计数并取付款最早的几条。
-- 这类订单只占全表很小一部分，用部分索引。CONCURRENTLY 不能放进事务，一个迁移文件只放这一句。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_payment_orders_unfulfilled ON payment_orders (appid, paid_at)
    WHERE status = 'paid' AND fulfillment_status = 'none' AND refund_status = 'none';
