import {
  BadgeCheck,
  Ban,
  Bell,
  Boxes,
  Braces,
  Building2,
  CircleUserRound,
  Coins,
  CreditCard,
  FileJson,
  FileSearch,
  FileText,
  Fingerprint,
  Gauge,
  Gavel,
  Globe,
  Images,
  KeyRound,
  LayoutTemplate,
  LifeBuoy,
  ListChecks,
  ListTree,
  Lock,
  LogIn,
  MapPin,
  Megaphone,
  MonitorSmartphone,
  Network,
  Package,
  Radar,
  ReceiptText,
  Rocket,
  Route,
  ScanFace,
  ScrollText,
  Send,
  ShieldCheck,
  Siren,
  Terminal,
  Trophy,
  UserCog,
  Users,
  Wallet,
  Workflow,
  type LucideIcon,
} from "lucide-react";
import type { BrandLogoSlug } from "@/components/brand/sponsors/brand-logos.generated";

/**
 * 首页文案与数据目录，单一事实源。
 *
 * 分区组件只负责排版，一个字都不在组件里写：文案改动集中在这一个文件，
 * 不必去八个 tsx 里翻。
 *
 * 两条撰写约束：
 *
 * 1. 采用产品文档的中性书面语，不写第一人称口吻、反问句与旁白。
 * 2. 数字一律取自仓库里数得出来的事实（路由清单、渠道目录、迁移文件数），
 *    不写「海量」「极致」这类无法核对的形容词，并在旁边说明出处。
 */

/* ─────────────────────────── 首屏 ─────────────────────────── */

/**
 * 首屏：两行标题、一句说明、两个入口。标题下方是控制台概览的示意画面，
 * 随滚动从倾斜放平、放大铺满，画面本身就是这一屏的主角。
 */
export const hero = {
  title: "统一用户系统平台",
  titleAccent: "承载每一个应用。",
  description: "认证、授权、组织、资产与风控，由平台统一承载。",
  primary: { authed: "进入控制台", guest: "登录控制台" },
  secondary: { label: "查看接入文档", href: "/developers" },
} as const;

/**
 * 首屏示意画面里的控制台概览。数字是示意值，不代表任何真实部署，
 * 因此只出现在示意画面里，不进数字带。
 */
export const consolePreview = {
  windowTitle: "Aegis 控制台",
  nav: ["概览", "应用", "用户", "交易", "风控", "工单"],
  heading: "概览",
  kpis: [
    { label: "今日登录", value: "18,204" },
    { label: "活跃会话", value: "6,931" },
    { label: "接入应用", value: "24" },
    { label: "风控拦截", value: "312" },
  ],
  chartTitle: "近 14 天登录",
  chart: [62, 70, 66, 81, 77, 92, 88, 97, 94, 110, 104, 121, 117, 132],
  eventsTitle: "最近事件",
  events: [
    { app: "app_web", text: "新用户注册", time: "刚刚" },
    { app: "app_ios", text: "通行密钥登录", time: "1 分钟前" },
    { app: "app_web", text: "订单支付成功", time: "3 分钟前" },
    { app: "app_ops", text: "异地登录已拦截", time: "6 分钟前" },
  ],
} as const;

/* ─────────────────────────── 宣言 ─────────────────────────── */

/** 随滚动逐字点亮的一段话，每个元素占一行 */
export const manifesto = [
  "一套部署，承载任意数量的应用。",
  "每个应用拥有独立的用户库与配置空间。",
] as const;

/**
 * 登录 / 注册页左侧的宣传文案（`components/auth/auth-stage.tsx`），数字直接复用下方 `metrics`。
 * 标点只用逗号、顿号与句号，不用间隔号「·」：并列项写成顿号，定位语写成完整短语。
 */
export const signInPoster = {
  eyebrow: "自托管的多租户用户系统",
  title: "统一用户系统平台",
  accent: "守护每一次登录",
  description: "认证、授权、组织、资产与风控，由平台统一承载",
} as const;

/* ─────────────────────────── 数字 ─────────────────────────── */

export type HomeMetric = {
  value: string;
  label: string;
  hint: string;
};

