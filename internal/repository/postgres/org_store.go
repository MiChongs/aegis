package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	orgdomain "aegis/internal/domain/organization"
	apperrors "aegis/pkg/errors"

	"github.com/jackc/pgx/v5"
)

// orgQuerier 组织域需要的查询能力：连接池与事务都满足
type orgQuerier interface {
	queryExecutor
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
}

// OrgStore 组织域的全部数据访问。
//
// 每个方法只执行语句、不自己开事务：要把「改数据 + 写日志 + 发起审批」放进同一个事务的是业务层，
// 仓储各开各的事务就组合不起来。只读用 Repository.Org()，写用 Repository.OrgTx()。
type OrgStore struct{ q orgQuerier }

// Org 不带事务的访问，用于只读查询
func (r *Repository) Org() *OrgStore { return &OrgStore{q: r.pool} }

// OrgTx 在事务里执行 fn，并先锁住组织行。
//
// 同一个组织的写操作因此串行：配额判定、部门树搬移、汇报线成环检查都不会被并发穿透，
// 而不同组织互不影响。orgID 为 0 时不加锁（创建组织）。
func (r *Repository) OrgTx(ctx context.Context, orgID int64, fn func(*OrgStore) error) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if orgID > 0 {
			var one int
			err := tx.QueryRow(ctx, `SELECT 1 FROM organizations WHERE id = $1 FOR NO KEY UPDATE`, orgID).Scan(&one)
			if errors.Is(err, pgx.ErrNoRows) {
				return orgNotFound(40471, "组织不存在")
			}
			if err != nil {
				return err
			}
		}
		return fn(&OrgStore{q: tx})
	})
}

func orgNotFound(code int, message string) error {
	return apperrors.New(code, http.StatusNotFound, message)
}
func orgBad(code int, message string) error {
	return apperrors.New(code, http.StatusBadRequest, message)
}
func orgConflict(code int, message string) error {
	return apperrors.New(code, http.StatusConflict, message)
}

func newOrgPage[T any](items []T, page, limit int, total int64) *orgdomain.Page[T] {
	if items == nil {
		items = []T{}
	}
	return &orgdomain.Page[T]{Items: items, Page: page, Limit: limit, Total: total,
		TotalPages: int(math.Ceil(float64(total) / float64(limit)))}
}

// orgWhere 拼动态条件：add 的模板里用 ? 占位，依次换成 $n
type orgWhere struct {
	parts []string
	args  []any
}

func (w *orgWhere) add(cond string, args ...any) {
	for _, arg := range args {
		w.args = append(w.args, arg)
		cond = strings.Replace(cond, "?", fmt.Sprintf("$%d", len(w.args)), 1)
	}
	w.parts = append(w.parts, cond)
}

func (w *orgWhere) sql() string {
	if len(w.parts) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.parts, " AND ")
}

// likePattern 包含匹配的模式，转义用户输入里的通配符
func orgLike(keyword string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(keyword)) + "%"
}

const adminNameSQL = `COALESCE(NULLIF(%[1]s.display_name, ''), %[1]s.account, '')`

func adminName(alias string) string { return fmt.Sprintf(adminNameSQL, alias) }

// ── 组织 ──

var orgColumns = `o.id, o.uuid::text, o.parent_id, COALESCE(p.uuid::text, ''), COALESCE(p.name, ''),
	o.path, o.depth, o.name, o.code, o.kind, COALESCE(o.description, ''), COALESCE(o.logo_url, ''),
	o.status, o.status_reason, o.status_changed_at,
	o.owner_id, ` + adminName("ow") + `, COALESCE(ow.account, ''), COALESCE(ow.avatar, ''),
	COALESCE(o.contact_name, ''), COALESCE(o.contact_email, ''), COALESCE(o.contact_phone, ''),
	COALESCE(o.industry, ''), COALESCE(o.region, ''),
	o.member_limit, o.dept_limit, o.app_limit, o.expires_at, o.settings,
	o.created_by, o.created_at, o.updated_at, COALESCE(vm.org_role, ''),
	(SELECT COUNT(*) FROM org_members x WHERE x.org_id = o.id AND x.status <> 'left'),
	(SELECT COUNT(*) FROM departments x WHERE x.org_id = o.id),
	(SELECT COUNT(*) FROM org_app_bindings x WHERE x.org_id = o.id),
	(SELECT COUNT(*) FROM organizations x WHERE x.parent_id = o.id)`

