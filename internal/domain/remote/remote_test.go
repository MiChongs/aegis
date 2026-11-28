package remote

import (
	"errors"
	"testing"
	"time"
)

func TestRemoteIDAcceptability(t *testing.T) {
	cases := map[string]bool{
		"135792468": true,
		"012345678": false, // 首位 0
		"12345678":  false, // 8 位
		"111592468": false, // 豹子
		"912345780": false, // 顺子 2345
		"987650132": false, // 降序 9876
		"131315179": false, // 1 出现 4 次
		"357575790": false, // ABABAB
		"135a92468": false,
		"246813579": true,
		"908172635": true,
	}
	for code, want := range cases {
		if got := AcceptableRemoteID(code); got != want {
			t.Errorf("%s: got %v want %v", code, got, want)
		}
	}
	for i := 0; i < 2000; i++ {
		code, err := GenerateRemoteID()
		if err != nil {
			t.Fatal(err)
		}
		if !AcceptableRemoteID(code) {
			t.Fatalf("generated an unacceptable code %s", code)
		}
	}
	if code, ok := NormalizeRemoteID(" 123 456-789 "); !ok || code != "123456789" {
		t.Fatalf("normalize: %q %v", code, ok)
	}
	for _, bad := range []string{"023456789", "12345678", "12345678x", "1234567890"} {
		if _, ok := NormalizeRemoteID(bad); ok {
			t.Errorf("%q must be rejected", bad)
		}
	}
	if FormatRemoteID("123456789") != "123 456 789" {
		t.Fatal("format")
	}
}

func TestConfigDefaultsValidateAndPatch(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default config must validate: %v", err)
	}
	if cfg.Enabled || !cfg.AllowRelay || !cfg.TURN || cfg.TicketTTLSeconds != 60 || len(cfg.Permissions) != len(KnownPermissions) {
		t.Fatalf("defaults %+v", cfg)
	}

	ttl := 120
	tiers := []TierKbps{{TierID: 5, Kbps: 0}, {TierID: 3, Kbps: 20000}}
	patched := ConfigPatch{TicketTTLSeconds: &ttl, Relay: &RelayPolicyPatch{Tiers: &tiers}}.Apply(cfg)
	if patched.TicketTTLSeconds != 120 || len(patched.Relay.Tiers) != 2 || !patched.AllowRelay || patched.Relay.MaxPairsPerGrant != 8 {
		t.Fatalf("patch must keep the fields it does not carry: %+v", patched)
	}
	if err := patched.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := patched.Relay.KbpsFor([]int64{3, 5}); got != 0 {
		t.Fatalf("tier 5 comes first and is unlimited, got %d", got)
	}
	if got := patched.Relay.KbpsFor([]int64{3}); got != 20000 {
		t.Fatalf("tier 3 → 20000, got %d", got)
	}
	patched.Relay.DefaultKbps = 4000
	if got := patched.Relay.KbpsFor(nil); got != 4000 {
		t.Fatalf("no tier → default, got %d", got)
	}

	bad := []func(c *Config){
		func(c *Config) { c.TicketTTLSeconds = 20 },
		func(c *Config) { c.TicketTTLSeconds = 301 },
		func(c *Config) { c.Permissions = []string{"keyboard", "teleport"} },
		func(c *Config) { c.RateLimit.PerMinute = 0 },
		func(c *Config) { c.Relay.Tiers = []TierKbps{{TierID: 1}, {TierID: 1}} },
		func(c *Config) { c.Relay.Tiers = []TierKbps{{TierID: 0}} },
		func(c *Config) { c.Relay.DefaultKbps = -1 },
		func(c *Config) { c.Relay.MaxPairsPerGrant = 65 },
		func(c *Config) { c.Abuse.BlockHours = 0 },
	}
	for i, mutate := range bad {
		c := DefaultConfig()
		mutate(&c)
		if err := c.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("case %d must be rejected, got %v", i, err)
		}
	}

	var stored Config
	stored.Enabled = true
	stored.FillDefaults()
	if stored.TicketTTLSeconds != 60 || stored.RateLimit.PerMinute != 20 || stored.Abuse.BlockHours != 168 || stored.Relay.Tiers == nil {
		t.Fatalf("fill defaults %+v", stored)
	}
	if err := stored.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsPatchAndPermissions(t *testing.T) {
	off := false
	mode := "click"
	perms := []string{"file", "keyboard", "keyboard", "nope"}
	got := SettingsPatch{AllowRelay: &off, ApproveMode: &mode, Permissions: &perms}.Apply(DefaultDeviceSettings())
	if got.AllowRelay || !got.Enabled || got.ApproveMode != "click" || len(got.Permissions) != 2 || got.Permissions[0] != "keyboard" {
		t.Fatalf("settings %+v", got)
	}
	bogus := "always"
	if s := (SettingsPatch{ApproveMode: &bogus}).Apply(DeviceSettings{}); s.ApproveMode != ApprovePassword {
		t.Fatalf("unknown approve mode must fall back to password, got %q", s.ApproveMode)
	}
	if p := IntersectPermissions([]string{"keyboard", "file", "terminal"}, []string{"file", "terminal", "camera"}, true); len(p) != 2 {
		t.Fatalf("intersection %v", p)
	}
	if p := IntersectPermissions([]string{"keyboard"}, nil, false); len(p) != 1 {
		t.Fatalf("unreported device keeps the app list, got %v", p)
	}
	caps := CleanCapabilities(map[string]any{"kwin": true, "display": "wayland", "nested": map[string]any{"x": 1}})
	if len(caps) != 2 || caps["kwin"] != true {
		t.Fatalf("capabilities %v", caps)
	}
}

