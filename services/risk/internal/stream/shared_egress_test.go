package stream

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"aegis/services/risk/internal/bundle"
)

// 地址主体按事件的 ip_key（共享出口上的地址 + 设备）分组，网段主体不收共享出口的事件；
// 只有这两种主体的特征换对象名，部署后按新写法重建、回填 7 天
func TestSharedEgressEntities(t *testing.T) {
	def := &bundle.StreamDef{Events: []string{"register.success"}, Agg: bundle.AggCount, WindowSeconds: 86400}
	ip := bundle.Feature{Key: "ip_register_1d", Kind: bundle.FeatureStream, Entity: bundle.EntityIP, Stream: def}
	subnet := bundle.Feature{Key: "subnet_register_1d", Kind: bundle.FeatureStream, Entity: bundle.EntityIPSubnet, Stream: def}

	sql, err := SQL(ip, Target{})
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(sql, "\n")
	for _, want := range []string{"ip_key varchar", "ip_shared boolean", "coalesce(nullif(ip_key, ''), ip) AS k", "GROUP BY app_id, coalesce(nullif(ip_key, ''), ip)",
		"g.value = s.ip AND"} {
		if !strings.Contains(all, want) {
			t.Fatalf("地址主体的语句缺 %q：\n%s", want, all)
		}
	}

	sql, err = SQL(subnet, Target{})
	if err != nil {
		t.Fatal(err)
	}
	if all := strings.Join(sql, "\n"); !strings.Contains(all, "ip_subnet <> '' AND NOT coalesce(ip_shared, false)") {
		t.Fatalf("网段主体没有排除共享出口：\n%s", all)
	}

	dev := bundle.Feature{Key: "device_register_7d", Kind: bundle.FeatureStream, Entity: bundle.EntityDevice, Stream: def}
	devAll, _ := SQL(dev, Target{})
	if strings.Contains(strings.Join(devAll, "\n"), "ip_key, ''") {
		t.Fatal("设备主体不该用 ip_key 分组")
	}

	// 上一版的对象名（V=2、没有 N）
	old := func(f bundle.Feature) string {
		raw, _ := json.Marshal(struct {
			E string
			G bool
			S *bundle.StreamDef
			V int
		}{f.Entity, f.Global, f.Stream, 2})
		sum := sha256.Sum256(raw)
		return "rf_" + f.Key + "_" + hex.EncodeToString(sum[:])[:10]
	}
	if ObjectFor(ip).Base == old(ip) || ObjectFor(subnet).Base == old(subnet) {
		t.Fatal("地址与网段主体的对象名要变，部署后才会按新写法重建")
	}
	if ObjectFor(dev).Base != old(dev) {
		t.Fatal("设备主体的对象名不该变")
	}
}
