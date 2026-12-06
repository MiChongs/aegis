package httptransport

import (
	"errors"
	"time"

	platformdomain "aegis/internal/domain/platform"
)

// GovernanceActionRequest 单应用治理动作请求。
//
// `restrictions` 只在 restrict / update 生效；其余状态用服务端预设，
// 避免"前端传了一组限制、后端按另一组执行"这类两处配同一件事的分叉。
type GovernanceActionRequest struct {
	Action          string                       `json:"action" binding:"required"`
	Reason          string                       `json:"reason"`
	Restrictions    *platformdomain.Restrictions `json:"restrictions,omitempty"`
	Evidence        map[string]any               `json:"evidence,omitempty"`
	EndAt           string                       `json:"endAt,omitempty"`
	DurationSeconds int64                        `json:"durationSeconds,omitempty"`
	RevokeSessions  bool                         `json:"revokeSessions"`
	NotifyAdmins    bool                         `json:"notifyAdmins"`
	// CaseID 依据的案件
	CaseID *int64 `json:"caseId,omitempty"`
	// Note 内部备注（只在平台侧可见）
	Note string `json:"note,omitempty"`
}

// ToInput 转换为领域入参。endAt 为 RFC3339。
func (r GovernanceActionRequest) ToInput() (platformdomain.ActionInput, error) {
	input := platformdomain.ActionInput{
		Action:          r.Action,
		Reason:          r.Reason,
		Restrictions:    r.Restrictions,
		Evidence:        r.Evidence,
		DurationSeconds: r.DurationSeconds,
		RevokeSessions:  r.RevokeSessions,
		NotifyAdmins:    r.NotifyAdmins,
		CaseID:          r.CaseID,
		Note:            r.Note,
	}
	endAt, err := parseOptionalDateTime(r.EndAt)
	if err != nil {
		return input, err
	}
	input.EndAt = endAt
	return input, nil
}

// GovernanceBatchActionRequest 批量治理请求。
type GovernanceBatchActionRequest struct {
	AppIDs []int64 `json:"appids" binding:"required"`
	GovernanceActionRequest
}

// GovernanceRevokeSessionsRequest 强制下线全站会话请求。
type GovernanceRevokeSessionsRequest struct {
	Reason string `json:"reason"`
}

// GovernanceAppealRequest 提交治理申诉 / 申请复审。
type GovernanceAppealRequest struct {
	Content     string                      `json:"content" binding:"required"`
	Attachments []platformdomain.Attachment `json:"attachments,omitempty"`
}

// GovernanceAppealReviewRequest 申诉裁决。
type GovernanceAppealReviewRequest struct {
	Decision     string                        `json:"decision" binding:"required"`
	Note         string                        `json:"note"`
	InternalNote string                        `json:"internalNote"`
	Restore      *bool                         `json:"restore,omitempty"`
	Partial      *GovernancePartialReliefInput `json:"partial,omitempty"`
}

// GovernancePartialReliefInput 部分通过的减轻措施。
type GovernancePartialReliefInput struct {
	State           string                       `json:"state" binding:"required"`
	Restrictions    *platformdomain.Restrictions `json:"restrictions,omitempty"`
	EndAt           string                       `json:"endAt,omitempty"`
	DurationSeconds int64                        `json:"durationSeconds,omitempty"`
}

// ToDomain 转换为领域入参。
func (r *GovernancePartialReliefInput) ToDomain() (*platformdomain.PartialRelief, error) {
	if r == nil {
		return nil, nil
	}
	endAt, err := parseOptionalDateTime(r.EndAt)
	if err != nil {
		return nil, err
	}
	return &platformdomain.PartialRelief{State: r.State, Restrictions: r.Restrictions, EndAt: endAt, DurationSeconds: r.DurationSeconds}, nil
}

// GovernanceAppealMessageRequest 申诉对话里的一条。
type GovernanceAppealMessageRequest struct {
	Content     string                      `json:"content"`
	Attachments []platformdomain.Attachment `json:"attachments,omitempty"`
	// Internal 内部备注（仅平台侧）
	Internal bool `json:"internal"`
	// RequestInfo 要求补充材料（仅平台侧）
	RequestInfo bool `json:"requestInfo"`
}

