import { Globe, Lock, Server, ShieldCheck, Smartphone, Zap, type LucideIcon } from "lucide-react";
import type { SecurityLevel } from "@/lib/api/app-auth-protocol";

/**
 * 接入指南的文案与表格数据。
 *
 * 组件只排版，字都在这里。写法：说清楚做什么、怎么做、做完怎么确认，
 * 不写比喻和口号，不用破折号。错误码与字段以 docs/app-integration.md 为准。
 */

export type GuideSection = { id: string; label: string };
export type GuidePhase = { key: string; label: string; outcome?: string; numbered: boolean; sections: GuideSection[] };

/** 目录、总览与步骤编号都从这里取，顺序即页面顺序 */
export const GUIDE_PHASES: GuidePhase[] = [
  {
    key: "prepare",
    label: "准备",
    outcome: "知道请求发到哪里、用哪一档、登录页该显示什么。",
    numbered: true,
    sections: [
      { id: "prepare", label: "准备参数" },
      { id: "levels", label: "选择安全等级" },
      { id: "config", label: "读取应用配置" }
    ]
  },
  {
    key: "signin",
    label: "跑通登录",
    outcome: "用户可以注册和登录，令牌过期后自动续上。",
    numbered: true,
    sections: [
      { id: "samples", label: "注册与登录" },
      { id: "result", label: "处理登录结果" },
      { id: "session", label: "保存和刷新令牌" }
    ]
  },
  {
    key: "launch",
    label: "接业务并上线",
    outcome: "业务接口可用，每类错误都有处理，自检通过。",
    numbered: true,
    sections: [
      { id: "reference", label: "调用业务接口" },
      { id: "errors", label: "处理错误" },
      { id: "launch", label: "自检与上线" }
    ]
  },
  {
    key: "optional",
    label: "按需接入",
    numbered: false,
    sections: [
      { id: "sdk", label: "官方 SDK" },
      { id: "membership", label: "服务端校验会员" },
      { id: "functions", label: "远程函数" },
      { id: "flows", label: "找回密码与扫码登录" }
    ]
  },
  {
    key: "about",
    label: "平台说明",
    numbered: false,
    sections: [
      { id: "capabilities", label: "能力清单" },
      { id: "architecture", label: "架构分层" },
      { id: "faq", label: "常见问题" }
    ]
  }
];

export const GUIDE_SECTIONS = GUIDE_PHASES.flatMap((phase) => phase.sections);

/** 带编号的步骤 → 序号，从 1 起 */
export const STEP_NUMBERS: Record<string, number> = Object.fromEntries(
  GUIDE_PHASES.filter((phase) => phase.numbered)
    .flatMap((phase) => phase.sections)
    .map((section, index) => [section.id, index + 1])
);

export const PARAMETERS: { name: string; what: string; where: string }[] = [
  { name: "Base URL", what: "Aegis 服务的地址。", where: "向管理员确认，默认是当前站点。" },
  { name: "App Key", what: "应用的公开标识，写在请求路径里，可以放进客户端。", where: "控制台「应用管理」，进入应用后可复制。" },
  {
    name: "App Secret",
    what: "签名用的密钥，以 sk_ 开头。只有签名档和加密档需要，只能放在你的服务端。",
    where: "控制台，应用的「接入」页「安全与密钥」。明文只显示一次。"
  }
];

export const CONSOLE_SETUP: { title: string; detail: string }[] = [
  { title: "登录和注册方式", detail: "在应用的「接入」页「认证策略」里勾选。没勾选的方式调用时返回 40370。" },
  { title: "短信登录", detail: "先在「验证码」页配好短信服务商，再把手机号加入登录标识。" },
  { title: "第三方登录", detail: "在「第三方登录」页配好渠道，再到「认证策略」勾选第三方。" },
  { title: "图形验证码", detail: "在「验证码」页选择哪些场景需要。客户端从配置接口读取结果。" }
];

export type ClientKind = { key: string; label: string; icon: LucideIcon; level: SecurityLevel; reason: string };

export const CLIENT_KINDS: ClientKind[] = [
  { key: "web", label: "网页或小程序", icon: Globe, level: "standard", reason: "代码对用户可见，存不了密钥，用标准档。" },
  { key: "app", label: "手机或桌面应用", icon: Smartphone, level: "standard", reason: "安装包可以被解开，存不了密钥，用标准档。" },
  { key: "server", label: "自己的服务端", icon: Server, level: "signed", reason: "密钥可以安全保存，建议用签名档。" }
];

export type LevelInfo = { level: SecurityLevel; title: string; icon: LucideIcon; work: string; fit: string };

