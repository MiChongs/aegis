package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	orgdomain "aegis/internal/domain/organization"

	"github.com/jackc/pgx/v5"
)

// ── 岗位 ──

// ListPositions 组织岗位
func (s *OrgStore) ListPositions(ctx context.Context, orgID int64) ([]orgdomain.Position, error) {
	rows, err := s.q.Query(ctx, `SELECT p.id, p.uuid::text, o.uuid::text, p.name, p.code, p.level, COALESCE(p.description, ''),
		       (SELECT COUNT(DISTINCT dm.admin_id) FROM department_members dm WHERE dm.position_id = p.id), p.created_at, p.updated_at
		  FROM positions p JOIN organizations o ON o.id = p.org_id WHERE p.org_id = $1 ORDER BY p.level DESC, p.id`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.Position, error) {
		var p orgdomain.Position
		err := row.Scan(&p.ID, &p.UUID, &p.OrgUUID, &p.Name, &p.Code, &p.Level, &p.Description, &p.MemberCount, &p.CreatedAt, &p.UpdatedAt)
		return p, err
	})
}

// PositionID 岗位主键
func (s *OrgStore) PositionID(ctx context.Context, orgID int64, posUUID string) (int64, error) {
	var id int64
	if !isUUIDLike(posUUID) {
		return 0, orgNotFound(40473, "岗位不存在")
	}
	err := s.q.QueryRow(ctx, `SELECT id FROM positions WHERE org_id = $1 AND uuid = $2`, orgID, posUUID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, orgNotFound(40473, "岗位不存在")
	}
	return id, err
}

// GetPosition 单个岗位
func (s *OrgStore) GetPosition(ctx context.Context, orgID int64, posUUID string) (*orgdomain.Position, error) {
	items, err := s.ListPositions(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].UUID == posUUID {
			return &items[i], nil
		}
	}
	return nil, orgNotFound(40473, "岗位不存在")
}

// CreatePosition 新建岗位，返回 UUID；代码由触发器发放
func (s *OrgStore) CreatePosition(ctx context.Context, orgID int64, in orgdomain.CreatePositionInput) (string, error) {
	var id string
	err := s.q.QueryRow(ctx, `INSERT INTO positions (org_id, name, code, level, description) VALUES ($1, $2, '', $3, $4) RETURNING uuid::text`,
		orgID, in.Name, in.Level, in.Description).Scan(&id)
	return id, err
}

// UpdatePosition 更新岗位
func (s *OrgStore) UpdatePosition(ctx context.Context, posID int64, in orgdomain.UpdatePositionInput) error {
	_, err := s.q.Exec(ctx, `UPDATE positions SET name = COALESCE($2, name), level = COALESCE($3, level),
		description = COALESCE($4, description), updated_at = NOW() WHERE id = $1`, posID, in.Name, in.Level, in.Description)
	return err
}

// DeletePosition 删除岗位，任职者的岗位置空
func (s *OrgStore) DeletePosition(ctx context.Context, posID int64) error {
	b := &pgx.Batch{}
	b.Queue(`UPDATE department_members SET position_id = NULL WHERE position_id = $1`, posID)
	b.Queue(`DELETE FROM positions WHERE id = $1`, posID)
	return s.q.SendBatch(ctx, b).Close()
}

// CopyPositions 复制另一个组织的岗位
func (s *OrgStore) CopyPositions(ctx context.Context, from, to int64) error {
	_, err := s.q.Exec(ctx, `INSERT INTO positions (org_id, name, code, level, description)
		SELECT $2, name, '', level, description FROM positions WHERE org_id = $1 ORDER BY id`, from, to)
	return err
}

// ── 自定义角色 ──

const orgRoleSelect = `SELECT r.id, r.uuid::text, r.org_id, o.uuid::text, r.role_key, r.name, COALESCE(r.description, ''), r.permissions, r.is_default,
	(SELECT COUNT(DISTINCT g.admin_id) FROM org_role_members g WHERE g.org_role_id = r.id), r.created_at, r.updated_at
	FROM org_roles r JOIN organizations o ON o.id = r.org_id`

