package config

import (
	"aegis/pkg/clientip"
	"aegis/pkg/egress"
	"aegis/pkg/sessiontoken"
	"aegis/pkg/timeutil"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	AppName string
	AppEnv  string
	// DocsPortalURL 是开发者门户（aegis-console 的 /developers）地址。
	// 后端的 /docs 只做 302 跳转，文档本体由门户承载。
	// 同源部署保持默认相对路径即可；前后端分域时填绝对地址。
	DocsPortalURL string
	// LegalContactEmail 是用户协议与隐私政策里「联系我们」一节公示的地址。
	//
	// 内置的两份法律文本引用它。**留空时服务端不生造一个地址**，而是原样印出
	// 「本部署尚未配置联系邮箱」—— 假邮箱写在隐私政策里比明说没配更有害，
	// 用户会照着它发信然后石沉大海。留空时控制台的法律文本页会给出提示。
	LegalContactEmail string
	// LegalAuthoritativeLocale 法律文本的**准据语言**（BCP 47）。
	//
	// 内置了十种语言的协议与隐私政策，它们是同一份条款的十个译本。
	// 译文之间出现歧义时以哪一版为准，必须由部署方指定 —— 不指定的话
	// 十个译本各自生效，等于十份效力不明的合同。译文页面上会明示这一点。
	LegalAuthoritativeLocale string
	// ConsoleBaseURL 是管理控制台（aegis-console）的对外地址。
	// 通知出口用它拼「查看工单」等深链；留空时通知里只带相对路径，
	// 飞书/邮件里点不开，因此分域部署务必配置绝对地址。
	ConsoleBaseURL string
	// APIBaseURL 是本服务自身的对外地址（如 https://api.example.com）。
	// 邮件里的下载链接这类**必须绝对**的地址由它拼出 —— 邮件客户端里没有「当前站点」，
	// 相对路径点不开。留空时相关邮件会退化为不带链接（附件仍照常发）。
	APIBaseURL      string
	HTTPPort        int
	AdminSessionTTL time.Duration
	DefaultTimezone string
	AdminBootstrap  AdminBootstrapConfig
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	ShutdownTimeout time.Duration
	// Cluster 多副本部署：节点标识、启动时是否自动迁移、摘流等待、Worker 健康端口，见 docs/distributed-deploy.md。
	Cluster ClusterConfig
	// ClientIP 真实客户端 IP 的判定方式（含受信代理网段）。
	// 限流、封禁、地理风控、审计全部建立在它算出来的那个地址上，
	// 判错不会报错，只会让这几样一起静默失效。详见 pkg/clientip 与 docs/client-ip.md。
	ClientIP clientip.Config
	// TLSServer 本进程直接终止 TLS 时的 HTTPS + HTTP/3 监听，见 tls_server.go 与 docs/http3.md。
	// 关闭时（默认）只有明文 HTTP_PORT，TLS 交给前面的 CDN / 反代。
	TLSServer        TLSServerConfig
	CORS             CORSConfig
	JWT              JWTConfig
	Firewall         FirewallConfig
	LoginGuard       LoginGuardConfig
	Postgres         PostgresConfig
	Database         DatabaseConfig
	LegacyMySQL      LegacyMySQLConfig
	Redis            RedisConfig
	PaymentReceipt   PaymentReceiptConfig
	Avatar           AvatarConfig
	AdminUserSearch  AdminUserSearchConfig
	AccountBan       AccountBanConfig
	Risk             RiskConfig
	GeoIP            GeoIPConfig
	GeoRisk          GeoRiskConfig
	NATS             NATSConfig
	Temporal         TemporalConfig
	AutoSign         AutoSignConfig
	Security         SecurityConfig
	Captcha          CaptchaConfig
	RDKitCaptchaURL  string // RDKit 手性碳验证码微服务地址（默认 http://localhost:5050）
	Banner           BannerConfig
	CrashLog         CrashLogConfig
	ReplayProtection ReplayProtectionConfig
	Memory           MemoryConfig
	Tracing          TracingConfig
	// Egress 出海代理网关：按目标域名后缀把出站流量路由到境外线路。
	// 详见 pkg/egress 与 docs/egress-gateway.md。
	Egress egress.Config
	// EgressMihomo 出海网关托管的 mihomo 核心（画布里的节点、策略组、订阅都跑在它上面）。
	EgressMihomo MihomoConfig
	OAuth        map[string]OAuthProviderConfig
	// OAuth2Server 对外的 OAuth2 / OIDC 授权服务器（Ory Hydra + Aegis 作为登录与同意页）。
	// 与上面的 OAuth（Aegis 作为客户端去接第三方登录）方向相反。详见 docs/oauth2-provider.md。
	OAuth2Server OAuth2ServerConfig

	// ListenTogether 一起听微服务的对接配置（票据、JWKS、内部 RPC），见 listen_together.go
	ListenTogether ListenTogetherConfig
	// RemoteControl 远程控制的票据签名钥匙与事件保留期，见 remote_control.go（按应用的配置在 app_remote_configs）
	RemoteControl RemoteControlConfig
	// Music 音乐个性化微服务的对接配置（事件发布、内部 RPC、管理端反代），见 music.go
	Music MusicConfig

	// AIRelay 用户 AI 中转的请求体上限、读请求体期限、上游空闲看门狗，见 ai_relay.go
	AIRelay AIRelayConfig
}

// TracingConfig OpenTelemetry 追踪配置（环境变量驱动）。
//
// 相关环境变量：
//
//	TRACING_ENABLED           bool, default true
//	TRACING_EXPORTER          otlp-http | otlp-grpc | stdout | none
//	TRACING_ENDPOINT          OTLP collector endpoint
//	TRACING_INSECURE          bool
//	TRACING_HEADERS           "key1=v1,key2=v2"
//	TRACING_SAMPLER           always_on | traceid_ratio | parentbased_always_on | parentbased_ratio | always_off
//	TRACING_SAMPLE_RATIO      0~1 (default 1.0)
//	TRACING_SERVICE_NAME      override service.name (fallback APP_NAME → "aegis")
//	TRACING_SERVICE_VERSION   service.version
//	TRACING_ENVIRONMENT       deployment.environment (fallback APP_ENV)
//	TRACING_BATCH_TIMEOUT     duration (default 5s)
//	TRACING_EXPORT_TIMEOUT    duration (default 10s)
//
// 也兼容 OTel 标准变量：OTEL_EXPORTER_OTLP_ENDPOINT / OTEL_SERVICE_NAME /
// OTEL_EXPORTER_OTLP_HEADERS / OTEL_TRACES_SAMPLER / OTEL_TRACES_SAMPLER_ARG /
// OTEL_RESOURCE_ATTRIBUTES。
type TracingConfig struct {
	Enabled        bool
	ServiceName    string
	ServiceVersion string
	Environment    string
	Exporter       string // otlp-http / otlp-grpc / stdout / none
	Endpoint       string
	Insecure       bool
	Headers        map[string]string
	Sampler        string  // always_on / traceid_ratio / parentbased_always_on / always_off
	SampleRatio    float64 // 0~1
	BatchTimeout   time.Duration
	ExportTimeout  time.Duration
}

// BannerConfig 启动横幅。
//
// 横幅只在进程启动时打印一次，不参与任何业务逻辑；做成配置是为了
// 容器 / CI / 日志采集这些「不需要艺术字、只需要那几行事实」的场景能一键调档。
//
// 相关环境变量：
//
//	BANNER_ENABLED    bool，默认 true；false 等价于 BANNER_STYLE=off
//	BANNER_STYLE      auto | full | compact | minimal | off，默认 auto
//	                  auto = 交互式终端给全量彩色，重定向到文件/日志时给全量纯文本
//	BANNER_FONT       FIGlet 字体名，默认 slant（go-figure 内嵌 148 种）
//	BANNER_COLOR      auto | always | never，默认 auto
//	                  auto 之外还叠加 NO_COLOR / FORCE_COLOR / TERM 的标准判定
//	BANNER_WIDTH      强制列宽；0 = 自动探测终端宽度，探测不到用 100
//	BANNER_SHOW_HOST  是否采集宿主机 CPU / 内存 / 磁盘事实，默认 true。
//	                  采集要问 WMI（Windows）或挂载点（Linux），
//	                  极少数环境下会慢，可以单独关掉而保留其余分区。
//	BANNER_SHOW_ROUTES 是否显示「路由」分区（按顶层命名空间计数 + 鉴权说明），默认 true。
//	                  完整清单不在横幅里打——近千条路由那是滚屏而不是横幅，
//	                  要看用 `go run ./cmd/server routes`。
type BannerConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	Style      string `mapstructure:"style"`
	Font       string `mapstructure:"font"`
	Color      string `mapstructure:"color"`
	Width      int    `mapstructure:"width"`
	ShowHost   bool   `mapstructure:"show_host"`
	ShowRoutes bool   `mapstructure:"show_routes"`
}

// DefaultBannerConfig 返回横幅的默认配置。
//
// 除了 setDefaults 之外，它还有一个专门的用途：config.Load 失败时（缺 JWT_SECRET、
// .env 写坏了……）调用方拿到的是零值 Config，其中 Enabled=false 会让横幅整个消失。
// 而恰恰是那种时候最需要横幅先告诉人「进程起来了、版本是多少」，
// 再由随后的装配错误解释为什么起不来。所以入口拿到错误时用它兜一下。
func DefaultBannerConfig() BannerConfig {
	return BannerConfig{
		Enabled:    true,
		Style:      "auto",
		Font:       "slant",
		Color:      "auto",
		ShowHost:   true,
		ShowRoutes: true,
	}
}

type CrashLogConfig struct {
	Dir      string `mapstructure:"dir"`       // 崩溃日志目录（默认 data/crashlogs）
	MaxFiles int    `mapstructure:"max_files"` // 最多保留文件数（默认 20）
	MaxSize  int64  `mapstructure:"max_size"`  // 单文件最大字节（默认 50MB）
}

type ReplayProtectionConfig struct {
	Enabled          bool
	NonceWindow      time.Duration
	NonceSkew        time.Duration
	FingerprintTTL   time.Duration
	SignatureEnabled bool

	// IdempotencyEnabled 是否处理 Idempotency-Key。
	// 关掉之后带键的请求会被当作普通请求执行（而不是报错）——
	// 幂等是"更好的重试体验"，不是安全边界，不该因为没开就拒绝服务。
	IdempotencyEnabled bool
	// IdempotencyTTL 一次已完成响应可被回放多久。默认 24h，与 Stripe 同量级：
	// 短于一次人工排查的时长就失去了意义，长于一天则会让"改了参数复用旧键"
	// 这类客户端 bug 拖很久才暴露。
	IdempotencyTTL time.Duration
	// IdempotencyLockTTL 执行中标记的存活时间，应当略长于最慢的那个写接口。
	// 太短会让一次慢请求在执行期间被判成"没人在跑"从而重复执行。
	IdempotencyLockTTL time.Duration
}

type CORSConfig struct {
	Enabled          bool
	AllowAllOrigins  bool
	AllowOrigins     []string
	AllowMethods     []string
	AllowHeaders     []string
	ExposeHeaders    []string
	AllowCredentials bool
	MaxAge           time.Duration
}

type JWTConfig struct {
	Secret string
	Issuer string
	// TTL 访问令牌有效期；RefreshTTL 刷新令牌有效期，每次刷新重新计起，必须长于 TTL（见 NormalizeSessionLifetimes）。
	TTL        time.Duration
	RefreshTTL time.Duration
	// RefreshReuseGrace 换发过的刷新令牌在这段时间内再次出现时按「上一次的响应没送到」处理，不吊销登录链；0 表示关闭。
	RefreshReuseGrace time.Duration
	// 终端用户登录令牌是 PASETO v4.local（pkg/sessiontoken），以下三项只管它；管理员令牌仍用 Secret 签 HS256。
	// SessionTokenKey 当前加密密钥（32 字节，十六进制或 base64）；为空时由 Secret 派生。
	SessionTokenKey string
	// SessionTokenPreviousKeys 轮换后仍接受的旧密钥；"jwt-secret" 表示由 Secret 派生的那把。
	SessionTokenPreviousKeys []string
	// AcceptLegacyJWT 过渡期内仍接受升级前签发的 HS256 用户令牌，默认开。
	AcceptLegacyJWT bool
}

