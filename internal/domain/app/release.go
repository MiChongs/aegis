package app

import "time"

// 发布中心（Release）。
//
// 与旧的 AppVersion 共用 app_versions 表，但对外是另一套 camelCase 契约：
// AppVersion 是旧控制台与 /api/user/check-version 的形状，原样保留；
// 新控制台、网关 /releases/* 与官网只认这里的类型。
//
// 一次发布由四件事决定谁能收到：
//  1. 渠道：版本挂在某个渠道上时，只有该渠道的成员（默认渠道 = 所有人）能收到
//  2. 可见范围：public 任何人 / signed_in 仅登录用户 / testers 仅内测名单
//  3. 定向条件：地区、语言、机型、ABI、系统版本、来源版本范围、排除名单（全部为「且」）
//  4. 灰度比例：按「版本 + 用户（或设备）」稳定哈希分桶，同一个人放量过程中不会忽进忽出
//
// 内测名单（testers）里的用户与设备跳过 3、4 两步：给测试同学的包不该被灰度挡住。

const (
	ReleaseStatusDraft     = "draft"
	ReleaseStatusScheduled = "scheduled"
	ReleaseStatusPublished = "published"
	ReleaseStatusPaused    = "paused"
	ReleaseStatusRevoked   = "revoked"

	ReleaseVisibilityPublic   = "public"
	ReleaseVisibilitySignedIn = "signed_in"
	ReleaseVisibilityTesters  = "testers"

	ReleaseUpdateOptional    = "optional"
	ReleaseUpdateRecommended = "recommended"
	ReleaseUpdateForce       = "force"

	ReleaseAssetUniversal = "universal"

	// 更新说明的撰写格式。html：富文本编辑器的产物；markdown：作者写的 Markdown 原文，
	// 服务端另渲染出净化后的 HTML 放在 Notes 里给只认 HTML 的客户端。
	ReleaseNotesHTML     = "html"
	ReleaseNotesMarkdown = "markdown"
)

var ValidReleaseStatuses = map[string]struct{}{
	ReleaseStatusDraft: {}, ReleaseStatusScheduled: {}, ReleaseStatusPublished: {},
	ReleaseStatusPaused: {}, ReleaseStatusRevoked: {},
}

var ValidReleaseVisibilities = map[string]struct{}{
	ReleaseVisibilityPublic: {}, ReleaseVisibilitySignedIn: {}, ReleaseVisibilityTesters: {},
}

var ValidReleaseUpdateTypes = map[string]struct{}{
	ReleaseUpdateOptional: {}, ReleaseUpdateRecommended: {}, ReleaseUpdateForce: {},
}

// ReleaseUpdateRank 更新类型的轻重次序，用于跨版本合并时取最重的一档。
func ReleaseUpdateRank(updateType string) int {
	switch updateType {
	case ReleaseUpdateForce:
		return 2
	case ReleaseUpdateRecommended:
		return 1
	default:
		return 0
	}
}

// ReleaseTargeting 定向条件。空字段表示不限；多个字段同时设置时取交集。
type ReleaseTargeting struct {
	// 内测名单：命中即收到，跳过定向条件与灰度
	TesterUserIDs   []int64  `json:"testerUserIds,omitempty"`
	TesterDeviceIDs []string `json:"testerDeviceIds,omitempty"`
	// 排除名单：命中即不收到，优先于一切
	ExcludeUserIDs   []int64  `json:"excludeUserIds,omitempty"`
	ExcludeDeviceIDs []string `json:"excludeDeviceIds,omitempty"`
	// 地区码（客户端上报，如 CN、HK），大小写不敏感
	Regions []string `json:"regions,omitempty"`
	// 语言标签前缀匹配：zh 命中 zh-CN 与 zh-TW
	Locales []string `json:"locales,omitempty"`
	// 机型关键字，包含匹配、大小写不敏感
	DeviceModels []string `json:"deviceModels,omitempty"`
	// 客户端支持的 ABI 中至少有一个在列表里
	Abis []string `json:"abis,omitempty"`
	// 系统版本（Android 为 API Level），0 = 不限
	MinOSVersion int `json:"minOsVersion,omitempty"`
	MaxOSVersion int `json:"maxOsVersion,omitempty"`
	// 来源版本范围：只给从这些版本升级的客户端，0 = 不限
	MinSourceVersionCode int64 `json:"minSourceVersionCode,omitempty"`
	MaxSourceVersionCode int64 `json:"maxSourceVersionCode,omitempty"`
	// 品牌（Xiaomi、HUAWEI……），相等匹配、大小写不敏感
	Brands []string `json:"brands,omitempty"`
	// 语义化系统版本范围（17.4、10.0.22631），与 MinOSVersion 的整数口径并存；空 = 不限
	MinOSVersionName string `json:"minOsVersionName,omitempty"`
	MaxOSVersionName string `json:"maxOsVersionName,omitempty"`
	// 人群：命中任一 AudienceIDs 才可能收到，命中任一 ExcludeAudienceIDs 不收到
	AudienceIDs        []int64 `json:"audienceIds,omitempty"`
	ExcludeAudienceIDs []int64 `json:"excludeAudienceIds,omitempty"`
	// 自定义规则，与上面各项取交集
	Rule *ReleaseRule `json:"rule,omitempty"`
}

