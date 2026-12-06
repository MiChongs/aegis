package engine

import (
	"context"
	"sort"
	"strings"
	"testing"

	"aegis/services/risk/internal/bundle"
)

// streamRecordingSources 同时记下滑窗计数与流式特征的查询
type streamRecordingSources struct {
	recordingSources
	streams []LookupQuery
}

func (r *streamRecordingSources) Stream(_ context.Context, q []LookupQuery) (map[string]float64, error) {
	r.streams = append(r.streams, q...)
	return nil, nil
}

// 223.104.196.131 是中国移动的出口（运营商级 NAT），203.0.113.7 是文档保留地址（不属于任何国内运营商）
func TestSharedEgressCounters(t *testing.T) {
	vel := func(key, entity, agg, of string) bundle.Feature {
		return bundle.Feature{Key: key, Kind: bundle.FeatureVelocity, Entity: entity,
			Velocity: &bundle.VelocityDef{WindowSeconds: 3600, Agg: agg, DistinctOf: of, AllScenes: true}}
	}
	stream := func(key, entity string) bundle.Feature {
		return bundle.Feature{Key: key, Kind: bundle.FeatureStream, Entity: entity,
			Stream: &bundle.StreamDef{Events: []string{"register.success"}, Agg: bundle.AggCount, WindowSeconds: 86400}}
	}
	p := compileTest(t, bundle.Bundle{
		Scene: bundle.Scene{Key: "login"},
		Features: []bundle.Feature{
			vel("ip_req", bundle.EntityIP, bundle.AggCount, ""),
			vel("ip_accounts", bundle.EntityIP, bundle.AggDistinct, bundle.EntityAccount),
			vel("subnet_accounts", bundle.EntityIPSubnet, bundle.AggDistinct, bundle.EntityAccount),
			vel("account_ips", bundle.EntityAccount, bundle.AggDistinct, bundle.EntityIP),
			stream("ip_reg", bundle.EntityIP),
			stream("subnet_reg", bundle.EntityIPSubnet),
		},
	})
	run := func(ip, device string) (map[string]VelocityQuery, map[string]string, *Result) {
		src := &streamRecordingSources{}
		res, err := p.Evaluate(context.Background(), Request{Scene: "login", AppID: 1, UserID: 7, Account: "bob", IP: ip, Device: Device{ID: device}}, src, Options{DecisionID: "d"})
		if err != nil {
			t.Fatal(err)
		}
		vq := map[string]VelocityQuery{}
		for _, q := range src.got {
			vq[q.Feature] = q
		}
		sq := map[string]string{}
		for _, q := range src.streams {
			sq[q.Feature] = q.Key
		}
		return vq, sq, res
	}

	// 共享出口 + 设备码：地址按「地址#d:设备码」计，索引仍挂在地址上；网段不计；去重成员还是地址本身
	vq, sq, res := run("223.104.196.131", "dev-a")
	if !res.Env.Net.Shared || res.Env.Net.Operator != "cmcc" {
		t.Fatalf("net = %+v，应为中国移动共享出口", res.Env.Net)
	}
	for _, f := range []string{"ip_req", "ip_accounts"} {
		q, ok := vq[f]
		if !ok || !strings.Contains(q.Key, "223.104.196.131#d:dev-a") || q.Subject != "i:223.104.196.131" {
			t.Fatalf("%s = %+v，主体应为地址 + 设备、索引挂在地址上", f, q)
		}
	}
	if _, ok := vq["subnet_accounts"]; ok {
		t.Fatal("共享出口不应按网段计数")
	}
	if q := vq["account_ips"]; q.Distinct != "223.104.196.131" || q.Member != "i:223.104.196.131" {
		t.Fatalf("account_ips = %+v，去重成员应是地址本身", q)
	}
	if k := sq["ip_reg"]; !strings.HasSuffix(k, ":223.104.196.131#d:dev-a") {
		t.Fatalf("ip_reg 键 = %q，应按地址 + 设备读", k)
	}
	if _, ok := sq["subnet_reg"]; ok {
		t.Fatal("共享出口不应读网段流式特征")
	}
	// 同一出口上的另一台设备是另一个主体
	other, _, _ := run("223.104.196.131", "dev-b")
	if other["ip_accounts"].Key == vq["ip_accounts"].Key {
		t.Fatal("同一出口的两台设备不应共用计数")
	}

	// 共享出口但没有设备码：没有别的线索区分人，退回按地址计；网段照样不计
	vq, sq, _ = run("223.104.196.131", "")
	if q := vq["ip_accounts"]; strings.Contains(q.Key, "#d:") || !strings.Contains(q.Key, "223.104.196.131") {
		t.Fatalf("无设备码时 ip_accounts 键 = %q，应按地址", q.Key)
	}
	if _, ok := vq["subnet_accounts"]; ok {
		t.Fatal("共享出口不应按网段计数")
	}

	// 普通地址：一切照旧
	vq, sq, res = run("203.0.113.7", "dev-a")
	if res.Env.Net.Shared || res.Env.Net.Operator != "" {
		t.Fatalf("net = %+v，不应是共享出口", res.Env.Net)
	}
	if q := vq["ip_accounts"]; strings.Contains(q.Key, "#d:") || q.Subject != "i:203.0.113.7" {
		t.Fatalf("ip_accounts = %+v，应按地址计", q)
	}
	if q, ok := vq["subnet_accounts"]; !ok || q.Subject != "n:203.0.113.0/24" {
		t.Fatalf("subnet_accounts = %+v，应按网段计", q)
	}
	if k := sq["subnet_reg"]; !strings.HasSuffix(k, ":203.0.113.0/24") {
		t.Fatalf("subnet_reg 键 = %q", k)
	}

	// 运营商地址段里的机房（北京电信 IDC 里的 UCloud）：不是共享出口，按地址、按网段照常计
	vq, _, res = run("106.75.0.1", "dev-a")
	if res.Env.Net.Shared || !res.Env.Net.Datacenter {
		t.Fatalf("net = %+v，应为机房、不是共享出口", res.Env.Net)
	}
	if q := vq["ip_accounts"]; strings.Contains(q.Key, "#d:") {
		t.Fatalf("机房地址 ip_accounts 键 = %q，应按地址", q.Key)
	}
	if q, ok := vq["subnet_accounts"]; !ok || q.Subject != "n:106.75.0.0/24" {
		t.Fatalf("机房地址 subnet_accounts = %+v，应按网段计", q)
	}

	// IPv6 接入网：按所在的 /64 计（换隐私地址不换主体），不按网段计
	vq, sq, res = run("240e:3b7:3272:d8d0:db09:c067:8d59:539e", "dev-a")
	if res.Env.Net.Shared || !res.Env.Net.IPv6 || res.Env.Net.Operator != "chinanet" || res.Env.Net.Subnet != "" {
		t.Fatalf("net = %+v", res.Env.Net)
	}
	if q := vq["ip_accounts"]; !strings.Contains(q.Key, "240e:3b7:3272:d8d0::/64") {
		t.Fatalf("IPv6 ip_accounts 键 = %q，应按 /64", q.Key)
	}
	if k := sq["ip_reg"]; !strings.HasSuffix(k, ":240e:3b7:3272:d8d0::/64") {
		t.Fatalf("IPv6 ip_reg 键 = %q，应按 /64", k)
	}
	if _, ok := vq["subnet_accounts"]; ok {
		t.Fatal("IPv6 接入网不应按网段计数")
	}
}

