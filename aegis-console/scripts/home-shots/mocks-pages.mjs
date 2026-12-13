// 各页面的示意数据（全部为虚构样例）
import { route } from "./registry.mjs";

const TODAY = new Date("2026-12-13T12:00:00+08:00");
const iso = (minutesAgo) => new Date(TODAY.getTime() - minutesAgo * 60000).toISOString();
const day = (offset) => {
  const d = new Date(TODAY.getTime() - offset * 86400000);
  return d.toISOString().slice(0, 10);
};

export const APPS = [
  { id: 10001, name: "星河阅读", appKey: "starriver", users: 128402 },
  { id: 10002, name: "轻笺笔记", appKey: "lightnote", users: 64915 },
  { id: 10003, name: "极光商城", appKey: "aurora_mall", users: 41208 },
  { id: 10004, name: "云图相册", appKey: "cloudalbum", users: 22714 },
  { id: 10005, name: "听潮音乐", appKey: "tidemusic", users: 18350 },
  { id: 10006, name: "运营后台", appKey: "ops_portal", users: 1208 },
];

route("GET", "/api/admin/apps", () =>
  APPS.map((a, i) => ({
    id: a.id,
    name: a.name,
    appKey: a.appKey,
    status: true,
    registerStatus: i !== 5,
    loginStatus: true,
    createdAt: iso(60 * 24 * (300 - i * 40)),
    updatedAt: iso(60 * (i + 2)),
  }))
);

route("GET", "/api/admin/notifications/unread-count", { unread: 3 });
route("GET", "/api/admin/system/banners/active", []);

route("GET", "/api/admin/profile", {
  account: {
    id: 1,
    account: "admin",
    displayName: "管理员",
    email: "admin@example.com",
    avatar: "",
    status: "active",
    authSource: "password",
    isSuperAdmin: true,
    createdAt: iso(60 * 24 * 400),
  },
  assignments: [],
});

/* ── 概览 ── */

const LOGINS = [9120, 9840, 10210, 9630, 11480, 12950, 12210, 13390, 14120, 13760, 15230, 16480, 17120, 18204];
route("GET", "/api/admin/dashboard", {
  pendingInvitations: 2,
  pendingRoleApps: 1,
  recentAuditLogs: [
    { action: "app.policy.update", detail: "更新「星河阅读」认证策略", ip: "10.0.8.21", createdAt: iso(4) },
    { action: "risk.rule.publish", detail: "发布风控规则「异地登录复核」", ip: "10.0.8.21", createdAt: iso(26) },
    { action: "commerce.refund.approve", detail: "通过退款单 RF20261213008", ip: "10.0.8.21", createdAt: iso(58) },
    { action: "org.member.invite", detail: "邀请成员加入「研发中心」", ip: "10.0.8.21", createdAt: iso(132) },
  ],
  alerts: [],
  stats: { totalApps: 6, totalUsers: 276797, todayLogins: 18204, activeSessions: 12 },
  trend: LOGINS.map((logins, i) => ({
    date: day(13 - i),
    logins,
    registrations: Math.round(logins * 0.062),
    activeUsers: Math.round(logins * 0.71),
  })),
  topApps: APPS.slice(0, 5).map((a, i) => ({
    id: a.id,
    name: a.name,
    appKey: a.appKey,
    status: true,
    users: a.users,
    logins: [48210, 26930, 17420, 9860, 7310][i],
    registrations: [2920, 1610, 1180, 530, 420][i],
  })),
});

const attentionItem = (id, title, subtitle, minutesAgo, app = APPS[0], urgent = false) => ({
  id: String(id),
  appid: app.id,
  appKey: app.appKey,
  appName: app.name,
  title,
  subtitle,
  at: iso(minutesAgo),
  urgent,
});

