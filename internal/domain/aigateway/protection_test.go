package aigateway

import (
	"bytes"
	"testing"
	"time"
)

func TestWelcomeRestriction(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	id := NewWelcomeIdentity(1, "::ffff:192.0.2.1", " client ")
	other := NewWelcomeIdentity(1, "192.0.2.1", "client")
	if !bytes.Equal(id.IPHash, other.IPHash) || !bytes.Equal(id.DeviceHash, other.DeviceHash) || bytes.Equal(id.IPHash, NewWelcomeIdentity(2, "192.0.2.1", "client").IPHash) {
		t.Fatal("地址规范化或应用隔离错误")
	}
	w := WelcomeGift{RequireOAuth: true, MinAccountHours: 24, IPDailyLimit: 2, DeviceDailyLimit: 1, AppDailyLimit: 5}
	eligible := WelcomeFacts{HasOAuth: true, CreatedAt: now.Add(-24 * time.Hour), IPClaims: 1, AppClaims: 4}
	if reason := w.WelcomeRestriction(now, id, eligible); reason != "" {
		t.Fatal(reason)
	}
	for _, change := range []func(*WelcomeFacts){
		func(f *WelcomeFacts) { f.CreatedAt = f.CreatedAt.Add(time.Second) }, func(f *WelcomeFacts) { f.HasOAuth = false },
		func(f *WelcomeFacts) { f.IPClaims++ }, func(f *WelcomeFacts) { f.DeviceClaims++ }, func(f *WelcomeFacts) { f.AppClaims++ },
	} {
		f := eligible
		change(&f)
		if w.WelcomeRestriction(now, id, f) == "" {
			t.Fatalf("应限制领取 %+v", f)
		}
	}
	for _, invalid := range []WelcomeIdentity{NewWelcomeIdentity(1, "bad", "client"), NewWelcomeIdentity(1, "192.0.2.1", " ")} {
		if w.WelcomeRestriction(now, invalid, eligible) == "" {
			t.Fatal("缺少必要标识")
		}
	}
}

func TestAIProtectionSettings(t *testing.T) {
	for _, change := range []func(*Settings){
		func(s *Settings) { s.Welcome.IPDailyLimit = -1 }, func(s *Settings) { s.Welcome.DeviceDailyLimit = 1000001 },
		func(s *Settings) { s.Welcome.AppDailyLimit = -1 }, func(s *Settings) { s.Welcome.MinAccountHours = 8761 },
		func(s *Settings) { s.DisconnectGuard.WindowMinutes = 0 }, func(s *Settings) { s.DisconnectGuard.CooldownMinutes = 10081 },
		func(s *Settings) { s.DisconnectGuard.Threshold = -1 },
	} {
		s := DefaultSettings()
		change(&s)
		if _, err := NormalizeSettings(s); err == nil {
			t.Fatalf("应拒绝设置 %+v", s)
		}
	}
}
