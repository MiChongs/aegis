package storage

import (
	"io"
	"time"
)

const (
	ScopeGlobal = "global"
	ScopeApp    = "app"

	AccessPublic  = "public"
	AccessPrivate = "private"

	ProviderS3    = "s3"
	ProviderR2    = "r2"
	ProviderMinIO = "minio"
	// ProviderRustFS 自建 RustFS（S3 兼容，配置项与 MinIO 相同）。统一栈自带的对象存储就是它。
	ProviderRustFS      = "rustfs"
	ProviderAliyunOSS   = "aliyun_oss"
	ProviderTencentCOS  = "tencent_cos"
	ProviderQiniuKodo   = "qiniu_kodo"
	ProviderWebDAV      = "webdav"
	ProviderOneDrive    = "onedrive"
	ProviderDropbox     = "dropbox"
	ProviderGoogleDrive = "google_drive"
	ProviderAzureBlob   = "azure_blob"
	ProviderLocal       = "local"
	// ProviderOpenList OpenList 与接口兼容的 AList v3：经它的 API 使用它挂载的任意网盘。
	ProviderOpenList = "openlist"
	// ProviderYun139 中国移动云盘（个人云）。
	ProviderYun139 = "yun139"
	// ProviderPan123 123 云盘开放平台。
	ProviderPan123 = "pan123"
	// ProviderAlipan 阿里云盘开放平台。
	ProviderAlipan = "alipan"
)

// 下载方式。
const (
	// DownloadProxy 内容经 Aegis 转发。
	DownloadProxy = "proxy"
	// DownloadRedirect 地址仍是 Aegis 的代理地址，访问时解析出提供商的真实下载链接并 302 过去：
	// 地址永久有效、防盗链照常判定，流量不经过 Aegis。
	DownloadRedirect = "redirect"
	// DownloadPublic 直接交出提供商的公开地址，只用于公开访问的存储。
	DownloadPublic = "public"
)

