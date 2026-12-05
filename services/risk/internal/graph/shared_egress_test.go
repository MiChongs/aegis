package graph

import (
	"strings"
	"testing"

	"aegis/services/risk/events"
)

// 国内运营商的共享出口在实时写入时就标成 shared（不用等每日回灌数够用户），图特征「同 IP 其他账号」不经它统计
func TestStatementsMarkCarrierEgressShared(t *testing.T) {
	e := events.Event{Type: events.TypeLoginSuccess, AppID: 10000, UserID: 7, TS: 1_700_000_000_000, IP: "223.104.196.131", ISP: "移动"}
	if st := Statements(e); !strings.Contains(st, "shared = true") {
		t.Fatalf("共享出口没有标 shared：%s", st)
	}
	e.IP = "203.0.113.7"
	if st := Statements(e); strings.Contains(st, "shared = true") {
		t.Fatalf("普通地址不该标 shared：%s", st)
	}
	e.IP = "240e:446:375c:7285:4b60:d9f0:ba16:eb98"
	if st := Statements(e); strings.Contains(st, "shared = true") {
		t.Fatalf("IPv6 线路不该标 shared：%s", st)
	}
}
