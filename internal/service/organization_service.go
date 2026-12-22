package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	admindomain "aegis/internal/domain/admin"
	notificationdomain "aegis/internal/domain/notification"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

const (
	orgMaxDepth       = 8   // 组织层级上限
	deptOutlineMax    = 500 // 一次批量建部门的上限
	orgSweepEvery     = 10 * time.Minute
	orgMaxBatchPeople = 500
)

// OrganizationService 组织域：组织、部门、成员、岗位、角色、协作组、审批、导入导出。
//
// 权限判定收在本层：每个方法先 open（取组织与调用者的有效权限）再按动作判定，
// handler 不做任何判断。需要审批的动作一律经 submit（org_actions.go），
// 直接执行与审批通过后执行走的是同一段代码。
type OrganizationService struct {
	log      *zap.Logger
	pg       *pgrepo.Repository
	access   *OrgAccessControl
	realtime *RealtimeService
	inbox    *AdminInboxService

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// NewOrganizationService 创建组织服务
func NewOrganizationService(log *zap.Logger, pg *pgrepo.Repository, access *OrgAccessControl) *OrganizationService {
	if log == nil {
		log = zap.NewNop()
	}
	return &OrganizationService{log: log, pg: pg, access: access, stop: make(chan struct{})}
}

// SetRealtimeService 注入实时推送
func (s *OrganizationService) SetRealtimeService(rt *RealtimeService) { s.realtime = rt }

// SetAdminInbox 注入管理员收件箱
func (s *OrganizationService) SetAdminInbox(inbox *AdminInboxService) { s.inbox = inbox }

// Start 后台收尾：到期的邀请与代理、通过了却没执行完的审批
func (s *OrganizationService) Start(ctx context.Context) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stop:
				return
			case <-timer.C:
				s.sweep(ctx)
				timer.Reset(orgSweepEvery)
			}
		}
	}()
}

// Stop 停止后台收尾并等待本轮结束
func (s *OrganizationService) Stop() {
	s.stopOnce.Do(func() { close(s.stop) })
	s.wg.Wait()
}

func (s *OrganizationService) sweep(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("组织后台收尾异常", zap.Any("panic", r))
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	invites, delegates, err := s.pg.Org().SweepExpired(ctx)
	if err != nil {
		s.log.Warn("组织到期收尾失败", zap.Error(err))
	} else if invites+delegates > 0 {
		s.log.Info("组织到期收尾", zap.Int64("invitations", invites), zap.Int64("delegates", delegates))
	}
	stalled, err := s.pg.Org().StalledExecutions(ctx)
	if err != nil {
		s.log.Warn("待执行审批读取失败", zap.Error(err))
		return
	}
	for _, id := range stalled {
		s.executeApproval(ctx, id)
	}
}

// ── 会话 ──

// orgSession 一次请求在某个组织里的上下文
type orgSession struct {
	org   *pgrepo.OrgCore
	can   *orgdomain.Access
	admin *admindomain.AccessContext
	// approved 审批已通过，正在执行：不再进入审批
	approved bool
}

func (s *OrganizationService) open(ctx context.Context, access *admindomain.AccessContext, orgUUID string) (*orgSession, error) {
	org, err := s.pg.Org().Core(ctx, orgUUID)
	if err != nil {
		return nil, err
	}
	return s.openCore(ctx, access, org)
}

func (s *OrganizationService) openCore(ctx context.Context, access *admindomain.AccessContext, org *pgrepo.OrgCore) (*orgSession, error) {
	can, err := s.access.Resolve(ctx, access, org)
	if err != nil {
		return nil, err
	}
	return &orgSession{org: org, can: can, admin: access}, nil
}

// read 要求在任意范围内持有 permission
func (s *OrganizationService) read(ctx context.Context, access *admindomain.AccessContext, orgUUID, permission string) (*orgSession, error) {
	sess, err := s.open(ctx, access, orgUUID)
	if err != nil {
		return nil, err
	}
	if !sess.can.Can(permission) {
		return nil, denyOrg(sess.can, permission)
	}
	return sess, nil
}

// write 要求持有 permission 且组织可写
func (s *OrganizationService) write(ctx context.Context, access *admindomain.AccessContext, orgUUID, permission string) (*orgSession, error) {
	sess, err := s.read(ctx, access, orgUUID, permission)
	if err != nil {
		return nil, err
	}
	return sess, sess.writable(permission)
}

// writeWide 要求对整个组织持有 permission 且组织可写
func (s *OrganizationService) writeWide(ctx context.Context, access *admindomain.AccessContext, orgUUID, permission string) (*orgSession, error) {
	sess, err := s.write(ctx, access, orgUUID, permission)
	if err != nil {
		return nil, err
	}
	if !sess.can.CanWide(permission) {
		return nil, denyOrg(sess.can, permission)
	}
	return sess, nil
}