type FirewallConfig struct {
	Enabled        bool
	GlobalRate     string
	AuthRate       string
	AdminRate      string
	CorazaEnabled  bool
	CorazaParanoia int
	// CorazaDetectionOnly true 时 WAF 仅记录不拦截（SecRuleEngine DetectionOnly），
	// 用于灰度验证 paranoia 升级或规则调整的误报面。命中「本该拦截」的请求记为观察事件。
	CorazaDetectionOnly bool
	// CorazaAnomalyThreshold CRS 入站异常分阈值（越低越严格；一条 critical 命中 = 5 分）。
	// 规则集 v2 起默认 5（CRS 官方值：一条 critical 即拦）。v1 用 40 是因为当时 JSON 请求体
	// 一律免攻击规则、误报只能靠抬阈值兜；v2 改为按字段排除，见 docs/firewall.md。
	CorazaAnomalyThreshold int
	// CorazaRemovedRules 全局移除的 CRS 规则 ID；空 = 内置默认清单，["none"] = 不移除任何规则。
	// 能按路径或字段排除的误报请用 WAF 例外（firewall_waf_exclusions），不要全局移除。
	CorazaRemovedRules []string
	RequestBodyLimit   int
	RequestBodyMemory  int
	// AllowedCIDRs 非空时只放行这些网段（白名单模式，其余一律 40391）。
	AllowedCIDRs []string
	// BlockedCIDRs 黑名单网段。
	BlockedCIDRs      []string
	BlockedUserAgents []string
	BlockedPathPrefix []string
	MaxPathLength     int
	MaxQueryLength    int

	// ── IP 封禁响应模式 ───────────────────────────────────────
	// DefaultBanMode 未显式指定 mode 时的全局默认（见 firewall.BanMode* 常量）。
	DefaultBanMode string
	// TarpitDelayMs tarpit 模式的延迟毫秒（默认 5000 = 5s，最大 30000）。
	TarpitDelayMs int
	// BanRedirectURL redirect 模式跳转目标 URL（默认 "/"）。
	BanRedirectURL string

	// AutoBanRules 自动封禁规则覆盖（JSON 数组，空 = 使用内置默认规则）。
	// 格式见 service.ParseAutoBanRules；解析失败时回退默认规则并告警。
	AutoBanRules string

	// ── 规则集 v2（2026-11-26 重构，docs/firewall.md）────────────────
	// TrustedCIDRs 可信网段：命中后跳过签名、自定义规则、限流与 WAF（封禁仍生效）。
	// 用于监控探针、办公出口等；与 AllowedCIDRs（只放行这些）是两回事。
	TrustedCIDRs []string
	// BlockedSignatures 入口快速签名（路径 + 原始查询串小写后子串匹配）。空 = 内置清单，["none"] = 关闭。
	BlockedSignatures []string
	// CorazaRulesetVersion 持久化配置对应的规则集版本；低于当前版本时 Normalize 会把旧默认值迁到新默认值。
	CorazaRulesetVersion int
	// CorazaDetectionParanoia 检测偏执等级（≥ 拦截等级）：高出的部分只计分记录、不参与拦截。
	CorazaDetectionParanoia int
	// CorazaOutboundThreshold CRS 出站异常分阈值（出站检测只记录，不拦截）。
	CorazaOutboundThreshold int
	// CorazaResponseInspection 开启出站检测：对明文响应（加密前）跑 RESPONSE-95x 数据泄露规则，只记录。
	CorazaResponseInspection bool
	// CorazaResponseBodyLimit 出站检测读取的响应体上限（字节）。
	CorazaResponseBodyLimit int
	// CorazaDisabledGroups 整组停用的 CRS 规则文件编号（如 "933" PHP、"944" Java）。
	CorazaDisabledGroups []string
	// CorazaInspectAdminBody 是否对 /api/admin/ 的请求体跑攻击规则（默认否：已鉴权的运维请求里满是表达式、脚本与模板）。
	CorazaInspectAdminBody bool
	// CorazaBodyExemptPrefixes 只检查请求头与 URI、不检查请求体的路径前缀。空 = 内置清单，["none"] = 不豁免。
	CorazaBodyExemptPrefixes []string
	// CorazaSensitiveArgs 不跑攻击规则、命中数据脱敏的参数名（按最后一段、不区分大小写）。空 = 内置清单。
	CorazaSensitiveArgs []string
	// CorazaRichTextArgs 富文本参数名：免 XSS / SQLi / RCE / 注入类规则，保留 LFI、RFI、Java 等。空 = 内置清单。
	CorazaRichTextArgs []string
	// CorazaArgumentsLimit 单请求参数个数上限（SecArgumentsLimit），超过 400。
	CorazaArgumentsLimit int
	// CorazaExtraContentTypes 额外允许的请求 Content-Type（CRS 920420 白名单之外）。
	CorazaExtraContentTypes []string

	// ── 规则集 v3（2026-11-29，线上误报整改，docs/firewall.md「v3 调优」）────
	// CorazaMetadataArgs 第三方内容元数据字段（歌名、专辑、歌手、封面地址……）：
	// 免 SQLi / XSS / RCE / RFI / 注入类规则。它们原样来自曲库与内容源，「Once Upon A Time (House Mix)」
	// 在 PL2 会被当成 SQL 函数调用，封面 CDN 地址会被当成远程文件包含。空 = 内置清单。
	CorazaMetadataArgs []string
	// CorazaEnumArgs 枚举 / 列表型查询参数（status、fields、ids…）：免 SQLi 规则。
	// 逗号分隔的状态列表「open,processing,…」在 PL2 会命中 942200。空 = 内置清单。
	CorazaEnumArgs []string
	// CorazaCallbackPaths 第三方服务端回调（广告奖励、支付、邮件、OAuth）：带签名、由对方服务器发起，
	// 免全部攻击类规则与受限请求头检查（对方 SDK 会带 Accept-Charset 等头）。支持 * 与 ** 通配。空 = 内置清单。
	CorazaCallbackPaths []string
	// BanExemptPaths 不受 IP / 地域封禁影响的路径（* 与 ** 通配）。默认只有接入网关的 /config：
	// 被封的客户端拿不到配置会无限重试，一个 IP 两小时刷出几百条拦截事件，又没有任何安全收益。
	// 其余入口检查（签名、限流、WAF）照常。空 = 内置清单，["none"] = 不豁免。
	BanExemptPaths []string
}

// CurrentCorazaRulesetVersion 规则集版本。v1 = 2026-11-26 之前（JSON 请求体一律免攻击规则、阈值 40、全局移除 17 条）。
const CurrentCorazaRulesetVersion = 3

// legacyCorazaRemovedRules v1 的默认移除清单，升级时识别「没人改过」的旧值。
var legacyCorazaRemovedRules = []string{
	"920350", "920300", "920420", "920230", "920440",
	"913100", "921110",
	"932200", "932230", "932235", "932236", "932240", "932250",
	"942100", "942430", "942440",
	"941100",
}

// DefaultCorazaRemovedRules 规则集 v2 的全局移除清单（只留确实与部署形态冲突、按路径排除也没意义的几条）：
//
//	920350 — Host 为数字 IP：内网、编排探针、局域网直连都会命中
//	920300 — 缺 Accept 头：SDK、探针、脚本默认不带
//	932235 / 932236 — Unix 命令词表（time、more、less…）对自由文本与逗号分隔的键名误报成片
//	932240 / 932250 — @ 与 $ 触发的命令执行变体：邮箱、模板字符串、正则里随处可见
//
// v1 里另外 11 条（920420/920440/942100/941100 等）改由「内容类型白名单」「路径例外」
// 「敏感字段 / 富文本字段排除」精确处理，不再全局关掉 SQLi 与 XSS 的核心检测。
var DefaultCorazaRemovedRules = []string{"920350", "920300", "932235", "932236", "932240", "932250"}

// DefaultFirewallBlockedSignatures 入口快速签名（在 WAF 之前、解密之前，只看路径与原始查询串）。
var DefaultFirewallBlockedSignatures = []string{
	"../", "..\\", "%2e%2e", "/.git/", "/.env", "/vendor/phpunit", "/etc/passwd", "/proc/self/environ",
	"<script", "%3cscript", "javascript:", "onerror=", "onload=",
	"union+select", "union%20select", "sleep(", "benchmark(", "load_file(", "information_schema",
	";cat+", "|cat+", "$(curl", "$(wget", "`curl", "`wget", "${jndi:", "%24%7bjndi",
}

// DefaultCorazaBodyExemptPrefixes 请求体不过 WAF 的路径：AI 中转（对话里满是代码与命令，只原样转给模型）、
// 支付回调与邮件服务商回调（第三方签名的服务端回调，误拦就是丢单、丢投递事件）。
var DefaultCorazaBodyExemptPrefixes = []string{"/api/ai/v1/", "/api/public/pay/callback/", "/api/email/webhook/"}

// DefaultCorazaSensitiveArgs 口令与密钥类字段：从不进 SQL、不回显，又最常含特殊字符。
var DefaultCorazaSensitiveArgs = []string{
	"password", "passwd", "pwd", "oldPassword", "newPassword", "confirmPassword", "currentPassword",
	"secret", "clientSecret", "appSecret", "privateKey", "signature", "totpCode", "recoveryCode",
}

// DefaultCorazaRichTextArgs 富文本字段：反馈、工单、公告正文与 Markdown。
var DefaultCorazaRichTextArgs = []string{"content", "html", "markdown", "richText", "reply", "body", "notes"}

// DefaultCorazaMetadataArgs 第三方内容元数据字段（曲库、视频、小说等内容源原样带来的文字与地址）。
var DefaultCorazaMetadataArgs = []string{
	"title", "subtitle", "album", "albumName", "artist", "artists", "artistName", "singer", "singers", "author", "composer",
	"cover", "coverUrl", "pic", "picUrl", "image", "imageUrl", "thumbnail", "avatarUrl", "url", "link", "src", "playUrl",
	"lyric", "lyrics", "intro", "summary", "description", "tags", "genre", "source", "sourceName",
}

// DefaultCorazaEnumArgs 枚举 / 列表型查询参数。
var DefaultCorazaEnumArgs = []string{"status", "statuses", "type", "types", "fields", "keys", "include", "expand", "ids", "sort", "order", "orderBy", "scope", "category", "categories", "state"}

// DefaultCorazaCallbackPaths 第三方服务端回调。
var DefaultCorazaCallbackPaths = []string{
	"/api/apps/*/ads/*/callback", "/api/public/pay/callback/**", "/api/email/webhook/**",
	"/api/v1/apps/*/auth/oauth/callback", "/api/auth/oauth2/callback",
}

// DefaultBanExemptPaths 不受 IP / 地域封禁影响的路径。
var DefaultBanExemptPaths = []string{"/api/v1/apps/*/config"}

// DefaultCorazaExtraContentTypes Aegis 实际接收、CRS 默认白名单里没有的类型。
var DefaultCorazaExtraContentTypes = []string{"application/octet-stream", "text/plain", "application/gzip", "application/x-ndjson", "application/csp-report", "application/reports+json"}

func NormalizeFirewallConfig(cfg FirewallConfig) FirewallConfig {
	if strings.TrimSpace(cfg.GlobalRate) == "" {
		cfg.GlobalRate = "1200-M"
	}
	if strings.TrimSpace(cfg.AuthRate) == "" {
		cfg.AuthRate = "180-M"
	}
	if strings.TrimSpace(cfg.AdminRate) == "" {
		cfg.AdminRate = "360-M"
	}
	if cfg.CorazaRulesetVersion < CurrentCorazaRulesetVersion {
		// v1 → v2：只迁「没人改过的旧默认值」，手工调过的保持原样。
		if sameStringSet(cfg.CorazaRemovedRules, legacyCorazaRemovedRules) {
			cfg.CorazaRemovedRules = nil
		}
		if cfg.CorazaAnomalyThreshold == 40 && cfg.CorazaRulesetVersion < 2 {
			cfg.CorazaAnomalyThreshold = 5
		}
		// v2 → v3：音乐事件批量上报一次就有上千个 JSON 参数，1000 的上限会把正常上报拦成 400（200005）。
		if cfg.CorazaArgumentsLimit == 1000 {
			cfg.CorazaArgumentsLimit = 0 // 落到下面的新默认值
		}
		cfg.CorazaRulesetVersion = CurrentCorazaRulesetVersion
	}
	if cfg.CorazaParanoia <= 0 {
		cfg.CorazaParanoia = 1
	}
	if cfg.CorazaParanoia > 4 {
		cfg.CorazaParanoia = 4
	}
	if cfg.CorazaDetectionParanoia < cfg.CorazaParanoia {
		cfg.CorazaDetectionParanoia = cfg.CorazaParanoia
	}
	if cfg.CorazaDetectionParanoia > 4 {
		cfg.CorazaDetectionParanoia = 4
	}
	if cfg.CorazaAnomalyThreshold <= 0 {
		cfg.CorazaAnomalyThreshold = 5
	}
	if cfg.CorazaAnomalyThreshold < 5 {
		cfg.CorazaAnomalyThreshold = 5
	}
	if cfg.CorazaAnomalyThreshold > 10000 {
		cfg.CorazaAnomalyThreshold = 10000
	}
	if cfg.CorazaOutboundThreshold <= 0 {
		cfg.CorazaOutboundThreshold = 4
	}
	if cfg.CorazaOutboundThreshold > 10000 {
		cfg.CorazaOutboundThreshold = 10000
	}
	if cfg.CorazaResponseBodyLimit <= 0 {
		cfg.CorazaResponseBodyLimit = 512 * 1024
	}
	if cfg.CorazaResponseBodyLimit > 8*1024*1024 {
		cfg.CorazaResponseBodyLimit = 8 * 1024 * 1024
	}
	if cfg.CorazaArgumentsLimit <= 0 {
		cfg.CorazaArgumentsLimit = 5000
	}
	if cfg.CorazaArgumentsLimit < 50 {
		cfg.CorazaArgumentsLimit = 50
	}
	// 列表字段统一约定（规则集 v2）：nil = 没填，用默认值；非 nil 的空切片或 ["none"] = 显式清空。
	// Normalize 必须幂等——设置保存时先归一化再热更新，热更新里还会再归一化一次。
	switch {
	case cfg.CorazaRemovedRules == nil:
		cfg.CorazaRemovedRules = append([]string(nil), DefaultCorazaRemovedRules...)
	case isNoneList(cfg.CorazaRemovedRules):
		cfg.CorazaRemovedRules = []string{}
	default:
		cfg.CorazaRemovedRules = numericEntries(cfg.CorazaRemovedRules)
	}
	cfg.CorazaDisabledGroups = numericEntries(cfg.CorazaDisabledGroups)
	cfg.BlockedSignatures = defaultedList(cfg.BlockedSignatures, DefaultFirewallBlockedSignatures)
	cfg.CorazaBodyExemptPrefixes = defaultedList(cfg.CorazaBodyExemptPrefixes, DefaultCorazaBodyExemptPrefixes)
	cfg.CorazaSensitiveArgs = defaultedList(cfg.CorazaSensitiveArgs, DefaultCorazaSensitiveArgs)
	cfg.CorazaRichTextArgs = defaultedList(cfg.CorazaRichTextArgs, DefaultCorazaRichTextArgs)
	cfg.CorazaMetadataArgs = defaultedList(cfg.CorazaMetadataArgs, DefaultCorazaMetadataArgs)
	cfg.CorazaEnumArgs = defaultedList(cfg.CorazaEnumArgs, DefaultCorazaEnumArgs)
	cfg.CorazaCallbackPaths = defaultedList(cfg.CorazaCallbackPaths, DefaultCorazaCallbackPaths)
	cfg.BanExemptPaths = defaultedList(cfg.BanExemptPaths, DefaultBanExemptPaths)
	cfg.CorazaExtraContentTypes = defaultedList(cfg.CorazaExtraContentTypes, DefaultCorazaExtraContentTypes)
	if cfg.RequestBodyLimit <= 0 {
		cfg.RequestBodyLimit = 13 * 1024 * 1024
	}
	if cfg.RequestBodyMemory <= 0 {
		cfg.RequestBodyMemory = 256 * 1024
	}
	if cfg.RequestBodyMemory > cfg.RequestBodyLimit {
		cfg.RequestBodyMemory = cfg.RequestBodyLimit
	}
	if cfg.MaxPathLength <= 0 {
		cfg.MaxPathLength = 2048
	}
	if cfg.MaxQueryLength <= 0 {
		cfg.MaxQueryLength = 4096
	}
	cfg.DefaultBanMode = strings.ToLower(strings.TrimSpace(cfg.DefaultBanMode))
	switch cfg.DefaultBanMode {
	case "", "forbidden", "silent_drop", "connection_reset", "tarpit",
		"stealth_404", "stealth_503", "teapot", "rate_choke",
		"redirect", "honeypot", "fake_empty", "random_error",
		"slow_response", "random_delay", "gone", "bandwidth_choke",
		"zip_bomb", "chunked_infinite", "infinite_redirect", "mirror_request",
		"fake_login", "random_garbage", "cursed_headers", "json_bomb",
		"cookie_bomb", "reverse_slowloris":
		if cfg.DefaultBanMode == "" {
			cfg.DefaultBanMode = "forbidden"
		}
	default:
		cfg.DefaultBanMode = "forbidden"
	}
	if cfg.TarpitDelayMs <= 0 {
		cfg.TarpitDelayMs = 5000
	}
	if cfg.TarpitDelayMs > 30000 {
		cfg.TarpitDelayMs = 30000
	}
	if len(cfg.BlockedUserAgents) == 0 {
		cfg.BlockedUserAgents = []string{"sqlmap", "nikto", "acunetix", "nessus", "wpscan", "gobuster", "dirbuster", "masscan", "nmap", "zgrab", "nuclei"}
	}
	if len(cfg.BlockedPathPrefix) == 0 {
		cfg.BlockedPathPrefix = []string{"/.env", "/.git", "/.svn", "/wp-admin", "/wp-login", "/phpmyadmin", "/vendor/phpunit", "/_ignition", "/hnap1"}
	}
	return cfg
}

