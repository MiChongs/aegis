-- 安装问题明细（docs/releases.md「安装问题明细」）：客户端上报 failed 与 install_issue 时附带
-- 安装方式、停在哪一步、系统状态码、系统版本与厂商，按天聚合计数，供发布中心按机型查原因。
CREATE TABLE IF NOT EXISTS app_version_install_issues (
    version_id BIGINT      NOT NULL REFERENCES app_versions(id) ON DELETE CASCADE,
    day        DATE        NOT NULL,
    event      VARCHAR(16) NOT NULL,
    method     VARCHAR(16) NOT NULL,
    stage      VARCHAR(24) NOT NULL,
    status     INT         NOT NULL DEFAULT 0,
    message    VARCHAR(120) NOT NULL DEFAULT '',
    sdk        INT         NOT NULL DEFAULT 0,
    brand      VARCHAR(32) NOT NULL DEFAULT '',
    count      BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (version_id, day, event, method, stage, status, message, sdk, brand)
);
