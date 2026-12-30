package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"

	"go.uber.org/zap"
)

// 可能要审批的动作。
//
// 直接执行、提交前的预检（执行后回滚）、审批通过后的执行都走 apply 这一段代码：
// 校验只有一份，审批期间权限、配额、部门发生的变化在执行时会重新判定。

// orgAction 一个待执行的动作
type orgAction struct {
	payload    orgdomain.ApprovalPayload
	trigger    string
	permission string
	summary    string
	noApproval bool // 不是触发场景（例如已是成员的人接受部门邀请）
}

// actionResult 执行结果；after 在事务提交之后才跑（通知）
type actionResult struct {
	deptUUID string
	created  int
	granted  int
	entry    pgrepo.OrgActivity
	after    []func()
}

var errOrgDryRun = errors.New("org dry run")

// submit 执行动作；需要审批时改为提交审批并返回审批单。平台侧不经审批。
func (s *OrganizationService) submit(ctx context.Context, sess *orgSession, a orgAction) (*orgdomain.ApprovalInstance, *actionResult, error) {
	if !a.noApproval && !sess.can.CanPlatform(a.permission) {
		chain, err := s.pg.Org().ActiveChain(ctx, sess.org.ID, a.trigger)
		if err != nil {
			return nil, nil, err
		}
		if chain != nil {
			inst, err := s.openApproval(ctx, sess, a, chain)
			return inst, nil, err
		}
	}
	var out *actionResult
	err := s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error {
		var err error
		if out, err = s.apply(ctx, tx, sess, a.payload); err != nil {
			return err
		}
		return tx.Log(ctx, sess.org.ID, out.entry)
	})
	if err != nil {
		return nil, nil, err
	}
	for _, fn := range out.after {
		fn()
	}
	return nil, out, nil
}

// openApproval 预检通过后落一条审批
func (s *OrganizationService) openApproval(ctx context.Context, sess *orgSession, a orgAction, chain *orgdomain.ApprovalChain) (*orgdomain.ApprovalInstance, error) {
	err := s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error {
		if _, err := s.apply(ctx, tx, sess, a.payload); err != nil {
			return err
		}
		return errOrgDryRun
	})
	if !errors.Is(err, errOrgDryRun) {
		return nil, err
	}
	data, err := json.Marshal(a.payload)
	if err != nil {
		return nil, err
	}
	inst := &orgdomain.ApprovalInstance{ChainName: chain.Name, OrgID: sess.org.ID, TriggerType: a.trigger, Summary: a.summary,
		RequesterID: sess.actor(), SubjectData: data, Steps: chain.Steps, StepsResult: []orgdomain.StepResult{}}
	err = s.pg.OrgTx(ctx, sess.org.ID, func(tx *pgrepo.OrgStore) error {
		if err := tx.InsertApproval(ctx, chain.ID, inst); err != nil {
			return err
		}
		if a.payload.Kind == orgdomain.ActionAcceptInvite {
			// 答复已经给出：邀请先收口，免得审批期间过期或被再次答复
			inv, err := tx.GetInvitation(ctx, a.payload.InviteUUID)
			if err != nil {
				return err
			}
			if err := tx.CloseInvitation(ctx, inv.ID, "accepted"); err != nil {
				return err
			}
		}
		if err := s.advance(ctx, tx, sess.org, inst); err != nil {
			return err
		}
		return tx.Log(ctx, sess.org.ID, sess.log(orgdomain.ActApprovalSubmit, "approval", inst.UUID, "提交审批："+a.summary))
	})
	if err != nil {
		return nil, err
	}
	return s.afterAdvance(ctx, sess.org, inst)
}

// apply 在事务里执行动作。校验全部在这里，写操作日志由调用方完成。
func (s *OrganizationService) apply(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	switch p.Kind {
	case orgdomain.ActionAddMember:
		return s.applyAddMember(ctx, tx, sess, p)
	case orgdomain.ActionAcceptInvite:
		return s.applyAcceptInvite(ctx, tx, sess, p)
	case orgdomain.ActionRemoveMember:
		return s.applyRemoveMember(ctx, tx, sess, p)
	case orgdomain.ActionMemberRole:
		return s.applyMemberRole(ctx, tx, sess, p)
	case orgdomain.ActionCreateDept:
		return s.applyCreateDept(ctx, tx, sess, p)
	case orgdomain.ActionBatchDept:
		return s.applyBatchDept(ctx, tx, sess, p)
	case orgdomain.ActionDeleteDept:
		return s.applyDeleteDept(ctx, tx, sess, p)
	case orgdomain.ActionGrantRole:
		return s.applyGrantRole(ctx, tx, sess, p)
	case orgdomain.ActionBindApp:
		return s.applyBindApp(ctx, tx, sess, p)
	}
	return nil, apperrors.New(40000, http.StatusBadRequest, "不支持的操作")
}

