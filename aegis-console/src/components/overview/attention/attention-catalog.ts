import type { KitTone } from "@/components/apps/detail/app-detail-kit";
import type { AttentionApp, AttentionGroup, AttentionItem, AttentionQueue, AttentionQueueKey } from "@/lib/api/attention";
import { feedbackDeskHref } from "@/lib/feedback-routing";

/**
 * 待处理队列目录：名称、紧急标签、补充说明与跳转地址；图标按分组取（色调 + 分组首字）。
 *
 * 跳转落到目标页已经筛好的列表：服务台、交易中心、风控与审核页读地址栏参数；
 * 应用详情各区块读 `&view=&status=`（useDeepLinkParam，只决定第一次打开的位置）。
 * 预览行能定位到单条的（工单、订单、退款、治理申诉）带上那一条，其余落在同一个筛好的列表。
 */

export const ATTENTION_GROUPS: { key: AttentionGroup; label: string; glyph: string; tone: KitTone }[] = [
  { key: "desk", label: "服务台", glyph: "服", tone: "sky" },
  { key: "trade", label: "交易", glyph: "交", tone: "emerald" },
  { key: "grant", label: "发放", glyph: "发", tone: "violet" },
  { key: "safety", label: "用户与安全", glyph: "安", tone: "amber" },
  { key: "platform", label: "平台", glyph: "平", tone: "muted" }
];

export function groupMeta(group: AttentionGroup) {
  return ATTENTION_GROUPS.find((item) => item.key === group) ?? ATTENTION_GROUPS[0]!;
}

type QueueMeta = {
  label: string;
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
    urgent: (n) => `超时 ${fmt(n)}`,
    facets: (q) => facetList([["未指派", q.facets?.unassigned], ["我受理", q.facets?.mine]]),
    href: (app, q) => withApp(feedbackDeskHref("ticket", { view: q.urgent > 0 ? "overdue" : "open" }), app),
    itemHref: (item) => feedbackDeskHref("ticket", { id: item.id })
  },
  feedback_open: {
    label: "意见反馈待受理",
    urgent: (n) => `超时 ${fmt(n)}`,
    facets: (q) => facetList([["未指派", q.facets?.unassigned], ["我受理", q.facets?.mine]]),
    href: (app, q) => withApp(feedbackDeskHref("feedback", { view: q.urgent > 0 ? "overdue" : "open" }), app),
    itemHref: (item) => feedbackDeskHref("feedback", { id: item.id })
  },
  number_application: {
    label: "短号申请",
    href: (app) => withApp("/feedback?tab=numbers&nstatus=pending", app)
  },
  order_unfulfilled: {
    label: "已付款待履约",
    urgent: (n) => `超过 30 分钟 ${fmt(n)}`,
    href: (app) => withApp("/commerce?tab=orders&status=unfulfilled", app, "app", "key"),
    itemHref: (item) => commerceItem("orders", "unfulfilled", item)
  },
  order_review: {
    label: "金额待人工处理",
    href: (app) => withApp("/commerce?tab=orders&status=review", app, "app", "key"),
    itemHref: (item) => commerceItem("orders", "review", item)
  },
  refund_abnormal: {
    label: "退款异常",
    urgent: (n) => `失败 ${fmt(n)}`,
    facets: (q) => facetList([["处理中超过 24 小时", q.facets?.stuck]]),
    href: (app, q) => withApp(`/commerce?tab=refunds&status=${q.urgent > 0 ? "failed" : "processing"}`, app, "app", "key"),
    itemHref: (item) => commerceItem("refunds", "", item)
  },
  store_redemption: {
    label: "积分商城待发放",
    href: (app) => appPath(app, "points-store", "&view=redemptions&status=pending")
  },
  store_gift: {
    label: "积分赠送待审核",
    href: (app) => appPath(app, "points-store", "&view=gifts&status=reviewing")
  },
  lottery_fulfill: {
    label: "抽奖待发奖",
    href: (app) => appPath(app, "lottery", "&view=draws&status=pending")
  },
  item_grant: {
    label: "物品发放待处理",
    urgent: (n) => `失败 ${fmt(n)}`,
    href: (app, q) => appPath(app, "item-grant", `&view=records&status=${q.urgent > 0 ? "failed" : "pending"}`)
  },
  promo_review: {
    label: "推广提交待审核",
    href: (app) => appPath(app, "promo", "&view=submissions&status=pending")
  },
  level_reward: {
    label: "等级奖励发放失败",
    urgent: (n) => `失败 ${fmt(n)}`,
    href: (app) => appPath(app, "levels", "&view=rewards&status=failed")
  },
  ban_appeal: {
    label: "封禁申诉",
    facets: (q) => facetList([["模型已给结论", q.facets?.suggested]]),
    // 模型还没给结论的在「待复审」队列，给了的在「模型已建议」队列；有前者先去前者
    href: (app, q) => withApp(`/risk-control?tab=appeals&queue=${q.count > (q.facets?.suggested ?? 0) ? "open" : "suggested"}`, app)
  },
  account_deletion: {
    label: "账号注销待审核",
    href: (app) => appPath(app, "account-deletion", "&view=requests&status=reviewing")
  },
  risk_case: {
    label: "风控复核单",
    urgent: (n) => `高风险 ${fmt(n)}`,
    href: (app) => withApp("/risk-control?tab=cases", app)
  },
  crash_issue: {
    label: "未处理崩溃",
    urgent: (n) => `新出现 ${fmt(n)}`,
    // 数量是归并后的问题数，报告数另算
    facets: (q) => (q.facets?.reports ? [`${fmt(q.facets.reports)} 份报告归并为 ${fmt(q.count)} 个问题`] : []),
    href: (app) => appPath(app, "crash-reports", "&status=open"),
    // 预览的 ID 是该问题最近一份报告，直接打开它的详情
    itemHref: (item, q) =>
      appPath(q.apps.find((app) => app.appid === item.appid) ?? q.apps[0], "crash-reports", `&status=open&report=${encodeURIComponent(item.id)}`)
  },
  governance_appeal: {
    label: "治理申诉",
    href: () => "/platform?tab=appeals",
    itemHref: (item) => `/platform?tab=appeals&appeal=${encodeURIComponent(item.id)}`
  },
  governance_notice_review: {
    label: "整改材料待审核",
    href: () => "/platform?tab=notices"
  },
  governance_notice_todo: {
    label: "整改通知待提交",
    urgent: (n) => `临近截止 ${fmt(n)}`,
    href: (app) => appPath(app, "governance")
  },
  role_application: {
    label: "角色申请",
    href: (app) => withApp("/reviews?tab=roles", app)
  },
  site_audit: {
    label: "站点审核",
    href: (app) => withApp("/reviews?tab=sites", app)
  },
  org_invitation: {
    label: "部门邀请",
    href: () => "/organization/inbox?tab=invitations"
  },
  org_approval: {
    label: "组织审批",
    href: () => "/organization/inbox?tab=approvals"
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
