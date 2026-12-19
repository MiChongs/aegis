//! 广告：激励广告（配置与场景、观看 / 回调记录、补发、统计）、广告服务策略（条款版本、用户选择、开屏记录、统计、用户详情）
//! 与广告数据（开屏与激励视频的漏斗指标看板、分组、事件明细、单个用户的广告情况）。
//!
//! 权限：读需要 app:read（广告数据为 app:ad_metrics:read），保存配置 / 补发需要 app:write。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolResult, UserId, kind};
use crate::{body, fail, path, q, routes};

routes! {
    REWARDED_CONFIG = GET "/api/admin/apps/:appkey/rewarded-ads/config";
    REWARDED_CONFIG_SAVE = PUT "/api/admin/apps/:appkey/rewarded-ads/config";
    REWARDED_VIEWS = GET "/api/admin/apps/:appkey/rewarded-ads/views";
    REWARDED_VIEW_GRANT = POST "/api/admin/apps/:appkey/rewarded-ads/views/:viewId/grant";
    REWARDED_STATS = GET "/api/admin/apps/:appkey/rewarded-ads/stats";
    POLICY = GET "/api/admin/apps/:appkey/ad-policy/config";
    POLICY_SAVE = PUT "/api/admin/apps/:appkey/ad-policy/config";
    CONSENTS = GET "/api/admin/apps/:appkey/ad-policy/consents";
    CONSENT_LOGS = GET "/api/admin/apps/:appkey/ad-policy/consent-logs";
    SPLASH_EVENTS = GET "/api/admin/apps/:appkey/ad-policy/splash-events";
    POLICY_STATS = GET "/api/admin/apps/:appkey/ad-policy/stats";
    USER_POLICY = GET "/api/admin/apps/:appkey/users/:userId/ad-policy";
    METRICS = GET "/api/admin/apps/:appkey/ad-metrics/overview";
    METRICS_BREAKDOWN = GET "/api/admin/apps/:appkey/ad-metrics/breakdown";
    METRICS_EVENTS = GET "/api/admin/apps/:appkey/ad-metrics/events";
    USER_METRICS = GET "/api/admin/apps/:appkey/users/:userId/ad-metrics";
}

const SCENE_KEYS: &[&str] =
    &["key", "name", "placementId", "enabled", "rewards", "dailyLimit", "cooldownSeconds", "membership", "lifetime"];
const CONFIG_KEYS: &[&str] = &["enabled", "provider", "providerAppId", "verifyMode", "dailyLimit", "scenes"];
const POLICY_KEYS: &[&str] =
    &["enabled", "consentVersion", "policyUrl", "vipExempt", "exemptFeature", "basicTools", "splash"];

fn d14() -> i64 {
    14
}
fn d7() -> i64 {
    7
}

fn pick(source: &Map<String, Value>, keys: &[&str]) -> Map<String, Value> {
    keys.iter().filter_map(|key| source.get(*key).map(|value| ((*key).to_owned(), value.clone()))).collect()
}

fn object(value: Value) -> Map<String, Value> {
    match value {
        Value::Object(map) => map,
        _ => Map::new(),
    }
}

fn list_of(value: Option<&Value>) -> &[Value] {
    match value {
        Some(Value::Array(list)) => list.as_slice(),
        _ => &[],
    }
}

/// 配置 → 保存载荷：全局字段与场景（场景只留可写字段）。
fn current_config(current: &Map<String, Value>) -> Map<String, Value> {
    let mut config = pick(current, CONFIG_KEYS);
    let scenes: Vec<Value> = list_of(current.get("scenes"))
        .iter()
        .map(|scene| match scene {
            Value::Object(scene) => Value::Object(pick(scene, SCENE_KEYS)),
            _ => Value::Object(Map::new()),
        })
        .collect();
    config.insert("scenes".into(), Value::Array(scenes));
    config
}

