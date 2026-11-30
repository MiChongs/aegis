-- +migrate Up
-- 机器人查询永久会员的计数（docs/app-integration.md「机器人查询永久会员」）：
-- 每次 POST /api/apps/{appKey}/vip/lifetime 定位到用户就给这个用户加一，应答里的 queryCount 即本次之后的累计值。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。

CREATE TABLE IF NOT EXISTS vip_lifetime_lookups (
    -- 主键同时充当外键索引，删号时级联清掉
    user_id         BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    appid           BIGINT NOT NULL,
    lookup_count    BIGINT NOT NULL DEFAULT 0,
    first_lookup_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_lookup_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
