//! 抽奖：表单目录、活动与奖品（新建、修改、启停、删除）、策略模拟、计算引擎（精确分析、奖盘求解、大规模推演）、统计与出奖审计、抽奖记录与人工奖品发放、抽奖次数、至尊加成。
//!
//! 权限：读需要 app:read（精确分析与奖盘求解只算不写，也算读），其余（含模拟、发起推演）需要 app:write。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolResult, UserId, kind, to_json};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/lottery/catalog";
    SETTINGS = GET "/api/admin/apps/:appkey/lottery/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/lottery/settings";
    ACTIVITIES = GET "/api/admin/apps/:appkey/lottery/activities";
    ACTIVITY = GET "/api/admin/apps/:appkey/lottery/activities/:activityId";
    ACTIVITY_CREATE = POST "/api/admin/apps/:appkey/lottery/activities";
    ACTIVITY_UPDATE = PUT "/api/admin/apps/:appkey/lottery/activities/:activityId";
    ACTIVITY_STATUS = PUT "/api/admin/apps/:appkey/lottery/activities/:activityId/status";
    ACTIVITY_DELETE = DELETE "/api/admin/apps/:appkey/lottery/activities/:activityId";
    ACTIVITY_STATS = GET "/api/admin/apps/:appkey/lottery/activities/:activityId/stats";
    ACTIVITY_AUDIT = GET "/api/admin/apps/:appkey/lottery/activities/:activityId/audit";
    SIMULATE = POST "/api/admin/apps/:appkey/lottery/simulate";
    ANALYZE = POST "/api/admin/apps/:appkey/lottery/analyze";
    SOLVE = POST "/api/admin/apps/:appkey/lottery/solve";
    COMPUTE_JOBS = GET "/api/admin/apps/:appkey/lottery/compute/jobs";
    COMPUTE_JOB = GET "/api/admin/apps/:appkey/lottery/compute/jobs/:jobId";
    COMPUTE_CREATE = POST "/api/admin/apps/:appkey/lottery/compute/jobs";
    COMPUTE_CANCEL = POST "/api/admin/apps/:appkey/lottery/compute/jobs/:jobId/cancel";
    COMPUTE_DELETE = DELETE "/api/admin/apps/:appkey/lottery/compute/jobs/:jobId";
    DRAWS = GET "/api/admin/apps/:appkey/lottery/draws";
    DRAW_FULFILL = POST "/api/admin/apps/:appkey/lottery/draws/:drawId/fulfill";
    TICKETS = GET "/api/admin/apps/:appkey/lottery/tickets";
    TICKET_ACCOUNTS = GET "/api/admin/apps/:appkey/lottery/tickets/accounts";
    TICKET_LEDGER = GET "/api/admin/apps/:appkey/lottery/tickets/ledger";
    TICKET_ACCOUNT = GET "/api/admin/apps/:appkey/lottery/tickets/users/:userId";
    TICKET_ADJUST = POST "/api/admin/apps/:appkey/lottery/tickets/users/:userId/adjust";
}

/// 已保存的活动里，整体更新时要原样带回的字段。
const REQUEST_KEYS: &[&str] = &[
    "name",
    "description",
    "rules",
    "uiMode",
    "status",
    "startTime",
    "endTime",
    "freeDaily",
    "pointsCost",
    "pointsDaily",
    "videoScene",
    "pityThreshold",
    "lifetimePolicy",
    "lifetimePointsPerDay",
    "lifetimePointsLifetime",
    "lifetimeDraws",
    "strategy",
    "perks",
    "sortOrder",
];
const PRIZE_KEYS: &[&str] = &[
    "id",
    "name",
    "reward",
    "imageUrl",
    "quantity",
    "weight",
    "position",
    "fallback",
    "dailyLimit",
    "userLimit",
    "userDailyLimit",
    "value",
    "lifetimeReward",
];

const NEED_ACTIVITY: &str = "需要 activity_id（已保存的活动）或 activity（未保存的配置）之一";

fn d14() -> i64 {
    14
}
fn d100() -> i64 {
    100
}
fn d20() -> i64 {
    20
}
fn d2000() -> i64 {
    2000
}
fn d7() -> i64 {
    7
}
fn d5() -> i64 {
    5
}
fn d24() -> i64 {
    24
}
fn average() -> String {
    "average".into()
}
fn lifetime() -> String {
    "lifetime".into()
}

/// `x or None`：空串为 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// 活动表单字段（新建与修改共用）。
struct ActivityFields<'a> {
    name: Option<&'a str>,
    description: Option<&'a str>,
    rules: Option<&'a str>,
    ui_mode: Option<&'a str>,
    status: Option<&'a str>,
    start_time: Option<&'a str>,
    end_time: Option<&'a str>,
    free_daily: Option<i64>,
    points_cost: Option<i64>,
    points_daily: Option<i64>,
    video_scene: Option<&'a str>,
    pity_threshold: Option<i64>,
    pity_position: Option<i64>,
    lifetime_policy: Option<&'a str>,
    lifetime_points_per_day: Option<i64>,
    lifetime_points_lifetime: Option<i64>,
    lifetime_draws: Option<i64>,
    strategy: Option<&'a Map<String, Value>>,
    perks: Option<&'a Vec<Map<String, Value>>>,
    sort_order: Option<i64>,
    prizes: Option<&'a Vec<Map<String, Value>>>,
}

