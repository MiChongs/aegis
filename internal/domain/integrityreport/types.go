// Package integrityreport 客户端运行环境检测上报：App 的原生守卫检测到调试器、注入框架、
// 签名或包名被篡改等情况时，不再直接结束进程，而是把检测结果上报给服务端，
// 由服务端绑定设备与账号（未登录也收）、交给风控中心评分与处置（见 docs/integrity-reports.md）。
//
// 严重度一律由服务端从位图算出，不信客户端自评：被注入的进程里，自评结论本身就可能被改写。
package integrityreport

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 检测阶段：守卫在哪个时机发出的这份上报。
const (
	StageLoad     = "load"     // 守卫库加载（JNI_OnLoad 之前的构造函数）
	StageInit     = "init"     // 守卫初始化完成后的首轮检测
	StageMonitor  = "monitor"  // 常驻巡检线程
	StageJNI      = "jni"      // 业务调用 JNI 入口时的即时检测
	StageLibrary  = "library"  // 守卫库缺失或被替换（由 Java 层发现）
	StageSnapshot = "snapshot" // 登录后或恢复正常时的状态同步
)

// Stages 全部阶段，顺序即控制台筛选项的顺序。
var Stages = []string{StageLoad, StageInit, StageMonitor, StageJNI, StageLibrary, StageSnapshot}

// 严重度：critical 至少命中一个严重位（含未知位）；advisory 只命中提示位；clean 位图为 0。
const (
	SeverityCritical = "critical"
	SeverityAdvisory = "advisory"
	SeverityClean    = "clean"
)

// Severities 全部严重度，从重到轻。
var Severities = []string{SeverityCritical, SeverityAdvisory, SeverityClean}

