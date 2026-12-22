package service

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
)

// ── 岗位 ──

// ListPositions 岗位列表
func (s *OrganizationService) ListPositions(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.Position, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermPositionRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListPositions(ctx, sess.org.ID)
}

// CreatePosition 新建岗位
func (s *OrganizationService) CreatePosition(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.CreatePositionInput) (*orgdomain.Position, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermPositionWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgText(&in.Name, "岗位名称", 64, true, 40068), orgText(&in.Description, "岗位说明", 500, false, 0), checkLevel(in.Level)); err != nil {
		return nil, err
	}
	var id string
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		var err error
		id, err = tx.CreatePosition(ctx, sess.org.ID, in)
		return sess.log(orgdomain.ActPositionCreate, "position", id, "新建岗位「"+in.Name+"」"), err
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetPosition(ctx, sess.org.ID, id)
}

func checkLevel(level int) error {
	if level < 0 || level > 999 {
		return apperrors.New(40068, http.StatusBadRequest, "岗位级别为 0 到 999")
	}
	return nil
}

// UpdatePosition 修改岗位
func (s *OrganizationService) UpdatePosition(ctx context.Context, access *admindomain.AccessContext, orgUUID, posUUID string, in orgdomain.UpdatePositionInput) (*orgdomain.Position, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermPositionWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgTextPtr(in.Name, "岗位名称", 64, true, 40068), orgTextPtr(in.Description, "岗位说明", 500, false, 0)); err != nil {
		return nil, err
	}
	if in.Level != nil {
		if err := checkLevel(*in.Level); err != nil {
			return nil, err
		}
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		p, err := tx.GetPosition(ctx, sess.org.ID, posUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActPositionUpdate, "position", p.UUID, "修改岗位「"+p.Name+"」"), tx.UpdatePosition(ctx, p.ID, in)
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetPosition(ctx, sess.org.ID, posUUID)
}

// DeletePosition 删除岗位，持有者的岗位随之清空
func (s *OrganizationService) DeletePosition(ctx context.Context, access *admindomain.AccessContext, orgUUID, posUUID string) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermPositionWrite)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		p, err := tx.GetPosition(ctx, sess.org.ID, posUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActPositionDelete, "position", p.UUID, "删除岗位「"+p.Name+"」"), tx.DeletePosition(ctx, p.ID)
	})
}

// ── 角色 ──

// ListRoles 自定义角色与内置角色人数
func (s *OrganizationService) ListRoles(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.Role, map[string]int, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermRoleRead)
	if err != nil {
		return nil, nil, err
	}
	roles, err := s.pg.Org().ListRoles(ctx, sess.org.ID)
	if err != nil {
		return nil, nil, err
	}
	counts, err := s.pg.Org().BuiltinRoleCounts(ctx, sess.org.ID)
	return roles, counts, err
}

func rolePermissions(access *orgdomain.Access, permissions []string) ([]string, error) {
	valid, unknown := orgdomain.NormalizePermissions(permissions)
	if len(unknown) > 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "权限点不存在："+strings.Join(unknown, "、"))
	}
	if len(valid) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请至少选择一项权限")
	}
	return valid, checkWithin(access, valid)
}

// CreateRole 新建自定义角色
func (s *OrganizationService) CreateRole(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.CreateRoleInput) (*orgdomain.Role, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermRoleWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgText(&in.Name, "角色名称", 64, true, 40069), orgText(&in.Description, "角色说明", 500, false, 0)); err != nil {
		return nil, err
	}
	if in.Permissions, err = rolePermissions(sess.can, in.Permissions); err != nil {
		return nil, err
	}
	var id string
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		var err error
		id, err = tx.CreateRole(ctx, sess.org.ID, in, sess.actor())
		return sess.log(orgdomain.ActRoleCreate, "role", id, "新建角色「"+in.Name+"」"), err
	}); err != nil {
		return nil, err
	}
	s.syncRoles(ctx, sess.org.ID)
	return s.pg.Org().GetRole(ctx, sess.org.ID, id)
}

