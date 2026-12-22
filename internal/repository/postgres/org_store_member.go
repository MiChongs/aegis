package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	orgdomain "aegis/internal/domain/organization"

	"github.com/jackc/pgx/v5"
)

// ── 访问控制的事实 ──

// OrgGrantFact 查看者持有的一条自定义角色授予
type OrgGrantFact struct {
	RoleKey     string
	RoleName    string
	ScopeDeptID *int64
	ScopeName   string
}

// OrgScopeFact 一个部门范围及展开后的部门
type OrgScopeFact struct {
	Kind        string // leader / delegate / visibility / role / collab
	RootID      int64  // 部门 ID；collab 时是协作组 ID
	Name        string
	Permissions []string // 只有 collab 带
	DeptIDs     map[int64]bool
	DeptUUIDs   []string
}

// OrgAccessFacts 一次取齐判定所需的全部事实
type OrgAccessFacts struct {
	OrgRole string // 在职成员的内置角色，否则为空
	Grants  []OrgGrantFact
	Scopes  []OrgScopeFact
}

// AccessFacts 查看者在组织里的角色、授予与部门范围，一次往返
func (s *OrgStore) AccessFacts(ctx context.Context, orgID, adminID int64) (*OrgAccessFacts, error) {
	facts := &OrgAccessFacts{}
	index := map[string]int{}
	b := &pgx.Batch{}
	b.Queue(`SELECT COALESCE((SELECT org_role FROM org_members WHERE org_id = $1 AND admin_id = $2 AND status = 'active'), '')`, orgID, adminID).
		QueryRow(func(row pgx.Row) error { return row.Scan(&facts.OrgRole) })
	b.Queue(`SELECT r.role_key, r.name, g.scope_dept_id, COALESCE(d.name, '')
		  FROM org_role_members g JOIN org_roles r ON r.id = g.org_role_id LEFT JOIN departments d ON d.id = g.scope_dept_id
		 WHERE r.org_id = $1 AND g.admin_id = $2 ORDER BY r.id, g.id`, orgID, adminID).Query(func(rows pgx.Rows) error {
		var g OrgGrantFact
		_, err := pgx.ForEachRow(rows, []any{&g.RoleKey, &g.RoleName, &g.ScopeDeptID, &g.ScopeName}, func() error {
			facts.Grants = append(facts.Grants, g)
			return nil
		})
		return err
	})
	collect := func(rows pgx.Rows) error {
		var kind, name, deptUUID string
		var root, deptID int64
		var perms []string
		_, err := pgx.ForEachRow(rows, []any{&kind, &root, &name, &perms, &deptID, &deptUUID}, func() error {
			key := fmt.Sprintf("%s/%d", kind, root)
			at, ok := index[key]
			if !ok {
				at = len(facts.Scopes)
				index[key] = at
				facts.Scopes = append(facts.Scopes, OrgScopeFact{Kind: kind, RootID: root, Name: name, Permissions: perms, DeptIDs: map[int64]bool{}})
			}
			facts.Scopes[at].DeptIDs[deptID] = true
			facts.Scopes[at].DeptUUIDs = append(facts.Scopes[at].DeptUUIDs, deptUUID)
			return nil
		})
		return err
	}
	b.Queue(`WITH roots AS (
			SELECT 'leader' AS kind, department_id AS root FROM department_members WHERE org_id = $1 AND admin_id = $2 AND is_leader
			UNION SELECT 'delegate', department_id FROM department_members
			       WHERE org_id = $1 AND delegate_to = $2 AND is_leader AND (delegate_expires_at IS NULL OR delegate_expires_at > NOW())
			UNION SELECT 'visibility', department_id FROM department_members WHERE org_id = $1 AND admin_id = $2
			UNION SELECT 'role', g.scope_dept_id FROM org_role_members g JOIN org_roles r ON r.id = g.org_role_id
			       WHERE r.org_id = $1 AND g.admin_id = $2 AND g.scope_dept_id IS NOT NULL
		)
		SELECT x.kind, x.root, rd.name, NULL::text[], d.id, d.uuid::text
		  FROM roots x JOIN departments rd ON rd.id = x.root
		  JOIN department_closure c ON c.ancestor_id = x.root JOIN departments d ON d.id = c.descendant_id
		 WHERE x.kind NOT IN ('leader', 'delegate') OR rd.status = 'active'
		 ORDER BY x.kind, x.root, c.depth, d.id`, orgID, adminID).Query(collect)
	b.Queue(`SELECT 'collab', g.id, g.name, g.permissions, d.id, d.uuid::text
		  FROM collaboration_groups g JOIN departments d ON d.id = ANY(g.dept_ids)
		 WHERE g.org_id = $1 AND EXISTS (SELECT 1 FROM department_members dm
		        WHERE dm.org_id = $1 AND dm.admin_id = $2 AND dm.department_id = ANY(g.dept_ids))
		 ORDER BY g.id, d.id`, orgID, adminID).Query(collect)
	if err := s.q.SendBatch(ctx, b).Close(); err != nil {
		return nil, err
	}
	return facts, nil
}