// ReleaseAsset 一个安装包。
type ReleaseAsset struct {
	ID    int64  `json:"id"`
	Abi   string `json:"abi"`
	Label string `json:"label,omitempty"`
	// URL 是落库值（外链或 storage:// 引用），仅管理端可见；DownloadURL 是解析后的可访问地址
	URL           string `json:"url,omitempty"`
	DownloadURL   string `json:"downloadUrl"`
	FileSize      int64  `json:"fileSize"`
	SHA256        string `json:"sha256,omitempty"`
	Position      int    `json:"position"`
	DownloadCount int64  `json:"downloadCount"`
	// Meta 安装包里读出来的事实，仅管理端可见
	Meta *ReleaseAssetMeta `json:"meta,omitempty"`
}

// 工具变更的类型：新上架 / 功能更新 / 问题修复。
const (
	ReleaseToolChangeNew      = "new"
	ReleaseToolChangeImproved = "improved"
	ReleaseToolChangeFixed    = "fixed"
)

var ValidReleaseToolChangeTypes = map[string]struct{}{
	ReleaseToolChangeNew: {}, ReleaseToolChangeImproved: {}, ReleaseToolChangeFixed: {},
}

// ReleaseToolChange 这一版里一个工具的变更。客户端按 ToolID 点亮工具角标、列出更新日志；
// 说明正文末尾的「工具更新」一节由全部 ToolChange 生成。
type ReleaseToolChange struct {
	ToolID string `json:"toolId"`
	// Title 保存时从工具目录取的名称快照；生成说明正文时用它，工具日后改名不影响已发布的说明
	Title string `json:"title"`
	Type  string `json:"type"`
	// Notes 一条一个变更点；可以为空，客户端退回工具自己的描述
	Notes []string `json:"notes"`
}

// ToolCatalogEntry 工具目录里的一个工具。
type ToolCatalogEntry struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category,omitempty"`
}

// ToolCatalog 一个应用的工具目录，由应用仓库的 CI 从源码推送。
type ToolCatalog struct {
	Tools    []ToolCatalogEntry `json:"tools"`
	Source   string             `json:"source,omitempty"`
	SyncedAt *time.Time         `json:"syncedAt,omitempty"`
	SyncedBy *int64             `json:"syncedBy,omitempty"`
}

