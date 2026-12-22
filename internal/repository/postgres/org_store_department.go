package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	orgdomain "aegis/internal/domain/organization"
	apperrors "aegis/pkg/errors"

	"github.com/jackc/pgx/v5"
)

// OrgDept 写入判定需要的最小部门信息
type OrgDept struct {
	ID          int64
	UUID        string
	Name        string
	ParentID    *int64
	Path        string
	Depth       int
	Status      string
	LeaderID    *int64
	MemberLimit int
}

const orgDeptColumns = `d.id, d.uuid::text, d.name, d.parent_id, d.path, d.depth, d.status, d.leader_id, d.member_limit`

func scanOrgDept(row pgx.CollectableRow) (OrgDept, error) {
	var d OrgDept
	err := row.Scan(&d.ID, &d.UUID, &d.Name, &d.ParentID, &d.Path, &d.Depth, &d.Status, &d.LeaderID, &d.MemberLimit)
	return d, err
}

// Dept 按 UUID 取本组织的部门
func (s *OrgStore) Dept(ctx context.Context, orgID int64, deptUUID string) (*OrgDept, error) {
	depts, err := s.Depts(ctx, orgID, []string{deptUUID})
	if err != nil {
		return nil, err
	}
	return &depts[0], nil
}

// Depts 按 UUID 批量取本组织的部门，顺序与入参一致；有一个不存在就报错
func (s *OrgStore) Depts(ctx context.Context, orgID int64, uuids []string) ([]OrgDept, error) {
	if len(uuids) == 0 {
		return []OrgDept{}, nil
	}
	for _, id := range uuids {
		if !isUUIDLike(id) {
			return nil, orgNotFound(40472, "部门不存在")
		}
	}
	rows, err := s.q.Query(ctx, `SELECT `+orgDeptColumns+` FROM departments d WHERE d.org_id = $1 AND d.uuid = ANY($2::uuid[])`, orgID, uuids)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, scanOrgDept)
	if err != nil {
		return nil, err
	}
	byUUID := make(map[string]OrgDept, len(found))
	for _, d := range found {
		byUUID[d.UUID] = d
	}
	out := make([]OrgDept, 0, len(uuids))
	seen := map[string]bool{}
	for _, id := range uuids {
		if seen[id] {
			continue
		}
		seen[id] = true
		d, ok := byUUID[id]
		if !ok {
			return nil, orgNotFound(40472, "部门不存在")
		}
		out = append(out, d)
	}
	return out, nil
}

// ListDepartments 组织的全部部门（平铺）。scope 为 nil 不限，否则只返回这些部门。
// 含子部门的人数一次聚合得出，不逐行相关子查询。
func (s *OrgStore) ListDepartments(ctx context.Context, orgID int64, status string, scope []int64) ([]orgdomain.Department, error) {
	rows, err := s.q.Query(ctx, `WITH direct AS (
			SELECT department_id, COUNT(*) AS n FROM department_members WHERE org_id = $1 GROUP BY 1
		), total AS (
			SELECT c.ancestor_id, COUNT(DISTINCT dm.admin_id) AS n
			  FROM department_members dm JOIN department_closure c ON c.descendant_id = dm.department_id
			 WHERE dm.org_id = $1 GROUP BY 1
		), kids AS (
			SELECT parent_id, COUNT(*) AS n FROM departments WHERE org_id = $1 AND parent_id IS NOT NULL GROUP BY 1
		)
		SELECT d.id, d.uuid::text, d.org_id, o.uuid::text, d.parent_id, COALESCE(p.uuid::text, ''), d.path, d.depth, d.name, d.code,
		       d.kind, COALESCE(d.description, ''), d.sort_order, d.leader_id, `+adminName("a")+`, COALESCE(a.avatar, ''),
		       d.status, d.member_limit, COALESCE(direct.n, 0), COALESCE(total.n, 0), COALESCE(kids.n, 0), d.created_at, d.updated_at
		  FROM departments d JOIN organizations o ON o.id = d.org_id
		  LEFT JOIN departments p ON p.id = d.parent_id
		  LEFT JOIN admin_accounts a ON a.id = d.leader_id
		  LEFT JOIN direct ON direct.department_id = d.id
		  LEFT JOIN total ON total.ancestor_id = d.id
		  LEFT JOIN kids ON kids.parent_id = d.id
		 WHERE d.org_id = $1 AND ($2 = '' OR d.status = $2) AND ($3::bigint[] IS NULL OR d.id = ANY($3))
		 ORDER BY d.depth, d.sort_order, d.id`, orgID, status, scope)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.Department, error) {
		var d orgdomain.Department
		err := row.Scan(&d.ID, &d.UUID, &d.OrgID, &d.OrgUUID, &d.ParentID, &d.ParentUUID, &d.Path, &d.Depth, &d.Name, &d.Code,
			&d.Kind, &d.Description, &d.SortOrder, &d.LeaderID, &d.LeaderName, &d.LeaderAvatar,
			&d.Status, &d.MemberLimit, &d.MemberCount, &d.TotalMemberCount, &d.ChildCount, &d.CreatedAt, &d.UpdatedAt)
		return d, err
	})
}

