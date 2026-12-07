import { apiRequest, buildQuery } from "@/lib/api/client";

/**
 * 用户号码 API（管理端，docs/user-number.md「管理端接口」）。
 *
 * 类型与后端 internal/domain/usernumber/*.go、internal/service/user_number_service.go 逐字段对应。
 * 号码在请求里一律用字符串传（避免长号在 JS 里被当成数字处理），响应里是整数（≤ 12 位，number 精确）。
 *
 * 权限：读 `app:number:read`，改设置、保留号与巡检 `app:number:write`，
 * 指定 / 回滚 / 调权益 / 收回 / 结束冷却 / 改为永久持有 `app:number:grant`。
 *
 * 号码 1–12 位：1–4 位是短号（短号设置管开放与配额），5–12 位是普通区（minLength / maxLength 管）。
 */

const base = (appKey: string) => `/api/admin/apps/${encodeURIComponent(appKey)}/numbers`;

export const NUMBER_READ = "app:number:read";
export const NUMBER_WRITE = "app:number:write";
export const NUMBER_GRANT = "app:number:grant";

// ── 等级 ──

export type NumberTierSpec = {
  level: number;
  key: string;
  name: string;
  /** 建议主色（#RRGGBB） */
  color: string;
};

/**
 * 五级的本地兜底，与 usernumber.Tiers() 一致。目录接口回来前、以及奖励编辑器里
 * 「靓号券等级」下拉（不值得为它单独请求号码目录）都用这一份。
 */
export const NUMBER_TIERS: NumberTierSpec[] = [
  { level: 0, key: "common", name: "普通", color: "#7A8594" },
  { level: 1, key: "fine", name: "精品", color: "#2F9E6E" },
  { level: 2, key: "rare", name: "稀有", color: "#2F6FDE" },
  { level: 3, key: "legend", name: "传说", color: "#8B4BDB" },
  { level: 4, key: "supreme", name: "至尊", color: "#D4A017" }
];

/** 靓号券可选的等级（1–4） */
export const NUMBER_TICKET_LEVELS = NUMBER_TIERS.filter((tier) => tier.level > 0);

export function numberTierOf(level?: number | null): NumberTierSpec {
  const index = Math.max(0, Math.min(NUMBER_TIERS.length - 1, Math.round(level ?? 0)));
  return NUMBER_TIERS[index];
}

/** 靓号券名称：「稀有靓号券」 */
export function numberTicketName(level?: number | null) {
  return `${numberTierOf(level && level > 0 ? level : 1).name}靓号券`;
}

/** 权益中文名，与 usernumber.RightName 同一口径 */
export function numberRightName(kind: string, level = 0) {
  switch (kind) {
    case "change":
      return "改号卡";
    case "draw":
      return "摇号次数";
    case "boost":
      return "冷却加速卡";
    case "ticket":
      return numberTicketName(level);
  }
  return kind;
}

// ── 目录 ──

export type NumberRightKind = "change" | "ticket" | "draw" | "boost";

export type NumberPattern = {
  key: string;
  name: string;
  example: string;
  defaultTier: number;
  /** 本应用里实际落在哪一级；-1 停用 */
  tier: number;
};

export type NumberRight = {
  kind: NumberRightKind;
  level: number;
  name: string;
  balance: number;
  earned: number;
  used: number;
};

export type NumberRights = {
  change: number;
  draw: number;
  /** 冷却加速卡余额（老后端没有这个字段） */
  boost?: number;
  tickets: NumberRight[] | null;
  items: NumberRight[] | null;
};

export type NumberKeyLabel = { key: string; label: string };

/** 一类人（对照表的一列）：key 为 all / nonmember / member / lifetime / tier:12 */
export type NumberAudience = {
  key: string;
  audience: NumberAudienceKind;
  tierId?: number;
  label: string;
};