// isNoneList 判断列表是不是 ["none"]（显式清空，区别于「没填 = 用默认」）。
func isNoneList(values []string) bool {
	return len(values) == 1 && strings.EqualFold(strings.TrimSpace(values[0]), "none")
}

// defaultedList nil = 默认值；空切片或 ["none"] = 显式清空；其余去空白去重。
func defaultedList(values, defaults []string) []string {
	switch {
	case values == nil:
		return append([]string(nil), defaults...)
	case isNoneList(values):
		return []string{}
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func numericEntries(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, id := range values {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, err := strconv.Atoi(id); err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]int, len(a))
	for _, v := range a {
		set[strings.TrimSpace(v)]++
	}
	for _, v := range b {
		if set[v] == 0 {
			return false
		}
		set[v]--
	}
	return true
}

// LoginGuardConfig 登录防爆破配置（账号 + IP 双维度失败计数与指数退避锁定）。
type LoginGuardConfig struct {
	// Enabled 是否启用（默认 true）。
	Enabled bool
	// Window 失败计数滑动窗口（默认 15m）。
	Window time.Duration
	// AccountThreshold 窗口内同一账号失败次数阈值（默认 5）。
	AccountThreshold int
	// IPThreshold 窗口内同一 IP 失败次数阈值（默认 20，覆盖撞库场景）。
	IPThreshold int
	// BaseLockDuration 首次锁定时长（默认 5m）；之后每次锁定按 2 的幂递增。
	BaseLockDuration time.Duration
	// MaxLockDuration 锁定时长上限（默认 24h），同时也是退避级别的记忆窗口。
	MaxLockDuration time.Duration
}

// NormalizeLoginGuardConfig 规范化登录防爆破配置默认值。
func NormalizeLoginGuardConfig(cfg LoginGuardConfig) LoginGuardConfig {
	if cfg.Window <= 0 {
		cfg.Window = 15 * time.Minute
	}
	if cfg.AccountThreshold <= 0 {
		cfg.AccountThreshold = 5
	}
	if cfg.IPThreshold <= 0 {
		cfg.IPThreshold = 20
	}
	if cfg.BaseLockDuration <= 0 {
		cfg.BaseLockDuration = 5 * time.Minute
	}
	if cfg.MaxLockDuration < cfg.BaseLockDuration {
		cfg.MaxLockDuration = 24 * time.Hour
	}
	if cfg.MaxLockDuration < cfg.BaseLockDuration {
		cfg.MaxLockDuration = cfg.BaseLockDuration
	}
	return cfg
}

// PostgresConfig 连接池与会话级生命周期参数。
//
// 这里的每一项都直接决定「一条连接从建立到销毁」的行为：
// 建多少、留多久、空闲多久回收、会话上会强制哪些超时。
type PostgresConfig struct {
	DSN             string
	SessionTimezone string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	// MaxConnLifetimeJitter 生命期抖动，避免同一批连接同时到期造成「集体重连风暴」
	MaxConnLifetimeJitter time.Duration
	// MaxConnIdleTime 空闲连接回收时间（超过即关闭，缩回 MinConns）
	MaxConnIdleTime time.Duration
	// HealthCheckPeriod 池自检周期：回收超龄/空闲连接、补足 MinConns
	HealthCheckPeriod time.Duration
	// ConnectTimeout 单次建连超时
	ConnectTimeout time.Duration
	// StatementTimeout 会话级 statement_timeout：单条语句最长执行时间，0=不限制。
	// 这是防止「慢查询把连接池占满」的第一道闸。
	StatementTimeout time.Duration
	// IdleInTxTimeout 会话级 idle_in_transaction_session_timeout：
	// 事务开着却不干活超过该时长，服务端直接结束会话。这是事务泄漏的兜底。
	IdleInTxTimeout time.Duration
	// LockTimeout 会话级 lock_timeout：等锁最长时间，0=无限等
	LockTimeout time.Duration
	// ApplicationName 写入 pg_stat_activity.application_name，便于在库侧区分来源
	ApplicationName string

	// 维护用途（迁移、命令行导入、分区维护之外的一次性任务）的连接，见 db.ProfileMaintenance。
	// MaintenanceDSN 为空时用 DSN。业务连接改用最小权限角色后，这里填表的属主（docs/database.md「连接角色」）。
	MaintenanceDSN string
	// MaintenanceMaxConns 维护连接池上限（迁移逐个文件执行，几条就够）
	MaintenanceMaxConns int32
	// MaintenanceStatementTimeout 维护连接的 statement_timeout，0 = 不限制（建大表索引、回填可能要几十分钟）
	MaintenanceStatementTimeout time.Duration
	// MaintenanceLockTimeout 维护连接的 lock_timeout：改表要等业务事务放锁，比业务连接等得久
	MaintenanceLockTimeout time.Duration
	// RefuseSuperuser 业务连接以超级用户登录时拒绝启动（切到最小权限角色之后打开）
	RefuseSuperuser bool
}

// DatabaseConfig 数据库可观测性与泄漏治理配置。
//
// 与 PostgresConfig 的分工：
//   - PostgresConfig 决定连接「怎么活」；
//   - DatabaseConfig 决定我们「怎么看住它」——采集、判定泄漏、以及是否自动处置。
type DatabaseConfig struct {
	// MonitorEnabled 是否启动后台采集循环（关闭后仍可按需拉取快照）
	MonitorEnabled bool
	// MonitorInterval 采集间隔（池指标 + 服务端指标）
	MonitorInterval time.Duration
	// HistoryRetain Redis 历史指标保留时长
	HistoryRetain time.Duration
	// SlowQueryThreshold 慢查询阈值，超过即结构化告警
	SlowQueryThreshold time.Duration
	// VerySlowQueryThreshold 极慢查询阈值，单独计数并升级告警级别
	VerySlowQueryThreshold time.Duration
	// SlowQuerySampleSize 慢查询样本环形缓冲容量
	SlowQuerySampleSize int
	// LeakDetection 是否启用泄漏检测（连接持有 + 指标趋势）
	LeakDetection bool
	// LeakWindow 趋势检测滑动窗口采样点数
	LeakWindow int
	// ConnHoldThreshold 连接被持有超过该时长即判定为「疑似连接泄漏」。
	// 正常请求持有连接是毫秒级，秒级持有基本都是忘记 Release 或长事务。
	ConnHoldThreshold time.Duration
	// TrackAcquireStack 获取连接时抓取调用栈。
	// 这是唯一能把泄漏定位到代码行的手段，代价是每次 acquire 一次栈回溯。
	TrackAcquireStack bool
	// IdleInTxThreshold 服务端 idle in transaction 超过该时长即上报
	IdleInTxThreshold time.Duration
	// LongQueryThreshold 服务端语句执行超过该时长即上报
	LongQueryThreshold time.Duration
	// AutoTerminateIdleInTx 是否自动终止超时的 idle in transaction 会话（默认关闭）
	AutoTerminateIdleInTx bool
	// AutoTerminateThreshold 自动终止的时长阈值（必须 >= IdleInTxThreshold）
	AutoTerminateThreshold time.Duration
	// WarmupOnStart 启动时预热连接池到 MinConns，避免首个请求承担建连成本
	WarmupOnStart bool
	// DrainTimeout 关闭时等待在途查询结束的最长时间
	DrainTimeout time.Duration
}

type LegacyMySQLConfig struct {
	DSN         string
	BatchSize   int
	Concurrency int
}

type RedisConfig struct {
	Addr      string
	Password  string
	DB        int
	KeyPrefix string
	// Username Redis 6+ 的 ACL 用户名（空 = default 用户，只用密码）
	Username string
	// TLS 连接走 TLS（托管 Redis、跨机房）；TLSServerName 为空时按 Addr 的主机名校验证书
	TLS           bool
	TLSServerName string
	// PoolSize 每个进程的连接上限（go-redis 默认每核 10 条，56 核就是 560 条）；0 = DefaultRedisPoolSize
	PoolSize     int
	MinIdleConns int
	// 建连、读、写、等池里连接的超时
	DialTimeout  time.Duration
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	PoolTimeout  time.Duration
	// ConnMaxIdleTime 空闲连接回收时间
	ConnMaxIdleTime time.Duration
}

// DefaultRedisPoolSize 没配 REDIS_POOL_SIZE 时的连接上限：每核 4 条，16–64 之间。
// Redis 单线程处理命令，连接再多也不会更快，只会多占文件描述符和服务端内存。
func DefaultRedisPoolSize(procs int) int {
	return min(max(4*procs, 16), 64)
}

// PaymentReceiptConfig 支付凭证（收据 / 账单 / 退款凭证）导出配置。
//
// 字体这几项是「中文凭证能不能出得来」的唯一开关。拉丁字形由内嵌字体承担，
// 任何环境下都可用；中日韩字形必须来自外部字体文件，因此需要这组配置。
type PaymentReceiptConfig struct {
	RootDir         string
	TTL             time.Duration
	CleanupInterval time.Duration

	// FontPath 中日韩字体文件路径（.ttf 或 .ttc）。
	// **不支持 .otf** —— 那是 CFF 轮廓，PDF 引擎只能嵌入 TrueType 轮廓。
	FontPath string
	// FontBoldPath 粗体伴侣字体，可留空（层级会改由字号与颜色表达）
	FontBoldPath string
	// FontDirs 额外的字体搜索目录，逗号分隔
	FontDirs []string
	// DisableSystemFontScan 关闭系统字体目录扫描。容器里字体是显式装进来的，
	// 关掉可省去一轮无谓的目录遍历。
	DisableSystemFontScan bool

	// DefaultLocale 未指定语言且无从协商时使用的语言。
	// 默认 en：凭证可能寄往任何地方，且英文只需内嵌字体，任何环境下都出得来。
	DefaultLocale string

	// EmailLinkTTL 邮件里凭证下载链接的有效期。
	// 明显长于 TTL：邮件可能几天后才被打开，一条半小时就失效的链接等于没发。
	EmailLinkTTL time.Duration
	// EmailPerDay 同一收件地址每天最多收到几封凭证邮件（补发限流）。
	EmailPerDay int

	// SigningKey / PublicBaseURL 由全局配置拷贝而来（SECURITY_MASTER_KEY、API_BASE_URL），
	// 不是独立的配置项。放在这里只是为了让凭证相关的运行期依赖聚在一处。
	SigningKey    string
	PublicBaseURL string
}

// AvatarConfig 头像服务。
//
// 头像的对外地址是**永久**的（/api/avatars/{token}），所以这里的每一项改动都
// 只影响「以后长什么样」，不会让已经流出去的地址失效 —— 这是刻意的设计前提：
// 头像地址会被客户端、邮件、CDN 长期持有，一个会因为改配置而失效的地址
// 等于没有地址。
type AvatarConfig struct {
	// DefaultStyle 没有自定义头像时画什么：
	// identicon（默认，几何图案）/ initials（首字母）/ gravatar（跳外部服务）/ none（不给地址）。
	//
	// 默认从 gravatar 改成了服务端自绘：老做法把每个用户的邮箱哈希送去第三方，
	// 内网部署下还必然加载失败，而"头像加载失败"和"没有头像"在界面上长得一模一样。
	DefaultStyle string
	// GravatarBaseURL 仅 DefaultStyle=gravatar 时使用的头像服务前缀。
	// 默认 WeAvatar（Gravatar 的国内镜像，同一套哈希规则）。
	GravatarBaseURL string
	// GravatarHashAlgo 标识符哈希算法：sha256（Gravatar 新规范）/ md5（旧规范）。
	GravatarHashAlgo string
	// Sizes 上传时生成哪些尺寸档（像素边长，上限 512）。
	// **只能加不能减**：减掉一档不会让存量资产少一个文件，只会让请求那一档的
	// 客户端回落到更大的一档，白白多下字节。
	Sizes []int
	// JPEGQuality 无透明通道时的编码质量（1~100）。88 在头像这个尺寸上
	// 已经看不出与 95 的差别，体积却小三成。
	JPEGQuality int
	// KeepAnimated 允许保留动图头像（体积与尺寸都在限内时）。
	// 关掉则一律拍平成静态首帧。
	KeepAnimated bool
	// MaxUploadBytes 单次上传的字节上限。
	MaxUploadBytes int64
	// UploadsPerHour 每个主体每小时最多换几次头像，0 表示不限。
	// 头像上传是「一次请求触发多次对象存储写入 + 一次图像解码」的重活，
	// 不设闸门时一个脚本就能把存储配额和 CPU 一起吃掉。
	UploadsPerHour int
	// StorageConfigName 指定用哪个存储配置，留空走该应用的默认配置。
	StorageConfigName string
	// CacheTTL 头像字节在 Redis 里的缓存时长。头像是典型的
	// 「读多写极少」资源，缓存住就不必每次都去对象存储取一遍。
	CacheTTL time.Duration
	// PublicBaseURL 由 API_BASE_URL 拷贝而来，不是独立配置项。
	// 留空时按请求域名拼地址。
	PublicBaseURL string
	// SigningKey 由 SECURITY_MASTER_KEY 拷贝而来，用于给主体令牌签名。
	SigningKey string
}

type AdminUserSearchConfig struct {
	RootDir           string
	BatchSize         int
	MaxPinyinPaths    int
	WarmupEnabled     bool
	WarmupConcurrency int
	// Shards 索引分片数（检索时并行），0 = 按 CPU 核数（2–16）
	Shards int
}

type AccountBanConfig struct {
	CleanupEnabled   bool
	CleanupSpec      string
	CleanupBatchSize int
}

// RiskConfig 风控平台接入（docs/risk-platform.md）：主服务经 etcd 发现 risk-decision / risk-admin。
//
//	RISK_ETCD_ENDPOINTS   风控平台的 etcd（逗号分隔）；留空 = 不接风控，Guard 一律放行
//	RISK_INTERNAL_TOKEN   转发到 risk-admin 时带的内部令牌（与风控服务同值）
//	RISK_TIMEOUT          一次评估的 RPC 超时，默认 300ms；超时按放行处理
//	RISK_ADMIN_URL        etcd 里查不到 risk-admin 时的直连地址（可选）
//	RISK_SPOOL_DIR        事件待发队列目录（NATS 不可用时落盘），默认 data/risk-spool
type RiskConfig struct {
	EtcdEndpoints []string
	InternalToken string
	Timeout       time.Duration
	AdminURL      string
	SpoolDir      string
	IPReputation  RiskIPReputationConfig
}

type RiskIPReputationConfig struct {
	Provider   string
	CacheTTL   time.Duration
	Timeout    time.Duration
	AllowStale bool
	IPQS       RiskIPQualityScoreConfig
}

type RiskIPQualityScoreConfig struct {
	APIKey           string
	BaseURL          string
	Strictness       int
	Fast             bool
	Mobile           bool
	LighterPenalties bool
}

// GeoIPConfig IP 归属地。数据来自远程接口（美团、宝塔面板、UAPIs，见 service/location_provider.go），
// 不下载本地库。
type GeoIPConfig struct {
	Enabled bool
	// Providers 查询来源与优先级，越靠前越优先（GEOIP_PROVIDERS，默认 meituan,btcn,uapis）
	Providers []string
	// UAPIsKey UAPIs 密钥（GEOIP_UAPIS_KEY）。不配按出口 IP 计免费额度：每秒 4 次、30 天 1500 积分
	UAPIsKey string
	// UAPIsSource 查询档位（GEOIP_UAPIS_SOURCE）：commercial 带区县与区划代码、每次 2 积分；
	// standard 只到城市、每次 1 积分。不配时有密钥用 commercial、没密钥用 standard
	UAPIsSource string
	// UAPIsQPS 每秒请求上限（GEOIP_UAPIS_QPS，默认 4，与免费档一致）
	UAPIsQPS float64
}

// GeoRiskConfig 地理风控 / 地理分析配置。
// 阈值为 0 时由服务层回退到内置默认值（见 internal/service/geo_risk_service.go）。
type GeoRiskConfig struct {
	Enabled              bool          // 登录地理风控总开关
	MaxSpeedKMH          float64       // 不可能旅行速度阈值（km/h，默认 900）
	MinTravelKM          float64       // 不可能旅行最小位移（km，默认 100，过滤定位抖动）
	NewCountryMinLogins  int64         // 触发"异地新国家"所需的最小历史登录次数（默认 3）
	ProfileCacheTTL      time.Duration // 画像 Redis 缓存 TTL（默认 72h）
	RetentionMonths      int           // login_geo_events 分区保留月数（默认 6）
	RollupInterval       time.Duration // 小时聚合任务执行间隔（默认 10m）
	ProfileRecomputeDays int           // 画像基线重算的回看窗口天数（默认 90）
}

type NATSConfig struct {
	URL        string
	StreamName string
}

type TemporalConfig struct {
	HostPort                 string
	Namespace                string
	TaskQueue                string
	WorkflowExecutionTimeout time.Duration
	WorkflowRunTimeout       time.Duration
	WorkflowTaskTimeout      time.Duration
	ActivityTimeout          time.Duration
}

type AutoSignConfig struct {
	Enabled         bool
	Timezone        string
	TickInterval    time.Duration
	RebuildInterval time.Duration
	BatchSize       int
	Concurrency     int
	RetryDelay      time.Duration
}

type AdminBootstrapConfig struct {
	Account     string
	Password    string
	DisplayName string
	Email       string
}

type MemoryConfig struct {
	GCAutoTune      bool          `mapstructure:"gc_auto_tune"`      // 是否启用自适应 GC 调优（默认 true）
	MemoryLimitMB   int64         `mapstructure:"memory_limit_mb"`   // 软内存上限 MB（0 = 自动检测系统可用内存的 80%）
	MonitorInterval time.Duration `mapstructure:"monitor_interval"`  // 内存指标采集间隔（默认 15s）
	GCTuneInterval  time.Duration `mapstructure:"gc_tune_interval"`  // GC 调优间隔（默认 30s）
	LeakDetection   bool          `mapstructure:"leak_detection"`    // 是否启用泄漏检测（默认 true）
	LeakWindow      int           `mapstructure:"leak_window"`       // 泄漏检测滑动窗口大小（默认 20 个采样点）
	CacheMaxEntries int           `mapstructure:"cache_max_entries"` // 本地缓存最大条目数（默认 10000）
	CacheTTL        time.Duration `mapstructure:"cache_ttl"`         // 本地缓存默认 TTL（默认 5m）
	HistoryRetain   time.Duration `mapstructure:"history_retain"`    // Redis 历史指标保留时长（默认 1h）
}

// OAuthProviderConfig 单个第三方登录渠道的运行期配置。
//
// 两个来源共用该结构：
//  1. 平台级 .env（OAUTH_*），进程启动时装载，作为未做应用级配置时的兜底；
//  2. 应用级 app_oauth_providers 表，由 AppOAuthService 在请求期组装。
type OAuthProviderConfig struct {
	Name string
	// Kind 协议适配器类型（generic/qq/wechat/weibo/github/microsoft）。
	// 留空时按 Name 推断，保持旧配置的行为不变。
	Kind         string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
	Scopes       []string
	// TokenAuthStyle token 端点凭据传递方式：auto / params / basic（空=auto）
	TokenAuthStyle string
	// UserInfoAuthStyle 用户信息端点凭据传递方式：header / query（空=header）
	UserInfoAuthStyle string
	// ProfileMapping 自定义用户信息字段映射，支持点号路径（如 data.user_id）
	ProfileMapping map[string]string
	// ExtraAuthParams 附加到 authorize 链接的额外查询参数
	ExtraAuthParams map[string]string
}

var oauthDefaults = map[string]struct {
	AuthURL     string
	TokenURL    string
	UserInfoURL string
	Scopes      []string
}{
	"qq": {
		AuthURL:     "https://graph.qq.com/oauth2.0/authorize",
		TokenURL:    "https://graph.qq.com/oauth2.0/token",
		UserInfoURL: "https://graph.qq.com/user/get_user_info",
		Scopes:      []string{"get_user_info"},
	},
	"wechat": {
		AuthURL:     "https://open.weixin.qq.com/connect/qrconnect",
		TokenURL:    "https://api.weixin.qq.com/sns/oauth2/access_token",
		UserInfoURL: "https://api.weixin.qq.com/sns/userinfo",
		Scopes:      []string{"snsapi_login"},
	},
	"github": {
		AuthURL:     "https://github.com/login/oauth/authorize",
		TokenURL:    "https://github.com/login/oauth/access_token",
		UserInfoURL: "https://api.github.com/user",
		Scopes:      []string{"read:user", "user:email"},
	},
	"google": {
		AuthURL:     "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:    "https://oauth2.googleapis.com/token",
		UserInfoURL: "https://openidconnect.googleapis.com/v1/userinfo",
		Scopes:      []string{"openid", "email", "profile"},
	},
	"microsoft": {
		AuthURL:     "https://login.microsoftonline.com/common/oauth2/v2.0/authorize",
		TokenURL:    "https://login.microsoftonline.com/common/oauth2/v2.0/token",
		UserInfoURL: "https://graph.microsoft.com/oidc/userinfo",
		Scopes:      []string{"openid", "email", "profile", "User.Read"},
	},
	"weibo": {
		AuthURL:     "https://api.weibo.com/oauth2/authorize",
		TokenURL:    "https://api.weibo.com/oauth2/access_token",
		UserInfoURL: "https://api.weibo.com/2/users/show.json",
		Scopes:      []string{"email"},
	},
}

func Load() (Config, error) {
	v, _, err := newConfiguredViper()
	if err != nil {
		return Config{}, err
	}
	return loadWithViper(v)
}

func newConfiguredViper() (*viper.Viper, string, error) {
	v := viper.New()
	v.SetConfigType("env")
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	configFile, err := loadEnvFile(v)
	if err != nil {
		return nil, "", err
	}
	return v, configFile, nil
}

func loadWithViper(v *viper.Viper) (Config, error) {
	cfg := Config{
		AppName:                  v.GetString("APP_NAME"),
		AppEnv:                   v.GetString("APP_ENV"),
		DocsPortalURL:            v.GetString("DOCS_PORTAL_URL"),
		LegalContactEmail:        strings.TrimSpace(v.GetString("LEGAL_CONTACT_EMAIL")),
		LegalAuthoritativeLocale: strings.TrimSpace(v.GetString("LEGAL_AUTHORITATIVE_LOCALE")),
		ConsoleBaseURL:           v.GetString("CONSOLE_BASE_URL"),
		APIBaseURL:               v.GetString("API_BASE_URL"),
		HTTPPort:                 v.GetInt("HTTP_PORT"),
		ClientIP: clientip.Config{
			Strategy:       strings.TrimSpace(v.GetString("CLIENT_IP_STRATEGY")),
			TrustedProxies: csvList(v.GetString("TRUSTED_PROXIES")),
			Header:         strings.TrimSpace(v.GetString("CLIENT_IP_HEADER")),
			Hops:           v.GetInt("CLIENT_IP_HOPS"),
			ListHeader:     strings.TrimSpace(v.GetString("CLIENT_IP_LIST_HEADER")),
			DebugHeader:    getBool(v, "CLIENT_IP_DEBUG_HEADER", false),
		},
		AdminSessionTTL: v.GetDuration("ADMIN_SESSION_TTL"),
		DefaultTimezone: v.GetString("APP_DEFAULT_IANA_TIMEZONE"),
		AdminBootstrap: AdminBootstrapConfig{
			Account:     v.GetString("ADMIN_BOOTSTRAP_ACCOUNT"),
			Password:    v.GetString("ADMIN_BOOTSTRAP_PASSWORD"),
			DisplayName: v.GetString("ADMIN_BOOTSTRAP_DISPLAY_NAME"),
			Email:       v.GetString("ADMIN_BOOTSTRAP_EMAIL"),
		},
		ReadTimeout:     v.GetDuration("READ_TIMEOUT"),
		WriteTimeout:    v.GetDuration("WRITE_TIMEOUT"),
		ShutdownTimeout: v.GetDuration("SHUTDOWN_TIMEOUT"),
		Cluster: ClusterConfig{
			Role:             v.GetString("AEGIS_ROLE"),
			NodeID:           v.GetString("AEGIS_NODE_ID"),
			MigrateOnBoot:    getBool(v, "MIGRATE_ON_BOOT", true),
			DrainDelay:       v.GetDuration("SHUTDOWN_DRAIN_DELAY"),
			WorkerHealthAddr: v.GetString("WORKER_HEALTH_ADDR"),
			LeaseTTL:         v.GetDuration("CLUSTER_LEASE_TTL"),
		},
		CORS: CORSConfig{
			Enabled:          getBool(v, "CORS_ENABLED", true),
			AllowAllOrigins:  getBool(v, "CORS_ALLOW_ALL_ORIGINS", false),
			AllowOrigins:     csvList(v.GetString("CORS_ALLOW_ORIGINS")),
			AllowMethods:     csvList(v.GetString("CORS_ALLOW_METHODS")),
			AllowHeaders:     csvList(v.GetString("CORS_ALLOW_HEADERS")),
			ExposeHeaders:    csvList(v.GetString("CORS_EXPOSE_HEADERS")),
			AllowCredentials: getBool(v, "CORS_ALLOW_CREDENTIALS", false),
			MaxAge:           v.GetDuration("CORS_MAX_AGE"),
		},
		JWT: JWTConfig{
			Secret:     v.GetString("JWT_SECRET"),
			Issuer:     v.GetString("JWT_ISSUER"),
			TTL:        v.GetDuration("JWT_TTL"),
			RefreshTTL: v.GetDuration("JWT_REFRESH_TTL"),
			// 未设置时取默认 60 秒；显式设为 0 关闭宽限
			RefreshReuseGrace: durationOr(v, "JWT_REFRESH_REUSE_GRACE", DefaultRefreshReuseGrace),

			SessionTokenKey:          strings.TrimSpace(v.GetString("SESSION_TOKEN_KEY")),
			SessionTokenPreviousKeys: csvList(v.GetString("SESSION_TOKEN_PREVIOUS_KEYS")),
			AcceptLegacyJWT:          getBool(v, "SESSION_TOKEN_ACCEPT_JWT", true),
		},
		Firewall: FirewallConfig{
			Enabled:                getBool(v, "FIREWALL_ENABLED", true),
			GlobalRate:             v.GetString("FIREWALL_GLOBAL_RATE"),
			AuthRate:               v.GetString("FIREWALL_AUTH_RATE"),
			AdminRate:              v.GetString("FIREWALL_ADMIN_RATE"),
			CorazaEnabled:          getBool(v, "FIREWALL_CORAZA_ENABLED", true),
			CorazaParanoia:         v.GetInt("FIREWALL_CORAZA_PARANOIA_LEVEL"),
			CorazaDetectionOnly:    getBool(v, "FIREWALL_CORAZA_DETECTION_ONLY", false),
			CorazaAnomalyThreshold: v.GetInt("FIREWALL_CORAZA_ANOMALY_THRESHOLD"),
			CorazaRemovedRules:     csvList(v.GetString("FIREWALL_CORAZA_REMOVED_RULES")),
			RequestBodyLimit:       v.GetInt("FIREWALL_REQUEST_BODY_LIMIT"),
			RequestBodyMemory:      v.GetInt("FIREWALL_REQUEST_BODY_IN_MEMORY_LIMIT"),
			AllowedCIDRs:           csvList(v.GetString("FIREWALL_ALLOWED_CIDRS")),
			BlockedCIDRs:           csvList(v.GetString("FIREWALL_BLOCKED_CIDRS")),
			BlockedUserAgents:      csvList(v.GetString("FIREWALL_BLOCKED_USER_AGENTS")),
			BlockedPathPrefix:      csvList(v.GetString("FIREWALL_BLOCKED_PATH_PREFIXES")),
			MaxPathLength:          v.GetInt("FIREWALL_MAX_PATH_LENGTH"),
			MaxQueryLength:         v.GetInt("FIREWALL_MAX_QUERY_LENGTH"),
			DefaultBanMode:         v.GetString("FIREWALL_DEFAULT_BAN_MODE"),
			TarpitDelayMs:          v.GetInt("FIREWALL_TARPIT_DELAY_MS"),
			BanRedirectURL:         v.GetString("FIREWALL_BAN_REDIRECT_URL"),
			AutoBanRules:           v.GetString("FIREWALL_AUTO_BAN_RULES"),

			TrustedCIDRs:             csvList(v.GetString("FIREWALL_TRUSTED_CIDRS")),
			CorazaDetectionParanoia:  v.GetInt("FIREWALL_CORAZA_DETECTION_PARANOIA_LEVEL"),
			CorazaOutboundThreshold:  v.GetInt("FIREWALL_CORAZA_OUTBOUND_THRESHOLD"),
			CorazaResponseInspection: getBool(v, "FIREWALL_CORAZA_RESPONSE_INSPECTION", false),
			CorazaDisabledGroups:     csvList(v.GetString("FIREWALL_CORAZA_DISABLED_GROUPS")),
			CorazaInspectAdminBody:   getBool(v, "FIREWALL_CORAZA_INSPECT_ADMIN_BODY", false),
			CorazaBodyExemptPrefixes: csvList(v.GetString("FIREWALL_CORAZA_BODY_EXEMPT_PREFIXES")),
			CorazaSensitiveArgs:      csvList(v.GetString("FIREWALL_CORAZA_SENSITIVE_ARGS")),
			CorazaRichTextArgs:       csvList(v.GetString("FIREWALL_CORAZA_RICH_TEXT_ARGS")),
			CorazaArgumentsLimit:     v.GetInt("FIREWALL_CORAZA_ARGUMENTS_LIMIT"),
			CorazaExtraContentTypes:  csvList(v.GetString("FIREWALL_CORAZA_EXTRA_CONTENT_TYPES")),
		},
		LoginGuard: LoginGuardConfig{
			Enabled:          getBool(v, "LOGIN_GUARD_ENABLED", true),
			Window:           v.GetDuration("LOGIN_GUARD_WINDOW"),
			AccountThreshold: v.GetInt("LOGIN_GUARD_ACCOUNT_THRESHOLD"),
			IPThreshold:      v.GetInt("LOGIN_GUARD_IP_THRESHOLD"),
			BaseLockDuration: v.GetDuration("LOGIN_GUARD_BASE_LOCK_DURATION"),
			MaxLockDuration:  v.GetDuration("LOGIN_GUARD_MAX_LOCK_DURATION"),
		},
		Postgres: PostgresConfig{
			DSN:                   v.GetString("POSTGRES_DSN"),
			SessionTimezone:       v.GetString("POSTGRES_SESSION_TIMEZONE"),
			MaxConns:              int32(v.GetInt("POSTGRES_MAX_CONNS")),
			MinConns:              int32(v.GetInt("POSTGRES_MIN_CONNS")),
			MaxConnLifetime:       v.GetDuration("POSTGRES_MAX_CONN_LIFETIME"),
			MaxConnLifetimeJitter: getDuration(v, "POSTGRES_MAX_CONN_LIFETIME_JITTER", 5*time.Minute),
			MaxConnIdleTime:       getDuration(v, "POSTGRES_MAX_CONN_IDLE_TIME", 5*time.Minute),
			HealthCheckPeriod:     getDuration(v, "POSTGRES_HEALTH_CHECK_PERIOD", time.Minute),
			ConnectTimeout:        getDuration(v, "POSTGRES_CONNECT_TIMEOUT", 10*time.Second),
			StatementTimeout:      getDuration(v, "POSTGRES_STATEMENT_TIMEOUT", 30*time.Second),
			IdleInTxTimeout:       getDuration(v, "POSTGRES_IDLE_IN_TX_TIMEOUT", 60*time.Second),
			LockTimeout:           getDuration(v, "POSTGRES_LOCK_TIMEOUT", 10*time.Second),
			ApplicationName:       firstNonEmptyStr(v.GetString("POSTGRES_APPLICATION_NAME"), "aegis"),

			MaintenanceDSN:              v.GetString("POSTGRES_MAINTENANCE_DSN"),
			MaintenanceMaxConns:         int32(v.GetInt("POSTGRES_MAINTENANCE_MAX_CONNS")),
			MaintenanceStatementTimeout: getDuration(v, "POSTGRES_MAINTENANCE_STATEMENT_TIMEOUT", 0),
			MaintenanceLockTimeout:      getDuration(v, "POSTGRES_MAINTENANCE_LOCK_TIMEOUT", time.Minute),
			RefuseSuperuser:             getBool(v, "POSTGRES_REFUSE_SUPERUSER", false),
		},
		Database: DatabaseConfig{
			MonitorEnabled:         getBool(v, "DB_MONITOR_ENABLED", true),
			MonitorInterval:        getDuration(v, "DB_MONITOR_INTERVAL", 15*time.Second),
			HistoryRetain:          getDuration(v, "DB_HISTORY_RETAIN", time.Hour),
			SlowQueryThreshold:     getDuration(v, "DB_SLOW_QUERY_THRESHOLD", 200*time.Millisecond),
			VerySlowQueryThreshold: getDuration(v, "DB_VERY_SLOW_QUERY_THRESHOLD", 2*time.Second),
			SlowQuerySampleSize:    v.GetInt("DB_SLOW_QUERY_SAMPLES"),
			LeakDetection:          getBool(v, "DB_LEAK_DETECTION", true),
			LeakWindow:             v.GetInt("DB_LEAK_WINDOW"),
			ConnHoldThreshold:      getDuration(v, "DB_CONN_HOLD_THRESHOLD", 30*time.Second),
			TrackAcquireStack:      getBool(v, "DB_TRACK_ACQUIRE_STACK", true),
			IdleInTxThreshold:      getDuration(v, "DB_IDLE_IN_TX_THRESHOLD", 60*time.Second),
			LongQueryThreshold:     getDuration(v, "DB_LONG_QUERY_THRESHOLD", 30*time.Second),
			AutoTerminateIdleInTx:  getBool(v, "DB_AUTO_TERMINATE_IDLE_IN_TX", false),
			AutoTerminateThreshold: getDuration(v, "DB_AUTO_TERMINATE_THRESHOLD", 5*time.Minute),
			WarmupOnStart:          getBool(v, "DB_WARMUP_ON_START", true),
			DrainTimeout:           getDuration(v, "DB_DRAIN_TIMEOUT", 15*time.Second),
		},
		LegacyMySQL: LegacyMySQLConfig{
			DSN:         v.GetString("LEGACY_MYSQL_DSN"),
			BatchSize:   v.GetInt("LEGACY_MYSQL_BATCH_SIZE"),
			Concurrency: v.GetInt("LEGACY_MYSQL_CONCURRENCY"),
		},
		Redis: RedisConfig{
			Addr:      v.GetString("REDIS_ADDR"),
			Password:  v.GetString("REDIS_PASSWORD"),
			DB:        v.GetInt("REDIS_DB"),
			KeyPrefix: v.GetString("REDIS_KEY_PREFIX"),

			Username:        v.GetString("REDIS_USERNAME"),
			TLS:             getBool(v, "REDIS_TLS", false),
			TLSServerName:   v.GetString("REDIS_TLS_SERVER_NAME"),
			PoolSize:        v.GetInt("REDIS_POOL_SIZE"),
			MinIdleConns:    v.GetInt("REDIS_MIN_IDLE_CONNS"),
			DialTimeout:     getDuration(v, "REDIS_DIAL_TIMEOUT", 3*time.Second),
			ReadTimeout:     getDuration(v, "REDIS_READ_TIMEOUT", 2*time.Second),
			WriteTimeout:    getDuration(v, "REDIS_WRITE_TIMEOUT", 2*time.Second),
			PoolTimeout:     getDuration(v, "REDIS_POOL_TIMEOUT", 3*time.Second),
			ConnMaxIdleTime: getDuration(v, "REDIS_CONN_MAX_IDLE_TIME", 5*time.Minute),
		},
		PaymentReceipt: PaymentReceiptConfig{
			RootDir:               v.GetString("PAYMENT_RECEIPT_ROOT_DIR"),
			TTL:                   v.GetDuration("PAYMENT_RECEIPT_TTL"),
			CleanupInterval:       v.GetDuration("PAYMENT_RECEIPT_CLEANUP_INTERVAL"),
			FontPath:              v.GetString("PAYMENT_RECEIPT_FONT_PATH"),
			FontBoldPath:          v.GetString("PAYMENT_RECEIPT_FONT_BOLD_PATH"),
			FontDirs:              csvList(v.GetString("PAYMENT_RECEIPT_FONT_DIRS")),
			DisableSystemFontScan: getBool(v, "PAYMENT_RECEIPT_DISABLE_SYSTEM_FONTS", false),
			DefaultLocale:         v.GetString("PAYMENT_RECEIPT_DEFAULT_LOCALE"),
			EmailLinkTTL:          v.GetDuration("PAYMENT_RECEIPT_EMAIL_LINK_TTL"),
			EmailPerDay:           v.GetInt("PAYMENT_RECEIPT_EMAIL_PER_DAY"),
		},
		Avatar: AvatarConfig{
			DefaultStyle:      v.GetString("AVATAR_DEFAULT_STYLE"),
			GravatarBaseURL:   v.GetString("AVATAR_GRAVATAR_BASE_URL"),
			GravatarHashAlgo:  v.GetString("AVATAR_GRAVATAR_HASH"),
			Sizes:             csvInts(v.GetString("AVATAR_SIZES")),
			JPEGQuality:       v.GetInt("AVATAR_JPEG_QUALITY"),
			KeepAnimated:      getBool(v, "AVATAR_KEEP_ANIMATED", true),
			MaxUploadBytes:    v.GetInt64("AVATAR_MAX_UPLOAD_BYTES"),
			UploadsPerHour:    v.GetInt("AVATAR_UPLOADS_PER_HOUR"),
			StorageConfigName: v.GetString("AVATAR_STORAGE_CONFIG"),
			CacheTTL:          v.GetDuration("AVATAR_CACHE_TTL"),
		},
		AdminUserSearch: AdminUserSearchConfig{
			RootDir:           v.GetString("ADMIN_USER_SEARCH_ROOT_DIR"),
			BatchSize:         v.GetInt("ADMIN_USER_SEARCH_BATCH_SIZE"),
			MaxPinyinPaths:    v.GetInt("ADMIN_USER_SEARCH_MAX_PINYIN_PATHS"),
			WarmupEnabled:     getBool(v, "ADMIN_USER_SEARCH_WARMUP_ENABLED", true),
			WarmupConcurrency: v.GetInt("ADMIN_USER_SEARCH_WARMUP_CONCURRENCY"),
			Shards:            v.GetInt("ADMIN_USER_SEARCH_SHARDS"),
		},
		AccountBan: AccountBanConfig{
			CleanupEnabled:   getBool(v, "ACCOUNT_BAN_CLEANUP_ENABLED", true),
			CleanupSpec:      v.GetString("ACCOUNT_BAN_CLEANUP_SPEC"),
			CleanupBatchSize: v.GetInt("ACCOUNT_BAN_CLEANUP_BATCH_SIZE"),
		},
		Risk: RiskConfig{
			EtcdEndpoints: csvList(v.GetString("RISK_ETCD_ENDPOINTS")),
			InternalToken: v.GetString("RISK_INTERNAL_TOKEN"),
			Timeout:       v.GetDuration("RISK_TIMEOUT"),
			AdminURL:      strings.TrimRight(strings.TrimSpace(v.GetString("RISK_ADMIN_URL")), "/"),
			SpoolDir:      v.GetString("RISK_SPOOL_DIR"),
			IPReputation: RiskIPReputationConfig{
				Provider:   v.GetString("RISK_IP_REPUTATION_PROVIDER"),
				CacheTTL:   v.GetDuration("RISK_IP_REPUTATION_CACHE_TTL"),
				Timeout:    v.GetDuration("RISK_IP_REPUTATION_TIMEOUT"),
				AllowStale: getBool(v, "RISK_IP_REPUTATION_ALLOW_STALE", true),
				IPQS: RiskIPQualityScoreConfig{
					APIKey:           v.GetString("RISK_IPQUALITYSCORE_API_KEY"),
					BaseURL:          v.GetString("RISK_IPQUALITYSCORE_BASE_URL"),
					Strictness:       v.GetInt("RISK_IPQUALITYSCORE_STRICTNESS"),
					Fast:             getBool(v, "RISK_IPQUALITYSCORE_FAST", true),
					Mobile:           getBool(v, "RISK_IPQUALITYSCORE_MOBILE", false),
					LighterPenalties: getBool(v, "RISK_IPQUALITYSCORE_LIGHTER_PENALTIES", false),
				},
			},
		},
		GeoIP: GeoIPConfig{
			Enabled:     getBool(v, "GEOIP_ENABLED", true),
			Providers:   csvList(v.GetString("GEOIP_PROVIDERS")),
			UAPIsKey:    strings.TrimSpace(v.GetString("GEOIP_UAPIS_KEY")),
			UAPIsSource: strings.ToLower(strings.TrimSpace(v.GetString("GEOIP_UAPIS_SOURCE"))),
			UAPIsQPS:    v.GetFloat64("GEOIP_UAPIS_QPS"),
		},
		GeoRisk: GeoRiskConfig{
			Enabled:              getBool(v, "GEORISK_ENABLED", true),
			MaxSpeedKMH:          v.GetFloat64("GEORISK_MAX_SPEED_KMH"),
			MinTravelKM:          v.GetFloat64("GEORISK_MIN_TRAVEL_KM"),
			NewCountryMinLogins:  v.GetInt64("GEORISK_NEW_COUNTRY_MIN_LOGINS"),
			ProfileCacheTTL:      v.GetDuration("GEORISK_PROFILE_CACHE_TTL"),
			RetentionMonths:      v.GetInt("GEORISK_RETENTION_MONTHS"),
			RollupInterval:       v.GetDuration("GEORISK_ROLLUP_INTERVAL"),
			ProfileRecomputeDays: v.GetInt("GEORISK_PROFILE_RECOMPUTE_DAYS"),
		},
		NATS: NATSConfig{
			URL:        v.GetString("NATS_URL"),
			StreamName: v.GetString("NATS_STREAM_NAME"),
		},
		Temporal: TemporalConfig{
			HostPort:                 v.GetString("TEMPORAL_HOST_PORT"),
			Namespace:                v.GetString("TEMPORAL_NAMESPACE"),
			TaskQueue:                v.GetString("TEMPORAL_TASK_QUEUE"),
			WorkflowExecutionTimeout: v.GetDuration("TEMPORAL_WORKFLOW_EXECUTION_TIMEOUT"),
			WorkflowRunTimeout:       v.GetDuration("TEMPORAL_WORKFLOW_RUN_TIMEOUT"),
			WorkflowTaskTimeout:      v.GetDuration("TEMPORAL_WORKFLOW_TASK_TIMEOUT"),
			ActivityTimeout:          v.GetDuration("TEMPORAL_ACTIVITY_TIMEOUT"),
		},
		AutoSign: AutoSignConfig{
			Enabled:         v.GetBool("AUTO_SIGN_ENABLED"),
			Timezone:        v.GetString("AUTO_SIGN_TIMEZONE"),
			TickInterval:    v.GetDuration("AUTO_SIGN_TICK_INTERVAL"),
			RebuildInterval: v.GetDuration("AUTO_SIGN_REBUILD_INTERVAL"),
			BatchSize:       v.GetInt("AUTO_SIGN_BATCH_SIZE"),
			Concurrency:     v.GetInt("AUTO_SIGN_CONCURRENCY"),
			RetryDelay:      v.GetDuration("AUTO_SIGN_RETRY_DELAY"),
		},
		Security: SecurityConfig{
			MasterKey:    v.GetString("SECURITY_MASTER_KEY"),
			ChallengeTTL: v.GetDuration("SECURITY_CHALLENGE_TTL"),
			Modules: SecurityModulesConfig{
				TOTPEnabled:          getBool(v, "SECURITY_MODULE_TOTP_ENABLED", true),
				RecoveryCodesEnabled: getBool(v, "SECURITY_MODULE_RECOVERY_CODES_ENABLED", true),
				PasskeyEnabled:       getBool(v, "SECURITY_MODULE_PASSKEY_ENABLED", true),
			},
			TOTP: TOTPConfig{
				Enabled:       getBool(v, "SECURITY_TOTP_ENABLED", true),
				Issuer:        v.GetString("SECURITY_TOTP_ISSUER"),
				EnrollmentTTL: v.GetDuration("SECURITY_TOTP_ENROLLMENT_TTL"),
				Skew:          uint(v.GetUint("SECURITY_TOTP_SKEW")),
				Digits:        v.GetInt("SECURITY_TOTP_DIGITS"),
			},
			RecoveryCode: RecoveryCodeConfig{
				Enabled: getBool(v, "SECURITY_RECOVERY_CODES_ENABLED", true),
				Count:   v.GetInt("SECURITY_RECOVERY_CODES_COUNT"),
				Length:  v.GetInt("SECURITY_RECOVERY_CODES_LENGTH"),
			},
			Passkey: PasskeyConfig{
				Enabled:          getBool(v, "SECURITY_PASSKEY_ENABLED", true),
				RPDisplayName:    v.GetString("SECURITY_PASSKEY_RP_DISPLAY_NAME"),
				RPID:             v.GetString("SECURITY_PASSKEY_RP_ID"),
				RPOrigins:        csvList(v.GetString("SECURITY_PASSKEY_RP_ORIGINS")),
				RPTopOrigins:     csvList(v.GetString("SECURITY_PASSKEY_RP_TOP_ORIGINS")),
				ChallengeTTL:     v.GetDuration("SECURITY_PASSKEY_CHALLENGE_TTL"),
				UserVerification: v.GetString("SECURITY_PASSKEY_USER_VERIFICATION"),
			},
		},
		Captcha: CaptchaConfig{
			Enabled: getBool(v, "CAPTCHA_ENABLED", true),
			TTL:     v.GetDuration("CAPTCHA_TTL"),
			Image: ImageCaptchaConfig{
				Enabled:    getBool(v, "CAPTCHA_IMAGE_ENABLED", true),
				Length:     v.GetInt("CAPTCHA_IMAGE_LENGTH"),
				Width:      v.GetInt("CAPTCHA_IMAGE_WIDTH"),
				Height:     v.GetInt("CAPTCHA_IMAGE_HEIGHT"),
				NoiseCount: v.GetInt("CAPTCHA_IMAGE_NOISE_COUNT"),
				ShowLine:   getBool(v, "CAPTCHA_IMAGE_SHOW_LINE", true),
			},
			Math: MathCaptchaConfig{
				Enabled:   getBool(v, "CAPTCHA_MATH_ENABLED", true),
				MaxNumber: v.GetInt("CAPTCHA_MATH_MAX_NUMBER"),
				Width:     v.GetInt("CAPTCHA_MATH_WIDTH"),
				Height:    v.GetInt("CAPTCHA_MATH_HEIGHT"),
			},
			Digit: DigitCaptchaConfig{
				Enabled: getBool(v, "CAPTCHA_DIGIT_ENABLED", true),
				Length:  v.GetInt("CAPTCHA_DIGIT_LENGTH"),
				Width:   v.GetInt("CAPTCHA_DIGIT_WIDTH"),
				Height:  v.GetInt("CAPTCHA_DIGIT_HEIGHT"),
			},
			// 只有平台总开关；外观参数是动态配置（见 domain/captcha.DynamicConfig）
			Dynamic: DynamicCaptchaConfig{
				Enabled: getBool(v, "CAPTCHA_DYNAMIC_ENABLED", true),
			},
			Audio: AudioCaptchaConfig{
				Enabled: getBool(v, "CAPTCHA_AUDIO_ENABLED", true),
				Length:  v.GetInt("CAPTCHA_AUDIO_LENGTH"),
				Lang:    v.GetString("CAPTCHA_AUDIO_LANG"),
			},
			SMS: SMSCaptchaConfig{
				Enabled:               getBool(v, "CAPTCHA_SMS_ENABLED", false),
				CodeLength:            v.GetInt("CAPTCHA_SMS_CODE_LENGTH"),
				TTL:                   v.GetDuration("CAPTCHA_SMS_TTL"),
				SendInterval:          v.GetDuration("CAPTCHA_SMS_SEND_INTERVAL"),
				MaxAttempts:           v.GetInt("CAPTCHA_SMS_MAX_ATTEMPTS"),
				DailyLimit:            v.GetInt("CAPTCHA_SMS_DAILY_LIMIT"),
				RequireCaptcha:        getBool(v, "CAPTCHA_SMS_REQUIRE_CAPTCHA", true),
				IPHourlyLimit:         v.GetInt("CAPTCHA_SMS_IP_HOURLY_LIMIT"),
				IPDailyLimit:          v.GetInt("CAPTCHA_SMS_IP_DAILY_LIMIT"),
				GlobalPhoneDailyLimit: v.GetInt("CAPTCHA_SMS_GLOBAL_PHONE_DAILY_LIMIT"),
			},
		},
		RDKitCaptchaURL: func() string {
			s := v.GetString("RDKIT_CAPTCHA_URL")
			if s == "" {
				return "http://localhost:5050"
			}
			return s
		}(),
		Memory: MemoryConfig{
			GCAutoTune:      getBool(v, "MEMORY_GC_AUTO_TUNE", true),
			MemoryLimitMB:   v.GetInt64("MEMORY_LIMIT_MB"),
			MonitorInterval: getDuration(v, "MEMORY_MONITOR_INTERVAL", 15*time.Second),
			GCTuneInterval:  getDuration(v, "MEMORY_GC_TUNE_INTERVAL", 30*time.Second),
			LeakDetection:   getBool(v, "MEMORY_LEAK_DETECTION", true),
			LeakWindow:      v.GetInt("MEMORY_LEAK_WINDOW"),
			CacheMaxEntries: v.GetInt("MEMORY_CACHE_MAX_ENTRIES"),
			CacheTTL:        getDuration(v, "MEMORY_CACHE_TTL", 5*time.Minute),
			HistoryRetain:   getDuration(v, "MEMORY_HISTORY_RETAIN", time.Hour),
		},
		Banner: BannerConfig{
			Enabled:    getBool(v, "BANNER_ENABLED", true),
			Style:      strings.ToLower(strings.TrimSpace(v.GetString("BANNER_STYLE"))),
			Font:       strings.TrimSpace(v.GetString("BANNER_FONT")),
			Color:      strings.ToLower(strings.TrimSpace(v.GetString("BANNER_COLOR"))),
			Width:      v.GetInt("BANNER_WIDTH"),
			ShowHost:   getBool(v, "BANNER_SHOW_HOST", true),
			ShowRoutes: getBool(v, "BANNER_SHOW_ROUTES", true),
		},
		CrashLog: CrashLogConfig{
			Dir:      v.GetString("CRASHLOG_DIR"),
			MaxFiles: v.GetInt("CRASHLOG_MAX_FILES"),
			MaxSize:  v.GetInt64("CRASHLOG_MAX_SIZE"),
		},
		ReplayProtection: ReplayProtectionConfig{
			Enabled:          getBool(v, "REPLAY_PROTECTION_ENABLED", true),
			NonceWindow:      getDuration(v, "REPLAY_PROTECTION_NONCE_WINDOW", 5*time.Minute),
			NonceSkew:        getDuration(v, "REPLAY_PROTECTION_NONCE_SKEW", 30*time.Second),
			FingerprintTTL:   getDuration(v, "REPLAY_PROTECTION_FINGERPRINT_TTL", 5*time.Second),
			SignatureEnabled: getBool(v, "REPLAY_PROTECTION_SIGNATURE_ENABLED", true),

			IdempotencyEnabled: getBool(v, "IDEMPOTENCY_ENABLED", true),
			IdempotencyTTL:     getDuration(v, "IDEMPOTENCY_TTL", 24*time.Hour),
			IdempotencyLockTTL: getDuration(v, "IDEMPOTENCY_LOCK_TTL", 30*time.Second),
		},
		Tracing: TracingConfig{
			Enabled:        getBool(v, "TRACING_ENABLED", true),
			ServiceName:    firstNonEmptyStr(v.GetString("TRACING_SERVICE_NAME"), v.GetString("OTEL_SERVICE_NAME")),
			ServiceVersion: firstNonEmptyStr(v.GetString("TRACING_SERVICE_VERSION"), v.GetString("OTEL_SERVICE_VERSION")),
			Environment:    v.GetString("TRACING_ENVIRONMENT"),
			Exporter:       strings.ToLower(strings.TrimSpace(v.GetString("TRACING_EXPORTER"))),
			Endpoint:       firstNonEmptyStr(v.GetString("TRACING_ENDPOINT"), v.GetString("OTEL_EXPORTER_OTLP_ENDPOINT"), v.GetString("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")),
			Insecure:       getBool(v, "TRACING_INSECURE", true),
			Headers:        parseHeadersEnv(firstNonEmptyStr(v.GetString("TRACING_HEADERS"), v.GetString("OTEL_EXPORTER_OTLP_HEADERS"))),
			Sampler:        strings.ToLower(strings.TrimSpace(firstNonEmptyStr(v.GetString("TRACING_SAMPLER"), v.GetString("OTEL_TRACES_SAMPLER")))),
			SampleRatio:    parseFloatEnv(firstNonEmptyStr(v.GetString("TRACING_SAMPLE_RATIO"), v.GetString("OTEL_TRACES_SAMPLER_ARG")), 1.0),
			BatchTimeout:   getDuration(v, "TRACING_BATCH_TIMEOUT", 5*time.Second),
			ExportTimeout:  getDuration(v, "TRACING_EXPORT_TIMEOUT", 10*time.Second),
		},
		OAuth: map[string]OAuthProviderConfig{},
	}

	setDefaults(&cfg)
	cfg.OAuth2Server = loadOAuth2ServerConfig(v, cfg.APIBaseURL, cfg.Security.MasterKey, cfg.JWT.Secret)
	cfg.ListenTogether = loadListenTogetherConfig(v, cfg.JWT.Secret)
	cfg.RemoteControl = loadRemoteControlConfig(v, cfg.JWT.Secret)
	cfg.Music = loadMusicConfig(v)
	for name, defaults := range oauthDefaults {
		prefix := strings.ToUpper(name)
		cfg.OAuth[name] = OAuthProviderConfig{
			Name:         name,
			Kind:         name,
			ClientID:     v.GetString(fmt.Sprintf("OAUTH_%s_CLIENT_ID", prefix)),
			ClientSecret: v.GetString(fmt.Sprintf("OAUTH_%s_CLIENT_SECRET", prefix)),
			RedirectURL:  v.GetString(fmt.Sprintf("OAUTH_%s_REDIRECT_URL", prefix)),
			AuthURL:      defaults.AuthURL,
			TokenURL:     defaults.TokenURL,
			UserInfoURL:  defaults.UserInfoURL,
			Scopes:       defaults.Scopes,
		}
	}

	if cfg.JWT.Secret == "" {
		return Config{}, fmt.Errorf("JWT_SECRET is required")
	}
	for _, key := range append([]string{cfg.JWT.SessionTokenKey}, cfg.JWT.SessionTokenPreviousKeys...) {
		if key == "" || strings.EqualFold(key, sessiontoken.DerivedKeyName) {
			continue
		}
		if _, err := sessiontoken.ParseKey(key); err != nil {
			return Config{}, fmt.Errorf("SESSION_TOKEN_KEY / SESSION_TOKEN_PREVIOUS_KEYS: %w", err)
		}
	}
	if cfg.Postgres.DSN == "" {
		return Config{}, fmt.Errorf("POSTGRES_DSN is required")
	}
	if cfg.Redis.Addr == "" {
		return Config{}, fmt.Errorf("REDIS_ADDR is required")
	}
	if _, err := timeutil.LoadLocation(cfg.DefaultTimezone); err != nil {
		return Config{}, err
	}
	if _, err := timeutil.LoadLocation(cfg.Postgres.SessionTimezone); err != nil {
		return Config{}, err
	}
	if _, err := timeutil.LoadLocation(cfg.AutoSign.Timezone); err != nil {
		return Config{}, err
	}
	if err := timeutil.Init(cfg.DefaultTimezone); err != nil {
		return Config{}, err
	}
	if cfg.NATS.URL == "" {
		return Config{}, fmt.Errorf("NATS_URL is required")
	}

	egressCfg, err := loadEgressConfig(v)
	if err != nil {
		return Config{}, err
	}
	tlsServer, err := loadTLSServerConfig(v)
	if err != nil {
		return Config{}, err
	}
	if tlsServer.Enabled && tlsServer.Port == cfg.HTTPPort {
		return Config{}, fmt.Errorf("HTTPS_PORT 与 HTTP_PORT 不能相同（都是 %d）", cfg.HTTPPort)
	}
	cfg.TLSServer = tlsServer
	cfg.AIRelay = loadAIRelayConfig(v)
	cfg.Egress = egressCfg.Normalize()
	if err := cfg.Egress.Validate(); err != nil {
		return Config{}, fmt.Errorf("出海网关配置无效: %w", err)
	}
	cfg.EgressMihomo = loadMihomoConfig(v)

	return cfg, nil
}

func loadEnvFile(v *viper.Viper) (string, error) {
	configFile, err := resolveEnvFilePath()
	if err != nil {
		return "", err
	}
	if configFile == "" {
		return "", nil
	}
	v.SetConfigFile(configFile)
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if errors.As(err, &notFound) {
			return "", nil
		}
		return "", fmt.Errorf("read env config %q: %w", configFile, err)
	}
	return configFile, nil
}

