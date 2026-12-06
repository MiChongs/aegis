package httptransport

import (
	appdomain "aegis/internal/domain/app"
	notificationdomain "aegis/internal/domain/notification"
	userdomain "aegis/internal/domain/user"
	auditmiddleware "aegis/internal/middleware"
	pgrepo "aegis/internal/repository/postgres"
	apperrors "aegis/pkg/errors"
	"aegis/pkg/response"
	"aegis/pkg/timeutil"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5/pgconn"
)

type appIDResolver interface {
	GetApp(ctx context.Context, appID int64) (*appdomain.App, error)
	GetAppByKey(ctx context.Context, appKey string) (*appdomain.App, error)
}

// PasswordLoginRequest 登录请求
//
// 设备信息字段：
//   - DeviceID（json: deviceId）：设备唯一识别码，推荐由客户端生成 UUID/指纹
//   - Device（json: device）：设备可读名称，如 "iPhone 15 Pro" / "Chrome on Windows"
//   - MarkCode（json: markcode）：向后兼容字段，仅作 DeviceID 回落使用，新代码请直接用 deviceId
//
// 服务端还支持从 HTTP Header `X-Device-Id` / `X-Device-Name` 读取。
type PasswordLoginRequest struct {
	AppID         int64  `json:"appid" form:"appid" binding:"required"`
	Account       string `json:"account" form:"account" binding:"required"`
	Password      string `json:"password" form:"password" binding:"required"`
	DeviceID      string `json:"deviceId" form:"deviceId"`
	Device        string `json:"device" form:"device"`
	MarkCode      string `json:"markcode" form:"markcode"` // Deprecated: 使用 DeviceID
	CaptchaID     string `json:"captchaId" form:"captchaId"`
	CaptchaAnswer string `json:"captchaAnswer" form:"captchaAnswer"`
}

type PasswordRegisterRequest struct {
	AppID         int64  `json:"appid" form:"appid" binding:"required"`
	Account       string `json:"account" form:"account" binding:"required"`
	Password      string `json:"password" form:"password" binding:"required"`
	Nickname      string `json:"nickname" form:"nickname"`
	DeviceID      string `json:"deviceId" form:"deviceId"`
	Device        string `json:"device" form:"device"`
	MarkCode      string `json:"markcode" form:"markcode"` // Deprecated
	CaptchaID     string `json:"captchaId" form:"captchaId"`
	CaptchaAnswer string `json:"captchaAnswer" form:"captchaAnswer"`
}

type OAuthAuthURLRequest struct {
	AppID    int64  `json:"appid" form:"appid" binding:"required"`
	Provider string `json:"provider" form:"provider" binding:"required"`
	DeviceID string `json:"deviceId" form:"deviceId"`
	Device   string `json:"device" form:"device"`
	MarkCode string `json:"markcode" form:"markcode"` // Deprecated
}

// OAuthMobileLoginRequest 原生 SDK 拿到第三方令牌后换会话。
//
// 身份只认服务端拿 accessToken 向服务商查回来的结果；providerUserId / openId 只用来核对，
// unionId、nickname、avatar、email、rawProfile 这些客户端自报的资料已不再采信，保留字段只为兼容旧客户端。
type OAuthMobileLoginRequest struct {
	AppID          int64  `json:"appid" form:"appid" binding:"required"`
	Provider       string `json:"provider" form:"provider" binding:"required"`
	AccessToken    string `json:"accessToken" form:"accessToken"`
	OpenID         string `json:"openId" form:"openId"`
	ProviderUserID string `json:"providerUserId" form:"providerUserId"`
	// DeferRegistration 未绑定时返回关联凭证（oauthLink），由用户选择快速注册或绑定已有账号
	DeferRegistration bool           `json:"deferRegistration" form:"deferRegistration"`
	UnionID           string         `json:"unionId" form:"unionId"`
	Nickname          string         `json:"nickname" form:"nickname"`
	Avatar            string         `json:"avatar" form:"avatar"`
	Email             string         `json:"email" form:"email"`
	RefreshToken      string         `json:"refreshToken" form:"refreshToken"`
	DeviceID          string         `json:"deviceId" form:"deviceId"`
	Device            string         `json:"device" form:"device"`
	MarkCode          string         `json:"markcode" form:"markcode"` // Deprecated
	RawProfile        map[string]any `json:"rawProfile"`
}

// claimedOpenID 客户端声称的第三方 ID：新字段 openId 优先，兼容旧字段 providerUserId。
func (r OAuthMobileLoginRequest) claimedOpenID() string {
	if openID := strings.TrimSpace(r.OpenID); openID != "" {
		return openID
	}
	return strings.TrimSpace(r.ProviderUserID)
}

type RefreshRequest struct {
	Token        string `json:"token" form:"token"`
	RefreshToken string `json:"refreshToken" form:"refreshToken"`
	DeviceID     string `json:"deviceId" form:"deviceId"`
	Device       string `json:"device" form:"device"`
	MarkCode     string `json:"markcode" form:"markcode"` // Deprecated
}

type VerifyPasswordRequest struct {
	Password string `json:"password" form:"password" binding:"required"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword" form:"currentPassword"`
	// OldPassword currentPassword 的别名：旧版 Kotlin SDK 发的是这个名字，读不到就会被当成「当前密码错误」
	OldPassword string `json:"oldPassword" form:"oldPassword"`
	NewPassword string `json:"newPassword" form:"newPassword" binding:"required"`
}

