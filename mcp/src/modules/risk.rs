//! 风控与防火墙：风控平台（场景、发布与灰度、特征、规则、模型、名单、行为序列、决策留痕、案件复核、处置、关系图与画像、地理风控），以及 IP 封禁与防火墙（事件、设置、自定义规则、WAF 例外、规则目录、测试台）。
//!
//! 风控平台是独立服务 risk-admin：/api/admin/system/risk/<X> 原样转发到它的 /v1/<X>，响应仍是 {code, message, data}，
//! 分页结果为 {list, total, page, pageSize}，应用作用域的查询参数是 app（数字应用 ID）。
//! 每个接口有自己的权限点（system:risk:*），密钥没有时返回 40315；这里的工具都是平台作用域，
//! 单个应用的风控（含应用级开关）在 /api/admin/apps/:appkey/risk/*，经通用接口工具调用。
//!
//! 工作流：场景 / 规则 / 特征 / 模型的修改只进草稿，线上决策只认已发布版本——
//! 改完先 risk_validate_scene 编译检查、risk_simulate 用草稿试跑，再 risk_publish（full 直接生效、canary 灰度、shadow 影子），
//! 灰度观察后 risk_promote 转正或 risk_set_traffic 调比例 / 放弃，出问题 risk_rollback 回到任一历史版本。
//!
//! 防火墙规则集 v2（docs/firewall.md）：入口段（IP、封禁、签名、自定义规则、限流）在解密之前，WAF（Coraza + CRS）在
//! sealed / 旧加密解开之后。改 WAF 设置、自定义规则或例外前先用 risk_firewall_sandbox 试一个请求；
//! 误报优先用 risk_firewall_save_exclusion 按路径与字段排除，不要全局移除规则。

use std::borrow::Cow;
use std::collections::BTreeMap;
use std::ops::Deref;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::{JsonSchema, Schema, SchemaGenerator, json_schema};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, app_id_of, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    // ── 风控平台（risk-admin） ──
    META = GET "/api/admin/system/risk/meta";
    EXPR_VALIDATE = POST "/api/admin/system/risk/expr/validate";
    STATUS = GET "/api/admin/system/risk/status";
    AUDIT = GET "/api/admin/system/risk/audit";
    SCENES = GET "/api/admin/system/risk/scenes";
    SCENE = GET "/api/admin/system/risk/scenes/:key";
    SCENE_SAVE = PUT "/api/admin/system/risk/scenes/:key";
    SCENE_DELETE = DELETE "/api/admin/system/risk/scenes/:key";
    SCENE_BUNDLE = GET "/api/admin/system/risk/scenes/:key/bundle";
    SCENE_VALIDATE = POST "/api/admin/system/risk/scenes/:key/validate";
    SCENE_SIMULATE = POST "/api/admin/system/risk/scenes/:key/simulate";
    SCENE_PUBLISH = POST "/api/admin/system/risk/scenes/:key/publish";
    SCENE_PROMOTE = POST "/api/admin/system/risk/scenes/:key/promote";
    SCENE_ROLLBACK = POST "/api/admin/system/risk/scenes/:key/rollback";
    SCENE_WITHDRAW = POST "/api/admin/system/risk/scenes/:key/withdraw";
    SCENE_TRAFFIC = POST "/api/admin/system/risk/scenes/:key/traffic";
    SCENE_RELEASES = GET "/api/admin/system/risk/scenes/:key/releases";
    RELEASE = GET "/api/admin/system/risk/releases/:id";
    FEATURES = GET "/api/admin/system/risk/features";
    FEATURE_SAVE = PUT "/api/admin/system/risk/features/:key";
    FEATURE_DELETE = DELETE "/api/admin/system/risk/features/:key";
    FEATURE_SQL = GET "/api/admin/system/risk/features/:key/sql";
    FEATURES_SYNC = POST "/api/admin/system/risk/features/sync";
    RULES = GET "/api/admin/system/risk/rules";
    RULE_CREATE = POST "/api/admin/system/risk/rules";
    RULE_UPDATE = PUT "/api/admin/system/risk/rules/:id";
    RULE_DELETE = DELETE "/api/admin/system/risk/rules/:id";
    TEMPLATES = GET "/api/admin/system/risk/templates";
    TEMPLATE_APPLY = POST "/api/admin/system/risk/templates/apply";
    MODELS = GET "/api/admin/system/risk/models";
    MODEL_UPDATE = PUT "/api/admin/system/risk/models/:key";
    MODEL_DELETE = DELETE "/api/admin/system/risk/models/:key";
    MODEL_PREDICT = POST "/api/admin/system/risk/models/:key/predict";
    LISTS = GET "/api/admin/system/risk/lists";
    LISTS_ADD = POST "/api/admin/system/risk/lists";
    LISTS_REMOVE = POST "/api/admin/system/risk/lists/remove";
    LISTS_CHECK = POST "/api/admin/system/risk/lists/check";
    LISTS_REBUILD = POST "/api/admin/system/risk/lists/rebuild";
    PATTERNS = GET "/api/admin/system/risk/cep/patterns";
    PATTERN_SAVE = PUT "/api/admin/system/risk/cep/patterns/:key";
    PATTERN_DELETE = DELETE "/api/admin/system/risk/cep/patterns/:key";
    DASHBOARD = GET "/api/admin/system/risk/dashboard";
    DECISIONS = GET "/api/admin/system/risk/decisions";
    DECISION = GET "/api/admin/system/risk/decisions/:id";
    EVENTS = GET "/api/admin/system/risk/events";
    ALERTS = GET "/api/admin/system/risk/alerts";
    CASES = GET "/api/admin/system/risk/cases";
    CASE_REVIEW = POST "/api/admin/system/risk/cases/:id/review";
    DISPOSE = POST "/api/admin/system/risk/dispose";
    GRAPH = GET "/api/admin/system/risk/graph";
    PROFILE = GET "/api/admin/system/risk/profile";
    // ── 防火墙 ──
    FW_LOGS = GET "/api/admin/system/firewall/logs";
    FW_LOG = GET "/api/admin/system/firewall/logs/:logId";
    FW_LOGS_CLEANUP = DELETE "/api/admin/system/firewall/logs";
    FW_STATS = GET "/api/admin/system/firewall/stats";
    FW_RUNTIME = GET "/api/admin/system/firewall/runtime";
    FW_SETTINGS = GET "/api/admin/system/firewall/settings";
    FW_SETTINGS_UPDATE = PUT "/api/admin/system/firewall/settings";
    FW_RULES = GET "/api/admin/system/firewall/rules";
    FW_RULE_CREATE = POST "/api/admin/system/firewall/rules";
    FW_RULE_UPDATE = PUT "/api/admin/system/firewall/rules/:ruleId";
    FW_RULE_TOGGLE = PATCH "/api/admin/system/firewall/rules/:ruleId";
    FW_RULE_DELETE = DELETE "/api/admin/system/firewall/rules/:ruleId";
    FW_RULE_VALIDATE = POST "/api/admin/system/firewall/rules/validate";
    FW_EXCLUSIONS = GET "/api/admin/system/firewall/exclusions";
    FW_EXCLUSION_CREATE = POST "/api/admin/system/firewall/exclusions";
    FW_EXCLUSION_UPDATE = PUT "/api/admin/system/firewall/exclusions/:exclusionId";
    FW_EXCLUSION_TOGGLE = PATCH "/api/admin/system/firewall/exclusions/:exclusionId";
    FW_EXCLUSION_DELETE = DELETE "/api/admin/system/firewall/exclusions/:exclusionId";
    FW_CATALOG = GET "/api/admin/system/firewall/catalog";
    FW_CATALOG_RULE = GET "/api/admin/system/firewall/catalog/rules/:ruleId";
    FW_SANDBOX = POST "/api/admin/system/firewall/sandbox";
    IP_BANS = GET "/api/admin/system/firewall/bans";
    IP_BAN_MODES = GET "/api/admin/system/firewall/bans/modes";
    IP_BAN = POST "/api/admin/system/firewall/bans";
    IP_UNBAN = DELETE "/api/admin/system/firewall/bans/:banId";
    IP_BAN_STATS = GET "/api/admin/system/firewall/bans/stats";
    IP_BAN_COUNT = GET "/api/admin/system/firewall/bans/count";
    IP_BAN_INSPECT = GET "/api/admin/system/firewall/bans/inspect";
    IP_BAN_BATCH = POST "/api/admin/system/firewall/bans/batch";
    IP_UNBAN_BATCH = POST "/api/admin/system/firewall/bans/unban";
    IP_BAN_UPDATE = PATCH "/api/admin/system/firewall/bans/:banId";
    IP_BAN_UPDATE_BATCH = POST "/api/admin/system/firewall/bans/update";
    // ── 地理风控（风控平台 /geo/*） ──
    GEO_OVERVIEW = GET "/api/admin/system/risk/geo/overview";
    GEO_AREAS = GET "/api/admin/system/risk/geo/areas";
    GEO_LOCATE = GET "/api/admin/system/risk/geo/locate";
    GEO_ZONES = GET "/api/admin/system/risk/geo/zones";
    GEO_ZONE_SAVE = PUT "/api/admin/system/risk/geo/zones/:key";
    GEO_ZONE_DELETE = DELETE "/api/admin/system/risk/geo/zones/:key";
    GEO_PREVIEW = POST "/api/admin/system/risk/geo/preview";
    GEO_RULES = GET "/api/admin/system/risk/geo/rules";
    GEO_RULE_CREATE = POST "/api/admin/system/risk/geo/rules";
    GEO_RULE_UPDATE = PUT "/api/admin/system/risk/geo/rules/:id";
    GEO_RULE_BATCH = POST "/api/admin/system/risk/geo/rules/batch";
    GEO_ANOMALY = GET "/api/admin/system/risk/geo/anomaly";
    GEO_ANOMALY_SAVE = PUT "/api/admin/system/risk/geo/anomaly";
    GEO_DRAFT = GET "/api/admin/system/risk/geo/draft";
    GEO_PUBLISH = POST "/api/admin/system/risk/geo/publish";
    GEO_RELEASES = GET "/api/admin/system/risk/geo/releases";
    GEO_ROLLBACK = POST "/api/admin/system/risk/geo/rollback";
    GEO_WITHDRAW = POST "/api/admin/system/risk/geo/withdraw";
    GEO_HEATMAP = GET "/api/admin/system/risk/geo/heatmap";
    GEO_CLUSTERS = GET "/api/admin/system/risk/geo/clusters";
    GEO_TRAIL = GET "/api/admin/system/risk/geo/trail";
}

// ═══════════════════════ 参数类型与辅助函数 ═══════════════════════

const SCENE_KEY_HELP: &str = "场景键。内置：login、admin_login、register、password_reset、verify_code、payment、invite、lottery、\
signin、cardkey、points_redeem、ad_reward；也可以是自建场景（risk_scenes 可查）";

/// 场景键（必填，非空）。
#[derive(Debug, Clone, Default, Serialize, Deserialize)]
#[serde(transparent)]
pub struct SceneKey(pub String);

impl Deref for SceneKey {
    type Target = str;
    fn deref(&self) -> &str {
        &self.0
    }
}

impl JsonSchema for SceneKey {
    fn inline_schema() -> bool {
        true
    }
    fn schema_name() -> Cow<'static, str> {
        "SceneKey".into()
    }
    fn json_schema(_: &mut SchemaGenerator) -> Schema {
        json_schema!({ "type": "string", "minLength": 1, "description": SCENE_KEY_HELP })
    }
}

/// 读回来再提交时去掉的只读字段（服务端会自己填）。
const READONLY: [&str; 6] = ["state", "ruleCount", "builtin", "updatedAt", "updatedBy", "createdAt"];

/// 可选应用：留空为不限，否则解析成数字应用 ID。
async fn app_opt(app: &str) -> Result<Option<i64>, ToolError> {
    if app.trim().is_empty() {
        return Ok(None);
    }
    Ok(Some(app_id_of(app).await?))
}

/// 去掉只读字段后的可编辑部分；不是对象时为空。
fn editable(item: Option<&Value>) -> Map<String, Value> {
    let mut out = item.and_then(Value::as_object).cloned().unwrap_or_default();
    out.retain(|key, _| !READONLY.contains(&key.as_str()));
    out
}

fn is_not_found(error: &ToolError) -> bool {
    error.0.contains("错误码 40400")
}

/// 在列表里按字段值找第一项（只看对象）。
fn find_item<'a>(items: &'a Value, field: &str, value: &Value) -> Option<&'a Value> {
    items.as_array()?.iter().find(|item| item.is_object() && item.get(field) == Some(value))
}

/// 与 Python 真值判断一致：None、false、0、空串、空数组、空对象为假。
fn truthy(value: Option<&Value>) -> bool {
    match value {
        None | Some(Value::Null) => false,
        Some(Value::Bool(flag)) => *flag,
        Some(Value::Number(number)) => number.as_f64().is_some_and(|n| n != 0.0),
        Some(Value::String(text)) => !text.is_empty(),
        Some(Value::Array(items)) => !items.is_empty(),
        Some(Value::Object(map)) => !map.is_empty(),
    }
}