// orgJoins 里的 $1 恒为查看者 ID
const orgJoins = ` LEFT JOIN organizations p ON p.id = o.parent_id
	LEFT JOIN admin_accounts ow ON ow.id = o.owner_id
	LEFT JOIN org_members vm ON vm.org_id = o.id AND vm.admin_id = $1 AND vm.status = 'active'`

func scanOrg(row pgx.Row) (*orgdomain.Organization, error) {
	var o orgdomain.Organization
	var settings []byte
	if err := row.Scan(&o.ID, &o.UUID, &o.ParentID, &o.ParentUUID, &o.ParentName,
		&o.Path, &o.Depth, &o.Name, &o.Code, &o.Kind, &o.Description, &o.LogoURL,
		&o.Status, &o.StatusReason, &o.StatusChangedAt,
		&o.OwnerID, &o.OwnerName, &o.OwnerAccount, &o.OwnerAvatar,
		&o.Contact.Name, &o.Contact.Email, &o.Contact.Phone, &o.Industry, &o.Region,
		&o.Quota.MemberLimit, &o.Quota.DeptLimit, &o.Quota.AppLimit, &o.ExpiresAt, &settings,
		&o.CreatedBy, &o.CreatedAt, &o.UpdatedAt, &o.ViewerRole,
		&o.Stats.MemberCount, &o.Stats.DeptCount, &o.Stats.AppCount, &o.Stats.ChildCount); err != nil {
		return nil, err
	}
	o.Rules = parseOrgRules(settings)
	o.EffectiveStatus = orgdomain.EffectiveStatus(o.Status, o.ExpiresAt, time.Now())
	return &o, nil
}

// parseOrgRules 在默认规则上反序列化，存量数据缺的键自动落回默认
func parseOrgRules(settings []byte) orgdomain.Rules {
	wrap := struct {
		Rules orgdomain.Rules `json:"rules"`
	}{Rules: orgdomain.DefaultRules()}
	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &wrap); err != nil {
			return orgdomain.DefaultRules()
		}
	}
	return wrap.Rules
}

// GetOrganization 组织详情（含统计与查看者角色）
func (s *OrgStore) GetOrganization(ctx context.Context, orgUUID string, viewerID int64) (*orgdomain.Organization, error) {
	if !isUUIDLike(orgUUID) {
		return nil, orgNotFound(40471, "组织不存在")
	}
	org, err := scanOrg(s.q.QueryRow(ctx, `SELECT `+orgColumns+` FROM organizations o`+orgJoins+` WHERE o.uuid = $2`, viewerID, orgUUID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, orgNotFound(40471, "组织不存在")
	}
	return org, err
}

// OrgCore 鉴权与写入判定需要的最小组织信息，不带任何计数
type OrgCore struct {
	ID        int64
	UUID      string
	Name      string
	Path      string
	Depth     int
	ParentID  *int64
	OwnerID   *int64
	Status    string // 生效状态，含 expired
	RawStatus string
	Quota     orgdomain.Quota
	Rules     orgdomain.Rules
}

const orgCoreColumns = `id, uuid::text, name, path, depth, parent_id, owner_id, status, expires_at,
	member_limit, dept_limit, app_limit, settings`

func scanOrgCore(row pgx.Row) (*OrgCore, error) {
	var c OrgCore
	var expires *time.Time
	var settings []byte
	err := row.Scan(&c.ID, &c.UUID, &c.Name, &c.Path, &c.Depth, &c.ParentID, &c.OwnerID, &c.RawStatus, &expires,
		&c.Quota.MemberLimit, &c.Quota.DeptLimit, &c.Quota.AppLimit, &settings)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, orgNotFound(40471, "组织不存在")
	}
	if err != nil {
		return nil, err
	}
	c.Rules = parseOrgRules(settings)
	c.Status = orgdomain.EffectiveStatus(c.RawStatus, expires, time.Now())
	return &c, nil
}

// Core 按 UUID 取最小组织信息
func (s *OrgStore) Core(ctx context.Context, orgUUID string) (*OrgCore, error) {
	if !isUUIDLike(orgUUID) {
		return nil, orgNotFound(40471, "组织不存在")
	}
	return scanOrgCore(s.q.QueryRow(ctx, `SELECT `+orgCoreColumns+` FROM organizations WHERE uuid = $1`, orgUUID))
}

// CoreByID 按主键取最小组织信息
func (s *OrgStore) CoreByID(ctx context.Context, orgID int64) (*OrgCore, error) {
	return scanOrgCore(s.q.QueryRow(ctx, `SELECT `+orgCoreColumns+` FROM organizations WHERE id = $1`, orgID))
}