func scanOrgRole(row pgx.CollectableRow) (orgdomain.Role, error) {
	var r orgdomain.Role
	err := row.Scan(&r.ID, &r.UUID, &r.OrgID, &r.OrgUUID, &r.RoleKey, &r.Name, &r.Description, &r.Permissions, &r.IsDefault,
		&r.MemberCount, &r.CreatedAt, &r.UpdatedAt)
	if r.Permissions == nil {
		r.Permissions = []string{}
	}
	return r, err
}

// ListRoles 组织自定义角色
func (s *OrgStore) ListRoles(ctx context.Context, orgID int64) ([]orgdomain.Role, error) {
	rows, err := s.q.Query(ctx, orgRoleSelect+` WHERE r.org_id = $1 ORDER BY r.id`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanOrgRole)
}

// AllRoles 全部组织的自定义角色（启动对账用）
func (s *OrgStore) AllRoles(ctx context.Context) ([]orgdomain.Role, error) {
	rows, err := s.q.Query(ctx, orgRoleSelect+` ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanOrgRole)
}

// BuiltinRoleCounts 各内置角色的人数
func (s *OrgStore) BuiltinRoleCounts(ctx context.Context, orgID int64) (map[string]int, error) {
	out := map[string]int{}
	for _, meta := range orgdomain.BuiltinRoles() {
		out[meta.Key] = 0
	}
	rows, err := s.q.Query(ctx, `SELECT org_role, COUNT(*) FROM org_members WHERE org_id = $1 AND status <> 'left' GROUP BY 1`, orgID)
	if err != nil {
		return nil, err
	}
	var role string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&role, &n}, func() error { out[role] = n; return nil })
	return out, err
}

// GetRole 单个自定义角色
func (s *OrgStore) GetRole(ctx context.Context, orgID int64, roleUUID string) (*orgdomain.Role, error) {
	if !isUUIDLike(roleUUID) {
		return nil, orgNotFound(40475, "组织角色不存在")
	}
	rows, err := s.q.Query(ctx, orgRoleSelect+` WHERE r.org_id = $1 AND r.uuid = $2`, orgID, roleUUID)
	if err != nil {
		return nil, err
	}
	role, err := pgx.CollectExactlyOneRow(rows, scanOrgRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, orgNotFound(40475, "组织角色不存在")
	}
	return &role, err
}

// CreateRole 新建自定义角色，返回 UUID；标识由触发器发放
func (s *OrgStore) CreateRole(ctx context.Context, orgID int64, in orgdomain.CreateRoleInput, by int64) (string, error) {
	var id string
	err := s.q.QueryRow(ctx, `INSERT INTO org_roles (org_id, role_key, name, description, permissions, is_default, created_by)
		VALUES ($1, '', $2, $3, $4, $5, $6) RETURNING uuid::text`,
		orgID, in.Name, in.Description, in.Permissions, in.IsDefault, nullableID(by)).Scan(&id)
	return id, err
}

// UpdateRole 更新自定义角色
func (s *OrgStore) UpdateRole(ctx context.Context, roleID int64, in orgdomain.UpdateRoleInput) error {
	var perms any
	if in.Permissions != nil {
		perms = *in.Permissions
	}
	_, err := s.q.Exec(ctx, `UPDATE org_roles SET name = COALESCE($2, name), description = COALESCE($3, description),
		permissions = COALESCE($4::text[], permissions), is_default = COALESCE($5, is_default), updated_at = NOW() WHERE id = $1`,
		roleID, in.Name, in.Description, perms, in.IsDefault)
	return err
}

// DeleteRole 删除自定义角色，授予随外键一并收回
func (s *OrgStore) DeleteRole(ctx context.Context, roleID int64) error {
	_, err := s.q.Exec(ctx, `DELETE FROM org_roles WHERE id = $1`, roleID)
	return err
}

// CopyRoles 复制另一个组织的自定义角色（不含授予）
func (s *OrgStore) CopyRoles(ctx context.Context, from, to, by int64) error {
	_, err := s.q.Exec(ctx, `INSERT INTO org_roles (org_id, role_key, name, description, permissions, is_default, created_by)
		SELECT $2, '', name, description, permissions, is_default, $3 FROM org_roles WHERE org_id = $1 ORDER BY id`, from, to, nullableID(by))
	return err
}

// ListRoleGrants 角色的授予
func (s *OrgStore) ListRoleGrants(ctx context.Context, roleID int64) ([]orgdomain.RoleGrant, error) {
	rows, err := s.q.Query(ctx, `SELECT g.id::text, g.admin_id, a.account, `+adminName("a")+`, COALESCE(a.avatar, ''),
		       COALESCE(d.uuid::text, ''), COALESCE(d.name, ''), g.granted_by, `+adminName("b")+`, g.granted_at
		  FROM org_role_members g JOIN admin_accounts a ON a.id = g.admin_id
		  LEFT JOIN departments d ON d.id = g.scope_dept_id LEFT JOIN admin_accounts b ON b.id = g.granted_by
		 WHERE g.org_role_id = $1 ORDER BY g.id`, roleID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.RoleGrant, error) {
		var g orgdomain.RoleGrant
		var deptUUID, deptName string
		err := row.Scan(&g.UUID, &g.AdminID, &g.Account, &g.DisplayName, &g.Avatar, &deptUUID, &deptName, &g.GrantedBy, &g.GrantedByName, &g.GrantedAt)
		if deptUUID != "" {
			g.ScopeDept = &orgdomain.DeptRef{UUID: deptUUID, Name: deptName}
		}
		return g, err
	})
}

// GrantRole 授予一批成员，返回新增条数
func (s *OrgStore) GrantRole(ctx context.Context, roleID int64, adminIDs []int64, scopeDeptID *int64, by int64) (int, error) {
	tag, err := s.q.Exec(ctx, `INSERT INTO org_role_members (org_role_id, admin_id, scope_dept_id, granted_by)
		SELECT $1, a, $3, $4 FROM unnest($2::bigint[]) a ON CONFLICT DO NOTHING`, roleID, adminIDs, scopeDeptID, nullableID(by))
	return int(tag.RowsAffected()), err
}

// RevokeRole 收回授予。all 收回这个人的全部，否则只收 scopeDeptID 那一条（nil 即全组织那条）
func (s *OrgStore) RevokeRole(ctx context.Context, roleID, adminID int64, all bool, scopeDeptID *int64) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM org_role_members WHERE org_role_id = $1 AND admin_id = $2
		AND ($3 OR scope_dept_id IS NOT DISTINCT FROM $4)`, roleID, adminID, all, scopeDeptID)
	if err == nil && tag.RowsAffected() == 0 {
		return orgNotFound(40479, "该成员未被授予此角色")
	}
	return err
}

