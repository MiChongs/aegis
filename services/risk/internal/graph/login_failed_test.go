package graph

import (
	"strings"
	"testing"

	"aegis/services/risk/events"
)

// 登录失败：设备与 IP 记成 login_failed，不记成「用过」，也不拿输入的标识改用户名
func TestStatementsLoginFailedIsNotUse(t *testing.T) {
	// 主服务发来的账号是用户名，输入的号码在属性里
	e := events.Event{Type: events.TypeLoginFail, AppID: 10000, UserID: 596, Account: "Axl_Q", TS: 1_796_394_892_000,
		DeviceID: "8f19f804bde88fda43cd9ff3c3327e0c", IP: "111.55.152.146", Props: map[string]any{"identifier": "1"}}
	st := Statements(e)
	user, dev, ip := Quote(UserVID(10000, 596)), Quote(DeviceVID(e.DeviceID)), Quote(IPVID(e.IP))
	for _, want := range []string{
		"UPSERT EDGE ON login_failed " + user + " -> " + dev,
		"UPSERT EDGE ON login_failed " + user + " -> " + ip,
		"UPSERT EDGE ON account_of " + Quote(AccountVID(10000, "Axl_Q")) + " -> " + user,
	} {
		if !strings.Contains(st, want) {
			t.Fatalf("缺少 %q：%s", want, st)
		}
	}
	if strings.Contains(st, EdgeUsesDevice) || strings.Contains(st, EdgeUsesIP) {
		t.Fatalf("登录失败不该写成用过：%s", st)
	}
	if strings.Contains(st, Quote(AccountVID(10000, "1"))) {
		t.Fatalf("输入的号码不该建成登录名点：%s", st)
	}
	for _, stmt := range strings.Split(st, ";") {
		if strings.HasPrefix(stmt, "UPSERT VERTEX ON user ") && strings.Contains(stmt, "name = ") {
			t.Fatalf("登录失败时输入的标识不该改写用户名：%s", stmt)
		}
	}

	// 登录成功照旧记成用过
	e.Type = events.TypeLoginSuccess
	st = Statements(e)
	if !strings.Contains(st, "UPSERT EDGE ON uses_device "+user+" -> "+dev) || strings.Contains(st, EdgeLoginFailed) {
		t.Fatalf("登录成功应记成 uses_device：%s", st)
	}
}

// 关联账号不经过登录失败：知道账号的陌生人输错一次密码，不能把两个账号算成同一伙
func TestRelatedEdgesSkipLoginFailed(t *testing.T) {
	edges := strings.Split(relatedEdges(), ", ")
	for _, e := range edges {
		if e == EdgeLoginFailed {
			t.Fatalf("关联账号的边里不该有 %s：%v", EdgeLoginFailed, edges)
		}
	}
	found := false
	for _, e := range Edges() {
		found = found || e == EdgeLoginFailed
	}
	if !found {
		t.Fatal("login_failed 要在 Edges() 里：建表与关系图展开都按它")
	}
}