const (
	orgExpiredSQL = `(o.status = 'active' AND o.expires_at <= NOW())`
	// 成员用掉配额的九成；与 Summary 的 near_quota 计数同一口径
	orgNearQuotaSQL = `(o.member_limit > 0 AND (SELECT COUNT(*) FROM org_members qm WHERE qm.org_id = o.id AND qm.status <> 'left') * 10 >= o.member_limit * 9)`
	orgExpiringSQL  = `(o.status = 'active' AND o.expires_at > NOW() AND o.expires_at <= NOW() + INTERVAL '30 days')`
	orgActiveSQL    = `(o.status = 'active' AND (o.expires_at IS NULL OR o.expires_at > NOW()))`
)

// ListOrganizations 组织列表。先在组织表上定下这一页，再对这一页算统计。
func (s *OrgStore) ListOrganizations(ctx context.Context, q orgdomain.OrgListQuery) (*orgdomain.Page[orgdomain.Organization], error) {
	page, limit := normalizeOrgPaging(q.Page, q.Limit)
	w := &orgWhere{args: []any{q.ViewerID}}
	if !q.AllVisible || q.OnlyMine {
		w.add(`vm.admin_id IS NOT NULL`)
	}
	if strings.TrimSpace(q.Keyword) != "" {
		like := orgLike(q.Keyword)
		w.add(`(o.name ILIKE ? OR o.code ILIKE ? OR ow.account ILIKE ? OR ow.display_name ILIKE ?)`, like, like, like, like)
	}
	switch q.Status {
	case "active":
		w.add(orgActiveSQL)
	case "expired":
		w.add(orgExpiredSQL)
	case "expiring":
		w.add(orgExpiringSQL)
	case "near_quota":
		w.add(orgNearQuotaSQL)
	case "suspended", "archived":
		w.add(`o.status = ?`, q.Status)
	}
	if q.Kind != "" {
		w.add(`o.kind = ?`, q.Kind)
	}
	if q.ParentUUID != "" {
		if !isUUIDLike(q.ParentUUID) {
			return newOrgPage[orgdomain.Organization](nil, page, limit, 0), nil
		}
		w.add(`p.uuid = ?`, q.ParentUUID)
	}
	if q.RootOnly {
		w.add(`o.parent_id IS NULL`)
	}
	order := `string_to_array(trim(BOTH '/' FROM o.path), '/')::bigint[]`
	switch q.Sort {
	case "name":
		order = `o.name, o.id`
	case "created":
		order = `o.id DESC`
	case "members":
		order = `(SELECT COUNT(*) FROM org_members x WHERE x.org_id = o.id AND x.status <> 'left') DESC, o.id`
	case "expires":
		order = `o.expires_at NULLS LAST, o.id`
	}

	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM organizations o`+orgJoins+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, fmt.Sprintf(`WITH page AS (
			SELECT o.id, ROW_NUMBER() OVER (ORDER BY %s) AS rn FROM organizations o%s%s ORDER BY rn LIMIT %d OFFSET %d
		) SELECT %s FROM page JOIN organizations o ON o.id = page.id%s ORDER BY page.rn`,
		order, orgJoins, w.sql(), limit, (page-1)*limit, orgColumns, orgJoins), w.args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.Organization, error) {
		o, err := scanOrg(row)
		if err != nil {
			return orgdomain.Organization{}, err
		}
		return *o, nil
	})
	if err != nil {
		return nil, err
	}
	return newOrgPage(items, page, limit, total), nil
}

// ListAllOrganizations 看得到的全部组织（层级树用）
func (s *OrgStore) ListAllOrganizations(ctx context.Context, viewerID int64, allVisible bool) ([]orgdomain.Organization, error) {
	where := ""
	if !allVisible {
		where = ` WHERE vm.admin_id IS NOT NULL`
	}
	rows, err := s.q.Query(ctx, `SELECT `+orgColumns+` FROM organizations o`+orgJoins+where+` ORDER BY o.depth, o.id`, viewerID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.Organization, error) {
		o, err := scanOrg(row)
		if err != nil {
			return orgdomain.Organization{}, err
		}
		return *o, nil
	})
}

// Summary 跨组织统计
func (s *OrgStore) Summary(ctx context.Context, adminID int64, allVisible bool) (*orgdomain.Summary, error) {
	out := &orgdomain.Summary{AllOrganizations: allVisible, PlatformPermissions: []string{}}
	err := s.q.QueryRow(ctx, `WITH v AS (
		SELECT o.id, o.status, o.expires_at, o.member_limit,
		       (SELECT COUNT(*) FROM org_members m WHERE m.org_id = o.id AND m.status <> 'left') AS members
		  FROM organizations o
		 WHERE $2 OR EXISTS (SELECT 1 FROM org_members m WHERE m.org_id = o.id AND m.admin_id = $1 AND m.status = 'active'))
		SELECT COUNT(*), COUNT(*) FILTER (WHERE `+orgActiveSQL+`),
		       COUNT(*) FILTER (WHERE o.status = 'suspended'), COUNT(*) FILTER (WHERE o.status = 'archived'),
		       COUNT(*) FILTER (WHERE `+orgExpiredSQL+`), COUNT(*) FILTER (WHERE `+orgExpiringSQL+`),
		       COALESCE(SUM(o.members), 0),
		       (SELECT COUNT(*) FROM departments d WHERE d.org_id IN (SELECT id FROM v)),
		       (SELECT COUNT(DISTINCT b.app_id) FROM org_app_bindings b WHERE b.org_id IN (SELECT id FROM v)),
		       COUNT(*) FILTER (WHERE o.member_limit > 0 AND o.members * 10 >= o.member_limit * 9),
		       (SELECT COUNT(*) FROM approval_instances i WHERE i.status = 'pending' AND i.pending_approvers @> ARRAY[$1::bigint]),
		       (SELECT COUNT(*) FROM department_invitations i WHERE i.invitee_id = $1 AND i.status = 'pending' AND i.expires_at > NOW())
		  FROM v o`, adminID, allVisible).Scan(&out.Total, &out.Active, &out.Suspended, &out.Archived, &out.Expired,
		&out.ExpiringSoon, &out.Members, &out.Departments, &out.Apps, &out.NearQuota,
		&out.MyPendingApprovals, &out.MyPendingInvitations)
	return out, err
}

// CreateOrganization 建组织行并返回主键；代码由触发器发放
func (s *OrgStore) CreateOrganization(ctx context.Context, in orgdomain.CreateOrgInput, parent *OrgCore, ownerID, createdBy int64) (*OrgCore, error) {
	quota := orgdomain.Quota{}
	if in.Quota != nil {
		quota = *in.Quota
	}
	var parentID *int64
	parentPath, depth := "", 0
	if parent != nil {
		parentID, parentPath, depth = &parent.ID, parent.Path, parent.Depth+1
	}
	var id int64
	var orgUUID string
	if err := s.q.QueryRow(ctx, `INSERT INTO organizations (name, code, kind, description, logo_url, status, parent_id, path, depth,
			owner_id, contact_name, contact_email, contact_phone, industry, region,
			member_limit, dept_limit, app_limit, expires_at, created_by, updated_by)
		VALUES ($1, '', $2, $3, $4, 'active', $5, '', $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $17)
		RETURNING id, uuid::text`,
		in.Name, in.Kind, in.Description, in.LogoURL, parentID, depth, ownerID, in.Contact.Name, in.Contact.Email, in.Contact.Phone,
		in.Industry, in.Region, quota.MemberLimit, quota.DeptLimit, quota.AppLimit, in.ExpiresAt, createdBy).Scan(&id, &orgUUID); err != nil {
		return nil, err
	}
	if _, err := s.q.Exec(ctx, `UPDATE organizations SET path = $2 WHERE id = $1`, id, orgdomain.MaterializePath(parentPath, id)); err != nil {
		return nil, err
	}
	if _, err := s.q.Exec(ctx, `INSERT INTO org_members (org_id, admin_id, org_role, status, invited_by) VALUES ($1, $2, 'owner', 'active', $3)`,
		id, ownerID, nullableID(createdBy)); err != nil {
		return nil, err
	}
	return s.Core(ctx, orgUUID)
}

// UpdateOrganization 更新资料，nil 字段不动
func (s *OrgStore) UpdateOrganization(ctx context.Context, orgID int64, in orgdomain.UpdateOrgInput, by int64) error {
	contact := orgdomain.ContactPatch{}
	if in.Contact != nil {
		contact = *in.Contact
	}
	_, err := s.q.Exec(ctx, `UPDATE organizations SET
			name = COALESCE($2, name), kind = COALESCE($3, kind), description = COALESCE($4, description),
			logo_url = COALESCE($5, logo_url), industry = COALESCE($6, industry), region = COALESCE($7, region),
			contact_name = COALESCE($8, contact_name), contact_email = COALESCE($9, contact_email),
			contact_phone = COALESCE($10, contact_phone), updated_by = $11, updated_at = NOW()
		WHERE id = $1`, orgID, in.Name, in.Kind, in.Description, in.LogoURL, in.Industry, in.Region,
		contact.Name, contact.Email, contact.Phone, by)
	return err
}

// SetOrgStatus 变更状态并记下原因
func (s *OrgStore) SetOrgStatus(ctx context.Context, orgID int64, status, reason string, by int64) error {
	_, err := s.q.Exec(ctx, `UPDATE organizations SET status = $2, status_reason = $3, status_changed_at = NOW(),
		updated_by = $4, updated_at = NOW() WHERE id = $1`, orgID, status, reason, by)
	return err
}

// SetOrgQuota 配额与有效期
func (s *OrgStore) SetOrgQuota(ctx context.Context, orgID int64, in orgdomain.QuotaInput, by int64) error {
	_, err := s.q.Exec(ctx, `UPDATE organizations SET member_limit = $2, dept_limit = $3, app_limit = $4, expires_at = $5,
		updated_by = $6, updated_at = NOW() WHERE id = $1`,
		orgID, in.MemberLimit, in.DeptLimit, in.AppLimit, in.ExpiresAt, by)
	return err
}

// SetOrgRules 保存规则；打开自动工号时给还没有工号的成员补发
func (s *OrgStore) SetOrgRules(ctx context.Context, orgID int64, rules orgdomain.Rules, by int64) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	if _, err := s.q.Exec(ctx, `UPDATE organizations SET settings = jsonb_set(COALESCE(settings, '{}'::jsonb), '{rules}', $2::jsonb),
		updated_by = $3, updated_at = NOW() WHERE id = $1`, orgID, raw, by); err != nil {
		return err
	}
	if !rules.EmployeeNo.Auto {
		return nil
	}
	_, err = s.q.Exec(ctx, `UPDATE org_members m SET employee_no = x.no
		  FROM (SELECT t.id, org_next_employee_no($1) AS no
		          FROM (SELECT id FROM org_members WHERE org_id = $1 AND employee_no = '' AND status <> 'left'
		                 ORDER BY joined_at, id OFFSET 0) t) x
		 WHERE m.id = x.id`, orgID)
	return err
}

// MoveOrganization 换上级（parent 为 nil 即移为顶级），连同整棵下级一起改路径
func (s *OrgStore) MoveOrganization(ctx context.Context, org *OrgCore, parent *OrgCore, by int64) error {
	var parentID *int64
	parentPath, depth := "", 0
	if parent != nil {
		if orgdomain.IsDescendantPath(org.Path, parent.Path) {
			return orgBad(40046, "不能把组织移动到它自己或它的下级组织下面")
		}
		parentID, parentPath, depth = &parent.ID, parent.Path, parent.Depth+1
	}
	newPath := orgdomain.MaterializePath(parentPath, org.ID)
	if _, err := s.q.Exec(ctx, `UPDATE organizations SET parent_id = $2, updated_by = $3 WHERE id = $1`, org.ID, parentID, by); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `UPDATE organizations SET path = $1 || substring(path FROM $2::int), depth = depth + $3::int, updated_at = NOW()
		WHERE path LIKE $4 || '%'`, newPath, len(org.Path)+1, depth-org.Depth, org.Path)
	return err
}

// LockOrgHierarchy 串行化组织层级调整：两次并发移动可能各自合法、合起来成环
func (s *OrgStore) LockOrgHierarchy(ctx context.Context) error {
	_, err := s.q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('aegis.org.hierarchy'))`)
	return err
}

