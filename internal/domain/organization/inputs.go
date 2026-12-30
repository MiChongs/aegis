package organization

import "time"

// ── 组织 ──

// CopyFrom 新建组织时复制另一个组织的架构（不含成员）
type CopyFrom struct {
	OrgUUID        string `json:"orgId"`
	Departments    bool   `json:"departments"`
	Positions      bool   `json:"positions"`
	Roles          bool   `json:"roles"`
	ApprovalChains bool   `json:"approvalChains"`
}

// DeptOutline 批量建部门的一个节点，可嵌套
type DeptOutline struct {
	Name     string        `json:"name"`
	Kind     string        `json:"kind,omitempty"`
	Children []DeptOutline `json:"children,omitempty"`
}

// CountOutline 大纲里的部门总数
func CountOutline(items []DeptOutline) int {
	total := len(items)
	for _, item := range items {
		total += CountOutline(item.Children)
	}
	return total
}

// CreateOrgInput 创建组织。代码由系统生成，没有录入口。
type CreateOrgInput struct {
	Name         string        `json:"name"`
	Kind         string        `json:"kind"`
	ParentUUID   string        `json:"parentId,omitempty"`
	Description  string        `json:"description"`
	LogoURL      string        `json:"logoURL"`
	Contact      Contact       `json:"contact"`
	Industry     string        `json:"industry"`
	Region       string        `json:"region"`
	Quota        *Quota        `json:"quota,omitempty"`
	ExpiresAt    *time.Time    `json:"expiresAt,omitempty"`
	OwnerAdminID int64         `json:"ownerAdminId,omitempty"`
	CopyFrom     *CopyFrom     `json:"copyFrom,omitempty"`
	Departments  []DeptOutline `json:"departments,omitempty"`
}

// ContactPatch 联系人的部分更新
type ContactPatch struct {
	Name  *string `json:"name,omitempty"`
	Email *string `json:"email,omitempty"`
	Phone *string `json:"phone,omitempty"`
}

// UpdateOrgInput 更新组织资料，nil 字段表示不修改
type UpdateOrgInput struct {
	Name        *string       `json:"name,omitempty"`
	Kind        *string       `json:"kind,omitempty"`
	Description *string       `json:"description,omitempty"`
	LogoURL     *string       `json:"logoURL,omitempty"`
	Contact     *ContactPatch `json:"contact,omitempty"`
	Industry    *string       `json:"industry,omitempty"`
	Region      *string       `json:"region,omitempty"`
}

// QuotaInput 配额与有效期，ExpiresAt 为 nil 表示长期有效
type QuotaInput struct {
	Quota
	ExpiresAt *time.Time `json:"expiresAt"`
}

// OrgListQuery 组织列表查询
type OrgListQuery struct {
	Keyword    string
	Status     string // active / suspended / archived / expired / expiring / near_quota
	Kind       string
	ParentUUID string
	RootOnly   bool
	OnlyMine   bool
	Sort       string
	Page       int
	Limit      int
	// ViewerID 查看者；AllVisible 为 false 时只返回他所在的组织
	ViewerID   int64
	AllVisible bool
}

// Summary 跨组织统计，范围是调用者看得到的组织
type Summary struct {
	AllOrganizations     bool     `json:"allOrganizations"`
	CanCreateRoot        bool     `json:"canCreateRoot"`
	PlatformPermissions  []string `json:"platformPermissions"`
	Total                int      `json:"total"`
	Active               int      `json:"active"`
	Suspended            int      `json:"suspended"`
	Archived             int      `json:"archived"`
	Expired              int      `json:"expired"`
	ExpiringSoon         int      `json:"expiringSoon"`
	Members              int      `json:"members"`
	Departments          int      `json:"departments"`
	Apps                 int      `json:"apps"`
	NearQuota            int      `json:"nearQuota"`
	MyPendingApprovals   int      `json:"myPendingApprovals"`
	MyPendingInvitations int      `json:"myPendingInvitations"`
}

// ── 部门 ──