// writable 归档后全员只读；停用与到期时只有平台侧还能改
func (o *orgSession) writable(permission string) error {
	switch o.org.Status {
	case "active":
		return nil
	case "archived":
		return apperrors.New(40944, http.StatusConflict, "该组织已归档，仅可查看")
	}
	if o.can.CanPlatform(permission) {
		return nil
	}
	if o.org.Status == "expired" {
		return apperrors.New(40944, http.StatusConflict, "该组织已到期，仅可查看")
	}
	return apperrors.New(40944, http.StatusConflict, "该组织已停用，仅可查看")
}

func (o *orgSession) dept(permission string, d *pgrepo.OrgDept) error {
	if !o.can.CanDept(permission, d.ID) {
		return apperrors.New(40391, http.StatusForbidden, "「"+d.Name+"」不在你的管理范围内")
	}
	return nil
}

func (o *orgSession) actor() int64 { return o.admin.AdminID }

func (o *orgSession) log(action, targetType, targetID, summary string) pgrepo.OrgActivity {
	return pgrepo.OrgActivity{ActorID: o.admin.AdminID, Action: action, TargetType: targetType, TargetID: targetID, Summary: summary}
}

// tx 在锁住组织行的事务里执行，并写一条操作日志
func (s *OrganizationService) tx(ctx context.Context, sess *orgSession, fn func(*pgrepo.OrgStore) (pgrepo.OrgActivity, error)) error {
	return s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error {
		entry, err := fn(tx)
		if err != nil {
			return err
		}
		return tx.Log(ctx, sess.org.ID, entry)
	})
}

// ── 校验 ──

func orgText(value *string, label string, limit int, required bool, code int) error {
	*value = strings.TrimSpace(*value)
	if required && *value == "" {
		return apperrors.New(code, http.StatusBadRequest, label+"不能为空")
	}
	if utf8.RuneCountInString(*value) > limit {
		return apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("%s最多 %d 个字符", label, limit))
	}
	return nil
}

func orgTextPtr(value *string, label string, limit int, required bool, code int) error {
	if value == nil {
		return nil
	}
	return orgText(value, label, limit, required, code)
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func checkOption(options []orgdomain.Option, value string, code int, message string) error {
	if value != "" && !orgdomain.HasOption(options, value) {
		return apperrors.New(code, http.StatusBadRequest, message)
	}
	return nil
}

func checkQuota(q orgdomain.Quota) error {
	if q.MemberLimit < 0 || q.DeptLimit < 0 || q.AppLimit < 0 {
		return apperrors.New(40000, http.StatusBadRequest, "配额不能为负数，0 表示不限")
	}
	return nil
}

func checkOutline(items []orgdomain.DeptOutline) error {
	for i := range items {
		if err := firstErr(orgText(&items[i].Name, "部门名称", 64, true, 40058),
			checkOption(orgdomain.DeptKinds, items[i].Kind, 40059, "部门类型取值无效"), checkOutline(items[i].Children)); err != nil {
			return err
		}
	}
	return nil
}

func uniqueIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ── 组织 ──

// Metadata 枚举、权限目录与默认规则
func (s *OrganizationService) Metadata() map[string]any {
	return map[string]any{
		"builtinRoles": orgdomain.BuiltinRoles(), "permissionCatalog": orgdomain.PermissionCatalog(),
		"rolePermissions": orgdomain.BuiltinRolePermissions(), "rolePresets": orgdomain.RolePresets(),
		"orgKinds": orgdomain.OrgKinds, "deptKinds": orgdomain.DeptKinds, "orgStatuses": orgdomain.OrgStatuses,
		"deptStatuses": orgdomain.DeptStatuses, "memberStatuses": orgdomain.MemberStatuses,
		"invitationStatuses": orgdomain.InvitationStatuses, "approvalTriggers": orgdomain.ApprovalTriggers,
		"approvalStatuses": orgdomain.ApprovalStatuses, "approverTypes": orgdomain.ApproverTypes,
		"deleteStrategies": orgdomain.DeleteStrategies, "activityActions": orgdomain.ActivityActions,
		"defaultRules": orgdomain.DefaultRules(),
	}
}

// Summary 跨组织统计
func (s *OrganizationService) Summary(ctx context.Context, access *admindomain.AccessContext) (*orgdomain.Summary, error) {
	platform := s.access.PlatformPermissions(ctx, access)
	out, err := s.pg.Org().Summary(ctx, access.AdminID, slices.Contains(platform, orgdomain.PermOrgRead))
	if err != nil {
		return nil, err
	}
	out.PlatformPermissions = platform
	out.CanCreateRoot = slices.Contains(platform, orgdomain.PermOrgCreate)
	return out, nil
}

// ListOrganizations 组织列表：平台侧看全部，其余只看自己所在的
func (s *OrganizationService) ListOrganizations(ctx context.Context, access *admindomain.AccessContext, q orgdomain.OrgListQuery) (*orgdomain.Page[orgdomain.Organization], error) {
	q.ViewerID = access.AdminID
	q.AllVisible = slices.Contains(s.access.PlatformPermissions(ctx, access), orgdomain.PermOrgRead)
	return s.pg.Org().ListOrganizations(ctx, q)
}

// OrganizationTree 组织层级树
func (s *OrganizationService) OrganizationTree(ctx context.Context, access *admindomain.AccessContext) ([]orgdomain.OrganizationNode, error) {
	all := slices.Contains(s.access.PlatformPermissions(ctx, access), orgdomain.PermOrgRead)
	items, err := s.pg.Org().ListAllOrganizations(ctx, access.AdminID, all)
	if err != nil {
		return nil, err
	}
	return orgdomain.BuildOrganizationTree(items), nil
}

// GetOrganization 组织详情与调用者的有效权限
func (s *OrganizationService) GetOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID string) (*orgdomain.Organization, *orgdomain.Access, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermOrgRead)
	if err != nil {
		return nil, nil, err
	}
	org, err := s.pg.Org().GetOrganization(ctx, sess.org.UUID, access.AdminID)
	return org, sess.can, err
}

