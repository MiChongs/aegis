-- +migrate Up
-- 短号申请（docs/user-number.md「短号申请」）：用户在号码页申请一个 1–4 位短号，管理员在意见反馈的「短号申请」页签里发放或不发放。
--
-- 提交即锁号：占用表多一种占用 apply（只给申请人、到期自动失效），同一个号在一个应用里只有一行占用（主键），
-- 两个人不可能同时锁到同一个号。申请表记一条申请从提交到结论的全过程。
--
-- 迁移器每次启动都会重跑全部 *.up.sql，因此所有语句都必须可重复执行。

-- 占用种类加 apply（000165 里是列上的匿名 CHECK，名字由 PG 生成为 user_number_holds_kind_check）。
-- 已经放行 apply 时不动，免得每次启动都重建约束、锁一次表。
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'user_number_holds'::regclass AND conname = 'user_number_holds_kind_check'
          AND pg_get_constraintdef(oid) LIKE '%apply%'
    ) THEN
        ALTER TABLE user_number_holds DROP CONSTRAINT IF EXISTS user_number_holds_kind_check;
        ALTER TABLE user_number_holds ADD CONSTRAINT user_number_holds_kind_check
            CHECK (kind IN ('reserved', 'frozen', 'candidate', 'apply'));
    END IF;
END;
$$;

CREATE TABLE IF NOT EXISTS user_number_applications (
    id          BIGSERIAL PRIMARY KEY,
    appid       BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    -- 申请人注销或被删除后置空，申请留档
    user_id     BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    number      TEXT NOT NULL CHECK (number ~ '^[0-9]{1,4}$'),
    -- 提交时的号码（审核时展示「当前号码」以用户行为准）
    from_number TEXT NOT NULL DEFAULT '',
    reason      TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn', 'expired')),
    -- 不发放的原因（写进站内信）或发放时的备注
    decision_note TEXT NOT NULL DEFAULT '',
    decided_by    TEXT NOT NULL DEFAULT '',
    decided_at    TIMESTAMPTZ NULL,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 每人每个应用同一时间只有一条待审核的申请
CREATE UNIQUE INDEX IF NOT EXISTS uq_user_number_applications_pending
    ON user_number_applications(appid, user_id) WHERE status = 'pending';
-- 审核列表：按应用 + 状态，新的在前
CREATE INDEX IF NOT EXISTS idx_user_number_applications_app_status
    ON user_number_applications(appid, status, created_at DESC, id DESC);
-- 用户端「我的申请」与被拒冷却
CREATE INDEX IF NOT EXISTS idx_user_number_applications_user
    ON user_number_applications(user_id, appid, created_at DESC);
-- 到期巡检
CREATE INDEX IF NOT EXISTS idx_user_number_applications_expiry
    ON user_number_applications(expires_at) WHERE status = 'pending';
