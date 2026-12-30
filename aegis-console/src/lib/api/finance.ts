import { ApiError, apiRequest, buildQuery, joinApiUrl } from "./client";

/**
 * 交易中心的财务报表、对账与导出（docs/finance.md）。
 *
 * 金额一律是「元」的两位小数字符串，与订单、流水接口同一口径，前端按分计算；
 * 比率是 0–1 的小数。没有可比基数时 change / share 不返回，不当成 0。
 */

const base = (appKey: string) => `/api/admin/apps/${appKey}/commerce`;

export type FinanceCompare = "previous" | "year";
export type FinanceGranularity = "day" | "week" | "month";
export type FinanceFormat = "xlsx" | "csv" | "pdf";
export type FinanceDataset = "orders" | "refunds" | "wallet" | "vip";
export type FinanceSection = FinanceDataset | "reconcile";

export type FinanceQuery = {
  /** YYYY-MM-DD，含首尾两天 */
  start: string;
  end: string;
  tz: string;
  granularity?: FinanceGranularity;
  currency?: string;
  compare?: FinanceCompare;
};

export type FinanceMoney = { value: string; previous: string; change?: number; spark?: string[] };
export type FinanceNumber = { value: number; previous?: number; change?: number; spark?: number[] };

export type FinanceMoneyKey =
  | "gross"
  | "collected"
  | "refunds"
  | "fees"
  | "tax"
  | "net"
  | "discount"
  | "avgOrder"
  | "arppu"
  | "balancePaid"
  | "recognized"
  | "walletBalance";

export type FinanceNumberKey =
  | "orders"
  | "payers"
  | "newPayers"
  | "refundCount"
  | "refundRate"
  | "feeRate"
  | "netMargin"
  | "successRate"
  | "repeatRate";

export type FinanceStatementLine = {
  key: string;
  label: string;
  kind: "item" | "subtotal" | "total";
  current: string;
  previous: string;
  change?: number;
  share?: number;
};

export type FinanceStatement = {
  key: "cash" | "accrual";
  title: string;
  base: string;
  lines: FinanceStatementLine[];
};

export type FinancePeriod = {
  bucket: string;
  orders: number;
  payers: number;
  collected: string;
  refunds: string;
  fees: string;
  tax: string;
  net: string;
  discount: string;
  previousNet: string;
  cumulative: string;
};

export type FinanceChannel = {
  method: string;
  name: string;
  orders: number;
  payers: number;
  collected: string;
  refunds: string;
  fees: string;
  net: string;
  previous: string;
  change?: number;
  share?: number;
  refundRate?: number;
  feeRate?: number;
  /** 同期下单数，成功率的分母 */
  created: number;
  successRate?: number;
  /** 下单到付款的中位秒数 */
  paySeconds: number;
};

export type FinanceBreakdown = {
  key: string;
  label: string;
  purpose?: string;
  orders: number;
  payers: number;
  amount: string;
  refunds: string;
  net: string;
  share?: number;
  refundRate?: number;
};

export type FinancePromotion = {
  kind: "promotion" | "coupon";
  name: string;
  orders: number;
  discount: string;
  amount: string;
  /** 每让利 1 元带来的收款 */
  leverage?: number;
};

export type FinanceTopPayer = {
  userId: number;
  account: string;
  nickname: string;
  orders: number;
  amount: string;
  refunds: string;
  share?: number;
  lastPaidAt: string;
  new: boolean;
};

export type FinanceSegment = {
  key: string;
  label: string;
  users: number;
  orders: number;
  amount: string;
  share?: number;
};

export type FinanceWalletRow = {
  type: string;
  label: string;
  count: number;
  cash: string;
  bonus: string;
  total: string;
};

export type FinanceForecast = {
  horizon: number;
  points: Array<{ date: string; value: string; low: string; high: string }>;
  total: string;
  low: string;
  high: string;
  /** 近 7 天回测的平均误差 */
  error?: number;
};

