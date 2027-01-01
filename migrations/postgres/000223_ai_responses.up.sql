-- 只保存路由、归属和结算进度。正文与流式事件由上游按 store 设置保管。
CREATE TABLE IF NOT EXISTS ai_gateway_responses (
    appid         BIGINT NOT NULL,
    user_id       BIGINT NOT NULL,
    credential_id BIGINT NOT NULL,
    response_id   TEXT NOT NULL,
    config_id     BIGINT NOT NULL,
    model         TEXT NOT NULL,
    upstream      TEXT NOT NULL,
    request_no    TEXT NOT NULL,
    input_estimate BIGINT NOT NULL,
    context_tokens BIGINT NOT NULL DEFAULT 0,
    output_ids    TEXT[] NOT NULL DEFAULT '{}',
    pending       BOOLEAN NOT NULL,
    next_poll     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at    TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '30 days',
    PRIMARY KEY (appid, user_id, credential_id, response_id),
    UNIQUE (config_id, response_id)
);
CREATE INDEX IF NOT EXISTS idx_ai_gateway_responses_poll ON ai_gateway_responses(next_poll) WHERE pending;
CREATE INDEX IF NOT EXISTS idx_ai_gateway_responses_request ON ai_gateway_responses(request_no) WHERE pending;
CREATE INDEX IF NOT EXISTS idx_ai_gateway_responses_expiry ON ai_gateway_responses(expires_at);
CREATE INDEX IF NOT EXISTS idx_ai_gateway_responses_items ON ai_gateway_responses USING gin(output_ids);
