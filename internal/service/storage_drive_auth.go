package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	storagedomain "aegis/internal/domain/storage"
	pgrepo "aegis/internal/repository/postgres"
	"github.com/bsm/redislock"
	redislib "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

// 网盘的登录凭据。
//
// 共同点是「用长期凭据换短期令牌」，差别在长期凭据会不会变：123 云盘、OpenList 不变；
// 阿里云盘每次刷新都换一个新的 Refresh Token；移动云盘的 Authorization 到期前要换新。
// 换新之后旧的就作废，所以新值必须写回数据库，而且同一时刻只能有一个实例在换。

const (
	storageCredentialLockTTL  = 45 * time.Second
	storageCredentialDeadline = 40 * time.Second
)

// driveSession 一次换取的结果。
type driveSession struct {
	Access    string
	ExpiresAt time.Time
	// NextSecret 长期凭据的新值；为空表示没有变
	NextSecret string
}

// driveExchange 用当前的长期凭据换取令牌。cfg 是刚从数据库读出的配置。
type driveExchange func(ctx context.Context, cfg *storagedomain.Config, secret string) (*driveSession, error)

type driveTokenCache struct {
	Access     string `json:"access"`
	SecretHash string `json:"secretHash"`
	ExpiresAt  int64  `json:"expiresAt"`
}

// storageConfigStore 凭据续期要用到的配置读写，由 postgres.Repository 实现。
type storageConfigStore interface {
	GetStorageConfigByID(ctx context.Context, id int64) (*storagedomain.Config, error)
	PatchStorageConfigData(ctx context.Context, id int64, key, expected string, patch map[string]any) (bool, error)
}

// storageCredentials 令牌缓存与长期凭据的持久化。
type storageCredentials struct {
	log       *zap.Logger
	store     storageConfigStore
	redis     *redislib.Client
	keyPrefix string
	// invalidate 凭据写回后让配置缓存失效
	invalidate func(ctx context.Context, cfg *storagedomain.Config)

	flight singleflight.Group
	mu     sync.Mutex
	memory map[string]driveTokenCache
	locks  storageLocks
}

func newStorageCredentials(log *zap.Logger, pg *pgrepo.Repository, redis *redislib.Client, keyPrefix string) *storageCredentials {
	if log == nil {
		log = zap.NewNop()
	}
	credentials := &storageCredentials{log: log, redis: redis, keyPrefix: keyPrefix, memory: map[string]driveTokenCache{},
		locks: storageLocks{redis: redis, prefix: keyPrefix}}
	if pg != nil {
		credentials.store = pg
	}
	return credentials
}

// Token 取可用的短期令牌。secretKey 是长期凭据在 config_data 里的键；
// stale 是刚被对方判为失效的令牌，非空时不会再返回它。
func (c *storageCredentials) Token(ctx context.Context, cfg *storagedomain.Config, secretKey, stale string, exchange driveExchange) (string, error) {
	cacheKey := fmt.Sprintf("%s:storage:%s:session:%d", c.keyPrefix, cfg.Provider, cfg.ID)
	usable := func(secret string) (string, bool) {
		cached, ok := c.read(ctx, cacheKey)
		if !ok || cached.Access == stale || cached.SecretHash != hashSecret(secret) || time.Now().Unix() >= cached.ExpiresAt {
			return "", false
		}
		return cached.Access, true
	}
	if access, ok := usable(configText(cfg, secretKey)); ok {
		return access, nil
	}

	result := c.flight.DoChan(cacheKey+"\x00"+hashSecret(stale), func() (any, error) {
		// 换新期间调用方取消也要做完：新凭据已经签发、旧的已经作废，中途放弃就再也登录不上了。
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), storageCredentialDeadline)
		defer cancel()
		unlock := c.lockConfig(work, cfg.ID)
		defer unlock()

		current := cfg
		if c.store != nil && cfg.ID > 0 {
			latest, err := c.store.GetStorageConfigByID(work, cfg.ID)
			if err != nil {
				return "", err
			}
			if latest != nil {
				current = latest
			}
		}
		secret := configText(current, secretKey)
		if access, ok := usable(secret); ok {
			return access, nil
		}
		session, err := exchange(work, current, secret)
		if err != nil {
			return "", err
		}
		if session.NextSecret != "" && session.NextSecret != secret {
			if err := c.persist(work, current, secretKey, secret, session.NextSecret); err != nil {
				return "", err
			}
			secret = session.NextSecret
		}
		c.write(work, cacheKey, driveTokenCache{Access: session.Access, SecretHash: hashSecret(secret), ExpiresAt: session.ExpiresAt.Unix()})
		return session.Access, nil
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case outcome := <-result:
		if outcome.Err != nil {
			return "", outcome.Err
		}
		return outcome.Val.(string), nil
	}
}

