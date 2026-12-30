package organization

import (
	"encoding/json"
	"time"
)

// 审批触发场景
const (
	TriggerMemberJoin  = "member_join"
	TriggerMemberLeave = "member_leave"
	TriggerDeptCreate  = "dept_create"
	TriggerDeptDelete  = "dept_delete"
	TriggerRoleChange  = "role_change"
	TriggerAppBind     = "app_bind"
)

// 审批人类型
const (
	ApproverLeader   = "leader"   // 申请涉及部门的负责人（逐级向上找第一个有负责人的部门）
	ApproverPosition = "position" // 指定岗位的任意持有者
	ApproverAdmin    = "admin"    // 指定成员本人
	ApproverOrgRole  = "org_role" // 组织角色（如全部管理员）
)

// MaxApprovalSteps 一条流程的步骤上限
const MaxApprovalSteps = 10

// ApprovalChain 组织审批链配置
type ApprovalChain struct {
	ID          int64          `json:"-"`
	UUID        string         `json:"id"`
	OrgUUID     string         `json:"orgId"`
	Name        string         `json:"name"`
	TriggerType string         `json:"triggerType"`
	Steps       []ApprovalStep `json:"steps"`
	IsActive    bool           `json:"isActive"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// ApprovalStep 审批步骤
type ApprovalStep struct {
	Name         string `json:"name,omitempty"`
	ApproverType string `json:"approverType"`
	ApproverID   int64  `json:"approverId,omitempty"`
	ApproverName string `json:"approverName,omitempty"`
	PositionUUID string `json:"positionId,omitempty"`
	PositionName string `json:"positionName,omitempty"`
	ApproverRole string `json:"approverRole,omitempty"`
}

// ApprovalInstance 审批实例。Steps 是发起那一刻的步骤快照，之后改流程不影响进行中的审批。
type ApprovalInstance struct {
	ID               int64           `json:"-"`
	UUID             string          `json:"id"`
	ChainUUID        string          `json:"chainId,omitempty"`
	ChainName        string          `json:"chainName"`
	OrgID            int64           `json:"-"`
	OrgUUID          string          `json:"orgId"`
	OrgName          string          `json:"orgName"`
	TriggerType      string          `json:"triggerType"`
	Summary          string          `json:"summary"`
	RequesterID      int64           `json:"requesterId"`
	RequesterName    string          `json:"requesterName"`
	RequesterAvatar  string          `json:"requesterAvatar"`
	SubjectData      json.RawMessage `json:"subjectData"`
	Steps            []ApprovalStep  `json:"steps"`
	CurrentStep      int             `json:"currentStep"`
	TotalSteps       int             `json:"totalSteps"`
	Status           string          `json:"status"`
	StepsResult      []StepResult    `json:"stepsResult"`
	PendingIDs       []int64         `json:"-"`
	PendingApprovers []ApproverRef   `json:"pendingApprovers"`
	ExecuteStatus    string          `json:"executeStatus"`
	ExecuteError     string          `json:"executeError,omitempty"`
	FinishedAt       *time.Time      `json:"finishedAt,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

// ApproverRef 审批人引用
type ApproverRef struct {
	AdminID     int64  `json:"adminId"`
	Account     string `json:"account"`
	DisplayName string `json:"displayName"`
	Avatar      string `json:"avatar"`
}

// StepResult 审批步骤结果
type StepResult struct {
	Step         int       `json:"step"`
	ApproverID   int64     `json:"approverId"`
	ApproverName string    `json:"approverName,omitempty"`
	Action       string    `json:"action"` // approved / rejected / auto / reassigned
	Comment      string    `json:"comment"`
	At           time.Time `json:"at"`
}

// ApprovalChainInput 创建审批链
type ApprovalChainInput struct {
	Name        string         `json:"name"`
	TriggerType string         `json:"triggerType"`
	Steps       []ApprovalStep `json:"steps"`
	IsActive    *bool          `json:"isActive,omitempty"`
}

// UpdateApprovalChainInput 更新审批链
type UpdateApprovalChainInput struct {
	Name     *string         `json:"name,omitempty"`
	Steps    *[]ApprovalStep `json:"steps,omitempty"`
	IsActive *bool           `json:"isActive,omitempty"`
}

// ApprovalQuery 审批列表查询。OrgID 为 0 时跨组织，按 Box 过滤与 AdminID 相关的。
type ApprovalQuery struct {
	OrgID       int64
	AdminID     int64
	Box         string // pending / submitted / handled
	Status      string
	TriggerType string
	Page, Limit int
}

// ApprovalPayload 审批通过后要执行的动作。Kind 决定用哪个字段；整份存进 subject_data。
type ApprovalPayload struct {
	Kind        string           `json:"kind"`
	AddMember   *AddMemberInput  `json:"addMember,omitempty"`
	AdminID     int64            `json:"adminId,omitempty"`
	OrgRole     string           `json:"orgRole,omitempty"`
	InviteUUID  string           `json:"inviteId,omitempty"`
	CreateDept  *CreateDeptInput `json:"createDept,omitempty"`
	Outline     []DeptOutline    `json:"outline,omitempty"`
	ParentUUID  string           `json:"parentId,omitempty"`
	DeptUUID    string           `json:"deptId,omitempty"`
	Strategy    string           `json:"strategy,omitempty"`
	RoleUUID    string           `json:"roleId,omitempty"`
	Grant       *GrantRoleInput  `json:"grant,omitempty"`
	AppID       int64            `json:"appId,omitempty"`
	Owned       bool             `json:"owned,omitempty"`
	SelfService bool             `json:"selfService,omitempty"`
}

// 审批动作种类
const (
	ActionAddMember    = "add_member"
	ActionAcceptInvite = "accept_invite"
	ActionRemoveMember = "remove_member"
	ActionCreateDept   = "create_dept"
	ActionBatchDept    = "batch_dept"
	ActionDeleteDept   = "delete_dept"
	ActionMemberRole   = "member_role"
	ActionGrantRole    = "grant_role"
	ActionBindApp      = "bind_app"
)

// CollaborationGroup 跨部门协作组
type CollaborationGroup struct {
	ID          int64     `json:"-"`
	UUID        string    `json:"id"`
	OrgUUID     string    `json:"orgId"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Depts       []DeptRef `json:"departments"`
	Permissions []string  `json:"permissions"`
	MemberCount int       `json:"memberCount"`
	CreatedAt   time.Time `json:"createdAt"`
}

// CollabGroupInput 创建 / 更新协作组
type CollabGroupInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	DeptUUIDs   []string `json:"deptIds"`
	Permissions []string `json:"permissions"`
}
