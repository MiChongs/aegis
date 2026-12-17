package admin

import (
	"testing"

	"aegis/services/risk/geopolicy"
)

// 草稿相对生效版本的变化：新增、修改、删除分开列，阈值改过单独标出
func TestGeoChanges(t *testing.T) {
	zone := func(key, name string) geopolicy.Zone {
		return geopolicy.Zone{Key: key, Name: name, Kind: geopolicy.ZoneCircle, RadiusKM: 10}
	}
	rule := func(id string, enabled bool) geopolicy.AccessRule {
		return geopolicy.AccessRule{ID: id, Name: id, Target: geopolicy.TargetRegion, Regions: []geopolicy.Region{{Country: "CN"}}, Action: geopolicy.ActionBlock, Enabled: enabled}
	}
	live := geopolicy.Policy{Zones: []geopolicy.Zone{zone("a1", "A"), zone("b1", "B")}, Rules: []geopolicy.AccessRule{rule("r1", true)}, Anomaly: geopolicy.DefaultAnomaly()}
	draft := geopolicy.Policy{Zones: []geopolicy.Zone{zone("a1", "A2"), zone("c1", "C")}, Rules: []geopolicy.AccessRule{rule("r1", true)}, Anomaly: geopolicy.DefaultAnomaly()}
	ch := geoChanges(draft, &live)
	zones := ch["zones"].(map[string]any)
	if got := zones["added"].([]string); len(got) != 1 || got[0] != "c1" {
		t.Fatalf("新增：%v", got)
	}
	if got := zones["changed"].([]string); len(got) != 1 || got[0] != "a1" {
		t.Fatalf("修改：%v", got)
	}
	if got := zones["removed"].([]string); len(got) != 1 || got[0] != "b1" {
		t.Fatalf("删除：%v", got)
	}
	if ch["anomaly"].(bool) || !ch["dirty"].(bool) {
		t.Fatalf("阈值没改、区域改了：%v", ch)
	}
	if ch := geoChanges(live, &live); ch["dirty"].(bool) {
		t.Fatalf("与生效版本相同不算改动：%v", ch)
	}
	if ch := geoChanges(live, nil); !ch["dirty"].(bool) || !ch["anomaly"].(bool) {
		t.Fatalf("从没发布过：全部算新增：%v", ch)
	}
}
