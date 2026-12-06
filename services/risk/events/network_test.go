package events

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFillNetwork(t *testing.T) {
	cases := []struct {
		ip, device  string
		key, subnet string
		shared      bool
	}{
		{"223.104.196.131", "dev-a", "223.104.196.131#d:dev-a", "", true},
		{"223.104.196.131", "", "", "", true},                   // 没有设备码：按地址计，ip_key 留空
		{"223.104.196.131", "ua:3f2a", "", "", true},            // UA 摘要不算设备码
		{"223.104.196.131", "00000000-0000-0000", "", "", true}, // 占位值不算设备码
		{"203.0.113.7", "dev-a", "", "203.0.113.0/24", false},   // 不是大陆接入网
		{"47.100.87.160", "dev-a", "", "47.100.87.0/24", false}, // 机房
		{"240e:446:375c:7285::1", "dev-a", "240e:446:375c:7285::/64", "", false}, // IPv6 接入网：按 /64，没有网段
		{"", "dev-a", "", "", false},
	}
	for _, c := range cases {
		e := Event{IP: c.ip, DeviceID: c.device, IPSubnet: "stale"}
		e.FillNetwork()
		if e.IPKey != c.key || e.IPShared != c.shared || e.IPSubnet != c.subnet {
			t.Errorf("%s / %s：key=%q shared=%v subnet=%q，应为 %q %v %q", c.ip, c.device, e.IPKey, e.IPShared, e.IPSubnet, c.key, c.shared, c.subnet)
		}
	}

	e := Event{IP: "223.104.196.131", DeviceID: "dev-a"}
	e.FillNetwork()
	raw, _ := json.Marshal(e)
	if s := string(raw); !strings.Contains(s, `"ip_key":"223.104.196.131#d:dev-a"`) || !strings.Contains(s, `"ip_shared":true`) {
		t.Fatalf("JSON 缺新字段：%s", s)
	}
}
