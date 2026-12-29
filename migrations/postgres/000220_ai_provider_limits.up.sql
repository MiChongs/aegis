-- 每次通道调用保留最近一分钟的起始时间，并发名额由调用方续期。
CREATE TABLE IF NOT EXISTS ai_provider_leases (
    id BIGSERIAL PRIMARY KEY,
    config_id BIGINT NOT NULL REFERENCES ai_provider_configs(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL,
    active_until TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_ai_provider_leases_config_started ON ai_provider_leases(config_id, started_at);
