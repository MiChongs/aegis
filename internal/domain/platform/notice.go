package platform

import "time"

// ── 整改通知 ──
//
// 处置之前先给应用一次自己改正的机会：期限 + 逐条整改要求。
// 应用管理员逐条答复，平台逐条验收；全部通过即整改完成。
//
// 逾期规则只看通知状态是不是 open（还有没答复或被退回的条目）：
// 已全部答复、等平台验收（submitted）的通知到期不升级 —— 平台验收慢不该算在应用头上。
// 平台在期限之后退回条目，通知回到 open，下一轮巡检即按逾期处理；需要再给时间就先延期。

const (
	NoticeStatusOpen      = "open"      // 待整改
	NoticeStatusSubmitted = "submitted" // 已全部答复，待验收
	NoticeStatusAccepted  = "accepted"  // 整改通过
	NoticeStatusEscalated = "escalated" // 逾期，已自动执行升级动作
	NoticeStatusOverdue   = "overdue"   // 逾期，未配置升级动作或升级失败
	NoticeStatusCancelled = "cancelled" // 已撤销
)

const (
	NoticeItemPending   = "pending"
	NoticeItemSubmitted = "submitted"
	NoticeItemAccepted  = "accepted"
	NoticeItemRejected  = "rejected"
)

// NoticeOpen 通知是否仍在办理（会进入逾期巡检或等待验收）。
func NoticeOpen(status string) bool {
	return status == NoticeStatusOpen || status == NoticeStatusSubmitted
}

// Notice 整改通知。
type Notice struct {
	ID                int64             `json:"id"`
	AppID             int64             `json:"appid"`
	AppName           string            `json:"appName,omitempty"`
	AppKey            string            `json:"appKey,omitempty"`
	CaseID            *int64            `json:"caseId,omitempty"`
	Title             string            `json:"title"`
	Content           string            `json:"content,omitempty"`
	DeadlineAt        time.Time         `json:"deadlineAt"`
	Status            string            `json:"status"`
	Escalation        *NoticeEscalation `json:"escalation,omitempty"`
	EscalatedActionID *int64            `json:"escalatedActionId,omitempty"`
	EscalationError   string            `json:"escalationError,omitempty"`
	IssuedByAdminID   *int64            `json:"issuedByAdminId,omitempty"`
	IssuedByName      string            `json:"issuedByName,omitempty"`
	ResolvedAt        *time.Time        `json:"resolvedAt,omitempty"`
	Items             []NoticeItem      `json:"items"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
}

// ForApp 应用侧视图：去掉平台工作人员身份与升级失败的内部错误。
func (n Notice) ForApp() Notice {
	n.IssuedByAdminID = nil
	n.IssuedByName = ""
	n.EscalationError = ""
	items := make([]NoticeItem, len(n.Items))
	for i, item := range n.Items {
		item.ReviewedByName = ""
		items[i] = item
	}
	n.Items = items
	return n
}

// NoticeEscalation 逾期升级动作。只允许限制 / 冻结 / 停运：
// 永久性的封禁与归档必须由人来决定，不能由一个到点的定时任务替人做。
type NoticeEscalation struct {
	Action          string        `json:"action"`
	DurationSeconds int64         `json:"durationSeconds,omitempty"`
	Restrictions    *Restrictions `json:"restrictions,omitempty"`
	Reason          string        `json:"reason"`
	RevokeSessions  bool          `json:"revokeSessions"`
}

// NoticeItem 一条整改要求。
type NoticeItem struct {
	ID              int64        `json:"id"`
	NoticeID        int64        `json:"noticeId"`
	Seq             int          `json:"seq"`
	Requirement     string       `json:"requirement"`
	Status          string       `json:"status"`
	Response        string       `json:"response,omitempty"`
	Attachments     []Attachment `json:"attachments"`
	RespondedByName string       `json:"respondedByName,omitempty"`
	RespondedAt     *time.Time   `json:"respondedAt,omitempty"`
	ReviewNote      string       `json:"reviewNote,omitempty"`
	ReviewedByName  string       `json:"reviewedByName,omitempty"`
	ReviewedAt      *time.Time   `json:"reviewedAt,omitempty"`
}

// NoticeInput 下发整改通知。
type NoticeInput struct {
	CaseID  *int64 `json:"caseId,omitempty"`
	Title   string `json:"title"`
	Content string `json:"content"`
	// DeadlineAt 与 DeadlineDays 二选一；都为空用策略默认天数
	DeadlineAt   *time.Time        `json:"deadlineAt,omitempty"`
	DeadlineDays int               `json:"deadlineDays,omitempty"`
	Items        []string          `json:"items"`
	Escalation   *NoticeEscalation `json:"escalation,omitempty"`
	NotifyAdmins bool              `json:"notifyAdmins"`
}

// NoticeResponseInput 应用逐条答复。
type NoticeResponseInput struct {
	Items []NoticeItemResponse `json:"items"`
}

// NoticeItemResponse 一条答复。
type NoticeItemResponse struct {
	ID          int64        `json:"id"`
	Response    string       `json:"response"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// NoticeReviewInput 平台逐条验收。
type NoticeReviewInput struct {
	Items []NoticeItemReview `json:"items"`
}

// NoticeItemReview 一条验收结论。
type NoticeItemReview struct {
	ID       int64  `json:"id"`
	Decision string `json:"decision"`
	Note     string `json:"note"`
}

// NoticeQuery 整改通知查询。
type NoticeQuery struct {
	AppID   int64  `json:"appid"`
	CaseID  int64  `json:"caseId"`
	Status  string `json:"status"`
	Open    bool   `json:"open"`
	Overdue bool   `json:"overdue"`
	Page    int    `json:"page"`
	Limit   int    `json:"limit"`
}

// NoticeListResult 整改通知分页。
type NoticeListResult struct {
	Items      []Notice `json:"items"`
	Page       int      `json:"page"`
	Limit      int      `json:"limit"`
	Total      int64    `json:"total"`
	TotalPages int      `json:"totalPages"`
}

// NoticeStatusAfterResponse 应用答复后通知应处的状态：没有待答复或被退回的条目即进入待验收。
func NoticeStatusAfterResponse(items []NoticeItem) string {
	for _, item := range items {
		if item.Status == NoticeItemPending || item.Status == NoticeItemRejected {
			return NoticeStatusOpen
		}
	}
	return NoticeStatusSubmitted
}

// NoticeStatusAfterReview 平台验收后通知应处的状态：全部通过即整改完成，否则回到待整改。
func NoticeStatusAfterReview(items []NoticeItem) string {
	if len(items) == 0 {
		return NoticeStatusOpen
	}
	awaiting := false
	for _, item := range items {
		switch item.Status {
		case NoticeItemAccepted:
		case NoticeItemSubmitted:
			// 还有没验收的条目：维持待验收
			awaiting = true
		default:
			return NoticeStatusOpen
		}
	}
	if awaiting {
		return NoticeStatusSubmitted
	}
	return NoticeStatusAccepted
}
