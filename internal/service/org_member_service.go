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

// ── 部门的写操作（可能要审批） ──

// CreateDepartment 新建部门
func (s *OrganizationService) CreateDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.CreateDeptInput) (*orgdomain.Department, *orgdomain.ApprovalInstance, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermDeptWrite)
	if err != nil {
		return nil, nil, err
	}
	inst, res, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerDeptCreate, permission: orgdomain.PermDeptWrite,
		summary: "新建部门「" + strings.TrimSpace(in.Name) + "」", payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionCreateDept, CreateDept: &in}})
	if err != nil || inst != nil {
		return nil, inst, err
	}
	d, err := s.pg.Org().Dept(ctx, sess.org.ID, res.deptUUID)
	if err != nil {
		return nil, nil, err
	}
	dept, err := s.pg.Org().GetDepartment(ctx, sess.org.ID, d.ID)
	return dept, nil, err
}

// CreateDepartments 按大纲批量新建
func (s *OrganizationService) CreateDepartments(ctx context.Context, access *admindomain.AccessContext, orgUUID, parentUUID string, items []orgdomain.DeptOutline) (int, *orgdomain.ApprovalInstance, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermDeptWrite)
	if err != nil {
		return 0, nil, err
	}
	inst, res, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerDeptCreate, permission: orgdomain.PermDeptWrite,
		summary: fmt.Sprintf("批量新建 %d 个部门", orgdomain.CountOutline(items)),
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionBatchDept, ParentUUID: parentUUID, Outline: items}})
	if err != nil || inst != nil {
		return 0, inst, err
	}
	return res.created, nil, nil
}

// DeleteDepartment 删除部门
func (s *OrganizationService) DeleteDepartment(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID, strategy string) (*orgdomain.ApprovalInstance, error) {
	if strategy == "" {
		strategy = string(orgdomain.DeleteRestrict)
	}
	if err := checkOption(orgdomain.DeleteStrategies, strategy, 40000, "删除方式取值无效"); err != nil {
		return nil, err
	}
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermDeptDelete)
	if err != nil {
		return nil, err
	}
	inst, _, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerDeptDelete, permission: orgdomain.PermDeptDelete, summary: "删除部门「" + d.Name + "」",
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionDeleteDept, DeptUUID: d.UUID, Strategy: strategy}})
	return inst, err
}

// ── 部门成员 ──

// DepartmentMembers 部门直属成员
func (s *OrganizationService) DepartmentMembers(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string) ([]orgdomain.DepartmentMember, error) {
	_, d, err := s.readDept(ctx, access, orgUUID, deptUUID, orgdomain.PermMemberRead)
	if err != nil {
		return nil, err
	}
	return s.pg.Org().ListDepartmentMembers(ctx, d.ID)
}

// AddDepartmentMembers 把组织成员加进部门，逐人给出结果
func (s *OrganizationService) AddDepartmentMembers(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string, adminIDs []int64) (*orgdomain.BatchResult, error) {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermMemberWrite)
	if err != nil {
		return nil, err
	}
	return s.eachMember(sess, adminIDs, func(id int64) (bool, error) {
		return false, s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
			m, err := tx.GetMember(ctx, sess.org.ID, id)
			if err != nil {
				return pgrepo.OrgActivity{}, err
			}
			if m.Status != "active" {
				return pgrepo.OrgActivity{}, apperrors.New(40048, http.StatusBadRequest, m.DisplayName+" 不是在职成员")
			}
			return sess.log(orgdomain.ActMemberDept, "member", fmt.Sprint(id), m.DisplayName+" 加入「"+d.Name+"」"), tx.AddToDepts(ctx, sess.org.ID, []int64{id}, []int64{d.ID})
		})
	})
}

// UpdateDepartmentMember 部门内的任职信息
func (s *OrganizationService) UpdateDepartmentMember(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string, adminID int64, in orgdomain.SetDeptMemberInput) error {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermMemberWrite)
	if err != nil {
		return err
	}
	if err := orgTextPtr(in.JobTitle, "职务", 64, false, 0); err != nil {
		return err
	}
	if (in.IsLeader != nil && *in.IsLeader) || (in.DelegateTo != nil && *in.DelegateTo > 0) {
		if err := sess.checkAppoint(d.ID); err != nil {
			return err
		}
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		names, err := tx.AdminNames(ctx, []int64{adminID})
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		return sess.log(orgdomain.ActMemberDept, "member", fmt.Sprint(adminID), "调整 "+names[adminID]+" 在「"+d.Name+"」的任职"), tx.SetDepartmentMember(ctx, sess.org.ID, d.ID, adminID, in)
	})
}

