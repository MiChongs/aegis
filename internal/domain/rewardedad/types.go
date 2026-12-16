// Package rewardedad 应用级激励广告：看完一段激励视频，按场景发放权益。
//
// 一次观看要由两方各确认一次才发奖（见 VerifyDual）：广告平台的服务端回调证明观看真实发生，
// 客户端上报说明它是为哪个场景、哪个账号看的。两者靠平台下发的 trans_id 对上。
package rewardedad

import (
	"time"

	cardkeydomain "aegis/internal/domain/cardkey"
)

// 广告平台。
const (
	// ProviderApex Apex（ApexAdx）聚合广告，底层是 ToBid / WindMill。2026-10 起取代灰鲸
	// （huijing，同样基于 ToBid，回调协议相同），旧配置由迁移 000103 改成 apex。
	ProviderApex = "apex"
)

// 校验模式：一次观看在什么条件下算数。
const (
	// VerifyDual 服务端回调与客户端上报都到齐才发奖（默认，推荐）。
	VerifyDual = "dual"
	// VerifyServer 只要服务端回调验签通过就发奖；场景取客户端上报或广告位对应的第一个场景。
	VerifyServer = "server"
	// VerifyClient 只凭客户端上报发奖。任何拿到用户令牌的人都能伪造观看，只用于联调。
	VerifyClient = "client"
)

// 观看记录的状态。
const (
	StatusPending  = "pending"
	StatusGranted  = "granted"
	StatusRejected = "rejected"
)

// 观看记录的拒发原因。客户端按 reason 分支，不要匹配文案。
const (
	ReasonDisabled         = "disabled"          // 应用关闭了激励广告
	ReasonSceneUnavailable = "scene_unavailable" // 场景不存在或已停用
	ReasonDailyLimit       = "daily_limit"       // 今日所有场景合计次数已满
	ReasonSceneDailyLimit  = "scene_daily_limit" // 今日该场景次数已满
	ReasonCooldown         = "cooldown"          // 距离上次领取太近
	ReasonUserMismatch     = "user_mismatch"     // 回调与上报不是同一个账号
	ReasonClientUnverified = "client_unverified" // client 模式下 SDK 自己判定不发奖
	ReasonUserNotFound     = "user_not_found"    // 回调里的用户不存在
)

// 场景与配置的规模上界。
const (
	// MaxSceneFeatures 一个场景送出的会员最多带几个功能标识。
	MaxSceneFeatures   = 50
	MaxScenes          = 20
	MaxDailyLimit      = 1000
	MaxCooldownSeconds = 86400
)

// RewardFeatureMinutes 功能时长：激励广告独有的一档（卡密、积分商城、邀请都没有）。
//
// 看一次广告给某个功能加若干分钟的使用时长，按实际使用扣（见 internal/domain/featuretime）。
// 只放在广告这里：它的设计前提是「反复看、少量给」，卡密与积分商城要卖「一段时间能用」
// 用的是会员天数与功能解锁。
const RewardFeatureMinutes = "feature_minutes"

// MaxFeatureMinutes 一次观看最多给多少分钟（一天）。
const MaxFeatureMinutes = 1440

// RewardAICredit AI 额度：激励广告独有的另一档，给 AI 中转网关的赠送额度加点数
// （1 点按 1 积分定价，见 internal/domain/aigateway）。不过期，调用时按应用的扣费顺序使用。
//
// 只放在广告这里，理由与「功能时长」相同：它是「反复看、少量给」的那一类权益。
const RewardAICredit = "ai_credit"

// MaxAICreditPoints 一次观看最多给多少点。
const MaxAICreditPoints = 100_000

// RewardVipHours 会员时长：激励广告独有，按小时顺延会员到期时间（「会员天数」只能整天给）。
//
// 与「会员天数」一样不挂套餐，功能标识与免广告按场景的会员权益配置；看广告送的会员常常不到一天，
// 例如每次 12 小时，所以单独一档按小时发。
const RewardVipHours = "vip_hours"

// MaxVipHours 一次观看最多给多少小时（30 天）。
const MaxVipHours = 720

// MaxMembershipHours 场景「看广告会员累计上限」的上界（一年）。
const MaxMembershipHours = 8760