func (s *OrganizationService) notifyLater(ctx context.Context, res *actionResult, adminID, actorID int64, event, title, content, orgUUID string) {
	if adminID != actorID {
		res.after = append(res.after, func() {
			s.notify(ctx, []int64{adminID}, event, title, content, map[string]any{"orgId": orgUUID})
		})
	}
}

func memberDeptIDs(m *orgdomain.Member) []int64 {
	ids := make([]int64, 0, len(m.Departments))
	for _, d := range m.Departments {
		ids = append(ids, d.ID)
	}
	return ids
}

// scopedDepts 取出部门并确认都在范围内；没有全组织权限的人必须指定部门
func scopedDepts(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, permission string, uuids []string) ([]int64, error) {
	if len(uuids) == 0 {
		if !sess.can.CanWide(permission) {
			return nil, apperrors.New(40391, http.StatusForbidden, "请选择你管理范围内的部门")
		}
		return nil, nil
	}
	depts, err := tx.Depts(ctx, sess.org.ID, uuids)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(depts))
	for i := range depts {
		if err := sess.dept(permission, &depts[i]); err != nil {
			return nil, err
		}
		ids = append(ids, depts[i].ID)
	}
	return ids, nil
}

// checkAppoint 任命负责人 / 代理人等于把负责人那一组权限交出去，自己得先有
func (o *orgSession) checkAppoint(deptID int64) error {
	if !o.org.Rules.LeaderManage {
		return nil
	}
	for _, p := range orgdomain.LeaderPermissions() {
		if !o.can.CanDept(p, deptID) {
			return apperrors.New(40389, http.StatusForbidden, "任命负责人会授予「"+orgdomain.PermissionName(p)+"」，你没有这项权限")
		}
	}
	return nil
}

func (s *OrganizationService) applyAddMember(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	in := p.AddMember
	if in == nil || in.AdminID <= 0 {
		return nil, apperrors.New(40062, http.StatusBadRequest, "请选择要加入的管理员")
	}
	if in.OrgRole == "" {
		in.OrgRole = orgdomain.RoleMember
	}
	if err := firstErr(checkAssignRole(sess.can, in.OrgRole), orgText(&in.Title, "职位", 64, false, 0)); err != nil {
		return nil, err
	}
	names, err := tx.AdminNames(ctx, []int64{in.AdminID})
	if err != nil {
		return nil, err
	}
	name := names[in.AdminID]
	if name == "" {
		return nil, apperrors.New(40450, http.StatusNotFound, "管理员不存在")
	}
	uuids := slices.Clone(in.DeptUUIDs)
	if in.PrimaryDept != "" && !slices.Contains(uuids, in.PrimaryDept) {
		uuids = append(uuids, in.PrimaryDept)
	}
	deptIDs, err := scopedDepts(ctx, tx, sess, orgdomain.PermMemberWrite, uuids)
	if err != nil {
		return nil, err
	}
	added, err := tx.AddMembers(ctx, sess.org, []int64{in.AdminID}, in.OrgRole, in.Title, sess.actor())
	if err != nil {
		return nil, err
	}
	if len(added) == 0 {
		return nil, apperrors.New(40976, http.StatusConflict, name+"已经是组织成员")
	}
	if err := tx.AddToDepts(ctx, sess.org.ID, added, deptIDs); err != nil {
		return nil, err
	}
	if in.PrimaryDept != "" {
		d, err := tx.Dept(ctx, sess.org.ID, in.PrimaryDept)
		if err != nil {
			return nil, err
		}
		if err := tx.SetPrimaryDept(ctx, sess.org.ID, in.AdminID, d.ID); err != nil {
			return nil, err
		}
	}
	res := &actionResult{entry: sess.log(orgdomain.ActMemberAdd, "member", fmt.Sprint(in.AdminID), name+" 加入组织，角色为"+orgdomain.RoleName(in.OrgRole))}
	s.notifyLater(ctx, res, in.AdminID, sess.actor(), "org.member.added", "加入组织", "你已加入「"+sess.org.Name+"」", sess.org.UUID)
	return res, nil
}

