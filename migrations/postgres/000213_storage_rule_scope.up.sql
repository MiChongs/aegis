-- 上传规则的归属：platform 由平台设定，应用只能查看；app 由应用自己维护。
ALTER TABLE storage_rules ADD COLUMN IF NOT EXISTS scope TEXT NOT NULL DEFAULT 'platform';

ALTER TABLE storage_rules DROP CONSTRAINT IF EXISTS storage_rules_scope_check;
ALTER TABLE storage_rules ADD CONSTRAINT storage_rules_scope_check
    CHECK (scope = 'platform' OR (scope = 'app' AND app_id IS NOT NULL));

CREATE INDEX IF NOT EXISTS idx_storage_rules_app ON storage_rules (app_id);