func resolveEnvFilePath() (string, error) {
	if customPath := strings.TrimSpace(os.Getenv("AEGIS_ENV_FILE")); customPath != "" {
		if !filepath.IsAbs(customPath) {
			absPath, err := filepath.Abs(customPath)
			if err != nil {
				return "", fmt.Errorf("resolve AEGIS_ENV_FILE: %w", err)
			}
			customPath = absPath
		}
		if _, err := os.Stat(customPath); err != nil {
			return "", fmt.Errorf("AEGIS_ENV_FILE %q: %w", customPath, err)
		}
		return customPath, nil
	}

	searchRoots := make([]string, 0, 2)
	if wd, err := os.Getwd(); err == nil {
		searchRoots = append(searchRoots, wd)
	}
	if exePath, err := os.Executable(); err == nil {
		searchRoots = append(searchRoots, filepath.Dir(exePath))
	}

	seen := make(map[string]struct{}, len(searchRoots)*4)
	for _, root := range searchRoots {
		for _, dir := range parentDirs(root) {
			candidate := filepath.Join(dir, ".env")
			if _, ok := seen[candidate]; ok {
				continue
			}
			seen[candidate] = struct{}{}
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, nil
			}
		}
	}

	return "", nil
}

func parentDirs(start string) []string {
	if strings.TrimSpace(start) == "" {
		return nil
	}
	absStart, err := filepath.Abs(start)
	if err != nil {
		absStart = start
	}

	dirs := make([]string, 0, 8)
	current := filepath.Clean(absStart)
	for {
		dirs = append(dirs, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return dirs
}

func setDefaults(cfg *Config) {
	if cfg.AppName == "" {
		cfg.AppName = "aegis"
	}
	if cfg.AppEnv == "" {
		cfg.AppEnv = "development"
	}

	// Tracing 默认：启用 + 空 exporter（进程内 TraceID 仍会生成）
	if cfg.Tracing.ServiceName == "" {
		cfg.Tracing.ServiceName = cfg.AppName
	}
	if cfg.Tracing.ServiceVersion == "" {
		cfg.Tracing.ServiceVersion = "dev"
	}
	if cfg.Tracing.Environment == "" {
		cfg.Tracing.Environment = cfg.AppEnv
	}
	if cfg.Tracing.Exporter == "" {
		if cfg.Tracing.Endpoint != "" {
			if strings.HasPrefix(cfg.Tracing.Endpoint, "http://") || strings.HasPrefix(cfg.Tracing.Endpoint, "https://") {
				cfg.Tracing.Exporter = "otlp-http"
			} else {
				cfg.Tracing.Exporter = "otlp-grpc"
			}
		} else {
			cfg.Tracing.Exporter = "none"
		}
	}
	if cfg.Tracing.Sampler == "" {
		cfg.Tracing.Sampler = "always_on"
	}
	if cfg.Tracing.SampleRatio == 0 {
		cfg.Tracing.SampleRatio = 1.0
	}
	if cfg.Tracing.BatchTimeout == 0 {
		cfg.Tracing.BatchTimeout = 5 * time.Second
	}
	if cfg.Tracing.ExportTimeout == 0 {
		cfg.Tracing.ExportTimeout = 10 * time.Second
	}
	if cfg.HTTPPort == 0 {
		cfg.HTTPPort = 8088
	}
	if cfg.AdminSessionTTL == 0 {
		cfg.AdminSessionTTL = 12 * time.Hour
	}
	if strings.TrimSpace(cfg.AdminBootstrap.Account) == "" {
		cfg.AdminBootstrap.Account = "superadmin"
	}
	if strings.TrimSpace(cfg.AdminBootstrap.DisplayName) == "" {
		cfg.AdminBootstrap.DisplayName = "Super Administrator"
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 5 * time.Second
	}
	// WriteTimeout 缺省不设（0 = 不限）。它是**整个响应**的绝对期限（从读完
	// 请求头起算），不是「两次写之间」的空闲超时 —— AI Agent 的 SSE 对话流、
	// AI 网关的流式转发动辄跑上几分钟，任何有限缺省值都会把它们拦腰掐断，
	// 表现为回答写到一半戛然而止（曾经的 10s 缺省正是这样被用户抓到的）。
	// 需要上限的部署仍可用 WRITE_TIMEOUT 显式设置；慢读连接由 ReadHeaderTimeout
	// 与 IdleTimeout 兜底，业务超时在各 handler / service 自理。
	if cfg.ShutdownTimeout == 0 {
		cfg.ShutdownTimeout = 10 * time.Second
	}
	if cfg.Cluster.DrainDelay < 0 {
		cfg.Cluster.DrainDelay = 0
	}
	if strings.TrimSpace(cfg.Cluster.WorkerHealthAddr) == "" {
		cfg.Cluster.WorkerHealthAddr = ":8089"
	}
	if cfg.Cluster.LeaseTTL <= 0 {
		cfg.Cluster.LeaseTTL = 30 * time.Second
	}
	if len(cfg.CORS.AllowMethods) == 0 {
		cfg.CORS.AllowMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"}
	}
	if len(cfg.CORS.AllowHeaders) == 0 {
		cfg.CORS.AllowHeaders = []string{
			"Origin",
			"Content-Type",
			"Content-Length",
			"Accept",
			"Accept-Encoding",
			"Authorization",
			"Cache-Control",
			"Pragma",
			"X-Requested-With",
			"X-Admin-Token",
			"X-App-Id",
			"X-Appid",
			"X-Aegis-Appid",
			"X-Aegis-App-Key",
			"X-Aegis-Protocol",
			"X-Aegis-Key-Id",
			"X-Aegis-Client-Key",
			"X-Aegis-Timestamp",
			"X-Aegis-Encrypted",
			"X-Aegis-Nonce",
			"X-Aegis-Algorithm",
			"X-Aegis-Plain-Content-Type",
			"X-Encryption",
			"X-Signature",
			"X-Timestamp",
			"X-Nonce",
			// 设备上报（见 docs/app-integration.md「设备信息」）。浏览器客户端跨域时少了它们，
			// 预检直接失败，登录请求根本发不出去
			"X-Device-Id",
			"X-Device-Id-Previous",
			"X-Device-Name",
			"X-Device-Platform",
			"X-Device-Manufacturer",
			"X-Device-Brand",
			"X-Device-Codename",
			"X-Device-OS",
			"X-Device-OS-Version",
			"X-App-Version",
			// 登录设备数已满时客户端能让用户选择下线哪台（docs/device-limit.md）
			"X-Device-Limit-Challenge",
			// 版本管控的身份上报（docs/client-control.md）
			"X-App-Version-Code",
			"X-App-Package",
			"X-App-Cert",
		}
	}
	if len(cfg.CORS.ExposeHeaders) == 0 {
		cfg.CORS.ExposeHeaders = []string{
			"Content-Length",
			"Content-Type",
			"X-Request-Id",
			"X-Aegis-Protocol",
			"X-Aegis-Key-Id",
			"X-Aegis-Response-Nonce",
			"X-Aegis-Encrypted",
			"X-Aegis-Nonce",
			"X-Aegis-Algorithm",
			"X-Aegis-Plain-Content-Type",
		}
	}
	if cfg.CORS.MaxAge == 0 {
		cfg.CORS.MaxAge = 12 * time.Hour
	}
	if cfg.JWT.Issuer == "" {
		cfg.JWT.Issuer = cfg.AppName
	}
	cfg.JWT = NormalizeSessionLifetimes(cfg.JWT)
	if strings.TrimSpace(cfg.DefaultTimezone) == "" {
		cfg.DefaultTimezone = "Asia/Shanghai"
	}
	cfg.Firewall = NormalizeFirewallConfig(cfg.Firewall)
	cfg.LoginGuard = NormalizeLoginGuardConfig(cfg.LoginGuard)
	if cfg.Postgres.MaxConns == 0 {
		cfg.Postgres.MaxConns = DefaultPostgresMaxConns(runtime.GOMAXPROCS(0))
	}
	if cfg.Postgres.MinConns == 0 {
		cfg.Postgres.MinConns = 2
	}
	if cfg.Postgres.MaintenanceMaxConns <= 0 {
		cfg.Postgres.MaintenanceMaxConns = DefaultPostgresMaintenanceMaxConns
	}
	if cfg.Redis.PoolSize <= 0 {
		cfg.Redis.PoolSize = DefaultRedisPoolSize(runtime.GOMAXPROCS(0))
	}
	if cfg.Redis.MinIdleConns < 0 || cfg.Redis.MinIdleConns > cfg.Redis.PoolSize {
		cfg.Redis.MinIdleConns = 0
	}
	if cfg.Postgres.MaxConnLifetime == 0 {
		cfg.Postgres.MaxConnLifetime = 30 * time.Minute
	}
	if strings.TrimSpace(cfg.Postgres.SessionTimezone) == "" {
		cfg.Postgres.SessionTimezone = cfg.DefaultTimezone
	}
	if strings.TrimSpace(cfg.Postgres.ApplicationName) == "" {
		cfg.Postgres.ApplicationName = cfg.AppName
	}
	// MinConns 不得超过 MaxConns，否则 pgxpool 直接构造失败
	if cfg.Postgres.MinConns > cfg.Postgres.MaxConns {
		cfg.Postgres.MinConns = cfg.Postgres.MaxConns
	}
	if cfg.Database.SlowQuerySampleSize <= 0 {
		cfg.Database.SlowQuerySampleSize = 50
	}
	if cfg.Database.LeakWindow <= 0 {
		cfg.Database.LeakWindow = 20
	}
	// 自动终止的阈值必须不小于上报阈值，否则会出现「还没上报就被杀」的反直觉行为
	if cfg.Database.AutoTerminateThreshold < cfg.Database.IdleInTxThreshold {
		cfg.Database.AutoTerminateThreshold = cfg.Database.IdleInTxThreshold
	}
	if cfg.LegacyMySQL.BatchSize == 0 {
		cfg.LegacyMySQL.BatchSize = 500
	}
	if cfg.LegacyMySQL.Concurrency <= 0 {
		cfg.LegacyMySQL.Concurrency = 8
	}
	if cfg.Redis.KeyPrefix == "" {
		cfg.Redis.KeyPrefix = "aegis"
	}
	if strings.TrimSpace(cfg.PaymentReceipt.RootDir) == "" {
		cfg.PaymentReceipt.RootDir = filepath.Join("data", "payment-bills")
	}
	if strings.TrimSpace(cfg.PaymentReceipt.DefaultLocale) == "" {
		cfg.PaymentReceipt.DefaultLocale = "en"
	}
	if cfg.PaymentReceipt.TTL <= 0 {
		cfg.PaymentReceipt.TTL = 30 * time.Minute
	}
	if cfg.PaymentReceipt.EmailLinkTTL <= 0 {
		cfg.PaymentReceipt.EmailLinkTTL = 7 * 24 * time.Hour
	}
	if cfg.PaymentReceipt.EmailPerDay <= 0 {
		cfg.PaymentReceipt.EmailPerDay = 10
	}
	// 签名密钥与对外地址来自全局配置，在这里拷进来，避免服务层再去认识整个 Config
	cfg.PaymentReceipt.SigningKey = cfg.Security.MasterKey
	cfg.PaymentReceipt.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.APIBaseURL), "/")
	if cfg.PaymentReceipt.CleanupInterval <= 0 {
		cfg.PaymentReceipt.CleanupInterval = 5 * time.Minute
	}
	applyAvatarDefaults(&cfg.Avatar, cfg.Security.MasterKey, cfg.APIBaseURL)
	if strings.TrimSpace(cfg.AdminUserSearch.RootDir) == "" {
		cfg.AdminUserSearch.RootDir = filepath.Join("data", "search")
	}
	if cfg.AdminUserSearch.BatchSize <= 0 {
		cfg.AdminUserSearch.BatchSize = 2000
	}
	if cfg.AdminUserSearch.MaxPinyinPaths <= 0 {
		cfg.AdminUserSearch.MaxPinyinPaths = 16
	}
	if cfg.AdminUserSearch.WarmupConcurrency <= 0 {
		cfg.AdminUserSearch.WarmupConcurrency = 2
	}
	if strings.TrimSpace(cfg.AccountBan.CleanupSpec) == "" {
		cfg.AccountBan.CleanupSpec = "@every 1m"
	}
	if cfg.AccountBan.CleanupBatchSize <= 0 {
		cfg.AccountBan.CleanupBatchSize = 200
	}
	if strings.TrimSpace(cfg.DocsPortalURL) == "" {
		cfg.DocsPortalURL = "/developers"
	}
	if cfg.Risk.Timeout <= 0 {
		cfg.Risk.Timeout = 300 * time.Millisecond
	}
	if strings.TrimSpace(cfg.Risk.SpoolDir) == "" {
		cfg.Risk.SpoolDir = "data/risk-spool"
	}
	if strings.TrimSpace(cfg.Risk.IPReputation.Provider) == "" {
		cfg.Risk.IPReputation.Provider = "none"
	}
	if cfg.Risk.IPReputation.CacheTTL == 0 {
		cfg.Risk.IPReputation.CacheTTL = 6 * time.Hour
	}
	if cfg.Risk.IPReputation.Timeout == 0 {
		cfg.Risk.IPReputation.Timeout = 1500 * time.Millisecond
	}
	if strings.TrimSpace(cfg.Risk.IPReputation.IPQS.BaseURL) == "" {
		cfg.Risk.IPReputation.IPQS.BaseURL = "https://www.ipqualityscore.com/api/json/ip"
	}
	if cfg.Risk.IPReputation.IPQS.Strictness <= 0 {
		cfg.Risk.IPReputation.IPQS.Strictness = 1
	}
	if cfg.NATS.StreamName == "" {
		cfg.NATS.StreamName = "AEGIS_EVENTS"
	}
	if cfg.Temporal.HostPort == "" {
		cfg.Temporal.HostPort = "127.0.0.1:7233"
	}
	if cfg.Temporal.Namespace == "" {
		cfg.Temporal.Namespace = "default"
	}
	if cfg.Temporal.TaskQueue == "" {
		cfg.Temporal.TaskQueue = "aegis-workflow"
	}
	if cfg.Temporal.WorkflowExecutionTimeout == 0 {
		cfg.Temporal.WorkflowExecutionTimeout = 30 * 24 * time.Hour
	}
	if cfg.Temporal.WorkflowRunTimeout == 0 {
		cfg.Temporal.WorkflowRunTimeout = 24 * time.Hour
	}
	if cfg.Temporal.WorkflowTaskTimeout == 0 {
		cfg.Temporal.WorkflowTaskTimeout = 30 * time.Second
	}
	if cfg.Temporal.ActivityTimeout == 0 {
		cfg.Temporal.ActivityTimeout = 30 * time.Second
	}
	if !cfg.AutoSign.Enabled {
		cfg.AutoSign.Enabled = true
	}
	if cfg.AutoSign.Timezone == "" {
		cfg.AutoSign.Timezone = cfg.DefaultTimezone
	}
	if cfg.AutoSign.TickInterval == 0 {
		cfg.AutoSign.TickInterval = time.Minute
	}
	if cfg.AutoSign.RebuildInterval == 0 {
		cfg.AutoSign.RebuildInterval = 15 * time.Minute
	}
	if cfg.AutoSign.BatchSize == 0 {
		cfg.AutoSign.BatchSize = 200
	}
	if cfg.AutoSign.Concurrency <= 0 {
		cfg.AutoSign.Concurrency = 8
	}
	if cfg.AutoSign.RetryDelay == 0 {
		cfg.AutoSign.RetryDelay = 5 * time.Minute
	}
	// 横幅：只归一化枚举值，宽度留 0 交给 pkg/banner 去探测终端
	bannerDefaults := DefaultBannerConfig()
	if cfg.Banner.Style == "" {
		cfg.Banner.Style = bannerDefaults.Style
	}
	if cfg.Banner.Font == "" {
		cfg.Banner.Font = bannerDefaults.Font
	}
	if cfg.Banner.Color == "" {
		cfg.Banner.Color = bannerDefaults.Color
	}
	if cfg.Banner.Width < 0 {
		cfg.Banner.Width = 0
	}
	if cfg.CrashLog.Dir == "" {
		cfg.CrashLog.Dir = "data/crashlogs"
	}
	if cfg.CrashLog.MaxFiles <= 0 {
		cfg.CrashLog.MaxFiles = 20
	}
	if cfg.CrashLog.MaxSize <= 0 {
		cfg.CrashLog.MaxSize = 50 * 1024 * 1024
	}
	if cfg.Memory.LeakWindow <= 0 {
		cfg.Memory.LeakWindow = 20
	}
	if cfg.Memory.CacheMaxEntries <= 0 {
		cfg.Memory.CacheMaxEntries = 10000
	}
	applySecurityDefaults(cfg)
	cfg.Captcha = NormalizeCaptchaConfig(cfg.Captcha)
}