// 激励广告可发的权益。复用卡密的权益目录与数据形态（同一套账本、同一套控制台表单），
// 但只开放适合「看一次广告」的几档：余额是真钱、设备位挂在授权卡上，都不该由广告发。
// 末尾的「功能时长」是广告独有的，自述见 featureMinutesSpec。
var allowedRewardTypes = []string{
	cardkeydomain.RewardVipPlan,
	cardkeydomain.RewardVipDays,
	RewardVipHours,
	cardkeydomain.RewardIntegral,
	cardkeydomain.RewardExperience,
	cardkeydomain.RewardLotteryDraws,
	// 用户号码的权益（docs/user-number.md）
	cardkeydomain.RewardNumberChange,
	cardkeydomain.RewardNumberTicket,
	cardkeydomain.RewardNumberDraw,
	cardkeydomain.RewardNumberBoost,
	RewardFeatureMinutes,
	RewardAICredit,
}

// Reward 一项权益，与卡密同构。
type Reward = cardkeydomain.Reward

// RewardResult 一项权益的实际发放结果。
type RewardResult = cardkeydomain.RewardResult

// Scene 一个奖励场景：「看一次广告领 1 天会员」「看一次广告领 50 积分」各是一个场景。
//
// 场景与广告位是多对一：几个场景可以共用平台上的同一个激励广告位，
// 客户端上报时说明是为哪个场景看的。
type Scene struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	PlacementID string   `json:"placementId"`
	Enabled     bool     `json:"enabled"`
	Rewards     []Reward `json:"rewards"`
	// DailyLimit 每人每天在这个场景最多领几次，0 表示只受应用级总限额约束。
	DailyLimit int `json:"dailyLimit"`
	// CooldownSeconds 两次领取之间至少间隔多久，0 表示不限。
	CooldownSeconds int `json:"cooldownSeconds"`
	// Membership 这个场景送出的会员带什么权益。
	Membership SceneMembership `json:"membership"`
	// Lifetime 永久会员（或已永久拥有某功能的人）看这个场景时，已拥有的权益怎么办，见 lifetime.go。
	Lifetime SceneLifetime `json:"lifetime"`
}

// SceneMembership 看广告赠送的会员的权益，与套餐一样**跟随当前配置**：
// 改了这里，已经领到、仍在期内的会员随即按新的权益算（见 vip.Segment.AdTerms）。
//
//   - Features 「会员天数」「会员时长」这两档带哪些功能标识。「会员套餐」那一档的功能跟随所选套餐，不看这里。
//   - AdFree   这个场景送出的会员（三档都算）是否免广告：免除广告服务的同意要求、不展示开屏广告。
//     为空表示未设置，按免广告处理 —— 与这项配置出现之前的行为一致。广告策略设了免广告权益标识
//     （adpolicy.Policy.ExemptFeature）时，免不免广告只看那个功能标识，这一项不再起作用。
//   - MaxHours 看广告得来的会员**剩余时长**上限（小时，所有场景合计）：发「会员天数」「会员时长」时，
//     已有的看广告会员还没用完的部分加上这一次不超过它，超出部分不发（见 CapMembershipSeconds）。0 表示不限。
type SceneMembership struct {
	Features []string `json:"features"`
	AdFree   *bool    `json:"adFree,omitempty"`
	MaxHours int      `json:"maxHours,omitempty"`
}

// CapMembershipSeconds 这一次看广告实际顺延多少秒会员：[requested] 是场景配的时长，[remaining] 是
// 看广告得来、仍未用完的会员还剩多少秒，[maxHours] 是场景的累计上限（0 不限）。返回 0 表示这次不发会员。
func CapMembershipSeconds(requested, remaining int64, maxHours int) int64 {
	if requested <= 0 {
		return 0
	}
	if maxHours <= 0 {
		return requested
	}
	if remaining < 0 {
		remaining = 0
	}
	room := int64(maxHours)*3600 - remaining
	if room <= 0 {
		return 0
	}
	return min(requested, room)
}

// AdFreeOrDefault 未设置时按免广告处理。
func (m SceneMembership) AdFreeOrDefault() bool {
	return m.AdFree == nil || *m.AdFree
}

// Config 一个应用的激励广告配置（含密文，只在服务端内部流转）。
type Config struct {
	AppID         int64  `json:"appid"`
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"`
	ProviderAppID string `json:"providerAppId"`
	// SecurityKeyCipher 应用的默认 Key（密文）：给没单独配 Key 的广告位兜底，见 placement.go。
	SecurityKeyCipher string `json:"-"`
	SecurityKeyHint   string `json:"securityKeyHint"`
	VerifyMode        string `json:"verifyMode"`
	DailyLimit        int    `json:"dailyLimit"`
	// Placements 登记的广告位，各自可以有自己的 Security Key。
	Placements []Placement `json:"placements"`
	Scenes     []Scene     `json:"scenes"`
	UpdatedBy  string      `json:"updatedBy,omitempty"`
	UpdatedAt  time.Time   `json:"updatedAt"`
}