func (s *OrganizationService) applyAcceptInvite(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	inv, err := tx.GetInvitation(ctx, p.InviteUUID)
	if err != nil {
		return nil, err
	}
	if inv.InviteeID != sess.actor() || inv.OrgID != sess.org.ID {
		return nil, apperrors.New(40461, http.StatusNotFound, "邀请不存在")
	}
	if !sess.approved { // 走过审批的，提交时已经收口
		if err := tx.CloseInvitation(ctx, inv.ID, "accepted"); err != nil {
			return nil, err
		}
	} else if inv.Status != "accepted" {
		return nil, apperrors.New(40461, http.StatusNotFound, "邀请已失效")
	}
	added, err := tx.AddMembers(ctx, sess.org, []int64{inv.InviteeID}, inv.OrgRole, "", inv.InviterID)
	if err != nil {
		return nil, err
	}
	summary := "接受邀请"
	if len(added) > 0 {
		summary += "并加入组织，角色为" + orgdomain.RoleName(inv.OrgRole)
	}
	if inv.DeptID != nil {
		if err := tx.AddToDepts(ctx, sess.org.ID, []int64{inv.InviteeID}, []int64{*inv.DeptID}); err != nil {
			return nil, err
		}
		if inv.IsLeader {
			if err := tx.SetDeptLeader(ctx, sess.org.ID, *inv.DeptID, inv.InviteeID); err != nil {
				return nil, err
			}
		}
		summary += "，进入「" + inv.DeptName + "」"
	}
	res := &actionResult{entry: sess.log(orgdomain.ActInviteRespond, "invitation", inv.UUID, summary)}
	s.notifyLater(ctx, res, inv.InviterID, sess.actor(), "org.invitation.responded", "邀请已接受", inv.InviteeName+" 接受了「"+sess.org.Name+"」的邀请", sess.org.UUID)
	return res, nil
}

func (s *OrganizationService) applyRemoveMember(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	m, err := tx.GetMember(ctx, sess.org.ID, p.AdminID)
	if err != nil {
		return nil, err
	}
	summary := "移出 " + m.DisplayName
	if p.SelfService {
		if p.AdminID != sess.actor() {
			return nil, apperrors.New(40398, http.StatusForbidden, "只能为自己退出组织")
		}
		if !sess.org.Rules.AllowSelfLeave {
			return nil, apperrors.New(40395, http.StatusForbidden, "该组织不允许自行退出，请联系组织管理员")
		}
		summary = m.DisplayName + " 退出组织"
	} else {
		if m.OrgRole == orgdomain.RoleOwner {
			return nil, apperrors.New(40050, http.StatusBadRequest, "不能移除组织所有者，请先转让所有权")
		}
		if err := s.manageMember(sess, orgdomain.PermMemberRemove, m); err != nil {
			return nil, err
		}
	}
	if err := tx.RemoveMember(ctx, sess.org.ID, p.AdminID); err != nil {
		return nil, err
	}
	res := &actionResult{entry: sess.log(orgdomain.ActMemberRemove, "member", fmt.Sprint(p.AdminID), summary)}
	s.notifyLater(ctx, res, p.AdminID, sess.actor(), "org.member.removed", "离开组织", "你已被移出「"+sess.org.Name+"」", sess.org.UUID)
	return res, nil
}

// manageMember 影响整个人的动作：层级要够，他所在的部门要全在范围内
func (s *OrganizationService) manageMember(sess *orgSession, permission string, m *orgdomain.Member) error {
	if err := checkTarget(sess.can, permission, m.AdminID, m.OrgRole); err != nil {
		return err
	}
	if !sess.can.CanAllDepts(permission, memberDeptIDs(m)) {
		return apperrors.New(40391, http.StatusForbidden, m.DisplayName+" 不完全在你的管理范围内")
	}
	return nil
}

func (s *OrganizationService) applyMemberRole(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	if err := checkAssignRole(sess.can, p.OrgRole); err != nil {
		return nil, err
	}
	m, err := tx.GetMember(ctx, sess.org.ID, p.AdminID)
	if err != nil {
		return nil, err
	}
	if err := s.manageMember(sess, orgdomain.PermMemberRole, m); err != nil {
		return nil, err
	}
	if m.OrgRole == p.OrgRole {
		return &actionResult{entry: sess.log(orgdomain.ActMemberRole, "member", fmt.Sprint(p.AdminID), m.DisplayName+" 的角色未变化")}, nil
	}
	if err := tx.SetMemberRole(ctx, sess.org.ID, p.AdminID, p.OrgRole); err != nil {
		return nil, err
	}
	res := &actionResult{entry: sess.log(orgdomain.ActMemberRole, "member", fmt.Sprint(p.AdminID),
		fmt.Sprintf("%s 的角色由%s改为%s", m.DisplayName, orgdomain.RoleName(m.OrgRole), orgdomain.RoleName(p.OrgRole)))}
	s.notifyLater(ctx, res, p.AdminID, sess.actor(), "org.member.role_changed", "组织角色变更",
		"你在「"+sess.org.Name+"」的角色已改为"+orgdomain.RoleName(p.OrgRole), sess.org.UUID)
	return res, nil
}