// GetDepartment 单个部门的完整信息
func (s *OrgStore) GetDepartment(ctx context.Context, orgID, deptID int64) (*orgdomain.Department, error) {
	list, err := s.ListDepartments(ctx, orgID, "", []int64{deptID})
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, orgNotFound(40472, "部门不存在")
	}
	return &list[0], nil
}

// checkDeptQuota 部门总数配额，在写入之后判定（组织行已锁，不会并发穿透）
func (s *OrgStore) checkDeptQuota(ctx context.Context, org *OrgCore) error {
	if org.Quota.DeptLimit <= 0 {
		return nil
	}
	var n int
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM departments WHERE org_id = $1`, org.ID).Scan(&n); err != nil {
		return err
	}
	if n > org.Quota.DeptLimit {
		return orgConflict(40946, fmt.Sprintf("组织最多创建 %d 个部门", org.Quota.DeptLimit))
	}
	return nil
}

func (s *OrgStore) insertDept(ctx context.Context, orgID int64, parent *OrgDept, name, kind, description string, memberLimit int) (*OrgDept, error) {
	d := OrgDept{Name: name, Status: "active", MemberLimit: memberLimit}
	parentPath := ""
	if parent != nil {
		d.ParentID, parentPath, d.Depth = &parent.ID, parent.Path, parent.Depth+1
	}
	if err := s.q.QueryRow(ctx, `INSERT INTO departments (org_id, parent_id, name, code, kind, description, member_limit, depth, path, sort_order)
		VALUES ($1, $2, $3, '', $4, $5, $6, $7, '',
		        (SELECT COALESCE(MAX(sort_order) + 1, 0) FROM departments WHERE org_id = $1 AND parent_id IS NOT DISTINCT FROM $2))
		RETURNING id, uuid::text`, orgID, d.ParentID, name, kind, description, memberLimit, d.Depth).Scan(&d.ID, &d.UUID); err != nil {
		return nil, err
	}
	d.Path = orgdomain.MaterializePath(parentPath, d.ID)
	b := &pgx.Batch{}
	b.Queue(`UPDATE departments SET path = $2 WHERE id = $1`, d.ID, d.Path)
	b.Queue(`INSERT INTO department_closure (ancestor_id, descendant_id, depth)
		SELECT ancestor_id, $1::bigint, depth + 1 FROM department_closure WHERE descendant_id = $2
		UNION ALL SELECT $1::bigint, $1::bigint, 0 ON CONFLICT DO NOTHING`, d.ID, d.ParentID)
	return &d, s.q.SendBatch(ctx, b).Close()
}

// CreateDept 新建部门；指定负责人时他必须是在职成员，并自动加入该部门
func (s *OrgStore) CreateDept(ctx context.Context, org *OrgCore, parent *OrgDept, in orgdomain.CreateDeptInput) (*OrgDept, error) {
	d, err := s.insertDept(ctx, org.ID, parent, in.Name, in.Kind, in.Description, in.MemberLimit)
	if err != nil {
		return nil, err
	}
	if err := s.checkDeptQuota(ctx, org); err != nil {
		return nil, err
	}
	if in.LeaderAdmin > 0 {
		if err := s.SetDeptLeader(ctx, org.ID, d.ID, in.LeaderAdmin); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// CreateOutline 按大纲建一批部门，返回建出的数量
func (s *OrgStore) CreateOutline(ctx context.Context, org *OrgCore, parent *OrgDept, items []orgdomain.DeptOutline) (int, error) {
	var walk func(parent *OrgDept, items []orgdomain.DeptOutline) (int, error)
	walk = func(parent *OrgDept, items []orgdomain.DeptOutline) (int, error) {
		n := 0
		for _, item := range items {
			d, err := s.insertDept(ctx, org.ID, parent, item.Name, defaultString(item.Kind, "department"), "", 0)
			if err != nil {
				return n, err
			}
			sub, err := walk(d, item.Children)
			n += 1 + sub
			if err != nil {
				return n, err
			}
		}
		return n, nil
	}
	n, err := walk(parent, items)
	if err != nil {
		return 0, err
	}
	return n, s.checkDeptQuota(ctx, org)
}

// UpdateDept 更新部门资料，nil 字段不动
func (s *OrgStore) UpdateDept(ctx context.Context, orgID, deptID int64, in orgdomain.UpdateDeptInput) error {
	if _, err := s.q.Exec(ctx, `UPDATE departments SET name = COALESCE($2, name), kind = COALESCE($3, kind),
			description = COALESCE($4, description), status = COALESCE($5, status), member_limit = COALESCE($6, member_limit),
			updated_at = NOW() WHERE id = $1`, deptID, in.Name, in.Kind, in.Description, in.Status, in.MemberLimit); err != nil {
		return err
	}
	if in.ClearLeader {
		return s.SetDeptLeader(ctx, orgID, deptID, 0)
	}
	if in.LeaderAdmin != nil && *in.LeaderAdmin > 0 {
		return s.SetDeptLeader(ctx, orgID, deptID, *in.LeaderAdmin)
	}
	return nil
}

// SetDeptLeader 设置或清除（adminID = 0）部门负责人。
//
// 负责人记在两处（departments.leader_id 与 department_members.is_leader），只允许从这里改，
// 两处因此始终一致；换人时原负责人的代理一并清掉。
func (s *OrgStore) SetDeptLeader(ctx context.Context, orgID, deptID, adminID int64) error {
	if adminID > 0 {
		if err := s.AssertMembers(ctx, orgID, []int64{adminID}); err != nil {
			return err
		}
		if err := s.AddToDepts(ctx, orgID, []int64{adminID}, []int64{deptID}); err != nil {
			return err
		}
	}
	b := &pgx.Batch{}
	b.Queue(`UPDATE department_members SET is_leader = FALSE, delegate_to = NULL, delegate_expires_at = NULL
		WHERE department_id = $1 AND is_leader AND admin_id <> $2`, deptID, adminID)
	b.Queue(`UPDATE department_members SET is_leader = TRUE WHERE department_id = $1 AND admin_id = $2`, deptID, adminID)
	b.Queue(`UPDATE departments SET leader_id = $2, updated_at = NOW() WHERE id = $1`, deptID, nullableID(adminID))
	return s.q.SendBatch(ctx, b).Close()
}

// MoveDept 移动部门并把它放到同级的 position 处（nil 排到末尾）
func (s *OrgStore) MoveDept(ctx context.Context, orgID int64, d *OrgDept, parent *OrgDept, position *int) error {
	var parentID *int64
	parentPath, depth := "", 0
	if parent != nil {
		if parent.ID == d.ID {
			return orgBad(40046, "不能把部门移动到它自己下面")
		}
		if orgdomain.IsDescendantPath(d.Path, parent.Path) {
			return orgBad(40047, "不能把部门移动到它自己的子部门下面")
		}
		parentID, parentPath, depth = &parent.ID, parent.Path, parent.Depth+1
	}
	if err := s.relocateDept(ctx, d, parentID, parentPath, depth); err != nil {
		return err
	}
	rows, err := s.q.Query(ctx, `SELECT id FROM departments WHERE org_id = $1 AND parent_id IS NOT DISTINCT FROM $2 AND id <> $3
		ORDER BY sort_order, id`, orgID, parentID, d.ID)
	if err != nil {
		return err
	}
	siblings, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	at := len(siblings)
	if position != nil && *position >= 0 && *position < at {
		at = *position
	}
	order := make([]int64, 0, len(siblings)+1)
	order = append(append(append(order, siblings[:at]...), d.ID), siblings[at:]...)
	_, err = s.q.Exec(ctx, `UPDATE departments d SET sort_order = x.ord - 1 FROM unnest($1::bigint[]) WITH ORDINALITY AS x(id, ord)
		WHERE d.id = x.id AND d.sort_order <> x.ord - 1`, order)
	return err
}

// relocateDept 把部门连同子树挂到新父节点下：重写物化路径 + 重建闭包
func (s *OrgStore) relocateDept(ctx context.Context, d *OrgDept, parentID *int64, parentPath string, depth int) error {
	newPath := orgdomain.MaterializePath(parentPath, d.ID)
	b := &pgx.Batch{}
	b.Queue(`UPDATE departments SET parent_id = $2, updated_at = NOW() WHERE id = $1`, d.ID, parentID)
	b.Queue(`UPDATE departments SET path = $1 || substring(path FROM $2::int), depth = depth + $3::int
		WHERE path LIKE $4 || '%'`, newPath, len(d.Path)+1, depth-d.Depth, d.Path)
	// 切断子树与所有旧祖先的连线，子树内部的保持不动
	b.Queue(`DELETE FROM department_closure
		WHERE descendant_id IN (SELECT descendant_id FROM department_closure WHERE ancestor_id = $1)
		  AND ancestor_id NOT IN (SELECT descendant_id FROM department_closure WHERE ancestor_id = $1)`, d.ID)
	// 新祖先链 × 子树
	if parentID != nil {
		b.Queue(`INSERT INTO department_closure (ancestor_id, descendant_id, depth)
			SELECT sup.ancestor_id, sub.descendant_id, sup.depth + sub.depth + 1
			  FROM department_closure sup CROSS JOIN department_closure sub
			 WHERE sup.descendant_id = $1 AND sub.ancestor_id = $2 ON CONFLICT DO NOTHING`, *parentID, d.ID)
	}
	return s.q.SendBatch(ctx, b).Close()
}

// DeptUsage 部门的直属子部门数与直属成员数
func (s *OrgStore) DeptUsage(ctx context.Context, deptID int64) (children, members int, err error) {
	err = s.q.QueryRow(ctx, `SELECT (SELECT COUNT(*) FROM departments WHERE parent_id = $1),
		(SELECT COUNT(*) FROM department_members WHERE department_id = $1)`, deptID).Scan(&children, &members)
	return
}

// DeleteDept 删除部门，按策略处置子部门与成员
func (s *OrgStore) DeleteDept(ctx context.Context, orgID int64, d *OrgDept, strategy orgdomain.DeleteDeptStrategy) error {
	switch strategy {
	case orgdomain.DeleteCascade:
		// 父子外键是 RESTRICT：先摘掉子树内部的父子关系，再整批删
		if _, err := s.q.Exec(ctx, `UPDATE departments SET parent_id = NULL WHERE path LIKE $1 || '%' AND id <> $2`, d.Path, d.ID); err != nil {
			return err
		}
		if _, err := s.q.Exec(ctx, `DELETE FROM departments WHERE path LIKE $1 || '%'`, d.Path); err != nil {
			return err
		}
	case orgdomain.DeleteReparent:
		if err := s.absorbDept(ctx, orgID, d, d.ParentID); err != nil {
			return err
		}
	default:
		children, members, err := s.DeptUsage(ctx, d.ID)
		if err != nil {
			return err
		}
		if children > 0 {
			return orgConflict(40941, fmt.Sprintf("该部门下还有 %d 个子部门", children))
		}
		if members > 0 {
			return orgConflict(40942, fmt.Sprintf("该部门还有 %d 名成员", members))
		}
		if _, err := s.q.Exec(ctx, `DELETE FROM departments WHERE id = $1`, d.ID); err != nil {
			return err
		}
	}
	// 协作组里引用的部门没有外键，跟着清掉
	_, err := s.q.Exec(ctx, `UPDATE collaboration_groups g SET dept_ids = (
			SELECT COALESCE(array_agg(x ORDER BY x), '{}') FROM unnest(g.dept_ids) x WHERE EXISTS (SELECT 1 FROM departments d WHERE d.id = x))
		WHERE g.org_id = $1 AND EXISTS (SELECT 1 FROM unnest(g.dept_ids) x WHERE NOT EXISTS (SELECT 1 FROM departments d WHERE d.id = x))`, orgID)
	return err
}

// absorbDept 把部门的子部门与直属成员并入 target（nil 即组织根，成员只保留组织籍），然后删掉它
func (s *OrgStore) absorbDept(ctx context.Context, orgID int64, d *OrgDept, targetID *int64) error {
	var target *OrgDept
	if targetID != nil {
		rows, err := s.q.Query(ctx, `SELECT `+orgDeptColumns+` FROM departments d WHERE d.id = $1`, *targetID)
		if err != nil {
			return err
		}
		t, err := pgx.CollectExactlyOneRow(rows, scanOrgDept)
		if err != nil {
			return err
		}
		target = &t
		if _, err := s.q.Exec(ctx, `INSERT INTO department_members (department_id, org_id, admin_id, is_leader, joined_at, position_id, job_title)
			SELECT $2, org_id, admin_id, FALSE, joined_at, position_id, job_title FROM department_members WHERE department_id = $1
			ON CONFLICT DO NOTHING`, d.ID, t.ID); err != nil {
			return err
		}
		if err := s.checkHeadcount(ctx, []int64{t.ID}); err != nil {
			return err
		}
		if _, err := s.q.Exec(ctx, `UPDATE org_members SET primary_dept_id = $2 WHERE org_id = $3 AND primary_dept_id = $1`, d.ID, t.ID, orgID); err != nil {
			return err
		}
	}
	rows, err := s.q.Query(ctx, `SELECT `+orgDeptColumns+` FROM departments d WHERE d.parent_id = $1 ORDER BY d.sort_order, d.id`, d.ID)
	if err != nil {
		return err
	}
	children, err := pgx.CollectRows(rows, scanOrgDept)
	if err != nil {
		return err
	}
	for i := range children {
		if err := s.MoveDept(ctx, orgID, &children[i], target, nil); err != nil {
			return err
		}
	}
	_, err = s.q.Exec(ctx, `DELETE FROM departments WHERE id = $1`, d.ID)
	return err
}

// MergeDept 把部门并入目标部门
func (s *OrgStore) MergeDept(ctx context.Context, orgID int64, d, target *OrgDept) error {
	if d.ID == target.ID || orgdomain.IsDescendantPath(d.Path, target.Path) {
		return orgBad(40047, "不能并入自己或自己的子部门")
	}
	if err := s.absorbDept(ctx, orgID, d, &target.ID); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `UPDATE collaboration_groups g SET dept_ids = (
			SELECT array_agg(DISTINCT CASE WHEN x = $2::bigint THEN $3::bigint ELSE x END) FROM unnest(g.dept_ids) x)
		WHERE g.org_id = $1 AND $2::bigint = ANY(g.dept_ids)`, orgID, d.ID, target.ID)
	return err
}

// ── 部门成员 ──

// checkHeadcount 部门人数上限，在写入之后判定
func (s *OrgStore) checkHeadcount(ctx context.Context, deptIDs []int64) error {
	var name string
	var limit int
	err := s.q.QueryRow(ctx, `SELECT d.name, d.member_limit FROM departments d
		WHERE d.id = ANY($1) AND d.member_limit > 0
		  AND (SELECT COUNT(*) FROM department_members dm WHERE dm.department_id = d.id) > d.member_limit LIMIT 1`, deptIDs).Scan(&name, &limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return orgConflict(40975, fmt.Sprintf("「%s」最多 %d 人", name, limit))
}

// AddToDepts 把一批成员加入一批部门（笛卡尔积），已在的跳过；没有主部门的人以第一个部门为主部门
func (s *OrgStore) AddToDepts(ctx context.Context, orgID int64, adminIDs, deptIDs []int64) error {
	if len(adminIDs) == 0 || len(deptIDs) == 0 {
		return nil
	}
	var disabled string
	err := s.q.QueryRow(ctx, `SELECT name FROM departments WHERE id = ANY($1) AND status = 'disabled' LIMIT 1`, deptIDs).Scan(&disabled)
	if err == nil {
		return orgConflict(40977, fmt.Sprintf("「%s」已停用，不能加入新成员", disabled))
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err := s.q.Exec(ctx, `INSERT INTO department_members (department_id, org_id, admin_id)
		SELECT d, $1, a FROM unnest($2::bigint[]) d CROSS JOIN unnest($3::bigint[]) a ON CONFLICT DO NOTHING`, orgID, deptIDs, adminIDs); err != nil {
		return err
	}
	if err := s.checkHeadcount(ctx, deptIDs); err != nil {
		return err
	}
	_, err = s.q.Exec(ctx, `UPDATE org_members SET primary_dept_id = $3, updated_at = NOW()
		WHERE org_id = $1 AND admin_id = ANY($2) AND primary_dept_id IS NULL`, orgID, adminIDs, deptIDs[0])
	return err
}

// RemoveFromDepts 把成员移出部门：负责人、主部门与同部门内指向他的汇报线一起收拾
func (s *OrgStore) RemoveFromDepts(ctx context.Context, orgID, adminID int64, deptIDs []int64) error {
	if len(deptIDs) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	b.Queue(`DELETE FROM department_members WHERE admin_id = $1 AND department_id = ANY($2)`, adminID, deptIDs)
	b.Queue(`UPDATE departments SET leader_id = NULL, updated_at = NOW() WHERE leader_id = $1 AND id = ANY($2)`, adminID, deptIDs)
	b.Queue(`UPDATE department_members SET reporting_to = NULL WHERE reporting_to = $1 AND department_id = ANY($2)`, adminID, deptIDs)
	b.Queue(`UPDATE org_members m SET primary_dept_id = (SELECT department_id FROM department_members dm
			WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id ORDER BY dm.joined_at, dm.department_id LIMIT 1), updated_at = NOW()
		WHERE m.org_id = $1 AND m.admin_id = $2 AND m.primary_dept_id = ANY($3)`, orgID, adminID, deptIDs)
	return s.q.SendBatch(ctx, b).Close()
}

// SetPrimaryDept 设置主部门，必须是他所在的部门
func (s *OrgStore) SetPrimaryDept(ctx context.Context, orgID, adminID, deptID int64) error {
	tag, err := s.q.Exec(ctx, `UPDATE org_members m SET primary_dept_id = $3, updated_at = NOW()
		WHERE m.org_id = $1 AND m.admin_id = $2
		  AND EXISTS (SELECT 1 FROM department_members dm WHERE dm.department_id = $3 AND dm.admin_id = $2)`, orgID, adminID, deptID)
	if err == nil && tag.RowsAffected() == 0 {
		return orgBad(40048, "主部门必须是该成员所在的部门")
	}
	return err
}

// ListDepartmentMembers 部门直属成员
func (s *OrgStore) ListDepartmentMembers(ctx context.Context, deptID int64) ([]orgdomain.DepartmentMember, error) {
	rows, err := s.q.Query(ctx, `SELECT dm.admin_id, a.account, `+adminName("a")+`, COALESCE(a.avatar, ''), om.org_role, dm.is_leader, dm.joined_at,
		       COALESCE(p.uuid::text, ''), COALESCE(p.name, ''), COALESCE(dm.job_title, ''),
		       dm.reporting_to, `+adminName("r")+`, dm.delegate_to, `+adminName("g")+`, dm.delegate_expires_at
		  FROM department_members dm
		  JOIN org_members om ON om.org_id = dm.org_id AND om.admin_id = dm.admin_id
		  JOIN admin_accounts a ON a.id = dm.admin_id
		  LEFT JOIN positions p ON p.id = dm.position_id
		  LEFT JOIN admin_accounts r ON r.id = dm.reporting_to
		  LEFT JOIN admin_accounts g ON g.id = dm.delegate_to
		 WHERE dm.department_id = $1 ORDER BY dm.is_leader DESC, COALESCE(p.level, 0) DESC, dm.joined_at, dm.admin_id`, deptID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.DepartmentMember, error) {
		var m orgdomain.DepartmentMember
		err := row.Scan(&m.AdminID, &m.Account, &m.DisplayName, &m.Avatar, &m.OrgRole, &m.IsLeader, &m.JoinedAt,
			&m.PositionUUID, &m.PositionName, &m.JobTitle, &m.ReportingTo, &m.ReportingName, &m.DelegateTo, &m.DelegateName, &m.DelegateExpiresAt)
		return m, err
	})
}

// SetDepartmentMember 设置成员在部门里的负责人、岗位、职务、汇报线与代理
func (s *OrgStore) SetDepartmentMember(ctx context.Context, orgID, deptID, adminID int64, in orgdomain.SetDeptMemberInput) error {
	var isLeader bool
	err := s.q.QueryRow(ctx, `SELECT is_leader FROM department_members WHERE department_id = $1 AND admin_id = $2`, deptID, adminID).Scan(&isLeader)
	if errors.Is(err, pgx.ErrNoRows) {
		return orgNotFound(40474, "成员不在该部门")
	}
	if err != nil {
		return err
	}
	if in.IsLeader != nil && *in.IsLeader != isLeader {
		target := int64(0)
		if *in.IsLeader {
			target = adminID
		}
		if err := s.SetDeptLeader(ctx, orgID, deptID, target); err != nil {
			return err
		}
		isLeader = *in.IsLeader
	}
	if in.PositionUUID != nil {
		var positionID *int64
		if *in.PositionUUID != "" {
			id, err := s.PositionID(ctx, orgID, *in.PositionUUID)
			if err != nil {
				return err
			}
			positionID = &id
		}
		if _, err := s.q.Exec(ctx, `UPDATE department_members SET position_id = $3 WHERE department_id = $1 AND admin_id = $2`, deptID, adminID, positionID); err != nil {
			return err
		}
	}
	if in.JobTitle != nil {
		if _, err := s.q.Exec(ctx, `UPDATE department_members SET job_title = $3 WHERE department_id = $1 AND admin_id = $2`, deptID, adminID, *in.JobTitle); err != nil {
			return err
		}
	}
	switch {
	case in.ClearReport:
		if _, err := s.q.Exec(ctx, `UPDATE department_members SET reporting_to = NULL WHERE department_id = $1 AND admin_id = $2`, deptID, adminID); err != nil {
			return err
		}
	case in.ReportingTo != nil && *in.ReportingTo > 0:
		if err := s.setReporting(ctx, deptID, adminID, *in.ReportingTo); err != nil {
			return err
		}
	}
	switch {
	case in.ClearDeleg:
		_, err = s.q.Exec(ctx, `UPDATE department_members SET delegate_to = NULL, delegate_expires_at = NULL WHERE department_id = $1 AND admin_id = $2`, deptID, adminID)
		return err
	case in.DelegateTo != nil && *in.DelegateTo > 0:
		if !isLeader {
			return orgBad(40052, "只有部门负责人可以设置代理")
		}
		if *in.DelegateTo == adminID {
			return orgBad(40052, "不能把权限代理给自己")
		}
		if err := s.AssertMembers(ctx, orgID, []int64{*in.DelegateTo}); err != nil {
			return err
		}
		_, err = s.q.Exec(ctx, `UPDATE department_members SET delegate_to = $3, delegate_expires_at = $4 WHERE department_id = $1 AND admin_id = $2`,
			deptID, adminID, *in.DelegateTo, in.DelegateTill)
		return err
	}
	return nil
}

func (s *OrgStore) setReporting(ctx context.Context, deptID, adminID, supervisor int64) error {
	if supervisor == adminID {
		return orgBad(40051, "不能把自己设为自己的上级")
	}
	var exists bool
	if err := s.q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM department_members WHERE department_id = $1 AND admin_id = $2)`, deptID, supervisor).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return orgBad(40053, "上级必须是同一部门的成员")
	}
	if err := assertNoReportingCycle(ctx, s.q, deptID, adminID, supervisor); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `UPDATE department_members SET reporting_to = $3 WHERE department_id = $1 AND admin_id = $2`, deptID, adminID, supervisor)
	return err
}

