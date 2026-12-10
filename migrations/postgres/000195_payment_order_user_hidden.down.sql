-- +migrate Down
ALTER TABLE payment_orders DROP COLUMN IF EXISTS user_hidden_at;
