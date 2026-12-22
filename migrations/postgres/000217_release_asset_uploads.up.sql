-- 发布中心：安装包分片上传（docs/releases.md「分片上传」）。
-- 会话记在普通表里；分片内容是临时数据，放 UNLOGGED 表：不写 WAL，数据库异常重启后清空，客户端按缺口重传。
CREATE TABLE IF NOT EXISTS app_release_uploads (
    id           VARCHAR(48)  PRIMARY KEY,
    appid        BIGINT       NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
    admin_id     BIGINT,
    file_name    VARCHAR(255) NOT NULL,
    file_size    BIGINT       NOT NULL CHECK (file_size > 0),
    content_type VARCHAR(160) NOT NULL DEFAULT '',
    config_name  VARCHAR(128) NOT NULL DEFAULT '',
    sha256       CHAR(64)     NOT NULL,
    status       VARCHAR(16)  NOT NULL DEFAULT 'uploading'
                 CHECK (status IN ('uploading', 'storing', 'done', 'failed')),
    -- 每次开始入库换一个编号，被接管的旧任务写不进结果
    attempt      INT          NOT NULL DEFAULT 0,
    heartbeat_at TIMESTAMPTZ,
    error_code   INT          NOT NULL DEFAULT 0,
    error        VARCHAR(500) NOT NULL DEFAULT '',
    result       JSONB,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_app_release_uploads_resume ON app_release_uploads(appid, sha256);
CREATE INDEX IF NOT EXISTS idx_app_release_uploads_updated ON app_release_uploads(updated_at);

CREATE UNLOGGED TABLE IF NOT EXISTS app_release_upload_parts (
    upload_id   VARCHAR(48) NOT NULL REFERENCES app_release_uploads(id) ON DELETE CASCADE,
    part_offset BIGINT      NOT NULL CHECK (part_offset >= 0),
    size        INT         NOT NULL CHECK (size > 0),
    data        BYTEA       NOT NULL,
    PRIMARY KEY (upload_id, part_offset)
);
-- 安装包本身就是压缩格式，不再压一遍
ALTER TABLE app_release_upload_parts ALTER COLUMN data SET STORAGE EXTERNAL;
