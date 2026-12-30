import { apiRequest, buildQuery } from "./client";

/**
 * 风控平台管理端 API（docs/risk-platform.md）。
 *
 * 主服务把 /api/admin/system/risk/* 原样转发到独立服务 risk-admin 的 /v1/*。
 * 类型逐字段对齐 services/risk 里的 Go 结构（bundle / store / admin 包的 JSON 标签）。
 * 读接口对能进系统设置的管理员开放，写接口限超级管理员。
 */

/**
 * 一次请求用谁的令牌、走哪个作用域的接口：平台 /api/admin/system，应用 /api/admin/apps/{id}。
 * 两组接口同名，服务端按路径里的应用限定范围；组件不自己拼，经 lib/risk-scope 的 useRiskClient 取。
 */
export interface RiskClient { token: string; base: string }

type Q = Record<string, string | number | boolean | undefined | null>;

const get = <T,>(t: RiskClient, path: string, query?: Q) => apiRequest<T>(`${t.base}/risk${path}${query ? buildQuery(query) : ""}`, { token: t.token });
const send = <T,>(t: RiskClient, method: string, path: string, body?: unknown) =>
  apiRequest<T>(`${t.base}/risk${path}`, { method, token: t.token, body: body === undefined ? undefined : JSON.stringify(body) });

export interface Paged<T> { list: T[]; total: number; page: number; pageSize: number }

// ── 枚举 ──

export type RiskAction = "pass" | "review" | "captcha" | "block" | "ban";
export type RiskLevel = "none" | "low" | "medium" | "high" | "critical";
export type RiskEntity = "user" | "account" | "device" | "ip" | "ip_subnet" | "phone" | "email_domain" | "app";
export type ListType = "ip" | "cidr" | "device" | "account" | "user" | "email_domain" | "phone_prefix" | "asn" | "country" | "ua_keyword";
export type ListKind = "block" | "allow" | "watch";
export type FeatureKind = "velocity" | "stream" | "graph" | "vector" | "derived";
export type Agg = "count" | "distinct" | "sum" | "max" | "avg";
export type CondOp = "eq" | "ne" | "gt" | "gte" | "lt" | "lte" | "in" | "not_in";
export type RuleMode = "enforce" | "observe";
export type FieldType = "string" | "number" | "bool" | "list" | "object";
export type EnforceTarget = "device" | "ip" | "account" | "firewall";

// ── 元数据 ──

export interface RiskVariable { name: string; type: string; label: string }
export interface RiskEventType { type: string; label: string }

export interface RiskMeta {
  variables: RiskVariable[];
  entities: RiskEntity[];
  dimensions: string[];
  listTypes: ListType[];
  eventTypes: RiskEventType[];
  graphTemplates: string[];
  streamColumns: string[];
  actions: RiskAction[];
  levels: RiskLevel[];
  guardPolicy: string;
  defaultBands: ScoreBand[];
  graphEdges: string[];
}

// ── 场景 ──

export interface SceneField { key: string; label: string; type: FieldType; required?: boolean }
/** 封禁账号的级别：app=只封本应用的账号；platform=全站封禁（docs/account-suspension.md） */
export type BanLevel = "app" | "platform";
export interface Enforcement {
  targets: EnforceTarget[]; durationSeconds: number; autoBanAllowed: boolean;
  /** 封号的级别，缺省 app */
  level?: BanLevel;
  /** 给用户看的说明；为空时用原因类别（风控默认 fraud）的标准文案 */
  publicReason?: string;
}
export interface ScoreBand { min: number; max: number; action: RiskAction; level: RiskLevel }

export interface Scene {
  key: string;
  name: string;
  description?: string;
  appIds?: number[];
  fields?: SceneField[];
  timeoutMs: number;
  failMode: "open" | "closed";
  captchaSupported: boolean;
  defaultAction: RiskAction | "";
  enforcement: Enforcement;
  listTypes: ListType[];
  features: string[];
  models: string[];
  bands: ScoreBand[];
  flow?: JdmGraph | null;
  policy: string;
  builtin: boolean;
  enabled: boolean;
  updatedAt: string;
  updatedBy: string;
}

