package organization

import (
	"slices"
	"testing"
	"time"
)

func TestAccessLayers(t *testing.T) {
	a := (&Access{
		PlatformPermissions: []string{PermOrgRead},
		Wide:                []string{PermDeptRead},
		Scopes: []AccessScope{
			{Source: ScopeLeader, Permissions: []string{PermDeptWrite, PermMemberRemove}, DeptIDs: map[int64]bool{1: true, 2: true}},
			{Source: ScopeRole, Permissions: []string{PermExport}}, // 没有部门的范围不生效
		},
	}).Seal()
	if !a.CanPlatform(PermOrgRead) || a.CanPlatform(PermDeptRead) || !a.CanWide(PermOrgRead) {
		t.Fatal("平台级应计入全组织，反之不成立")
	}
	if !a.Can(PermDeptWrite) || a.CanWide(PermDeptWrite) || a.Can(PermExport) || len(a.Scopes) != 1 {
		t.Fatalf("部门范围不该算成全组织，空范围应剔除：%+v", a)
	}
	if !a.CanDept(PermDeptWrite, 2) || a.CanDept(PermDeptWrite, 3) || !a.CanDept(PermDeptRead, 3) {
		t.Fatal("部门判定错误")
	}
	// 移除成员影响整个人：他所在的部门必须全在范围内；没有部门的人只有全组织权限管得到
	if !a.CanAnyDept(PermMemberRemove, []int64{2, 3}) || a.CanAllDepts(PermMemberRemove, []int64{2, 3}) ||
		!a.CanAllDepts(PermMemberRemove, []int64{1, 2}) || a.CanAllDepts(PermMemberRemove, nil) {
		t.Fatal("跨部门成员的判定错误")
	}
	if a.DeptFilter(PermDeptRead) != nil {
		t.Fatal("全组织权限不该带部门过滤")
	}
	if got := a.DeptFilter(PermExport); got == nil || len(got) != 0 {
		t.Fatal("没有权限应是空切片，不能是表示不限的 nil")
	}
	if got := a.MissingFrom([]string{PermDeptRead, PermDeptWrite}); !slices.Equal(got, []string{PermDeptWrite}) {
		t.Fatalf("限定部门的权限不能拿去授予别人：%v", got)
	}
	var none *Access
	if none.Can(PermOrgRead) || none.CanWide(PermOrgRead) || none.CanDept(PermDeptRead, 1) {
		t.Fatal("空权限对象应一律拒绝")
	}
}

func TestPermissionCatalog(t *testing.T) {
	valid, unknown := NormalizePermissions([]string{PermExport, "org:nope", PermOrgRead, PermExport})
	if !slices.Equal(valid, []string{PermOrgRead, PermExport}) || !slices.Equal(unknown, []string{"org:nope"}) {
		t.Fatalf("归一化结果不对：%v %v", valid, unknown)
	}
	all := AllPermissions()
	for role, codes := range BuiltinRolePermissions() {
		for _, code := range codes {
			if code != "*" && !slices.Contains(all, code) {
				t.Errorf("内置角色 %s 引用了不存在的权限点 %s", role, code)
			}
		}
	}
	admin := BuiltinRolePermissions()[RoleAdmin]
	if slices.Contains(admin, PermOrgDelete) || slices.Contains(admin, PermOrgTransfer) {
		t.Fatal("删除与转让只归所有者")
	}
	for _, code := range LeaderPermissions() {
		if !IsScopable(code) {
			t.Errorf("负责人权限 %s 必须能限定部门", code)
		}
	}
	for _, preset := range RolePresets() {
		if _, unknown := NormalizePermissions(preset.Permissions); len(unknown) > 0 {
			t.Errorf("预设 %s 含未知权限 %v", preset.Key, unknown)
		}
	}
	if RoleLevel(RoleOwner) <= RoleLevel(RoleAdmin) || RoleLevel(RoleMember) <= RoleLevel(RoleViewer) || IsValidRole("root") {
		t.Fatal("角色层级错误")
	}
}

func TestRulesAndStatus(t *testing.T) {
	r := DefaultRules()
	r.EmployeeNo.Prefix = " hr- "
	if err := r.Validate(); err != nil || r.EmployeeNo.Prefix != "HR-" {
		t.Fatalf("前缀应去空格并转大写：%q %v", r.EmployeeNo.Prefix, err)
	}
	for what, change := range map[string]func(*Rules){
		"前缀字符": func(r *Rules) { r.EmployeeNo.Prefix = "工" },
		"位数":   func(r *Rules) { r.EmployeeNo.Digits = 2 },
		"有效期":  func(r *Rules) { r.InviteExpireDays = 0 },
		"可见范围": func(r *Rules) { r.MemberVisibility = "none" },
	} {
		bad := DefaultRules()
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("%s 不合法时应报错", what)
		}
	}
	now := time.Now()
	past, future := now.Add(-time.Second), now.Add(time.Hour)
	for _, c := range []struct {
		status string
		at     *time.Time
		want   string
	}{{"active", nil, "active"}, {"active", &future, "active"}, {"active", &past, "expired"}, {"active", &now, "expired"}, {"archived", &past, "archived"}} {
		if got := EffectiveStatus(c.status, c.at, now); got != c.want {
			t.Errorf("%s 应为 %s，得到 %s", c.status, c.want, got)
		}
	}
}

func TestDepartmentPaths(t *testing.T) {
	path := MaterializePath(MaterializePath("", 1), 12)
	if path != "/1/12/" || !slices.Equal(PathIDs(path), []int64{1, 12}) {
		t.Fatalf("路径错误：%s", path)
	}
	if !IsDescendantPath("/1/", path) || IsDescendantPath("/1/1/", path) || IsDescendantPath("", path) {
		t.Fatal("子树判定错误")
	}
	one := int64(1)
	tree := BuildDepartmentTree([]Department{{ID: 1, Name: "A"}, {ID: 3, ParentID: &one, Name: "C", SortOrder: 2}, {ID: 2, ParentID: &one, Name: "B", SortOrder: 1}})
	flat := FlattenDepartments(tree)
	if len(tree) != 1 || len(flat) != 3 || flat[1].Name != "B" || flat[2].Name != "C" {
		t.Fatalf("树应按 sortOrder 排列：%+v", flat)
	}
	if CountOutline([]DeptOutline{{Name: "a", Children: []DeptOutline{{Name: "b"}, {Name: "c"}}}}) != 3 {
		t.Fatal("大纲计数错误")
	}
}
