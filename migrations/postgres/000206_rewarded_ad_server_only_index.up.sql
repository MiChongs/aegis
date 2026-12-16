-- 激励广告兜底结算：worker 每分钟找「只有平台回调、客户端迟迟没上报」的待结算观看。
-- 部分索引只收这一小撮行，巡检不必扫整张观看表。
CREATE INDEX IF NOT EXISTS idx_app_rewarded_ad_views_server_only
    ON app_rewarded_ad_views(server_verified_at)
    WHERE status = 'pending' AND client_reported_at IS NULL AND server_verified_at IS NOT NULL;