// RemoveDepartmentMember 移出部门，仍留在组织
func (s *OrganizationService) RemoveDepartmentMember(ctx context.Context, access *admindomain.AccessContext, orgUUID, deptUUID string, adminID int64) error {
	sess, d, err := s.writeDept(ctx, access, orgUUID, deptUUID, orgdomain.PermMemberWrite)
	if err != nil {
		return err
	}
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		m, err := tx.GetMember(ctx, sess.org.ID, adminID)
		if err != nil {
			return pgrepo.OrgActivity{}, err
		}
		if !slices.Contains(memberDeptIDs(m), d.ID) {
			return pgrepo.OrgActivity{}, apperrors.New(40474, http.StatusNotFound, "成员不在该部门")
		}
		return sess.log(orgdomain.ActMemberDept, "member", fmt.Sprint(adminID), m.DisplayName+" 移出「"+d.Name+"」"), tx.RemoveFromDepts(ctx, sess.org.ID, adminID, []int64{d.ID})
	})
}

// ── 组织成员 ──

// ListMembers 成员列表，只含调用者看得到的人
func (s *OrganizationService) ListMembers(ctx context.Context, access *admindomain.AccessContext, orgUUID string, q orgdomain.MemberListQuery) (*orgdomain.Page[orgdomain.Member], error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermMemberRead)
	if err != nil {
		return nil, err
	}
	q.DeptScope, q.ViewerID = sess.can.DeptFilter(orgdomain.PermMemberRead), access.AdminID
	return s.pg.Org().ListMembers(ctx, sess.org.ID, q)
}

// member 取一个看得到的成员
func (s *OrganizationService) member(ctx context.Context, sess *orgSession, adminID int64) (*orgdomain.Member, error) {
	m, err := s.pg.Org().GetMember(ctx, sess.org.ID, adminID)
	if err != nil {
		return nil, err
	}
	if adminID != sess.actor() && !sess.can.CanAnyDept(orgdomain.PermMemberRead, memberDeptIDs(m)) {
		return nil, apperrors.New(40474, http.StatusNotFound, "成员不存在")
	}
	return m, nil
}

// GetMember 成员档案
func (s *OrganizationService) GetMember(ctx context.Context, access *admindomain.AccessContext, orgUUID string, adminID int64) (*orgdomain.Member, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermMemberRead)
	if err != nil {
		return nil, err
	}
	return s.member(ctx, sess, adminID)
}

// MemberAccess 某个成员在组织里的有效权限与来源
func (s *OrganizationService) MemberAccess(ctx context.Context, access *admindomain.AccessContext, orgUUID string, adminID int64) (*orgdomain.MemberAccess, error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermRoleRead)
	if err != nil {
		return nil, err
	}
	m, err := s.member(ctx, sess, adminID)
	if err != nil {
		return nil, err
	}
	target, err := s.access.Explain(ctx, sess.org, adminID)
	if err != nil {
		return nil, err
	}
	return &orgdomain.MemberAccess{Member: m, Access: target, Items: orgdomain.ExplainAccess(target)}, nil
}

// AssignableAdmins 可以加进来的平台管理员
func (s *OrganizationService) AssignableAdmins(ctx context.Context, access *admindomain.AccessContext, orgUUID, keyword string, excludeExisting bool, limit int) ([]orgdomain.Member, error) {
	sess, err := s.open(ctx, access, orgUUID)
	if err != nil {
		return nil, err
	}
	if !sess.can.Can(orgdomain.PermMemberWrite) && !sess.can.Can(orgdomain.PermMemberInvite) {
		return nil, denyOrg(sess.can, orgdomain.PermMemberInvite)
	}
	return s.pg.Org().SearchAssignable(ctx, sess.org.ID, keyword, excludeExisting, limit)
}

func (s *OrganizationService) submitAdd(ctx context.Context, sess *orgSession, in orgdomain.AddMemberInput, name string) (*orgdomain.ApprovalInstance, error) {
	inst, _, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerMemberJoin, permission: orgdomain.PermMemberWrite, summary: name + " 加入组织",
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionAddMember, AddMember: &in}})
	return inst, err
}