/** 号码规则编辑器的目录（UserNumberRuleCatalog） */
export type NumberRuleCatalog = {
  matcherKinds: NumberKeyLabel[];
  anchors: NumberKeyLabel[];
  birthdays: NumberKeyLabel[];
  /** 所有人、非会员、任意会员、永久会员，再加本应用的每个会员档位 */
  audiences: NumberAudience[];
  costKinds: NumberKeyLabel[];
  retentions: NumberKeyLabel[];
  maxRules: number;
};

export type NumberLimits = {
  hardMinLength: number;
  hardMaxLength: number;
  minDefaultLength: number;
  /** 普通号最短位数（minLength 的下限，5）；老后端没有 */
  regularMinLength?: number;
  /** 短号最长位数（4）；老后端没有 */
  shortMaxLength?: number;
};

export type NumberCatalog = {
  tiers: NumberTierSpec[];
  patterns: NumberPattern[];
  rights: NumberRight[];
  origins: Array<{ key: string; label: string }>;
  limits: NumberLimits;
  /** 老后端没有 */
  rules?: NumberRuleCatalog;
};

/** 号码的硬边界与分区，目录回来前用这一份（与 usernumber 的常量一致） */
export const NUMBER_LIMITS = {
  hardMinLength: 1,
  hardMaxLength: 12,
  minDefaultLength: 8,
  regularMinLength: 5,
  shortMaxLength: 4
} as const;

/** 号码格式：1–12 位纯数字，首位可以是 0（"007" 与 "7" 是两个号） */
export const NUMBER_PATTERN = /^\d{1,12}$/;

// ── 号码规则（internal/domain/usernumber/rules.go） ──

export type NumberMatcherKind = "length" | "pattern" | "tail" | "prefix" | "contains" | "template" | "birthday" | "regex";
export type NumberAnchor = "tail" | "head" | "full" | "any";
export type NumberBirthdayFormat = "mmdd" | "yymmdd" | "yyyymmdd";
export type NumberAudienceKind = "all" | "nonmember" | "member" | "lifetime" | "tier";
export type NumberCostKind = "default" | "free" | "right" | "points";
export type NumberRetentionMode = "inherit" | "keep" | "reclaim";
export type NumberIssueLevel = "error" | "warning" | "info";

/** 一条规则覆盖哪些号码；lengths 对任何种类都是附加条件（空表示不限位数） */
export type NumberMatcher = {
  kind: NumberMatcherKind | string;
  lengths?: number[] | null;
  patterns?: string[] | null;
  values?: string[] | null;
  template?: string;
  anchor?: NumberAnchor | string;
  format?: NumberBirthdayFormat | string;
  regex?: string;
};

/** 取得一个号码要花什么 */
export type NumberCost = {
  kind: NumberCostKind | string;
  /** kind=right 时：change / ticket / draw */
  right?: string;
  /** kind=right 且 right=ticket 时 1–4 */
  level?: number;
  /** 权益张数或积分数 */
  amount?: number;
};

/** 规则对一类人的对照：能不能自选、能不能摇到、自选花什么 */
export type NumberAccess = {
  audience: NumberAudienceKind | string;
  tierId?: number;
  pick: boolean;
  draw: boolean;
  /** 大于 0 时摇号会按这个权重专门造这条规则的号（与等级权重同一量纲、乘号运） */
  drawWeight?: number;
  cost: NumberCost;
};

export type NumberRetention = {
  mode: NumberRetentionMode | string;
  /** 收回前的宽限天数（0 为下一轮巡检即收回） */
  graceDays?: number;
};

export type NumberRule = {
  id: string;
  name: string;
  enabled: boolean;
  match: NumberMatcher;
  /** 命中这条规则的号码算几级；不写表示按规律判 */
  tier?: number | null;
  /** 独占：命中的号码只有对照里的人能拿 */
  exclusive: boolean;
  access: NumberAccess[] | null;
  retention: NumberRetention;
  note?: string;
};

