package netgeo

import (
	"net/netip"
	"sync"
	"testing"
)

func TestLookup(t *testing.T) {
	cases := []struct {
		ip                           string
		country, province, city, isp string
		asn                          int64
	}{
		{"223.104.196.131", "CN", "山东省", "威海市", "移动", 24444},
		{"218.26.81.223", "CN", "山西省", "太原市", "联通", 4837},
		{"47.100.87.160", "CN", "上海市", "上海市", "阿里", 37963},
		{"240e:3b7:3272:d8d0:db09:c067:8d59:539e", "CN", "广东省", "深圳市", "电信", 134774},
		{"::ffff:223.104.196.131", "CN", "山东省", "威海市", "移动", 24444}, // IPv4 映射写法
		{"2409:8a00:1::/64", "CN", "北京市", "北京市", "移动", 56048},       // 关系图里 IPv6 线路的写法
	}
	for _, c := range cases {
		got := LookupIP(c.ip)
		if got.Country != c.country || got.Province != c.province || got.City != c.city || got.ISP != c.isp || got.ASN != c.asn || got.ASName == "" {
			t.Errorf("LookupIP(%q) = %+v，应为 %s %s %s %s AS%d", c.ip, got, c.country, c.province, c.city, c.isp, c.asn)
		}
	}
}

// ip2region 把港澳台写在「中国」下面：国家代码要分开，否则「境外」规则会把它们当成大陆
func TestRegionsOutsideMainland(t *testing.T) {
	if got := ParseRegion("中国|香港特别行政区|0|0|CN"); got.Country != "HK" || got.City != "" {
		t.Fatalf("香港：%+v", got)
	}
	if got := ParseRegion("中国|台湾省|台北市|0|CN"); got.Country != "TW" {
		t.Fatalf("台湾：%+v", got)
	}
	if got := ParseRegion("中国|广西|南宁市|电信|CN"); got.Province != "广西壮族自治区" {
		t.Fatalf("省份全称：%+v", got)
	}
	if got := ParseRegion("Reserved|Reserved|Reserved|0|0"); got != (Info{}) {
		t.Fatalf("保留地址：%+v", got)
	}
}

func TestUnknown(t *testing.T) {
	for _, ip := range []string{"", "bad", "10.0.0.1", "127.0.0.1"} {
		if got := LookupIP(ip); got.ASN != 0 || got.Country != "" {
			t.Errorf("LookupIP(%q) = %+v，应查不到", ip, got)
		}
	}
}

func TestConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				if LookupIP("223.104.196.131").Province != "山东省" || LookupIP("2409:8a00:1::1").ISP != "移动" {
					t.Error("并发查询结果不一致")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkLookup(b *testing.B) {
	v4, v6 := netip.MustParseAddr("223.104.196.131"), netip.MustParseAddr("240e:3b7:3272:d8d0::1")
	Warm()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Lookup(v4)
		Lookup(v6)
	}
}