func (s *OrganizationService) submitRemove(ctx context.Context, sess *orgSession, adminID int64, name string, self bool) (*orgdomain.ApprovalInstance, error) {
	summary := "移出成员 " + name
	if self {
		summary = name + " 退出组织"
	}
	inst, _, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerMemberLeave, permission: orgdomain.PermMemberRemove, summary: summary,
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionRemoveMember, AdminID: adminID, SelfService: self}})
	return inst, err
}

func (s *OrganizationService) submitRole(ctx context.Context, sess *orgSession, adminID int64, name, role string) (*orgdomain.ApprovalInstance, error) {
	inst, _, err := s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerRoleChange, permission: orgdomain.PermMemberRole, summary: name + " 的角色改为" + orgdomain.RoleName(role),
		payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionMemberRole, AdminID: adminID, OrgRole: role}})
	return inst, err
}

func (s *OrganizationService) adminName(ctx context.Context, adminID int64) (string, error) {
	names, err := s.pg.Org().AdminNames(ctx, []int64{adminID})
	if err == nil && names[adminID] == "" {
		err = apperrors.New(40450, http.StatusNotFound, "管理员不存在")
	}
	return names[adminID], err
}

// AddMember 直接加人
func (s *OrganizationService) AddMember(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.AddMemberInput) (*orgdomain.Member, *orgdomain.ApprovalInstance, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermMemberWrite)
	if err != nil {
		return nil, nil, err
	}
	name, err := s.adminName(ctx, in.AdminID)
	if err != nil {
		return nil, nil, err
	}
	inst, err := s.submitAdd(ctx, sess, in, name)
	if err != nil || inst != nil {
		return nil, inst, err
	}
	m, err := s.pg.Org().GetMember(ctx, sess.org.ID, in.AdminID)
	return m, nil, err
}

// UpdateMember 改档案、状态与主部门立即生效；改角色单独判定，可能进入审批
func (s *OrganizationService) UpdateMember(ctx context.Context, access *admindomain.AccessContext, orgUUID string, adminID int64, in orgdomain.UpdateMemberInput) (*orgdomain.Member, *orgdomain.ApprovalInstance, error) {
	permission := orgdomain.PermMemberWrite
	profile := in.Title != nil || in.Status != nil || in.PrimaryDept != nil
	if !profile {
		permission = orgdomain.PermMemberRole
	}
	sess, err := s.write(ctx, access, orgUUID, permission)
	if err != nil {
		return nil, nil, err
	}
	if err := orgTextPtr(in.Title, "职位", 64, false, 0); err != nil {
		return nil, nil, err
	}
	m, err := s.member(ctx, sess, adminID)
	if err != nil {
		return nil, nil, err
	}
	roleChanged := in.OrgRole != nil && *in.OrgRole != m.OrgRole
	if roleChanged { // 先判角色：判不过时档案也不该只改一半
		if err := firstErr(checkAssignRole(sess.can, *in.OrgRole), s.manageMember(sess, orgdomain.PermMemberRole, m)); err != nil {
			return nil, nil, err
		}
	}
	if profile {
		if err := s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) { return s.updateProfile(ctx, tx, sess, m, in) }); err != nil {
			return nil, nil, err
		}
	}
	var inst *orgdomain.ApprovalInstance
	if roleChanged {
		if inst, err = s.submitRole(ctx, sess, adminID, m.DisplayName, *in.OrgRole); err != nil {
			return nil, nil, err
		}
	}
	m, err = s.pg.Org().GetMember(ctx, sess.org.ID, adminID)
	return m, inst, err
}

func (s *OrganizationService) updateProfile(ctx context.Context, tx *pgrepo.OrgStore, sess *orgSession, m *orgdomain.Member, in orgdomain.UpdateMemberInput) (pgrepo.OrgActivity, error) {
	none := pgrepo.OrgActivity{}
	if !sess.can.CanAnyDept(orgdomain.PermMemberWrite, memberDeptIDs(m)) {
		return none, apperrors.New(40391, http.StatusForbidden, m.DisplayName+" 不在你的管理范围内")
	}
	summary := "修改 " + m.DisplayName + " 的成员档案"
	if in.Status != nil && *in.Status != m.Status {
		if *in.Status != "active" && *in.Status != "suspended" {
			return none, apperrors.New(40064, http.StatusBadRequest, "成员状态只能是在职或停用")
		}
		if err := s.manageMember(sess, orgdomain.PermMemberWrite, m); err != nil {
			return none, err
		}
		summary = m.DisplayName + " 的状态改为" + orgdomain.OptionLabel(orgdomain.MemberStatuses, *in.Status)
	}
	if in.PrimaryDept != nil && *in.PrimaryDept != "" {
		d, err := tx.Dept(ctx, sess.org.ID, *in.PrimaryDept)
		if err != nil {
			return none, err
		}
		if err := tx.SetPrimaryDept(ctx, sess.org.ID, m.AdminID, d.ID); err != nil {
			return none, err
		}
	}
	return sess.log(orgdomain.ActMemberUpdate, "member", fmt.Sprint(m.AdminID), summary), tx.UpdateMember(ctx, sess.org.ID, m.AdminID, in.Title, in.Status)
}