// ── 协作组 ──

// ListCollabGroups 组织的协作组
func (s *OrgStore) ListCollabGroups(ctx context.Context, orgID int64) ([]orgdomain.CollaborationGroup, error) {
	rows, err := s.q.Query(ctx, `SELECT g.id, g.uuid::text, o.uuid::text, g.name, COALESCE(g.description, ''), g.permissions, g.created_at,
		       (SELECT COUNT(DISTINCT dm.admin_id) FROM department_members dm WHERE dm.department_id = ANY(g.dept_ids)),
		       COALESCE((SELECT jsonb_agg(jsonb_build_object('id', d.uuid, 'name', d.name) ORDER BY d.depth, d.id) FROM departments d WHERE d.id = ANY(g.dept_ids)), '[]')
		  FROM collaboration_groups g JOIN organizations o ON o.id = g.org_id WHERE g.org_id = $1 ORDER BY g.id DESC`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.CollaborationGroup, error) {
		var g orgdomain.CollaborationGroup
		err := row.Scan(&g.ID, &g.UUID, &g.OrgUUID, &g.Name, &g.Description, &g.Permissions, &g.CreatedAt, &g.MemberCount, &g.Depts)
		if g.Permissions == nil {
			g.Permissions = []string{}
		}
		return g, err
	})
}