// Threat 位图里的一位。
type Threat struct {
	Bit      uint   `json:"bit"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Severity string `json:"severity"`
}

// 检测项名字，与客户端守卫的位定义一一对应。
const (
	ThreatNativeDebugger  = "native_debugger"
	ThreatJavaDebugger    = "java_debugger"
	ThreatFrida           = "frida"
	ThreatXposed          = "xposed"
	ThreatHookFramework   = "hook_framework"
	ThreatInlineHook      = "inline_hook"
	ThreatZygisk          = "zygisk"
	ThreatRoot            = "root"
	ThreatSignature       = "signature"
	ThreatRepackaged      = "repackaged"
	ThreatTamperMaps      = "tamper_maps"
	ThreatLibMissing      = "lib_missing"
	ThreatEnvironmentHint = "environment_hint"
)

// Threats 已知检测项（bit → 名字 → 严重度）。客户端以后新增的位不在表里，按严重处理：
// 新版本守卫报上来的新威胁不能因为服务端还没升级就被当成干净。
var Threats = []Threat{
	{Bit: 0, Name: ThreatNativeDebugger, Label: "原生调试器", Severity: SeverityCritical},
	{Bit: 1, Name: ThreatJavaDebugger, Label: "Java 调试器", Severity: SeverityAdvisory},
	{Bit: 2, Name: ThreatFrida, Label: "Frida", Severity: SeverityCritical},
	{Bit: 3, Name: ThreatXposed, Label: "Xposed/LSPosed", Severity: SeverityCritical},
	{Bit: 4, Name: ThreatHookFramework, Label: "Hook 框架", Severity: SeverityCritical},
	{Bit: 5, Name: ThreatInlineHook, Label: "Inline Hook", Severity: SeverityCritical},
	{Bit: 6, Name: ThreatZygisk, Label: "Zygisk 注入", Severity: SeverityCritical},
	{Bit: 7, Name: ThreatRoot, Label: "Root 环境", Severity: SeverityAdvisory},
	{Bit: 8, Name: ThreatSignature, Label: "签名不符", Severity: SeverityCritical},
	{Bit: 9, Name: ThreatRepackaged, Label: "重打包", Severity: SeverityCritical},
	{Bit: 10, Name: ThreatTamperMaps, Label: "内存映射异常", Severity: SeverityAdvisory},
	{Bit: 11, Name: ThreatLibMissing, Label: "守卫库缺失", Severity: SeverityCritical},
	{Bit: 12, Name: ThreatEnvironmentHint, Label: "环境线索", Severity: SeverityAdvisory},
}

// MaxMask 位图上限：客户端是 uint32。
const MaxMask = int64(1)<<32 - 1

// AdvisoryMask 全部提示位。不在这里的非零位（含未知位）都按严重处理。
var AdvisoryMask = func() int64 {
	var mask int64
	for _, t := range Threats {
		if t.Severity == SeverityAdvisory {
			mask |= 1 << t.Bit
		}
	}
	return mask
}()

// CriticalMask 全部严重位（含将来的未知位）。
var CriticalMask = MaxMask &^ AdvisoryMask

// FindThreat 按名字找检测项。
func FindThreat(name string) (Threat, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, t := range Threats {
		if t.Name == name {
			return t, true
		}
	}
	return Threat{}, false
}

// MaskOf 把名字列表换成位图；遇到不认识的名字返回它，供保存规则时报错。
func MaskOf(names []string) (int64, string) {
	var mask int64
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		t, ok := FindThreat(name)
		if !ok {
			return 0, name
		}
		mask |= 1 << t.Bit
	}
	return mask, ""
}

// Names 把位图解码成名字列表，按位序；未知位记作 bit_N。
func Names(mask int64) []string {
	out := []string{}
	if mask <= 0 {
		return out
	}
	for bit := uint(0); bit < 32; bit++ {
		if mask&(1<<bit) == 0 {
			continue
		}
		out = append(out, nameOfBit(bit))
	}
	return out
}

func nameOfBit(bit uint) string {
	for _, t := range Threats {
		if t.Bit == bit {
			return t.Name
		}
	}
	return "bit_" + strconv.Itoa(int(bit))
}

// Label 名字的中文名；未知位原样返回。
func Label(name string) string {
	if t, ok := FindThreat(name); ok {
		return t.Label
	}
	return name
}

// Labels 位图解码成中文名列表。
func Labels(mask int64) []string {
	names := Names(mask)
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, Label(name))
	}
	return out
}

// SeverityOf 位图的严重度：任一严重位（含未知位）→ critical；只有提示位 → advisory；0 → clean。
func SeverityOf(mask int64) string {
	switch {
	case mask <= 0:
		return SeverityClean
	case mask&CriticalMask != 0:
		return SeverityCritical
	default:
		return SeverityAdvisory
	}
}

// ValidStage 是否为已知阶段。
func ValidStage(stage string) bool {
	for _, item := range Stages {
		if item == stage {
			return true
		}
	}
	return false
}

// ValidSeverity 是否为已知严重度。
func ValidSeverity(severity string) bool {
	for _, item := range Severities {
		if item == severity {
			return true
		}
	}
	return false
}

// 上限。
const (
	// MaxRequestBytes 请求体上限。64 条发现、每条 256 字的详情，转义后也远小于它。
	MaxRequestBytes = 256 << 10
	MaxFindings     = 64
	MaxProbeRunes   = 32
	MaxDetailRunes  = 256
	MaxThreatRunes  = 32
	MaxSessionRunes = 64
	// DeviceHourlyLimit / IPHourlyLimit 同一设备、同一 IP 每小时最多上报几份。重复上报（同一 reportId）不计入。
	DeviceHourlyLimit = 60
	IPHourlyLimit     = 120
	// FutureSkew 发生时间最多允许比服务器时间晚多少（客户端时钟偏快），超出按服务器时间记。
	FutureSkew = 5 * time.Minute
)

var reportIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

// ValidReportID 客户端记录编号：8–64 位字母数字 `_` `-`。
func ValidReportID(value string) bool {
	return reportIDPattern.MatchString(value)
}

// TruncateRunes 去空白、去 NUL 与非法 UTF-8 后截断到给定字符数。客户端自报的展示字段一律截断而不是拒绝：
// 上报被拒客户端会重发，因为某个字段长了一点就让同一份上报反复失败没有意义。
func TruncateRunes(value string, limit int) string {
	if strings.IndexByte(value, 0) >= 0 {
		value = strings.ReplaceAll(value, "\x00", "")
	}
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "�")
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

// ClampOccurredAt 发生时间晚于服务器时间超过 FutureSkew 的按服务器时间记；早的不动（离线攒着、联网后才发）。
func ClampOccurredAt(occurred, now time.Time) time.Time {
	if occurred.IsZero() || occurred.After(now.Add(FutureSkew)) {
		return now
	}
	return occurred
}

// Finding 一条检测发现：哪一项（threat）、哪个探针（probe）、看到了什么（detail）。
type Finding struct {
	Threat string `json:"threat"`
	Probe  string `json:"probe"`
	Detail string `json:"detail"`
}

// NormalizeFindings 截掉超出的条数、截断超长字段；三项全空的丢掉。
func NormalizeFindings(items []Finding) []Finding {
	out := make([]Finding, 0, min(len(items), MaxFindings))
	for _, item := range items {
		if len(out) >= MaxFindings {
			break
		}
		finding := Finding{
			Threat: strings.ToLower(TruncateRunes(item.Threat, MaxThreatRunes)),
			Probe:  TruncateRunes(item.Probe, MaxProbeRunes),
			Detail: TruncateRunes(item.Detail, MaxDetailRunes),
		}
		if finding.Threat == "" && finding.Probe == "" && finding.Detail == "" {
			continue
		}
		out = append(out, finding)
	}
	return out
}

// DeviceInfo 请求头里的设备补充信息（X-Device-*），客户端自报，只用于展示。
type DeviceInfo struct {
	Platform     string `json:"platform,omitempty"`
	Name         string `json:"name,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Brand        string `json:"brand,omitempty"`
	Codename     string `json:"codename,omitempty"`
	OS           string `json:"os,omitempty"`
	OSVersion    string `json:"osVersion,omitempty"`
	AppVersion   string `json:"appVersion,omitempty"`
}

