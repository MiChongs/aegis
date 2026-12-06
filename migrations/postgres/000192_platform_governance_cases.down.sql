DROP TABLE IF EXISTS app_governance_appeal_messages;

DROP INDEX IF EXISTS idx_app_governance_appeals_due;
DROP INDEX IF EXISTS uq_app_governance_appeals_second_level;
DROP INDEX IF EXISTS uq_app_governance_appeals_open;
UPDATE app_governance_appeals SET status = 'pending' WHERE status IN ('reviewing', 'need_info');
UPDATE app_governance_appeals SET status = 'approved' WHERE status = 'partial';
CREATE UNIQUE INDEX IF NOT EXISTS uq_app_governance_appeals_pending
    ON app_governance_appeals(appid)
    WHERE status = 'pending';
ALTER TABLE app_governance_appeals
    DROP COLUMN IF EXISTS last_message_at,
    DROP COLUMN IF EXISTS internal_note,
    DROP COLUMN IF EXISTS decision_detail,
    DROP COLUMN IF EXISTS overdue_notified_at,
    DROP COLUMN IF EXISTS due_at,
    DROP COLUMN IF EXISTS claimed_at,
    DROP COLUMN IF EXISTS assignee_name,
    DROP COLUMN IF EXISTS assignee_admin_id,
    DROP COLUMN IF EXISTS parent_appeal_id,
    DROP COLUMN IF EXISTS level,
    DROP COLUMN IF EXISTS case_id;

DROP INDEX IF EXISTS idx_app_governance_actions_case;
ALTER TABLE app_governance_actions
    DROP COLUMN IF EXISTS note,
    DROP COLUMN IF EXISTS case_id;
ALTER TABLE app_governance_states DROP COLUMN IF EXISTS case_id;

DROP TABLE IF EXISTS app_governance_profiles;
DROP TABLE IF EXISTS app_governance_schedules;
DROP TABLE IF EXISTS app_governance_strikes;
DROP TABLE IF EXISTS app_governance_notice_items;
DROP TABLE IF EXISTS app_governance_notices;
DROP TABLE IF EXISTS app_governance_evidence;
DROP TABLE IF EXISTS app_governance_case_events;
DROP TABLE IF EXISTS app_governance_cases;
