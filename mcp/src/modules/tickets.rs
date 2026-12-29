//! 工单与反馈：检索、详情、建单、回复与内部备注、状态流转、指派、关注、批量处理、统计，以及分类 / 处理组 / SLA / 快捷回复配置。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{IsoTime, Limit, Page, Reply, ToolError, ToolResult, app_id_of, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    TICKETS = GET "/api/admin/tickets";
    TICKET = GET "/api/admin/tickets/:ticketId";
    TICKET_CREATE = POST "/api/admin/tickets";
    TICKET_UPDATE = PATCH "/api/admin/tickets/:ticketId";
    TICKET_DELETE = DELETE "/api/admin/tickets/:ticketId";
    TICKET_REPLY = POST "/api/admin/tickets/:ticketId/replies";
    TICKET_MESSAGE_DELETE = DELETE "/api/admin/tickets/:ticketId/messages/:messageId";
    TICKET_STATUS = POST "/api/admin/tickets/:ticketId/status";
    TICKET_REWARD = POST "/api/admin/tickets/:ticketId/reward";
    TICKET_REWARD_REVOKE = POST "/api/admin/tickets/:ticketId/reward/revoke";
    TICKET_ASSIGN = POST "/api/admin/tickets/:ticketId/assign";
    TICKET_WATCH = POST "/api/admin/tickets/:ticketId/watch";
    TICKET_WATCHERS = PUT "/api/admin/tickets/:ticketId/watchers";
    TICKETS_BULK = POST "/api/admin/tickets/bulk";
    STATS = GET "/api/admin/tickets/stats";
    TREND = GET "/api/admin/tickets/trend";
    AGENTS = GET "/api/admin/tickets/agents";
    WORKBENCH = GET "/api/admin/tickets/workbench";
    METADATA = GET "/api/admin/tickets/metadata";

    CATEGORIES = GET "/api/admin/tickets/categories";
    CATEGORY_CREATE = POST "/api/admin/tickets/categories";
    CATEGORY_UPDATE = PUT "/api/admin/tickets/categories/:id";
    CATEGORY_DELETE = DELETE "/api/admin/tickets/categories/:id";
    GROUPS = GET "/api/admin/tickets/groups";
    GROUP_CREATE = POST "/api/admin/tickets/groups";
    GROUP_UPDATE = PUT "/api/admin/tickets/groups/:id";
    GROUP_DELETE = DELETE "/api/admin/tickets/groups/:id";
    GROUP_MEMBERS = PUT "/api/admin/tickets/groups/:id/members";
    SLA_POLICIES = GET "/api/admin/tickets/sla-policies";
    SLA_CREATE = POST "/api/admin/tickets/sla-policies";
    SLA_UPDATE = PUT "/api/admin/tickets/sla-policies/:id";
    SLA_DELETE = DELETE "/api/admin/tickets/sla-policies/:id";
    QUICK_REPLIES = GET "/api/admin/tickets/quick-replies";
    QUICK_REPLY_CREATE = POST "/api/admin/tickets/quick-replies";
    QUICK_REPLY_UPDATE = PUT "/api/admin/tickets/quick-replies/:id";
    QUICK_REPLY_DELETE = DELETE "/api/admin/tickets/quick-replies/:id";
    QUEUE_POLICY = GET "/api/admin/tickets/queue-policy";
    QUEUE_POLICY_SAVE = PUT "/api/admin/tickets/queue-policy";
    QUEUE = GET "/api/admin/tickets/queue";
    QUEUE_CLAIM = POST "/api/admin/tickets/queue/claim";
    QUEUE_DISPATCH = POST "/api/admin/tickets/queue/dispatch";
    QUEUE_PIN = POST "/api/admin/tickets/:ticketId/queue/pin";
    PROPOSALS = GET "/api/admin/tickets/proposals";
    PROPOSAL_PHASE = POST "/api/admin/tickets/:ticketId/proposal-phase";
    PROPOSAL_COMMENTS = GET "/api/admin/tickets/:ticketId/proposal-comments";
    PROPOSAL_COMMENT_CREATE = POST "/api/admin/tickets/:ticketId/proposal-comments";
    PROPOSAL_COMMENT_DELETE = DELETE "/api/admin/tickets/:ticketId/proposal-comments/:commentId";
}

// 状态一律三个字：待受理 / 处理中 / 等待中 / 已解决 / 不采纳 / 已关闭 / 已撤销

/// 应用筛选参数：空串不限，否则解析成数字应用 ID。
async fn appid(app: &str) -> Result<Option<i64>, ToolError> {
    if app.is_empty() {
        return Ok(None);
    }
    Ok(Some(app_id_of(app).await?))
}

/// 空串转 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// JSON 值的真假：null、false、0、空串、空数组、空对象为假。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64() != Some(0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

fn default_kind_ticket() -> String {
    "ticket".into()
}

fn default_kind_feedback() -> String {
    "feedback".into()
}

fn default_source() -> String {
    "api".into()
}

fn default_watch() -> bool {
    true
}

fn default_reward_action() -> String {
    "grant".into()
}

fn default_assign_strategy() -> String {
    "manual".into()
}

fn default_proposal_sort() -> String {
    "latest".into()
}

fn default_comment_sort() -> String {
    "hot".into()
}

fn default_kinds() -> Vec<String> {
    vec!["feedback".into()]
}

fn default_mode() -> String {
    "weighted".into()
}

fn default_base_label() -> String {
    "普通通道".into()
}

fn default_priority_boost() -> Map<String, Value> {
    let mut map = Map::new();
    map.insert("urgent".into(), json!(240));
    map.insert("high".into(), json!(60));
    map
}