// GetCollabGroup 单个协作组
func (s *OrgStore) GetCollabGroup(ctx context.Context, orgID int64, groupUUID string) (*orgdomain.CollaborationGroup, error) {
	items, err := s.ListCollabGroups(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].UUID == groupUUID {
			return &items[i], nil
		}
	}
	return nil, orgNotFound(40483, "协作组不存在")
}

// SaveCollabGroup 新建（groupID = 0）或更新协作组，返回 UUID
func (s *OrgStore) SaveCollabGroup(ctx context.Context, orgID, groupID int64, in orgdomain.CollabGroupInput, deptIDs []int64) (string, error) {
	var id string
	if groupID == 0 {
		err := s.q.QueryRow(ctx, `INSERT INTO collaboration_groups (org_id, name, description, dept_ids, permissions)
			VALUES ($1, $2, $3, $4, $5) RETURNING uuid::text`, orgID, in.Name, in.Description, deptIDs, in.Permissions).Scan(&id)
		return id, err
	}
	err := s.q.QueryRow(ctx, `UPDATE collaboration_groups SET name = $2, description = $3, dept_ids = $4, permissions = $5
		WHERE id = $1 RETURNING uuid::text`, groupID, in.Name, in.Description, deptIDs, in.Permissions).Scan(&id)
	return id, err
}

// DeleteCollabGroup 删除协作组
func (s *OrgStore) DeleteCollabGroup(ctx context.Context, groupID int64) error {
	_, err := s.q.Exec(ctx, `DELETE FROM collaboration_groups WHERE id = $1`, groupID)
	return err
}

// ── 审批流程 ──

const orgChainSelect = `SELECT c.id, c.uuid::text, o.uuid::text, c.name, c.trigger_type, c.steps, c.is_active, c.created_at, c.updated_at
	FROM approval_chains c JOIN organizations o ON o.id = c.org_id`

