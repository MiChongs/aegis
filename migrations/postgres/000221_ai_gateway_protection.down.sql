DROP INDEX IF EXISTS idx_ai_gateway_disconnect;
DROP INDEX IF EXISTS idx_ai_gateway_cooldown;
DROP INDEX IF EXISTS idx_ai_gateway_welcome_day;
ALTER TABLE ai_gateway_accounts
    DROP COLUMN IF EXISTS welcome_ip_hash,
    DROP COLUMN IF EXISTS welcome_device_hash,
    DROP COLUMN IF EXISTS cooldown_until;
