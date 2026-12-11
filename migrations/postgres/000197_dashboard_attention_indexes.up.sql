-- +migrate Up
-- 工作台「待处理」（service/dashboard_attention.go）：未处理的崩溃按应用、类型、标题合并成问题计数。
-- 未处理的只占全表很小一部分，用部分索引。CONCURRENTLY 不能放进事务，一个迁移文件只放这一句。
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_app_crash_reports_unresolved ON app_crash_reports (appid, kind, title) WHERE resolved_at IS NULL;
