package store

import "testing"

// 旧规则的省份与城市写法换成 netgeo 的口径（全称、带国家）
func TestLegacyRegion(t *testing.T) {
	cases := []struct {
		value                      string
		city                       bool
		country, province, cityOut string
		ok                         bool
	}{
		{"CN-北京", false, "CN", "北京市", "", true},
		{"山东", false, "CN", "山东省", "", true},
		{"威海", true, "CN", "山东省", "威海市", true},
		{"不存在的地方", true, "", "", "", false},
	}
	for _, c := range cases {
		r, ok := legacyRegion(c.value, c.city)
		if ok != c.ok || r.Country != c.country || r.Province != c.province || r.City != c.cityOut {
			t.Errorf("legacyRegion(%q, %v) = %+v %v", c.value, c.city, r, ok)
		}
	}
}