// ── 成员查询 ──

var orgMemberColumns = `m.id, m.uuid::text, o.uuid::text, m.admin_id, a.account, ` + adminName("a") + `, COALESCE(a.email, ''), COALESCE(a.avatar, ''),
	m.org_role, m.employee_no, COALESCE(m.title, ''), m.status, m.joined_at, m.left_at, m.invited_by, COALESCE(a.is_super_admin, FALSE),
	COALESCE(pd.uuid::text, ''), COALESCE(pd.name, '')`

const orgMemberJoins = ` FROM org_members m JOIN organizations o ON o.id = m.org_id JOIN admin_accounts a ON a.id = m.admin_id
	LEFT JOIN departments pd ON pd.id = m.primary_dept_id`

func scanOrgMemberRow(row pgx.CollectableRow) (orgdomain.Member, error) {
	m := orgdomain.Member{Departments: []orgdomain.DeptRef{}, Roles: []orgdomain.MemberRoleRef{}}
	var deptUUID, deptName string
	err := row.Scan(&m.ID, &m.UUID, &m.OrgUUID, &m.AdminID, &m.Account, &m.DisplayName, &m.Email, &m.Avatar,
		&m.OrgRole, &m.EmployeeNo, &m.Title, &m.Status, &m.JoinedAt, &m.LeftAt, &m.InvitedBy, &m.IsSuperAdmin, &deptUUID, &deptName)
	if deptUUID != "" {
		m.PrimaryDept = &orgdomain.DeptRef{UUID: deptUUID, Name: deptName}
	}
	return m, err
}