// OrgHeight 从该组织算起的下级层数（自己为 0）
func (s *OrgStore) OrgHeight(ctx context.Context, org *OrgCore) (int, error) {
	var depth int
	err := s.q.QueryRow(ctx, `SELECT COALESCE(MAX(depth), 0) FROM organizations WHERE path LIKE $1 || '%'`, org.Path).Scan(&depth)
	return depth - org.Depth, err
}

// TransferOwner 转让所有权，原所有者降为管理员
func (s *OrgStore) TransferOwner(ctx context.Context, orgID, newOwnerID int64) error {
	if err := s.AssertMembers(ctx, orgID, []int64{newOwnerID}); err != nil {
		return orgBad(40045, "新所有者必须是该组织的在职成员")
	}
	for _, step := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE org_members SET org_role = 'admin', updated_at = NOW() WHERE org_id = $1 AND org_role = 'owner'`, []any{orgID}},
		{`UPDATE org_members SET org_role = 'owner', updated_at = NOW() WHERE org_id = $1 AND admin_id = $2`, []any{orgID, newOwnerID}},
		{`UPDATE organizations SET owner_id = $2, updated_at = NOW() WHERE id = $1`, []any{orgID, newOwnerID}},
	} {
		if _, err := s.q.Exec(ctx, step.sql, step.args...); err != nil {
			return err
		}
	}
	return nil
}

// DeleteOrganization 删除组织；有下级组织时拒绝
func (s *OrgStore) DeleteOrganization(ctx context.Context, orgID int64) error {
	var children int
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM organizations WHERE parent_id = $1`, orgID).Scan(&children); err != nil {
		return err
	}
	if children > 0 {
		return orgConflict(40940, fmt.Sprintf("该组织下还有 %d 个下级组织，请先处理", children))
	}
	// 部门的父子外键是 RESTRICT，整组织级联时先摘掉父子关系
	if _, err := s.q.Exec(ctx, `UPDATE departments SET parent_id = NULL WHERE org_id = $1 AND parent_id IS NOT NULL`, orgID); err != nil {
		return err
	}
	_, err := s.q.Exec(ctx, `DELETE FROM organizations WHERE id = $1`, orgID)
	return err
}