// RemoveMember 移出组织
func (s *OrganizationService) RemoveMember(ctx context.Context, access *admindomain.AccessContext, orgUUID string, adminID int64) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermMemberRemove)
	if err != nil {
		return nil, err
	}
	m, err := s.member(ctx, sess, adminID)
	if err != nil {
		return nil, err
	}
	return s.submitRemove(ctx, sess, adminID, m.DisplayName, false)
}

// Leave 自己退出组织
func (s *OrganizationService) Leave(ctx context.Context, access *admindomain.AccessContext, orgUUID string) (*orgdomain.ApprovalInstance, error) {
	sess, err := s.open(ctx, access, orgUUID)
	if err != nil {
		return nil, err
	}
	if key := access.MCPKey; key != nil && len(keyAllowed(access, []string{orgdomain.PermMemberRemove})) == 0 {
		return nil, apperrors.New(40164, http.StatusForbidden, "MCP 密钥「"+key.Name+"」的权限范围不包含「"+orgdomain.PermMemberRemove+"」")
	}
	if !sess.can.IsMember() {
		return nil, apperrors.New(40394, http.StatusForbidden, "你不是该组织的成员")
	}
	if sess.org.Status == "archived" {
		return nil, sess.writable(orgdomain.PermOrgRead)
	}
	name, err := s.adminName(ctx, access.AdminID)
	if err != nil {
		return nil, err
	}
	return s.submitRemove(ctx, sess, access.AdminID, name, true)
}

// SetMemberDepartments 调整部门归属：只能加进、移出自己范围内的部门
func (s *OrganizationService) SetMemberDepartments(ctx context.Context, access *admindomain.AccessContext, orgUUID string, adminID int64, in orgdomain.AssignDeptInput) (*orgdomain.Member, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermMemberWrite)
	if err != nil {
		return nil, err
	}
	if err := s.assignDepts(ctx, sess, adminID, in); err != nil {
		return nil, err
	}
	return s.pg.Org().GetMember(ctx, sess.org.ID, adminID)
}

func (s *OrganizationService) assignDepts(ctx context.Context, sess *orgSession, adminID int64, in orgdomain.AssignDeptInput) error {
	return s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		m, err := tx.GetMember(ctx, sess.org.ID, adminID)
		if err != nil {
			return none, err
		}
		depts, err := tx.Depts(ctx, sess.org.ID, in.DeptUUIDs)
		if err != nil {
			return none, err
		}
		current := memberDeptIDs(m)
		var add, remove, want []int64
		for i := range depts {
			want = append(want, depts[i].ID)
			if slices.Contains(current, depts[i].ID) {
				continue
			}
			if err := sess.dept(orgdomain.PermMemberWrite, &depts[i]); err != nil {
				return none, err
			}
			add = append(add, depts[i].ID)
		}
		if in.Replace {
			for _, d := range m.Departments {
				if slices.Contains(want, d.ID) {
					continue
				}
				if !sess.can.CanDept(orgdomain.PermMemberWrite, d.ID) {
					return none, apperrors.New(40391, http.StatusForbidden, "「"+d.Name+"」不在你的管理范围内，不能移出")
				}
				remove = append(remove, d.ID)
			}
		}
		if len(add) > 0 && m.Status != "active" {
			return none, apperrors.New(40048, http.StatusBadRequest, m.DisplayName+" 不是在职成员")
		}
		if err := tx.AddToDepts(ctx, sess.org.ID, []int64{adminID}, add); err != nil {
			return none, err
		}
		if err := tx.RemoveFromDepts(ctx, sess.org.ID, adminID, remove); err != nil {
			return none, err
		}
		if in.PrimaryDept != "" {
			d, err := tx.Dept(ctx, sess.org.ID, in.PrimaryDept)
			if err != nil {
				return none, err
			}
			if !sess.can.CanAnyDept(orgdomain.PermMemberWrite, append(current, d.ID)) {
				return none, sess.dept(orgdomain.PermMemberWrite, d)
			}
			if err := tx.SetPrimaryDept(ctx, sess.org.ID, adminID, d.ID); err != nil {
				return none, err
			}
		}
		return sess.log(orgdomain.ActMemberDept, "member", fmt.Sprint(adminID), fmt.Sprintf("调整 %s 的部门：加入 %d 个，移出 %d 个", m.DisplayName, len(add), len(remove))), nil
	})
}

