package config

import (
	"strings"
	"time"

	"github.com/spf13/viper"
)

// RemoteControlConfig 远程控制在主服务这一侧的进程级配置（docs/remote-control.md#环境变量）。
//
// 开关、限频、限速档位这些按应用不同的东西在应用配置里（app_remote_configs，控制台可改），
// 这里只有全站共用、要在启动时定下来的：票据签名钥匙与事件保留期。
//
// 相关环境变量：
//
//	REMOTE_TICKET_KEYS      逗号分隔的 Ed25519 种子（base64，32 字节），第一把签名、其余只在 JWKS 里供轮换；
//	                        为空时从 JWT_SECRET 派生（与一起听同一个做法，但派生出的是另一把钥匙）
//	REMOTE_EVENT_RETENTION  节点事件在库里保留多久，默认 720h（30 天），最短 24h
type RemoteControlConfig struct {
	TicketKeys string
	// DeriveSecret TicketKeys 为空时用来派生签名钥匙的主服务密钥（JWT_SECRET）。
	DeriveSecret   string
	EventRetention time.Duration
}

func loadRemoteControlConfig(v *viper.Viper, jwtSecret string) RemoteControlConfig {
	cfg := RemoteControlConfig{
		TicketKeys:     strings.TrimSpace(v.GetString("REMOTE_TICKET_KEYS")),
		DeriveSecret:   jwtSecret,
		EventRetention: v.GetDuration("REMOTE_EVENT_RETENTION"),
	}
	if cfg.EventRetention <= 0 {
		cfg.EventRetention = 30 * 24 * time.Hour
	}
	if cfg.EventRetention < 24*time.Hour {
		cfg.EventRetention = 24 * time.Hour
	}
	return cfg
}
