-- ── 平台治理第二期：案件、证据、整改通知、违规记分、计划治理、关注名单、申诉对话 ──
--
-- 第一期（000067）只有「状态 + 流水 + 一段申诉文字」。这一期把一次治理当成一件**案件**来办：
-- 立案 → 取证 → 整改通知（逾期自动升级）→ 处置 → 申诉（多轮对话、部分通过、二级复审）→ 结案记分。
-- 判定仍只读 app_governance_states，本迁移不改变任何能力的执行点。

-- 案件：一次违规事件的卷宗。动作、整改通知、申诉、记分都可以挂在案件下。
CREATE TABLE IF NOT EXISTS app_governance_cases (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    title VARCHAR(200) NOT NULL,
    -- policy / fraud / spam / abuse / security / payment / content / legal / other
    category VARCHAR(32) NOT NULL DEFAULT 'other',
    -- low / medium / high / critical
    severity VARCHAR(16) NOT NULL DEFAULT 'medium',
    -- open / rectifying / enforced / closed
    status VARCHAR(16) NOT NULL DEFAULT 'open',
    -- '' / violated / rectified / dismissed（仅结案后有值）
    outcome VARCHAR(16) NOT NULL DEFAULT '',
    -- manual / signal
    source VARCHAR(16) NOT NULL DEFAULT 'manual',
    -- 由异常信号立案时记信号类型，同一应用同一信号同时只有一件未结案件
    signal_key VARCHAR(64) NOT NULL DEFAULT '',
    -- 内部案情，只在平台侧可见
    summary TEXT NOT NULL DEFAULT '',
    -- 给被治理应用看的说明
    public_summary TEXT NOT NULL DEFAULT '',
    assignee_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    assignee_name VARCHAR(128) NOT NULL DEFAULT '',
    created_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    created_by_name VARCHAR(128) NOT NULL DEFAULT '',
    -- 立案时刻的应用指标（用户、登录、封禁、订单），事后指标变化不影响案卷
    metrics_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- 结案时记入的违规分（0 表示不记分）
    strike_points INTEGER NOT NULL DEFAULT 0,
    close_note TEXT NOT NULL DEFAULT '',
    closed_at TIMESTAMPTZ,
    closed_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    closed_by_name VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_cases_app
    ON app_governance_cases(appid, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_app_governance_cases_status
    ON app_governance_cases(status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_app_governance_cases_assignee
    ON app_governance_cases(assignee_admin_id, status);
CREATE UNIQUE INDEX IF NOT EXISTS uq_app_governance_cases_open_signal
    ON app_governance_cases(appid, signal_key)
    WHERE status <> 'closed' AND signal_key <> '';

-- 案件时间线：只增不改，回答「这件案子是怎么一步步办下来的」。
CREATE TABLE IF NOT EXISTS app_governance_case_events (
    id BIGSERIAL PRIMARY KEY,
    case_id BIGINT NOT NULL REFERENCES app_governance_cases(id) ON DELETE CASCADE,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    kind VARCHAR(32) NOT NULL,
    actor_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    actor_name VARCHAR(128) NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    data JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_case_events_case
    ON app_governance_case_events(case_id, created_at DESC);

-- 证据：文字、链接、附件、指标快照。visible_to_app 为真的证据在应用侧案件说明里展示。
CREATE TABLE IF NOT EXISTS app_governance_evidence (
    id BIGSERIAL PRIMARY KEY,
    case_id BIGINT NOT NULL REFERENCES app_governance_cases(id) ON DELETE CASCADE,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    -- text / link / file / metrics
    kind VARCHAR(16) NOT NULL,
    title VARCHAR(200) NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    url TEXT NOT NULL DEFAULT '',
    attachment JSONB,
    visible_to_app BOOLEAN NOT NULL DEFAULT FALSE,
    created_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    created_by_name VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_evidence_case
    ON app_governance_evidence(case_id, created_at DESC);

-- 整改通知：给期限与逐条要求，应用逐条答复、平台逐条验收；逾期未整改按 escalation 自动执行治理动作。
CREATE TABLE IF NOT EXISTS app_governance_notices (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL,
    title VARCHAR(200) NOT NULL,
    content TEXT NOT NULL DEFAULT '',
    deadline_at TIMESTAMPTZ NOT NULL,
    -- open / submitted / accepted / escalated / overdue / cancelled
    status VARCHAR(16) NOT NULL DEFAULT 'open',
    -- 逾期升级动作 {"action":"freeze","durationSeconds":604800,"reason":"…"}；NULL 表示逾期只标记
    escalation JSONB,
    escalated_action_id BIGINT REFERENCES app_governance_actions(id) ON DELETE SET NULL,
    escalation_error TEXT NOT NULL DEFAULT '',
    -- 截止前提醒已发出的时刻（每份通知只提醒一次）
    reminded_at TIMESTAMPTZ,
    issued_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    issued_by_name VARCHAR(128) NOT NULL DEFAULT '',
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_notices_app
    ON app_governance_notices(appid, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_app_governance_notices_due
    ON app_governance_notices(deadline_at)
    WHERE status IN ('open', 'submitted');

CREATE TABLE IF NOT EXISTS app_governance_notice_items (
    id BIGSERIAL PRIMARY KEY,
    notice_id BIGINT NOT NULL REFERENCES app_governance_notices(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    requirement TEXT NOT NULL,
    -- pending / submitted / accepted / rejected
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    response TEXT NOT NULL DEFAULT '',
    response_attachments JSONB NOT NULL DEFAULT '[]'::jsonb,
    responded_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    responded_by_name VARCHAR(128) NOT NULL DEFAULT '',
    responded_at TIMESTAMPTZ,
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    reviewed_by_name VARCHAR(128) NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    UNIQUE (notice_id, seq)
);

-- 违规记分：每条有到期时间，信用分 = 100 − 未到期且未撤销的分数之和。
CREATE TABLE IF NOT EXISTS app_governance_strikes (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL,
    points INTEGER NOT NULL CHECK (points > 0 AND points <= 100),
    category VARCHAR(32) NOT NULL DEFAULT 'other',
    severity VARCHAR(16) NOT NULL DEFAULT 'medium',
    reason TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    revoked_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    revoked_by_name VARCHAR(128) NOT NULL DEFAULT '',
    revoke_reason TEXT NOT NULL DEFAULT '',
    created_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    created_by_name VARCHAR(128) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_strikes_app
    ON app_governance_strikes(appid, expires_at DESC);

-- 计划治理：到点由 API 实例的后台循环执行（SKIP LOCKED 认领）。
CREATE TABLE IF NOT EXISTS app_governance_schedules (
    id BIGSERIAL PRIMARY KEY,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL,
    -- 完整的治理动作入参（与立即执行同一份结构）
    input JSONB NOT NULL,
    execute_at TIMESTAMPTZ NOT NULL,
    -- pending / executed / cancelled / failed
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    error TEXT NOT NULL DEFAULT '',
    executed_action_id BIGINT REFERENCES app_governance_actions(id) ON DELETE SET NULL,
    executed_at TIMESTAMPTZ,
    -- 预约时操作者是否持有危险操作权限：执行时按预约那一刻的权限判定
    actor_can_danger BOOLEAN NOT NULL DEFAULT FALSE,
    created_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    created_by_name VARCHAR(128) NOT NULL DEFAULT '',
    cancelled_by_name VARCHAR(128) NOT NULL DEFAULT '',
    cancel_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_schedules_due
    ON app_governance_schedules(execute_at)
    WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_app_governance_schedules_app
    ON app_governance_schedules(appid, created_at DESC);

-- 关注名单、标签与内部备注：只在平台侧可见。
CREATE TABLE IF NOT EXISTS app_governance_profiles (
    appid BIGINT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    watched BOOLEAN NOT NULL DEFAULT FALSE,
    watch_reason TEXT NOT NULL DEFAULT '',
    tags TEXT[] NOT NULL DEFAULT '{}',
    note TEXT NOT NULL DEFAULT '',
    updated_by_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    updated_by_name VARCHAR(128) NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_profiles_watched
    ON app_governance_profiles(appid) WHERE watched;
CREATE INDEX IF NOT EXISTS idx_app_governance_profiles_tags
    ON app_governance_profiles USING GIN (tags);

-- ── 已有表的扩展 ──

ALTER TABLE app_governance_states
    ADD COLUMN IF NOT EXISTS case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL;

ALTER TABLE app_governance_actions
    ADD COLUMN IF NOT EXISTS case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL,
    -- 内部备注：只在平台侧可见；reason 会展示给被治理方
    ADD COLUMN IF NOT EXISTS note TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_app_governance_actions_case
    ON app_governance_actions(case_id, created_at DESC)
    WHERE case_id IS NOT NULL;

-- 申诉：受理、要求补充、部分通过、二级复审、处理时限。
-- status 取值扩展为 pending / reviewing / need_info / approved / partial / rejected / withdrawn。
ALTER TABLE app_governance_appeals
    ADD COLUMN IF NOT EXISTS case_id BIGINT REFERENCES app_governance_cases(id) ON DELETE SET NULL,
    -- 1 初审 / 2 复审
    ADD COLUMN IF NOT EXISTS level SMALLINT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS parent_appeal_id BIGINT REFERENCES app_governance_appeals(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS assignee_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS assignee_name VARCHAR(128) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS claimed_at TIMESTAMPTZ,
    -- 处理时限；要求补充材料期间暂停，补充后重新计时
    ADD COLUMN IF NOT EXISTS due_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS overdue_notified_at TIMESTAMPTZ,
    -- 部分通过时实际执行的减轻措施 {"state":"restricted","restrictions":{…},"endAt":"…"}
    ADD COLUMN IF NOT EXISTS decision_detail JSONB,
    -- 内部裁决备注：只在平台侧可见；review_note 是给申诉方的答复
    ADD COLUMN IF NOT EXISTS internal_note TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_message_at TIMESTAMPTZ;

-- 进行中的申诉（待受理 / 审理中 / 待补充）同一应用只能有一份
DROP INDEX IF EXISTS uq_app_governance_appeals_pending;
CREATE UNIQUE INDEX IF NOT EXISTS uq_app_governance_appeals_open
    ON app_governance_appeals(appid)
    WHERE status IN ('pending', 'reviewing', 'need_info');
-- 每份初审最多一份复审
CREATE UNIQUE INDEX IF NOT EXISTS uq_app_governance_appeals_second_level
    ON app_governance_appeals(parent_appeal_id)
    WHERE parent_appeal_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_app_governance_appeals_due
    ON app_governance_appeals(due_at)
    WHERE status IN ('pending', 'reviewing');

-- 申诉对话：双方往来与平台内部备注（internal 为真的只在平台侧可见）。
CREATE TABLE IF NOT EXISTS app_governance_appeal_messages (
    id BIGSERIAL PRIMARY KEY,
    appeal_id BIGINT NOT NULL REFERENCES app_governance_appeals(id) ON DELETE CASCADE,
    appid BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    -- app / platform / system
    side VARCHAR(16) NOT NULL,
    -- message / request_info / status / decision
    kind VARCHAR(16) NOT NULL DEFAULT 'message',
    author_admin_id BIGINT REFERENCES admin_accounts(id) ON DELETE SET NULL,
    author_name VARCHAR(128) NOT NULL DEFAULT '',
    content TEXT NOT NULL DEFAULT '',
    attachments JSONB NOT NULL DEFAULT '[]'::jsonb,
    internal BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_governance_appeal_messages_appeal
    ON app_governance_appeal_messages(appeal_id, created_at ASC);

-- 存量申诉的原始陈述也进对话，详情页从第一条消息读起
INSERT INTO app_governance_appeal_messages (appeal_id, appid, side, kind, author_admin_id, author_name, content, attachments, created_at)
SELECT p.id, p.appid, 'app', 'message', p.submitted_by_admin_id, COALESCE(p.submitted_by_name, ''), COALESCE(p.content, ''),
       '[]'::jsonb, p.created_at
FROM app_governance_appeals p
WHERE NOT EXISTS (SELECT 1 FROM app_governance_appeal_messages m WHERE m.appeal_id = p.id);

UPDATE app_governance_appeals SET last_message_at = COALESCE(reviewed_at, created_at) WHERE last_message_at IS NULL;