// eachMember 逐人执行并收集结果；fn 返回 true 表示进入审批
func (s *OrganizationService) eachMember(sess *orgSession, adminIDs []int64, fn func(int64) (bool, error)) (*orgdomain.BatchResult, error) {
	ids := uniqueIDs(adminIDs)
	if len(ids) == 0 || len(ids) > orgMaxBatchPeople {
		return nil, apperrors.New(40000, http.StatusBadRequest, fmt.Sprintf("请选择 1 到 %d 人", orgMaxBatchPeople))
	}
	out := orgdomain.NewBatchResult()
	for _, id := range ids {
		pending, err := fn(id)
		switch {
		case err != nil:
			out.Failed = append(out.Failed, orgdomain.MemberFailure{AdminID: id, Message: s.failureText(err)})
		case pending:
			out.Pending = append(out.Pending, id)
		default:
			out.Succeeded = append(out.Succeeded, id)
		}
	}
	return out, nil
}

// BatchMembers 批量操作：逐人判权、逐人提交，一个人失败不影响其他人
func (s *OrganizationService) BatchMembers(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.BatchMemberInput) (*orgdomain.BatchResult, error) {
	permission, ok := map[string]string{"add": orgdomain.PermMemberWrite, "remove": orgdomain.PermMemberRemove, "status": orgdomain.PermMemberWrite,
		"role": orgdomain.PermMemberRole, "departments": orgdomain.PermMemberWrite}[in.Action]
	if !ok {
		return nil, apperrors.New(40000, http.StatusBadRequest, "批量操作取值无效")
	}
	sess, err := s.write(ctx, access, orgUUID, permission)
	if err != nil {
		return nil, err
	}
	names, err := s.pg.Org().AdminNames(ctx, uniqueIDs(in.AdminIDs))
	if err != nil {
		return nil, err
	}
	return s.eachMember(sess, in.AdminIDs, func(id int64) (bool, error) {
		switch in.Action {
		case "add":
			inst, err := s.submitAdd(ctx, sess, orgdomain.AddMemberInput{AdminID: id, OrgRole: in.OrgRole, DeptUUIDs: in.DeptUUIDs}, names[id])
			return inst != nil, err
		case "remove":
			inst, err := s.submitRemove(ctx, sess, id, names[id], false)
			return inst != nil, err
		case "role":
			inst, err := s.submitRole(ctx, sess, id, names[id], in.OrgRole)
			return inst != nil, err
		case "status":
			return false, s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
				m, err := tx.GetMember(ctx, sess.org.ID, id)
				if err != nil {
					return pgrepo.OrgActivity{}, err
				}
				return s.updateProfile(ctx, tx, sess, m, orgdomain.UpdateMemberInput{Status: &in.Status})
			})
		}
		return false, s.assignDepts(ctx, sess, id, orgdomain.AssignDeptInput{DeptUUIDs: in.DeptUUIDs, Replace: in.Replace})
	})
}

// ── 邀请 ──

