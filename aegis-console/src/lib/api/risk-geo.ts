import { apiRequest, buildQuery } from "./client";
import type { RiskClient, Rule } from "./risk";

/**
 * 地理风控管理端 API（docs/risk-geo.md）：风控平台 risk-admin 的 /v1/geo/*，经主服务 /api/admin/system/risk/geo/* 转发。
 * 除登录轨迹外都属于平台。
 * 类型与 services/risk/geopolicy、internal/admin/geo_*.go 的 JSON 标签逐字段一致。
 */

const P = "/api/admin/system/risk/geo";

type Q = Record<string, string | number | boolean | undefined | null>;

const get = <T,>(token: string, path: string, query?: Q) => apiRequest<T>(`${P}${path}${query ? buildQuery(query) : ""}`, { token });
const send = <T,>(token: string, method: string, path: string, body?: unknown) =>
  apiRequest<T>(`${P}${path}`, { method, token, body: body === undefined ? undefined : JSON.stringify(body) });

// ── 枚举 ──

export type ZoneKind = "polygon" | "circle" | "regions";
export type GeoPrecision = "city" | "province" | "country";
export type GeoTarget = "region" | "asn" | "isp" | "zone";
export type GeoAction = "block" | "allow" | "monitor";
export type GeoSignal = "impossible_travel" | "new_country" | "new_province" | "new_city" | "far_from_home";
export type HeatKind = "login" | "anomaly" | "risk" | "block";
export type ClusterKind = "risk" | "anomaly" | "block";

// ── 定义 ──

/** 行政区：只填国家 = 整个国家；填到省份 = 整个省；填到城市 = 这座城市（名称与 netgeo 一致） */
export interface GeoRegion { country: string; province?: string; city?: string }

/** GeoJSON Polygon / MultiPolygon，坐标 [经度, 纬度] */
export type GeoGeometry =
  | { type: "Polygon"; coordinates: number[][][] }
  | { type: "MultiPolygon"; coordinates: number[][][][] };

export interface GeoZone {
  key: string;
  name: string;
  kind: ZoneKind;
  geometry?: GeoGeometry;
  centerLat?: number;
  centerLng?: number;
  radiusKm?: number;
  regions?: GeoRegion[];
  minPrecision?: GeoPrecision;
  note?: string;
}

export interface GeoZoneView extends GeoZone {
  createdAt: string;
  updatedAt: string;
  updatedBy: string;
  /** 引用它的访问规则名 */
  rules: string[];
}

export interface GeoRule {
  id: string;
  name: string;
  target: GeoTarget;
  regions?: GeoRegion[];
  asns?: number[];
  isps?: string[];
  zones?: string[];
  action: GeoAction;
  /** 拦截时的响应方式（防火墙封禁模式），空 = 平台默认 */
  mode?: string;
  reason?: string;
  priority: number;
  enabled: boolean;
  expiresAt?: string | null;
}

export interface GeoRuleView extends GeoRule {
  createdAt: string;
  updatedAt: string;
  updatedBy: string;
  hits24h: number;
  expired: boolean;
}

export type GeoRuleInput = Omit<GeoRule, "id">;

export interface GeoAnomaly {
  maxSpeedKmh: number;
  minTravelKm: number;
  maxGapHours: number;
  minLogins: number;
  homeMinKm: number;
  homeRadiusFactor: number;
  homeHalfLifeDays: number;
  notify: GeoSignal[];
}

export interface GeoPolicy {
  version: string;
  checksum?: string;
  zones: GeoZone[];
  rules: GeoRule[];
  anomaly: GeoAnomaly;
  publishedAt: string;
  publishedBy?: string;
  note?: string;
}

export interface GeoIssue { kind: "zone" | "rule" | "anomaly"; key: string; message: string }

export interface GeoDiff { added: string[]; changed: string[]; removed: string[] }
export interface GeoChanges { zones: GeoDiff; rules: GeoDiff; anomaly: boolean; dirty: boolean }

// ── 元数据与概况 ──

export interface GeoMeta {
  zoneKinds: ZoneKind[];
  targets: GeoTarget[];
  actions: GeoAction[];
  precisions: GeoPrecision[];
  precisionKm: Record<GeoPrecision, number>;
  signals: GeoSignal[];
  defaultAnomaly: GeoAnomaly;
  templateKey: string;
}