export const metrics: HomeMetric[] = [
  {
    value: "1000+",
    label: "已注册接口",
    hint: "管理端与接入端合计，OpenAPI 由运行中的路由树实时生成",
  },
  {
    value: "16",
    label: "内置支付渠道",
    hint: "覆盖内部钱包、Stripe、支付宝、微信等，渠道能力由服务端自描述",
  },
  {
    value: "9",
    label: "邮件服务商",
    hint: "SMTP 直连与八家 REST 服务商，优先采用官方 SDK",
  },
  {
    value: "6",
    label: "社交登录渠道",
    hint: "QQ / 微信 / GitHub / Google / Microsoft / 微博",
  },
];

/* ─────────────────────────── 能力域 ─────────────────────────── */

/** 能力域右栏示意面板的键，对应 `domain-panels.tsx` 里的组件 */
export type HomeDomainPanel = "identity" | "organization" | "commerce" | "risk";

export type HomeDomain = {
  key: HomeDomainPanel;
  label: string;
  /** 一句结论 */
  title: string;
  tags: string[];
};

export const domainsSection = {
  eyebrow: "能力",
  title: "四个能力域，一套后端",
} as const;

export const domains: HomeDomain[] = [
  {
    key: "identity",
    label: "认证与账号",
    title: "密码、短信、第三方与通行密钥，登录方式逐应用配置。",
    tags: ["多因子认证", "通行密钥", "会话与设备", "动态验证码"],
  },
  {
    key: "organization",
    label: "组织与权限",
    title: "平台、应用、组织三种作用域，共用一个策略引擎。",
    tags: ["部门树", "组织角色", "审批链", "临时权限"],
  },
  {
    key: "commerce",
    label: "资产与交易",
    title: "积分、钱包、订单与会员，记录在同一套账本。",
    tags: ["16 个支付渠道", "退款反向记账", "会员功能标识", "10 种语言凭证"],
  },
  {
    key: "risk",
    label: "风控与治理",
    title: "规则在控制台编辑，先以草稿回放真实流量再发布。",
    tags: ["WAF", "设备指纹", "地理风控", "封禁与申诉"],
  },
];

/** 四块示意面板的样例数据，只用于示意画面 */
export const domainPanels = {
  identity: {
    title: "登录方式",
    methods: [
      { name: "密码", on: true },
      { name: "短信验证码", on: true },
      { name: "微信", on: true },
      { name: "GitHub", on: false },
      { name: "通行密钥", on: true },
    ],
    sessionsTitle: "在线设备",
    sessions: [
      { device: "iPhone 17 Pro", place: "武汉", current: true },
      { device: "Windows · Chrome", place: "上海", current: false },
    ],
  },
  organization: {
    title: "部门",
    tree: [
      { name: "总部", depth: 0 },
      { name: "研发中心", depth: 1 },
      { name: "客户端组", depth: 2 },
      { name: "平台组", depth: 2 },
      { name: "运营中心", depth: 1 },
    ],
    policyTitle: "策略判定",
    legend: { allow: "放行", deny: "显式拒绝", none: "未命中" },
  },
  commerce: {
    title: "近 8 日资金流水",
    ledger: [42, 58, -18, 74, 66, -26, 88, 71],
    entriesTitle: "流水",
    entries: [
      { text: "订单支付", amount: "+¥128.00", out: false },
      { text: "订单退款", amount: "-¥30.00", out: true },
      { text: "签到积分", amount: "+200", out: false },
    ],
  },
  risk: {
    title: "规则命中",
    hits: [12, 19, 14, 31, 26, 48, 39, 62, 51, 44, 57, 49],
    rulesTitle: "规则",
    rules: [
      { name: "异地登录", hits: "1,204", action: "复核" },
      { name: "注册频率", hits: "862", action: "拦截" },
      { name: "高危 IP", hits: "417", action: "拦截" },
    ],
  },
} as const;

/* ─────────────────────────── 能力全景（开发者页） ─────────────────────────── */

export type HomeCapability = {
  /** 逐项各配一个图标：六项共用分组图标等于没有图标，只是把同一个形状重复六遍 */
  icon: LucideIcon;
  title: string;
  description: string;
};

export type HomeCapabilityGroup = {
  key: string;
  label: string;
  icon: LucideIcon;
  summary: string;
  items: HomeCapability[];
};

