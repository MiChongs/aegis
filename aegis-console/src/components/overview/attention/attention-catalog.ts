import {
  Bug,
  ClipboardCheck,
  ClipboardList,
  Dices,
  FileCheck2,
  Gavel,
  Gift,
  Globe,
  Hash,
  LifeBuoy,
  Mail,
  Megaphone,
  MessageSquareText,
  Milestone,
  PackageCheck,
  PackagePlus,
  ReceiptText,
  Scale,
  ShieldAlert,
  ShoppingBag,
  Undo2,
  UserCheck,
  UserX,
  type LucideIcon
} from "lucide-react";
import type { KitTone } from "@/components/apps/detail/app-detail-kit";
import type { AttentionApp, AttentionGroup, AttentionItem, AttentionQueue, AttentionQueueKey } from "@/lib/api/attention";

/**
 * 待处理队列目录：名称、图标、紧急标签、补充说明与跳转地址。
 *
 * 跳转落到目标页已经筛好的列表：服务台、交易中心、风控与审核页读地址栏参数；
 * 应用详情各区块读 `&view=&status=`（useDeepLinkParam，只决定第一次打开的位置）。
 * 预览行能定位到单条的（工单、订单、退款、治理申诉）带上那一条，其余落在同一个筛好的列表。
 */

export const ATTENTION_GROUPS: { key: AttentionGroup; label: string; tone: KitTone }[] = [
  { key: "desk", label: "服务台", tone: "sky" },
  { key: "trade", label: "交易", tone: "emerald" },
  { key: "grant", label: "发放", tone: "violet" },
  { key: "safety", label: "用户与安全", tone: "amber" },
  { key: "platform", label: "平台", tone: "primary" }
];

export function groupMeta(group: AttentionGroup) {
  return ATTENTION_GROUPS.find((item) => item.key === group) ?? ATTENTION_GROUPS[0]!;
}

type QueueMeta = {
  label: string;
  icon: LucideIcon;
  /** 紧急标签，n 为紧急条数；没有紧急一说的队列不写 */
  urgent?: (n: number) => string;
  /** 行内补充说明（未指派、模型已给结论……），不含「最久」 */
  facets?: (queue: AttentionQueue) => string[];
  /** 整个队列的去处；app 为空时由调用方决定落在哪个应用（见 queueHref） */
  href: (app: AttentionApp | undefined, queue: AttentionQueue) => string;
  /** 单条的去处，缺省落在该条所属应用的队列 */
  itemHref?: (item: AttentionItem, queue: AttentionQueue) => string;
};

const appPath = (app: AttentionApp | undefined, tab: string, extra = "") =>
  app ? `/apps/${encodeURIComponent(app.appKey)}?tab=${tab}${extra}` : "/apps";

const withApp = (base: string, app: AttentionApp | undefined, param = "app", value: "id" | "key" = "id") =>
  app ? `${base}${base.includes("?") ? "&" : "?"}${param}=${encodeURIComponent(value === "id" ? String(app.appid) : app.appKey)}` : base;

const fmt = (n: number) => n.toLocaleString("zh-CN");