type LegacyModifyPasswordRequest struct {
	AppID       int64  `json:"appid" form:"appid" binding:"required"`
	OldPassword string `json:"oldPassword" form:"oldPassword"`
	NewPassword string `json:"newPassword" form:"newPassword" binding:"required"`
}

type LegacyModifyUsernameRequest struct {
	AppID int64  `json:"appid" form:"appid" binding:"required"`
	Name  string `json:"name" form:"name" binding:"required"`
}

type LegacyVerifyVIPRequest struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type LegacyDeviceRequest struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type LegacyLogoutDeviceRequest struct {
	AppID int64  `json:"appid" form:"appid" binding:"required"`
	Token string `json:"token" form:"token" binding:"required"`
}

type LegacyDevicesByPasswordRequest struct {
	AppID    int64  `json:"appid" form:"appid" binding:"required"`
	Account  string `json:"account" form:"account" binding:"required"`
	Password string `json:"password" form:"password" binding:"required"`
}

type LegacyLogoutDeviceByPasswordRequest struct {
	AppID    int64  `json:"appid" form:"appid" binding:"required"`
	Account  string `json:"account" form:"account" binding:"required"`
	Password string `json:"password" form:"password" binding:"required"`
	Token    string `json:"token" form:"token" binding:"required"`
}

type SignInRequest struct {
	Location string `json:"location" form:"location"`
	Source   string `json:"source" form:"source"`
}

type PaginationQuery struct {
	Page  int `form:"page"`
	Limit int `form:"limit"`
}

type RankingQuery struct {
	Type  string `form:"type"`
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
}

type LegacyRankingRequest struct {
	AppID    int64  `json:"appid" form:"appid"`
	Type     string `json:"type" form:"type"`
	Page     int    `json:"page" form:"page"`
	PageSize int    `json:"pageSize" form:"pageSize"`
}

type NotificationQuery struct {
	// Status all | unread | read
	Status string `form:"status"`
	// Category 分类 key（docs/notification-center.md），空即全部
	Category string `form:"category"`
	Type     string `form:"type"`
	Level    string `form:"level"`
	Page     int    `form:"page"`
	Limit    int    `form:"limit"`
}

type NotificationReadRequest struct {
	NotificationID int64 `json:"notificationId" form:"notificationId" binding:"required"`
}

type NotificationReadBatchRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

// NotificationReadAllRequest 全部标为已读；给了 category 只处理这一类。
type NotificationReadAllRequest struct {
	Category string `json:"category" form:"category"`
}

// NotificationDeleteBatchRequest 批量删除（≤ 200 条）。
type NotificationDeleteBatchRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

type NotificationClearRequest struct {
	// Status all | read（空即 all）
	Status   string `json:"status" form:"status"`
	Category string `json:"category" form:"category"`
	Type     string `json:"type" form:"type"`
	Level    string `json:"level" form:"level"`
}

// NotificationPreferencesRequest 分类 key → 是否提醒；只改传了的分类。
type NotificationPreferencesRequest struct {
	Categories map[string]bool `json:"categories" binding:"required"`
}

type AppIDQuery struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

// AvatarRestoreRequest 把头像历史里的某一条重新设为当前头像。
type AvatarRestoreRequest struct {
	AssetID int64 `json:"assetId" form:"assetId" binding:"required"`
}

type UpdateProfileRequest struct {
	Nickname string                   `json:"nickname" form:"nickname"`
	Avatar   string                   `json:"avatar" form:"avatar"`
	Email    string                   `json:"email" form:"email"`
	Phone    string                   `json:"phone" form:"phone"`
	Birthday string                   `json:"birthday" form:"birthday"`
	Bio      string                   `json:"bio" form:"bio"`
	Contacts []userdomain.ContactInfo `json:"contacts"`
}

type ConfirmProfileChangeRequest struct {
	Field string `json:"field" form:"field" binding:"required"`
	Code  string `json:"code" form:"code" binding:"required"`
}

type UpdateSettingsRequest struct {
	Category string         `json:"category" form:"category" binding:"required"`
	Settings map[string]any `json:"settings" binding:"required"`
}

type ResetSettingsRequest struct {
	Category string `json:"category" form:"category" binding:"required"`
}

type UserSessionRevokeAllRequest struct {
	IncludeCurrent bool `json:"includeCurrent"`
}

type UserLoginAuditQuery struct {
	Status string `form:"status"`
	Page   int    `form:"page"`
	Limit  int    `form:"limit"`
}

type UserSessionAuditQuery struct {
	EventType string `form:"eventType"`
	Page      int    `form:"page"`
	Limit     int    `form:"limit"`
}

type AdminAppUpsertRequest struct {
	Name                   *string        `json:"name"`
	Status                 *bool          `json:"status"`
	DisabledReason         *string        `json:"disabledReason"`
	RegisterStatus         *bool          `json:"registerStatus"`
	DisabledRegisterReason *string        `json:"disabledRegisterReason"`
	LoginStatus            *bool          `json:"loginStatus"`
	DisabledLoginReason    *string        `json:"disabledLoginReason"`
	Settings               map[string]any `json:"settings"`
}

type AdminAppCreateRequest struct {
	Name *string `json:"name" binding:"required"`
	AdminAppUpsertRequest
}