// FindScene 按 key 取场景。
func (c *Config) FindScene(key string) (Scene, bool) {
	if c == nil {
		return Scene{}, false
	}
	for _, scene := range c.Scenes {
		if scene.Key == key {
			return scene, true
		}
	}
	return Scene{}, false
}

// OnlySceneForPlacement 广告位只挂了一个启用场景时返回它；挂了几个（一个广告位给多个场景用）时说不清是哪个，返回 false。
func (c *Config) OnlySceneForPlacement(placementID string) (Scene, bool) {
	if c == nil || placementID == "" {
		return Scene{}, false
	}
	var found Scene
	count := 0
	for _, scene := range c.Scenes {
		if scene.Enabled && scene.PlacementID == placementID {
			found = scene
			count++
		}
	}
	return found, count == 1
}

// SceneForPlacement 广告位对应的第一个启用场景。只在 server 模式、客户端没说是哪个场景时兜底用。
func (c *Config) SceneForPlacement(placementID string) (Scene, bool) {
	if c == nil || placementID == "" {
		return Scene{}, false
	}
	for _, scene := range c.Scenes {
		if scene.Enabled && scene.PlacementID == placementID {
			return scene, true
		}
	}
	return Scene{}, false
}

// AdminConfig 管理端看到的配置：密钥只回答「配没配」。
//
// HasSecurityKey / SecurityKeyHint 说的是应用的默认 Key；各广告位自己的 Key 在 Placements 里。
type AdminConfig struct {
	Enabled         bool             `json:"enabled"`
	Provider        string           `json:"provider"`
	ProviderAppID   string           `json:"providerAppId"`
	HasSecurityKey  bool             `json:"hasSecurityKey"`
	SecurityKeyHint string           `json:"securityKeyHint"`
	VerifyMode      string           `json:"verifyMode"`
	DailyLimit      int              `json:"dailyLimit"`
	Placements      []AdminPlacement `json:"placements"`
	// ActivityDays Placements 里回调次数与最近回调的统计窗口（天）
	ActivityDays     int                        `json:"activityDays"`
	Scenes           []Scene                    `json:"scenes"`
	CallbackURL      string                     `json:"callbackUrl"`
	CallbackAbsolute bool                       `json:"callbackAbsolute"`
	UpdatedBy        string                     `json:"updatedBy,omitempty"`
	UpdatedAt        *time.Time                 `json:"updatedAt,omitempty"`
	Catalog          []cardkeydomain.RewardSpec `json:"catalog"`
	VerifyModes      []string                   `json:"verifyModes"`
	Providers        []string                   `json:"providers"`
	// LifetimePolicies 已拥有权益的处理方式目录；ConvertTargets 折算能选的去处
	LifetimePolicies []LifetimePolicySpec `json:"lifetimePolicies"`
	ConvertTargets   []string             `json:"convertTargets"`
}

// SaveConfigInput 保存配置。SecurityKey（默认 Key）留空表示不修改。
//
// Placements 为 nil 表示不改广告位列表（老版本控制台与 MCP 不传这一项）；
// 传了就整体替换，各广告位的 Key 同样留空沿用。
type SaveConfigInput struct {
	AppID            int64
	Enabled          bool
	Provider         string
	ProviderAppID    string
	SecurityKey      string
	ClearSecurityKey bool
	Placements       *[]PlacementInput
	VerifyMode       string
	DailyLimit       int
	Scenes           []Scene
	Operator         string
}