export const capabilityGroups: HomeCapabilityGroup[] = [
  {
    key: "identity",
    label: "认证与账号",
    icon: Fingerprint,
    summary: "覆盖账号生命周期内的全部环节，从首次注册到多设备登录。",
    items: [
      { icon: LogIn, title: "三类登录入口", description: "密码、短信验证码与 OAuth2，登录与注册的可选集合独立配置" },
      { icon: KeyRound, title: "多因子与无密码", description: "TOTP、一次性恢复码与 Passkey（WebAuthn 生物认证）" },
      { icon: MonitorSmartphone, title: "会话与设备", description: "在线会话列表、强制下线、登录基线与异地提醒" },
      { icon: CircleUserRound, title: "头像服务", description: "地址永久有效，支持 EXIF 纠正、多尺寸与 blurhash 占位" },
      { icon: Gauge, title: "密码强度", description: "基于 zxcvbn 猜测次数估算，替代字符类组合规则" },
      { icon: ScanFace, title: "动态验证码", description: "支持动画 GIF、算术与音频三类，外观按应用配置" },
    ],
  },
  {
    key: "organization",
    label: "组织与权限",
    icon: Building2,
    summary: "面向企业客户的组织结构、成员归属与授权管理。",
    items: [
      { icon: Network, title: "组织与部门树", description: "部门支持拖拽调整层级，实体对外统一使用 UUID 标识" },
      { icon: Users, title: "岗位与成员", description: "成员邀请与转让，权限按部门范围限定" },
      { icon: UserCog, title: "组织角色", description: "支持继承内置角色，也可仅覆盖其中单项" },
      { icon: ListChecks, title: "审批链", description: "审批场景与节点由服务端目录下发" },
      { icon: LayoutTemplate, title: "权限模板与协作组", description: "配置一次，批量套用至成员" },
      { icon: ScrollText, title: "操作日志", description: "组织内变更全量留痕，支持导出 Excel" },
    ],
  },
  {
    key: "commerce",
    label: "资产与交易",
    icon: Coins,
    summary: "用户持有的积分、余额与权益，以及全部变更记录。",
    items: [
      { icon: Trophy, title: "积分与等级", description: "自动签到、经验曲线与排行榜" },
      { icon: Wallet, title: "钱包与流水", description: "余额、消费与管理员调账，每笔流水记录方向与事由" },
      { icon: CreditCard, title: "支付渠道", description: "16 个内置渠道，含内部钱包、聚合支付与加密货币" },
      { icon: ReceiptText, title: "订单与退款", description: "退款作为反向资金流单独记录，并参与实收净额计算" },
      { icon: BadgeCheck, title: "会员与功能标识", description: "套餐关联功能标识，服务端可按标识粒度校验权益" },
      { icon: FileText, title: "凭证 PDF", description: "支持 10 种语言排版，可下载或直接寄送至用户邮箱" },
    ],
  },
  {
    key: "operations",
    label: "运营与内容",
    icon: Megaphone,
    summary: "无需发版即可调整的运营配置与内容投放。",
    items: [
      { icon: Images, title: "Banner", description: "按展示位分组并支持拖拽排序，直接呈现当前投放状态" },
      { icon: Megaphone, title: "公告", description: "应用公告支持富文本并在写入时净化，平台公告直达控制台" },
      { icon: Rocket, title: "版本发布", description: "多渠道灰度与强制更新检查" },
      { icon: LifeBuoy, title: "工单中心", description: "分类、处理组、SLA 与快捷回复，可见范围由服务端推导" },
      { icon: Send, title: "通知出口", description: "渠道、事件订阅、模板与投递记录，渠道字段由服务端元数据驱动" },
      { icon: Bell, title: "实时推送", description: "站内信与 WebSocket 推送，未读角标由服务端事件驱动" },
    ],
  },
  {
    key: "security",
    label: "安全与治理",
    icon: Siren,
    summary: "覆盖事前拦截、事中记录与事后处置的完整链路。",
    items: [
      { icon: ShieldCheck, title: "WAF", description: "Coraza v3 与 OWASP CRS v4 规则集，拦截日志逐条可查" },
      { icon: Globe, title: "真实客户端 IP", description: "基于受信代理网段与转发链判定，限流、封禁与审计均以此为准" },
      { icon: Ban, title: "封禁与申诉", description: "支持 IP、地域与账号三类封禁，记录起止时间与操作人，可撤销" },
      { icon: MapPin, title: "地理风控", description: "地理围栏、热力图与轨迹回放，内网地址统一归并处理" },
      { icon: FileSearch, title: "审计", description: "登录、会话与管理动作全量留痕" },
      { icon: Gavel, title: "平台治理", description: "六档治理状态与七项限制，每项均有明确执行点" },
    ],
  },
  {
    key: "developer",
    label: "开发者",
    icon: Terminal,
    summary: "接入、调试与排障所需的工具、客户端与文档。",
    items: [
      { icon: FileJson, title: "OpenAPI", description: "由运行中的路由树实时生成，可在开发者门户中直接调试" },
      { icon: Package, title: "官方客户端", description: "Kotlin/JVM 实现，Android 与服务端共用同一产物" },
      { icon: Braces, title: "远程函数", description: "服务端 JavaScript 沙箱、版本管理与调用密钥" },
      { icon: Workflow, title: "工作流", description: "可视化编排，基于 Temporal 引擎" },
      { icon: Route, title: "出海代理网关", description: "按域名后缀路由，支持六种协议端点，出网调用共用同一张路由表" },
      { icon: ListTree, title: "路由清单", description: "支持导出为表格、树形、Markdown、CSV 与 JSON，无需连接数据库" },
    ],
  },
];