func TestRankNodes(t *testing.T) {
	now := time.Now()
	fresh := now.Add(-10 * time.Second)
	stale := now.Add(-50 * time.Second)
	nodes := []NodeCandidate{
		{NodeID: "rly-us-1", Region: "us", Enabled: true, LastHeartbeatAt: &fresh, CapacityKbps: 1000000, LoadKbps: 1000},
		{NodeID: "rly-hk-1", Region: "hk", Enabled: true, LastHeartbeatAt: &fresh, CapacityKbps: 100000, LoadKbps: 50000},
		{NodeID: "rly-hk-2", Region: "hk", Enabled: true, LastHeartbeatAt: &fresh, CapacityKbps: 100000, LoadKbps: 10000},
		{NodeID: "rly-hk-3", Region: "hk", Enabled: true, LastHeartbeatAt: &stale, CapacityKbps: 100000},
		{NodeID: "rly-hk-4", Region: "hk", Enabled: false, LastHeartbeatAt: &fresh, CapacityKbps: 100000},
		{NodeID: "rly-hk-5", Region: "hk", Enabled: true, LastHeartbeatAt: &fresh, CapacityKbps: 100000, LoadKbps: 95000},
		{NodeID: "rly-cn-sh", Region: "cn-sh", Enabled: true, LastHeartbeatAt: &fresh, CapacityKbps: 0, LoadKbps: 0},
	}
	ranked := RankNodes(nodes, "hk", "hk", now, true)
	if len(ranked) != 4 || ranked[0].NodeID != "rly-hk-2" || ranked[1].NodeID != "rly-hk-1" {
		t.Fatalf("ranked %+v", ranked)
	}
	ranked = RankNodes(nodes, "cn", "us", now, true)
	if ranked[0].NodeID != "rly-cn-sh" {
		t.Fatalf("cn-sh matches cn and has the most room (unreported capacity counts as 1 Gbit/s): %+v", ranked)
	}
	rdv := RankNodes(nodes, "", "", now, false)
	if len(rdv) != 5 || rdv[0].NodeID != "rly-cn-sh" {
		t.Fatalf("rendezvous ranking ignores capacity and sorts by id: %+v", rdv)
	}
	if !RegionMatch("cn-sh", "cn") || !RegionMatch("cn", "cn-bj") || RegionMatch("cn", "cnx") || RegionMatch("", "cn") {
		t.Fatal("region match")
	}
	if RegionFromLocation("CN", "中国", "香港") != "hk" || RegionFromLocation("", "中国", "广东") != "cn" ||
		RegionFromLocation("US", "美国", "") != "us" || RegionFromLocation("", "", "") != "" {
		t.Fatal("region from location")
	}
	if h, p := HostPort("relay.example.com:21117"); h != "relay.example.com" || p != 21117 {
		t.Fatal("host port")
	}
	if h, p := HostPort("[2001:db8::1]:3478"); h != "2001:db8::1" || p != 3478 {
		t.Fatal("ipv6 host port")
	}
}