route("GET", "/api/admin/dashboard/attention", {
  generatedAt: iso(0),
  alerts: [
    { type: "firewall_block", count: 312 },
    { type: "login_failed", count: 86 },
  ],
  queues: [
    {
      key: "ticket_open",
      group: "desk",
      count: 7,
      urgent: 1,
      oldestAt: iso(300),
      apps: [{ appid: APPS[0].id, appKey: APPS[0].appKey, name: APPS[0].name, count: 5, urgent: 1 }],
      items: [
        attentionItem(1201, "支付成功但会员未生效", "工单 · 支付", 300, APPS[0], true),
        attentionItem(1203, "换手机后无法登录", "工单 · 账号", 95, APPS[1]),
      ],
    },
    {
      key: "order_review",
      group: "trade",
      count: 3,
      urgent: 0,
      oldestAt: iso(180),
      apps: [{ appid: APPS[2].id, appKey: APPS[2].appKey, name: APPS[2].name, count: 3, urgent: 0 }],
      items: [attentionItem("OD20261213044", "订单待复核", "¥ 268.00", 180, APPS[2])],
    },
    {
      key: "risk_case",
      group: "safety",
      count: 4,
      urgent: 2,
      oldestAt: iso(45),
      apps: [{ appid: APPS[0].id, appKey: APPS[0].appKey, name: APPS[0].name, count: 4, urgent: 2 }],
      items: [attentionItem(88, "批量注册嫌疑", "同一设备 14 个账号", 45, APPS[0], true)],
    },
    {
      key: "ban_appeal",
      group: "safety",
      count: 2,
      urgent: 0,
      oldestAt: iso(720),
      apps: [{ appid: APPS[1].id, appKey: APPS[1].appKey, name: APPS[1].name, count: 2, urgent: 0 }],
      items: [attentionItem(31, "封禁申诉", "账号 · 误封", 720, APPS[1])],
    },
  ],
});

route("GET", "/api/admin/system/online/stats", {
  onlineUsers: 6931,
  onlineConnections: 8420,
  onlineApps: 6,
  refreshedAt: iso(0),
});

/* ── 认证与会话 ── */

route("GET", /^\/api\/admin\/apps\/[^/]+\/policy$/, {
  loginCheckDevice: true,
  loginCheckUser: true,
  loginCheckIp: false,
  loginCheckDeviceTimeOut: 86400,
  multiDeviceLogin: true,
  multiDeviceLimit: 3,
  registerCheckIp: true,
});
route("GET", /^\/api\/admin\/apps\/[^/]+\/device-limit\/policy$/, {
  configured: true,
  policy: {
    enabled: true,
    maxDevices: 3,
    classLimits: { mobile: 2, desktop: 1, web: 1 },
    overflow: "kick_oldest",
    askFallback: "kick_oldest",
    sameDevice: "replace",
    tiers: [{ id: "vip", name: "会员", audience: "vip", maxDevices: 5, classLimits: null }],
    newDevice: { enabled: true, windowDays: 7, maxNew: 2 },
    notifyKicked: true,
    rejectMessage: "",
  },
});

/* ── 组织 ── */