impl ActivityFields<'_> {
    /// 只留给了的字段；时间给空串表示清空（发 null）。
    fn to_map(&self) -> Map<String, Value> {
        let time = |value: Option<&str>| match value {
            None => None,
            Some("") => Some(Value::Null),
            Some(text) => Some(Value::String(text.to_owned())),
        };
        let pairs: [(&str, Option<Value>); 21] = [
            ("name", self.name.map(to_json)),
            ("description", self.description.map(to_json)),
            ("rules", self.rules.map(to_json)),
            ("uiMode", self.ui_mode.map(to_json)),
            ("status", self.status.map(to_json)),
            ("startTime", time(self.start_time)),
            ("endTime", time(self.end_time)),
            ("freeDaily", self.free_daily.map(to_json)),
            ("pointsCost", self.points_cost.map(to_json)),
            ("pointsDaily", self.points_daily.map(to_json)),
            ("videoScene", self.video_scene.map(to_json)),
            ("pityThreshold", self.pity_threshold.map(to_json)),
            ("pityPosition", self.pity_position.map(to_json)),
            ("lifetimePolicy", self.lifetime_policy.map(to_json)),
            ("lifetimePointsPerDay", self.lifetime_points_per_day.map(to_json)),
            ("lifetimePointsLifetime", self.lifetime_points_lifetime.map(to_json)),
            ("lifetimeDraws", self.lifetime_draws.map(to_json)),
            ("strategy", self.strategy.map(to_json)),
            ("perks", self.perks.map(to_json)),
            ("sortOrder", self.sort_order.map(to_json)),
            ("prizes", self.prizes.map(to_json)),
        ];
        pairs.into_iter().filter_map(|(key, value)| value.map(|value| (key.to_owned(), value))).collect()
    }
}

/// 已保存的活动 → 整体更新的请求体（保底奖从 pityPrizeId 换回位置）。
fn request_of(current: &Map<String, Value>) -> Map<String, Value> {
    let mut request = Map::new();
    for key in REQUEST_KEYS {
        if let Some(value) = current.get(*key) {
            request.insert((*key).to_owned(), value.clone());
        }
    }
    let pity_prize = current.get("pityPrizeId").filter(|value| !value.is_null());
    let mut prizes = Vec::new();
    let saved = match current.get("prizes") {
        Some(Value::Array(list)) => list.as_slice(),
        _ => &[],
    };
    for prize in saved {
        let Value::Object(prize) = prize else { continue };
        let kept: Map<String, Value> = PRIZE_KEYS
            .iter()
            .filter_map(|key| prize.get(*key).map(|value| ((*key).to_owned(), value.clone())))
            .collect();
        prizes.push(Value::Object(kept));
        if let Some(pity_prize) = pity_prize
            && prize.get("id") == Some(pity_prize)
        {
            request.insert("pityPosition".into(), prize.get("position").cloned().unwrap_or(Value::Null));
        }
    }
    request.insert("prizes".into(), Value::Array(prizes));
    request
}

