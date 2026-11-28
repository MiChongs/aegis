-- 远程控制（docs/remote-control.md）：应用配置、被控设备、会合 / 中继节点、会话记录、举报禁令、节点命令与事件。
-- 契约在 Voyage 仓库 remote/docs/protocol.md。外键列一律带以它打头的索引（删号时 RI 触发器按它查子表）。

-- 应用的远控配置：一个应用一行，内容是 JSON（domain/remote.Config），没配过的项读时补默认值。
CREATE TABLE IF NOT EXISTS app_remote_configs (
    appid      BIGINT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    settings   JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_by VARCHAR(128) NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 被控设备：按应用的设备号一行。设备码 9 位、按应用唯一、终身不变；换公钥不换设备码。
CREATE TABLE IF NOT EXISTS remote_devices (
    id              BIGSERIAL PRIMARY KEY,
    appid           BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    device_id       VARCHAR(128) NOT NULL,
    remote_id       VARCHAR(9) NOT NULL,
    -- 主人：登记时已登录的账号；删号后设备变成无主（仍可凭设备码 + 密码连）
    owner_user_id   BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    -- 号码连接的目标：每个账号至多一台（下面的部分唯一索引保证）
    number_target   BOOLEAN NOT NULL DEFAULT FALSE,
    name            VARCHAR(64) NOT NULL DEFAULT '',
    name_custom     BOOLEAN NOT NULL DEFAULT FALSE,
    platform        VARCHAR(16) NOT NULL DEFAULT '',
    os              VARCHAR(64) NOT NULL DEFAULT '',
    os_version      VARCHAR(32) NOT NULL DEFAULT '',
    app_version     VARCHAR(32) NOT NULL DEFAULT '',
    engine_version  VARCHAR(32) NOT NULL DEFAULT '',
    pk              TEXT NOT NULL,
    pk_hash         VARCHAR(64) NOT NULL,
    pk_changed_at   TIMESTAMPTZ NULL,
    capabilities    JSONB NOT NULL DEFAULT '{}'::jsonb,
    settings        JSONB NOT NULL DEFAULT '{}'::jsonb,
    registered_ip   VARCHAR(64) NOT NULL DEFAULT '',
    registered_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_register_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- 会合服务的在线上报：最近一次是在线还是离线、哪个节点报的、什么时候
    presence_online BOOLEAN NOT NULL DEFAULT FALSE,
    presence_node   VARCHAR(64) NOT NULL DEFAULT '',
    presence_at     TIMESTAMPTZ NULL,
    last_ip         VARCHAR(64) NOT NULL DEFAULT '',
    nat_type        VARCHAR(16) NOT NULL DEFAULT '',
    last_seen_at    TIMESTAMPTZ NULL,
    -- 管理端封禁设备码：期限内会合节点拒绝它的打洞，Aegis 不给它签票
    banned_until    TIMESTAMPTZ NULL,
    ban_reason      TEXT NOT NULL DEFAULT '',
    banned_by       VARCHAR(128) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT remote_devices_remote_id_format CHECK (remote_id ~ '^[1-9][0-9]{8}$')
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_devices_app_device ON remote_devices (appid, device_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_devices_app_remote_id ON remote_devices (appid, remote_id);
CREATE INDEX IF NOT EXISTS idx_remote_devices_owner ON remote_devices (owner_user_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_devices_number_target ON remote_devices (appid, owner_user_id) WHERE number_target;
CREATE INDEX IF NOT EXISTS idx_remote_devices_presence ON remote_devices (presence_node) WHERE presence_online;

-- 会合服务与中继节点。节点归属登记它的应用，只承载这个应用的会话；节点编号全站唯一（节点接口不带应用前缀）。
CREATE TABLE IF NOT EXISTS remote_nodes (
    id                BIGSERIAL PRIMARY KEY,
    appid             BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    node_id           VARCHAR(64) NOT NULL,
    kind              VARCHAR(16) NOT NULL,
    name              VARCHAR(64) NOT NULL DEFAULT '',
    region            VARCHAR(32) NOT NULL DEFAULT '',
    reported_region   VARCHAR(32) NOT NULL DEFAULT '',
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    note              TEXT NOT NULL DEFAULT '',
    -- 节点密钥：AES-GCM 密文（主密钥派生），明文只在新建 / 重置时返回一次
    key_cipher        TEXT NOT NULL,
    key_rotated_at    TIMESTAMPTZ NULL,
    version           VARCHAR(64) NOT NULL DEFAULT '',
    public            JSONB NOT NULL DEFAULT '{}'::jsonb,
    server_key        TEXT NOT NULL DEFAULT '',
    capacity_kbps     BIGINT NOT NULL DEFAULT 0,
    load              JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at        TIMESTAMPTZ NULL,
    last_heartbeat_at TIMESTAMPTZ NULL,
    last_ip           VARCHAR(64) NOT NULL DEFAULT '',
    created_by        VARCHAR(128) NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT remote_nodes_kind CHECK (kind IN ('rendezvous', 'relay'))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_nodes_node_id ON remote_nodes (node_id);
CREATE INDEX IF NOT EXISTS idx_remote_nodes_app ON remote_nodes (appid, kind);

-- 会话：一次连接一行，Aegis 签连接票据时建；节点事件、双方报告、后台推断陆续补全。
CREATE TABLE IF NOT EXISTS remote_sessions (
    id                   BIGSERIAL PRIMARY KEY,
    appid                BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    sid                  UUID NOT NULL,
    controller_user_id   BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    controller_device_id VARCHAR(128) NOT NULL DEFAULT '',
    controller_remote_id VARCHAR(9) NOT NULL DEFAULT '',
    target_device_pk     BIGINT NULL REFERENCES remote_devices(id) ON DELETE SET NULL,
    target_device_id     VARCHAR(128) NOT NULL DEFAULT '',
    target_remote_id     VARCHAR(9) NOT NULL DEFAULT '',
    target_owner_user_id BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    target_by            VARCHAR(16) NOT NULL DEFAULT '',
    target_name          VARCHAR(64) NOT NULL DEFAULT '',
    same_account         BOOLEAN NOT NULL DEFAULT FALSE,
    passwordless         BOOLEAN NOT NULL DEFAULT FALSE,
    route                VARCHAR(8) NOT NULL DEFAULT 'auto',
    kind                 VARCHAR(16) NOT NULL DEFAULT 'desktop',
    permissions          JSONB NOT NULL DEFAULT '[]'::jsonb,
    relay_node           VARCHAR(64) NOT NULL DEFAULT '',
    relay_kbps           BIGINT NOT NULL DEFAULT 0,
    controller_ip        VARCHAR(64) NOT NULL DEFAULT '',
    controller_location  VARCHAR(128) NOT NULL DEFAULT '',
    target_ip            VARCHAR(64) NOT NULL DEFAULT '',
    target_location      VARCHAR(128) NOT NULL DEFAULT '',
    -- issued 签了票据 / active 有连上的迹象 / ended 结束
    state                VARCHAR(16) NOT NULL DEFAULT 'issued',
    ticket_expires_at    TIMESTAMPTZ NOT NULL,
    started_at           TIMESTAMPTZ NULL,
    ended_at             TIMESTAMPTZ NULL,
    -- report 双方报告 / inferred 按事件推断 / admin 管理端断开 / abuse 举报 / ban 封禁
    ended_by             VARCHAR(16) NOT NULL DEFAULT '',
    end_reason           VARCHAR(32) NOT NULL DEFAULT '',
    path                 VARCHAR(16) NOT NULL DEFAULT '',
    auth_failures        INT NOT NULL DEFAULT 0,
    punch_count          INT NOT NULL DEFAULT 0,
    last_punch_result    VARCHAR(32) NOT NULL DEFAULT '',
    nat_controller       VARCHAR(16) NOT NULL DEFAULT '',
    nat_target           VARCHAR(16) NOT NULL DEFAULT '',
    relay_used_node      VARCHAR(64) NOT NULL DEFAULT '',
    relay_via            VARCHAR(8) NOT NULL DEFAULT '',
    relay_pairs_open     INT NOT NULL DEFAULT 0,
    -- 中继流量：各条连接 / TURN 分配（按 uuid）的增量之和与关闭时的累计取大者，再求和；明细在 relay_pairs
    relay_bytes_up       BIGINT NOT NULL DEFAULT 0,
    relay_bytes_down     BIGINT NOT NULL DEFAULT 0,
    relay_pairs          JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_relay_at        TIMESTAMPTZ NULL,
    last_event_at        TIMESTAMPTZ NULL,
    controller_report    JSONB NULL,
    target_report        JSONB NULL,
    abuse_ticket_no      VARCHAR(32) NOT NULL DEFAULT '',
    abuse_reported_at    TIMESTAMPTZ NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT remote_sessions_state CHECK (state IN ('issued', 'active', 'ended'))
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_sessions_sid ON remote_sessions (sid);
CREATE INDEX IF NOT EXISTS idx_remote_sessions_app_created ON remote_sessions (appid, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_remote_sessions_open ON remote_sessions (created_at) WHERE state <> 'ended';
CREATE INDEX IF NOT EXISTS idx_remote_sessions_controller ON remote_sessions (controller_user_id, target_device_pk, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_remote_sessions_target_device ON remote_sessions (target_device_pk);
CREATE INDEX IF NOT EXISTS idx_remote_sessions_target_owner ON remote_sessions (target_owner_user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_remote_sessions_target_remote ON remote_sessions (appid, target_remote_id, created_at DESC);

-- 举报后的临时禁令：这个控制者在期限内不能再连这台设备（同一对再次举报时顺延）。
CREATE TABLE IF NOT EXISTS remote_blocks (
    id                 BIGSERIAL PRIMARY KEY,
    appid              BIGINT NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    controller_user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    target_device_pk   BIGINT NOT NULL REFERENCES remote_devices(id) ON DELETE CASCADE,
    sid                UUID NULL,
    reason             VARCHAR(64) NOT NULL DEFAULT '',
    detail             TEXT NOT NULL DEFAULT '',
    ticket_no          VARCHAR(32) NOT NULL DEFAULT '',
    created_by         VARCHAR(128) NOT NULL DEFAULT '',
    expires_at         TIMESTAMPTZ NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_blocks_pair ON remote_blocks (appid, controller_user_id, target_device_pk);
CREATE INDEX IF NOT EXISTS idx_remote_blocks_controller ON remote_blocks (controller_user_id);
CREATE INDEX IF NOT EXISTS idx_remote_blocks_target ON remote_blocks (target_device_pk);
CREATE INDEX IF NOT EXISTS idx_remote_blocks_expires ON remote_blocks (expires_at);

-- 经心跳回复下发给节点的命令（kill / block），执行后节点在事件里回 command.done。
CREATE TABLE IF NOT EXISTS remote_node_commands (
    id             UUID PRIMARY KEY,
    node_pk        BIGINT NOT NULL REFERENCES remote_nodes(id) ON DELETE CASCADE,
    type           VARCHAR(16) NOT NULL,
    sid            VARCHAR(64) NOT NULL DEFAULT '',
    remote_id      VARCHAR(9) NOT NULL DEFAULT '',
    until_at       TIMESTAMPTZ NULL,
    expires_at     TIMESTAMPTZ NOT NULL,
    delivered_at   TIMESTAMPTZ NULL,
    delivery_count INT NOT NULL DEFAULT 0,
    done_at        TIMESTAMPTZ NULL,
    -- 节点回的执行结果：false = 不认识的命令或缺目标
    done_ok        BOOLEAN NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_remote_node_commands_node ON remote_node_commands (node_pk, created_at);
CREATE INDEX IF NOT EXISTS idx_remote_node_commands_expires ON remote_node_commands (expires_at);

-- 节点事件：至少一次投递，按（节点、去重键）只入库一次。
CREATE TABLE IF NOT EXISTS remote_node_events (
    id          BIGSERIAL PRIMARY KEY,
    node_pk     BIGINT NOT NULL REFERENCES remote_nodes(id) ON DELETE CASCADE,
    event_key   CHAR(64) NOT NULL,
    type        VARCHAR(32) NOT NULL,
    sid         VARCHAR(64) NOT NULL DEFAULT '',
    at          TIMESTAMPTZ NULL,
    payload     JSONB NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_remote_node_events_key ON remote_node_events (node_pk, event_key);
CREATE INDEX IF NOT EXISTS idx_remote_node_events_received ON remote_node_events (received_at);
CREATE INDEX IF NOT EXISTS idx_remote_node_events_sid ON remote_node_events (sid) WHERE sid <> '';