func (s *OrganizationService) organization(ctx context.Context, sess *orgSession) (*orgdomain.Organization, error) {
	return s.pg.Org().GetOrganization(ctx, sess.org.UUID, sess.actor())
}

// CreateOrganization 新建组织：顶级的要平台级「创建顶级组织」，下级的要上级组织的「管理下级组织」
func (s *OrganizationService) CreateOrganization(ctx context.Context, access *admindomain.AccessContext, in orgdomain.CreateOrgInput) (*orgdomain.Organization, error) {
	if in.Kind == "" {
		in.Kind = "enterprise"
	}
	if err := firstErr(orgText(&in.Name, "组织名称", 100, true, 40060), orgText(&in.Description, "简介", 500, false, 0),
		orgText(&in.LogoURL, "Logo 地址", 512, false, 0), orgText(&in.Industry, "行业", 64, false, 0), orgText(&in.Region, "地区", 64, false, 0),
		orgText(&in.Contact.Name, "联系人", 64, false, 0), orgText(&in.Contact.Email, "联系邮箱", 128, false, 0), orgText(&in.Contact.Phone, "联系电话", 32, false, 0),
		checkOption(orgdomain.OrgKinds, in.Kind, 40057, "组织类型取值无效"), checkOutline(in.Departments)); err != nil {
		return nil, err
	}
	if orgdomain.CountOutline(in.Departments) > deptOutlineMax {
		return nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("一次最多创建 %d 个部门", deptOutlineMax))
	}
	platform := s.access.PlatformPermissions(ctx, access)
	var parent *pgrepo.OrgCore
	if in.ParentUUID != "" {
		sess, err := s.writeWide(ctx, access, in.ParentUUID, orgdomain.PermOrgSuborgWrite)
		if err != nil {
			return nil, err
		}
		parent = sess.org
		if parent.Depth+1 >= orgMaxDepth {
			return nil, apperrors.New(40046, http.StatusBadRequest, fmt.Sprintf("组织最多 %d 级", orgMaxDepth))
		}
	} else if !slices.Contains(platform, orgdomain.PermOrgCreate) {
		return nil, apperrors.New(40399, http.StatusForbidden, "只有平台管理员可以创建顶级组织")
	}
	if (in.Quota != nil || in.ExpiresAt != nil) && !slices.Contains(platform, orgdomain.PermOrgQuota) {
		return nil, apperrors.New(40390, http.StatusForbidden, "组织配额与有效期只能由平台管理员调整")
	}
	if in.Quota != nil {
		if err := checkQuota(*in.Quota); err != nil {
			return nil, err
		}
	}
	owner := access.AdminID
	if in.OwnerAdminID > 0 && in.OwnerAdminID != access.AdminID {
		if !slices.Contains(platform, orgdomain.PermOrgTransfer) {
			return nil, apperrors.New(40395, http.StatusForbidden, "指定他人为所有者需要平台级「转让所有权」权限")
		}
		names, err := s.pg.Org().AdminNames(ctx, []int64{in.OwnerAdminID})
		if err != nil {
			return nil, err
		}
		if names[in.OwnerAdminID] == "" {
			return nil, apperrors.New(40450, http.StatusNotFound, "管理员不存在")
		}
		owner = in.OwnerAdminID
	}
	var source *orgSession
	if c := in.CopyFrom; c != nil && c.OrgUUID != "" {
		var err error
		if source, err = s.open(ctx, access, c.OrgUUID); err != nil {
			return nil, err
		}
		for perm, on := range map[string]bool{orgdomain.PermDeptRead: c.Departments, orgdomain.PermPositionRead: c.Positions,
			orgdomain.PermRoleRead: c.Roles, orgdomain.PermApprovalRead: c.ApprovalChains} {
			if on && !source.can.CanWide(perm) {
				return nil, denyOrg(source.can, perm)
			}
		}
	}

	var created *pgrepo.OrgCore
	err := s.pg.OrgTx(ctx, 0, func(tx *pgrepo.OrgStore) error {
		if err := tx.LockOrgHierarchy(ctx); err != nil {
			return err
		}
		if parent != nil { // 锁内重读，期间上级可能被移动
			fresh, err := tx.CoreByID(ctx, parent.ID)
			if err != nil {
				return apperrors.New(40476, http.StatusNotFound, "上级组织不存在")
			}
			parent = fresh
		}
		var err error
		if created, err = tx.CreateOrganization(ctx, in, parent, owner, access.AdminID); err != nil {
			return err
		}
		if source != nil {
			c := in.CopyFrom
			if c.Departments {
				if err := tx.CopyDepartments(ctx, source.org.ID, created); err != nil {
					return err
				}
			}
			if c.Positions {
				if err := tx.CopyPositions(ctx, source.org.ID, created.ID); err != nil {
					return err
				}
			}
			if c.Roles {
				if err := tx.CopyRoles(ctx, source.org.ID, created.ID, access.AdminID); err != nil {
					return err
				}
			}
			if c.ApprovalChains {
				if err := tx.CopyChains(ctx, source.org.ID, created.ID); err != nil {
					return err
				}
			}
		}
		if len(in.Departments) > 0 {
			if _, err := tx.CreateOutline(ctx, created, nil, in.Departments); err != nil {
				return err
			}
		}
		return tx.Log(ctx, created.ID, pgrepo.OrgActivity{ActorID: access.AdminID, Action: orgdomain.ActOrgCreate,
			TargetType: "organization", TargetID: created.UUID, Summary: "创建组织「" + in.Name + "」"})
	})
	if err != nil {
		return nil, err
	}
	if source != nil && in.CopyFrom.Roles {
		s.syncRoles(ctx, created.ID)
	}
	if owner != access.AdminID {
		s.notify(ctx, []int64{owner}, "org.ownership.transferred", "组织所有权", "你已成为「"+in.Name+"」的所有者", map[string]any{"orgId": created.UUID})
	}
	return s.pg.Org().GetOrganization(ctx, created.UUID, access.AdminID)
}

