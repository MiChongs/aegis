package netclass

import (
	"net/netip"
	"testing"
)

func TestDataLoads(t *testing.T) {
	got := Prefixes()
	for _, o := range operators {
		if got[string(o.op)] == 0 {
			t.Errorf("%s（%s）没有加载到地址段", o.op, o.label)
		}
	}
	for _, k := range []string{"mainland", "hosting", "tor"} {
		if got[k] == 0 {
			t.Errorf("%s 没有加载到地址段", k)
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
		{"2409:8a00:1::1", CMCC}, // IPv6 也认运营商
		{"240e:3b7:3272:d8d0::1", Chinanet},
		{"8.8.8.8", ""},     // 境外
		{"203.0.113.7", ""}, // 文档保留地址
		{"10.0.0.1", ""},    // 内网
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

// 接入网与机房：运营商地址里的 IDC、云厂商的地址都是机房，不当共享出口
func TestHostingAndShared(t *testing.T) {
	cases := []struct {
		ip              string
		hosting, shared bool
	}{
		{"223.104.196.131", false, true}, // 移动手机出口
		{"39.151.96.29", false, true},    // 河南移动
		{"218.26.81.223", false, true},   // 山西联通
		{"14.24.225.19", false, true},    // 广东电信
		{"47.100.87.160", true, false},   // 阿里云
		{"119.29.29.29", true, false},    // 腾讯云
		{"121.36.0.1", true, false},      // 华为云
		{"106.75.0.1", true, false},      // 北京电信 IDC 里的 UCloud（运营商地址，但属于机房）
		{"120.92.0.1", true, false},      // 金山云（联通地址段）
		{"114.114.114.114", true, false}, // 公共 DNS 机房
		{"8.8.8.8", true, false},         // 境外云
		{"2409:8a00:1::1", false, false}, // IPv6 接入网按 /64 区分到户，不是共享出口
		{"10.0.0.1", false, false},       // 内网
	}
	for _, c := range cases {
		addr := netip.MustParseAddr(c.ip)
		if got := Hosting(addr); got != c.hosting {
			t.Errorf("Hosting(%s) = %v，应为 %v", c.ip, got, c.hosting)
		}
		if got := Shared(c.ip); got != c.shared {
			t.Errorf("Shared(%s) = %v，应为 %v", c.ip, got, c.shared)
		}
	}
	if !Mainland(netip.MustParseAddr("223.104.196.131")) || Mainland(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("Mainland")
	}
}

func TestKeyAndLine(t *testing.T) {
	cases := []struct{ ip, device, want string }{
		{"223.104.196.131", "dev-a", "223.104.196.131#d:dev-a"},
		{" 223.104.196.131 ", " dev-a ", "223.104.196.131#d:dev-a"},
		{"::ffff:223.104.196.131", "dev-a", "223.104.196.131#d:dev-a"},
		{"223.104.196.131", "", "223.104.196.131"}, // 没有设备码：退回按地址
		{"8.8.8.8", "dev-a", "8.8.8.8"},            // 机房：按地址
		{"47.100.87.160", "dev-a", "47.100.87.160"},
		{"240e:3b7:3272:d8d0:db09:c067:8d59:539e", "dev-a", "240e:3b7:3272:d8d0::/64"}, // IPv6 按 /64
		{"240e:3b7:3272:d8d0::1", "", "240e:3b7:3272:d8d0::/64"},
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
	if Line("2409:8a00:1::/64") != "2409:8a00:1::/64" || Line("1.2.3.4") != "1.2.3.4" {
		t.Fatal("Line")
	}
}

func TestSubnet(t *testing.T) {
	cases := []struct{ ip, want string }{
		{"223.104.196.131", ""},       // 接入网：网段里是互不相关的用户
		{"2409:8a00:1::1", ""},        // IPv6 接入网同理
		{"47.100.87.160", "47.100.87.0/24"},
		{"2001:4860:4860::8888", "2001:4860:4860::/56"},
		{"bad", ""},
	}
	for _, c := range cases {
		if got := Subnet(c.ip); got != c.want {
			t.Errorf("Subnet(%q) = %q，应为 %q", c.ip, got, c.want)
		}
	}
}

func BenchmarkKey(b *testing.B) {
	Key("223.104.196.131", "dev")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Key("223.104.196.131", "dev")
	}
}
