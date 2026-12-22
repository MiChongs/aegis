package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"aegis/internal/authz"
	"aegis/internal/config"
	admindomain "aegis/internal/domain/admin"
	orgdomain "aegis/internal/domain/organization"
	pgrepo "aegis/internal/repository/postgres"
	redisrepo "aegis/internal/repository/redis"
	apperrors "aegis/pkg/errors"

	"github.com/alicebob/miniredis/v2"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

type orgFixture struct {
	*testing.T
	ctx   context.Context
	pg    *pgrepo.Repository
	admin *AdminService
	org   *OrganizationService
	root  *admindomain.AccessContext
}

func (f *orgFixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}

func (f *orgFixture) code(err error, code int, what string) {
	f.Helper()
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != code {
		got := 0
		if appErr != nil {
			got = appErr.Code
		}
		f.Errorf("%s：期望错误码 %d，得到 %d %v", what, code, got, err)
	}
}

func (f *orgFixture) access(id int64) *admindomain.AccessContext {
	f.Helper()
	profile, err := f.admin.GetProfile(f.ctx, id)
	f.must(err)
	return f.admin.accessFromProfile(f.ctx, profile)
}

func (f *orgFixture) newAdmin(account string, tier string) *admindomain.AccessContext {
	f.Helper()
	in := admindomain.CreateInput{Account: account, DisplayName: account, Password: "Kv9#mT2pLx7qWz4", Tier: tier}
	if tier == admindomain.TierAdmin {
		// 普通管理员至少要有一个角色；给应用级的只读角色，不带来任何平台级组织权限
		appID := int64(302)
		in.Assignments = []admindomain.AssignmentMutation{{RoleKey: authz.RoleAppViewer, AppID: &appID}}
	}
	profile, err := f.admin.CreateAdmin(f.ctx, f.root, in)
	f.must(err)
	return f.access(profile.Account.ID)
}

func (f *orgFixture) add(by *admindomain.AccessContext, org string, who *admindomain.AccessContext, role string, depts ...string) {
	f.Helper()
	_, approval, err := f.org.AddMember(f.ctx, by, org, orgdomain.AddMemberInput{AdminID: who.AdminID, OrgRole: role, DeptUUIDs: depts})
	f.must(err)
	if approval != nil {
		f.Fatalf("没有审批流程时不该产生审批")
	}
}