/// 与 Python `str()` 一致的文本形式（规则目录的客户端筛选用）。
fn py_str(value: Option<&Value>) -> String {
    match value {
        None | Some(Value::Null) => "None".to_owned(),
        Some(Value::String(text)) => text.clone(),
        Some(Value::Bool(true)) => "True".to_owned(),
        Some(Value::Bool(false)) => "False".to_owned(),
        Some(other) => other.to_string(),
    }
}

fn into_object(value: Value) -> Map<String, Value> {
    match value {
        Value::Object(map) => map,
        _ => Map::new(),
    }
}

fn s(text: &str) -> String {
    text.to_owned()
}

fn default_full() -> String {
    s("full")
}
fn default_fixed() -> String {
    s("fixed")
}
fn default_pending() -> String {
    s("pending")
}
fn default_block() -> String {
    s("block")
}
fn default_user() -> String {
    s("user")
}
fn default_city() -> String {
    s("city")
}
fn default_login() -> String {
    s("login")
}
fn default_risk() -> String {
    s("risk")
}
fn default_hour() -> String {
    s("hour")
}
fn default_prefix() -> String {
    s("prefix")
}
fn default_get() -> String {
    s("GET")
}
fn default_plain() -> String {
    s("plain")
}
fn n2() -> i64 {
    2
}
fn n3() -> i64 {
    3
}
fn n24() -> i64 {
    24
}
fn n30() -> i64 {
    30
}
fn n40() -> i64 {
    40
}
fn n50() -> i64 {
    50
}
fn n100() -> i64 {
    100
}
fn n300() -> i64 {
    300
}
fn f3() -> f64 {
    3.0
}
fn f24() -> f64 {
    24.0
}
fn f30() -> f64 {
    30.0
}
fn f100() -> f64 {
    100.0
}
fn f500() -> f64 {
    500.0
}
fn f900() -> f64 {
    900.0
}