export const LEVELS: LevelInfo[] = [
  {
    level: "standard",
    title: "标准",
    icon: Zap,
    work: "用 HTTPS 发送 JSON，没有别的要求。",
    fit: "网页、小程序、手机应用"
  },
  {
    level: "signed",
    title: "签名",
    icon: ShieldCheck,
    work: "每个请求多带四个请求头，其中一个是 HMAC-SHA256 签名。请求被改动或重放时会被拒绝。",
    fit: "请求从你自己的服务端发出"
  },
  {
    level: "sealed",
    title: "加密",
    icon: Lock,
    work: "先加密请求体，再对密文签名。响应也是加密的，要先解密。",
    fit: "请求内容不能以明文经过中间环节"
  }
];

export const CANONICAL = `aegis-hmac-sha256
{appKey}
{大写 HTTP 方法}
{请求路径，不含 query}
{原样 query，不含 ?，没有时留空行}
{Unix 秒级时间戳}
{随机 nonce，8 到 128 字符}
{sha256Hex(请求体原始字节)}`;

export const SEALED_AAD = `aegis-transport-v2
{appKey}
{keyId}
{大写 HTTP 方法}
{请求路径，不含 query}
{Unix 秒级时间戳}
{请求 nonce 的 base64url}`;

export const SCENARIO_NOTES: Record<string, { title: string; points: string[] }> = {
  login: {
    title: "密码登录",
    points: [
      "account 可以填用户名、邮箱、手机号等，具体看配置里的 identifiers。",
      "建议带上 deviceId 和 device。应用开启登录设备检查时，这两项必填。",
      "deviceId 要能长期不变。Android 用 ANDROID_ID，网页可以生成一个随机 ID 存在本地。"
    ]
  },
  register: {
    title: "注册",
    points: [
      "表单字段按配置里的 registrationSchema 显示，不要写死。",
      "除账号、密码和昵称外，其余字段放进 profile，只能提交标记为 mutable 的字段。",
      "autoLoginAfterRegister 为 true 时，注册成功会直接返回令牌。"
    ]
  },
  sms: {
    title: "短信登录",
    points: [
      "先调 /auth/sms/code 发验证码，再用手机号和验证码登录。",
      "purpose 填 login 的验证码只能用来登录，填 register 的只能用来注册。",
      "手机号没注册过时，应用开了短信注册就自动建号，没开就返回 40394。"
    ]
  },
  oauth: {
    title: "第三方登录",
    points: [
      "网页：取授权地址，跳转，用户同意后第三方跳回来，返回登录结果。",
      "手机应用：用第三方官方 SDK 授权，把拿到的 accessToken 交给 /auth/oauth/exchange。",
      "带 deferRegistration 时，没关联过的第三方账号不会直接建号，由用户选择快速注册或绑定已有账号。",
      "网页跳回来的那一步是明文。要求全程加密时用手机应用的方式。"
    ]
  }
};

export const LOGIN_RESULTS: { field: string; when: string; todo: string; token: boolean }[] = [
  { field: "accessToken", when: "登录成功", todo: "保存两个令牌，进入应用。", token: true },
  {
    field: "requiresSecondFactor",
    when: "账号开了两步验证",
    todo: "让用户填动态码或恢复码，连同 challengeId 提交到 /auth/2fa/verify。",
    token: false
  },
  {
    field: "deviceLimit",
    when: "登录设备数已满",
    todo: "列出设备让用户选下线哪台，提交到 /auth/device-limit/resolve。请求头带 X-Device-Limit-Challenge: 1 才会返回它。",
    token: false
  },
  {
    field: "oauthLink",
    when: "第三方账号还没关联用户",
    todo: "让用户选快速注册或绑定已有账号。凭证 10 分钟内有效，只能用一次。",
    token: false
  },
  { field: "passwordChangeRequired", when: "管理员要求改密码", todo: "已经登录，但要先带用户去改密码。", token: true },
  {
    field: "accountDeletion",
    when: "账号正在注销",
    todo: "提示用户账号将在什么时候注销，或注销已撤销。",
    token: true
  }
];

export const SESSION_RULES: { title: string; detail: string }[] = [
  { title: "有效期", detail: "访问令牌默认 24 小时，刷新令牌默认 30 天，每次刷新重新计算。以返回的 expiresAt 和 refreshExpiresAt 为准。" },
  { title: "两个令牌一起换", detail: "每次刷新都会换新的刷新令牌，旧的随即作废。拿到后马上把两个都存下来。" },
  { title: "同时只刷新一次", detail: "多个请求一起过期时，共用同一次刷新的结果。" },
  { title: "存放位置", detail: "Android 用加密存储，iOS 用 Keychain。网页建议由服务端写进 httpOnly Cookie。" },
  { title: "什么时候回登录页", detail: "刷新返回 40102 到 40105、40130、40131 时，清掉令牌回登录页。断网和 50320 保留令牌，稍后再试。" }
];

