package platform

import "time"

// ── 计划治理 ──
//
// 预约在某个时刻执行一次治理动作（例如「给你三天迁移数据，周五零点归档」）。
// 到点由 API 实例的后台循环认领执行，走与立即执行完全相同的 Apply；
// 期限从执行时刻起算。危险档位按**预约那一刻**操作者的权限判定并随计划落库，
// 否则预约人事后被收回权限，计划就会在执行时无声失败。

const (
	ScheduleStatusPending   = "pending"
	ScheduleStatusExecuted  = "executed"
	ScheduleStatusCancelled = "cancelled"
	ScheduleStatusFailed    = "failed"
)

// ScheduleMaxAhead 最远能预约多久之后。
const ScheduleMaxAhead = 365 * 24 * time.Hour

// Schedule 一条计划治理。
type Schedule struct {
	ID               int64       `json:"id"`
	AppID            int64       `json:"appid"`
	AppName          string      `json:"appName,omitempty"`
	AppKey           string      `json:"appKey,omitempty"`
	CaseID           *int64      `json:"caseId,omitempty"`
	Input            ActionInput `json:"input"`
	ExecuteAt        time.Time   `json:"executeAt"`
	Status           string      `json:"status"`
	Error            string      `json:"error,omitempty"`
	ExecutedActionID *int64      `json:"executedActionId,omitempty"`
	ExecutedAt       *time.Time  `json:"executedAt,omitempty"`
	ActorCanDanger   bool        `json:"actorCanDanger"`
	CreatedByAdminID *int64      `json:"createdByAdminId,omitempty"`
	CreatedByName    string      `json:"createdByName,omitempty"`
	CancelledByName  string      `json:"cancelledByName,omitempty"`
	CancelReason     string      `json:"cancelReason,omitempty"`
	CreatedAt        time.Time   `json:"createdAt"`
	UpdatedAt        time.Time   `json:"updatedAt"`
}

// ForApp 应用侧视图：只保留动作、对外理由、执行时刻与状态。
func (s Schedule) ForApp() Schedule {
	s.Input = ActionInput{
		Action:          s.Input.Action,
		Reason:          s.Input.Reason,
		Restrictions:    s.Input.Restrictions,
		DurationSeconds: s.Input.DurationSeconds,
		EndAt:           s.Input.EndAt,
	}
	s.CreatedByAdminID = nil
	s.CreatedByName = ""
	s.CancelledByName = ""
	s.CancelReason = ""
	s.Error = ""
	return s
}

// ScheduleInput 预约治理。
type ScheduleInput struct {
	ExecuteAt time.Time   `json:"executeAt"`
	Action    ActionInput `json:"action"`
}

// ScheduleQuery 计划查询。
type ScheduleQuery struct {
	AppID  int64  `json:"appid"`
	Status string `json:"status"`
	Page   int    `json:"page"`
	Limit  int    `json:"limit"`
}

// ScheduleListResult 计划分页。
type ScheduleListResult struct {
	Items      []Schedule `json:"items"`
	Page       int        `json:"page"`
	Limit      int        `json:"limit"`
	Total      int64      `json:"total"`
	TotalPages int        `json:"totalPages"`
}

// ── 关注名单与标签 ──

// Profile 应用的平台侧档案：关注、标签、内部备注。只在平台侧可见。
type Profile struct {
	AppID         int64      `json:"appid"`
	Watched       bool       `json:"watched"`
	WatchReason   string     `json:"watchReason,omitempty"`
	Tags          []string   `json:"tags"`
	Note          string     `json:"note,omitempty"`
	UpdatedByName string     `json:"updatedByName,omitempty"`
	UpdatedAt     *time.Time `json:"updatedAt,omitempty"`
}

// ProfileInput 修改档案。
type ProfileInput struct {
	Watched     bool     `json:"watched"`
	WatchReason string   `json:"watchReason"`
	Tags        []string `json:"tags"`
	Note        string   `json:"note"`
}

// TagCount 标签与使用它的应用数。
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}