// ═══════════════════════ 参数：元数据、场景、发布 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ValidateExpressionParams {
    /// 规则条件表达式（expr-lang，变量见 risk_metadata，特征写 F.<key>、模型写 M.<key>）
    #[schemars(length(min = 1))]
    pub expr: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AuditParams {
    /// 条数
    #[serde(default = "n100")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ScenesParams {
    /// 给了就取这个场景的配置与发布状态；留空列出全部场景
    #[serde(default)]
    pub scene: String,
    /// 改为返回该场景的草稿发布包（场景 + 规则 + 特征 + 模型，发布时就是它）
    #[serde(default)]
    pub bundle: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SceneParams {
    pub scene: SceneKey,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSceneParams {
    pub scene: SceneKey,
    /// 名称
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 只对这些应用（数字 ID）生效；空列表为全部应用
    #[serde(default)]
    pub app_ids: Option<Vec<i64>>,
    /// 场景携带的业务字段 [{key, label, type: string|number|bool|list|object, required}]（整体替换）
    #[serde(default)]
    pub fields: Option<Vec<Map<String, Value>>>,
    /// 决策超时（毫秒）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub timeout_ms: Option<i64>,
    /// 决策出错 / 超时时：open 放行、closed 拒绝
    #[serde(default)]
    #[schemars(extend("enum" = ["open", "closed", null]))]
    pub fail_mode: Option<String>,
    /// 接入方能弹图形验证码（否则 captcha 处置转人工复核）
    #[serde(default)]
    pub captcha_supported: Option<bool>,
    /// 没有任何规则 / 分数段命中时的处置
    #[serde(default)]
    #[schemars(extend("enum" = ["pass", "review", "captcha", "block", "ban", null]))]
    pub default_action: Option<String>,
    /// 最终处置为 ban 时封禁的对象
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["device", "ip", "account", "firewall"]}))]
    pub enforcement_targets: Option<Vec<String>>,
    /// ban 的封禁时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub enforcement_duration_seconds: Option<i64>,
    /// 允许自动封禁；false 时 ban 降为 block（只拦不封）
    #[serde(default)]
    pub auto_ban_allowed: Option<bool>,
    /// 本场景查哪些名单类型（整体替换）
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["ip", "cidr", "device", "account", "user", "email_domain", "phone_prefix", "asn", "country", "ua_keyword"]}))]
    pub list_types: Option<Vec<String>>,
    /// 本场景用到的特征键（整体替换，见 risk_features）
    #[serde(default)]
    pub features: Option<Vec<String>>,
    /// 本场景用到的模型键（整体替换，见 risk_models）
    #[serde(default)]
    pub models: Option<Vec<String>>,
    /// 分数段 [{min, max（含，<=0 为不封顶）, action, level}]（整体替换）
    #[serde(default)]
    pub bands: Option<Vec<Map<String, Value>>>,
    /// 决策流（JDM 决策图 JSON，整体替换）
    #[serde(default)]
    pub flow: Option<Map<String, Value>>,
    /// Rego 策略（package aegis.risk.scene），整体替换；空串为不用策略
    #[serde(default)]
    pub policy: Option<String>,
    /// 启用 / 停用
    #[serde(default)]
    pub enabled: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulateParams {
    pub scene: SceneKey,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 账号
    #[serde(default)]
    pub account: String,
    /// IP 地址
    #[serde(default)]
    pub ip: String,
    /// User-Agent 请求头
    #[serde(default)]
    pub user_agent: String,
    /// 设备 {id, platform, brand, model, osVersion, appVersion, screen, locale, timezone, emulator, rooted, attrs}
    #[serde(default)]
    pub device: Option<Map<String, Value>>,
    /// 网络情报 {country, province, city, isp, asn, proxy, vpn, tor, datacenter, ipScore}
    #[serde(default)]
    pub geo: Option<Map<String, Value>>,
    /// 场景业务字段（见场景 fields）
    #[serde(default)]
    pub extra: Option<Map<String, Value>>,
    /// 假设已通过图形验证码
    #[serde(default)]
    pub captcha_passed: bool,
    /// 其他请求字段，原样并入 request（如 phone、email、amount、targetUserId）
    #[serde(default)]
    pub request_fields: Option<Map<String, Value>>,
    /// 用草稿（true）还是当前生效版本（false）
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub draft: bool,
    /// fixed：特征值与名单命中由 features / lists 给定；live：走决策服务的真实数据源（只读）
    #[serde(default = "default_fixed")]
    #[schemars(extend("enum" = ["fixed", "live"]))]
    pub mode: String,
    /// fixed 模式的特征值 {特征键: 数值}
    #[serde(default)]
    pub features: Option<BTreeMap<String, f64>>,
    /// fixed 模式的名单命中 [{listType, kind, value}]
    #[serde(default)]
    pub lists: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReleasesParams {
    /// 列出这个场景的发布历史与当前状态（正式 / 候选版本、灰度比例、影子）
    #[serde(default)]
    pub scene: String,
    /// 给了就取这个版本的详情（含完整发布包）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub release_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PublishParams {
    pub scene: SceneKey,
    /// 发布说明
    #[serde(default)]
    pub note: String,
    /// full 直接成为正式版本；canary 作为候选按比例灰度；shadow 作为候选影子运行（只留痕不处置）。场景第一次只能 full
    #[serde(default = "default_full")]
    #[schemars(extend("enum" = ["full", "canary", "shadow"]))]
    pub mode: String,
    /// canary 的灰度比例（1-99）
    #[serde(default)]
    #[schemars(range(min = 1, max = 99))]
    pub canary_percent: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetTrafficParams {
    pub scene: SceneKey,
    /// 候选版本的灰度比例（1-99）
    #[serde(default)]
    #[schemars(range(min = 1, max = 99))]
    pub canary_percent: Option<i64>,
    /// 候选版本改为影子运行（只留痕不处置）
    #[serde(default)]
    pub shadow: bool,
    /// 放弃候选版本，全部流量回到正式版本
    #[serde(default)]
    pub drop: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RollbackParams {
    pub scene: SceneKey,
    /// 要回到的历史版本 ID（risk_releases 可查）
    #[schemars(range(min = 1))]
    pub release_id: i64,
}

// ═══════════════════════ 参数：特征、规则、模型 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FeaturesParams {
    /// 给了就只返回这个特征
    #[serde(default)]
    pub feature: String,
    /// 改为返回该流式特征生成的流计算 SQL 预览
    #[serde(default)]
    pub sql: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveFeatureParams {
    /// 特征键（小写字母、数字、下划线，字母开头；表达式里写 F.<key>）
    #[schemars(length(min = 1))]
    pub feature: String,
    /// 类型（新建必填）
    #[serde(default)]
    #[schemars(extend("enum" = ["velocity", "stream", "graph", "vector", "derived", null]))]
    pub kind: Option<String>,
    /// 名称
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 统计主体（user / device / ip / account 等，见 risk_metadata 的 entities）
    #[serde(default)]
    pub entity: Option<String>,
    /// 跨应用统计（global）；默认按应用隔离
    #[serde(default)]
    pub cross_app: Option<bool>,
    /// 取不到时的默认值
    #[serde(default)]
    pub default_value: Option<f64>,
    /// velocity 定义 {windowSeconds, agg: count|distinct, distinctOf, allScenes}
    #[serde(default)]
    pub velocity: Option<Map<String, Value>>,
    /// stream 定义 {events[], scenes[], agg: count|distinct|sum|max|avg, field, windowSeconds, conditions[{field, op, value}]}
    #[serde(default)]
    pub stream: Option<Map<String, Value>>,
    /// graph 定义 {template（见 risk_metadata 的 graphTemplates）, withinDays, cacheTtl}
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
    /// vector 定义 {collection: device|behavior, topK, minScore, output: similar_count|similar_banned|max_score}
    #[serde(default)]
    pub vector: Option<Map<String, Value>>,
    /// derived 的表达式（可引用其他特征 F.<key>）
    #[serde(default)]
    pub expr: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteFeatureParams {
    /// 特征键
    #[schemars(length(min = 1))]
    pub feature: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RulesParams {
    /// 给了就只返回这条规则
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 只看这个场景的规则（含 * 全场景规则）；留空为全部
    #[serde(default)]
    pub scene: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRuleParams {
    /// 给了就修改这条规则（只传要改的字段）；留空为新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 所属场景键；* 为全部场景（新建必填）
    #[serde(default)]
    pub scene: Option<String>,
    /// 规则键（小写字母、数字、下划线，字母开头；同场景唯一，新建必填）
    #[serde(default)]
    pub key: Option<String>,
    /// 名称
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 维度
    #[serde(default)]
    #[schemars(extend("enum" = ["network", "device", "account", "behavior", "geo", "client", "list", "graph", "model", "custom", null]))]
    pub dimension: Option<String>,
    /// 命中条件（expr-lang 表达式，新建必填；变量见 risk_metadata，可先 risk_validate_expression）
    #[serde(default)]
    pub expr: Option<String>,
    /// 命中加分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub score: Option<i64>,
    /// enforce 计分生效、observe 只留痕不计分（新规则建议先观察）
    #[serde(default)]
    #[schemars(extend("enum" = ["enforce", "observe", null]))]
    pub mode: Option<String>,
    /// 命中即强制的处置；空串为只计分
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pass", "review", "captcha", "block", "ban", null]))]
    pub decision: Option<String>,
    /// 优先级（大的先跑）
    #[serde(default)]
    pub priority: Option<i64>,
    /// 命中原因文案，可含 {{F.x}} 等占位
    #[serde(default)]
    pub reason: Option<String>,
    /// 标签（整体替换）
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// 启用 / 停用
    #[serde(default)]
    pub enabled: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteRuleParams {
    /// 规则 ID
    #[schemars(range(min = 1))]
    pub rule_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApplyTemplateParams {
    /// 模板键（risk_templates 结果里的 key）
    #[schemars(length(min = 1))]
    pub template: String,
    pub scene: SceneKey,
    /// 以观察模式安装（只留痕不计分），建议先观察
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub observe: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateModelParams {
    /// 模型键（表达式里写 M.<key>）
    #[schemars(length(min = 1))]
    pub model: String,
    /// 名称
    #[serde(default)]
    pub name: Option<String>,
    /// 说明；不传则保留原说明
    #[serde(default)]
    pub description: Option<String>,
    /// 输入顺序：特征键或请求字段（amount、device.emulator 等），个数必须等于模型特征数
    #[serde(default)]
    pub inputs: Option<Vec<String>>,
    /// 是否套模型自带的输出变换（如 sigmoid）
    #[serde(default)]
    pub transform: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ModelParams {
    /// 模型键（表达式里写 M.<key>）
    #[schemars(length(min = 1))]
    pub model: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PredictModelParams {
    /// 模型键（表达式里写 M.<key>）
    #[schemars(length(min = 1))]
    pub model: String,
    /// 输入值 {输入名: 数值}；没给的输入按 0
    pub values: BTreeMap<String, f64>,
}

// ═══════════════════════ 参数：名单、行为序列 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListsParams {
    /// 名单类型
    #[serde(default)]
    #[schemars(extend("enum" = ["", "ip", "cidr", "device", "account", "user", "email_domain", "phone_prefix", "asn", "country", "ua_keyword"]))]
    pub list_type: String,
    /// block 黑名单、allow 白名单、watch 观察名单
    #[serde(default)]
    #[schemars(extend("enum" = ["", "block", "allow", "watch"]))]
    pub kind: String,
    /// 对象值
    #[serde(default)]
    pub value: String,
    /// 来源（如 manual、decision、cep、review）
    #[serde(default)]
    pub source: String,
    /// 默认只看生效中；false 时包含已过期 / 已移除
    #[serde(default)]
    pub active: Option<bool>,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddListParams {
    /// 名单类型：ip、cidr 网段、device、account、user 用户 ID、email_domain、phone_prefix、asn、country、ua_keyword
    #[schemars(extend("enum" = ["ip", "cidr", "device", "account", "user", "email_domain", "phone_prefix", "asn", "country", "ua_keyword"]))]
    pub list_type: String,
    /// 对象值，一项一个；已在名单里的对象会被改写
    #[schemars(length(min = 1))]
    pub values: Vec<String>,
    /// block 直接拦、allow 直接放、watch 交给规则加分
    #[schemars(extend("enum" = ["block", "allow", "watch"]))]
    pub kind: String,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 只在这些场景生效，留空为全部场景
    #[serde(default)]
    pub scenes: Option<Vec<String>>,
    /// 原因
    #[serde(default)]
    pub reason: String,
    /// 时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub duration_seconds: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RemoveListsParams {
    /// 名单条目 ID 列表（risk_lists 结果里的 id）
    #[schemars(length(min = 1))]
    pub entry_ids: Vec<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CheckListsParams {
    /// 要查的对象 {名单类型: 值}，如 {"ip": "1.1.1.1", "device": "d1"}
    #[schemars(extend("minProperties" = 1))]
    pub values: BTreeMap<String, String>,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 按场景键过滤，留空不限
    #[serde(default)]
    pub scene: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveCepPatternParams {
    /// 模式键（小写字母、数字、下划线，字母开头）
    #[schemars(length(min = 1))]
    pub pattern: String,
    /// 名称
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 启用 / 停用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 按什么分组匹配
    #[serde(default)]
    #[schemars(extend("enum" = ["user", "device", "ip", "account", null]))]
    pub key_by: Option<String>,
    /// 只对这些应用（数字 ID）；空列表为全部
    #[serde(default)]
    pub app_ids: Option<Vec<i64>>,
    /// 步骤（整体替换）[{name, events[], scenes[], actions[], conditions[{field, op, value}], times, contiguous, distinct, absent}]；事件类型与字段见 risk_metadata 的 eventTypes / streamColumns
    #[serde(default)]
    pub steps: Option<Vec<Map<String, Value>>>,
    /// 整个序列的时间窗（秒）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub within_seconds: Option<i64>,
    /// 告警严重程度
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "medium", "high", "critical", null]))]
    pub severity: Option<String>,
    /// 命中后的动作（整体替换）[{kind: list_add|case, target: device|ip|account|user, listKind, durationSeconds}]
    #[serde(default)]
    pub actions: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PatternParams {
    /// 模式键（小写字母、数字、下划线，字母开头）
    #[schemars(length(min = 1))]
    pub pattern: String,
}

// ═══════════════════════ 参数：大盘、留痕、案件、处置、关系图 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DashboardParams {
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 起始时间（RFC 3339），默认 24 小时前
    #[serde(default)]
    pub start: IsoTime,
    /// 结束时间（RFC 3339），默认现在
    #[serde(default)]
    pub end: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DecisionsParams {
    /// 给了就取这一次决策的详情（请求环境、特征、命中、轨迹）
    #[serde(default)]
    pub decision_id: String,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 按场景键过滤，留空不限
    #[serde(default)]
    pub scene: String,
    /// 处置
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pass", "review", "captcha", "block", "ban"]))]
    pub action: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 设备 ID
    #[serde(default)]
    pub device_id: String,
    /// IP 地址
    #[serde(default)]
    pub ip: String,
    /// 账号
    #[serde(default)]
    pub account: String,
    /// 命中过这个规则键
    #[serde(default)]
    pub rule: String,
    /// 由这个发布版本做出的决策
    #[serde(default)]
    pub release: String,
    /// 看影子版本的留痕（默认看正式决策）
    #[serde(default)]
    pub shadow: bool,
    /// 起始时间（RFC 3339），默认 24 小时前
    #[serde(default)]
    pub start: IsoTime,
    /// 结束时间（RFC 3339），默认现在
    #[serde(default)]
    pub end: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EventsParams {
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 事件类型（如 login.fail、payment.paid、decision，见 risk_metadata 的 eventTypes）
    #[serde(default)]
    pub event_type: String,
    /// 设备 ID
    #[serde(default)]
    pub device_id: String,
    /// IP 地址
    #[serde(default)]
    pub ip: String,
    /// 起始时间（RFC 3339），默认 7 天前
    #[serde(default)]
    pub start: IsoTime,
    /// 结束时间（RFC 3339），默认现在
    #[serde(default)]
    pub end: IsoTime,
    /// 条数
    #[serde(default = "n50")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AlertsParams {
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 行为序列模式键
    #[serde(default)]
    pub pattern: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 起始时间（RFC 3339），默认 7 天前
    #[serde(default)]
    pub start: IsoTime,
    /// 结束时间（RFC 3339），默认现在
    #[serde(default)]
    pub end: IsoTime,
    /// 条数
    #[serde(default = "n100")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CasesParams {
    /// pending 待复核、closed 已复核
    #[serde(default = "default_pending")]
    #[schemars(extend("enum" = ["", "pending", "closed"]))]
    pub status: String,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 按场景键过滤，留空不限
    #[serde(default)]
    pub scene: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReviewCaseParams {
    /// 案件 ID
    #[schemars(range(min = 1))]
    pub case_id: i64,
    /// approve 放行（没问题）、reject 确认有风险
    #[schemars(extend("enum" = ["approve", "reject"]))]
    pub verdict: String,
    /// 复核意见
    #[serde(default)]
    pub note: String,
    /// approve 时把案件里的对象加白
    #[serde(default)]
    pub allow: bool,
    /// reject 时的处置：block 拉黑、allow 加白、watch 观察；留空只结案不处置
    #[serde(default)]
    #[schemars(extend("enum" = ["block", "allow", "watch", null]))]
    pub dispose_kind: Option<String>,
    /// reject 处置的对象（device / ip / account / user 进名单，ban_account 封账号，firewall 防火墙封 IP）
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["device", "ip", "account", "user", "ban_account", "firewall"]}))]
    pub dispose_targets: Option<Vec<String>>,
    /// 时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub dispose_duration_seconds: i64,
    /// 处置原因；留空用「复核：意见」
    #[serde(default)]
    pub dispose_reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DisposeParams {
    /// 处置对象：device / ip / account / user 进名单，ban_account 封账号，firewall 防火墙封 IP（全平台，仅 block）
    #[schemars(length(min = 1), extend("items" = {"type": "string", "enum": ["device", "ip", "account", "user", "ban_account", "firewall"]}))]
    pub targets: Vec<String>,
    /// block 拉黑、allow 加白、watch 观察
    #[serde(default = "default_block")]
    #[schemars(extend("enum" = ["block", "allow", "watch"]))]
    pub kind: String,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// 用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 账号
    #[serde(default)]
    pub account: String,
    /// 设备 ID
    #[serde(default)]
    pub device_id: String,
    /// IP 地址
    #[serde(default)]
    pub ip: String,
    /// 时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub duration_seconds: i64,
    /// 原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GraphParams {
    /// 中心对象类型
    #[serde(default = "default_user")]
    #[schemars(extend("enum" = ["user", "device", "ip", "account"]))]
    pub entity_type: String,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
    /// type=user 时的用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// device / ip / account 的值（user 也可直接填用户 ID）
    #[serde(default)]
    pub value: String,
    /// 展开层数
    #[serde(default = "n2")]
    #[schemars(range(min = 1, max = 3))]
    pub depth: i64,
    /// 每个节点最多展开的邻居数
    #[serde(default = "n40")]
    #[schemars(range(min = 5, max = 200))]
    pub fanout: i64,
    /// 最多返回的节点数
    #[serde(default = "n300")]
    #[schemars(range(min = 20, max = 800))]
    pub max_nodes: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProfileParams {
    /// 应用：appKey 或数字应用 ID
    pub app: AppRef,
    /// 用户 ID
    #[schemars(range(min = 1))]
    pub user_id: i64,
    /// 统计最近 N 天
    #[serde(default = "n30")]
    #[schemars(range(min = 1, max = 180))]
    pub days: i64,
}

// ═══════════════════════ 参数：IP 封禁 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct IpBansParams {
    /// 改为返回可选的封禁响应模式与默认模式
    #[serde(default)]
    pub modes: bool,
    /// 改为返回封禁概况（生效中、永久、即将到期、按来源 / 模式 / 国家、近 14 天新增与解除）
    #[serde(default)]
    pub stats: bool,
    /// IP（精确）
    #[serde(default)]
    pub ip: String,
    /// 状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "all", "active", "expired", "revoked"]))]
    pub status: String,
    /// 来源（all / manual / auto / risk / rule）
    #[serde(default)]
    pub source: String,
    /// 国家代码
    #[serde(default)]
    pub country: String,
    /// 响应模式；default = 沿用全局默认
    #[serde(default)]
    pub mode: String,
    /// IP 前缀 / 原因 / 触发规则 / 运营商 / 城市
    #[serde(default)]
    pub keyword: String,
    /// 只看这么多秒内到期的，0 不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub expiring_within: i64,
    /// true 只看永久、false 只看限期
    #[serde(default)]
    #[schemars(extend("enum" = ["", "true", "false"]))]
    pub permanent: String,
    /// 排序
    #[serde(default)]
    #[schemars(extend("enum" = ["", "created_desc", "created_asc", "expires_asc", "ip"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数（防火墙接口用 pageSize）
    #[serde(default)]
    pub page_size: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct IpParams {
    /// IP 地址
    #[schemars(length(min = 1))]
    pub ip: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BanIpsParams {
    /// IP 列表（不接受网段，网段放防火墙设置的 blockedCIDRs）
    #[schemars(length(min = 1, max = 1000))]
    pub ips: Vec<String>,
    /// 原因
    #[serde(default)]
    pub reason: String,
    /// 时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub duration: i64,
    /// 封禁响应模式；留空用全局默认
    #[serde(default)]
    pub mode: String,
    /// tarpit 模式的延迟毫秒数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub delay_ms: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnbanIpsParams {
    /// 要解封的封禁记录 ID；给了就只解封这些
    #[serde(default)]
    pub ban_ids: Option<Vec<i64>>,
    /// 不给 ban_ids 时按条件解封：来源
    #[serde(default)]
    pub source: String,
    /// 按条件：国家代码
    #[serde(default)]
    pub country: String,
    /// 按条件：响应模式
    #[serde(default)]
    pub mode: String,
    /// 按条件：IP 前缀 / 原因 / 触发规则 / 运营商 / 城市
    #[serde(default)]
    pub keyword: String,
    /// 按条件：这么多秒内到期的
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub expiring_within: i64,
    /// 解封备注
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateIpBanParams {
    /// 封禁记录 ID（一条或多条）
    #[schemars(length(min = 1))]
    pub ban_ids: Vec<i64>,
    /// 新的响应模式；空串 = 改回全局默认；不给不改
    #[serde(default)]
    pub mode: Option<String>,
    /// 从现在起再封多少秒，0 = 改为永久；不给不改
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub duration: Option<i64>,
    /// 新的原因；不给不改
    #[serde(default)]
    pub reason: Option<String>,
    /// tarpit 延迟毫秒；不给不改
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub delay_ms: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BanIpParams {
    /// IP 地址
    #[schemars(length(min = 1))]
    pub ip: String,
    /// 原因
    #[serde(default)]
    pub reason: String,
    /// 时长（秒），0 为永久
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub duration: i64,
    /// 封禁响应模式（如 forbidden、silent_drop、tarpit、stealth_404，见 risk_ip_bans modes=true）；留空用全局默认
    #[serde(default)]
    pub mode: String,
    /// tarpit 模式的延迟毫秒数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub delay_ms: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnbanIpParams {
    /// 封禁记录 ID（risk_ip_bans 结果里的 id）
    #[schemars(range(min = 1))]
    pub ban_id: i64,
}

// ═══════════════════════ 参数：地理风控 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OptionalAppParams {
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GeoAreasParams {
    /// 国家代码；留空列出全部国家
    #[serde(default)]
    pub country: String,
    /// 按名称筛选
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGeoZoneParams {
    /// 区域键（表达式里写 "key" in geo.zones）
    #[schemars(extend("pattern" = "^[a-z][a-z0-9_]{1,39}$"))]
    pub key: String,
    /// 名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 画法
    #[schemars(extend("enum" = ["polygon", "circle", "regions"]))]
    pub kind: String,
    /// polygon：GeoJSON Polygon / MultiPolygon，坐标 [经度, 纬度]
    #[serde(default)]
    pub geometry: Option<Map<String, Value>>,
    /// circle：圆心纬度
    #[serde(default)]
    #[schemars(range(min = -90, max = 90))]
    pub center_lat: Option<f64>,
    /// circle：圆心经度
    #[serde(default)]
    #[schemars(range(min = -180, max = 180))]
    pub center_lng: Option<f64>,
    /// circle：半径（公里）
    #[serde(default)]
    #[schemars(range(max = 5000), extend("exclusiveMinimum" = 0))]
    pub radius_km: Option<f64>,
    /// regions：行政区列表
    #[serde(default)]
    #[schemars(extend("items" = {"type": "object", "additionalProperties": {"type": "string"}, "description": "行政区 {country, province?, city?}：只填国家 = 整个国家，填到省 = 整个省"}))]
    pub regions: Option<Vec<BTreeMap<String, String>>>,
    /// 多边形与圆形只对精度不低于它的位置判定
    #[serde(default = "default_city")]
    #[schemars(extend("enum" = ["city", "province", "country"]))]
    pub min_precision: String,
    /// 备注
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GeoZoneKeyParams {
    /// 区域键
    #[schemars(length(min = 1))]
    pub key: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGeoRuleParams {
    /// 规则名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 按地区、ASN、运营商关键词或区域匹配
    #[schemars(extend("enum" = ["region", "asn", "isp", "zone"]))]
    pub target: String,
    /// 拦截 / 放行（有任一启用的放行规则时，没命中放行规则的地址一律拦截）/ 只记录
    #[schemars(extend("enum" = ["block", "allow", "monitor"]))]
    pub action: String,
    /// 给了就覆盖这条规则；留空为新建
    #[serde(default)]
    pub rule_id: String,
    /// target=region 时的地区
    #[serde(default)]
    #[schemars(extend("items" = {"type": "object", "additionalProperties": {"type": "string"}, "description": "行政区 {country, province?, city?}：只填国家 = 整个国家，填到省 = 整个省"}))]
    pub regions: Option<Vec<BTreeMap<String, String>>>,
    /// target=asn 时的 ASN 号
    #[serde(default)]
    pub asns: Option<Vec<i64>>,
    /// target=isp 时的运营商或机构名关键词
    #[serde(default)]
    pub isps: Option<Vec<String>>,
    /// target=zone 时的区域键
    #[serde(default)]
    pub zones: Option<Vec<String>>,
    /// 拦截时的响应方式（防火墙封禁模式，见 risk_ip_bans modes=true）；留空用平台默认
    #[serde(default)]
    pub mode: String,
    /// 原因
    #[serde(default)]
    pub reason: String,
    /// 优先级，大的先判；第一条命中的拦截或放行规则定结论
    #[serde(default)]
    #[schemars(range(min = -1000, max = 1000))]
    pub priority: i64,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 到期时间（RFC 3339），留空为永久
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchGeoRulesParams {
    /// 访问规则 ID
    #[schemars(length(min = 1, max = 500))]
    pub rule_ids: Vec<String>,
    /// 启用 / 停用 / 删除
    #[schemars(extend("enum" = ["enable", "disable", "delete"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGeoAnomalyParams {
    /// 不可能旅行速度阈值（km/h）
    #[serde(default = "f900")]
    #[schemars(range(min = 100, max = 5000))]
    pub max_speed_kmh: f64,
    /// 扣除定位不确定半径后至少移动多远才判速度
    #[serde(default = "f100")]
    #[schemars(range(min = 0, max = 5000))]
    pub min_travel_km: f64,
    /// 两次登录间隔超过它不判速度
    #[serde(default = "f24")]
    #[schemars(range(min = 0, max = 168))]
    pub max_gap_hours: f64,
    /// 画像里至少多少次登录才判新地点与远离常住地
    #[serde(default = "n3")]
    #[schemars(range(min = 0, max = 100))]
    pub min_logins: i64,
    /// 远离常住地的最小距离
    #[serde(default = "f500")]
    #[schemars(range(min = 0, max = 20000))]
    pub home_min_km: f64,
    /// 远离常住地：超过常住范围半径的几倍
    #[serde(default = "f3")]
    #[schemars(range(min = 0, max = 50))]
    pub home_radius_factor: f64,
    /// 常住地权重减半的天数
    #[serde(default = "f30")]
    #[schemars(range(min = 0, max = 365))]
    pub home_half_life_days: f64,
    /// 登录成功后发现这些信号时给本人发异常登录提醒
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["impossible_travel", "new_country", "new_province", "new_city", "far_from_home"]}))]
    pub notify: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewGeoParams {
    /// 区域草稿（与 risk_save_geo_zone 同形，camelCase 字段）
    #[serde(default)]
    pub zone: Option<Map<String, Value>>,
    /// 访问规则草稿（与 risk_save_geo_rule 同形，camelCase 字段）
    #[serde(default)]
    pub rule: Option<Map<String, Value>>,
    /// 用最近 N 天的风控决策回测
    #[serde(default = "n30")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct NoteParams {
    /// 发布说明
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RollbackGeoParams {
    /// 历史版本 ID（risk_geo_releases）
    #[schemars(range(min = 1))]
    pub release_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GeoHeatmapParams {
    /// 登录成功 / 异地登录 / 风控拦截与封禁 / 防火墙地理拦截
    #[serde(default = "default_login")]
    #[schemars(extend("enum" = ["login", "anomaly", "risk", "block"]))]
    pub kind: String,
    /// 最近多少小时
    #[serde(default = "n24")]
    #[schemars(range(min = 1, max = 2160))]
    pub hours: i64,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GeoClustersParams {
    /// 风控拦截与封禁 / 异地登录 / 防火墙地理拦截
    #[serde(default = "default_risk")]
    #[schemars(extend("enum" = ["risk", "anomaly", "block"]))]
    pub kind: String,
    /// 最近多少小时
    #[serde(default = "n24")]
    #[schemars(range(min = 1, max = 720))]
    pub hours: i64,
    /// 限定应用：appKey 或数字应用 ID；留空为全平台 / 不限
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GeoTrailParams {
    /// appKey 或数字应用 ID
    pub app: AppRef,
    /// 用户 ID
    #[schemars(range(min = 1))]
    pub user_id: i64,
    /// 最近多少天
    #[serde(default = "n30")]
    #[schemars(range(min = 1, max = 365))]
    pub days: i64,
}

// ═══════════════════════ 参数：防火墙 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallLogsParams {
    /// 给了就取这一条事件的详情（含命中的全部 WAF 规则）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub log_id: Option<i64>,
    /// IP 地址
    #[serde(default)]
    pub ip: String,
    /// 国家代码
    #[serde(default)]
    pub country: String,
    /// 原因：waf_blocked / waf_observed / custom_rule / rate_limited / blocked_signature …
    #[serde(default)]
    pub reason: String,
    /// WAF 规则 ID（命中明细里任意一条即算）
    #[serde(default)]
    pub waf_rule_id: Option<i64>,
    /// 请求路径包含
    #[serde(default)]
    pub path_pattern: String,
    /// 严重程度
    #[serde(default)]
    #[schemars(extend("enum" = ["", "low", "medium", "high", "critical"]))]
    pub severity: String,
    /// block 拦截 / observe 观察模式本该拦截与出站命中 / log 自定义规则记录
    #[serde(default)]
    #[schemars(extend("enum" = ["", "block", "observe", "log"]))]
    pub action: String,
    /// edge 入口（解密前）/ payload 解密后 WAF / response 出站
    #[serde(default)]
    #[schemars(extend("enum" = ["", "edge", "payload", "response"]))]
    pub stage: String,
    /// 载荷来源：plain 明文 / sealed 接入网关 Transport v2 / legacy 旧加密
    #[serde(default)]
    #[schemars(extend("enum" = ["", "plain", "sealed", "legacy"]))]
    pub transport: String,
    /// 接入网关的 appKey
    #[serde(default)]
    pub app_key: String,
    /// 自定义规则 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_ref: Option<i64>,
    /// 请求 ID / 路径 / UA / 规则名关键字
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339）
    #[serde(default)]
    pub start_time: IsoTime,
    /// 结束时间（RFC 3339）
    #[serde(default)]
    pub end_time: IsoTime,
    /// 排序字段（score = 异常分）
    #[serde(default)]
    #[schemars(extend("enum" = ["", "blocked_at", "ip", "score"]))]
    pub sort_by: String,
    /// 排序方向
    #[serde(default)]
    #[schemars(extend("enum" = ["", "asc", "desc"]))]
    pub sort_order: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数（防火墙接口用 pageSize）
    #[serde(default)]
    pub page_size: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallStatsParams {
    /// 起始时间（RFC 3339），默认 24 小时前
    #[serde(default)]
    pub start_time: IsoTime,
    /// 结束时间（RFC 3339），默认现在
    #[serde(default)]
    pub end_time: IsoTime,
    /// 趋势粒度（minute 只在 6 小时内生效）
    #[serde(default = "default_hour")]
    #[schemars(extend("enum" = ["minute", "hour", "day"]))]
    pub granularity: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallUpdateSettingsParams {
    /// 部分更新，字段名同 risk_firewall_settings 的返回（如 corazaDetectionOnly、corazaAnomalyThreshold、corazaParanoia、corazaDisabledGroups、corazaRemovedRules、trustedCIDRs、globalRate）。列表传 [] 表示清空。
    pub patch: Map<String, Value>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallSaveRuleParams {
    /// 规则名
    #[schemars(length(min = 1, max = 80))]
    pub name: String,
    /// expr 表达式。变量：ip method path query host ua referer contentType headers["x-foo"] args["k"] app country region city isp asn hour weekday encrypted；函数 cidr(ip, "10.0.0.0/8")；运算符 startsWith endsWith contains matches in && || !
    #[schemars(length(min = 1))]
    pub expression: String,
    /// block 拦截 / allow 放行（跳过 WAF）/ log 只记录 / skip_waf 跳过 WAF
    #[schemars(extend("enum" = ["allow", "block", "log", "skip_waf"]))]
    pub action: String,
    /// 给了就修改这条，否则新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 说明
    #[serde(default)]
    pub description: String,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 优先级，越小越先求值；0 = 默认 100
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub priority: i64,
    /// 拦截时的响应方式（封禁模式之一，risk_ip_bans 的 modes 可查；空 = 403 JSON）
    #[serde(default)]
    pub block_mode: String,
    /// 命中后封禁来源 IP 的秒数，0 不封，-1 永久（只有 block 可用）
    #[serde(default)]
    #[schemars(range(min = -1))]
    pub ban_seconds: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallToggleRuleParams {
    /// 规则 ID
    #[schemars(range(min = 1))]
    pub rule_id: i64,
    /// 启用或停用
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallRuleIdParams {
    /// 规则 ID
    #[schemars(range(min = 1))]
    pub rule_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallValidateRuleParams {
    /// expr 表达式
    #[schemars(length(min = 1))]
    pub expression: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallSaveExclusionParams {
    /// 例外名
    #[schemars(length(min = 1, max = 80))]
    pub name: String,
    /// 路径（prefix / exact 以 / 开头；regex 为正则）
    #[schemars(length(min = 1))]
    pub path: String,
    /// 路径匹配方式
    #[serde(default = "default_prefix")]
    #[schemars(extend("enum" = ["prefix", "exact", "regex"]))]
    pub path_match: String,
    /// 要排除的 CRS / Aegis 规则 ID
    #[serde(default)]
    pub rule_ids: Option<Vec<i64>>,
    /// 要排除的规则标签，如 attack-xss
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// 只把这些变量从检查目标里拿掉，如 ARGS:json.content、ARGS:/^json\.items\./；为空则整条移除规则
    #[serde(default)]
    pub targets: Option<Vec<String>>,
    /// 只对这些方法生效，空为全部
    #[serde(default)]
    pub methods: Option<Vec<String>>,
    /// 备注（为什么加这条）
    #[serde(default)]
    pub note: String,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 给了就修改这条，否则新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub exclusion_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallToggleExclusionParams {
    /// 例外 ID
    #[schemars(range(min = 1))]
    pub exclusion_id: i64,
    /// 启用或停用
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallExclusionIdParams {
    /// 例外 ID
    #[schemars(range(min = 1))]
    pub exclusion_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallCatalogParams {
    /// 给了就取这条规则的详情与最近命中
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 按规则 ID 或描述筛选（不区分大小写）
    #[serde(default)]
    pub search: String,
    /// 规则组编号，如 942、aegis
    #[serde(default)]
    pub group: String,
    /// 只看当前生效的规则
    #[serde(default)]
    pub active_only: bool,
    /// 最多返回多少条规则
    #[serde(default = "n100")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FirewallSandboxParams {
    /// 路径加查询串，以 / 开头，如 /api/v1/apps/demo/user/profile?id=1
    #[schemars(length(min = 1))]
    pub url: String,
    /// 请求方法
    #[serde(default = "default_get")]
    pub method: String,
    /// 请求头
    #[serde(default)]
    pub headers: Option<BTreeMap<String, String>>,
    /// 请求体原文
    #[serde(default)]
    pub body_text: String,
    /// 来源 IP，默认 203.0.113.10
    #[serde(default)]
    pub ip: String,
    /// 载荷来源（WAF 都在解密后检测）
    #[serde(default = "default_plain")]
    #[schemars(extend("enum" = ["plain", "sealed", "legacy"]))]
    pub transport: String,
    /// 带一条还没保存的例外（字段同 risk_firewall_save_exclusion 的请求体：name、pathMatch、path、ruleIds、tags、targets、methods）
    #[serde(default)]
    pub draft_exclusion: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CleanupFirewallLogsParams {
    /// 删除这个时间（RFC 3339）之前的全部拦截日志
    #[schemars(length(min = 1))]
    pub before: String,
}

// ═══════════════════════ 工具 ═══════════════════════

#[tool_router(router = risk_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 元数据、状态、审计 ──

    /// 风控平台元数据：表达式变量、实体、维度、名单类型、事件类型、关系图模板、流式字段、处置动作、风险等级、Guard 策略与默认分数段。写规则 / 特征 / 场景前先看它。
    #[tool(meta = kind::read())]
    async fn risk_metadata(&self) -> ToolResult {
        Ok(Reply(META.call().await?))
    }

    /// 校验一条风控表达式能否编译（不保存）。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_validate_expression(&self, Parameters(p): Parameters<ValidateExpressionParams>) -> ToolResult {
        Ok(Reply(EXPR_VALIDATE.call().body(json!({"expr": p.expr})).await?))
    }

    /// 风控平台各组件的运行状态（决策服务、存储、流计算、关系图、向量库等）与各场景生效版本。
    #[tool(meta = kind::read())]
    async fn risk_status(&self) -> ToolResult {
        Ok(Reply(STATUS.call().await?))
    }

    /// 风控平台操作审计：谁在什么时候改了场景、规则、特征、名单，发布、回滚、处置、复核等。
    #[tool(meta = kind::read())]
    async fn risk_audit(&self, Parameters(p): Parameters<AuditParams>) -> ToolResult {
        Ok(Reply(AUDIT.call().query(q! {"limit" => p.limit}).await?))
    }

    // ── 场景 ──

    /// 风控场景列表（含发布状态与规则数），或单个场景的配置 / 草稿发布包。
    #[tool(meta = kind::read())]
    async fn risk_scenes(&self, Parameters(p): Parameters<ScenesParams>) -> ToolResult {
        if p.bundle {
            if p.scene.is_empty() {
                fail!("bundle=true 需要给 scene");
            }
            return Ok(Reply(SCENE_BUNDLE.at(path! {"key" => p.scene}).await?));
        }
        if !p.scene.is_empty() {
            return Ok(Reply(SCENE.at(path! {"key" => p.scene}).await?));
        }
        Ok(Reply(SCENES.call().await?))
    }

    /// 新建或修改风控场景（只传要改的字段，其余沿用当前配置；场景不存在则新建）。只改草稿，risk_publish 后才影响线上。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_save_scene(&self, Parameters(p): Parameters<SaveSceneParams>) -> ToolResult {
        let patch = into_object(body! {
            "name" => p.name, "description" => p.description, "appIds" => p.app_ids, "fields" => p.fields,
            "timeoutMs" => p.timeout_ms, "failMode" => p.fail_mode, "captchaSupported" => p.captcha_supported,
            "defaultAction" => p.default_action, "listTypes" => p.list_types, "features" => p.features,
            "models" => p.models, "bands" => p.bands, "flow" => p.flow, "policy" => p.policy, "enabled" => p.enabled,
        });
        let enforcement = into_object(body! {
            "targets" => p.enforcement_targets, "durationSeconds" => p.enforcement_duration_seconds,
            "autoBanAllowed" => p.auto_ban_allowed,
        });
        if patch.is_empty() && enforcement.is_empty() {
            fail!("没有要修改的字段");
        }
        let current = match SCENE.at(path! {"key" => p.scene}).await {
            Ok(item) => editable(Some(&item)),
            Err(error) if is_not_found(&error) => Map::new(),
            Err(error) => return Err(error),
        };
        let mut payload = current.clone();
        payload.extend(patch);
        payload.insert("key".into(), Value::String(p.scene.0.clone()));
        if !enforcement.is_empty() {
            let mut merged = current.get("enforcement").and_then(Value::as_object).cloned().unwrap_or_default();
            merged.extend(enforcement);
            payload.insert("enforcement".into(), Value::Object(merged));
        }
        Ok(Reply(SCENE_SAVE.at(path! {"key" => p.scene}).body(Value::Object(payload)).await?))
    }

    /// 删除一个风控场景（不可恢复；还有生效发布的要先 risk_withdraw 下线）。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_scene(&self, Parameters(p): Parameters<SceneParams>) -> ToolResult {
        Ok(Reply(SCENE_DELETE.at(path! {"key" => p.scene}).await?))
    }

    /// 编译检查场景草稿（场景 + 规则 + 特征 + 模型），返回是否可发布与问题列表。发布前必跑。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_validate_scene(&self, Parameters(p): Parameters<SceneParams>) -> ToolResult {
        Ok(Reply(SCENE_VALIDATE.at(path! {"key" => p.scene}).await?))
    }

    /// 模拟一次风控决策：返回处置、分数、命中规则、特征值与执行轨迹，不落库、不执行处置。改规则后、发布前先用它验证。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_simulate(&self, Parameters(p): Parameters<SimulateParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        let mut request = into_object(body! {
            "appId" => app_id, "userId" => p.user_id, "account" => non_empty(&p.account), "ip" => non_empty(&p.ip),
            "userAgent" => non_empty(&p.user_agent), "device" => p.device, "geo" => p.geo, "extra" => p.extra,
        });
        if p.captcha_passed {
            request.insert("captchaPassed".into(), Value::Bool(true));
        }
        if let Some(fields) = p.request_fields {
            request.extend(fields);
        }
        Ok(Reply(
            SCENE_SIMULATE
                .at(path! {"key" => p.scene})
                .body(body! {
                    "request" => request, "draft" => p.draft, "mode" => p.mode, "features" => p.features, "lists" => p.lists,
                })
                .await?,
        ))
    }

    // ── 发布、灰度、回滚 ──

    /// 场景的发布历史与当前流量状态，或给 release_id 取单个版本详情。
    #[tool(meta = kind::read())]
    async fn risk_releases(&self, Parameters(p): Parameters<ReleasesParams>) -> ToolResult {
        if let Some(release_id) = p.release_id {
            return Ok(Reply(RELEASE.at(path! {"id" => release_id}).await?));
        }
        if p.scene.is_empty() {
            fail!("需要 scene 或 release_id");
        }
        Ok(Reply(SCENE_RELEASES.at(path! {"key" => p.scene}).await?))
    }

    /// 把场景草稿编译后发布成新版本并下发到决策服务（立即影响线上）。先 risk_validate_scene、risk_simulate，并向用户确认。
    #[tool(meta = kind::destructive())]
    async fn risk_publish(&self, Parameters(p): Parameters<PublishParams>) -> ToolResult {
        if p.mode == "canary" && p.canary_percent.is_none() {
            fail!("canary 发布需要 canary_percent");
        }
        Ok(Reply(
            SCENE_PUBLISH
                .at(path! {"key" => p.scene})
                .body(body! {"note" => p.note, "mode" => p.mode, "canaryPercent" => p.canary_percent})
                .await?,
        ))
    }

    /// 把场景的候选版本（灰度 / 影子）转为正式版本，全量生效。
    #[tool(meta = kind::destructive())]
    async fn risk_promote(&self, Parameters(p): Parameters<SceneParams>) -> ToolResult {
        Ok(Reply(SCENE_PROMOTE.at(path! {"key" => p.scene}).await?))
    }

    /// 调整候选版本的流量：改灰度比例、切影子，或放弃候选。
    #[tool(meta = kind::destructive())]
    async fn risk_set_traffic(&self, Parameters(p): Parameters<SetTrafficParams>) -> ToolResult {
        if !p.drop && !p.shadow && p.canary_percent.is_none() {
            fail!("需要 canary_percent / shadow / drop 之一");
        }
        Ok(Reply(
            SCENE_TRAFFIC
                .at(path! {"key" => p.scene})
                .body(body! {"canaryPercent" => p.canary_percent.unwrap_or(0), "shadow" => p.shadow, "drop" => p.drop})
                .await?,
        ))
    }

    /// 把场景的正式版本切回任一历史版本（立即生效，同时放弃候选版本）。
    #[tool(meta = kind::destructive())]
    async fn risk_rollback(&self, Parameters(p): Parameters<RollbackParams>) -> ToolResult {
        Ok(Reply(SCENE_ROLLBACK.at(path! {"key" => p.scene}).body(json!({"releaseId": p.release_id})).await?))
    }

    /// 下线场景：不再评估，接入方按无发布处理（Guard 默认放行）。需要恢复时重新发布或回滚。
    #[tool(meta = kind::destructive())]
    async fn risk_withdraw(&self, Parameters(p): Parameters<SceneParams>) -> ToolResult {
        Ok(Reply(SCENE_WITHDRAW.at(path! {"key" => p.scene}).await?))
    }

    // ── 特征 ──

    /// 风控特征列表（滑窗 velocity、流式 stream、关系图 graph、向量 vector、派生 derived），或单个特征 / 其流计算 SQL。
    #[tool(meta = kind::read())]
    async fn risk_features(&self, Parameters(p): Parameters<FeaturesParams>) -> ToolResult {
        if p.sql {
            if p.feature.is_empty() {
                fail!("sql=true 需要给 feature");
            }
            return Ok(Reply(FEATURE_SQL.at(path! {"key" => p.feature}).await?));
        }
        let items = FEATURES.call().await?;
        if p.feature.is_empty() {
            return Ok(Reply(items));
        }
        match find_item(&items, "key", &json!(p.feature)) {
            Some(found) => Ok(Reply(found.clone())),
            None => fail!("没有特征 {}", p.feature),
        }
    }

    /// 新建或修改风控特征（只传要改的字段，其余沿用当前定义；保存前服务端会编译校验）。场景引用后经发布生效。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_save_feature(&self, Parameters(p): Parameters<SaveFeatureParams>) -> ToolResult {
        let items = FEATURES.call().await?;
        let current = editable(find_item(&items, "key", &json!(p.feature)));
        if current.is_empty() && p.kind.is_none() {
            fail!("特征 {} 不存在，新建需要 kind", p.feature);
        }
        let mut patch = into_object(body! {
            "kind" => p.kind, "name" => p.name, "description" => p.description, "entity" => p.entity,
            "default" => p.default_value, "velocity" => p.velocity, "stream" => p.stream, "graph" => p.graph,
            "vector" => p.vector, "expr" => p.expr,
        });
        if let Some(cross_app) = p.cross_app {
            patch.insert("global".into(), Value::Bool(cross_app));
        }
        if !current.is_empty() && patch.is_empty() {
            fail!("没有要修改的字段");
        }
        let mut payload = current;
        payload.extend(patch);
        payload.insert("key".into(), Value::String(p.feature.clone()));
        Ok(Reply(FEATURE_SAVE.at(path! {"key" => p.feature}).body(Value::Object(payload)).await?))
    }

    /// 删除一个风控特征（不可恢复；还被场景或规则引用时草稿会编译失败）。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_feature(&self, Parameters(p): Parameters<DeleteFeatureParams>) -> ToolResult {
        Ok(Reply(FEATURE_DELETE.at(path! {"key" => p.feature}).await?))
    }

    /// 按已发布版本重新同步流式特征的流计算作业（缺的建、多的删），作业状态不一致时用。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_sync_features(&self) -> ToolResult {
        Ok(Reply(FEATURES_SYNC.call().await?))
    }

    // ── 规则与模板 ──

    /// 风控规则列表（按优先级），或给 rule_id 取一条。
    #[tool(meta = kind::read())]
    async fn risk_rules(&self, Parameters(p): Parameters<RulesParams>) -> ToolResult {
        let items = RULES.call().query(q! {"scene" => p.scene}).await?;
        let Some(rule_id) = p.rule_id else {
            return Ok(Reply(items));
        };
        match find_item(&items, "id", &json!(rule_id)) {
            Some(found) => Ok(Reply(found.clone())),
            None => fail!("没有规则 {rule_id}"),
        }
    }

    /// 新建或修改风控规则。只改草稿，所属场景 risk_publish 后才影响线上；建议先以 observe 模式发布观察。
    #[tool(meta = kind::write())]
    async fn risk_save_rule(&self, Parameters(p): Parameters<SaveRuleParams>) -> ToolResult {
        let mut patch = into_object(body! {
            "scene" => p.scene, "key" => p.key, "name" => p.name, "description" => p.description,
            "dimension" => p.dimension, "expr" => p.expr, "score" => p.score, "mode" => p.mode, "decision" => p.decision,
            "priority" => p.priority, "reason" => p.reason, "tags" => p.tags, "enabled" => p.enabled,
        });
        if let Some(rule_id) = p.rule_id {
            if patch.is_empty() {
                fail!("没有要修改的字段");
            }
            let items = RULES.call().await?;
            let Some(current) = find_item(&items, "id", &json!(rule_id)) else {
                fail!("没有规则 {rule_id}");
            };
            let mut payload = editable(Some(current));
            payload.extend(patch);
            return Ok(Reply(RULE_UPDATE.at(path! {"id" => rule_id}).body(Value::Object(payload)).await?));
        }
        let missing: Vec<&str> = [("scene", &p.scene), ("key", &p.key), ("expr", &p.expr)]
            .into_iter()
            .filter(|(_, value)| value.as_deref().is_none_or(str::is_empty))
            .map(|(name, _)| name)
            .collect();
        if !missing.is_empty() {
            fail!("新建规则需要 {}", missing.join(" / "));
        }
        patch.entry("enabled").or_insert(Value::Bool(true));
        patch.entry("mode").or_insert(json!("enforce"));
        Ok(Reply(RULE_CREATE.call().body(Value::Object(patch)).await?))
    }

    /// 删除一条风控规则（不可恢复；只想暂停用 risk_save_rule enabled=false）。发布后才从线上消失。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_rule(&self, Parameters(p): Parameters<DeleteRuleParams>) -> ToolResult {
        Ok(Reply(RULE_DELETE.at(path! {"id" => p.rule_id}).await?))
    }

    /// 规则模板目录（成套的常用规则，可一键装到某个场景）。
    #[tool(meta = kind::read())]
    async fn risk_templates(&self) -> ToolResult {
        Ok(Reply(TEMPLATES.call().await?))
    }

    /// 把规则模板装到一个场景（装完即普通规则，进草稿，发布后生效）。
    #[tool(meta = kind::write())]
    async fn risk_apply_template(&self, Parameters(p): Parameters<ApplyTemplateParams>) -> ToolResult {
        Ok(Reply(
            TEMPLATE_APPLY.call().body(json!({"template": p.template, "scene": p.scene, "observe": p.observe})).await?,
        ))
    }

    // ── 模型 ──

    /// 已上传的树模型（LightGBM / XGBoost）：输入顺序、输出变换、大小与更新人。模型文件上传是 multipart，只能在控制台操作。
    #[tool(meta = kind::read())]
    async fn risk_models(&self) -> ToolResult {
        Ok(Reply(MODELS.call().await?))
    }

    /// 修改模型的名称、说明、输入映射与输出变换（不换模型文件；换文件到控制台上传）。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_update_model(&self, Parameters(p): Parameters<UpdateModelParams>) -> ToolResult {
        if p.name.is_none() && p.description.is_none() && p.inputs.is_none() && p.transform.is_none() {
            fail!("没有要修改的字段");
        }
        let description = match p.description {
            Some(description) => description,
            None => {
                let items = MODELS.call().await?;
                let Some(current) = find_item(&items, "key", &json!(p.model)) else {
                    fail!("没有模型 {}", p.model);
                };
                match current.get("description") {
                    Some(Value::String(text)) => text.clone(),
                    other if truthy(other) => py_str(other),
                    _ => String::new(),
                }
            }
        };
        Ok(Reply(
            MODEL_UPDATE
                .at(path! {"key" => p.model})
                .body(body! {"name" => p.name, "description" => description, "inputs" => p.inputs, "transform" => p.transform})
                .await?,
        ))
    }

    /// 删除一个模型（不可恢复；还被场景引用时草稿会编译失败）。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_model(&self, Parameters(p): Parameters<ModelParams>) -> ToolResult {
        Ok(Reply(MODEL_DELETE.at(path! {"key" => p.model}).await?))
    }

    /// 用一组输入试算模型分数（不落库）。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_predict_model(&self, Parameters(p): Parameters<PredictModelParams>) -> ToolResult {
        Ok(Reply(MODEL_PREDICT.at(path! {"key" => p.model}).body(json!({"values": p.values})).await?))
    }

    // ── 名单 ──

    /// 风控名单（黑 / 白 / 观察 × 十种对象类型）。
    #[tool(meta = kind::read())]
    async fn risk_lists(&self, Parameters(p): Parameters<ListsParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            LISTS
                .call()
                .query(q! {
                    "type" => p.list_type, "kind" => p.kind, "value" => p.value, "app" => app_id, "source" => p.source,
                    "active" => p.active, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 批量写入风控名单，立即对线上决策生效（不需要发布）。执行前先向用户确认对象。
    #[tool(meta = kind::destructive())]
    async fn risk_add_list(&self, Parameters(p): Parameters<AddListParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            LISTS_ADD
                .call()
                .body(body! {
                    "listType" => p.list_type, "kind" => p.kind, "values" => p.values, "appId" => app_id,
                    "scenes" => p.scenes, "reason" => p.reason, "durationSeconds" => p.duration_seconds,
                })
                .await?,
        ))
    }

    /// 移除风控名单条目，立即生效。移除黑名单即解除拦截。
    #[tool(meta = kind::destructive())]
    async fn risk_remove_lists(&self, Parameters(p): Parameters<RemoveListsParams>) -> ToolResult {
        Ok(Reply(LISTS_REMOVE.call().body(json!({"ids": p.entry_ids})).await?))
    }

    /// 检测一组对象命中了哪些名单（不跑规则）。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_check_lists(&self, Parameters(p): Parameters<CheckListsParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            LISTS_CHECK
                .call()
                .body(body! {"appId" => app_id, "scene" => non_empty(&p.scene), "values" => p.values})
                .await?,
        ))
    }

    /// 从数据库全量重建名单的 Redis 索引（索引丢失或怀疑不一致时用，重建期间名单判定可能短暂不准）。
    #[tool(meta = kind::destructive())]
    async fn risk_rebuild_lists(&self) -> ToolResult {
        Ok(Reply(LISTS_REBUILD.call().await?))
    }

    // ── 行为序列（CEP） ──

    /// 行为序列模式（Flink CEP）：按用户 / 设备 / IP / 账号在时间窗内匹配事件序列，命中后加名单或开案件。
    #[tool(meta = kind::read())]
    async fn risk_cep_patterns(&self) -> ToolResult {
        Ok(Reply(PATTERNS.call().await?))
    }

    /// 新建或修改行为序列模式（只传要改的字段，其余沿用当前定义）。保存即被 Flink 作业拉取，不需要发布。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_save_cep_pattern(&self, Parameters(p): Parameters<SaveCepPatternParams>) -> ToolResult {
        let has_steps = p.steps.as_ref().is_some_and(|steps| !steps.is_empty());
        let patch = into_object(body! {
            "name" => p.name, "description" => p.description, "enabled" => p.enabled, "keyBy" => p.key_by,
            "appIds" => p.app_ids, "steps" => p.steps, "withinSeconds" => p.within_seconds, "severity" => p.severity,
            "actions" => p.actions,
        });
        if patch.is_empty() {
            fail!("没有要修改的字段");
        }
        let items = PATTERNS.call().await?;
        let current = editable(find_item(&items, "key", &json!(p.pattern)));
        if current.is_empty() && !has_steps {
            fail!("模式 {} 不存在，新建需要 steps", p.pattern);
        }
        let mut payload = current;
        payload.extend(patch);
        payload.insert("key".into(), Value::String(p.pattern.clone()));
        Ok(Reply(PATTERN_SAVE.at(path! {"key" => p.pattern}).body(Value::Object(payload)).await?))
    }

    /// 删除一个行为序列模式（不可恢复；只想暂停用 risk_save_cep_pattern enabled=false）。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_cep_pattern(&self, Parameters(p): Parameters<PatternParams>) -> ToolResult {
        Ok(Reply(PATTERN_DELETE.at(path! {"key" => p.pattern}).await?))
    }

    // ── 大盘与留痕 ──

    /// 风控大盘：决策量、各处置 / 场景分布与趋势、命中最多的规则、决策耗时（均值 / P50 / P99）。
    #[tool(meta = kind::read())]
    async fn risk_dashboard(&self, Parameters(p): Parameters<DashboardParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(DASHBOARD.call().query(q! {"app" => app_id, "from" => p.start, "to" => p.end}).await?))
    }

    /// 风控决策留痕（排查起点：按用户 / 设备 / IP / 账号 / 规则 / 处置 / 时间筛），或给 decision_id 取详情。
    #[tool(meta = kind::read())]
    async fn risk_decisions(&self, Parameters(p): Parameters<DecisionsParams>) -> ToolResult {
        if !p.decision_id.is_empty() {
            return Ok(Reply(DECISION.at(path! {"id" => p.decision_id}).await?));
        }
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            DECISIONS
                .call()
                .query(q! {
                    "app" => app_id, "scene" => p.scene, "action" => p.action, "user" => p.user_id, "device" => p.device_id,
                    "ip" => p.ip, "account" => p.account, "rule" => p.rule, "release" => p.release,
                    "shadow" => p.shadow.then_some(true), "page" => p.page, "limit" => p.limit,
                    "from" => p.start, "to" => p.end,
                })
                .await?,
        ))
    }

    /// 风控行为事件流（业务上报的登录、支付、邀请等事件），流式特征与行为序列都基于它。
    #[tool(meta = kind::read())]
    async fn risk_events(&self, Parameters(p): Parameters<EventsParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            EVENTS
                .call()
                .query(q! {
                    "app" => app_id, "user" => p.user_id, "type" => p.event_type, "device" => p.device_id, "ip" => p.ip,
                    "limit" => p.limit, "from" => p.start, "to" => p.end,
                })
                .await?,
        ))
    }

    /// 行为序列（CEP）告警：哪个模式在什么对象上命中、涉及哪些事件。
    #[tool(meta = kind::read())]
    async fn risk_alerts(&self, Parameters(p): Parameters<AlertsParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            ALERTS
                .call()
                .query(q! {
                    "app" => app_id, "pattern" => p.pattern, "user" => p.user_id, "limit" => p.limit,
                    "from" => p.start, "to" => p.end,
                })
                .await?,
        ))
    }

    // ── 案件复核与人工处置 ──

    /// 风控案件（review 处置与行为序列开出的人工复核单）。
    #[tool(meta = kind::read())]
    async fn risk_cases(&self, Parameters(p): Parameters<CasesParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            CASES
                .call()
                .query(q! {
                    "status" => p.status, "app" => app_id, "user" => p.user_id, "scene" => p.scene,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 复核一个风控案件并结案：reject 可按所选对象拉黑 / 封禁，approve 可把对象加白。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn risk_review_case(&self, Parameters(p): Parameters<ReviewCaseParams>) -> ToolResult {
        let has_targets = p.dispose_targets.as_ref().is_some_and(|targets| !targets.is_empty());
        let has_kind = p.dispose_kind.as_deref().is_some_and(|kind| !kind.is_empty());
        let mut dispose = None;
        if has_kind || has_targets {
            if p.verdict != "reject" {
                fail!("只有 reject 才能附带处置");
            }
            if !has_targets {
                fail!("处置需要 dispose_targets");
            }
            let kind = p.dispose_kind.as_deref().filter(|kind| !kind.is_empty()).unwrap_or("block");
            dispose = Some(body! {
                "kind" => kind, "targets" => p.dispose_targets, "durationSeconds" => p.dispose_duration_seconds,
                "reason" => non_empty(&p.dispose_reason),
            });
        }
        Ok(Reply(
            CASE_REVIEW
                .at(path! {"id" => p.case_id})
                .body(body! {"verdict" => p.verdict, "note" => p.note, "allow" => p.allow, "dispose" => dispose})
                .await?,
        ))
    }

    /// 人工处置：把用户 / 账号 / 设备 / IP 拉黑、加白或观察，或封账号、防火墙封 IP。立即生效，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn risk_dispose(&self, Parameters(p): Parameters<DisposeParams>) -> ToolResult {
        if p.user_id.is_none() && p.account.is_empty() && p.device_id.is_empty() && p.ip.is_empty() {
            fail!("需要 user_id / account / device_id / ip 之一来确定对象");
        }
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            DISPOSE
                .call()
                .body(body! {
                    "appId" => app_id, "userId" => p.user_id, "account" => non_empty(&p.account),
                    "deviceId" => non_empty(&p.device_id), "ip" => non_empty(&p.ip), "kind" => p.kind,
                    "targets" => p.targets, "durationSeconds" => p.duration_seconds, "reason" => p.reason,
                })
                .await?,
        ))
    }

    // ── 关系图与画像 ──

    /// 以一个用户 / 设备 / IP / 账号为中心展开关联关系图（共用设备、共用 IP、邀请关系等，含被封标记），查团伙用。
    #[tool(meta = kind::read())]
    async fn risk_graph(&self, Parameters(p): Parameters<GraphParams>) -> ToolResult {
        if p.entity_type == "user" && p.user_id.is_none() && p.value.is_empty() {
            fail!("type=user 需要 user_id（以及 app）");
        }
        if p.entity_type != "user" && p.value.is_empty() {
            fail!("type={} 需要 value", p.entity_type);
        }
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            GRAPH
                .call()
                .query(q! {
                    "type" => p.entity_type, "app" => app_id, "user" => p.user_id, "value" => p.value,
                    "depth" => p.depth, "fanout" => p.fanout, "max" => p.max_nodes,
                })
                .await?,
        ))
    }

    /// 用户风险画像：近 N 天决策汇总与逐日趋势、用过的设备与 IP、最近的特征 / 模型分、所在名单、设备指纹与相似设备。
    #[tool(meta = kind::read())]
    async fn risk_profile(&self, Parameters(p): Parameters<ProfileParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(PROFILE.call().query(q! {"app" => app_id, "user" => p.user_id, "days" => p.days}).await?))
    }

    // ── 防火墙：IP 封禁 ──

    /// 防火墙 IP 封禁记录（多条件筛选），或 modes=true 列出封禁响应模式，或 stats=true 看概况。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_ip_bans(&self, Parameters(p): Parameters<IpBansParams>) -> ToolResult {
        if p.modes {
            return Ok(Reply(IP_BAN_MODES.call().await?));
        }
        if p.stats {
            return Ok(Reply(IP_BAN_STATS.call().await?));
        }
        Ok(Reply(
            IP_BANS
                .call()
                .query(q! {
                    "ip" => p.ip, "status" => p.status, "source" => p.source, "country" => p.country, "mode" => p.mode,
                    "keyword" => p.keyword, "expiringWithin" => (p.expiring_within != 0).then_some(p.expiring_within),
                    "permanent" => p.permanent, "sort" => p.sort, "page" => p.page, "pageSize" => p.page_size,
                })
                .await?,
        ))
    }

    /// 查一个 IP 现在会不会被防火墙拦、被哪一层拦（IP 精确封禁 / 地理访问规则，geo 字段是地理规则的判定），以及它的封禁历史与 24 小时、7 天拦截次数。不改任何统计。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_inspect_ip(&self, Parameters(p): Parameters<IpParams>) -> ToolResult {
        Ok(Reply(IP_BAN_INSPECT.call().query(q! {"ip" => p.ip}).await?))
    }

    /// 批量封禁 IP（去重；已在封禁中的跳过；逐条返回结果）。执行前先向用户确认，别封到自己的出口 IP。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_ban_ips(&self, Parameters(p): Parameters<BanIpsParams>) -> ToolResult {
        Ok(Reply(
            IP_BAN_BATCH
                .call()
                .body(body! {
                    "ips" => p.ips, "reason" => p.reason, "duration" => p.duration, "mode" => non_empty(&p.mode),
                    "delayMs" => p.delay_ms,
                })
                .await?,
        ))
    }

    /// 批量解除防火墙 IP 封禁：给 ban_ids 解封选中的；否则按条件解封全部匹配的生效中封禁（先计数并向用户复述条数确认，服务端会核对条数）。单次最多 5000 条。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_unban_ips(&self, Parameters(p): Parameters<UnbanIpsParams>) -> ToolResult {
        if let Some(ban_ids) = p.ban_ids.filter(|ids| !ids.is_empty()) {
            return Ok(Reply(IP_UNBAN_BATCH.call().body(body! {"ids" => ban_ids, "note" => p.note}).await?));
        }
        let mut filter = q! {
            "source" => p.source, "country" => p.country, "mode" => p.mode, "keyword" => p.keyword,
            "expiringWithin" => (p.expiring_within != 0).then_some(p.expiring_within),
        };
        if filter.is_empty() {
            fail!("按条件解封至少要给一个条件（不提供「全部解封」）");
        }
        filter.insert("status".into(), json!("active"));
        let counted = IP_BAN_COUNT.call().query(filter.clone()).await?;
        let expected = match &counted {
            Value::Object(map) => map.get("total").cloned().unwrap_or(json!(0)),
            _ => json!(0),
        };
        if !truthy(Some(&expected)) {
            return Ok(Reply(json!({"total": 0, "succeeded": 0, "skipped": 0, "failed": 0, "items": []})));
        }
        Ok(Reply(
            IP_UNBAN_BATCH.call().body(body! {"filter" => filter, "expected" => expected, "note" => p.note}).await?,
        ))
    }

    /// 修改生效中的 IP 封禁（响应模式、时长、原因、tarpit 延迟）。仅超级管理员。
    #[tool(meta = kind::write())]
    async fn risk_update_ip_ban(&self, Parameters(p): Parameters<UpdateIpBanParams>) -> ToolResult {
        let patch = into_object(
            body! {"mode" => p.mode, "duration" => p.duration, "reason" => p.reason, "delayMs" => p.delay_ms},
        );
        if patch.is_empty() {
            fail!("没有要修改的字段");
        }
        if let [ban_id] = p.ban_ids[..] {
            return Ok(Reply(IP_BAN_UPDATE.at(path! {"banId" => ban_id}).body(Value::Object(patch)).await?));
        }
        let mut payload = Map::new();
        payload.insert("ids".into(), json!(p.ban_ids));
        payload.extend(patch);
        Ok(Reply(IP_BAN_UPDATE_BATCH.call().body(Value::Object(payload)).await?))
    }

    /// 在防火墙封禁一个 IP（全平台所有请求都被拦）。执行前先向用户确认，别封到自己的出口 IP。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_ban_ip(&self, Parameters(p): Parameters<BanIpParams>) -> ToolResult {
        Ok(Reply(
            IP_BAN
                .call()
                .body(body! {
                    "ip" => p.ip, "reason" => p.reason, "duration" => p.duration, "mode" => non_empty(&p.mode),
                    "delayMs" => p.delay_ms,
                })
                .await?,
        ))
    }

    /// 解除一条防火墙 IP 封禁。仅超级管理员。
    #[tool(meta = kind::write())]
    async fn risk_unban_ip(&self, Parameters(p): Parameters<UnbanIpParams>) -> ToolResult {
        Ok(Reply(IP_UNBAN.at(path! {"banId" => p.ban_id}).await?))
    }

    // ── 地理风控（风控平台） ──
    //
    // 区域、访问规则、异地判定设置三样是草稿，risk_publish_geo 整份发布才生效：主服务防火墙按访问规则判定全部请求，
    // 风控决策里有 geo.* 变量（位置、所在区域、不可能旅行、新国家……），登录成功后更新账号的地理画像。
    // 位置一律按 netgeo 离线数据：国家是 ISO 代码（港澳台为 HK / MO / TW），国内省市写全称（risk_geo_areas 可查）。

    /// 地理风控运行概况：生效版本、草稿改动与问题数、区域与规则数、近 24 小时防火墙命中与拦截、异地登录次数、地理规则参与的决策数、趋势与拦截最多的地方。
    #[tool(meta = kind::read())]
    async fn risk_geo_overview(&self, Parameters(p): Parameters<OptionalAppParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(GEO_OVERVIEW.call().query(q! {"app" => app_id}).await?))
    }

    /// 属地目录：不带国家时列国家，带国家时列它的省份与城市（含代表坐标）。写行政区条件前先查准写法。
    #[tool(meta = kind::read())]
    async fn risk_geo_areas(&self, Parameters(p): Parameters<GeoAreasParams>) -> ToolResult {
        Ok(Reply(GEO_AREAS.call().query(q! {"country" => p.country, "q" => p.keyword}).await?))
    }

    /// 一个地址的属地与坐标、位于哪些区域，以及草稿与生效版本的访问规则各会怎么判。
    #[tool(meta = kind::read())]
    async fn risk_geo_locate(&self, Parameters(p): Parameters<IpParams>) -> ToolResult {
        Ok(Reply(GEO_LOCATE.call().query(q! {"ip" => p.ip}).await?))
    }

    /// 地理区域草稿（多边形、圆形、行政区三种画法），带引用它的访问规则名。
    #[tool(meta = kind::read())]
    async fn risk_geo_zones(&self) -> ToolResult {
        Ok(Reply(GEO_ZONES.call().await?))
    }

    /// 新建或覆盖一个区域草稿（发布前不影响线上）。保存前可用 risk_preview_geo 回测覆盖面。仅超级管理员。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_save_geo_zone(&self, Parameters(p): Parameters<SaveGeoZoneParams>) -> ToolResult {
        Ok(Reply(
            GEO_ZONE_SAVE
                .at(path! {"key" => p.key})
                .body(body! {
                    "name" => p.name, "kind" => p.kind, "geometry" => p.geometry, "centerLat" => p.center_lat,
                    "centerLng" => p.center_lng, "radiusKm" => p.radius_km, "regions" => p.regions,
                    "minPrecision" => p.min_precision, "note" => p.note,
                })
                .await?,
        ))
    }

    /// 删除一个区域草稿（还被访问规则引用时拒绝）。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_delete_geo_zone(&self, Parameters(p): Parameters<GeoZoneKeyParams>) -> ToolResult {
        Ok(Reply(GEO_ZONE_DELETE.at(path! {"key" => p.key}).await?))
    }

    /// 地理访问规则草稿（优先级从高到低），带近 24 小时命中次数与是否已过期。
    #[tool(meta = kind::read())]
    async fn risk_geo_rules(&self) -> ToolResult {
        Ok(Reply(GEO_RULES.call().await?))
    }

    /// 新建或覆盖一条访问规则草稿（发布前不影响线上）。保存前可用 risk_preview_geo 回测。仅超级管理员。
    #[tool(meta = kind::write())]
    async fn risk_save_geo_rule(&self, Parameters(p): Parameters<SaveGeoRuleParams>) -> ToolResult {
        let payload = body! {
            "name" => p.name, "target" => p.target, "action" => p.action, "regions" => p.regions, "asns" => p.asns,
            "isps" => p.isps, "zones" => p.zones, "mode" => p.mode, "reason" => p.reason, "priority" => p.priority,
            "enabled" => p.enabled, "expiresAt" => non_empty(&p.expires_at),
        };
        if !p.rule_id.is_empty() {
            return Ok(Reply(GEO_RULE_UPDATE.at(path! {"id" => p.rule_id}).body(payload).await?));
        }
        Ok(Reply(GEO_RULE_CREATE.call().body(payload).await?))
    }

    /// 批量启用、停用或删除访问规则草稿（删除不可恢复，发布后才影响线上）。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_batch_geo_rules(&self, Parameters(p): Parameters<BatchGeoRulesParams>) -> ToolResult {
        Ok(Reply(GEO_RULE_BATCH.call().body(json!({"ids": p.rule_ids, "action": p.action})).await?))
    }

    /// 异地登录判定阈值（不可能旅行速度、最小移动距离、常住地范围、要提醒本人的信号）。分值在规则里（risk_rules 的 geo 维度）。
    #[tool(meta = kind::read())]
    async fn risk_geo_anomaly(&self) -> ToolResult {
        Ok(Reply(GEO_ANOMALY.call().await?))
    }

    /// 保存异地登录判定阈值草稿（发布后生效）。仅超级管理员。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_save_geo_anomaly(&self, Parameters(p): Parameters<SaveGeoAnomalyParams>) -> ToolResult {
        let notify = p.notify.unwrap_or_else(|| vec![s("impossible_travel"), s("new_country")]);
        Ok(Reply(
            GEO_ANOMALY_SAVE
                .call()
                .body(body! {
                    "maxSpeedKmh" => p.max_speed_kmh, "minTravelKm" => p.min_travel_km, "maxGapHours" => p.max_gap_hours,
                    "minLogins" => p.min_logins, "homeMinKm" => p.home_min_km, "homeRadiusFactor" => p.home_radius_factor,
                    "homeHalfLifeDays" => p.home_half_life_days, "notify" => notify,
                })
                .await?,
        ))
    }

    /// 回测一个区域或一条访问规则草稿：最近 N 天的风控决策里会覆盖多少决策、账号、地址与登录（不保存）。
    #[tool(meta = kind::write_idempotent())]
    async fn risk_preview_geo(&self, Parameters(p): Parameters<PreviewGeoParams>) -> ToolResult {
        if p.zone.is_none() == p.rule.is_none() {
            fail!("zone 与 rule 二选一");
        }
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(
            GEO_PREVIEW
                .call()
                .body(body! {"zone" => p.zone, "rule" => p.rule, "days" => p.days, "appId" => app_id})
                .await?,
        ))
    }

    /// 草稿全貌：编出来的地理策略、编译问题、相对生效版本新增 / 修改 / 删除了哪些区域与规则。发布前先看。
    #[tool(meta = kind::read())]
    async fn risk_geo_draft(&self) -> ToolResult {
        Ok(Reply(GEO_DRAFT.call().await?))
    }

    /// 把地理草稿整份发布（防火墙立刻按新的访问规则判定全部请求）。先 risk_geo_draft 核对改动并向用户确认。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_publish_geo(&self, Parameters(p): Parameters<NoteParams>) -> ToolResult {
        Ok(Reply(GEO_PUBLISH.call().body(json!({"note": p.note})).await?))
    }

    /// 地理策略的历史版本（带区域数、规则数），liveId 是当前生效的版本。
    #[tool(meta = kind::read())]
    async fn risk_geo_releases(&self) -> ToolResult {
        Ok(Reply(GEO_RELEASES.call().await?))
    }

    /// 让一个历史版本重新生效（草稿不动）。执行前向用户确认。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_rollback_geo(&self, Parameters(p): Parameters<RollbackGeoParams>) -> ToolResult {
        Ok(Reply(GEO_ROLLBACK.call().body(json!({"id": p.release_id})).await?))
    }

    /// 撤下地理策略：防火墙不再按地理规则拦截，决策里没有区域、异地阈值回到默认。执行前向用户确认。仅超级管理员。
    #[tool(meta = kind::destructive())]
    async fn risk_withdraw_geo(&self) -> ToolResult {
        Ok(Reply(GEO_WITHDRAW.call().body(json!({})).await?))
    }

    /// 位置热力（按属地聚合，带代表坐标与次数，另给按国家的合计）。防火墙地理拦截是全平台的，不按应用筛。
    #[tool(meta = kind::read())]
    async fn risk_geo_heatmap(&self, Parameters(p): Parameters<GeoHeatmapParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(GEO_HEATMAP.call().query(q! {"kind" => p.kind, "hours" => p.hours, "app" => app_id}).await?))
    }

    /// 来源聚集区：位置按约 156 公里见方的格子归并，排前 50，带地址数、账号数与最常见的规则。
    #[tool(meta = kind::read())]
    async fn risk_geo_clusters(&self, Parameters(p): Parameters<GeoClustersParams>) -> ToolResult {
        let app_id = app_opt(&p.app).await?;
        Ok(Reply(GEO_CLUSTERS.call().query(q! {"kind" => p.kind, "hours" => p.hours, "app" => app_id}).await?))
    }

    /// 一个账号的登录轨迹（每段移动的距离、速度、是否不可能旅行、登录后判出的异常）与当前地理画像（常住地、去过的地方）。
    #[tool(meta = kind::read())]
    async fn risk_geo_trail(&self, Parameters(p): Parameters<GeoTrailParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(GEO_TRAIL.call().query(q! {"app" => app_id, "user" => p.user_id, "days" => p.days}).await?))
    }

    // ── 防火墙日志与规则集 v2 ──

    /// 防火墙事件列表（拦截、观察、记录），或给 log_id 取详情。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_logs(&self, Parameters(p): Parameters<FirewallLogsParams>) -> ToolResult {
        if let Some(log_id) = p.log_id {
            return Ok(Reply(FW_LOG.at(path! {"logId" => log_id}).await?));
        }
        Ok(Reply(
            FW_LOGS
                .call()
                .query(q! {
                    "ip" => p.ip, "country" => p.country, "reason" => p.reason, "wafRuleId" => p.waf_rule_id,
                    "pathPattern" => p.path_pattern, "severity" => p.severity, "action" => p.action, "stage" => p.stage,
                    "transport" => p.transport, "appKey" => p.app_key, "ruleRef" => p.rule_ref, "keyword" => p.keyword,
                    "startTime" => p.start_time, "endTime" => p.end_time, "sortBy" => p.sort_by, "sortOrder" => p.sort_order,
                    "page" => p.page, "pageSize" => p.page_size,
                })
                .await?,
        ))
    }

    /// 防火墙统计：拦截 / 观察 / 记录总量、独立 IP、环比，按原因、规则组、国家、IP、路径、阶段、载荷来源、自定义规则、应用排行，以及趋势。只数拦截的排行不含观察事件。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_stats(&self, Parameters(p): Parameters<FirewallStatsParams>) -> ToolResult {
        Ok(Reply(
            FW_STATS
                .call()
                .query(q! {"startTime" => p.start_time, "endTime" => p.end_time, "granularity" => p.granularity})
                .await?,
        ))
    }

    /// 防火墙在本副本的运行态：是否开启、拦截 / 观察模式、阈值、生效规则数、自定义规则与例外数、编译失败的规则、本副本检测与拦截计数。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_runtime(&self) -> ToolResult {
        Ok(Reply(FW_RUNTIME.call().await?))
    }

    /// 防火墙设置全文（限流、IP 名单、签名、WAF 偏执等级与阈值、调优档、停用的规则组、全局移除的规则……）。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_settings(&self) -> ToolResult {
        Ok(Reply(FW_SETTINGS.call().await?))
    }

    /// 修改防火墙设置并在所有副本生效（保存前服务端会试编译 WAF，失败返回 40090 与原因）。影响全站流量，执行前先向用户复述改动并确认。
    #[tool(meta = kind::destructive())]
    async fn risk_firewall_update_settings(
        &self,
        Parameters(p): Parameters<FirewallUpdateSettingsParams>,
    ) -> ToolResult {
        if p.patch.is_empty() {
            fail!("patch 不能为空");
        }
        Ok(Reply(FW_SETTINGS_UPDATE.call().body(Value::Object(p.patch)).await?))
    }

    /// 防火墙自定义规则列表（按求值顺序），含命中数与最近命中时间。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_rules(&self) -> ToolResult {
        Ok(Reply(FW_RULES.call().await?))
    }

    /// 新建或修改一条防火墙自定义规则，保存即在所有副本生效。改前可先用 risk_firewall_sandbox 试请求。
    #[tool(meta = kind::write())]
    async fn risk_firewall_save_rule(&self, Parameters(p): Parameters<FirewallSaveRuleParams>) -> ToolResult {
        let payload = body! {
            "name" => p.name, "description" => p.description, "enabled" => p.enabled, "priority" => p.priority,
            "expression" => p.expression, "action" => p.action, "blockMode" => p.block_mode, "banSeconds" => p.ban_seconds,
        };
        if let Some(rule_id) = p.rule_id {
            return Ok(Reply(FW_RULE_UPDATE.at(path! {"ruleId" => rule_id}).body(payload).await?));
        }
        Ok(Reply(FW_RULE_CREATE.call().body(payload).await?))
    }

    /// 启用或停用一条防火墙自定义规则。
    #[tool(meta = kind::write())]
    async fn risk_firewall_toggle_rule(&self, Parameters(p): Parameters<FirewallToggleRuleParams>) -> ToolResult {
        Ok(Reply(FW_RULE_TOGGLE.at(path! {"ruleId" => p.rule_id}).body(json!({"enabled": p.enabled})).await?))
    }

    /// 删除一条防火墙自定义规则（不可恢复；只想暂停用 risk_firewall_toggle_rule）。
    #[tool(meta = kind::destructive())]
    async fn risk_firewall_delete_rule(&self, Parameters(p): Parameters<FirewallRuleIdParams>) -> ToolResult {
        Ok(Reply(FW_RULE_DELETE.at(path! {"ruleId" => p.rule_id}).await?))
    }

    /// 校验一条自定义规则表达式能否编译（返回 valid 与错误位置）。
    #[tool(meta = kind::read())]
    async fn risk_firewall_validate_rule(&self, Parameters(p): Parameters<FirewallValidateRuleParams>) -> ToolResult {
        Ok(Reply(FW_RULE_VALIDATE.call().body(json!({"expression": p.expression})).await?))
    }

    /// WAF 例外列表（按路径与字段排除误报）。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_exclusions(&self) -> ToolResult {
        Ok(Reply(FW_EXCLUSIONS.call().await?))
    }

    /// 新建或修改一条 WAF 例外，保存即在所有副本生效（服务端先试编译整套例外）。优先指定 targets 只排除具体字段。
    #[tool(meta = kind::write())]
    async fn risk_firewall_save_exclusion(&self, Parameters(p): Parameters<FirewallSaveExclusionParams>) -> ToolResult {
        let rule_ids = p.rule_ids.unwrap_or_default();
        let tags = p.tags.unwrap_or_default();
        if rule_ids.is_empty() && tags.is_empty() {
            fail!("rule_ids 与 tags 至少给一个");
        }
        let payload = body! {
            "name" => p.name, "note" => p.note, "enabled" => p.enabled, "pathMatch" => p.path_match, "path" => p.path,
            "methods" => p.methods.unwrap_or_default(), "ruleIds" => rule_ids, "tags" => tags,
            "targets" => p.targets.unwrap_or_default(),
        };
        if let Some(exclusion_id) = p.exclusion_id {
            return Ok(Reply(FW_EXCLUSION_UPDATE.at(path! {"exclusionId" => exclusion_id}).body(payload).await?));
        }
        Ok(Reply(FW_EXCLUSION_CREATE.call().body(payload).await?))
    }

    /// 启用或停用一条 WAF 例外。
    #[tool(meta = kind::write())]
    async fn risk_firewall_toggle_exclusion(
        &self,
        Parameters(p): Parameters<FirewallToggleExclusionParams>,
    ) -> ToolResult {
        Ok(Reply(
            FW_EXCLUSION_TOGGLE.at(path! {"exclusionId" => p.exclusion_id}).body(json!({"enabled": p.enabled})).await?,
        ))
    }

    /// 删除一条 WAF 例外（不可恢复；删后原本被排除的请求会重新被检查甚至拦截）。
    #[tool(meta = kind::destructive())]
    async fn risk_firewall_delete_exclusion(&self, Parameters(p): Parameters<FirewallExclusionIdParams>) -> ToolResult {
        Ok(Reply(FW_EXCLUSION_DELETE.at(path! {"exclusionId" => p.exclusion_id}).await?))
    }

    /// WAF 规则目录：规则组（启用状态）与规则（描述、严重性、偏执等级、是否被移除 / 生效）。仅超级管理员。
    #[tool(meta = kind::read())]
    async fn risk_firewall_catalog(&self, Parameters(p): Parameters<FirewallCatalogParams>) -> ToolResult {
        if let Some(rule_id) = p.rule_id {
            return Ok(Reply(FW_CATALOG_RULE.at(path! {"ruleId" => rule_id}).await?));
        }
        let catalog = FW_CATALOG.call().await?;
        let Value::Object(catalog) = catalog else {
            return Ok(Reply(catalog));
        };
        let needle = p.search.trim().to_lowercase();
        let group = Value::String(p.group.clone());
        let rules: Vec<Value> = catalog
            .get("rules")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter(|rule| p.group.is_empty() || rule.get("group") == Some(&group))
            .filter(|rule| !p.active_only || truthy(rule.get("active")))
            .filter(|rule| {
                needle.is_empty() || py_str(rule.get("id")).contains(&needle) || {
                    let message = match rule.get("message") {
                        None => String::new(),
                        other => py_str(other),
                    };
                    message.to_lowercase().contains(&needle)
                }
            })
            .cloned()
            .collect();
        let mut result: Map<String, Value> = catalog.into_iter().filter(|(key, _)| key != "rules").collect();
        result.insert("matched".into(), json!(rules.len()));
        let shown = usize::try_from(p.limit).unwrap_or(0);
        result.insert("rules".into(), Value::Array(rules.into_iter().take(shown).collect()));
        Ok(Reply(Value::Object(result)))
    }

    /// 防火墙测试台：在服务端进程内把一个请求过一遍自定义规则与 WAF，返回判定、异常分、命中的规则。不改任何状态、不落事件。
    #[tool(meta = kind::read())]
    async fn risk_firewall_sandbox(&self, Parameters(p): Parameters<FirewallSandboxParams>) -> ToolResult {
        Ok(Reply(
            FW_SANDBOX
                .call()
                .body(body! {
                    "method" => p.method, "url" => p.url, "headers" => p.headers.unwrap_or_default(), "body" => p.body_text,
                    "ip" => non_empty(&p.ip), "transport" => p.transport, "draftExclusion" => p.draft_exclusion,
                })
                .await?,
        ))
    }

    /// 清理指定时间之前的防火墙拦截日志（不可恢复）。仅超级管理员，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn risk_cleanup_firewall_logs(&self, Parameters(p): Parameters<CleanupFirewallLogsParams>) -> ToolResult {
        Ok(Reply(FW_LOGS_CLEANUP.call().body(json!({"before": p.before})).await?))
    }
}