// CreateDeptInput 创建部门
type CreateDeptInput struct {
	ParentUUID  string `json:"parentId,omitempty"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	LeaderAdmin int64  `json:"leaderId,omitempty"`
	MemberLimit int    `json:"memberLimit"`
}

// UpdateDeptInput 更新部门
type UpdateDeptInput struct {
	Name        *string `json:"name,omitempty"`
	Kind        *string `json:"kind,omitempty"`
	Description *string `json:"description,omitempty"`
	LeaderAdmin *int64  `json:"leaderId,omitempty"`
	ClearLeader bool    `json:"clearLeader,omitempty"`
	Status      *string `json:"status,omitempty"`
	MemberLimit *int    `json:"memberLimit,omitempty"`
}

// MoveDeptInput 移动部门。ParentUUID 为空表示移动到组织根；Position 是移动后在同级中的下标，缺省排到末尾。
type MoveDeptInput struct {
	ParentUUID string `json:"parentId"`
	Position   *int   `json:"position,omitempty"`
}

// DeleteDeptStrategy 删除非空部门时对子部门与成员的处置策略
type DeleteDeptStrategy string

const (
	// DeleteRestrict 有子部门或成员时拒绝删除（默认，最安全）
	DeleteRestrict DeleteDeptStrategy = "restrict"
	// DeleteCascade 连同整棵子树一并删除，成员保留组织籍
	DeleteCascade DeleteDeptStrategy = "cascade"
	// DeleteReparent 子部门与直属成员上移一层，并入被删部门的父节点
	DeleteReparent DeleteDeptStrategy = "reparent"
)

// ── 成员 ──

// AddMemberInput 直接把管理员加入组织（超管 / 组织管理员用，跳过邀请）
type AddMemberInput struct {
	AdminID     int64    `json:"adminId"`
	OrgRole     string   `json:"orgRole"`
	Title       string   `json:"title"`
	DeptUUIDs   []string `json:"deptIds,omitempty"`
	PrimaryDept string   `json:"primaryDeptId,omitempty"`
}

// UpdateMemberInput 更新组织成员档案
type UpdateMemberInput struct {
	OrgRole     *string `json:"orgRole,omitempty"`
	Title       *string `json:"title,omitempty"`
	Status      *string `json:"status,omitempty"`
	PrimaryDept *string `json:"primaryDeptId,omitempty"`
}

// MemberListQuery 组织成员查询
type MemberListQuery struct {
	Keyword string
	OrgRole string
	Status  string
	// RoleUUID / PositionUUID 自定义角色与岗位
	RoleUUID     string
	PositionUUID string
	Sort         string
	// DeptScope 调用者看得到的部门：nil 不限。自己始终看得到自己。
	DeptScope []int64
	ViewerID  int64
	// DeptUUID 限定部门；IncludeSubDepts 为 true 时含子部门成员
	DeptUUID       string
	IncludeSubDept bool
	// Unassigned 为 true 时只看尚未加入任何部门的成员
	Unassigned bool
	Page       int
	Limit      int
}

// AssignDeptInput 调整成员的部门归属
type AssignDeptInput struct {
	DeptUUIDs   []string `json:"deptIds"`
	PrimaryDept string   `json:"primaryDeptId,omitempty"`
	// Replace 为 true 时以 DeptUUIDs 全量覆盖，否则增量追加
	Replace bool `json:"replace"`
}

// SetDeptMemberInput 设置部门内成员属性
type SetDeptMemberInput struct {
	IsLeader     *bool      `json:"isLeader,omitempty"`
	PositionUUID *string    `json:"positionId,omitempty"`
	JobTitle     *string    `json:"jobTitle,omitempty"`
	ReportingTo  *int64     `json:"reportingTo,omitempty"`
	ClearReport  bool       `json:"clearReporting,omitempty"`
	DelegateTo   *int64     `json:"delegateTo,omitempty"`
	DelegateTill *time.Time `json:"delegateExpiresAt,omitempty"`
	ClearDeleg   bool       `json:"clearDelegate,omitempty"`
}

// ── 岗位 ──

// UpdatePositionInput 更新岗位，nil 字段不动
type UpdatePositionInput struct {
	Name        *string `json:"name,omitempty"`
	Level       *int    `json:"level,omitempty"`
	Description *string `json:"description,omitempty"`
}

// CreatePositionInput 创建岗位
type CreatePositionInput struct {
	Name        string `json:"name"`
	Level       int    `json:"level"`
	Description string `json:"description"`
}

// ── 角色 ──

// UpdateRoleInput 更新组织角色，nil 字段不动
type UpdateRoleInput struct {
	Name        *string   `json:"name,omitempty"`
	Description *string   `json:"description,omitempty"`
	Permissions *[]string `json:"permissions,omitempty"`
	IsDefault   *bool     `json:"isDefault,omitempty"`
}

// CreateRoleInput 创建组织角色
type CreateRoleInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	IsDefault   bool     `json:"isDefault"`
}

// GrantRoleInput 授予组织角色
type GrantRoleInput struct {
	AdminIDs      []int64 `json:"adminIds"`
	ScopeDeptUUID string  `json:"scopeDeptId,omitempty"`
}

// ── 邀请 ──

// InviteInput 邀请加入组织 / 部门
type InviteInput struct {
	AdminIDs []int64 `json:"adminIds"`
	DeptUUID string  `json:"deptId,omitempty"`
	OrgRole  string  `json:"orgRole"`
	IsLeader bool    `json:"isLeader"`
	Message  string  `json:"message"`
}

// InvitationQuery 邀请列表查询：OrgID 非 0 时看整个组织的，否则按 AdminID 与 Role 看自己的
type InvitationQuery struct {
	OrgID     int64
	DeptScope []int64
	AdminID   int64
	Role      string // sent / received
	Status    string
	Keyword   string
	Page      int
	Limit     int
}

// ActivityQuery 操作日志查询
type ActivityQuery struct {
	Action      string
	ActorID     int64
	Keyword     string
	From, To    *time.Time
	Page, Limit int
}

// BatchMemberInput 批量操作成员
type BatchMemberInput struct {
	Action    string   `json:"action"` // add / remove / status / role / departments
	AdminIDs  []int64  `json:"adminIds"`
	OrgRole   string   `json:"orgRole,omitempty"`
	Status    string   `json:"status,omitempty"`
	DeptUUIDs []string `json:"deptIds,omitempty"`
	Replace   bool     `json:"replace,omitempty"`
}

// MemberFailure 批量操作中失败的一人
type MemberFailure struct {
	AdminID int64  `json:"adminId"`
	Message string `json:"message"`
}

// BatchResult 批量操作结果；Pending 是进入审批的成员
type BatchResult struct {
	Succeeded []int64         `json:"succeeded"`
	Pending   []int64         `json:"pending"`
	Failed    []MemberFailure `json:"failed"`
}

// NewBatchResult 列表字段非空的空结果
func NewBatchResult() *BatchResult {
	return &BatchResult{Succeeded: []int64{}, Pending: []int64{}, Failed: []MemberFailure{}}
}

// OrgFailure 批量变更组织状态中失败的一个
type OrgFailure struct {
	OrgUUID string `json:"orgId"`
	Message string `json:"message"`
}

// OrgBatchResult 批量变更组织状态的结果
type OrgBatchResult struct {
	Succeeded []string     `json:"succeeded"`
	Failed    []OrgFailure `json:"failed"`
}

// ── 导入导出 ──

// ImportRow Excel 导入的一行
type ImportRow struct {
	RowNo    int    `json:"rowNo"`
	DeptPath string `json:"deptPath"` // 「技术中心/平台组」
	Account  string `json:"account"`  // 管理员登录账号
	Title    string `json:"title"`
	OrgRole  string `json:"orgRole"`
	Position string `json:"position"` // 岗位名称
	IsLeader bool   `json:"isLeader"`
	ReportTo string `json:"reportTo"` // 上级账号
}

// ImportIssue 导入校验问题
type ImportIssue struct {
	RowNo   int    `json:"rowNo"`
	Field   string `json:"field"`
	Value   string `json:"value"`
	Message string `json:"message"`
	Fatal   bool   `json:"fatal"`
}

// ImportResult 导入结果
type ImportResult struct {
	DryRun       bool          `json:"dryRun"`
	TotalRows    int           `json:"totalRows"`
	DeptCreated  int           `json:"deptCreated"`
	MemberAdded  int           `json:"memberAdded"`
	MemberUpdate int           `json:"memberUpdated"`
	Skipped      int           `json:"skipped"`
	Issues       []ImportIssue `json:"issues"`
}

// ── 组织总览 ──

// WeekCount 某一周的数量
type WeekCount struct {
	Week  string `json:"week"`
	Count int    `json:"count"`
}

// ChildOrg 直属下级组织
type ChildOrg struct {
	UUID        string `json:"id"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	MemberCount int    `json:"memberCount"`
}