/* ─────────────────────────── 架构（开发者页） ─────────────────────────── */

export type HomeArchLayer = {
  name: string;
  role: string;
  stack: string;
};

export const archLayers: HomeArchLayer[] = [
  {
    name: "接入网关",
    role: "接入方对接的唯一命名空间，安全等级在此层完成解包",
    stack: "/api/v1/apps/{appKey}/* · WAF · 限流 · 重放防护",
  },
  {
    name: "传输层",
    role: "路由、参数绑定与响应封装，OpenAPI 规范由此层生成",
    stack: "Gin · DTO · pkg/response",
  },
  {
    name: "业务层",
    role: "业务判定的统一归属层，权限与作用域校验均下沉至此",
    stack: "认证 · 授权 · 组织 · 资产 · 风控 · 内容 · 远程函数",
  },
  {
    name: "数据层",
    role: "数据读写与缓存，新增查询由 sqlc 依据迁移文件生成类型安全代码",
    stack: "PostgreSQL + PostGIS · Redis · pgx/v5 · sqlc",
  },
  {
    name: "基础设施",
    role: "跨进程事件、长流程编排与可观测性",
    stack: "NATS JetStream · Temporal · GeoIP2 · OpenTelemetry",
  },
];

/* ─────────────────────────── 接入 ─────────────────────────── */

export const integrationSection = {
  eyebrow: "接入",
  title: "单一命名空间，三档安全等级",
  description: "三档共用同一批路径与 JSON 结构，每一档都叠加在上一档之上。",
  docs: { label: "完整接入文档", href: "/developers" },
  api: { label: "浏览全部接口", href: "/developers/api" },
} as const;

export type HomeSecurityLevel = {
  key: string;
  label: string;
  tagline: string;
  description: string;
  requirement: string;
  code: string;
};

export const securityLevels: HomeSecurityLevel[] = [
  {
    key: "standard",
    label: "standard",
    tagline: "默认档",
    description:
      "仅需 HTTPS 与 JSON。不涉及密钥交换与握手流程，客户端无需引入密码学依赖，适用于功能联调阶段。",
    requirement: "客户端无需额外处理",
    code: `curl -X POST https://your-host/api/v1/apps/\${APP_KEY}/auth/login \\
  -H 'Content-Type: application/json' \\
  -d '{"method":"password","identifier":"demo","password":"******"}'

# → { "code": 0, "data": { "accessToken": "…", "user": { … } } }`,
  },
  {
    key: "signed",
    label: "signed",
    tagline: "验证调用方身份",
    description:
      "在标准档基础上增加 HMAC-SHA256 请求签名，用于验证调用方持有 appSecret。签名 v2 覆盖 query string，避免请求参数在传输过程中被篡改。",
    requirement: "客户端需拼接 canonical 串并计算一次签名",
    code: `val canonical = listOf(method, path, query, timestamp, nonce, sha256(body))
  .joinToString("\\n")
val signature = hmacSha256(appSecret, canonical).toHex()

request.header("X-Aegis-Timestamp", timestamp)
request.header("X-Aegis-Nonce", nonce)
request.header("X-Aegis-Signature", "v2=\${signature}")`,
  },
  {
    key: "sealed",
    label: "sealed",
    tagline: "请求体端到端加密",
    description:
      "在签名档基础上叠加端到端加密载荷。AEAD 保证密文完整性，签名证明调用方身份，二者共同生效，因此 sealed 是 signed 的叠加而非替代。",
    requirement: "客户端需先完成签名，再加密载荷",
    code: `// 有请求体：密文走 body
POST /api/v1/apps/{appKey}/me/profile
{ "payload": "<base64 ciphertext>" }

// 无请求体：密文走 query，GET 不能带 body
GET /api/v1/apps/{appKey}/me?_payload=<base64 ciphertext>

// 上传：整个 multipart 体加密
X-Aegis-Plain-Content-Type: multipart/form-data; boundary=…`,
  },
];