// ListMembers 组织成员
func (s *OrgStore) ListMembers(ctx context.Context, orgID int64, q orgdomain.MemberListQuery) (*orgdomain.Page[orgdomain.Member], error) {
	page, limit := normalizeOrgPaging(q.Page, q.Limit)
	empty := newOrgPage[orgdomain.Member](nil, page, limit, 0)
	w := &orgWhere{}
	w.add(`m.org_id = ?`, orgID)
	if q.Status != "" {
		w.add(`m.status = ?`, q.Status)
	} else {
		w.add(`m.status <> 'left'`)
	}
	if strings.TrimSpace(q.Keyword) != "" {
		like := orgLike(q.Keyword)
		w.add(`(a.account ILIKE ? OR a.display_name ILIKE ? OR a.email ILIKE ? OR m.employee_no ILIKE ? OR m.title ILIKE ?)`, like, like, like, like, like)
	}
	if q.OrgRole != "" {
		w.add(`m.org_role = ?`, q.OrgRole)
	}
	for _, id := range []string{q.RoleUUID, q.PositionUUID, q.DeptUUID} {
		if id != "" && !isUUIDLike(id) {
			return empty, nil
		}
	}
	if q.RoleUUID != "" {
		w.add(`EXISTS (SELECT 1 FROM org_role_members g JOIN org_roles r ON r.id = g.org_role_id
			WHERE r.org_id = m.org_id AND r.uuid = ? AND g.admin_id = m.admin_id)`, q.RoleUUID)
	}
	if q.PositionUUID != "" {
		w.add(`EXISTS (SELECT 1 FROM department_members dm JOIN positions p ON p.id = dm.position_id
			WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id AND p.uuid = ?)`, q.PositionUUID)
	}
	switch {
	case q.Unassigned:
		w.add(`NOT EXISTS (SELECT 1 FROM department_members dm WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id)`)
	case q.DeptUUID != "" && q.IncludeSubDept:
		w.add(`EXISTS (SELECT 1 FROM department_members dm JOIN department_closure c ON c.descendant_id = dm.department_id
			JOIN departments d ON d.id = c.ancestor_id WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id AND d.uuid = ?)`, q.DeptUUID)
	case q.DeptUUID != "":
		w.add(`EXISTS (SELECT 1 FROM department_members dm JOIN departments d ON d.id = dm.department_id
			WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id AND d.uuid = ?)`, q.DeptUUID)
	}
	if q.DeptScope != nil {
		w.add(`(m.admin_id = ? OR EXISTS (SELECT 1 FROM department_members dm
			WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id AND dm.department_id = ANY(?)))`, q.ViewerID, q.DeptScope)
	}
	order := `CASE m.org_role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'manager' THEN 2 WHEN 'member' THEN 3 ELSE 4 END, m.joined_at, m.id`
	switch q.Sort {
	case "joined":
		order = `m.joined_at DESC, m.id DESC`
	case "name":
		order = adminName("a") + `, m.id`
	case "employeeNo":
		order = `m.employee_no = '', length(m.employee_no), m.employee_no, m.id`
	}
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*)`+orgMemberJoins+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, fmt.Sprintf(`SELECT %s%s%s ORDER BY %s LIMIT %d OFFSET %d`,
		orgMemberColumns, orgMemberJoins, w.sql(), order, limit, (page-1)*limit), w.args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanOrgMemberRow)
	if err != nil {
		return nil, err
	}
	if err := s.fillMembers(ctx, orgID, items); err != nil {
		return nil, err
	}
	return newOrgPage(items, page, limit, total), nil
}

// fillMembers 给一页成员补上部门与自定义角色
func (s *OrgStore) fillMembers(ctx context.Context, orgID int64, items []orgdomain.Member) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	at := make(map[int64]int, len(items))
	for i, m := range items {
		ids[i], at[m.AdminID] = m.AdminID, i
	}
	b := &pgx.Batch{}
	b.Queue(`SELECT dm.admin_id, d.id, d.uuid::text, d.name, dm.is_leader,
		       (SELECT string_agg(x.name, ' / ' ORDER BY c.depth DESC) FROM department_closure c JOIN departments x ON x.id = c.ancestor_id WHERE c.descendant_id = d.id)
		  FROM department_members dm JOIN departments d ON d.id = dm.department_id
		 WHERE dm.org_id = $1 AND dm.admin_id = ANY($2) ORDER BY d.depth, d.sort_order, d.id`, orgID, ids).Query(func(rows pgx.Rows) error {
		var admin int64
		var ref orgdomain.DeptRef
		_, err := pgx.ForEachRow(rows, []any{&admin, &ref.ID, &ref.UUID, &ref.Name, &ref.IsLeader, &ref.FullName}, func() error {
			m := &items[at[admin]]
			m.Departments = append(m.Departments, ref)
			return nil
		})
		return err
	})
	b.Queue(`SELECT g.admin_id, r.uuid::text, r.name, COALESCE(d.uuid::text, ''), COALESCE(d.name, '')
		  FROM org_role_members g JOIN org_roles r ON r.id = g.org_role_id LEFT JOIN departments d ON d.id = g.scope_dept_id
		 WHERE r.org_id = $1 AND g.admin_id = ANY($2) ORDER BY r.id, g.id`, orgID, ids).Query(func(rows pgx.Rows) error {
		var admin int64
		var roleUUID, roleName, deptUUID, deptName string
		_, err := pgx.ForEachRow(rows, []any{&admin, &roleUUID, &roleName, &deptUUID, &deptName}, func() error {
			ref := orgdomain.MemberRoleRef{UUID: roleUUID, Name: roleName}
			if deptUUID != "" {
				ref.ScopeDept = &orgdomain.DeptRef{UUID: deptUUID, Name: deptName}
			}
			m := &items[at[admin]]
			m.Roles = append(m.Roles, ref)
			return nil
		})
		return err
	})
	return s.q.SendBatch(ctx, b).Close()
}

// GetMember 单个成员（含已离开的）
func (s *OrgStore) GetMember(ctx context.Context, orgID, adminID int64) (*orgdomain.Member, error) {
	members, err := s.MembersByID(ctx, orgID, []int64{adminID})
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, orgNotFound(40474, "成员不存在")
	}
	return &members[0], nil
}

// MembersByID 批量取成员
func (s *OrgStore) MembersByID(ctx context.Context, orgID int64, adminIDs []int64) ([]orgdomain.Member, error) {
	rows, err := s.q.Query(ctx, `SELECT `+orgMemberColumns+orgMemberJoins+` WHERE m.org_id = $1 AND m.admin_id = ANY($2) ORDER BY m.id`, orgID, adminIDs)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanOrgMemberRow)
	if err != nil {
		return nil, err
	}
	return items, s.fillMembers(ctx, orgID, items)
}

// AllMembers 全部未离开的成员（导出用）
func (s *OrgStore) AllMembers(ctx context.Context, orgID int64) ([]orgdomain.Member, error) {
	rows, err := s.q.Query(ctx, `SELECT `+orgMemberColumns+orgMemberJoins+` WHERE m.org_id = $1 AND m.status <> 'left' ORDER BY m.id`, orgID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanOrgMemberRow)
	if err != nil {
		return nil, err
	}
	return items, s.fillMembers(ctx, orgID, items)
}

// MemberRoles 一批管理员在组织里的内置角色，只含未离开的
func (s *OrgStore) MemberRoles(ctx context.Context, orgID int64, adminIDs []int64) (map[int64]string, error) {
	rows, err := s.q.Query(ctx, `SELECT admin_id, org_role FROM org_members WHERE org_id = $1 AND admin_id = ANY($2) AND status <> 'left'`, orgID, adminIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	var id int64
	var role string
	_, err = pgx.ForEachRow(rows, []any{&id, &role}, func() error { out[id] = role; return nil })
	return out, err
}

// AssertMembers 全部必须是在职成员
func (s *OrgStore) AssertMembers(ctx context.Context, orgID int64, adminIDs []int64) error {
	var n int
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND admin_id = ANY($2) AND status = 'active'`, orgID, adminIDs).Scan(&n); err != nil {
		return err
	}
	distinct := map[int64]bool{}
	for _, id := range adminIDs {
		distinct[id] = true
	}
	if n < len(distinct) {
		return orgBad(40048, "该管理员不是本组织的在职成员，请先加入组织")
	}
	return nil
}