func TestNumberTargetAndSuccessor(t *testing.T) {
	now := time.Now()
	earlier := now.Add(-time.Hour)
	devices := []OwnedDevice{
		{ID: 1, Enabled: true, LastSeenAt: &earlier},
		{ID: 2, Enabled: false, LastSeenAt: &now},
		{ID: 3, Enabled: true, LastSeenAt: &now},
	}
	if _, ok := NumberTargetFor(devices); ok {
		t.Fatal("two enabled devices and no target → no device")
	}
	if id, ok := NumberTargetFor(devices[:2]); !ok || id != 1 {
		t.Fatal("exactly one enabled device is used")
	}
	devices[1].NumberTarget = true
	if id, ok := NumberTargetFor(devices); !ok || id != 2 {
		t.Fatal("the marked device wins")
	}
	if got := Successor(devices, 2); got != 3 {
		t.Fatalf("most recently seen enabled device takes over, got %d", got)
	}
	devices[0].Online = true
	if got := Successor(devices, 2); got != 1 {
		t.Fatalf("an online device beats a recently seen one, got %d", got)
	}
	if got := Successor([]OwnedDevice{{ID: 9, Enabled: false}}, 1); got != 0 {
		t.Fatal("no enabled device → none")
	}
}

func TestInferEnd(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	created := now.Add(-30 * time.Minute)
	clock := SessionClock{State: SessionIssued, CreatedAt: created, TicketExpiresAt: created.Add(time.Minute)}
	if end, reason, ok := InferEnd(clock, now); !ok || reason != "expired" || !end.Equal(created) {
		t.Fatalf("unused ticket: %v %s %v", end, reason, ok)
	}
	clock.LastPunchResult = "offline"
	if _, reason, _ := InferEnd(clock, now); reason != "offline" {
		t.Fatalf("punch failure becomes the reason, got %s", reason)
	}
	if _, _, ok := InferEnd(clock, created.Add(5*time.Minute)); ok {
		t.Fatal("too early to end an issued session")
	}

	lastRelay := now.Add(-3 * time.Minute)
	relay := SessionClock{State: SessionActive, CreatedAt: created, TicketExpiresAt: created.Add(time.Minute), LastRelayAt: &lastRelay}
	if end, reason, ok := InferEnd(relay, now); !ok || reason != "relay_closed" || !end.Equal(lastRelay) {
		t.Fatalf("closed relay: %v %s %v", end, reason, ok)
	}
	relay.RelayPairsOpen = 1
	if _, _, ok := InferEnd(relay, now); ok {
		t.Fatal("an open pair with recent usage keeps the session")
	}
	if _, reason, ok := InferEnd(relay, now.Add(10*time.Minute)); !ok || reason != "timeout" {
		t.Fatal("an open pair without usage for 10 minutes times out")
	}

	started := now.Add(-5 * time.Hour)
	p2p := SessionClock{State: SessionActive, CreatedAt: created, StartedAt: &started}
	if _, _, ok := InferEnd(p2p, now); ok {
		t.Fatal("p2p session within 6 hours stays")
	}
	if end, reason, ok := InferEnd(p2p, now.Add(2*time.Hour)); !ok || reason != "timeout" || !end.Equal(started) {
		t.Fatal("p2p session ends at the last evidence")
	}
	if _, _, ok := InferEnd(SessionClock{State: SessionEnded}, now); ok {
		t.Fatal("ended stays ended")
	}
}