type AdminAppPolicyRequest struct {
	LoginCheckDevice     bool `json:"loginCheckDevice"`
	LoginCheckUser       bool `json:"loginCheckUser"`
	LoginCheckIP         bool `json:"loginCheckIp"`
	DeviceRebindInterval int  `json:"loginCheckDeviceTimeOut"`
	MultiDeviceLogin     bool `json:"multiDeviceLogin"`
	MultiDeviceLimit     int  `json:"multiDeviceLimit"`
	RegisterCheckIP      bool `json:"registerCheckIp"`
}

type AdminBannerUpsertRequest struct {
	Header    *string    `json:"header"`
	Title     *string    `json:"title"`
	Content   *string    `json:"content"`
	URL       *string    `json:"url"`
	Type      *string    `json:"type"`
	Position  *int       `json:"position"`
	Status    *bool      `json:"status"`
	StartTime *time.Time `json:"startTime"`
	EndTime   *time.Time `json:"endTime"`
}

type AdminNoticeUpsertRequest struct {
	Title   *string `json:"title"`
	Content *string `json:"content"`
	// Type 公告类型：notice / activity / maintenance / update / security
	Type *string `json:"type"`
	// Level 提示级别：normal / important / critical
	Level *string `json:"level"`
	// Status 生命周期：draft / published / archived
	Status    *string    `json:"status"`
	Pinned    *bool      `json:"pinned"`
	StartTime *time.Time `json:"startTime"`
	EndTime   *time.Time `json:"endTime"`
}

// AdminBannerListQuery 管理端 Banner 过滤。刻意不分页：一个应用的 Banner 是个位数，
// 而分页会让拖拽排序失去全局视野 —— 第 2 页的第 1 条拖不到第 1 页去。
type AdminBannerListQuery struct {
	Status  string `form:"status"` // enabled / disabled，空表示不限
	Type    string `form:"type"`
	Keyword string `form:"keyword"`
}

// AdminNoticeListQuery 管理端公告过滤与分页。
type AdminNoticeListQuery struct {
	Status  string `form:"status"`
	Type    string `form:"type"`
	Level   string `form:"level"`
	Keyword string `form:"keyword"`
	Page    int    `form:"page"`
	Limit   int    `form:"limit"`
}

// AdminBannerReorderRequest 拖拽排序：一次提交完整顺序。
// 提交「把第 3 条移到第 1 条」这类增量指令，在两个管理员同时拖拽时
// 会算出谁也没想要的第三种顺序。
type AdminBannerReorderRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

type AdminBatchIDsRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

type AdminUserListQuery struct {
	AppID      int64  `json:"appid" form:"appid"`
	Keyword    string `form:"keyword"`
	Account    string `form:"account"`
	Nickname   string `form:"nickname"`
	Email      string `form:"email"`
	Phone      string `form:"phone"`
	InviteCode string `form:"inviteCode"`
	RegisterIP string `form:"registerIp"`
	MarkCode   string `form:"markcode"`
	CustomID   string `form:"customId"`
	UserID     *int64 `form:"userId"`
	Enabled    *bool  `form:"enabled"`
	// IDs 逗号分隔的用户 ID，按 ID 批量取
	IDs         string `form:"ids"`
	CreatedFrom string `form:"createdFrom"`
	CreatedTo   string `form:"createdTo"`
	// Sort 排序字段：createdAt(默认) / updatedAt / id / account / integral /
	// experience / vipExpireAt / registerTime / nickname / email。
	// 非白名单值静默回落到 createdAt，不报错。
	Sort string `form:"sort"`
	// Order asc / desc（默认 desc）
	Order string `form:"order"`
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
	// VIP 会员状态：member / timed / lifetime / expired / none，其它值视为不限
	VIP string `form:"vip"`
	// IntegralMin / IntegralMax 积分闭区间
	IntegralMin *int64 `form:"integralMin"`
	IntegralMax *int64 `form:"integralMax"`
	// Region 注册属地（省或市）包含匹配
	Region string `form:"region"`
}

// toDomain 列表与导出共用的换算；返回的字符串非空即参数错误的提示。
func (q AdminUserListQuery) toDomain() (userdomain.AdminUserQuery, string) {
	createdFrom, err := parseOptionalDateTime(q.CreatedFrom)
	if err != nil {
		return userdomain.AdminUserQuery{}, "createdFrom 格式错误"
	}
	createdTo, err := parseOptionalDateTime(q.CreatedTo)
	if err != nil {
		return userdomain.AdminUserQuery{}, "createdTo 格式错误"
	}
	// 纯日期的截止日包含当天整天
	if createdTo != nil && len(strings.TrimSpace(q.CreatedTo)) == len("2006-01-02") {
		adjusted := createdTo.Add(24*time.Hour - time.Nanosecond)
		createdTo = &adjusted
	}
	if q.IntegralMin != nil && q.IntegralMax != nil && *q.IntegralMin > *q.IntegralMax {
		return userdomain.AdminUserQuery{}, "积分下限不能大于上限"
	}
	return userdomain.AdminUserQuery{
		Keyword:     q.Keyword,
		Account:     q.Account,
		Nickname:    q.Nickname,
		Email:       q.Email,
		Phone:       q.Phone,
		InviteCode:  q.InviteCode,
		RegisterIP:  q.RegisterIP,
		MarkCode:    q.MarkCode,
		CustomID:    q.CustomID,
		UserID:      q.UserID,
		Enabled:     q.Enabled,
		CreatedFrom: createdFrom,
		CreatedTo:   createdTo,
		VIP:         userdomain.NormalizeVIPFilter(q.VIP),
		IntegralMin: q.IntegralMin,
		IntegralMax: q.IntegralMax,
		Region:      strings.TrimSpace(q.Region),
		Sort:        q.Sort,
		Order:       q.Order,
		Page:        q.Page,
		Limit:       q.Limit,
		IDs:         parseInt64List(q.IDs),
	}, ""
}