/** 档位方案：一类人的换号冷却（一个人命中多条时取最短的） */
export type NumberProfile = {
  audience: NumberAudienceKind | string;
  tierId?: number;
  cooldownDays: number;
};

/** 短号（1–4 位） */
export type NumberShortPolicy = {
  enabled: boolean;
  /** 开放哪几种位数（1–4） */
  lengths?: number[] | null;
  /** 物品发放「指定号码」可以发短号 */
  grant: boolean;
  /** 各位数配额：下标 0 是 1 位，依此类推；0 不限 */
  quotas: number[];
  /** 短号申请（用户提交、管理员审核发放）；老后端没有 */
  apply?: NumberShortApplyPolicy;
};

/** 短号申请的设置（与 short.enabled / lengths 互相独立） */
export type NumberShortApplyPolicy = {
  enabled: boolean;
  /** 开放申请的位数（1–4） */
  lengths: number[];
  /** 提交后号码锁定几天（1–30），到期没处理自动过期 */
  holdDays: number;
  /** 不发放后隔几小时才能再申请（0–720，0 不限） */
  rejectCooldownHours: number;
  /** 谁能申请（受众同号码规则，缺省所有人）；不在受众里的人看不到申请入口，老后端没有 */
  audience?: NumberAudienceKind;
  /** 受众为 tier 时的会员档位 */
  tierId?: number;
};

export function defaultShortApplyPolicy(): NumberShortApplyPolicy {
  return { enabled: false, lengths: [1, 2, 3, 4], holdDays: 7, rejectCooldownHours: 24, audience: "all" };
}

/** 判定号码规则用的会员事实 */
export type NumberMembership = {
  member: boolean;
  lifetime: boolean;
  tiers?: number[] | null;
};

/** 一条体检结论 */
export type NumberIssue = {
  level: NumberIssueLevel;
  ruleId?: string;
  message: string;
};

// ── 设置 ──

export type NumberSettings = {
  enabled: boolean;
  minLength: number;
  maxLength: number;
  defaultLength: number;
  selfPick: boolean;
  cooldownDays: number;
  /** 一张冷却加速卡缩短几小时冷却；0 为一张直接结束冷却 */
  boostHours?: number;
  freezeDays: number;
  drawCandidates: number;
  drawHoldMinutes: number;
  /** 下标即等级 */
  drawWeights: number[];
  luckSpread: number;
  luckSupreme: boolean;
  /** 规律落在哪一级的覆盖（-1 停用）；不写的用默认 */
  patternTiers?: Record<string, number> | null;
  /** 短号（1–4 位）的开放、配额与发放；老后端没有 */
  short?: NumberShortPolicy;
  /** 号码规则，列表顺序即优先级 */
  rules?: NumberRule[] | null;
  /** 档位方案：按受众覆盖换号冷却 */
  profiles?: NumberProfile[] | null;
  /** 失去规则资格后已持有号码的默认处理（keep / reclaim） */
  retention?: NumberRetention;
  /** 首位为 0 的号码（含一位的 0）：allow 用户能自选与摇到、admin 只能由管理员指定、deny 谁都拿不到；老后端没有 */
  leadingZero?: NumberLeadingZero;
  /** 由规则推出的发号排除正则（Postgres 语法），只读：保存时后端重算 */
  readonly plainDeny?: string[] | null;
  updatedBy?: string;
  updatedAt?: string | null;
};

export function defaultNumberSettings(): NumberSettings {
  return {
    enabled: true,
    minLength: 5,
    maxLength: 12,
    defaultLength: 9,
    selfPick: true,
    cooldownDays: 7,
    boostHours: 0,
    freezeDays: 90,
    drawCandidates: 6,
    drawHoldMinutes: 15,
    drawWeights: [70, 20, 7, 2.5, 0.5],
    luckSpread: 0.3,
    luckSupreme: true,
    patternTiers: null,
    short: defaultShortPolicy(),
    rules: [],
    profiles: [],
    retention: { mode: "keep" },
    leadingZero: "allow"
  };
}