// GovernanceCaseRequest 立案 / 编辑案件。
type GovernanceCaseRequest struct {
	Title         string `json:"title"`
	Category      string `json:"category"`
	Severity      string `json:"severity"`
	Summary       string `json:"summary"`
	PublicSummary string `json:"publicSummary"`
	// Signal 由异常信号立案时填信号类型，标题与案情由服务端生成
	Signal     string `json:"signal,omitempty"`
	AssignToMe bool   `json:"assignToMe"`
}

// GovernanceCaseAssignRequest 承办。
type GovernanceCaseAssignRequest struct {
	// Self 为真即由自己承办，为假即取消承办
	Self bool `json:"self"`
}

// GovernanceTextRequest 只带一段文字的请求（备注、理由）。
type GovernanceTextRequest struct {
	Content string `json:"content"`
	Reason  string `json:"reason"`
}

// GovernanceEvidenceVisibilityRequest 证据对应用是否可见。
type GovernanceEvidenceVisibilityRequest struct {
	VisibleToApp bool `json:"visibleToApp"`
}

// GovernanceNoticeRequest 下发整改通知。
type GovernanceNoticeRequest struct {
	CaseID       *int64                           `json:"caseId,omitempty"`
	Title        string                           `json:"title"`
	Content      string                           `json:"content"`
	DeadlineAt   string                           `json:"deadlineAt,omitempty"`
	DeadlineDays int                              `json:"deadlineDays,omitempty"`
	Items        []string                         `json:"items"`
	Escalation   *platformdomain.NoticeEscalation `json:"escalation,omitempty"`
	NotifyAdmins bool                             `json:"notifyAdmins"`
}

// ToInput 转换为领域入参。
func (r GovernanceNoticeRequest) ToInput() (platformdomain.NoticeInput, error) {
	deadline, err := parseOptionalDateTime(r.DeadlineAt)
	if err != nil {
		return platformdomain.NoticeInput{}, err
	}
	return platformdomain.NoticeInput{
		CaseID: r.CaseID, Title: r.Title, Content: r.Content, DeadlineAt: deadline, DeadlineDays: r.DeadlineDays,
		Items: r.Items, Escalation: r.Escalation, NotifyAdmins: r.NotifyAdmins,
	}, nil
}

// GovernanceNoticeExtendRequest 整改延期。
type GovernanceNoticeExtendRequest struct {
	DeadlineAt string `json:"deadlineAt,omitempty"`
	Days       int    `json:"days,omitempty"`
}

// GovernanceScheduleRequest 预约治理。
type GovernanceScheduleRequest struct {
	ExecuteAt string                  `json:"executeAt" binding:"required"`
	Action    GovernanceActionRequest `json:"action" binding:"required"`
}

// ToInput 转换为领域入参。
func (r GovernanceScheduleRequest) ToInput() (platformdomain.ScheduleInput, error) {
	executeAt, err := parseOptionalDateTime(r.ExecuteAt)
	if err != nil {
		return platformdomain.ScheduleInput{}, err
	}
	if executeAt == nil {
		return platformdomain.ScheduleInput{}, errors.New("missing executeAt")
	}
	action, err := r.Action.ToInput()
	if err != nil {
		return platformdomain.ScheduleInput{}, err
	}
	return platformdomain.ScheduleInput{ExecuteAt: *executeAt, Action: action}, nil
}

// GovernanceDetailResponse 单应用治理工作台（平台侧）。
type GovernanceDetailResponse struct {
	platformdomain.Workspace
	// RecentActions / PendingAppeal 与第一期详情结构兼容
	RecentActions []platformdomain.ActionRecord `json:"recentActions"`
	PendingAppeal *platformdomain.Appeal        `json:"pendingAppeal,omitempty"`
}

// parseRangeTime 解析筛选用的时间（RFC3339），非法值视为未填。
func parseRangeTime(value string) *time.Time {
	parsed, err := parseOptionalDateTime(value)
	if err != nil {
		return nil
	}
	return parsed
}
