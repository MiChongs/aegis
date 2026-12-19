//! 积分与经验：用户积分 / 经验概况与流水、调整积分、调整经验（可扣减）、批量调整、冲正、应用积分统计。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;

use crate::server::AegisServer;
use crate::toolkit::{
    AppRef, IsoTime, Page, Reply, RequestId, ToolError, ToolResult, UserId, app_id_of, kind, non_empty,
};
use crate::{body, fail, path, q, routes};

routes! {
    SUMMARY = GET "/api/admin/apps/:appkey/users/:userId/points/:kind/summary";
    LEDGER = GET "/api/admin/apps/:appkey/users/:userId/points/:kind/transactions";
    REVERSE_INTEGRAL = POST "/api/admin/apps/:appkey/users/:userId/points/integral/transactions/:transactionNo/reverse";
    REVERSE_EXPERIENCE = POST "/api/admin/apps/:appkey/users/:userId/points/experience/transactions/:transactionNo/reverse";
    ADJUST_INTEGRAL = POST "/api/app/points/adjust-integral";
    ADJUST_EXPERIENCE = POST "/api/app/points/adjust-experience";
    BATCH_ADJUST = POST "/api/app/points/batch-adjust";
    STATS = POST "/api/app/points/stats";
}

// 与后端 internal/domain/points 的边界一致，提前拦下必然失败的请求。
const MAX_ADJUST_AMOUNT: i64 = 100_000_000;

fn default_integral() -> String {
    "integral".to_owned()
}

fn default_keep() -> String {
    "keep".to_owned()
}

fn default_add() -> String {
    "add".to_owned()
}

fn default_days() -> i64 {
    30
}

/// 幂等键：留空为不带；否则必须是 8-64 位的字母、数字、连字符或下划线。
fn request_id(value: &str) -> Result<Option<String>, ToolError> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(None);
    }
    let valid = (8..=64).contains(&value.len())
        && value.bytes().all(|byte| byte.is_ascii_alphanumeric() || byte == b'_' || byte == b'-');
    if !valid {
        return Err(ToolError::new("request_id 只能是 8-64 位的字母、数字、连字符或下划线（UUID 即可）"));
    }
    Ok(Some(value.to_owned()))
}