const ORG_ID = "7f3c2a10-0000-4000-8000-000000000001";
const org = (id, name, code, kind, depth, parentId, members, depts, apps, children) => ({
  id,
  parentId,
  depth,
  name,
  code,
  kind,
  description: "",
  logoURL: "",
  status: "active",
  ownerId: 1,
  ownerName: "管理员",
  ownerAccount: "admin",
  contact: { name: "", email: "", phone: "" },
  industry: "互联网",
  region: "湖北 武汉",
  quota: { memberLimit: 500, deptLimit: 100, appLimit: 20 },
  expiresAt: null,
  stats: { memberCount: members, deptCount: depts, appCount: apps, childCount: children },
  createdBy: 1,
  createdAt: iso(60 * 24 * 320),
  updatedAt: iso(60 * 5),
  viewerRole: "owner",
});
const ORGS = [
  org(ORG_ID, "远航科技", "voyage", "company", 0, undefined, 186, 12, 6, 2),
  org("7f3c2a10-0000-4000-8000-000000000002", "星河工作室", "starriver", "studio", 1, ORG_ID, 42, 5, 2, 0),
  org("7f3c2a10-0000-4000-8000-000000000003", "极光电商事业部", "aurora", "division", 1, ORG_ID, 64, 7, 1, 0),
];
route("GET", "/api/admin/system/organizations", { items: ORGS, page: 1, limit: 20, total: 3, totalPages: 1 });
route("GET", "/api/admin/system/organizations/tree", [
  { ...ORGS[0], children: [{ ...ORGS[1], children: [] }, { ...ORGS[2], children: [] }] },
]);
route("GET", /^\/api\/admin\/system\/organizations\/([^/]+)$/, (_req, m) => ({
  organization: ORGS.find((o) => o.id === m[1]) ?? ORGS[0],
  access: { orgId: m[1], adminId: 1, isSuperAdmin: true, isPlatformAdmin: true, orgRole: "owner", customRoles: [], permissions: [] },
}));
const ACTIVITY = [
  ["member.join", "张晓雯 加入「研发中心 / 客户端组」", 12],
  ["dept.create", "新建部门「增长运营」", 95],
  ["app.bind", "绑定应用「听潮音乐」", 260],
  ["role.grant", "授予 李航「部门管理员」", 410],
  ["member.invite", "邀请 3 位成员加入「设计中心」", 1220],
];
route("GET", /^\/api\/admin\/system\/organizations\/[^/]+\/overview$/, {
  organization: ORGS[0],
  stats: {
    memberTotal: 186,
    memberActive: 179,
    memberSuspended: 7,
    deptTotal: 12,
    deptMaxDepth: 3,
    positionTotal: 24,
    appTotal: 6,
    pendingInvites: 2,
    unassignedMembers: 3,
    childOrgs: 2,
  },
  roleBreakdown: { owner: 1, admin: 9, member: 176 },
  topDepartments: [
    { id: "d1", name: "研发中心", fullName: "研发中心" },
    { id: "d2", name: "产品设计中心", fullName: "产品设计中心" },
    { id: "d3", name: "增长运营", fullName: "增长运营" },
    { id: "d4", name: "客户服务", fullName: "客户服务" },
  ],
  recentActivity: ACTIVITY.map(([action, summary, ago]) => ({
    orgId: ORG_ID,
    actorId: 1,
    actorName: "管理员",
    action,
    summary,
    createdAt: iso(ago),
  })),
});
const dept = (id, name, parentId, depth, leaderName, members, total, children = []) => ({
  id,
  orgId: ORG_ID,
  parentId,
  depth,
  name,
  code: id,
  kind: depth === 0 ? "department" : "team",
  description: "",
  sortOrder: 0,
  leaderId: 1,
  leaderName,
  status: "active",
  memberLimit: 0,
  memberCount: members,
  totalMemberCount: total,
  childCount: children.length,
  createdAt: iso(60 * 24 * 200),
  updatedAt: iso(60 * 24),
  children,
});
route("GET", /^\/api\/admin\/system\/organizations\/[^/]+\/departments$/, [
  dept("rd", "研发中心", undefined, 0, "陈立", 8, 74, [
    dept("rd-client", "客户端组", "rd", 1, "张晓雯", 22, 22),
    dept("rd-server", "服务端组", "rd", 1, "王朔", 26, 26),
    dept("rd-qa", "质量保障组", "rd", 1, "刘一鸣", 18, 18),
  ]),
  dept("pd", "产品设计中心", undefined, 0, "周宁", 4, 38, [
    dept("pd-product", "产品组", "pd", 1, "许嘉", 16, 16),
    dept("pd-design", "设计组", "pd", 1, "林夕", 18, 18),
  ]),
  dept("growth", "增长运营", undefined, 0, "李航", 6, 41, [
    dept("growth-content", "内容运营", "growth", 1, "赵晴", 19, 19),
    dept("growth-ads", "投放组", "growth", 1, "孙阳", 16, 16),
  ]),
  dept("cs", "客户服务", undefined, 0, "吴桐", 33, 33),
]);
route("GET", "/api/admin/system/org-invitations/count", { pending: 2 });
route("GET", "/api/admin/system/org-metadata", {
  builtinRoles: [
    { key: "owner", name: "所有者", description: "组织的全部权限", level: 100 },
    { key: "admin", name: "管理员", description: "管理成员、部门与应用", level: 80 },
    { key: "member", name: "成员", description: "查看组织信息", level: 10 },
  ],
  permissionCatalog: [],
  rolePermissions: {},
  orgKinds: [
    { value: "company", label: "公司" },
    { value: "division", label: "事业部" },
    { value: "studio", label: "工作室" },
  ],
  deptKinds: [
    { value: "department", label: "部门" },
    { value: "team", label: "小组" },
  ],
  orgStatuses: [
    { value: "active", label: "正常" },
    { value: "suspended", label: "已停用" },
  ],
  memberStatuses: [
    { value: "active", label: "在职" },
    { value: "left", label: "已离职" },
  ],
  approvalTriggers: [],
  approverTypes: [],
  deleteStrategies: [],
});