// UpdateRole 修改自定义角色。改动后的权限与原有权限都不得超出自己，
// 否则既能给自己人加权，也能把上级配好的角色改残。
func (s *OrganizationService) UpdateRole(ctx context.Context, access *admindomain.AccessContext, orgUUID, roleUUID string, in orgdomain.UpdateRoleInput) (*orgdomain.Role, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermRoleWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgTextPtr(in.Name, "角色名称", 64, true, 40069), orgTextPtr(in.Description, "角色说明", 500, false, 0)); err != nil {
		return nil, err
	}
	if in.Permissions != nil {
		valid, err := rolePermissions(sess.can, *in.Permissions)
		if err != nil {
			return nil, err
		}
		in.Permissions = &valid
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		role, err := tx.GetRole(ctx, sess.org.ID, roleUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		if err := checkWithin(sess.can, role.Permissions); err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActRoleUpdate, "role", role.UUID, "修改角色「"+role.Name+"」"), tx.UpdateRole(ctx, role.ID, in)
	}); err != nil {
		return nil, err
	}
	s.syncRoles(ctx, sess.org.ID)
	return s.pg.Org().GetRole(ctx, sess.org.ID, roleUUID)
}

// DeleteRole 删除自定义角色，授予一并收回
func (s *OrganizationService) DeleteRole(ctx context.Context, access *admindomain.AccessContext, orgUUID, roleUUID string) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermRoleWrite)
	if err != nil {
		return err
	}
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		role, err := tx.GetRole(ctx, sess.org.ID, roleUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		if err := checkWithin(sess.can, role.Permissions); err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActRoleDelete, "role", role.UUID, "删除角色「"+role.Name+"」"), tx.DeleteRole(ctx, role.ID)
	}); err != nil {
		return err
	}
	s.syncRoles(ctx, sess.org.ID)
	return nil
}

// RoleGrants 角色的授予名单
func (s *OrganizationService) RoleGrants(ctx context.Context, access *admindomain.AccessContext, orgUUID, roleUUID string) ([]orgdomain.RoleGrant, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermRoleRead)
	if err != nil {
		return nil, err
	}
	role, err := s.pg.Org().GetRole(ctx, sess.org.ID, roleUUID)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListRoleGrants(ctx, role.ID)
}

// GrantRole 授予自定义角色，可限定部门
func (s *OrganizationService) GrantRole(ctx context.Context, access *admindomain.AccessContext, orgUUID, roleUUID string, in orgdomain.GrantRoleInput) (int, *orgdomain.ApprovalInstance, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermRoleGrant)
	if err != nil {
		return 0, nil, err
	}
	in.AdminIDs = uniqueIDs(in.AdminIDs)
	if len(in.AdminIDs) > orgMaxBatchPeople {
		return 0, nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("一次最多授予 %d 人", orgMaxBatchPeople))
	}
	role, err := s.pg.Org().GetRole(ctx, sess.org.ID, roleUUID)
	if err != nil {
		return 0, nil, err
	}
	inst, res, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerRoleChange, permission: orgdomain.PermRoleGrant,
		summary: fmt.Sprintf("授予 %d 人角色「%s」", len(in.AdminIDs), role.Name),
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionGrantRole, RoleUUID: role.UUID, Grant: &in}})
	if err != nil || inst != nil {
		return 0, inst, err
	}
	return res.granted, nil, nil
}

// RevokeRole 收回授予。scope 空 = 全部，org = 只收全组织那条，其余为部门 UUID
func (s *OrganizationService) RevokeRole(ctx context.Context, access *admindomain.AccessContext, orgUUID, roleUUID string, adminID int64, scope string) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermRoleGrant)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		role, err := tx.GetRole(ctx, sess.org.ID, roleUUID)
		if err != nil {
			return none, err
		}
		if err := checkWithin(sess.can, role.Permissions); err != nil {
			return none, err
		}
		var deptID *int64
		if scope != "" && scope != "org" {
			d, err := tx.Dept(ctx, sess.org.ID, scope)
			if err != nil {
				return none, err
			}
			deptID = &d.ID
		}
		names, err := tx.AdminNames(ctx, []int64{adminID})
		if err != nil {
			return none, err
		}
		return sess.log(orgdomain.ActRoleRevoke, "role", role.UUID, "收回 "+names[adminID]+" 的角色「"+role.Name+"」"), tx.RevokeRole(ctx, role.ID, adminID, scope == "", deptID)
	})
}

