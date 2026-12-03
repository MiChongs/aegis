import { fromLocalDateValue } from "@/lib/datetime";
import type { AdminUserSummary, AdminUserVipFilter } from "@/lib/api/apps";
import type { AdminAppUserItem } from "@/lib/api/types";

/**
 * 应用用户列表的**查询状态**：单一形状 + URL 编解码。
 *
 * 整页只有这一个状态对象，筛选、排序、分页、请求参数、导出参数、
 * 保存的视图全部由它派生。加一个筛选条件只动这一个文件里的登记表。
 */

export type SortField =
  | "createdAt"
  | "updatedAt"
  | "id"
  | "account"
  | "integral"
  | "experience"
  | "vipExpireAt"
  | "registerTime"
  | "nickname"
  | "email";

export type StatusFilter = "all" | "enabled" | "disabled";
export type VipFilter = "" | AdminUserVipFilter;

export type UserQueryState = {
  appKey: string | null;
  keyword: string;
  status: StatusFilter;
  vip: VipFilter;
  /** 精确字段：走等值/前缀匹配，与 keyword 的全字段搜索是两回事 */
  account: string;
  nickname: string;
  email: string;
  phone: string;
  inviteCode: string;
  registerIp: string;
  markcode: string;
  customId: string;
  /** 注册属地（省或市） */
  region: string;
  /** 积分区间，地址栏里是十进制整数串，空串 = 不限 */
  integralMin: string;
  integralMax: string;
  /** YYYY-MM-DD */
  createdFrom: string;
  createdTo: string;
  sort: SortField;
  order: "asc" | "desc";
  page: number;
  limit: number;
};

export const DEFAULT_QUERY: UserQueryState = {
  appKey: null,
  keyword: "",
  status: "all",
  vip: "",
  account: "",
  nickname: "",
  email: "",
  phone: "",
  inviteCode: "",
  registerIp: "",
  markcode: "",
  customId: "",
  region: "",
  integralMin: "",
  integralMax: "",
  createdFrom: "",
  createdTo: "",
  sort: "createdAt",
  order: "desc",
  page: 1,
  limit: 20
};

/** 精确字段的登记表：驱动筛选栏的输入框、「已筛」胶囊与搜索框的「只搜某字段」。 */
export const PRECISE_FIELDS = [
  { key: "account", label: "账号", placeholder: "账号" },
  { key: "nickname", label: "昵称", placeholder: "昵称" },
  { key: "email", label: "邮箱", placeholder: "user@example.com" },
  { key: "phone", label: "手机", placeholder: "13800000000" },
  { key: "inviteCode", label: "邀请码", placeholder: "邀请码" },
  { key: "registerIp", label: "注册 IP", placeholder: "IP 地址或网段前缀" },
  { key: "markcode", label: "标识码", placeholder: "设备标识码" },
  { key: "customId", label: "自定义 ID", placeholder: "自定义 ID" }
] as const satisfies ReadonlyArray<{
  key: keyof UserQueryState;
  label: string;
  placeholder: string;
}>;

export type PreciseFieldKey = (typeof PRECISE_FIELDS)[number]["key"];

export const SORT_LABELS: Record<SortField, string> = {
  createdAt: "创建时间",
  updatedAt: "更新时间",
  id: "用户 ID",
  account: "账号",
  integral: "积分",
  experience: "经验",
  vipExpireAt: "会员到期",
  registerTime: "注册时间",
  nickname: "昵称",
  email: "邮箱"
};

const SORT_FIELDS = new Set(Object.keys(SORT_LABELS));

export const STATUS_OPTIONS: Array<{ value: StatusFilter; label: string; countKey: keyof AdminUserSummary; dot?: string }> = [
  { value: "all", label: "全部", countKey: "total" },
  { value: "enabled", label: "正常", countKey: "enabled", dot: "bg-emerald-500" },
  { value: "disabled", label: "受限", countKey: "disabled", dot: "bg-red-500" }
];

export const VIP_OPTIONS: Array<{ value: VipFilter; label: string; countKey: keyof AdminUserSummary; dot?: string }> = [
  { value: "", label: "不限", countKey: "total" },
  { value: "member", label: "会员", countKey: "member", dot: "bg-amber-500" },
  { value: "timed", label: "限时会员", countKey: "timed", dot: "bg-amber-400" },
  { value: "lifetime", label: "永久会员", countKey: "lifetime", dot: "bg-orange-500" },
  { value: "expired", label: "已过期", countKey: "expired", dot: "bg-stone-400" },
  { value: "none", label: "从未开通", countKey: "none", dot: "bg-muted-foreground/40" }
];