export interface ReleaseState {
  scene: string;
  primaryId: number | null;
  candidateId: number | null;
  canaryPercent: number;
  shadow: boolean;
  updatedAt: string;
  updatedBy: string;
}

export interface SceneView extends Scene {
  state?: ReleaseState;
  /** 应用作用域只给出名称与是否已发布 */
  live?: boolean;
  ruleCount?: number;
  /** 启用的规则里生效与观察各几条（含对全部场景生效的规则） */
  ruleEnforce?: number;
  ruleObserve?: number;
  /** 最近一次发布（调灰度比例不算） */
  lastPublishedAt?: string;
  lastPublishedBy?: string;
}

/** zen JDM 决策图（只建模本控制台编辑器用到的部分，其余字段原样保留） */
export interface JdmNode {
  id: string;
  type: "inputNode" | "outputNode" | "decisionTableNode" | "expressionNode" | "functionNode" | "switchNode" | string;
  name: string;
  position: { x: number; y: number };
  content?: Record<string, unknown>;
}
export interface JdmEdge { id: string; sourceId: string; targetId: string; type: "edge"; sourceHandle?: string }
export interface JdmGraph { nodes: JdmNode[]; edges: JdmEdge[] }

export interface DecisionTableColumn { id: string; name: string; field: string; type: "expression" }
export interface DecisionTableContent {
  hitPolicy: "first" | "collect";
  inputs: DecisionTableColumn[];
  outputs: DecisionTableColumn[];
  rules: Array<Record<string, string> & { _id: string; _description?: string }>;
}

// ── 特征 ──

export interface Condition { field: string; op: CondOp; value: unknown }
export interface VelocityDef { windowSeconds: number; agg: "count" | "distinct"; distinctOf?: RiskEntity; allScenes?: boolean }
export interface StreamDef { events: string[]; scenes?: string[]; agg: Agg; field?: string; windowSeconds: number; conditions?: Condition[] }
export interface GraphDef { template: string; withinDays?: number; cacheTtl?: number }
export interface VectorDef { collection: string; topK: number; minScore: number; output: "similar_count" | "similar_banned" | "max_score" }

export interface Feature {
  key: string;
  name: string;
  kind: FeatureKind;
  entity?: RiskEntity | "";
  global?: boolean;
  default: number;
  velocity?: VelocityDef;
  stream?: StreamDef;
  graph?: GraphDef;
  vector?: VectorDef;
  expr?: string;
  description?: string;
  updatedAt?: string;
  updatedBy?: string;
}

// ── 规则 ──

export interface Rule {
  id: number;
  scene: string; // * = 全部场景
  key: string;
  name: string;
  description?: string;
  dimension: string;
  expr: string;
  score: number;
  mode: RuleMode;
  decision?: RiskAction | "";
  priority: number;
  reason?: string;
  tags?: string[];
  enabled: boolean;
  templateKey?: string;
  updatedAt?: string;
  updatedBy?: string;
}

export interface RuleTemplate { key: string; name: string; description: string; scenes: string[]; rules: Rule[] }

// ── 模型 ──

export interface RiskModel {
  key: string;
  name: string;
  format: "lightgbm" | "xgboost";
  objectKey: string;
  checksum: string;
  inputs: string[];
  transform: boolean;
  description?: string;
  nFeatures: number;
  sizeBytes: number;
  updatedAt: string;
  updatedBy: string;
}

// ── 名单 ──

export interface ListEntry {
  id: string;
  type: ListType;
  value: string;
  kind: ListKind;
  app?: number;
  scenes?: string[];
  reason?: string;
  source?: string;
  by?: string;
  decision?: string;
  exp?: string | null;
  at: string;
}

export interface ListHit { listType: ListType; kind: ListKind; value: string; listKey?: string; reason?: string }

// ── 行为模式（Flink CEP）──

export interface CepStep {
  name: string;
  events: string[];
  scenes?: string[];
  actions?: string[];
  conditions?: Condition[];
  times: number;
  contiguous?: boolean;
  distinct?: string;
  absent?: boolean;
}
export interface CepAction { kind: "list_add" | "case"; target?: "device" | "ip" | "account" | "user"; listKind?: "block" | "watch"; durationSeconds?: number }
export interface CepPattern {
  key: string;
  name: string;
  description?: string;
  enabled: boolean;
  keyBy: "user" | "device" | "ip" | "account";
  appIds?: number[];
  steps: CepStep[];
  withinSeconds: number;
  severity: "low" | "medium" | "high" | "critical";
  actions: CepAction[];
  updatedAt?: string;
  updatedBy?: string;
}

