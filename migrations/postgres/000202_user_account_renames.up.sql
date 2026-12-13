-- +migrate Up
-- 用户名修改记录（docs/account-setup.md「修改用户名」）。
--
--   user_account_renames  每次改名一行
--     source              self 用户自助修改 / admin 管理员修改。自助修改的冷却期只看 self 行
--     old_account         改名前的用户名
--     reserved_until      旧用户名保留到此刻：之前别人不能注册或改成它，本人可以改回
--
-- 迁移器每次启动都会重跑全部 *.up.sql，语句必须可重复执行。
CREATE TABLE IF NOT EXISTS user_account_renames (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    source VARCHAR(16) NOT NULL,
    old_account VARCHAR(255) NOT NULL,
    new_account VARCHAR(255) NOT NULL,
    reserved_until TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_user_account_renames_user ON user_account_renames (user_id, source, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_user_account_renames_reserved ON user_account_renames (appid, LOWER(old_account), reserved_until);