// Overview 概览的统计、分布、趋势与下级组织
func (s *OrgStore) Overview(ctx context.Context, orgID int64) (*orgdomain.Overview, error) {
	out := &orgdomain.Overview{RoleBreakdown: map[string]int{}, TopDepts: []orgdomain.DeptRef{},
		JoinTrend: []orgdomain.WeekCount{}, Children: []orgdomain.ChildOrg{}}
	st := &out.Stats
	b := &pgx.Batch{}
	b.Queue(`SELECT
		(SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND status <> 'left'),
		(SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND status = 'active'),
		(SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND status = 'suspended'),
		(SELECT COUNT(*) FROM org_members WHERE org_id = $1 AND status <> 'left' AND joined_at >= NOW() - INTERVAL '30 days'),
		(SELECT COUNT(*) FROM departments WHERE org_id = $1),
		(SELECT COALESCE(MAX(depth) + 1, 0) FROM departments WHERE org_id = $1),
		(SELECT COUNT(*) FROM departments WHERE org_id = $1 AND leader_id IS NULL AND status = 'active'),
		(SELECT COUNT(*) FROM positions WHERE org_id = $1),
		(SELECT COUNT(*) FROM org_roles WHERE org_id = $1),
		(SELECT COUNT(*) FROM org_app_bindings WHERE org_id = $1),
		(SELECT COUNT(*) FROM department_invitations WHERE org_id = $1 AND status = 'pending' AND expires_at > NOW()),
		(SELECT COUNT(*) FROM approval_instances WHERE org_id = $1 AND status = 'pending'),
		(SELECT COUNT(*) FROM org_members m WHERE m.org_id = $1 AND m.status <> 'left'
		    AND NOT EXISTS (SELECT 1 FROM department_members dm WHERE dm.org_id = m.org_id AND dm.admin_id = m.admin_id)),
		(SELECT COUNT(*) FROM organizations WHERE parent_id = $1)`, orgID).QueryRow(func(row pgx.Row) error {
		return row.Scan(&st.MemberTotal, &st.MemberActive, &st.MemberSuspended, &st.MemberJoined30d, &st.DeptTotal,
			&st.DeptMaxDepth, &st.DeptNoLeader, &st.PositionTotal, &st.RoleTotal, &st.AppTotal,
			&st.PendingInvites, &st.PendingApprovals, &st.Unassigned, &st.ChildOrgs)
	})
	b.Queue(`SELECT org_role, COUNT(*) FROM org_members WHERE org_id = $1 AND status <> 'left' GROUP BY 1`, orgID).Query(func(rows pgx.Rows) error {
		var role string
		var n int
		_, err := pgx.ForEachRow(rows, []any{&role, &n}, func() error { out.RoleBreakdown[role] = n; return nil })
		return err
	})
	b.Queue(`SELECT d.uuid::text, d.name, COUNT(DISTINCT dm.admin_id) AS n
		  FROM departments d JOIN department_closure c ON c.ancestor_id = d.id
		  JOIN department_members dm ON dm.department_id = c.descendant_id
		 WHERE d.org_id = $1 GROUP BY d.id ORDER BY n DESC, d.id LIMIT 6`, orgID).Query(func(rows pgx.Rows) error {
		var ref orgdomain.DeptRef
		_, err := pgx.ForEachRow(rows, []any{&ref.UUID, &ref.Name, &ref.MemberCount}, func() error {
			out.TopDepts = append(out.TopDepts, ref)
			return nil
		})
		return err
	})
	b.Queue(`SELECT to_char(w, 'YYYY-MM-DD'), COUNT(m.id)
		  FROM generate_series(date_trunc('week', NOW()) - INTERVAL '11 weeks', date_trunc('week', NOW()), INTERVAL '1 week') w
		  LEFT JOIN org_members m ON m.org_id = $1 AND m.joined_at >= w AND m.joined_at < w + INTERVAL '1 week'
		 GROUP BY w ORDER BY w`, orgID).Query(func(rows pgx.Rows) error {
		var item orgdomain.WeekCount
		_, err := pgx.ForEachRow(rows, []any{&item.Week, &item.Count}, func() error {
			out.JoinTrend = append(out.JoinTrend, item)
			return nil
		})
		return err
	})
	b.Queue(`SELECT o.uuid::text, o.name, o.code, o.kind, CASE WHEN `+orgExpiredSQL+` THEN 'expired' ELSE o.status END,
		       (SELECT COUNT(*) FROM org_members m WHERE m.org_id = o.id AND m.status <> 'left')
		  FROM organizations o WHERE o.parent_id = $1 ORDER BY o.id LIMIT 50`, orgID).Query(func(rows pgx.Rows) error {
		var item orgdomain.ChildOrg
		_, err := pgx.ForEachRow(rows, []any{&item.UUID, &item.Name, &item.Code, &item.Kind, &item.Status, &item.MemberCount}, func() error {
			out.Children = append(out.Children, item)
			return nil
		})
		return err
	})
	return out, s.q.SendBatch(ctx, b).Close()
}