// parentDept 新部门的上级；没有全组织权限的人不能建顶级部门
func parentDept(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, parentUUID string) (*pgrepo.OrgDept, error) {
	if parentUUID == "" {
		if !sess.can.CanWide(orgdomain.PermDeptWrite) {
			return nil, apperrors.New(40392, http.StatusForbidden, "你的管理范围内不能创建顶级部门")
		}
		return nil, nil
	}
	parent, err := tx.Dept(ctx, sess.org.ID, parentUUID)
	if err != nil {
		return nil, apperrors.New(40478, http.StatusNotFound, "上级部门不存在或不属于该组织")
	}
	return parent, sess.dept(orgdomain.PermDeptWrite, parent)
}

func (s *OrganizationService) applyCreateDept(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	in := p.CreateDept
	if in == nil {
		return nil, apperrors.New(40000, http.StatusBadRequest, "部门信息为空")
	}
	if in.Kind == "" {
		in.Kind = "department"
	}
	if err := firstErr(orgText(&in.Name, "部门名称", 64, true, 40058), orgText(&in.Description, "部门说明", 500, false, 0),
		checkOption(orgdomain.DeptKinds, in.Kind, 40059, "部门类型取值无效")); err != nil {
		return nil, err
	}
	if in.MemberLimit < 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "人数上限不能为负数")
	}
	parent, err := parentDept(ctx, tx, sess, in.ParentUUID)
	if err != nil {
		return nil, err
	}
	if in.LeaderAdmin > 0 {
		var scope int64
		if parent != nil {
			scope = parent.ID
		}
		if err := sess.checkAppoint(scope); err != nil {
			return nil, err
		}
	}
	d, err := tx.CreateDept(ctx, sess.org, parent, *in)
	if err != nil {
		return nil, err
	}
	return &actionResult{deptUUID: d.UUID, created: 1, entry: sess.log(orgdomain.ActDeptCreate, "department", d.UUID, "新建部门「"+d.Name+"」")}, nil
}

func (s *OrganizationService) applyBatchDept(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	total := orgdomain.CountOutline(p.Outline)
	if total == 0 || total > deptOutlineMax {
		return nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("一次创建 1 到 %d 个部门", deptOutlineMax))
	}
	if err := checkOutline(p.Outline); err != nil {
		return nil, err
	}
	parent, err := parentDept(ctx, tx, sess, p.ParentUUID)
	if err != nil {
		return nil, err
	}
	n, err := tx.CreateOutline(ctx, sess.org, parent, p.Outline)
	if err != nil {
		return nil, err
	}
	return &actionResult{created: n, entry: sess.log(orgdomain.ActDeptCreate, "department", p.ParentUUID, fmt.Sprintf("批量新建 %d 个部门", n))}, nil
}

func (s *OrganizationService) applyDeleteDept(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	d, err := tx.Dept(ctx, sess.org.ID, p.DeptUUID)
	if err != nil {
		return nil, err
	}
	if err := sess.dept(orgdomain.PermDeptDelete, d); err != nil {
		return nil, err
	}
	if p.Strategy == string(orgdomain.DeleteCascade) && !sess.can.CanWide(orgdomain.PermDeptDelete) {
		all, err := tx.ListDepartments(ctx, sess.org.ID, "", nil)
		if err != nil {
			return nil, err
		}
		for _, item := range all {
			if orgdomain.IsDescendantPath(d.Path, item.Path) && !sess.can.CanDept(orgdomain.PermDeptDelete, item.ID) {
				return nil, apperrors.New(40391, http.StatusForbidden, "子部门「"+item.Name+"」不在你的管理范围内")
			}
		}
	}
	if err := tx.DeleteDept(ctx, sess.org.ID, d, orgdomain.DeleteDeptStrategy(p.Strategy)); err != nil {
		return nil, err
	}
	return &actionResult{entry: sess.log(orgdomain.ActDeptDelete, "department", d.UUID,
		"删除部门「"+d.Name+"」（"+orgdomain.OptionLabel(orgdomain.DeleteStrategies, p.Strategy)+"）")}, nil
}

