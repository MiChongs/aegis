package httptransport

import (
	"strings"

	ticketdomain "aegis/internal/domain/ticket"
)

// ─────────────── 工单列表 / 详情 ───────────────

// TicketListQuery 管理端列表查询参数。
// 逗号分隔的多值字段（status/priority/tags）在 handler 里拆分。
type TicketListQuery struct {
	AppID *int64 `form:"appid"`
	// Kind ticket / feedback，缺省为全部（仅管理端生效，用户端入口固定类型）
	Kind          string `form:"kind"`
	Status        string `form:"status"`
	Priority      string `form:"priority"`
	CategoryID    *int64 `form:"categoryId"`
	GroupID       *int64 `form:"groupId"`
	AssigneeID    *int64 `form:"assigneeId"`
	Unassigned    bool   `form:"unassigned"`
	RequesterID   *int64 `form:"requesterId"`
	Keyword       string `form:"keyword"`
	Tags          string `form:"tags"`
	SLAState      string `form:"slaState"`
	OverdueOnly   bool   `form:"overdueOnly"`
	CreatedFrom   string `form:"createdFrom"`
	CreatedTo     string `form:"createdTo"`
	Rated         *bool  `form:"rated"`
	SortBy        string `form:"sortBy"`
	SortDir       string `form:"sortDir"`
	IncludeClosed bool   `form:"includeClosed"`
	// Mine=true 时强制只看指派给自己的工单（「我的待办」快捷视图）
	Mine bool `form:"mine"`
	// Owned 只看我创建的应用；OwnedFirst 我创建的应用排前面
	Owned      bool `form:"owned"`
	OwnedFirst bool `form:"ownedFirst"`
	// Proposals=exclude 不含新功能提议（意见反馈的反馈台用，提议在提议页单独处理）
	Proposals string `form:"proposals"`
	Page      int    `form:"page"`
	Limit     int    `form:"limit"`
	// TZ 解读 keyword 里「今天」「2026-11-01」所用的时区（IANA 名，如 Asia/Shanghai）
	TZ string `form:"tz"`
	// Facets=true 时带关键词的第一页回传按状态分的命中数（search.facets）
	Facets bool `form:"facets"`
}

// TicketSearchSuggestQuery 搜索框补全的取值建议。
type TicketSearchSuggestQuery struct {
	// Key 搜索键（规范名或别名）：assignee / requester / app / category / group / tag / platform / version / device
	Key   string `form:"key" binding:"required"`
	Q     string `form:"q"`
	Kind  string `form:"kind"`
	AppID *int64 `form:"appid"`
	Limit int    `form:"limit"`
}

// TicketCreateRequest 建单请求。
type TicketCreateRequest struct {
	AppID int64 `json:"appid"`
	// Kind ticket / feedback，缺省 ticket；选了分类时跟分类走
	Kind             string         `json:"kind"`
	RequesterType    string         `json:"requesterType"`
	RequesterUserID  *int64         `json:"requesterUserId"`
	RequesterAdminID *int64         `json:"requesterAdminId"`
	RequesterName    string         `json:"requesterName"`
	RequesterContact string         `json:"requesterContact"`
	CategoryID       *int64         `json:"categoryId"`
	Title            string         `json:"title" binding:"required"`
	Content          string         `json:"content" binding:"required"`
	ContentType      string         `json:"contentType"`
	Priority         string         `json:"priority"`
	Source           string         `json:"source"`
	AssigneeAdminID  *int64         `json:"assigneeAdminId"`
	GroupID          *int64         `json:"groupId"`
	Tags             []string       `json:"tags"`
	Metadata         map[string]any `json:"metadata"`
	AttachmentIDs    []int64        `json:"attachmentIds"`
}

// ToCommand 转成领域命令。
func (r TicketCreateRequest) ToCommand() ticketdomain.CreateCommand {
	return ticketdomain.CreateCommand{
		AppID:            r.AppID,
		Kind:             strings.TrimSpace(strings.ToLower(r.Kind)),
		RequesterType:    r.RequesterType,
		RequesterUserID:  r.RequesterUserID,
		RequesterAdminID: r.RequesterAdminID,
		RequesterName:    r.RequesterName,
		RequesterContact: r.RequesterContact,
		CategoryID:       r.CategoryID,
		Title:            r.Title,
		Content:          r.Content,
		ContentType:      r.ContentType,
		Priority:         r.Priority,
		Source:           r.Source,
		AssigneeAdminID:  r.AssigneeAdminID,
		GroupID:          r.GroupID,
		Tags:             r.Tags,
		Metadata:         r.Metadata,
		AttachmentIDs:    r.AttachmentIDs,
	}
}

// TicketReplyRequest 回复请求。
type TicketReplyRequest struct {
	Content       string         `json:"content" binding:"required"`
	ContentType   string         `json:"contentType"`
	Internal      bool           `json:"internal"`
	AttachmentIDs []int64        `json:"attachmentIds"`
	Metadata      map[string]any `json:"metadata"`
	NextStatus    string         `json:"nextStatus"`
	// QuickReplyID 非零时记一次快捷回复使用量
	QuickReplyID int64 `json:"quickReplyId"`
}

// TicketMessageRetractRequest 撤回一条回复。请求体可省略；原因也可放在查询参数 reason 里。
type TicketMessageRetractRequest struct {
	Reason string `json:"reason"`
}

// TicketUpdateRequest 字段更新请求。指针 = 不传则不改。
type TicketUpdateRequest struct {
	Title      *string   `json:"title"`
	CategoryID *int64    `json:"categoryId"`
	Priority   *string   `json:"priority"`
	Tags       *[]string `json:"tags"`
	Locked     *bool     `json:"locked"`
}