fn check_amount(amount: i64, positive: bool) -> Result<(), ToolError> {
    if amount == 0 {
        return Err(ToolError::new("调整数量不能为 0"));
    }
    if positive && amount < 0 {
        return Err(ToolError::new("数量必须大于 0"));
    }
    if amount.unsigned_abs() > MAX_ADJUST_AMOUNT as u64 {
        return Err(ToolError::new("单次调整数量的绝对值不能超过 100,000,000"));
    }
    Ok(())
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SummaryParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// integral 为积分，experience 为经验
    #[serde(default = "default_integral")]
    #[schemars(extend("enum" = ["integral", "experience"]))]
    pub kind: String,
    /// 每日走势统计窗口（天），0 只要汇总
    #[serde(default = "default_days")]
    #[schemars(range(min = 0, max = 180))]
    pub days: i64,
    /// 切日时区（IANA，如 Asia/Shanghai），留空用服务器默认时区
    #[serde(default)]
    pub tz: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TransactionsParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// integral 为积分，experience 为经验
    #[serde(default = "default_integral")]
    #[schemars(extend("enum" = ["integral", "experience"]))]
    pub kind: String,
    /// in 收入 / out 支出，空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "in", "out"]))]
    pub direction: String,
    /// 流水分类（如 signin、admin_adjust、points_store、invite、card_key），留空不限
    #[serde(default)]
    pub category: String,
    /// 按流水号 / 标题 / 备注搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub from_time: IsoTime,
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    /// 每页条数，最多 100
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

fn default_limit() -> i64 {
    20
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AdjustIntegralParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 调整数量：正数增加、负数扣减；绝对值不超过 1 亿
    pub amount: i64,
    /// 调整原因（记入流水，用户可见），最多 200 字；留空由后端写默认文案
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
    #[serde(default)]
    pub request_id: RequestId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddExperienceParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 增加的经验值（经验只增不减）
    #[schemars(range(min = 1, max = 100_000_000))]
    pub amount: i64,
    /// 调整原因（记入流水，用户可见），最多 200 字；留空由后端写默认文案
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
    #[serde(default)]
    pub request_id: RequestId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AdjustExperienceParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 调整数量：正数增加、负数扣减；绝对值不超过 1 亿
    pub amount: i64,
    /// 扣减经验时的等级处理：keep 保留现有等级只扣经验；recalc 按扣减后的经验重新判定，可能降级（不低于锁定的保底，封顶照旧）。已发的等级奖励都不收回
    #[serde(default = "default_keep")]
    #[schemars(extend("enum" = ["keep", "recalc"]))]
    pub level_mode: String,
    /// 调整原因（记入流水，用户可见），最多 200 字；留空由后端写默认文案
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
    #[serde(default)]
    pub request_id: RequestId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchAdjustParams {
    pub app: AppRef,
    /// 用户 ID 列表（管理端主键），最多 1000 个，重复的自动去重
    #[schemars(length(min = 1, max = 1000), extend("items" = {"type": "integer", "minimum": 1}))]
    pub user_ids: Vec<i64>,
    /// 每人调整的数量（正数），方向由 operation 决定
    #[schemars(range(min = 1, max = 100_000_000))]
    pub amount: i64,
    /// add 增加 / consume 扣减
    #[serde(default = "default_add")]
    #[schemars(extend("enum" = ["add", "consume"]))]
    pub operation: String,
    /// integral 为积分，experience 为经验
    #[serde(default = "default_integral")]
    #[schemars(extend("enum" = ["integral", "experience"]))]
    pub kind: String,
    /// 扣减经验时的等级处理：keep 保留现有等级只扣经验；recalc 按扣减后的经验重新判定，可能降级（不低于锁定的保底，封顶照旧）。已发的等级奖励都不收回
    #[serde(default = "default_keep")]
    #[schemars(extend("enum" = ["keep", "recalc"]))]
    pub level_mode: String,
    /// 调整原因（记入流水，用户可见），最多 200 字；留空由后端写默认文案
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
    #[serde(default)]
    pub request_id: RequestId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReverseParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 要冲正的流水号（points_transactions 里的 transactionNo）
    #[schemars(length(min = 1))]
    pub transaction_no: String,
    /// integral 为积分，experience 为经验
    #[serde(default = "default_integral")]
    #[schemars(extend("enum" = ["integral", "experience"]))]
    pub kind: String,
    /// 扣减经验时的等级处理：keep 保留现有等级只扣经验；recalc 按扣减后的经验重新判定，可能降级（不低于锁定的保底，封顶照旧）。已发的等级奖励都不收回
    #[serde(default = "default_keep")]
    #[schemars(extend("enum" = ["keep", "recalc"]))]
    pub level_mode: String,
    /// 冲正原因，留空写「冲正 <流水号>」
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 统计最近 N 天（含今天）
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 365))]
    pub days: i64,
}