func (s *OrganizationService) applyGrantRole(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	if p.Grant == nil || len(p.Grant.AdminIDs) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请选择成员")
	}
	role, err := tx.GetRole(ctx, sess.org.ID, p.RoleUUID)
	if err != nil {
		return nil, err
	}
	if !sess.can.CanWide(orgdomain.PermRoleGrant) {
		return nil, denyOrg(sess.can, orgdomain.PermRoleGrant)
	}
	if err := checkWithin(sess.can, role.Permissions); err != nil {
		return nil, err
	}
	var scope *int64
	label := "全组织"
	if p.Grant.ScopeDeptUUID != "" {
		d, err := tx.Dept(ctx, sess.org.ID, p.Grant.ScopeDeptUUID)
		if err != nil {
			return nil, err
		}
		scope, label = &d.ID, "「"+d.Name+"」及下级"
	}
	if err := tx.AssertMembers(ctx, sess.org.ID, p.Grant.AdminIDs); err != nil {
		return nil, err
	}
	n, err := tx.GrantRole(ctx, role.ID, p.Grant.AdminIDs, scope, sess.actor())
	if err != nil {
		return nil, err
	}
	res := &actionResult{granted: n, entry: sess.log(orgdomain.ActRoleGrant, "role", role.UUID, fmt.Sprintf("授予 %d 人角色「%s」，范围：%s", n, role.Name, label))}
	if n > 0 {
		for _, id := range p.Grant.AdminIDs {
			s.notifyLater(ctx, res, id, sess.actor(), "org.role.granted", "组织角色", "你在「"+sess.org.Name+"」获得了角色「"+role.Name+"」", sess.org.UUID)
		}
	}
	return res, nil
}

// checkWithin 建角色、授予角色、设协作组时不得超出自己的权限
func checkWithin(access *orgdomain.Access, permissions []string) error {
	missing := access.MissingFrom(permissions)
	if len(missing) == 0 {
		return nil
	}
	names := make([]string, 0, len(missing))
	for _, p := range missing {
		names = append(names, orgdomain.PermissionName(p))
	}
	return apperrors.New(40389, http.StatusForbidden, "包含你没有的权限："+strings.Join(names, "、"))
}

func (s *OrganizationService) applyBindApp(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, p orgdomain.ApprovalPayload) (*actionResult, error) {
	if !sess.can.CanWide(orgdomain.PermAppBind) {
		return nil, denyOrg(sess.can, orgdomain.PermAppBind)
	}
	platform := sess.can.CanPlatform(orgdomain.PermAppBind)
	if p.Owned && !platform {
		return nil, apperrors.New(40393, http.StatusForbidden, "应用归属只能由平台管理员设置")
	}
	name, err := tx.AppName(ctx, p.AppID)
	if err != nil {
		return nil, err
	}
	if !platform && !s.access.admin.HasPermission(ctx, sess.admin, permAppInfoEdit, &p.AppID) {
		return nil, apperrors.New(40395, http.StatusForbidden, "你没有应用「"+name+"」的编辑权限")
	}
	if err := tx.BindApp(ctx, sess.org, p.AppID, p.Owned); err != nil {
		return nil, err
	}
	return &actionResult{entry: sess.log(orgdomain.ActAppBind, "app", fmt.Sprint(p.AppID), "绑定应用「"+name+"」")}, nil
}

// ── 审批流转 ──

// payloadDept 「部门负责人」这类审批人按哪个部门找
func payloadDept(ctx context.Context, tx *pgrepo.OrgStore, orgID int64, raw json.RawMessage) int64 {
	var p orgdomain.ApprovalPayload
	if json.Unmarshal(raw, &p) != nil {
		return 0
	}
	id := p.DeptUUID
	switch {
	case id != "":
	case p.CreateDept != nil:
		id = p.CreateDept.ParentUUID
	case p.ParentUUID != "":
		id = p.ParentUUID
	case p.AddMember != nil && p.AddMember.PrimaryDept != "":
		id = p.AddMember.PrimaryDept
	case p.AddMember != nil && len(p.AddMember.DeptUUIDs) > 0:
		id = p.AddMember.DeptUUIDs[0]
	case p.Grant != nil && p.Grant.ScopeDeptUUID != "":
		id = p.Grant.ScopeDeptUUID
	case p.InviteUUID != "":
		if inv, err := tx.GetInvitation(ctx, p.InviteUUID); err == nil && inv.DeptID != nil {
			return *inv.DeptID
		}
	case p.AdminID > 0:
		if m, err := tx.GetMember(ctx, orgID, p.AdminID); err == nil {
			if m.PrimaryDept != nil {
				return m.PrimaryDept.ID
			}
			if len(m.Departments) > 0 {
				return m.Departments[0].ID
			}
		}
	}
	if id == "" {
		return 0
	}
	if d, err := tx.Dept(ctx, orgID, id); err == nil {
		return d.ID
	}
	return 0
}

