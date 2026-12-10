package adevent

import (
	"math"
	"time"
)

// Counters 一组尝试的计数，由一条 SQL 聚合出来。各比率由 Rates 统一算，前端不自己除。
type Counters struct {
	Attempts    int64 `json:"attempts"`
	Unavailable int64 `json:"unavailable"`
	// Requests 真正向平台发出的请求（不含 SDK 不可用的）。
	Requests    int64 `json:"requests"`
	Filled      int64 `json:"filled"`
	Cached      int64 `json:"cached"`
	Impressions int64 `json:"impressions"`
	Clicks      int64 `json:"clicks"`
	Completed   int64 `json:"completed"`
	Skipped     int64 `json:"skipped"`
	// ClickedOut 开屏点击后离开。
	ClickedOut int64 `json:"clickedOut"`
	Rewarded   int64 `json:"rewarded"`
	// SkippedBeforeReward 激励视频没拿到奖励就关掉的。
	SkippedBeforeReward int64 `json:"skippedBeforeReward"`
	// Granted 激励视频的观看记录在服务端已发放奖励的（按交易号对上 app_rewarded_ad_views）。
	Granted    int64 `json:"granted"`
	LoadFailed int64 `json:"loadFailed"`
	Timeouts   int64 `json:"timeouts"`
	ShowFailed int64 `json:"showFailed"`
	Cancelled  int64 `json:"cancelled"`
	// Users 独立受众：登录用户按账号、未登录按设备。
	Users int64 `json:"users"`
	// Accounts 其中登录的账号数。
	Accounts  int64   `json:"accounts"`
	Devices   int64   `json:"devices"`
	AvgLoadMs float64 `json:"avgLoadMs"`
	P50LoadMs float64 `json:"p50LoadMs"`
	P90LoadMs float64 `json:"p90LoadMs"`
	AvgShowMs float64 `json:"avgShowMs"`
	// ECPMSum 展示过的广告的 eCPM 原值之和（ToBid 口径为人民币分 / 千次展示）。
	ECPMSum float64 `json:"ecpmSum"`
	// PricedImpressions 带 eCPM 的展示数。
	PricedImpressions int64 `json:"pricedImpressions"`
}

// Rates 由计数算出的比率，均为 0–1；分母为 0 时为 0。
type Rates struct {
	// FillRate 填充率 = 填充 / 请求
	FillRate float64 `json:"fillRate"`
	// ShowRate 展示率 = 展示 / 填充
	ShowRate float64 `json:"showRate"`
	// ImpressionRate 请求到展示的整体转化 = 展示 / 请求
	ImpressionRate float64 `json:"impressionRate"`
	// CTR 点击率 = 点击 / 展示
	CTR float64 `json:"ctr"`
	// CompletionRate 正常播放率 = 正常播完 / 展示
	CompletionRate float64 `json:"completionRate"`
	// SkipRate 跳过率 = 跳过 / 展示
	SkipRate float64 `json:"skipRate"`
	// RewardRate 奖励达成率 = 得到奖励 / 展示（激励视频）
	RewardRate float64 `json:"rewardRate"`
	// GrantRate 到账率 = 服务端已发放 / 得到奖励（激励视频）
	GrantRate float64 `json:"grantRate"`
	// FailureRate 失败率 =（加载失败 + 超时 + 展示失败）/ 请求
	FailureRate float64 `json:"failureRate"`
	// TimeoutRate 超时率 = 超时 / 请求
	TimeoutRate float64 `json:"timeoutRate"`
	// CacheHitRate 预加载命中率 = 预加载就绪 / 填充
	CacheHitRate float64 `json:"cacheHitRate"`
	// ImpressionsPerUser 人均展示 = 展示 / 独立用户（登录用户按账号、未登录按设备）
	ImpressionsPerUser float64 `json:"impressionsPerUser"`
	// AvgECPM 平均 eCPM（元 / 千次展示，按分换算）
	AvgECPM float64 `json:"avgEcpm"`
	// EstimatedRevenue 预估收益（元）= Σ eCPM / 1000，按分换算
	EstimatedRevenue float64 `json:"estimatedRevenue"`
}

// Metrics 一组尝试的计数与比率。
type Metrics struct {
	Counters
	Rates
}