// AdminUserSearchQuery 搜索框联想。
type AdminUserSearchQuery struct {
	Q     string `form:"q"`
	Limit int    `form:"limit"`
}

type AdminUserStatusRequest struct {
	Enabled              *bool      `json:"enabled"`
	DisabledEndTime      *time.Time `json:"disabledEndTime"`
	ClearDisabledEndTime bool       `json:"clearDisabledEndTime"`
	DisabledReason       *string    `json:"disabledReason"`
}

type AdminUserBatchStatusRequest struct {
	UserIDs []int64 `json:"userIds" binding:"required"`
	AdminUserStatusRequest
}

// AdminUpdateUserProfileRequest 管理员编辑用户资料。
//
// 指针字段：不带 = 不修改，带空串 = 清空。birthday 是 YYYY-MM-DD，
// 清空生日走 clearBirthday（JSON 里 null 与缺省在指针上无法区分）。
type AdminUpdateUserProfileRequest struct {
	Nickname *string `json:"nickname"`
	Email    *string `json:"email"`
	Phone    *string `json:"phone"`
	// Avatar 外部 http(s) 链接；空串 = 回到默认头像。上传文件走 POST .../avatar。
	Avatar        *string `json:"avatar"`
	Birthday      *string `json:"birthday"`
	ClearBirthday bool    `json:"clearBirthday"`
	Bio           *string `json:"bio"`
}

type AdminResetUserPasswordRequest struct {
	NewPassword string `json:"newPassword" binding:"required"`
}

type AdminAppTrendQuery struct {
	Days int `form:"days"`
}

type AdminAppSignInStatsQuery struct {
	Days int `form:"days"`
}

type AdminAppSignInRecordQuery struct {
	UserID    int64  `form:"userId"`
	Keyword   string `form:"keyword"`
	Source    string `form:"source"`
	BonusType string `form:"bonusType"`
	DateFrom  string `form:"dateFrom"`
	DateTo    string `form:"dateTo"`
	Page      int    `form:"page"`
	Limit     int    `form:"limit"`
}

type AdminLoginAuditQuery struct {
	Keyword string `form:"keyword"`
	Status  string `form:"status"`
	Page    int    `form:"page"`
	Limit   int    `form:"limit"`
}

type AdminSessionAuditQuery struct {
	Keyword   string `form:"keyword"`
	EventType string `form:"eventType"`
	Page      int    `form:"page"`
	Limit     int    `form:"limit"`
}

type AdminRegionStatsQuery struct {
	Type  string `form:"type"`
	Limit int    `form:"limit"`
}

type AdminBulkNotificationRequest struct {
	UserIDs  []int64        `json:"userIds"`
	Keyword  string         `json:"keyword"`
	Enabled  *bool          `json:"enabled"`
	Limit    int            `json:"limit"`
	Type     string         `json:"type" binding:"required"`
	Title    string         `json:"title" binding:"required"`
	Content  string         `json:"content" binding:"required"`
	Level    string         `json:"level"`
	Metadata map[string]any `json:"metadata"`
	// Category 分类 key，空即 announcement（公告活动）
	Category string `json:"category"`
	// Action 跳转动作：{type: route, target: 路由键} 或 {type: url, target: https 地址}
	Action *notificationdomain.Action `json:"action"`
	// Image 配图地址（https）
	Image string `json:"image"`
	// ExpiresAt 过期时间（RFC 3339），过期后不出现在用户的列表里
	ExpiresAt *time.Time `json:"expiresAt"`
}

type AdminNotificationListQuery struct {
	AppID    int64  `json:"appid" form:"appid"`
	Keyword  string `form:"keyword"`
	Category string `form:"category"`
	Type     string `form:"type"`
	Level    string `form:"level"`
	// Status 已读状态：all | read | unread
	Status string `form:"status"`
	// UserID 只看这个人的（管理端用户 ID）
	UserID int64 `form:"userId"`
	// CampaignID 只看这个群发任务发出的
	CampaignID int64 `form:"campaignId"`
	Page       int   `form:"page"`
	Limit      int   `form:"limit"`
}

// AdminNotificationCampaignRequest 发起群发任务：内容 + 目标人群 + 可选定时与幂等键。
type AdminNotificationCampaignRequest struct {
	// RequestID 幂等键（≤ 64 字符）：同一应用重复提交返回第一次建的任务
	RequestID string `json:"requestId"`
	// Type 类型，空即 announcement
	Type    string `json:"type"`
	Title   string `json:"title" binding:"required"`
	Content string `json:"content"`
	// Level info | success | warning | error
	Level    string         `json:"level"`
	Metadata map[string]any `json:"metadata"`
	// Category 分类 key，空即 announcement（公告活动）
	Category string `json:"category"`
	// Action 跳转动作：{type: route, target: 路由键} 或 {type: url, target: https 地址}
	Action *notificationdomain.Action `json:"action"`
	// Image 配图地址（https）
	Image string `json:"image"`
	// ExpiresAt 过期时间（RFC 3339，一年内）
	ExpiresAt *time.Time `json:"expiresAt"`
	// Audience 目标人群：{scope: all（全站）| users（指定用户）| filter（条件筛选）, ...}
	Audience notificationdomain.Audience `json:"audience"`
	// ScheduledAt 定时发送（RFC 3339，90 天内），空即立刻
	ScheduledAt *time.Time `json:"scheduledAt"`
}

