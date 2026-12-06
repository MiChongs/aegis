package platform

import "time"

// ── 治理总览（仪表盘）──

// Dashboard 治理总览。一个接口取齐：这些数字在页面上一起呈现，
// 分开拉会出现「申诉数已刷新、趋势还是上一刻」这种自相矛盾的画面。
type Dashboard struct {
	Summary   OverviewSummary   `json:"summary"`
	Cases     CaseStats         `json:"cases"`
	Appeals   AppealStats       `json:"appeals"`
	Notices   NoticeStats       `json:"notices"`
	Schedules []Schedule        `json:"schedules"`
	Trend     []TrendPoint      `json:"trend"`
	Expiring  []Governance      `json:"expiring"`
	LowCredit []CreditRankEntry `json:"lowCredit"`
	Recent    []ActionRecord    `json:"recent"`
	Signals   []Signal          `json:"signals"`
	Watched   int64             `json:"watched"`
}

// CaseStats 案件统计。
type CaseStats struct {
	Open           int64            `json:"open"`
	Rectifying     int64            `json:"rectifying"`
	Enforced       int64            `json:"enforced"`
	ClosedLast30d  int64            `json:"closedLast30d"`
	BySeverity     map[string]int64 `json:"bySeverity"`
	ByCategory     map[string]int64 `json:"byCategory"`
	MineOpen       int64            `json:"mineOpen"`
	UnassignedOpen int64            `json:"unassignedOpen"`
}

// AppealStats 申诉统计。
type AppealStats struct {
	Pending   int64 `json:"pending"`
	Reviewing int64 `json:"reviewing"`
	NeedInfo  int64 `json:"needInfo"`
	Overdue   int64 `json:"overdue"`
	MineOpen  int64 `json:"mineOpen"`
	// 近 30 天结案的分布与平均处理时长（小时）
	DecidedLast30d map[string]int64 `json:"decidedLast30d"`
	AvgHandleHours float64          `json:"avgHandleHours"`
}

// NoticeStats 整改通知统计。
type NoticeStats struct {
	Open      int64 `json:"open"`
	Submitted int64 `json:"submitted"`
	DueSoon   int64 `json:"dueSoon"`
	Overdue   int64 `json:"overdue"`
	Escalated int64 `json:"escalatedLast30d"`
}

// TrendPoint 一天的治理动作与申诉数。
type TrendPoint struct {
	Date     string `json:"date"`
	Punitive int64  `json:"punitive"`
	Relief   int64  `json:"relief"`
	Appeals  int64  `json:"appeals"`
}

// CreditRankEntry 信用分排行的一行。
type CreditRankEntry struct {
	AppID        int64  `json:"appid"`
	AppName      string `json:"appName"`
	AppKey       string `json:"appKey"`
	State        string `json:"state"`
	Score        int    `json:"score"`
	ActivePoints int    `json:"activePoints"`
}

// ── 单应用工作台（平台侧）──

// Workspace 平台侧单个应用的治理工作台。
type Workspace struct {
	Governance  Governance        `json:"governance"`
	App         *AppOverviewItem  `json:"app,omitempty"`
	Profile     Profile           `json:"profile"`
	Credit      Credit            `json:"credit"`
	Strikes     []Strike          `json:"strikes"`
	Cases       []Case            `json:"cases"`
	Notices     []Notice          `json:"notices"`
	Appeals     []Appeal          `json:"appeals"`
	Schedules   []Schedule        `json:"schedules"`
	Actions     []ActionRecord    `json:"actions"`
	Signals     []Signal          `json:"signals"`
	Eligibility AppealEligibility `json:"eligibility"`
	CanGovern   bool              `json:"canGovern"`
	CanDanger   bool              `json:"canDanger"`
	CanReview   bool              `json:"canReview"`
}

// ── 应用侧治理中心 ──

// AppCenter 应用管理员看到的治理中心。只含对外信息：没有内部备注、证据（除非标为可见）、
// 平台工作人员身份与关注标签。
type AppCenter struct {
	Governance  Governance        `json:"governance"`
	Credit      Credit            `json:"credit"`
	Strikes     []Strike          `json:"strikes"`
	Cases       []PublicCase      `json:"cases"`
	Notices     []Notice          `json:"notices"`
	Appeals     []Appeal          `json:"appeals"`
	Schedules   []Schedule        `json:"schedules"`
	History     []ActionRecord    `json:"history"`
	Eligibility AppealEligibility `json:"eligibility"`
	// RecentActions / PendingAppeal 与第一期的详情结构兼容（应用页横幅读它们）
	RecentActions []ActionRecord `json:"recentActions"`
	PendingAppeal *Appeal        `json:"pendingAppeal,omitempty"`
	CanGovern     bool           `json:"canGovern"`
	CanDanger     bool           `json:"canDanger"`
	CanAppeal     bool           `json:"canAppeal"`
	ServerTime    time.Time      `json:"serverTime"`
}