// View 一次观看。
type View struct {
	ID               int64          `json:"id"`
	AppID            int64          `json:"appid"`
	UserID           int64          `json:"userId"`
	Account          string         `json:"account,omitempty"`
	TransID          string         `json:"transId"`
	Scene            string         `json:"scene"`
	SceneName        string         `json:"sceneName,omitempty"`
	PlacementID      string         `json:"placementId"`
	Status           string         `json:"status"`
	Reason           string         `json:"reason,omitempty"`
	ServerVerifiedAt *time.Time     `json:"serverVerifiedAt,omitempty"`
	RewardName       string         `json:"rewardName,omitempty"`
	RewardAmount     int            `json:"rewardAmount,omitempty"`
	NetworkID        string         `json:"networkId,omitempty"`
	Extra            string         `json:"extra,omitempty"`
	ClientReportedAt *time.Time     `json:"clientReportedAt,omitempty"`
	ClientVerified   *bool          `json:"clientVerified,omitempty"`
	ClientError      string         `json:"clientError,omitempty"`
	DeviceID         string         `json:"deviceId,omitempty"`
	ClientIP         string         `json:"clientIp,omitempty"`
	Results          []RewardResult `json:"results"`
	// Conversion 已拥有的权益改发了什么（永久会员折算），照常发放时为空
	Conversion *Conversion `json:"conversion,omitempty"`
	GrantedAt  *time.Time  `json:"grantedAt,omitempty"`
	Operator   string      `json:"operator,omitempty"`
	CreatedAt  time.Time   `json:"createdAt"`
	UpdatedAt  time.Time   `json:"updatedAt"`
}

// ViewQuery 观看记录筛选。
type ViewQuery struct {
	AppID   int64
	UserID  int64
	Status  string
	Scene   string
	Keyword string
	Start   *time.Time
	End     *time.Time
	Page    int
	Limit   int
}

// ViewPage 观看记录分页。
type ViewPage struct {
	Items      []View `json:"items"`
	Total      int64  `json:"total"`
	Page       int    `json:"page"`
	Limit      int    `json:"limit"`
	TotalPages int    `json:"totalPages"`
}

// 观看的两方。
const (
	SideServer = "server"
	SideClient = "client"
	SideAdmin  = "admin"
	// SideFallback 双方确认模式的兜底：平台回调已经验签到达，客户端过了 ClientReportGrace 仍没上报，
	// 由 worker 按平台的确认结算。只补场景（客户端没说时取回调 EXTRAINFO 或广告位唯一的场景）。
	SideFallback = "fallback"
)

// ServerOnlyView 一条只有平台回调、等不到客户端上报的待结算观看（兜底结算的输入）。
type ServerOnlyView struct {
	AppID       int64
	TransID     string
	Scene       string
	PlacementID string
	Extra       string
}

// ClientReportGrace 双方确认模式下等客户端上报的时长。超过之后只凭平台回调结算：
// 有些广告网络在平台已经记下奖励之后，交给 SDK 的却是播放出错（腾讯广告的 5002 素材下载错误）
// 或在关闭之后才给奖励回调，客户端于是永远不会上报，这次观看就一直挂着。
const ClientReportGrace = 5 * time.Minute

// RecordInput 一方带来的事实。仓储层据此补齐记录，并在条件满足时同事务发奖。
type RecordInput struct {
	AppID   int64
	UserID  int64
	TransID string
	Side    string
	// Scene 客户端上报的场景，或 server 模式下从 extra / 广告位推出来的场景。
	Scene       string
	PlacementID string

	// 服务端回调
	RewardName   string
	RewardAmount int
	NetworkID    string
	Extra        string

	// 客户端上报
	ClientVerified *bool
	ClientError    string
	DeviceID       string
	ClientIP       string

	// 管理端补发：忽略限额与另一方是否到齐。
	Operator string
	Now      time.Time
}

// SettlePolicy 发奖判定所需的配置快照，由服务层读好传进事务。
type SettlePolicy struct {
	Enabled    bool
	VerifyMode string
	DailyLimit int
	Scenes     []Scene
	// DayStart 「今天」从什么时候算起（默认时区的零点）。
	DayStart time.Time
	// ForceGrant 管理端补发：跳过另一方是否到齐与限额判定。
	ForceGrant bool
	// ServerFallback 兜底结算（SideFallback）：平台回调到了就算到齐，限额照常判定。
	ServerFallback bool
}

// FindScene 按 key 取场景。
func (p SettlePolicy) FindScene(key string) (Scene, bool) {
	for _, scene := range p.Scenes {
		if scene.Key == key {
			return scene, true
		}
	}
	return Scene{}, false
}

// Ready 这条记录在当前模式下是否已经可以结算。
func (p SettlePolicy) Ready(view *View) bool {
	if p.ForceGrant {
		return true
	}
	server := view.ServerVerifiedAt != nil
	client := view.ClientReportedAt != nil
	if p.ServerFallback {
		return server
	}
	switch p.VerifyMode {
	case VerifyServer:
		return server
	case VerifyClient:
		return client
	default:
		return server && client
	}
}