// AdminNotificationAudienceRequest 人群预览。
type AdminNotificationAudienceRequest struct {
	Audience notificationdomain.Audience `json:"audience"`
}

// AdminNotificationCampaignListQuery 群发任务列表。
type AdminNotificationCampaignListQuery struct {
	Status string `form:"status"`
	Page   int    `form:"page"`
	Limit  int    `form:"limit"`
}

type LegacyAppNotificationCreateRequest struct {
	AppID    int64          `json:"appid" form:"appid" binding:"required"`
	UserIDs  []int64        `json:"user_ids"`
	Keyword  string         `json:"keyword" form:"keyword"`
	Enabled  *bool          `json:"enabled"`
	Limit    int            `json:"limit" form:"limit"`
	Type     string         `json:"type" form:"type"`
	Title    string         `json:"title" form:"title" binding:"required"`
	Content  string         `json:"content" form:"content" binding:"required"`
	Level    string         `json:"level" form:"level"`
	Metadata map[string]any `json:"metadata"`
}

type AdminNotificationDeleteRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

type AdminNotificationDeleteFilterRequest struct {
	Keyword    string `json:"keyword"`
	Category   string `json:"category"`
	Type       string `json:"type"`
	Level      string `json:"level"`
	Status     string `json:"status"`
	UserID     int64  `json:"userId"`
	CampaignID int64  `json:"campaignId"`
	Limit      int    `json:"limit"`
}

type AdminSettingsStatsQuery struct {
	AppID int64 `form:"appid" binding:"required"`
}

type AdminUserSettingsQuery struct {
	AppID  int64 `form:"appid" binding:"required"`
	UserID int64 `form:"userId" binding:"required"`
}

type AdminBatchInitializeSettingsRequest struct {
	AppID      int64    `json:"appid" form:"appid" binding:"required"`
	BatchSize  int      `json:"batchSize" form:"batchSize"`
	Categories []string `json:"categories" form:"categories"`
}

type AdminInitializeUserSettingsRequest struct {
	AppID      int64    `json:"appid" form:"appid" binding:"required"`
	UserID     int64    `json:"userId" form:"userId" binding:"required"`
	Categories []string `json:"categories" form:"categories"`
}

type AdminSettingsIntegrityQuery struct {
	AppID      int64 `form:"appid" binding:"required"`
	AutoRepair bool  `form:"autoRepair"`
}

type AdminSettingsCleanupQuery struct {
	AppID  int64 `form:"appid" binding:"required"`
	DryRun *bool `form:"dryRun"`
}

type PasswordPolicyAppIDRequest struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type PasswordPolicySetRequest struct {
	AppID  int64                    `json:"appid" form:"appid" binding:"required"`
	Policy appdomain.PasswordPolicy `json:"policy" binding:"required"`
}

type PasswordPolicyTestRequest struct {
	AppID    int64  `json:"appid" form:"appid" binding:"required"`
	Password string `json:"password" form:"password" binding:"required"`
}

type AppPointsStatsRequest struct {
	AppID     int64 `json:"appid" form:"appid" binding:"required"`
	TimeRange int   `json:"time_range" form:"time_range"`
}

// AppAdjustIntegralRequest 文档用的请求模型；实际解析见 decodePointsAdjust（兼容 userId / appId 写法）。
type AppAdjustIntegralRequest struct {
	UserID    int64  `json:"user_id" form:"user_id" binding:"required"`
	AppID     int64  `json:"appid" form:"appid" binding:"required"`
	Amount    int64  `json:"amount" form:"amount" binding:"required"`
	Reason    string `json:"reason" form:"reason"`
	RequestID string `json:"request_id" form:"request_id"`
}

// AppAdjustExperienceRequest 文档用的请求模型；amount 为正增加、为负扣减。
// level_mode 只对扣减有意义：keep（默认）保留现有等级，recalc 按扣减后的经验重新判定（可降级，不低于锁定的保底）。
type AppAdjustExperienceRequest struct {
	UserID    int64  `json:"user_id" form:"user_id" binding:"required"`
	AppID     int64  `json:"appid" form:"appid" binding:"required"`
	Amount    int64  `json:"amount" form:"amount" binding:"required"`
	Reason    string `json:"reason" form:"reason"`
	RequestID string `json:"request_id" form:"request_id"`
	LevelMode string `json:"level_mode" form:"level_mode"`
}

// AppBatchAdjustIntegralRequest 文档用的请求模型。
type AppBatchAdjustIntegralRequest struct {
	UserIDs       []int64 `json:"user_ids" form:"user_ids" binding:"required"`
	AppID         int64   `json:"appid" form:"appid" binding:"required"`
	Amount        int64   `json:"amount" form:"amount" binding:"required"`
	OperationType string  `json:"operation_type" form:"operation_type"`
	Reason        string  `json:"reason" form:"reason"`
	RequestID     string  `json:"request_id" form:"request_id"`
	// Kind integral（默认）/ experience；LevelMode 扣减经验时的等级处理（keep / recalc）
	Kind      string `json:"kind" form:"kind"`
	LevelMode string `json:"level_mode" form:"level_mode"`
}