// Location 按客户端 IP 查到的大致位置（本地 GeoIP 库，查不到时为空）。
type Location struct {
	CountryCode string `json:"countryCode,omitempty"`
	Country     string `json:"country,omitempty"`
	Region      string `json:"region,omitempty"`
	City        string `json:"city,omitempty"`
}

// SubmitInput 一次上报。UserID 只来自令牌，客户端不能指定。
type SubmitInput struct {
	AppID       int64
	UserID      int64
	ReportID    string
	Stage       string
	Threats     *int64
	OccurredAt  string
	Findings    []Finding
	SessionID   string
	Sequence    *int64
	Trusted     *bool
	AppVersion  string
	VersionCode *int64
	OSVersion   string
	Model       string
	ABI         string
	BuildType   string
	Installer   string
	CertSHA256  string
	PackageName string
	DeviceID    string
	Device      DeviceInfo
	UserAgent   string
	ClientIP    string
	Now         time.Time
}

// SubmitResult 上报结果。Action 是本次风控评估的结论（重复上报返回原记录的结论）。
type SubmitResult struct {
	ID        string `json:"id"`
	Duplicate bool   `json:"duplicate"`
	Severity  string `json:"severity"`
	Action    string `json:"action"`
}

// Report 一份已入库的上报。
type Report struct {
	ID           int64      `json:"id"`
	PublicID     string     `json:"publicId"`
	AppID        int64      `json:"appid"`
	UserID       int64      `json:"userId,omitempty"`
	UserPublicID int64      `json:"userPublicId,omitempty"`
	Account      string     `json:"account,omitempty"`
	ReportID     string     `json:"reportId"`
	Stage        string     `json:"stage"`
	Threats      int64      `json:"threats"`
	ThreatNames  []string   `json:"threatNames"`
	Severity     string     `json:"severity"`
	Findings     []Finding  `json:"findings"`
	SessionID    string     `json:"sessionId,omitempty"`
	Sequence     *int64     `json:"sequence,omitempty"`
	Trusted      *bool      `json:"trusted,omitempty"`
	AppVersion   string     `json:"appVersion,omitempty"`
	VersionCode  *int64     `json:"versionCode,omitempty"`
	OSVersion    string     `json:"osVersion,omitempty"`
	Model        string     `json:"model,omitempty"`
	ABI          string     `json:"abi,omitempty"`
	BuildType    string     `json:"buildType,omitempty"`
	Installer    string     `json:"installer,omitempty"`
	CertSHA256   string     `json:"certSha256,omitempty"`
	PackageName  string     `json:"packageName,omitempty"`
	DeviceID     string     `json:"deviceId,omitempty"`
	Device       DeviceInfo `json:"device"`
	UserAgent    string     `json:"userAgent,omitempty"`
	ClientIP     string     `json:"clientIp,omitempty"`
	Location     Location   `json:"location"`
	// RiskAction 本次上报的风控评估结论；clean 上报不评估，记 pass。
	RiskAction string `json:"riskAction"`
	RiskScore  int    `json:"riskScore"`
	// RiskAssessmentID 风控评估记录主键，控制台据此跳到评估详情；未评估或留痕失败时为空。
	RiskAssessmentID *int64    `json:"riskAssessmentId,omitempty"`
	OccurredAt       time.Time `json:"occurredAt"`
	CreatedAt        time.Time `json:"createdAt"`
}

