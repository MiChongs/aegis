-- 存储的下载方式：proxy 经 Aegis 转发，redirect 访问时 302 到提供商的真实链接，public 直接给公开地址。
-- proxy_download 继续维护（public 为 false，其余为 true），滚动升级期间旧实例照常读写。
ALTER TABLE storage_configs ADD COLUMN IF NOT EXISTS download_mode TEXT NOT NULL DEFAULT 'proxy';

UPDATE storage_configs SET download_mode = 'public' WHERE NOT proxy_download AND access_mode = 'public';

ALTER TABLE storage_configs DROP CONSTRAINT IF EXISTS storage_configs_download_mode_check;
ALTER TABLE storage_configs ADD CONSTRAINT storage_configs_download_mode_check
    CHECK (download_mode IN ('proxy', 'redirect', 'public'));