type SiteCreateRequest struct {
	AppID       int64  `json:"appid" form:"appid" binding:"required"`
	Name        string `json:"name" form:"name" binding:"required"`
	URL         string `json:"url" form:"url" binding:"required"`
	Description string `json:"description" form:"description" binding:"required"`
	Type        string `json:"type" form:"type" binding:"required"`
	Header      string `json:"image" form:"image"`
	Category    string `json:"category" form:"category"`
}

type SiteUpdateRequest struct {
	ID          int64  `json:"id" form:"id" binding:"required"`
	AppID       int64  `json:"appid" form:"appid" binding:"required"`
	Name        string `json:"name" form:"name"`
	URL         string `json:"url" form:"url"`
	Description string `json:"description" form:"description"`
	Type        string `json:"type" form:"type"`
	Header      string `json:"image" form:"image"`
	Category    string `json:"category" form:"category"`
}

type SiteDeleteRequest struct {
	ID    int64 `json:"id" form:"id" binding:"required"`
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type SiteDetailQuery struct {
	ID    int64 `json:"id" form:"id" binding:"required"`
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type SiteListQuery struct {
	AppID     int64  `json:"appid" form:"appid" binding:"required"`
	Page      int    `json:"page" form:"page"`
	PageSize  int    `json:"pageSize" form:"pageSize"`
	Limit     int    `json:"limit" form:"limit"`
	Keyword   string `json:"keyword" form:"keyword"`
	SortBy    string `json:"sortBy" form:"sortBy"`
	SortOrder string `json:"sortOrder" form:"sortOrder"`
	Category  string `json:"category" form:"category"`
	Status    string `json:"status" form:"status"`
}

type RoleApplyRequest struct {
	AppID         int64  `json:"appid" form:"appid" binding:"required"`
	RequestedRole string `json:"requestedRole" form:"requestedRole" binding:"required"`
	Reason        string `json:"reason" form:"reason" binding:"required"`
	Priority      string `json:"priority" form:"priority"`
	ValidDays     int    `json:"validDays" form:"validDays"`
}

type RoleApplicationsQuery struct {
	AppID         int64  `json:"appid" form:"appid" binding:"required"`
	Page          int    `json:"page" form:"page"`
	Limit         int    `json:"limit" form:"limit"`
	Status        string `json:"status" form:"status"`
	RequestedRole string `json:"requestedRole" form:"requestedRole"`
	Priority      string `json:"priority" form:"priority"`
	Keyword       string `json:"keyword" form:"keyword"`
	SortBy        string `json:"sortBy" form:"sortBy"`
	SortOrder     string `json:"sortOrder" form:"sortOrder"`
}

type RoleAppIDQuery struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
}

type RoleResubmitRequest struct {
	AppID  int64  `json:"appid" form:"appid" binding:"required"`
	Reason string `json:"reason" form:"reason"`
}

type VersionCheckQuery struct {
	AppID       int64  `json:"appid" form:"appid" binding:"required"`
	VersionCode int64  `json:"versionCode" form:"versionCode" binding:"required"`
	Platform    string `json:"platform" form:"platform"`
}

type AdminAppVersionListRequest struct {
	AppID     int64  `json:"appid" form:"appid" binding:"required"`
	Page      int    `json:"page" form:"page"`
	Limit     int    `json:"limit" form:"limit"`
	Status    string `json:"status" form:"status"`
	Platform  string `json:"platform" form:"platform"`
	ChannelID int64  `json:"channel_id" form:"channel_id"`
}

type AdminAppVersionDetailRequest struct {
	AppID     int64 `json:"appid" form:"appid" binding:"required"`
	VersionID int64 `json:"version_id" form:"version_id" binding:"required"`
}

type AdminAppVersionSaveRequest struct {
	AppID        int64          `json:"appid" form:"appid" binding:"required"`
	VersionID    int64          `json:"version_id" form:"version_id"`
	ChannelID    *int64         `json:"channel_id"`
	Version      string         `json:"version" form:"version"`
	VersionCode  int64          `json:"version_code" form:"version_code"`
	Description  string         `json:"description" form:"description"`
	ReleaseNotes string         `json:"release_notes" form:"release_notes"`
	DownloadURL  string         `json:"download_url" form:"download_url"`
	FileSize     int64          `json:"file_size" form:"file_size"`
	FileHash     string         `json:"file_hash" form:"file_hash"`
	ForceUpdate  *bool          `json:"force_update"`
	UpdateType   string         `json:"update_type" form:"update_type"`
	Platform     string         `json:"platform" form:"platform"`
	MinOSVersion string         `json:"min_os_version" form:"min_os_version"`
	Status       string         `json:"status" form:"status"`
	Metadata     map[string]any `json:"metadata"`
}

type AdminVersionChannelDetailRequest struct {
	AppID     int64 `json:"appid" form:"appid" binding:"required"`
	ChannelID int64 `json:"channel_id" form:"channel_id" binding:"required"`
}

// AdminVersionChannelSaveRequest 兼容接口（/api/admin/app/version/channel/*）的请求体：应用与渠道由请求体指定。
type AdminVersionChannelSaveRequest struct {
	AppID     int64 `json:"appid" form:"appid" binding:"required"`
	ChannelID int64 `json:"channel_id" form:"channel_id"`
	AdminVersionChannelBody
}

// AdminVersionChannelBody 渠道的可写字段。路径式接口（/api/admin/apps/:appkey/channels）只绑定这一部分 ——
// 应用已经在路径上，再要求请求体带 appid 只会让新控制台的每次保存都被 required 校验拦下。
type AdminVersionChannelBody struct {
	Name           string                  `json:"name" form:"name"`
	Code           string                  `json:"code" form:"code"`
	Description    string                  `json:"description" form:"description"`
	IsDefault      *bool                   `json:"is_default"`
	Status         *bool                   `json:"status"`
	Priority       *int                    `json:"priority"`
	Color          string                  `json:"color" form:"color"`
	Level          string                  `json:"level" form:"level"`
	RolloutPct     *int                    `json:"rollout_pct"`
	Platforms      []string                `json:"platforms"`
	MinVersionCode *int64                  `json:"min_version_code"`
	MaxVersionCode *int64                  `json:"max_version_code"`
	Rules          []appdomain.ChannelRule `json:"rules"`
	TargetAudience map[string]any          `json:"targetAudience"`
	SelfJoin       *bool                   `json:"self_join"`
}

type AdminVersionChannelUsersRequest struct {
	AppID     int64   `json:"appid" form:"appid" binding:"required"`
	ChannelID int64   `json:"channel_id" form:"channel_id" binding:"required"`
	UserIDs   []int64 `json:"user_ids"`
	Page      int     `json:"page" form:"page"`
	Limit     int     `json:"limit" form:"limit"`
}

type AdminVersionPreviewMatchRequest struct {
	AppID          int64          `json:"appid" form:"appid" binding:"required"`
	TargetAudience map[string]any `json:"targetAudience"`
	ChannelID      int64          `json:"channel_id" form:"channel_id"`
}

type AdminRoleApplicationDetailRequest struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
	ID    int64 `json:"id" form:"id" binding:"required"`
}