// ReleaseChannelRef 版本所在渠道的摘要。
type ReleaseChannelRef struct {
	ID    int64  `json:"id"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	Level string `json:"level,omitempty"`
	Color string `json:"color,omitempty"`
}

// Release 管理端视图：全部字段。
type Release struct {
	ID            int64  `json:"id"`
	AppID         int64  `json:"appid"`
	Version       string `json:"version"`
	VersionCode   int64  `json:"versionCode"`
	Title         string `json:"title,omitempty"`
	Notes         string `json:"notes"`
	NotesFormat   string `json:"notesFormat"`
	NotesMarkdown string `json:"notesMarkdown,omitempty"`
	Summary       string `json:"summary,omitempty"`
	// ToolChanges 按工具的变更；NotesMarkdown 只是作者写的原文，不含由它生成的「工具更新」一节
	ToolChanges      []ReleaseToolChange `json:"toolChanges"`
	Platform         string              `json:"platform"`
	MinOSVersion     string              `json:"minOsVersion,omitempty"`
	UpdateType       string              `json:"updateType"`
	MinSupportedCode int64               `json:"minSupportedCode"`
	Status           string              `json:"status"`
	// EffectiveStatus 计入定时发布之后的实际状态：到点的 scheduled 即 published
	EffectiveStatus string           `json:"effectiveStatus"`
	Visibility      string           `json:"visibility"`
	Targeting       ReleaseTargeting `json:"targeting"`
	// RolloutPct 取整后的百分比，旧字段；比例的唯一依据是 RolloutBps（万分位）
	RolloutPct int `json:"rolloutPct"`
	RolloutBps int `json:"rolloutBps"`
	// RolloutPlan 放量计划；RolloutStage 当前阶段下标，RolloutStageAt 为空表示计划还没开始
	RolloutPlan    *ReleaseRolloutPlan `json:"rolloutPlan,omitempty"`
	RolloutStage   int                 `json:"rolloutStage"`
	RolloutStageAt *time.Time          `json:"rolloutStageAt,omitempty"`
	RolloutNextAt  *time.Time          `json:"rolloutNextAt,omitempty"`
	// StatusReason 暂停或撤回的原因（管理员填写，或熔断写入）
	StatusReason  string             `json:"statusReason,omitempty"`
	Channel       *ReleaseChannelRef `json:"channel,omitempty"`
	Assets        []ReleaseAsset     `json:"assets"`
	PublishAt     *time.Time         `json:"publishAt,omitempty"`
	PublishedAt   *time.Time         `json:"publishedAt,omitempty"`
	DownloadCount int64              `json:"downloadCount"`
	CreatedBy     *int64             `json:"createdBy,omitempty"`
	CreatedAt     time.Time          `json:"createdAt"`
	UpdatedAt     time.Time          `json:"updatedAt"`
}

// IsLive 此刻是否处于下发状态。
func (r *Release) IsLive(now time.Time) bool {
	switch r.Status {
	case ReleaseStatusPublished:
		return true
	case ReleaseStatusScheduled:
		return r.PublishAt != nil && !r.PublishAt.After(now)
	default:
		return false
	}
}

// PublicRelease 客户端与官网视图：不含定向条件、内测名单与落库的存储引用。
type PublicRelease struct {
	ID          int64  `json:"id"`
	Version     string `json:"version"`
	VersionCode int64  `json:"versionCode"`
	Title       string `json:"title,omitempty"`
	Notes       string `json:"notes"`
	NotesFormat string `json:"notesFormat"`
	// NotesMarkdown 与 Notes 都已含由 ToolChanges 生成的「工具更新」一节
	NotesMarkdown string              `json:"notesMarkdown,omitempty"`
	Summary       string              `json:"summary,omitempty"`
	ToolChanges   []ReleaseToolChange `json:"toolChanges"`
	Platform      string              `json:"platform"`
	MinOSVersion  string              `json:"minOsVersion,omitempty"`
	UpdateType    string              `json:"updateType"`
	Channel       *ReleaseChannelRef  `json:"channel,omitempty"`
	Assets        []ReleaseAsset      `json:"assets"`
	PublishedAt   *time.Time          `json:"publishedAt,omitempty"`
}

// ReleaseAssetInput 保存版本时提交的安装包。整组替换：提交的就是最终集合。
type ReleaseAssetInput struct {
	ID       int64  `json:"id,omitempty"`
	Abi      string `json:"abi"`
	Label    string `json:"label,omitempty"`
	URL      string `json:"url"`
	FileSize int64  `json:"fileSize,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
	// Meta 为 nil 且带 ID 时保留原值
	Meta *ReleaseAssetMeta `json:"meta,omitempty"`
}

// ReleaseMutation 创建 / 更新。指针为 nil 表示不修改；Assets 为 nil 表示不动安装包。
type ReleaseMutation struct {
	ID            int64
	AppID         int64
	ChannelID     *int64
	ClearChannel  bool
	Version       *string
	VersionCode   *int64
	Title         *string
	Notes         *string
	NotesFormat   *string
	NotesMarkdown *string
	// ToolChanges 为 nil 表示不修改；空切片表示清空
	ToolChanges      []ReleaseToolChange
	Platform         *string
	MinOSVersion     *string
	UpdateType       *string
	MinSupportedCode *int64
	Visibility       *string
	Targeting        *ReleaseTargeting
	RolloutPct       *int
	// RolloutBps 优先于 RolloutPct
	RolloutBps  *int
	RolloutPlan *ReleaseRolloutPlan
	Assets      []ReleaseAssetInput
	CreatedBy   *int64
}

// ReleaseImportItem 导入的一个历史版本：字段同新建（[Mutation]），另带原始发布时间与导入后的状态
// （published / paused / revoked）。
type ReleaseImportItem struct {
	Mutation    ReleaseMutation
	PublishedAt time.Time
	Status      string
}