// syncRoles 角色变更后同步策略。库已提交，失败只记日志：下次启动对账会补上
func (s *OrganizationService) syncRoles(ctx context.Context, orgID int64) {
	if err := s.access.SyncOrg(context.WithoutCancel(ctx), orgID); err != nil {
		s.log.Error("组织角色策略同步失败", zap.Int64("orgId", orgID), zap.Error(err))
	}
}

// UpdateOrganization 修改组织资料
func (s *OrganizationService) UpdateOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.UpdateOrgInput) (*orgdomain.Organization, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermOrgProfileWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgTextPtr(in.Name, "组织名称", 100, true, 40060), orgTextPtr(in.Description, "简介", 500, false, 0),
		orgTextPtr(in.LogoURL, "Logo 地址", 512, false, 0), orgTextPtr(in.Industry, "行业", 64, false, 0), orgTextPtr(in.Region, "地区", 64, false, 0)); err != nil {
		return nil, err
	}
	if in.Kind != nil && !orgdomain.HasOption(orgdomain.OrgKinds, *in.Kind) {
		return nil, apperrors.New(40057, http.StatusBadRequest, "组织类型取值无效")
	}
	if c := in.Contact; c != nil {
		if err := firstErr(orgTextPtr(c.Name, "联系人", 64, false, 0), orgTextPtr(c.Email, "联系邮箱", 128, false, 0), orgTextPtr(c.Phone, "联系电话", 32, false, 0)); err != nil {
			return nil, err
		}
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		return sess.log(orgdomain.ActOrgUpdate, "organization", sess.org.UUID, "修改组织资料"), tx.UpdateOrganization(ctx, sess.org.ID, in, sess.actor())
	}); err != nil {
		return nil, err
	}
	return s.organization(ctx, sess)
}

