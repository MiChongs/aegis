//! 物品发放：目录、画布规则（新建、修改、启停、删除）、校验与预演、立即执行与取消、执行记录、发放记录与人工处理、总览。
//!
//! 规则是一张画布（触发器 → 人群 / 条件 / 窗口 / 分流 / 限额 → 发放 / 随机礼包 → 站内信），触发方式有手动、定时（Cron）与事件
//! （注册 / 登录 / 签到 / 支付成功）三种。14 种物品各走自己的账本（积分、经验、会员、功能、免广告、抽奖次数、AI 额度、余额、授权……），
//! 与从积分商城、卡密、抽奖得到的同口径。发出去的东西不能通过本模块收回。
//!
//! 权限：读需要 app:read，其余（含校验与预演）需要 app:write。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/item-grants/catalog";
    OVERVIEW = GET "/api/admin/apps/:appkey/item-grants/overview";
    RULES = GET "/api/admin/apps/:appkey/item-grants/rules";
    RULE_CREATE = POST "/api/admin/apps/:appkey/item-grants/rules";
    RULE = GET "/api/admin/apps/:appkey/item-grants/rules/:ruleId";
    RULE_UPDATE = PUT "/api/admin/apps/:appkey/item-grants/rules/:ruleId";
    RULE_DELETE = DELETE "/api/admin/apps/:appkey/item-grants/rules/:ruleId";
    RULE_STATUS = PUT "/api/admin/apps/:appkey/item-grants/rules/:ruleId/status";
    RULE_RUN = POST "/api/admin/apps/:appkey/item-grants/rules/:ruleId/run";
    VALIDATE = POST "/api/admin/apps/:appkey/item-grants/validate";
    PREVIEW = POST "/api/admin/apps/:appkey/item-grants/preview";
    RUNS = GET "/api/admin/apps/:appkey/item-grants/runs";
    RUN = GET "/api/admin/apps/:appkey/item-grants/runs/:runId";
    RUN_CANCEL = POST "/api/admin/apps/:appkey/item-grants/runs/:runId/cancel";
    RECORDS = GET "/api/admin/apps/:appkey/item-grants/records";
    RECORD = GET "/api/admin/apps/:appkey/item-grants/records/:recordId";
    RECORD_FULFILL = POST "/api/admin/apps/:appkey/item-grants/records/:recordId/fulfill";
    RECORD_RETRY = POST "/api/admin/apps/:appkey/item-grants/records/:recordId/retry";
}

/// 空串转 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// 0 转 None。
fn non_zero(value: i64) -> Option<i64> {
    (value != 0).then_some(value)
}

/// 列表里去掉画布（体积大），只留节点数。
fn slim(rule: &Value) -> Value {
    let Some(map) = rule.as_object() else {
        return rule.clone();
    };
    let Some(graph) = map.get("graph") else {
        return rule.clone();
    };
    let node_count = graph.get("nodes").and_then(Value::as_array).map_or(0, Vec::len);
    let mut out: Map<String, Value> =
        map.iter().filter(|(key, _)| *key != "graph").map(|(k, v)| (k.clone(), v.clone())).collect();
    out.insert("nodeCount".into(), json!(node_count));
    Value::Object(out)
}

/// 读出已保存规则的当前画布。
async fn graph_of(app: &AppRef, rule_id: i64) -> Result<Value, ToolError> {
    let rule = RULE.at(path! {"appkey" => app, "ruleId" => rule_id}).await?;
    match rule.get("graph") {
        Some(graph) if graph.is_object() => Ok(graph.clone()),
        _ => Err(ToolError::new(format!("读取规则 {rule_id} 的画布失败"))),
    }
}

/// 模板键的展示文字（缺失时与 Python 的 str(None) 一致）。
fn key_text(item: &Value) -> String {
    match item.get("key") {
        None | Some(Value::Null) => "None".into(),
        Some(Value::String(text)) => text.clone(),
        Some(other) => other.to_string(),
    }
}

/// 直线画布：依次追加节点，并把上一个节点连到新节点。
#[derive(Default)]
struct Canvas {
    nodes: Vec<Value>,
    edges: Vec<Value>,
}

