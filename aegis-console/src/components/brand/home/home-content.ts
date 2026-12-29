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
 * 登录 / 注册页左上的标题与说明（`components/auth/auth-stage.tsx`）。来到这里的是要登录控制台的管理员，
 * 标题是品牌宣言，与背景的地球呼应，说明写产品名称。标点只用逗号、顿号与句号，不用间隔号「·」。
 */
export const signInPoster = {
  title: "以身份",
  accent: "连接世界",
  description: "Aegis 用户系统",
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
    summary: "注册、登录、验证身份，以及管理登录设备。",
    items: [
      { icon: LogIn, title: "四种登录方式", description: "密码、短信、第三方和卡密，登录与注册分别设置" },
      { icon: KeyRound, title: "两步验证与 Passkey", description: "动态码、恢复码和 Passkey" },
      { icon: MonitorSmartphone, title: "会话与设备", description: "查看在线设备、强制下线、限制登录设备数、异地登录提醒" },
      { icon: CircleUserRound, title: "头像服务", description: "地址不会失效，自动纠正方向并生成多种尺寸" },
      { icon: Gauge, title: "密码强度", description: "按被猜中的难易程度评分，不强制混用大小写和符号" },
      { icon: ScanFace, title: "图形验证码", description: "动画、算术、音频等形式，外观按应用设置" },
    ],
  },
  {
    key: "organization",
    label: "组织与权限",
    icon: Building2,
    summary: "管理企业客户的部门、成员和权限。",
    items: [
      { icon: Network, title: "组织与部门树", description: "拖拽调整部门层级，查看架构图" },
      { icon: Users, title: "岗位与成员", description: "邀请和转移成员，按部门限定权限范围" },
      { icon: UserCog, title: "组织角色", description: "可以继承内置角色，也可以只改其中一项" },
      { icon: ListChecks, title: "审批链", description: "为不同事项设置审批人和审批顺序" },
      { icon: LayoutTemplate, title: "权限模板与协作组", description: "设置一次，批量应用到成员" },
      { icon: ScrollText, title: "操作日志", description: "记录组织内的变更，可以导出 Excel" },
    ],
  },
  {
    key: "commerce",
    label: "资产与交易",
    icon: Coins,
    summary: "管理用户的积分、余额和会员，每次变动都有记录。",
    items: [
      { icon: Trophy, title: "积分与等级", description: "签到、经验、等级和排行榜" },
      { icon: Wallet, title: "钱包与流水", description: "充值、消费和人工调账，每笔都写明原因" },
      { icon: CreditCard, title: "支付渠道", description: "支付宝、微信支付、Stripe、PayPal 等 17 个渠道" },
      { icon: ReceiptText, title: "订单与退款", description: "退款单独记录，实收金额会扣除退款" },
      { icon: BadgeCheck, title: "会员与功能标识", description: "套餐包含哪些功能由你设置，服务端可以按功能校验" },
      { icon: FileText, title: "凭证 PDF", description: "支持 10 种语言，可以下载或发到用户邮箱" },
    ],
  },
  {
    key: "operations",
    label: "运营与内容",
    icon: Megaphone,
    summary: "在控制台修改内容和活动，客户端不用发版。",
    items: [
      { icon: Images, title: "Banner", description: "按展示位分组，拖拽排序，定时上下线" },
      { icon: Megaphone, title: "公告", description: "应用公告发给用户，平台公告发给管理员" },
      { icon: Rocket, title: "版本发布", description: "多渠道、灰度发布和强制更新" },
      { icon: LifeBuoy, title: "意见反馈", description: "处理用户反馈、内部工单、新功能提议和短号申请" },
      { icon: Send, title: "通知出口", description: "选择哪些事件通知到哪些渠道，查看发送记录" },
      { icon: Bell, title: "实时推送", description: "站内信和未读数通过 WebSocket 实时更新" },
    ],
  },
  {
    key: "security",
    label: "安全与治理",
    icon: Siren,
    summary: "拦截恶意请求，记录操作，处理违规账号和应用。",
    items: [
      { icon: ShieldCheck, title: "WAF", description: "使用 Coraza 和 OWASP CRS 规则，每次拦截都能查到" },
      { icon: Globe, title: "真实客户端 IP", description: "经过代理和 CDN 也能识别用户的真实地址" },
      { icon: Ban, title: "封禁与申诉", description: "按 IP、地区或账号封禁，可以撤销，用户可以申诉" },
      { icon: MapPin, title: "地理风控", description: "按区域设置访问规则，查看登录位置和轨迹" },
      { icon: FileSearch, title: "审计", description: "记录登录、会话和管理操作" },
      { icon: Gavel, title: "平台治理", description: "限制、冻结或封禁违规应用，管理员可以申诉" },
    ],
  },
  {
    key: "developer",
    label: "开发者",
    icon: Terminal,
    summary: "接入和调试要用的文档、SDK 和工具。",
    items: [
      { icon: FileJson, title: "OpenAPI", description: "接口文档随服务更新，可以在页面里直接调试" },
      { icon: Package, title: "官方客户端", description: "支持 Kotlin 和 Java，Android 与服务端用同一个包" },
      { icon: Braces, title: "远程函数", description: "用 JavaScript 编写自己的接口，支持试跑和回滚" },
      { icon: Route, title: "出海代理网关", description: "按域名决定直连还是走代理" },
      { icon: ListTree, title: "路由清单", description: "用命令行导出全部接口，支持 Markdown、CSV 和 JSON" },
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
    role: "用户端接口的统一入口，在这里验证签名、解密请求",
    stack: "/api/v1/apps/{appKey}/*、WAF、限流、防重放",
  },
  {
    name: "传输层",
    role: "匹配路径、读取参数、统一返回格式，接口文档由这一层生成",
    stack: "Gin、OpenAPI",
  },
  {
    name: "业务层",
    role: "处理业务规则，检查权限和应用范围",
    stack: "认证、授权、组织、资产、风控、内容、远程函数",
  },
  {
    name: "数据层",
    role: "读写数据库和缓存",
    stack: "PostgreSQL、Redis",
  },
  {
    name: "基础设施",
    role: "传递事件、执行长流程、收集日志和链路数据",
    stack: "NATS JetStream、OpenTelemetry",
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
    question: "每接入一个应用，都要单独部署吗？",
    answer:
      "不用。一套部署可以接入多个应用，在控制台新建即可。每个应用有自己的用户、登录设置和 App Key，互不影响。",
  },
  {
    question: "手机应用要不要用签名档？",
    answer:
      "不建议。签名需要 App Secret，而安装包里的内容可以被取出来。手机应用用标准档，由 HTTPS 保护传输。确实需要签名时，让请求先经过你自己的服务端。",
  },
  {
    question: "以后换安全等级，要改多少代码？",
    answer:
      "只改发请求的那一层。三档的路径、参数和返回内容都一样，登录页和业务代码不用动。换档前要先发布支持新等级的客户端，再请管理员修改设置。",
  },
  {
    question: "测试时没有收到短信，怎么办？",
    answer:
      "先看接口有没有报错。应用没有配置短信服务商时，发送接口会直接返回错误，请管理员在「验证码」页配置。返回 40023 时，要先完成图形验证码。",
  },
  {
    question: "旧系统的用户能迁过来吗？",
    answer:
      "可以。支持连接旧的 MySQL 同步用户，也支持直接导入 mysqldump 文件。旧版登录接口按应用单独开关，旧客户端可以继续使用，等都升级后再关闭。",
  },
  {
    question: "自己部署需要准备什么？",
    answer:
      "必须有 PostgreSQL（带 PostGIS 扩展）、Redis 和 NATS。对象存储、邮件和支付渠道按需在控制台配置。",
  },
  {
    question: "可以不用自带的控制台吗？",
    answer:
      "可以。控制台的功能都有对应的管理接口，你可以只部署后端，把管理功能接进自己的后台。接口说明见接口文档。",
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
      { label: "接入指南", href: "/developers" },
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
