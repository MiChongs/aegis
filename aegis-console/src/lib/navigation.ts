import {
  AppWindow,
  BarChart3,
  BellDot,
  BrickWall,
  ShieldAlert,
  Building2,
  ClipboardList,
  CloudCog,
  Code2,
  Database,
  FileCheck2,
  FolderLock,
  GalleryHorizontalEnd,
  Gavel,
  LayoutDashboard,
  LifeBuoy,
  MailOpen,
  MessageSquareText,
  Puzzle,
  PackageCheck,
  Settings2,
  ShieldCheck,
  Smartphone,
  Users2,
  UsersRound,
  Wallet,
  Waves
} from "lucide-react";
import { appSections } from "@/lib/app-sections";
import { storageReadCodes } from "@/lib/storage-permissions";
import { storageTabs } from "@/lib/storage-tabs";

type NavIcon = typeof LayoutDashboard;

/**
 * 页内子项（三级）。
 *
 * 仅用于「Tab 状态同步到 URL」的页面（`?tab=xxx`），点击后可直达对应面板。
 * 若某页面的 Tab 仅存在于组件内部 state，则不要在此登记，否则链接不会生效。
 */
export type NavigationChild = {
  title: string;
  /** 页面 Tab 值，最终链接为 `${item.href}?tab=${tab}`；数组首项即该页默认 Tab */
  tab: string;
  /** 子项自己的权限（数组为任意一项）；缺省继承所属页面 */
  permission?: string | string[];
  superAdmin?: boolean;
};

/** 导航页面（二级） */
export type NavigationItem = {
  title: string;
  href: string;
  icon: NavIcon;
  summary: string;
  /** 需要的权限代码，数组表示任意一项（空 = 所有管理员可见） */
  permission?: string | string[];
  /** 是否要求超管 */
  superAdmin?: boolean;
  /** 页内子项，权限继承自本项 */
  children?: NavigationChild[];
  /**
   * 子项渲染在**下级路由**上，页面自身（`href`）不是其中任何一个。
   *
   * `/apps` 就是这种：它是应用列表，各个区块在 `/apps/{appKey}` 上。
   * 不声明的话，停在列表页时侧边栏会高亮「基本信息」、面包屑也会多出一截，
   * 指向一个当前根本没有打开的东西。
   */
  childrenOnSubRoute?: boolean;
};

/** 导航分组（一级） */
export type NavigationGroup = {
  key: string;
  title: string;
  /** 分组用途说明，用于折叠态提示 */
  summary: string;
  /** 左侧图标轨道上代表这个分组的图标 */
  icon: NavIcon;
  items: NavigationItem[];
};

