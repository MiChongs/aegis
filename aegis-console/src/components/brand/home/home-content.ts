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
 * 首屏：两行标题、一句说明、两个入口。标题下方是控制台概览页的截图，
 * 随滚动从倾斜放平、放大铺满，画面本身就是这一屏的主角。
 * 截图里的数字是截图时灌入的示意数据，不代表任何真实部署，因此不进数字带。
 */
export const hero = {
  title: "统一用户系统平台",
  titleAccent: "承载每一个应用。",
  description: "认证、授权、组织、资产与风控，由平台统一承载。",
  primary: { authed: "进入控制台", guest: "登录控制台" },
  secondary: { label: "查看接入文档", href: "/developers" },
  shotAlt: "Aegis 控制台概览页：问候与时钟、全站指标、用户活跃趋势与待处理事项",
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

export type HomeDomain = {
  /** 同时是截图名：`public/home/{key}-light|dark.webp` */
  key: "identity" | "organization" | "commerce" | "risk";
  label: string;
  /** 一句结论 */
  title: string;
  tags: string[];
  /** 截图取自哪一页，显示在截图上方 */
  page: string;
  shotAlt: string;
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
    page: "应用 / 认证与会话",
    shotAlt: "控制台应用详情的认证与会话页：登录身份绑定、设备换绑冷却与同时登录设备",
  },
  {
    key: "organization",
    label: "组织与权限",
    title: "平台、应用、组织三种作用域，共用一个策略引擎。",
    tags: ["部门树", "组织角色", "审批链", "临时权限"],
    page: "组织与成员中心",
    shotAlt: "控制台组织与成员中心：组织切换、成员与部门统计、角色分布与最近动态",
  },
  {
    key: "commerce",
    label: "资产与交易",
    title: "积分、钱包、订单与会员，记录在同一套账本。",
    tags: ["16 个支付渠道", "退款反向记账", "会员功能标识", "10 种语言凭证"],
    page: "交易中心",
    shotAlt: "控制台交易中心概览：资金流向、订单健康与按天的交易趋势",
  },
  {
    key: "risk",
    label: "风控与治理",
    title: "规则在控制台编辑，先以草稿回放真实流量再发布。",
    tags: ["WAF", "设备指纹", "地理风控", "封禁与申诉"],
    page: "风控平台",
    shotAlt: "控制台风控平台总览：评估次数与拦截率、处置漏斗、评估趋势与处置构成",
  },
];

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
  requestLabel: "登录请求",
} as const;

export type HomeSecurityLevelKey = "standard" | "signed" | "sealed";

export type HomeSecurityLevel = {
  key: HomeSecurityLevelKey;
  label: string;
  tagline: string;
  /** 报文下方的说明：这一档在上一档之上多了什么 */
  note: string;
};

export const securityLevels: HomeSecurityLevel[] = [
  {
    key: "standard",
    label: "standard",
    tagline: "默认档",
    note: "明文 JSON 由 HTTPS 保护，客户端不做额外处理，适合功能联调。",
  },
  {
    key: "signed",
    label: "signed",
    tagline: "验证调用方身份",
    note: "新增四个请求头。HMAC-SHA256 签名覆盖方法、路径、query、时间戳、nonce 与请求体摘要。",
  },
  {
    key: "sealed",
    label: "sealed",
    tagline: "请求体端到端加密",
    note: "请求体换成 XChaCha20-Poly1305 密文，签名改为覆盖密文，响应同样加密返回。",
  },
];

/**
 * 接入一幕的示例报文：同一个登录请求在三档下的全部行。
 *
 * `from` 是这一行出现的档位，`until` 是这一行被替换掉的档位（不写表示一直保留）。
 * 字段名与取值和 `lib/integration-snippets.ts` 的接入代码一致。
 */
export type HomeRequestLine = {
  kind: "request" | "header" | "blank" | "body" | "cipher";
  text: string;
  from: HomeSecurityLevelKey;
  until?: HomeSecurityLevelKey;
};

export const integrationRequest: HomeRequestLine[] = [
  { kind: "request", text: "POST /api/v1/apps/ak_demo/auth/login", from: "standard" },
  { kind: "header", text: "Content-Type: application/json", from: "standard", until: "sealed" },
  { kind: "header", text: "Content-Type: application/octet-stream", from: "sealed" },
  { kind: "header", text: "X-Aegis-Protocol: aegis-transport-v2", from: "sealed" },
  { kind: "header", text: "X-Aegis-App-Key: ak_demo", from: "signed" },
  { kind: "header", text: "X-Aegis-Key-Id: tk_202612", from: "sealed" },
  { kind: "header", text: "X-Aegis-Client-Key: 3vQb9Lx0…Jm4w", from: "sealed" },
  { kind: "header", text: "X-Aegis-Timestamp: 1765584000", from: "signed" },
  { kind: "header", text: "X-Aegis-Nonce: n8Kd2pQw…7c", from: "signed" },
  { kind: "header", text: "X-Aegis-Signature: v2=9b1f6e0c…a4c0", from: "signed" },
  { kind: "blank", text: "", from: "standard" },
  { kind: "body", text: '{"account":"alice","password":"secret"}', from: "standard", until: "sealed" },
  { kind: "cipher", text: "hV3mQx7RkT0aYw2LcN5u…f9Qe", from: "sealed" },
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