/// 配置里的广告位，转成保存载荷的形态（Key 不回传，留空即沿用）。
fn current_placements(current: &Map<String, Value>) -> Vec<Map<String, Value>> {
    list_of(current.get("placements"))
        .iter()
        .filter_map(|item| {
            let id = item.get("id").filter(|id| truthy(id))?;
            let mut placement = Map::new();
            placement.insert("id".into(), id.clone());
            placement.insert("name".into(), item.get("name").cloned().unwrap_or(json!("")));
            Some(placement)
        })
        .collect()
}

fn scenes_mut(config: &mut Map<String, Value>) -> &mut Vec<Value> {
    match config.entry("scenes").or_insert_with(|| Value::Array(Vec::new())) {
        Value::Array(list) => list,
        _ => unreachable!("scenes 由 current_config 写成数组"),
    }
}

/// Python 的真值判断：null、false、0、空串、空数组、空对象为假。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64().is_some_and(|n| n != 0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

/// 值在报错文案里的写法（与 Python 的 str() 一致：字符串原样，null 为 None）。
fn display(value: Option<&Value>) -> String {
    match value {
        None | Some(Value::Null) => "None".into(),
        Some(Value::String(text)) => text.clone(),
        Some(Value::Bool(true)) => "True".into(),
        Some(Value::Bool(false)) => "False".into(),
        Some(other) => other.to_string(),
    }
}

/// Python 的 `int(x or 0)`：数字取整，数字字符串解析，假值为 0。
fn int_of(value: Option<&Value>) -> i64 {
    match value {
        Some(Value::Number(number)) => number.as_i64().unwrap_or_else(|| number.as_f64().unwrap_or(0.0) as i64),
        Some(Value::String(text)) => text.trim().parse().unwrap_or(0),
        Some(Value::Bool(true)) => 1,
        _ => 0,
    }
}