// ReleaseImportResult 导入结果：新建的版本，以及选了「跳过已有」时因版本码已存在而略过的。
type ReleaseImportResult struct {
	Imported []Release           `json:"imported"`
	Skipped  []ReleaseImportSkip `json:"skipped"`
}

// ReleaseImportSkip 略过的一个版本。Index 是它在请求 items 里的位置（从 0 起）。
type ReleaseImportSkip struct {
	Index       int    `json:"index"`
	Version     string `json:"version"`
	VersionCode int64  `json:"versionCode"`
	Platform    string `json:"platform"`
	Reason      string `json:"reason"`
}

// ReleaseListQuery 管理端列表过滤。
type ReleaseListQuery struct {
	Status    string
	Platform  string
	ChannelID int64
	Keyword   string
	// Sort 留空按版本码倒序；updated 最近更新、published 最近发布、downloads 下载最多
	Sort  string
	Page  int
	Limit int
}

type ReleaseListResult struct {
	Items      []Release `json:"items"`
	Page       int       `json:"page"`
	Limit      int       `json:"limit"`
	Total      int64     `json:"total"`
	TotalPages int       `json:"totalPages"`
}

// ReleaseClient 一次检测里客户端是谁、在什么环境。
type ReleaseClient struct {
	VersionCode int64    `json:"versionCode"`
	Platform    string   `json:"platform"`
	Abis        []string `json:"abis,omitempty"`
	OSVersion   int      `json:"osVersion,omitempty"`
	DeviceID    string   `json:"deviceId,omitempty"`
	DeviceModel string   `json:"deviceModel,omitempty"`
	Locale      string   `json:"locale,omitempty"`
	Region      string   `json:"region,omitempty"`
	// 登录用户；0 表示未登录
	UserID int64 `json:"userId,omitempty"`

	VersionName string `json:"versionName,omitempty"`
	OSName      string `json:"osName,omitempty"`
	// OSVersionName 语义化系统版本；没报时用 OSVersion
	OSVersionName string `json:"osVersionName,omitempty"`
	Brand         string `json:"brand,omitempty"`
	// Attributes 应用自定义的属性，规则里用 attr.<名> 引用
	Attributes map[string]string `json:"attributes,omitempty"`
	// 以下按请求 IP 查得，客户端报了也不认
	Country  string `json:"country,omitempty"`
	Province string `json:"province,omitempty"`
	City     string `json:"city,omitempty"`
	ISP      string `json:"isp,omitempty"`
	// IP 请求来源，只用来查上面几项，不出网
	IP string `json:"-"`
}

// ReleaseChangelogEntry 跨版本更新时，中间每个版本的说明。
type ReleaseChangelogEntry struct {
	Version       string              `json:"version"`
	VersionCode   int64               `json:"versionCode"`
	Title         string              `json:"title,omitempty"`
	Summary       string              `json:"summary,omitempty"`
	Notes         string              `json:"notes"`
	NotesFormat   string              `json:"notesFormat"`
	NotesMarkdown string              `json:"notesMarkdown,omitempty"`
	ToolChanges   []ReleaseToolChange `json:"toolChanges"`
	UpdateType    string              `json:"updateType"`
	PublishedAt   *time.Time          `json:"publishedAt,omitempty"`
}

// ReleaseCheckResult 检测结果。没有更新时 HasUpdate=false，其余字段为空。
type ReleaseCheckResult struct {
	HasUpdate          bool  `json:"hasUpdate"`
	CurrentVersionCode int64 `json:"currentVersionCode"`
	// UpdateType 合并了跨越的全部版本：中间任何一个是强制更新，结果就是强制
	UpdateType string                  `json:"updateType,omitempty"`
	Release    *PublicRelease          `json:"release,omitempty"`
	Asset      *ReleaseAsset           `json:"asset,omitempty"`
	Changelog  []ReleaseChangelogEntry `json:"changelog,omitempty"`
	// Reason 强制更新的原因：release（版本本身强制）/ skipped（跨越的版本中有强制）/ unsupported（当前版本过旧）
	ForceReason string    `json:"forceReason,omitempty"`
	CheckedAt   time.Time `json:"checkedAt"`
	// NextCheckAfter 建议的下次自动检测间隔（秒）
	NextCheckAfter int `json:"nextCheckAfter"`
}

// ReleaseDecision 模拟检测时每个候选版本的判定过程。
type ReleaseDecision struct {
	ReleaseID   int64  `json:"releaseId"`
	Version     string `json:"version"`
	VersionCode int64  `json:"versionCode"`
	Eligible    bool   `json:"eligible"`
	Reason      string `json:"reason"`
	// Bucket 灰度分桶（0–9999）
	Bucket int `json:"bucket,omitempty"`
}

