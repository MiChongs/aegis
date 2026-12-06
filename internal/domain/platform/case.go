package platform

import (
	"encoding/json"
	"strings"
	"time"
)

// ── 案件 ──
//
// 一次违规事件的卷宗：立案 → 取证 → 整改通知 → 处置 → 申诉 → 结案记分。
// 治理动作、整改通知、申诉、记分都可以挂在案件下；不挂案件的动作照常生效，
// 案件只负责把「为什么、依据什么、怎么办下来的」串起来。

const (
	CaseStatusOpen       = "open"       // 调查中
	CaseStatusRectifying = "rectifying" // 整改中（有未结的整改通知）
	CaseStatusEnforced   = "enforced"   // 已处置（执行过加重的治理动作）
	CaseStatusClosed     = "closed"     // 已结案
)

const (
	CaseOutcomeViolated  = "violated"  // 违规成立
	CaseOutcomeRectified = "rectified" // 整改完成
	CaseOutcomeDismissed = "dismissed" // 不成立
)

const (
	CaseSourceManual = "manual"
	CaseSourceSignal = "signal"
)

// 违规类别。
const (
	CategoryPolicy   = "policy"
	CategoryFraud    = "fraud"
	CategorySpam     = "spam"
	CategoryAbuse    = "abuse"
	CategorySecurity = "security"
	CategoryPayment  = "payment"
	CategoryContent  = "content"
	CategoryLegal    = "legal"
	CategoryOther    = "other"
)

// 严重度。
const (
	SeverityLow      = "low"
	SeverityMedium   = "medium"
	SeverityHigh     = "high"
	SeverityCritical = "critical"
)

// Categories 违规类别目录（顺序即展示顺序）。
func Categories() []OptionMeta {
	return []OptionMeta{
		{Key: CategoryPolicy, Name: "违反平台规则", Description: "接入协议与平台使用规范"},
		{Key: CategoryFraud, Name: "欺诈与作弊", Description: "刷量、套利、虚假交易"},
		{Key: CategorySpam, Name: "垃圾信息与批量注册", Description: "群控注册、垃圾消息"},
		{Key: CategoryAbuse, Name: "滥用资源", Description: "超量调用、滥用存储与通知"},
		{Key: CategorySecurity, Name: "安全风险", Description: "密钥泄露、撞库、被入侵"},
		{Key: CategoryPayment, Name: "支付风险", Description: "异常退款、拒付、洗钱嫌疑"},
		{Key: CategoryContent, Name: "违规内容", Description: "违法或不良信息"},
		{Key: CategoryLegal, Name: "法律合规", Description: "监管要求、权利人投诉"},
		{Key: CategoryOther, Name: "其他"},
	}
}

// Severities 严重度目录（由轻到重）。
func Severities() []OptionMeta {
	return []OptionMeta{
		{Key: SeverityLow, Name: "轻微"},
		{Key: SeverityMedium, Name: "一般"},
		{Key: SeverityHigh, Name: "严重"},
		{Key: SeverityCritical, Name: "特别严重"},
	}
}

// ValidCategory 违规类别是否合法。
func ValidCategory(value string) bool {
	for _, item := range Categories() {
		if item.Key == value {
			return true
		}
	}
	return false
}

// ValidSeverity 严重度是否合法。
func ValidSeverity(value string) bool {
	switch value {
	case SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return true
	default:
		return false
	}
}

