-- 组织系统 v2：代码自动生成、审批快照与自动执行、细分权限点、状态原因、默认角色。
-- 说明见 docs/organization.md。整份可重复执行。

-- ── 代码自动生成 ────────────────────────────────────────────────────────
-- 组织代码走全局序列，部门 / 岗位 / 角色 / 工号走每个组织自己的计数器。
-- 由触发器在代码为空时发放，任何写入路径都不可能写出空代码。

CREATE SEQUENCE IF NOT EXISTS org_code_seq START 1001;

CREATE TABLE IF NOT EXISTS org_counters (
    org_id BIGINT      NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    kind   VARCHAR(16) NOT NULL,
    value  BIGINT      NOT NULL DEFAULT 0,
    PRIMARY KEY (org_id, kind)
);

CREATE OR REPLACE FUNCTION org_next_counter(p_org BIGINT, p_kind TEXT) RETURNS BIGINT AS $$
    INSERT INTO org_counters AS c (org_id, kind, value) VALUES (p_org, p_kind, 1)
    ON CONFLICT (org_id, kind) DO UPDATE SET value = c.value + 1
    RETURNING value;
$$ LANGUAGE sql VOLATILE;

CREATE OR REPLACE FUNCTION org_pad(p_value BIGINT, p_digits INT) RETURNS TEXT AS $$
    SELECT CASE WHEN length(p_value::text) >= p_digits THEN p_value::text
                ELSE lpad(p_value::text, p_digits, '0') END;
$$ LANGUAGE sql IMMUTABLE;

CREATE OR REPLACE FUNCTION org_assign_org_code() RETURNS trigger AS $$
BEGIN
    WHILE COALESCE(NEW.code, '') = '' OR EXISTS (SELECT 1 FROM organizations WHERE code = NEW.code) LOOP
        NEW.code := 'ORG' || org_pad(nextval('org_code_seq'), 6);
    END LOOP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_org_assign_code ON organizations;
CREATE TRIGGER trg_org_assign_code BEFORE INSERT ON organizations
    FOR EACH ROW WHEN (COALESCE(NEW.code, '') = '') EXECUTE FUNCTION org_assign_org_code();

CREATE OR REPLACE FUNCTION org_assign_dept_code() RETURNS trigger AS $$
BEGIN
    WHILE COALESCE(NEW.code, '') = '' OR EXISTS (SELECT 1 FROM departments WHERE org_id = NEW.org_id AND code = NEW.code) LOOP
        NEW.code := 'D' || org_pad(org_next_counter(NEW.org_id, 'dept'), 4);
    END LOOP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_org_assign_dept_code ON departments;
CREATE TRIGGER trg_org_assign_dept_code BEFORE INSERT ON departments
    FOR EACH ROW WHEN (COALESCE(NEW.code, '') = '') EXECUTE FUNCTION org_assign_dept_code();

ALTER TABLE positions ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

CREATE OR REPLACE FUNCTION org_assign_position_code() RETURNS trigger AS $$
BEGIN
    WHILE COALESCE(NEW.code, '') = '' OR EXISTS (SELECT 1 FROM positions WHERE org_id = NEW.org_id AND code = NEW.code) LOOP
        NEW.code := 'P' || org_pad(org_next_counter(NEW.org_id, 'position'), 3);
    END LOOP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_org_assign_position_code ON positions;
CREATE TRIGGER trg_org_assign_position_code BEFORE INSERT ON positions
    FOR EACH ROW WHEN (COALESCE(NEW.code, '') = '') EXECUTE FUNCTION org_assign_position_code();

CREATE OR REPLACE FUNCTION org_assign_role_key() RETURNS trigger AS $$
BEGIN
    WHILE COALESCE(NEW.role_key, '') = '' OR EXISTS (SELECT 1 FROM org_roles WHERE org_id = NEW.org_id AND role_key = NEW.role_key) LOOP
        NEW.role_key := 'r' || org_pad(org_next_counter(NEW.org_id, 'role'), 4);
    END LOOP;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_org_assign_role_key ON org_roles;
CREATE TRIGGER trg_org_assign_role_key BEFORE INSERT ON org_roles
    FOR EACH ROW WHEN (COALESCE(NEW.role_key, '') = '') EXECUTE FUNCTION org_assign_role_key();

-- 工号规则在 organizations.settings.rules.employeeNo：{auto, prefix, digits}，缺省 auto=true / E / 5。
CREATE OR REPLACE FUNCTION org_next_employee_no(p_org BIGINT) RETURNS TEXT AS $$
DECLARE
    rule   JSONB;
    prefix TEXT;
    digits INT;
    result TEXT;
