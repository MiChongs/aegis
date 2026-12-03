-- +migrate Down
-- 回到 BIGINT 号码：首位为 0 的号存不回去，先把这些用户换成默认号、删掉这些占用与候选。
UPDATE users SET number = aegis_issue_user_number(appid), number_tier = 0, number_rule = '' WHERE number ~ '^0';
DELETE FROM user_number_holds WHERE number ~ '^0';
UPDATE user_number_draws SET status = 'discarded', closed_at = NOW() WHERE status = 'open' AND candidates::text ~ '"number": *"0';
UPDATE user_number_draws SET picked = NULL WHERE picked ~ '^0';
UPDATE user_number_history SET old_number = NULL WHERE old_number ~ '^0';
DELETE FROM user_number_history WHERE new_number ~ '^0';

DROP INDEX IF EXISTS idx_users_short_number;
ALTER TABLE users DROP CONSTRAINT IF EXISTS ck_users_number_range;
ALTER TABLE user_number_holds DROP CONSTRAINT IF EXISTS ck_user_number_holds_digits;

-- 触发器先换回调旧函数（plpgsql 运行时才解析名字，下面会把旧函数建回来）
CREATE OR REPLACE FUNCTION aegis_users_number_assign() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.number IS NULL THEN
        NEW.number := aegis_new_user_number(NEW.appid);
        NEW.number_tier := 0;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP FUNCTION IF EXISTS aegis_issue_user_number(BIGINT);
DROP FUNCTION IF EXISTS aegis_user_number_plain(TEXT, TEXT[]);
DROP FUNCTION IF EXISTS aegis_user_number_plain(TEXT);

ALTER TABLE users ALTER COLUMN number TYPE BIGINT USING number::bigint;
ALTER TABLE user_number_holds ALTER COLUMN number TYPE BIGINT USING number::bigint;
ALTER TABLE user_number_history
    ALTER COLUMN old_number TYPE BIGINT USING old_number::bigint,
    ALTER COLUMN new_number TYPE BIGINT USING new_number::bigint;
ALTER TABLE user_number_draws ALTER COLUMN picked TYPE BIGINT USING picked::bigint;

UPDATE user_number_draws d
   SET candidates = (
       SELECT COALESCE(jsonb_agg(
                  CASE WHEN jsonb_typeof(c->'number') = 'string'
                       THEN jsonb_set(c, '{number}', to_jsonb((c->>'number')::bigint))
                       ELSE c END
                  ORDER BY ord), '[]'::jsonb)
         FROM jsonb_array_elements(d.candidates) WITH ORDINALITY AS t(c, ord))
 WHERE jsonb_typeof(d.candidates) = 'array';

ALTER TABLE users ADD CONSTRAINT ck_users_number_range CHECK (number BETWEEN 1 AND 999999999999);
-- 发号函数回到 BIGINT 版本（000165 与 000186 里的定义）
CREATE OR REPLACE FUNCTION aegis_user_number_is_plain(n BIGINT) RETURNS BOOLEAN AS $$
DECLARE
    s TEXT := n::text;
    tail INT;
BEGIN
    IF s ~ '(\d)\1\1' OR s ~ '(\d)\1(\d)\2' OR s ~ '(\d)(\d)\1\2' THEN
        RETURN FALSE;
    END IF;
    IF s ~ '(0123|1234|2345|3456|4567|5678|6789|9876|8765|7654|6543|5432|4321|3210)' THEN
        RETURN FALSE;
    END IF;
    IF s ~ '(520|1314|168|518)$' THEN
        RETURN FALSE;
    END IF;
    tail := right(s, 4)::int;
    IF tail BETWEEN 1950 AND 2039 THEN
        RETURN FALSE;
    END IF;
    RETURN s <> reverse(s);
END;
$$ LANGUAGE plpgsql IMMUTABLE;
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