func csvList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	items := make([]string, 0, len(parts))
	for _, item := range parts {
		item = strings.TrimSpace(item)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}

func getDuration(v *viper.Viper, key string, fallback time.Duration) time.Duration {
	if !v.IsSet(key) {
		return fallback
	}
	d := v.GetDuration(key)
	if d <= 0 {
		return fallback
	}
	return d
}

// durationOr 与 getDuration 的差别：显式设为 0 时取 0（用于「0 表示关闭」的开关型时长），负数按 0 处理。
func durationOr(v *viper.Viper, key string, fallback time.Duration) time.Duration {
	if !v.IsSet(key) {
		return fallback
	}
	return max(v.GetDuration(key), 0)
}

// 登录令牌的默认有效期与刷新重放宽限。
const (
	DefaultAccessTokenTTL    = 24 * time.Hour
	DefaultRefreshTokenTTL   = 30 * 24 * time.Hour
	DefaultRefreshReuseGrace = 60 * time.Second
)

// NormalizeSessionLifetimes 补齐登录令牌有效期并保证刷新令牌长于访问令牌。
//
// 客户端在访问令牌过期后才拿刷新令牌换新的；刷新令牌若不长于访问令牌，到那时它早已过期，
// 用户无论多活跃都会在访问令牌到期时被迫重新登录。配置成 RefreshTTL ≤ TTL 时，
// 把 RefreshTTL 理解为「访问令牌过期后还能续期的时长」，实际有效期取 TTL + RefreshTTL。
func NormalizeSessionLifetimes(jwt JWTConfig) JWTConfig {
	if jwt.TTL <= 0 {
		jwt.TTL = DefaultAccessTokenTTL
	}
	if jwt.RefreshTTL <= 0 {
		jwt.RefreshTTL = DefaultRefreshTokenTTL
	}
	if jwt.RefreshTTL <= jwt.TTL {
		jwt.RefreshTTL += jwt.TTL
	}
	if jwt.RefreshReuseGrace < 0 {
		jwt.RefreshReuseGrace = 0
	}
	return jwt
}

