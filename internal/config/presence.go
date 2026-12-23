package config

import (
	"time"

	"github.com/spf13/viper"
)

// PresenceConfig 没有接实时连接的客户端怎么算在线：按带登录态的接口请求推断（docs/online-live.md）。
//
// 相关环境变量：
//
//	PRESENCE_HTTP_ENABLED  是否按接口请求推断在线，默认 true；关闭后只有实时连接算在线
//	PRESENCE_HTTP_WINDOW   最后一次请求之后多久仍算在线，默认 5m，取值 1m–30m
type PresenceConfig struct {
	HTTPEnabled bool
	HTTPWindow  time.Duration
}

// TouchInterval 同一台设备多久写一次 Redis：窗口的五分之一，夹在 10 秒到 1 分钟之间。
func (c PresenceConfig) TouchInterval() time.Duration {
	return min(max(c.HTTPWindow/5, 10*time.Second), time.Minute)
}

func loadPresenceConfig(v *viper.Viper) PresenceConfig {
	v.SetDefault("PRESENCE_HTTP_ENABLED", true)
	v.SetDefault("PRESENCE_HTTP_WINDOW", "5m")
	cfg := PresenceConfig{
		HTTPEnabled: v.GetBool("PRESENCE_HTTP_ENABLED"),
		HTTPWindow:  v.GetDuration("PRESENCE_HTTP_WINDOW"),
	}
	if cfg.HTTPWindow <= 0 {
		cfg.HTTPWindow = 5 * time.Minute
	}
	cfg.HTTPWindow = min(max(cfg.HTTPWindow, time.Minute), 30*time.Minute)
	return cfg
}