// ── 发布 ──

export interface Release {
  id: number;
  scene: string;
  version: string;
  bundle?: Record<string, unknown>;
  checksum: string;
  note: string;
  publishedBy: string;
  publishedAt: string;
}
export interface CompileIssue { stage: string; key?: string; message: string }
export interface ValidateResult { ok: boolean; issues: CompileIssue[]; features: number; rules: number; models: number }
export interface StreamSyncResult { created: string[] | null; dropped: string[] | null; failed: Record<string, string> }
export interface PublishResult { release: { id: number; version: string; checksum: string }; state: ReleaseState; streams: StreamSyncResult }

// ── 模拟与轨迹 ──

export interface SimRequest {
  appId?: number;
  userId?: number;
  account?: string;
  ip?: string;
  userAgent?: string;
  phone?: string;
  email?: string;
  amount?: number;
  targetUserId?: number;
  captchaPassed?: boolean;
  captchaUnavailable?: boolean;
  device?: { id?: string; platform?: string; brand?: string; model?: string; osVersion?: string; emulator?: boolean; rooted?: boolean; screen?: string };
  /** lat / lng：假设位置（模拟器在地图上选的点），按城市精度当作这次请求的位置 */
  geo?: { country?: string; province?: string; city?: string; isp?: string; asn?: number; proxy?: boolean; vpn?: boolean; tor?: boolean; datacenter?: boolean; ipScore?: number; lat?: number; lng?: number };
  extra?: Record<string, unknown>;
}

export interface RpcRuleHit { key: string; name: string; dimension: string; score: number; mode: RuleMode; decision?: string; reason?: string }
export interface EvalResponse {
  decision_id: string;
  action: RiskAction;
  risk_level: RiskLevel;
  score: number;
  reasons?: string[];
  hits?: RpcRuleHit[];
  dimension_scores?: Record<string, number>;
  model_scores?: Record<string, number>;
  list_hits?: Array<{ list_type: string; kind: string; value: string; reason?: string }>;
  release: string;
  latency_us: number;
  decided_by: string;
  commands?: Array<{ id: string; kind: string; target: string; value: string; duration_seconds?: number; reason?: string }>;
  degraded?: string[];
}

export interface TraceStage {
  stage: string;
  micros: number;
  note?: string;
  degraded?: boolean;
  error?: string;
  result?: unknown;
  sources?: Array<{ source: string; micros: number; error?: string }>;
}
export interface TraceRule { key: string; name: string; dimension: string; score: number; mode: RuleMode; decision?: string; reason?: string; hit: boolean; error?: string }
export interface Trace {
  stages: TraceStage[];
  env: Record<string, unknown>;
  features: Record<string, number>;
  rules: TraceRule[];
  flow?: unknown;
  policy?: Record<string, unknown>;
  listHits?: ListHit[];
  commands?: unknown[];
  decidedBy?: string;
  degraded?: string[];
}

export interface SimulateInput { request: SimRequest; draft: boolean; mode: "fixed" | "live"; features?: Record<string, number>; lists?: ListHit[] }
export interface SimulateResult { result: EvalResponse; trace: Trace | null; features?: Record<string, number>; listHits?: ListHit[]; commands?: unknown[] }

// ── 流水与分析 ──

export interface DecisionRow {
  id: string;
  ts: string;
  appId: number;
  scene: string;
  userId: number;
  account: string;
  ip: string;
  deviceId: string;
  country: string;
  city: string;
  action: RiskAction;
  level: RiskLevel;
  score: number;
  release: string;
  hits: string[];
  reasons: string[];
  latencyUs: number;
  shadow: number;
}

export interface DecisionDetail {
  decision: DecisionRow;
  ua: string;
  province: string;
  isp: string;
  asn: number;
  features: Record<string, number>;
  models: Record<string, number>;
  extra: Record<string, unknown> | null;
  trace: Trace | null;
  device: Record<string, string> | null;
}

