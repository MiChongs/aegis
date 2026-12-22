ALTER TABLE storage_configs DROP CONSTRAINT IF EXISTS storage_configs_download_mode_check;
ALTER TABLE storage_configs DROP COLUMN IF EXISTS download_mode;
