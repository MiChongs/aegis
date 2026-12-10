// Package adevent 广告事件与指标：每一次广告尝试（开屏、激励视频）走到了漏斗的哪一步，
// 以及由此算出的填充率、展示率、点击率、正常播放率、跳过率等（docs/ad-metrics.md）。
//
// 客户端只报事实（加载到了没有、展示了没有、点了没有、播完了没有、在哪一步失败），
// 结局（Outcome）由服务端用 Classify 一处判定，老客户端的开屏记录也走同一个判定。
package adevent

import "time"

// 广告形式。
const (
	FormatSplash   = "splash"
	FormatRewarded = "rewarded"
)

// SceneLaunch 开屏的场景标识。
const SceneLaunch = "launch"

// 一次尝试的结局。
const (
	// OutcomeCompleted 展示后正常播完：激励视频播到结尾，开屏倒计时走完。
	OutcomeCompleted = "completed"
	// OutcomeSkipped 展示后提前关闭。
	OutcomeSkipped = "skipped"
	// OutcomeClicked 点击后离开（开屏点击即结束）。激励视频点击不结束播放，只记 Clicked。
	OutcomeClicked = "clicked"
	// OutcomeLoadFailed 加载失败或没有填充（含 SDK 初始化失败）。
	OutcomeLoadFailed = "load_failed"
	// OutcomeTimeout 加载超时。
	OutcomeTimeout = "timeout"
	// OutcomeShowFailed 加载到了但展示或播放失败。
	OutcomeShowFailed = "show_failed"
	// OutcomeCancelled 展示前页面没了（用户离开、页面销毁），不是广告的问题。
	OutcomeCancelled = "cancelled"
	// OutcomeUnavailable 广告 SDK 不可用：未同意广告服务、设备不支持、无法启动。没有向平台发出请求。
	OutcomeUnavailable = "unavailable"
)

// 客户端报来的这次尝试怎么结束的。
const (
	ResultOK          = "ok"
	ResultFailed      = "failed"
	ResultTimeout     = "timeout"
	ResultCancelled   = "cancelled"
	ResultUnavailable = "unavailable"
)

// 失败或中止在哪一步。
const (
	StageInit = "init"
	StageLoad = "load"
	StageShow = "show"
)

// 账号是怎么认出来的。
const (
	// BindTag 记录自带的广告用户标识（发生时登录的账号，带签名），与上报时登录的是谁无关。
	BindTag = "tag"
	// BindToken 上报时的令牌（记录没有带标识、也没有声明不属于当前账号）。
	BindToken = "token"
)

// 规模上界。
const (
	MaxBatch = 50
	// MaxAge 离线攒下的记录最多补报多久以前的。
	MaxAge = 7 * 24 * time.Hour
	// DefaultSplashCompleteMs 开屏展示多久算正常播完（主流网络的开屏倒计时为 5 秒，留半秒余量）。
	DefaultSplashCompleteMs = 4500
	MinSplashCompleteMs     = 1000
	MaxSplashCompleteMs     = 30000
	// MaxMillis 耗时上限，超过的多半是时钟跳变。
	MaxMillis = 10 * 60 * 1000
)

// Input 客户端上报的一次尝试。布尔量都是「发生过没有」。
type Input struct {
	EventID     string
	Format      string
	Scene       string
	PlacementID string
	// AdUserID 发生时登录账号的广告用户标识（/ads/policy 或 /ads/rewarded 下发的那一个）。
	AdUserID string
	// Anonymous 发生时没有登录，或登录的不是上报时的账号（老客户端的写法；新客户端带 AdUserID）。
	Anonymous bool

	Result      string
	Stage       string
	Loaded      bool
	Cached      bool
	Shown       bool
	Clicked     bool
	Completed   bool
	Rewarded    bool
	Verified    *bool
	TransID     string
	ErrorCode   string
	ErrorMsg    string
	LoadMs      int
	ShowMs      int
	NetworkID   string
	NetworkName string
	NetworkPID  string
	ECPM        string
	Currency    string
	AppVersion  string
	OccurredAt  *time.Time
}

