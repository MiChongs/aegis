package graph

import (
	"strings"
	"testing"

	"aegis/services/risk/events"
)

// 没有用户 ID 的评估（核对密码、建号之前）：账号字段是对方输入的字符串，不建登录名点，设备与 IP 照常写点
func TestStatementsWithoutUserSkipAccount(t *testing.T) {
	e := events.Event{Type: events.TypeDecision, Scene: "login", AppID: 10000, Account: "1", TS: 1_796_450_690_000,
		DeviceID: "7cb8f7474d88e6dffdca25057b4a0ab3", IP: "27.188.91.130"}
	st := Statements(e)
	if strings.Contains(st, "ON account ") || strings.Contains(st, EdgeAccountOf) {
		t.Fatalf("没有用户 ID 时不该写登录名点：%s", st)
	}
	if strings.Contains(st, "UPSERT EDGE") {
		t.Fatalf("没有主体时不该写边：%s", st)
	}
	if !strings.Contains(st, "UPSERT VERTEX ON device "+Quote(DeviceVID(e.DeviceID))) || !strings.Contains(st, "UPSERT VERTEX ON ip "+Quote(IPVID(e.IP))) {
		t.Fatalf("设备与 IP 点照常写：%s", st)
	}
}

// 首次第三方登录（建号之前）的评估：设备与 IP 连到第三方身份点，昵称只是身份点的属性
func TestStatementsUnboundIdentity(t *testing.T) {
	key := events.Digest("union-1")
	e := events.Event{Type: events.TypeDecision, Scene: "oauth_login", AppID: 10000, TS: 1_796_450_690_000,
		DeviceID: "7cb8f7474d88e6dffdca25057b4a0ab3", IP: "27.188.91.130",
		Props: map[string]any{events.PropIdentityProvider: "qq", events.PropIdentityKey: key, events.PropIdentityNickname: "1"}}
	st := Statements(e)
	iv := Quote(IdentityVIDFromKey("qq", key))
	for _, want := range []string{
		"UPSERT VERTEX ON identity " + iv,
		`nickname = "1"`,
		"UPSERT EDGE ON uses_device " + iv + " -> " + Quote(DeviceVID(e.DeviceID)),
		"UPSERT EDGE ON uses_ip " + iv + " -> " + Quote(IPVID(e.IP)),
	} {
		if !strings.Contains(st, want) {
			t.Fatalf("缺少 %q：%s", want, st)
		}
	}
	if strings.Contains(st, "ON account ") || strings.Contains(st, EdgeBoundIdentity) {
		t.Fatalf("建号之前不该有登录名点或绑定边：%s", st)
	}

	// 建号之后的第三方登录事件：用户绑定这个身份
	e.Type, e.UserID, e.Account = events.TypeOAuthLogin, 6692, "qq_2C672118F202DA7CCAB044C4E1ADE3ED"
	st = Statements(e)
	user := Quote(UserVID(10000, 6692))
	if !strings.Contains(st, "UPSERT EDGE ON bound_identity "+user+" -> "+iv) || !strings.Contains(st, "UPSERT EDGE ON uses_device "+user) {
		t.Fatalf("建号后应由用户绑定身份、用过设备：%s", st)
	}
}
