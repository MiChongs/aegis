package service

import (
	"context"

	"go.uber.org/zap"

	rewardedad "aegis/internal/domain/rewardedad"
	"aegis/pkg/timeutil"
)

// 双方确认模式的兜底结算（docs/rewarded-ads.md「只等到平台回调的观看」）。
//
// 平台回调验签通过，说明广告网络已经认定这次观看发奖；客户端上报只是补上「为哪个场景看的」。
// 有些广告网络在平台记下奖励之后，交给 SDK 的却是播放出错（腾讯广告 5002 素材下载错误），
// 或者在广告关闭之后才给奖励回调，客户端于是永远不会上报，这次观看就一直挂在待结算。
// worker 每分钟把过了 rewardedad.ClientReportGrace 仍只有回调的观看按平台的确认结算：
// 场景取客户端说过的、回调 EXTRAINFO 里的，或广告位唯一挂着的那一个；都说不清时按场景不可用拒发。
// 日限额与冷却照常判定，只对双方确认模式生效（server 模式回调一到就结算，client 模式不认回调）。

// RunServerOnlyFallback 结算一批只等到平台回调的观看，返回发放条数。
func (s *RewardedAdService) RunServerOnlyFallback(ctx context.Context, limit int) (int, error) {
	now := timeutil.Now()
	items, err := s.pg.ListRewardedAdServerOnlyPending(ctx, now.Add(-rewardedad.ClientReportGrace), limit)
	if err != nil {
		return 0, err
	}
	configs := map[int64]*rewardedad.Config{}
	granted := 0
	for _, item := range items {
		cfg, ok := configs[item.AppID]
		if !ok {
			cfg, err = s.pg.GetRewardedAdConfig(ctx, item.AppID)
			if err != nil {
				s.log.Warn("rewarded ad fallback: load config failed", zap.Int64("appid", item.AppID), zap.Error(err))
				continue
			}
			configs[item.AppID] = cfg
		}
		if cfg == nil || cfg.VerifyMode != rewardedad.VerifyDual {
			continue
		}
		policy := s.policy(cfg, now)
		policy.ServerFallback = true
		view, err := s.pg.RecordRewardedAdView(ctx, rewardedad.RecordInput{
			AppID:   item.AppID,
			TransID: item.TransID,
			Side:    rewardedad.SideFallback,
			Scene:   fallbackScene(cfg, item),
			Now:     now.UTC(),
		}, policy)
		if err != nil {
			s.log.Warn("rewarded ad fallback: settle failed", zap.Int64("appid", item.AppID),
				zap.String("transId", item.TransID), zap.Error(err))
			continue
		}
		if view.Status == rewardedad.StatusGranted {
			granted++
		}
	}
	return granted, nil
}

// fallbackScene 兜底结算时这次观看算哪个场景：客户端说过的为准，其次是回调 EXTRAINFO 里客户端带上的，
// 最后是广告位唯一挂着的场景。一个广告位挂了几个场景、回调里又没说时返回空串（拒发，不猜）。
func fallbackScene(cfg *rewardedad.Config, item rewardedad.ServerOnlyView) string {
	if item.Scene != "" {
		return item.Scene
	}
	if scene := rewardedad.SceneFromExtra(item.Extra); scene != "" {
		return scene
	}
	if scene, ok := cfg.OnlySceneForPlacement(item.PlacementID); ok {
		return scene.Key
	}
	return ""
}