// ClaimResult 客户端上报（或轮询）的结果。
//
// 上报本身总是成功的 —— 记录已经落库；Status 说明这次观看最终怎样：
// pending 表示还在等广告平台的服务端回调，客户端可以稍后用同一个 transId 再上报一次来查询。
type ClaimResult struct {
	TransID string         `json:"transId"`
	Scene   string         `json:"scene"`
	Status  string         `json:"status"`
	Reason  string         `json:"reason,omitempty"`
	Message string         `json:"message"`
	Results []RewardResult `json:"results"`
	// Conversion 已拥有的权益改发了什么；有它时 Message 就是它的说明
	Conversion *Conversion `json:"conversion,omitempty"`
	GrantedAt  *time.Time  `json:"grantedAt,omitempty"`
	// Remaining 结算后该场景今天还能领几次，-1 表示不限。
	Remaining int `json:"remaining"`
}

// ClientScene 客户端看到的一个场景。
type ClientScene struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	PlacementID string   `json:"placementId"`
	Rewards     []Reward `json:"rewards"`
	// RewardSummary 一句话说清看完能拿到什么，客户端直接展示。对永久会员是折算之后实际会发的。
	RewardSummary string `json:"rewardSummary"`
	// Lifetime 对当前用户有已拥有的权益时的提示（会折成什么），没有时为空
	Lifetime *ClientLifetime `json:"lifetime,omitempty"`
	// Membership 送出的会员带什么权益（功能标识与是否免广告），客户端可据此说明「会员能做什么」。
	Membership      SceneMembership `json:"membership"`
	DailyLimit      int             `json:"dailyLimit"`
	TodayCount      int             `json:"todayCount"`
	Remaining       int             `json:"remaining"`
	CooldownSeconds int             `json:"cooldownSeconds"`
	// CooldownRemaining 距离下一次可领还要等几秒，0 表示现在就能看。
	CooldownRemaining int        `json:"cooldownRemaining"`
	NextAvailableAt   *time.Time `json:"nextAvailableAt,omitempty"`
	Available         bool       `json:"available"`
}

// ClientStatus 客户端拉取的激励广告状态。
type ClientStatus struct {
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"`
	ProviderAppID string `json:"providerAppId"`
	VerifyMode    string `json:"verifyMode"`
	// UserID 传给广告 SDK 的用户标识（HJRewardAdRequest 的 userId）。它带签名，
	// 服务端回调时据此认出是谁看的；客户端不要自己拼，也不要传内部用户 ID。
	UserID     string        `json:"userId"`
	DailyLimit int           `json:"dailyLimit"`
	TodayCount int           `json:"todayCount"`
	Remaining  int           `json:"remaining"`
	Scenes     []ClientScene `json:"scenes"`
	ServerTime time.Time     `json:"serverTime"`
}

// Usage 一个用户今天的领取情况，仓储层一次查齐。
type Usage struct {
	TodayTotal   int
	TodayByScene map[string]int
	LastByScene  map[string]time.Time
}

// StatsDay 一天的统计。
type StatsDay struct {
	Date     string `json:"date"`
	Views    int64  `json:"views"`
	Granted  int64  `json:"granted"`
	Rejected int64  `json:"rejected"`
	Users    int64  `json:"users"`
	// Converted 已拥有的权益被折算的次数
	Converted int64 `json:"converted"`
}

// StatsScene 一个场景在统计窗口内的表现。
type StatsScene struct {
	Scene     string `json:"scene"`
	Name      string `json:"name"`
	Views     int64  `json:"views"`
	Granted   int64  `json:"granted"`
	Converted int64  `json:"converted"`
}

// StatsSummary 概览数字。
type StatsSummary struct {
	TodayViews    int64 `json:"todayViews"`
	TodayGranted  int64 `json:"todayGranted"`
	TodayRejected int64 `json:"todayRejected"`
	TodayUsers    int64 `json:"todayUsers"`
	Pending       int64 `json:"pending"`
	TotalGranted  int64 `json:"totalGranted"`
	// TotalConverted 累计折算次数；ConvertedIntegral 折算发出的积分合计
	TotalConverted    int64 `json:"totalConverted"`
	ConvertedIntegral int64 `json:"convertedIntegral"`
}

// Stats 管理端概览。
type Stats struct {
	Days    int          `json:"days"`
	Summary StatsSummary `json:"summary"`
	Trend   []StatsDay   `json:"trend"`
	Scenes  []StatsScene `json:"scenes"`
}
