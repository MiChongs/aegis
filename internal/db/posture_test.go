package db

import (
	"strings"
	"testing"
)

func TestPrivateHost(t *testing.T) {
	for host, want := range map[string]bool{
		"":                                 true,
		"/var/run/postgresql":              true,
		"localhost":                        true,
		"127.0.0.1":                        true,
		"10.43.139.85":                     true,
		"192.168.1.5":                      true,
		"::1":                              true,
		"aegis-postgres":                   true,
		"postgres.aegis.svc.cluster.local": true,
		"db.internal":                      true,
		"103.45.137.125":                   false,
		"db.example.com":                   false,
		"2409:8a48::1":                     false,
	} {
		if got := privateHost(host); got != want {
			t.Errorf("privateHost(%q) = %v，应为 %v", host, got, want)
		}
	}
}

func TestPostureWarnings(t *testing.T) {
	ok := Posture{CurrentUser: "aegis_app", PrivateHost: true, ServerMaxConnections: 200, ReservedConnections: 3, PoolMaxConns: 16, StatementTimeoutMs: 30000}
	if w := postureWarnings(ok, ProfileApp); len(w) != 0 {
		t.Fatalf("合规的业务连接不该有告警：%v", w)
	}

	has := func(w []string, needle string) bool {
		for _, s := range w {
			if strings.Contains(s, needle) {
				return true
			}
		}
		return false
	}
	su := ok
	su.Superuser, su.CurrentUser = true, "zeabur_user"
	if w := postureWarnings(su, ProfileApp); !has(w, "超级用户") {
		t.Fatalf("超级用户应告警：%v", w)
	}
	// 维护连接本来就该是属主，不按超级用户告警
	if w := postureWarnings(su, ProfileMaintenance); has(w, "超级用户") {
		t.Fatalf("维护连接不按超级用户告警：%v", w)
	}
	cr := ok
	cr.CreateRole, cr.BypassRLS = true, true
	if w := postureWarnings(cr, ProfileApp); !has(w, "CREATEROLE") || !has(w, "BYPASSRLS") {
		t.Fatalf("建角色与绕过行级安全应告警：%v", w)
	}
	plain := ok
	plain.PrivateHost, plain.Host = false, "db.example.com"
	if w := postureWarnings(plain, ProfileApp); !has(w, "没有加密") {
		t.Fatalf("公网明文应告警：%v", w)
	}
	plain.TLS = true
	if w := postureWarnings(plain, ProfileApp); has(w, "没有加密") {
		t.Fatalf("加密后不该告警：%v", w)
	}
	big := ok
	big.ServerMaxConnections, big.PoolMaxConns = 100, 60
	if w := postureWarnings(big, ProfileApp); !has(w, "超过数据库可用连接") {
		t.Fatalf("池上限过大应告警：%v", w)
	}
	noTimeout := ok
	noTimeout.StatementTimeoutMs = 0
	if w := postureWarnings(noTimeout, ProfileApp); !has(w, "statement_timeout=0") {
		t.Fatalf("业务连接没有语句超时应告警：%v", w)
	}
	if w := postureWarnings(noTimeout, ProfileMaintenance); has(w, "statement_timeout") {
		t.Fatalf("维护连接不限时是设计如此：%v", w)
	}
}
