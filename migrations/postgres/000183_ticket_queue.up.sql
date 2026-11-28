-- +migrate Up
-- 工单排队：按应用开启，新单先进队列，按会员档位与优先级排出处理顺序（docs/ticket-queue.md）。
-- 迁移器每次启动都会重跑全部 *.up.sql，语句必须可重复执行。
--
--   ticket_queue_policies  排队策略，一个应用一行；没有这一行等于未开启（老行为不变）
--   tickets.queue_*        入队时刻、定级快照、排序键、出队时刻
--
-- 「在队列里」= 入过队 + 待受理 + 没有受理人。出队由触发器记时刻：指派、领取、自动派单、
-- 状态改走、批量操作……任何路径都经同一条 UPDATE tickets，不会漏记。

CREATE TABLE IF NOT EXISTS ticket_queue_policies (
    appid BIGINT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    -- 哪些类型进队列：feedback / ticket
    kinds TEXT[] NOT NULL DEFAULT ARRAY['feedback']::TEXT[],
    -- strict 严格分级 / weighted 提前量
    mode VARCHAR(16) NOT NULL DEFAULT 'weighted',
    -- 会员通道：[{"tierId":5,"label":"SVIP 优先通道","boostMinutes":120}]，靠前的档位高
    levels JSONB NOT NULL DEFAULT '[]'::jsonb,
    base_label VARCHAR(48) NOT NULL DEFAULT '普通通道',
    -- 优先级提前量（分钟）：{"urgent":240,"high":60}
    priority_boost JSONB NOT NULL DEFAULT '{}'::jsonb,
    auto_dispatch BOOLEAN NOT NULL DEFAULT FALSE,
    agent_capacity INT NOT NULL DEFAULT 5,
    -- 队列上限，满了新单拒收；0 = 不限
    max_length INT NOT NULL DEFAULT 0,
    show_position BOOLEAN NOT NULL DEFAULT TRUE,
    show_estimate BOOLEAN NOT NULL DEFAULT TRUE,
    notice VARCHAR(400) NOT NULL DEFAULT '',
    updated_by_admin_id BIGINT NULL REFERENCES admin_accounts(id) ON DELETE SET NULL,
    updated_by_name VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE ticket_queue_policies DROP CONSTRAINT IF EXISTS ck_ticket_queue_policies_values;
ALTER TABLE ticket_queue_policies
    ADD CONSTRAINT ck_ticket_queue_policies_values CHECK (
        mode IN ('strict', 'weighted') AND agent_capacity > 0 AND max_length >= 0
    );

-- 外键置空要扫这一列：带索引（删管理员时不全表扫）
CREATE INDEX IF NOT EXISTS idx_ticket_queue_policies_updated_by
    ON ticket_queue_policies(updated_by_admin_id) WHERE updated_by_admin_id IS NOT NULL;

-- 入队时刻（首次入队；中途出队又回来的保留原位，不重新排到队尾）
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queued_at TIMESTAMPTZ NULL;
-- 出队时刻（触发器维护）
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_left_at TIMESTAMPTZ NULL;
-- 定级依据的档位快照（不挂外键：档位改名、删掉后照样按入队时的记录排）
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_tier_id BIGINT NULL;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_level VARCHAR(48) NOT NULL DEFAULT '';
-- 排序键：queue_pinned DESC, queue_rank DESC, queue_order_at ASC, id ASC
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_rank INT NOT NULL DEFAULT 0;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_order_at TIMESTAMPTZ NULL;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS queue_pinned BOOLEAN NOT NULL DEFAULT FALSE;

-- 在排的单：位置计算与取队首都只扫这个部分索引
CREATE INDEX IF NOT EXISTS idx_tickets_queue_waiting
    ON tickets (appid, kind, queue_pinned DESC, queue_rank DESC, queue_order_at ASC, id ASC)
    WHERE status = 'open' AND assignee_admin_id IS NULL AND queued_at IS NOT NULL;
-- 出队记录：处理速度（预计等待）与平均等待统计
CREATE INDEX IF NOT EXISTS idx_tickets_queue_left
    ON tickets (appid, kind, queue_left_at)
    WHERE queue_left_at IS NOT NULL;

CREATE OR REPLACE FUNCTION tickets_queue_track() RETURNS trigger AS $$
DECLARE
    was_waiting BOOLEAN;
    is_waiting BOOLEAN;
BEGIN
    IF NEW.queued_at IS NULL THEN
        RETURN NEW;
    END IF;
    is_waiting := NEW.status = 'open' AND NEW.assignee_admin_id IS NULL;
    was_waiting := OLD.queued_at IS NOT NULL AND OLD.status = 'open' AND OLD.assignee_admin_id IS NULL;
    IF was_waiting AND NOT is_waiting THEN
        NEW.queue_left_at := NOW();
        NEW.queue_pinned := FALSE;
    ELSIF is_waiting AND (NOT was_waiting) THEN
        NEW.queue_left_at := NULL;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_tickets_queue_track ON tickets;
CREATE TRIGGER trg_tickets_queue_track
    BEFORE UPDATE OF status, assignee_admin_id, queued_at ON tickets
    FOR EACH ROW EXECUTE FUNCTION tickets_queue_track();
