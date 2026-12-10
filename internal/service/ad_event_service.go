package service

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"

	"aegis/internal/domain/adevent"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/timeutil"
)

const (
	adMetricsDefaultDays  = 7
	adMetricsMaxDays      = 90
	adMetricsMaxHourlyDay = 7
	adMetricsErrorRows    = 30
	adMetricsGroupLimit   = 50
	adUserRecentEvents    = 20
	adUserDevices         = 10
)

// AdEventService 广告事件：上报落库（账号认定）、管理端指标看板、分组、明细与单个用户的广告情况。
//
// 每条记录挂到哪个账号只看两样东西（docs/ad-metrics.md「账号绑定」）：
//
//  1. 记录自带的广告用户标识（adUserId，服务端签发、带 HMAC 签名）：它是这次广告发生时登录的账号，
//     与什么时候、以谁的身份补报无关 —— 换账号、退出登录后补报的记录仍记在发生时的账号上；
//  2. 没带标识时用上报令牌的账号，除非记录声明了不属于当前账号（anonymous，老客户端的写法）。
//
// 标识验不过签的整条按未登录记，不会退回挂到上报令牌的账号上：那多半是别人的标识。
type AdEventService struct {
	log      *zap.Logger
	pg       *pgrepo.Repository
	rewarded *RewardedAdService
}

func NewAdEventService(log *zap.Logger, pg *pgrepo.Repository, rewarded *RewardedAdService) *AdEventService {
	if log == nil {
		log = zap.NewNop()
	}
	return &AdEventService{log: log, pg: pg, rewarded: rewarded}
}

