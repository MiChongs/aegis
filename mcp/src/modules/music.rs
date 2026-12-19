//! 音乐推荐：总览、听众与画像、推荐预览、作品与歌手排行、搜索分析、模型训练与发布、应用配置、干预规则、A/B 实验、清除听歌数据。

use std::collections::HashSet;
use std::sync::LazyLock;

use chrono::{DateTime, FixedOffset, NaiveDate, NaiveDateTime, TimeZone};
use regex::Regex;
use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};

use crate::route::Route;
use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Page, Reply, ToolError, ToolResult, UserId, kind, non_empty, to_json};
use crate::{body, fail, path, q, routes};

routes! {
    OVERVIEW = GET "/api/admin/apps/:appkey/music/overview";
    USERS = GET "/api/admin/apps/:appkey/music/users";
    USER = GET "/api/admin/apps/:appkey/music/users/:userId";
    USER_EVENTS = GET "/api/admin/apps/:appkey/music/users/:userId/events";
    USER_MIXES = GET "/api/admin/apps/:appkey/music/users/:userId/mixes";
    USER_REPORT = GET "/api/admin/apps/:appkey/music/users/:userId/report";
    USER_PREVIEW = GET "/api/admin/apps/:appkey/music/users/:userId/recommendations";
    USER_FORGET = POST "/api/admin/apps/:appkey/music/users/:userId/forget";
    EVENTS = GET "/api/admin/apps/:appkey/music/events";
    TRACKS = GET "/api/admin/apps/:appkey/music/tracks";
    TRACK = GET "/api/admin/apps/:appkey/music/tracks/:workKey";
    ARTISTS = GET "/api/admin/apps/:appkey/music/artists";
    ARTIST = GET "/api/admin/apps/:appkey/music/artists/:name";
    SEARCH = GET "/api/admin/apps/:appkey/music/search";
    MODELS = GET "/api/admin/apps/:appkey/music/models";
    MODEL = GET "/api/admin/apps/:appkey/music/models/:runId";
    TRAIN = POST "/api/admin/apps/:appkey/music/models/train";
    PUBLISH = POST "/api/admin/apps/:appkey/music/models/:runId/publish";
    CONFIG = GET "/api/admin/apps/:appkey/music/config";
    CONFIG_SAVE = PUT "/api/admin/apps/:appkey/music/config";
    RULES = GET "/api/admin/apps/:appkey/music/rules";
    RULE_CREATE = POST "/api/admin/apps/:appkey/music/rules";
    RULE_UPDATE = PUT "/api/admin/apps/:appkey/music/rules/:id";
    RULE_DELETE = DELETE "/api/admin/apps/:appkey/music/rules/:id";
    EXPERIMENTS = GET "/api/admin/apps/:appkey/music/experiments";
    EXPERIMENT_CREATE = POST "/api/admin/apps/:appkey/music/experiments";
    EXPERIMENT_UPDATE = PUT "/api/admin/apps/:appkey/music/experiments/:id";
    EXPERIMENT_DELETE = DELETE "/api/admin/apps/:appkey/music/experiments/:id";
    EXPERIMENT_START = POST "/api/admin/apps/:appkey/music/experiments/:id/start";
    EXPERIMENT_STOP = POST "/api/admin/apps/:appkey/music/experiments/:id/stop";
    EXPERIMENT_RESULTS = GET "/api/admin/apps/:appkey/music/experiments/:id/results";
}

/// 不带时区的时间按北京时间算。
const CST_SECONDS: i32 = 8 * 3600;

static SEED: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^[a-z0-9]+:\S+$").expect("种子格式正则"));

/// 配置里只读的字段，保存时不回传。
const READONLY_CONFIG: &[&str] = &["updatedAt", "updatedBy"];

/// 推荐场景。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum Scene {
    Home,
    Daily,
    Radio,
    Similar,
    Autoplay,
    Discover,
    Mix,
    Artist,
}

fn d7() -> i64 {
    7
}
fn d20() -> i64 {
    20
}
fn d30() -> i64 {
    30
}
fn d50() -> i64 {
    50
}
fn profile() -> String {
    "profile".into()
}
fn home() -> String {
    "home".into()
}
fn week() -> String {
    "week".into()
}
fn plays() -> String {
    "plays".into()
}

/// ISO 8601（不带时区按北京时间）或毫秒时间戳 → 毫秒；空串为 None。
fn to_ms(value: &str, name: &str) -> Result<Option<i64>, ToolError> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(None);
    }
    let invalid = || ToolError::new(format!("{name} 不是合法的时间（用 ISO 8601，如 2026-11-16T00:00:00+08:00）"));
    if value.chars().all(|c| c.is_ascii_digit()) {
        return value.parse().map(Some).map_err(|_| invalid());
    }
    let text = value.replace('Z', "+00:00");
    parse_iso(&text).map(|moment| Some(moment.timestamp_millis())).ok_or_else(invalid)
}

/// 与 Python `datetime.fromisoformat` 接受的常见写法一致：日期、日期 + 时刻（T 或空格分隔），可带小数秒与时区偏移。
fn parse_iso(text: &str) -> Option<DateTime<FixedOffset>> {
    const OFFSET_FORMATS: &[&str] = &[
        "%Y-%m-%dT%H:%M:%S%.f%:z",
        "%Y-%m-%dT%H:%M%:z",
        "%Y-%m-%dT%H:%M:%S%.f%z",
        "%Y-%m-%dT%H:%M%z",
        "%Y-%m-%d %H:%M:%S%.f%:z",
        "%Y-%m-%d %H:%M%:z",
        "%Y-%m-%d %H:%M:%S%.f%z",
        "%Y-%m-%d %H:%M%z",
    ];
    const NAIVE_FORMATS: &[&str] =
        &["%Y-%m-%dT%H:%M:%S%.f", "%Y-%m-%dT%H:%M", "%Y-%m-%d %H:%M:%S%.f", "%Y-%m-%d %H:%M"];
    for format in OFFSET_FORMATS {
        if let Ok(moment) = DateTime::parse_from_str(text, format) {
            return Some(moment);
        }
    }
    let cst = FixedOffset::east_opt(CST_SECONDS)?;
    for format in NAIVE_FORMATS {
        if let Ok(naive) = NaiveDateTime::parse_from_str(text, format) {
            return cst.from_local_datetime(&naive).single();
        }
    }
    let date = NaiveDate::parse_from_str(text, "%Y-%m-%d").ok()?;
    cst.from_local_datetime(&date.and_hms_opt(0, 0, 0)?).single()
}