impl Canvas {
    fn add(&mut self, node_id: &str, node_type: &str, data: Value, handle: Option<&str>) {
        if let Some(last) = self.nodes.last() {
            let id = format!("e{}", self.edges.len() + 1);
            let handle = handle.filter(|h| !h.is_empty()).unwrap_or("next");
            self.edges.push(json!({"id": id, "source": last["id"], "sourceHandle": handle, "target": node_id}));
        }
        let x = 320 * self.nodes.len();
        self.nodes.push(json!({"id": node_id, "type": node_type, "position": {"x": x, "y": 120}, "data": data}));
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

fn default_days() -> i64 {
    14
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    pub app: AppRef,
    /// 趋势取最近 N 天
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RulesParams {
    pub app: AppRef,
    /// 只看这个状态，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "draft", "active", "paused", "archived"]))]
    pub status: String,
    /// 只看这种触发方式，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "manual", "schedule", "event"]))]
    pub trigger: String,
    /// 附带完整画布（体积大；看单条规则用 grant_get）
    #[serde(default)]
    pub include_graph: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RuleParams {
    pub app: AppRef,
    /// 发放规则 ID（grant_rules 结果里的 id）
    #[schemars(range(min = 1))]
    pub rule_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    pub app: AppRef,
    /// 规则名称（≤40 字）
    #[schemars(length(min = 1, max = 40))]
    pub name: String,
    /// 规则说明（≤500 字）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: Option<String>,
    /// 生效开始时间 ISO 8601（RFC 3339）；留空不限
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 生效结束时间 ISO 8601（RFC 3339），须晚于开始；留空不限
    #[serde(default)]
    pub ends_at: Option<String>,
    /// 画布（与控制台 React Flow 同形）：{nodes: [{id, type, position: {x, y}, data}], edges: [{id, source, sourceHandle, target}]}。节点 type 与端口：trigger（next；data {kind: manual|schedule|event, cron?, event?: register|login|signin|payment}，恰好一个）/ audience（next；data {scope: all|member|non_member|lifetime|non_lifetime, registeredWithinDays?, registeredBeforeDays?, activeWithinDays?, minLevel?, maxLevel?, userIds?, excludeUserIds?, tierIds?, tierLifetimeOnly?}，tierIds 为此刻持有其中任一会员档位（vip_tiers 的 id；tierLifetimeOnly 只认永久持有，用来区分同为永久会员的几档），紧跟触发器的那个决定批量执行的候选人）/ condition（yes / no；data {mode: all|any|expr, rules: [{field, op, value: [数字]}], expr}）/ window（in / out；data {weekdays, startMinute, endMinute, dateFrom, dateTo}）/ split（每个分支 id 一个端口；data {branches: [{id, label, weight}], sticky}）/ limit（pass / over；data {period: total|day|week|month, perUser, global}）/ grant（next；data {items}）/ random（next；data {picks, options: [{id, label, weight, items}]}）/ notify（next；data {title, content, route?}，{items} {nickname} {rule} 占位）/ end。每个节点 data 可带 label、note。必须无环、至少一个发放节点可达。字段、运算符、模板以 grant_catalog 为准，保存前可用 grant_validate 校验
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
    /// 用内置模板的画布（grant_catalog 的 templates[].key：welcome / daily-login / sign-streak / member-weekly / win-back）；与 graph 二选一
    #[serde(default)]
    pub template: Option<String>,
}

fn default_trigger() -> String {
    "manual".into()
}

fn default_scope() -> String {
    "all".into()
}

fn default_period() -> String {
    "total".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateSimpleParams {
    pub app: AppRef,
    /// 规则名称（≤40 字）
    #[schemars(length(min = 1, max = 40))]
    pub name: String,
    /// 物品列表（一个发放节点最多 12 项）。每项 {type, amount?, money?, refId?, tag?, text?, amountExpr?, equip?}。type：points 积分（amount）/ experience 经验（amount）/ vip_days 会员天数（amount=天）/ vip_plan 会员套餐（refId=套餐 ID，试用套餐不能发）/ vip_lifetime 永久会员（无取值）/ feature 功能解锁（tag=功能标识，amount=天，0 为永久）/ feature_time 功能时长（tag，amount=分钟）/ ad_free 免广告（amount=天）/ lottery_draws 抽奖次数（amount）/ ai_credit AI 额度（amount=点）/ balance 钱包余额（money=元，如 "1.50"）/ license_days 授权时长（amount=天，名下须有限时授权卡）/ device_slots 设备位（amount=台，须有授权卡）/ manual 人工发放（text，记录进入待处理）/ number_change 改号卡（amount=张）/ number_ticket 靓号券（amount=张，refId=等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount=次）/ number_boost 冷却加速卡（amount=张） / coupon 优惠券（refId=券编号，amount=张，1–20）/ number_assign 指定号码（text=5–12 位号码，不扣权益不看冷却；保留号、别人冻结或在用的号会让这笔发放失败、可重试）/ cosmetic 个性装扮（refId=装扮编号，amount=天，0 为永久；equip=true 时发放后顺手戴上，替换该槽位原有佩戴、勋章放第一个空位，已永久持有也会戴，戴不上只发不戴）。数量型物品可写 amountExpr（如 "50 + user.signStreak * 5"），算不出来退回 amount。以 grant_catalog 的 items 为准
    #[schemars(length(min = 1, max = 12))]
    pub items: Vec<Map<String, Value>>,
    /// manual 手动执行（grant_run）/ schedule 定时 / event 用户行为触发
    #[serde(default = "default_trigger")]
    #[schemars(extend("enum" = ["manual", "schedule", "event"]))]
    pub trigger: String,
    /// trigger=schedule 时的五段 Cron（应用时区，相邻两次至少 10 分钟），如 "0 10 * * 1"
    #[serde(default)]
    pub cron: String,
    /// trigger=event 时的事件：register 注册 / login 登录 / signin 签到 / payment 支付成功
    #[serde(default)]
    #[schemars(extend("enum" = ["", "register", "login", "signin", "payment"]))]
    pub event: String,
    /// 人群范围：全部 / 会员（含永久）/ 非会员 / 永久会员 / 非永久会员
    #[serde(default = "default_scope")]
    #[schemars(extend("enum" = ["all", "member", "non_member", "lifetime", "non_lifetime"]))]
    pub scope: String,
    /// 只发给这些人（管理端用户 ID，≤5000）；留空不限
    #[serde(default)]
    #[schemars(length(max = 5000))]
    pub user_ids: Option<Vec<i64>>,
    /// 排除这些人（管理端用户 ID）
    #[serde(default)]
    #[schemars(length(max = 5000))]
    pub exclude_user_ids: Option<Vec<i64>>,
    /// 只要注册不超过 N 天的（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub registered_within_days: i64,
    /// 只要注册满 N 天的（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub registered_before_days: i64,
    /// 只要最近 N 天登录或在线过的（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub active_within_days: i64,
    /// 最低等级（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub min_level: i64,
    /// 最高等级（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_level: i64,
    /// 每人在周期内最多发几次（0 不加限额节点；事件规则强烈建议设置）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub per_user: i64,
    /// 全站在周期内最多发几人次（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub global_limit: i64,
    /// 限额周期：累计 / 天 / 周 / 月
    #[serde(default = "default_period")]
    #[schemars(extend("enum" = ["total", "day", "week", "month"]))]
    pub period: String,
    /// 发放成功后的站内信标题（留空不发站内信）
    #[serde(default)]
    #[schemars(length(max = 60))]
    pub notify_title: String,
    /// 站内信正文，可用 {items} {nickname} {rule} 占位
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub notify_content: String,
    /// 点开站内信跳转的 App 页面（grant_catalog 的 routes[].key），留空不跳转
    #[serde(default)]
    pub notify_route: String,
    /// 规则说明（≤500 字）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: Option<String>,
    /// 生效开始时间 ISO 8601（RFC 3339）；留空不限
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 生效结束时间 ISO 8601（RFC 3339），须晚于开始；留空不限
    #[serde(default)]
    pub ends_at: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    pub app: AppRef,
    /// 发放规则 ID（grant_rules 结果里的 id）
    #[schemars(range(min = 1))]
    pub rule_id: i64,
    /// 规则名称（≤40 字）
    #[serde(default)]
    #[schemars(length(min = 1, max = 40))]
    pub name: Option<String>,
    /// 规则说明（≤500 字）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: Option<String>,
    /// 生效开始时间 ISO 8601；空串为清空（不限）
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 生效结束时间 ISO 8601；空串为清空（不限）
    #[serde(default)]
    pub ends_at: Option<String>,
    /// 画布（与控制台 React Flow 同形）：{nodes: [{id, type, position: {x, y}, data}], edges: [{id, source, sourceHandle, target}]}。节点 type 与端口：trigger（next；data {kind: manual|schedule|event, cron?, event?: register|login|signin|payment}，恰好一个）/ audience（next；data {scope: all|member|non_member|lifetime|non_lifetime, registeredWithinDays?, registeredBeforeDays?, activeWithinDays?, minLevel?, maxLevel?, userIds?, excludeUserIds?, tierIds?, tierLifetimeOnly?}，tierIds 为此刻持有其中任一会员档位（vip_tiers 的 id；tierLifetimeOnly 只认永久持有，用来区分同为永久会员的几档），紧跟触发器的那个决定批量执行的候选人）/ condition（yes / no；data {mode: all|any|expr, rules: [{field, op, value: [数字]}], expr}）/ window（in / out；data {weekdays, startMinute, endMinute, dateFrom, dateTo}）/ split（每个分支 id 一个端口；data {branches: [{id, label, weight}], sticky}）/ limit（pass / over；data {period: total|day|week|month, perUser, global}）/ grant（next；data {items}）/ random（next；data {picks, options: [{id, label, weight, items}]}）/ notify（next；data {title, content, route?}，{items} {nickname} {rule} 占位）/ end。每个节点 data 可带 label、note。必须无环、至少一个发放节点可达。字段、运算符、模板以 grant_catalog 为准，保存前可用 grant_validate 校验。整体替换画布；不传则保留现有画布
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    pub app: AppRef,
    /// 发放规则 ID（grant_rules 结果里的 id）
    #[schemars(range(min = 1))]
    pub rule_id: i64,
    /// draft 草稿 / active 上线 / paused 暂停 / archived 归档
    #[schemars(extend("enum" = ["draft", "active", "paused", "archived"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ValidateParams {
    pub app: AppRef,
    /// 画布（与控制台 React Flow 同形）：{nodes: [{id, type, position: {x, y}, data}], edges: [{id, source, sourceHandle, target}]}。节点 type 与端口：trigger（next；data {kind: manual|schedule|event, cron?, event?: register|login|signin|payment}，恰好一个）/ audience（next；data {scope: all|member|non_member|lifetime|non_lifetime, registeredWithinDays?, registeredBeforeDays?, activeWithinDays?, minLevel?, maxLevel?, userIds?, excludeUserIds?, tierIds?, tierLifetimeOnly?}，tierIds 为此刻持有其中任一会员档位（vip_tiers 的 id；tierLifetimeOnly 只认永久持有，用来区分同为永久会员的几档），紧跟触发器的那个决定批量执行的候选人）/ condition（yes / no；data {mode: all|any|expr, rules: [{field, op, value: [数字]}], expr}）/ window（in / out；data {weekdays, startMinute, endMinute, dateFrom, dateTo}）/ split（每个分支 id 一个端口；data {branches: [{id, label, weight}], sticky}）/ limit（pass / over；data {period: total|day|week|month, perUser, global}）/ grant（next；data {items}）/ random（next；data {picks, options: [{id, label, weight, items}]}）/ notify（next；data {title, content, route?}，{items} {nickname} {rule} 占位）/ end。每个节点 data 可带 label、note。必须无环、至少一个发放节点可达。字段、运算符、模板以 grant_catalog 为准，保存前可用 grant_validate 校验。与 rule_id 二选一
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
    /// 校验这条已保存规则的当前画布
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
}

fn default_samples() -> i64 {
    200
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewParams {
    pub app: AppRef,
    /// 预演这条已保存的规则（不给 graph 时用它的当前画布；限额节点按它已有的发放记录计）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 预演一张未保存的画布（同 grant_create 的 graph）；给了 rule_id 时代替它的已存画布
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
    /// 追踪这一个人：管理端用户 ID 或账号。给了就只追踪他，不抽样
    #[serde(default)]
    pub user: String,
    /// 事件数据（条件里的 event.*），如签到 {consecutiveDays: 7}、支付 {amount: 30}
    #[serde(default)]
    pub event_data: Option<Map<String, Value>>,
    /// 不指定 user 时抽样多少人估算
    #[serde(default = "default_samples")]
    #[schemars(range(min = 1, max = 1000))]
    pub samples: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RunsParams {
    pub app: AppRef,
    /// 只看这条规则，留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RunParams {
    pub app: AppRef,
    /// 执行 ID（grant_runs 结果里的 id，或 grant_run 的返回）
    #[schemars(range(min = 1))]
    pub run_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RecordsParams {
    pub app: AppRef,
    /// 只看这条规则
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 只看这次执行
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub run_id: Option<i64>,
    /// 只看这个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// granted 已到账 / pending 人工物品待处理 / fulfilled 人工物品已处理 / failed 发放失败（可重试），留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "granted", "pending", "fulfilled", "failed"]))]
    pub status: String,
    /// 关键词（记录号、账号、昵称等）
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
pub struct RecordParams {
    pub app: AppRef,
    /// 发放记录 ID（grant_records 结果里的 id）
    #[schemars(range(min = 1))]
    pub record_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FulfillParams {
    pub app: AppRef,
    /// 发放记录 ID（状态须为 pending，即含人工发放物品）
    #[schemars(range(min = 1))]
    pub record_id: i64,
    /// 处理说明，会写进给用户的站内信（兑换码、快递单号等）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RetryParams {
    pub app: AppRef,
    /// 发放记录 ID（状态须为 failed）
    #[schemars(range(min = 1))]
    pub record_id: i64,
}

#[tool_router(router = grant_router, vis = "pub(crate)")]
impl AegisServer {
    /// 物品发放的目录：14 种物品（取值形态、单位、上下界、能否写表达式）、节点与端口、触发方式、事件（及事件字段）、条件字段与运算符、
    /// 人群范围、限额周期、站内信跳转页、5 个内置模板（含画布）、本应用可发的会员套餐与功能、各项上限与应用时区。新建或修改规则前先看它。
    #[tool(meta = kind::read())]
    async fn grant_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 物品发放总览：规则数与生效数、发放记录数与人数、今日发放、待人工处理、失败、执行中，近 N 天趋势与近 30 天按物品汇总。
    #[tool(meta = kind::read())]
    async fn grant_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }

    /// 发放规则列表：状态、触发方式（事件 / Cron）、生效期、版本、下次执行时间，附发放统计（记录、人数、今日、待处理、失败）与正在进行的执行。
    #[tool(meta = kind::read())]
    async fn grant_rules(&self, Parameters(p): Parameters<RulesParams>) -> ToolResult {
        let result = RULES.at(path! {"appkey" => p.app}).await?;
        let Value::Array(rules) = result else {
            return Ok(Reply(result));
        };
        let matches = |rule: &&Value, key: &str, wanted: &str| {
            wanted.is_empty() || rule.get(key).and_then(Value::as_str) == Some(wanted)
        };
        let items: Vec<Value> = rules
            .iter()
            .filter(|rule| {
                rule.is_object() && matches(rule, "status", &p.status) && matches(rule, "trigger", &p.trigger)
            })
            .map(|rule| if p.include_graph { rule.clone() } else { slim(rule) })
            .collect();
        let total = items.len();
        Ok(Reply(json!({"items": items, "total": total})))
    }

    /// 一条发放规则的完整信息（含画布 graph、版本、生效期、下次执行时间）。
    #[tool(meta = kind::read())]
    async fn grant_get(&self, Parameters(p): Parameters<RuleParams>) -> ToolResult {
        Ok(Reply(RULE.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).await?))
    }

    /// 新建发放规则，状态为草稿（draft，不会触发、不会发放）。graph 与 template 都不给时后端给一张初始画布（手动执行 → 全部用户 → 10 积分）。
    ///
    /// 简单的「给指定人群发一组物品」用 grant_create_simple 更省事。建好后：grant_validate / grant_preview 核对 → grant_set_status 上线 →
    /// 手动规则再 grant_run 执行。
    #[tool(meta = kind::write())]
    async fn grant_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        let template = p.template.as_deref().and_then(or_none);
        if p.graph.is_some() && template.is_some() {
            fail!("graph 与 template 只能给一个");
        }
        let mut graph = p.graph.map(Value::Object);
        if let Some(template) = template {
            let info = CATALOG.at(path! {"appkey" => p.app}).await?;
            let templates: Vec<Value> = info.get("templates").and_then(Value::as_array).cloned().unwrap_or_default();
            let Some(found) = templates.iter().find(|item| item.get("key").and_then(Value::as_str) == Some(template))
            else {
                let keys: Vec<String> = templates.iter().map(key_text).collect();
                fail!("没有叫 {template} 的模板，可选：{}", keys.join(", "));
            };
            graph = found.get("graph").cloned();
        }
        Ok(Reply(
            RULE_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "name" => p.name, "description" => p.description,
                    "startsAt" => p.starts_at.as_deref().and_then(or_none),
                    "endsAt" => p.ends_at.as_deref().and_then(or_none), "graph" => graph,
                })
                .await?,
        ))
    }

    /// 按表单生成一条直线画布（触发器 → 目标人群 → [频次限额] → 发放物品 → [站内信]）并新建为草稿规则，不会立即发放。
    ///
    /// 典型用法「给指定用户手动补发」：trigger=manual + user_ids + items，建好后 grant_preview 抽样核对 → 向用户确认 →
    /// grant_set_status 上线 → grant_run 执行。需要条件分支、随机礼包、A/B 分流时用 grant_create 传完整 graph。
    #[tool(meta = kind::write())]
    async fn grant_create_simple(&self, Parameters(p): Parameters<CreateSimpleParams>) -> ToolResult {
        let cron = p.cron.trim();
        if p.trigger == "schedule" && cron.is_empty() {
            fail!("定时规则需要 cron");
        }
        if p.trigger == "event" && p.event.is_empty() {
            fail!("事件规则需要 event");
        }
        if p.trigger != "schedule" && !cron.is_empty() {
            fail!("只有 trigger=schedule 才用 cron");
        }
        if p.trigger != "event" && !p.event.is_empty() {
            fail!("只有 trigger=event 才用 event");
        }
        if !p.notify_content.is_empty() && p.notify_title.is_empty() {
            fail!("站内信需要标题");
        }
        let audience = body! {
            "scope" => p.scope,
            "userIds" => p.user_ids.as_ref().filter(|ids| !ids.is_empty()),
            "excludeUserIds" => p.exclude_user_ids.as_ref().filter(|ids| !ids.is_empty()),
            "registeredWithinDays" => non_zero(p.registered_within_days),
            "registeredBeforeDays" => non_zero(p.registered_before_days),
            "activeWithinDays" => non_zero(p.active_within_days),
            "minLevel" => non_zero(p.min_level), "maxLevel" => non_zero(p.max_level),
        };
        let mut canvas = Canvas::default();
        canvas.add(
            "trigger",
            "trigger",
            body! {"kind" => p.trigger, "cron" => or_none(cron), "event" => or_none(&p.event)},
            None,
        );
        canvas.add("audience", "audience", audience, None);
        let mut pending_handle = None;
        if p.per_user != 0 || p.global_limit != 0 {
            let limit =
                body! {"period" => p.period, "perUser" => non_zero(p.per_user), "global" => non_zero(p.global_limit)};
            canvas.add("limit", "limit", limit, None);
            pending_handle = Some("pass");
        }
        canvas.add("grant", "grant", json!({"items": p.items}), pending_handle);
        if !p.notify_title.is_empty() || !p.notify_content.is_empty() {
            let notify =
                body! {"title" => p.notify_title, "content" => p.notify_content, "route" => or_none(&p.notify_route)};
            canvas.add("notify", "notify", notify, None);
        }
        let graph = json!({"nodes": canvas.nodes, "edges": canvas.edges});
        Ok(Reply(
            RULE_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "name" => p.name, "description" => p.description,
                    "startsAt" => p.starts_at.as_deref().and_then(or_none),
                    "endsAt" => p.ends_at.as_deref().and_then(or_none), "graph" => graph,
                })
                .await?,
        ))
    }

    /// 修改发放规则（版本号加一）。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并；状态请用 grant_set_status）。
    ///
    /// 生效中的规则保存时画布不能有错误（可先 grant_validate，或先暂停）；改动对之后的触发与执行立即生效（事件规则缓存最多 30 秒），
    /// 已写下的发放记录不受影响。执行前向用户复述改动。
    #[tool(meta = kind::write())]
    async fn grant_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        let current = RULE.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).await?;
        let Some(current) = current.as_object() else {
            fail!("读取规则 {} 失败", p.rule_id);
        };
        let mut request = Map::new();
        for key in ["name", "description", "startsAt", "endsAt", "graph"] {
            if let Some(value) = current.get(key) {
                request.insert(key.into(), value.clone());
            }
        }
        if let Some(name) = p.name {
            request.insert("name".into(), json!(name));
        }
        if let Some(description) = p.description {
            request.insert("description".into(), json!(description));
        }
        // 时间：不传不改，空串表示清空（发 null）
        for (key, value) in [("startsAt", p.starts_at), ("endsAt", p.ends_at)] {
            if let Some(text) = value {
                request.insert(key.into(), if text.is_empty() { Value::Null } else { json!(text) });
            }
        }
        if let Some(graph) = p.graph {
            request.insert("graph".into(), Value::Object(graph));
        }
        Ok(Reply(RULE_UPDATE.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).body(Value::Object(request)).await?))
    }