/* ── 交易 ── */

const money = (n) => n.toFixed(2);
const COMMERCE_DAYS = Array.from({ length: 30 }, (_, i) => {
  const base = 3200 + Math.sin(i / 3.2) * 900 + i * 95;
  return { offset: 29 - i, paid: base, refund: base * 0.035, walletIn: base * 0.42, walletOut: base * 0.31 };
});
const sum = (key) => COMMERCE_DAYS.reduce((s, d) => s + d[key], 0);
route("GET", /^\/api\/admin\/apps\/[^/]+\/commerce\/overview$/, {
  orders: {
    totalOrders: 6214,
    paidOrders: 5872,
    paidAmount: money(sum("paid")),
    pendingOrders: 41,
    pendingAmount: money(1986),
    refundCount: 96,
    refundedAmount: money(sum("refund")),
    netAmount: money(sum("paid") - sum("refund")),
    payerCount: 4318,
    byStatus: [
      { key: "paid", count: 5872, amount: money(sum("paid")) },
      { key: "pending", count: 41, amount: money(1986) },
      { key: "expired", count: 301, amount: money(5420) },
    ],
    byMethod: [
      { key: "alipay", count: 3180, amount: money(sum("paid") * 0.54) },
      { key: "wxpay", count: 2240, amount: money(sum("paid") * 0.38) },
      { key: "douyinpay", count: 452, amount: money(sum("paid") * 0.08) },
    ],
  },
  wallet: {
    totalIn: money(sum("walletIn")),
    totalOut: money(sum("walletOut")),
    net: money(sum("walletIn") - sum("walletOut")),
    count: 12840,
    userCount: 3906,
    balance: money(284310.4),
    byType: [],
  },
  trend: {
    bucket: "day",
    points: COMMERCE_DAYS.map((d) => {
      const date = day(d.offset);
      return {
        bucket: `${date}T00:00:00Z`,
        label: date.slice(5),
        paidAmount: money(d.paid),
        paidOrders: Math.round(d.paid / 18),
        refundedAmount: money(d.refund),
        netAmount: money(d.paid - d.refund),
        walletIn: money(d.walletIn),
        walletOut: money(d.walletOut),
      };
    }),
  },
  receipt: { locales: [], defaultLocale: "zh-CN", supportsCJK: true, fontStatus: "ok" },
});
route("POST", "/api/admin/app/payment-config/receipt/options", {
  locales: [
    { tag: "zh-CN", name: "Chinese", nativeName: "简体中文", direction: "ltr", script: "Hans", default: true, needsFont: true, available: true },
  ],
  defaultLocale: "zh-CN",
  supportsCJK: true,
  fontStatus: "ok",
});

/* ── 风控 ── */