type Config struct {
	ID            int64  `json:"id"`
	Scope         string `json:"scope"`
	AppID         *int64 `json:"appid,omitempty"`
	Provider      string `json:"provider"`
	ConfigName    string `json:"config_name"`
	AccessMode    string `json:"access_mode"`
	Enabled       bool   `json:"enabled"`
	IsDefault     bool   `json:"is_default"`
	ProxyDownload bool   `json:"proxy_download"`
	// DownloadMode 下载方式：proxy / redirect / public。ProxyDownload 由它推出（public 为 false，其余为 true）。
	DownloadMode string         `json:"download_mode"`
	BaseURL      string         `json:"base_url,omitempty"`
	RootPath     string         `json:"root_path,omitempty"`
	Description  string         `json:"description,omitempty"`
	ConfigData   map[string]any `json:"config_data"`
	// RedirectConfigID 这个配置的对象已迁往（或另有一份在）哪个配置。读取在本配置找不到对象、
	// 或本配置已停用时转去那里读，引用里记的仍是本配置 —— 迁移不必改写散落各处的 storage:// 引用。
	RedirectConfigID *int64 `json:"redirect_config_id,omitempty"`
	// SecretsSet 出网时密钥字段的值被抹掉，这里列出哪些密钥已配置（编辑表单据此显示「已配置」）。
	SecretsSet []string  `json:"secrets_set,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NormalizeDownload 让 DownloadMode 与 ProxyDownload 保持一致。
//
// ProxyDownload 为 false 且公开访问，就是公开地址；私有存储没有公开地址，按代理处理。
// 其余情况 redirect 原样保留，别的值一律是代理。
func (c *Config) NormalizeDownload() {
	switch {
	case !c.ProxyDownload && c.AccessMode == AccessPublic:
		c.DownloadMode = DownloadPublic
	case c.DownloadMode != DownloadRedirect:
		c.DownloadMode = DownloadProxy
	}
	c.ProxyDownload = c.DownloadMode != DownloadPublic
}

// SetDownloadMode 按下载方式设置；私有存储选公开地址时返回 false，不做修改。
func (c *Config) SetDownloadMode(mode string) bool {
	switch mode {
	case DownloadProxy, DownloadRedirect:
		c.DownloadMode, c.ProxyDownload = mode, true
	case DownloadPublic:
		if c.AccessMode != AccessPublic {
			return false
		}
		c.DownloadMode, c.ProxyDownload = mode, false
	default:
		return false
	}
	return true
}

type ConfigMutation struct {
	ID            int64
	Scope         string
	AppID         *int64
	Provider      *string
	ConfigName    *string
	AccessMode    *string
	Enabled       *bool
	IsDefault     *bool
	ProxyDownload *bool
	// DownloadMode 给了就以它为准，ProxyDownload 只在没给时生效。
	DownloadMode *string
	BaseURL      *string
	RootPath     *string
	Description  *string
	ConfigData   map[string]any
}

type ListQuery struct {
	Scope    string
	AppID    *int64
	Provider string
}

type ResolveOptions struct {
	AppID      int64
	ConfigName string
	Provider   string
}

type TestResult struct {
	Success  bool           `json:"success"`
	Provider string         `json:"provider"`
	Scope    string         `json:"scope"`
	AppID    *int64         `json:"appid,omitempty"`
	Message  string         `json:"message"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

type UploadInput struct {
	AppID         int64
	ConfigName    string
	ObjectKey     string
	FileName      string
	ContentType   string
	CacheControl  string
	ContentLength int64
	Metadata      map[string]string
	Content       io.Reader
	UploadedBy    *int64 // 上传者 ID（管理员或用户）
	UploaderType  string // "user" / "admin"
	// SkipRules 不套用上传规则（迁移复制等系统内部写入）。
	SkipRules bool
}

type StoredObject struct {
	ConfigID      int64          `json:"config_id"`
	Provider      string         `json:"provider"`
	Bucket        string         `json:"bucket,omitempty"`
	Key           string         `json:"key"`
	FileName      string         `json:"file_name,omitempty"`
	Size          int64          `json:"size"`
	ContentType   string         `json:"content_type,omitempty"`
	ETag          string         `json:"etag,omitempty"`
	URL           string         `json:"url,omitempty"`
	AccessMode    string         `json:"access_mode"`
	ProxyRequired bool           `json:"proxy_required"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

type LinkRequest struct {
	AppID      int64
	ConfigName string
	ObjectKey  string
	Download   bool
	FileName   string
	ExpiresIn  time.Duration
}

type LinkResult struct {
	ConfigID      int64     `json:"config_id"`
	Provider      string    `json:"provider"`
	Key           string    `json:"key"`
	URL           string    `json:"url"`
	AccessMode    string    `json:"access_mode"`
	ProxyRequired bool      `json:"proxy_required"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type ProxyTicket struct {
	AppID      int64     `json:"appid"`
	ConfigID   int64     `json:"config_id"`
	ObjectKey  string    `json:"object_key"`
	Download   bool      `json:"download"`
	FileName   string    `json:"file_name,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	IssuedAt   time.Time `json:"issued_at"`
	Provider   string    `json:"provider"`
	AccessMode string    `json:"access_mode"`
}

type ObjectReader struct {
	Body         io.ReadCloser
	Size         int64
	ContentType  string
	FileName     string
	ETag         string
	CacheControl string
	LastModified *time.Time
}

type S3Config struct {
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	SessionToken    string `json:"session_token,omitempty"`
	UseSSL          bool   `json:"use_ssl"`
	ForcePathStyle  bool   `json:"force_path_style"`
}

// R2Config Cloudflare R2。端点由账户 ID 与管辖区拼出，地区固定为 auto。
type R2Config struct {
	AccountID       string `json:"account_id"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	// Jurisdiction default / eu / fedramp。受管辖区限制的桶只能经对应端点访问。
	Jurisdiction string `json:"jurisdiction,omitempty"`
	// APIToken 可选：带 Account Analytics 读权限的 Cloudflare API 令牌，用来读桶的真实用量。
	APIToken string `json:"api_token,omitempty"`
}

// BucketUsage 提供商报告的桶用量。
type BucketUsage struct {
	Bytes     int64      `json:"bytes"`
	Objects   int64      `json:"objects"`
	Source    string     `json:"source"`
	SampledAt *time.Time `json:"sampledAt,omitempty"`
}

type MinIOConfig struct {
	Endpoint         string `json:"endpoint"`
	Bucket           string `json:"bucket"`
	AccessKeyID      string `json:"access_key_id"`
	SecretAccessKey  string `json:"secret_access_key"`
	SessionToken     string `json:"session_token,omitempty"`
	Region           string `json:"region,omitempty"`
	UseSSL           bool   `json:"use_ssl"`
	AutoCreateBucket bool   `json:"auto_create_bucket"`
}

type AliyunOSSConfig struct {
	Endpoint        string `json:"endpoint"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
}

type TencentCOSConfig struct {
	Endpoint  string `json:"endpoint"`
	BucketURL string `json:"bucket_url"`
	SecretID  string `json:"secret_id"`
	SecretKey string `json:"secret_key"`
}

type QiniuKodoConfig struct {
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Domain    string `json:"domain"`
	UseHTTPS  bool   `json:"use_https"`
}

type WebDAVConfig struct {
	Endpoint string `json:"endpoint"`
	Username string `json:"username"`
	Password string `json:"password"`
}

type OneDriveConfig struct {
	DriveID      string `json:"drive_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	TenantID     string `json:"tenant_id,omitempty"`
}

type DropboxConfig struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	AppKey       string `json:"app_key,omitempty"`
	AppSecret    string `json:"app_secret,omitempty"`
}

type GoogleDriveConfig struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
	DriveID      string `json:"drive_id,omitempty"`
	FolderID     string `json:"folder_id,omitempty"`
}