func TestNodeEventKey(t *testing.T) {
	a := NodeEvent{Type: EventPresence, RID: "123456789", At: 1764356800000}
	b := NodeEvent{Type: EventPresence, RID: "987654321", At: 1764356800000}
	if a.Key() == b.Key() {
		t.Fatal("presence of two devices at the same millisecond must not collide")
	}
	if a.Key() != (NodeEvent{Type: EventPresence, RID: "123456789", At: 1764356800000, IP: "1.2.3.4"}).Key() {
		t.Fatal("the key ignores payload fields")
	}
	now := time.Now()
	if !(NodeEvent{At: 5}).AtTime(now).Equal(now) {
		t.Fatal("bogus at falls back")
	}
	cmd := Command{ID: "c1", Type: CommandBlock, RemoteID: "123456789", Until: &now}
	if wire := cmd.Wire(); wire["until"] != now.UnixMilli() || wire["rid"] != "123456789" {
		t.Fatalf("command wire %v", wire)
	}
}

func TestRelayPairsCountEachConnectionOnce(t *testing.T) {
	at := time.Unix(1764356800, 0)
	pairs := ApplyRelayEvent(nil, NodeEvent{Type: EventRelayOpen, UUID: "u1", Via: "tcp"}, at)
	pairs = ApplyRelayEvent(pairs, NodeEvent{Type: EventRelayUsage, UUID: "u1", BytesUp: 1000, BytesDown: 10}, at)
	pairs = ApplyRelayEvent(pairs, NodeEvent{Type: EventRelayUsage, UUID: "u1", BytesUp: 500, BytesDown: 5}, at)
	if up, down, open := RelaySummary(pairs); up != 1500 || down != 15 || open != 1 {
		t.Fatalf("increments add up: %d %d %d", up, down, open)
	}
	pairs = ApplyRelayEvent(pairs, NodeEvent{Type: EventRelayClose, UUID: "u1", BytesUp: 1500, BytesDown: 15, Reason: "closed"}, at)
	if up, down, open := RelaySummary(pairs); up != 1500 || down != 15 || open != 0 {
		t.Fatalf("the close total must not be added on top of the increments: %d %d %d", up, down, open)
	}
	// 增量丢了一条：关闭时的累计更大，取它
	pairs = ApplyRelayEvent(pairs, NodeEvent{Type: EventRelayUsage, UUID: "t1", Via: "turn", BytesUp: 10}, at)
	pairs = ApplyRelayEvent(pairs, NodeEvent{Type: EventRelayClose, UUID: "t1", BytesUp: 40, BytesDown: 4}, at)
	if up, down, _ := RelaySummary(pairs); up != 1540 || down != 19 {
		t.Fatalf("the larger of increments and total wins: %d %d", up, down)
	}
	if p := pairs["t1"]; p.Via != "turn" || p.Open || p.ClosedAt == nil {
		t.Fatalf("pair %+v", p)
	}
	legacy := ApplyRelayEvent(nil, NodeEvent{Type: EventRelayUsage, BytesUp: 7}, at)
	if _, ok := legacy["-"]; !ok {
		t.Fatal("usage without uuid is kept under -")
	}
}

func TestPairTimeoutValidation(t *testing.T) {
	for _, v := range []int{4, 301} {
		c := DefaultConfig()
		c.Relay.PairTimeoutSec = v
		if err := c.Validate(); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("pairTimeoutSec %d must be rejected", v)
		}
	}
	c := DefaultConfig()
	five := 5
	c = ConfigPatch{Relay: &RelayPolicyPatch{PairTimeoutSec: &five}}.Apply(c)
	if err := c.Validate(); err != nil || c.Relay.PairTimeoutSec != 5 || c.Relay.MaxPairsPerGrant != 8 {
		t.Fatalf("patched pair timeout %+v %v", c.Relay, err)
	}
	var stored Config
	stored.FillDefaults()
	if stored.Relay.PairTimeoutSec != DefaultPairTimeoutSec {
		t.Fatal("old configs get the default pair timeout")
	}
}
