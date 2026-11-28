import { apiRequest, buildQuery } from "./client";
import type { TicketItem, TicketKind, TicketPriority } from "./tickets";

// 工单排队（后端 docs/ticket-queue.md）。
//
// 按应用配置，默认关闭。开启后 kinds 里的类型新单先进队列：在队列里 = 待受理且没有受理人，
// 被指派 / 领取 / 自动派单 / 状态改走就出队。两种排序模式：
//   weighted 提前量：每个会员档位配「提前 N 分钟」，按「入队时刻 − 提前量」先到先得，普通用户等够久也能排到；
//   strict   严格分级：levels 越靠前档位越高，高档永远在前，同档先到先得。
// 优先级提前量两种模式都生效；置顶永远最先。

export type TicketQueueMode = "weighted" | "strict";

/** 一个会员档位在队列里的待遇。levels 的顺序即档位高低（越靠前越高）。 */
export type TicketQueueLevel = {
  tierId: number;
  /** 用户看到的通道名；空时用档位名 */
  label: string;
  /** 提前量（分钟），只在 weighted 模式下生效 */
  boostMinutes: number;
  /** 档位当前名称（读取时回填，只读） */
  tierName?: string;
};

export type TicketQueuePolicy = {
  appid: number;
  enabled: boolean;
  kinds: TicketKind[];
  mode: TicketQueueMode;
  levels: TicketQueueLevel[];
  /** 不持有任何已配档位的人所在的通道名 */
  baseLabel: string;
  /** 优先级提前量（分钟），键 urgent / high / normal / low；没配的视为 0 */
  priorityBoost: Partial<Record<TicketPriority, number>>;
  /** 自动派单：处理组成员手上未结单数 < agentCapacity 时把队首派给负载最低的人 */
  autoDispatch: boolean;
  agentCapacity: number;
  /** 队列上限，满了拒收新单（42961）；0 = 不限 */
  maxLength: number;
  /** 用户端是否显示排队位置 / 预计等待 */
  showPosition: boolean;
  showEstimate: boolean;
  /** 排队说明（≤200 字） */
  notice: string;
  /** 库里是否已有配置（没有时返回推荐默认值，且未开启） */
  configured: boolean;
  updatedByName?: string;
  updatedAt?: string;
};

export type TicketQueuePolicyPayload = Omit<TicketQueuePolicy, "configured" | "updatedByName" | "updatedAt" | "levels"> & {
  levels: Omit<TicketQueueLevel, "tierName">[];
};

/** 一张单的排队情况。state=serving 表示已出队、已安排专人处理。 */
export type TicketQueueStatus = {
  state: "queued" | "serving" | "";
  /** 第几位（1 = 下一个） */
  position?: number;
  /** 前面还有几位 */
  ahead: number;
  /** 队列里一共几张 */
  length: number;
  /** 所在通道名 */
  level: string;
  /** 是否会员通道 */
  priority: boolean;
  pinned?: boolean;
  /** 预计还要等多久（分钟）；样本不足时不下发 */
  estimatedMinutes?: number;
  queuedAt?: string;
  leftAt?: string;
  /** 已经等了（或一共等了）多少分钟 */
  waitedMinutes: number;
  notice?: string;
  /** 用户端看到的一句话 */
  text: string;
};

/** 队列视图的一行：完整工单字段 + 排队字段 */
export type TicketQueueItem = TicketItem & {
  position: number;
  queueLevel: string;
  queueTierId?: number;
  queueRank: number;
  queuePinned: boolean;
  queuePriority: boolean;
  queuedAt: string;
  /** 折算提前量后的排序时刻 */
  orderAt: string;
  waitedMinutes: number;
};

export type TicketQueueLevelCount = {
  label: string;
  tierId: number;
  priority: boolean;
  count: number;
  avgWaitMinutes: number;
};

export type TicketQueueAgent = {
  adminId: number;
  account: string;
  displayName: string;
  /** 手上未结的单数 */
  active: number;
  capacity: number;
};

export type TicketQueueOverview = {
  appid: number;
  kind: TicketKind;
  policy: TicketQueuePolicy;
  /** 该应用开启了排队且覆盖这个类型 */
  enabled: boolean;
  length: number;
  byLevel: TicketQueueLevelCount[];
  oldestWaitMinutes: number;
  served24h: number;
  avgWaitMinutes24h: number;
  /** 现在新提交一张大约要等多久；样本不足时没有 */
  estimatedMinutes?: number;
  items: TicketQueueItem[];
  agents: TicketQueueAgent[];
};

/** 领取下一张时队列里没有可领的单 */
export const QUEUE_EMPTY_CODE = 40469;

export function getTicketQueuePolicy(token: string, appid: number) {
  return apiRequest<TicketQueuePolicy>(`/api/admin/tickets/queue-policy${buildQuery({ appid })}`, { token });
}

export function saveTicketQueuePolicy(token: string, payload: TicketQueuePolicyPayload) {
  return apiRequest<TicketQueuePolicy>(`/api/admin/tickets/queue-policy${buildQuery({ appid: payload.appid })}`, {
    method: "PUT",
    token,
    body: JSON.stringify(payload)
  });
}

export function getTicketQueue(token: string, appid: number, kind: TicketKind, limit = 50) {
  return apiRequest<TicketQueueOverview>(`/api/admin/tickets/queue${buildQuery({ appid, kind, limit })}`, { token });
}

export function claimQueuedTicket(token: string, appid: number, kind: TicketKind) {
  return apiRequest<TicketItem>("/api/admin/tickets/queue/claim", {
    method: "POST",
    token,
    body: JSON.stringify({ appid, kind })
  });
}

export function dispatchTicketQueue(token: string, appid: number) {
  return apiRequest<{ dispatched: number }>("/api/admin/tickets/queue/dispatch", {
    method: "POST",
    token,
    body: JSON.stringify({ appid })
  });
}

export function pinQueuedTicket(token: string, ticketId: number, pinned: boolean) {
  return apiRequest<TicketQueueStatus>(`/api/admin/tickets/${ticketId}/queue/pin`, {
    method: "POST",
    token,
    body: JSON.stringify({ pinned })
  });
}
