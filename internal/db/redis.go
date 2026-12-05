package db

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"runtime"
	"time"

	"aegis/internal/config"

	"github.com/redis/go-redis/extra/redisotel/v9"
	redis "github.com/redis/go-redis/v9"
)

// RedisOptions go-redis 客户端配置（纯函数，单测覆盖）。
//
// 与 go-redis 默认值不同的几处：
//   - PoolSize 有上限（默认每核 10 条，56 核的机器一个进程就能开 560 条）；
//   - ContextTimeoutEnabled：调用方 ctx 的截止时间同样约束网络读写，请求超时后不再在 Redis 上空等；
//   - 支持 ACL 用户名与 TLS（托管 Redis、跨机房），TLS 最低 1.2。
func RedisOptions(cfg config.RedisConfig) *redis.Options {
	poolSize := cfg.PoolSize
	if poolSize <= 0 {
		poolSize = config.DefaultRedisPoolSize(runtime.GOMAXPROCS(0))
	}
	opts := &redis.Options{
		Addr:                  cfg.Addr,
		Username:              cfg.Username,
		Password:              cfg.Password,
		DB:                    cfg.DB,
		PoolSize:              poolSize,
		MinIdleConns:          min(max(cfg.MinIdleConns, 0), poolSize),
		DialTimeout:           orDuration(cfg.DialTimeout, 3*time.Second),
		ReadTimeout:           orDuration(cfg.ReadTimeout, 2*time.Second),
		WriteTimeout:          orDuration(cfg.WriteTimeout, 2*time.Second),
		PoolTimeout:           orDuration(cfg.PoolTimeout, 3*time.Second),
		ConnMaxIdleTime:       orDuration(cfg.ConnMaxIdleTime, 5*time.Minute),
		ContextTimeoutEnabled: true,
		ClientName:            "aegis",
	}
	if cfg.TLS {
		serverName := cfg.TLSServerName
		if serverName == "" {
			if host, _, err := net.SplitHostPort(cfg.Addr); err == nil {
				serverName = host
			}
		}
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
	}
	return opts
}

// OpenRedis 建客户端、接上链路追踪，并 ping 一次确认可用
func OpenRedis(ctx context.Context, cfg config.RedisConfig, tracing bool) (*redis.Client, error) {
	client := redis.NewClient(RedisOptions(cfg))
	if tracing {
		// 只记命令名，不记参数（参数里有令牌、验证码）
		if err := redisotel.InstrumentTracing(client, redisotel.WithDBStatement(false)); err != nil {
			_ = client.Close()
			return nil, fmt.Errorf("redis 链路追踪接入失败：%w", err)
		}
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func orDuration(v, fallback time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return fallback
}