// ── 操作日志 ──

// OrgActivity 一条待写入的操作日志
type OrgActivity struct {
	ActorID    int64
	Action     string
	TargetType string
	TargetID   string
	Summary    string
	Detail     map[string]any
}

// Log 写操作日志。与业务写入同一个事务，回滚时一起消失。
func (s *OrgStore) Log(ctx context.Context, orgID int64, a OrgActivity) error {
	detail := a.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	_, err := s.q.Exec(ctx, `INSERT INTO org_activity_logs (org_id, actor_id, action, target_type, target_id, summary, detail)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, orgID, nullableID(a.ActorID), a.Action, a.TargetType, a.TargetID, a.Summary, detail)
	return err
}

// ListActivity 操作日志
func (s *OrgStore) ListActivity(ctx context.Context, orgID int64, q orgdomain.ActivityQuery) (*orgdomain.Page[orgdomain.ActivityLog], error) {
	page, limit := normalizeOrgPaging(q.Page, q.Limit)
	w := &orgWhere{}
	w.add(`l.org_id = ?`, orgID)
	if q.Action != "" {
		w.add(`l.action = ?`, q.Action)
	}
	if q.ActorID > 0 {
		w.add(`l.actor_id = ?`, q.ActorID)
	}
	if strings.TrimSpace(q.Keyword) != "" {
		w.add(`l.summary ILIKE ?`, orgLike(q.Keyword))
	}
	if q.From != nil {
		w.add(`l.created_at >= ?`, *q.From)
	}
	if q.To != nil {
		w.add(`l.created_at <= ?`, *q.To)
	}
	var total int64
	if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM org_activity_logs l`+w.sql(), w.args...).Scan(&total); err != nil {
		return nil, err
	}
	rows, err := s.q.Query(ctx, fmt.Sprintf(`SELECT l.uuid::text, o.uuid::text, l.actor_id, %s, COALESCE(a.avatar, ''),
			l.action, l.target_type, l.target_id, l.summary, l.detail, l.created_at
		  FROM org_activity_logs l JOIN organizations o ON o.id = l.org_id
		  LEFT JOIN admin_accounts a ON a.id = l.actor_id%s ORDER BY l.id DESC LIMIT %d OFFSET %d`,
		adminName("a"), w.sql(), limit, (page-1)*limit), w.args...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.ActivityLog, error) {
		var l orgdomain.ActivityLog
		err := row.Scan(&l.UUID, &l.OrgUUID, &l.ActorID, &l.ActorName, &l.ActorAvatar, &l.Action, &l.TargetType,
			&l.TargetID, &l.Summary, &l.Detail, &l.CreatedAt)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	return newOrgPage(items, page, limit, total), nil
}

// ── 应用绑定 ──

// ListApps 组织绑定的应用
func (s *OrgStore) ListApps(ctx context.Context, orgID int64) ([]orgdomain.AppBinding, error) {
	rows, err := s.q.Query(ctx, `SELECT o.uuid::text, b.app_id, a.name, COALESCE(a.app_key, ''), a.org_id IS NOT DISTINCT FROM b.org_id, b.created_at
		  FROM org_app_bindings b JOIN organizations o ON o.id = b.org_id JOIN apps a ON a.id = b.app_id
		 WHERE b.org_id = $1 ORDER BY b.created_at DESC, b.app_id`, orgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.AppBinding, error) {
		var b orgdomain.AppBinding
		err := row.Scan(&b.OrgUUID, &b.AppID, &b.AppName, &b.AppKey, &b.Owned, &b.CreatedAt)
		return b, err
	})
}