export interface GeoTrendPoint { hour: string; block: number; monitor: number; anomaly: number }
export interface GeoPlaceCount { country: string; province: string; city: string; lat: number; lng: number; count: number }

export interface GeoOverview {
  live?: { id: number; version: string; publishedAt: string; publishedBy: string; note: string };
  state: { releaseId: number | null; updatedAt: string; updatedBy: string };
  changes: GeoChanges;
  issues: number;
  counts: { zones: number; rules: number; active: Partial<Record<GeoAction, number>> };
  decisionLoaded?: { instance: string; geoPolicy?: string };
  access24h?: { block: number; allow: number; monitor: number; outside: number };
  anomalies24h?: number;
  ruleDecisions24h?: number;
  trend?: GeoTrendPoint[];
  topBlocked?: GeoPlaceCount[];
  analytics?: string;
  analyticsError?: string;
}

// ── 属地与查询 ──

export interface GeoCountryArea { country: string; provinces: number; lat: number; lng: number }
export interface GeoCityArea { city: string; lat: number; lng: number; precision: GeoPrecision }
export interface GeoProvinceArea { province: string; lat: number; lng: number; cities: GeoCityArea[] }

export interface GeoPlace {
  country?: string;
  province?: string;
  city?: string;
  isp?: string;
  asn?: number;
  asName?: string;
  lat?: number;
  lng?: number;
  precision?: GeoPrecision | "";
}

export interface GeoRuleRef { id: string; name: string; action: GeoAction }
export interface GeoVerdict {
  blocked: boolean;
  mode?: string;
  reason?: string;
  rule?: GeoRuleRef;
  outside?: boolean;
  monitors?: GeoRuleRef[];
  place: GeoPlace;
}

export interface GeoLocateResult {
  ip: string;
  place: GeoPlace;
  draft?: { zones: string[]; verdict: GeoVerdict };
  draftError?: string;
  live?: { version: string; zones: string[]; verdict: GeoVerdict };
}

export interface GeoPreviewCounts { decisions: number; users: number; ips: number; logins: number; blocked: number }
export interface GeoPreviewPlace { country: string; province: string; city: string; precision: string; lat: number; lng: number; count: number }
export interface GeoPreview {
  days: number;
  total: number;
  matched: GeoPreviewCounts;
  outside?: GeoPreviewCounts;
  places: number;
  top: GeoPreviewPlace[];
}

export interface GeoHeatCell { country: string; province: string; city: string; lat: number; lng: number; precision: string; count: number }
export interface GeoHeatmap { kind: HeatKind; hours: number; total: number; cells: GeoHeatCell[]; countries: Array<{ country: string; count: number }> }

export interface GeoCluster {
  cell: string;
  hits: number;
  places: number;
  ips: number;
  users: number;
  lat: number;
  lng: number;
  country: string;
  province: string;
  /** 最常见的规则或访问规则 ID */
  top: string;
}

export interface GeoVisit { c: string; p?: string; t?: string; la?: number; lo?: number; pr?: string; ip?: string; at: number }
export interface GeoPlaceStat { c: string; p?: string; t?: string; la?: number; lo?: number; pr?: string; n: number; f: number; l: number }

export interface GeoTrailPoint {
  ts: string;
  id: string;
  ip: string;
  deviceId: string;
  country: string;
  province: string;
  city: string;
  precision: string;
  lat: number;
  lng: number;
  travelKm: number;
  gapMinutes: number;
  speedKmh: number;
  impossibleTravel: boolean;
  anomaly?: GeoSignal[];
}

export interface GeoTrail {
  days: number;
  points: GeoTrailPoint[];
  anomaly?: GeoAnomaly;
  profile?: {
    logins: number;
    last?: GeoVisit;
    places: GeoPlaceStat[];
    countries: number;
    provinces: number;
    home?: GeoPlaceStat;
    homeRadiusKm?: number;
  };
}

export interface GeoReleaseRow { id: number; version: string; checksum: string; note: string; publishedBy: string; publishedAt: string; zones: number; rules: number }
export interface GeoRelease { id: number; version: string; policy: GeoPolicy; checksum: string; note: string; publishedBy: string; publishedAt: string }