#[tool_router(router = points_router, vis = "pub(crate)")]
impl AegisServer {
    /// 某用户的积分或经验概况：当前余额、累计收支（含管理员调整部分）、分类聚合与每日走势。需要 app:user:read。
    #[tool(meta = kind::read())]
    async fn points_summary(&self, Parameters(p): Parameters<SummaryParams>) -> ToolResult {
        Ok(Reply(
            SUMMARY
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "kind" => p.kind})
                .query(q! {"days" => (p.days != 0).then_some(p.days), "tz" => p.tz})
                .await?,
        ))
    }

    /// 某用户的积分或经验流水，可按方向、分类、关键词与时间区间（RFC 3339，左闭右开）筛选。需要 app:user:read。
    #[tool(meta = kind::read())]
    async fn points_transactions(&self, Parameters(p): Parameters<TransactionsParams>) -> ToolResult {
        Ok(Reply(
            LEDGER
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "kind" => p.kind})
                .query(q! {
                    "direction" => p.direction, "category" => p.category, "keyword" => p.keyword,
                    "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 给单个用户增加或扣减积分（立即生效，写入积分流水与审计）。
    ///
    /// 扣减会让余额变少且余额不足时整笔拒绝；误操作可用 points_reverse 冲正这一笔。
    /// 执行前先向用户确认用户、数量与方向。建议带 request_id，重试时不会重复入账（重放返回首次结果）。需要 points:write。
    #[tool(meta = kind::destructive())]
    async fn points_adjust_integral(&self, Parameters(p): Parameters<AdjustIntegralParams>) -> ToolResult {
        check_amount(p.amount, false)?;
        let appid = app_id_of(&p.app).await?;
        let request_id = request_id(&p.request_id)?;
        Ok(Reply(
            ADJUST_INTEGRAL
                .call()
                .body(body! {
                    "appid" => appid, "user_id" => p.user_id, "amount" => p.amount,
                    "reason" => non_empty(&p.reason), "request_id" => request_id,
                })
                .await?,
        ))
    }

    /// 给单个用户增加经验（可能触发升级）。要扣减经验用 points_adjust_experience。执行前先确认。需要 points:write。
    #[tool(meta = kind::write())]
    async fn points_add_experience(&self, Parameters(p): Parameters<AddExperienceParams>) -> ToolResult {
        check_amount(p.amount, true)?;
        let appid = app_id_of(&p.app).await?;
        let request_id = request_id(&p.request_id)?;
        Ok(Reply(
            ADJUST_EXPERIENCE
                .call()
                .body(body! {
                    "appid" => appid, "user_id" => p.user_id, "amount" => p.amount,
                    "reason" => non_empty(&p.reason), "request_id" => request_id,
                })
                .await?,
        ))
    }

    /// 给单个用户增加或扣减经验（立即生效，写入经验流水与审计）。
    ///
    /// 扣减时经验不足整笔拒绝；level_mode 决定等级怎么处理（recalc 可能让用户降级）。误操作可用 points_reverse(kind=experience) 冲正。
    /// 执行前先向用户确认用户、数量、方向与等级处理。建议带 request_id，重试时不会重复生效。需要 points:write。
    #[tool(meta = kind::destructive())]
    async fn points_adjust_experience(&self, Parameters(p): Parameters<AdjustExperienceParams>) -> ToolResult {
        check_amount(p.amount, false)?;
        let appid = app_id_of(&p.app).await?;
        let request_id = request_id(&p.request_id)?;
        Ok(Reply(
            ADJUST_EXPERIENCE
                .call()
                .body(body! {
                    "appid" => appid, "user_id" => p.user_id, "amount" => p.amount,
                    "reason" => non_empty(&p.reason), "request_id" => request_id,
                    "level_mode" => (p.amount < 0).then_some(&p.level_mode),
                })
                .await?,
        ))
    }

    /// 批量给多个用户增加或扣减同样数量的积分或经验。返回逐人结果与失败清单（余额不足等不影响其他人）。
    ///
    /// 经验逐人在各自的事务里执行，扣减时 level_mode 决定等级处理。
    /// 影响面大：执行前先向用户复述人数、数量、类型与方向并取得确认。建议带 request_id 防止重复提交。需要 points:write。
    #[tool(meta = kind::destructive())]
    async fn points_batch_adjust(&self, Parameters(p): Parameters<BatchAdjustParams>) -> ToolResult {
        let appid = app_id_of(&p.app).await?;
        let request_id = request_id(&p.request_id)?;
        let experience_consume = p.kind == "experience" && p.operation == "consume";
        Ok(Reply(
            BATCH_ADJUST
                .call()
                .body(body! {
                    "appid" => appid, "user_ids" => p.user_ids, "amount" => p.amount, "operation_type" => p.operation,
                    "kind" => (p.kind != "integral").then_some(&p.kind),
                    "level_mode" => experience_consume.then_some(&p.level_mode),
                    "reason" => non_empty(&p.reason), "request_id" => request_id,
                })
                .await?,
        ))
    }

    /// 冲正一笔积分或经验流水：按原数量反向调整一次（原来加的扣回、扣的退回）。
    ///
    /// 同一笔只能冲正一次（重复提交返回首次结果），冲正产生的流水不能再冲正。
    /// 扣回时若余额已不足会被拒绝；经验扣回时 level_mode 决定等级处理。执行前先确认流水号与用户。需要 app:user:write。
    #[tool(meta = kind::destructive())]
    async fn points_reverse(&self, Parameters(p): Parameters<ReverseParams>) -> ToolResult {
        let route = match p.kind.as_str() {
            "integral" => REVERSE_INTEGRAL,
            "experience" => REVERSE_EXPERIENCE,
            other => fail!("未知类型：{other}"),
        };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "transactionNo" => p.transaction_no.trim()})
                .body(body! {
                    "reason" => non_empty(&p.reason),
                    "levelMode" => (p.kind == "experience").then_some(&p.level_mode),
                })
                .await?,
        ))
    }

    /// 应用级积分与经验统计：用户与活跃概览、按分类的发放 / 消耗、积分与经验排行前列、每日趋势。需要 points:read。
    #[tool(meta = kind::read())]
    async fn points_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        let appid = app_id_of(&p.app).await?;
        Ok(Reply(STATS.call().body(body! {"appid" => appid, "time_range" => p.days}).await?))
    }
}
