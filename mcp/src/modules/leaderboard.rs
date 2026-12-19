//! 排行榜：设置与目录、实时 / 往期榜单、移出名单、周期结算与快照、奖励重试、概览统计。

use std::collections::BTreeMap;
use std::sync::LazyLock;

use regex::Regex;
use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use super::invite::Reward;
use crate::server::AegisServer;
use crate::toolkit::{AppRef, Page, Reply, ToolError, ToolResult, UserId, kind};
use crate::{body, path, q, routes};

routes! {
    SETTINGS = GET "/api/admin/apps/:appkey/leaderboard/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/leaderboard/settings";
    BOARD = GET "/api/admin/apps/:appkey/leaderboard/boards/:key";
    EXCLUSIONS = GET "/api/admin/apps/:appkey/leaderboard/exclusions";
    EXCLUSIONS_ADD = POST "/api/admin/apps/:appkey/leaderboard/exclusions";
    EXCLUSION_REMOVE = DELETE "/api/admin/apps/:appkey/leaderboard/exclusions/:userId";
    SNAPSHOTS = GET "/api/admin/apps/:appkey/leaderboard/snapshots";
    SNAPSHOT_ENTRIES = GET "/api/admin/apps/:appkey/leaderboard/snapshots/:snapshotId/entries";
    SNAPSHOT_RETRY = POST "/api/admin/apps/:appkey/leaderboard/snapshots/:snapshotId/retry";
    SETTLE = POST "/api/admin/apps/:appkey/leaderboard/settle";
    STATS = GET "/api/admin/apps/:appkey/leaderboard/stats";
}

const PERIOD_DOC: &str = "期号：日 2026-10-19、周 2026-W43（ISO 周）、月 2026-10";

const SETTINGS_FIELDS: [&str; 8] =
    ["enabled", "boards", "topLimit", "minValue", "identity", "allowAnonymous", "countAdminAdjust", "rewards"];

static DAILY: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\d{4}-\d{2}-\d{2}$").expect("期号正则"));
static WEEKLY: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\d{4}-W\d{2}$").expect("期号正则"));
static MONTHLY: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\d{4}-\d{2}$").expect("期号正则"));

/// 按榜单核对期号格式，返回去掉首尾空白的期号。
fn check_period(board: &str, period_key: &str) -> Result<String, ToolError> {
    let period_key = period_key.trim();
    let pattern = match board {
        "points_daily" => Some(&*DAILY),
        "points_weekly" => Some(&*WEEKLY),
        "points_monthly" => Some(&*MONTHLY),
        _ => None,
    };
    if let Some(pattern) = pattern
        && !pattern.is_match(period_key)
    {
        return Err(ToolError::new(format!("{board} 的期号格式不对（{PERIOD_DOC}）")));
    }
    Ok(period_key.to_owned())
}

fn default_limit() -> i64 {
    20
}

/// 一个榜单的开关；列表顺序即客户端标签顺序。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct BoardSetting {
    /// 榜单：points_total 积分总榜 / points_daily 日榜 / points_weekly 周榜 / points_monthly 月榜 / experience 经验榜 / level 等级榜
    #[schemars(extend("enum" = ["points_total", "points_daily", "points_weekly", "points_monthly", "experience", "level"]))]
    pub key: String,
    /// 是否开启
    pub enabled: bool,
}

/// 一档名次奖励。
#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct Tier {
    /// 起始名次（含）
    #[schemars(range(min = 1))]
    pub rank_from: i64,
    /// 结束名次（含）
    #[schemars(range(min = 1))]
    pub rank_to: i64,
    /// 这一档每人的奖励
    #[schemars(length(min = 1))]
    pub rewards: Vec<Reward>,
}

impl Tier {
    fn payload(&self) -> Value {
        json!({"rankFrom": self.rank_from, "rankTo": self.rank_to, "rewards": self.rewards.iter().map(Reward::payload).collect::<Vec<_>>()})
    }
}

/// 一个周期榜的结算奖励。
#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct BoardRewards {
    /// 是否发放
    pub enabled: bool,
    /// 名次档位（不能重叠、不能超过 top_limit）
    #[serde(default)]
    pub tiers: Vec<Tier>,
}