// assertNoReportingCycle 沿新上级往上走，遇到自己即成环
func assertNoReportingCycle(ctx context.Context, exec queryExecutor, deptID, adminID, newSupervisor int64) error {
	var cyclic bool
	err := exec.QueryRow(ctx, `WITH RECURSIVE up AS (
		SELECT admin_id, reporting_to FROM department_members WHERE department_id = $1 AND admin_id = $2
		UNION
		SELECT dm.admin_id, dm.reporting_to FROM up
		  JOIN department_members dm ON dm.department_id = $1 AND dm.admin_id = up.reporting_to
	) SELECT EXISTS(SELECT 1 FROM up WHERE admin_id = $3)`, deptID, newSupervisor, adminID).Scan(&cyclic)
	if err != nil {
		return err
	}
	if cyclic {
		return apperrors.New(40054, http.StatusBadRequest, "该设置会让汇报关系成环")
	}
	return nil
}

// ListReportingLines 全组织的汇报关系
func (s *OrgStore) ListReportingLines(ctx context.Context, orgID int64, scope []int64) ([]orgdomain.ReportingLine, error) {
	rows, err := s.q.Query(ctx, `SELECT d.uuid::text, dm.admin_id, a.account, `+adminName("a")+`, COALESCE(a.avatar, ''), COALESCE(dm.job_title, ''),
		       COALESCE(p.name, ''), dm.is_leader, dm.reporting_to
		  FROM department_members dm JOIN departments d ON d.id = dm.department_id
		  JOIN admin_accounts a ON a.id = dm.admin_id LEFT JOIN positions p ON p.id = dm.position_id
		 WHERE dm.org_id = $1 AND ($2::bigint[] IS NULL OR dm.department_id = ANY($2))
		 ORDER BY dm.department_id, dm.is_leader DESC, dm.joined_at, dm.admin_id`, orgID, scope)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.ReportingLine, error) {
		var l orgdomain.ReportingLine
		err := row.Scan(&l.DeptUUID, &l.AdminID, &l.Account, &l.DisplayName, &l.Avatar, &l.JobTitle, &l.PositionName, &l.IsLeader, &l.ReportingTo)
		return l, err
	})
}