/* ─────────────────────────── 常见问题（开发者页） ─────────────────────────── */

export type HomeFaq = {
  question: string;
  answer: string;
};

export const faqs: HomeFaq[] = [
  {
    question: "每接入一个应用是否需要单独部署？",
    answer:
      "不需要。单套部署可承载任意数量的应用，每个应用拥有独立的用户库、认证策略与配置空间。隔离边界由请求路径中的 appKey 确定，与部署边界无关，因此新增应用是一次控制台操作，而非运维动作。",
  },
  {
    question: "如何选择接入的安全等级？",
    answer:
      "建议先使用 standard 完成功能联调，该档仅要求 HTTPS 与 JSON。当服务端需要验证请求来自持有 appSecret 的调用方时，升级至 signed。当请求体不允许以明文出现在传输链路中时，升级至 sealed。三档共用同一批路径与同一份 JSON 结构，升级仅需替换传输层适配器，业务代码无需改动。",
  },
  {
    question: "已上线的旧系统能否迁移接入？",
    answer:
      "支持。既可连接旧 MySQL 实例执行单条或批量同步，也可直接导入 mysqldump 文件，无需额外部署 MySQL 实例。旧版明文认证命名空间由各应用独立开关控制，历史客户端可继续运行，新客户端使用新协议，无需一次性切换。",
  },
  {
    question: "部署需要准备哪些中间件？",
    answer:
      "必需组件为 PostgreSQL（含 PostGIS 扩展）、Redis 与 NATS。Temporal 仅在使用工作流能力时需要。对象存储、邮件服务商与支付渠道均按需在控制台配置，未配置则不启用。",
  },
  {
    question: "配置项应归属应用级还是平台级？",
    answer:
      "配置仅有两档作用域，且各有唯一归属：随应用不同而变化的归应用级，对所有应用一致的归平台级。同一配置项不会同时提供两个入口，以确保生效来源明确。",
  },
  {
    question: "是否必须部署本管理控制台？",
    answer:
      "非必须。控制台是该套 API 的客户端之一，全部管理能力均有对应接口，OpenAPI 规范由服务端实时生成。可仅部署后端服务，并将管理界面集成至现有运营系统。",
  },
];

/* ─────────────────────────── 赞助商 ─────────────────────────── */

export type HomeSponsor = {
  /** 品牌标识键，取值受 brand-logos.generated.ts 约束，拼错过不了类型检查 */
  slug: BrandLogoSlug;
  name: string;
  /** 领域分类。这一排跨云资源、模型与开发工具，只写它是什么，不写夸词 */
  category: string;
  /** 已内置官方适配的，写清它在 Aegis 里承担什么；其余不写，不硬编故事 */
  role?: string;
  href: string;
};

/**
 * 排列顺序即收尾处标识墙的换行顺序，按**字标宽度**穿插：
 * Cloudflare 的字标有 10 个字高宽，Kimi 只有 2.7，同宽的排在一起会让
 * 某一行明显比相邻行长，居中换行后两侧参差不齐。
 */
