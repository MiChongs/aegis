-- NULL 跟随输入单价，0 表示该项免费。
ALTER TABLE ai_gateway_models
    ADD COLUMN IF NOT EXISTS cache_read_price NUMERIC(20,6) CHECK (cache_read_price >= 0),
    ADD COLUMN IF NOT EXISTS cache_write_price NUMERIC(20,6) CHECK (cache_write_price >= 0);

ALTER TABLE ai_gateway_requests
    ADD COLUMN IF NOT EXISTS cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cache_write_tokens BIGINT NOT NULL DEFAULT 0;