// advance 从当前步骤往后走，停在第一个需要别人处理的步骤；走完即通过。
// 审批人就是申请人的步骤自动通过；找不到审批人的交给所有者。
func (s *OrganizationService) advance(ctx context.Context, tx *pgrepo.OrgStore, org *pgrepo.OrgCore, inst *orgdomain.ApprovalInstance) error {
	deptID := payloadDept(ctx, tx, org.ID, inst.SubjectData)
	inst.Status, inst.PendingIDs = "pending", nil
	for inst.CurrentStep < len(inst.Steps) {
		ids, err := tx.ResolveApprovers(ctx, org.ID, inst.Steps[inst.CurrentStep], deptID)
		if err != nil {
			return err
		}
		if len(ids) == 0 && org.OwnerID != nil {
			ids = []int64{*org.OwnerID}
		}
		if !slices.Contains(ids, inst.RequesterID) {
			inst.PendingIDs = ids
			return tx.SaveApproval(ctx, inst)
		}
		inst.StepsResult = append(inst.StepsResult, orgdomain.StepResult{Step: inst.CurrentStep, ApproverID: inst.RequesterID, Action: "auto", Comment: "申请人即审批人", At: time.Now()})
		inst.CurrentStep++
	}
	inst.Status, inst.ExecuteStatus, inst.ExecuteError = "approved", "pending", ""
	return tx.SaveApproval(ctx, inst)
}

// afterAdvance 提交之后：通知下一步审批人，或执行已通过的动作
func (s *OrganizationService) afterAdvance(ctx context.Context, org *pgrepo.OrgCore, inst *orgdomain.ApprovalInstance) (*orgdomain.ApprovalInstance, error) {
	switch inst.Status {
	case "pending":
		s.notify(ctx, inst.PendingIDs, "org.approval.pending", "待审批", "「"+org.Name+"」"+inst.Summary, map[string]any{"orgId": org.UUID, "approvalId": inst.UUID})
	case "approved":
		s.executeApproval(ctx, inst.UUID)
	}
	return s.pg.Org().GetApproval(ctx, inst.UUID)
}

// executeApproval 执行已通过的审批。抢占、业务写入与完成标记在同一个事务里：
// 中途崩溃就等于没做过，不会执行两次。失败原因记在审批单上，可以重试。
func (s *OrganizationService) executeApproval(ctx context.Context, instanceUUID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	inst, err := s.pg.Org().GetApproval(ctx, instanceUUID)
	if err != nil {
		s.log.Error("读取待执行审批失败", zap.String("approvalId", instanceUUID), zap.Error(err))
		return
	}
	res, claimed, err := s.runApproval(ctx, inst)
	if err == nil && !claimed {
		return
	}
	event, title, text := "org.approval.approved", "审批已通过", inst.Summary+"，已生效"
	if err != nil {
		reason := s.failureText(err)
		if ferr := s.pg.Org().FinishExecution(ctx, inst.ID, reason); ferr != nil {
			s.log.Error("记录审批执行失败原因出错", zap.String("approvalId", instanceUUID), zap.Error(ferr))
		}
		event, title, text = "org.approval.failed", "审批已通过但未生效", inst.Summary+"："+reason
	} else {
		for _, fn := range res.after {
			fn()
		}
	}
	s.notify(ctx, []int64{inst.RequesterID}, event, title, text, map[string]any{"orgId": inst.OrgUUID, "approvalId": inst.UUID})
}

func (s *OrganizationService) runApproval(ctx context.Context, inst *orgdomain.ApprovalInstance) (res *actionResult, claimed bool, err error) {
	var p orgdomain.ApprovalPayload
	if err := json.Unmarshal(inst.SubjectData, &p); err != nil {
		return nil, false, err
	}
	org, err := s.pg.Org().CoreByID(ctx, inst.OrgID)
	if err != nil {
		return nil, false, err
	}
	requester, err := s.access.admin.AccessForAdmin(ctx, inst.RequesterID)
	if err != nil {
		return nil, false, err
	}
	sess, err := s.openCore(ctx, requester, org)
	if err != nil {
		return nil, false, err
	}
	sess.approved = true
	if err := sess.writable(orgdomain.PermOrgRead); err != nil {
		return nil, false, err
	}
	err = s.pg.OrgTx(ctx, org.ID, func(tx *pgrepo.OrgStore) error {
		ok, err := tx.ClaimExecution(ctx, inst.ID)
		if err != nil || !ok {
			return err
		}
		claimed = true
		if res, err = s.apply(ctx, tx, sess, p); err != nil {
			return err
		}
		res.entry.Summary += "（审批通过）"
		if err := tx.Log(ctx, org.ID, res.entry); err != nil {
			return err
		}
		return tx.FinishExecution(ctx, inst.ID, "")
	})
	return res, claimed, err
}

