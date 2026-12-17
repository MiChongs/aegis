package netgeo

import (
	"bytes"
	"compress/gzip"
	"math"
	"testing"
)

func near(lat, lng, wantLat, wantLng float64) bool {
	return math.Abs(lat-wantLat) < 0.5 && math.Abs(lng-wantLng) < 0.5
}

func TestLookupPoint(t *testing.T) {
	cases := []struct {
		ip        string
		lat, lng  float64
		precision string
	}{
		{"223.104.196.131", 37.5, 122.1, PrecisionCity}, // 山东威海
		{"218.26.81.223", 37.87, 112.56, PrecisionCity}, // 山西太原
		{"240e:3b7:3272:d8d0:db09:c067:8d59:539e", 22.55, 114.07, PrecisionCity},
	}
	for _, c := range cases {
		got := LookupIP(c.ip)
		if got.Precision != c.precision || !near(got.Lat, got.Lng, c.lat, c.lng) {
			t.Errorf("LookupIP(%q) 坐标 %.4f,%.4f（%s），应在 %.2f,%.2f 附近（%s）", c.ip, got.Lat, got.Lng, got.Precision, c.lat, c.lng, c.precision)
		}
	}
	if got := LookupIP("10.0.0.1"); got.HasPoint() {
		t.Fatalf("内网地址不该有坐标：%+v", got)
	}
}

// 城市认不出时退到同省份、同国家的代表点，精度跟着降
func TestPointOfFallback(t *testing.T) {
	if _, _, p := PointOf("CN", "山东省", "不存在的城市"); p != PrecisionProvince && p != PrecisionCountry {
		t.Fatalf("未知城市应退到省级或国家级，得到 %q", p)
	}
	if _, _, p := PointOf("CN", "", ""); p != PrecisionCountry {
		t.Fatalf("只有国家时应是国家级，得到 %q", p)
	}
	if _, _, p := PointOf("", "", ""); p != "" {
		t.Fatalf("没有国家时不该有坐标，得到 %q", p)
	}
}

func TestParseCoordsRejectsBadRows(t *testing.T) {
	for _, row := range []string{"CN\t\t\t91\t0\tcountry\n", "CN\t\t\t1\t2\tstreet\n", "CN\t1\t2\n"} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		gz.Write([]byte(row))
		gz.Close()
		if _, err := parseCoords(buf.Bytes()); err == nil {
			t.Errorf("%q 应报错", row)
		}
	}
}
