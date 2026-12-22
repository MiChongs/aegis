-- 只撤结构；已发放的代码、已并入角色的模板与已展开的权限点保留。
DROP INDEX IF EXISTS idx_org_activity_org_id;
ALTER TABLE org_activity_logs DROP COLUMN IF EXISTS uuid;
DROP INDEX IF EXISTS idx_org_invitations_expiring;
DROP INDEX IF EXISTS idx_org_invitations_org;
ALTER TABLE org_app_bindings DROP CONSTRAINT IF EXISTS org_app_bindings_app_fk;
DROP INDEX IF EXISTS idx_approval_instances_execute;
DROP INDEX IF EXISTS idx_approval_instances_pending;
ALTER TABLE approval_instances DROP CONSTRAINT IF EXISTS approval_instances_execute_chk;
ALTER TABLE approval_instances DROP CONSTRAINT IF EXISTS approval_instances_org_fk;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS finished_at;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS execute_error;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS execute_status;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS pending_approvers;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS steps;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS summary;
ALTER TABLE approval_instances DROP COLUMN IF EXISTS chain_name;
CREATE TABLE IF NOT EXISTS org_permission_templates (
    id BIGSERIAL PRIMARY KEY,
    uuid UUID NOT NULL DEFAULT gen_random_uuid(),
    org_id BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name VARCHAR(128) NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    permissions TEXT[] NOT NULL DEFAULT '{}',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE org_roles DROP COLUMN IF EXISTS is_default;
DROP INDEX IF EXISTS idx_organizations_expires;
ALTER TABLE organizations DROP COLUMN IF EXISTS status_changed_at;
ALTER TABLE organizations DROP COLUMN IF EXISTS status_reason;
DROP INDEX IF EXISTS idx_org_members_employee_no;
DROP TRIGGER IF EXISTS trg_org_assign_employee_no ON org_members;
DROP TRIGGER IF EXISTS trg_org_assign_role_key ON org_roles;
DROP TRIGGER IF EXISTS trg_org_assign_position_code ON positions;
DROP TRIGGER IF EXISTS trg_org_assign_dept_code ON departments;
DROP TRIGGER IF EXISTS trg_org_assign_code ON organizations;
DROP FUNCTION IF EXISTS org_assign_employee_no();
DROP FUNCTION IF EXISTS org_next_employee_no(BIGINT);
DROP FUNCTION IF EXISTS org_assign_role_key();
DROP FUNCTION IF EXISTS org_assign_position_code();
ALTER TABLE positions DROP COLUMN IF EXISTS updated_at;
DROP FUNCTION IF EXISTS org_assign_dept_code();
DROP FUNCTION IF EXISTS org_assign_org_code();
DROP FUNCTION IF EXISTS org_pad(BIGINT, INT);
DROP FUNCTION IF EXISTS org_next_counter(BIGINT, TEXT);
DROP TABLE IF EXISTS org_counters;
DROP SEQUENCE IF EXISTS org_code_seq;