// 属地、ASN、机房与 Tor 按地址离线查；调用方给了属地时整组用调用方的（控制台模拟器）
func TestBuildNet(t *testing.T) {
	n := BuildNet("47.100.87.160", Geo{})
	if n.Country != "CN" || n.Province != "上海市" || n.ISP != "阿里" || n.ASN != 37963 || n.ASName == "" || !n.Datacenter || !n.Mainland || n.Shared || n.Subnet != "47.100.87.0/24" {
		t.Fatalf("阿里云：%+v", n)
	}
	n = BuildNet("223.104.196.131", Geo{})
	if n.Province != "山东省" || n.City != "威海市" || n.ISP != "移动" || n.Datacenter || !n.Shared || n.Subnet != "" {
		t.Fatalf("移动出口：%+v", n)
	}
	n = BuildNet("223.104.196.131", Geo{Country: "US", Proxy: true})
	if n.Country != "US" || n.Province != "" || n.ASN != 0 || !n.Proxy || !n.Shared {
		t.Fatalf("调用方给了属地：%+v", n)
	}
	if n = BuildNet("", Geo{Datacenter: true}); !n.Datacenter || n.Country != "" {
		t.Fatalf("没有地址：%+v", n)
	}
}

func TestSharedEgressExpression(t *testing.T) {
	p := compileTest(t, bundle.Bundle{
		Scene: bundle.Scene{Key: "login"},
		Rules: []bundle.Rule{
			{Key: "shared", Name: "共享出口", Dimension: bundle.DimNetwork, Expr: `net.shared && net.operator == "cmcc"`, Score: 10, Mode: bundle.ModeEnforce},
		},
	})
	for ip, want := range map[string]bool{"223.104.196.131": true, "203.0.113.7": false, "240e:446::1": false} {
		res, err := p.Evaluate(context.Background(), Request{Scene: "login", AppID: 1, IP: ip}, NopSources{}, Options{DecisionID: "d"})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(res.Hits) == 1; got != want {
			t.Errorf("%s 命中 = %v，应为 %v", ip, got, want)
		}
	}
}

func TestSharedEgressNotBanned(t *testing.T) {
	b := bundle.Bundle{
		Scene: bundle.Scene{Key: "login", Enforcement: bundle.Enforcement{Targets: []string{"device", "ip", "firewall"}, DurationSeconds: 3600, AutoBanAllowed: true}},
		Rules: []bundle.Rule{{Key: "ban_all", Name: "封禁", Dimension: bundle.DimDevice, Expr: "true", Mode: bundle.ModeEnforce, Decision: bundle.ActionBan}},
	}
	p := compileTest(t, b)
	commands := func(ip string) []string {
		res, err := p.Evaluate(context.Background(), Request{Scene: "login", AppID: 1, IP: ip, Device: Device{ID: "dev-a"}}, NopSources{}, Options{DecisionID: "d"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Action != bundle.ActionBan {
			t.Fatalf("action = %s，应为 ban", res.Action)
		}
		var out []string
		for _, c := range res.Commands {
			out = append(out, c.Kind+"/"+c.Target)
		}
		sort.Strings(out)
		return out
	}
	if got := strings.Join(commands("223.104.196.131"), ","); got != "list_add/device" {
		t.Fatalf("共享出口的处置 = %s，只应拉黑设备", got)
	}
	if got := strings.Join(commands("203.0.113.7"), ","); got != "firewall_ban/ip,list_add/device,list_add/ip" {
		t.Fatalf("普通地址的处置 = %s", got)
	}
}