export const navigationGroups: NavigationGroup[] = [
  {
    key: "insight",
    title: "概览",
    summary: "平台运行态势",
    icon: LayoutDashboard,
    items: [
      {
        title: "总览",
        href: "/overview",
        icon: LayoutDashboard,
        summary: "核心指标"
      },
      {
        title: "报表分析",
        href: "/reports",
        icon: BarChart3,
        summary: "数据报表与分析",
        children: [
          { title: "注册", tab: "registration" },
          { title: "登录", tab: "login" },
          { title: "留存", tab: "retention" },
          { title: "活跃", tab: "active" },
          { title: "设备", tab: "device" },
          { title: "地区", tab: "region" },
          { title: "渠道", tab: "channel" },
          { title: "支付", tab: "payment" },
          { title: "通知", tab: "notification" },
          { title: "风控", tab: "risk" },
          { title: "活动", tab: "activity" },
          { title: "漏斗", tab: "funnel" },
          { title: "导出", tab: "export" }
        ]
      }
    ]
  },
  {
    key: "product",
    title: "应用与内容",
    summary: "应用接入与内容投放",
    icon: AppWindow,
    items: [
      {
        // 应用级配置的唯一归属地。列表在 /apps，配置在 /apps/{appKey}。
        // 平台级配置在 /configuration，两边不再各有一半。
        title: "应用",
        href: "/apps",
        icon: AppWindow,
        summary: "应用列表与配置",
        // 子项直接由区块目录派生，避免「侧边栏有这一项、详情页没这个区块」的漂移。
        // 链接是不带 appKey 的 `/apps?tab=xxx`，由列表页转交给最近打开的那个应用。
        children: appSections.map((section) => ({ title: section.title, tab: section.key })),
        childrenOnSubRoute: true
      },
      {
        title: "内容",
        href: "/content",
        icon: BellDot,
        summary: "Banner 与公告",
        // 首项必须是该页默认 Tab，否则无 `?tab=` 时高亮会错位
        children: [
          { title: "Banner", tab: "banners" },
          { title: "应用公告", tab: "notices" },
          { title: "系统公告", tab: "announcements" },
          { title: "法律文本", tab: "legal" }
        ]
      },
      {
        title: "平台横幅",
        href: "/platform-banners",
        permission: "system:banner:read",
        icon: GalleryHorizontalEnd,
        summary: "总览页轮播 Banner"
      },
      {
        title: "模板",
        href: "/templates",
        permission: "system:template:read",
        icon: MailOpen,
        summary: "消息模板管理"
      },
      {
        title: "发布",
        href: "/releases",
        icon: PackageCheck,
        summary: "版本、灰度与定向",
        // 键与 components/releases/release-state.ts 的 RELEASE_TABS 一致
        children: [
          { title: "版本", tab: "versions" },
          { title: "渠道", tab: "channels" },
          { title: "人群", tab: "audiences" },
          { title: "客户端分布", tab: "clients" },
          { title: "模拟检测", tab: "simulate" },
          { title: "操作历史", tab: "history" },
          { title: "工具目录", tab: "tools" }
        ]
      },
      {
        title: "版本管控",
        href: "/client-control",
        icon: ShieldCheck,
        summary: "停用版本与非官方安装包",
        permission: "version:control:read",
        children: [
          { title: "概览", tab: "overview" },
          { title: "规则", tab: "rules" },
          { title: "版本分布", tab: "versions" },
          { title: "设备", tab: "devices" },
          { title: "模拟", tab: "simulate" },
          { title: "密钥", tab: "keys" },
          { title: "设置", tab: "settings" }
        ]
      },
      {
        // 与 /apps?tab=payment 的分工是「运营 vs 配置」：那边配渠道密钥与限额，
        // 这里看已经发生的钱。同一件事只有一个入口，两边不重复。
        title: "交易",
        href: "/commerce",
        icon: Wallet,
        summary: "订单与流水",
        children: [
          { title: "概览", tab: "overview" },
          { title: "财务报表", tab: "finance" },
          { title: "订单", tab: "orders" },
          { title: "退款", tab: "refunds" },
          { title: "余额流水", tab: "wallet" },
          { title: "会员记录", tab: "vip" },
          { title: "对账", tab: "reconcile" },
          { title: "设置", tab: "wallet-config" }
        ]
      }
    ]
  },
  {
    key: "developer",
    title: "开发者",
    summary: "开放能力与接入文档",
    icon: Code2,
    items: [
      {
        title: "远程函数",
        href: "/functions",
        icon: Code2,
        summary: "服务端脚本",
        children: [
          { title: "函数", tab: "functions" },
          { title: "键值存储", tab: "kv" },
          { title: "调用密钥", tab: "keys" }
        ]
      },
      {
        // 公开门户（免登录），位于 console 路由组之外，点击会离开控制台 Shell
        title: "开发者门户",
        href: "/developers",
        icon: CloudCog,
        summary: "接入文档"
      }
    ]
  },
  {
    key: "identity",
    title: "用户与权限",
    summary: "账号、组织与授权",
    icon: UsersRound,
    items: [
      {
        // 面向单个应用的终端用户运营：列表在 /app-users，
        // 详情在 /app-users/{appKey}/{userId}。它承载指标、筛选、批量处置、
        // 导出与逐用户档案，量级是一整个域 —— 塞在 /users 的页签里时，
        // 列表是个 Tab、详情却挂在下级路由，层级对不上，侧边栏也无法直达。
        title: "应用用户",
        href: "/app-users",
        icon: UsersRound,
        summary: "应用终端用户管理"
      },
      {
        // 管理员、角色、权限目录与诊断同属一页（对标若依「系统管理」下的用户 / 角色 / 菜单）。
        // 子项各自挂权限：只被授了「角色权限：查看」的人看得到角色页签，看不到管理员列表。
        title: "管理员与权限",
        href: "/users",
        icon: Users2,
        summary: "管理员、角色与权限",
        permission: ["system:admin:read", "system:role:read", "system:session:read", "system:temp_perm:read", "system:online:read"],
        children: [
          { title: "管理员", tab: "admins", permission: "system:admin:read" },
          { title: "角色", tab: "roles", permission: "system:role:read" },
          { title: "权限目录", tab: "permissions", permission: "system:role:read" },
          { title: "权限诊断", tab: "diagnose", permission: "system:role:read" },
          { title: "临时权限", tab: "temp", permission: "system:temp_perm:read" },
          { title: "在线会话", tab: "online", permission: ["system:online:read", "system:session:read"] }
        ]
      },
      {
        // 不挂 permission：组织可见范围由后端按「组织成员身份 + 权限集」推导，
        // 只是某个组织普通成员的管理员没有任何平台级 org:* 权限点，但必须能看到入口
        title: "组织",
        href: "/organization",
        icon: Building2,
        summary: "组织与成员",
        children: [
          // 组织详情按组织分路由，不在这里登记；后两项由目录页转到 /organization/inbox
          { title: "全部组织", tab: "list" },
          { title: "我的邀请", tab: "invitations" },
          { title: "我的审批", tab: "approvals" }
        ]
      },
      {
        title: "审核",
        href: "/reviews",
        icon: FileCheck2,
        summary: "站点与角色申请"
      },
      {
        // 工单可见范围由后端按「权限点 + 应用作用域 + 处理组归属」推导，
        // 因此这里不挂 permission：处理组成员即使没有任何 ticket:* 权限点，
        // 也必须能看到入口去处理自己名下的工单。
        title: "工单",
        href: "/tickets",
        icon: LifeBuoy,
        summary: "服务台与通知出口",
        children: [
          { title: "工单台", tab: "inbox" },
          { title: "我的待办", tab: "mine" },
          { title: "统计分析", tab: "analytics" },
          { title: "工单配置", tab: "settings" },
          { title: "通知出口", tab: "notify" }
        ]
      },
      {
        // 反馈与工单同一套可见范围规则，同样不挂 permission
        title: "意见反馈",
        href: "/feedback",
        icon: MessageSquareText,
        summary: "用户反馈与建议"
      }
    ]
  },
  {
    key: "governance",
    title: "平台治理",
    summary: "跨应用的强制管控",
    icon: Gavel,
    items: [
      {
        // 全局作用域：这里没有顶部应用选择器，一次面对全站所有应用。
        // 与 /apps 的分工是「谁说了算」——/apps 是应用自治的配置，
        // 这里是平台强制的结论，应用管理员改不动。
        title: "治理台",
        href: "/platform",
        icon: Gavel,
        summary: "冻结、封禁与申诉",
        permission: "platform:app:read",
        children: [
          { title: "总览", tab: "overview" },
          { title: "应用", tab: "apps" },
          { title: "案件", tab: "cases" },
          { title: "申诉", tab: "appeals" },
          { title: "整改", tab: "notices" },
          { title: "记分与计划", tab: "records" },
          { title: "治理流水", tab: "actions" },
          { title: "策略", tab: "settings" }
        ]
      }
    ]
  },
  {
    key: "security",
    title: "安全与风控",
    summary: "防护、风控与留痕",
    icon: ShieldCheck,
    items: [
      {
        // 账户安全与地理风控；防火墙有独立工作台 /firewall
        title: "安全",
        href: "/security",
        icon: ShieldCheck,
        summary: "账户安全",
        children: [{ title: "账户安全", tab: "account" }]
      },
      {
        // 规则集 v2（docs/firewall.md）：入口防护 + 解密后的 Coraza WAF、自定义规则、例外、测试台
        title: "防火墙",
        href: "/firewall",
        icon: BrickWall,
        summary: "WAF、自定义规则、例外、封禁与测试台",
        permission: "system:firewall:read",
        children: [
          { title: "总览", tab: "overview" },
          { title: "事件", tab: "events" },
          { title: "自定义规则", tab: "rules" },
          { title: "WAF 引擎", tab: "waf" },
          { title: "WAF 例外", tab: "exclusions" },
          { title: "访问控制", tab: "access" },
          { title: "封禁", tab: "bans" },
          { title: "测试台", tab: "sandbox" }
        ]
      },
      {
        // 内置插件 traffic：限速、并发、排队、预热与过载保护
        title: "流量管理",
        href: "/traffic",
        icon: Waves,
        summary: "限流、削峰与过载保护",
        permission: "system:traffic:read",
        children: [
          { title: "总览", tab: "overview" },
          { title: "规则", tab: "rules" },
          { title: "全局设置", tab: "settings" },
          { title: "历史", tab: "history" },
          { title: "版本", tab: "revisions" }
        ]
      },
      {
        title: "风控平台",
        href: "/risk-control",
        icon: ShieldAlert,
        summary: "多场景决策、特征、名单、地理风控、行为模式、关系图、账号处置与封禁申诉",
        permission: ["system:risk:read", "system:risk_ops:read", "system:platform_ban:read"],
        // 首项必须是该页默认 Tab，否则无 ?tab= 时高亮会错位
        children: [
          { title: "总览", tab: "overview" },
          { title: "场景", tab: "scenes" },
          { title: "特征", tab: "features" },
          { title: "名单", tab: "lists" },
          { title: "地理", tab: "geo" },
          { title: "行为模式", tab: "patterns" },
          { title: "模型", tab: "models" },
          { title: "决策流水", tab: "decisions" },
          { title: "复核", tab: "cases" },
          { title: "账号处置", tab: "accounts" },
          { title: "封禁申诉", tab: "appeals" },
          { title: "全站封禁", tab: "platform-bans" },
          { title: "关系图谱", tab: "graph" },
          { title: "系统", tab: "system" }
        ]
      },
      {
        title: "审计",
        href: "/audit",
        icon: ClipboardList,
        summary: "操作日志追溯",
        permission: "system:audit_log:read"
      }
    ]
  },
  {
    key: "platform",
    title: "平台运维",
    summary: "配置、存储与扩展",
    icon: Settings2,
    items: [
      {
        // 平台级配置（对所有应用生效）；应用自身的配置在 /apps
        title: "配置",
        href: "/configuration",
        icon: Settings2,
        summary: "平台级配置",
        permission: ["system:config:read", "system:egress:read", "email:read", "ai:read"],
        children: [
          { title: "品牌与外观", tab: "branding", permission: "system:config:read" },
          { title: "出海代理", tab: "egress", permission: "system:egress:read" },
          { title: "邮件", tab: "email", permission: "email:read" },
          { title: "安全模块", tab: "security", permission: "system:config:read" },
          { title: "LDAP", tab: "ldap", permission: "system:config:read" },
          { title: "OIDC", tab: "oidc", permission: "system:config:read" },
          { title: "SAML", tab: "saml", permission: "system:config:read" },
          { title: "管理员验证码", tab: "admin-captcha", permission: "system:config:read" }
        ]
      },
      {
        // 平台级与应用级是两组接口、两组权限点，各占一项：只有应用权限的管理员只看得到「应用存储」
        title: "平台存储",
        href: "/storage/platform",
        icon: Database,
        summary: "平台存储源、存储池与全部文件",
        permission: storageReadCodes("platform"),
        children: storageTabs("platform").map((tab) => ({ title: tab.title, tab: tab.key, permission: tab.permission }))
      },
      {
        // 具体应用在下级路由 /storage/app/{appKey}，不带 appKey 的链接转交给最近打开的那个应用
        title: "应用存储",
        href: "/storage/app",
        icon: FolderLock,
        summary: "各应用自有的存储与文件",
        permission: storageReadCodes("app"),
        children: storageTabs("app").map((tab) => ({ title: tab.title, tab: tab.key, permission: tab.permission })),
        childrenOnSubRoute: true
      },
      {
        title: "插件",
        href: "/plugins",
        icon: Puzzle,
        summary: "扩展与钩子",
        permission: ["system:plugin:read", "system:native_plugin:read"]
      },
      {
        title: "设备字典",
        href: "/device-marketing",
        icon: Smartphone,
        summary: "机型营销名",
        permission: "system:device_name:read"
      }
    ]
  }
];