// Compute 由计数算比率。
func Compute(c Counters) Metrics {
	failures := c.LoadFailed + c.Timeouts + c.ShowFailed
	return Metrics{Counters: c, Rates: Rates{
		FillRate:           ratio(c.Filled, c.Requests),
		ShowRate:           ratio(c.Impressions, c.Filled),
		ImpressionRate:     ratio(c.Impressions, c.Requests),
		CTR:                ratio(c.Clicks, c.Impressions),
		CompletionRate:     ratio(c.Completed, c.Impressions),
		SkipRate:           ratio(c.Skipped, c.Impressions),
		RewardRate:         ratio(c.Rewarded, c.Impressions),
		GrantRate:          ratio(c.Granted, c.Rewarded),
		FailureRate:        ratio(failures, c.Requests),
		TimeoutRate:        ratio(c.Timeouts, c.Requests),
		CacheHitRate:       ratio(c.Cached, c.Filled),
		ImpressionsPerUser: round4(safeDiv(float64(c.Impressions), float64(c.Users))),
		AvgECPM:            round4(safeDiv(c.ECPMSum, float64(c.PricedImpressions)) / 100),
		EstimatedRevenue:   round4(c.ECPMSum / 1000 / 100),
	}}
}

// Bucket 一个时间桶（天或小时）的指标。
type Bucket struct {
	// Key 天为 YYYY-MM-DD，小时为 YYYY-MM-DD HH:00（按请求的时区）。
	Key string `json:"key"`
	Metrics
}

// Group 按某个维度分组后的一行。
type Group struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Metrics
}

// ErrorRow 失败原因排行的一行。
type ErrorRow struct {
	Format    string    `json:"format"`
	Stage     string    `json:"stage"`
	Code      string    `json:"code"`
	Message   string    `json:"message"`
	Count     int64     `json:"count"`
	Users     int64     `json:"users"`
	LastSeen  time.Time `json:"lastSeen"`
	Placement string    `json:"placementId,omitempty"`
}

// Distribution 时长分布的一档。
type Distribution struct {
	Bucket string `json:"bucket"`
	Count  int64  `json:"count"`
}

// Report 管理端看板。
type Report struct {
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Interval string    `json:"interval"`
	Timezone string    `json:"timezone"`
	Summary  Metrics   `json:"summary"`
	// Previous 紧挨着的上一段同样长的窗口，用来算环比。
	Previous Metrics  `json:"previous"`
	Trend    []Bucket `json:"trend"`
	// Outcomes 各结局的数量。
	Outcomes []Group `json:"outcomes"`
	// ShowDurations 展示时长分布（秒档）。
	ShowDurations []Distribution `json:"showDurations"`
	// LoadDurations 加载耗时分布。
	LoadDurations []Distribution `json:"loadDurations"`
	Errors        []ErrorRow     `json:"errors"`
	// SplashCompleteMs 开屏按多长的展示算正常播完。
	SplashCompleteMs int `json:"splashCompleteMs"`
}

// 分组维度。
const (
	DimensionFormat     = "format"
	DimensionScene      = "scene"
	DimensionPlacement  = "placement"
	DimensionNetwork    = "network"
	DimensionAppVersion = "app_version"
	DimensionPlatform   = "platform"
	DimensionBrand      = "brand"
	DimensionOutcome    = "outcome"
	DimensionSignedIn   = "signed_in"
	DimensionHour       = "hour"
)

// Dimensions 支持的分组维度。
func Dimensions() []string {
	return []string{DimensionFormat, DimensionScene, DimensionPlacement, DimensionNetwork,
		DimensionAppVersion, DimensionPlatform, DimensionBrand, DimensionOutcome, DimensionSignedIn, DimensionHour}
}

// ValidDimension 是否是支持的维度。
func ValidDimension(dimension string) bool {
	for _, item := range Dimensions() {
		if item == dimension {
			return true
		}
	}
	return false
}

// Breakdown 按维度分组的结果。
type Breakdown struct {
	Dimension string  `json:"dimension"`
	Groups    []Group `json:"groups"`
}

// UserMetrics 管理端看一个用户的广告情况。
type UserMetrics struct {
	All      Metrics  `json:"all"`
	Splash   Metrics  `json:"splash"`
	Rewarded Metrics  `json:"rewarded"`
	Recent   []Event  `json:"recent"`
	Devices  []string `json:"devices"`
	// LastShownAt 最近一次展示。
	LastShownAt *time.Time `json:"lastShownAt,omitempty"`
}

func ratio(part, whole int64) float64 {
	if whole <= 0 {
		return 0
	}
	return round4(float64(part) / float64(whole))
}

func safeDiv(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return a / b
}

func round4(value float64) float64 { return math.Round(value*10000) / 10000 }
