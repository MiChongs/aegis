package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	appdomain "aegis/internal/domain/app"
	"aegis/services/risk/netgeo"

	"go.uber.org/zap"
)

// 检测热路径的快照：一个应用此刻可下发的版本、人群与默认渠道，定向条件预先编译好。
// 命中快照时一次检测不查库，只有「有版本放在非默认渠道」或「规则用到会员 / 等级」时才按用户各查一次。

const (
	releaseCacheTTL = 30 * time.Second
	// releaseInvalidateChannel 任一实例改了版本、渠道或人群后，其余实例据此立即丢掉快照；
	// 没有 Redis 或消息丢失时由 TTL 兜底
	releaseInvalidateChannel = "aegis:release:invalidate"
)

type releaseSnapshot struct {
	releases         []*compiledRelease
	defaultChannelID int64
	// needsChannels 有版本放在非默认渠道，要查用户加入了哪些渠道
	needsChannels bool
	needsFacts    bool
	needsTiers    bool
	fetchedAt     time.Time
}

func (s *ReleaseService) snapshot(ctx context.Context, appID int64) (*releaseSnapshot, error) {
	s.cacheMu.RLock()
	snap, generation := s.cache[appID], s.generations[appID]
	s.cacheMu.RUnlock()
	if snap != nil && time.Since(snap.fetchedAt) < releaseCacheTTL {
		return snap, nil
	}
	// 键里带代次：失效之后到达的请求不会等到失效之前就开始的那次查询
	value, err, _ := s.loads.Do(strconv.FormatInt(appID, 10)+":"+strconv.FormatUint(generation, 10), func() (any, error) {
		loaded, err := s.loadSnapshot(context.WithoutCancel(ctx), appID)
		if err != nil {
			return nil, err
		}
		s.cacheMu.Lock()
		if s.generations[appID] == generation {
			s.cache[appID] = loaded
		}
		s.cacheMu.Unlock()
		return loaded, nil
	})
	if err != nil {
		return nil, err
	}
	return value.(*releaseSnapshot), nil
}

func (s *ReleaseService) loadSnapshot(ctx context.Context, appID int64) (*releaseSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	items, err := s.pg.ListDeliverableReleases(ctx, appID)
	if err != nil {
		return nil, err
	}
	audiences, err := s.audienceIndex(ctx, appID)
	if err != nil {
		return nil, err
	}
	snap := &releaseSnapshot{releases: compileReleases(items, audiences), fetchedAt: time.Now()}
	channel, err := s.pg.EnsureDefaultVersionChannel(ctx, appID)
	if err != nil {
		return nil, err
	}
	if channel != nil {
		snap.defaultChannelID = channel.ID
	}
	for i := range items {
		if ref := items[i].Channel; ref != nil && ref.ID != snap.defaultChannelID {
			snap.needsChannels = true
		}
		facts, tiers := targetingNeeds(&items[i].Targeting, audiences)
		snap.needsFacts, snap.needsTiers = snap.needsFacts || facts, snap.needsTiers || tiers
	}
	return snap, nil
}

func (s *ReleaseService) audienceIndex(ctx context.Context, appID int64) (map[int64]*appdomain.ReleaseAudience, error) {
	audiences, err := s.pg.ListReleaseAudiences(ctx, appID)
	if err != nil {
		return nil, err
	}
	index := make(map[int64]*appdomain.ReleaseAudience, len(audiences))
	for i := range audiences {
		index[audiences[i].ID] = &audiences[i]
	}
	return index, nil
}

// targetingNeeds 判这份定向要不要登录用户的事实。
func targetingNeeds(t *appdomain.ReleaseTargeting, audiences map[int64]*appdomain.ReleaseAudience) (facts, tiers bool) {
	facts, tiers = t.Rule.NeedsUserFacts()
	for _, id := range slices.Concat(t.AudienceIDs, t.ExcludeAudienceIDs) {
		if audience := audiences[id]; audience != nil {
			f, t := audience.Rule.NeedsUserFacts()
			facts, tiers = facts || f, tiers || t
		}
	}
	return facts, tiers
}