/** 扁平化的全部导航页面，供路由预加载、面包屑等按 href 查找 */
export const navigationItems: NavigationItem[] = navigationGroups.flatMap((group) => group.items);

/**
 * 一个可跳转目标 —— 把「分组 → 页面 → 页内子项」三级压平成一维。
 *
 * 命令面板、收藏与最近访问都只认这一维：它们要回答的是「去哪儿」，
 * 而"页面"和"页内面板"对使用者来说是同一件事（都是一次跳转）。
 */
export type NavigationTarget = {
  /** 唯一标识，同时就是链接本身（`/users` 或 `/users?tab=admins`） */
  key: string;
  /** 展示名：页面标题，或页内子项标题 */
  title: string;
  /** 所属页面标题（页面自身则与 title 相同） */
  itemTitle: string;
  groupKey: string;
  groupTitle: string;
  icon: NavIcon;
  summary?: string;
  /** 是否为页内子项（三级） */
  isChild: boolean;
  /** 鉴权：子项自己声明的优先，否则继承所属页面 */
  permission?: string | string[];
  superAdmin?: boolean;
};

/** 全部可跳转目标（页面 + 页内子项），顺序与侧边栏一致 */
export const navigationTargets: NavigationTarget[] = navigationGroups.flatMap((group) =>
  group.items.flatMap((item) => {
    const base = {
      groupKey: group.key,
      groupTitle: group.title,
      icon: item.icon,
      permission: item.permission,
      superAdmin: item.superAdmin,
      itemTitle: item.title
    };
    const self: NavigationTarget = {
      ...base,
      key: item.href,
      title: item.title,
      summary: item.summary,
      isChild: false
    };
    const children = (item.children ?? []).map<NavigationTarget>((child) => ({
      ...base,
      permission: child.permission ?? item.permission,
      superAdmin: child.superAdmin ?? item.superAdmin,
      key: childHref(item, child),
      title: child.title,
      isChild: true
    }));
    return [self, ...children];
  })
);