const VIP_VALUES = new Set<string>(VIP_OPTIONS.map((option) => option.value).filter(Boolean));

/**
 * 页首的人群分段：一次点击同时设定账号状态与会员状态。
 * 当前条件恰好等于某一档时那一档高亮；自由组合出来的条件不对应任何一档，全部不高亮。
 */
export const AUDIENCES: Array<{
  key: string;
  label: string;
  status: StatusFilter;
  vip: VipFilter;
  countKey: keyof AdminUserSummary;
}> = [
  { key: "all", label: "全部用户", status: "all", vip: "", countKey: "total" },
  { key: "enabled", label: "正常", status: "enabled", vip: "", countKey: "enabled" },
  { key: "disabled", label: "受限", status: "disabled", vip: "", countKey: "disabled" },
  { key: "member", label: "会员", status: "all", vip: "member", countKey: "member" },
  { key: "lifetime", label: "永久会员", status: "all", vip: "lifetime", countKey: "lifetime" },
  { key: "expired", label: "会员已过期", status: "all", vip: "expired", countKey: "expired" }
];

export function activeAudience(state: UserQueryState) {
  return AUDIENCES.find((item) => item.status === state.status && item.vip === state.vip)?.key ?? null;
}

/** 单页条数档位。200 / 500 靠虚拟滚动承载，后端上限也是 500。 */
export const PAGE_SIZES = [20, 50, 100, 200, 500];

function integerText(value: string | null | undefined) {
  const text = (value ?? "").trim();
  return /^-?\d{1,15}$/.test(text) ? String(Number(text)) : "";
}

export function parseQuery(params: URLSearchParams): UserQueryState {
  const num = (key: string, fallback: number) => {
    const raw = Number(params.get(key));
    return Number.isFinite(raw) && raw > 0 ? Math.floor(raw) : fallback;
  };
  const text = (key: string) => params.get(key)?.trim() ?? "";
  const rawStatus = params.get("status");
  const rawSort = params.get("sort");
  const rawVip = params.get("vip") ?? "";

  return {
    appKey: params.get("app") || null,
    keyword: text("keyword"),
    status: rawStatus === "enabled" || rawStatus === "disabled" ? rawStatus : "all",
    vip: VIP_VALUES.has(rawVip) ? (rawVip as VipFilter) : "",
    account: text("account"),
    nickname: text("nickname"),
    email: text("email"),
    phone: text("phone"),
    inviteCode: text("inviteCode"),
    registerIp: text("registerIp"),
    markcode: text("markcode"),
    customId: text("customId"),
    region: text("region"),
    integralMin: integerText(params.get("integralMin")),
    integralMax: integerText(params.get("integralMax")),
    createdFrom: text("createdFrom"),
    createdTo: text("createdTo"),
    sort: rawSort && SORT_FIELDS.has(rawSort) ? (rawSort as SortField) : "createdAt",
    order: params.get("order") === "asc" ? "asc" : "desc",
    page: num("page", 1),
    limit: PAGE_SIZES.includes(num("limit", 20)) ? num("limit", 20) : 20
  };
}

/** 筛选维度（不含应用、排序与分页）写成查询串：地址栏、保存的视图共用。 */
export function filterParams(state: UserQueryState) {
  const params = new URLSearchParams();
  const put = (key: string, value: string) => {
    if (value.trim()) params.set(key, value.trim());
  };
  put("keyword", state.keyword);
  if (state.status !== "all") params.set("status", state.status);
  if (state.vip) params.set("vip", state.vip);
  for (const field of PRECISE_FIELDS) put(field.key, state[field.key]);
  put("region", state.region);
  put("integralMin", state.integralMin);
  put("integralMax", state.integralMax);
  put("createdFrom", state.createdFrom);
  put("createdTo", state.createdTo);
  return params;
}