// ListBindableApps 还没绑定到该组织的应用；appIDs 为 nil 时不限
func (s *OrgStore) ListBindableApps(ctx context.Context, orgID int64, keyword string, appIDs []int64) ([]orgdomain.BindableApp, error) {
	rows, err := s.q.Query(ctx, `SELECT a.id, a.name, COALESCE(a.app_key, ''), COALESCE(o.name, '')
		  FROM apps a LEFT JOIN organizations o ON o.id = a.org_id
		 WHERE NOT EXISTS (SELECT 1 FROM org_app_bindings b WHERE b.org_id = $1 AND b.app_id = a.id)
		   AND ($2 = '%%' OR a.name ILIKE $2 OR a.app_key ILIKE $2)
		   AND ($3::bigint[] IS NULL OR a.id = ANY($3))
		 ORDER BY a.id DESC LIMIT 50`, orgID, orgLike(keyword), appIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (orgdomain.BindableApp, error) {
		var a orgdomain.BindableApp
		err := row.Scan(&a.AppID, &a.AppName, &a.AppKey, &a.OwnerOrgName)
		return a, err
	})
}

// AppName 应用名；不存在返回 40477
func (s *OrgStore) AppName(ctx context.Context, appID int64) (string, error) {
	var name string
	err := s.q.QueryRow(ctx, `SELECT name FROM apps WHERE id = $1`, appID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", orgNotFound(40477, "应用不存在")
	}
	return name, err
}