/// 去掉对象里值为 null 的键（逐层）。嵌套参数对象序列化后用它得到「只留给了值的字段」。
fn compact(value: Value) -> Value {
    match value {
        Value::Object(map) => {
            Value::Object(map.into_iter().filter(|(_, v)| !v.is_null()).map(|(k, v)| (k, compact(v))).collect())
        }
        other => other,
    }
}

/// 嵌套参数对象 → 后端的驼峰键，只留给了值的字段。
fn payload_of(model: &impl Serialize) -> Map<String, Value> {
    match compact(to_json(model)) {
        Value::Object(map) => map,
        _ => Map::new(),
    }
}

fn items_of(data: Value) -> Vec<Map<String, Value>> {
    let list = match data {
        Value::Array(list) => list,
        Value::Object(mut map) => match map.remove("items") {
            Some(Value::Array(list)) => list,
            _ => Vec::new(),
        },
        _ => Vec::new(),
    };
    list.into_iter()
        .filter_map(|item| match item {
            Value::Object(map) => Some(map),
            _ => None,
        })
        .collect()
}

async fn find(
    route: Route,
    app: &AppRef,
    item_id: i64,
    what: &str,
    hint: &str,
) -> Result<Map<String, Value>, ToolError> {
    let data = route.at(path! {"appkey" => app}).await?;
    for item in items_of(data) {
        if item.get("id").and_then(Value::as_f64) == Some(item_id as f64) {
            return Ok(item);
        }
    }
    Err(ToolError::new(format!("没有 ID 为 {item_id} 的{what}；先用 {hint} 查看")))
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

/// `obj.get(key) or default`。
fn get_or(map: &Map<String, Value>, key: &str, default: Value) -> Value {
    map.get(key).filter(|value| truthy(value)).cloned().unwrap_or(default)
}

// ═══════════════════════ 参数 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    pub app: AppRef,
    /// 统计天数：1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d7")]
    #[schemars(extend("enum" = [1, 7, 14, 30, 90, 180, 365]))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    /// 管理端用户 ID；不给时看全应用（听众排行或事件检索）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// profile：给 user_id 为画像详情，不给为听众排行；events：给 user_id 为这个人的事件时间线，不给为全应用事件检索；mixes：这个人的风格歌单；report：这个人的听歌报告
    #[serde(default = "profile")]
    #[schemars(extend("enum" = ["profile", "events", "mixes", "report"]))]
    pub view: String,
    /// profile 详情的画像天数 7 / 30 / 90 / 365；听众排行的统计天数 1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d30")]
    pub days: i64,
    /// events：只看这种事件，空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "play_start", "play_end", "pause", "resume", "seek", "like", "unlike", "dislike", "undislike", "playlist_add", "download", "share", "search", "search_click", "click", "impression", "lyrics_open", "autoplay", "report_view", "onboarding"]))]
    pub event_type: String,
    /// events 全应用检索：按歌名 / 歌手 / 搜索词匹配
    #[serde(default)]
    pub keyword: String,
    /// events 全应用检索的起始时间（ISO 8601，不带时区按北京时间），默认近 7 天
    #[serde(default)]
    pub from_time: IsoTime,
    /// events 全应用检索的结束时间
    #[serde(default)]
    pub to_time: IsoTime,
    /// events 时间线游标：只看这个时刻之前的（ISO 8601 或上一页的 nextBefore 毫秒数），留空从最新开始
    #[serde(default)]
    pub before: IsoTime,
    /// report：周报 / 月报 / 年报
    #[serde(default = "week")]
    #[schemars(extend("enum" = ["week", "month", "year"]))]
    pub period: String,
    /// report：0 本期，1 上一期……（最多回看 52 周 / 24 月 / 5 年）
    #[serde(default)]
    #[schemars(range(min = 0, max = 52))]
    pub offset: i64,
    #[serde(default)]
    pub page: Page,
    /// 每页条数（听众排行最多 100）
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 200))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// home 为你推荐 / daily 每日推荐 / radio 私人电台 / similar 相似歌曲（要 source + song_id）/ autoplay 智能续播（要 seeds）/ discover 每周雷达 / mix 风格歌单（要 mix_id）/ artist 歌手个性化热门（要 artist）
    #[serde(default = "home")]
    #[schemars(extend("enum" = ["home", "daily", "radio", "similar", "autoplay", "discover", "mix", "artist"]))]
    pub scene: String,
    /// 条数（daily 固定 30）
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 50))]
    pub limit: i64,
    /// similar：种子歌曲的音源（如 wy、tx）
    #[serde(default)]
    pub source: String,
    /// similar：种子歌曲在该音源的 ID
    #[serde(default)]
    pub song_id: String,
    /// autoplay：最近放的歌，每项「音源:歌曲 ID」（如 wy:186016），最近的在后，最多 20 个
    #[serde(default)]
    #[schemars(length(max = 20))]
    pub seeds: Option<Vec<String>>,
    /// mix：风格歌单 ID（music_user view=mixes 可查）
    #[serde(default)]
    pub mix_id: String,
    /// artist：歌手名
    #[serde(default)]
    pub artist: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ForgetUserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TracksParams {
    pub app: AppRef,
    /// 统计天数：1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d7")]
    #[schemars(extend("enum" = [1, 7, 14, 30, 90, 180, 365]))]
    pub days: i64,
    /// 按歌名 / 歌手搜索
    #[serde(default)]
    pub keyword: String,
    /// 排序：plays 播放次数 / listeners 听众数 / completion 完播率 / skip 跳过率
    #[serde(default = "plays")]
    #[schemars(extend("enum" = ["plays", "listeners", "completion", "skip"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TrackParams {
    pub app: AppRef,
    /// 作品键（music_tracks 结果里的 workKey）
    #[schemars(length(min = 1))]
    pub work_key: String,
    /// 统计天数：1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d30")]
    #[schemars(extend("enum" = [1, 7, 14, 30, 90, 180, 365]))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ArtistsParams {
    pub app: AppRef,
    /// 歌手名：给了看这位歌手的详情，留空看歌手排行
    #[serde(default)]
    pub name: String,
    /// 统计天数：1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d30")]
    #[schemars(extend("enum" = [1, 7, 14, 30, 90, 180, 365]))]
    pub days: i64,
    /// 排行：按歌手名搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SearchStatsParams {
    pub app: AppRef,
    /// 统计天数：1 / 7 / 14 / 30 / 90 / 180 / 365
    #[serde(default = "d7")]
    #[schemars(extend("enum" = [1, 7, 14, 30, 90, 180, 365]))]
    pub days: i64,
    /// 热门词与无点击词各取多少个
    #[serde(default = "d50")]
    #[schemars(range(min = 1, max = 200))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ModelsParams {
    pub app: AppRef,
    /// 训练记录 ID：给了看详情，留空看训练记录列表
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub run_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "d20")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TrainParams {
    pub app: AppRef,
    /// 备注（记在训练记录上）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PublishParams {
    pub app: AppRef,
    /// 训练记录 ID（music_models 结果里的 id）
    #[schemars(range(min = 1))]
    pub run_id: i64,
}