type AzureBlobConfig struct {
	AccountURL       string `json:"account_url,omitempty"`
	ConnectionString string `json:"connection_string,omitempty"`
	AccountName      string `json:"account_name,omitempty"`
	AccountKey       string `json:"account_key,omitempty"`
	Container        string `json:"container"`
}

// OpenListConfig OpenList / AList v3 实例。令牌与账号密码二选一，都填时用令牌。
type OpenListConfig struct {
	Endpoint  string `json:"endpoint"`
	Token     string `json:"token,omitempty"`
	Username  string `json:"username,omitempty"`
	Password  string `json:"password,omitempty"`
	MountPath string `json:"mount_path"` // 写入的目录，如 /移动云盘/aegis
	// PathPassword 目录设了访问密码时填
	PathPassword string `json:"path_password,omitempty"`
}

// Yun139Config 中国移动云盘个人云。Authorization 即网页版请求头里的凭据，到期前自动续期并写回。
type Yun139Config struct {
	Authorization string `json:"authorization"`
	RootFolderID  string `json:"root_folder_id,omitempty"`
}

// Pan123Config 123 云盘开放平台的开发者凭据。
type Pan123Config struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RootFolderID string `json:"root_folder_id,omitempty"`
	// DirectLink 真实链接取自直链空间；DirectLinkSecret 是直链鉴权密钥，开了 URL 鉴权才填
	DirectLink       bool   `json:"direct_link,omitempty"`
	DirectLinkSecret string `json:"direct_link_secret,omitempty"`
}

// AlipanConfig 阿里云盘开放平台。Refresh Token 每次刷新都会换新，新值自动写回。
type AlipanConfig struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
	DriveType    string `json:"drive_type,omitempty"` // resource / backup / default
	RootFolderID string `json:"root_folder_id,omitempty"`
}

// DirectLink 从提供商解析出的真实下载链接。
type DirectLink struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
	// PerClient 链接按访问者的 IP 或 User-Agent 生成，不能给别人复用
	PerClient bool `json:"-"`
}

type LocalConfig struct {
	RootDir string `json:"root_dir"` // 本地存储根目录
}