export const ATTENTION_QUEUES: Record<AttentionQueueKey, QueueMeta> = {
  ticket_open: {
    label: "工单待受理",
    icon: LifeBuoy,
    urgent: (n) => `超时 ${fmt(n)}`,
    facets: (q) => facetList([["未指派", q.facets?.unassigned], ["我受理", q.facets?.mine]]),
    href: (app, q) => withApp(q.urgent > 0 ? "/tickets?view=overdue" : "/tickets?view=open", app),
    itemHref: (item) => `/tickets?id=${encodeURIComponent(item.id)}`
  },
  feedback_open: {
    label: "意见反馈待受理",
    icon: MessageSquareText,
    urgent: (n) => `超时 ${fmt(n)}`,
    facets: (q) => facetList([["未指派", q.facets?.unassigned], ["我受理", q.facets?.mine]]),
    href: (app, q) => withApp(q.urgent > 0 ? "/feedback?view=overdue" : "/feedback?view=open", app),
    itemHref: (item) => `/feedback?id=${encodeURIComponent(item.id)}`
  },
  number_application: {
    label: "短号申请",
    icon: Hash,
    href: (app) => withApp("/feedback?tab=numbers&nstatus=pending", app)
  },
  order_unfulfilled: {
    label: "已付款待履约",
    icon: PackageCheck,
    urgent: (n) => `超过 30 分钟 ${fmt(n)}`,
    href: (app) => withApp("/commerce?tab=orders&status=unfulfilled", app, "app", "key"),
    itemHref: (item) => commerceItem("orders", "unfulfilled", item)
  },
  order_review: {
    label: "金额待人工处理",
    icon: ReceiptText,
    href: (app) => withApp("/commerce?tab=orders&status=review", app, "app", "key"),
    itemHref: (item) => commerceItem("orders", "review", item)
  },
  refund_abnormal: {
    label: "退款异常",
    icon: Undo2,
    urgent: (n) => `失败 ${fmt(n)}`,
    facets: (q) => facetList([["处理中超过 24 小时", q.facets?.stuck]]),
    href: (app, q) => withApp(`/commerce?tab=refunds&status=${q.urgent > 0 ? "failed" : "processing"}`, app, "app", "key"),
    itemHref: (item) => commerceItem("refunds", "", item)
  },
  store_redemption: {
    label: "积分商城待发放",
    icon: ShoppingBag,
    href: (app) => appPath(app, "points-store", "&view=redemptions&status=pending")
  },
  store_gift: {
    label: "积分赠送待审核",
    icon: Gift,
    href: (app) => appPath(app, "points-store", "&view=gifts&status=reviewing")
  },
  lottery_fulfill: {
    label: "抽奖待发奖",
    icon: Dices,
    href: (app) => appPath(app, "lottery", "&view=draws&status=pending")
  },
  item_grant: {
    label: "物品发放待处理",
    icon: PackagePlus,
    urgent: (n) => `失败 ${fmt(n)}`,
    href: (app, q) => appPath(app, "item-grant", `&view=records&status=${q.urgent > 0 ? "failed" : "pending"}`)
  },
  promo_review: {
    label: "推广提交待审核",
    icon: Megaphone,
    href: (app) => appPath(app, "promo", "&view=submissions&status=pending")
  },
  level_reward: {
    label: "等级奖励发放失败",
    icon: Milestone,
    urgent: (n) => `失败 ${fmt(n)}`,
    href: (app) => appPath(app, "levels", "&view=rewards&status=failed")
  },
  ban_appeal: {
    label: "封禁申诉",
    icon: Scale,
    facets: (q) => facetList([["模型已给结论", q.facets?.suggested]]),
    // 模型还没给结论的在「待复审」队列，给了的在「模型已建议」队列；有前者先去前者
    href: (app, q) => withApp(`/risk-control?tab=appeals&queue=${q.count > (q.facets?.suggested ?? 0) ? "open" : "suggested"}`, app)
  },
  account_deletion: {
    label: "账号注销待审核",
    icon: UserX,
    href: (app) => appPath(app, "account-deletion", "&view=requests&status=reviewing")
  },
  risk_case: {
    label: "风控复核单",
    icon: ShieldAlert,
    urgent: (n) => `高风险 ${fmt(n)}`,
    href: () => "/risk-control?tab=cases"
  },
  crash_issue: {
    label: "未处理崩溃",
    icon: Bug,
    urgent: (n) => `新出现 ${fmt(n)}`,
    facets: (q) => (q.facets?.reports ? [`${fmt(q.facets.reports)} 份报告`] : []),
    href: (app) => appPath(app, "crash-reports", "&status=open"),
    // 预览的 ID 是该问题最近一份报告，直接打开它的详情
    itemHref: (item, q) =>
      appPath(q.apps.find((app) => app.appid === item.appid) ?? q.apps[0], "crash-reports", `&status=open&report=${encodeURIComponent(item.id)}`)
  },
  governance_appeal: {
    label: "治理申诉",
    icon: Gavel,
    href: () => "/platform?tab=appeals",
    itemHref: (item) => `/platform?tab=appeals&appeal=${encodeURIComponent(item.id)}`
  },
  governance_notice_review: {
    label: "整改材料待审核",
    icon: FileCheck2,
    href: () => "/platform?tab=notices"
  },
  governance_notice_todo: {
    label: "整改通知待提交",
    icon: ClipboardList,
    urgent: (n) => `临近截止 ${fmt(n)}`,
    href: (app) => appPath(app, "governance")
  },
  role_application: {
    label: "角色申请",
    icon: UserCheck,
    href: (app) => withApp("/reviews?tab=roles", app)
  },
  site_audit: {
    label: "站点审核",
    icon: Globe,
    href: (app) => withApp("/reviews?tab=sites", app)
  },
  org_invitation: {
    label: "部门邀请",
    icon: Mail,
    href: () => "/organization?tab=invitations"
  },
  org_approval: {
    label: "组织审批",
    icon: ClipboardCheck,
    href: () => "/organization?tab=approvals"
  }
};

function facetList(pairs: [string, number | undefined][]) {
  return pairs.filter(([, value]) => (value ?? 0) > 0).map(([label, value]) => `${label} ${fmt(value!)}`);
}

function commerceItem(tab: "orders" | "refunds", status: string, item: AttentionItem) {
  const params = new URLSearchParams({ tab });
  if (status) params.set("status", status);
  if (item.appKey) params.set("app", item.appKey);
  params.set("q", item.id);
  return `/commerce?${params.toString()}`;
}

export function queueMeta(key: AttentionQueueKey): QueueMeta | undefined {
  return ATTENTION_QUEUES[key];
}

/** 队列的去处：只涉及一个应用时落在那个应用，多个应用时落在条数最多的那个（分布已按条数从多到少排好） */
export function queueHref(queue: AttentionQueue, app?: AttentionApp) {
  const meta = queueMeta(queue.key);
  if (!meta) return "/overview";
  return meta.href(app ?? queue.apps[0], queue);
}

/** 单条的去处：没有单条深链的落在该条所属应用的队列 */
export function itemHref(queue: AttentionQueue, item: AttentionItem) {
  const meta = queueMeta(queue.key);
  if (!meta) return "/overview";
  if (meta.itemHref) return meta.itemHref(item, queue);
  const app = queue.apps.find((entry) => entry.appid === item.appid);
  return meta.href(app ?? queue.apps[0], queue);
}
