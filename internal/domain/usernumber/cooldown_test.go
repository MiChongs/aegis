package usernumber

import (
	"testing"
	"time"
)

func TestCooldownEndSubtractsBoost(t *testing.T) {
	s := DefaultSettings() // 冷却 7 天
	changed := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	want := changed.Add(7 * 24 * time.Hour)
	if end := s.CooldownEnd(&changed, 0); end == nil || !end.Equal(want) {
		t.Fatalf("no boost: %v, want %v", end, want)
	}
	if end := s.CooldownEnd(&changed, 3600); end == nil || !end.Equal(want.Add(-time.Hour)) {
		t.Fatalf("boost 1h: %v", end)
	}
	// 负数当 0（库里不会出现，防御）
	if end := s.CooldownEnd(&changed, -50); end == nil || !end.Equal(want) {
		t.Fatalf("negative boost: %v", end)
	}
	if s.CooldownEnd(nil, 0) != nil {
		t.Fatal("never changed: no cooldown")
	}
	s.CooldownDays = 0
	if s.CooldownEnd(&changed, 0) != nil {
		t.Fatal("cooldown 0: no cooldown")
	}
}

func TestNextChangeAt(t *testing.T) {
	s := DefaultSettings()
	changed := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	end := changed.Add(7 * 24 * time.Hour)
	if next := s.NextChangeAt(&changed, 0, end.Add(-time.Minute)); next == nil || !next.Equal(end) {
		t.Fatalf("cooling: %v", next)
	}
	if s.NextChangeAt(&changed, 0, end) != nil {
		t.Fatal("exactly at the end: no longer cooling")
	}
	// 加速后结束时间提前：原本还在冷却的时刻已经可以换
	if s.NextChangeAt(&changed, 2*3600, end.Add(-time.Hour)) != nil {
		t.Fatal("boosted 2h, 1h before the original end: no longer cooling")
	}
	if next := s.NextChangeAt(&changed, 3600, end.Add(-2*time.Hour)); next == nil || !next.Equal(end.Add(-time.Hour)) {
		t.Fatalf("boosted 1h: %v", next)
	}
}

func TestBoostStep(t *testing.T) {
	s := DefaultSettings()
	if s.BoostHours != 0 {
		t.Fatalf("default boostHours must be 0 (one card ends the cooldown), got %d", s.BoostHours)
	}
	// 0：一张清掉全部剩余，不足一秒向上取整
	if got := s.BoostStep(90*time.Minute + 500*time.Millisecond); got != 90*60+1 {
		t.Fatalf("end cooldown: %d", got)
	}
	if got := s.BoostStep(0); got != 0 {
		t.Fatalf("not cooling: %d", got)
	}
	if got := s.BoostStep(-time.Hour); got != 0 {
		t.Fatalf("negative remaining: %d", got)
	}
	// 大于 0：每张减这么多小时，但不超过剩余
	s.BoostHours = 24
	if got := s.BoostStep(72 * time.Hour); got != 24*3600 {
		t.Fatalf("24h step: %d", got)
	}
	if got := s.BoostStep(5 * time.Hour); got != 5*3600 {
		t.Fatalf("capped at remaining: %d", got)
	}

	// 连着用：每用一张，按 CooldownEnd 重算后剩余正好少一步，最后一张恰好结束
	changed := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	now := changed.Add(time.Hour)
	var boost int64
	cards := 0
	for next := s.NextChangeAt(&changed, boost, now); next != nil; next = s.NextChangeAt(&changed, boost, now) {
		boost += s.BoostStep(next.Sub(now))
		cards++
		if cards > 10 {
			t.Fatal("boost never ends the cooldown")
		}
	}
	if cards != 7 { // 剩 167 小时，每张 24 小时
		t.Fatalf("cards to end 167h at 24h each: %d", cards)
	}
}

func TestSettingsValidateBoostHours(t *testing.T) {
	s := DefaultSettings()
	s.BoostHours = MaxBoostHours
	if err := s.Validate(); err != nil {
		t.Fatalf("max boost hours: %v", err)
	}
	s.BoostHours = MaxBoostHours + 1
	if s.Validate() == nil {
		t.Fatal("boost hours above the limit must be rejected")
	}
	s.BoostHours = -1
	if s.Validate() == nil {
		t.Fatal("negative boost hours must be rejected")
	}
}

func TestBoostRight(t *testing.T) {
	if !ValidRight(RightBoost, 0) || ValidRight(RightBoost, 1) {
		t.Fatal("boost right is level 0 only")
	}
	if RightName(RightBoost, 0) != "冷却加速卡" {
		t.Fatalf("name: %q", RightName(RightBoost, 0))
	}
	if (Rights{Boost: 3}).Balance(RightBoost, 0) != 3 {
		t.Fatal("balance of boost")
	}
	if OriginLabel(OriginBoost) != "冷却加速" {
		t.Fatalf("origin label: %q", OriginLabel(OriginBoost))
	}
	// 加速卡不能用来自选号码
	if Accepts(RightBoost, 0, TierCommon) {
		t.Fatal("boost card must not pick a number")
	}
}

func TestBoostTitle(t *testing.T) {
	for _, c := range []struct {
		step  int64
		ended bool
		want  string
	}{
		{3600 * 24, false, "冷却缩短 24 小时"},
		{90, false, "冷却缩短 2 分钟"},
		{12345, true, "冷却已结束"},
	} {
		if got := BoostTitle(c.step, c.ended); got != c.want {
			t.Errorf("BoostTitle(%d, %v) = %q, want %q", c.step, c.ended, got, c.want)
		}
	}
}