/// 隐式反馈打分权重，每项 −20–20。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Weights {
    /// 听完
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub complete: Option<f64>,
    /// 听了 30%–80%
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub partial: Option<f64>,
    /// 早跳
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub skip: Option<f64>,
    /// 收藏
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub like: Option<f64>,
    /// 不感兴趣
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub dislike: Option<f64>,
    /// 加入歌单
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub playlist_add: Option<f64>,
    /// 下载
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub download: Option<f64>,
    /// 分享
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub share: Option<f64>,
    /// 点搜索结果
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub search_click: Option<f64>,
    /// 点列表里的歌
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub click: Option<f64>,
    /// 大幅向后拖动
    #[serde(default)]
    #[schemars(range(min = -20.0, max = 20.0))]
    pub seek_back: Option<f64>,
}

/// 隐式 ALS 参数。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Als {
    /// 向量维数
    #[serde(default)]
    #[schemars(range(min = 8, max = 256))]
    pub factors: Option<i64>,
    /// 迭代次数
    #[serde(default)]
    #[schemars(range(min = 1, max = 50))]
    pub iterations: Option<i64>,
    /// 正则
    #[serde(default)]
    #[schemars(range(min = 0.0001, max = 10.0))]
    pub regularization: Option<f64>,
    /// 置信度系数
    #[serde(default)]
    #[schemars(range(min = 1.0, max = 200.0))]
    pub alpha: Option<f64>,
}

/// ItemCF 参数。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct ItemCf {
    /// 每个作品保留的邻居数
    #[serde(default)]
    #[schemars(range(min = 5, max = 200))]
    pub neighbors: Option<i64>,
    /// 会话内「下一首」转移加成
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 2.0))]
    pub session_boost: Option<f64>,
}

/// 各召回通道的融合权重，每项 0–5。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Blend {
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub als: Option<f64>,
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub itemcf: Option<f64>,
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub artist: Option<f64>,
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub trending: Option<f64>,
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 5.0))]
    pub explore: Option<f64>,
}

/// 精排（逻辑回归）参数。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Ranker {
    /// 样本够且 AUC 胜过基线时是否启用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 最少样本数
    #[serde(default)]
    #[schemars(range(min = 200, max = 1_000_000))]
    pub min_samples: Option<i64>,
    /// L2 正则
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 1.0))]
    pub l2: Option<f64>,
    /// 训练轮数
    #[serde(default)]
    #[schemars(range(min = 1, max = 50))]
    pub epochs: Option<i64>,
}

/// 曝光疲劳：近 7 天展示 ≥ threshold 次没点，分数 × decay^(次数−阈值+1)。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Fatigue {
    #[serde(default)]
    #[schemars(range(min = 1, max = 20))]
    pub threshold: Option<i64>,
    #[serde(default)]
    #[schemars(range(min = 0.1, max = 1.0))]
    pub decay: Option<f64>,
}

/// 每周雷达。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Discover {
    /// 首数
    #[serde(default)]
    #[schemars(range(min = 10, max = 50))]
    pub size: Option<i64>,
    /// 热度惩罚（越大越偏长尾）
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 2.0))]
    pub popularity_penalty: Option<f64>,
}

/// 风格歌单。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Mixes {
    /// 最多几个歌单（0 关闭）
    #[serde(default)]
    #[schemars(range(min = 0, max = 10))]
    pub max: Option<i64>,
    /// 每个歌单首数
    #[serde(default)]
    #[schemars(range(min = 10, max = 50))]
    pub size: Option<i64>,
}