export const ENDPOINT_GROUPS: { label: string; items: { method: string; path: string; note: string }[] }[] = [
  {
    label: "用户与账号安全",
    items: [
      { method: "GET", path: "/me", note: "当前用户" },
      { method: "PUT", path: "/me/profile", note: "修改资料" },
      { method: "POST", path: "/me/avatar", note: "上传头像" },
      { method: "GET", path: "/me/sessions", note: "在线设备列表" },
      { method: "POST", path: "/auth/password/change", note: "修改密码" }
    ]
  },
  {
    label: "签到与积分",
    items: [
      { method: "POST", path: "/signin", note: "签到" },
      { method: "GET", path: "/points/overview", note: "积分与经验" },
      { method: "GET", path: "/points/store", note: "积分商城" },
      { method: "GET", path: "/leaderboard/summary", note: "排行榜概览" }
    ]
  },
  {
    label: "会员与支付",
    items: [
      { method: "GET", path: "/vip/status", note: "会员状态" },
      { method: "GET", path: "/vip/plans", note: "会员套餐" },
      { method: "GET", path: "/pay/methods", note: "可用的付款方式" },
      { method: "POST", path: "/pay/orders", note: "下单" },
      { method: "GET", path: "/wallet", note: "钱包余额" }
    ]
  },
  {
    label: "消息、反馈与文件",
    items: [
      { method: "GET", path: "/notifications", note: "站内信" },
      { method: "POST", path: "/feedback", note: "提交意见反馈" },
      { method: "POST", path: "/storage/upload", note: "上传文件" }
    ]
  },
  {
    label: "不用登录",
    items: [
      { method: "GET", path: "/banners", note: "轮播图" },
      { method: "GET", path: "/notices", note: "应用公告" },
      { method: "GET", path: "/releases/check", note: "检查新版本" }
    ]
  }
];

export type ErrorGroup = {
  key: string;
  label: string;
  summary: string;
  rows: { code: string; meaning: string; fix: string }[];
};

/** 按「该怎么办」分组。同一个 HTTP 状态码下可能有好几种处理方式，按状态码分没有用 */
export const ERROR_GROUPS: ErrorGroup[] = [
  {
    key: "message",
    label: "提示用户",
    summary: "把 message 直接显示给用户。",
    rows: [
      { code: "40101", meaning: "账号或密码错误", fix: "显示提示。连续输错会被临时锁定。" },
      { code: "40015 / 40023", meaning: "需要图形验证码", fix: "调 /captcha 取图，带上答案重发。配置里没要求时也可能出现，因为风控会临时加验。" },
      { code: "40016", meaning: "图形验证码不正确", fix: "每张图只能用一次，重新取一张。" },
      { code: "42923 / 42924", meaning: "登录失败过多，账号或网络被临时锁定", fix: "显示提示，里面有剩余时长。锁定期间不要重试。" },
      { code: "40301 / 40302", meaning: "账号被封禁或暂时封禁", fix: "显示提示。" },
      { code: "40393", meaning: "第三方账号没绑定用户，渠道也没开自动注册", fix: "让用户先用已有账号登录，再绑定。" },
      { code: "40394", meaning: "手机号没注册，应用也没开短信注册", fix: "换一种登录方式，或让管理员开启短信注册。" },
      { code: "40963", meaning: "用户名已被使用", fix: "换一个，或使用 /me/account-setup 返回的 suggestions。" },
      { code: "40964 / 40967", meaning: "用户名已设置过，或密码已设置过", fix: "用户名只能自己设一次。改密码用 /auth/password/change。" },
      { code: "40997", meaning: "登录设备数已满", fix: "让用户先在其他设备上退出。" }
    ]
  },
  {
    key: "session",
    label: "处理登录状态",
    summary: "刷新令牌，或回到登录页。",
    rows: [
      { code: "40100", meaning: "没带访问令牌，或访问令牌已失效", fix: "刷新一次再重发。没有刷新令牌就回登录页。" },
      { code: "40102 到 40105", meaning: "刷新令牌不能用了", fix: "清掉本地令牌，回登录页。" },
      { code: "40130 / 40131", meaning: "被其他设备挤下线，或设备被移除", fix: "不要刷新。清掉令牌，提示后回登录页。" },
      { code: "40372", meaning: "令牌属于另一个应用", fix: "用当前应用登录得到的令牌。" },
      { code: "50320", meaning: "登录服务暂时不可用", fix: "保留令牌，稍后重试。" }
    ]
  },
  {
    key: "request",
    label: "修改请求",
    summary: "请求还没进到业务就被拒绝了，和账号密码无关。检查签名、加密和时间。",
    rows: [
      { code: "40071", meaning: "时间戳过期", fix: "用配置里的 serverTime 校准。允许的偏差是 5 分钟。" },
      { code: "40072", meaning: "nonce 格式不对", fix: "签名档 8 到 128 个字符。加密档必须是 24 字节的 base64url。" },
      { code: "40970", meaning: "nonce 用过了", fix: "每个请求生成一个新的，重试时也要换。" },
      { code: "40174 / 40175", meaning: "签名格式不对，或签名对不上", fix: "核对字段顺序和换行，确认 App Secret 是最新的。" },
      { code: "40176", meaning: "带 query 的请求用了旧版签名", fix: "改用 v2，在路径后面加一行原样 query。" },
      { code: "40074", meaning: "加密公钥已更换", fix: "重新读取配置，用新的 activeKeyId，只重试一次。" },
      { code: "40077", meaning: "密文校验失败", fix: "检查 AAD 的七行、HKDF 的盐，以及请求头和 AAD 是否用了同一个时间戳。" },
      { code: "40078", meaning: "请求内容无效或过大", fix: "GET 和 DELETE 要把密文放进 _payload 参数，没有参数时也要带。" },
      { code: "40084", meaning: "请求头里的 App Key 和路径不一致", fix: "去掉请求头，或改成一样的。" },
      { code: "42670", meaning: "应用要求加密", fix: "应用用的是加密档，不能发明文。" }
    ]
  },
  {
    key: "setup",
    label: "检查应用设置",
    summary: "多半要请管理员在控制台调整。",
    rows: [
      { code: "40470", meaning: "应用不存在或已停用", fix: "核对 App Key 和应用状态。" },
      { code: "40370", meaning: "没有开启这种登录方式", fix: "在「认证策略」里勾选。" },
      { code: "40391", meaning: "这个第三方渠道只能绑定，不能登录", fix: "在渠道设置里打开「允许登录」。" },
      { code: "40024 / 40026", meaning: "应用要求设备标识或设备名，请求没带", fix: "请求体加上 deviceId 和 device。" },
      { code: "50372", meaning: "还没有签发 App Secret", fix: "在「安全与密钥」里轮换一次。" }
    ]
  }
];

