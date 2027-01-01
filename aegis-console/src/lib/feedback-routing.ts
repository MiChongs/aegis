import type { TicketKind } from "./api/tickets";

export const feedbackTabs = [
  { tab: "desk", title: "反馈台" },
  { tab: "proposals", title: "新功能提议" },
  { tab: "numbers", title: "短号申请" },
  { tab: "analytics", title: "统计分析" },
  { tab: "settings", title: "设置" }
] as const;

export type FeedbackTab = (typeof feedbackTabs)[number]["tab"];

/** 应用和依赖它的页码、详情必须同时写入地址栏。 */
export function deskAppChange(app: number | null, own = false) {
  return { app, own: app === null && own ? true : null, category: null, id: null, pid: null, ppage: null, npage: null };
}

/** 切换应用、类型或创建者分组时，上一份列表不能用于占位。 */
export function sameDeskScope(previous: unknown, next: { appid?: number; owned?: boolean; kind?: TicketKind }) {
  if (!previous || typeof previous !== "object") return false;
  const scope = previous as typeof next;
  return scope.appid === next.appid && scope.kind === next.kind && Boolean(scope.owned) === Boolean(next.owned);
}

export function feedbackTabHref(tab: string, search: Pick<URLSearchParams, "get">) {
  const params = new URLSearchParams({ tab });
  const app = search.get("app");
  if (app) params.set("app", app);
  if (search.get("kind") === "ticket") params.set("kind", "ticket");
  const scope = search.get("scope");
  if (tab === "settings" && scope) params.set("scope", scope);
  return `/feedback?${params}`;
}

/** 切换类型保留应用范围，清除上一类记录的详情、队列和筛选条件。 */
export function deskKindChange(kind: TicketKind) {
  return { kind, id: null, queue: null, category: null, q: null, view: null, sort: null, priority: null, assignee: null };
}

export function feedbackDeskHref(kind: TicketKind, params: Record<string, string | number>) {
  const query = new URLSearchParams();
  if (kind === "ticket") query.set("kind", kind);
  for (const [key, value] of Object.entries(params)) query.set(key, String(value));
  return `/feedback?${query}`;
}

/** 兼容书签、站内信和已发出的通知卡片，保留原来的筛选条件。 */
export function legacyTicketsHref(search: Record<string, string | string[] | undefined>) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(search)) {
    if (value === undefined) continue;
    for (const item of Array.isArray(value) ? value : [value]) params.append(key, item);
  }
  const tab = params.get("tab");
  if (tab === "notify") {
    const section = params.get("section");
    if (section) params.set("notify", section);
    params.set("tab", "settings");
    params.set("section", "notify");
    params.delete("kind");
  } else if (tab === "settings") {
    params.delete("kind");
  } else {
    params.set("kind", "ticket");
    if (tab !== "analytics") params.delete("tab");
    if (tab === "mine" && !params.has("assignee")) params.set("assignee", "me");
  }
  return `/feedback?${params}`;
}

/** 设置单独选择的范围优先，其次沿用反馈台当前应用。0 代表平台级。 */
export function feedbackSettingsScope(scope: string | null, app: string | null) {
  const raw = scope ?? app;
  if (!raw || !/^\d+$/.test(raw)) return null;
  const id = Number(raw);
  return Number.isSafeInteger(id) ? id : null;
}