/// 智能续播。
#[derive(Debug, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Autoplay {
    /// 每批首数
    #[serde(default)]
    #[schemars(range(min = 5, max = 30))]
    pub size: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateConfigParams {
    pub app: AppRef,
    /// 推荐开关；关掉后客户端推荐接口回 50396 并隐藏入口
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 采集开关；关掉后上报照常回 200 但不再记录
    #[serde(default)]
    pub collect_enabled: Option<bool>,
    /// 训练取多少天的行为
    #[serde(default)]
    #[schemars(range(min = 7, max = 730))]
    pub window_days: Option<i64>,
    /// 行为分数的半衰期（天）
    #[serde(default)]
    #[schemars(range(min = 1.0, max = 365.0))]
    pub half_life_days: Option<f64>,
    /// 作品至少被几个人听过才进模型
    #[serde(default)]
    #[schemars(range(min = 1, max = 50))]
    pub min_item_users: Option<i64>,
    /// 打分权重（只改给出的项）
    #[serde(default)]
    pub weights: Option<Weights>,
    /// ALS 参数（只改给出的项）
    #[serde(default)]
    pub als: Option<Als>,
    /// ItemCF 参数（只改给出的项）
    #[serde(default)]
    pub itemcf: Option<ItemCf>,
    /// 通道融合权重（只改给出的项）
    #[serde(default)]
    pub blend: Option<Blend>,
    /// 前 20 首里同一歌手最多几首
    #[serde(default)]
    #[schemars(range(min = 1, max = 10))]
    pub artist_cap: Option<i64>,
    /// 近几天播放过的降权
    #[serde(default)]
    #[schemars(range(min = 0, max = 30))]
    pub recent_exclude_days: Option<i64>,
    /// 探索占比
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 0.5))]
    pub explore_ratio: Option<f64>,
    /// 定时训练，五段 cron（如 0 4 * * *）；空串为不定时
    #[serde(default)]
    pub schedule: Option<String>,
    /// 训练完指标达标时自动发布
    #[serde(default)]
    pub auto_publish: Option<bool>,
    /// 自动发布门槛：NDCG@20 ≥ 热度基线 × min_lift
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 3.0))]
    pub min_lift: Option<f64>,
    /// 实时折入：训练间隙按最新行为更新口味
    #[serde(default)]
    pub fold_in: Option<bool>,
    /// 精排参数（只改给出的项）
    #[serde(default)]
    pub ranker: Option<Ranker>,
    /// 曝光疲劳（只改给出的项）
    #[serde(default)]
    pub fatigue: Option<Fatigue>,
    /// 「听腻了」的作品暂不推荐几天
    #[serde(default)]
    #[schemars(range(min = 1, max = 180))]
    pub suppress_days: Option<i64>,
    /// 每周雷达（只改给出的项）
    #[serde(default)]
    pub discover: Option<Discover>,
    /// 风格歌单（只改给出的项）
    #[serde(default)]
    pub mixes: Option<Mixes>,
    /// 智能续播（只改给出的项）
    #[serde(default)]
    pub autoplay: Option<Autoplay>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRuleParams {
    pub app: AppRef,
    /// 规则 ID：给了修改这条（只改给出的字段），留空新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// block 屏蔽（全部场景）/ boost 分数乘 weight / pin 插到第 position 位；新建必填
    #[serde(default)]
    #[schemars(extend("enum" = ["block", "boost", "pin", null]))]
    pub kind: Option<String>,
    /// 目标作品的作品键（与 source + song_id、artist 三选一；新建必填其一）
    #[serde(default)]
    pub work_key: String,
    /// 按音源指定目标作品：音源（如 wy）
    #[serde(default)]
    pub source: String,
    /// 按音源指定目标作品：歌曲 ID
    #[serde(default)]
    pub song_id: String,
    /// 目标歌手名
    #[serde(default)]
    pub artist: String,
    /// 生效场景，空列表为全部（block 恒为全部）
    #[serde(default)]
    pub scenes: Option<Vec<Scene>>,
    /// boost 的倍数 0.1–10
    #[serde(default)]
    #[schemars(range(min = 0.1, max = 10.0))]
    pub weight: Option<f64>,
    /// pin 的位置 1–20
    #[serde(default)]
    #[schemars(range(min = 1, max = 20))]
    pub position: Option<i64>,
    /// 生效开始（ISO 8601，不带时区按北京时间）；空串为不限；修改时不传则不变
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 生效结束；空串为不限；修改时不传则不变
    #[serde(default)]
    pub ends_at: Option<String>,
    /// 是否启用（新建默认启用）
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteRuleParams {
    pub app: AppRef,
    /// 规则 ID（music_rules 结果里的 id）
    #[schemars(range(min = 1))]
    pub rule_id: i64,
}

/// 变体覆盖的推荐参数；不给的沿用应用配置。
#[derive(Debug, Default, Deserialize, Serialize, JsonSchema)]
#[serde(rename_all(serialize = "camelCase"))]
pub struct Overrides {
    /// 通道融合权重
    #[serde(default)]
    pub blend: Option<Blend>,
    /// 探索占比
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 0.5))]
    pub explore_ratio: Option<f64>,
    /// 同一歌手最多几首
    #[serde(default)]
    #[schemars(range(min = 1, max = 10))]
    pub artist_cap: Option<i64>,
    /// 是否用精排
    #[serde(default)]
    pub ranker: Option<bool>,
    /// 是否用实时折入
    #[serde(default)]
    pub fold_in: Option<bool>,
    /// 固定用某次训练成功的模型
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub model_run_id: Option<i64>,
}

/// 一个实验变体。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct Variant {
    /// 变体键 A、B、C……（A 为对照组）
    #[schemars(regex(pattern = r"^[A-Z]$"))]
    pub key: String,
    /// 变体名称
    #[schemars(length(min = 1, max = 40))]
    pub name: String,
    /// 流量百分比；所有变体之和 ≤ 100，剩下的人不进实验
    #[schemars(range(min = 0, max = 100))]
    pub traffic: i64,
    /// 覆盖的推荐参数（对照组一般留空）
    #[serde(default)]
    pub overrides: Overrides,
}

impl Variant {
    fn payload(&self) -> Value {
        json!({"key": self.key, "name": self.name, "traffic": self.traffic, "overrides": payload_of(&self.overrides)})
    }
}