// BindApp 绑定应用
func (s *OrganizationService) BindApp(ctx context.Context, access *admindomain.AccessContext, orgUUID string, appID int64, owned bool) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermAppBind)
	if err != nil {
		return nil, err
	}
	name, err := s.pg.Org().AppName(ctx, appID)
	if err != nil {
		return nil, err
	}
	inst, _, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerAppBind, permission: orgdomain.PermAppBind, summary: "绑定应用「" + name + "」",
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionBindApp, AppID: appID, Owned: owned}})
	return inst, err
}

// ── 协作组 ──

// ListCollabGroups 跨部门协作组
func (s *OrganizationService) ListCollabGroups(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.CollaborationGroup, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermCollabRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListCollabGroups(ctx, sess.org.ID)
}

// SaveCollabGroup 新建（groupUUID 为空）或修改协作组
func (s *OrganizationService) SaveCollabGroup(ctx context.Context, access *admindomain.AccessContext, orgUUID, groupUUID string, in orgdomain.CollabGroupInput) (*orgdomain.CollaborationGroup, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermCollabWrite)
	if err != nil {
		return nil, err
	}
	if err := firstErr(orgText(&in.Name, "协作组名称", 64, true, 40000), orgText(&in.Description, "说明", 500, false, 0)); err != nil {
		return nil, err
	}
	valid, unknown := orgdomain.NormalizePermissions(in.Permissions)
	if len(unknown) > 0 || slices.ContainsFunc(valid, func(p string) bool { return !orgdomain.IsScopable(p) }) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "协作组只能包含部门与成员类权限")
	}
	if len(valid) == 0 {
		return nil, apperrors.New(40000, http.StatusBadRequest, "请至少选择一项权限")
	}
	if err := checkWithin(sess.can, valid); err != nil {
		return nil, err
	}
	in.Permissions = valid
	var id string
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		var groupID int64
		if groupUUID != "" {
			group, err := tx.GetCollabGroup(ctx, sess.org.ID, groupUUID)
			if err != nil {
				return none, err
			}
			if err := checkWithin(sess.can, group.Permissions); err != nil {
				return none, err
			}
			groupID = group.ID
		}
		depts, err := tx.Depts(ctx, sess.org.ID, in.DeptUUIDs)
		if err != nil {
			return none, err
		}
		if len(depts) < 2 {
			return none, apperrors.New(40000, http.StatusBadRequest, "协作组至少包含 2 个部门")
		}
		ids := make([]int64, 0, len(depts))
		for _, d := range depts {
			ids = append(ids, d.ID)
		}
		id, err = tx.SaveCollabGroup(ctx, sess.org.ID, groupID, in, ids)
		return sess.log(orgdomain.ActCollabSave, "collab", id, "保存协作组「"+in.Name+"」"), err
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetCollabGroup(ctx, sess.org.ID, id)
}

// DeleteCollabGroup 删除协作组
func (s *OrganizationService) DeleteCollabGroup(ctx context.Context, access *admindomain.AccessContext, orgUUID, groupUUID string) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermCollabWrite)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		group, err := tx.GetCollabGroup(ctx, sess.org.ID, groupUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActCollabDelete, "collab", group.UUID, "删除协作组「"+group.Name+"」"), tx.DeleteCollabGroup(ctx, group.ID)
	})
}

// ── 审批流程 ──

// ListChains 审批流程
func (s *OrganizationService) ListChains(ctx context.Context, access *admindomain.AccessContext, orgUUID string) ([]orgdomain.ApprovalChain, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermApprovalRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListChains(ctx, sess.org.ID)
}

