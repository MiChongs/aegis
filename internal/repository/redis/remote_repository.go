package redis

import (
	"context"
	"fmt"
	"time"

	redislib "github.com/redis/go-redis/v9"
)

// RemoteRepository 远程控制的计数与防重放（docs/remote-control.md#限频）。
//
// 窗口都是固定窗口（按分钟 / 小时 / 天分桶）：限频只要挡住连发与枚举，不必精确到滑动窗口。
type RemoteRepository struct {
	client    *redislib.Client
	keyPrefix string
}

// NewRemoteRepository 创建远控计数存储。
func NewRemoteRepository(client *redislib.Client, keyPrefix string) *RemoteRepository {
	return &RemoteRepository{client: client, keyPrefix: keyPrefix}
}

// HitConnect 一次发起连接：本分钟的次数加一，本小时的目标集合里加上 target。返回两个当前值。
// target 是控制端输入的目标（设备码、号码或设备号，带前缀区分），查不到的目标同样记入 —— 防枚举。
func (r *RemoteRepository) HitConnect(ctx context.Context, appID, userID int64, target string, now time.Time) (int64, int64, error) {
	minute := fmt.Sprintf("%s:remote:connect:min:%d:%d:%d", r.keyPrefix, appID, userID, now.Unix()/60)
	hour := fmt.Sprintf("%s:remote:connect:targets:%d:%d:%d", r.keyPrefix, appID, userID, now.Unix()/3600)
	pipe := r.client.TxPipeline()
	count := pipe.Incr(ctx, minute)
	pipe.Expire(ctx, minute, 2*time.Minute)
	pipe.SAdd(ctx, hour, target)
	distinct := pipe.SCard(ctx, hour)
	pipe.Expire(ctx, hour, 2*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, 0, err
	}
	return count.Val(), distinct.Val(), nil
}

// HitWindow 通用固定窗口计数：key 在 window 这一桶里加一并返回当前值。
func (r *RemoteRepository) HitWindow(ctx context.Context, name string, window time.Duration, now time.Time) (int64, error) {
	bucket := now.UnixNano() / int64(window)
	key := fmt.Sprintf("%s:remote:%s:%d", r.keyPrefix, name, bucket)
	pipe := r.client.TxPipeline()
	count := pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, window+time.Minute)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return count.Val(), nil
}

// AcquireNodeNonce 节点请求的 nonce 在 ttl 内只能用一次；返回 false 表示重放。
func (r *RemoteRepository) AcquireNodeNonce(ctx context.Context, nodeID, nonce string, ttl time.Duration) (bool, error) {
	return r.client.SetNX(ctx, fmt.Sprintf("%s:remote:nonce:%s:%s", r.keyPrefix, nodeID, nonce), "1", ttl).Result()
}