// Invite 邀请管理员加入组织（可带部门与负责人身份）
func (s *OrganizationService) Invite(ctx context.Context, access *admindomain.AccessContext, orgUUID string, in orgdomain.InviteInput) ([]orgdomain.Invitation, error) {
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermMemberInvite)
	if err != nil {
		return nil, err
	}
	in.AdminIDs = uniqueIDs(in.AdminIDs)
	if len(in.AdminIDs) == 0 || len(in.AdminIDs) > 200 {
		return nil, apperrors.New(40065, http.StatusBadRequest, "请选择 1 到 200 名受邀人")
	}
	if slices.Contains(in.AdminIDs, access.AdminID) {
		return nil, apperrors.New(40066, http.StatusBadRequest, "不能邀请自己")
	}
	if in.OrgRole == "" {
		in.OrgRole = orgdomain.RoleMember
	}
	if err := firstErr(checkAssignRole(sess.can, in.OrgRole), orgText(&in.Message, "附言", 200, false, 0)); err != nil {
		return nil, err
	}
	if in.IsLeader && in.DeptUUID == "" {
		return nil, apperrors.New(40065, http.StatusBadRequest, "邀请负责人需要指定部门")
	}
	var items []orgdomain.Invitation
	err = s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		var dept *pgrepo.OrgDept
		if in.DeptUUID != "" {
			var err error
			if dept, err = tx.Dept(ctx, sess.org.ID, in.DeptUUID); err != nil {
				return none, err
			}
			if err := sess.dept(orgdomain.PermMemberInvite, dept); err != nil {
				return none, err
			}
			if dept.Status == "disabled" {
				return none, apperrors.New(40977, http.StatusConflict, "「"+dept.Name+"」已停用，不能加入新成员")
			}
			if in.IsLeader {
				if err := sess.checkAppoint(dept.ID); err != nil {
					return none, err
				}
			}
		} else if !sess.can.CanWide(orgdomain.PermMemberInvite) {
			return none, apperrors.New(40391, http.StatusForbidden, "请选择你管理范围内的部门")
		}
		roles, err := tx.MemberRoles(ctx, sess.org.ID, in.AdminIDs)
		if err != nil {
			return none, err
		}
		if dept == nil && len(roles) > 0 {
			return none, apperrors.New(40976, http.StatusConflict, fmt.Sprintf("有 %d 人已经是组织成员", len(roles)))
		}
		if items, err = tx.CreateInvitations(ctx, sess.org, dept, in, sess.actor()); err != nil {
			return none, err
		}
		if len(items) == 0 {
			return none, apperrors.New(40450, http.StatusNotFound, "受邀的管理员不存在")
		}
		return sess.log(orgdomain.ActInviteSend, "invitation", "", fmt.Sprintf("邀请 %d 人", len(items))), nil
	})
	if err != nil {
		return nil, err
	}
	s.notifyInvitees(ctx, sess, items)
	return items, nil
}

func (s *OrganizationService) notifyInvitees(ctx context.Context, sess *orgSession, items []orgdomain.Invitation) {
	for _, inv := range items {
		target := "「" + sess.org.Name + "」"
		if inv.DeptName != "" {
			target += "的「" + inv.DeptName + "」"
		}
		s.notify(ctx, []int64{inv.InviteeID}, "org.invitation.received", "组织邀请", inv.InviterName+" 邀请你加入"+target,
			map[string]any{"orgId": sess.org.UUID, "invitationId": inv.UUID})
	}
}

// ListInvitations 组织发出的邀请
func (s *OrganizationService) ListInvitations(ctx context.Context, access *admindomain.AccessContext, orgUUID string, q orgdomain.InvitationQuery) (*orgdomain.Page[orgdomain.Invitation], error) {
	sess, err := s.read(ctx, access, orgUUID, orgdomain.PermMemberInvite)
	if err != nil {
		return nil, err
	}
	q.OrgID, q.DeptScope = sess.org.ID, sess.can.DeptFilter(orgdomain.PermMemberInvite)
	return s.pg.Org().ListInvitations(ctx, q)
}