export type FinanceTarget = {
  month: string;
  target: string;
  achieved: string;
  progress: number;
  projected: string;
  daysLeft: number;
  dailyNeeded: string;
};

export type FinanceInsight = {
  kind: "spike" | "drop" | "growth" | "decline";
  metric: string;
  bucket?: string;
  value: number;
  expected?: number;
  score?: number;
};

export type FinanceFeeRule = {
  /** 百分数：0.6 即 0.6% */
  rate: number;
  fixed: number;
  refundReturnsFee: boolean;
};

export type FinanceSettings = {
  fees: Record<string, FinanceFeeRule> | null;
  taxRate: number;
  monthlyTarget: number;
};

export type FinanceSettingsView = {
  settings: FinanceSettings;
  methods: Array<{ method: string; name: string }>;
};

export type FinanceWindow = {
  from: string;
  to: string;
  previousFrom: string;
  previousTo: string;
  timeZone: string;
  granularity: FinanceGranularity;
  days: number;
  buckets: string[];
  generatedAt: string;
};

export type FinanceReport = {
  window: FinanceWindow;
  compare: FinanceCompare;
  currency: string;
  currencies: Array<{ code: string; orders: number; amount: string }>;
  /** 余额只有一个币种，与报表币种不同时不计入 */
  walletIncluded: boolean;
  money: Record<FinanceMoneyKey, FinanceMoney>;
  numbers: Record<FinanceNumberKey, FinanceNumber>;
  statements: FinanceStatement[];
  periods: FinancePeriod[];
  channels: FinanceChannel[];
  purposes: FinanceBreakdown[];
  products: FinanceBreakdown[];
  promotions: FinancePromotion[];
  customers: {
    newPayers: number;
    returningPayers: number;
    newAmount: string;
    returningAmount: string;
    top: FinanceTopPayer[];
    concentration: Array<{ topShare: number; users: number; share: number }>;
    segments: FinanceSegment[];
  };
  amounts: Record<string, number>;
  histogram: Array<{ label: string; min: number; max: number; count: number }>;
  heatmap: { cells: number[][]; max: number; total: number };
  wallet: {
    currency: string;
    users: number;
    opening: FinanceWalletRow;
    rows: FinanceWalletRow[];
    closing: FinanceWalletRow;
    trend: string[];
  };
  forecast?: FinanceForecast;
  target?: FinanceTarget;
  insights: FinanceInsight[];
  settings: FinanceSettings;
};

export type FinanceCheckSample = {
  orderNo?: string;
  refundNo?: string;
  userId?: number;
  account?: string;
  amount: string;
  expected?: string;
  at: string;
};

export type FinanceCheck = {
  key: string;
  label: string;
  severity: "error" | "warning";
  count: number;
  amount: string;
  samples: FinanceCheckSample[];
};

export type FinanceReconciliation = { checkedAt: string; issues: number; checks: FinanceCheck[] };

export type FinanceMatch =
  | "matched"
  | "amount_mismatch"
  | "status_mismatch"
  | "missing_platform"
  | "missing_channel";

export type FinanceStatementRow = {
  result: FinanceMatch;
  orderNo: string;
  providerOrderNo: string;
  subject: string;
  platformAmount?: string;
  channelAmount?: string;
  difference: string;
  fee: string;
  status: string;
  paidAt?: string;
  line?: number;
};

export type FinanceStatementResult = {
  method: string;
  fileName: string;
  /** 识别出的列：用途 → 表头原文 */
  columns: Record<string, string>;
  rows: FinanceStatementRow[];
  counts: Partial<Record<FinanceMatch, number>>;
  platformTotal: string;
  channelTotal: string;
  difference: string;
  feeTotal: string;
  skippedLines: number;
  truncated: boolean;
};