type ReleaseSimulation struct {
	Result    ReleaseCheckResult `json:"result"`
	Decisions []ReleaseDecision  `json:"decisions"`
}

// ReleaseEvent 客户端上报的漏斗事件。
const (
	ReleaseEventOffered    = "offered"
	ReleaseEventDownloaded = "downloaded"
	ReleaseEventInstalled  = "installed"
	ReleaseEventFailed     = "failed"
	ReleaseEventDismissed  = "dismissed"
	// ReleaseEventInstallIssue 安装没有失败、但走了退路（确认页没弹出、改交系统安装器等），只进安装问题明细，不计漏斗。
	ReleaseEventInstallIssue = "install_issue"
)

var ValidReleaseEvents = map[string]struct{}{
	ReleaseEventDownloaded: {}, ReleaseEventInstalled: {}, ReleaseEventFailed: {}, ReleaseEventDismissed: {},
	ReleaseEventInstallIssue: {},
}

// ReleaseInstallDetail 客户端随 failed / install_issue 附带的安装现场。
type ReleaseInstallDetail struct {
	// Method 安装方式：session（应用内安装会话）/ system（系统安装器）/ chooser（用户选的安装器应用）/ download（下载阶段）。
	Method string `json:"method"`
	// Stage 停在哪一步，取值见 ValidReleaseInstallStages。
	Stage string `json:"stage"`
	// Status 系统给的状态码（PackageInstaller.STATUS_*）或下载的 HTTP 状态码；没有为 0。
	Status int `json:"status"`
	// Message 系统给的原因文字，截断到 120 字符。
	Message string `json:"message"`
	SDK     int    `json:"sdk"`
	Brand   string `json:"brand"`
}

var ValidReleaseInstallMethods = map[string]struct{}{
	"session": {}, "system": {}, "chooser": {}, "download": {},
}

var ValidReleaseInstallStages = map[string]struct{}{
	"download": {}, "verify": {}, "commit": {}, "confirm_launch": {}, "confirm_hidden": {},
	"session_status": {}, "stalled": {}, "system_ui": {},
}

// ReleaseInstallIssue 安装问题明细的一组聚合。
type ReleaseInstallIssue struct {
	Event string `json:"event"`
	ReleaseInstallDetail
	Count int64 `json:"count"`
}

type ReleaseFunnel struct {
	Offered    int64 `json:"offered"`
	Downloaded int64 `json:"downloaded"`
	Installed  int64 `json:"installed"`
	Failed     int64 `json:"failed"`
	Dismissed  int64 `json:"dismissed"`
}

type ReleaseDailyStat struct {
	Day string `json:"day"`
	ReleaseFunnel
}

type ReleaseStats struct {
	ReleaseID int64              `json:"releaseId"`
	Total     ReleaseFunnel      `json:"total"`
	Daily     []ReleaseDailyStat `json:"daily"`
	// Days 统计窗口；Total 是累计值，Window 是窗口内合计
	Days       int                               `json:"days"`
	Window     ReleaseFunnel                     `json:"window"`
	Dimensions map[string][]ReleaseDimensionStat `json:"dimensions"`
	// Issues 近 14 天的安装问题明细，按次数从多到少，最多 50 组。
	Issues []ReleaseInstallIssue `json:"issues"`
}

// ReleaseOverview 发布中心总览。
type ReleaseOverview struct {
	Total      int64 `json:"total"`
	Draft      int64 `json:"draft"`
	Scheduled  int64 `json:"scheduled"`
	Live       int64 `json:"live"`
	Paused     int64 `json:"paused"`
	Revoked    int64 `json:"revoked"`
	RollingOut int64 `json:"rollingOut"` // 下发中且未全量
	// Latest 每个渠道（含不限渠道）当前最新的下发版本
	Latest  []Release     `json:"latest"`
	Last14d ReleaseFunnel `json:"last14d"`
	// Daily 近 14 天逐日漏斗，只有有数据的日子
	Daily []ReleaseDailyStat `json:"daily"`
}

// ReleaseChannelView 客户端可见的渠道（自助加入用）。
type ReleaseChannelView struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Level       string `json:"level"`
	Color       string `json:"color,omitempty"`
	IsDefault   bool   `json:"isDefault"`
	SelfJoin    bool   `json:"selfJoin"`
	Joined      bool   `json:"joined"`
}
