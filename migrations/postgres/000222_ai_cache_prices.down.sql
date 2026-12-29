ALTER TABLE ai_gateway_requests
    DROP COLUMN IF EXISTS cache_read_tokens,
    DROP COLUMN IF EXISTS cache_write_tokens;
ALTER TABLE ai_gateway_models
    DROP COLUMN IF EXISTS cache_read_price,
    DROP COLUMN IF EXISTS cache_write_price;
