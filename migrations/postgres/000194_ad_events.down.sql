-- +migrate Down
ALTER TABLE app_ad_policies DROP COLUMN IF EXISTS splash_complete_ms;
DROP TABLE IF EXISTS app_ad_events;