// Invalidate 版本、渠道、渠道成员或人群变了：丢掉本实例快照并通知其余实例。
func (s *ReleaseService) Invalidate(appID int64) {
	s.dropSnapshot(appID)
	if s.redis == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.redis.Publish(ctx, releaseInvalidateChannel, appID).Err(); err != nil {
		s.log.Warn("broadcast release invalidation failed", zap.Int64("appid", appID), zap.Error(err))
	}
}

func (s *ReleaseService) dropSnapshot(appID int64) {
	s.cacheMu.Lock()
	delete(s.cache, appID)
	s.generations[appID]++
	s.cacheMu.Unlock()
}

// watchInvalidations 订阅其余实例的失效通知；断线由 go-redis 自动重连重订阅。
func (s *ReleaseService) watchInvalidations(ctx context.Context) {
	sub := s.redis.Subscribe(ctx, releaseInvalidateChannel)
	defer func() { _ = sub.Close() }()
	messages := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-messages:
			if !ok {
				return
			}
			if appID, err := strconv.ParseInt(message.Payload, 10, 64); err == nil {
				s.dropSnapshot(appID)
			}
		}
	}
}

// viewer 这次判定里「谁在看」。只查快照里的版本真正用到的事实。
func (s *ReleaseService) viewer(ctx context.Context, appID int64, client appdomain.ReleaseClient, snap *releaseSnapshot) (*releaseViewer, error) {
	viewer := &releaseViewer{Client: enrichReleaseClient(client), DefaultChannelID: snap.defaultChannelID}
	if client.UserID <= 0 {
		return viewer, nil
	}
	if snap.needsChannels {
		ids, err := s.pg.ReleaseUserChannelIDs(ctx, appID, client.UserID)
		if err != nil {
			return nil, err
		}
		viewer.ChannelIDs = make(map[int64]bool, len(ids))
		for _, id := range ids {
			viewer.ChannelIDs[id] = true
		}
	}
	if snap.needsFacts {
		facts, err := s.pg.ReleaseUserFacts(ctx, appID, []int64{client.UserID})
		if err != nil {
			return nil, err
		}
		viewer.Facts = facts[client.UserID]
		if snap.needsTiers && viewer.Facts != nil {
			if viewer.Facts.VipTierIDs, err = s.vipTierIDs(ctx, appID, client.UserID); err != nil {
				return nil, err
			}
		}
	}
	return viewer, nil
}

func (s *ReleaseService) vipTierIDs(ctx context.Context, appID, userID int64) ([]int64, error) {
	holdings, err := s.pg.GetVipHoldings(ctx, appID, userID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(holdings.Tiers))
	for _, tier := range holdings.Tiers {
		ids = append(ids, tier.ID)
	}
	return ids, nil
}

// enrichReleaseClient 归一客户端上报，按请求 IP 补地理信息（离线库，不发请求）。
// 有 IP 时属地一律以查到的为准；没有 IP（控制台模拟）时沿用给定的值。
func enrichReleaseClient(client appdomain.ReleaseClient) appdomain.ReleaseClient {
	clip := func(value *string, limit int) { *value = truncateRunes(strings.TrimSpace(*value), limit) }
	clip(&client.Platform, 20)
	client.Platform = strings.ToLower(client.Platform)
	if client.Platform == "" {
		client.Platform = "android"
	}
	clip(&client.DeviceID, 128)
	clip(&client.DeviceModel, 64)
	clip(&client.Brand, 32)
	clip(&client.Locale, 20)
	clip(&client.Region, 20)
	clip(&client.VersionName, 64)
	clip(&client.OSName, 32)
	clip(&client.OSVersionName, 32)
	if client.IP != "" {
		info := netgeo.LookupIP(client.IP)
		client.Country, client.Province, client.City, client.ISP = info.Country, info.Province, info.City, info.ISP
		clip(&client.Country, 8)
		clip(&client.Province, 40)
		clip(&client.City, 40)
		clip(&client.ISP, 40)
	}
	if client.Region == "" {
		client.Region = client.Country
	}
	if len(client.Abis) > 8 {
		client.Abis = client.Abis[:8]
	}
	return client
}