/** 写回 URL。只写非默认值，分享出去的链接一眼看得出筛了什么。 */
export function serializeQuery(state: UserQueryState) {
  const params = new URLSearchParams();
  if (state.appKey) params.set("app", state.appKey);
  filterParams(state).forEach((value, key) => params.set(key, value));
  if (state.sort !== DEFAULT_QUERY.sort) params.set("sort", state.sort);
  if (state.order !== DEFAULT_QUERY.order) params.set("order", state.order);
  if (state.page > 1) params.set("page", String(state.page));
  if (state.limit !== DEFAULT_QUERY.limit) params.set("limit", String(state.limit));
  const query = params.toString();
  return query ? `/app-users?${query}` : "/app-users";
}

/** 保存的视图只覆盖筛选维度：排序与分页属于「怎么看」，不属于「看谁」。 */
export function applyFilterParams(state: UserQueryState, query: string): UserQueryState {
  const parsed = parseQuery(new URLSearchParams(query));
  return {
    ...parsed,
    appKey: state.appKey,
    sort: state.sort,
    order: state.order,
    limit: state.limit,
    page: 1
  };
}

/** 转成 API 参数。空串一律省略，不发 `?account=`。 */
export function toListParams(state: UserQueryState) {
  const trim = (value: string) => (value.trim() ? value.trim() : undefined);
  let integralMin = state.integralMin.trim() ? Number(state.integralMin) : undefined;
  let integralMax = state.integralMax.trim() ? Number(state.integralMax) : undefined;
  // 上下限填反了按区间理解，不让列表因为一个顺序问题报错
  if (integralMin !== undefined && integralMax !== undefined && integralMin > integralMax) {
    [integralMin, integralMax] = [integralMax, integralMin];
  }
  return {
    keyword: trim(state.keyword),
    account: trim(state.account),
    nickname: trim(state.nickname),
    email: trim(state.email),
    phone: trim(state.phone),
    inviteCode: trim(state.inviteCode),
    registerIp: trim(state.registerIp),
    markcode: trim(state.markcode),
    customId: trim(state.customId),
    region: trim(state.region),
    vip: state.vip || undefined,
    integralMin,
    integralMax,
    enabled: state.status === "all" ? undefined : state.status === "enabled",
    // 地址栏里保留纯日期，发给后端前换成浏览器时区当天的起止时刻
    createdFrom: fromLocalDateValue(state.createdFrom.trim(), "start"),
    createdTo: fromLocalDateValue(state.createdTo.trim(), "end"),
    sort: state.sort,
    order: state.order,
    page: state.page,
    limit: state.limit
  };
}

export type ActiveFilter = { key: keyof UserQueryState; label: string; value: string };

const STATUS_LABEL: Record<StatusFilter, string> = { all: "全部", enabled: "正常", disabled: "受限" };

/** 当前生效的筛选条件，用于「已筛」胶囊。分页与排序不算筛选。 */
export function activeFilters(state: UserQueryState): ActiveFilter[] {
  const list: ActiveFilter[] = [];
  if (state.keyword.trim()) list.push({ key: "keyword", label: "搜索", value: state.keyword.trim() });
  if (state.status !== "all") list.push({ key: "status", label: "状态", value: STATUS_LABEL[state.status] });
  if (state.vip) {
    list.push({ key: "vip", label: "会员", value: VIP_OPTIONS.find((option) => option.value === state.vip)?.label ?? state.vip });
  }
  for (const field of PRECISE_FIELDS) {
    const value = state[field.key].trim();
    if (value) list.push({ key: field.key, label: field.label, value });
  }
  if (state.region.trim()) list.push({ key: "region", label: "属地", value: state.region.trim() });
  if (state.integralMin || state.integralMax) {
    list.push({ key: "integralMin", label: "积分", value: integralRangeLabel(state.integralMin, state.integralMax) });
  }
  if (state.createdFrom || state.createdTo) {
    list.push({ key: "createdFrom", label: "注册于", value: `${state.createdFrom || "不限"} ~ ${state.createdTo || "至今"}` });
  }
  return list;
}

export function integralRangeLabel(min: string, max: string) {
  const format = (value: string) => Number(value).toLocaleString("zh-CN");
  if (min && max) return `${format(min)} ~ ${format(max)}`;
  if (min) return `≥ ${format(min)}`;
  if (max) return `≤ ${format(max)}`;
  return "不限";
}