    /// 上线、暂停、归档发放规则或退回草稿。上线前后端会完整校验画布与引用的套餐 / 功能。
    ///
    /// 上线即生效：事件规则从此在用户注册 / 登录 / 签到 / 支付时自动发放，定时规则按 Cron 到点对整个目标人群发放，手动规则上线后才能 grant_run。
    /// 上线前先 grant_preview 确认人群规模与物品，并向用户确认。
    #[tool(meta = kind::write_idempotent())]
    async fn grant_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(
            RULE_STATUS.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).body(json!({"status": p.status})).await?,
        ))
    }

    /// 删除发放规则（仅限没有发放记录的规则，不可恢复；有记录的返回 40900，请用 grant_set_status 归档）。执行前先向用户确认规则名称与 ID。
    #[tool(meta = kind::destructive())]
    async fn grant_delete(&self, Parameters(p): Parameters<RuleParams>) -> ToolResult {
        Ok(Reply(RULE_DELETE.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).await?))
    }

    /// 校验画布（不保存、不发放）：结构、端口、无环、配置、表达式、引用的套餐与功能。返回 {valid, issues: [{level, nodeId?, edgeId?, message}]}。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn grant_validate(&self, Parameters(p): Parameters<ValidateParams>) -> ToolResult {
        let graph = match (p.graph, p.rule_id) {
            (Some(graph), None) => Value::Object(graph),
            (None, Some(rule_id)) => graph_of(&p.app, rule_id).await?,
            _ => fail!("需要 graph 或 rule_id 之一（只能给一个）"),
        };
        Ok(Reply(VALIDATE.at(path! {"appkey" => p.app}).body(json!({"graph": graph})).await?))
    }

    /// 预演发放规则（只判定、不发放、不写记录）。
    ///
    /// 指定 user：这个人此刻会走哪条路径、拿到哪些物品（trace）；不指定：目标人群总数（candidates）、抽样里各节点 / 端口到达人数、
    /// 命中发放的人数、按物品汇总的数量并推算全量（projected），以及账号不可用被跳过的人数。画布有错误时只返回 issues。
    /// 上线或执行前用它核对影响面。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn grant_preview(&self, Parameters(p): Parameters<PreviewParams>) -> ToolResult {
        let graph = match (p.graph, p.rule_id) {
            (Some(graph), _) => Value::Object(graph),
            (None, Some(rule_id)) => graph_of(&p.app, rule_id).await?,
            (None, None) => fail!("需要 rule_id 或 graph 之一"),
        };
        let user = non_empty(&p.user);
        Ok(Reply(
            PREVIEW
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "ruleId" => p.rule_id, "graph" => graph, "user" => user, "eventData" => p.event_data,
                    "samples" => user.is_none().then_some(p.samples),
                })
                .await?,
        ))
    }

    /// 立即执行一次规则：对目标人群逐人判定并真实发放物品（后台执行，返回这次执行；用 grant_get_run 看进度）。
    ///
    /// 只能执行已上线（active）、在生效期内的手动或定时规则；事件规则不能批量执行；同一规则同时只能有一次在执行。
    /// 物品发出即到账、不能通过本工具收回（同一次执行内每人只发一次）。执行前必须先 grant_preview 核对人群规模与物品，
    /// 并向用户复述规则名、预计人数与物品，取得明确确认。
    #[tool(meta = kind::destructive())]
    async fn grant_run(&self, Parameters(p): Parameters<RuleParams>) -> ToolResult {
        Ok(Reply(RULE_RUN.at(path! {"appkey" => p.app, "ruleId" => p.rule_id}).await?))
    }

    /// 执行记录（手动与定时，新的在前）：状态 running / succeeded / failed / cancelled，总人数、已处理、发放、跳过、失败、操作人与起止时间。
    #[tool(meta = kind::read())]
    async fn grant_runs(&self, Parameters(p): Parameters<RunsParams>) -> ToolResult {
        Ok(Reply(
            RUNS.at(path! {"appkey" => p.app})
                .query(q! {"ruleId" => p.rule_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一次执行的详情：进度（已处理 / 发放 / 跳过 / 失败、游标、心跳）、错误与执行时的画布快照。
    #[tool(meta = kind::read())]
    async fn grant_get_run(&self, Parameters(p): Parameters<RunParams>) -> ToolResult {
        Ok(Reply(RUN.at(path! {"appkey" => p.app, "runId" => p.run_id}).await?))
    }

    /// 取消一次正在进行的执行：当前这批（≤200 人）处理完就停，已发出的物品不会收回，取消后不能续跑（需要时重新 grant_run，已发过的人按幂等跳过不会再发）。
    #[tool(meta = kind::write())]
    async fn grant_cancel_run(&self, Parameters(p): Parameters<RunParams>) -> ToolResult {
        Ok(Reply(RUN_CANCEL.at(path! {"appkey" => p.app, "runId" => p.run_id}).await?))
    }

    /// 发放记录（新的在前）：谁、哪条规则 / 哪次执行 / 哪个事件、状态、计划发放的物品与实际结果（含折算说明、流水号）、失败原因。查待人工处理的用 status=pending。
    #[tool(meta = kind::read())]
    async fn grant_records(&self, Parameters(p): Parameters<RecordsParams>) -> ToolResult {
        Ok(Reply(
            RECORDS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "ruleId" => p.rule_id, "runId" => p.run_id, "userId" => p.user_id, "status" => p.status,
                    "keyword" => p.keyword, "start" => p.start, "end" => p.end, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一条发放记录的详情：判定路径（steps）、计划发放（items）、实际结果（results）、事件数据、错误、处理人与备注。
    #[tool(meta = kind::read())]
    async fn grant_get_record(&self, Parameters(p): Parameters<RecordParams>) -> ToolResult {
        Ok(Reply(RECORD.at(path! {"appkey" => p.app, "recordId" => p.record_id}).await?))
    }

    /// 把一条人工发放（manual）的记录标记为已处理（fulfilled），并给用户发站内信（含 note）。消息发出后无法撤回，执行前先向用户确认 note 内容。
    #[tool(meta = kind::write())]
    async fn grant_fulfill(&self, Parameters(p): Parameters<FulfillParams>) -> ToolResult {
        Ok(Reply(
            RECORD_FULFILL
                .at(path! {"appkey" => p.app, "recordId" => p.record_id})
                .body(body! {"note" => p.note})
                .await?,
        ))
    }

    /// 重试一条失败的发放记录：按规则当前的画布对这个人重新判定并真实发放（成功即到账、不能通过本工具收回）。
    ///
    /// 先用 grant_get_record 看失败原因（如名下没有授权卡、套餐已删除），原因未消除时重试仍会失败。执行前向用户确认。
    #[tool(meta = kind::write())]
    async fn grant_retry(&self, Parameters(p): Parameters<RetryParams>) -> ToolResult {
        Ok(Reply(RECORD_RETRY.at(path! {"appkey" => p.app, "recordId" => p.record_id}).await?))
    }
}