// AdminNames 一批管理员的显示名；不存在的不在结果里
func (s *OrgStore) AdminNames(ctx context.Context, adminIDs []int64) (map[int64]string, error) {
	rows, err := s.q.Query(ctx, `SELECT a.id, `+adminName("a")+` FROM admin_accounts a WHERE a.id = ANY($1)`, adminIDs)
	if err != nil {
		return nil, err
	}
	out := map[int64]string{}
	var id int64
	var name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
	return out, err
}

// AdminIDsByAccount 按登录账号（忽略大小写）取管理员
func (s *OrgStore) AdminIDsByAccount(ctx context.Context, accounts []string) (map[string]int64, error) {
	rows, err := s.q.Query(ctx, `SELECT lower(account), id FROM admin_accounts WHERE lower(account) = ANY($1)`, accounts)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	var account string
	var id int64
	_, err = pgx.ForEachRow(rows, []any{&account, &id}, func() error { out[account] = id; return nil })
	return out, err
}

// SearchAssignable 可以加入组织的管理员
func (s *OrgStore) SearchAssignable(ctx context.Context, orgID int64, keyword string, excludeExisting bool, limit int) ([]orgdomain.Member, error) {
	if limit < 1 || limit > 50 {
		limit = 20
	}
	rows, err := s.q.Query(ctx, `SELECT a.id, a.account, `+adminName("a")+`, COALESCE(a.email, ''), COALESCE(a.avatar, ''), COALESCE(a.is_super_admin, FALSE),
		       COALESCE(m.org_role, '')
		  FROM admin_accounts a LEFT JOIN org_members m ON m.org_id = $1 AND m.admin_id = a.id AND m.status <> 'left'
		 WHERE a.status = 'active' AND (NOT $3 OR m.id IS NULL)
		   AND (a.account ILIKE $2 OR a.display_name ILIKE $2 OR a.email ILIKE $2)
		 ORDER BY a.account LIMIT $4`, orgID, orgLike(keyword), excludeExisting, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.Member, error) {
		m := orgdomain.Member{Departments: []orgdomain.DeptRef{}, Roles: []orgdomain.MemberRoleRef{}}
		err := row.Scan(&m.AdminID, &m.Account, &m.DisplayName, &m.Email, &m.Avatar, &m.IsSuperAdmin, &m.OrgRole)
		return m, err
	})
}