// ── 接口 ──

export const getGeoMeta = (t: string) => get<GeoMeta>(t, "/meta");
export const getGeoOverview = (t: string, q: { app?: number }) => get<GeoOverview>(t, "/overview", q);
export const listGeoCountries = (t: string) => get<GeoCountryArea[]>(t, "/areas").then((r) => r ?? []);
export const listGeoProvinces = (t: string, country: string) => get<GeoProvinceArea[]>(t, "/areas", { country }).then((r) => r ?? []);
export const locateGeo = (t: string, ip: string) => get<GeoLocateResult>(t, "/locate", { ip });

export const listGeoZones = (t: string) => get<GeoZoneView[]>(t, "/zones").then((r) => r ?? []);
export const saveGeoZone = (t: string, zone: GeoZone) => send<GeoZoneView>(t, "PUT", `/zones/${encodeURIComponent(zone.key)}`, zone);
export const deleteGeoZone = (t: string, key: string) => send<{ deleted: string }>(t, "DELETE", `/zones/${encodeURIComponent(key)}`);
export const previewGeo = (t: string, input: { zone?: GeoZone; rule?: GeoRuleInput; days: number; appId?: number }) =>
  send<GeoPreview>(t, "POST", "/preview", input);

export const listGeoRules = (t: string) => get<GeoRuleView[]>(t, "/rules").then((r) => r ?? []);
export const createGeoRule = (t: string, rule: GeoRuleInput) => send<GeoRuleView>(t, "POST", "/rules", rule);
export const updateGeoRule = (t: string, id: string, rule: GeoRuleInput) => send<GeoRuleView>(t, "PUT", `/rules/${encodeURIComponent(id)}`, rule);
export const deleteGeoRule = (t: string, id: string) => send<{ deleted: string }>(t, "DELETE", `/rules/${encodeURIComponent(id)}`);
export const batchGeoRules = (t: string, ids: string[], action: "enable" | "disable" | "delete") =>
  send<{ affected: number }>(t, "POST", "/rules/batch", { ids, action });

export const getGeoAnomaly = (t: string) => get<{ anomaly: GeoAnomaly; updatedAt: string; updatedBy: string }>(t, "/anomaly");
export const saveGeoAnomaly = (t: string, a: GeoAnomaly) => send<{ anomaly: GeoAnomaly; updatedAt: string; updatedBy: string }>(t, "PUT", "/anomaly", a);
/** 各场景里地理维度的规则（异地判定的分值在规则里改，随场景发布生效） */
export const listGeoSceneRules = (t: string) => get<Rule[]>(t, "/scene-rules").then((r) => r ?? []);

export const getGeoDraft = (t: string) => get<{ policy: GeoPolicy; issues: GeoIssue[]; changes: GeoChanges }>(t, "/draft");
export const publishGeo = (t: string, note: string) => send<{ id: number; version: string; publishedAt: string }>(t, "POST", "/publish", { note });
export const listGeoReleases = (t: string) =>
  get<{ list: GeoReleaseRow[]; liveId: number | null }>(t, "/releases").then((r) => ({ list: r?.list ?? [], liveId: r?.liveId ?? null }));
export const getGeoRelease = (t: string, id: number) => get<GeoRelease>(t, `/releases/${id}`);
export const rollbackGeo = (t: string, id: number) => send<{ id: number; version: string }>(t, "POST", "/rollback", { id });
export const withdrawGeo = (t: string) => send<{ withdrawn: boolean }>(t, "POST", "/withdraw", {});

export const getGeoHeatmap = (t: string, q: { kind: HeatKind; hours: number; app?: number }) => get<GeoHeatmap>(t, "/heatmap", q);
export const getGeoClusters = (t: string, q: { kind: ClusterKind; hours: number; app?: number }) =>
  get<{ kind: ClusterKind; hours: number; clusters: GeoCluster[] }>(t, "/clusters", q).then((r) => r?.clusters ?? []);
/** 登录轨迹在用户详情里看，平台与应用作用域都有 */
export const getGeoTrail = (t: RiskClient, q: { app: number; user: number; days: number }) =>
  apiRequest<GeoTrail>(`${t.base}/risk/geo/trail${buildQuery(q)}`, { token: t.token });