const SCENE_NAMES = { login: "登录", register: "注册", payment: "支付", sms: "短信验证码" };
route("GET", "/api/admin/system/risk/scenes", () =>
  Object.entries(SCENE_NAMES).map(([key, name]) => ({
    key,
    name,
    timeoutMs: 80,
    failMode: "open",
    captchaSupported: true,
    defaultAction: "pass",
    enforcement: "enforce",
    listTypes: [],
    features: [],
    models: [],
    bands: [],
    policy: "",
    builtin: true,
    enabled: true,
    updatedAt: iso(600),
    updatedBy: "admin",
    ruleCount: 6,
  }))
);
const RULE_NAMES = [
  ["login_geo_jump", "login", "异地登录复核"],
  ["register_device_burst", "register", "同设备批量注册"],
  ["pay_amount_spike", "payment", "单笔金额突增"],
  ["sms_rate", "sms", "短信发送频率"],
];
route("GET", "/api/admin/system/risk/rules", () =>
  RULE_NAMES.map(([key, scene, name], i) => ({
    id: i + 1,
    scene,
    key,
    name,
    dimension: "user",
    expr: "",
    score: 60,
    mode: "enforce",
    priority: 10,
    enabled: true,
  }))
);
route("GET", "/api/admin/system/risk/cep/patterns", [
  { key: "device_multi_account", name: "一机多号", enabled: true, keyBy: "device", steps: [], withinSeconds: 3600, severity: "high", actions: [] },
  { key: "ip_register_burst", name: "同 IP 注册突增", enabled: true, keyBy: "ip", steps: [], withinSeconds: 600, severity: "medium", actions: [] },
]);
route("GET", "/api/admin/system/risk/cases/stats", {
  pending: 4,
  pendingByLevel: { critical: 1, high: 2, medium: 1, low: 0 },
  oldestPendingAt: iso(130),
  closed30d: { approve: 52, reject: 31 },
});

const RISK_SCENES = ["login", "register", "payment", "sms"];
route("GET", "/api/admin/system/risk/dashboard", () => {
  const to = TODAY;
  const series = [];
  for (let h = 23; h >= 0; h--) {
    const t = new Date(to.getTime() - h * 3600000);
    t.setMinutes(0, 0, 0);
    const wave = 1 + Math.sin((24 - h) / 3.6) * 0.35;
    series.push({ t: t.toISOString(), action: "pass", count: Math.round(5200 * wave) });
    series.push({ t: t.toISOString(), action: "review", count: Math.round(64 * wave) });
    series.push({ t: t.toISOString(), action: "captcha", count: Math.round(180 * wave) });
    series.push({ t: t.toISOString(), action: "block", count: Math.round(96 * wave + (h === 6 ? 220 : 0)) });
    series.push({ t: t.toISOString(), action: "ban", count: Math.round(9 * wave) });
  }
  const totals = {};
  for (const p of series) totals[p.action] = (totals[p.action] ?? 0) + p.count;
  const share = [0.58, 0.27, 0.09, 0.06];
  return {
    from: new Date(to.getTime() - 86400000).toISOString(),
    to: to.toISOString(),
    byAction: Object.entries(totals).map(([key, count]) => ({ key, count })),
    byScene: RISK_SCENES.flatMap((scene, i) =>
      Object.entries(totals).map(([action, count]) => ({ scene, action, count: Math.round(count * share[i]) }))
    ),
    series,
    latency: { avg: 4.2, p50: 3.1, p99: 11.8 },
    topRules: [
      { key: "login_geo_jump", count: 1284 },
      { key: "register_device_burst", count: 862 },
      { key: "pay_amount_spike", count: 341 },
      { key: "sms_rate", count: 209 },
    ],
    topIPs: [
      { key: "203.0.113.24", count: 412 },
      { key: "198.51.100.7", count: 268 },
      { key: "192.0.2.81", count: 133 },
    ],
    topCountries: [
      { key: "CN", count: 2490 },
      { key: "SG", count: 188 },
      { key: "US", count: 61 },
    ],
    alerts: [
      { key: "device_multi_account", count: 37 },
      { key: "ip_register_burst", count: 12 },
    ],
    pendingCases: 4,
  };
});