// Decide 处理一条待我审批的审批
func (s *OrganizationService) Decide(ctx context.Context, access *admindomain.AccessContext, instanceUUID, action, comment string) (*orgdomain.ApprovalInstance, error) {
	if access == nil {
		return nil, apperrors.New(40110, http.StatusUnauthorized, "管理员未认证")
	}
	if action != "approved" && action != "rejected" {
		return nil, apperrors.New(40000, http.StatusBadRequest, "审批结论取值无效")
	}
	if err := orgText(&comment, "意见", 500, action == "rejected", 40000); err != nil {
		return nil, err
	}
	return s.changeApproval(ctx, access, instanceUUID, func(tx *pgrepo.OrgStore, sess *orgSession, inst *orgdomain.ApprovalInstance) error {
		if !slices.Contains(inst.PendingIDs, access.AdminID) {
			return apperrors.New(40388, http.StatusForbidden, "这条审批当前不需要你处理")
		}
		inst.StepsResult = append(inst.StepsResult, orgdomain.StepResult{Step: inst.CurrentStep, ApproverID: access.AdminID, Action: action, Comment: comment, At: time.Now()})
		if action == "rejected" {
			inst.Status, inst.PendingIDs = "rejected", nil
			if err := tx.SaveApproval(ctx, inst); err != nil {
				return err
			}
		} else {
			inst.CurrentStep++
			if err := s.advance(ctx, tx, sess.org, inst); err != nil {
				return err
			}
		}
		return tx.Log(ctx, sess.org.ID, sess.log(orgdomain.ActApprovalDecide, "approval", inst.UUID, orgdomain.OptionLabel(orgdomain.ApprovalStatuses, action)+"："+inst.Summary))
	})
}

// changeApproval 在锁内改一条进行中的审批，提交后通知或执行
func (s *OrganizationService) changeApproval(ctx context.Context, access *admindomain.AccessContext, instanceUUID string, fn func(*pgrepo.OrgStore, *orgSession, *orgdomain.ApprovalInstance) error) (*orgdomain.ApprovalInstance, error) {
	inst, err := s.pg.Org().GetApproval(ctx, instanceUUID)
	if err != nil {
		return nil, err
	}
	org, err := s.pg.Org().CoreByID(ctx, inst.OrgID)
	if err != nil {
		return nil, err
	}
	sess, err := s.openCore(ctx, access, org)
	if err != nil {
		return nil, err
	}
	if org.Status == "archived" {
		return nil, sess.writable(orgdomain.PermApprovalManage)
	}
	err = s.pg.OrgTx(ctx, org.ID, func(tx *pgrepo.OrgStore) error {
		if inst, err = tx.GetApproval(ctx, instanceUUID); err != nil {
			return err
		}
		if inst.Status != "pending" {
			return apperrors.New(40943, http.StatusConflict, "这条审批已经结束")
		}
		return fn(tx, sess, inst)
	})
	if err != nil {
		return nil, err
	}
	if inst.Status == "rejected" {
		s.notify(ctx, []int64{inst.RequesterID}, "org.approval.rejected", "审批被驳回", inst.Summary, map[string]any{"orgId": org.UUID, "approvalId": inst.UUID})
	}
	return s.afterAdvance(ctx, org, inst)
}

// Withdraw 申请人撤回
func (s *OrganizationService) Withdraw(ctx context.Context, access *admindomain.AccessContext, instanceUUID string) (*orgdomain.ApprovalInstance, error) {
	return s.changeApproval(ctx, access, instanceUUID, func(tx *pgrepo.OrgStore, sess *orgSession, inst *orgdomain.ApprovalInstance) error {
		if inst.RequesterID != sess.actor() {
			return apperrors.New(40388, http.StatusForbidden, "只有申请人可以撤回")
		}
		inst.Status, inst.PendingIDs = "cancelled", nil
		if err := tx.SaveApproval(ctx, inst); err != nil {
			return err
		}
		return tx.Log(ctx, sess.org.ID, sess.log(orgdomain.ActApprovalDecide, "approval", inst.UUID, "撤回审批："+inst.Summary))
	})
}