// Report 落一批广告事件。不合法的单条直接丢弃，不让一条坏数据拖累整批 ——
// 客户端会把整批从队列里删掉，报错只会让它反复重传同一批。
func (s *AdEventService) Report(ctx context.Context, input adevent.ReportInput) (*adevent.ReportResult, error) {
	if len(input.Events) > adevent.MaxBatch {
		return nil, apperrors.New(40000, http.StatusBadRequest, "每次最多上报 "+strconv.Itoa(adevent.MaxBatch)+" 条")
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	completeMs, err := s.splashCompleteMs(ctx, input.AppID)
	if err != nil {
		return nil, err
	}
	events := make([]adevent.Event, 0, len(input.Events))
	seen := map[string]bool{}
	tags := map[string]int64{}
	for _, item := range input.Events {
		event, ok := adevent.Normalize(item, input.Client, now, completeMs)
		if !ok || seen[event.EventID] {
			continue
		}
		seen[event.EventID] = true
		event.UserID, event.BindSource = s.bind(ctx, input.AppID, input.TokenUserID, item, tags)
		events = append(events, event)
	}
	recorded, err := s.pg.RecordAdEvents(ctx, input.AppID, events)
	if err != nil {
		return nil, err
	}
	return &adevent.ReportResult{Received: len(input.Events), Recorded: recorded}, nil
}

// bind 这条记录属于哪个账号。tags 缓存同一批里已经验过的标识。
func (s *AdEventService) bind(ctx context.Context, appID, tokenUserID int64, item adevent.Input, tags map[string]int64) (int64, string) {
	if token := strings.TrimSpace(item.AdUserID); token != "" {
		userID, ok := tags[token]
		if !ok {
			if s.rewarded != nil {
				userID = s.rewarded.ResolveAdUserToken(ctx, appID, token)
			}
			tags[token] = userID
		}
		if userID > 0 {
			return userID, adevent.BindTag
		}
		return 0, ""
	}
	if tokenUserID > 0 && !item.Anonymous {
		return tokenUserID, adevent.BindToken
	}
	return 0, ""
}

func (s *AdEventService) splashCompleteMs(ctx context.Context, appID int64) (int, error) {
	policy, err := s.pg.GetAdPolicy(ctx, appID)
	if err != nil {
		return 0, err
	}
	if policy == nil {
		return adevent.DefaultSplashCompleteMs, nil
	}
	return adevent.SplashCompleteMs(policy.Splash.CompleteMs), nil
}

// ── 管理端 ──

// MetricsQuery 看板的查询条件。Start / End 都给时按它们，否则取最近 Days 天（含今天）。
type MetricsQuery struct {
	adevent.Filter
	Days     int
	Interval string
	Timezone string
}

// metricsWindow 解析时区与时间窗口。
func metricsWindow(query MetricsQuery) (*time.Location, time.Time, time.Time, error) {
	loc := timeutil.DefaultLocation()
	if tz := strings.TrimSpace(query.Timezone); tz != "" {
		parsed, err := time.LoadLocation(tz)
		if err != nil {
			return nil, time.Time{}, time.Time{}, apperrors.New(40000, http.StatusBadRequest, "未知的时区："+tz)
		}
		loc = parsed
	}
	if !query.Start.IsZero() && !query.End.IsZero() {
		if !query.End.After(query.Start) {
			return nil, time.Time{}, time.Time{}, apperrors.New(40000, http.StatusBadRequest, "结束时间要晚于开始时间")
		}
		if query.End.Sub(query.Start) > adMetricsMaxDays*24*time.Hour {
			return nil, time.Time{}, time.Time{}, apperrors.New(40000, http.StatusBadRequest,
				"时间范围最长 "+strconv.Itoa(adMetricsMaxDays)+" 天")
		}
		return loc, query.Start, query.End, nil
	}
	days := query.Days
	if days <= 0 {
		days = adMetricsDefaultDays
	}
	if days > adMetricsMaxDays {
		days = adMetricsMaxDays
	}
	local := time.Now().In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return loc, today.AddDate(0, 0, -(days - 1)), today.AddDate(0, 0, 1), nil
}

// Metrics 看板：汇总与上一段同长窗口的对比、趋势、各结局、时长分布、失败原因。
func (s *AdEventService) Metrics(ctx context.Context, query MetricsQuery) (*adevent.Report, error) {
	if err := validateAdFilter(query.Filter); err != nil {
		return nil, err
	}
	loc, start, end, err := metricsWindow(query)
	if err != nil {
		return nil, err
	}
	hourly := query.Interval == "hour" || (query.Interval == "" && end.Sub(start) <= 48*time.Hour)
	if hourly && end.Sub(start) > adMetricsMaxHourlyDay*24*time.Hour {
		hourly = false
	}
	filter := query.Filter
	filter.Start, filter.End = start, end
	previous := query.Filter
	previous.Start, previous.End = start.Add(-end.Sub(start)), start

	report := &adevent.Report{Start: start, End: end, Interval: "day", Timezone: loc.String()}
	if hourly {
		report.Interval = "hour"
	}
	var current, before adevent.Counters
	var trend []adevent.Bucket
	completeMs, err := s.splashCompleteMs(ctx, query.AppID)
	if err != nil {
		return nil, err
	}
	report.SplashCompleteMs = completeMs

	group, gctx := errgroup.WithContext(ctx)
	group.Go(func() (err error) { current, err = s.pg.AdEventCounters(gctx, filter); return })
	group.Go(func() (err error) { before, err = s.pg.AdEventCounters(gctx, previous); return })
	group.Go(func() (err error) { trend, err = s.pg.AdEventTrend(gctx, filter, hourly, loc.String()); return })
	group.Go(func() (err error) {
		report.Outcomes, err = s.pg.AdEventBreakdown(gctx, filter, adevent.DimensionOutcome, loc.String(), 20)
		return
	})
	group.Go(func() (err error) {
		report.ShowDurations, report.LoadDurations, err = s.pg.AdEventDurations(gctx, filter)
		return
	})
	group.Go(func() (err error) {
		report.Errors, err = s.pg.AdEventErrors(gctx, filter, adMetricsErrorRows)
		return
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}
	report.Summary = adevent.Compute(current)
	report.Previous = adevent.Compute(before)
	report.Trend = fillAdTrend(trend, start, end, loc, hourly)
	for index := range report.Outcomes {
		report.Outcomes[index].Label = adOutcomeLabels[report.Outcomes[index].Key]
	}
	return report, nil
}

// Breakdown 按一个维度分组的指标。场景与广告位带上控制台里配的名称。
func (s *AdEventService) Breakdown(ctx context.Context, query MetricsQuery, dimension string) (*adevent.Breakdown, error) {
	if !adevent.ValidDimension(dimension) {
		return nil, apperrors.New(40000, http.StatusBadRequest, "未知的分组维度："+dimension)
	}
	if err := validateAdFilter(query.Filter); err != nil {
		return nil, err
	}
	loc, start, end, err := metricsWindow(query)
	if err != nil {
		return nil, err
	}
	filter := query.Filter
	filter.Start, filter.End = start, end
	groups, err := s.pg.AdEventBreakdown(ctx, filter, dimension, loc.String(), adMetricsGroupLimit)
	if err != nil {
		return nil, err
	}
	labels := s.dimensionLabels(ctx, query.AppID, dimension)
	for index := range groups {
		groups[index].Label = labels[groups[index].Key]
	}
	return &adevent.Breakdown{Dimension: dimension, Groups: groups}, nil
}

// ListEvents 明细。不给时间时看最近 Days 天。
func (s *AdEventService) ListEvents(ctx context.Context, query adevent.Query) (*adevent.Page[adevent.Event], error) {
	if err := validateAdFilter(query.Filter); err != nil {
		return nil, err
	}
	return s.pg.ListAdEvents(ctx, query)
}

// UserMetrics 一个用户的广告情况：全部、开屏、激励视频三组指标，最近的记录与用过的设备。
func (s *AdEventService) UserMetrics(ctx context.Context, appID, userID int64) (*adevent.UserMetrics, error) {
	result := &adevent.UserMetrics{}
	var all, splash, rewarded adevent.Counters
	group, gctx := errgroup.WithContext(ctx)
	base := adevent.Filter{AppID: appID, UserID: userID}
	group.Go(func() (err error) { all, err = s.pg.AdEventCounters(gctx, base); return })
	group.Go(func() (err error) {
		f := base
		f.Format = adevent.FormatSplash
		splash, err = s.pg.AdEventCounters(gctx, f)
		return
	})
	group.Go(func() (err error) {
		f := base
		f.Format = adevent.FormatRewarded
		rewarded, err = s.pg.AdEventCounters(gctx, f)
		return
	})
	group.Go(func() error {
		page, err := s.pg.ListAdEvents(gctx, adevent.Query{Filter: base, Page: 1, Limit: adUserRecentEvents})
		if err != nil {
			return err
		}
		result.Recent = page.Items
		return nil
	})
	group.Go(func() (err error) {
		result.Devices, result.LastShownAt, err = s.pg.UserAdDevices(gctx, appID, userID, adUserDevices)
		return
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}
	result.All = adevent.Compute(all)
	result.Splash = adevent.Compute(splash)
	result.Rewarded = adevent.Compute(rewarded)
	return result, nil
}

// ── 内部 ──

var adOutcomeLabels = map[string]string{
	adevent.OutcomeCompleted:   "正常播完",
	adevent.OutcomeSkipped:     "跳过",
	adevent.OutcomeClicked:     "点击离开",
	adevent.OutcomeLoadFailed:  "加载失败",
	adevent.OutcomeTimeout:     "加载超时",
	adevent.OutcomeShowFailed:  "展示失败",
	adevent.OutcomeCancelled:   "展示前离开",
	adevent.OutcomeUnavailable: "无法发起",
}

func (s *AdEventService) dimensionLabels(ctx context.Context, appID int64, dimension string) map[string]string {
	switch dimension {
	case adevent.DimensionFormat:
		return map[string]string{adevent.FormatSplash: "开屏", adevent.FormatRewarded: "激励视频"}
	case adevent.DimensionOutcome:
		return adOutcomeLabels
	case adevent.DimensionSignedIn:
		return map[string]string{"member": "登录用户", "guest": "未登录"}
	case adevent.DimensionScene, adevent.DimensionPlacement:
	default:
		return map[string]string{}
	}
	labels := map[string]string{}
	if dimension == adevent.DimensionScene {
		labels[adevent.SceneLaunch] = "开屏"
	}
	cfg, err := s.pg.GetRewardedAdConfig(ctx, appID)
	if err != nil {
		s.log.Warn("ad metrics: load rewarded config for labels failed", zap.Int64("appid", appID), zap.Error(err))
	}
	if cfg != nil {
		if dimension == adevent.DimensionScene {
			for _, scene := range cfg.Scenes {
				labels[scene.Key] = scene.Name
			}
		} else {
			for _, placement := range cfg.Placements {
				labels[placement.ID] = placement.Name
			}
		}
	}
	if dimension == adevent.DimensionPlacement {
		if policy, err := s.pg.GetAdPolicy(ctx, appID); err == nil && policy != nil && policy.Splash.PlacementID != "" {
			if _, ok := labels[policy.Splash.PlacementID]; !ok {
				labels[policy.Splash.PlacementID] = "开屏"
			}
		}
	}
	return labels
}

func validateAdFilter(f adevent.Filter) error {
	if f.Format != "" && !adevent.ValidFormat(f.Format) {
		return apperrors.New(40000, http.StatusBadRequest, "未知的广告形式："+f.Format)
	}
	if f.Outcome != "" && !adevent.ValidOutcome(f.Outcome) {
		return apperrors.New(40000, http.StatusBadRequest, "未知的结局："+f.Outcome)
	}
	for _, value := range []string{f.Scene, f.PlacementID, f.AppVersion, f.Platform} {
		if !adevent.ValidKey(value) {
			return apperrors.New(40000, http.StatusBadRequest, "筛选条件含不支持的字符")
		}
	}
	if len([]rune(f.NetworkName)) > 64 {
		return apperrors.New(40000, http.StatusBadRequest, "广告网络名过长")
	}
	return nil
}

// fillAdTrend 补齐窗口内没有数据的桶，按时间顺序。
func fillAdTrend(trend []adevent.Bucket, start, end time.Time, loc *time.Location, hourly bool) []adevent.Bucket {
	byKey := make(map[string]adevent.Bucket, len(trend))
	for _, bucket := range trend {
		byKey[bucket.Key] = bucket
	}
	out := []adevent.Bucket{}
	step := 24 * time.Hour
	layout := "2006-01-02"
	cursor := start.In(loc)
	if hourly {
		step = time.Hour
		layout = "2006-01-02 15:00"
		cursor = cursor.Truncate(time.Hour)
	}
	for ; cursor.Before(end); cursor = nextAdBucket(cursor, step, loc) {
		key := cursor.Format(layout)
		bucket, ok := byKey[key]
		if !ok {
			bucket = adevent.Bucket{Key: key, Metrics: adevent.Compute(adevent.Counters{})}
		}
		out = append(out, bucket)
	}
	return out
}

// nextAdBucket 下一个桶的起点。按天时用日历加一天，跨夏令时也落在当地零点。
func nextAdBucket(cursor time.Time, step time.Duration, loc *time.Location) time.Time {
	if step == 24*time.Hour {
		return time.Date(cursor.Year(), cursor.Month(), cursor.Day()+1, 0, 0, 0, 0, loc)
	}
	return cursor.Add(step)
}