// BindApp 绑定应用；owned 为真时应用同时归属该组织
func (s *OrgStore) BindApp(ctx context.Context, org *OrgCore, appID int64, owned bool) error {
	tag, err := s.q.Exec(ctx, `INSERT INTO org_app_bindings (org_id, app_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, org.ID, appID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 && org.Quota.AppLimit > 0 {
		var n int
		if err := s.q.QueryRow(ctx, `SELECT COUNT(*) FROM org_app_bindings WHERE org_id = $1`, org.ID).Scan(&n); err != nil {
			return err
		}
		if n > org.Quota.AppLimit {
			return orgConflict(40945, fmt.Sprintf("组织最多绑定 %d 个应用", org.Quota.AppLimit))
		}
	}
	if owned {
		_, err = s.q.Exec(ctx, `UPDATE apps SET org_id = $1 WHERE id = $2`, org.ID, appID)
	}
	return err
}

// UnbindApp 解绑应用；归属该组织的同时清掉归属
func (s *OrgStore) UnbindApp(ctx context.Context, orgID, appID int64) error {
	tag, err := s.q.Exec(ctx, `DELETE FROM org_app_bindings WHERE org_id = $1 AND app_id = $2`, orgID, appID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return orgNotFound(40477, "该应用没有绑定到本组织")
	}
	_, err = s.q.Exec(ctx, `UPDATE apps SET org_id = NULL WHERE id = $1 AND org_id = $2`, appID, orgID)
	return err
}

// ── 内部辅助（其它仓储也在用） ──

func normalizeOrgPaging(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return page, limit
}

func defaultString(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func nullableID(id int64) *int64 {
	if id <= 0 {
		return nil
	}
	return &id
}

// isUUIDLike 粗筛 UUID 形状，避免把明显不是 UUID 的串丢给 Postgres 换来一个
// 22P02 语法错误 —— 那会被上层当成 500，而实际语义只是「没找到」。
func isUUIDLike(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
			if !isHex {
				return false
			}
		}
	}
	return true
}