// UpdateRules 保存组织规则
func (s *OrganizationService) UpdateRules(ctx context.Context, access *admindomain.AccessContext, orgUUID string, rules orgdomain.Rules) (*orgdomain.Organization, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermOrgRulesWrite)
	if err != nil {
		return nil, err
	}
	if err := rules.Validate(); err != nil {
		return nil, apperrors.New(40000, http.StatusBadRequest, err.Error())
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		return sess.log(orgdomain.ActOrgRules, "organization", sess.org.UUID, "修改组织规则"), tx.SetOrgRules(ctx, sess.org.ID, rules, sess.actor())
	}); err != nil {
		return nil, err
	}
	return s.organization(ctx, sess)
}

// UpdateQuota 配额与有效期，只有平台级
func (s *OrganizationService) UpdateQuota(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.QuotaInput) (*orgdomain.Organization, error) {
	sess, err := s.open(ctx, access, orgUUID)
	if err != nil {
		return nil, err
	}
	if !sess.can.CanPlatform(orgdomain.PermOrgQuota) {
		return nil, apperrors.New(40390, http.StatusForbidden, "组织配额与有效期只能由平台管理员调整")
	}
	if err := firstErr(sess.writable(orgdomain.PermOrgQuota), checkQuota(in.Quota)); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("配额调整为成员 %d、部门 %d、应用 %d", in.MemberLimit, in.DeptLimit, in.AppLimit)
	if in.ExpiresAt != nil {
		summary += "，有效期至 " + in.ExpiresAt.Format("2006-01-02")
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		return sess.log(orgdomain.ActOrgQuota, "organization", sess.org.UUID, summary), tx.SetOrgQuota(ctx, sess.org.ID, in, sess.actor())
	}); err != nil {
		return nil, err
	}
	return s.organization(ctx, sess)
}

// SetStatus 停用、恢复、归档。
//
// 平台侧停用的组织，组织自己的管理员恢复不了：停用期间他们没有任何写权限，状态也一样。
func (s *OrganizationService) SetStatus(ctx context.Context, access *admindomain.AccessContext, orgUUID, status, reason string) (*orgdomain.Organization, error) {
	if status != "active" && status != "suspended" && status != "archived" {
		return nil, apperrors.New(40056, http.StatusBadRequest, "组织状态取值无效")
	}
	if err := orgText(&reason, "原因", 200, false, 0); err != nil {
		return nil, err
	}
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermOrgStatusWrite)
	if err != nil {
		return nil, err
	}
	if sess.org.Status != "active" && !sess.can.CanPlatform(orgdomain.PermOrgStatusWrite) {
		return nil, apperrors.New(40944, http.StatusConflict, "停用、到期或归档的组织只能由平台管理员恢复")
	}
	if status == sess.org.RawStatus {
		return s.organization(ctx, sess)
	}
	summary := "组织状态改为" + orgdomain.OptionLabel(orgdomain.OrgStatuses, status)
	if reason != "" {
		summary += "：" + reason
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		return sess.log(orgdomain.ActOrgStatus, "organization", sess.org.UUID, summary), tx.SetOrgStatus(ctx, sess.org.ID, status, reason, sess.actor())
	}); err != nil {
		return nil, err
	}
	if sess.org.OwnerID != nil && *sess.org.OwnerID != sess.actor() {
		s.notify(ctx, []int64{*sess.org.OwnerID}, "org.status.changed", "组织状态变更", "「"+sess.org.Name+"」"+summary, map[string]any{"orgId": sess.org.UUID, "status": status})
	}
	return s.organization(ctx, sess)
}

// BatchStatus 批量变更状态，逐个判权、逐个提交
func (s *OrganizationService) BatchStatus(ctx context.Context, access *admindomain.AccessContext, orgUUIDs []string, status, reason string) (*orgdomain.OrgBatchResult, error) {
	if len(orgUUIDs) == 0 || len(orgUUIDs) > 100 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请选择 1 到 100 个组织")
	}
	out := &orgdomain.OrgBatchResult{Succeeded: []string{}, Failed: []orgdomain.OrgFailure{}}
	for _, id := range orgUUIDs {
		if _, err := s.SetStatus(ctx, access, id, status, reason); err != nil {
			out.Failed = append(out.Failed, orgdomain.OrgFailure{OrgUUID: id, Message: s.failureText(err)})
			continue
		}
		out.Succeeded = append(out.Succeeded, id)
	}
	return out, nil
}

