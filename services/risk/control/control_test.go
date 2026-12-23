package control

import (
	"encoding/json"
	"testing"
)

func ptr[T any](v T) *T { return &v }

// 应用总开关关掉后，这个应用的每个模块、每个场景都不生效；别的应用与没有应用的请求不受影响。
func TestAppOffTurnsEverythingOff(t *testing.T) {
	off, err := Default().Apply(Patch{Enabled: ptr(false)})
	if err != nil {
		t.Fatal(err)
	}
	snap := &Snapshot{Platform: Default(), Apps: map[int64]Settings{7: off}}
	for _, m := range ModuleKeys() {
		if v := snap.Resolve(7, m, "login"); v.On || v.By != ByApp {
			t.Fatalf("%s 应由应用关闭，得到 %+v", m, v)
		}
		if !snap.Allow(8, m) || !snap.Allow(0, m) {
			t.Fatalf("%s 不该影响其它应用与平台请求", m)
		}
	}
}

// 平台关掉时应用开着也不生效；平台只关一个模块时其余照常。
func TestPlatformOverridesApp(t *testing.T) {
	platform, _ := Default().Apply(Patch{Modules: map[string]bool{ModuleGeo: false}})
	snap := &Snapshot{Platform: platform, Apps: map[int64]Settings{7: Default()}}
	if v := snap.Resolve(7, ModuleGeo, ""); v.On || v.By != ByPlatformModule {
		t.Fatalf("得到 %+v", v)
	}
	if !snap.Allow(7, ModuleDecision) {
		t.Fatal("场景决策不该受影响")
	}
	snap.Platform.Enabled = false
	for _, id := range []int64{0, 7, 9} {
		if v := snap.Resolve(id, ModuleDecision, "login"); v.On || v.By != ByPlatform {
			t.Fatalf("应用 %d 得到 %+v", id, v)
		}
	}
}

func TestScenesOff(t *testing.T) {
	app, _ := Default().Apply(Patch{ScenesOff: &[]string{"lottery", "lottery", " signin "}})
	snap := &Snapshot{Platform: Default(), Apps: map[int64]Settings{7: app}}
	if snap.AllowScene(7, "lottery") || snap.AllowScene(7, "signin") || !snap.AllowScene(7, "login") || !snap.AllowScene(8, "lottery") {
		t.Fatalf("场景开关不对：%v", app.ScenesOff)
	}
	if !snap.Allow(7, ModuleDisposal) {
		t.Fatal("关场景不影响其它模块")
	}
}

// 缺字段、旧数据、没有快照都按开启；不认识的模块拒绝写入。
func TestParseDefaults(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", `{"modules":{"gone":false}}`} {
		s, err := Parse([]byte(raw))
		if err != nil || !s.IsDefault() || len(s.Modules) != len(modules) {
			t.Fatalf("%q → %+v, %v", raw, s, err)
		}
	}
	if _, err := Default().Apply(Patch{Modules: map[string]bool{"nope": false}}); err == nil {
		t.Fatal("不认识的模块应被拒绝")
	}
	var none *Snapshot
	if !none.Allow(1, ModuleGeo) || !none.AllowScene(1, "login") {
		t.Fatal("没有快照时应全部开启")
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	off, _ := Default().Apply(Patch{Enabled: ptr(false), Reason: "压测"})
	raw, err := json.Marshal(&Snapshot{Platform: Default(), Apps: map[int64]Settings{7: off}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseSnapshot(raw)
	if err != nil || got.Allow(7, ModuleDecision) || !got.Allow(1, ModuleDecision) || got.Apps[7].Reason != "压测" {
		t.Fatalf("%+v %v", got, err)
	}
}

// Apply 不改原值（快照在多个协程里共用）
func TestApplyDoesNotMutate(t *testing.T) {
	s := Default()
	if _, err := s.Apply(Patch{Modules: map[string]bool{ModuleGeo: false}}); err != nil {
		t.Fatal(err)
	}
	if !s.IsDefault() {
		t.Fatal("原值被改了")
	}
}
