-- +migrate Up
-- 发布中心按工具记录的变更（docs/releases.md「工具变更」）。
--
-- app_versions.tool_changes：这一版动过的工具，JSON 数组，每项
--   {"toolId": "notes", "title": "便签", "type": "new|improved|fixed", "notes": ["…"]}。
--   title 是保存时从工具目录取的名称快照，生成说明正文时用它，工具改名不影响已发布的说明。
--   客户端按 toolId 点亮工具角标、列出更新日志；说明正文末尾的「工具更新」一节由它生成。
--
-- app_tool_catalogs：每个应用一份工具目录（id、名称、分类），由应用仓库的 CI 从源码推送，
--   控制台选择工具与校验 toolId 都以它为准。
-- 本文件可重复执行。

ALTER TABLE app_versions
    ADD COLUMN IF NOT EXISTS tool_changes JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE IF NOT EXISTS app_tool_catalogs (
    appid BIGINT PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE,
    tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    source VARCHAR(255) NOT NULL DEFAULT '',
    synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    synced_by BIGINT NULL
);