// failureText 批量结果里的原因：业务错误原样给，内部错误只进日志
func (s *OrganizationService) failureText(err error) string {
	if appErr, ok := err.(*apperrors.AppError); ok {
		return appErr.Message
	}
	s.log.Error("组织操作失败", zap.Error(err))
	return "操作失败，请稍后重试"
}

// MoveOrganization 调整上级；空串表示成为顶级组织
func (s *OrganizationService) MoveOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID, parentUUID string) (*orgdomain.Organization, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermOrgSuborgWrite)
	if err != nil {
		return nil, err
	}
	summary := "调整为顶级组织"
	var parentID int64
	if parentUUID != "" {
		parent, err := s.writeWide(ctx, access, parentUUID, orgdomain.PermOrgSuborgWrite)
		if err != nil {
			return nil, err
		}
		parentID, summary = parent.org.ID, "上级组织调整为「"+parent.org.Name+"」"
	} else if !sess.can.CanPlatform(orgdomain.PermOrgCreate) {
		return nil, apperrors.New(40399, http.StatusForbidden, "只有平台管理员可以调整为顶级组织")
	}
	err = s.pg.OrgTx(ctx, 0, func(tx *pgrepo.OrgStore) error {
		if err := tx.LockOrgHierarchy(ctx); err != nil {
			return err
		}
		org, err := tx.CoreByID(ctx, sess.org.ID)
		if err != nil {
			return err
		}
		var parent *pgrepo.OrgCore
		depth := 0
		if parentID > 0 {
			if parent, err = tx.CoreByID(ctx, parentID); err != nil {
				return err
			}
			depth = parent.Depth + 1
		}
		height, err := tx.OrgHeight(ctx, org)
		if err != nil {
			return err
		}
		if depth+height >= orgMaxDepth {
			return apperrors.New(40046, http.StatusBadRequest, fmt.Sprintf("组织最多 %d 级", orgMaxDepth))
		}
		if err := tx.MoveOrganization(ctx, org, parent, sess.actor()); err != nil {
			return err
		}
		return tx.Log(ctx, org.ID, sess.log(orgdomain.ActOrgMove, "organization", org.UUID, summary))
	})
	if err != nil {
		return nil, err
	}
	return s.organization(ctx, sess)
}

// TransferOwnership 转让所有权
func (s *OrganizationService) TransferOwnership(ctx context.Context, access *admindomain.AccessContext, orgUUID string, newOwnerID int64) (*orgdomain.Organization, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermOrgTransfer)
	if err != nil {
		return nil, err
	}
	if sess.org.OwnerID != nil && *sess.org.OwnerID == newOwnerID {
		return s.organization(ctx, sess)
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		if err := tx.TransferOwner(ctx, sess.org.ID, newOwnerID); err != nil {
			return pgrepo.OrgActivity{}, err
		}
		names, err := tx.AdminNames(ctx, []int64{newOwnerID})
		return sess.log(orgdomain.ActOrgTransfer, "member", fmt.Sprint(newOwnerID), "所有权转让给 "+names[newOwnerID]), err
	}); err != nil {
		return nil, err
	}
	s.notify(ctx, []int64{newOwnerID}, "org.ownership.transferred", "组织所有权", "你已成为「"+sess.org.Name+"」的所有者", map[string]any{"orgId": sess.org.UUID})
	return s.organization(ctx, sess)
}

// DeleteOrganization 删除组织。归档的组织也能删：归档往往就是删除前的一步
func (s *OrganizationService) DeleteOrganization(ctx context.Context, access *admindomain.AccessContext, orgUUID string) error {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermOrgDelete)
	if err != nil {
		return err
	}
	if sess.org.Status != "archived" {
		if err := sess.writable(orgdomain.PermOrgDelete); err != nil {
			return err
		}
	}
	if err := s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error { return tx.DeleteOrganization(ctx, sess.org.ID) }); err != nil {
		return err
	}
	s.syncRoles(ctx, sess.org.ID)
	s.log.Info("组织已删除", zap.String("orgId", sess.org.UUID), zap.String("name", sess.org.Name), zap.Int64("adminId", access.AdminID))
	return nil
}