export interface KV { key: string; count: number }
export interface DashboardData {
  from: string;
  to: string;
  byAction?: KV[];
  byScene?: Array<{ scene: string; action: RiskAction; count: number }>;
  series?: Array<{ t: string; action: RiskAction; count: number }>;
  latency?: { avg: number; p50: number; p99: number };
  topRules?: KV[];
  topIPs?: KV[];
  topCountries?: KV[];
  alerts?: KV[];
  pendingCases?: number;
}

export interface EventRow {
  id: string; ts: string; type: string; scene: string; appId: number; userId: number; account: string; ip: string;
  deviceId: string; country: string; city: string; amount: number; targetUserId: number; props: string;
}

export interface AlertRow {
  id: string; ts: string; appId: number; pattern: string; patternName: string; entity: string; value: string;
  userId: number; deviceId: string; ip: string; severity: string; eventIds: string[]; detail: string;
}

export interface RiskCase {
  id: number; decisionId: string; appId: number; scene: string; userId: number; account: string; ip: string; deviceId: string;
  action: RiskAction; score: number; reasons: string[]; source: string; status: "pending" | "closed"; verdict: "" | "approve" | "reject";
  reviewer: string; note: string; createdAt: string; reviewedAt: string | null;
}

export interface DisposeInput {
  appId?: number; userId?: number; account?: string; deviceId?: string; ip?: string;
  kind: ListKind; targets: Array<"device" | "ip" | "account" | "user" | "ban_account" | "firewall">; durationSeconds: number; reason: string;
  /** targets 含 ban_account 时的封禁级别，缺省 app */
  level?: BanLevel;
}

// ── 关系图与画像 ──

export type GraphNodeKind = "user" | "account" | "device" | "ip" | "subnet" | "phone" | "email" | "identity" | "payer" | "passkey" | "client";
export interface GraphNode { id: string; kind: GraphNodeKind; label: string; props: Record<string, unknown>; depth: number }
export interface GraphLink { source: string; target: string; kind: string; firstSeen: number; lastSeen: number; count: number }
export interface Subgraph { center: string; nodes: GraphNode[]; links: GraphLink[]; truncated: boolean }

/** 关系图里对一个 IP 的判断 */
/** 用户画像里一个 IP 的判断。kind：网络类型（shared 共享出口 / line IPv6 线路 / idc 境内机房 / proxy 境外代理 / tor / overseas 境外网络） */
export interface IpNetFlags {
  kind?: "shared" | "line" | "idc" | "proxy" | "tor" | "overseas"; operator?: string; asName?: string;
  users?: number; hosting?: boolean; shared?: boolean; proxy?: boolean; vpn?: boolean; v6?: boolean; line?: string;
}

export interface SimilarDevice { deviceId: string; userId: number; banned: boolean; score: number; model?: string; userName?: string }

export interface EntityUse {
  value: string; lastSeen: string; firstSeen: string; count: number; country: string; city: string;
  province?: string; isp?: string; asn?: number;
  lists: ListEntry[] | null; fingerprint?: Record<string, string>; similar?: SimilarDevice[];
  /** 只有 IP 有：关系图里的判断 */
  net?: IpNetFlags;
}

/** 用户在某个场景的评估次数、被拦次数与未直接放行次数 */
export interface SceneUse extends KV { blocked?: number; flagged?: number }

export interface UserRiskProfile {
  appId: number;
  userId: number;
  days: number;
  graph?: Subgraph;
  timeline?: Array<{ day: string; action: RiskAction; count: number; maxScore: number; avgScore: number }>;
  summary?: {
    total: number; blocked: number; reviewed: number; captcha: number; maxScore: number; avgScore: number;
    scenes: number; devices: number; ips: number; firstSeen: string; lastSeen: string;
  };
  scenes?: SceneUse[];
  rules?: KV[];
  /** 规则、特征、模型的中文名（键 → 名称） */
  names?: { rules?: Record<string, string>; features?: Record<string, string>; models?: Record<string, string> };
  /** 规则键 → 维度、分值、是否观察中（命中规则旁的标签） */
  ruleMeta?: Record<string, { name: string; dimension: string; score: number; mode: RuleMode; decision?: string }>;
  decisions?: DecisionRow[];
  events?: EventRow[];
  alerts?: AlertRow[];
  features?: Array<{ scene: string; ts: string; features: Record<string, number>; models: Record<string, number> }>;
  cases?: RiskCase[];
  devices: EntityUse[];
  ips: EntityUse[];
  lists: ListEntry[];
  errors: Record<string, string>;
}