// ── 参数 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedSaveConfigParams {
    pub app: AppRef,
    /// 是否开启激励广告
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 广告平台（目前为 apex，可选值见 ads_rewarded_config 的 providers）
    #[serde(default)]
    pub provider: Option<String>,
    /// 广告平台的应用 ID
    #[serde(default)]
    pub provider_app_id: Option<String>,
    /// 默认 Key：没单独配 Key 的广告位用它验签；不传则不修改。各广告位的 Key 用 ads_rewarded_save_placement
    #[serde(default)]
    pub security_key: Option<String>,
    /// 清除已保存的默认 Key
    #[serde(default)]
    pub clear_security_key: Option<bool>,
    /// 发奖校验模式：dual 回调与客户端都到才发 / server 只认平台回调 / client 只认 SDK 结论
    #[serde(default)]
    #[schemars(extend("enum" = ["dual", "server", "client", null]))]
    pub verify_mode: Option<String>,
    /// 每人每天全部场景合计最多领取次数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub daily_limit: Option<i64>,
    /// 整体替换全部场景（字段同 ads_rewarded_save_scene 的请求体）；只改一个场景请用 ads_rewarded_save_scene
    #[serde(default)]
    pub scenes: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedSavePlacementParams {
    pub app: AppRef,
    /// 广告位 ID（Apex 后台的聚合广告位 ID）。已登记即修改，否则新增
    #[schemars(regex(pattern = r"^[A-Za-z0-9_-]{1,64}$"))]
    pub id: String,
    /// 广告位名称（如 激励视频）
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub name: Option<String>,
    /// 这个广告位在 Apex 后台的 Security Key；不传则不修改
    #[serde(default)]
    pub security_key: Option<String>,
    /// 清除这个广告位的 Key，改用默认 Key 验签
    #[serde(default)]
    pub clear_security_key: Option<bool>,
    /// 改广告位 ID 时填原 ID：已存的 Key 随之带过去，引用原 ID 的场景一并改到新 ID
    #[serde(default)]
    pub previous_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedDeletePlacementParams {
    pub app: AppRef,
    /// 要删除的广告位 ID
    #[schemars(length(min = 1))]
    pub id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedSaveSceneParams {
    pub app: AppRef,
    /// 场景标识（小写字母数字、_、-，1–32 位）。已存在即修改，否则新增
    #[schemars(regex(pattern = r"^[a-z0-9][a-z0-9_-]{0,31}$"))]
    pub key: String,
    /// 场景名称（新增时必填）
    #[serde(default)]
    pub name: Option<String>,
    /// 广告位 ID
    #[serde(default)]
    pub placement_id: Option<String>,
    /// 是否启用，新增默认启用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 权益列表，每项 {type, amount?, money?, refId?, feature?}。type：vip_plan（refId=套餐 ID）/ vip_days（amount=天）/ integral（amount=积分）/ experience（amount=经验）/ lottery_draws（amount=次数）/ feature_minutes（feature=功能标识，amount=分钟 1–1440，每场景最多一项）/ ai_credit（amount=点数）/ number_change 改号卡（amount=张）/ number_ticket 靓号券（amount=张，refId=等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount=次）/ number_boost 冷却加速卡（amount=张）。可选项以 ads_rewarded_config 的 catalog 为准
    #[serde(default)]
    pub rewards: Option<Vec<Map<String, Value>>>,
    /// 这个场景每人每天最多领取次数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub daily_limit: Option<i64>,
    /// 两次领取之间的冷却秒数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub cooldown_seconds: Option<i64>,
    /// 送出的会员带什么权益：{features: [功能标识], adFree: bool, maxHours: int}；features 与 maxHours 只对 vip_days / vip_hours 生效，adFree 不填按免广告（广告策略设了 exemptFeature 时只看 features 里有没有那个标识），maxHours 是看广告得来的会员剩余时长上限（小时，所有场景合计，超出部分不发），0 或不填为不限
    #[serde(default)]
    pub membership: Option<Map<String, Value>>,
    /// 已拥有权益时怎么办：{policy: convert|replace|hide|grant, target: integral|ai_credit|experience|lottery_draws, perVipDay, perFeatureHour, rewards: [...]}；不传沿用原值（新增默认按价值折算）
    #[serde(default)]
    pub lifetime: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedDeleteSceneParams {
    pub app: AppRef,
    /// 要删除的场景标识
    #[schemars(length(min = 1))]
    pub key: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedViewsParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// pending 等待回调 / granted 已发放 / rejected 已拒绝，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pending", "granted", "rejected"]))]
    pub status: String,
    /// 场景标识，留空为全部
    #[serde(default)]
    pub scene: String,
    /// 关键词（账号、交易号、设备等），留空不限
    #[serde(default)]
    pub keyword: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub start: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub end: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardedGrantViewParams {
    pub app: AppRef,
    /// 观看记录 ID（ads_rewarded_views 结果里的 id）
    #[schemars(range(min = 1))]
    pub view_id: i64,
    /// 按哪个场景的权益补发，留空沿用记录上的场景
    #[serde(default)]
    pub scene: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 统计最近 N 天的趋势
    #[serde(default = "d14")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SavePolicyParams {
    pub app: AppRef,
    /// 要求同意广告服务：开启后拒绝或未选择的用户只能用基础服务
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 条款版本，只能调高；调高后所有用户都要按新版本重新选择
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub consent_version: Option<i64>,
    /// 条款页面地址
    #[serde(default)]
    pub policy_url: Option<String>,
    /// 会员免除同意要求、不展示广告
    #[serde(default)]
    pub vip_exempt: Option<bool>,
    /// 免广告权益标识（会员功能标识，如 no_ad）：设了以后会员身份免不免广告只看用户生效的功能里有没有它，看广告赠送的会员不带它就不免；传空串清空，恢复按会员来源判断
    #[serde(default)]
    pub exempt_feature: Option<String>,
    /// 基础服务下仍可用的工具标识（整体替换）
    #[serde(default)]
    pub basic_tools: Option<Vec<String>>,
    /// 是否展示开屏广告
    #[serde(default)]
    pub splash_enabled: Option<bool>,
    /// 开屏广告位 ID
    #[serde(default)]
    pub splash_placement_id: Option<String>,
    /// 两次开屏的最短间隔（秒）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub splash_min_interval_seconds: Option<i64>,
    /// 每人每天最多展示几次开屏，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub splash_daily_limit: Option<i64>,
    /// 开屏展示多久算正常播完（毫秒，1000–30000），0 为默认 4500；广告数据里开屏的正常播放率与跳过率按它判定
    #[serde(default)]
    #[schemars(range(min = 0, max = 30000))]
    pub splash_complete_ms: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConsentsParams {
    pub app: AppRef,
    /// true 只看同意的 / false 只看拒绝的，留空为全部
    #[serde(default)]
    pub accepted: Option<bool>,
    /// true 只看按旧版本条款做的选择
    #[serde(default)]
    pub outdated: Option<bool>,
    /// 选择来源，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "app", "web", "guest_sync"]))]
    pub source: String,
    /// 关键词（账号、交易号、设备等），留空不限
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConsentLogsParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 关键词（账号、交易号、设备等），留空不限
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SplashEventsParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 开屏结果，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "shown", "clicked", "failed", "timeout"]))]
    pub status: String,
    /// 关键词（账号、交易号、设备等），留空不限
    #[serde(default)]
    pub keyword: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub start: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub end: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MetricsParams {
    pub app: AppRef,
    /// 最近 N 天（含今天）；给了 start 与 end 时以它们为准
    #[serde(default = "d7")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub start: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub end: String,
    /// 趋势分桶，留空时 2 天以内按小时、更长按天
    #[serde(default)]
    #[schemars(extend("enum" = ["", "day", "hour"]))]
    pub interval: String,
    /// 分日与分小时用的 IANA 时区，如 Asia/Shanghai；留空为服务器默认时区
    #[serde(default)]
    pub tz: String,
    /// 广告形式：splash 开屏 / rewarded 激励视频，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "splash", "rewarded"]))]
    pub format: String,
    /// 场景（激励视频的场景 key，开屏为 launch），留空不限
    #[serde(default)]
    pub scene: String,
    /// 广告位 ID，留空不限
    #[serde(default)]
    pub placement_id: String,
    /// 填充的广告网络名，留空不限
    #[serde(default)]
    pub network: String,
    /// 客户端版本，留空不限
    #[serde(default)]
    pub app_version: String,
    /// 平台（android / ios …），留空不限
    #[serde(default)]
    pub platform: String,
    /// true 只看登录用户 / false 只看未登录，留空为全部
    #[serde(default)]
    pub signed_in: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MetricsBreakdownParams {
    pub app: AppRef,
    /// 分组维度：形式 / 场景 / 广告位 / 广告网络 / 客户端版本 / 平台 / 设备品牌 / 结局 / 是否登录 / 一天中的小时
    #[schemars(extend("enum" = ["format", "scene", "placement", "network", "app_version", "platform", "brand", "outcome", "signed_in", "hour"]))]
    pub dimension: String,
    /// 最近 N 天（含今天）
    #[serde(default = "d7")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub start: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub end: String,
    /// 分日与分小时用的 IANA 时区，如 Asia/Shanghai；留空为服务器默认时区
    #[serde(default)]
    pub tz: String,
    /// 广告形式：splash 开屏 / rewarded 激励视频，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "splash", "rewarded"]))]
    pub format: String,
    /// 场景，留空不限
    #[serde(default)]
    pub scene: String,
    /// 广告位 ID，留空不限
    #[serde(default)]
    pub placement_id: String,
    /// 广告网络名，留空不限
    #[serde(default)]
    pub network: String,
    /// 客户端版本，留空不限
    #[serde(default)]
    pub app_version: String,
    /// 平台，留空不限
    #[serde(default)]
    pub platform: String,
    /// 结局：completed 正常播完 / skipped 跳过 / clicked 点击离开 / load_failed / timeout / show_failed / cancelled / unavailable，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "completed", "skipped", "clicked", "load_failed", "timeout", "show_failed", "cancelled", "unavailable"]))]
    pub outcome: String,
    /// true 只看登录用户 / false 只看未登录
    #[serde(default)]
    pub signed_in: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EventsParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 广告形式：splash 开屏 / rewarded 激励视频，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "splash", "rewarded"]))]
    pub format: String,
    /// 结局：completed 正常播完 / skipped 跳过 / clicked 点击离开 / load_failed / timeout / show_failed / cancelled / unavailable，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "completed", "skipped", "clicked", "load_failed", "timeout", "show_failed", "cancelled", "unavailable"]))]
    pub outcome: String,
    /// 场景，留空不限
    #[serde(default)]
    pub scene: String,
    /// 广告位 ID，留空不限
    #[serde(default)]
    pub placement_id: String,
    /// 广告网络名，留空不限
    #[serde(default)]
    pub network: String,
    /// true 只看登录用户 / false 只看未登录
    #[serde(default)]
    pub signed_in: Option<bool>,
    /// 关键词（账号、交易号、设备等），留空不限
    #[serde(default)]
    pub keyword: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub start: String,
    /// 时间，ISO 8601 或 YYYY-MM-DD（结束日期按当天整天算），留空不限
    #[serde(default)]
    pub end: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[tool_router(router = ads_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 激励广告 ──

    /// 激励广告配置：开关、广告平台与应用 ID、校验模式、每日总上限、广告位（各自的 Key 状态 keySource、使用场景、近 7 天回调）、
    /// 全部场景（权益、次数、冷却、会员权益、已拥有处理方式），以及回调地址、权益目录（catalog）、可选校验模式 / 平台 / 已拥有处理方式与折算去处。
    /// 密钥只给提示（securityKeyHint）：顶层的是默认 Key，广告位里的是各自的 Key。
    #[tool(meta = kind::read())]
    async fn ads_rewarded_config(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改激励广告的全局配置。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并）。
    ///
    /// 关闭或改校验模式会立即影响全部用户领奖；执行前向用户复述改动。
    #[tool(meta = kind::write())]
    async fn ads_rewarded_save_config(&self, Parameters(p): Parameters<RewardedSaveConfigParams>) -> ToolResult {
        let current = object(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?);
        let mut config = current_config(&current);
        let security_key = p.security_key.as_deref().filter(|key| !key.is_empty());
        config.extend(object(body! {
            "enabled" => p.enabled, "provider" => p.provider, "providerAppId" => p.provider_app_id,
            "verifyMode" => p.verify_mode, "dailyLimit" => p.daily_limit, "scenes" => p.scenes,
            "securityKey" => security_key, "clearSecurityKey" => p.clear_security_key,
        }));
        Ok(Reply(REWARDED_CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(config)).await?))
    }

    /// 登记或修改一个激励广告位及其 Security Key（其余广告位、场景与全局配置原样保留）。
    ///
    /// Apex 按广告位签发 Security Key，回调按回调里的 placementId 选 Key 验签；没单独配 Key 的广告位用默认 Key。
    /// Key 填错会让这个广告位的全部回调验签失败、用户领不到奖，执行前向用户复述广告位与 Key 末 4 位。
    #[tool(meta = kind::write())]
    async fn ads_rewarded_save_placement(&self, Parameters(p): Parameters<RewardedSavePlacementParams>) -> ToolResult {
        let current = object(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?);
        let mut config = current_config(&current);
        let mut placements = current_placements(&current);
        let previous_id = p.previous_id.as_deref().filter(|id| !id.is_empty());
        let locate = previous_id.unwrap_or(&p.id);
        let index = match placements.iter().position(|item| item.get("id").and_then(Value::as_str) == Some(locate)) {
            Some(index) => index,
            None => {
                if let Some(previous_id) = previous_id {
                    fail!("找不到广告位 {previous_id}，请先用 ads_rewarded_config 核对");
                }
                let mut target = Map::new();
                target.insert("id".into(), json!(p.id));
                target.insert("name".into(), json!(""));
                placements.push(target);
                placements.len() - 1
            }
        };
        let target = &mut placements[index];
        if let Some(previous_id) = previous_id
            && previous_id != p.id
        {
            target.insert("previousId".into(), json!(previous_id));
            target.insert("id".into(), json!(p.id));
            for scene in scenes_mut(&mut config) {
                if let Value::Object(scene) = scene
                    && scene.get("placementId").and_then(Value::as_str) == Some(previous_id)
                {
                    scene.insert("placementId".into(), json!(p.id));
                }
            }
        }
        if let Some(name) = &p.name {
            target.insert("name".into(), json!(name));
        }
        if let Some(security_key) = p.security_key.as_deref().filter(|key| !key.is_empty()) {
            target.insert("securityKey".into(), json!(security_key));
        }
        if p.clear_security_key == Some(true) {
            target.insert("clearSecurityKey".into(), json!(true));
        }
        config.insert("placements".into(), Value::Array(placements.into_iter().map(Value::Object).collect()));
        Ok(Reply(REWARDED_CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(config)).await?))
    }

    /// 删除一个激励广告位及其 Key。还有场景在用的广告位不能删（先用 ads_rewarded_save_scene 给场景换广告位）。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn ads_rewarded_delete_placement(
        &self,
        Parameters(p): Parameters<RewardedDeletePlacementParams>,
    ) -> ToolResult {
        let current = object(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?);
        let mut config = current_config(&current);
        let placements = current_placements(&current);
        let total = placements.len();
        let remaining: Vec<Value> = placements
            .into_iter()
            .filter(|item| item.get("id").and_then(Value::as_str) != Some(p.id.as_str()))
            .map(Value::Object)
            .collect();
        if remaining.len() == total {
            fail!("找不到广告位 {}，请先用 ads_rewarded_config 核对", p.id);
        }
        let users: Vec<String> = scenes_mut(&mut config)
            .iter()
            .filter(|scene| scene.get("placementId").and_then(Value::as_str) == Some(p.id.as_str()))
            .map(|scene| display(scene.get("key")))
            .collect();
        if !users.is_empty() {
            fail!("广告位 {} 仍被场景 {} 使用，请先给这些场景换广告位", p.id, users.join(", "));
        }
        config.insert("placements".into(), Value::Array(remaining));
        Ok(Reply(REWARDED_CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(config)).await?))
    }

    /// 新增或修改一个激励广告场景（按 key 定位），其余场景与全局配置原样保留。修改只传要改的字段。
    ///
    /// 改权益会影响之后每一次领取；membership 的权益对已领到的会员同样生效。
    #[tool(meta = kind::write())]
    async fn ads_rewarded_save_scene(&self, Parameters(p): Parameters<RewardedSaveSceneParams>) -> ToolResult {
        let current = object(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?);
        let mut config = current_config(&current);
        let patch = object(body! {
            "name" => p.name, "placementId" => p.placement_id, "enabled" => p.enabled, "rewards" => p.rewards,
            "dailyLimit" => p.daily_limit, "cooldownSeconds" => p.cooldown_seconds,
            "membership" => p.membership, "lifetime" => p.lifetime,
        });
        let scenes = scenes_mut(&mut config);
        let existing = scenes.iter_mut().find(|scene| scene.get("key").and_then(Value::as_str) == Some(p.key.as_str()));
        if let Some(Value::Object(scene)) = existing {
            scene.extend(patch);
        } else {
            if p.name.as_deref().unwrap_or_default().trim().is_empty() {
                fail!("场景 {} 不存在，新增需要 name", p.key);
            }
            if p.rewards.as_ref().is_none_or(Vec::is_empty) {
                fail!("场景 {} 不存在，新增需要 rewards", p.key);
            }
            let mut scene = Map::new();
            scene.insert("key".into(), json!(p.key));
            scene.insert("enabled".into(), json!(true));
            scene.extend(patch);
            scenes.push(Value::Object(scene));
        }
        Ok(Reply(REWARDED_CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(config)).await?))
    }

    /// 删除一个激励广告场景（其余配置原样保留）。客户端再上报这个场景会领不到奖，抽奖活动若引用它会失效。只想暂停请用 ads_rewarded_save_scene 设 enabled=false。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn ads_rewarded_delete_scene(&self, Parameters(p): Parameters<RewardedDeleteSceneParams>) -> ToolResult {
        let current = object(REWARDED_CONFIG.at(path! {"appkey" => p.app}).await?);
        let mut config = current_config(&current);
        let scenes = scenes_mut(&mut config);
        let total = scenes.len();
        scenes.retain(|scene| scene.get("key").and_then(Value::as_str) != Some(p.key.as_str()));
        if scenes.len() == total {
            fail!("找不到场景 {}，请先用 ads_rewarded_config 核对", p.key);
        }
        Ok(Reply(REWARDED_CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(config)).await?))
    }

    /// 激励广告观看记录（含平台回调核验时间、客户端上报、拒绝原因、发放结果与折算），排查「看了广告没到账」用。
    #[tool(meta = kind::read())]
    async fn ads_rewarded_views(&self, Parameters(p): Parameters<RewardedViewsParams>) -> ToolResult {
        Ok(Reply(
            REWARDED_VIEWS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "status" => p.status, "scene" => p.scene, "keyword" => p.keyword,
                    "start" => p.start, "end" => p.end, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 给一条未发放（pending / rejected）的观看记录补发奖励，跳过次数与冷却限制，立即到账且不可撤回。执行前先向用户确认记录与场景。
    #[tool(meta = kind::write())]
    async fn ads_rewarded_grant_view(&self, Parameters(p): Parameters<RewardedGrantViewParams>) -> ToolResult {
        Ok(Reply(
            REWARDED_VIEW_GRANT
                .at(path! {"appkey" => p.app, "viewId" => p.view_id})
                .body(body! {"scene" => p.scene})
                .await?,
        ))
    }

    /// 激励广告概览与按天趋势（观看、发放、拒绝、人数等）。
    #[tool(meta = kind::read())]
    async fn ads_rewarded_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(REWARDED_STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }

    // ── 广告服务策略 ──

    /// 广告服务策略：是否要求同意、条款版本、条款地址、会员是否豁免、基础服务可用的工具、开屏广告配置；configured 表示是否保存过。
    #[tool(meta = kind::read())]
    async fn ads_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(POLICY.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改广告服务策略（含开屏广告）。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并）。
    ///
    /// 保存后立即推送给全部在线客户端。调高 consent_version 会让所有人重新选择、在此之前只有基础服务，且不能调回；执行前务必向用户确认。
    #[tool(meta = kind::write())]
    async fn ads_save_policy(&self, Parameters(p): Parameters<SavePolicyParams>) -> ToolResult {
        let current = object(POLICY.at(path! {"appkey" => p.app}).await?);
        if let Some(version) = p.consent_version
            && version < int_of(current.get("consentVersion"))
        {
            fail!("条款版本只能调高（当前为 {}）", display(current.get("consentVersion")));
        }
        let mut merged = pick(&current, POLICY_KEYS);
        merged.extend(object(body! {
            "enabled" => p.enabled, "consentVersion" => p.consent_version, "policyUrl" => p.policy_url,
            "vipExempt" => p.vip_exempt, "basicTools" => p.basic_tools,
        }));
        if let Some(feature) = &p.exempt_feature {
            merged.insert("exemptFeature".into(), json!(feature.trim().to_lowercase()));
        }
        let mut splash = match merged.get("splash") {
            Some(Value::Object(map)) => map.clone(),
            _ => Map::new(),
        };
        splash.extend(object(body! {
            "enabled" => p.splash_enabled, "placementId" => p.splash_placement_id,
            "minIntervalSeconds" => p.splash_min_interval_seconds, "dailyLimit" => p.splash_daily_limit,
            "completeMs" => p.splash_complete_ms,
        }));
        merged.insert("splash".into(), Value::Object(splash));
        Ok(Reply(POLICY_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }

    /// 用户对广告服务的当前选择（同意 / 拒绝、条款版本、来源、设备、时间）。
    #[tool(meta = kind::read())]
    async fn ads_consents(&self, Parameters(p): Parameters<ConsentsParams>) -> ToolResult {
        let outdated = p.outdated.filter(|flag| *flag);
        Ok(Reply(
            CONSENTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "accepted" => p.accepted, "outdated" => outdated, "source" => p.source, "keyword" => p.keyword,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 用户广告服务选择的变更历史。
    #[tool(meta = kind::read())]
    async fn ads_consent_logs(&self, Parameters(p): Parameters<ConsentLogsParams>) -> ToolResult {
        Ok(Reply(
            CONSENT_LOGS
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 开屏广告记录：每次开屏尝试的广告位、结果、错误、加载 / 展示耗时、设备与时间。
    #[tool(meta = kind::read())]
    async fn ads_splash_events(&self, Parameters(p): Parameters<SplashEventsParams>) -> ToolResult {
        Ok(Reply(
            SPLASH_EVENTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "status" => p.status, "keyword" => p.keyword, "start" => p.start,
                    "end" => p.end, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 广告服务概览与按天趋势（同意 / 拒绝人数、开屏展示 / 点击 / 失败等）。
    #[tool(meta = kind::read())]
    async fn ads_policy_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(POLICY_STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }

    /// 一个用户的广告服务情况：当前选择、服务档位（full / basic）、是否豁免、开屏频控与统计。
    #[tool(meta = kind::read())]
    async fn ads_user_policy(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(USER_POLICY.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    // ── 广告数据（指标） ──

    /// 广告数据看板：请求、填充、展示、点击、正常播完、跳过、奖励、到账、各类失败的次数，填充率 / 展示率 / 点击率 /
    /// 正常播放率 / 跳过率 / 奖励达成率 / 到账率 / 失败率 / 超时率 / 预加载命中率 / 人均展示 / 平均 eCPM / 预估收益，
    /// 与上一段同长窗口的对比（previous）、按天或按小时的趋势、各结局数量、展示时长与加载耗时分布、失败原因排行。
    #[tool(meta = kind::read())]
    async fn ads_metrics(&self, Parameters(p): Parameters<MetricsParams>) -> ToolResult {
        Ok(Reply(
            METRICS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "days" => p.days, "start" => p.start, "end" => p.end, "tz" => p.tz, "format" => p.format,
                    "scene" => p.scene, "placementId" => p.placement_id, "network" => p.network,
                    "appVersion" => p.app_version, "platform" => p.platform, "outcome" => "",
                    "signedIn" => p.signed_in, "interval" => p.interval,
                })
                .await?,
        ))
    }

    /// 按一个维度分组的广告指标（每组一整套计数与比率，场景与广告位带控制台里配的名称），按尝试次数从多到少，最多 50 组。
    /// 适合回答「哪个广告网络填充最差」「哪个版本跳过率高」「哪个场景到账率低」。
    #[tool(meta = kind::read())]
    async fn ads_metrics_breakdown(&self, Parameters(p): Parameters<MetricsBreakdownParams>) -> ToolResult {
        let mut query = q! {
            "days" => p.days, "start" => p.start, "end" => p.end, "tz" => p.tz, "format" => p.format,
            "scene" => p.scene, "placementId" => p.placement_id, "network" => p.network,
            "appVersion" => p.app_version, "platform" => p.platform, "outcome" => p.outcome, "signedIn" => p.signed_in,
        };
        query.insert("dimension".into(), json!(p.dimension));
        Ok(Reply(METRICS_BREAKDOWN.at(path! {"appkey" => p.app}).query(query).await?))
    }

    /// 广告事件明细：每一次开屏 / 激励视频尝试的结局、各步是否发生（加载、展示、点击、播完、跳过、奖励）、失败阶段与原因、
    /// 加载与展示耗时、填充网络与 eCPM、交易号与服务端发放结论（rewardStatus）、账号与绑定来源（tag 发生时的账号 / token 上报令牌）、设备与版本。
    #[tool(meta = kind::read())]
    async fn ads_events(&self, Parameters(p): Parameters<EventsParams>) -> ToolResult {
        Ok(Reply(
            METRICS_EVENTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "format" => p.format, "outcome" => p.outcome, "scene" => p.scene,
                    "placementId" => p.placement_id, "network" => p.network, "signedIn" => p.signed_in,
                    "keyword" => p.keyword, "start" => p.start, "end" => p.end, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一个用户的广告情况：全部 / 开屏 / 激励视频三组指标（展示、正常播完、跳过、点击、奖励、到账……）、最近 20 条记录、用过的设备与最近一次展示。
    #[tool(meta = kind::read())]
    async fn ads_user_metrics(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(USER_METRICS.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }
}
