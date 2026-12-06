package graph

import (
	"strings"
	"testing"

	"aegis/services/risk/events"
)

// 大陆家宽、手机的共享出口在实时写入时就标成 shared（不用等每日回灌数够用户），图特征「同 IP 其他账号」不经它统计
func TestStatementsMarkCarrierEgressShared(t *testing.T) {
	e := events.Event{Type: events.TypeLoginSuccess, AppID: 10000, UserID: 7, TS: 1_700_000_000_000, IP: "223.104.196.131", ISP: "移动"}
	st := Statements(e)
	if !strings.Contains(st, "shared = true") || !strings.Contains(st, `net = "shared"`) || !strings.Contains(st, `operator = "cmcc"`) {
		t.Fatalf("共享出口没有标 shared：%s", st)
	}
	if !strings.Contains(st, `province = "山东省"`) || !strings.Contains(st, "asn = 24444") || strings.Contains(st, "sn:") {
		t.Fatalf("属地与 ASN 应按地址离线查，接入网不挂网段：%s", st)
	}
	e.IP = "203.0.113.7"
	if st := Statements(e); strings.Contains(st, "shared = true") {
		t.Fatalf("普通地址不该标 shared：%s", st)
	}
	e.IP = "240e:446:375c:7285:4b60:d9f0:ba16:eb98"
	if st := Statements(e); strings.Contains(st, "shared = true") || !strings.Contains(st, `net = "line"`) {
		t.Fatalf("IPv6 线路不该标 shared：%s", st)
	}
}

func TestNetKind(t *testing.T) {
	cases := map[string]string{
		"223.104.196.131":         NetShared,
		"240e:446:375c:7285::/64": NetLine,
		"47.100.87.160":           NetIDC, // 阿里云
		"106.75.0.1":              NetIDC, // 北京电信 IDC
		"8.8.8.8":                 NetProxy,
		"203.0.113.7":             NetOverseas,
		"bad":                     "",
	}
	for ip, want := range cases {
		if got := NetKind(ip); got != want {
			t.Errorf("NetKind(%s) = %q，应为 %q", ip, got, want)
		}
	}
}

// 境内机房上的同 IP 是强关系，也不会因为用户多被当成共享出口；境外代理与共享出口是弱关系
func TestWeakIP(t *testing.T) {
	if !IsShared("203.0.113.7", SharedByUsers) || IsShared("47.100.87.160", 100) || !IsShared("223.104.196.131", 0) {
		t.Fatal("IsShared")
	}
	cases := []struct {
		props map[string]any
		weak  bool
	}{
		{map[string]any{"shared": true, "net": NetShared}, true},
		{map[string]any{"hosting": true, "net": NetIDC}, false},
		{map[string]any{"hosting": true, "net": NetProxy}, true},
		{map[string]any{"hosting": true}, true}, // 回灌之前写的点没有网络类型：按机房出口算弱关系
		{map[string]any{"net": NetLine}, false},
	}
	for _, c := range cases {
		if got := WeakIP(c.props); got != c.weak {
			t.Errorf("WeakIP(%v) = %v，应为 %v", c.props, got, c.weak)
		}
	}
	// 读出的点按地址重新判定：回灌前写的境内机房点（用户多被标成 shared、没有 net）读出来是强关系
	p := map[string]any{"shared": true, "hosting": true, "users": int64(9)}
	setNetProps("ip:47.100.87.160", p)
	if p["net"] != NetIDC || p["operator"] != "" || p["asn"] != int64(37963) || WeakIP(p) {
		t.Fatalf("读出的境内机房点：%v", p)
	}
	e := events.Event{Type: events.TypeLoginSuccess, AppID: 10000, UserID: 7, TS: 1_700_000_000_000, IP: "47.100.87.160"}
	e.FillNetwork() // 事件发出时填网段（Bus.PublishEvent）
	if st := Statements(e); !strings.Contains(st, `net = "idc"`) || !strings.Contains(st, "hosting = true") || !strings.Contains(st, "sn:47.100.87.0/24") {
		t.Fatalf("境内机房：%s", st)
	}
}