export interface RiskStatus {
  components: Record<string, string>;
  decision: { instance: string; scenes?: Array<{ scene: string; version: string; checksum: string; loaded_at: number; candidate?: string; canary_percent?: number; shadow?: boolean; error?: string }>; dependencies?: Record<string, string> } | null;
  spoolPending: number;
}

export interface AuditEntry { id: number; operator: string; action: string; target: string; detail: unknown; at: string }

// ════════════════════════ 接口 ════════════════════════

export const getRiskMeta = (t: RiskClient) => get<RiskMeta>(t, "/meta");
export const validateExpr = (t: RiskClient, expr: string) => send<{ ok: boolean; error?: string }>(t, "POST", "/expr/validate", { expr });

export const listScenes = (t: RiskClient) => get<SceneView[]>(t, "/scenes").then((r) => r ?? []);
export const getScene = (t: RiskClient, key: string) => get<SceneView>(t, `/scenes/${encodeURIComponent(key)}`);
export const saveScene = (t: RiskClient, key: string, scene: Partial<Scene>) => send<Scene>(t, "PUT", `/scenes/${encodeURIComponent(key)}`, scene);
export const deleteScene = (t: RiskClient, key: string) => send<void>(t, "DELETE", `/scenes/${encodeURIComponent(key)}`);
export const getDraftBundle = (t: RiskClient, key: string) => get<Record<string, unknown>>(t, `/scenes/${encodeURIComponent(key)}/bundle`);
export const validateScene = (t: RiskClient, key: string) => send<ValidateResult>(t, "POST", `/scenes/${encodeURIComponent(key)}/validate`);
/**
 * 决策服务的响应是 protobuf 结构直接转的 JSON：值为 0 / 空的字段会被省掉（omitempty），
 * 这里补回默认值，组件里不必处处判空。
 */
export function normalizeEval(r: Partial<EvalResponse> | undefined): EvalResponse {
  return {
    decision_id: r?.decision_id ?? "",
    action: r?.action ?? "pass",
    risk_level: r?.risk_level ?? "none",
    score: r?.score ?? 0,
    reasons: r?.reasons ?? [],
    hits: (r?.hits ?? []).map((h) => ({ ...h, score: h.score ?? 0, mode: h.mode ?? "enforce" })),
    dimension_scores: r?.dimension_scores ?? {},
    model_scores: r?.model_scores ?? {},
    list_hits: r?.list_hits ?? [],
    release: r?.release ?? "",
    latency_us: r?.latency_us ?? 0,
    decided_by: r?.decided_by ?? "default",
    commands: r?.commands ?? [],
    degraded: r?.degraded ?? [],
  };
}

export const simulateScene = (t: RiskClient, key: string, input: SimulateInput) =>
  send<SimulateResult>(t, "POST", `/scenes/${encodeURIComponent(key)}/simulate`, input).then((res) => ({ ...res, result: normalizeEval(res?.result) }));
export const publishScene = (t: RiskClient, key: string, input: { note: string; mode: "full" | "canary" | "shadow"; canaryPercent?: number }) =>
  send<PublishResult>(t, "POST", `/scenes/${encodeURIComponent(key)}/publish`, input);
export const promoteScene = (t: RiskClient, key: string) => send<ReleaseState>(t, "POST", `/scenes/${encodeURIComponent(key)}/promote`);
export const rollbackScene = (t: RiskClient, key: string, releaseId: number) => send<ReleaseState>(t, "POST", `/scenes/${encodeURIComponent(key)}/rollback`, { releaseId });
export const withdrawScene = (t: RiskClient, key: string) => send<ReleaseState>(t, "POST", `/scenes/${encodeURIComponent(key)}/withdraw`);
export const setSceneTraffic = (t: RiskClient, key: string, input: { canaryPercent?: number; shadow?: boolean; drop?: boolean }) =>
  send<ReleaseState>(t, "POST", `/scenes/${encodeURIComponent(key)}/traffic`, input);