// ── 成员写入 ──

// AddMembers 把一批管理员加入组织，返回真正新加入的人；已经在组织里的跳过。
// 曾经离开的人恢复原来那一行（工号不变），默认角色随加入自动授予。
func (s *OrgStore) AddMembers(ctx context.Context, org *OrgCore, adminIDs []int64, role, title string, invitedBy int64) ([]int64, error) {
	rows, err := s.q.Query(ctx, `INSERT INTO org_members AS m (org_id, admin_id, org_role, title, status, invited_by)
		SELECT $1::bigint, a.id, $3::text, $4::text, 'active', $5::bigint FROM admin_accounts a WHERE a.id = ANY($2::bigint[]) ORDER BY array_position($2::bigint[], a.id)
		ON CONFLICT (org_id, admin_id) DO UPDATE SET org_role = EXCLUDED.org_role, title = EXCLUDED.title, status = 'active',
			joined_at = NOW(), left_at = NULL, invited_by = EXCLUDED.invited_by, updated_at = NOW()
		WHERE m.status = 'left' RETURNING admin_id`, org.ID, adminIDs, role, title, nullableID(invitedBy))
	if err != nil {
		return nil, err
	}
	added, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(added) == 0 {
		return added, err
	}
	if org.Quota.MemberLimit > 0 {
		var n int
		if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND status <> 'left'`, org.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n > org.Quota.MemberLimit {
			return nil, orgConflict(40947, fmt.Sprintf("组织最多 %d 名成员", org.Quota.MemberLimit))
		}
	}
	b := &pgx.Batch{}
	b.Queue(`INSERT INTO org_role_members (org_role_id, admin_id, granted_by)
		SELECT r.id, a, $3 FROM org_roles r CROSS JOIN unnest($2::bigint[]) a WHERE r.org_id = $1 AND r.is_default ON CONFLICT DO NOTHING`,
		org.ID, added, nullableID(invitedBy))
	// 直接加入后，发给他的待处理邀请不再有意义
	b.Queue(`UPDATE department_invitations SET status = 'cancelled', responded_at = NOW()
		WHERE org_id = $1 AND invitee_id = ANY($2) AND status = 'pending' AND department_id IS NULL`, org.ID, added)
	return added, s.q.SendBatch(ctx, b).Close()
}

// UpdateMember 改称谓与状态，nil 不动
func (s *OrgStore) UpdateMember(ctx context.Context, orgID, adminID int64, title, status *string) error {
	_, err := s.q.Exec(ctx, `UPDATE org_members SET title = COALESCE($3, title), status = COALESCE($4, status), updated_at = NOW()
		WHERE org_id = $1 AND admin_id = $2`, orgID, adminID, title, status)
	return err
}

// SetMemberRole 改内置角色；所有者只能经转让产生
func (s *OrgStore) SetMemberRole(ctx context.Context, orgID, adminID int64, role string) error {
	_, err := s.q.Exec(ctx, `UPDATE org_members SET org_role = $3, updated_at = NOW()
		WHERE org_id = $1 AND admin_id = $2 AND org_role <> 'owner'`, orgID, adminID, role)
	return err
}

// RemoveMember 离开组织：保留成员行（工号与历史），其余关系全部收掉
func (s *OrgStore) RemoveMember(ctx context.Context, orgID, adminID int64) error {
	var role string
	err := s.q.QueryRow(ctx, `SELECT org_role FROM org_members WHERE org_id = $1 AND admin_id = $2 AND status <> 'left'`, orgID, adminID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return orgNotFound(40474, "成员不存在")
	}
	if err != nil {
		return err
	}
	if role == orgdomain.RoleOwner {
		return orgBad(40050, "不能移除组织所有者，请先转让所有权")
	}
	b := &pgx.Batch{}
	b.Queue(`UPDATE departments SET leader_id = NULL, updated_at = NOW() WHERE org_id = $1 AND leader_id = $2`, orgID, adminID)
	b.Queue(`UPDATE department_members SET reporting_to = NULL WHERE org_id = $1 AND reporting_to = $2`, orgID, adminID)
	b.Queue(`UPDATE department_members SET delegate_to = NULL, delegate_expires_at = NULL WHERE org_id = $1 AND delegate_to = $2`, orgID, adminID)
	b.Queue(`DELETE FROM department_members WHERE org_id = $1 AND admin_id = $2`, orgID, adminID)
	b.Queue(`DELETE FROM org_role_members g USING org_roles r WHERE r.id = g.org_role_id AND r.org_id = $1 AND g.admin_id = $2`, orgID, adminID)
	b.Queue(`UPDATE org_members SET status = 'left', left_at = NOW(), primary_dept_id = NULL, org_role = 'member', updated_at = NOW()
		WHERE org_id = $1 AND admin_id = $2`, orgID, adminID)
	b.Queue(`UPDATE department_invitations SET status = 'cancelled', responded_at = NOW() WHERE org_id = $1 AND inviter_id = $2 AND status = 'pending'`, orgID, adminID)
	// 等着他审批的转给其余审批人；只剩他一个时交给所有者
	b.Queue(`UPDATE approval_instances i SET pending_approvers = CASE
			WHEN array_length(i.pending_approvers, 1) > 1 THEN array_remove(i.pending_approvers, $2::bigint)
			ELSE (SELECT CASE WHEN o.owner_id IS NULL THEN '{}' ELSE ARRAY[o.owner_id] END FROM organizations o WHERE o.id = i.org_id) END,
			updated_at = NOW()
		WHERE i.org_id = $1 AND i.status = 'pending' AND i.pending_approvers @> ARRAY[$2::bigint]`, orgID, adminID)
	return s.q.SendBatch(ctx, b).Close()
}

// ── 邀请 ──

var orgInvitationSelect = `SELECT i.id, i.uuid::text, i.org_id, o.uuid::text, o.name, i.department_id, COALESCE(d.uuid::text, ''), COALESCE(d.name, ''),
	i.inviter_id, ` + adminName("s") + `, i.invitee_id, ` + adminName("a") + `, COALESCE(a.account, ''), COALESCE(a.avatar, ''),
	i.org_role, i.is_leader, CASE WHEN i.status = 'pending' AND i.expires_at <= NOW() THEN 'expired' ELSE i.status END,
	COALESCE(i.message, ''), i.responded_at, i.expires_at, i.created_at`

const orgInvitationJoins = ` FROM department_invitations i JOIN organizations o ON o.id = i.org_id
	LEFT JOIN departments d ON d.id = i.department_id
	LEFT JOIN admin_accounts s ON s.id = i.inviter_id LEFT JOIN admin_accounts a ON a.id = i.invitee_id`

func scanOrgInvitation(row pgx.CollectableRow) (orgdomain.Invitation, error) {
	var i orgdomain.Invitation
	err := row.Scan(&i.ID, &i.UUID, &i.OrgID, &i.OrgUUID, &i.OrgName, &i.DeptID, &i.DeptUUID, &i.DeptName,
		&i.InviterID, &i.InviterName, &i.InviteeID, &i.InviteeName, &i.InviteeAccount, &i.InviteeAvatar,
		&i.OrgRole, &i.IsLeader, &i.Status, &i.Message, &i.RespondedAt, &i.ExpiresAt, &i.CreatedAt)
	return i, err
}

// CreateInvitations 批量邀请。已有待处理的同类邀请不重复发，返回本次涉及的全部邀请。
func (s *OrgStore) CreateInvitations(ctx context.Context, org *OrgCore, dept *OrgDept, in orgdomain.InviteInput, inviterID int64) ([]orgdomain.Invitation, error) {
	var deptID *int64
	if dept != nil {
		deptID = &dept.ID
	}
	expires := time.Now().Add(time.Duration(org.Rules.InviteExpireDays) * 24 * time.Hour)
	// 到期未处理的先收掉，否则会占住「同人同部门只能有一条待处理」的唯一索引
	if _, err := s.q.Exec(ctx, `UPDATE department_invitations SET status = 'expired'
		WHERE org_id = $1 AND invitee_id = ANY($2) AND status = 'pending' AND expires_at <= NOW()`, org.ID, in.AdminIDs); err != nil {
		return nil, err
	}
	if _, err := s.q.Exec(ctx, `INSERT INTO department_invitations (org_id, department_id, inviter_id, invitee_id, org_role, is_leader, status, message, expires_at)
		SELECT $1, $2, $3, a.id, $5, $6, 'pending', $7, $8 FROM admin_accounts a WHERE a.id = ANY($4) ORDER BY a.id ON CONFLICT DO NOTHING`,
		org.ID, deptID, inviterID, in.AdminIDs, in.OrgRole, in.IsLeader, in.Message, expires); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, orgInvitationSelect+orgInvitationJoins+` WHERE i.org_id = $1 AND i.department_id IS NOT DISTINCT FROM $2
		AND i.invitee_id = ANY($3) AND i.status = 'pending' ORDER BY i.id`, org.ID, deptID, in.AdminIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanOrgInvitation)
}

// GetInvitation 单条邀请
func (s *OrgStore) GetInvitation(ctx context.Context, inviteUUID string) (*orgdomain.Invitation, error) {
	if !isUUIDLike(inviteUUID) {
		return nil, orgNotFound(40461, "邀请不存在或已处理")
	}
	rows, err := s.q.Query(ctx, orgInvitationSelect+orgInvitationJoins+` WHERE i.uuid = $1`, inviteUUID)
	if err != nil {
		return nil, err
	}
	inv, err := pgx.CollectExactlyOneRow(rows, scanOrgInvitation)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, orgNotFound(40461, "邀请不存在或已处理")
	}
	return &inv, err
}

// ListInvitations 邀请列表
func (s *OrgStore) ListInvitations(ctx context.Context, q orgdomain.InvitationQuery) (*orgdomain.Page[orgdomain.Invitation], error) {
	page, limit := normalizeOrgPaging(q.Page, q.Limit)
	w := &orgWhere{}
	switch {
	case q.OrgID > 0:
		w.add(`i.org_id = ?`, q.OrgID)
		if q.DeptScope != nil {
			w.add(`(i.inviter_id = ? OR i.department_id = ANY(?))`, q.AdminID, q.DeptScope)
		}
	case q.Role == "sent":
		w.add(`i.inviter_id = ?`, q.AdminID)
	default:
		w.add(`i.invitee_id = ?`, q.AdminID)
	}
	switch q.Status {
	case "":
	case "pending":
		w.add(`i.status = 'pending' AND i.expires_at > NOW()`)
	case "expired":
		w.add(`(i.status = 'expired' OR (i.status = 'pending' AND i.expires_at <= NOW()))`)
	default:
		w.add(`i.status = ?`, q.Status)
	}
	if strings.TrimSpace(q.Keyword) != "" {
		like := orgLike(q.Keyword)
		w.add(`(a.account ILIKE ? OR a.display_name ILIKE ? OR o.name ILIKE ? OR d.name ILIKE ?)`, like, like, like, like)
	}
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*)`+orgInvitationJoins+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, fmt.Sprintf(`%s%s%s ORDER BY i.id DESC LIMIT %d OFFSET %d`,
		orgInvitationSelect, orgInvitationJoins, w.sql(), limit, (page-1)*limit), w.args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanOrgInvitation)
	if err != nil {
		return nil, err
	}
	return newOrgPage(items, page, limit, total), nil
}