// Overview 组织概览。最近动态只给能看操作日志的人
func (s *OrganizationService) Overview(ctx context.Context, access *admindomain.AccessContext, orgUUID string) (*orgdomain.Overview, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermOrgRead)
	if err != nil {
		return nil, err
	}
	out, err := s.pg.Org().Overview(ctx, sess.org.ID)
	if err != nil {
		return nil, err
	}
	org, err := s.organization(ctx, sess)
	if err != nil {
		return nil, err
	}
	out.Organization, out.RecentLogs = *org, []orgdomain.ActivityLog{}
	if sess.can.CanWide(orgdomain.PermActivityRead) {
		logs, err := s.pg.Org().ListActivity(ctx, sess.org.ID, orgdomain.ActivityQuery{Limit: 8})
		if err != nil {
			return nil, err
		}
		out.RecentLogs = logs.Items
	}
	if !sess.can.CanWide(orgdomain.PermDeptRead) { // 只看得到部分部门的人，不下发其余部门的名字
		out.TopDepts = []orgdomain.DeptRef{}
	}
	return out, nil
}

// ListActivity 操作日志
func (s *OrganizationService) ListActivity(ctx context.Context, access *admindomain.AccessContext, orgUUID string, q orgdomain.ActivityQuery) (*orgdomain.Page[orgdomain.ActivityLog], error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermActivityRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListActivity(ctx, sess.org.ID, q)
}

// ── 部门 ──

// DepartmentTree 部门树，只含调用者看得到的部门
func (s *OrganizationService) DepartmentTree(ctx context.Context, access *admindomain.AccessContext, orgUUID, status string) ([]orgdomain.DepartmentNode, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermDeptRead)
	if err != nil {
		return nil, err
	}
	items, err := s.pg.Org().ListDepartments(ctx, sess.org.ID, status, sess.can.DeptFilter(orgdomain.PermDeptRead))
	if err != nil {
		return nil, err
	}
	return orgdomain.BuildDepartmentTree(items), nil
}

// readDept 打开一个部门并确认读得到
func (s *OrganizationService) readDept(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID, permission string) (*orgSession, *pgrepo.OrgDept, error) {
	sess, err := s.read(ctx, access, orgUUID, permission)
	if err != nil {
		return nil, nil, err
	}
	d, err := s.pg.Org().Dept(ctx, sess.org.ID, deptUUID)
	if err != nil {
		return nil, nil, err
	}
	return sess, d, sess.dept(permission, d)
}

func (s *OrganizationService) writeDept(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID, permission string) (*orgSession, *pgrepo.OrgDept, error) {
	sess, d, err := s.readDept(ctx, access, orgUUID, deptUUID, permission)
	if err != nil {
		return nil, nil, err
	}
	return sess, d, sess.writable(permission)
}

// GetDepartment 部门详情
func (s *OrganizationService) GetDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string) (*orgdomain.Department, error) {
	sess, d, err := s.readDept(ctx, access, orgUUID, deptUUID, orgdomain.PermDeptRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().GetDepartment(ctx, sess.org.ID, d.ID)
}

// UpdateDepartment 修改部门
func (s *OrganizationService) UpdateDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string, in orgdomain.UpdateDeptInput) (*orgdomain.Department, error) {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermDeptWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgTextPtr(in.Name, "部门名称", 64, true, 40058), orgTextPtr(in.Description, "部门说明", 500, false, 0)); err != nil {
		return nil, err
	}
	if in.Kind != nil && !orgdomain.HasOption(orgdomain.DeptKinds, *in.Kind) {
		return nil, apperrors.New(40059, http.StatusBadRequest, "部门类型取值无效")
	}
	if in.Status != nil && !orgdomain.HasOption(orgdomain.DeptStatuses, *in.Status) {
		return nil, apperrors.New(40059, http.StatusBadRequest, "部门状态取值无效")
	}
	if in.MemberLimit != nil && *in.MemberLimit < 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "人数上限不能为负数")
	}
	if in.LeaderAdmin != nil && *in.LeaderAdmin > 0 {
		if err := sess.checkAppoint(d.ID); err != nil {
			return nil, err
		}
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		return sess.log(orgdomain.ActDeptUpdate, "department", d.UUID, "修改部门「"+d.Name+"」"), tx.UpdateDept(ctx, sess.org.ID, d.ID, in)
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetDepartment(ctx, sess.org.ID, d.ID)
}