export const listReleases = (t: RiskClient, key: string) => get<{ releases: Release[]; state?: ReleaseState }>(t, `/scenes/${encodeURIComponent(key)}/releases`);
export const getRelease = (t: RiskClient, id: number) => get<Release>(t, `/releases/${id}`);

export const listFeatures = (t: RiskClient) => get<Feature[]>(t, "/features").then((r) => r ?? []);
export const saveFeature = (t: RiskClient, key: string, f: Partial<Feature>) => send<Feature>(t, "PUT", `/features/${encodeURIComponent(key)}`, f);
export const deleteFeature = (t: RiskClient, key: string) => send<void>(t, "DELETE", `/features/${encodeURIComponent(key)}`);
export const getFeatureSQL = (t: RiskClient, key: string) => get<{ sql: string; object: { feature: string; base: string } }>(t, `/features/${encodeURIComponent(key)}/sql`);
export const syncStreams = (t: RiskClient) => send<StreamSyncResult>(t, "POST", "/features/sync");

export const listRules = (t: RiskClient, scene?: string) => get<Rule[]>(t, "/rules", { scene }).then((r) => r ?? []);
export const saveRule = (t: RiskClient, rule: Partial<Rule>) =>
  rule.id ? send<Rule>(t, "PUT", `/rules/${rule.id}`, rule) : send<Rule>(t, "POST", "/rules", rule);
export const deleteRule = (t: RiskClient, id: number) => send<void>(t, "DELETE", `/rules/${id}`);
export const listTemplates = (t: RiskClient) => get<RuleTemplate[]>(t, "/templates").then((r) => r ?? []);
export const applyTemplate = (t: RiskClient, input: { template: string; scene: string; observe: boolean }) =>
  send<{ installed: number; skipped: number }>(t, "POST", "/templates/apply", input);

export const listModels = (t: RiskClient) => get<RiskModel[]>(t, "/models").then((r) => r ?? []);
export const uploadModel = (t: RiskClient, form: FormData) => apiRequest<RiskModel>(`${t.base}/risk/models`, { method: "POST", token: t.token, body: form });
export const updateModel = (t: RiskClient, key: string, input: { name?: string; description?: string; inputs?: string[]; transform?: boolean }) =>
  send<RiskModel>(t, "PUT", `/models/${encodeURIComponent(key)}`, input);
export const deleteModel = (t: RiskClient, key: string) => send<void>(t, "DELETE", `/models/${encodeURIComponent(key)}`);
export const predictModel = (t: RiskClient, key: string, values: Record<string, number>) =>
  send<{ score: number; inputs: string[]; values: number[] }>(t, "POST", `/models/${encodeURIComponent(key)}/predict`, { values });

/** 名单统计（有效条目）：按种类、类型的条数，未来 7 天每天到期的条数（按种类），长期有效的条数 */
export interface ListStats {
  total: number;
  byKind: Partial<Record<ListKind, number>>;
  byType: Partial<Record<ListType, number>>;
  permanent: number;
  expiring: Array<{ day: string; byKind: Partial<Record<ListKind, number>> }>;
}
export const getListStats = (t: RiskClient, q: { app?: number }) => get<ListStats>(t, "/lists/stats", q);

/** sort: "exp" 按到期时间升序（最先到期在前，长期有效排最后）；默认按添加时间倒序 */
export const listEntries = (t: RiskClient, q: { type?: string; kind?: string; value?: string; app?: number; source?: string; active?: boolean; page?: number; limit?: number; sort?: "exp" }) =>
  get<Paged<ListEntry>>(t, "/lists", q);
export const addEntries = (t: RiskClient, input: { listType: ListType; kind: ListKind; values: string[]; appId?: number; scenes?: string[]; reason?: string; durationSeconds?: number }) =>
  send<{ added: number; invalid: string[] | null }>(t, "POST", "/lists", input);
