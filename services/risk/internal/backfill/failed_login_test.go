package backfill

import (
	"slices"
	"testing"

	"aegis/services/risk/internal/graph"
)

func newTestRunner(users map[int64]int64) *Runner {
	r := &Runner{
		users: users, ips: map[string]*ipInfo{}, devices: map[string]*deviceInfo{}, proxies: map[string]bool{},
		badDevs: map[string]bool{}, v6Addrs: map[string]map[string]struct{}{},
		used: map[edgeKey]struct{}{}, failed: map[edgeKey]struct{}{},
	}
	// 只攒语句不提交：条数远不到一批的上限，不会碰到图数据库
	r.batch = (*graph.Client)(nil).NewBatch(graph.MaxStatements)
	return r
}

// 登录失败写成 login_failed；只由失败写出的旧 uses_* 边要删，本人用过的设备上的旧边保留
func TestFailedOnlyEdges(t *testing.T) {
	r := newTestRunner(map[int64]int64{596: 10000})
	other := "8f19f804bde88fda43cd9ff3c3327e0c" // 别人的设备：在上面输错了 596 的密码
	own := "ffb12813941e02989cfb5260423f5ec5"   // 596 自己的设备：登录成功过，也输错过一次
	ip := "111.55.152.146"
	for _, err := range []error{
		r.failedLoginDevice(10000, 596, other, 100, 100, 1),
		r.failedLoginIP(10000, 596, ip, 100, 100, 1),
		r.useDevice(graph.EdgeUsesDevice, 10000, 596, own, 50, 90, 5, nil),
		r.failedLoginDevice(10000, 596, own, 95, 95, 1),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	user := graph.Quote(graph.UserVID(10000, 596))
	got := r.failedOnlyEdges()
	if want := []string{user + " -> " + graph.Quote(graph.DeviceVID(other))}; !slices.Equal(got[graph.EdgeUsesDevice], want) {
		t.Fatalf("uses_device 要删 %v，实际 %v", want, got[graph.EdgeUsesDevice])
	}
	if want := []string{user + " -> " + graph.Quote(graph.IPVID(ip))}; !slices.Equal(got[graph.EdgeUsesIP], want) {
		t.Fatalf("uses_ip 要删 %v，实际 %v", want, got[graph.EdgeUsesIP])
	}
	// 被试的账号不记成设备的使用者，也不计入 IP 的用户数
	if d := r.devices["10000:"+other]; d == nil || d.userID != 0 {
		t.Fatalf("登录失败的设备不该挂上被试的账号：%+v", d)
	}
	if info := r.ips[ip]; info == nil || len(info.users) != 0 {
		t.Fatalf("登录失败的 IP 不该把被试的账号算进用户数：%+v", info)
	}
}

// 清理登录名点：只删不对应现有用户名的（第三方昵称、输入的号码），用户名大小写不同也认得出
func TestStaleAccounts(t *testing.T) {
	live := map[string]struct{}{graph.AccountVID(10000, "Axl_Q"): {}, graph.AccountVID(10000, "187"): {}}
	vids := []string{
		graph.AccountVID(10000, "axl_q"), // 现有用户名（点 ID 是小写）
		graph.AccountVID(10000, "187"),   // 现有用户名，同时也是别人的号码：保留
		graph.AccountVID(10000, "1"),     // 号码 / QQ 昵称
		graph.AccountVID(10006, "axl_q"), // 另一个应用里没有这个用户名
		graph.UserVID(10000, 596),        // 不是登录名点，不碰
	}
	got := staleAccounts(vids, live)
	want := []string{graph.Quote(graph.AccountVID(10000, "1")), graph.Quote(graph.AccountVID(10006, "axl_q"))}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("要删 %v，实际 %v", want, got)
	}
}

// 已删除账号的失败记录不写边，也不进待删清单
func TestFailedLoginOfDeletedUser(t *testing.T) {
	r := newTestRunner(map[int64]int64{})
	if err := r.failedLoginDevice(10000, 42, "8f19f804bde88fda43cd9ff3c3327e0c", 1, 1, 1); err != nil {
		t.Fatal(err)
	}
	if len(r.failedOnlyEdges()) != 0 || r.batch.Written[graph.EdgeLoginFailed] != 0 {
		t.Fatal("已删除账号不该写 login_failed 边")
	}
}