func newOrgFixture(t *testing.T) *orgFixture {
	if os.Getenv("AEGIS_TEST_PG_DSN") == "" {
		t.Skip("未设置 AEGIS_TEST_PG_DSN")
	}
	ctx, pool := openTestDatabase(t)
	for _, id := range []int64{301, 302} {
		if _, err := pool.Exec(ctx, `INSERT INTO apps (id, name) VALUES ($1::bigint, 'org-test-'||$1::bigint::text) ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	mr := miniredis.RunT(t)
	rdb := redislib.NewClient(&redislib.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	cfg := config.Config{AdminSessionTTL: time.Hour}
	cfg.JWT.Secret = "organization-integration-secret"
	cfg.JWT.Issuer = "aegis-test"
	pg := pgrepo.New(pool)
	engine, err := authz.New(ctx, zap.NewNop(), pg, append(authz.BuiltinPolicies(), OrgBuiltinPolicies()...))
	if err != nil {
		t.Fatal(err)
	}
	admin, err := NewAdminService(cfg, zap.NewNop(), pg, redisrepo.NewSessionRepository(rdb, "t"), engine)
	if err != nil {
		t.Fatal(err)
	}
	control, err := NewOrgAccessControl(zap.NewNop(), pg, admin, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err := control.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	f := &orgFixture{T: t, ctx: ctx, pg: pg, admin: admin, org: NewOrganizationService(zap.NewNop(), pg, control)}
	root, err := admin.CreateAdmin(ctx, nil, admindomain.CreateInput{Account: "org-root", Password: "Kv9#mT2pLx7qWz4", Tier: admindomain.TierSystem})
	f.must(err)
	f.root = f.access(root.Account.ID)
	return f
}

// AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55499/postgres go test ./internal/service -run TestOrganizationIntegration
func TestOrganizationIntegration(t *testing.T) {
	f := newOrgFixture(t)
	ctx, svc := f.ctx, f.org
	owner := f.newAdmin("org-owner", admindomain.TierAdmin)
	manager := f.newAdmin("org-manager", admindomain.TierAdmin)
	leader := f.newAdmin("org-leader", admindomain.TierAdmin)
	member := f.newAdmin("org-member", admindomain.TierAdmin)
	outsider := f.newAdmin("org-outsider", admindomain.TierAdmin)
	super := f.newAdmin("org-super", admindomain.TierSuper)

	// ── 建组织：代码由系统生成，普通管理员建不了顶级组织 ──
	_, err := svc.CreateOrganization(ctx, owner, orgdomain.CreateOrgInput{Name: "越权组织", Kind: "enterprise"})
	f.code(err, 40399, "普通管理员建顶级组织")
	org, err := svc.CreateOrganization(ctx, super, orgdomain.CreateOrgInput{Name: "星河科技", Kind: "enterprise", OwnerAdminID: owner.AdminID,
		Departments: []orgdomain.DeptOutline{{Name: "技术中心", Children: []orgdomain.DeptOutline{{Name: "平台组"}}}, {Name: "市场部"}}})
	f.must(err)
	second, err := svc.CreateOrganization(ctx, super, orgdomain.CreateOrgInput{Name: "星河科技", Kind: "enterprise"})
	f.must(err)
	if org.Code == "" || org.Code == second.Code {
		t.Fatalf("组织代码应由系统生成且唯一：%q %q", org.Code, second.Code)
	}
	tree, err := svc.DepartmentTree(ctx, owner, org.UUID, "")
	f.must(err)
	find := func(name string) *orgdomain.DepartmentNode {
		t.Helper()
		var walk func(items []orgdomain.DepartmentNode) *orgdomain.DepartmentNode
		walk = func(items []orgdomain.DepartmentNode) *orgdomain.DepartmentNode {
			for i := range items {
				if items[i].Name == name {
					return &items[i]
				}
				if hit := walk(items[i].Children); hit != nil {
					return hit
				}
			}
			return nil
		}
		tree, err := svc.DepartmentTree(ctx, super, org.UUID, "")
		f.must(err)
		return walk(tree)
	}
	if len(tree) != 2 || find("平台组") == nil {
		t.Fatalf("应按大纲建好部门：%+v", tree)
	}
	tech, platform, market := find("技术中心"), find("平台组"), find("市场部")

	// ── 平台超管能管全部组织；组织外的人什么都看不到 ──
	page, err := svc.ListOrganizations(ctx, super, orgdomain.OrgListQuery{Page: 1, Limit: 20})
	f.must(err)
	if page.Total < 2 {
		t.Fatalf("超管应看到全部组织，实际 %d", page.Total)
	}
	page, err = svc.ListOrganizations(ctx, owner, orgdomain.OrgListQuery{Page: 1, Limit: 20})
	f.must(err)
	if page.Total != 1 {
		t.Fatalf("所有者只应看到自己的组织，实际 %d", page.Total)
	}
	if _, _, err = svc.GetOrganization(ctx, outsider, org.UUID); err == nil {
		t.Fatal("组织外的人不该看到组织")
	}
	name := "改名"
	if _, err = svc.UpdateOrganization(ctx, outsider, org.UUID, orgdomain.UpdateOrgInput{Name: &name}); err == nil {
		t.Fatal("组织外的人不该能改组织")
	}
	if _, err = svc.UpdateOrganization(ctx, owner, second.UUID, orgdomain.UpdateOrgInput{Name: &name}); err == nil {
		t.Fatal("一个组织的所有者不该能改另一个组织")
	}

	// ── 组织自己的管理员能写（旧版被路由权限挡住）──
	f.add(owner, org.UUID, manager, orgdomain.RoleAdmin)
	f.add(manager, org.UUID, member, orgdomain.RoleMember, platform.UUID)
	f.add(manager, org.UUID, leader, orgdomain.RoleMember, tech.UUID)
	mem, err := svc.GetMember(ctx, owner, org.UUID, member.AdminID)
	f.must(err)
	if mem.EmployeeNo == "" {
		t.Fatal("工号应自动生成")
	}
	page, err = svc.ListOrganizations(ctx, member, orgdomain.OrgListQuery{Page: 1, Limit: 20})
	f.must(err)
	if page.Total != 1 {
		t.Fatalf("成员应看到所在组织，实际 %d", page.Total)
	}

	// ── 防提权 ──
	adminRole, ownerRole := orgdomain.RoleAdmin, orgdomain.RoleOwner
	if _, _, err = svc.UpdateMember(ctx, manager, org.UUID, member.AdminID, orgdomain.UpdateMemberInput{OrgRole: &ownerRole}); err == nil {
		t.Fatal("管理员不该能任命所有者")
	}
	if _, _, err = svc.UpdateMember(ctx, manager, org.UUID, member.AdminID, orgdomain.UpdateMemberInput{OrgRole: &adminRole}); err == nil {
		t.Fatal("管理员不该能任命同级管理员")
	}
	_, err = svc.RemoveMember(ctx, manager, org.UUID, owner.AdminID)
	f.code(err, 40050, "移除所有者")
	if _, _, err = svc.AddMember(ctx, member, org.UUID, orgdomain.AddMemberInput{AdminID: outsider.AdminID, OrgRole: orgdomain.RoleMember}); err == nil {
		t.Fatal("普通成员不该能加人")
	}
	_, err = svc.UpdateQuota(ctx, owner, org.UUID, orgdomain.QuotaInput{})
	f.code(err, 40390, "所有者改配额")

	// ── 负责人只在自己的子树里有权限 ──
	yes := true
	f.must(svc.UpdateDepartmentMember(ctx, manager, org.UUID, tech.UUID, leader.AdminID, orgdomain.SetDeptMemberInput{IsLeader: &yes}))
	desc := "由负责人修改"
	if _, err = svc.UpdateDepartment(ctx, leader, org.UUID, platform.UUID, orgdomain.UpdateDeptInput{Description: &desc}); err != nil {
		t.Fatalf("负责人应能改下级部门：%v", err)
	}
	if _, err = svc.UpdateDepartment(ctx, leader, org.UUID, market.UUID, orgdomain.UpdateDeptInput{Description: &desc}); err == nil {
		t.Fatal("负责人不该能改范围外的部门")
	}
	_, _, err = svc.CreateDepartment(ctx, leader, org.UUID, orgdomain.CreateDeptInput{Name: "顶级", Kind: "department"})
	f.code(err, 40392, "负责人建顶级部门")
	_, err = svc.MoveDepartment(ctx, owner, org.UUID, tech.UUID, orgdomain.MoveDeptInput{ParentUUID: platform.UUID})
	if err == nil {
		t.Fatal("不该能把部门移到自己的下级")
	}

	// ── 自定义角色：限定部门授予，撤销立即失效 ──
	role, err := svc.CreateRole(ctx, owner, org.UUID, orgdomain.CreateRoleInput{Name: "市场运营", Permissions: []string{orgdomain.PermDeptRead, orgdomain.PermDeptWrite}})
	f.must(err)
	_, _, err = svc.GrantRole(ctx, owner, org.UUID, role.UUID, orgdomain.GrantRoleInput{AdminIDs: []int64{member.AdminID}, ScopeDeptUUID: market.UUID})
	f.must(err)
	if _, err = svc.UpdateDepartment(ctx, member, org.UUID, market.UUID, orgdomain.UpdateDeptInput{Description: &desc}); err != nil {
		t.Fatalf("限定市场部的角色应能改市场部：%v", err)
	}
	if _, err = svc.UpdateDepartment(ctx, member, org.UUID, tech.UUID, orgdomain.UpdateDeptInput{Description: &desc}); err == nil {
		t.Fatal("限定市场部的角色不该能改技术中心")
	}
	f.must(svc.RevokeRole(ctx, owner, org.UUID, role.UUID, member.AdminID, ""))
	if _, err = svc.UpdateDepartment(ctx, member, org.UUID, market.UUID, orgdomain.UpdateDeptInput{Description: &desc}); err == nil {
		t.Fatal("收回角色后应立即失去权限")
	}

	// ── 邀请：受邀人不在组织里也能答复 ──
	invites, err := svc.Invite(ctx, manager, org.UUID, orgdomain.InviteInput{AdminIDs: []int64{outsider.AdminID}, OrgRole: orgdomain.RoleMember, DeptUUID: market.UUID})
	f.must(err)
	if again, err := svc.Invite(ctx, manager, org.UUID, orgdomain.InviteInput{AdminIDs: []int64{outsider.AdminID}, OrgRole: orgdomain.RoleMember, DeptUUID: market.UUID}); err == nil && len(again) > 0 {
		invites = again
	}
	count, err := svc.CountMyInvitations(ctx, outsider)
	f.must(err)
	if count != 1 {
		t.Fatalf("待答复邀请应为 1，实际 %d", count)
	}
	if _, _, err = svc.RespondInvitation(ctx, member, invites[0].UUID, "accepted"); err == nil {
		t.Fatal("别人的邀请不该能接受")
	}
	_, _, err = svc.RespondInvitation(ctx, outsider, invites[0].UUID, "accepted")
	f.must(err)
	mem, err = svc.GetMember(ctx, owner, org.UUID, outsider.AdminID)
	f.must(err)
	if len(mem.Departments) != 1 {
		t.Fatalf("接受邀请后应进入市场部：%+v", mem)
	}

	// ── 审批：触发 → 逐级通过 → 自动执行 ──
	chain, err := svc.CreateChain(ctx, owner, org.UUID, orgdomain.ApprovalChainInput{Name: "离职审批", TriggerType: orgdomain.TriggerMemberLeave, IsActive: &yes,
		Steps: []orgdomain.ApprovalStep{{ApproverType: orgdomain.ApproverAdmin, ApproverID: leader.AdminID}, {ApproverType: orgdomain.ApproverAdmin, ApproverID: owner.AdminID}}})
	f.must(err)
	approval, err := svc.RemoveMember(ctx, manager, org.UUID, member.AdminID)
	f.must(err)
	if approval == nil || approval.Status != "pending" {
		t.Fatalf("应进入审批：%+v", approval)
	}
	if _, err = svc.GetMember(ctx, owner, org.UUID, member.AdminID); err != nil {
		t.Fatalf("审批通过前成员应还在：%v", err)
	}
	_, err = svc.RemoveMember(ctx, manager, org.UUID, member.AdminID)
	f.code(err, 40943, "重复申请")
	_, err = svc.Decide(ctx, outsider, approval.UUID, "approved", "")
	if err == nil {
		t.Fatal("不是审批人不该能处理")
	}
	step, err := svc.Decide(ctx, leader, approval.UUID, "approved", "同意")
	f.must(err)
	if step.Status != "pending" || step.CurrentStep != 1 {
		t.Fatalf("第一步通过后应到第二步：%+v", step)
	}
	mine, err := svc.MyApprovals(ctx, owner, orgdomain.ApprovalQuery{Box: "pending", Page: 1, Limit: 20})
	f.must(err)
	if mine.Total != 1 {
		t.Fatalf("所有者应有 1 条待办，实际 %d", mine.Total)
	}
	final, err := svc.Decide(ctx, owner, approval.UUID, "approved", "")
	f.must(err)
	if final.Status != "approved" || final.ExecuteStatus != "done" {
		t.Fatalf("终审通过后应已执行：%s %s %s", final.Status, final.ExecuteStatus, final.ExecuteError)
	}
	mem, err = svc.GetMember(ctx, owner, org.UUID, member.AdminID)
	f.must(err)
	if mem.Status != "left" || len(mem.Departments) != 0 {
		t.Fatalf("审批执行后成员应已离开：%+v", mem)
	}
	if page, err = svc.ListOrganizations(ctx, member, orgdomain.OrgListQuery{Page: 1, Limit: 20}); err != nil || page.Total != 0 {
		t.Fatalf("离开后不该再看到组织：%+v %v", page, err)
	}
	approval, err = svc.RemoveMember(ctx, manager, org.UUID, outsider.AdminID)
	f.must(err)
	withdrawn, err := svc.Withdraw(ctx, manager, approval.UUID)
	f.must(err)
	if withdrawn.Status == "pending" {
		t.Fatal("撤回后不该仍是待审批")
	}
	f.must(svc.DeleteChain(ctx, owner, org.UUID, chain.UUID))

	// ── 导入：预检与正式导入同一套判定，导出能原样导回 ──
	data, _, err := svc.ExportOrganization(ctx, owner, org.UUID)
	f.must(err)
	dry, err := svc.ImportOrganization(ctx, owner, org.UUID, data, true)
	f.must(err)
	if slices.ContainsFunc(dry.Issues, func(i orgdomain.ImportIssue) bool { return i.Fatal }) {
		t.Fatalf("导出的文件应能导回：%+v", dry.Issues)
	}
	real, err := svc.ImportOrganization(ctx, owner, org.UUID, data, false)
	f.must(err)
	if dry.DeptCreated != real.DeptCreated || dry.MemberAdded != real.MemberAdded || dry.MemberUpdate != real.MemberUpdate {
		t.Fatalf("预检与导入结果不一致：%+v / %+v", dry, real)
	}

	// ── 部门合并与删除 ──
	f.must(svc.MergeDepartment(ctx, owner, org.UUID, platform.UUID, market.UUID))
	if find("平台组") != nil {
		t.Fatal("合并后源部门应消失")
	}
	_, err = svc.DeleteDepartment(ctx, owner, org.UUID, market.UUID, "restrict")
	f.code(err, 40942, "删除有成员的部门")

	// ── 应用绑定：组织管理员要对应用有编辑权 ──
	if _, err = svc.BindApp(ctx, owner, org.UUID, 301, false); err == nil {
		t.Fatal("对应用没有权限的人不该能绑定")
	}
	_, err = svc.BindApp(ctx, super, org.UUID, 301, true)
	f.must(err)
	apps, err := svc.ListApps(ctx, owner, org.UUID)
	f.must(err)
	if len(apps) != 1 {
		t.Fatalf("应有 1 个应用，实际 %d", len(apps))
	}

	// ── 转让、下级组织、停用与归档 ──
	child, err := svc.CreateOrganization(ctx, owner, orgdomain.CreateOrgInput{Name: "华东分公司", Kind: "branch", ParentUUID: org.UUID})
	f.must(err)
	_, err = svc.MoveOrganization(ctx, super, org.UUID, child.UUID)
	if err == nil {
		t.Fatal("不该能把组织移到自己的下级")
	}
	f.code(svc.DeleteOrganization(ctx, super, org.UUID), 40940, "删除有下级的组织")
	_, err = svc.TransferOwnership(ctx, owner, org.UUID, manager.AdminID)
	f.must(err)
	_, can, err := svc.GetOrganization(ctx, owner, org.UUID)
	f.must(err)
	if can.OrgRole == orgdomain.RoleOwner {
		t.Fatal("转让后原所有者不该仍是所有者")
	}
	batch, err := svc.BatchStatus(ctx, super, []string{org.UUID}, "suspended", "欠费")
	f.must(err)
	if len(batch.Succeeded) != 1 {
		t.Fatalf("批量停用失败：%+v", batch.Failed)
	}
	_, err = svc.UpdateOrganization(ctx, manager, org.UUID, orgdomain.UpdateOrgInput{Name: &name})
	f.code(err, 40944, "停用后组织成员不可写")
	if _, err = svc.UpdateOrganization(ctx, super, org.UUID, orgdomain.UpdateOrgInput{Name: &name}); err != nil {
		t.Fatalf("停用后平台侧仍可写：%v", err)
	}
	_, err = svc.SetStatus(ctx, super, org.UUID, "archived", "")
	f.must(err)
	_, err = svc.UpdateOrganization(ctx, super, org.UUID, orgdomain.UpdateOrgInput{Name: &name})
	f.code(err, 40944, "归档后全员不可写")

	// ── 只读视图逐个跑一遍 SQL ──
	_, err = svc.SetStatus(ctx, super, org.UUID, "active", "")
	f.must(err)
	for what, call := range map[string]func() error{
		"summary":  func() error { _, err := svc.Summary(ctx, manager); return err },
		"orgTree":  func() error { _, err := svc.OrganizationTree(ctx, super); return err },
		"overview": func() error { _, err := svc.Overview(ctx, manager, org.UUID); return err },
		"activity": func() error {
			_, err := svc.ListActivity(ctx, manager, org.UUID, orgdomain.ActivityQuery{Page: 1, Limit: 20})
			return err
		},
		"lines":       func() error { _, err := svc.ReportingLines(ctx, manager, org.UUID); return err },
		"deptMembers": func() error { _, err := svc.DepartmentMembers(ctx, manager, org.UUID, market.UUID); return err },
		"members": func() error {
			_, err := svc.ListMembers(ctx, manager, org.UUID, orgdomain.MemberListQuery{Keyword: "org", DeptUUID: tech.UUID, IncludeSubDept: true, Page: 1, Limit: 20})
			return err
		},
		"access":     func() error { _, err := svc.MemberAccess(ctx, manager, org.UUID, leader.AdminID); return err },
		"assignable": func() error { _, err := svc.AssignableAdmins(ctx, manager, org.UUID, "org", true, 20); return err },
		"invitations": func() error {
			_, err := svc.ListInvitations(ctx, manager, org.UUID, orgdomain.InvitationQuery{Page: 1, Limit: 20})
			return err
		},
		"approvals": func() error {
			_, err := svc.ListApprovals(ctx, manager, org.UUID, orgdomain.ApprovalQuery{Page: 1, Limit: 20})
			return err
		},
		"roles":     func() error { _, _, err := svc.ListRoles(ctx, manager, org.UUID); return err },
		"positions": func() error { _, err := svc.ListPositions(ctx, manager, org.UUID); return err },
		"collab":    func() error { _, err := svc.ListCollabGroups(ctx, manager, org.UUID); return err },
		"bindable":  func() error { _, err := svc.BindableApps(ctx, super, org.UUID, ""); return err },
		"template":  func() error { _, _, err := svc.ExportTemplate(ctx, manager, org.UUID); return err },
	} {
		if err := call(); err != nil {
			t.Errorf("%s：%v", what, err)
		}
	}
}

// 平台级授权按细分权限点对全部组织生效，只给「查看」的人什么都改不了；MCP 密钥只取交集。
func TestOrganizationPlatformScopeIntegration(t *testing.T) {
	f := newOrgFixture(t)
	org, err := f.org.CreateOrganization(f.ctx, f.root, orgdomain.CreateOrgInput{Name: "平台范围", Kind: "enterprise"})
	f.must(err)
	desc := "x"
	limited := *f.root
	limited.MCPKey = &admindomain.MCPKeyScope{Name: "只读", ReadOnly: true, Permissions: []string{"org:*"}}
	if _, _, err := f.org.GetOrganization(f.ctx, &limited, org.UUID); err != nil {
		t.Fatalf("只读密钥应能查看：%v", err)
	}
	if _, err := f.org.UpdateOrganization(f.ctx, &limited, org.UUID, orgdomain.UpdateOrgInput{Description: &desc}); err == nil {
		t.Fatal("只读密钥不该能修改，即使签发人是超管")
	}
	limited.MCPKey = &admindomain.MCPKeyScope{Name: "资料", Permissions: []string{"org:read", "org:profile:write"}}
	if _, err := f.org.UpdateOrganization(f.ctx, &limited, org.UUID, orgdomain.UpdateOrgInput{Description: &desc}); err != nil {
		t.Fatalf("密钥范围内应放行：%v", err)
	}
	if err := f.org.DeleteOrganization(f.ctx, &limited, org.UUID); err == nil {
		t.Fatal("密钥范围外的删除应拒绝")
	}

	platformAdmin := f.newAdmin("org-platform-admin", admindomain.TierAdmin)
	platformAdmin.Assignments = []admindomain.Assignment{{RoleKey: authz.RolePlatformAdmin}}
	if _, err := f.org.UpdateOrganization(f.ctx, platformAdmin, org.UUID, orgdomain.UpdateOrgInput{Description: &desc}); err != nil {
		t.Fatalf("平台管理员应能管理全部组织：%v", err)
	}
	if _, err := f.org.CreateOrganization(f.ctx, platformAdmin, orgdomain.CreateOrgInput{Name: "平台管理员所建", Kind: "enterprise"}); err != nil {
		t.Fatalf("平台管理员应能建顶级组织：%v", err)
	}
}

// 其余读写接口逐个走一遍真实 SQL：岗位、角色、协作组、批量、筛选排序、转交与重试、按组织复制。
func TestOrganizationSurfaceIntegration(t *testing.T) {
	f := newOrgFixture(t)
	ctx, svc, root := f.ctx, f.org, f.root
	a, b := f.newAdmin("surface-a", admindomain.TierAdmin), f.newAdmin("surface-b", admindomain.TierAdmin)
	org, err := svc.CreateOrganization(ctx, root, orgdomain.CreateOrgInput{Name: "覆盖", Kind: "enterprise", OwnerAdminID: root.AdminID})
	f.must(err)
	dept, _, err := svc.CreateDepartment(ctx, root, org.UUID, orgdomain.CreateDeptInput{Name: "研发", Kind: "department", MemberLimit: 2})
	f.must(err)
	other, _, err := svc.CreateDepartment(ctx, root, org.UUID, orgdomain.CreateDeptInput{Name: "测试", Kind: "team", ParentUUID: dept.UUID})
	f.must(err)
	created, _, err := svc.CreateDepartments(ctx, root, org.UUID, dept.UUID, []orgdomain.DeptOutline{{Name: "前端"}, {Name: "后端"}})
	f.must(err)
	if created != 2 {
		t.Fatalf("应批量建 2 个部门，实际 %d", created)
	}
	first := 0
	_, err = svc.MoveDepartment(ctx, root, org.UUID, other.UUID, orgdomain.MoveDeptInput{ParentUUID: "", Position: &first})
	f.must(err)
	_, err = svc.MoveDepartment(ctx, root, org.UUID, other.UUID, orgdomain.MoveDeptInput{ParentUUID: dept.UUID, Position: &first})
	f.must(err)

	batch, err := svc.BatchMembers(ctx, root, org.UUID, orgdomain.BatchMemberInput{Action: "add", AdminIDs: []int64{a.AdminID, b.AdminID}, OrgRole: orgdomain.RoleMember, DeptUUIDs: []string{dept.UUID}})
	f.must(err)
	if len(batch.Succeeded) != 2 {
		t.Fatalf("批量加入：%+v", batch)
	}
	added, err := svc.AddDepartmentMembers(ctx, root, org.UUID, dept.UUID, []int64{root.AdminID})
	f.must(err)
	if len(added.Failed) != 1 {
		t.Fatalf("超过部门人数上限应失败：%+v", added)
	}
	for _, in := range []orgdomain.BatchMemberInput{
		{Action: "role", OrgRole: orgdomain.RoleManager}, {Action: "status", Status: "suspended"}, {Action: "status", Status: "active"},
		{Action: "departments", DeptUUIDs: []string{other.UUID}, Replace: true}, {Action: "departments", DeptUUIDs: []string{dept.UUID}},
	} {
		in.AdminIDs = []int64{a.AdminID, b.AdminID}
		if res, err := svc.BatchMembers(ctx, root, org.UUID, in); err != nil || len(res.Succeeded) != 2 {
			t.Fatalf("批量 %s：%+v %v", in.Action, res, err)
		}
	}
	_, err = svc.SetMemberDepartments(ctx, root, org.UUID, a.AdminID, orgdomain.AssignDeptInput{DeptUUIDs: []string{dept.UUID, other.UUID}, PrimaryDept: other.UUID, Replace: true})
	f.must(err)

	pos, err := svc.CreatePosition(ctx, root, org.UUID, orgdomain.CreatePositionInput{Name: "工程师", Level: 3})
	f.must(err)
	level := 4
	_, err = svc.UpdatePosition(ctx, root, org.UUID, pos.UUID, orgdomain.UpdatePositionInput{Level: &level})
	f.must(err)
	title := "主程"
	f.must(svc.UpdateDepartmentMember(ctx, root, org.UUID, dept.UUID, a.AdminID, orgdomain.SetDeptMemberInput{PositionUUID: &pos.UUID, JobTitle: &title}))
	f.must(svc.UpdateDepartmentMember(ctx, root, org.UUID, dept.UUID, b.AdminID, orgdomain.SetDeptMemberInput{ReportingTo: &a.AdminID}))
	if err := svc.UpdateDepartmentMember(ctx, root, org.UUID, dept.UUID, a.AdminID, orgdomain.SetDeptMemberInput{ReportingTo: &b.AdminID}); err == nil {
		t.Fatal("汇报关系不该成环")
	}
	lines, err := svc.ReportingLines(ctx, root, org.UUID)
	f.must(err)
	if len(lines) == 0 {
		t.Fatal("应有汇报关系")
	}

	role, err := svc.CreateRole(ctx, root, org.UUID, orgdomain.CreateRoleInput{Name: "默认只读", Permissions: []string{orgdomain.PermMemberRead}, IsDefault: true})
	f.must(err)
	perms := []string{orgdomain.PermMemberRead, orgdomain.PermExport}
	_, err = svc.UpdateRole(ctx, root, org.UUID, role.UUID, orgdomain.UpdateRoleInput{Permissions: &perms})
	f.must(err)
	_, _, err = svc.GrantRole(ctx, root, org.UUID, role.UUID, orgdomain.GrantRoleInput{AdminIDs: []int64{a.AdminID, b.AdminID}})
	f.must(err)
	if _, _, err := svc.ExportOrganization(ctx, b, org.UUID); err != nil {
		t.Fatalf("角色加了导出权限后应立即可导出：%v", err)
	}
	grants, err := svc.RoleGrants(ctx, root, org.UUID, role.UUID)
	f.must(err)
	if len(grants) != 2 {
		t.Fatalf("应有 2 条授予，实际 %d", len(grants))
	}
	f.must(svc.RevokeRole(ctx, root, org.UUID, role.UUID, a.AdminID, "org"))

	group, err := svc.SaveCollabGroup(ctx, root, org.UUID, "", orgdomain.CollabGroupInput{Name: "联合", DeptUUIDs: []string{dept.UUID, other.UUID}, Permissions: []string{orgdomain.PermDeptRead}})
	f.must(err)
	_, err = svc.SaveCollabGroup(ctx, root, org.UUID, group.UUID, orgdomain.CollabGroupInput{Name: "联合组", DeptUUIDs: []string{dept.UUID, other.UUID}, Permissions: []string{orgdomain.PermDeptRead, orgdomain.PermMemberRead}})
	f.must(err)

	for _, q := range []orgdomain.MemberListQuery{
		{Sort: "joined"}, {Sort: "name", OrgRole: orgdomain.RoleManager}, {Sort: "employeeNo", Status: "active"}, {RoleUUID: role.UUID}, {PositionUUID: pos.UUID},
		{DeptUUID: dept.UUID}, {DeptUUID: dept.UUID, IncludeSubDept: true, Keyword: "surface"}, {Unassigned: true}, {Status: "left"},
	} {
		q.Page, q.Limit = 1, 20
		if _, err := svc.ListMembers(ctx, root, org.UUID, q); err != nil {
			t.Errorf("成员筛选 %+v：%v", q, err)
		}
	}
	for _, q := range []orgdomain.OrgListQuery{
		{Status: "active", Sort: "name"}, {Status: "expired", Sort: "created"}, {Status: "expiring", Sort: "members"}, {Status: "near_quota"}, {Status: "archived", Sort: "expires"},
		{Keyword: "ORG", Kind: "enterprise", RootOnly: true, OnlyMine: true}, {ParentUUID: org.UUID},
	} {
		q.Page, q.Limit = 1, 20
		if _, err := svc.ListOrganizations(ctx, root, q); err != nil {
			t.Errorf("组织筛选 %+v：%v", q, err)
		}
	}
	from := time.Now().Add(-time.Hour)
	_, err = svc.ListActivity(ctx, root, org.UUID, orgdomain.ActivityQuery{Action: orgdomain.ActDeptCreate, ActorID: root.AdminID, Keyword: "部门", From: &from, To: &from, Page: 1, Limit: 20})
	f.must(err)

	// 审批转交、驳回、执行失败后重试。平台侧操作不经审批，由组织管理员发起
	yes := true
	boss := f.newAdmin("surface-boss", admindomain.TierAdmin)
	f.add(root, org.UUID, boss, orgdomain.RoleAdmin)
	chain, err := svc.CreateChain(ctx, root, org.UUID, orgdomain.ApprovalChainInput{Name: "建部门", TriggerType: orgdomain.TriggerDeptCreate, IsActive: &yes,
		Steps: []orgdomain.ApprovalStep{{ApproverType: orgdomain.ApproverPosition, PositionUUID: pos.UUID}}})
	f.must(err)
	chainName := "新建部门"
	_, err = svc.UpdateChain(ctx, root, org.UUID, chain.UUID, orgdomain.UpdateApprovalChainInput{Name: &chainName})
	f.must(err)
	newDept := orgdomain.CreateDeptInput{Name: "运维", Kind: "team"}
	_, inst, err := svc.CreateDepartment(ctx, boss, org.UUID, newDept)
	f.must(err)
	if inst == nil || len(inst.PendingApprovers) != 1 || inst.PendingApprovers[0].AdminID != a.AdminID {
		t.Fatalf("应由持有该岗位的人审批：%+v", inst)
	}
	_, err = svc.Reassign(ctx, root, org.UUID, inst.UUID, b.AdminID, "出差")
	f.must(err)
	if _, err = svc.Decide(ctx, a, inst.UUID, "approved", ""); err == nil {
		t.Fatal("转交后原审批人不该再能处理")
	}
	if _, err = svc.Decide(ctx, b, inst.UUID, "rejected", ""); err == nil {
		t.Fatal("驳回必须填写原因")
	}
	_, err = svc.Decide(ctx, b, inst.UUID, "rejected", "不需要")
	f.must(err)
	_, inst, err = svc.CreateDepartment(ctx, boss, org.UUID, newDept)
	f.must(err)
	_, err = svc.UpdateQuota(ctx, root, org.UUID, orgdomain.QuotaInput{Quota: orgdomain.Quota{DeptLimit: 4}})
	f.must(err)
	failed, err := svc.Decide(ctx, a, inst.UUID, "approved", "")
	f.must(err)
	if failed.ExecuteStatus != "failed" || failed.ExecuteError == "" {
		t.Fatalf("配额不足时应记为执行失败：%s %s", failed.ExecuteStatus, failed.ExecuteError)
	}
	_, err = svc.UpdateQuota(ctx, root, org.UUID, orgdomain.QuotaInput{})
	f.must(err)
	retried, err := svc.RetryApproval(ctx, root, org.UUID, inst.UUID)
	f.must(err)
	if retried.ExecuteStatus != "done" {
		t.Fatalf("放开配额后重试应成功：%+v", retried)
	}
	_, err = svc.BindApp(ctx, root, org.UUID, 301, false)
	f.must(err)
	for _, box := range []string{"pending", "submitted", "handled"} {
		_, err = svc.MyApprovals(ctx, b, orgdomain.ApprovalQuery{Box: box, Page: 1, Limit: 20})
		f.must(err)
	}
	f.must(svc.UnbindApp(ctx, root, org.UUID, 301))

	// 以现有组织为模板新建：结构带过去，成员不带
	copied, err := svc.CreateOrganization(ctx, root, orgdomain.CreateOrgInput{Name: "复制", Kind: "team",
		CopyFrom: &orgdomain.CopyFrom{OrgUUID: org.UUID, Departments: true, Positions: true, Roles: true, ApprovalChains: true}})
	f.must(err)
	overview, err := svc.Overview(ctx, root, copied.UUID)
	f.must(err)
	if overview.Stats.MemberTotal > 1 {
		t.Fatalf("复制不该带成员：%+v", overview.Stats)
	}
	tree, err := svc.DepartmentTree(ctx, root, copied.UUID, "active")
	f.must(err)
	if len(tree) != 2 || len(tree[0].Children) != 3 {
		t.Fatalf("部门结构应一致：%+v", tree)
	}

	rules := orgdomain.DefaultRules()
	rules.MemberVisibility, rules.AllowSelfLeave = "dept", true
	_, err = svc.UpdateRules(ctx, root, org.UUID, rules)
	f.must(err)
	if _, err = svc.Leave(ctx, b, org.UUID); err != nil {
		t.Fatalf("允许自行退出时应能退出：%v", err)
	}
	f.must(svc.DeleteCollabGroup(ctx, root, org.UUID, group.UUID))
	f.must(svc.DeletePosition(ctx, root, org.UUID, pos.UUID))
	f.must(svc.DeleteRole(ctx, root, org.UUID, role.UUID))
	_, err = svc.DeleteDepartment(ctx, root, org.UUID, dept.UUID, "reparent")
	f.must(err)
	_, err = svc.DeleteDepartment(ctx, root, org.UUID, other.UUID, "cascade")
	f.must(err)
	f.must(svc.DeleteOrganization(ctx, root, copied.UUID))
}

// 旧数据升级：代码与工号保留或补发、权限模板并入角色、旧权限点展开、岗位审批人换成 UUID。
func TestOrganizationMigrationIntegration(t *testing.T) {
	ctx, pool := openTestDatabase(t)
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob("../../migrations/postgres/*.up.sql")
	slices.Sort(files)
	target := ""
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(file, "000215_") {
			target = string(raw)
			break
		}
		_, _ = pool.Exec(ctx, string(raw)) // 缺扩展的迁移与这里无关，其余已由 openTestDatabase 核对
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO admin_accounts (id, account, password_hash, display_name) VALUES (9001, 'm-owner', 'x', '甲'), (9002, 'm-user', 'x', '乙'), (9003, 'm-gone', 'x', '丙');
		INSERT INTO organizations (id, name, code, owner_id) VALUES (901, '旧组织', 'legacy', 9001);
		INSERT INTO departments (id, org_id, name, code) VALUES (911, 901, '旧部门', 'dept-a');
		INSERT INTO org_members (org_id, admin_id, org_role, employee_no, status) VALUES (901, 9001, 'owner', 'E00001', 'active'), (901, 9002, 'member', '', 'active'), (901, 9003, 'member', '', 'left');
		INSERT INTO positions (id, org_id, name, code) VALUES (921, 901, '主管', 'lead');
		INSERT INTO org_roles (id, org_id, role_key, name, permissions) VALUES (931, 901, 'ops', '运营', ARRAY['org:dept:write', 'org:member:write']);
		INSERT INTO org_role_members (org_role_id, admin_id) VALUES (931, 9002), (931, 9003);
		INSERT INTO org_permission_templates (org_id, name, description, permissions, is_default) VALUES (901, '新人模板', '', ARRAY['org:member:read'], TRUE);
		INSERT INTO approval_chains (id, org_id, name, trigger_type, steps) VALUES (941, 901, '旧流程', 'member_join', '[{"approverType":"position","approverId":921}]');
		INSERT INTO approval_instances (chain_id, org_id, trigger_type, requester_id) VALUES (941, 901, 'member_join', 9002);`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := pool.Exec(ctx, target); err != nil {
			t.Fatal(err)
		}
	}
	for what, query := range map[string]string{
		"原有代码保留":      `SELECT COUNT(*) = 1 FROM organizations WHERE code = 'legacy'`,
		"补发工号避开已用":    `SELECT employee_no = 'E00002' FROM org_members WHERE admin_id = 9002`,
		"离开的人不补工号":    `SELECT employee_no = '' FROM org_members WHERE admin_id = 9003`,
		"离开的人收回角色":    `SELECT COUNT(*) = 1 FROM org_role_members WHERE org_role_id = 931`,
		"旧权限点展开":      `SELECT permissions @> ARRAY['org:dept:delete', 'org:member:remove', 'org:member:role'] FROM org_roles WHERE id = 931`,
		"模板并入角色":      `SELECT COUNT(*) = 1 FROM org_roles WHERE name = '新人模板' AND is_default AND role_key <> ''`,
		"岗位审批人换 UUID": `SELECT steps->0->>'positionId' = (SELECT uuid::text FROM positions WHERE id = 921) FROM approval_chains WHERE id = 941`,
		"待审批落到所有者":    `SELECT pending_approvers = ARRAY[9001::bigint] AND jsonb_array_length(steps) = 1 FROM approval_instances`,
	} {
		var ok bool
		if err := pool.QueryRow(ctx, query).Scan(&ok); err != nil || !ok {
			t.Errorf("%s：%v %v", what, ok, err)
		}
	}
}
