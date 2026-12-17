package sources

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"aegis/services/risk/geopolicy"

	"github.com/redis/go-redis/v9"
)

// 登录地理画像：Redis Cluster 里每个账号一个键（JSON），risk-ingest 在登录成功后更新，risk-decision 只读。
// 一年没有登录自然过期；删号、解除风控时随主体一起删（ForgetGeoProfiles）。
const geoProfileTTL = 400 * 24 * time.Hour

// GeoProfileKey 画像键；花括号把应用与用户放进同一个哈希槽
func GeoProfileKey(appID, userID int64) string {
	return "rgeo:{" + strconv.FormatInt(appID, 10) + ":" + strconv.FormatInt(userID, 10) + "}"
}

// GeoProfiles 画像存取
type GeoProfiles struct{ rdb redis.UniversalClient }

// NewGeoProfiles 新建
func NewGeoProfiles(rdb redis.UniversalClient) *GeoProfiles { return &GeoProfiles{rdb: rdb} }

// Get 读画像；没有返回 nil, nil
func (g *GeoProfiles) Get(ctx context.Context, appID, userID int64) (*geopolicy.Profile, error) {
	raw, err := g.rdb.Get(ctx, GeoProfileKey(appID, userID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p geopolicy.Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

// Update 读-改-写（乐观锁，冲突重试三次）。fn 收到的画像不为 nil（没有时是空画像），返回 false 表示不写
func (g *GeoProfiles) Update(ctx context.Context, appID, userID int64, fn func(*geopolicy.Profile) bool) error {
	key := GeoProfileKey(appID, userID)
	var lastErr error
	for range 3 {
		lastErr = g.rdb.Watch(ctx, func(tx *redis.Tx) error {
			var p geopolicy.Profile
			raw, err := tx.Get(ctx, key).Bytes()
			switch {
			case errors.Is(err, redis.Nil):
			case err != nil:
				return err
			default:
				if err := json.Unmarshal(raw, &p); err != nil {
					return err
				}
			}
			if !fn(&p) {
				return nil
			}
			out, err := json.Marshal(&p)
			if err != nil {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, key, out, geoProfileTTL)
				return nil
			})
			return err
		}, key)
		if !errors.Is(lastErr, redis.TxFailedErr) {
			return lastErr
		}
	}
	return lastErr
}

// Delete 删画像（删号、解除风控）
func (g *GeoProfiles) Delete(ctx context.Context, appID int64, userIDs ...int64) error {
	for _, uid := range userIDs {
		if err := g.rdb.Del(ctx, GeoProfileKey(appID, uid)).Err(); err != nil {
			return err
		}
	}
	return nil
}

// GeoProfile 决策读画像
func (l *Live) GeoProfile(ctx context.Context, appID, userID int64) (*geopolicy.Profile, error) {
	if l.Geo == nil {
		return nil, nil
	}
	return l.Geo.Get(ctx, appID, userID)
}