// Case 治理案件。
type Case struct {
	ID               int64          `json:"id"`
	AppID            int64          `json:"appid"`
	AppName          string         `json:"appName,omitempty"`
	AppKey           string         `json:"appKey,omitempty"`
	Title            string         `json:"title"`
	Category         string         `json:"category"`
	Severity         string         `json:"severity"`
	Status           string         `json:"status"`
	Outcome          string         `json:"outcome,omitempty"`
	Source           string         `json:"source"`
	SignalKey        string         `json:"signalKey,omitempty"`
	Summary          string         `json:"summary,omitempty"`
	PublicSummary    string         `json:"publicSummary,omitempty"`
	AssigneeAdminID  *int64         `json:"assigneeAdminId,omitempty"`
	AssigneeName     string         `json:"assigneeName,omitempty"`
	CreatedByAdminID *int64         `json:"createdByAdminId,omitempty"`
	CreatedByName    string         `json:"createdByName,omitempty"`
	MetricsSnapshot  map[string]any `json:"metricsSnapshot,omitempty"`
	StrikePoints     int            `json:"strikePoints"`
	CloseNote        string         `json:"closeNote,omitempty"`
	ClosedAt         *time.Time     `json:"closedAt,omitempty"`
	ClosedByName     string         `json:"closedByName,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`

	// 列表附带的计数
	EvidenceCount int64 `json:"evidenceCount"`
	ActionCount   int64 `json:"actionCount"`
	OpenNotices   int64 `json:"openNotices"`
}