export const removeEntries = (t: RiskClient, ids: string[]) => send<{ removed: number }>(t, "POST", "/lists/remove", { ids });
export const checkLists = (t: RiskClient, input: { appId?: number; scene?: string; values: Partial<Record<ListType, string>> }) =>
  send<ListHit[] | null>(t, "POST", "/lists/check", input).then((r) => r ?? []);
export const rebuildLists = (t: RiskClient) => send<{ entries: number }>(t, "POST", "/lists/rebuild");

export const listPatterns = (t: RiskClient) => get<CepPattern[]>(t, "/cep/patterns").then((r) => r ?? []);
export const savePattern = (t: RiskClient, key: string, p: Partial<CepPattern>) => send<CepPattern>(t, "PUT", `/cep/patterns/${encodeURIComponent(key)}`, p);
export const deletePattern = (t: RiskClient, key: string) => send<void>(t, "DELETE", `/cep/patterns/${encodeURIComponent(key)}`);

/** scene / user 可选：按场景、按用户看分布与趋势（按用户时后端改查明细表） */
export const getDashboard = (t: RiskClient, q: { app?: number; from?: string; to?: string; scene?: string; user?: number }) => get<DashboardData>(t, "/dashboard", q);
/** country / province / city 按属地筛（态势地图点一个地方跳过来） */
export const listDecisions = (t: RiskClient, q: { app?: number; scene?: string; action?: string; user?: number; device?: string; ip?: string; account?: string; rule?: string; release?: string; shadow?: boolean; country?: string; province?: string; city?: string; from?: string; to?: string; page?: number; limit?: number }) =>
  get<Paged<DecisionRow>>(t, "/decisions", q);
export const getDecision = (t: RiskClient, id: string) => get<DecisionDetail>(t, `/decisions/${encodeURIComponent(id)}`);
export const listEvents = (t: RiskClient, q: { app?: number; user?: number; type?: string; device?: string; ip?: string; from?: string; to?: string; limit?: number }) =>
  get<EventRow[]>(t, "/events", q).then((r) => r ?? []);
export const listAlerts = (t: RiskClient, q: { app?: number; pattern?: string; user?: number; from?: string; to?: string; limit?: number }) =>
  get<AlertRow[]>(t, "/alerts", q).then((r) => r ?? []);

/** 复核单全局统计（不受分页影响） */
export interface CaseStats {
  pending: number;
  /** 待复核按风险分段：critical ≥ 80、high 60–79、medium 30–59、low < 30 */
  pendingByLevel: Record<"critical" | "high" | "medium" | "low", number>;
  /** 等得最久的一张待复核单的创建时间 */
  oldestPendingAt?: string;
  /** 近 30 天结案数，按结论：approve 判定为正常、reject 确认有风险 */
  closed30d: Partial<Record<"approve" | "reject", number>>;
}
export const getCaseStats = (t: RiskClient, q: { app?: number }) => get<CaseStats>(t, "/cases/stats", q);

/** 规则近 N 天的命中：daily 与 days 一一对应，最早的一天在前；只统计正式评估 */
export interface RuleHit { rule: string; total: number; lastHour: string; daily: number[] }
export interface RuleHitsView { days: string[]; decisions: number; rules: RuleHit[] }
export const getRuleHits = (t: RiskClient, q: { scene?: string; app?: number; days?: number }) => get<RuleHitsView>(t, "/rules/hits", q);

export const listCases = (t: RiskClient, q: { status?: string; app?: number; user?: number; scene?: string; page?: number; limit?: number }) =>
  get<Paged<RiskCase>>(t, "/cases", q);
export const reviewCase = (t: RiskClient, id: number, input: { verdict: "approve" | "reject"; note: string; allow?: boolean; dispose?: Omit<DisposeInput, "appId" | "userId" | "account" | "deviceId" | "ip"> }) =>
  send<{ case: number; dispose: Record<string, string> | null }>(t, "POST", `/cases/${id}/review`, input);
export const dispose = (t: RiskClient, input: DisposeInput) => send<Record<string, string>>(t, "POST", "/dispose", input);