export const SELFTEST_STEPS = ["读取配置", "检查密钥", "检查加密公钥", "发一次登录请求", "发一次 GET 请求", "检查注册开关"];

export const LAUNCH_CHECKLIST: { title: string; detail: string; levels?: SecurityLevel[] }[] = [
  { title: "登录结果的每个分支都试过", detail: "至少用一个开了两步验证的账号登录一次。" },
  { title: "令牌过期后能自动续上", detail: "手动把访问令牌改错，再发一个请求，应当刷新后成功。" },
  { title: "被挤下线时能回到登录页", detail: "在「在线设备」里移除当前设备，再发一个请求。" },
  { title: "登录方式和注册字段来自配置", detail: "管理员改了设置，客户端不用发版就会变。" },
  { title: "设备标识稳定", detail: "重启应用后不变，也不是全零这类占位值。" },
  { title: "App Secret 只在服务端", detail: "检查安装包、前端代码和代码仓库，里面都不能有它。", levels: ["signed", "sealed"] },
  { title: "时间已经校准", detail: "把设备时间调慢 10 分钟，登录仍然成功。", levels: ["signed", "sealed"] },
  { title: "更换公钥后能恢复", detail: "管理员轮换传输密钥后，客户端重新读取配置并重试一次。", levels: ["sealed"] }
];

export const EXTRA_FLOWS: { title: string; intro: string; steps: { path: string; text: string }[]; note: string }[] = [
  {
    title: "找回密码",
    intro: "要验证哪几项由服务端决定，在返回的 requirements 里。全部通过后才能设新密码。",
    steps: [
      { path: "/auth/password/recovery/start", text: "提交账号，得到 flowToken 和要验证的项目。" },
      { path: "/auth/password/recovery/send", text: "向邮箱或手机发送验证码。" },
      { path: "/auth/password/recovery/verify", text: "提交验证码，动态码也在这里提交。" },
      { path: "/auth/password/recovery/complete", text: "设置新密码。" }
    ],
    note: "整个流程要在同一台设备上完成，15 分钟内有效。完成后其他设备会退出登录，用户用新密码重新登录。"
  },
  {
    title: "网页扫码登录",
    intro: "用户在手机上已经登录，扫描网页上的二维码并确认，网页就登录了。",
    steps: [
      { path: "/auth/qr/create", text: "网站服务端创建票据，把 ticketId 画成二维码。" },
      { path: "/auth/qr/scan", text: "手机扫码后提交 ticketId，得到网页那边的设备信息。" },
      { path: "/auth/qr/confirm", text: "用户在手机上确认。拒绝时调 /auth/qr/cancel。" },
      { path: "/auth/qr/poll", text: "网站服务端轮询，状态变为 confirmed 时取得登录结果。" }
    ],
    note: "票据两分钟有效。pollToken 只留在网站这边，不要放进二维码。登录结果只返回一次。"
  }
];
