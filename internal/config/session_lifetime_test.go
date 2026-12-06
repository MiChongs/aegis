package config

import (
	"testing"
	"time"
)

// 未配置时取默认：访问令牌 24 小时、刷新令牌 30 天、重放宽限 60 秒。
func TestNormalizeSessionLifetimesDefaults(t *testing.T) {
	got := NormalizeSessionLifetimes(JWTConfig{RefreshReuseGrace: DefaultRefreshReuseGrace})
	if got.TTL != DefaultAccessTokenTTL || got.RefreshTTL != DefaultRefreshTokenTTL || got.RefreshReuseGrace != DefaultRefreshReuseGrace {
		t.Fatalf("默认值不对：%+v", got)
	}
}

// 刷新令牌不长于访问令牌时（旧配置 720h / 168h），实际有效期取两者之和，保证访问令牌到期时还能续期。
func TestNormalizeSessionLifetimesKeepsRefreshLongerThanAccess(t *testing.T) {
	got := NormalizeSessionLifetimes(JWTConfig{TTL: 720 * time.Hour, RefreshTTL: 168 * time.Hour})
	if got.RefreshTTL != 888*time.Hour {
		t.Fatalf("720h / 168h 应得到 888h 的刷新令牌，实际 %s", got.RefreshTTL)
	}
	got = NormalizeSessionLifetimes(JWTConfig{TTL: 24 * time.Hour, RefreshTTL: 24 * time.Hour})
	if got.RefreshTTL != 48*time.Hour {
		t.Fatalf("相等时也要长于访问令牌，实际 %s", got.RefreshTTL)
	}
	got = NormalizeSessionLifetimes(JWTConfig{TTL: 24 * time.Hour, RefreshTTL: 720 * time.Hour})
	if got.TTL != 24*time.Hour || got.RefreshTTL != 720*time.Hour {
		t.Fatalf("合理配置应原样保留，实际 %+v", got)
	}
}

// 显式设为 0 关闭宽限，负数按 0 处理。
func TestNormalizeSessionLifetimesReuseGrace(t *testing.T) {
	if got := NormalizeSessionLifetimes(JWTConfig{RefreshReuseGrace: 0}); got.RefreshReuseGrace != 0 {
		t.Fatalf("0 表示关闭，实际 %s", got.RefreshReuseGrace)
	}
	if got := NormalizeSessionLifetimes(JWTConfig{RefreshReuseGrace: -time.Second}); got.RefreshReuseGrace != 0 {
		t.Fatalf("负数按 0 处理，实际 %s", got.RefreshReuseGrace)
	}
}