fn check_variants(variants: &[Variant]) -> Result<(), ToolError> {
    let keys: Vec<&str> = variants.iter().map(|variant| variant.key.as_str()).collect();
    if keys.iter().collect::<HashSet<_>>().len() != keys.len() {
        return Err(ToolError::new("变体键重复"));
    }
    if !keys.contains(&"A") {
        return Err(ToolError::new("需要一个键为 A 的对照组"));
    }
    if variants.iter().map(|variant| variant.traffic).sum::<i64>() > 100 {
        return Err(ToolError::new("所有变体的流量之和不能超过 100"));
    }
    Ok(())
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveExperimentParams {
    pub app: AppRef,
    /// 实验 ID：给了修改这个实验（只改给出的字段），留空新建草稿
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub experiment_id: Option<i64>,
    /// 实验名称；新建必填
    #[serde(default)]
    #[schemars(length(min = 1, max = 60))]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: Option<String>,
    /// 参与的推荐场景，至少一个；新建必填
    #[serde(default)]
    #[schemars(length(min = 1))]
    pub scenes: Option<Vec<Scene>>,
    /// 变体（整体替换），至少两个，含对照组 A；新建必填
    #[serde(default)]
    #[schemars(length(min = 2, max = 10))]
    pub variants: Option<Vec<Variant>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExperimentActionParams {
    pub app: AppRef,
    /// 实验 ID（music_experiments 结果里的 id）
    #[schemars(range(min = 1))]
    pub experiment_id: i64,
    /// start 开始分流（同一场景同时只能有一个运行中的实验，冲突回 40900）/ stop 停止 / delete 删除（运行中的不能删，先停止；不可恢复）
    #[schemars(extend("enum" = ["start", "stop", "delete"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExperimentResultsParams {
    pub app: AppRef,
    /// 实验 ID（music_experiments 结果里的 id）
    #[schemars(range(min = 1))]
    pub experiment_id: i64,
    /// 看最近几天，留空为整个实验期
    #[serde(default)]
    #[schemars(range(min = 1, max = 365))]
    pub days: Option<i64>,
}

fn rule_target(work_key: &str, source: &str, song_id: &str, artist: &str) -> Result<Option<Value>, ToolError> {
    let (work_key, source, song_id, artist) = (work_key.trim(), source.trim(), song_id.trim(), artist.trim());
    let given = [!work_key.is_empty(), !source.is_empty() || !song_id.is_empty(), !artist.is_empty()];
    if given.iter().filter(|flag| **flag).count() > 1 {
        return Err(ToolError::new("目标只能给一种：work_key、source + song_id、artist 三选一"));
    }
    if !work_key.is_empty() {
        return Ok(Some(json!({"type": "work", "workKey": work_key})));
    }
    if !source.is_empty() || !song_id.is_empty() {
        if source.is_empty() || song_id.is_empty() {
            return Err(ToolError::new("按音源指定作品时 source 与 song_id 都要给"));
        }
        return Ok(Some(json!({"type": "work", "source": source, "songId": song_id})));
    }
    if !artist.is_empty() {
        return Ok(Some(json!({"type": "artist", "artist": artist})));
    }
    Ok(None)
}

fn existing_target(target: &Map<String, Value>) -> Value {
    if target.get("type").and_then(Value::as_str) == Some("artist") {
        return json!({"type": "artist", "artist": get_or(target, "artist", json!(""))});
    }
    json!({"type": "work", "workKey": get_or(target, "workKey", json!(""))})
}

#[tool_router(router = music_router, vis = "pub(crate)")]
impl AegisServer {
    // ═══════════════════════ 总览、听众与推荐预览 ═══════════════════════

    /// 音乐推荐总览：每日事件与听歌人数 / 分钟 / 完播率 / 跳过率（含上一周期对比）、事件类型、时段、各场景曝光点击播放、
    /// 热门作品与歌手、音源与平台分布、当前发布的模型、按模型版本的点击率、运行中的实验、不感兴趣原因分布、消费积压。
    #[tool(meta = kind::read())]
    async fn music_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }

    /// 听众与个人画像。给 user_id：画像（与客户端同形）+ 实时状态（最近播放、正负反馈、不喜欢的歌手、曝光疲劳）+ 模型里的口味、
    /// 偏好设置、我的不喜欢、所在实验；也可切到事件时间线、风格歌单、听歌报告。不给 user_id：听众排行或全应用事件检索。
    #[tool(meta = kind::read())]
    async fn music_user(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        let Some(user_id) = p.user_id else {
            if p.view == "profile" {
                if ![1, 7, 14, 30, 90, 180, 365].contains(&p.days) {
                    fail!("days 只能是 1 / 7 / 14 / 30 / 90 / 180 / 365");
                }
                return Ok(Reply(
                    USERS
                        .at(path! {"appkey" => p.app})
                        .query(q! {"days" => p.days, "page" => p.page, "pageSize" => p.limit.min(100)})
                        .await?,
                ));
            }
            if p.view == "events" {
                let from = to_ms(&p.from_time, "from_time")?;
                let to = to_ms(&p.to_time, "to_time")?;
                return Ok(Reply(
                    EVENTS
                        .at(path! {"appkey" => p.app})
                        .query(q! {
                            "type" => p.event_type, "q" => p.keyword, "from" => from, "to" => to,
                            "page" => p.page, "pageSize" => p.limit,
                        })
                        .await?,
                ));
            }
            fail!("view={} 需要 user_id", p.view);
        };
        let user = path! {"appkey" => p.app, "userId" => user_id};
        match p.view.as_str() {
            "profile" => {
                if ![7, 30, 90, 365].contains(&p.days) {
                    fail!("画像的 days 只能是 7 / 30 / 90 / 365");
                }
                Ok(Reply(USER.at(user).query(q! {"days" => p.days}).await?))
            }
            "events" => {
                let before = to_ms(&p.before, "before")?;
                Ok(Reply(
                    USER_EVENTS
                        .at(user)
                        .query(q! {"type" => p.event_type, "before" => before, "limit" => p.limit})
                        .await?,
                ))
            }
            "mixes" => Ok(Reply(USER_MIXES.at(user).await?)),
            _ => Ok(Reply(USER_REPORT.at(user).query(q! {"period" => p.period, "offset" => p.offset}).await?)),
        }
    }

    /// 以某个用户的身份预览推荐（不发曝光、不影响线上）：每首的分数、推荐理由与各通道分数拆解（als / itemcf / artist / trending /
    /// explore / foldin / ranker / rule / fatigue / penalty），以及是否冷启动、模型版本、命中的实验与变体。
    #[tool(meta = kind::read())]
    async fn music_preview(&self, Parameters(p): Parameters<PreviewParams>) -> ToolResult {
        let scene = p.scene.as_str();
        if scene == "similar" && (p.source.trim().is_empty() || p.song_id.trim().is_empty()) {
            fail!("scene=similar 需要 source 与 song_id");
        }
        let seeds = p.seeds.clone().unwrap_or_default();
        if scene == "autoplay" {
            if seeds.is_empty() {
                fail!("scene=autoplay 需要 seeds");
            }
            let bad: Vec<&str> = seeds.iter().filter(|seed| !SEED.is_match(seed.trim())).map(String::as_str).collect();
            if !bad.is_empty() {
                fail!("seeds 每项写成「音源:歌曲 ID」，这些不对：{}", bad.join(", "));
            }
        }
        if scene == "mix" && p.mix_id.trim().is_empty() {
            fail!("scene=mix 需要 mix_id");
        }
        if scene == "artist" && p.artist.trim().is_empty() {
            fail!("scene=artist 需要 artist");
        }
        let only = |wanted: &str, text: &str| if scene == wanted { text.trim().to_owned() } else { String::new() };
        let joined = if scene == "autoplay" {
            seeds.iter().map(|seed| seed.trim()).collect::<Vec<_>>().join(",")
        } else {
            String::new()
        };
        Ok(Reply(
            USER_PREVIEW
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .query(q! {
                    "scene" => p.scene, "limit" => p.limit,
                    "source" => only("similar", &p.source), "songId" => only("similar", &p.song_id),
                    "seeds" => joined,
                    "mixId" => only("mix", &p.mix_id), "artist" => only("artist", &p.artist),
                })
                .await?,
        ))
    }

    /// 清除一个用户在本应用的全部听歌数据：事件与曝光、实时状态、模型里的向量与画像（下次训练前就不再使用），不可恢复。
    /// 执行前先向用户复述要清除的是哪个应用的哪个用户并取得确认。
    #[tool(meta = kind::destructive())]
    async fn music_forget_user(&self, Parameters(p): Parameters<ForgetUserParams>) -> ToolResult {
        Ok(Reply(USER_FORGET.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    // ═══════════════════════ 作品、歌手与搜索 ═══════════════════════

    /// 作品排行：播放、听众、分钟、完播率、跳过率、收藏。作品以 workKey 区分（同一首歌的各音源版本合并）。
    #[tool(meta = kind::read())]
    async fn music_tracks(&self, Parameters(p): Parameters<TracksParams>) -> ToolResult {
        Ok(Reply(
            TRACKS
                .at(path! {"appkey" => p.app})
                .query(
                    q! {"days" => p.days, "q" => p.keyword, "sort" => p.sort, "page" => p.page, "pageSize" => p.limit},
                )
                .await?,
        ))
    }

    /// 作品详情：各音源版本、统计（含不感兴趣人数）、每日播放走势、相似作品（ItemCF 邻居与 ALS 近邻）。
    #[tool(meta = kind::read())]
    async fn music_track(&self, Parameters(p): Parameters<TrackParams>) -> ToolResult {
        Ok(Reply(
            TRACK.at(path! {"appkey" => p.app, "workKey" => p.work_key.trim()}).query(q! {"days" => p.days}).await?,
        ))
    }

    /// 歌手排行（播放、听众、分钟、作品数、完播率、跳过率、收藏），或一位歌手的详情（统计、听众走势、代表作、模型里的相似歌手、
    /// 不喜欢这位歌手的人数）。
    #[tool(meta = kind::read())]
    async fn music_artists(&self, Parameters(p): Parameters<ArtistsParams>) -> ToolResult {
        if let Some(name) = non_empty(&p.name) {
            return Ok(Reply(ARTIST.at(path! {"appkey" => p.app, "name" => name}).query(q! {"days" => p.days}).await?));
        }
        Ok(Reply(
            ARTISTS
                .at(path! {"appkey" => p.app})
                .query(q! {"days" => p.days, "q" => p.keyword, "page" => p.page, "pageSize" => p.limit})
                .await?,
        ))
    }

    /// 搜索分析：搜索次数与人数、搜索后点击率、热门搜索词、搜了没点的词（曲库或排序可能有问题）、每日走势。
    #[tool(meta = kind::read())]
    async fn music_search_stats(&self, Parameters(p): Parameters<SearchStatsParams>) -> ToolResult {
        Ok(Reply(SEARCH.at(path! {"appkey" => p.app}).query(q! {"days" => p.days, "limit" => p.limit}).await?))
    }

    // ═══════════════════════ 模型 ═══════════════════════

    /// 训练记录列表（状态、触发方式、指标、规模、耗时、是否当前发布），或一次训练的详情（训练时的配置快照、指标对比热度基线、
    /// 精排 ranker 的样本 / AUC / 特征权重、各阶段耗时、日志）。
    #[tool(meta = kind::read())]
    async fn music_models(&self, Parameters(p): Parameters<ModelsParams>) -> ToolResult {
        if let Some(run_id) = p.run_id {
            return Ok(Reply(MODEL.at(path! {"appkey" => p.app, "runId" => run_id}).await?));
        }
        Ok(Reply(MODELS.at(path! {"appkey" => p.app}).query(q! {"page" => p.page, "pageSize" => p.limit}).await?))
    }

    /// 立即训练一次模型（进队列，同一应用同时只训练一个）。返回这条训练记录；autoPublish 打开且指标达标时训练完自动发布。
    /// 训练占用音乐服务算力，执行前先向用户复述并取得确认。
    #[tool(meta = kind::write())]
    async fn music_train(&self, Parameters(p): Parameters<TrainParams>) -> ToolResult {
        Ok(Reply(TRAIN.at(path! {"appkey" => p.app}).body(body! {"note" => non_empty(&p.note)}).await?))
    }

    /// 发布一次训练成功的模型（回滚也用它：发布旧版本即可），立即影响本应用全部用户的推荐。只能发布训练成功且模型文件仍保留的版本（否则 40900）。
    /// 执行前先用 music_models 核对指标，向用户复述要发布的版本并取得确认。
    #[tool(meta = kind::write_idempotent())]
    async fn music_publish(&self, Parameters(p): Parameters<PublishParams>) -> ToolResult {
        Ok(Reply(PUBLISH.at(path! {"appkey" => p.app, "runId" => p.run_id}).await?))
    }

    // ═══════════════════════ 应用配置 ═══════════════════════

    /// 音乐推荐的应用配置：开关（推荐 / 采集）、打分权重、训练窗口与半衰期、ALS / ItemCF / 精排参数、通道融合权重、多样性、
    /// 实时折入、曝光疲劳、暂不推荐天数、每周雷达 / 风格歌单 / 智能续播、定时训练与自动发布门槛。
    #[tool(meta = kind::read())]
    async fn music_config(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CONFIG.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改音乐推荐的应用配置，立即影响本应用全部用户的推荐（训练参数下次训练生效）。只传要改的字段：工具先读现有配置再合并保存
    /// （嵌套对象按字段合并），越界由后端回 40000 并说明哪一项。执行前先向用户复述改动（旧值 → 新值）并取得确认。
    #[tool(meta = kind::write_idempotent())]
    async fn music_update_config(&self, Parameters(p): Parameters<UpdateConfigParams>) -> ToolResult {
        let mut current = match CONFIG.at(path! {"appkey" => p.app}).await? {
            Value::Object(map) => map,
            _ => Map::new(),
        };
        current.retain(|key, _| !READONLY_CONFIG.contains(&key.as_str()));
        let mut patch = match body! {
            "enabled" => p.enabled, "collectEnabled" => p.collect_enabled, "windowDays" => p.window_days,
            "halfLifeDays" => p.half_life_days, "minItemUsers" => p.min_item_users, "artistCap" => p.artist_cap,
            "recentExcludeDays" => p.recent_exclude_days, "exploreRatio" => p.explore_ratio,
            "schedule" => p.schedule.as_deref().map(str::trim), "autoPublish" => p.auto_publish, "minLift" => p.min_lift,
            "foldIn" => p.fold_in, "suppressDays" => p.suppress_days,
        } {
            Value::Object(map) => map,
            _ => Map::new(),
        };
        let nested: [(&str, Option<Map<String, Value>>); 9] = [
            ("weights", p.weights.as_ref().map(payload_of)),
            ("als", p.als.as_ref().map(payload_of)),
            ("itemcf", p.itemcf.as_ref().map(payload_of)),
            ("blend", p.blend.as_ref().map(payload_of)),
            ("ranker", p.ranker.as_ref().map(payload_of)),
            ("fatigue", p.fatigue.as_ref().map(payload_of)),
            ("discover", p.discover.as_ref().map(payload_of)),
            ("mixes", p.mixes.as_ref().map(payload_of)),
            ("autoplay", p.autoplay.as_ref().map(payload_of)),
        ];
        for (key, fields) in nested {
            let Some(fields) = fields.filter(|fields| !fields.is_empty()) else { continue };
            let mut merged = match current.get(key) {
                Some(Value::Object(map)) => map.clone(),
                _ => Map::new(),
            };
            merged.extend(fields);
            patch.insert(key.to_owned(), Value::Object(merged));
        }
        if patch.is_empty() {
            fail!("没有要修改的字段");
        }
        current.extend(patch);
        Ok(Reply(CONFIG_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(current)).await?))
    }

    // ═══════════════════════ 干预规则 ═══════════════════════

    /// 运营干预规则列表：block 屏蔽 / boost 加权 / pin 置顶，目标（作品或歌手）、生效场景、权重或位置、生效时间段、启停、
    /// 近 7 天影响的曝光与点击。
    #[tool(meta = kind::read())]
    async fn music_rules(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(RULES.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建或修改一条运营干预规则，全应用立即生效（影响所有人的推荐）。修改时工具先读出原规则再合并，只改给出的字段。
    /// 执行前先向用户复述规则内容（类型、目标、场景、权重 / 位置、时间段）并取得确认。
    #[tool(meta = kind::write())]
    async fn music_save_rule(&self, Parameters(p): Parameters<SaveRuleParams>) -> ToolResult {
        let target = rule_target(&p.work_key, &p.source, &p.song_id, &p.artist)?;
        let starts = match &p.starts_at {
            Some(text) => to_ms(text, "starts_at")?,
            None => None,
        };
        let ends = match &p.ends_at {
            Some(text) => to_ms(text, "ends_at")?,
            None => None,
        };
        let Some(rule_id) = p.rule_id else {
            let (Some(kind), Some(target)) = (p.kind.as_deref(), target) else {
                fail!("新建规则时 kind 与目标（work_key / source + song_id / artist）必填");
            };
            if kind == "boost" && p.weight.is_none() {
                fail!("boost 规则需要 weight");
            }
            if kind == "pin" && p.position.is_none() {
                fail!("pin 规则需要 position");
            }
            let scenes = if kind == "block" { Vec::new() } else { p.scenes.clone().unwrap_or_default() };
            let weight = if kind == "boost" { to_json(p.weight) } else { json!(1) };
            let position = if kind == "pin" { to_json(p.position) } else { json!(0) };
            let rule = json!({
                "kind": kind, "target": target, "scenes": scenes, "weight": weight, "position": position,
                "startsAt": starts, "endsAt": ends, "enabled": p.enabled.unwrap_or(true),
                "note": p.note.clone().unwrap_or_default(),
            });
            return Ok(Reply(RULE_CREATE.at(path! {"appkey" => p.app}).body(rule).await?));
        };
        let old = find(RULES, &p.app, rule_id, "规则", "music_rules").await?;
        let old_target = match old.get("target") {
            Some(Value::Object(map)) => map.clone(),
            _ => Map::new(),
        };
        let field = |key: &str| old.get(key).cloned().unwrap_or(Value::Null);
        let mut rule = Map::new();
        rule.insert("kind".into(), field("kind"));
        rule.insert("target".into(), existing_target(&old_target));
        rule.insert("scenes".into(), get_or(&old, "scenes", json!([])));
        rule.insert("weight".into(), field("weight"));
        rule.insert("position".into(), field("position"));
        rule.insert("startsAt".into(), field("startsAt"));
        rule.insert("endsAt".into(), field("endsAt"));
        rule.insert("enabled".into(), field("enabled"));
        rule.insert("note".into(), get_or(&old, "note", json!("")));
        if let Value::Object(patch) = body! {
            "kind" => p.kind, "target" => target, "scenes" => p.scenes, "weight" => p.weight,
            "position" => p.position, "enabled" => p.enabled, "note" => p.note,
        } {
            rule.extend(patch);
        }
        if p.starts_at.is_some() {
            rule.insert("startsAt".into(), to_json(starts));
        }
        if p.ends_at.is_some() {
            rule.insert("endsAt".into(), to_json(ends));
        }
        if rule.get("kind").and_then(Value::as_str) == Some("block") {
            rule.insert("scenes".into(), json!([]));
        }
        Ok(Reply(RULE_UPDATE.at(path! {"appkey" => p.app, "id" => rule_id}).body(Value::Object(rule)).await?))
    }

    /// 删除一条运营干预规则，立即不再生效，不可恢复（只想暂停用 music_save_rule 设 enabled=false）。执行前先向用户复述并取得确认。
    #[tool(meta = kind::destructive())]
    async fn music_delete_rule(&self, Parameters(p): Parameters<DeleteRuleParams>) -> ToolResult {
        Ok(Reply(RULE_DELETE.at(path! {"appkey" => p.app, "id" => p.rule_id}).await?))
    }

    // ═══════════════════════ A/B 实验 ═══════════════════════

    /// A/B 实验列表：名称、场景、状态（draft 草稿 / running 运行中 / stopped 已停止）、各变体流量与覆盖参数、开始与停止时间。
    #[tool(meta = kind::read())]
    async fn music_experiments(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(EXPERIMENTS.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建（草稿）或修改一个 A/B 实验。用户按「实验 ID:用户 ID」哈希分到 0–99 的桶，命中的变体覆盖本次推荐参数。
    /// 新建只是草稿，music_experiment_action start 才开始分流；修改运行中的实验会立刻改变线上分流，执行前先向用户复述改动并取得确认。
    #[tool(meta = kind::write())]
    async fn music_save_experiment(&self, Parameters(p): Parameters<SaveExperimentParams>) -> ToolResult {
        if let Some(variants) = &p.variants {
            check_variants(variants)?;
        }
        let variants = p.variants.as_ref().map(|variants| variants.iter().map(Variant::payload).collect::<Vec<_>>());
        let Some(experiment_id) = p.experiment_id else {
            let name = p.name.as_deref().unwrap_or_default();
            let scenes = p.scenes.clone().unwrap_or_default();
            let Some(variants) = variants.filter(|_| !name.is_empty() && !scenes.is_empty()) else {
                fail!("新建实验时 name、scenes、variants 必填");
            };
            return Ok(Reply(
                EXPERIMENT_CREATE
                    .at(path! {"appkey" => p.app})
                    .body(json!({
                        "name": name, "description": p.description.clone().unwrap_or_default(),
                        "scenes": scenes, "variants": variants,
                    }))
                    .await?,
            ));
        };
        let old = find(EXPERIMENTS, &p.app, experiment_id, "实验", "music_experiments").await?;
        let mut data = Map::new();
        data.insert("name".into(), get_or(&old, "name", json!("")));
        data.insert("description".into(), get_or(&old, "description", json!("")));
        data.insert("scenes".into(), get_or(&old, "scenes", json!([])));
        data.insert("variants".into(), get_or(&old, "variants", json!([])));
        if let Value::Object(patch) = body! {
            "name" => p.name, "description" => p.description, "scenes" => p.scenes, "variants" => variants,
        } {
            data.extend(patch);
        }
        Ok(Reply(
            EXPERIMENT_UPDATE.at(path! {"appkey" => p.app, "id" => experiment_id}).body(Value::Object(data)).await?,
        ))
    }

    /// 开始、停止或删除一个 A/B 实验。开始与停止立即改变线上用户拿到的推荐，删除不可恢复；执行前先向用户复述实验与动作并取得确认。
    #[tool(meta = kind::destructive())]
    async fn music_experiment_action(&self, Parameters(p): Parameters<ExperimentActionParams>) -> ToolResult {
        let target = path! {"appkey" => p.app, "id" => p.experiment_id};
        let route = match p.action.as_str() {
            "start" => EXPERIMENT_START,
            "stop" => EXPERIMENT_STOP,
            _ => EXPERIMENT_DELETE,
        };
        Ok(Reply(route.at(target).await?))
    }

    /// A/B 实验效果：各变体的用户数、请求、曝光、点击、播放、完播、人均分钟，点击率与播放率相对对照组 A 的提升和显著性（两比例 z 检验 p 值），
    /// 以及每日走势。p < 0.05 才算显著。
    #[tool(meta = kind::read())]
    async fn music_experiment_results(&self, Parameters(p): Parameters<ExperimentResultsParams>) -> ToolResult {
        Ok(Reply(
            EXPERIMENT_RESULTS
                .at(path! {"appkey" => p.app, "id" => p.experiment_id})
                .query(q! {"days" => p.days})
                .await?,
        ))
    }
}
