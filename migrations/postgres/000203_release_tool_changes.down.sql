-- +migrate Down
DROP TABLE IF EXISTS app_tool_catalogs;
ALTER TABLE app_versions DROP COLUMN IF EXISTS tool_changes;