// TicketAssignRequest 指派请求。
type TicketAssignRequest struct {
	AssigneeAdminID *int64 `json:"assigneeAdminId"`
	GroupID         *int64 `json:"groupId"`
	AutoPick        bool   `json:"autoPick"`
	Reason          string `json:"reason"`
}

// TicketStatusRequest 状态流转请求。
type TicketStatusRequest struct {
	Status   string `json:"status" binding:"required"`
	Reason   string `json:"reason"`
	Solution string `json:"solution"`
	// Reward 非空时同时给这条反馈发放奖励积分（先发奖励，失败则状态不变）
	Reward *FeedbackRewardGrantRequest `json:"reward"`
}

// TicketRatingRequest 满意度评价请求。
type TicketRatingRequest struct {
	Rating  int16  `json:"rating" binding:"required"`
	Comment string `json:"comment"`
}

// TicketBulkRequest 批量操作请求。
type TicketBulkRequest struct {
	IDs             []int64  `json:"ids" binding:"required"`
	Action          string   `json:"action" binding:"required"`
	AssigneeAdminID *int64   `json:"assigneeAdminId"`
	GroupID         *int64   `json:"groupId"`
	Status          string   `json:"status"`
	Priority        string   `json:"priority"`
	Tags            []string `json:"tags"`
	Reason          string   `json:"reason"`
}

// TicketWatchersRequest 关注人设置。
type TicketWatchersRequest struct {
	AdminIDs []int64 `json:"adminIds"`
}

// TicketCancelRequest 用户撤单。
type TicketCancelRequest struct {
	Reason string `json:"reason"`
}

// ─────────────── 配置 ───────────────

// TicketCategoryRequest 分类新建/更新。
type TicketCategoryRequest struct {
	AppID int64 `json:"appid"`
	// Kind ticket / feedback。新建缺省 ticket，更新缺省保持原值
	Kind            string                   `json:"kind"`
	ParentID        *int64                   `json:"parentId"`
	Key             string                   `json:"key" binding:"required"`
	Name            string                   `json:"name" binding:"required"`
	Description     string                   `json:"description"`
	DefaultPriority string                   `json:"defaultPriority"`
	DefaultGroupID  *int64                   `json:"defaultGroupId"`
	SLAPolicyID     *int64                   `json:"slaPolicyId"`
	FormSchema      []ticketdomain.FormField `json:"formSchema"`
	UserSubmittable *bool                    `json:"userSubmittable"`
	// Proposal 公开提议（只对反馈分类有效）。更新时不传表示保持原值
	Proposal *bool `json:"proposal"`
	Sort     int   `json:"sort"`
	Enabled  *bool `json:"enabled"`
}

// ToDomain 转领域对象。未传的布尔字段取安全默认值。
func (r TicketCategoryRequest) ToDomain(id int64) ticketdomain.Category {
	item := ticketdomain.Category{
		ID:              id,
		AppID:           r.AppID,
		Kind:            r.Kind,
		ParentID:        r.ParentID,
		Key:             r.Key,
		Name:            r.Name,
		Description:     r.Description,
		DefaultPriority: r.DefaultPriority,
		DefaultGroupID:  r.DefaultGroupID,
		SLAPolicyID:     r.SLAPolicyID,
		FormSchema:      r.FormSchema,
		UserSubmittable: true,
		Sort:            r.Sort,
		Enabled:         true,
	}
	if r.UserSubmittable != nil {
		item.UserSubmittable = *r.UserSubmittable
	}
	if r.Enabled != nil {
		item.Enabled = *r.Enabled
	}
	item.ProposalPatch = r.Proposal
	return item
}

// TicketGroupRequest 处理组新建/更新。
type TicketGroupRequest struct {
	AppID          int64  `json:"appid"`
	Key            string `json:"key" binding:"required"`
	Name           string `json:"name" binding:"required"`
	Description    string `json:"description"`
	AssignStrategy string `json:"assignStrategy"`
	Enabled        *bool  `json:"enabled"`
}

// TicketGroupMembersRequest 组成员全量设置。
type TicketGroupMembersRequest struct {
	Members []TicketGroupMemberInput `json:"members"`
}

// TicketGroupMemberInput 单个成员。
type TicketGroupMemberInput struct {
	AdminID int64  `json:"adminId"`
	Role    string `json:"role"`
}

// TicketSLARequest SLA 策略新建/更新。
type TicketSLARequest struct {
	AppID                int64                       `json:"appid"`
	Name                 string                      `json:"name" binding:"required"`
	Description          string                      `json:"description"`
	FirstResponseMinutes map[string]int              `json:"firstResponseMinutes"`
	ResolveMinutes       map[string]int              `json:"resolveMinutes"`
	BusinessHours        *ticketdomain.BusinessHours `json:"businessHours"`
	WarnRatio            float64                     `json:"warnRatio"`
	Enabled              *bool                       `json:"enabled"`
}

// TicketQuickReplyRequest 快捷回复新建/更新。
type TicketQuickReplyRequest struct {
	AppID      int64  `json:"appid"`
	Title      string `json:"title" binding:"required"`
	Content    string `json:"content" binding:"required"`
	CategoryID *int64 `json:"categoryId"`
	// Private=true 时归属当前管理员，仅自己可见
	Private bool  `json:"private"`
	Sort    int   `json:"sort"`
	Enabled *bool `json:"enabled"`
}
