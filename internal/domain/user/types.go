package user

import (
	devicedomain "aegis/internal/domain/device"
	securitydomain "aegis/internal/domain/security"
	"time"
)

type User struct {
	ID int64 `json:"id"`
	// PublicID 对外用户 ID：随机 16 位数字，建号时由数据库发放、终生不变、注销后不复用。
	// 用户与第三方能看到的地方一律给它，ID 只在服务端内部与管理端使用（docs/user-public-id.md）。
	PublicID int64 `json:"publicId"`
	// Number 号码：1–12 位数字串（首位可以是 0）、按应用唯一、可以更换（docs/user-number.md）。用户看到、搜索的是它，令牌与第三方不挂在它上面
	Number          string     `json:"number"`
	NumberTier      int        `json:"numberTier"`
	AppID           int64      `json:"appid"`
	Account         string     `json:"account"`
	PasswordHash    string     `json:"-"`
	Integral        int64      `json:"integral"`
	Experience      int64      `json:"experience"`
	Enabled         bool       `json:"enabled"`
	DisabledEndTime *time.Time `json:"disabledEndTime,omitempty"`
	VIPExpireAt     *time.Time `json:"vipExpireAt,omitempty"`
	// VIPLifetimeAt 成为永久会员的时间，非空即永久会员（与 vip_expire_at 并列的另一条线）
	VIPLifetimeAt *time.Time `json:"vipLifetimeAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

// ContactInfo 多平台联系方式
type ContactInfo struct {
	Platform string `json:"platform"`
	Value    string `json:"value"`
	Label    string `json:"label,omitempty"`
}

type Profile struct {
	UserID              int64          `json:"userId"`
	Nickname            string         `json:"nickname,omitempty"`
	Avatar              string         `json:"avatar,omitempty"`
	Email               string         `json:"email,omitempty"`
	Phone               string         `json:"phone,omitempty"`
	Birthday            *time.Time     `json:"birthday,omitempty"`
	Bio                 string         `json:"bio,omitempty"`
	Role                string         `json:"role,omitempty"`
	MarkCode            string         `json:"markcode,omitempty"`
	CustomID            string         `json:"customId,omitempty"`
	CustomIDCount       *int           `json:"customIdCount,omitempty"`
	InviteCode          string         `json:"inviteCode,omitempty"`
	ParentInviteAccount string         `json:"parentInviteAccount,omitempty"`
	RegisterIP          string         `json:"registerIp,omitempty"`
	RegisterISP         string         `json:"registerIsp,omitempty"`
	RegisterProvince    string         `json:"registerProvince,omitempty"`
	RegisterCity        string         `json:"registerCity,omitempty"`
	RegisterTime        *time.Time     `json:"registerTime,omitempty"`
	DisabledReason      string         `json:"disabledReason,omitempty"`
	Contacts            []ContactInfo  `json:"contacts,omitempty"`
	Extra               map[string]any `json:"extra,omitempty"`
	UpdatedAt           time.Time      `json:"updatedAt"`
}

type ProfileSecurityState struct {
	UserID                 int64
	PasswordChangedAt      *time.Time
	PasswordExpiresAt      *time.Time
	PasswordStrengthScore  *int
	PasswordChangeRequired *bool
}

type Settings struct {
	UserID    int64          `json:"userId"`
	Category  string         `json:"category"`
	Settings  map[string]any `json:"settings"`
	Version   int            `json:"version"`
	IsActive  bool           `json:"isActive"`
	CreatedAt time.Time      `json:"createdAt,omitempty"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

type SettingRecord struct {
	ID        int64          `json:"id"`
	UserID    int64          `json:"userId"`
	AppID     int64          `json:"appid"`
	Category  string         `json:"category"`
	Settings  map[string]any `json:"settings"`
	Version   int            `json:"version"`
	IsActive  bool           `json:"isActive"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

type SettingCoverageStat struct {
	UsersWithSettings    int64   `json:"usersWithSettings"`
	UsersWithoutSettings int64   `json:"usersWithoutSettings"`
	Coverage             float64 `json:"coverage"`
}

type RecentSettingRecord struct {
	UserID    int64     `json:"userId"`
	Category  string    `json:"category"`
	CreatedAt time.Time `json:"createdAt"`
	Version   int       `json:"version"`
}

type AdminSettingsStatsSummary struct {
	TotalCategories int     `json:"totalCategories"`
	AvgCoverage     float64 `json:"avgCoverage"`
}

type AdminSettingsStatsResult struct {
	AppID          int64                          `json:"appid"`
	TotalUsers     int64                          `json:"totalUsers"`
	SettingsStats  map[string]SettingCoverageStat `json:"settingsStats"`
	RecentSettings []RecentSettingRecord          `json:"recentSettings"`
	Categories     []string                       `json:"categories"`
	Summary        AdminSettingsStatsSummary      `json:"summary"`
}

type AdminUserSettingRecordInfo struct {
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	IsActive  bool      `json:"isActive"`
}

type AdminUserBasic struct {
	ID       int64  `json:"id"`
	Account  string `json:"account"`
	Nickname string `json:"nickname,omitempty"`
	Avatar   string `json:"avatar,omitempty"`
	Email    string `json:"email,omitempty"`
}

type AdminUserSettingsView struct {
	User                 AdminUserBasic                        `json:"user"`
	Settings             map[string]Settings                   `json:"settings"`
	RecordInfo           map[string]AdminUserSettingRecordInfo `json:"recordInfo"`
	Categories           []string                              `json:"categories"`
	ConfiguredCategories []string                              `json:"configuredCategories"`
	MissingCategories    []string                              `json:"missingCategories"`
}

type SettingsInitializeResult struct {
	AppID                 int64    `json:"appid"`
	UserIDs               []int64  `json:"userIds"`
	Categories            []string `json:"categories"`
	ProcessedUsers        int      `json:"processedUsers"`
	InitializedCategories int      `json:"initializedCategories"`
	SkippedExisting       int      `json:"skippedExisting"`
}

type SettingIntegrityIssue struct {
	UserID      int64    `json:"userId"`
	Category    string   `json:"category"`
	MissingKeys []string `json:"missingKeys"`
	SettingID   int64    `json:"settingId"`
}

type SettingIntegrityRepair struct {
	UserID       int64    `json:"userId"`
	Category     string   `json:"category"`
	RepairedKeys []string `json:"repairedKeys"`
}

type SettingsIntegrityResult struct {
	AppID       int64                    `json:"appid"`
	TotalIssues int                      `json:"totalIssues"`
	Issues      []SettingIntegrityIssue  `json:"issues"`
	Repairs     []SettingIntegrityRepair `json:"repairs"`
	AutoRepair  bool                     `json:"autoRepair"`
}

type InvalidSettingRecord struct {
	ID       int64  `json:"id"`
	UserID   int64  `json:"userId"`
	Category string `json:"category"`
	IsActive bool   `json:"isActive"`
}

type SettingsCleanupResult struct {
	AppID           int64                  `json:"appid"`
	FoundInvalid    int                    `json:"foundInvalid"`
	Cleaned         int64                  `json:"cleaned"`
	DryRun          bool                   `json:"dryRun"`
	InvalidSettings []InvalidSettingRecord `json:"invalidSettings"`
}

type SecurityStatus struct {
	HasPassword            bool                               `json:"hasPassword"`
	TwoFactorEnabled       bool                               `json:"twoFactorEnabled"`
	TwoFactorMethod        string                             `json:"twoFactorMethod,omitempty"`
	PasskeyEnabled         bool                               `json:"passkeyEnabled"`
	PasswordStrengthScore  int                                `json:"passwordStrengthScore"`
	PasswordChangeRequired bool                               `json:"passwordChangeRequired"`
	PasswordChangedAt      *time.Time                         `json:"passwordChangedAt,omitempty"`
	PasswordExpiresAt      *time.Time                         `json:"passwordExpiresAt,omitempty"`
	OAuth2Bindings         int                                `json:"oauth2Bindings"`
	OAuth2Providers        []string                           `json:"oauth2Providers,omitempty"`
	TwoFactor              securitydomain.TOTPStatus          `json:"twoFactor"`
	RecoveryCodes          securitydomain.RecoveryCodeSummary `json:"recoveryCodes"`
	Passkeys               securitydomain.PasskeySummary      `json:"passkeys"`
	Modules                []securitydomain.ModuleStatus      `json:"modules,omitempty"`
}

type SessionView struct {
	TokenHash string     `json:"tokenHash"`
	Current   bool       `json:"current"`
	Account   string     `json:"account"`
	Provider  string     `json:"provider,omitempty"`
	DeviceID  string     `json:"deviceId,omitempty"`
	IP        string     `json:"ip,omitempty"`
	UserAgent string     `json:"userAgent,omitempty"`
	IssuedAt  time.Time  `json:"issuedAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
	// Device 设备展示名（同 deviceInfo.name）；DeviceInfo 设备字典的完整映射，读取时现查
	Device     string             `json:"device,omitempty"`
	DeviceInfo *devicedomain.Info `json:"deviceInfo,omitempty"`
}

type SessionListResult struct {
	Items []SessionView `json:"items"`
	Total int           `json:"total"`
}

// SessionDetailView 管理员查看的会话详情（含位置信息）
type SessionDetailView struct {
	TokenHash string    `json:"tokenHash"`
	TokenID   string    `json:"tokenId"`
	Account   string    `json:"account"`
	DeviceID  string    `json:"deviceId,omitempty"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"userAgent"`
	Provider  string    `json:"provider,omitempty"`
	IssuedAt  time.Time `json:"issuedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	// Device 设备展示名；DeviceInfo 设备字典的完整映射，读取时现查
	Device      string             `json:"device,omitempty"`
	DeviceInfo  *devicedomain.Info `json:"deviceInfo,omitempty"`
	Country     string             `json:"country,omitempty"`
	CountryCode string             `json:"countryCode,omitempty"`
	Region      string             `json:"region,omitempty"`
	City        string             `json:"city,omitempty"`
	ISP         string             `json:"isp,omitempty"`
	Location    string             `json:"location,omitempty"`
	// 经纬度来自 GeoIP 库。指针而非 0 值：赤道几内亚湾（0,0）是合法坐标，
	// 用 0 表示"没解析出来"会让所有未知 IP 在地图上堆到大西洋里。
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	// IsPrivate 为真表示来源是内网 / 回环地址（GeoIP 对它没有任何结论），
	// 前端据此把这条会话归到"服务器地址"而不是伪造一个地理位置。
	IsPrivate bool `json:"isPrivate,omitempty"`
}

type SessionRevokeResult struct {
	AppID         int64    `json:"appid"`
	UserID        int64    `json:"userId"`
	Revoked       int      `json:"revoked"`
	RevokedTokens []string `json:"revokedTokens"`
	CurrentKilled bool     `json:"currentKilled"`
}

type LoginAuditQuery struct {
	Status string `json:"status"`
	// Keyword 匹配 IP、设备标识、UA、登录方式与渠道（仅管理端）
	Keyword string     `json:"keyword,omitempty"`
	From    *time.Time `json:"from,omitempty"`
	To      *time.Time `json:"to,omitempty"`
	Page    int        `json:"page"`
	Limit   int        `json:"limit"`
}

type LoginAuditExportQuery struct {
	Status string `json:"status"`
	Limit  int    `json:"limit"`
}

type LoginAuditItem struct {
	ID        int64          `json:"id"`
	AppID     int64          `json:"appid"`
	LoginType string         `json:"loginType"`
	Provider  string         `json:"provider,omitempty"`
	TokenJTI  string         `json:"tokenJti,omitempty"`
	LoginIP   string         `json:"loginIp,omitempty"`
	DeviceID  string         `json:"deviceId,omitempty"`
	UserAgent string         `json:"userAgent,omitempty"`
	Status    string         `json:"status"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	// DeviceInfo 登录所用设备，按记录里的原始型号与平台现查设备字典（旧记录只能靠 deviceId 与 UA）
	DeviceInfo *devicedomain.Info `json:"deviceInfo,omitempty"`
	// 以下位置字段由 Handler 层按 IP 解析后回填（与会话详情同一套 GeoIP），
	// 落库的审计行里没有它们 —— GeoIP 库会更新，位置是查询时的结论而非事实。
	Country     string   `json:"country,omitempty"`
	CountryCode string   `json:"countryCode,omitempty"`
	Region      string   `json:"region,omitempty"`
	City        string   `json:"city,omitempty"`
	ISP         string   `json:"isp,omitempty"`
	Location    string   `json:"location,omitempty"`
	Latitude    *float64 `json:"latitude,omitempty"`
	Longitude   *float64 `json:"longitude,omitempty"`
	IsPrivate   bool     `json:"isPrivate,omitempty"`
}

type LoginAuditListResult struct {
	Items      []LoginAuditItem `json:"items"`
	Page       int              `json:"page"`
	Limit      int              `json:"limit"`
	Total      int64            `json:"total"`
	TotalPages int              `json:"totalPages"`
}

type SessionAuditQuery struct {
	EventType string `json:"eventType"`
	// Keyword 匹配令牌 ID 与附加信息（仅管理端）
	Keyword string     `json:"keyword,omitempty"`
	From    *time.Time `json:"from,omitempty"`
	To      *time.Time `json:"to,omitempty"`
	Page    int        `json:"page"`
	Limit   int        `json:"limit"`
}

type SessionAuditExportQuery struct {
	EventType string `json:"eventType"`
	Limit     int    `json:"limit"`
}

type SessionAuditItem struct {
	ID        int64          `json:"id"`
	AppID     int64          `json:"appid"`
	TokenJTI  string         `json:"tokenJti,omitempty"`
	EventType string         `json:"eventType"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
}

type SessionAuditListResult struct {
	Items      []SessionAuditItem `json:"items"`
	Page       int                `json:"page"`
	Limit      int                `json:"limit"`
	Total      int64              `json:"total"`
	TotalPages int                `json:"totalPages"`
}

type RoleDefinition struct {
	ID          int64          `json:"id"`
	AppID       int64          `json:"appid"`
	RoleKey     string         `json:"roleKey"`
	RoleName    string         `json:"roleName"`
	Description string         `json:"description,omitempty"`
	Priority    int            `json:"priority"`
	IsEnabled   bool           `json:"isEnabled"`
	Metadata    map[string]any `json:"metadata,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

type RoleApplication struct {
	ID             int64          `json:"id"`
	AppID          int64          `json:"appid"`
	UserID         int64          `json:"userId"`
	Account        string         `json:"account,omitempty"`
	Nickname       string         `json:"nickname,omitempty"`
	Avatar         string         `json:"avatar,omitempty"`
	RequestedRole  string         `json:"requestedRole"`
	CurrentRole    string         `json:"currentRole"`
	Reason         string         `json:"reason"`
	Status         string         `json:"status"`
	Priority       string         `json:"priority"`
	ValidDays      int            `json:"validDays"`
	ReviewReason   string         `json:"reviewReason,omitempty"`
	ReviewedBy     *int64         `json:"reviewedBy,omitempty"`
	ReviewedByName string         `json:"reviewedByName,omitempty"`
	ReviewedAt     *time.Time     `json:"reviewedAt,omitempty"`
	CancelledAt    *time.Time     `json:"cancelledAt,omitempty"`
	DeviceInfo     map[string]any `json:"deviceInfo,omitempty"`
	Extra          map[string]any `json:"extra,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
}

type RoleApplicationListQuery struct {
	Page          int    `json:"page"`
	Limit         int    `json:"limit"`
	Status        string `json:"status"`
	RequestedRole string `json:"requestedRole"`
	Priority      string `json:"priority"`
	Keyword       string `json:"keyword"`
	SortBy        string `json:"sortBy"`
	SortOrder     string `json:"sortOrder"`
}

type RoleApplicationListResult struct {
	Items      []RoleApplication `json:"items"`
	Page       int               `json:"page"`
	Limit      int               `json:"limit"`
	Total      int64             `json:"total"`
	TotalPages int               `json:"totalPages"`
}

type RoleApplicationStatistics struct {
	AppID      int64            `json:"appid"`
	Total      int64            `json:"total"`
	Pending    int64            `json:"pending"`
	Approved   int64            `json:"approved"`
	Rejected   int64            `json:"rejected"`
	Cancelled  int64            `json:"cancelled"`
	ByRole     map[string]int64 `json:"byRole"`
	ByPriority map[string]int64 `json:"byPriority"`
}

type ProfileUpdate struct {
	Nickname string        `json:"nickname"`
	Avatar   string        `json:"avatar"`
	Email    string        `json:"email"`
	Phone    string        `json:"phone"`
	Birthday string        `json:"birthday"` // "2000-01-15" 或 ""
	Bio      string        `json:"bio"`
	Contacts []ContactInfo `json:"contacts"`
}

type PendingProfileChange struct {
	Field       string    `json:"field"`
	Value       string    `json:"value"`
	MaskedValue string    `json:"maskedValue,omitempty"`
	Purpose     string    `json:"purpose"`
	ExpiresAt   time.Time `json:"expiresAt"`
	RequestedAt time.Time `json:"requestedAt"`
}

type ProfileUpdateResult struct {
	Profile        *Profile               `json:"profile"`
	PendingChanges []PendingProfileChange `json:"pendingChanges,omitempty"`
}

type AdminUserQuery struct {
	Keyword    string `json:"keyword"`
	Account    string `json:"account"`
	Nickname   string `json:"nickname"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
	InviteCode string `json:"inviteCode"`
	RegisterIP string `json:"registerIp"`
	MarkCode   string `json:"markcode"`
	CustomID   string `json:"customId"`
	UserID     *int64 `json:"userId,omitempty"`
	Enabled    *bool  `json:"enabled,omitempty"`
	// IDs 按用户 ID 批量取（最多 500 个），给出时忽略其余筛选与分页，按给定顺序返回。
	// 发布中心的内测、排除名单要把存着的 ID 还原成人。
	IDs         []int64    `json:"ids,omitempty"`
	CreatedFrom *time.Time `json:"createdFrom,omitempty"`
	CreatedTo   *time.Time `json:"createdTo,omitempty"`
	// VIP 会员状态筛选，取值见 AdminUserVIPFilters；空或不认识的值 = 不限。
	VIP string `json:"vip,omitempty"`
	// IntegralMin / IntegralMax 积分闭区间，任一端为 nil 即该端不限。
	IntegralMin *int64 `json:"integralMin,omitempty"`
	IntegralMax *int64 `json:"integralMax,omitempty"`
	// Region 注册属地（省或市）包含匹配，如「广东」「深圳」。
	Region string `json:"region,omitempty"`
	// Sort 排序字段（外部名，如 createdAt / integral）。空 = createdAt。
	// 取值由仓储层白名单校验，非法值回落到默认排序而不是报错 ——
	// 一个拼错的排序参数不该让整个列表打不开。
	Sort string `json:"sort"`
	// Order asc / desc，空 = desc。
	Order string `json:"order"`
	Page  int    `json:"page"`
	Limit int    `json:"limit"`
}

type AdminUserStatusMutation struct {
	Enabled              *bool      `json:"enabled,omitempty"`
	DisabledEndTime      *time.Time `json:"disabledEndTime,omitempty"`
	ClearDisabledEndTime bool       `json:"clearDisabledEndTime"`
	DisabledReason       *string    `json:"disabledReason,omitempty"`
}

// AdminUserProfilePatch 管理员编辑用户资料的字段集。
//
// 全部指针：nil = 这一项不动，指向空串 = 把这一项清空。
// 这与用户自助改资料（ProfileUpdate，空值 = 不修改）刻意不同 ——
// 管理员的编辑表单里「删掉再保存」就是要清空，不能被静默当成没改。
// 生日是日期没有"空串"形态，清空走 ClearBirthday。
type AdminUserProfilePatch struct {
	Nickname *string `json:"nickname,omitempty"`
	Email    *string `json:"email,omitempty"`
	Phone    *string `json:"phone,omitempty"`
	// Avatar 只接受外部 http(s) 链接或空串（回到服务端默认头像）。
	// storage:// 引用只能由上传接口生成，这里不收。
	Avatar        *string    `json:"avatar,omitempty"`
	Birthday      *time.Time `json:"birthday,omitempty"`
	ClearBirthday bool       `json:"clearBirthday"`
	Bio           *string    `json:"bio,omitempty"`
}

// IsEmpty 一个字段都没带 —— 这是一次空请求，直接拒绝比落一次空 UPDATE 诚实。
func (p AdminUserProfilePatch) IsEmpty() bool {
	return p.Nickname == nil && p.Email == nil && p.Phone == nil &&
		p.Avatar == nil && p.Birthday == nil && !p.ClearBirthday && p.Bio == nil
}

type AdminUserBatchStatusMutation struct {
	UserIDs []int64 `json:"userIds"`
	AdminUserStatusMutation
}

type AdminUserBatchStatusResult struct {
	AppID            int64   `json:"appid"`
	Requested        int     `json:"requested"`
	Updated          int64   `json:"updated"`
	ProcessedUserIDs []int64 `json:"processedUserIds"`
}

type AdminUserView struct {
	ID int64 `json:"id"`
	// PublicID 对外用户 ID（用户在 App 里看到、报给客服的那个号）
	PublicID int64 `json:"publicId"`
	// Number 号码（docs/user-number.md），NumberTier 换号时判定的等级
	Number          string     `json:"number"`
	NumberTier      int        `json:"numberTier"`
	AppID           int64      `json:"appid"`
	Account         string     `json:"account"`
	Nickname        string     `json:"nickname,omitempty"`
	Avatar          string     `json:"avatar,omitempty"`
	Email           string     `json:"email,omitempty"`
	Phone           string     `json:"phone,omitempty"`
	InviteCode      string     `json:"inviteCode,omitempty"`
	Integral        int64      `json:"integral"`
	Experience      int64      `json:"experience"`
	Enabled         bool       `json:"enabled"`
	DisabledEndTime *time.Time `json:"disabledEndTime,omitempty"`
	VIPExpireAt     *time.Time `json:"vipExpireAt,omitempty"`
	// VIPLifetimeAt 成为永久会员的时间，非空即永久会员；此时 vipExpireAt 只是限时那条线的到期时间
	VIPLifetimeAt    *time.Time     `json:"vipLifetimeAt,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	RegisterIP       string         `json:"registerIp,omitempty"`
	RegisterTime     *time.Time     `json:"registerTime,omitempty"`
	RegisterProvince string         `json:"registerProvince,omitempty"`
	RegisterCity     string         `json:"registerCity,omitempty"`
	RegisterISP      string         `json:"registerIsp,omitempty"`
	DisabledReason   string         `json:"disabledReason,omitempty"`
	MarkCode         string         `json:"markcode,omitempty"`
	Extra            map[string]any `json:"extra,omitempty"`
}

type AdminUserDetail struct {
	AdminUserView
	Profile  *Profile               `json:"profile,omitempty"`
	Settings *AdminUserSettingsView `json:"settings,omitempty"`
	Security *SecurityStatus        `json:"security,omitempty"`
}

type AdminUserListResult struct {
	Items      []AdminUserView `json:"items"`
	Page       int             `json:"page"`
	Limit      int             `json:"limit"`
	Total      int64           `json:"total"`
	TotalPages int             `json:"totalPages"`
}

type AdminUserSearchSource struct {
	UserID          int64     `json:"userId"`
	AppID           int64     `json:"appid"`
	Account         string    `json:"account"`
	Nickname        string    `json:"nickname"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	InviteCode      string    `json:"inviteCode"`
	RegisterIP      string    `json:"registerIp"`
	Enabled         bool      `json:"enabled"`
	CreatedAt       time.Time `json:"createdAt"`
	SourceUpdatedAt time.Time `json:"sourceUpdatedAt"`
}

// AutoSignCandidate 调度器判定一个用户要不要自动签到所需的事实。
type AutoSignCandidate struct {
	UserID  int64  `json:"userId"`
	AppID   int64  `json:"appid"`
	Account string `json:"account"`
	// Enabled 账号是否启用
	Enabled  bool             `json:"enabled"`
	Settings AutoSignSettings `json:"settings"`
}

type MyView struct {
	ID int64 `json:"id"`
	// Number 号码（docs/user-number.md）：展示与查找用，可以更换；id 仍是终生不变的对外 ID
	Number              string `json:"number"`
	NumberTier          int    `json:"numberTier"`
	AppID               int64  `json:"appid"`
	Account             string `json:"account"`
	Integral            int64  `json:"integral"`
	Experience          int64  `json:"experience"`
	UnreadNotifications int64  `json:"unreadNotifications"`
	Nickname            string `json:"nickname,omitempty"`
	Avatar              string `json:"avatar,omitempty"`
	Email               string `json:"email,omitempty"`
	Enabled             bool   `json:"enabled"`
	// VIPExpireAt 会员到期时间；永久会员没有到期时间，恒为空（老客户端据此显示「长期有效」）
	VIPExpireAt *time.Time `json:"vipExpireAt,omitempty"`
	IsVIP       bool       `json:"isVip"`
	// VIPLifetime 永久会员
	VIPLifetime  bool   `json:"vipLifetime"`
	TokenSource  string `json:"tokenSource,omitempty"`
	LastLoginIP  string `json:"lastLoginIp,omitempty"`
	LastDeviceID string `json:"lastDeviceId,omitempty"`
}

type SignInReward struct {
	BaseIntegral     int64   `json:"baseIntegral"`
	IntegralReward   int64   `json:"integralReward"`
	ExperienceReward int64   `json:"experienceReward"`
	RewardMultiplier float64 `json:"rewardMultiplier"`
	BonusType        string  `json:"bonusType,omitempty"`
	BonusDescription string  `json:"bonusDescription,omitempty"`
}

type SignInStatus struct {
	TodaySigned     bool         `json:"todaySigned"`
	SignDate        string       `json:"signDate"`
	ConsecutiveDays int          `json:"consecutiveDays"`
	TotalSignIns    int64        `json:"totalSignIns"`
	TotalIntegral   int64        `json:"totalIntegral"`
	TotalExperience int64        `json:"totalExperience"`
	LastSignAt      *time.Time   `json:"lastSignAt,omitempty"`
	LastSignedDate  string       `json:"lastSignedDate,omitempty"`
	CurrentReward   SignInReward `json:"currentReward"`
}

type DailySignIn struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"userId"`
	AppID            int64     `json:"appid"`
	SignedAt         time.Time `json:"signedAt"`
	SignDate         string    `json:"signDate"`
	IntegralReward   int64     `json:"integralReward"`
	ExperienceReward int64     `json:"experienceReward"`
	IntegralBefore   int64     `json:"integralBefore"`
	IntegralAfter    int64     `json:"integralAfter"`
	ExperienceBefore int64     `json:"experienceBefore"`
	ExperienceAfter  int64     `json:"experienceAfter"`
	ConsecutiveDays  int       `json:"consecutiveDays"`
	RewardMultiplier float64   `json:"rewardMultiplier"`
	BonusType        string    `json:"bonusType,omitempty"`
	BonusDescription string    `json:"bonusDescription,omitempty"`
	SignInSource     string    `json:"signInSource"`
	DeviceInfo       string    `json:"deviceInfo,omitempty"`
	IPAddress        string    `json:"ipAddress,omitempty"`
	Location         string    `json:"location,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
}

type SignStats struct {
	UserID                int64      `json:"userId"`
	AppID                 int64      `json:"appid"`
	LastSignDate          string     `json:"lastSignDate,omitempty"`
	LastSignAt            *time.Time `json:"lastSignAt,omitempty"`
	ConsecutiveDays       int        `json:"consecutiveDays"`
	TotalSignDays         int64      `json:"totalSignDays"`
	TotalIntegralReward   int64      `json:"totalIntegralReward"`
	TotalExperienceReward int64      `json:"totalExperienceReward"`
	UpdatedAt             time.Time  `json:"updatedAt"`
}

type SignInResult struct {
	Record        DailySignIn  `json:"record"`
	Reward        SignInReward `json:"reward"`
	TotalSignIns  int64        `json:"totalSignIns"`
	AlreadySigned bool         `json:"alreadySigned,omitempty"`
}

type SignHistoryResult struct {
	Items      []DailySignIn `json:"items"`
	Page       int           `json:"page"`
	Limit      int           `json:"limit"`
	Total      int64         `json:"total"`
	TotalPages int           `json:"totalPages"`
}

type SignHistoryExportQuery struct {
	Limit int `json:"limit"`
}

// AdminDeviceQuery 应用设备目录的查询条件（设备来自登录记录）。
type AdminDeviceQuery struct {
	// Keyword 匹配设备 ID、型号、设备名，或用过这台设备的用户账号、昵称
	Keyword string
	// UserID 只看某个用户用过的设备
	UserID int64
	// IDs 按设备 ID 批量取（最多 200 个）
	IDs   []string
	Limit int
}

// AdminDeviceUser 设备的最近使用者。
type AdminDeviceUser struct {
	ID       int64  `json:"id"`
	Account  string `json:"account,omitempty"`
	Nickname string `json:"nickname,omitempty"`
}

// AdminDeviceItem 应用设备目录里的一台设备。
type AdminDeviceItem struct {
	DeviceID    string             `json:"deviceId"`
	DeviceInfo  *devicedomain.Info `json:"deviceInfo,omitempty"`
	FirstSeenAt time.Time          `json:"firstSeenAt"`
	LastSeenAt  time.Time          `json:"lastSeenAt"`
	Logins      int64              `json:"logins"`
	// Users 用过这台设备的不同用户数
	Users    int64            `json:"users"`
	LastUser *AdminDeviceUser `json:"lastUser,omitempty"`
	LastIP   string           `json:"lastIp,omitempty"`
	// 以下供解析设备名用，不下发
	Metadata  map[string]any `json:"-"`
	UserAgent string         `json:"-"`
}
