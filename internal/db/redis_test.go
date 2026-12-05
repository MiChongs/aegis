package db

import (
	"crypto/tls"
	"testing"
	"time"

	"aegis/internal/config"
)

func TestRedisOptions(t *testing.T) {
	o := RedisOptions(config.RedisConfig{Addr: "redis:6379", Password: "p", DB: 2})
	if o.PoolSize < 16 || o.PoolSize > 64 {
		t.Fatalf("默认连接上限应在 16–64 之间：%d", o.PoolSize)
	}
	if !o.ContextTimeoutEnabled || o.TLSConfig != nil || o.DialTimeout != 3*time.Second || o.ReadTimeout != 2*time.Second || o.PoolTimeout != 3*time.Second {
		t.Fatalf("默认值：%+v", o)
	}

	o = RedisOptions(config.RedisConfig{Addr: "cache.example.com:6380", Username: "aegis", TLS: true, PoolSize: 8, MinIdleConns: 20, ReadTimeout: 5 * time.Second})
	if o.Username != "aegis" || o.PoolSize != 8 || o.MinIdleConns != 8 || o.ReadTimeout != 5*time.Second {
		t.Fatalf("显式配置：%+v", o)
	}
	if o.TLSConfig == nil || o.TLSConfig.ServerName != "cache.example.com" || o.TLSConfig.MinVersion != tls.VersionTLS12 {
		t.Fatalf("TLS：%+v", o.TLSConfig)
	}
	o = RedisOptions(config.RedisConfig{Addr: "10.0.0.5:6380", TLS: true, TLSServerName: "redis.internal"})
	if o.TLSConfig.ServerName != "redis.internal" {
		t.Fatalf("证书主机名应取显式配置：%q", o.TLSConfig.ServerName)
	}
}