// ManageInvitation 撤回或重发，不限于邀请人本人
func (s *OrganizationService) ManageInvitation(ctx context.Context, access *admindomain.AccessContext, orgUUID, inviteUUID, action string) (*orgdomain.Invitation, error) {
	if action != "cancel" && action != "resend" {
		return nil, apperrors.New(40067, http.StatusBadRequest, "邀请操作取值无效")
	}
	sess, err := s.write(ctx, access, orgUUID, orgdomain.PermMemberInvite)
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
		none := pgrepo.OrgActivity{}
		inv, err := tx.GetInvitation(ctx, inviteUUID)
		if err != nil {
			return none, err
		}
		if inv.OrgID != sess.org.ID {
			return none, apperrors.New(40461, http.StatusNotFound, "邀请不存在")
		}
		if !sess.can.CanWide(orgdomain.PermMemberInvite) && (inv.DeptID == nil || !sess.can.CanDept(orgdomain.PermMemberInvite, *inv.DeptID)) {
			return none, apperrors.New(40391, http.StatusForbidden, "这条邀请不在你的管理范围内")
		}
		if action == "cancel" {
			return sess.log(orgdomain.ActInviteCancel, "invitation", inv.UUID, "撤回对 "+inv.InviteeName+" 的邀请"), tx.CloseInvitation(ctx, inv.ID, "cancelled")
		}
		// 重发等于以自己的名义再邀请一次，角色与负责人身份要重新判定
		if err := checkAssignRole(sess.can, inv.OrgRole); err != nil {
			return none, err
		}
		if inv.IsLeader && inv.DeptID != nil {
			if err := sess.checkAppoint(*inv.DeptID); err != nil {
				return none, err
			}
		}
		return sess.log(orgdomain.ActInviteResend, "invitation", inv.UUID, "重新邀请 "+inv.InviteeName), tx.ResendInvitation(ctx, inv.ID, sess.org.Rules.InviteExpireDays)
	})
	if err != nil {
		return nil, err
	}
	inv, err := s.pg.Org().GetInvitation(ctx, inviteUUID)
	if err != nil {
		return nil, err
	}
	if action == "resend" {
		s.notifyInvitees(ctx, sess, []orgdomain.Invitation{*inv})
	}
	return inv, nil
}

// MyInvitations 我收到 / 发出的邀请
func (s *OrganizationService) MyInvitations(ctx context.Context, access *admindomain.AccessContext, q orgdomain.InvitationQuery) (*orgdomain.Page[orgdomain.Invitation], error) {
	q.OrgID, q.AdminID = 0, access.AdminID
	return s.pg.Org().ListInvitations(ctx, q)
}

// CountMyInvitations 待我答复的邀请数
func (s *OrganizationService) CountMyInvitations(ctx context.Context, access *admindomain.AccessContext) (int64, error) {
	return s.pg.Org().CountMyInvitations(ctx, access.AdminID)
}

// RespondInvitation 受邀人接受、拒绝；邀请人撤回
func (s *OrganizationService) RespondInvitation(ctx context.Context, access *admindomain.AccessContext, inviteUUID, action string) (*orgdomain.Invitation, *orgdomain.ApprovalInstance, error) {
	if action != "accepted" && action != "rejected" && action != "cancelled" {
		return nil, nil, apperrors.New(40067, http.StatusBadRequest, "邀请操作取值无效")
	}
	inv, err := s.pg.Org().GetInvitation(ctx, inviteUUID)
	if err != nil {
		return nil, nil, err
	}
	party := inv.InviteeID
	if action == "cancelled" {
		party = inv.InviterID
	}
	if party != access.AdminID {
		return nil, nil, apperrors.New(40461, http.StatusNotFound, "邀请不存在")
	}
	org, err := s.pg.Org().CoreByID(ctx, inv.OrgID)
	if err != nil {
		return nil, nil, err
	}
	sess, err := s.openCore(ctx, access, org)
	if err != nil {
		return nil, nil, err
	}
	var inst *orgdomain.ApprovalInstance
	if action == "accepted" {
		if err := sess.writable(orgdomain.PermMemberWrite); err != nil {
			return nil, nil, err
		}
		inst, _, err = s.submit(ctx, sess, orgAction{trigger: orgdomain.TriggerMemberJoin, permission: orgdomain.PermMemberWrite, noApproval: sess.can.IsMember(),
			summary: inv.InviteeName + " 接受邀请加入组织", payload: orgdomain.ApprovalPayload{Kind: orgdomain.ActionAcceptInvite, InviteUUID: inv.UUID}})
	} else {
		act, summary := orgdomain.ActInviteRespond, "拒绝邀请"
		if action == "cancelled" {
			act, summary = orgdomain.ActInviteCancel, "撤回对 "+inv.InviteeName+" 的邀请"
		}
		err = s.tx(ctx, sess, func(tx *pgrepo.OrgStore) (pgrepo.OrgActivity, error) {
			return sess.log(act, "invitation", inv.UUID, summary), tx.CloseInvitation(ctx, inv.ID, action)
		})
		if err == nil && action == "rejected" {
			s.notify(ctx, []int64{inv.InviterID}, "org.invitation.responded", "邀请被拒绝", inv.InviteeName+" 拒绝了「"+org.Name+"」的邀请", map[string]any{"orgId": org.UUID})
		}
	}
	if err != nil {
		return nil, nil, err
	}
	inv, err = s.pg.Org().GetInvitation(ctx, inviteUUID)
	return inv, inst, err
}