export type NumberLeadingZero = "allow" | "admin" | "deny";

export const LEADING_ZERO_OPTIONS: { value: NumberLeadingZero; label: string; hint: string }[] = [
  { value: "allow", label: "开放", hint: "用户能自选、能摇到（按「零字头号」规律的等级，默认精品；规则照常生效）" },
  { value: "admin", label: "只能管理员指定", hint: "用户查号会看到「只能由管理员指定」，后台指定、保留与物品发放照常" },
  { value: "deny", label: "不开放", hint: "谁都拿不到，已经持有的人不受影响" }
];

/** 号码首位是 0（含一位的 "0"）。 */
export function hasLeadingZero(number: string | null | undefined): boolean {
  return !!number && number.charCodeAt(0) === 48;
}

export function defaultShortPolicy(): NumberShortPolicy {
  return { enabled: false, lengths: [], grant: false, quotas: [0, 0, 0, 0], apply: defaultShortApplyPolicy() };
}

// ── 总览 ──

export type NumberHoldKind = "reserved" | "frozen" | "candidate" | "apply";

export type NumberOverview = {
  users: number;
  numbered: number;
  byTier: Array<{ tier: number; count: number }> | null;
  changesToday: number;
  changes7d: number;
  drawsToday: number;
  openDraws: number;
  holds: Partial<Record<NumberHoldKind, number>> | null;
  outstanding: NumberRight[] | null;
};

// ── 记录 ──

export type NumberCandidate = {
  /** 号码是数字串：首位可以是 0（"007" 与 "7" 是两个号），不要转成数字 */
  number: string;
  tier: number;
  patterns?: string[] | null;
  /** 这个候选号归哪条号码规则（默认规则为空） */
  rule?: string;
};

export type NumberDrawStatus = "open" | "picked" | "discarded" | "expired";

export type NumberDraw = {
  id: number;
  appid: number;
  userId: number;
  candidates: NumberCandidate[] | null;
  luck: number;
  status: NumberDrawStatus;
  picked?: string | null;
  createdAt: string;
  expiresAt: string;
  closedAt?: string | null;
};

export type NumberHistorySource =
  | "initial"
  | "change"
  | "ticket"
  | "draw"
  | "frozen"
  | "admin"
  | "grant"
  | "rollback"
  | "rule"
  | "reclaim";

export type NumberHistory = {
  id: number;
  appid: number;
  userId: number;
  oldNumber?: string | null;
  newNumber: string;
  tier: number;
  source: NumberHistorySource | string;
  rightKind?: string;
  rightLevel: number;
  drawId?: number | null;
  /** 按哪条号码规则取得（默认规则、管理员指定、发放、回滚为空） */
  ruleId?: string;
  operator?: string;
  note?: string;
  createdAt: string;
  account?: string;
  nickname?: string;
};

export type NumberLedgerEntry = {
  id: number;
  appid: number;
  userId: number;
  kind: NumberRightKind | string;
  level: number;
  name: string;
  delta: number;
  balanceAfter: number;
  origin: string;
  originLabel: string;
  ref?: string;
  title?: string;
  operator?: string;
  createdAt: string;
  account?: string;
  nickname?: string;
};

export type NumberHold = {
  appid: number;
  number: string;
  kind: NumberHoldKind;
  tier: number;
  userId?: number | null;
  drawId?: number | null;
  note?: string;
  expiresAt?: string | null;
  createdBy?: string;
  createdAt: string;
};

export type NumberPage<T> = { items: T[] | null; total: number; page: number; limit: number };

export type NumberListParams = { userId?: number; kind?: string; page?: number; limit?: number };

// ── 查号与用户 ──

export type NumberInspect = {
  number: string;
  tier: number;
  tierName: string;
  patterns: string[] | null;
  valid: boolean;
  patternNames: string[] | null;
  ownerId?: number;
  ownerAccount?: string;
  ownerName?: string;
  hold?: NumberHold | null;
};

