package ticket

import "time"

// 新功能提议的评论（docs/feedback-proposals.md「评论」）。
//
// 同一应用的用户在公开的提议下补充想法、配图、点赞；处理人以官方身份发评论，置顶显示。
// 投票中与待做阶段可以发评论，已上线与不再公开的提议只能看、不能再发。
// 评论是一层平铺的，不做楼中楼。

// 评论作者类型（feedback_proposal_comments.author_type）
const (
	CommentAuthorUser  = "user"
	CommentAuthorAdmin = "admin"
)

// 评论在用户端显示的身份
const (
	CommentRoleAuthor   = "author"   // 提议人自己
	CommentRoleOfficial = "official" // 处理人以官方身份发的
)

// 评论的长度与配图上限、发评论频率
const (
	ProposalCommentMaxRunes    = 1000
	ProposalCommentMaxImages   = 4
	ProposalCommentReasonMax   = 200
	ProposalCommentHourlyMax   = 20
	ProposalCommentDailyMax    = 100
	ProposalCommentPageMax     = 50
	ProposalCommentPageDefault = 20
)

// ProposalCommentsOpen 该阶段能不能发评论：投票中与待做可以，其余只能看。
func ProposalCommentsOpen(phase string) bool {
	return phase == ProposalVoting || phase == ProposalPlanned
}

// ProposalQuote 只返回一层公开摘要，原评论删除后随引用关系一起消失。
type ProposalQuote struct {
	ID         int64  `json:"id,string"`
	AuthorName string `json:"authorName"`
	Content    string `json:"content"`
	ImageCount int    `json:"imageCount"`
}

// ProposalComment 一条评论（仓储层读出的原始数据，出网视图由服务层组装）。
type ProposalComment struct {
	QuoteID    *int64
	Quote      *ProposalQuote
	ID         int64
	TicketID   int64
	AppID      int64
	AuthorType string
	UserID     *int64
	AdminID    *int64
	// AuthorName 用户评论是此刻的昵称（没有昵称用账号）；官方评论是处理人的显示名，只给管理端看
	AuthorName string
	AuthorRef  AvatarRef
	// AppName 应用名：官方评论在用户端以它署名
	AppName   string
	Content   string
	LikeCount int64
	// Liked 当前用户点过赞（管理端恒为假）
	Liked       bool
	ReportCount int64
	CreatedAt   time.Time
	Images      []Attachment
}

// ProposalCommentQuery 评论分页。
type ProposalCommentQuery struct {
	TicketID int64
	// ViewerID 当前用户（用来带出「我点过赞」），管理端为 0
	ViewerID int64
	// Sort hot 赞多的在前（默认）/ latest 新的在前；官方评论总在最前
	Sort string
	// ReportedOnly 只看被举报过的（管理端）
	ReportedOnly bool
	Page         int
	Limit        int
}