BEGIN
    SELECT COALESCE(settings #> '{rules,employeeNo}', '{}'::jsonb) INTO rule FROM organizations WHERE id = p_org;
    IF COALESCE((rule ->> 'auto')::boolean, TRUE) IS NOT TRUE THEN
        RETURN '';
    END IF;
    prefix := COALESCE(rule ->> 'prefix', 'E');
    digits := COALESCE((rule ->> 'digits')::int, 5);
    LOOP
        result := prefix || org_pad(org_next_counter(p_org, 'employee'), digits);
        EXIT WHEN NOT EXISTS (SELECT 1 FROM org_members WHERE org_id = p_org AND employee_no = result);
    END LOOP;
    RETURN result;
END;
$$ LANGUAGE plpgsql VOLATILE;

CREATE OR REPLACE FUNCTION org_assign_employee_no() RETURNS trigger AS $$
BEGIN
    -- 重新加入的成员保留原工号（写入走 ON CONFLICT），不为它白白消耗一个号
    IF NOT EXISTS (SELECT 1 FROM org_members WHERE org_id = NEW.org_id AND admin_id = NEW.admin_id) THEN
        NEW.employee_no := org_next_employee_no(NEW.org_id);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_org_assign_employee_no ON org_members;
CREATE TRIGGER trg_org_assign_employee_no BEFORE INSERT ON org_members
    FOR EACH ROW WHEN (COALESCE(NEW.employee_no, '') = '') EXECUTE FUNCTION org_assign_employee_no();

CREATE INDEX IF NOT EXISTS idx_org_members_employee_no ON org_members(org_id, employee_no);

UPDATE org_members m SET employee_no = s.no
  FROM (SELECT t.id, org_next_employee_no(t.org_id) AS no
          FROM (SELECT id, org_id FROM org_members
                 WHERE employee_no = '' AND status <> 'left' ORDER BY org_id, joined_at, id OFFSET 0) t) s
 WHERE m.id = s.id AND s.no <> '';

-- ── 组织状态 ────────────────────────────────────────────────────────────

ALTER TABLE organizations ADD COLUMN IF NOT EXISTS status_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS status_changed_at TIMESTAMPTZ NULL;
CREATE INDEX IF NOT EXISTS idx_organizations_expires ON organizations(expires_at) WHERE expires_at IS NOT NULL;

-- ── 自定义角色：细分权限点、默认角色、权限模板并入角色 ───────────────────
-- is_default 列尚不存在即首次执行：旧权限点只展开这一次，之后管理员收窄的权限不会被重新放大。

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns
                    WHERE table_schema = current_schema() AND table_name = 'org_roles' AND column_name = 'is_default') THEN
        ALTER TABLE org_roles ADD COLUMN is_default BOOLEAN NOT NULL DEFAULT FALSE;

        INSERT INTO org_roles (org_id, role_key, name, description, permissions, is_default)
        SELECT t.org_id, '', left(t.name, 120), t.description, t.permissions, t.is_default
          FROM org_permission_templates t
         WHERE NOT EXISTS (SELECT 1 FROM org_roles r WHERE r.org_id = t.org_id AND r.name = t.name)
         ORDER BY t.id;

        UPDATE org_roles r SET permissions = (
            SELECT COALESCE(array_agg(DISTINCT m.code ORDER BY m.code), '{}')
              FROM unnest(r.permissions) AS p(code)
              CROSS JOIN LATERAL unnest(CASE p.code
                  WHEN 'org:write' THEN ARRAY['org:profile:write', 'org:rules:write', 'org:suborg:write', 'org:status:write']
                  WHEN 'org:dept:read' THEN ARRAY['org:dept:read', 'org:collab:read']
                  WHEN 'org:dept:write' THEN ARRAY['org:dept:write', 'org:dept:delete', 'org:collab:read', 'org:collab:write']
                  WHEN 'org:member:write' THEN ARRAY['org:member:write', 'org:member:remove', 'org:member:role']
                  WHEN 'org:role:write' THEN ARRAY['org:role:write', 'org:role:grant']
                  ELSE ARRAY[p.code] END) AS m(code));
    END IF;
END $$;
DROP TABLE IF EXISTS org_permission_templates;

-- 离开组织的人不该还留着角色授予
DELETE FROM org_role_members g USING org_roles r
 WHERE r.id = g.org_role_id
   AND NOT EXISTS (SELECT 1 FROM org_members m
                    WHERE m.org_id = r.org_id AND m.admin_id = g.admin_id AND m.status <> 'left');

-- ── 审批：步骤快照、当前待办人、自动执行 ────────────────────────────────

ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS chain_name VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS summary TEXT NOT NULL DEFAULT '';
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS steps JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS pending_approvers BIGINT[] NOT NULL DEFAULT '{}';
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS execute_status VARCHAR(16) NOT NULL DEFAULT '';
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS execute_error TEXT NOT NULL DEFAULT '';
ALTER TABLE approval_instances ADD COLUMN IF NOT EXISTS finished_at TIMESTAMPTZ NULL;
ALTER TABLE approval_instances ALTER COLUMN chain_id DROP NOT NULL;

