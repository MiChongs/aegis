DROP TABLE IF EXISTS app_release_clients;
DROP TABLE IF EXISTS app_version_dimension_stats;
DROP TABLE IF EXISTS app_release_history;
DROP TABLE IF EXISTS app_release_audiences;
ALTER TABLE app_version_assets DROP COLUMN IF EXISTS meta;
DROP INDEX IF EXISTS idx_app_versions_rollout_plan;
ALTER TABLE app_versions DROP CONSTRAINT IF EXISTS ck_app_versions_rollout_bps;
ALTER TABLE app_versions
    DROP COLUMN IF EXISTS status_reason,
    DROP COLUMN IF EXISTS rollout_next_at,
    DROP COLUMN IF EXISTS rollout_stage_at,
    DROP COLUMN IF EXISTS rollout_stage,
    DROP COLUMN IF EXISTS rollout_plan,
    DROP COLUMN IF EXISTS rollout_bps;