/** 清掉某一条筛选。成对的条件（日期、积分）成对清。 */
export function clearFilter(state: UserQueryState, key: keyof UserQueryState): UserQueryState {
  if (key === "createdFrom" || key === "createdTo") return { ...state, createdFrom: "", createdTo: "", page: 1 };
  if (key === "integralMin" || key === "integralMax") return { ...state, integralMin: "", integralMax: "", page: 1 };
  if (key === "status") return { ...state, status: "all", page: 1 };
  if (key === "vip") return { ...state, vip: "", page: 1 };
  return { ...state, [key]: "", page: 1 };
}

export function clearAllFilters(state: UserQueryState): UserQueryState {
  return {
    ...DEFAULT_QUERY,
    appKey: state.appKey,
    sort: state.sort,
    order: state.order,
    limit: state.limit
  };
}

// ── 用户展示 ──────────────────────────

export function initials(nickname?: string | null, account?: string | null) {
  return String(nickname || account || "U").trim().slice(0, 2).toUpperCase();
}

export function displayName(user: Pick<AdminAppUserItem, "nickname" | "account" | "id">) {
  return user.nickname || user.account || `用户 ${user.id}`;
}

function validDate(value?: string | null) {
  if (!value) return null;
  const date = new Date(value);
  // Go 零值时间序列化成 0001-01-01
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() <= 1) return null;
  return date;
}

export function fmtTime(value?: string | null) {
  const date = validDate(value);
  if (!date) return "—";
  return date.toLocaleString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

export function fmtDate(value?: string | null) {
  const date = validDate(value);
  if (!date) return "—";
  return date.toLocaleDateString("zh-CN", { year: "numeric", month: "2-digit", day: "2-digit" });
}

export function relativeTime(value?: string | null) {
  const date = validDate(value);
  if (!date) return "—";
  const diff = Date.now() - date.getTime();
  if (diff < 60_000) return "刚刚";
  if (diff < 3_600_000) return `${Math.round(diff / 60_000)} 分钟前`;
  if (diff < 86_400_000) return `${Math.round(diff / 3_600_000)} 小时前`;
  if (diff < 86_400_000 * 30) return `${Math.round(diff / 86_400_000)} 天前`;
  return fmtDate(value);
}

/**
 * 会员状态。永久会员（vipLifetimeAt 非空）优先：它没有到期时间，
 * vipExpireAt 此时要么为空、要么只是另买的限时那条线的到期时间。
 */
export function vipState(item: Pick<AdminAppUserItem, "vipExpireAt" | "vipLifetimeAt">): "none" | "lifetime" | "active" | "expired" {
  if (item.vipLifetimeAt) return "lifetime";
  const date = validDate(item.vipExpireAt);
  if (!date) return "none";
  return date.getTime() > Date.now() ? "active" : "expired";
}

/** 省市相同（直辖市）时只写一次，避免出现「北京 北京」 */
export function regionLabel(province?: string | null, city?: string | null) {
  const p = (province || "").trim();
  const c = (city || "").trim();
  if (!p) return c;
  if (!c || c === p) return p;
  return `${p} ${c}`;
}

export function formatCount(value?: number | null) {
  return (value ?? 0).toLocaleString("zh-CN");
}

// ── 日期工具 ──────────────────────────

export function toDateInput(date: Date) {
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

export function parseDateInput(value: string): Date | undefined {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return undefined;
  const date = new Date(`${value}T00:00:00`);
  return Number.isNaN(date.getTime()) ? undefined : date;
}

export const DATE_PRESETS = [
  { key: "today", label: "今天", days: 0 },
  { key: "7d", label: "近 7 天", days: 6 },
  { key: "30d", label: "近 30 天", days: 29 },
  { key: "90d", label: "近 90 天", days: 89 }
] as const;

export function presetRange(days: number) {
  const to = new Date();
  const from = new Date();
  from.setDate(from.getDate() - days);
  return { createdFrom: toDateInput(from), createdTo: toDateInput(to) };
}

/** 当前日期范围恰好是哪一个预设（今天 / 近 N 天），用于高亮预设按钮 */
export function matchedDatePreset(from: string, to: string) {
  if (!from || !to) return null;
  return DATE_PRESETS.find((preset) => {
    const range = presetRange(preset.days);
    return range.createdFrom === from && range.createdTo === to;
  })?.key ?? null;
}