fn default_agent_capacity() -> i64 {
    5
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListParams {
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// ticket 工单 / feedback 意见反馈
    #[serde(default)]
    #[schemars(extend("enum" = ["ticket", "feedback", null]))]
    pub kind: Option<String>,
    /// 状态：open 待受理 / processing 处理中 / pending 等待中 / resolved 已解决 / rejected 不采纳 / closed 已关闭 / cancelled 已撤销
    #[serde(default)]
    #[schemars(extend("enum" = ["open", "processing", "pending", "resolved", "rejected", "closed", "cancelled", null]))]
    pub status: Option<String>,
    /// 优先级：low 低 / normal 普通 / high 高 / urgent 紧急
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "normal", "high", "urgent", null]))]
    pub priority: Option<String>,
    /// 分类 ID
    #[serde(default)]
    pub category_id: Option<i64>,
    /// 处理组 ID
    #[serde(default)]
    pub group_id: Option<i64>,
    /// 受理管理员 ID
    #[serde(default)]
    pub assignee_id: Option<i64>,
    /// 提单用户 ID
    #[serde(default)]
    pub requester_id: Option<i64>,
    /// 一整句搜索（docs/ticket-search.md）：空格分开的词都要命中，"引号"成段，-词 排除；#476 按编号、TK… 按单号（不受状态限制）；条件写法 键:值，逗号分开任一命中，前加 - 排除，例如 状态:待受理,处理中 优先级:紧急 受理人:我/无/账号 提单人:alice 应用:远航 分类:闪退 标签:已回访 创建:>2026-11-01 / 7d / 本月 评分:<3 is:overdue/awaiting/queued has:image/note in:title 版本:3.2。写了状态条件时 status / include_closed 让位；结果的 search 字段给出认出的条件与提示
    #[serde(default)]
    pub keyword: String,
    /// 解读 keyword 里「今天」「2026-11-01」的时区（IANA 名），空为服务器时区
    #[serde(default)]
    pub tz: String,
    /// 标签（任一命中）
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// SLA 状态，如 ok / warning / breached
    #[serde(default)]
    pub sla_state: String,
    /// 只看指派给我的
    #[serde(default)]
    pub mine: Option<bool>,
    /// 只看未指派的
    #[serde(default)]
    pub unassigned: Option<bool>,
    /// 只看超出 SLA 的
    #[serde(default)]
    pub overdue_only: Option<bool>,
    /// 是否已评价
    #[serde(default)]
    pub rated: Option<bool>,
    /// 包含已关闭
    #[serde(default)]
    pub include_closed: Option<bool>,
    #[serde(default)]
    pub created_from: IsoTime,
    #[serde(default)]
    pub created_to: IsoTime,
    /// updated 最近更新（默认）/ created / priority / due / queue / relevance（按 keyword 相关度）
    #[serde(default)]
    pub sort_by: String,
    /// 排序方向：asc 升序 / desc 降序，空为默认
    #[serde(default)]
    #[schemars(extend("enum" = ["", "asc", "desc"]))]
    pub sort_dir: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TicketParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    /// 所属应用（appKey 或应用 ID）
    #[schemars(length(min = 1))]
    pub app: String,
    /// 标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 正文
    #[schemars(length(min = 1))]
    pub content: String,
    /// ticket 内部工单（提单人只能是管理员）/ feedback 代用户登记的意见反馈
    #[serde(default = "default_kind_ticket")]
    #[schemars(extend("enum" = ["ticket", "feedback"]))]
    pub kind: String,
    /// 分类 ID
    #[serde(default)]
    pub category_id: Option<i64>,
    /// 优先级：low 低 / normal 普通 / high 高 / urgent 紧急
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "normal", "high", "urgent", null]))]
    pub priority: Option<String>,
    /// 处理组 ID
    #[serde(default)]
    pub group_id: Option<i64>,
    /// 受理管理员 ID
    #[serde(default)]
    pub assignee_admin_id: Option<i64>,
    /// 代某个用户登记反馈时填用户 ID（仅 kind=feedback）
    #[serde(default)]
    pub requester_user_id: Option<i64>,
    /// 提单人名称
    #[serde(default)]
    pub requester_name: String,
    /// 提单人联系方式
    #[serde(default)]
    pub requester_contact: String,
    /// 标签
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// 来源渠道
    #[serde(default = "default_source")]
    #[schemars(extend("enum" = ["api", "console", "email", "bot", "import", "app"]))]
    pub source: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 新标题
    #[serde(default)]
    pub title: Option<String>,
    /// 分类 ID
    #[serde(default)]
    pub category_id: Option<i64>,
    /// 优先级：low 低 / normal 普通 / high 高 / urgent 紧急
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "normal", "high", "urgent", null]))]
    pub priority: Option<String>,
    /// 整体替换标签
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// 锁定后提单人不能再追问
    #[serde(default)]
    pub locked: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReplyParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 回复正文
    #[schemars(length(min = 1))]
    pub content: String,
    /// true 为内部备注（提单人不可见）
    #[serde(default)]
    pub internal: bool,
    /// 回复后同时改成的状态
    #[serde(default)]
    #[schemars(extend("enum" = ["open", "processing", "pending", "resolved", "rejected", "closed", "cancelled", null]))]
    pub next_status: Option<String>,
    /// 引用的快捷回复
    #[serde(default)]
    pub quick_reply_id: Option<i64>,
    /// 正文格式
    #[serde(default)]
    #[schemars(extend("enum" = ["", "text", "markdown", "html"]))]
    pub content_type: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 目标状态
    #[schemars(extend("enum" = ["open", "processing", "pending", "resolved", "rejected", "closed", "cancelled"]))]
    pub status: String,
    /// 原因（改为 rejected 时即不采纳理由）
    #[serde(default)]
    pub reason: String,
    /// 解决方案（改为 resolved 时建议填写）
    #[serde(default)]
    pub solution: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AssignParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 指派给哪个管理员
    #[serde(default)]
    pub assignee_admin_id: Option<i64>,
    /// 转派给处理组
    #[serde(default)]
    pub group_id: Option<i64>,
    /// 由处理组按分配策略自动挑人
    #[serde(default)]
    pub auto_pick: bool,
    /// 指派原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct WatchParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// true 关注 / false 取消关注（当前管理员）
    #[serde(default = "default_watch")]
    pub watch: bool,
    /// 给出时改为整体设置关注人列表
    #[serde(default)]
    pub watcher_admin_ids: Option<Vec<i64>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BulkParams {
    /// 要处理的工单 ID 列表
    #[schemars(length(min = 1, max = 500))]
    pub ticket_ids: Vec<i64>,
    /// 批量动作
    #[schemars(extend("enum" = ["assign", "status", "close", "priority", "tag", "delete"]))]
    pub action: String,
    /// 目标状态（action=status）
    #[serde(default)]
    #[schemars(extend("enum" = ["open", "processing", "pending", "resolved", "rejected", "closed", "cancelled", null]))]
    pub status: Option<String>,
    /// 目标优先级（action=priority）
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "normal", "high", "urgent", null]))]
    pub priority: Option<String>,
    /// 指派给哪个管理员（action=assign）
    #[serde(default)]
    pub assignee_admin_id: Option<i64>,
    /// 转派给处理组（action=assign）
    #[serde(default)]
    pub group_id: Option<i64>,
    /// 标签（action=tag）
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    /// 操作原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteMessageParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 要撤回的消息 ID（tickets_get 的 messages[].id）
    #[schemars(range(min = 1))]
    pub message_id: i64,
    /// 撤回原因，只在控制台与操作记录里可见
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RewardParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// grant 发放积分 / revoke 撤回并扣回积分
    #[serde(default = "default_reward_action")]
    #[schemars(extend("enum" = ["grant", "revoke"]))]
    pub action: String,
    /// 发放的积分；省略按应用策略的建议值（按反馈分类预填）
    #[serde(default)]
    #[schemars(range(min = 1, max = 100_000_000))]
    pub points: Option<i64>,
    /// 发放理由（会附在给用户的站内信里）/ 撤回原因
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
    /// 撤回时用户余额不足：false 整笔拒绝（默认），true 扣到 0 为止并记下差额
    #[serde(default)]
    pub allow_partial: bool,
    /// 请求编号：同一编号重复提交原样返回，不会重复发放或扣回
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub request_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// ticket 工单 / feedback 意见反馈
    #[serde(default)]
    #[schemars(extend("enum" = ["ticket", "feedback", null]))]
    pub kind: Option<String>,
    /// 另取最近 N 天趋势，0 为不取
    #[serde(default)]
    #[schemars(range(min = 0, max = 365))]
    pub trend_days: i64,
    /// 另取受理人工作量排行
    #[serde(default)]
    pub agents: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConfigParams {
    /// 要看的配置
    #[schemars(extend("enum" = ["metadata", "categories", "groups", "sla_policies", "quick_replies"]))]
    pub section: String,
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// 分类的适用类型
    #[serde(default)]
    #[schemars(extend("enum" = ["ticket", "feedback", null]))]
    pub kind: Option<String>,
    /// 只看启用的分类
    #[serde(default)]
    pub enabled_only: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveCategoryParams {
    /// 分类名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 分类代码（英文短标识，如 refund）
    #[schemars(length(min = 1))]
    pub key: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub category_id: Option<i64>,
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// 适用类型：ticket 工单 / feedback 意见反馈
    #[serde(default)]
    #[schemars(extend("enum" = ["ticket", "feedback", null]))]
    pub kind: Option<String>,
    /// 分类说明
    #[serde(default)]
    pub description: String,
    /// 上级分类 ID
    #[serde(default)]
    pub parent_id: Option<i64>,
    /// 默认处理组 ID
    #[serde(default)]
    pub default_group_id: Option<i64>,
    /// 默认优先级：low 低 / normal 普通 / high 高 / urgent 紧急
    #[serde(default)]
    #[schemars(extend("enum" = ["low", "normal", "high", "urgent", null]))]
    pub default_priority: Option<String>,
    /// SLA 策略 ID
    #[serde(default)]
    pub sla_policy_id: Option<i64>,
    /// 排序
    #[serde(default)]
    pub sort: Option<i64>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 用户端能否选这个分类提单
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub user_submittable: bool,
    /// 附加表单字段：[{key,label,type,required,options,placeholder}]
    #[serde(default)]
    pub form_schema: Option<Vec<Map<String, Value>>>,
    /// 公开提议（只对反馈分类有效）：这个分类下提交的反馈进入新功能提议，同应用的用户都能看到并投票；不给则保持原值
    #[serde(default)]
    pub proposal: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGroupParams {
    /// 处理组名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 处理组代码（英文短标识，如 tier1）
    #[schemars(length(min = 1))]
    pub key: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub group_id: Option<i64>,
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// 处理组说明
    #[serde(default)]
    pub description: String,
    /// 分配策略
    #[serde(default = "default_assign_strategy")]
    #[schemars(extend("enum" = ["manual", "round_robin", "least_open"]))]
    pub assign_strategy: String,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 同时整体设置成员：[{adminId, role}]
    #[serde(default)]
    pub members: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSlaPolicyParams {
    /// 策略名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub policy_id: Option<i64>,
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// 策略说明
    #[serde(default)]
    pub description: String,
    /// 按优先级的首次响应时限（分钟），如 {"urgent": 30, "normal": 240}
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": "integer"}))]
    pub first_response_minutes: Option<Map<String, Value>>,
    /// 按优先级的解决时限（分钟）
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": "integer"}))]
    pub resolve_minutes: Option<Map<String, Value>>,
    /// 用到时限的多少比例时预警
    #[serde(default)]
    #[schemars(extend("exclusiveMinimum" = 0, "exclusiveMaximum" = 1))]
    pub warn_ratio: Option<f64>,
    /// 工作时间：{days, start, end, timezone}
    #[serde(default)]
    pub business_hours: Option<Map<String, Value>>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveQuickReplyParams {
    /// 快捷回复标题
    #[schemars(length(min = 1))]
    pub title: String,
    /// 快捷回复正文
    #[schemars(length(min = 1))]
    pub content: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub reply_id: Option<i64>,
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// 适用的分类 ID
    #[serde(default)]
    pub category_id: Option<i64>,
    /// 仅自己可用
    #[serde(default)]
    pub private: bool,
    /// 排序
    #[serde(default)]
    pub sort: Option<i64>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteConfigParams {
    /// 删除哪类配置
    #[schemars(extend("enum" = ["category", "group", "sla_policy", "quick_reply"]))]
    pub section: String,
    /// 配置 ID
    #[schemars(range(min = 1))]
    pub config_id: i64,
}

// ── 排队（docs/ticket-queue.md） ──

/// 一条会员通道。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct QueueLevelInput {
    /// 会员档位 ID（vip_tiers 查本应用的档位）
    #[schemars(range(min = 1))]
    pub tier_id: i64,
    /// 通道名，如「领航者专属通道」；空则用档位名
    #[serde(default)]
    #[schemars(length(max = 24))]
    pub label: String,
    /// 提前量（分钟，仅 weighted 模式生效）：当作比实际早这么多分钟提交
    #[serde(default)]
    #[schemars(range(min = 0, max = 43200))]
    pub boost_minutes: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct QueueParams {
    /// 应用（appKey 或应用 ID）
    #[schemars(length(min = 1))]
    pub app: String,
    /// ticket 工单 / feedback 意见反馈
    #[serde(default = "default_kind_feedback")]
    #[schemars(extend("enum" = ["ticket", "feedback"]))]
    pub kind: String,
    /// 最多返回的在排单条数
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
    /// 只看排队策略，不取队列
    #[serde(default)]
    pub policy_only: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProposalsParams {
    /// 只看某个应用（appKey 或应用 ID），空为可见的全部
    #[serde(default)]
    pub app: String,
    /// voting 投票中 / planned 待做 / done 已上线 / declined 未通过 / closed 已结束
    #[serde(default)]
    #[schemars(extend("enum" = ["voting", "planned", "done", "declined", "closed", null]))]
    pub phase: Option<String>,
    /// latest 最新 / want 想要多的在前 / votes 投票人数多的在前
    #[serde(default = "default_proposal_sort")]
    #[schemars(extend("enum" = ["latest", "want", "votes"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProposalPhaseParams {
    /// 提议 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// voting 投票中 / planned 待做 / done 已上线 / declined 未通过 / closed 已结束
    #[schemars(extend("enum" = ["voting", "planned", "done", "declined", "closed"]))]
    pub phase: String,
    /// 处理说明。上线说明和未通过理由会通知提议人
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProposalCommentsParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// hot 赞多的在前 / latest 新的在前；官方评论总在最前
    #[serde(default = "default_comment_sort")]
    #[schemars(extend("enum" = ["hot", "latest"]))]
    pub sort: String,
    /// 只看被举报过的
    #[serde(default)]
    pub reported: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProposalCommentParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 评论正文，1000 字内
    #[schemars(length(min = 1, max = 1000))]
    pub content: String,
    /// 同一提议下的原评论 ID
    #[serde(default)]
    pub quote_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteProposalCommentParams {
    /// 工单 ID
    #[schemars(range(min = 1))]
    pub ticket_id: i64,
    /// 评论 ID（tickets_proposal_comments 查）
    #[schemars(range(min = 1))]
    pub comment_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveQueuePolicyParams {
    /// 应用（appKey 或应用 ID）
    #[schemars(length(min = 1))]
    pub app: String,
    /// 是否开启排队
    pub enabled: bool,
    /// 哪些类型进队列，默认只排意见反馈
    #[serde(default = "default_kinds")]
    #[schemars(extend("items" = {"type": "string", "enum": ["ticket", "feedback"]}))]
    pub kinds: Vec<String>,
    /// weighted 提前量（不会饿死普通用户）/ strict 严格分级（高档位永远在前）
    #[serde(default = "default_mode")]
    #[schemars(extend("enum" = ["weighted", "strict"]))]
    pub mode: String,
    /// 会员通道，靠前的档位高；整体覆盖
    #[serde(default)]
    pub levels: Vec<QueueLevelInput>,
    /// 普通通道名
    #[serde(default = "default_base_label")]
    #[schemars(length(max = 24))]
    pub base_label: String,
    /// 优先级提前量（分钟），如 {"urgent": 240, "high": 60}
    #[serde(default = "default_priority_boost")]
    #[schemars(extend(
        "propertyNames" = {"enum": ["low", "normal", "high", "urgent"]},
        "additionalProperties" = {"type": "integer"}
    ))]
    pub priority_boost: Map<String, Value>,
    /// 自动派单：处理组成员手上未结单少于上限时把队首派给负载最低的人
    #[serde(default)]
    pub auto_dispatch: bool,
    /// 每人同时处理上限
    #[serde(default = "default_agent_capacity")]
    #[schemars(range(min = 1, max = 500))]
    pub agent_capacity: i64,
    /// 队列上限，满了拒收新单；0 不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_length: i64,
    /// 用户端显示排队位置
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub show_position: bool,
    /// 用户端显示预计等待
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub show_estimate: bool,
    /// 用户端排队卡片上的说明
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub notice: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct QueueActionParams {
    /// claim 以当前身份领取下一张 / dispatch 立即派一轮 / pin、unpin 置顶或取消
    #[schemars(extend("enum" = ["claim", "dispatch", "pin", "unpin"]))]
    pub action: String,
    /// claim / dispatch 必填：应用（appKey 或应用 ID）
    #[serde(default)]
    pub app: String,
    /// ticket 工单 / feedback 意见反馈
    #[serde(default = "default_kind_feedback")]
    #[schemars(extend("enum" = ["ticket", "feedback"]))]
    pub kind: String,
    /// pin / unpin 必填：在排的工单 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub ticket_id: Option<i64>,
}

#[tool_router(router = tickets_router, vis = "pub(crate)")]
impl AegisServer {
    /// 工单列表（可见范围由服务端按权限裁剪，结果里的 scope 说明可见范围）。
    #[tool(meta = kind::read())]
    async fn tickets_list(&self, Parameters(p): Parameters<ListParams>) -> ToolResult {
        let appid = appid(&p.app).await?;
        Ok(Reply(
            TICKETS
                .call()
                .query(q! {
                    "appid" => appid, "kind" => p.kind, "status" => p.status, "priority" => p.priority,
                    "categoryId" => p.category_id, "groupId" => p.group_id, "assigneeId" => p.assignee_id,
                    "requesterId" => p.requester_id, "keyword" => p.keyword, "tz" => p.tz, "tags" => p.tags,
                    "slaState" => p.sla_state, "mine" => p.mine, "unassigned" => p.unassigned,
                    "overdueOnly" => p.overdue_only, "rated" => p.rated, "includeClosed" => p.include_closed,
                    "createdFrom" => p.created_from, "createdTo" => p.created_to, "sortBy" => p.sort_by,
                    "sortDir" => p.sort_dir, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一张工单的详情、往来回复、内部备注（有权限时）与事件流。
    #[tool(meta = kind::read())]
    async fn tickets_get(&self, Parameters(p): Parameters<TicketParams>) -> ToolResult {
        Ok(Reply(TICKET.at(path! {"ticketId" => p.ticket_id}).await?))
    }

    /// 以管理员身份新建内部工单，或代用户登记一条意见反馈。工单只对管理员开放，不能以用户为提单人。
    #[tool(meta = kind::write())]
    async fn tickets_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        let requester = p.requester_user_id.filter(|id| *id != 0);
        if requester.is_some() && p.kind == "ticket" {
            fail!("工单只对管理员开放；代用户登记请用 kind=feedback");
        }
        let appid = app_id_of(&p.app).await?;
        Ok(Reply(
            TICKET_CREATE
                .call()
                .body(body! {
                    "appid" => appid, "kind" => p.kind, "title" => p.title, "content" => p.content,
                    "categoryId" => p.category_id, "priority" => p.priority, "groupId" => p.group_id,
                    "assigneeAdminId" => p.assignee_admin_id, "requesterUserId" => p.requester_user_id,
                    "requesterType" => requester.map(|_| "user"),
                    "requesterName" => or_none(&p.requester_name), "requesterContact" => or_none(&p.requester_contact),
                    "tags" => p.tags, "source" => p.source,
                })
                .await?,
        ))
    }

    /// 修改工单标题、分类、优先级、标签或锁定状态（只传要改的）。
    #[tool(meta = kind::write())]
    async fn tickets_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        Ok(Reply(
            TICKET_UPDATE
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {
                    "title" => p.title, "categoryId" => p.category_id, "priority" => p.priority,
                    "tags" => p.tags, "locked" => p.locked,
                })
                .await?,
        ))
    }

    /// 回复工单或添加内部备注。对提单人可见的回复发出前，先让用户确认内容。
    /// 回复提议时省略 next_status，阶段由 tickets_set_proposal_phase 单独处理。
    #[tool(meta = kind::write())]
    async fn tickets_reply(&self, Parameters(p): Parameters<ReplyParams>) -> ToolResult {
        Ok(Reply(
            TICKET_REPLY
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {
                    "content" => p.content, "internal" => p.internal, "nextStatus" => p.next_status,
                    "quickReplyId" => p.quick_reply_id, "contentType" => or_none(&p.content_type),
                })
                .await?,
        ))
    }

    /// 修改普通工单或反馈状态。新功能提议请使用 tickets_set_proposal_phase。
    /// 改为 rejected 时 reason 会告知反馈人。
    #[tool(meta = kind::write())]
    async fn tickets_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(
            TICKET_STATUS
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {"status" => p.status, "reason" => p.reason, "solution" => p.solution})
                .await?,
        ))
    }

    /// 指派工单给管理员或处理组。
    #[tool(meta = kind::write())]
    async fn tickets_assign(&self, Parameters(p): Parameters<AssignParams>) -> ToolResult {
        let has_admin = p.assignee_admin_id.is_some_and(|id| id != 0);
        let has_group = p.group_id.is_some_and(|id| id != 0);
        if !(has_admin || has_group || p.auto_pick) {
            fail!("需要 assignee_admin_id、group_id 或 auto_pick 之一");
        }
        Ok(Reply(
            TICKET_ASSIGN
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {
                    "assigneeAdminId" => p.assignee_admin_id, "groupId" => p.group_id,
                    "autoPick" => p.auto_pick, "reason" => p.reason,
                })
                .await?,
        ))
    }

    /// 关注 / 取消关注工单，或整体设置关注人。
    #[tool(meta = kind::write_idempotent())]
    async fn tickets_watch(&self, Parameters(p): Parameters<WatchParams>) -> ToolResult {
        if let Some(ids) = p.watcher_admin_ids {
            return Ok(Reply(
                TICKET_WATCHERS.at(path! {"ticketId" => p.ticket_id}).body(json!({"adminIds": ids})).await?,
            ));
        }
        let watch = if p.watch { "true" } else { "false" };
        Ok(Reply(TICKET_WATCH.at(path! {"ticketId" => p.ticket_id}).query(q! {"watch" => watch}).await?))
    }

    /// 批量处理工单（指派、改状态、关闭、改优先级、打标签、删除）。影响多张工单，先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn tickets_bulk(&self, Parameters(p): Parameters<BulkParams>) -> ToolResult {
        Ok(Reply(
            TICKETS_BULK
                .call()
                .body(body! {
                    "ids" => p.ticket_ids, "action" => p.action, "status" => p.status, "priority" => p.priority,
                    "assigneeAdminId" => p.assignee_admin_id, "groupId" => p.group_id, "tags" => p.tags,
                    "reason" => p.reason,
                })
                .await?,
        ))
    }

    /// 撤回工单里的一条回复或内部备注（软删除，原文留档）。执行前先向用户复述要撤回的内容。
    ///
    /// 提单人 / 反馈人侧不再显示这条消息，它生成的站内信与管理员收件箱条目一并删除，时间线记一条撤回事件。
    /// 提单人自己的消息不能撤回；撤回他人的回复需要 ticket:manage。已发出的邮件与 IM 消息收不回。
    #[tool(meta = kind::destructive())]
    async fn tickets_delete_message(&self, Parameters(p): Parameters<DeleteMessageParams>) -> ToolResult {
        Ok(Reply(
            TICKET_MESSAGE_DELETE
                .at(path! {"ticketId" => p.ticket_id, "messageId" => p.message_id})
                .body(body! {"reason" => p.reason})
                .await?,
        ))
    }

    /// 给被采纳的意见反馈发放积分奖励，或撤回已发的奖励（扣回积分）。会改用户资产，执行前先向用户复述反馈、对象与积分数。
    ///
    /// 只能发给提单人是应用用户的反馈（不采纳、已撤销的不行）；应用须在策略里开启反馈奖励，受单条与每用户每日 / 每月上限约束。
    /// 一张反馈同一时刻只有一笔有效奖励：重复发放同样数额原样返回，数额不同报 40999（先撤回再发）。
    /// 需要能处理这条反馈，并持有该应用的积分调整权限（app:user:asset 或 points:write）。
    /// 发放与撤回都会给用户发站内信、在反馈时间线记一条；tickets_get 的 reward 字段可看建议值、余量与历史。
    #[tool(meta = kind::destructive())]
    async fn tickets_reward(&self, Parameters(p): Parameters<RewardParams>) -> ToolResult {
        let request = non_empty(&p.request_id);
        if p.action == "revoke" {
            if p.points.is_some() {
                fail!("撤回不需要 points：扣回的就是当初发放的数额");
            }
            return Ok(Reply(
                TICKET_REWARD_REVOKE
                    .at(path! {"ticketId" => p.ticket_id})
                    .body(body! {"reason" => p.reason, "allowPartial" => p.allow_partial, "requestId" => request})
                    .await?,
            ));
        }
        Ok(Reply(
            TICKET_REWARD
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {"points" => p.points, "reason" => p.reason, "requestId" => request})
                .await?,
        ))
    }

    /// 删除工单（不可恢复）。
    #[tool(meta = kind::destructive())]
    async fn tickets_delete(&self, Parameters(p): Parameters<TicketParams>) -> ToolResult {
        Ok(Reply(TICKET_DELETE.at(path! {"ticketId" => p.ticket_id}).await?))
    }

    /// 工单统计：各状态数量、SLA、满意度；可附带趋势与受理人排行、我的待办数。
    #[tool(meta = kind::read())]
    async fn tickets_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        let appid = appid(&p.app).await?;
        let mut result = Map::new();
        result.insert("stats".into(), STATS.call().query(q! {"appid" => appid, "kind" => p.kind}).await?);
        result.insert("workbench".into(), WORKBENCH.call().await?);
        if p.trend_days != 0 {
            result.insert("trend".into(), TREND.call().query(q! {"appid" => appid, "days" => p.trend_days}).await?);
        }
        if p.agents {
            result.insert("agents".into(), AGENTS.call().query(q! {"appid" => appid, "limit" => 20}).await?);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 工单配置：元数据（状态 / 优先级枚举）、分类、处理组、SLA 策略、快捷回复。
    #[tool(meta = kind::read())]
    async fn tickets_config(&self, Parameters(p): Parameters<ConfigParams>) -> ToolResult {
        let appid = appid(&p.app).await?;
        let value = match p.section.as_str() {
            "metadata" => METADATA.call().await?,
            "categories" => {
                let enabled = p.enabled_only.then_some("true");
                CATEGORIES.call().query(q! {"appid" => appid, "kind" => p.kind, "enabled" => enabled}).await?
            }
            "groups" => GROUPS.call().query(q! {"appid" => appid}).await?,
            "sla_policies" => SLA_POLICIES.call().query(q! {"appid" => appid}).await?,
            _ => QUICK_REPLIES.call().query(q! {"appid" => appid}).await?,
        };
        Ok(Reply(value))
    }

    /// 新建或修改工单分类。
    #[tool(meta = kind::write())]
    async fn tickets_save_category(&self, Parameters(p): Parameters<SaveCategoryParams>) -> ToolResult {
        let payload = body! {
            "appid" => appid(&p.app).await?, "key" => p.key, "kind" => p.kind, "name" => p.name,
            "description" => p.description, "parentId" => p.parent_id, "defaultGroupId" => p.default_group_id,
            "defaultPriority" => p.default_priority, "slaPolicyId" => p.sla_policy_id, "sort" => p.sort,
            "enabled" => p.enabled, "userSubmittable" => p.user_submittable, "formSchema" => p.form_schema,
            "proposal" => p.proposal,
        };
        let value = match p.category_id {
            Some(id) => CATEGORY_UPDATE.at(path! {"id" => id}).body(payload).await?,
            None => CATEGORY_CREATE.call().body(payload).await?,
        };
        Ok(Reply(value))
    }

    /// 新建或修改工单处理组，可同时设置成员。
    #[tool(meta = kind::write())]
    async fn tickets_save_group(&self, Parameters(p): Parameters<SaveGroupParams>) -> ToolResult {
        let payload = body! {
            "appid" => appid(&p.app).await?, "key" => p.key, "name" => p.name, "description" => p.description,
            "assignStrategy" => p.assign_strategy, "enabled" => p.enabled,
        };
        let saved = match p.group_id {
            Some(id) => GROUP_UPDATE.at(path! {"id" => id}).body(payload).await?,
            None => GROUP_CREATE.call().body(payload).await?,
        };
        let Some(members) = p.members else {
            return Ok(Reply(saved));
        };
        let target = match p.group_id {
            Some(id) => json!(id),
            None => saved.get("id").cloned().unwrap_or(Value::Null),
        };
        if !truthy(&target) {
            fail!("处理组已保存，但没拿到 ID，无法设置成员；请用 tickets_config 查到 ID 后重试");
        }
        let members = GROUP_MEMBERS.at(path! {"id" => target}).body(json!({"members": members})).await?;
        Ok(Reply(json!({"group": saved, "members": members})))
    }

    /// 新建或修改 SLA 策略。
    #[tool(meta = kind::write())]
    async fn tickets_save_sla_policy(&self, Parameters(p): Parameters<SaveSlaPolicyParams>) -> ToolResult {
        let payload = body! {
            "appid" => appid(&p.app).await?, "name" => p.name, "description" => p.description,
            "firstResponseMinutes" => p.first_response_minutes, "resolveMinutes" => p.resolve_minutes,
            "warnRatio" => p.warn_ratio, "businessHours" => p.business_hours, "enabled" => p.enabled,
        };
        let value = match p.policy_id {
            Some(id) => SLA_UPDATE.at(path! {"id" => id}).body(payload).await?,
            None => SLA_CREATE.call().body(payload).await?,
        };
        Ok(Reply(value))
    }

    /// 新建或修改快捷回复。
    #[tool(meta = kind::write())]
    async fn tickets_save_quick_reply(&self, Parameters(p): Parameters<SaveQuickReplyParams>) -> ToolResult {
        let payload = body! {
            "appid" => appid(&p.app).await?, "title" => p.title, "content" => p.content,
            "categoryId" => p.category_id, "private" => p.private, "sort" => p.sort, "enabled" => p.enabled,
        };
        let value = match p.reply_id {
            Some(id) => QUICK_REPLY_UPDATE.at(path! {"id" => id}).body(payload).await?,
            None => QUICK_REPLY_CREATE.call().body(payload).await?,
        };
        Ok(Reply(value))
    }

    /// 删除工单分类、处理组、SLA 策略或快捷回复。
    #[tool(meta = kind::destructive())]
    async fn tickets_delete_config(&self, Parameters(p): Parameters<DeleteConfigParams>) -> ToolResult {
        let route = match p.section.as_str() {
            "category" => CATEGORY_DELETE,
            "group" => GROUP_DELETE,
            "sla_policy" => SLA_DELETE,
            "quick_reply" => QUICK_REPLY_DELETE,
            other => fail!("未知的配置类型：{other}"),
        };
        Ok(Reply(route.at(path! {"id" => p.config_id}).await?))
    }

    /// 工单排队：策略（开关、通道、提前量、自动派单、上限）与队列现状（在排数、各通道数量、等得最久、近 24 小时出队与平均等待、
    /// 预计等待、按处理顺序的在排单、处理人负载）。
    #[tool(meta = kind::read())]
    async fn tickets_queue(&self, Parameters(p): Parameters<QueueParams>) -> ToolResult {
        let appid = app_id_of(&p.app).await?;
        if p.policy_only {
            return Ok(Reply(QUEUE_POLICY.call().query(q! {"appid" => appid}).await?));
        }
        Ok(Reply(QUEUE.call().query(q! {"appid" => appid, "kind" => p.kind, "limit" => p.limit}).await?))
    }

    /// 新功能提议：公开分类下的反馈，同应用的用户投票 7 天，期满想要多于不想要进「待做」，否则不再公开。
    /// 每项是反馈工单加 proposal 区块（wantCount、unwantCount、votingEndsAt、phase、public）；phases 是各阶段条数。
    /// 以 proposal.phase 为准。修改阶段用 tickets_set_proposal_phase，私下回复用 tickets_reply。
    #[tool(meta = kind::read())]
    async fn tickets_proposals(&self, Parameters(p): Parameters<ProposalsParams>) -> ToolResult {
        let appid = appid(&p.app).await?;
        Ok(Reply(
            PROPOSALS
                .call()
                .query(
                    q! {"appid" => appid, "phase" => p.phase, "sort" => p.sort, "page" => p.page, "limit" => p.limit},
                )
                .await?,
        ))
    }

    /// 修改新功能提议阶段，返回更新后的提议详情。公开范围和投票期限随阶段变化。
    #[tool(meta = kind::write())]
    async fn tickets_set_proposal_phase(&self, Parameters(p): Parameters<ProposalPhaseParams>) -> ToolResult {
        if !matches!(p.phase.as_str(), "voting" | "planned" | "done" | "declined" | "closed") {
            fail!("无效的提议阶段");
        }
        Ok(Reply(
            PROPOSAL_PHASE
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {"phase" => p.phase, "note" => p.note})
                .await?,
        ))
    }

    /// 一条新功能提议下的评论：作者（authorType user / admin，用户评论带 userId 与此刻的昵称）、身份（role：author 提议人 / official 官方）、
    /// 配图、赞数、举报数。canComment 是此刻能不能发官方评论（投票中与待做阶段可以，已上线与不再公开的只能看）。
    #[tool(meta = kind::read())]
    async fn tickets_proposal_comments(&self, Parameters(p): Parameters<ProposalCommentsParams>) -> ToolResult {
        let reported = p.reported.then_some("true");
        Ok(Reply(
            PROPOSAL_COMMENTS
                .at(path! {"ticketId" => p.ticket_id})
                .query(q! {"sort" => p.sort, "reported" => reported, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 以官方身份在新功能提议下发评论：所有能看到这条提议的用户都看得到，用户端以应用名署名、标为「官方」、置顶。
    /// 只在投票中与待做阶段可以发（否则 40987）。发出前先让用户确认内容。
    #[tool(meta = kind::write())]
    async fn tickets_proposal_comment(&self, Parameters(p): Parameters<ProposalCommentParams>) -> ToolResult {
        Ok(Reply(
            PROPOSAL_COMMENT_CREATE
                .at(path! {"ticketId" => p.ticket_id})
                .body(body! {"content" => p.content, "quoteId" => p.quote_id})
                .await?,
        ))
    }

    /// 删除新功能提议下的一条评论（用户的或官方的），赞、举报与配图随之删除，时间线留一条记录。删除前先向用户复述并确认。
    #[tool(meta = kind::destructive())]
    async fn tickets_delete_proposal_comment(
        &self,
        Parameters(p): Parameters<DeleteProposalCommentParams>,
    ) -> ToolResult {
        Ok(Reply(PROPOSAL_COMMENT_DELETE.at(path! {"ticketId" => p.ticket_id, "commentId" => p.comment_id}).await?))
    }

    /// 修改应用的排队策略（整体覆盖，先用 tickets_queue policy_only=true 读出现值再改）。开启时已在待受理、无人认领的单会被补进队列，
    /// 改动后全部在排单按新规则重排；开了自动派单会立刻派一轮。需要该应用的 ticket:manage。
    #[tool(meta = kind::write())]
    async fn tickets_save_queue_policy(&self, Parameters(p): Parameters<SaveQueuePolicyParams>) -> ToolResult {
        let appid = app_id_of(&p.app).await?;
        let levels: Vec<Value> = p
            .levels
            .iter()
            .map(|level| json!({"tierId": level.tier_id, "label": level.label, "boostMinutes": level.boost_minutes}))
            .collect();
        Ok(Reply(
            QUEUE_POLICY_SAVE
                .call()
                .query(q! {"appid" => appid})
                .body(body! {
                    "appid" => appid, "enabled" => p.enabled, "kinds" => p.kinds, "mode" => p.mode,
                    "levels" => levels, "baseLabel" => p.base_label, "priorityBoost" => p.priority_boost,
                    "autoDispatch" => p.auto_dispatch, "agentCapacity" => p.agent_capacity,
                    "maxLength" => p.max_length, "showPosition" => p.show_position,
                    "showEstimate" => p.show_estimate, "notice" => p.notice,
                })
                .await?,
        ))
    }

    /// 排队操作：领取下一张（交给当前密钥代表的管理员）、立即派单、置顶 / 取消置顶。
    #[tool(meta = kind::write())]
    async fn tickets_queue_action(&self, Parameters(p): Parameters<QueueActionParams>) -> ToolResult {
        if p.action == "pin" || p.action == "unpin" {
            let Some(ticket_id) = p.ticket_id else {
                fail!("置顶需要 ticket_id");
            };
            return Ok(Reply(
                QUEUE_PIN.at(path! {"ticketId" => ticket_id}).body(body! {"pinned" => p.action == "pin"}).await?,
            ));
        }
        if p.app.is_empty() {
            fail!("claim / dispatch 需要 app");
        }
        let appid = app_id_of(&p.app).await?;
        if p.action == "claim" {
            return Ok(Reply(QUEUE_CLAIM.call().body(body! {"appid" => appid, "kind" => p.kind}).await?));
        }
        Ok(Reply(QUEUE_DISPATCH.call().body(body! {"appid" => appid}).await?))
    }
}
