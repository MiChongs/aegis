-- +migrate Down
-- 回到只有 5–12 位号码的版本：先把短号用户换回默认号，否则约束加不回去。
UPDATE users SET number = aegis_new_user_number(appid), number_tier = 0 WHERE number < 10000;
DROP TABLE IF EXISTS user_number_settings_log;
DROP INDEX IF EXISTS idx_user_number_history_rule;
ALTER TABLE user_number_history DROP COLUMN IF EXISTS rule_id;
DROP INDEX IF EXISTS idx_users_number_rule;
ALTER TABLE users DROP COLUMN IF EXISTS number_lapse_at;
ALTER TABLE users DROP COLUMN IF EXISTS number_rule;
DROP FUNCTION IF EXISTS aegis_user_number_is_plain(BIGINT, TEXT[]);
CREATE OR REPLACE FUNCTION aegis_new_user_number(p_appid BIGINT) RETURNS BIGINT AS $$
DECLARE
    len INT;
    lo BIGINT;
    span BIGINT;
    raw BIGINT;
    candidate BIGINT;
BEGIN
    SELECT (config->>'defaultLength')::int INTO len FROM user_number_settings WHERE appid = p_appid;
    len := LEAST(GREATEST(COALESCE(len, 9), 8), 12);
    lo := (10::bigint ^ (len - 1))::bigint;
    span := 9 * lo;
    FOR attempt IN 1..64 LOOP
        raw := ('x' || encode(substring(uuid_send(gen_random_uuid()) FROM 9 FOR 8), 'hex'))::bit(64)::bigint;
        candidate := lo + ((raw % span) + span) % span;
        IF aegis_user_number_is_plain(candidate)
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
ALTER TABLE users DROP CONSTRAINT IF EXISTS ck_users_number_range;
ALTER TABLE users ADD CONSTRAINT ck_users_number_range CHECK (number BETWEEN 10000 AND 999999999999);