/**
 * 当前路径 + `?tab=` 对应的目标 key，用于「收藏当前页」与最近访问打点。
 *
 * 复用 `matchNavigation`，因此 `/apps/{appKey}?tab=oauth` 这类下级路由
 * 会正确归到 `/apps?tab=oauth` 上 —— 收藏的是"哪个区块"，不是"哪个应用的区块"。
 */
export function currentTargetKey(pathname: string, tab: string | null): string | null {
  const match = matchNavigation(pathname, tab);
  if (!match) return null;
  return match.child ? childHref(match.item, match.child) : match.item.href;
}

/** 拼接页内子项链接 */
export function childHref(item: NavigationItem, child: NavigationChild): string {
  return `${item.href}?tab=${child.tab}`;
}

/**
 * 当前是否停在页面自身而非它的下级路由。
 *
 * 子项在下级路由上的页面（`childrenOnSubRoute`）停在自身时，
 * 不应该有任何子项被判定为「当前」。
 */
export function isItemRoot(pathname: string, item: NavigationItem): boolean {
  return pathname === item.href;
}

/** 当前生效的页内子项 tab，`null` 表示没有任何子项处于打开状态 */
export function activeChildTab(
  pathname: string,
  item: NavigationItem,
  activeTab: string | null
): string | null {
  const children = item.children;
  if (!children?.length) return null;
  if (children.some((child) => child.tab === activeTab)) return activeTab;
  // 无 ?tab= 时页面渲染的是首个子项 —— 但列表页（子项在下级路由）什么子项都没打开
  if (item.childrenOnSubRoute && isItemRoot(pathname, item)) return null;
  return children[0].tab;
}