// csvInts 解析逗号分隔的整数列表，忽略解析不了的项。
// 忽略而不是报错：一个写错的尺寸档不该让整个服务起不来，
// 而剩下的档位仍然是可用的（`applyAvatarDefaults` 会在全空时补回默认值）。
func csvInts(raw string) []int {
	items := csvList(raw)
	if len(items) == 0 {
		return nil
	}
	result := make([]int, 0, len(items))
	for _, item := range items {
		if value, err := strconv.Atoi(item); err == nil && value > 0 {
			result = append(result, value)
		}
	}
	return result
}

// applyAvatarDefaults 补齐头像配置的默认值。
//
// 默认值 = 「不配任何 AVATAR_* 也能得到一套完整可用的头像服务」：
// 服务端自绘默认头像、四档尺寸、10MB 上限、每小时 20 次。
func applyAvatarDefaults(cfg *AvatarConfig, masterKey string, apiBaseURL string) {
	if strings.TrimSpace(cfg.DefaultStyle) == "" {
		cfg.DefaultStyle = "identicon"
	}
	if strings.TrimSpace(cfg.GravatarBaseURL) == "" {
		cfg.GravatarBaseURL = "https://weavatar.com/avatar/"
	}
	if strings.TrimSpace(cfg.GravatarHashAlgo) == "" {
		cfg.GravatarHashAlgo = "sha256"
	}
	if len(cfg.Sizes) == 0 {
		cfg.Sizes = []int{64, 128, 256, 512}
	}
	if cfg.JPEGQuality <= 0 || cfg.JPEGQuality > 100 {
		cfg.JPEGQuality = 88
	}
	if cfg.MaxUploadBytes <= 0 {
		cfg.MaxUploadBytes = 10 << 20
	}
	if cfg.UploadsPerHour < 0 {
		cfg.UploadsPerHour = 0
	} else if cfg.UploadsPerHour == 0 {
		cfg.UploadsPerHour = 20
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 6 * time.Hour
	}
	cfg.SigningKey = masterKey
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
}

