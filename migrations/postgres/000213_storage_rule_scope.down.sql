DROP INDEX IF EXISTS idx_storage_rules_app;
ALTER TABLE storage_rules DROP CONSTRAINT IF EXISTS storage_rules_scope_check;
ALTER TABLE storage_rules DROP COLUMN IF EXISTS scope;