/** 当前路径是否命中某个导航页面（含 `/users/app-users/...` 这类下级路由） */
export function isItemActive(pathname: string, item: NavigationItem): boolean {
  return pathname === item.href || pathname.startsWith(`${item.href}/`);
}

export type NavigationMatch = {
  group: NavigationGroup;
  item: NavigationItem;
  /** 仅当停留在页面自身（非下级路由）且该页登记了子项时才有值 */
  child?: NavigationChild;
};

/** 按路径 + `?tab=` 反查导航层级，用于面包屑与高亮 */
export function matchNavigation(pathname: string, tab?: string | null): NavigationMatch | null {
  for (const group of navigationGroups) {
    for (const item of group.items) {
      if (!isItemActive(pathname, item)) continue;
      if (!item.children?.length) return { group, item };
      // 普通页面只有停在自身时才有「当前子项」；子项在下级路由的页面（/apps）正好相反：
      // 停在列表页不属于任何子项，进了详情页 `/apps/{appKey}` 才按 ?tab= 定位
      const atRoot = isItemRoot(pathname, item);
      const hasChild = item.childrenOnSubRoute ? !atRoot : atRoot;
      if (!hasChild) return { group, item };
      const activeTabKey = activeChildTab(pathname, item, tab ?? null);
      const child = item.children.find((c) => c.tab === activeTabKey);
      return child ? { group, item, child } : { group, item };
    }
  }
  return null;
}