/** 图数据兜底：没有边或点时服务端可能给 null，界面统一按空数组处理 */
export function normalizeGraph(g: Partial<Subgraph> | null | undefined): Subgraph {
  return { center: g?.center ?? "", nodes: g?.nodes ?? [], links: g?.links ?? [], truncated: g?.truncated ?? false };
}

export const getGraph = (t: RiskClient, q: { type: "user" | "device" | "ip" | "account" | "vid"; app?: number; user?: number; value?: string; depth?: number; fanout?: number; max?: number; days?: number; subnets?: 0 | 1 }) =>
  get<Subgraph>(t, "/graph", q).then(normalizeGraph);
export const getUserProfile = (t: RiskClient, app: number, user: number, days = 30) =>
  get<UserRiskProfile>(t, "/profile", { app, user, days }).then((p) => ({
    ...p,
    graph: p?.graph ? normalizeGraph(p.graph) : undefined,
    timeline: p?.timeline ?? [],
  }));
export const getRiskStatus = (t: RiskClient) => get<RiskStatus>(t, "/status");
export const listAudit = (t: RiskClient, limit = 100) => get<AuditEntry[]>(t, "/audit", { limit }).then((r) => r ?? []);

// ── 关系图回灌（把主库里的历史关系整理进关系图）──

export type BackfillStepStatus = "pending" | "running" | "done" | "skipped" | "failed";
export interface BackfillSource { key: string; label: string; detail: string }
export interface BackfillStep { key: string; label: string; detail: string; status: BackfillStepStatus; rows: number; error?: string; seconds: number }
export interface BackfillProgress {
  status: "running" | "done" | "failed" | string;
  startedAt: string;
  finishedAt?: string | null;
  steps: BackfillStep[] | null;
  written: Record<string, number> | null;
  users: number;
  devices: number;
  ips: number;
  vectors: number;
  proxyIps: number;
  badDevices?: number;
  /** 回灌之后清扫掉的、主库里已删除但关系图还留着的账号数 */
  deletedUsers?: number;
  /** 来源表里属于已删除账号、没有写进图的记录数 */
  skippedDeleted?: number;
  hostingIps: number;
  sharedIps: number;
  v6Lines: number;
  v6Addrs: number;
  error?: string;
}
export interface BackfillRun {
  id: number;
  status: "running" | "done" | "failed";
  operator?: string;
  startedAt: string;
  finishedAt?: string | null;
  progress: BackfillProgress | null;
}
export interface GraphBackfillState { running: boolean; sources: BackfillSource[] | null; run?: BackfillRun | null }

export const getGraphBackfill = (t: RiskClient) => get<GraphBackfillState>(t, "/graph/backfill");
export const startGraphBackfill = (t: RiskClient) => send<{ id: number; started: boolean }>(t, "POST", "/graph/backfill");

// ── 风控开关 ──

export type RiskModule = "decision" | "disposal" | "register" | "geo" | "marketing" | "behavior";

export interface RiskControlSettings {
  enabled: boolean;
  modules: Partial<Record<RiskModule, boolean>>;
  /** 应用级：单独关闭的场景 */
  scenesOff?: string[];
  reason?: string;
  updatedBy?: string;
  updatedAt?: string;
}

/** 某个模块最终是否生效；by 说明被哪一层关掉 */
export interface RiskVerdict { on: boolean; by?: "platform" | "platform_module" | "app" | "app_module" | "scene" }

export interface RiskControlView {
  appId?: number;
  settings: RiskControlSettings;
  /** 应用视图才有：平台那一层开没开 */
  platform?: { enabled: boolean; modules: Partial<Record<RiskModule, boolean>> };
  modules: Array<{ key: RiskModule; name: string; desc: string }>;
  verdicts: Record<RiskModule, RiskVerdict>;
  /** 平台视图才有：改过开关的应用 */
  apps?: Array<{ appId: number; settings: RiskControlSettings }>;
  connected: boolean;
}

export interface RiskControlPatch { enabled?: boolean; modules?: Partial<Record<RiskModule, boolean>>; scenesOff?: string[]; reason?: string }

export const getRiskControl = (t: RiskClient) => get<RiskControlView>(t, "/control");
export const updateRiskControl = (t: RiskClient, patch: RiskControlPatch) => send<RiskControlView>(t, "PUT", "/control", patch);