// CloseInvitation 把待处理的邀请改成终态；条件更新，已处理过的返回 40461
func (s *OrgStore) CloseInvitation(ctx context.Context, inviteID int64, status string) error {
	tag, err := s.q.Exec(ctx, `UPDATE department_invitations SET status = $2::text, responded_at = NOW()
		WHERE id = $1 AND status = 'pending' AND (expires_at > NOW() OR $2::text = 'cancelled')`, inviteID, status)
	if err == nil && tag.RowsAffected() == 0 {
		return orgNotFound(40461, "邀请不存在、已处理或已过期")
	}
	return err
}

// ResendInvitation 重新计时；已过期的恢复为待处理
func (s *OrgStore) ResendInvitation(ctx context.Context, inviteID int64, days int) error {
	tag, err := s.q.Exec(ctx, `UPDATE department_invitations SET status = 'pending', responded_at = NULL, expires_at = NOW() + make_interval(days => $2)
		WHERE id = $1 AND status IN ('pending', 'expired')`, inviteID, days)
	if err != nil {
		if isDuplicateKeyError(err) {
			return orgConflict(40976, "已有一条待处理的相同邀请")
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return orgConflict(40976, "只有待处理或已过期的邀请可以重发")
	}
	return nil
}

// CountMyInvitations 等我答复的邀请数
func (s *OrgStore) CountMyInvitations(ctx context.Context, adminID int64) (int64, error) {
	var n int64
	err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM department_invitations WHERE invitee_id = $1 AND status = 'pending' AND expires_at > NOW()`, adminID).Scan(&n)
	return n, err
}

// SweepExpired 到期收尾：邀请置为过期、代理清除。返回两者数量。
func (s *OrgStore) SweepExpired(ctx context.Context) (invites, delegates int64, err error) {
	tag, err := s.q.Exec(ctx, `UPDATE department_invitations SET status = 'expired' WHERE status = 'pending' AND expires_at <= NOW()`)
	if err != nil {
		return 0, 0, err
	}
	invites = tag.RowsAffected()
	tag, err = s.q.Exec(ctx, `UPDATE department_members SET delegate_to = NULL, delegate_expires_at = NULL
		WHERE delegate_to IS NOT NULL AND delegate_expires_at <= NOW()`)
	return invites, tag.RowsAffected(), err
}