/** 今日号运（抽奖每日运气的同一模型）；没开号运时只有 odds / baseOdds */
export type NumberLuck = {
  factor?: number;
  percentile?: number;
  level?: string;
  title?: string;
  message?: string;
  low?: number;
  high?: number;
  resetsAt?: string;
  supreme?: unknown;
  odds: number[];
  baseOdds: number[];
};

export type NumberAdminUser = {
  userId: number;
  number: string;
  tier: number;
  tierName: string;
  patterns: string[] | null;
  patternNames: string[] | null;
  changedAt?: string | null;
  nextChangeAt?: string | null;
  rights: NumberRights;
  draw?: NumberDraw | null;
  frozen: NumberHold[] | null;
  history: NumberHistory[] | null;
  luck: NumberLuck;
  /** 以下是号码规则带来的字段，老后端没有 */
  membership?: NumberMembership;
  /** 名下仍生效的会员档位（带名字） */
  tiers?: NumberAudience[] | null;
  /** 他的换号冷却天数（档位方案覆盖后） */
  cooldownDays?: number;
  /** 当前号码按哪条规则取得 */
  rule?: NumberRuleBrief | null;
  /** 那条规则生效的保留策略 */
  retention?: NumberRetention | null;
  /** 此刻还在不在规则的对照里 */
  qualified?: boolean;
  /** 收回时间（失去资格后宽限期的终点） */
  lapseAt?: string | null;
  /** 他现在能用的号码规则 */
  access?: NumberAccessView[] | null;
  /** 积分余额 */
  points?: number;
};

export type NumberReserveResult = { reserved: string[] | null; skipped: string[] | null };

// ── 规则的视图、预览、统计、库存、日志 ──

/** 一条规则的简要（号码按它取得时展示）；exists=false 是已删除的规则，只剩 ID */
export type NumberRuleBrief = {
  id: string;
  name: string;
  match?: string;
  enabled: boolean;
  exists: boolean;
};

/** 一条对某个人生效的号码规则 */
export type NumberAccessView = {
  rule: string;
  name: string;
  match: string;
  tier?: number | null;
  pick: boolean;
  draw: boolean;
  cost: NumberCost;
  costLabel: string;
  /** 这条对照的受众（「SVIP」「任意会员」） */
  audience: string;
  lengths?: number[] | null;
};

export type NumberPreviewRequest = {
  /** 草稿；不传时用已保存的 */
  settings?: NumberSettings | null;
  number?: string;
  /** 管理端主键：按这个人此刻的会员事实再判一次 */
  userId?: number;
};

/** 一类人（或一个人）对这个号码的结论 */
export type NumberPreviewCell = NumberAudience & {
  /** short_closed / length / rule / admin_only；能拿时为空 */
  blocked?: string;
  message: string;
  rule?: string;
  ruleName?: string;
  pick: boolean;
  draw: boolean;
  cost?: NumberCost | null;
  costLabel?: string;
  cooldownDays: number;
  retention?: NumberRetention | null;
};

/** 命中这个号码的一条规则 */
export type NumberRuleHit = {
  rule: string;
  name: string;
  /** 优先级（1 起） */
  priority: number;
  exclusive: boolean;
  tier?: number | null;
  audiences: string[] | null;
};

export type NumberPreviewNumber = {
  number: string;
  length: number;
  short: boolean;
  tier: number;
  tierName: string;
  /** 等级由哪条规则覆盖 */
  tierRule?: string;
  patterns: string[] | null;
  patternNames: string[] | null;
  matched: NumberRuleHit[] | null;
  matrix: NumberPreviewCell[] | null;
  user?: NumberPreviewCell | null;
  /** 能不能被当成默认号发给新用户（只对默认位数有意义） */
  plainDefault: boolean;
  ownerId?: number;
  ownerAccount?: string;
  hold?: NumberHold | null;
};