// checkSteps 校验步骤，并只留下该类型用得到的字段
func checkSteps(ctx context.Context, tx *pgrepo.OrgStore, orgID int64, steps []orgdomain.ApprovalStep) ([]orgdomain.ApprovalStep, error) {
	if len(steps) == 0 || len(steps) > orgdomain.MaxApprovalSteps {
		return nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("审批流程需要 1 到 %d 个步骤", orgdomain.MaxApprovalSteps))
	}
	out := make([]orgdomain.ApprovalStep, 0, len(steps))
	for i, step := range steps {
		bad := func(message string) error {
			return apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("第 %d 步：%s", i+1, message))
		}
		name := strings.TrimSpace(step.Name)
		if err := orgText(&name, "步骤名称", 64, false, 0); err != nil {
			return nil, err
		}
		clean := orgdomain.ApprovalStep{Name: name, ApproverType: step.ApproverType}
		switch step.ApproverType {
		case orgdomain.ApproverLeader:
		case orgdomain.ApproverPosition:
			if _, err := tx.PositionID(ctx, orgID, step.PositionUUID); err != nil {
				return nil, err
			}
			clean.PositionUUID = step.PositionUUID
		case orgdomain.ApproverAdmin:
			if step.ApproverID <= 0 {
				return nil, bad("请选择审批人")
			}
			if err := tx.AssertMembers(ctx, orgID, []int64{step.ApproverID}); err != nil {
				return nil, err
			}
			clean.ApproverID = step.ApproverID
		case orgdomain.ApproverOrgRole:
			if !orgdomain.IsValidRole(step.ApproverRole) || step.ApproverRole == orgdomain.RoleViewer {
				return nil, bad("请选择审批角色")
			}
			clean.ApproverRole = step.ApproverRole
		default:
			return nil, bad("审批人类型取值无效")
		}
		out = append(out, clean)
	}
	return out, nil
}

// CreateChain 新建审批流程，同一场景只能有一条启用
func (s *OrganizationService) CreateChain(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.ApprovalChainInput) (*orgdomain.ApprovalChain, error) {
	if !orgdomain.HasOption(orgdomain.ApprovalTriggers, in.TriggerType) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "审批场景取值无效")
	}
	active := in.IsActive == nil || *in.IsActive
	return s.saveChain(ctx, access, orgUUID, "", func(c *orgdomain.ApprovalChain) {
		c.Name, c.TriggerType, c.Steps, c.IsActive = in.Name, in.TriggerType, in.Steps, active
	})
}

// UpdateChain 修改审批流程。进行中的审批按发起时的步骤走，不受影响
func (s *OrganizationService) UpdateChain(ctx context.Context, access *admindomain.AccessContext, orgUUID, chainUUID string, in orgdomain.UpdateApprovalChainInput) (*orgdomain.ApprovalChain, error) {
	return s.saveChain(ctx, access, orgUUID, chainUUID, func(c *orgdomain.ApprovalChain) {
		if in.Name != nil {
			c.Name = *in.Name
		}
		if in.Steps != nil {
			c.Steps = *in.Steps
		}
		if in.IsActive != nil {
			c.IsActive = *in.IsActive
		}
	})
}

func (s *OrganizationService) saveChain(ctx context.Context, access *admindomain.AccessContext, orgUUID, chainUUID string, edit func(*orgdomain.ApprovalChain)) (*orgdomain.ApprovalChain, error) {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermApprovalManage)
	if err != nil {
		return nil, err
	}
	var id string
	if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		chain := &orgdomain.ApprovalChain{}
		if chainUUID != "" {
			var err error
			if chain, err = tx.GetChain(ctx, sess.org.ID, chainUUID); err != nil {
				return none, err
			}
		}
		edit(chain)
		if err := orgText(&chain.Name, "流程名称", 64, true, 40000); err != nil {
			return none, err
		}
		if chain.IsActive || chainUUID == "" { // 停用一条步骤已失效的流程不该被校验挡住
			if chain.Steps, err = checkSteps(ctx, tx, sess.org.ID, chain.Steps); err != nil {
				return none, err
			}
		}
		var err error
		id, err = tx.SaveChain(ctx, sess.org.ID, chain.ID, chain.Name, chain.TriggerType, chain.Steps, chain.IsActive)
		return sess.log(orgdomain.ActChainSave, "approval_chain", id, "保存审批流程「"+chain.Name+"」"), err
	}); err != nil {
		return nil, err
	}
	return s.pg.Org().GetChain(ctx, sess.org.ID, id)
}

// DeleteChain 删除审批流程，进行中的审批继续走完
func (s *OrganizationService) DeleteChain(ctx context.Context, access *admindomain.AccessContext, orgUUID, chainUUID string) error {
	sess, err := s.writeWide(ctx, access, orgUUID, orgdomain.PermApprovalManage)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		chain, err := tx.GetChain(ctx, sess.org.ID, chainUUID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActChainDelete, "approval_chain", chain.UUID, "删除审批流程「"+chain.Name+"」"), tx.DeleteChain(ctx, chain.ID)
	})
}