// CopyDepartments 把另一个组织的部门树复制过来（不含负责人与成员）
func (s *OrgStore) CopyDepartments(ctx context.Context, from int64, to *OrgCore) error {
	source, err := s.ListDepartments(ctx, from, "", nil)
	if err != nil {
		return err
	}
	created := make(map[int64]*OrgDept, len(source))
	for _, d := range source { // 已按深度排序，父节点必然先建好
		var parent *OrgDept
		if d.ParentID != nil {
			parent = created[*d.ParentID]
		}
		copied, err := s.insertDept(ctx, to.ID, parent, d.Name, d.Kind, d.Description, d.MemberLimit)
		if err != nil {
			return err
		}
		created[d.ID] = copied
	}
	return s.checkDeptQuota(ctx, to)
}

// OrgPostKey 某人在某部门的任职
type OrgPostKey struct{ DeptID, AdminID int64 }

// OrgPost 导出用的岗位名与上级
type OrgPost struct {
	Position    string
	ReportingTo int64
}

// AllDepartmentPosts 全组织的任职信息，一次取齐
func (s *OrgStore) AllDepartmentPosts(ctx context.Context, orgID int64) (map[OrgPostKey]OrgPost, error) {
	rows, err := s.q.Query(ctx, `SELECT dm.department_id, dm.admin_id, COALESCE(p.name, ''), COALESCE(dm.reporting_to, 0)
		FROM department_members dm LEFT JOIN positions p ON p.id = dm.position_id WHERE dm.org_id = $1`, orgID)
	if err != nil {
		return nil, err
	}
	out := map[OrgPostKey]OrgPost{}
	var k OrgPostKey
	var v OrgPost
	_, err = pgx.ForEachRow(rows, []any{&k.DeptID, &k.AdminID, &v.Position, &v.ReportingTo}, func() error { out[k] = v; return nil })
	return out, err
}
