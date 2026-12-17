-- 地理风控并入风控平台（docs/risk-geo.md）：地域封禁与地理围栏成了风控平台的访问规则与区域（aegis_risk 库，发布到 etcd），
-- 登录地理画像在风控平台的 Redis Cluster，落点、热力与轨迹在 ClickHouse。主库里的这些表与维护函数不再使用。
--
-- 旧的地域封禁与地理围栏由风控平台的 migrate（risk-admin migrate）导成草稿：先部署风控平台，再执行本迁移。
-- 报表的登录地区改为按登录记录的 IP 离线查属地（netgeo），不再读 login_geo_events。

DROP FUNCTION IF EXISTS drop_login_geo_partitions_before(TEXT);
DROP FUNCTION IF EXISTS ensure_login_geo_partition(DATE);

-- 分区表：删父表连同全部月分区
DROP TABLE IF EXISTS login_geo_events;
DROP TABLE IF EXISTS user_geo_profiles;
DROP TABLE IF EXISTS geo_stats_hourly;
DROP TABLE IF EXISTS geo_fences;
DROP TABLE IF EXISTS geo_bans;

-- 防火墙日志的空间点只给旧的地理热力与聚类用
DROP INDEX IF EXISTS idx_fw_logs_geom;
ALTER TABLE firewall_logs DROP COLUMN IF EXISTS geom;