export type NumberPreview = {
  issues: NumberIssue[] | null;
  plainDeny: string[] | null;
  columns: NumberAudience[] | null;
  number?: NumberPreviewNumber | null;
};

export type NumberRuleStat = {
  rule: string;
  name: string;
  exists: boolean;
  enabled: boolean;
  /** 正按这条规则持有号码的人数 */
  holders: number;
  /** 等待收回的人数 */
  lapsing: number;
  taken7d: number;
  takenTotal: number;
};

export type NumberInventoryRow = {
  length: number;
  inUse: number;
  reserved: number;
  frozen: number;
  candidate: number;
  /** 短号申请审核中锁住的；老后端没有 */
  applied?: number;
  /** 这个位数的号码总数（首位可以是 0 时是 10 的位数次方） */
  space: number;
  /** 在用的号码里首位为 0 的个数；老后端没有 */
  leadingZero?: number;
  short: boolean;
  /** 对用户开放（短号看短号设置，普通号看位数范围） */
  open: boolean;
  /** 短号配额（0 不限） */
  quota: number;
  /** 配额还剩多少；-1 不限 */
  remaining: number;
};

export type NumberSettingsLog = {
  id: number;
  operator: string;
  summary: string[] | null;
  before: NumberSettings;
  after: NumberSettings;
  createdAt: string;
};

export type NumberBulkReserveRequest = {
  /** 1–4 位里要保留的位数 */
  lengths: number[];
  /** 只保留命中这条规则（已保存的设置里）的号；空为这些位数的全部空闲号 */
  rule?: string;
  note?: string;
  expiresAt?: string | null;
};

export type NumberSweepResult = { checked: number; lapsing: number; restored: number; reclaimed: number };

// ── 请求 ──

export function getNumberCatalog(token: string, appKey: string) {
  return apiRequest<NumberCatalog>(`${base(appKey)}/catalog`, { token });
}

export function getNumberOverview(token: string, appKey: string) {
  return apiRequest<NumberOverview>(`${base(appKey)}/overview`, { token });
}

export function getNumberSettings(token: string, appKey: string) {
  return apiRequest<NumberSettings>(`${base(appKey)}/settings`, { token });
}

/** 整份替换 */
export function saveNumberSettings(token: string, appKey: string, settings: NumberSettings) {
  return apiRequest<NumberSettings>(`${base(appKey)}/settings`, {
    method: "PUT",
    token,
    body: JSON.stringify(settings)
  });
}

/** 用一份未保存的设置试算某个号运下各级的概率（百分比，下标即等级） */
export function previewNumberOdds(token: string, appKey: string, settings: NumberSettings, luck: number) {
  return apiRequest<{ odds: number[]; luck: number }>(`${base(appKey)}/settings/odds`, {
    method: "POST",
    token,
    body: JSON.stringify({ settings, luck })
  });
}

export function inspectNumber(token: string, appKey: string, number: string) {
  return apiRequest<NumberInspect>(`${base(appKey)}/inspect${buildQuery({ number })}`, { token });
}

export function getNumberUser(token: string, appKey: string, userId: number) {
  return apiRequest<NumberAdminUser>(`${base(appKey)}/users/${userId}`, { token });
}