// ── 参数 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ActivityParams {
    pub app: AppRef,
    /// 抽奖活动 ID（lottery_activities 结果里的 id）
    #[schemars(range(min = 1))]
    pub activity_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    pub app: AppRef,
    /// 活动名称（≤32 字）
    #[schemars(length(min = 1, max = 32))]
    pub name: String,
    /// 奖品列表（整体替换，九宫格恰好 8 个，转盘 2–12 个）。每项 {id?（带 id 为更新已有奖品、保留已抽中数量，不带为新建）, name, reward: {type, amount?, refId?, tag?, text?}, imageUrl?, quantity（总库存，-1 不限）, weight（权重，0 不参与常规抽取）, position（奖盘位置，九宫格外圈顺时针 0–7）, fallback?（库存抢光时改发它，须不限库存）, dailyLimit?, userLimit?, userDailyLimit?, value?（积分当量）, lifetimeReward?（已拥有时改发，积分 / 经验 / 抽奖次数）}。reward.type：none 谢谢参与 / points 积分 / vip_plan（refId=套餐 ID）/ vip_days（amount=天）/ vip_lifetime / feature（tag=功能，amount=天，0 永久）/ feature_time（tag=功能，amount=分钟）/ ad_free（amount=天）/ experience / lottery_draws / manual（text=人工发放内容）/ number_change 改号卡（amount=张）/ number_ticket 靓号券（amount=张，refId=等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount=次）/ number_boost 冷却加速卡（amount=张） / coupon 优惠券（refId=券编号，amount=张，1–20）。以 lottery_catalog 为准
    #[schemars(length(min = 1))]
    pub prizes: Vec<Map<String, Value>>,
    /// 界面形态：grid 九宫格（8 个奖品）/ wheel 转盘（2–12 个）
    #[serde(default)]
    #[schemars(extend("enum" = ["grid", "wheel", null]))]
    pub ui_mode: Option<String>,
    /// 初始状态，默认 draft（草稿，用户不可见）
    #[serde(default)]
    #[schemars(extend("enum" = ["draft", "active", "paused", "ended", null]))]
    pub status: Option<String>,
    /// 活动简介（≤200 字）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 活动规则说明（用户可见）
    #[serde(default)]
    pub rules: Option<String>,
    /// 开始时间 ISO 8601（RFC 3339）；空串为不限
    #[serde(default)]
    pub start_time: Option<String>,
    /// 结束时间 ISO 8601（RFC 3339）；空串为不限
    #[serde(default)]
    pub end_time: Option<String>,
    /// 每人每天免费抽几次，0 为不送
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub free_daily: Option<i64>,
    /// 积分抽奖每次消耗多少积分，0 为不开放积分抽奖
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub points_cost: Option<i64>,
    /// 积分抽奖每人每天上限，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub points_daily: Option<i64>,
    /// 激励广告场景标识（看完发抽奖次数），空串为不开放视频抽奖
    #[serde(default)]
    pub video_scene: Option<String>,
    /// 连续这么多次未中时必中保底奖，0 为关闭
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub pity_threshold: Option<i64>,
    /// 保底奖在奖盘上的位置（position）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub pity_position: Option<i64>,
    /// 抽中已拥有的奖品（永久会员抽中会员等）：points 折算积分（默认）/ draws 改发抽奖次数 / exclude 不参与抽取 / grant 照常发放
    #[serde(default)]
    #[schemars(extend("enum" = ["points", "draws", "exclude", "grant", null]))]
    pub lifetime_policy: Option<String>,
    /// 折算积分时每天会员 / 功能折多少积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_points_per_day: Option<i64>,
    /// 折算积分时永久套餐 / 永久功能折多少积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_points_lifetime: Option<i64>,
    /// 改发抽奖次数时发几次
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_draws: Option<i64>,
    /// 多维度出奖策略（整体替换，可选键）：softPity {start, step} / pacing / cooldown / budget / risk / behavior / rules / luck / variance（independent | prd）/ winRate / guard / fortune {spread, supreme?}（每日运气；supreme 为本活动的至尊加成，不写跟随应用设置 lottery_settings，写 {enabled: false} 即本活动不加成）。不确定时先用 lottery_simulate 验证
    #[serde(default)]
    pub strategy: Option<Map<String, Value>>,
    /// 人群特权（整体替换）。每项 {name, disabled?, audience: all | member | lifetime | non_member | non_lifetime | ad_free, signedToday?, onlineMinutes?, when?（表达式）, extraFree?, adSkip?（0–100）, adSkipSlots?, pointsDiscount?（百分比）, extraPoints?, pityCut?, winBoost?（1–3）}
    #[serde(default)]
    pub perks: Option<Vec<Map<String, Value>>>,
    /// 排序，小的在前
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    pub app: AppRef,
    /// 抽奖活动 ID（lottery_activities 结果里的 id）
    #[schemars(range(min = 1))]
    pub activity_id: i64,
    /// 活动名称（≤32 字）
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub name: Option<String>,
    /// 活动简介（≤200 字）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 活动规则说明（用户可见）
    #[serde(default)]
    pub rules: Option<String>,
    /// 界面形态：grid 九宫格（8 个奖品）/ wheel 转盘（2–12 个）
    #[serde(default)]
    #[schemars(extend("enum" = ["grid", "wheel", null]))]
    pub ui_mode: Option<String>,
    /// 开始时间 ISO 8601（RFC 3339）；空串为不限
    #[serde(default)]
    pub start_time: Option<String>,
    /// 结束时间 ISO 8601（RFC 3339）；空串为不限
    #[serde(default)]
    pub end_time: Option<String>,
    /// 每人每天免费抽几次，0 为不送
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub free_daily: Option<i64>,
    /// 积分抽奖每次消耗多少积分，0 为不开放积分抽奖
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub points_cost: Option<i64>,
    /// 积分抽奖每人每天上限，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub points_daily: Option<i64>,
    /// 激励广告场景标识（看完发抽奖次数），空串为不开放视频抽奖
    #[serde(default)]
    pub video_scene: Option<String>,
    /// 连续这么多次未中时必中保底奖，0 为关闭
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub pity_threshold: Option<i64>,
    /// 保底奖在奖盘上的位置（position）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub pity_position: Option<i64>,
    /// 抽中已拥有的奖品（永久会员抽中会员等）：points 折算积分（默认）/ draws 改发抽奖次数 / exclude 不参与抽取 / grant 照常发放
    #[serde(default)]
    #[schemars(extend("enum" = ["points", "draws", "exclude", "grant", null]))]
    pub lifetime_policy: Option<String>,
    /// 折算积分时每天会员 / 功能折多少积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_points_per_day: Option<i64>,
    /// 折算积分时永久套餐 / 永久功能折多少积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_points_lifetime: Option<i64>,
    /// 改发抽奖次数时发几次
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub lifetime_draws: Option<i64>,
    /// 多维度出奖策略（整体替换，可选键）：softPity {start, step} / pacing / cooldown / budget / risk / behavior / rules / luck / variance（independent | prd）/ winRate / guard / fortune {spread, supreme?}（每日运气；supreme 为本活动的至尊加成，不写跟随应用设置 lottery_settings，写 {enabled: false} 即本活动不加成）。不确定时先用 lottery_simulate 验证
    #[serde(default)]
    pub strategy: Option<Map<String, Value>>,
    /// 人群特权（整体替换）。每项 {name, disabled?, audience: all | member | lifetime | non_member | non_lifetime | ad_free, signedToday?, onlineMinutes?, when?（表达式）, extraFree?, adSkip?（0–100）, adSkipSlots?, pointsDiscount?（百分比）, extraPoints?, pityCut?, winBoost?（1–3）}
    #[serde(default)]
    pub perks: Option<Vec<Map<String, Value>>>,
    /// 排序，小的在前
    #[serde(default)]
    pub sort_order: Option<i64>,
    /// 奖品列表（整体替换，九宫格恰好 8 个，转盘 2–12 个）。每项 {id?（带 id 为更新已有奖品、保留已抽中数量，不带为新建）, name, reward: {type, amount?, refId?, tag?, text?}, imageUrl?, quantity（总库存，-1 不限）, weight（权重，0 不参与常规抽取）, position（奖盘位置，九宫格外圈顺时针 0–7）, fallback?（库存抢光时改发它，须不限库存）, dailyLimit?, userLimit?, userDailyLimit?, value?（积分当量）, lifetimeReward?（已拥有时改发，积分 / 经验 / 抽奖次数）}。reward.type：none 谢谢参与 / points 积分 / vip_plan（refId=套餐 ID）/ vip_days（amount=天）/ vip_lifetime / feature（tag=功能，amount=天，0 永久）/ feature_time（tag=功能，amount=分钟）/ ad_free（amount=天）/ experience / lottery_draws / manual（text=人工发放内容）/ number_change 改号卡（amount=张）/ number_ticket 靓号券（amount=张，refId=等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount=次）/ number_boost 冷却加速卡（amount=张） / coupon 优惠券（refId=券编号，amount=张，1–20）。以 lottery_catalog 为准。不传则保留现有奖品
    #[serde(default)]
    pub prizes: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    pub app: AppRef,
    /// 抽奖活动 ID（lottery_activities 结果里的 id）
    #[schemars(range(min = 1))]
    pub activity_id: i64,
    /// draft 草稿 / active 上线 / paused 暂停 / ended 结束
    #[schemars(extend("enum" = ["draft", "active", "paused", "ended"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulateParams {
    pub app: AppRef,
    /// 模拟已保存的这个活动
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    /// 模拟一份还没保存的活动配置（字段同 lottery_create 的请求体，camelCase）；给了就不用 activity_id 的已存配置
    #[serde(default)]
    pub activity: Option<Map<String, Value>>,
    /// 虚拟用户数
    #[serde(default = "d100")]
    #[schemars(range(min = 1, max = 5000))]
    pub users: i64,
    /// 每人连续抽几次（用户数 × 次数 ≤ 200000）
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 1000))]
    pub draws_per_user: i64,
    /// 按哪种次数来源抽，留空自动
    #[serde(default)]
    #[schemars(extend("enum" = ["", "free", "bonus", "points"]))]
    pub source: String,
    /// 每个虚拟用户独立库存（不互相抢库存）
    #[serde(default)]
    pub isolated_stock: bool,
    /// 随机种子，固定后结果可复现
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub seed: Option<i64>,
    /// 用这个真实用户的画像（并附带他下一次抽奖的出奖方案）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 不指定用户时的虚拟画像（行为信号，如 registeredDays、signStreak、member、paidAmount…）
    #[serde(default)]
    pub profile: Option<Map<String, Value>>,
    /// 不指定用户时虚拟用户的特权身份：{member, lifetime, adFree, signedToday, onlineMinutesToday, tiers?（所在会员档位 ID，至尊加成按档位分级时用）}
    #[serde(default)]
    pub perk: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 抽奖活动 ID（lottery_activities 结果里的 id）
    #[schemars(range(min = 1))]
    pub activity_id: i64,
    /// 统计最近 N 天
    #[serde(default = "d14")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AnalyzeParams {
    pub app: AppRef,
    /// 分析已保存的这个活动
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    /// 分析一份还没保存的活动配置（字段同 lottery_create 的请求体，camelCase）；给了就不用 activity_id 的已存配置
    #[serde(default)]
    pub activity: Option<Map<String, Value>>,
    /// 人群列表（最多 6 种）。每项 {key?, name?, share?（占比，任意正数，会归一；只对推演有用）, drawsPerDay?（这类人每天抽几次，只对推演有用）, member?, lifetime?（永久会员，按已拥有奖盘里全部会员与功能奖品算）, adFree?, signedToday?, onlineMinutesToday?, tiers?（所在会员档位 ID）}。不传为只有普通用户
    #[serde(default)]
    pub personas: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SolveParams {
    pub app: AppRef,
    /// 目标（概率都是 0–1，不设的不写）：{winRate?（综合中奖率；奖盘没有「谢谢参与」时不能用）, realRate?（兜底奖与谢谢参与以外奖品的综合概率）, value?（每抽期望价值，积分当量）, valueMode?: max（上限，默认）| equal, pointsReturn?（每抽期望积分回报上限，无套利即不超过用积分买一次的价格）, prizes?: [{position, mode: lock（权重占比不变）| target（综合概率 = probability）| range（综合概率在 [min, max]）, probability?, min?, max?}], total?（新权重的合计，默认自动）}
    pub goal: Map<String, Value>,
    /// 求解已保存的这个活动
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    /// 求解一份还没保存的活动配置（字段同 lottery_create 的请求体，camelCase）
    #[serde(default)]
    pub activity: Option<Map<String, Value>>,
    /// 目标提在哪类人眼里：{member?, lifetime?, adFree?, signedToday?, tiers?}；不传为普通用户
    #[serde(default)]
    pub persona: Option<Map<String, Value>>,
    /// 按哪一天的运气算：average 平均 / high 最走运 / low 最倒霉
    #[serde(default = "average")]
    #[schemars(extend("enum" = ["average", "high", "low"]))]
    pub fortune: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ComputeRunParams {
    pub app: AppRef,
    /// 推演已保存的这个活动
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    /// 推演一份还没保存的活动配置（字段同 lottery_create 的请求体，camelCase）
    #[serde(default)]
    pub activity: Option<Map<String, Value>>,
    /// 每个平行世界的人数
    #[serde(default = "d2000")]
    #[schemars(range(min = 1, max = 100_000))]
    pub users: i64,
    /// 连续抽多少天
    #[serde(default = "d7")]
    #[schemars(range(min = 1, max = 60))]
    pub days: i64,
    /// 每人每天抽几次
    #[serde(default = "d5")]
    #[schemars(range(min = 1, max = 200))]
    pub draws_per_day: i64,
    /// 独立演多少遍（平行世界数）；越多置信区间越窄，至少 8 遍才有像样的区间
    #[serde(default = "d24")]
    #[schemars(range(min = 1, max = 256))]
    pub replications: i64,
    /// 人群列表（最多 6 种）。每项 {key?, name?, share?（占比，任意正数，会归一；只对推演有用）, drawsPerDay?（这类人每天抽几次，只对推演有用）, member?, lifetime?（永久会员，按已拥有奖盘里全部会员与功能奖品算）, adFree?, signedToday?, onlineMinutesToday?, tiers?（所在会员档位 ID）}。不传为只有普通用户
    #[serde(default)]
    pub personas: Option<Vec<Map<String, Value>>>,
    /// 按哪种次数来源抽，留空为免费
    #[serde(default)]
    #[schemars(extend("enum" = ["", "free", "bonus", "points"]))]
    pub source: String,
    /// 随机种子（十进制整数的字符串）；留空随机取一个。同一个种子得到同一份结果
    #[serde(default)]
    pub seed: String,
    /// 任务备注名
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub name: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ComputeJobsParams {
    pub app: AppRef,
    /// 只看这个活动的，留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct JobParams {
    pub app: AppRef,
    /// 推演任务 ID（lottery_compute_run / lottery_compute_jobs 结果里的 id）
    #[schemars(range(min = 1))]
    pub job_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DrawsParams {
    pub app: AppRef,
    /// 只看这个活动，留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub activity_id: Option<i64>,
    /// 只看这个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// granted 已到账 / pending 人工奖品待发放 / fulfilled 人工奖品已发放，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "granted", "pending", "fulfilled"]))]
    pub status: String,
    /// 次数来源：free 免费 / bonus 抽奖次数余额 / points 积分
    #[serde(default)]
    #[schemars(extend("enum" = ["", "free", "bonus", "points"]))]
    pub source: String,
    /// 只看抽中的（排除谢谢参与）
    #[serde(default)]
    pub winning: bool,
    /// 关键词（账号、奖品名等）
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub start: IsoTime,
    #[serde(default)]
    pub end: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FulfillParams {
    pub app: AppRef,
    /// 抽奖记录 ID（lottery_draws 结果里的 id，状态须为 pending）
    #[schemars(range(min = 1))]
    pub draw_id: i64,
    /// 发放说明，会写进给用户的站内信（兑换码、快递单号等）
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TicketsParams {
    pub app: AppRef,
    /// 查这个用户的次数账户与批次（管理端用户 ID）；留空为全应用总览
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TicketAccountsParams {
    pub app: AppRef,
    /// 账号、昵称或用户 ID
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TicketLedgerParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// grant 获得 / consume 抽奖使用 / deduct 系统扣减，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "grant", "consume", "deduct"]))]
    pub kind: String,
    /// 次数来源，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "rewarded_ad", "points_store", "cardkey", "invite", "leaderboard", "lottery", "item_grant", "admin", "legacy"]))]
    pub origin: String,
    /// 账号、昵称、单号或说明
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AdjustTicketsParams {
    pub app: AppRef,
    /// 管理端用户 ID
    pub user_id: UserId,
    /// 正数为发放、负数为扣减（按扣除顺序先扣赠送的），不能为 0
    #[schemars(range(min = -10000, max = 10000))]
    pub amount: i64,
    /// 原因：发放时写进给用户的站内信
    #[schemars(length(min = 1, max = 100))]
    pub reason: String,
    /// 发放的次数按兑换所得记（排在赠送的之后用），用于补发用户买的次数
    #[serde(default)]
    pub paid: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSettingsParams {
    pub app: AppRef,
    /// 开启至尊加成（只对开了每日运气、且没有单独设置的活动生效）
    pub enabled: bool,
    /// lifetime 只对永久会员；tiers 按会员档位分级
    #[serde(default = "lifetime")]
    #[schemars(extend("enum" = ["lifetime", "tiers"]))]
    pub scope: String,
    /// 加成幅度：运气系数乘多少（1–3，0 为不乘）；tiers 时是没落在任何一档的永久会员的幅度
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 3.0))]
    pub boost: f64,
    /// 保底运气：加成之后至少多少（0 不设，1 为平均水平）
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub floor: f64,
    /// 上限：加成之后最多多少（0 按 5 封顶；自然运气已高过上限时按自然运气）
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub cap: f64,
    /// tiers 时每档 {tierId, boost?, floor?, cap?, lifetimeOnly?}；档位 ID 见 lottery_settings 的 tiers
    #[serde(default)]
    pub tiers: Option<Vec<Map<String, Value>>>,
    /// 展示给用户的名称，默认「至尊加成」
    #[serde(default)]
    #[schemars(length(max = 16))]
    pub title: String,
}

/// 浮点 `x or None`：0 为 None。
fn nonzero(value: f64) -> Option<f64> {
    (value != 0.0).then_some(value)
}

#[tool_router(router = lottery_router, vis = "pub(crate)")]
impl AegisServer {
    /// 抽奖活动表单的目录：奖品类型与取值形态、界面形态、活动状态、已拥有处理方式、可选的会员套餐 / 功能标识 / 激励广告场景、策略与特权的可选项。新建或修改活动前先看它。
    #[tool(meta = kind::read())]
    async fn lottery_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 抽奖活动列表（含奖品、总抽奖次数、人数、今日次数、待人工发放数与积分套利检查）。
    #[tool(meta = kind::read())]
    async fn lottery_activities(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(ACTIVITIES.at(path! {"appkey" => p.app}).await?))
    }

    /// 一个抽奖活动的完整配置（奖品、策略、人群特权、已拥有处理方式）与汇总。
    #[tool(meta = kind::read())]
    async fn lottery_get(&self, Parameters(p): Parameters<ActivityParams>) -> ToolResult {
        Ok(Reply(ACTIVITY.at(path! {"appkey" => p.app, "activityId" => p.activity_id}).await?))
    }

    /// 新建抽奖活动（连同全部奖品）。建议先以 draft 创建、用 lottery_simulate 验证中奖率，再用 lottery_set_status 上线。直接以 active 创建会立即对用户开放。
    #[tool(meta = kind::write())]
    async fn lottery_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        let fields = ActivityFields {
            name: Some(&p.name),
            description: p.description.as_deref(),
            rules: p.rules.as_deref(),
            ui_mode: p.ui_mode.as_deref(),
            status: p.status.as_deref(),
            start_time: p.start_time.as_deref(),
            end_time: p.end_time.as_deref(),
            free_daily: p.free_daily,
            points_cost: p.points_cost,
            points_daily: p.points_daily,
            video_scene: p.video_scene.as_deref(),
            pity_threshold: p.pity_threshold,
            pity_position: p.pity_position,
            lifetime_policy: p.lifetime_policy.as_deref(),
            lifetime_points_per_day: p.lifetime_points_per_day,
            lifetime_points_lifetime: p.lifetime_points_lifetime,
            lifetime_draws: p.lifetime_draws,
            strategy: p.strategy.as_ref(),
            perks: p.perks.as_ref(),
            sort_order: p.sort_order,
            prizes: Some(&p.prizes),
        };
        Ok(Reply(ACTIVITY_CREATE.at(path! {"appkey" => p.app}).body(Value::Object(fields.to_map())).await?))
    }

    /// 修改抽奖活动。只传要改的字段，其余沿用当前配置（后端整体覆盖，这里先读后合并；状态请用 lottery_set_status）。
    ///
    /// 传 prizes 即整体替换奖品：不带 id 的是新奖品，现有奖品没出现在列表里的会被移除。已有抽奖记录是快照，不受影响。
    /// 进行中的活动改概率、库存会立即影响用户，执行前向用户复述改动，必要时先 lottery_simulate。
    #[tool(meta = kind::write())]
    async fn lottery_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        let Value::Object(current) = ACTIVITY.at(path! {"appkey" => p.app, "activityId" => p.activity_id}).await?
        else {
            fail!("读取活动 {} 失败", p.activity_id);
        };
        let mut request = request_of(&current);
        let fields = ActivityFields {
            name: p.name.as_deref(),
            description: p.description.as_deref(),
            rules: p.rules.as_deref(),
            ui_mode: p.ui_mode.as_deref(),
            status: None,
            start_time: p.start_time.as_deref(),
            end_time: p.end_time.as_deref(),
            free_daily: p.free_daily,
            points_cost: p.points_cost,
            points_daily: p.points_daily,
            video_scene: p.video_scene.as_deref(),
            pity_threshold: p.pity_threshold,
            pity_position: p.pity_position,
            lifetime_policy: p.lifetime_policy.as_deref(),
            lifetime_points_per_day: p.lifetime_points_per_day,
            lifetime_points_lifetime: p.lifetime_points_lifetime,
            lifetime_draws: p.lifetime_draws,
            strategy: p.strategy.as_ref(),
            perks: p.perks.as_ref(),
            sort_order: p.sort_order,
            prizes: p.prizes.as_ref(),
        };
        request.extend(fields.to_map());
        Ok(Reply(
            ACTIVITY_UPDATE
                .at(path! {"appkey" => p.app, "activityId" => p.activity_id})
                .body(Value::Object(request))
                .await?,
        ))
    }

    /// 上线、暂停或结束抽奖活动。上线前会按完整规则复核一遍（奖品、引用的套餐 / 功能 / 场景）；上线与结束立即对用户生效，执行前先确认。
    #[tool(meta = kind::write_idempotent())]
    async fn lottery_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(
            ACTIVITY_STATUS
                .at(path! {"appkey" => p.app, "activityId" => p.activity_id})
                .body(body! {"status" => p.status})
                .await?,
        ))
    }

    /// 删除抽奖活动（仅限没有抽奖记录的活动，不可恢复）。有记录的活动请用 lottery_set_status 结束。执行前先向用户确认活动名称与 ID。
    #[tool(meta = kind::destructive())]
    async fn lottery_delete(&self, Parameters(p): Parameters<ActivityParams>) -> ToolResult {
        Ok(Reply(ACTIVITY_DELETE.at(path! {"appkey" => p.app, "activityId" => p.activity_id}).await?))
    }

    /// 按出奖策略模拟抽奖（不写库、不发奖、不扣次数）：实际中奖率、各奖品分布、首中次数与连续未中分布。需要 app:write 权限。
    ///
    /// 活动有生效的至尊加成时结果带 supreme（是否拿到、加成前后系数、同一批随机数不加成的对照组 baseline）。
    #[tool(meta = kind::write_idempotent())]
    async fn lottery_simulate(&self, Parameters(p): Parameters<SimulateParams>) -> ToolResult {
        if p.activity_id.is_none() && p.activity.is_none() {
            fail!("{NEED_ACTIVITY}");
        }
        if p.users * p.draws_per_user > 200_000 {
            fail!("虚拟用户数 × 每人次数不能超过 200000");
        }
        Ok(Reply(
            SIMULATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "activityId" => p.activity_id, "activity" => p.activity, "users" => p.users,
                    "drawsPerUser" => p.draws_per_user, "source" => or_none(&p.source),
                    "isolatedStock" => p.isolated_stock, "seed" => p.seed, "userId" => p.user_id,
                    "profile" => p.profile, "perk" => p.perk,
                })
                .await?,
        ))
    }

    /// 一个活动的概览、按天趋势、次数来源与奖品分布。
    #[tool(meta = kind::read())]
    async fn lottery_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(
            ACTIVITY_STATS
                .at(path! {"appkey" => p.app, "activityId" => p.activity_id})
                .query(q! {"days" => p.days})
                .await?,
        ))
    }

    /// 出奖审计：实际出奖分布与配置概率的整体检验（Mahalanobis χ²）和各奖品的边际检验，判断是否偏离配置。
    ///
    /// 结果的 replay 是逐笔复算：每条记录按方案里的权重与随机种子重抽一次，mismatches 列出对不上的记录
    /// （记录或方案被改过）；unseeded 是种子功能上线之前的记录，无法复算。
    #[tool(meta = kind::read())]
    async fn lottery_audit(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(
            ACTIVITY_AUDIT
                .at(path! {"appkey" => p.app, "activityId" => p.activity_id})
                .query(q! {"days" => p.days})
                .await?,
        ))
    }

    /// 精确分析奖盘（不抽样、不写库，只读权限即可）：每种人群的综合概率（含保底、软保底、伪随机，longRun）对公示概率（nominal）、
    /// 综合中奖率、每抽期望价值与积分回报、各奖品期望多少抽出一个（hitMean）与分位数、1/10/50/100 连抽至少出一个的概率（within），
    /// 以及每日运气最倒霉、最走运、全体平均三档。调概率之前先用它看现状，调完再用它核对；比 lottery_simulate 快且没有抽样误差。
    ///
    /// 库存、每日限量、个人上限、冷却等随时间变化的维度按此刻的状态固定处理（见结果的 notes），要看它们的效果用 lottery_compute_run。
    #[tool(meta = kind::read())]
    async fn lottery_analyze(&self, Parameters(p): Parameters<AnalyzeParams>) -> ToolResult {
        if p.activity_id.is_none() && p.activity.is_none() {
            fail!("{NEED_ACTIVITY}");
        }
        Ok(Reply(
            ANALYZE
                .at(path! {"appkey" => p.app})
                .body(body! {"activityId" => p.activity_id, "activity" => p.activity, "personas" => p.personas})
                .await?,
        ))
    }

    /// 按目标反解奖盘权重（不保存，只读权限即可）：在满足全部目标的权重里取对现有奖盘改动最小的一组（KL 散度最小），
    /// 目标针对的是含保底、中奖加成、运气之后的综合概率。返回每格的新旧权重与综合概率、各目标的达成情况（checks）、
    /// 求解前后的积分账（economyBefore / economyAfter）。feasible 为 false 表示目标互相矛盾或做不到。
    ///
    /// 解出的权重要生效，再用 lottery_update 把 prizes[].weight 改成 newWeight 保存。
    #[tool(meta = kind::read())]
    async fn lottery_solve(&self, Parameters(p): Parameters<SolveParams>) -> ToolResult {
        if p.activity_id.is_none() && p.activity.is_none() {
            fail!("{NEED_ACTIVITY}");
        }
        Ok(Reply(
            SOLVE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "activityId" => p.activity_id, "activity" => p.activity, "persona" => p.persona,
                    "fortune" => p.fortune, "goal" => p.goal,
                })
                .await?,
        ))
    }

    /// 发起一次大规模推演（异步任务，立刻返回任务；不发奖、不扣次数，需要 app:write 权限）：一批人按各自的身份连续抽若干天，
    /// 共享库存、每日限量与积分预算，独立演很多遍，每个指标带 95% 置信区间。回答「限量奖品几天抽空」「预算够不够」
    /// 「各类人各拿走多少」「永久会员用积分买次数到底赚不赚」这类问题。总抽奖次数（人数 × 天数 × 次数 × 遍数）不超过 3000 万。
    ///
    /// 用 lottery_compute_job 查进度与结果（status 为 succeeded 时带 result）。
    #[tool(meta = kind::write())]
    async fn lottery_compute_run(&self, Parameters(p): Parameters<ComputeRunParams>) -> ToolResult {
        if p.activity_id.is_none() && p.activity.is_none() {
            fail!("{NEED_ACTIVITY}");
        }
        if !p.seed.is_empty() && !p.seed.chars().all(|c| c.is_ascii_digit()) {
            fail!("seed 需要是非负整数的字符串");
        }
        Ok(Reply(
            COMPUTE_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "activityId" => p.activity_id, "activity" => p.activity, "name" => or_none(&p.name),
                    "users" => p.users, "days" => p.days, "drawsPerDay" => p.draws_per_day,
                    "replications" => p.replications, "personas" => p.personas, "source" => or_none(&p.source),
                    "seed" => or_none(&p.seed),
                })
                .await?,
        ))
    }

    /// 推演任务列表（新的在前；状态、规模摘要、进度，不带结果）。
    #[tool(meta = kind::read())]
    async fn lottery_compute_jobs(&self, Parameters(p): Parameters<ComputeJobsParams>) -> ToolResult {
        Ok(Reply(
            COMPUTE_JOBS
                .at(path! {"appkey" => p.app})
                .query(q! {"activityId" => p.activity_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一个推演任务的状态、进度与结果。status：queued 排队 / running 执行中（progress / total 为已演完的平行世界数）/
    /// succeeded 完成（带 result）/ failed 失败（message 是原因）/ cancelled 已取消。
    #[tool(meta = kind::read())]
    async fn lottery_compute_job(&self, Parameters(p): Parameters<JobParams>) -> ToolResult {
        Ok(Reply(COMPUTE_JOB.at(path! {"appkey" => p.app, "jobId" => p.job_id}).await?))
    }

    /// 取消一个排队或执行中的推演任务（已经结束的原样返回）。执行中的任务几秒内停下，不留结果。
    #[tool(meta = kind::write_idempotent())]
    async fn lottery_compute_cancel(&self, Parameters(p): Parameters<JobParams>) -> ToolResult {
        Ok(Reply(COMPUTE_CANCEL.at(path! {"appkey" => p.app, "jobId" => p.job_id}).await?))
    }

    /// 删除一个已经结束的推演任务连同它的结果（不可恢复）。还在排队或执行的要先 lottery_compute_cancel。
    #[tool(meta = kind::destructive())]
    async fn lottery_compute_delete(&self, Parameters(p): Parameters<JobParams>) -> ToolResult {
        Ok(Reply(COMPUTE_DELETE.at(path! {"appkey" => p.app, "jobId" => p.job_id}).await?))
    }

    /// 抽奖记录 / 中奖记录（奖品快照、来源、发放结果与折算、状态）。查待人工发放的奖品用 status=pending。
    #[tool(meta = kind::read())]
    async fn lottery_draws(&self, Parameters(p): Parameters<DrawsParams>) -> ToolResult {
        Ok(Reply(
            DRAWS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "activityId" => p.activity_id, "userId" => p.user_id, "status" => p.status, "source" => p.source,
                    "winning" => p.winning.then_some(true), "keyword" => p.keyword, "start" => p.start, "end" => p.end,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 把一条人工发放的奖品标记为已发放，并给用户发站内信（含 note）。消息发出后无法撤回，执行前先向用户确认 note 内容。
    #[tool(meta = kind::write())]
    async fn lottery_fulfill(&self, Parameters(p): Parameters<FulfillParams>) -> ToolResult {
        Ok(Reply(
            DRAW_FULFILL.at(path! {"appkey" => p.app, "drawId" => p.draw_id}).body(body! {"note" => p.note}).await?,
        ))
    }

    /// 抽奖次数：留空 user_id 时为总览（持有人数、未用次数分赠送 / 兑换两档、今天发放与使用、各来源累计与剩余）；
    /// 给了 user_id 时为这个人的余额、两档拆分、累计与还有剩余的批次（排在前面的先用）。
    ///
    /// 扣除顺序：今日免费次数 → 赠送的抽奖次数（先到先用）→ 兑换的抽奖次数（先到先用）→ 积分。
    #[tool(meta = kind::read())]
    async fn lottery_tickets(&self, Parameters(p): Parameters<TicketsParams>) -> ToolResult {
        if let Some(user_id) = p.user_id.filter(|id| *id != 0) {
            return Ok(Reply(TICKET_ACCOUNT.at(path! {"appkey" => p.app, "userId" => user_id}).await?));
        }
        Ok(Reply(TICKETS.at(path! {"appkey" => p.app}).await?))
    }

    /// 有抽奖次数账户的用户（余额多的在前），含赠送 / 兑换两档与累计发放、使用。
    #[tool(meta = kind::read())]
    async fn lottery_ticket_accounts(&self, Parameters(p): Parameters<TicketAccountsParams>) -> ToolResult {
        Ok(Reply(
            TICKET_ACCOUNTS
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 抽奖次数流水（新的在前）：每一次发放、抽奖使用、扣减，带变动后余额与来源单号。
    #[tool(meta = kind::read())]
    async fn lottery_ticket_ledger(&self, Parameters(p): Parameters<TicketLedgerParams>) -> ToolResult {
        Ok(Reply(
            TICKET_LEDGER
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "kind" => p.kind, "origin" => p.origin, "keyword" => p.keyword,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 给一个用户发放或扣减抽奖次数，返回调整后的账户。发放会给用户发站内信，扣减不可撤回：执行前先向用户确认数量与原因。
    #[tool(meta = kind::write())]
    async fn lottery_adjust_tickets(&self, Parameters(p): Parameters<AdjustTicketsParams>) -> ToolResult {
        if p.amount == 0 {
            fail!("amount 不能为 0");
        }
        Ok(Reply(
            TICKET_ADJUST
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"amount" => p.amount, "reason" => p.reason, "paid" => p.paid.then_some(true)})
                .await?,
        ))
    }

    /// 应用的抽奖设置：每日运气的至尊加成（supreme），附可选的会员档位与开了每日运气的活动各自的加成来源（activity / app）。
    #[tool(meta = kind::read())]
    async fn lottery_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 保存应用的至尊加成（整体替换），会改变所有跟随应用设置的活动的出奖概率：执行前先向用户复述参数并确认。
    ///
    /// 可先用 lottery_simulate 看效果。
    #[tool(meta = kind::write_idempotent())]
    async fn lottery_save_settings(&self, Parameters(p): Parameters<SaveSettingsParams>) -> ToolResult {
        let tiers = if p.scope == "tiers" { p.tiers } else { None };
        let supreme = body! {
            "enabled" => p.enabled, "scope" => p.scope, "boost" => nonzero(p.boost), "floor" => nonzero(p.floor),
            "cap" => nonzero(p.cap), "tiers" => tiers, "title" => or_none(&p.title),
        };
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(body! {"supreme" => supreme}).await?))
    }
}
