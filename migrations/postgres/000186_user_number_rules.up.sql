-- +migrate Up
-- 号码 1–12 位与会员档位的号码规则（docs/user-number.md「短号」「号码规则」）。
--
--   * 号码位数下限从 5 位放到 1 位：1–4 位短号由应用的短号设置与规则开放，默认谁都拿不到；
--   * users.number_rule 记这个号是按哪条规则取得的（保留策略只约束按规则取得的号），
--     users.number_lapse_at 记失去规则资格后的收回时间（宽限期到了由后台巡检收回）；
--   * 换号记录带上规则；
--   * 发默认号时额外排除规则命中的号：设置里的 plainDeny 是 Go 侧由规则推出的 Postgres 正则（超集），
--     与 aegis_user_number_is_plain 一起判，规则独占或提了等级的号不会被白送给新用户；
--   * 号码设置的改动日志。
--
-- 迁移器只重跑改过的文件，但本文件仍保持可重复执行。

-- 1. 号码范围放到 1–12 位（约束名沿用 000165；已经放宽过就不再重建，免得每次锁表）
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'users'::regclass AND conname = 'ck_users_number_range'
          AND pg_get_constraintdef(oid) LIKE '%10000%'
    ) THEN
        ALTER TABLE users DROP CONSTRAINT ck_users_number_range;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'users'::regclass AND conname = 'ck_users_number_range') THEN
        ALTER TABLE users ADD CONSTRAINT ck_users_number_range CHECK (number BETWEEN 1 AND 999999999999) NOT VALID;
        ALTER TABLE users VALIDATE CONSTRAINT ck_users_number_range;
    END IF;
END;
$$;

-- 2. 取得号码时的规则与收回时间
ALTER TABLE users ADD COLUMN IF NOT EXISTS number_rule TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS number_lapse_at TIMESTAMPTZ NULL;
-- 巡检只看按规则取得号码的人
CREATE INDEX IF NOT EXISTS idx_users_number_rule ON users(appid, id) WHERE number_rule <> '';

ALTER TABLE user_number_history ADD COLUMN IF NOT EXISTS rule_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_user_number_history_rule ON user_number_history(appid, rule_id, created_at DESC) WHERE rule_id <> '';

-- 3. 发号排除：内置规律的超集过滤 + 规则推出的排除正则
CREATE OR REPLACE FUNCTION aegis_user_number_is_plain(n BIGINT, deny TEXT[]) RETURNS BOOLEAN AS $$
DECLARE
    s TEXT := n::text;
    re TEXT;
BEGIN
    IF NOT aegis_user_number_is_plain(n) THEN
        RETURN FALSE;
    END IF;
    IF deny IS NOT NULL THEN
        FOREACH re IN ARRAY deny LOOP
            IF s ~ re THEN
                RETURN FALSE;
            END IF;
        END LOOP;
    END IF;
    RETURN TRUE;
END;
$$ LANGUAGE plpgsql IMMUTABLE;

-- 按应用的默认位数（8–12，缺省 9）发一个空闲的普通号；plainDeny 写错时（不该发生，Go 侧校验过）按没有处理，
-- 不能让建号失败。
CREATE OR REPLACE FUNCTION aegis_new_user_number(p_appid BIGINT) RETURNS BIGINT AS $$
DECLARE
    cfg JSONB;
    len INT;
    deny TEXT[];
    lo BIGINT;
    span BIGINT;
    raw BIGINT;
    candidate BIGINT;
    plain BOOLEAN;
BEGIN
    SELECT config INTO cfg FROM user_number_settings WHERE appid = p_appid;
    len := LEAST(GREATEST(COALESCE((cfg->>'defaultLength')::int, 9), 8), 12);
    IF cfg IS NOT NULL AND jsonb_typeof(cfg->'plainDeny') = 'array' THEN
        SELECT array_agg(value) INTO deny FROM jsonb_array_elements_text(cfg->'plainDeny');
    END IF;
    lo := (10::bigint ^ (len - 1))::bigint;
    span := 9 * lo;
    FOR attempt IN 1..64 LOOP
        raw := ('x' || encode(substring(uuid_send(gen_random_uuid()) FROM 9 FOR 8), 'hex'))::bit(64)::bigint;
        candidate := lo + ((raw % span) + span) % span;
        BEGIN
            plain := aegis_user_number_is_plain(candidate, deny);
        EXCEPTION WHEN invalid_regular_expression THEN
            plain := aegis_user_number_is_plain(candidate);
        END;
        IF plain
           AND NOT EXISTS (SELECT 1 FROM users WHERE appid = p_appid AND number = candidate)
           AND NOT EXISTS (SELECT 1 FROM user_number_holds h
                           WHERE h.appid = p_appid AND h.number = candidate
                             AND (h.expires_at IS NULL OR h.expires_at > NOW())) THEN
            RETURN candidate;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'aegis_new_user_number: no free number for app % after 64 attempts', p_appid;
END;
$$ LANGUAGE plpgsql VOLATILE;

-- 4. 号码设置的改动日志（谁、什么时候、改了什么；before / after 是整份设置）
CREATE TABLE IF NOT EXISTS user_number_settings_log (
    id         BIGSERIAL PRIMARY KEY,
    appid      BIGINT NOT NULL,
    operator   TEXT NOT NULL DEFAULT '',
    summary    JSONB NOT NULL DEFAULT '[]'::jsonb,
    before     JSONB NOT NULL DEFAULT '{}'::jsonb,
    after      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_user_number_settings_log_app ON user_number_settings_log(appid, created_at DESC, id DESC);
