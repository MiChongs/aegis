-- +migrate Down
ALTER TABLE payment_orders
    DROP COLUMN IF EXISTS excess_credited_at,
    DROP COLUMN IF EXISTS excess_status;