// Query 管理端列表筛选。
type Query struct {
	AppID      int64
	Severity   string
	Stage      string
	Threat     string
	AppVersion string
	Keyword    string
	UserID     int64
	DeviceID   string
	Start      *time.Time
	End        *time.Time
	Page       int
	Limit      int
}

// Page 分页结果。
type Page struct {
	Items      []Report `json:"items"`
	Total      int64    `json:"total"`
	Page       int      `json:"page"`
	Limit      int      `json:"limit"`
	TotalPages int      `json:"totalPages"`
}

// Device 一台设备的当前环境状态：每次非重复上报 upsert 一次。
type Device struct {
	AppID            int64      `json:"appid"`
	DeviceID         string     `json:"deviceId"`
	LastUserID       int64      `json:"lastUserId,omitempty"`
	LastUserPublicID int64      `json:"lastUserPublicId,omitempty"`
	LastAccount      string     `json:"lastAccount,omitempty"`
	LastThreats      int64      `json:"lastThreats"`
	LastThreatNames  []string   `json:"lastThreatNames"`
	// CumulativeThreats 这台设备历史上报过的全部位（并集）。设备恢复正常后它也不会清零。
	CumulativeThreats     int64      `json:"cumulativeThreats"`
	CumulativeThreatNames []string   `json:"cumulativeThreatNames"`
	Severity              string     `json:"severity"`
	FirstSeenAt           time.Time  `json:"firstSeenAt"`
	LastSeenAt            time.Time  `json:"lastSeenAt"`
	LastCriticalAt        *time.Time `json:"lastCriticalAt,omitempty"`
	ReportCount           int64      `json:"reportCount"`
	CriticalCount         int64      `json:"criticalCount"`
	LastReportID          string     `json:"lastReportId"`
	LastStage             string     `json:"lastStage"`
	LastRiskAction        string     `json:"lastRiskAction"`
	LastIP                string     `json:"lastIp,omitempty"`
	Model                 string     `json:"model,omitempty"`
	AppVersion            string     `json:"appVersion,omitempty"`
}

// DeviceQuery 设备状态列表筛选。
type DeviceQuery struct {
	AppID    int64
	Severity string
	Threat   string
	Keyword  string
	Page     int
	Limit    int
}

// DevicePage 设备状态分页。
type DevicePage struct {
	Items      []Device `json:"items"`
	Total      int64    `json:"total"`
	Page       int      `json:"page"`
	Limit      int      `json:"limit"`
	TotalPages int      `json:"totalPages"`
}

// CountItem 某个取值的数量。
type CountItem struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// Facets 摘要与筛选项。
type Facets struct {
	Total           int64       `json:"total"`
	Critical        int64       `json:"critical"`
	Advisory        int64       `json:"advisory"`
	Clean           int64       `json:"clean"`
	Last24h         int64       `json:"last24h"`
	CriticalLast24h int64       `json:"criticalLast24h"`
	Devices         int64       `json:"devices"`
	CriticalDevices int64       `json:"criticalDevices"`
	Stages          []CountItem `json:"stages"`
	Threats         []CountItem `json:"threats"`
	Versions        []CountItem `json:"versions"`
	// Catalog 位定义（bit / 名字 / 中文名 / 严重度），控制台据此解码，不另抄一份。
	Catalog []Threat `json:"catalog"`
}

// Signals 风控评估环境里的环境检测事实：设备当前状态与近期非 clean 上报。
type Signals struct {
	Known             bool
	LastThreats       int64
	CumulativeThreats int64
	LastSeenAt        *time.Time
	Events            []Event
}

// Event 一份非 clean 上报在评估环境里的形态。时间用「距评估时刻的分钟数」，
// 评估记录重放时窗口判定与当时一致。
type Event struct {
	Threats    int64   `json:"t"`
	AgeMinutes float64 `json:"m"`
	// Device 由本次请求的设备上报；Account 由本次请求的用户上报（两者可同时为真）。
	Device  bool `json:"d,omitempty"`
	Account bool `json:"u,omitempty"`
}

// SignalWindow 评估环境装载近期上报的最长回看窗口，也是条件 window_hours 的上限。
const SignalWindow = 7 * 24 * time.Hour

// SignalEventLimit 评估环境最多装载多少份近期上报（按时间倒序），计数是下界。
const SignalEventLimit = 100
