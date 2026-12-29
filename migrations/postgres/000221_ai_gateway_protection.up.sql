ALTER TABLE ai_gateway_accounts
    ADD COLUMN IF NOT EXISTS welcome_ip_hash BYTEA,
    ADD COLUMN IF NOT EXISTS welcome_device_hash BYTEA,
    ADD COLUMN IF NOT EXISTS cooldown_until TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_ai_gateway_welcome_day
    ON ai_gateway_accounts(appid, welcome_claimed_at) INCLUDE (welcome_ip_hash, welcome_device_hash)
    WHERE welcome_claimed_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_ai_gateway_cooldown
    ON ai_gateway_accounts(appid, cooldown_until) WHERE cooldown_until IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_ai_gateway_disconnect
    ON ai_gateway_requests(appid, user_id, settled_at)
    WHERE status = 'failed' AND error_code = 'client_closed';
