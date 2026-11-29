-- +migrate Up
-- 冷却加速卡（docs/user-number.md「冷却加速卡」）：第四种号码权益 boost，缩短当前剩余的换号冷却。
--
-- 不改 number_changed_at（那是「上次换号时间」，改了展示就错），另记已加速的秒数：
--   冷却结束 = number_changed_at + cooldownDays − number_cooldown_boost_seconds
-- 用户下一次自己换号（写 number_changed_at 的那几种）时清零。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。

ALTER TABLE users ADD COLUMN IF NOT EXISTS number_cooldown_boost_seconds BIGINT NOT NULL DEFAULT 0;

-- 权益种类加 boost（000165 里是列上的匿名 CHECK，名字由 PG 生成为 user_number_rights_kind_check）。
-- 已经放行 boost 时不动，免得每次启动都重建约束、锁一次表。
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'user_number_rights'::regclass AND conname = 'user_number_rights_kind_check'
          AND pg_get_constraintdef(oid) LIKE '%boost%'
    ) THEN
        ALTER TABLE user_number_rights DROP CONSTRAINT IF EXISTS user_number_rights_kind_check;
        ALTER TABLE user_number_rights ADD CONSTRAINT user_number_rights_kind_check
            CHECK (kind IN ('change', 'ticket', 'draw', 'boost'));
    END IF;
END;
$$;

-- 用卡的幂等：同一个人同一个 requestId（流水 ref）只能有一条 boost 流水。
-- 服务端先锁用户行再查这条流水，唯一索引是最后一道。
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_number_ledger_boost_request
    ON user_number_ledger(appid, user_id, ref) WHERE origin = 'boost' AND ref <> '';
