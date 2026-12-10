import { apiRequest, buildQuery } from "@/lib/api/client";

/**
 * 广告数据域 API（docs/ad-metrics.md）。
 *
 * 开屏与激励视频的每一次尝试一条广告事件，结局由后端一处判定（adevent.Classify），
 * 各比率也由后端算好（adevent.Compute，0–1），前端只展示，不自己除。
 */

export type AdFormat = "splash" | "rewarded";
export type AdOutcome =
  | "completed"
  | "skipped"
  | "clicked"
  | "load_failed"
  | "timeout"
  | "show_failed"
  | "cancelled"
  | "unavailable";
/** tag：记录自带的广告用户标识（发生时的账号）；token：上报时的令牌 */
export type AdBindSource = "tag" | "token" | "";
export type AdDimension =
  | "format"
  | "scene"
  | "placement"
  | "network"
  | "app_version"
  | "platform"
  | "brand"
  | "outcome"
  | "signed_in"
  | "hour";

export type AdCounters = {
  attempts: number;
  unavailable: number;
  requests: number;
  filled: number;
  cached: number;
  impressions: number;
  clicks: number;
  completed: number;
  skipped: number;
  clickedOut: number;
  rewarded: number;
  skippedBeforeReward: number;
  granted: number;
  loadFailed: number;
  timeouts: number;
  showFailed: number;
  cancelled: number;
  users: number;
  accounts: number;
  devices: number;
  avgLoadMs: number;
  p50LoadMs: number;
  p90LoadMs: number;
  avgShowMs: number;
  ecpmSum: number;
  pricedImpressions: number;
};

export type AdRates = {
  fillRate: number;
  showRate: number;
  impressionRate: number;
  ctr: number;
  completionRate: number;
  skipRate: number;
  rewardRate: number;
  grantRate: number;
  failureRate: number;
  timeoutRate: number;
  cacheHitRate: number;
  impressionsPerUser: number;
  /** 元 / 千次展示 */
  avgEcpm: number;
  /** 元 */
  estimatedRevenue: number;
};

export type AdMetrics = AdCounters & AdRates;

export type AdBucket = AdMetrics & { key: string };
export type AdGroup = AdMetrics & { key: string; label?: string };

export type AdErrorRow = {
  format: AdFormat;
  stage: string;
  code: string;
  message: string;
  count: number;
  users: number;
  lastSeen: string;
  placementId?: string;
};

export type AdDistribution = { bucket: string; count: number };

export type AdMetricsReport = {
  start: string;
  end: string;
  interval: "day" | "hour";
  timezone: string;
  summary: AdMetrics;
  previous: AdMetrics;
  trend: AdBucket[];
  outcomes: AdGroup[];
  showDurations: AdDistribution[];
  loadDurations: AdDistribution[];
  errors: AdErrorRow[];
  splashCompleteMs: number;
};

export type AdBreakdown = { dimension: AdDimension; groups: AdGroup[] };

export type AdEvent = {
  id: number;
  userId?: number;
  account?: string;
  bindSource?: AdBindSource;
  eventId: string;
  deviceId?: string;
  format: AdFormat;
  scene: string;
  placementId: string;
  outcome: AdOutcome;
  failStage?: string;
  loaded: boolean;
  cached: boolean;
  shown: boolean;
  clicked: boolean;
  completed: boolean;
  skipped: boolean;
  rewarded: boolean;
  rewardVerified?: boolean;
  transId?: string;
  errorCode?: string;
  errorMessage?: string;
  loadMs: number;
  showMs: number;
  networkId?: string;
  networkName?: string;
  networkPlacementId?: string;
  ecpm: number;
  currency?: string;
  appVersion?: string;
  platform?: string;
  osVersion?: string;
  deviceBrand?: string;
  clientIp?: string;
  occurredAt: string;
  createdAt: string;
  /** 激励视频对应观看记录的结论 */
  rewardStatus?: "granted" | "rejected" | "pending" | "";
  rewardReason?: string;
  grantedAt?: string;
};

export type AdEventPage = {
  items: AdEvent[];
  total: number;
  page: number;
  limit: number;
  totalPages: number;
};

export type AdUserMetrics = {
  all: AdMetrics;
  splash: AdMetrics;
  rewarded: AdMetrics;
  recent: AdEvent[];
  devices: string[];
  lastShownAt?: string;
};

/** 看板、分组与明细共用的筛选。 */
export type AdMetricsFilter = {
  days?: number;
  start?: string;
  end?: string;
  tz?: string;
  interval?: "day" | "hour";
  format?: AdFormat;
  scene?: string;
  placementId?: string;
  network?: string;
  appVersion?: string;
  platform?: string;
  outcome?: AdOutcome;
  signedIn?: boolean;
  userId?: number;
};

export type AdEventParams = AdMetricsFilter & { keyword?: string; page?: number; limit?: number };

const base = (appKey: string) => `/api/admin/apps/${encodeURIComponent(appKey)}/ad-metrics`;

export function getAdMetrics(token: string, appKey: string, filter: AdMetricsFilter) {
  return apiRequest<AdMetricsReport>(`${base(appKey)}/overview${buildQuery(filter)}`, { token });
}

export function getAdBreakdown(token: string, appKey: string, dimension: AdDimension, filter: AdMetricsFilter) {
  return apiRequest<AdBreakdown>(`${base(appKey)}/breakdown${buildQuery({ ...filter, dimension })}`, { token });
}

export function listAdEvents(token: string, appKey: string, params: AdEventParams) {
  return apiRequest<AdEventPage>(`${base(appKey)}/events${buildQuery(params)}`, { token });
}

export function getUserAdMetrics(token: string, appKey: string, userId: number) {
  return apiRequest<AdUserMetrics>(
    `/api/admin/apps/${encodeURIComponent(appKey)}/users/${userId}/ad-metrics`,
    { token }
  );
}
