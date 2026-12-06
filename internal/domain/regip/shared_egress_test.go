package regip

import "testing"

// 223.104.196.131 是中国移动的出口（运营商级 NAT）：带了有效设备标识时地址一侧的规则让给设备规则，
// 没带设备标识时没有别的线索区分人，地址规则照常
func TestSharedEgressCountsByDevice(t *testing.T) {
	p := enabledPolicy(t, func(p *Policy) {
		p.Penalty.Enabled = false
		p.Rules = []Rule{
			{ID: "ip", Enabled: true, Scope: ScopeIP, WindowSeconds: 86400, Limit: 3, Action: ActionReject},
			{ID: "subnet", Enabled: true, Scope: ScopeSubnet, WindowSeconds: 86400, Limit: 10, Action: ActionReject},
			{ID: "ipdev", Enabled: true, Scope: ScopeIPDevices, WindowSeconds: 3600, Limit: 3, Action: ActionChallenge},
			{ID: "dev", Enabled: true, Scope: ScopeDevice, WindowSeconds: 86400, Limit: 3, Action: ActionReject},
		}
	})
	dev := ParseDevice("a1b2c3d4e5f60718", 8)

	f := factsFor(t, p, "223.104.196.131")
	if !f.Address.Shared || !f.Address.YieldsToDevice(ScopeIP, dev) {
		t.Fatalf("应识别为共享出口：%+v", f.Address)
	}
	for _, scope := range []string{ScopeIP, ScopeSubnet, ScopeIPDevices} {
		if s := SubjectKey(scope, f.Address, dev, Location{}); s != "" {
			t.Fatalf("%s 主体 = %q，共享出口带设备时应让给设备规则", scope, s)
		}
	}
	if s := SubjectKey(ScopeDevice, f.Address, dev, Location{}); s != dev.Subject() {
		t.Fatalf("设备主体 = %q", s)
	}

	// 地址上已经很多注册也不挡，设备规则照常
	f.Device = dev
	f.Counts = map[string]int{"dev": 0}
	d := Decide(p, f)
	if d.Blocking() {
		t.Fatalf("共享出口上的正常设备被挡：%+v", d)
	}
	for _, hit := range d.Rules {
		if IPScope(hit.Scope) && (!hit.Skipped || hit.SkipReason == "") {
			t.Fatalf("%s 应跳过并说明原因：%+v", hit.RuleID, hit)
		}
	}
	f.Counts = map[string]int{"dev": 3}
	if d := Decide(p, f); d.Outcome != OutcomeReject || d.RuleID != "dev" {
		t.Fatalf("设备超限应拒绝：%+v", d)
	}

	// 共享出口但没有有效设备标识：地址规则照常
	noDev := factsFor(t, p, "223.104.196.131")
	if s := SubjectKey(ScopeIP, noDev.Address, Device{}, Location{}); s != "223.104.196.131/32" {
		t.Fatalf("无设备时地址主体 = %q", s)
	}
	noDev.Counts = map[string]int{"ip": 3, "subnet": 0}
	if d := Decide(p, noDev); d.Outcome != OutcomeReject || d.RuleID != "ip" {
		t.Fatalf("无设备时地址超限应拒绝：%+v", d)
	}

	// 普通地址带设备：地址规则照常
	plain := factsFor(t, p, "203.0.113.7")
	if plain.Address.Shared || SubjectKey(ScopeIP, plain.Address, dev, Location{}) != "203.0.113.7/32" {
		t.Fatalf("普通地址：%+v", plain.Address)
	}

	// IPv6 接入网：单个地址（/64）照常统计，网段让给设备规则
	v6 := factsFor(t, p, "240e:446:375c:7285::1")
	if v6.Address.Shared || !v6.Address.Access {
		t.Fatalf("IPv6 接入网：%+v", v6.Address)
	}
	if SubjectKey(ScopeIP, v6.Address, dev, Location{}) == "" || SubjectKey(ScopeSubnet, v6.Address, dev, Location{}) != "" {
		t.Fatal("IPv6 接入网带设备时：单个地址照常，网段让给设备规则")
	}

	// 机房地址（阿里云）：不是接入网，地址规则照常，带设备也一样
	idc := factsFor(t, p, "47.100.87.160")
	if idc.Address.Shared || idc.Address.Access || SubjectKey(ScopeIP, idc.Address, dev, Location{}) != "47.100.87.160/32" {
		t.Fatalf("机房地址：%+v", idc.Address)
	}
}
