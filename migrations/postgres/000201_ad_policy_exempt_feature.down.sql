-- +migrate Down
ALTER TABLE app_ad_policies DROP COLUMN IF EXISTS exempt_feature;