// Reassign 把当前步骤转交给另一个人
func (s *OrganizationService) Reassign(ctx context.Context, access *admindomain.AccessContext, orgUUID, instanceUUID string, adminID int64, comment string) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermApprovalManage)
	if err != nil {
		return nil, err
	}
	if err := orgText(&comment, "说明", 500, false, 0); err != nil {
		return nil, err
	}
	if _, err := s.orgApproval(ctx, sess, instanceUUID); err != nil {
		return nil, err
	}
	return s.changeApproval(ctx, access, instanceUUID, func(tx *pgrepo.OrgStore, sess *orgSession, inst *orgdomain.ApprovalInstance) error {
		if adminID == inst.RequesterID {
			return apperrors.New(40000, http.StatusBadRequest, "不能转交给申请人本人")
		}
		if adminID != sess.actor() || !sess.can.IsPlatform { // 平台管理员可以转给自己，其余只能转给在职成员
			if err := tx.AssertMembers(ctx, sess.org.ID, []int64{adminID}); err != nil {
				return err
			}
		}
		names, err := tx.AdminNames(ctx, []int64{adminID})
		if err != nil {
			return err
		}
		inst.Steps = slices.Clone(inst.Steps)
		inst.Steps[inst.CurrentStep] = orgdomain.ApprovalStep{Name: inst.Steps[inst.CurrentStep].Name, ApproverType: orgdomain.ApproverAdmin, ApproverID: adminID, ApproverName: names[adminID]}
		inst.StepsResult = append(inst.StepsResult, orgdomain.StepResult{Step: inst.CurrentStep, ApproverID: sess.actor(), Action: "reassigned", Comment: comment, At: time.Now()})
		inst.PendingIDs = []int64{adminID}
		if err := tx.SaveApproval(ctx, inst); err != nil {
			return err
		}
		return tx.Log(ctx, sess.org.ID, sess.log(orgdomain.ActApprovalAssign, "approval", inst.UUID, "审批转交给 "+names[adminID]+"："+inst.Summary))
	})
}

// RetryApproval 重新执行通过了但没生效的审批
func (s *OrganizationService) RetryApproval(ctx context.Context, access *admindomain.AccessContext, orgUUID, instanceUUID string) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermApprovalManage)
	if err != nil {
		return nil, err
	}
	inst, err := s.orgApproval(ctx, sess, instanceUUID)
	if err != nil {
		return nil, err
	}
	if inst.Status != "approved" || inst.ExecuteStatus != "failed" {
		return nil, apperrors.New(40943, http.StatusConflict, "只有执行失败的审批可以重试")
	}
	if err := s.pg.Org().Log(ctx, sess.org.ID, sess.log(orgdomain.ActApprovalExecute, "approval", inst.UUID, "重新执行："+inst.Summary)); err != nil {
		return nil, err
	}
	s.executeApproval(ctx, instanceUUID)
	return s.pg.Org().GetApproval(ctx, instanceUUID)
}

func (s *OrganizationService) orgApproval(ctx context.Context, sess *orgSession, instanceUUID string) (*orgdomain.ApprovalInstance, error) {
	inst, err := s.pg.Org().GetApproval(ctx, instanceUUID)
	if err != nil {
		return nil, err
	}
	if inst.OrgID != sess.org.ID {
		return nil, apperrors.New(40481, http.StatusNotFound, "审批不存在")
	}
	return inst, nil
}

// ListApprovals 组织内的审批
func (s *OrganizationService) ListApprovals(ctx context.Context, access *admindomain.AccessContext, orgUUID string, q orgdomain.ApprovalQuery) (*orgdomain.Page[orgdomain.ApprovalInstance], error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermApprovalRead)
	if err != nil {
		return nil, err
	}
	q.OrgID = sess.org.ID
	return s.pg.Org().ListApprovals(ctx, q)
}

// GetApproval 审批详情：能看审批的人、申请人与经手过的审批人
func (s *OrganizationService) GetApproval(ctx context.Context, access *admindomain.AccessContext, orgUUID, instanceUUID string) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.open(ctx, access, orgUUID)
	if err != nil {
		return nil, err
	}
	inst, err := s.orgApproval(ctx, sess, instanceUUID)
	if err != nil {
		return nil, err
	}
	involved := inst.RequesterID == access.AdminID || slices.Contains(inst.PendingIDs, access.AdminID) ||
		slices.ContainsFunc(inst.StepsResult, func(r orgdomain.StepResult) bool { return r.ApproverID == access.AdminID })
	if !involved && !sess.can.Can(orgdomain.PermApprovalRead) {
		return nil, denyOrg(sess.can, orgdomain.PermApprovalRead)
	}
	return inst, nil
}

// MyApprovals 与我相关的审批，跨组织
func (s *OrganizationService) MyApprovals(ctx context.Context, access *admindomain.AccessContext, q orgdomain.ApprovalQuery) (*orgdomain.Page[orgdomain.ApprovalInstance], error) {
	q.OrgID, q.AdminID = 0, access.AdminID
	return s.pg.Org().ListApprovals(ctx, q)
}