type AdminRoleApplicationReviewRequest struct {
	AppID        int64  `json:"appid" form:"appid" binding:"required"`
	ID           int64  `json:"id" form:"id" binding:"required"`
	Action       string `json:"action" form:"action" binding:"required"`
	ReviewReason string `json:"reviewReason" form:"reviewReason"`
}

type AdminRoleApplicationBatchReviewRequest struct {
	AppID        int64   `json:"appid" form:"appid" binding:"required"`
	IDs          []int64 `json:"ids" binding:"required"`
	Action       string  `json:"action" form:"action" binding:"required"`
	ReviewReason string  `json:"reviewReason" form:"reviewReason"`
}

type AdminSiteDetailRequest struct {
	AppID int64 `json:"appid" form:"appid" binding:"required"`
	ID    int64 `json:"id" form:"id" binding:"required"`
}

type AdminSiteAuditRequest struct {
	AppID  int64  `json:"appid" form:"appid" binding:"required"`
	SiteID int64  `json:"siteId" form:"siteId" binding:"required"`
	Status string `json:"status" form:"status" binding:"required"`
	Reason string `json:"reason" form:"reason"`
}

type AdminSiteBatchAuditRequest struct {
	AppID   int64   `json:"appid" form:"appid" binding:"required"`
	SiteIDs []int64 `json:"siteIds" binding:"required"`
	Status  string  `json:"status" form:"status" binding:"required"`
	Reason  string  `json:"reason" form:"reason"`
}

type AdminSiteTogglePinRequest struct {
	AppID    int64 `json:"appid" form:"appid" binding:"required"`
	ID       int64 `json:"id" form:"id" binding:"required"`
	IsPinned bool  `json:"is_pinned" form:"is_pinned"`
}

type AdminSiteUserRequest struct {
	AppID  int64 `json:"appid" form:"appid" binding:"required"`
	UserID int64 `json:"userId" form:"userId" binding:"required"`
}

func bind(c *gin.Context, target any) error {
	rawBody, hasRawBody := snapshotRequestBody(c)
	if err := c.ShouldBind(target); err != nil {
		if fallbackErr := bindRawJSONFallback(c, target, rawBody, hasRawBody); fallbackErr == nil {
			return nil
		}
		return normalizeBindError(err)
	}
	return nil
}

func snapshotRequestBody(c *gin.Context) ([]byte, bool) {
	if c == nil || c.Request == nil || c.Request.Body == nil || c.Request.Body == http.NoBody {
		return nil, false
	}
	if strings.Contains(strings.ToLower(c.ContentType()), "multipart/form-data") {
		return nil, false
	}

	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, false
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	return body, true
}

func bindRawJSONFallback(c *gin.Context, target any, rawBody []byte, hasRawBody bool) error {
	if !hasRawBody || len(bytes.TrimSpace(rawBody)) == 0 || !shouldFallbackToJSONBinding(c, rawBody) {
		return errors.New("skip raw json fallback")
	}
	return binding.JSON.BindBody(rawBody, target)
}

func shouldFallbackToJSONBinding(c *gin.Context, rawBody []byte) bool {
	if c == nil || c.Request == nil {
		return false
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead:
		return false
	}

	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		return false
	}
	if trimmed[0] != '{' && trimmed[0] != '[' {
		return false
	}

	contentType := strings.ToLower(strings.TrimSpace(c.ContentType()))
	if contentType == "" {
		return true
	}
	if strings.Contains(contentType, "json") || strings.Contains(contentType, "text/plain") {
		return true
	}
	return false
}

