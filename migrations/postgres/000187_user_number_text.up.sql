-- +migrate Up
-- 号码改成数字串（docs/user-number.md「首位为 0 的号码」）。
--
-- 号码一直是 BIGINT：「007」和「7」存进去是同一个值，一位的「0」根本存不了。号码是给人看、给人念的名字，
-- 不参与任何算术，所以这里把它整体换成 TEXT，约束改为 1–12 位纯数字（首位可以是 0）：
--   * users.number、user_number_holds.number、user_number_history.old_number / new_number、
--     user_number_draws.picked 改为 TEXT；
--   * user_number_draws.candidates 里每个候选的 number 由 JSON 数字改成 JSON 字符串（接口返回的形状同步改成字符串）；
--   * 发号换成 TEXT 版本的新函数 aegis_issue_user_number / aegis_user_number_plain，旧的 BIGINT 版本删掉。
--     默认号仍然首位不为 0：首位为 0 的号是「零字头」规律（默认精品），由应用设置 leadingZero 决定用户能不能拿
--     （allow / admin / deny），不会被白送。
--
-- 新函数换了名字、约束沿用 ck_users_number_range 这个名字，都是为了让 000165 / 000186 在本迁移之后重跑时
-- （测试会把全部迁移连跑两遍）不撞上：它们重建的 BIGINT 版函数与触发器会在本文件重跑时再被换回来，
-- 它们「约束不存在才加」的那段看到同名约束就跳过。迁移器只重跑新增或内容变了的文件；这里的每一步仍可重复执行。

-- 1. 先去掉按数值写的范围约束（BIGINT 上的大小比较换到 TEXT 上不成立）；已经是正则约束时不动
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_constraint
               WHERE conrelid = 'users'::regclass AND conname = 'ck_users_number_range'
                 AND pg_get_constraintdef(oid) NOT LIKE '%~%') THEN
        ALTER TABLE users DROP CONSTRAINT ck_users_number_range;
    END IF;
END;
$$;

-- 2. 列类型。唯一索引 uq_users_app_number、PRIMARY KEY (appid, number) 随列一起重建
DO $$
BEGIN
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'number') = 'bigint' THEN
        ALTER TABLE users ALTER COLUMN number TYPE TEXT USING number::text;
    END IF;
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'user_number_holds' AND column_name = 'number') = 'bigint' THEN
        ALTER TABLE user_number_holds ALTER COLUMN number TYPE TEXT USING number::text;
    END IF;
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'user_number_history' AND column_name = 'new_number') = 'bigint' THEN
        ALTER TABLE user_number_history
            ALTER COLUMN old_number TYPE TEXT USING old_number::text,
            ALTER COLUMN new_number TYPE TEXT USING new_number::text;
    END IF;
    IF (SELECT data_type FROM information_schema.columns
        WHERE table_schema = current_schema() AND table_name = 'user_number_draws' AND column_name = 'picked') = 'bigint' THEN
        ALTER TABLE user_number_draws ALTER COLUMN picked TYPE TEXT USING picked::text;
    END IF;
END;
$$;

-- 3. 摇号单里的候选：number 由 JSON 数字改成 JSON 字符串（已经是字符串的不动）
UPDATE user_number_draws d
   SET candidates = (
       SELECT COALESCE(jsonb_agg(
                  CASE WHEN jsonb_typeof(c->'number') = 'number'
                       THEN jsonb_set(c, '{number}', to_jsonb(c->>'number'))
                       ELSE c END
                  ORDER BY ord), '[]'::jsonb)
         FROM jsonb_array_elements(d.candidates) WITH ORDINALITY AS t(c, ord))
 WHERE jsonb_typeof(d.candidates) = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(d.candidates) c WHERE jsonb_typeof(c->'number') = 'number');

-- 4. 新约束：1–12 位纯数字，首位可以是 0（名字沿用 ck_users_number_range）
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'users'::regclass AND conname = 'ck_users_number_range') THEN
        ALTER TABLE users ADD CONSTRAINT ck_users_number_range CHECK (number ~ '^[0-9]{1,12}$') NOT VALID;
        ALTER TABLE users VALIDATE CONSTRAINT ck_users_number_range;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'user_number_holds'::regclass AND conname = 'ck_user_number_holds_digits') THEN
        ALTER TABLE user_number_holds ADD CONSTRAINT ck_user_number_holds_digits CHECK (number ~ '^[0-9]{1,12}$') NOT VALID;
        ALTER TABLE user_number_holds VALIDATE CONSTRAINT ck_user_number_holds_digits;
    END IF;