/** 指定号码：不扣权益、不看冷却；force 可以拿保留号、别人的冻结号与候选号（仍不能抢正在用的号） */
export function assignNumber(token: string, appKey: string, userId: number, payload: { number: string; force: boolean; note?: string }) {
  return apiRequest<NumberHistory>(`${base(appKey)}/users/${userId}/assign`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 回到某次换号之前的号码 */
export function rollbackNumber(token: string, appKey: string, userId: number, historyId: number) {
  return apiRequest<NumberHistory>(`${base(appKey)}/users/${userId}/rollback`, {
    method: "POST",
    token,
    body: JSON.stringify({ historyId })
  });
}

/** 调整权益余额：delta 为正发放、为负扣减（扣成负数 42953） */
export function adjustNumberRight(
  token: string,
  appKey: string,
  userId: number,
  payload: { kind: NumberRightKind; level: number; delta: number; note?: string }
) {
  return apiRequest<NumberRights>(`${base(appKey)}/users/${userId}/rights`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

export function listNumberHistory(token: string, appKey: string, params: NumberListParams) {
  return apiRequest<NumberPage<NumberHistory>>(`${base(appKey)}/history${buildQuery(params)}`, { token });
}

export function listNumberLedger(token: string, appKey: string, params: NumberListParams) {
  return apiRequest<NumberPage<NumberLedgerEntry>>(`${base(appKey)}/ledger${buildQuery(params)}`, { token });
}

export function listNumberDraws(token: string, appKey: string, params: NumberListParams) {
  return apiRequest<NumberPage<NumberDraw>>(`${base(appKey)}/draws${buildQuery(params)}`, { token });
}

export function listNumberHolds(token: string, appKey: string, params: NumberListParams) {
  return apiRequest<NumberPage<NumberHold>>(`${base(appKey)}/holds${buildQuery(params)}`, { token });
}

/** 保留一批号码（≤ 500，有人在用或格式不对的跳过）；expiresAt 为 RFC 3339，留空长期保留 */
export function reserveNumbers(token: string, appKey: string, payload: { numbers: string[]; note?: string; expiresAt?: string | null }) {
  return apiRequest<NumberReserveResult>(`${base(appKey)}/holds`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 删掉一条占用：保留号放出、冻结提前解除、候选释放 */
export function releaseNumberHold(token: string, appKey: string, number: string) {
  return apiRequest<null>(`${base(appKey)}/holds/${encodeURIComponent(String(number))}`, { method: "DELETE", token });
}

// ── 号码规则 ──

/** 体检一份（可以是未保存的）设置，并给出一个号码对每类人、对一个具体用户的结论。只算不写 */
export function previewNumberRules(token: string, appKey: string, payload: NumberPreviewRequest) {
  return apiRequest<NumberPreview>(`${base(appKey)}/settings/preview`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 设置改动日志（带改动前后的整份设置） */
export function listNumberSettingsLog(token: string, appKey: string, params: { page?: number; limit?: number }) {
  return apiRequest<NumberPage<NumberSettingsLog>>(`${base(appKey)}/settings/log${buildQuery(params)}`, { token });
}

/** 按规则统计：持有人数、等待收回、近 7 天与累计换上次数 */
export function getNumberRuleStats(token: string, appKey: string) {
  return apiRequest<{ items: NumberRuleStat[] | null }>(`${base(appKey)}/rules/stats`, { token });
}

/** 1–12 位各位数的库存：在用、保留、冻结、候选，短号开放与配额 */
export function getNumberInventory(token: string, appKey: string) {
  return apiRequest<{ items: NumberInventoryRow[] | null }>(`${base(appKey)}/inventory`, { token });
}

/** 按位数（可再按规则筛）一次保留一批短号 */
export function bulkReserveNumbers(token: string, appKey: string, payload: NumberBulkReserveRequest) {
  return apiRequest<NumberReserveResult>(`${base(appKey)}/holds/bulk`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 立即跑一轮本应用的保留策略巡检（平时十分钟一轮） */
export function sweepNumberRetention(token: string, appKey: string) {
  return apiRequest<NumberSweepResult>(`${base(appKey)}/retention/sweep`, { method: "POST", token });
}

/** 收回号码：换成默认位数的普通号，旧号冻结给本人 */
export function reclaimNumber(token: string, appKey: string, userId: number, payload: { note?: string }) {
  return apiRequest<NumberHistory>(`${base(appKey)}/users/${userId}/reclaim`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}

/** 结束当前的换号冷却 */
export function resetNumberCooldown(token: string, appKey: string, userId: number) {
  return apiRequest<null>(`${base(appKey)}/users/${userId}/cooldown/reset`, { method: "POST", token });
}

/** 当前号码脱离规则，不再受保留策略约束（改为永久持有） */
export function exemptNumberRetention(token: string, appKey: string, userId: number) {
  return apiRequest<null>(`${base(appKey)}/users/${userId}/retention/exempt`, { method: "POST", token });
}

// ── 短号申请（docs/user-number.md「短号申请」） ──

export type NumberApplicationStatus = "pending" | "approved" | "rejected" | "withdrawn" | "expired";

/** 审核列表的一行：申请本身 + 申请人的资料与历史 */
export type NumberApplication = {
  id: number;
  appid: number;
  /** 申请人（注销或删除后为 0） */
  userId: number;
  number: string;
  tier: number;
  tierName: string;
  /** 提交时的号码 */
  fromNumber: string;
  reason: string;
  status: NumberApplicationStatus;
  statusText: string;
  /** 不发放的原因或发放时的备注 */
  decisionNote?: string;
  decidedBy?: string;
  decidedAt?: string | null;
  expiresAt: string;
  createdAt: string;
  updatedAt: string;
  account: string;
  nickname: string;
  avatar?: string;
  /** 申请人此刻的号码与等级 */
  currentNumber: string;
  currentTier: number;
  currentTierName: string;
  enabled: boolean;
  registeredAt?: string | null;
  level: number;
  /** 名下仍生效的会员档位 */
  tiers: NumberAudience[] | null;
  lifetime: boolean;
  /** 在本应用的申请总数、发放过几次、没发放过几次（含本条） */
  applied: number;
  approved: number;
  rejected: number;
  /** 封禁记录条数（含已解除）与此刻是否封禁中 */
  bans: number;
  activeBan: boolean;
  /** 与他用过同一台设备的其他账号里，有几个人有待审核的申请 */
  sameDevicePending: number;
};

export type NumberApplicationPage = {
  items: NumberApplication[] | null;
  total: number;
  page: number;
  limit: number;
  counts: Partial<Record<NumberApplicationStatus, number>>;
  statuses: Array<{ key: NumberApplicationStatus; label: string }> | null;
  policy: NumberShortApplyPolicy;
};

export type NumberApplicationListParams = {
  status?: NumberApplicationStatus | "";
  q?: string;
  page?: number;
  limit?: number;
};

export type NumberApplicationBatchResult = {
  done: number[] | null;
  failed: Array<{ id: number; message: string }> | null;
};

/** 审核列表：不带状态时待审核的排前面、按提交先后 */
export function listNumberApplications(token: string, appKey: string, params: NumberApplicationListParams) {
  return apiRequest<NumberApplicationPage>(`${base(appKey)}/applications${buildQuery(params)}`, { token });
}

/** 发放：换上申请的号（不扣权益、不看冷却，旧号冻结给本人），发站内信 */
export function approveNumberApplication(token: string, appKey: string, id: number, note = "") {
  return apiRequest<NumberApplication>(`${base(appKey)}/applications/${id}/approve`, {
    method: "POST",
    token,
    body: JSON.stringify({ note })
  });
}

/** 不发放：原因必填并写进站内信，号码放出 */
export function rejectNumberApplication(token: string, appKey: string, id: number, note: string) {
  return apiRequest<NumberApplication>(`${base(appKey)}/applications/${id}/reject`, {
    method: "POST",
    token,
    body: JSON.stringify({ note })
  });
}

/** 批量发放或不发放（最多 100 条，逐条处理） */
export function batchNumberApplications(token: string, appKey: string, payload: { ids: number[]; action: "approve" | "reject"; note?: string }) {
  return apiRequest<NumberApplicationBatchResult>(`${base(appKey)}/applications/batch`, {
    method: "POST",
    token,
    body: JSON.stringify(payload)
  });
}