// persist 把新的长期凭据写回配置。写不进去等于丢失登录状态，所以多试几次并把失败报出来。
func (c *storageCredentials) persist(ctx context.Context, cfg *storagedomain.Config, key, previous, next string) error {
	if c.store == nil || cfg.ID <= 0 {
		return nil
	}
	var lastErr error
	for attempt := range 4 {
		if attempt > 0 {
			if err := sleepContext(ctx, time.Duration(attempt)*500*time.Millisecond); err != nil {
				break
			}
		}
		written, err := c.store.PatchStorageConfigData(ctx, cfg.ID, key, previous, map[string]any{key: next})
		if err != nil {
			lastErr = err
			continue
		}
		if !written {
			// 管理员刚换了一份新凭据：以那份为准。
			c.log.Info("存储凭据已被更新，保留现有值", zap.Int64("config_id", cfg.ID), zap.String("provider", cfg.Provider))
		}
		if c.invalidate != nil {
			c.invalidate(ctx, cfg)
		}
		return nil
	}
	c.log.Error("存储凭据续期后写回失败，需要重新登录", zap.Int64("config_id", cfg.ID), zap.String("provider", cfg.Provider), zap.Error(lastErr))
	return fmt.Errorf("保存续期后的登录凭据失败: %w", errors.Join(lastErr, ctx.Err()))
}

// lockConfig 独占一个配置的凭据：续期写回与管理员保存互斥。
func (c *storageCredentials) lockConfig(ctx context.Context, configID int64) func() {
	return c.locks.acquire(ctx, fmt.Sprintf("credential:%d", configID), storageCredentialLockTTL)
}

func (c *storageCredentials) read(ctx context.Context, key string) (driveTokenCache, bool) {
	var entry driveTokenCache
	if c.redis != nil {
		raw, err := c.redis.Get(ctx, key).Bytes()
		if err == nil && json.Unmarshal(raw, &entry) == nil && entry.Access != "" {
			return entry, true
		}
		if errors.Is(err, redislib.Nil) {
			return driveTokenCache{}, false
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.memory[key]
	return entry, ok
}

func (c *storageCredentials) write(ctx context.Context, key string, entry driveTokenCache) {
	c.mu.Lock()
	c.memory[key] = entry
	c.mu.Unlock()
	if c.redis == nil {
		return
	}
	ttl := time.Until(time.Unix(entry.ExpiresAt, 0))
	if raw, err := json.Marshal(entry); err == nil && ttl > 0 {
		_ = c.redis.Set(ctx, key, raw, ttl).Err()
	}
}

func configText(cfg *storagedomain.Config, key string) string {
	text, _ := cfg.ConfigData[key].(string)
	return text
}

func hashSecret(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:12])
}

// storageLocks 跨实例互斥（Redis），没有 Redis 或它暂时不可用时只在进程内互斥。
type storageLocks struct {
	redis  *redislib.Client
	prefix string
	local  sync.Map
}

// acquire 取得锁并返回释放函数。等到上下文结束还拿不到时照样往下走，由调用方的复查兜底。
func (l *storageLocks) acquire(ctx context.Context, name string, ttl time.Duration) func() {
	slot, _ := l.local.LoadOrStore(name, make(chan struct{}, 1))
	gate := slot.(chan struct{})
	held := false
	select {
	case gate <- struct{}{}:
		held = true
	case <-ctx.Done():
	}
	var lock *redislock.Lock
	if l.redis != nil && held {
		obtained, err := redislock.New(l.redis).Obtain(ctx, l.prefix+":storage:lock:"+name, ttl,
			&redislock.Options{RetryStrategy: redislock.LinearBackoff(150 * time.Millisecond)})
		if err == nil {
			lock = obtained
		}
	}
	return func() {
		if lock != nil {
			_ = lock.Release(context.WithoutCancel(ctx))
		}
		if held {
			<-gate
		}
	}
}