END;
$$;

-- 5. 发号：TEXT 版本的新函数，建号触发器改调它，旧的 BIGINT 版本删掉

-- 默认位数下的「普通号」过滤（Go 侧规律目录的超集，改规律时两边一起改；TestPlainFilterIsSuperset 钉住）：
-- 首位为 0、三连同号、AABB / ABAB 形（不论 A、B 是否相同）、四位顺子、吉利尾号、年份尾号、回文
CREATE OR REPLACE FUNCTION aegis_user_number_plain(s TEXT) RETURNS BOOLEAN AS $$
DECLARE
    tail INT;
BEGIN
    IF s !~ '^[1-9][0-9]*$' THEN
        RETURN FALSE;
    END IF;
    IF s ~ '(\d)\1\1' OR s ~ '(\d)\1(\d)\2' OR s ~ '(\d)(\d)\1\2' THEN
        RETURN FALSE;
    END IF;
    IF s ~ '(0123|1234|2345|3456|4567|5678|6789|9876|8765|7654|6543|5432|4321|3210)' THEN
        RETURN FALSE;
    END IF;
    IF s ~ '(520|1314|168|518)$' THEN
        RETURN FALSE;
    END IF;
    IF length(s) >= 4 THEN
        tail := right(s, 4)::int;
        IF tail BETWEEN 1950 AND 2039 THEN
            RETURN FALSE;
        END IF;
    END IF;
    RETURN s <> reverse(s);
END;
$$ LANGUAGE plpgsql IMMUTABLE;

-- 内置规律的超集过滤 + 规则推出的排除正则（settings.plainDeny）
CREATE OR REPLACE FUNCTION aegis_user_number_plain(s TEXT, deny TEXT[]) RETURNS BOOLEAN AS $$
DECLARE
    re TEXT;
BEGIN
    IF NOT aegis_user_number_plain(s) THEN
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

-- 按应用的默认位数（8–12，缺省 9）发一个空闲的普通号，首位不为 0；plainDeny 写错时（不该发生，Go 侧校验过）
-- 按没有处理，不能让建号失败。
CREATE OR REPLACE FUNCTION aegis_issue_user_number(p_appid BIGINT) RETURNS TEXT AS $$
DECLARE
    cfg JSONB;
    len INT;
    deny TEXT[];
    lo BIGINT;
    span BIGINT;
    raw BIGINT;
    candidate TEXT;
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
        candidate := (lo + ((raw % span) + span) % span)::text;
        BEGIN
            plain := aegis_user_number_plain(candidate, deny);
        EXCEPTION WHEN invalid_regular_expression THEN
            plain := aegis_user_number_plain(candidate);
        END;
        IF plain
           AND NOT EXISTS (SELECT 1 FROM users WHERE appid = p_appid AND number = candidate)
           AND NOT EXISTS (SELECT 1 FROM user_number_holds h
                           WHERE h.appid = p_appid AND h.number = candidate
                             AND (h.expires_at IS NULL OR h.expires_at > NOW())) THEN
            RETURN candidate;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'aegis_issue_user_number: no free number for app % after 64 attempts', p_appid;
END;
$$ LANGUAGE plpgsql VOLATILE;

CREATE OR REPLACE FUNCTION aegis_users_number_assign() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.number IS NULL THEN
        NEW.number := aegis_issue_user_number(NEW.appid);
        NEW.number_tier := 0;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP FUNCTION IF EXISTS aegis_new_user_number(BIGINT);
DROP FUNCTION IF EXISTS aegis_user_number_is_plain(BIGINT, TEXT[]);
DROP FUNCTION IF EXISTS aegis_user_number_is_plain(BIGINT);

-- 6. 短号配额按位数数人（length(number) = 位数）：给 1–4 位的号一个部分索引，免得每次换短号都扫整个应用
CREATE INDEX IF NOT EXISTS idx_users_short_number ON users(appid, length(number)) WHERE length(number) <= 4;