DELETE FROM approval_instances i WHERE NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id = i.org_id);
DO $$ DECLARE fk TEXT; BEGIN
    SELECT conname INTO fk FROM pg_constraint
     WHERE conrelid = 'approval_instances'::regclass AND contype = 'f'
       AND confrelid = 'approval_chains'::regclass AND confdeltype <> 'n';
    IF fk IS NOT NULL THEN
        EXECUTE format('ALTER TABLE approval_instances DROP CONSTRAINT %I', fk);
        ALTER TABLE approval_instances ADD CONSTRAINT approval_instances_chain_fk
            FOREIGN KEY (chain_id) REFERENCES approval_chains(id) ON DELETE SET NULL;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'approval_instances_org_fk') THEN
        ALTER TABLE approval_instances ADD CONSTRAINT approval_instances_org_fk
            FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'approval_instances_execute_chk') THEN
        ALTER TABLE approval_instances ADD CONSTRAINT approval_instances_execute_chk
            CHECK (execute_status IN ('', 'pending', 'running', 'done', 'failed'));
    END IF;
END $$;

-- 岗位审批人原先存内部主键，换成对外 UUID
UPDATE approval_chains c SET steps = (
    SELECT COALESCE(jsonb_agg(CASE WHEN s.step ->> 'approverType' = 'position' AND NOT s.step ? 'positionId'
               THEN (s.step - 'approverId') || jsonb_build_object('positionId', COALESCE(
                        (SELECT p.uuid::text FROM positions p
                          WHERE p.org_id = c.org_id AND p.id::text = s.step ->> 'approverId'), ''))
               ELSE s.step END ORDER BY s.ord), '[]'::jsonb)
      FROM jsonb_array_elements(c.steps) WITH ORDINALITY AS s(step, ord))
 WHERE jsonb_typeof(c.steps) = 'array'
   AND EXISTS (SELECT 1 FROM jsonb_array_elements(c.steps) e
                WHERE e ->> 'approverType' = 'position' AND NOT e ? 'positionId');

UPDATE approval_instances i SET steps = c.steps, chain_name = c.name,
       pending_approvers = CASE WHEN i.status = 'pending' AND o.owner_id IS NOT NULL THEN ARRAY[o.owner_id] ELSE '{}' END
  FROM approval_chains c, organizations o
 WHERE c.id = i.chain_id AND o.id = i.org_id AND i.steps = '[]'::jsonb AND i.chain_name = '';

CREATE INDEX IF NOT EXISTS idx_approval_instances_pending ON approval_instances USING GIN (pending_approvers) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_approval_instances_execute ON approval_instances(updated_at)
    WHERE execute_status IN ('pending', 'running');

-- ── 应用绑定、邀请、日志 ────────────────────────────────────────────────

DELETE FROM org_app_bindings b WHERE NOT EXISTS (SELECT 1 FROM apps a WHERE a.id = b.app_id);
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'org_app_bindings_app_fk') THEN
        ALTER TABLE org_app_bindings ADD CONSTRAINT org_app_bindings_app_fk
            FOREIGN KEY (app_id) REFERENCES apps(id) ON DELETE CASCADE;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_org_invitations_org ON department_invitations(org_id, status, id DESC);
CREATE INDEX IF NOT EXISTS idx_org_invitations_expiring ON department_invitations(expires_at) WHERE status = 'pending';

ALTER TABLE org_activity_logs ADD COLUMN IF NOT EXISTS uuid UUID NOT NULL DEFAULT gen_random_uuid();
CREATE INDEX IF NOT EXISTS idx_org_activity_org_id ON org_activity_logs(org_id, id DESC);

-- 不挂部门的组织邀请也要产生事件（原来的内连接会漏掉它们）
CREATE OR REPLACE FUNCTION admin_events_department_invitations() RETURNS trigger AS $$
DECLARE
    r RECORD;
BEGIN
    SELECT i.id, i.uuid, i.department_id, i.inviter_id, i.invitee_id, i.expires_at,
           COALESCE(d.name, '') AS department_name, o.uuid AS org_uuid, o.name AS org_name,
           COALESCE(NULLIF(a.display_name, ''), a.account, '') AS inviter_name
      INTO r FROM department_invitations i
      JOIN organizations o ON o.id = i.org_id
      LEFT JOIN departments d ON d.id = i.department_id
      LEFT JOIN admin_accounts a ON a.id = i.inviter_id
     WHERE i.id = NEW.id AND i.status = 'pending';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM admin_event_emit('org.invitation_received', NULL, r.id::text,
        jsonb_build_object('invitationId', r.id, 'invitationUuid', r.uuid, 'departmentId', r.department_id,
                           'departmentName', r.department_name, 'orgId', r.org_uuid, 'orgName', r.org_name,
                           'inviterId', r.inviter_id, 'inviterName', r.inviter_name, 'expiresAt', r.expires_at),
        NULL, ARRAY[r.invitee_id]);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
