-- 发布中心第二版（docs/releases.md）：万分位灰度与分阶段放量、失败率熔断、规则定向与人群、
-- 安装包元信息、操作历史、分维度统计、活跃客户端（版本分布与受众预估的事实来源）。

-- rollout_bps 是灰度比例的唯一依据（0–10000）；rollout_pct 保留为取整后的只读投影
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS rollout_bps INT;
UPDATE app_versions SET rollout_bps = rollout_pct * 100 WHERE rollout_bps IS NULL;
ALTER TABLE app_versions ALTER COLUMN rollout_bps SET DEFAULT 10000;
ALTER TABLE app_versions ALTER COLUMN rollout_bps SET NOT NULL;
-- 放量计划：{enabled, stages:[{bps, holdMinutes}], guard:{enabled, minSamples, maxFailurePct, windowDays}}
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS rollout_plan JSONB;
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS rollout_stage INT NOT NULL DEFAULT 0;
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS rollout_stage_at TIMESTAMPTZ;
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS rollout_next_at TIMESTAMPTZ;
ALTER TABLE app_versions ADD COLUMN IF NOT EXISTS status_reason VARCHAR(255) NOT NULL DEFAULT '';

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                    WHERE conrelid = 'app_versions'::regclass AND conname = 'ck_app_versions_rollout_bps') THEN
        ALTER TABLE app_versions ADD CONSTRAINT ck_app_versions_rollout_bps CHECK (rollout_bps BETWEEN 0 AND 10000);
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_app_versions_rollout_plan
    ON app_versions(rollout_next_at)
    WHERE rollout_plan IS NOT NULL AND status IN ('published', 'scheduled');

ALTER TABLE app_version_assets ADD COLUMN IF NOT EXISTS meta JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE TABLE IF NOT EXISTS app_release_audiences (
    id          BIGSERIAL PRIMARY KEY,
    appid       BIGINT       NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    name        VARCHAR(60)  NOT NULL,
    description VARCHAR(200) NOT NULL DEFAULT '',
    rule        JSONB        NOT NULL,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_app_release_audiences_name UNIQUE (appid, name)
);

-- 历史在版本删除后仍要能查，不设外键
CREATE TABLE IF NOT EXISTS app_release_history (
    id           BIGSERIAL PRIMARY KEY,
    appid        BIGINT      NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    version_id   BIGINT      NOT NULL,
    version      VARCHAR(64) NOT NULL DEFAULT '',
    version_code BIGINT      NOT NULL DEFAULT 0,
    platform     VARCHAR(20) NOT NULL DEFAULT '',
    action       VARCHAR(24) NOT NULL,
    detail       JSONB       NOT NULL DEFAULT '{}'::jsonb,
    admin_id     BIGINT,
    admin_name   VARCHAR(100) NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_app_release_history_app ON app_release_history(appid, id DESC);
CREATE INDEX IF NOT EXISTS idx_app_release_history_version ON app_release_history(version_id, id DESC);

CREATE TABLE IF NOT EXISTS app_version_dimension_stats (
    version_id BIGINT      NOT NULL REFERENCES app_versions(id) ON DELETE CASCADE,
    day        DATE        NOT NULL,
    dimension  VARCHAR(16) NOT NULL,
    value      VARCHAR(64) NOT NULL,
    offered    BIGINT      NOT NULL DEFAULT 0,
    downloaded BIGINT      NOT NULL DEFAULT 0,
    installed  BIGINT      NOT NULL DEFAULT 0,
    failed     BIGINT      NOT NULL DEFAULT 0,
    dismissed  BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (version_id, day, dimension, value)
);

-- 做过更新检测的客户端，一个主体（用户或设备）一行，只留最近一次；90 天没出现的由后台清理
CREATE TABLE IF NOT EXISTS app_release_clients (
    appid        BIGINT       NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    subject      VARCHAR(140) NOT NULL,
    user_id      BIGINT       NOT NULL DEFAULT 0,
    device_id    VARCHAR(128) NOT NULL DEFAULT '',
    platform     VARCHAR(20)  NOT NULL DEFAULT '',
    version_code BIGINT       NOT NULL DEFAULT 0,
    version_name VARCHAR(64)  NOT NULL DEFAULT '',
    os_name      VARCHAR(32)  NOT NULL DEFAULT '',
    os_version   VARCHAR(32)  NOT NULL DEFAULT '',
    os_api       INT          NOT NULL DEFAULT 0,
    brand        VARCHAR(32)  NOT NULL DEFAULT '',
    model        VARCHAR(64)  NOT NULL DEFAULT '',
    locale       VARCHAR(20)  NOT NULL DEFAULT '',
    region       VARCHAR(20)  NOT NULL DEFAULT '',
    country      VARCHAR(8)   NOT NULL DEFAULT '',
    province     VARCHAR(40)  NOT NULL DEFAULT '',
    city         VARCHAR(40)  NOT NULL DEFAULT '',
    isp          VARCHAR(40)  NOT NULL DEFAULT '',
    abis         TEXT[]       NOT NULL DEFAULT '{}',
    attributes   JSONB        NOT NULL DEFAULT '{}'::jsonb,
    first_seen   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    last_seen    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (appid, subject)
);
CREATE INDEX IF NOT EXISTS idx_app_release_clients_seen ON app_release_clients(appid, last_seen DESC);
CREATE INDEX IF NOT EXISTS idx_app_release_clients_purge ON app_release_clients(last_seen);
