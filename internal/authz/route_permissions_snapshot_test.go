package authz

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"testing"
)

// 当前规则表对全部注册管理端路由的判定快照（testdata/route_permissions.json）。
//
// 给仓库外的消费方读：MCP 服务端的约定测试据此核对「只读工具只调用读权限点的接口」，
// 与只读密钥在 enforceMCPKeyRoute 里的判定同一口径（权限点以 :read 结尾）。
// 路由或规则变了，用 -update-route-permissions 重写。
var updateRoutePermissions = flag.Bool("update-route-permissions", false,
	"重写当前路由判定快照（确认路由或规则变更是有意的之后再用）")

const routePermissionsPath = "testdata/route_permissions.json"

func TestRoutePermissionsSnapshot(t *testing.T) {
	routes := loadGoldenAdminRoutes(t)
	rows := make([]routeBaselineRow, 0, len(routes))
	for _, route := range routes {
		decision, ok := ResolveRoute(route.Method, route.Path)
		rows = append(rows, routeBaselineRow{
			Method: route.Method, Path: route.Path,
			Permission: decision.Permission, AppScoped: decision.AppScoped(), Unmapped: !ok,
		})
	}
	current, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	current = append(current, '\n')
	if *updateRoutePermissions {
		if err := os.WriteFile(routePermissionsPath, current, 0o644); err != nil {
			t.Fatalf("写快照失败：%v", err)
		}
		t.Logf("已重写快照：%d 条路由", len(rows))
		return
	}
	want, err := os.ReadFile(routePermissionsPath)
	if err != nil {
		t.Fatalf("读不到路由判定快照（%v）。生成：go test ./internal/authz -run TestRoutePermissionsSnapshot -update-route-permissions", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), current) {
		t.Fatal("路由判定与快照不一致。确认变更是有意的之后运行：go test ./internal/authz -run TestRoutePermissionsSnapshot -update-route-permissions")
	}
}