export const sponsors: HomeSponsor[] = [
  {
    slug: "zeabur",
    name: "Zeabur",
    category: "应用托管",
    role: "部署平台，同时提供内置的 REST 邮件出口",
    href: "https://zeabur.com",
  },
  {
    slug: "huggingface",
    name: "Hugging Face",
    category: "模型社区",
    href: "https://huggingface.co",
  },
  {
    slug: "anthropic",
    name: "Anthropic",
    category: "大模型",
    href: "https://www.anthropic.com",
  },
  {
    slug: "tencentcloud",
    name: "腾讯云",
    category: "云计算",
    role: "COS 对象存储与 SES 邮件出口",
    href: "https://cloud.tencent.com",
  },
  {
    slug: "aws",
    name: "Amazon Web Services",
    category: "云计算",
    role: "S3 对象存储与 SES 邮件出口",
    href: "https://aws.amazon.com",
  },
  {
    slug: "gemini",
    name: "Gemini",
    category: "大模型",
    href: "https://gemini.google.com",
  },
  {
    slug: "huaweicloud",
    name: "华为云",
    category: "云计算",
    href: "https://www.huaweicloud.com",
  },
  {
    slug: "qiniu",
    name: "七牛云",
    category: "对象存储",
    role: "对象存储",
    href: "https://www.qiniu.com",
  },
  {
    slug: "alibabacloud",
    name: "阿里云",
    category: "云计算",
    role: "OSS 对象存储与邮件推送出口",
    href: "https://www.aliyun.com",
  },
  {
    slug: "openai",
    name: "OpenAI",
    category: "大模型",
    href: "https://openai.com",
  },
  {
    slug: "azure",
    name: "Microsoft Azure",
    category: "云计算",
    role: "Blob 对象存储",
    href: "https://azure.microsoft.com",
  },
  {
    slug: "qwen",
    name: "通义千问",
    category: "大模型",
    href: "https://tongyi.aliyun.com",
  },
  {
    slug: "deepseek",
    name: "DeepSeek",
    category: "大模型",
    href: "https://www.deepseek.com",
  },
  {
    slug: "nvidia",
    name: "NVIDIA",
    category: "加速计算",
    href: "https://www.nvidia.com",
  },
  {
    slug: "figma",
    name: "Figma",
    category: "设计协作",
    href: "https://www.figma.com",
  },
  {
    slug: "mistral",
    name: "Mistral AI",
    category: "大模型",
    href: "https://mistral.ai",
  },
  {
    slug: "vercel",
    name: "Vercel",
    category: "前端云平台",
    role: "管理控制台所用的 Next.js 由其维护",
    href: "https://vercel.com",
  },
  {
    slug: "github",
    name: "GitHub",
    category: "代码托管",
    role: "源码托管与 OAuth 登录渠道",
    href: "https://github.com",
  },
  {
    slug: "google",
    name: "Google",
    category: "云计算",
    role: "OAuth 登录渠道",
    href: "https://cloud.google.com",
  },
  {
    slug: "kimi",
    name: "Kimi",
    category: "大模型",
    href: "https://kimi.moonshot.cn",
  },
  {
    slug: "cloudflare",
    name: "Cloudflare",
    category: "边缘网络",
    role: "其网段清单参与真实客户端 IP 判定",
    href: "https://www.cloudflare.com",
  },
  {
    slug: "notion",
    name: "Notion",
    category: "协作文档",
    href: "https://www.notion.so",
  },
  {
    slug: "cursor",
    name: "Cursor",
    category: "AI 代码编辑器",
    href: "https://cursor.com",
  },
  {
    slug: "volcengine",
    name: "火山引擎",
    category: "云计算",
    href: "https://www.volcengine.com",
  },
];

export const sponsorsSection = {
  title: "由这些厂商提供支持",
  disclaimer: "商标与图形归各自所有者所有，出现于此不代表其对本项目的背书。",
} as const;

/* ─────────────────────────── 收尾 ─────────────────────────── */

export const closing = {
  title: "开始接入 Aegis",
  description: "全部能力均有开放接口，在控制台完成配置即可启用。",
  primary: { authed: "进入控制台", guest: "登录控制台" },
  secondary: { label: "阅读接入文档", href: "/developers" },
} as const;

/* ─────────────────────────── 页脚 ─────────────────────────── */

/** 版权声明。公开页脚与登录、注册页共用这一份，权利人变更只改这里。 */
export const copyrightNotice = "湖北省川意科技有限公司 版权所有";

export type FooterColumn = {
  title: string;
  links: { label: string; href: string; external?: boolean }[];
};

export const footerColumns: FooterColumn[] = [
  {
    title: "平台",
    links: [
      { label: "首页", href: "/" },
      { label: "控制台", href: "/overview" },
    ],
  },
  {
    title: "开发者",
    links: [
      { label: "快速接入", href: "/developers" },
      { label: "接口文档", href: "/developers/api" },
    ],
  },
  {
    title: "法律",
    links: [
      { label: "用户协议", href: "/legal/terms" },
      { label: "隐私政策", href: "/legal/privacy" },
    ],
  },
];
