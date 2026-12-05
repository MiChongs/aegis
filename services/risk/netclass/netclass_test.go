package netclass

import (
	"net/netip"
	"testing"
)

func TestEveryOperatorLoaded(t *testing.T) {
	got := Prefixes()
	for _, o := range operators {
		if got[o.op] == 0 {
			t.Errorf("%s（%s）没有加载到地址段", o.op, o.label)
		}
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		ip   string
		want Operator
	}{
		{"223.104.196.131", CMCC},        // 移动 4G/5G 出口
		{"117.136.1.1", CMCC},            // 移动 GPRS/4G 出口
		{"::ffff:223.104.196.131", CMCC}, // IPv4 映射写法
		{"112.96.155.35", Unicom},
		{"116.162.239.160", Unicom},
		{"202.112.0.1", CERNET},
		{"8.8.8.8", ""},               // 境外
		{"203.0.113.7", ""},           // 文档保留地址
		{"10.0.0.1", ""},              // 内网
		{"240e:446:375c:7285::1", ""}, // IPv6 每户一段 /64，不算共享出口
		{"bad", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := Classify(c.ip); got != c.want {
			t.Errorf("Classify(%q) = %q，应为 %q", c.ip, got, c.want)
		}
	}
	if Label(CMCC) != "中国移动" || Label("") != "" {
		t.Fatal("Label")
	}
}

func TestKey(t *testing.T) {
	cases := []struct{ ip, device, want string }{
		{"223.104.196.131", "dev-a", "223.104.196.131#d:dev-a"},
		{" 223.104.196.131 ", " dev-a ", "223.104.196.131#d:dev-a"},
		{"223.104.196.131", "", "223.104.196.131"}, // 没有设备码：退回按地址
		{"8.8.8.8", "dev-a", "8.8.8.8"},            // 不是国内运营商出口：按地址
		{"240e:446::1", "dev-a", "240e:446::1"},
		{"", "dev-a", ""},
	}
	for _, c := range cases {
		if got := Key(c.ip, c.device); got != c.want {
			t.Errorf("Key(%q, %q) = %q，应为 %q", c.ip, c.device, got, c.want)
		}
	}
	// 同一出口上的两台设备是两个主体，同一台设备换到另一个出口也是另一个主体
	if Key("223.104.196.131", "a") == Key("223.104.196.131", "b") || Key("223.104.196.131", "a") == Key("223.104.196.48", "a") {
		t.Fatal("主体应按地址与设备区分")
	}
}

func BenchmarkLookup(b *testing.B) {
	addr := netip.MustParseAddr("223.104.196.131")
	Lookup(addr)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Lookup(addr)
	}
}