export type FinanceListExport = {
  dataset: FinanceDataset;
  format: Exclude<FinanceFormat, "pdf">;
  tz: string;
  status?: string;
  method?: string;
  keyword?: string;
  type?: string;
  direction?: string;
  userId?: number;
  start?: string;
  end?: string;
};

export type FinanceStatementUpload = {
  file: File;
  method: string;
  tz: string;
  start?: string;
  end?: string;
};

export function getFinanceReport(token: string, appKey: string, query: FinanceQuery) {
  return apiRequest<FinanceReport>(`${base(appKey)}/finance${buildQuery(query)}`, { token });
}

export function getFinanceSettings(token: string, appKey: string) {
  return apiRequest<FinanceSettingsView>(`${base(appKey)}/finance/settings`, { token });
}

export function updateFinanceSettings(token: string, appKey: string, payload: FinanceSettings) {
  return apiRequest<FinanceSettingsView>(`${base(appKey)}/finance/settings`, {
    method: "PUT",
    token,
    body: JSON.stringify(payload)
  });
}

export function getFinanceReconciliation(token: string, appKey: string, days: number) {
  return apiRequest<FinanceReconciliation>(`${base(appKey)}/reconciliation${buildQuery({ days })}`, { token });
}

function statementForm({ file, method, tz, start, end }: FinanceStatementUpload, format?: "xlsx") {
  const form = new FormData();
  form.set("file", file);
  form.set("method", method);
  form.set("tz", tz);
  if (start) form.set("start", start);
  if (end) form.set("end", end);
  if (format) form.set("format", format);
  return form;
}

export function matchFinanceStatement(token: string, appKey: string, upload: FinanceStatementUpload) {
  return apiRequest<FinanceStatementResult>(`${base(appKey)}/reconciliation/statement`, {
    method: "POST",
    token,
    body: statementForm(upload)
  });
}

export function downloadFinanceStatement(token: string, appKey: string, upload: FinanceStatementUpload) {
  return downloadFile(
    `${base(appKey)}/reconciliation/statement`,
    token,
    "账单比对.xlsx",
    { method: "POST", body: statementForm(upload, "xlsx") }
  );
}

export function exportFinanceReport(
  token: string,
  appKey: string,
  query: FinanceQuery & { format: FinanceFormat; sections?: FinanceSection[] }
) {
  const { sections, ...rest } = query;
  return downloadFile(
    `${base(appKey)}/finance/export${buildQuery({ ...rest, sections: sections?.join(",") || undefined })}`,
    token,
    `财务报表.${query.format}`
  );
}

export function exportFinanceList(token: string, appKey: string, query: FinanceListExport) {
  return downloadFile(`${base(appKey)}/export${buildQuery(query)}`, token, `${query.dataset}.${query.format}`);
}

/**
 * 下载二进制：要带 Bearer，裸 <a href> 会 401，所以 fetch 成 blob 再触发保存。
 * 返回实际保存的文件名。
 */
async function downloadFile(path: string, token: string, fallbackName: string, init: RequestInit = {}) {
  const response = await fetch(joinApiUrl(path), {
    ...init,
    headers: { Authorization: `Bearer ${token}`, "X-Admin-Token": token },
    cache: "no-store"
  });
  if (!response.ok) {
    let message = `导出失败（HTTP ${response.status}）`;
    try {
      const payload = await response.json();
      if (payload?.message) message = payload.message;
    } catch {
      // 响应不是 JSON，保留默认提示
    }
    throw new ApiError(message, { status: response.status });
  }
  const blob = await response.blob();
  const disposition = response.headers.get("content-disposition") ?? "";
  // 中文文件名在 filename*（RFC 5987）里，普通 filename 只是 ASCII 兜底
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(disposition)?.[1];
  const plain = /filename="?([^";]+)"?/i.exec(disposition)?.[1];
  const filename = encoded ? decodeURIComponent(encoded) : (plain ?? fallbackName);

  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
  return filename;
}
