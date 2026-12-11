import { apiRequest, buildQuery } from "./client";

/**
 * 工作台「待处理」（后端 `GET /api/admin/dashboard/attention`，docs/dashboard-attention.md）。
 *
 * 每类队列只发给有对应处理权限的管理员；计数与点进目标页看到的列表同一口径。
 * 取数失败的一类带 `failed`，数字不可信，界面显示「—」。
 */

/** 待处理查询的键前缀：实时事件（realtime-provider.tsx）按它整组失效 */
export const ATTENTION_QUERY_KEY = "admin-attention";

export type AttentionGroup ="desk" | "trade" | "grant" | "safety" | "platform";

export type AttentionQueueKey =
  | "ticket_open"
  | "feedback_open"
  | "number_application"
  | "order_unfulfilled"
  | "order_review"
  | "refund_abnormal"
  | "store_redemption"
  | "store_gift"
  | "lottery_fulfill"
  | "item_grant"
  | "promo_review"
  | "level_reward"
  | "ban_appeal"
  | "account_deletion"
  | "risk_case"
  | "crash_issue"
  | "governance_appeal"
  | "governance_notice_review"
  | "governance_notice_todo"
  | "role_application"
  | "site_audit"
  | "org_invitation"
  | "org_approval";

export type AttentionApp = {
  appid: number;
  appKey: string;
  name: string;
  count: number;
  urgent: number;
  oldestAt?: string;
};

export type AttentionItem = {
  /** 该业务自己的主键：订单为订单号、退款为退款单号、组织审批为 UUID，其余为数字 ID */
  id: string;
  appid?: number;
  appKey?: string;
  appName?: string;
  title: string;
  subtitle?: string;
  /** 开始等待的时刻 */
  at: string;
  dueAt?: string;
  urgent?: boolean;
};

export type AttentionQueue = {
  key: AttentionQueueKey;
  group: AttentionGroup;
  count: number;
  urgent: number;
  oldestAt?: string;
  facets?: Record<string, number>;
  apps: AttentionApp[];
  items: AttentionItem[];
  failed?: boolean;
};

export type AttentionAlert = {
  type: "firewall_block" | "login_failed";
  /** 近 24 小时 */
  count: number;
};

export type AttentionReport = {
  generatedAt: string;
  queues: AttentionQueue[];
  alerts: AttentionAlert[];
};

/** 应用范围：都不给为全部可见应用 */
export type AttentionFilter = { app?: string; owned?: boolean };

export function getDashboardAttention(token: string, filter: AttentionFilter) {
  return apiRequest<AttentionReport>(
    `/api/admin/dashboard/attention${buildQuery({ app: filter.app || undefined, owned: filter.owned ? "true" : undefined })}`,
    { token }
  );
}