// PublicCase 应用侧看到的案件：只有对外说明与标为可见的证据。
type PublicCase struct {
	ID            int64      `json:"id"`
	Title         string     `json:"title"`
	Category      string     `json:"category"`
	Severity      string     `json:"severity"`
	Status        string     `json:"status"`
	Outcome       string     `json:"outcome,omitempty"`
	PublicSummary string     `json:"publicSummary,omitempty"`
	StrikePoints  int        `json:"strikePoints"`
	Evidence      []Evidence `json:"evidence"`
	ClosedAt      *time.Time `json:"closedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
}

// ForApp 转为应用侧视图。evidence 应只传 VisibleToApp 的那些。
func (c Case) ForApp(evidence []Evidence) PublicCase {
	visible := make([]Evidence, 0, len(evidence))
	for _, item := range evidence {
		if !item.VisibleToApp {
			continue
		}
		item.CreatedByAdminID = nil
		item.CreatedByName = ""
		visible = append(visible, item)
	}
	return PublicCase{
		ID: c.ID, Title: c.Title, Category: c.Category, Severity: c.Severity,
		Status: c.Status, Outcome: c.Outcome, PublicSummary: c.PublicSummary,
		StrikePoints: c.StrikePoints, Evidence: visible, ClosedAt: c.ClosedAt, CreatedAt: c.CreatedAt,
	}
}

// CaseInput 立案 / 编辑案件。
type CaseInput struct {
	Title         string `json:"title"`
	Category      string `json:"category"`
	Severity      string `json:"severity"`
	Summary       string `json:"summary"`
	PublicSummary string `json:"publicSummary"`
	// SignalKey 由异常信号立案时填信号类型
	SignalKey string `json:"signalKey,omitempty"`
	// AssignToMe 立案即由自己承办
	AssignToMe bool `json:"assignToMe"`
}

// CaseCloseInput 结案。
type CaseCloseInput struct {
	Outcome string `json:"outcome"`
	Note    string `json:"note"`
	// StrikePoints 记分；nil 表示按严重度取策略默认值（仅违规成立时记分）
	StrikePoints *int `json:"strikePoints,omitempty"`
}

// CaseQuery 案件查询。
type CaseQuery struct {
	AppID      int64  `json:"appid"`
	Status     string `json:"status"`
	Open       bool   `json:"open"`
	Severity   string `json:"severity"`
	Category   string `json:"category"`
	AssigneeID int64  `json:"assigneeId"`
	Keyword    string `json:"keyword"`
	Page       int    `json:"page"`
	Limit      int    `json:"limit"`
}

// CaseListResult 案件分页。
type CaseListResult struct {
	Items      []Case `json:"items"`
	Page       int    `json:"page"`
	Limit      int    `json:"limit"`
	Total      int64  `json:"total"`
	TotalPages int    `json:"totalPages"`
}

// ── 案件时间线 ──

const (
	CaseEventCreated      = "created"
	CaseEventUpdated      = "updated"
	CaseEventNote         = "note"
	CaseEventAssigned     = "assigned"
	CaseEventEvidence     = "evidence"
	CaseEventEvidenceDrop = "evidence_removed"
	CaseEventNotice       = "notice"
	CaseEventNoticeUpdate = "notice_update"
	CaseEventAction       = "action"
	CaseEventSchedule     = "schedule"
	CaseEventAppeal       = "appeal"
	CaseEventStrike       = "strike"
	CaseEventClosed       = "closed"
	CaseEventReopened     = "reopened"
)

// CaseEvent 案件时间线的一条。
type CaseEvent struct {
	ID           int64          `json:"id"`
	CaseID       int64          `json:"caseId"`
	AppID        int64          `json:"appid"`
	Kind         string         `json:"kind"`
	ActorAdminID *int64         `json:"actorAdminId,omitempty"`
	ActorName    string         `json:"actorName,omitempty"`
	Content      string         `json:"content,omitempty"`
	Data         map[string]any `json:"data,omitempty"`
	CreatedAt    time.Time      `json:"createdAt"`
}

// ── 证据 ──

const (
	EvidenceText    = "text"
	EvidenceLink    = "link"
	EvidenceFile    = "file"
	EvidenceMetrics = "metrics"
)

// Evidence 一条证据。
type Evidence struct {
	ID               int64       `json:"id"`
	CaseID           int64       `json:"caseId"`
	AppID            int64       `json:"appid"`
	Kind             string      `json:"kind"`
	Title            string      `json:"title,omitempty"`
	Content          string      `json:"content,omitempty"`
	URL              string      `json:"url,omitempty"`
	Attachment       *Attachment `json:"attachment,omitempty"`
	VisibleToApp     bool        `json:"visibleToApp"`
	CreatedByAdminID *int64      `json:"createdByAdminId,omitempty"`
	CreatedByName    string      `json:"createdByName,omitempty"`
	CreatedAt        time.Time   `json:"createdAt"`
}

// EvidenceInput 添加证据。
type EvidenceInput struct {
	Kind         string      `json:"kind"`
	Title        string      `json:"title"`
	Content      string      `json:"content"`
	URL          string      `json:"url"`
	Attachment   *Attachment `json:"attachment,omitempty"`
	VisibleToApp bool        `json:"visibleToApp"`
}

// CaseDetail 案件详情：案件本身 + 时间线 + 证据 + 关联的动作、通知、申诉、记分、计划。
type CaseDetail struct {
	Case      Case           `json:"case"`
	Events    []CaseEvent    `json:"events"`
	Evidence  []Evidence     `json:"evidence"`
	Actions   []ActionRecord `json:"actions"`
	Notices   []Notice       `json:"notices"`
	Appeals   []Appeal       `json:"appeals"`
	Strikes   []Strike       `json:"strikes"`
	Schedules []Schedule     `json:"schedules"`
	// SuggestedPoints 按严重度与记分策略算出的建议分
	SuggestedPoints int `json:"suggestedPoints"`
}

// ── 附件 ──

// Attachment 上传到平台存储的附件。Ref 是 storage://{configID}/{key} 引用，URL 读取时换算。
type Attachment struct {
	Ref         string `json:"ref"`
	Name        string `json:"name"`
	ContentType string `json:"contentType,omitempty"`
	Size        int64  `json:"size,omitempty"`
	URL         string `json:"url,omitempty"`
}

// IsImage 是否按图片内联展示。
func (a Attachment) IsImage() bool {
	return strings.HasPrefix(strings.ToLower(a.ContentType), "image/")
}

// UnmarshalJSON 兼容第一期申诉里只存了地址字符串的附件。
func (a *Attachment) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmed, "\"") {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		*a = Attachment{Ref: raw, Name: raw}
		return nil
	}
	type plain Attachment
	var value plain
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	*a = Attachment(value)
	return nil
}