// Overview 组织概览：给控制台首屏一次取齐
type Overview struct {
	Organization  Organization   `json:"organization"`
	Stats         OverviewStats  `json:"stats"`
	RoleBreakdown map[string]int `json:"roleBreakdown"`
	TopDepts      []DeptRef      `json:"topDepartments"`
	JoinTrend     []WeekCount    `json:"joinTrend"`
	Children      []ChildOrg     `json:"children"`
	RecentLogs    []ActivityLog  `json:"recentActivity"`
}

// OverviewStats 概览统计
type OverviewStats struct {
	MemberTotal      int `json:"memberTotal"`
	MemberActive     int `json:"memberActive"`
	MemberSuspended  int `json:"memberSuspended"`
	MemberJoined30d  int `json:"memberJoined30d"`
	DeptTotal        int `json:"deptTotal"`
	DeptMaxDepth     int `json:"deptMaxDepth"`
	DeptNoLeader     int `json:"deptNoLeader"`
	PositionTotal    int `json:"positionTotal"`
	RoleTotal        int `json:"roleTotal"`
	AppTotal         int `json:"appTotal"`
	PendingInvites   int `json:"pendingInvites"`
	PendingApprovals int `json:"pendingApprovals"`
	Unassigned       int `json:"unassignedMembers"`
	ChildOrgs        int `json:"childOrgs"`
}