// MoveDepartment 移动部门（含同级排序）
func (s *OrganizationService) MoveDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string, in orgdomain.MoveDeptInput) (*orgdomain.Department, error) {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermDeptWrite)
	if err != nil {
		return nil, err
	}
	if in.ParentUUID == "" && !sess.can.CanWide(orgdomain.PermDeptWrite) {
		return nil, apperrors.New(40392, http.StatusForbidden, "你的管理范围内不能设为顶级部门")
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		fresh, err := tx.Dept(ctx, sess.org.ID, d.UUID) // 路径以锁内的为准
		if err != nil {
			return none, err
		}
		var parent *pgrepo.OrgDept
		summary := "「" + d.Name + "」移到顶级"
		if in.ParentUUID != "" {
			if parent, err = tx.Dept(ctx, sess.org.ID, in.ParentUUID); err != nil {
				return none, apperrors.New(40478, http.StatusNotFound, "目标上级部门不存在或不属于该组织")
			}
			if err := sess.dept(orgdomain.PermDeptWrite, parent); err != nil {
				return none, err
			}
			summary = "「" + d.Name + "」移到「" + parent.Name + "」下"
		}
		return sess.log(orgdomain.ActDeptMove, "department", d.UUID, summary), tx.MoveDept(ctx, sess.org.ID, fresh, parent, in.Position)
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetDepartment(ctx, sess.org.ID, d.ID)
}

// MergeDepartment 并入另一个部门。启用了「删除部门」审批时不给绕过
func (s *OrganizationService) MergeDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID, targetUUID string) error {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermDeptDelete)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		if !sess.can.CanPlatform(orgdomain.PermDeptDelete) {
			chain, err := tx.ActiveChain(ctx, sess.org.ID, orgdomain.TriggerDeptDelete)
			if err != nil {
				return none, err
			}
			if chain != nil {
				return none, apperrors.New(40943, http.StatusConflict, "删除部门需要审批，不能直接合并。请先移走成员与子部门，再提交删除")
			}
		}
		depts, err := tx.Depts(ctx, sess.org.ID, []string{d.UUID, targetUUID})
		if err != nil {
			return none, err
		}
		if len(depts) < 2 {
			return none, apperrors.New(40047, http.StatusBadRequest, "不能并入自己")
		}
		if err := sess.dept(orgdomain.PermDeptWrite, &depts[1]); err != nil {
			return none, err
		}
		return sess.log(orgdomain.ActDeptMerge, "department", targetUUID, "「"+d.Name+"」并入「"+depts[1].Name+"」"), tx.MergeDept(ctx, sess.org.ID, &depts[0], &depts[1])
	})
}

// ReportingLines 汇报关系
func (s *OrganizationService) ReportingLines(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.ReportingLine, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermMemberRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListReportingLines(ctx, sess.org.ID, sess.can.DeptFilter(orgdomain.PermMemberRead))
}

// ── 应用 ──

// ListApps 绑定的应用
func (s *OrganizationService) ListApps(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.AppBinding, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermAppRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListApps(ctx, sess.org.ID)
}

// BindableApps 可绑定的应用：平台侧看全部，其余只看自己有编辑权限的
func (s *OrganizationService) BindableApps(ctx context.Context, access *admindomain.AccessContext, orgUUID, keyword string) ([]orgdomain.BindableApp, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermAppBind)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListBindableApps(ctx, sess.org.ID, keyword, s.access.editableApps(ctx, access, sess.can.CanPlatform(orgdomain.PermAppBind)))
}

// UnbindApp 解绑应用
func (s *OrganizationService) UnbindApp(ctx context.Context, access *admindomain.AccessContext, orgUUID string, appID int64) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermAppBind)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		name, err := tx.AppName(ctx, appID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActAppUnbind, "app", fmt.Sprint(appID), "解绑应用「"+name+"」"), tx.UnbindApp(ctx, sess.org.ID, appID)
	})
}

// ── 通知 ──

// notify 给管理员发站内信并推实时事件。管理员的实时命名空间 appid 恒为 0。
func (s *OrganizationService) notify(ctx context.Context, adminIDs []int64, event, title, content string, data map[string]any) {
	adminIDs = uniqueIDs(adminIDs)
	if len(adminIDs) == 0 {
		return
	}
	if s.inbox != nil {
		pushes := make([]notificationdomain.AdminInboxPush, 0, len(adminIDs))
		for _, id := range adminIDs {
			pushes = append(pushes, notificationdomain.AdminInboxPush{
				AdminID: id, Type: event, Title: title, Content: content, Level: "info", Resource: "organization", Metadata: data,
			})
		}
		if _, err := s.inbox.Push(context.WithoutCancel(ctx), pushes); err != nil {
			s.log.Warn("组织通知写入收件箱失败", zap.Error(err), zap.String("event", event))
		}
	}
	if s.realtime == nil {
		return
	}
	payload := map[string]any{"title": title, "content": content}
	for k, v := range data {
		payload[k] = v
	}
	go func() {
		pushCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, id := range adminIDs {
			if err := s.realtime.PublishUserEvent(pushCtx, 0, id, event, payload); err != nil {
				s.log.Warn("组织事件推送失败", zap.Error(err), zap.Int64("adminId", id))
			}
		}
	}()
}