impl BoardRewards {
    fn payload(&self) -> Value {
        json!({"enabled": self.enabled, "tiers": self.tiers.iter().map(Tier::payload).collect::<Vec<_>>()})
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct UpdateSettingsParams {
    pub app: AppRef,
    /// 开启 / 关闭排行榜
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 各榜开关，顺序即标签顺序（缺的榜补在末尾并关闭；整体替换）
    #[serde(default)]
    pub boards: Option<Vec<BoardSetting>>,
    /// 上榜人数（10-500，0 取 100）
    #[serde(default)]
    #[schemars(range(min = 0, max = 500))]
    pub top_limit: Option<i64>,
    /// 上榜最低值
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000_000))]
    pub min_value: Option<i64>,
    /// 展示身份：nickname 昵称 / masked 脱敏账号
    #[serde(default)]
    #[schemars(extend("enum" = ["nickname", "masked", null]))]
    pub identity: Option<String>,
    /// 是否允许用户匿名上榜
    #[serde(default)]
    pub allow_anonymous: Option<bool>,
    /// 管理员调整的积分是否计入周期榜
    #[serde(default)]
    pub count_admin_adjust: Option<bool>,
    /// 周期榜的结算奖励，键为榜单 key（只有日 / 周 / 月榜能配）；给出的榜整体替换，未给的保持
    #[serde(default)]
    #[schemars(extend("propertyNames" = {"enum": ["points_daily", "points_weekly", "points_monthly"]}))]
    pub rewards: Option<BTreeMap<String, BoardRewards>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BoardParams {
    pub app: AppRef,
    /// 榜单：points_total 积分总榜 / points_daily 日榜 / points_weekly 周榜 / points_monthly 月榜 / experience 经验榜 / level 等级榜
    #[schemars(extend("enum" = ["points_total", "points_daily", "points_weekly", "points_monthly", "experience", "level"]))]
    pub key: String,
    /// 看某一期（期号：日 2026-10-19、周 2026-W43（ISO 周）、月 2026-10）：已结算取快照，未结算按该周期实时算；留空为当前期实时榜
    #[serde(default)]
    pub period_key: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExclusionsParams {
    pub app: AppRef,
    /// 按账号 / 昵称 / 原因搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExcludeParams {
    pub app: AppRef,
    /// 要移出的用户 ID（管理端主键），1-100 个
    #[schemars(length(min = 1, max = 100), inner(range(min = 1)))]
    pub user_ids: Vec<i64>,
    /// 原因（如 刷分、测试号）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct IncludeParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SnapshotsParams {
    pub app: AppRef,
    /// 只看某个周期榜，空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "points_daily", "points_weekly", "points_monthly"]))]
    pub board: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SnapshotEntriesParams {
    pub app: AppRef,
    /// 快照 ID（leaderboard_snapshots 结果里的 id）
    #[schemars(range(min = 1))]
    pub snapshot_id: i64,
    /// 奖励状态：none 无奖励 / pending 待发 / granted 已发 / failed 失败 / skipped 跳过（被移出或已注销）；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "none", "pending", "granted", "failed", "skipped"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SnapshotParams {
    pub app: AppRef,
    /// 快照 ID（leaderboard_snapshots 结果里的 id）
    #[schemars(range(min = 1))]
    pub snapshot_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SettleParams {
    pub app: AppRef,
    /// 要结算的周期榜
    #[schemars(extend("enum" = ["points_daily", "points_weekly", "points_monthly"]))]
    pub board: String,
    /// 期号：日 2026-10-19、周 2026-W43（ISO 周）、月 2026-10
    #[schemars(length(min = 1))]
    pub period_key: String,
}

#[tool_router(router = leaderboard_router, vis = "pub(crate)")]
impl AegisServer {
    /// 排行榜设置与目录：开关、各榜开关与顺序、上榜人数、最低值、展示身份、匿名、是否计入管理员调整、周期榜奖励档位；
    /// 另含榜单目录、可发奖励目录、积分分类计入规则与各项上限。
    #[tool(meta = kind::read())]
    async fn leaderboard_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改排行榜设置，立即生效（缓存键含这些设置）。只传要改的字段，后端整体覆盖，这里先读后合并。
    /// 奖励按结算那一刻的设置快照，已结算的周期不受影响。
    #[tool(meta = kind::write())]
    async fn leaderboard_update_settings(&self, Parameters(p): Parameters<UpdateSettingsParams>) -> ToolResult {
        let data = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let current = match data.get("settings") {
            Some(settings @ Value::Object(_)) => settings,
            _ => &data,
        };
        let mut merged = Map::new();
        for key in SETTINGS_FIELDS {
            if let Some(value) = current.get(key).filter(|value| !value.is_null()) {
                merged.insert(key.to_owned(), value.clone());
            }
        }
        let boards: Option<Vec<Value>> = p
            .boards
            .as_ref()
            .map(|items| items.iter().map(|item| json!({"key": item.key, "enabled": item.enabled})).collect());
        if let Value::Object(patch) = body! {
            "enabled" => p.enabled, "boards" => boards, "topLimit" => p.top_limit, "minValue" => p.min_value,
            "identity" => p.identity, "allowAnonymous" => p.allow_anonymous, "countAdminAdjust" => p.count_admin_adjust,
        } {
            merged.extend(patch);
        }
        if let Some(rewards) = &p.rewards {
            let mut combined = merged.get("rewards").and_then(Value::as_object).cloned().unwrap_or_default();
            for (key, value) in rewards {
                combined.insert(key.clone(), value.payload());
            }
            merged.insert("rewards".into(), Value::Object(combined));
        }
        merged.entry("enabled").or_insert(Value::Bool(false));
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }

    /// 管理端榜单：真实账号、取值、名次（被移出的人也列出、名次为空）、匿名偏好、最后获得积分时刻。
    #[tool(meta = kind::read())]
    async fn leaderboard_board(&self, Parameters(p): Parameters<BoardParams>) -> ToolResult {
        let period_key = if p.period_key.is_empty() { String::new() } else { check_period(&p.key, &p.period_key)? };
        Ok(Reply(
            BOARD
                .at(path! {"appkey" => p.app, "key" => p.key})
                .query(q! {"periodKey" => period_key, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 移出名单（被管理员移出所有榜单的用户、原因、操作人）。
    #[tool(meta = kind::read())]
    async fn leaderboard_exclusions(&self, Parameters(p): Parameters<ExclusionsParams>) -> ToolResult {
        Ok(Reply(
            EXCLUSIONS
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 把用户移出所有排行榜（含未结算的周期，已结算的快照不改写）。可用 leaderboard_include 放回。返回 added 与不存在的 missing。
    #[tool(meta = kind::write())]
    async fn leaderboard_exclude(&self, Parameters(p): Parameters<ExcludeParams>) -> ToolResult {
        Ok(Reply(
            EXCLUSIONS_ADD
                .at(path! {"appkey" => p.app})
                .body(json!({"userIds": p.user_ids, "reason": p.reason}))
                .await?,
        ))
    }

    /// 把一个用户从移出名单里放回，重新参与排名。不在名单里时返回 40454。
    #[tool(meta = kind::write())]
    async fn leaderboard_include(&self, Parameters(p): Parameters<IncludeParams>) -> ToolResult {
        Ok(Reply(EXCLUSION_REMOVE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 往期结算快照列表（期号、参与人数、结算人与时间、奖励发放统计）。
    #[tool(meta = kind::read())]
    async fn leaderboard_snapshots(&self, Parameters(p): Parameters<SnapshotsParams>) -> ToolResult {
        Ok(Reply(
            SNAPSHOTS
                .at(path! {"appkey" => p.app})
                .query(q! {"board" => p.board, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一期快照的名次条目（结算时冻结的名次、取值、展示名、应发奖励与发放结果 / 失败原因）。
    #[tool(meta = kind::read())]
    async fn leaderboard_snapshot_entries(&self, Parameters(p): Parameters<SnapshotEntriesParams>) -> ToolResult {
        Ok(Reply(
            SNAPSHOT_ENTRIES
                .at(path! {"appkey" => p.app, "snapshotId" => p.snapshot_id})
                .query(q! {"status" => p.status, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 把一期快照里发放失败（failed）的奖励全部置回待发放，由结算循环重新发放（幂等键保证不重复发）。返回重新排队的条数。
    #[tool(meta = kind::write())]
    async fn leaderboard_retry_snapshot(&self, Parameters(p): Parameters<SnapshotParams>) -> ToolResult {
        Ok(Reply(SNAPSHOT_RETRY.at(path! {"appkey" => p.app, "snapshotId" => p.snapshot_id}).await?))
    }

    /// 手动结算一个已结束的周期：生成快照并按档位发奖励（幂等：已结算过直接返回原快照，created=false）。
    /// 周期未结束返回 40922。结算会真实发奖且不可撤销，执行前先用 leaderboard_board 带 period_key 预览名次并向用户确认。
    #[tool(meta = kind::destructive())]
    async fn leaderboard_settle(&self, Parameters(p): Parameters<SettleParams>) -> ToolResult {
        let period_key = check_period(&p.board, &p.period_key)?;
        Ok(Reply(SETTLE.at(path! {"appkey" => p.app}).body(json!({"board": p.board, "periodKey": period_key})).await?))
    }

    /// 排行榜概览：各榜参与人数、本期前 3、最近一次结算时间、移出人数、待发与失败的奖励数。
    #[tool(meta = kind::read())]
    async fn leaderboard_stats(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).await?))
    }
}