// scanChain 步骤里的人名与岗位名在读取时补：存进去的名字会随改名过时
func scanChain(row pgx.CollectableRow) (orgdomain.ApprovalChain, error) {
	c := orgdomain.ApprovalChain{Steps: []orgdomain.ApprovalStep{}}
	err := row.Scan(&c.ID, &c.UUID, &c.OrgUUID, &c.Name, &c.TriggerType, &c.Steps, &c.IsActive, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

// NameSteps 给步骤补上审批人与岗位的当前名称
func (s *OrgStore) NameSteps(ctx context.Context, orgID int64, groups ...[]orgdomain.ApprovalStep) error {
	var admins []int64
	needPositions := false
	for _, steps := range groups {
		for _, step := range steps {
			if step.ApproverID > 0 {
				admins = append(admins, step.ApproverID)
			}
			needPositions = needPositions || step.PositionUUID != ""
		}
	}
	names, positions := map[int64]string{}, map[string]string{}
	var err error
	if len(admins) > 0 {
		if names, err = s.AdminNames(ctx, admins); err != nil {
			return err
		}
	}
	if needPositions {
		rows, err := s.q.Query(ctx, `SELECT uuid::text, name FROM positions WHERE org_id = $1`, orgID)
		if err != nil {
			return err
		}
		var id, name string
		if _, err := pgx.ForEachRow(rows, []any{&id, &name}, func() error { positions[id] = name; return nil }); err != nil {
			return err
		}
	}
	for _, steps := range groups {
		for i := range steps {
			if name := names[steps[i].ApproverID]; name != "" {
				steps[i].ApproverName = name
			}
			if name := positions[steps[i].PositionUUID]; name != "" {
				steps[i].PositionName = name
			}
		}
	}
	return nil
}

// ListChains 组织的审批流程
func (s *OrgStore) ListChains(ctx context.Context, orgID int64) ([]orgdomain.ApprovalChain, error) {
	rows, err := s.q.Query(ctx, orgChainSelect+` WHERE c.org_id = $1 ORDER BY c.id`, orgID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanChain)
	if err != nil {
		return nil, err
	}
	groups := make([][]orgdomain.ApprovalStep, len(items))
	for i := range items {
		groups[i] = items[i].Steps
	}
	return items, s.NameSteps(ctx, orgID, groups...)
}

// GetChain 单条审批流程
func (s *OrgStore) GetChain(ctx context.Context, orgID int64, chainUUID string) (*orgdomain.ApprovalChain, error) {
	items, err := s.ListChains(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].UUID == chainUUID {
			return &items[i], nil
		}
	}
	return nil, orgNotFound(40480, "审批流程不存在")
}

// ActiveChain 某场景启用中的流程，没有返回 nil
func (s *OrgStore) ActiveChain(ctx context.Context, orgID int64, trigger string) (*orgdomain.ApprovalChain, error) {
	rows, err := s.q.Query(ctx, orgChainSelect+` WHERE c.org_id = $1 AND c.trigger_type = $2 AND c.is_active LIMIT 1`, orgID, trigger)
	if err != nil {
		return nil, err
	}
	chain, err := pgx.CollectExactlyOneRow(rows, scanChain)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(chain.Steps) == 0 {
		return nil, nil
	}
	return &chain, nil
}

// SaveChain 新建（chainID = 0）或更新流程，返回 UUID
func (s *OrgStore) SaveChain(ctx context.Context, orgID, chainID int64, name, trigger string, steps []orgdomain.ApprovalStep, active bool) (string, error) {
	raw, err := json.Marshal(steps)
	if err != nil {
		return "", err
	}
	var id string
	if chainID == 0 {
		err = s.q.QueryRow(ctx, `INSERT INTO approval_chains (org_id, name, trigger_type, steps, is_active)
			VALUES ($1, $2, $3, $4, $5) RETURNING uuid::text`, orgID, name, trigger, raw, active).Scan(&id)
	} else {
		err = s.q.QueryRow(ctx, `UPDATE approval_chains SET name = $2, steps = $3, is_active = $4, updated_at = NOW()
			WHERE id = $1 RETURNING uuid::text`, chainID, name, raw, active).Scan(&id)
	}
	if err != nil && isDuplicateKeyError(err) {
		return "", orgConflict(40974, "该场景已有启用中的审批流程，请先停用原有的")
	}
	return id, err
}

// DeleteChain 删除流程；进行中的审批带着自己的步骤快照，不受影响
func (s *OrgStore) DeleteChain(ctx context.Context, chainID int64) error {
	_, err := s.q.Exec(ctx, `DELETE FROM approval_chains WHERE id = $1`, chainID)
	return err
}

// CopyChains 复制流程。指定到人或岗位的步骤在新组织里没有对应对象，改为由所有者审批。
func (s *OrgStore) CopyChains(ctx context.Context, from, to int64) error {
	chains, err := s.ListChains(ctx, from)
	if err != nil {
		return err
	}
	for _, chain := range chains {
		for i, step := range chain.Steps {
			if step.ApproverType == orgdomain.ApproverAdmin || step.ApproverType == orgdomain.ApproverPosition {
				chain.Steps[i] = orgdomain.ApprovalStep{Name: step.Name, ApproverType: orgdomain.ApproverOrgRole, ApproverRole: orgdomain.RoleOwner}
			}
		}
		if _, err := s.SaveChain(ctx, to, 0, chain.Name, chain.TriggerType, chain.Steps, chain.IsActive); err != nil {
			return err
		}
	}
	return nil
}

// ── 审批实例 ──

var orgApprovalSelect = `SELECT i.id, i.uuid::text, COALESCE(c.uuid::text, ''), i.chain_name, i.org_id, o.uuid::text, o.name, i.trigger_type, i.summary,
	i.requester_id, ` + adminName("a") + `, COALESCE(a.avatar, ''), i.subject_data, i.steps, i.current_step, i.status, i.steps_result,
	i.pending_approvers, i.execute_status, i.execute_error, i.finished_at, i.created_at, i.updated_at`

const orgApprovalJoins = ` FROM approval_instances i JOIN organizations o ON o.id = i.org_id
	LEFT JOIN approval_chains c ON c.id = i.chain_id LEFT JOIN admin_accounts a ON a.id = i.requester_id`

func scanApproval(row pgx.CollectableRow) (orgdomain.ApprovalInstance, error) {
	i := orgdomain.ApprovalInstance{Steps: []orgdomain.ApprovalStep{}, StepsResult: []orgdomain.StepResult{}, PendingApprovers: []orgdomain.ApproverRef{}}
	err := row.Scan(&i.ID, &i.UUID, &i.ChainUUID, &i.ChainName, &i.OrgID, &i.OrgUUID, &i.OrgName, &i.TriggerType, &i.Summary,
		&i.RequesterID, &i.RequesterName, &i.RequesterAvatar, &i.SubjectData, &i.Steps, &i.CurrentStep, &i.Status, &i.StepsResult,
		&i.PendingIDs, &i.ExecuteStatus, &i.ExecuteError, &i.FinishedAt, &i.CreatedAt, &i.UpdatedAt)
	i.TotalSteps = len(i.Steps)
	return i, err
}

// fillApprovals 补上当前审批人与各步骤的名称
func (s *OrgStore) fillApprovals(ctx context.Context, items []orgdomain.ApprovalInstance) error {
	var ids []int64
	byOrg := map[int64][][]orgdomain.ApprovalStep{}
	for _, item := range items {
		if item.Status == "pending" {
			ids = append(ids, item.PendingIDs...)
		}
		for _, r := range item.StepsResult {
			ids = append(ids, r.ApproverID)
		}
		byOrg[item.OrgID] = append(byOrg[item.OrgID], item.Steps)
	}
	refs := map[int64]orgdomain.ApproverRef{}
	if len(ids) > 0 {
		rows, err := s.q.Query(ctx, `SELECT a.id, a.account, `+adminName("a")+`, COALESCE(a.avatar, '') FROM admin_accounts a WHERE a.id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		var ref orgdomain.ApproverRef
		if _, err := pgx.ForEachRow(rows, []any{&ref.AdminID, &ref.Account, &ref.DisplayName, &ref.Avatar}, func() error {
			refs[ref.AdminID] = ref
			return nil
		}); err != nil {
			return err
		}
	}
	for n := range items {
		if items[n].Status == "pending" {
			for _, id := range items[n].PendingIDs {
				if ref, ok := refs[id]; ok {
					items[n].PendingApprovers = append(items[n].PendingApprovers, ref)
				}
			}
		}
		for r := range items[n].StepsResult {
			items[n].StepsResult[r].ApproverName = refs[items[n].StepsResult[r].ApproverID].DisplayName
		}
	}
	for orgID, groups := range byOrg {
		if err := s.NameSteps(ctx, orgID, groups...); err != nil {
			return err
		}
	}
	return nil
}

// InsertApproval 新建审批实例，返回 UUID
func (s *OrgStore) InsertApproval(ctx context.Context, chainID int64, i *orgdomain.ApprovalInstance) error {
	steps, err := json.Marshal(i.Steps)
	if err != nil {
		return err
	}
	err = s.q.QueryRow(ctx, `INSERT INTO approval_instances (chain_id, chain_name, org_id, trigger_type, summary, requester_id, subject_data, steps, current_step, status, steps_result)
		SELECT $1::bigint, $2::text, $3::bigint, $4::text, $5::text, $6::bigint, $7::jsonb, $8::jsonb, 0, 'pending', '[]'
		 WHERE NOT EXISTS (SELECT 1 FROM approval_instances WHERE org_id = $3::bigint AND trigger_type = $4::text AND status = 'pending' AND subject_data = $7::jsonb)
		RETURNING id, uuid::text`,
		chainID, i.ChainName, i.OrgID, i.TriggerType, i.Summary, i.RequesterID, i.SubjectData, steps).Scan(&i.ID, &i.UUID)
	if errors.Is(err, pgx.ErrNoRows) {
		return orgConflict(40943, "相同的申请正在审批中")
	}
	return err
}

// SaveApproval 写回审批进度
func (s *OrgStore) SaveApproval(ctx context.Context, i *orgdomain.ApprovalInstance) error {
	steps, err := json.Marshal(i.Steps)
	if err != nil {
		return err
	}
	result, err := json.Marshal(i.StepsResult)
	if err != nil {
		return err
	}
	pending := i.PendingIDs
	if pending == nil {
		pending = []int64{}
	}
	_, err = s.q.Exec(ctx, `UPDATE approval_instances SET steps = $2, steps_result = $3, current_step = $4, status = $5::text, pending_approvers = $6,
			execute_status = $7, execute_error = $8, updated_at = NOW(),
			finished_at = CASE WHEN $5::text = 'pending' THEN NULL ELSE COALESCE(finished_at, NOW()) END WHERE id = $1`,
		i.ID, steps, result, i.CurrentStep, i.Status, pending, i.ExecuteStatus, i.ExecuteError)
	return err
}

// GetApproval 单个审批实例
func (s *OrgStore) GetApproval(ctx context.Context, instanceUUID string) (*orgdomain.ApprovalInstance, error) {
	if !isUUIDLike(instanceUUID) {
		return nil, orgNotFound(40481, "审批不存在")
	}
	rows, err := s.q.Query(ctx, orgApprovalSelect+orgApprovalJoins+` WHERE i.uuid = $1`, instanceUUID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanApproval)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, orgNotFound(40481, "审批不存在")
	}
	return &items[0], s.fillApprovals(ctx, items)
}

// ListApprovals 审批列表
func (s *OrgStore) ListApprovals(ctx context.Context, q orgdomain.ApprovalQuery) (*orgdomain.Page[orgdomain.ApprovalInstance], error) {
	page, limit := normalizeOrgPaging(q.Page, q.Limit)
	w := &orgWhere{}
	if q.OrgID > 0 {
		w.add(`i.org_id = ?`, q.OrgID)
	} else {
		switch q.Box {
		case "submitted":
			w.add(`i.requester_id = ?`, q.AdminID)
		case "handled":
			w.add(`i.steps_result @> jsonb_build_array(jsonb_build_object('approverId', ?::bigint))`, q.AdminID)
		default:
			w.add(`i.status = 'pending' AND i.pending_approvers @> ARRAY[?::bigint]`, q.AdminID)
		}
	}
	if q.Status != "" {
		w.add(`i.status = ?`, q.Status)
	}
	if q.TriggerType != "" {
		w.add(`i.trigger_type = ?`, q.TriggerType)
	}
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM approval_instances i`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, fmt.Sprintf(`%s%s%s ORDER BY i.id DESC LIMIT %d OFFSET %d`,
		orgApprovalSelect, orgApprovalJoins, w.sql(), limit, (page-1)*limit), w.args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanApproval)
	if err != nil {
		return nil, err
	}
	if err := s.fillApprovals(ctx, items); err != nil {
		return nil, err
	}
	return newOrgPage(items, page, limit, total), nil
}

// ResolveApprovers 某一步当前该由谁审批；只取在职成员，取不到返回空
func (s *OrgStore) ResolveApprovers(ctx context.Context, orgID int64, step orgdomain.ApprovalStep, deptID int64) ([]int64, error) {
	var rows pgx.Rows
	var err error
	switch step.ApproverType {
	case orgdomain.ApproverLeader:
		// 从涉及的部门逐级向上，第一个有在职负责人的部门
		rows, err = s.q.Query(ctx, `SELECT d.leader_id FROM department_closure c JOIN departments d ON d.id = c.ancestor_id
			JOIN org_members m ON m.org_id = d.org_id AND m.admin_id = d.leader_id AND m.status = 'active'
			WHERE c.descendant_id = $2 AND d.org_id = $1 ORDER BY c.depth LIMIT 1`, orgID, deptID)
	case orgdomain.ApproverPosition:
		if !isUUIDLike(step.PositionUUID) {
			return nil, nil
		}
		rows, err = s.q.Query(ctx, `SELECT DISTINCT dm.admin_id FROM department_members dm JOIN positions p ON p.id = dm.position_id
			JOIN org_members m ON m.org_id = dm.org_id AND m.admin_id = dm.admin_id AND m.status = 'active'
			WHERE p.org_id = $1 AND p.uuid = $2 ORDER BY 1`, orgID, step.PositionUUID)
	case orgdomain.ApproverAdmin:
		// 转交给平台管理员时他可以不是成员，因此只要求账号可用
		rows, err = s.q.Query(ctx, `SELECT a.id FROM admin_accounts a WHERE a.id = $2 AND a.status = 'active' AND $1::bigint > 0`, orgID, step.ApproverID)
	case orgdomain.ApproverOrgRole:
		rows, err = s.q.Query(ctx, `SELECT admin_id FROM org_members WHERE org_id = $1 AND org_role = $2 AND status = 'active' ORDER BY admin_id`, orgID, step.ApproverRole)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// ClaimExecution 抢占一次执行；只有 pending / failed 能进 running，重复点击不会执行两次
func (s *OrgStore) ClaimExecution(ctx context.Context, instanceID int64) (bool, error) {
	tag, err := s.q.Exec(ctx, `UPDATE approval_instances SET execute_status = 'running', execute_error = '', updated_at = NOW()
		WHERE id = $1 AND status = 'approved' AND execute_status IN ('pending', 'failed')`, instanceID)
	return tag.RowsAffected() > 0, err
}

// FinishExecution 记录执行结果
func (s *OrgStore) FinishExecution(ctx context.Context, instanceID int64, execErr string) error {
	status := "done"
	if execErr != "" {
		status = "failed"
	}
	_, err := s.q.Exec(ctx, `UPDATE approval_instances SET execute_status = $2, execute_error = $3, updated_at = NOW() WHERE id = $1`, instanceID, status, execErr)
	return err
}

// StalledExecutions 已通过却没有执行完的审批（进程在通过与执行之间退出）
func (s *OrgStore) StalledExecutions(ctx context.Context) ([]string, error) {
	if _, err := s.q.Exec(ctx, `UPDATE approval_instances SET execute_status = 'pending' WHERE execute_status = 'running' AND updated_at < NOW() - INTERVAL '5 minutes'`); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, `SELECT uuid::text FROM approval_instances
		WHERE status = 'approved' AND execute_status = 'pending' AND updated_at < NOW() - INTERVAL '1 minute' ORDER BY id LIMIT 50`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// MyPendingApprovals 等我审批的数量与最早几条（工作台用）
func (r *Repository) MyPendingApprovals(ctx context.Context, adminID int64, limit int) (int64, []orgdomain.ApprovalInstance, error) {
	s := r.Org()
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM approval_instances i WHERE i.status = 'pending' AND i.pending_approvers @> ARRAY[$1::bigint]`, adminID).Scan(&total); err != nil {
		return 0, nil, err
	}
	rows, err := s.q.Query(ctx, orgApprovalSelect+orgApprovalJoins+fmt.Sprintf(
		` WHERE i.status = 'pending' AND i.pending_approvers @> ARRAY[$1::bigint] ORDER BY i.id LIMIT %d`, limit), adminID)
	if err != nil {
		return 0, nil, err
	}
	items, err := pgx.CollectRows(rows, scanApproval)
	return total, items, err
}