func normalizeBindError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, io.EOF) {
		return errors.New("请求体不能为空")
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return errors.New("请求参数格式错误")
	}

	var syntaxErr *json.SyntaxError
	if errors.As(err, &syntaxErr) {
		return errors.New("请求参数格式错误")
	}

	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		return errors.New("请求参数类型错误")
	}

	var numErr *strconv.NumError
	if errors.As(err, &numErr) {
		return errors.New("请求参数格式错误")
	}

	var validationErrs validator.ValidationErrors
	if errors.As(err, &validationErrs) {
		for _, item := range validationErrs {
			if item.Tag() == "required" {
				return errors.New("缺少必要的请求参数")
			}
		}
		return errors.New("请求参数校验失败")
	}

	var invalidValidationErr *validator.InvalidValidationError
	if errors.As(err, &invalidValidationErr) {
		return errors.New("请求参数校验失败")
	}

	if strings.Contains(strings.ToLower(err.Error()), "cannot parse") {
		return errors.New("请求参数格式错误")
	}

	return errors.New("请求参数错误")
}

func (h *Handler) writeError(c *gin.Context, err error) {
	auditmiddleware.SetAuditFailure(c, err)

	if appErr, ok := errors.AsType[*apperrors.AppError](err); ok {
		response.AppError(c, appErr)
		return
	}
	// 客户端先断开了（连点取消、超时离开）：请求上下文被取消，事务已回滚。不是服务端错误，回 499
	// （客户端已经收不到了），访问日志按普通请求记，不再混进 5xx
	if errors.Is(err, context.Canceled) && c.Request.Context().Err() != nil {
		c.AbortWithStatus(statusClientClosedRequest)
		return
	}
	// 记录真实错误到 gin logger（控制台可见）
	_ = c.Error(err)
	// 锁等待超时、死锁、语句超时：库里一时挤不进去，不是程序错误。回 503 + Retry-After，客户端退避重试
	if databaseBusy(err) {
		c.Header("Retry-After", "1")
		response.Error(c, http.StatusServiceUnavailable, errCodeDatabaseBusy, "服务繁忙，请稍后重试")
		return
	}
	// 终端用户的请求（应用网关、用户接口）只给正式文案，真实错误已记进访问日志；
	// 管理端直接输出摘要信息（绕过 sanitizeMessage 对 500 的脱敏），方便在控制台上排查
	if !isAdminRequest(c) {
		response.Error(c, http.StatusInternalServerError, 50000, "")
		return
	}
	summary := err.Error()
	if len(summary) > 200 {
		summary = summary[:200]
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusInternalServerError, map[string]any{
		"code":    50000,
		"message": summary,
	})
}

// isAdminRequest 管理端接口（控制台与 MCP）：错误摘要可以原样给到管理员。
func isAdminRequest(c *gin.Context) bool {
	return c != nil && c.Request != nil && c.Request.URL != nil &&
		strings.HasPrefix(c.Request.URL.Path, "/api/admin")
}

func middlewareBearer(header string) string {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || header[:len(prefix)] != prefix {
		return ""
	}
	return header[len(prefix):]
}

func pathInt64(c *gin.Context, name string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(c.Param(name)), 10, 64)
}

func parseOptionalDateTime(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parsed, err := timeutil.ParseRFC3339Strict(value)
	if err != nil {
		return nil, errors.New("invalid datetime")
	}
	return &parsed, nil
}

func parseOptionalDateInLocation(value string, location *time.Location) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if location == nil {
		location = timeutil.DefaultLocation()
	}
	parsed, err := time.ParseInLocation("2006-01-02", value, location)
	if err != nil {
		return nil, errors.New("invalid date")
	}
	return &parsed, nil
}

// resolveAppID 从路径参数 :appkey 解析 appkey，兼容 appKey 或纯数字 appID
func resolveAppID(c *gin.Context, appService appIDResolver) (int64, bool) {
	appKey := strings.TrimSpace(c.Param("appkey"))
	if appKey == "" {
		response.Error(c, http.StatusBadRequest, 40000, "应用标识不能为空")
		return 0, false
	}

	if appService != nil {
		app, err := appService.GetAppByKey(c.Request.Context(), appKey)
		if err == nil && app != nil {
			c.Set(auditmiddleware.AuditAppContextKey, app)
			return app.ID, true
		}
		if appID, err := strconv.ParseInt(appKey, 10, 64); err == nil && appID > 0 {
			app, getErr := appService.GetApp(c.Request.Context(), appID)
			if getErr == nil && app != nil {
				c.Set(auditmiddleware.AuditAppContextKey, app)
				return app.ID, true
			}
		}
	}
	response.Error(c, http.StatusNotFound, 40404, "应用不存在")
	return 0, false
}

// statusClientClosedRequest 客户端在服务端答复之前断开（nginx 的 499）。
const statusClientClosedRequest = 499

// errCodeDatabaseBusy 数据库一时繁忙（锁等待超时、死锁、语句超时）。
const errCodeDatabaseBusy = 50310

// databaseBusy 错误是不是「稍后重试就能成功」的数据库拥塞。
func databaseBusy(err error) bool {
	if pgrepo.IsLockContention(err) {
		return true
	}
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "57014" // query_canceled：statement_timeout 到点
}