// Client 上报请求带来的客户端信息（请求头），记录自己没带时用它。
type Client struct {
	DeviceID   string
	ClientIP   string
	AppVersion string
	Platform   string
	OSVersion  string
	Brand      string
}

// ReportInput 一批上报。TokenUserID 是上报令牌所属的账号，未登录为 0。
type ReportInput struct {
	AppID       int64
	TokenUserID int64
	Client      Client
	Events      []Input
	Now         time.Time
}

// ReportResult 上报结果。重复的 eventId 不算新增。
type ReportResult struct {
	Received int `json:"received"`
	Recorded int `json:"recorded"`
}

// Event 一次广告尝试（落库的样子）。
type Event struct {
	ID                 int64     `json:"id"`
	AppID              int64     `json:"appid"`
	UserID             int64     `json:"userId,omitempty"`
	Account            string    `json:"account,omitempty"`
	BindSource         string    `json:"bindSource,omitempty"`
	EventID            string    `json:"eventId"`
	DeviceID           string    `json:"deviceId,omitempty"`
	Format             string    `json:"format"`
	Scene              string    `json:"scene"`
	PlacementID        string    `json:"placementId"`
	Outcome            string    `json:"outcome"`
	FailStage          string    `json:"failStage,omitempty"`
	Loaded             bool      `json:"loaded"`
	Cached             bool      `json:"cached"`
	Shown              bool      `json:"shown"`
	Clicked            bool      `json:"clicked"`
	Completed          bool      `json:"completed"`
	Skipped            bool      `json:"skipped"`
	Rewarded           bool      `json:"rewarded"`
	RewardVerified     *bool     `json:"rewardVerified,omitempty"`
	TransID            string    `json:"transId,omitempty"`
	ErrorCode          string    `json:"errorCode,omitempty"`
	ErrorMessage       string    `json:"errorMessage,omitempty"`
	LoadMs             int       `json:"loadMs"`
	ShowMs             int       `json:"showMs"`
	NetworkID          string    `json:"networkId,omitempty"`
	NetworkName        string    `json:"networkName,omitempty"`
	NetworkPlacementID string    `json:"networkPlacementId,omitempty"`
	ECPM               float64   `json:"ecpm"`
	Currency           string    `json:"currency,omitempty"`
	AppVersion         string    `json:"appVersion,omitempty"`
	Platform           string    `json:"platform,omitempty"`
	OSVersion          string    `json:"osVersion,omitempty"`
	DeviceBrand        string    `json:"deviceBrand,omitempty"`
	ClientIP           string    `json:"clientIp,omitempty"`
	OccurredAt         time.Time `json:"occurredAt"`
	CreatedAt          time.Time `json:"createdAt"`
	// RewardStatus 激励视频对应的观看记录在服务端的结论（granted / rejected / pending），只在列表里填。
	RewardStatus string `json:"rewardStatus,omitempty"`
	// RewardReason 观看记录未发放的原因。
	RewardReason string `json:"rewardReason,omitempty"`
	// GrantedAt 观看记录发放的时间。
	GrantedAt *time.Time `json:"grantedAt,omitempty"`
}

// Filter 指标与明细共用的筛选条件。
type Filter struct {
	AppID       int64
	Format      string
	Scene       string
	PlacementID string
	NetworkName string
	AppVersion  string
	Platform    string
	Outcome     string
	UserID      int64
	// SignedIn 为空不筛；true 只看登录用户的，false 只看未登录的。
	SignedIn *bool
	Start    time.Time
	End      time.Time
}

// Query 明细列表的筛选。
type Query struct {
	Filter
	Keyword string
	Page    int
	Limit   int
}

// Page 分页结果。
type Page[T any] struct {
	Items      []T   `json:"items"`
	Total      int64 `json:"total"`
	Page       int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalPages int   `json:"totalPages"`
}