func getBool(v *viper.Viper, key string, fallback bool) bool {
	if !v.IsSet(key) {
		return fallback
	}
	return v.GetBool(key)
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseHeadersEnv(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	out := map[string]string{}
	for _, kv := range strings.Split(raw, ",") {
		p := strings.SplitN(strings.TrimSpace(kv), "=", 2)
		if len(p) == 2 && p[0] != "" {
			out[p[0]] = p[1]
		}
	}
	return out
}

func parseFloatEnv(raw string, fallback float64) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	var f float64
	if _, err := fmt.Sscanf(raw, "%f", &f); err == nil {
		return f
	}
	return fallback
}

// DefaultPostgresMaxConns 没配 POSTGRES_MAX_CONNS 时每个实例的连接池上限：每核 2 条，8–16 之间。
//
// 上限按「整个库能给出多少条」来定，不按本机核数往上涨：库的 max_connections 是所有实例、Temporal、
// 风控与运维连接共用的。2026-12-05 湖北节点 56 核，旧公式（每核 4 条、封顶 40）让 2 个 API 加 2 个 Worker
// 理论上要 160 条，加上 Temporal 把 max_connections=100 占满，新连接全被拒。
// 16 条在一台机器上并发够用：Postgres 的吞吐在活跃连接数约为库机核数两倍时就饱和，再多只会排队抢锁。
// 部署 N 个实例时，N × 本值加上其它客户端要小于 max_connections 减去保留连接。
func DefaultPostgresMaxConns(procs int) int32 {
	return int32(min(max(2*procs, 8), 16))
}

// DefaultPostgresMaintenanceMaxConns 维护连接池默认上限
const DefaultPostgresMaintenanceMaxConns = 4
