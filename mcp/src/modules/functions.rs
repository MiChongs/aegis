//! 远程函数：能力目录、函数增改删、静态检查与试跑、版本发布激活与回滚、真实调用、调用审计与重放、运行统计与全景、触发器与触发任务、KV、调用密钥。
//!
//! 远程函数是挂在单个应用下的服务端自定义 API。三种运行时：script（控制台里写的 JavaScript，按声明的能力读写平台数据）、
//! wasm（上传的纯计算模块）、http（转发到接入方自建的 HTTPS 端点，双向 Ed25519 签名）。接入方用用户令牌或 afk_ 函数密钥调用
//! /api/apps/:appkey/functions/:name/invoke，只会解析到「已启用且有激活版本」的那一版。
//!
//! 写脚本的流程：functions_catalog 看能力（capabilities、groups）、平台事件（triggerEvents）、可发物品（grantItems）、额度与模板 →
//! functions_create 建函数并声明能力 → 写脚本 → functions_analyze 静态检查 → functions_test 试跑（读是真的、写只记录）→
//! functions_publish_version 发布（不可修改）→ functions_activate_version 激活（回滚就是激活旧版本）。
//! 脚本对用户的写操作一律锁定到当前调用者；整个脚本不是一个事务，中途失败不回滚先前的写入。
//!
//! 权限：读需要 app:read，其余（含静态检查、试跑与重放）需要 app:write。

use std::borrow::Cow;
use std::fmt;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::{JsonSchema, Schema, SchemaGenerator, json_schema};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolError, ToolResult, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/function-catalog";
    OVERVIEW = GET "/api/admin/apps/:appkey/function-overview";
    APP_TRIGGERS = GET "/api/admin/apps/:appkey/function-triggers";
    FUNCTIONS = GET "/api/admin/apps/:appkey/functions";
    FUNCTION_CREATE = POST "/api/admin/apps/:appkey/functions";
    FUNCTION = GET "/api/admin/apps/:appkey/functions/:functionName";
    FUNCTION_UPDATE = PUT "/api/admin/apps/:appkey/functions/:functionName";
    FUNCTION_DELETE = DELETE "/api/admin/apps/:appkey/functions/:functionName";
    VERSIONS = GET "/api/admin/apps/:appkey/functions/:functionName/versions";
    VERSION_CREATE = POST "/api/admin/apps/:appkey/functions/:functionName/versions";
    VERSION = GET "/api/admin/apps/:appkey/functions/:functionName/versions/:version";
    VERSION_DELETE = DELETE "/api/admin/apps/:appkey/functions/:functionName/versions/:version";
    VERSION_ACTIVATE = POST "/api/admin/apps/:appkey/functions/:functionName/versions/:version/activate";
    ANALYZE = POST "/api/admin/apps/:appkey/functions/:functionName/analyze";
    TEST = POST "/api/admin/apps/:appkey/functions/:functionName/test";
    INVOKE = POST "/api/admin/apps/:appkey/functions/:functionName/invoke";
    INVOCATIONS = GET "/api/admin/apps/:appkey/functions/:functionName/invocations";
    INVOCATION = GET "/api/admin/apps/:appkey/functions/:functionName/invocations/:invocationId";
    INVOCATION_REPLAY = POST "/api/admin/apps/:appkey/functions/:functionName/invocations/:invocationId/replay";
    STATS = GET "/api/admin/apps/:appkey/functions/:functionName/stats";
    TRIGGERS = GET "/api/admin/apps/:appkey/functions/:functionName/triggers";
    TRIGGER_CREATE = POST "/api/admin/apps/:appkey/functions/:functionName/triggers";
    TRIGGER_UPDATE = PUT "/api/admin/apps/:appkey/functions/:functionName/triggers/:triggerId";
    TRIGGER_DELETE = DELETE "/api/admin/apps/:appkey/functions/:functionName/triggers/:triggerId";
    TRIGGER_FIRE = POST "/api/admin/apps/:appkey/functions/:functionName/triggers/:triggerId/fire";
    TRIGGER_JOBS = GET "/api/admin/apps/:appkey/functions/:functionName/trigger-jobs";
    TRIGGER_JOB_RETRY = POST "/api/admin/apps/:appkey/functions/:functionName/trigger-jobs/:jobId/retry";
    KV = GET "/api/admin/apps/:appkey/function-kv";
    KV_DELETE = DELETE "/api/admin/apps/:appkey/function-kv";
    KEYS = GET "/api/admin/apps/:appkey/function-keys";
    KEY_CREATE = POST "/api/admin/apps/:appkey/function-keys";
    KEY_REVOKE = DELETE "/api/admin/apps/:appkey/function-keys/:keyId";
}

/// 带长度与格式约束的字符串参数（函数名、版本号）。
macro_rules! pattern_param {
    ($(#[$doc:meta])* $name:ident, $description:literal, $pattern:literal) => {
        $(#[$doc])*
        #[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
        #[serde(transparent)]
        pub struct $name(pub String);

        impl fmt::Display for $name {
            fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(&self.0)
            }
        }

        impl JsonSchema for $name {
            fn inline_schema() -> bool {
                true
            }
            fn schema_name() -> Cow<'static, str> {
                stringify!($name).into()
            }
            fn json_schema(_: &mut SchemaGenerator) -> Schema {
                json_schema!({
                    "type": "string",
                    "description": $description,
                    "minLength": 1,
                    "maxLength": 64,
                    "pattern": $pattern,
                })
            }
        }
    };
}

pattern_param!(
    /// 函数名。
    FunctionName,
    "函数名（functions_list 结果里的 name；小写字母开头，可含数字与 . _ -）",
    r"^[a-z][a-z0-9]*(?:[._-][a-z0-9]+)*$"
);
pattern_param!(
    /// 版本号。
    Version,
    "版本号（如 1.0.0；functions_versions 结果里的 version）",
    r"^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$"
);

fn default_runtime() -> String {
    "script".into()
}

fn default_window() -> i64 {
    24
}

fn default_app_scope() -> String {
    "app".into()
}

/// 空串转 None（不去首尾空白；与「x or None」一致）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// 取当前激活版本的脚本正文（analyze / test 不给 source 时用）。
async fn active_source(app: &AppRef, function_name: &FunctionName) -> Result<String, ToolError> {
    let function = FUNCTION.at(path! {"appkey" => app, "functionName" => function_name}).await?;
    let active = match function.get("activeVersion") {
        None | Some(Value::Null) => None,
        Some(Value::String(text)) if text.is_empty() => None,
        Some(Value::Bool(false)) => None,
        Some(Value::String(text)) => Some(text.clone()),
        Some(other) => Some(other.to_string()),
    };
    let Some(active) = active else {
        return Err(ToolError::new(format!("函数 {function_name} 还没有激活版本，请直接传 source")));
    };
    let detail = VERSION.at(path! {"appkey" => app, "functionName" => function_name, "version" => active}).await?;
    match detail.get("source").and_then(Value::as_str) {
        Some(source) if !source.is_empty() => Ok(source.to_owned()),
        _ => Err(ToolError::new(format!("激活版本 {active} 没有脚本正文（不是 script 运行时？），请直接传 source"))),
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    pub app: AppRef,
    /// 统计最近 N 小时（≤168）
    #[serde(default = "default_window")]
    #[schemars(range(min = 1, max = 168))]
    pub window_hours: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FunctionParams {
    pub app: AppRef,
    pub function_name: FunctionName,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    pub app: AppRef,
    pub name: FunctionName,
    /// script 控制台写 JavaScript（能读写平台数据，主路径）/ wasm 纯计算模块 / http 转发到自建 HTTPS 端点
    #[serde(default = "default_runtime")]
    #[schemars(extend("enum" = ["script", "wasm", "http"]))]
    pub runtime: String,
    /// 函数说明
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: String,
    /// 声明的能力（functions_catalog 的 capabilities[].key，如 user.read / points.write / kv.write / rights.grant）。没声明的能力在脚本里根本不会被绑定。rights.grant / vip.write / wallet.write / user.write / email.send / http.fetch 等高风险能力（目录里 risk=high 的）勾选前先向用户确认
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub capabilities: Option<Vec<String>>,
    /// 单次执行超时毫秒（10–30000，默认 500）
    #[serde(default)]
    #[schemars(range(min = 10, max = 30000))]
    pub timeout_ms: Option<i64>,
    /// 字节上限（留空用默认）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_request_bytes: Option<i64>,
    /// 字节上限（留空用默认）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_response_bytes: Option<i64>,
    /// 单实例同时执行上限（1–64，默认 8；超出返回 42990）
    #[serde(default)]
    #[schemars(range(min = 1, max = 64))]
    pub max_concurrency: Option<i64>,
    /// 每分钟调用上限（跨实例准确，0 为不限；超出返回 42991）
    #[serde(default)]
    #[schemars(range(min = 0, max = 600000))]
    pub rate_limit_per_min: Option<i64>,
    /// 函数配置（JSON 对象，≤32KB），脚本里读作 aegis.config；改了立即生效、不必发版。永不下发给接入方
    #[serde(default)]
    pub config: Option<Map<String, Value>>,
    /// 入参契约（JSON Schema 对象，{} 为不约束）：调用入口先按它校验 input，接入方能看到
    #[serde(default)]
    pub input_schema: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 函数说明
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub description: Option<String>,
    /// draft 草稿 / active 启用（接入方可调）/ disabled 停用（立即拒绝全部调用）
    #[serde(default)]
    #[schemars(extend("enum" = ["draft", "active", "disabled", null]))]
    pub status: Option<String>,
    /// 新的能力清单（整体替换；传空数组即收回全部能力）。高风险能力先向用户确认
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub capabilities: Option<Vec<String>>,
    /// 单次执行超时毫秒（10–30000，默认 500）
    #[serde(default)]
    #[schemars(range(min = 10, max = 30000))]
    pub timeout_ms: Option<i64>,
    /// 字节上限（留空用默认）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_request_bytes: Option<i64>,
    /// 字节上限（留空用默认）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_response_bytes: Option<i64>,
    /// 单实例同时执行上限（1–64，默认 8；超出返回 42990）
    #[serde(default)]
    #[schemars(range(min = 1, max = 64))]
    pub max_concurrency: Option<i64>,
    /// 每分钟调用上限（跨实例准确，0 为不限；超出返回 42991）
    #[serde(default)]
    #[schemars(range(min = 0, max = 600000))]
    pub rate_limit_per_min: Option<i64>,
    /// 新的函数配置（整体替换，JSON 对象），改完立即生效
    #[serde(default)]
    pub config: Option<Map<String, Value>>,
    /// 新的入参契约（整体替换，JSON Schema 对象）
    #[serde(default)]
    pub input_schema: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AnalyzeParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 脚本正文（JavaScript，入口为同步的 function handle(ctx)，≤256KB）；留空则用当前激活版本的正文
    #[serde(default)]
    #[schemars(length(max = 262144))]
    pub source: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TestParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 脚本正文（JavaScript，入口为同步的 function handle(ctx)，≤256KB）；留空则用当前激活版本的正文
    #[serde(default)]
    #[schemars(length(max = 262144))]
    pub source: String,
    /// ctx.input（JSON 对象）
    #[serde(default)]
    pub input: Option<Map<String, Value>>,
    /// 本次试跑用的 aegis.config（不给则用函数当前配置）
    #[serde(default)]
    pub config: Option<Map<String, Value>>,
    /// 以这个应用用户的身份执行（管理端用户 ID）；脚本里 aegis.user 等用户级能力锁定到他
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub as_user_id: Option<i64>,
    /// 本次试跑超时毫秒
    #[serde(default)]
    #[schemars(range(min = 10, max = 30000))]
    pub timeout_ms: Option<i64>,
    /// 模拟触发器拉起（ctx.trigger）：event 平台事件 / schedule 定时；留空为普通调用
    #[serde(default)]
    #[schemars(extend("enum" = ["", "event", "schedule"]))]
    pub trigger_kind: String,
    /// trigger_kind=event 时的事件键（functions_catalog 的 triggerEvents[].key，如 user.registered）
    #[serde(default)]
    pub trigger_event: String,
    /// trigger_kind=schedule 时的 Cron
    #[serde(default)]
    pub trigger_cron: String,
    /// ctx.trigger.data（事件字段，如签到 {consecutiveDays: 7}）
    #[serde(default)]
    pub trigger_data: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct VersionParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    pub version: Version,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PublishVersionParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    pub version: Version,
    /// script 运行时：脚本正文（≤256KB）
    #[serde(default)]
    #[schemars(length(max = 262144))]
    pub source: String,
    /// 版本备注（改了什么）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub notes: String,
    /// http 运行时：HTTPS 端点地址
    #[serde(default)]
    pub endpoint_url: String,
    /// http 运行时：端点响应签名的 Ed25519 公钥
    #[serde(default)]
    pub response_public_key: String,
    /// wasm 运行时：模块的 Base64（≤2MB）
    #[serde(default)]
    pub wasm_base64: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InvokeParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// ctx.input（JSON 对象，须满足入参契约）
    #[serde(default)]
    pub input: Option<Map<String, Value>>,
    /// 以这个应用用户的身份执行（管理端用户 ID）；脚本里 aegis.user 等用户级能力锁定到他
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub as_user_id: Option<i64>,
    /// 幂等键：同一 eventId 重复调用直接返回已有结果、不会二次执行；留空自动生成
    #[serde(default)]
    pub event_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InvocationsParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 只看这种结果，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "success", "error", "running"]))]
    pub status: String,
    /// 调用者：user 用户令牌 / app 函数密钥 / admin 管理员 / event 事件 / schedule 定时 / function 其他函数
    #[serde(default)]
    #[schemars(extend("enum" = ["", "user", "app", "admin", "event", "schedule", "function"]))]
    pub caller_type: String,
    /// 来源，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "api", "event", "schedule", "console", "function"]))]
    pub source: String,
    /// 按 eventId 精确查
    #[serde(default)]
    pub event_id: String,
    /// 只看这个触发器拉起的
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub trigger_id: Option<i64>,
    /// 只看这个调用者（用户 ID 或密钥 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub caller_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InvocationParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 调用记录 ID（functions_invocations 结果里的 id）
    #[schemars(range(min = 1))]
    pub invocation_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 统计最近 N 小时（≤720）
    #[serde(default = "default_window")]
    #[schemars(range(min = 1, max = 720))]
    pub window_hours: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TriggersParams {
    pub app: AppRef,
    /// 只看这个函数的触发器；留空列出整个应用的（并附平台事件目录）
    #[serde(default)]
    pub function_name: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateTriggerParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// event 平台事件发生时拉起 / schedule 按 Cron 定时拉起
    #[schemars(extend("enum" = ["event", "schedule"]))]
    pub kind: String,
    /// kind=event：事件键（functions_catalog 的 triggerEvents[].key：user.registered / user.login / user.signin / payment.completed ……）
    #[serde(default)]
    pub event: String,
    /// kind=schedule：五段 Cron（如 "0 9 * * *"）或 @daily 等描述符
    #[serde(default)]
    pub cron: String,
    /// kind=schedule：IANA 时区（如 Asia/Shanghai），留空用默认
    #[serde(default)]
    pub timezone: String,
    /// 触发器说明
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 每次触发固定带上的 ctx.input（JSON 对象，须满足入参契约）
    #[serde(default)]
    pub input: Option<Map<String, Value>>,
    /// 建好即启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateTriggerParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 触发器 ID（functions_triggers 结果里的 id）
    #[schemars(range(min = 1))]
    pub trigger_id: i64,
    /// 新的事件键（仅事件触发器），留空不改
    #[serde(default)]
    pub event: String,
    /// 新的 Cron（仅定时触发器），留空不改
    #[serde(default)]
    pub cron: String,
    /// 新的时区（仅定时触发器），留空不改
    #[serde(default)]
    pub timezone: String,
    /// 触发器说明
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 新的固定入参（整体替换），不传不改
    #[serde(default)]
    pub input: Option<Map<String, Value>>,
    /// 启用或停用，不传不改
    #[serde(default)]
    pub enabled: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TriggerParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 触发器 ID（functions_triggers 结果里的 id）
    #[schemars(range(min = 1))]
    pub trigger_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TriggerFireParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 触发器 ID（functions_triggers 结果里的 id）
    #[schemars(range(min = 1))]
    pub trigger_id: i64,
    /// 事件触发器必填：模拟这个应用用户发生了该事件（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 事件数据 ctx.trigger.data（如 {orderId, amount}）
    #[serde(default)]
    pub data: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TriggerJobsParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 只看这个触发器
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub trigger_id: Option<i64>,
    /// pending 排队或等待重试 / running / succeeded / failed 重试用尽，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pending", "running", "succeeded", "failed"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RetryTriggerJobParams {
    pub app: AppRef,
    pub function_name: FunctionName,
    /// 触发任务 ID（functions_trigger_jobs 结果里的 id）
    #[schemars(range(min = 1))]
    pub job_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct KvParams {
    pub app: AppRef,
    /// app 应用级 / user 用户级，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "app", "user"]))]
    pub scope: String,
    /// scope=user 时只看这个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub scope_id: Option<i64>,
    /// 键前缀
    #[serde(default)]
    pub prefix: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteKvParams {
    pub app: AppRef,
    /// 要删的键
    #[schemars(length(min = 1, max = 128))]
    pub key: String,
    /// app 应用级共享（aegis.kv）/ user 按用户隔离（aegis.kv.user）
    #[serde(default = "default_app_scope")]
    #[schemars(extend("enum" = ["app", "user"]))]
    pub scope: String,
    /// scope=user 时的用户 ID（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub scope_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateKeyParams {
    pub app: AppRef,
    /// 密钥名称（用在哪）
    #[schemars(length(min = 1, max = 64))]
    pub name: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeKeyParams {
    pub app: AppRef,
    /// 密钥 ID（functions_keys 结果里的 id）
    #[schemars(range(min = 1))]
    pub key_id: i64,
}

#[tool_router(router = functions_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 目录与全景 ──

    /// 远程函数的能力目录、平台事件、可发物品、额度与模板；写脚本、声明能力、建触发器之前先看它。
    ///
    /// capabilities（能力键、注入的 SDK 对象、风险档 risk、是否需要用户身份）、groups（能力分组）、
    /// triggerEvents（可订阅的平台事件及事件字段）、grantItems（rights.grant 可发的物品）、limits（SDK 调用次数、写次数、出站、
    /// 正文、KV、配置等额度）、templates（内置脚本模板，含契约与样例）与 SDK 类型声明。
    #[tool(meta = kind::read())]
    async fn functions_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 应用下全部函数的运行全景：调用量、成功率、来源分布、触发器积压，以及「为什么调不通」。
    ///
    /// 含各函数状态与激活版本、耗时、按来源（api / event / schedule / console / function）分布、触发器与积压的触发任务、
    /// 未启用或没有激活版本等原因。
    #[tool(meta = kind::read())]
    async fn functions_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"windowHours" => p.window_hours}).await?))
    }

    // ── 函数 ──

    /// 函数列表：名称、说明、运行时（script / wasm / http）、状态（draft / active / disabled）、激活版本、声明的能力与闸门。
    #[tool(meta = kind::read())]
    async fn functions_list(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(FUNCTIONS.at(path! {"appkey" => p.app}).await?))
    }

    /// 一个函数的完整定义：能力、超时与并发 / 频次闸门、函数配置 config、入参契约 inputSchema（及生成的 TypeScript 类型）、激活版本。
    #[tool(meta = kind::read())]
    async fn functions_get(&self, Parameters(p): Parameters<FunctionParams>) -> ToolResult {
        Ok(Reply(FUNCTION.at(path! {"appkey" => p.app, "functionName" => p.function_name}).await?))
    }

    /// 新建函数（草稿，没有版本，接入方还调不到）。名字建好后不能改。
    ///
    /// 之后：写脚本 → functions_analyze → functions_test → functions_publish_version → functions_activate_version，
    /// 再用 functions_update 把状态改为 active 才对接入方开放。能力只声明脚本真正用到的；高风险能力先向用户确认。
    #[tool(meta = kind::write())]
    async fn functions_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        Ok(Reply(
            FUNCTION_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "name" => p.name, "description" => p.description, "runtime" => p.runtime, "capabilities" => p.capabilities,
                    "timeoutMs" => p.timeout_ms, "maxRequestBytes" => p.max_request_bytes, "maxResponseBytes" => p.max_response_bytes,
                    "maxConcurrency" => p.max_concurrency, "rateLimitPerMin" => p.rate_limit_per_min, "config" => p.config,
                    "inputSchema" => p.input_schema,
                })
                .await?,
        ))
    }

    /// 修改函数：只传要改的字段，其余不变。改动对之后的每次调用立即生效（不需要发新版本）。
    ///
    /// 启用 / 停用、收回能力、改闸门都直接影响线上调用：执行前向用户复述改动。
    #[tool(meta = kind::write())]
    async fn functions_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        let request = body! {
            "description" => p.description, "status" => p.status, "capabilities" => p.capabilities, "timeoutMs" => p.timeout_ms,
            "maxRequestBytes" => p.max_request_bytes, "maxResponseBytes" => p.max_response_bytes,
            "maxConcurrency" => p.max_concurrency, "rateLimitPerMin" => p.rate_limit_per_min, "config" => p.config,
            "inputSchema" => p.input_schema,
        };
        if request.as_object().is_none_or(Map::is_empty) {
            fail!("没有要修改的字段");
        }
        Ok(Reply(FUNCTION_UPDATE.at(path! {"appkey" => p.app, "functionName" => p.function_name}).body(request).await?))
    }

    /// 删除函数及其全部版本与触发器（不可恢复），接入方此后调用一律失败。只想暂停用 functions_update(status=disabled)。执行前先向用户确认函数名。
    #[tool(meta = kind::destructive())]
    async fn functions_delete(&self, Parameters(p): Parameters<FunctionParams>) -> ToolResult {
        Ok(Reply(FUNCTION_DELETE.at(path! {"appkey" => p.app, "functionName" => p.function_name}).await?))
    }

    // ── 检查与试跑 ──

    /// 静态检查脚本（不执行、无副作用），返回带行列的诊断；只有 error 挡发布。
    ///
    /// 检查语法、handle 入口、async、用了没声明的能力（指名该补哪一项）、禁用全局、拼错的成员、
    /// 危险写法、无出口循环、声明了没用的能力。发布走的是同一套判定。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn functions_analyze(&self, Parameters(p): Parameters<AnalyzeParams>) -> ToolResult {
        let source = if p.source.trim().is_empty() { active_source(&p.app, &p.function_name).await? } else { p.source };
        Ok(Reply(
            ANALYZE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .body(json!({"source": source}))
                .await?,
        ))
    }

    /// 试跑脚本：不建版本、不写调用审计、不产生真实副作用，发布前必跑。
    ///
    /// 读是真的（查真实用户、KV、会员），写只记录为 simulated effect，非 GET 出站请求跳过。用函数已声明的能力（不能临时加）。失败也正常返回，看 ok、error、errorLine、stack、logs、effects。
    /// source 留空则试跑当前激活版本。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn functions_test(&self, Parameters(p): Parameters<TestParams>) -> ToolResult {
        let source = if p.source.trim().is_empty() { active_source(&p.app, &p.function_name).await? } else { p.source };
        if p.trigger_kind.is_empty()
            && (!p.trigger_event.is_empty()
                || !p.trigger_cron.is_empty()
                || p.trigger_data.as_ref().is_some_and(|data| !data.is_empty()))
        {
            fail!("给了 trigger_event / trigger_cron / trigger_data 时需要 trigger_kind");
        }
        if p.trigger_kind == "event" && p.trigger_event.trim().is_empty() {
            fail!("trigger_kind=event 需要 trigger_event");
        }
        let trigger = (!p.trigger_kind.is_empty()).then(|| {
            body! {
                "kind" => p.trigger_kind, "event" => non_empty(&p.trigger_event), "cron" => non_empty(&p.trigger_cron),
                "data" => p.trigger_data,
            }
        });
        Ok(Reply(
            TEST.at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .body(body! {
                    "source" => source, "input" => p.input.unwrap_or_default(), "config" => p.config, "asUserId" => p.as_user_id,
                    "timeoutMs" => p.timeout_ms, "trigger" => trigger,
                })
                .await?,
        ))
    }

    // ── 版本 ──

    /// 版本列表（新的在前）：版本号、产物摘要、备注、发布人、时间、是否激活。正文用 functions_get_version 取。
    #[tool(meta = kind::read())]
    async fn functions_versions(&self, Parameters(p): Parameters<FunctionParams>) -> ToolResult {
        Ok(Reply(VERSIONS.at(path! {"appkey" => p.app, "functionName" => p.function_name}).await?))
    }

    /// 一个版本的详情，含脚本正文 source（仅管理端可见）。改脚本时先取回当前版本正文再改。
    #[tool(meta = kind::read())]
    async fn functions_get_version(&self, Parameters(p): Parameters<VersionParams>) -> ToolResult {
        Ok(Reply(
            VERSION.at(path! {"appkey" => p.app, "functionName" => p.function_name, "version" => p.version}).await?,
        ))
    }

    /// 发布一个新版本（不可修改，版本号不能重复）。script 版本发布前后端会跑一遍静态检查，有 error 直接拒绝。
    ///
    /// 发布不等于生效：调用仍走当前激活版本，要切换用 functions_activate_version。发布前先 functions_analyze 与 functions_test。
    #[tool(meta = kind::write())]
    async fn functions_publish_version(&self, Parameters(p): Parameters<PublishVersionParams>) -> ToolResult {
        if p.source.trim().is_empty() && p.endpoint_url.trim().is_empty() && p.wasm_base64.trim().is_empty() {
            fail!("需要 source（script）、endpoint_url（http）或 wasm_base64（wasm）之一");
        }
        Ok(Reply(
            VERSION_CREATE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .body(body! {
                    "version" => p.version, "source" => or_none(&p.source), "notes" => or_none(&p.notes),
                    "endpointUrl" => non_empty(&p.endpoint_url), "responsePublicKey" => non_empty(&p.response_public_key),
                    "wasmBase64" => non_empty(&p.wasm_base64),
                })
                .await?,
        ))
    }

    /// 激活一个版本（原子切换，之后的每次调用都跑它）；回滚就是重新激活旧版本。立即影响线上调用，执行前向用户确认版本号。
    #[tool(meta = kind::write_idempotent())]
    async fn functions_activate_version(&self, Parameters(p): Parameters<VersionParams>) -> ToolResult {
        Ok(Reply(
            VERSION_ACTIVATE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "version" => p.version})
                .await?,
        ))
    }

    /// 删除一个未激活的版本（不可恢复，激活中的版本删不掉）。删了就不能再回滚到它。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn functions_delete_version(&self, Parameters(p): Parameters<VersionParams>) -> ToolResult {
        Ok(Reply(
            VERSION_DELETE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "version" => p.version})
                .await?,
        ))
    }

    // ── 调用 ──

    /// 以管理员身份真实调用激活版本（来源记为 console），写操作全部真实执行。
    ///
    /// 脚本里的写操作（发积分、开会员、发物品、扣余额、发信……）不能通过本工具撤回。只想看效果用 functions_test。执行前向用户复述函数、身份与入参并取得确认。
    #[tool(meta = kind::write())]
    async fn functions_invoke(&self, Parameters(p): Parameters<InvokeParams>) -> ToolResult {
        Ok(Reply(
            INVOKE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .body(body! {
                    "eventId" => non_empty(&p.event_id), "input" => p.input.unwrap_or_default(), "asUserId" => p.as_user_id,
                })
                .await?,
        ))
    }

    /// 调用审计（新的在前）：eventId、来源、调用者、版本、状态、耗时、错误码与错误。排障先 status=error；详情用 functions_get_invocation。
    #[tool(meta = kind::read())]
    async fn functions_invocations(&self, Parameters(p): Parameters<InvocationsParams>) -> ToolResult {
        Ok(Reply(
            INVOCATIONS
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .query(q! {
                    "status" => p.status, "callerType" => p.caller_type, "source" => p.source, "eventId" => p.event_id.trim(),
                    "triggerId" => p.trigger_id, "callerId" => p.caller_id, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一条调用的完整记录：入参（过大会截断）、输出、脚本日志、实际发生的 effects、SDK 用量、错误与耗时。
    #[tool(meta = kind::read())]
    async fn functions_get_invocation(&self, Parameters(p): Parameters<InvocationParams>) -> ToolResult {
        Ok(Reply(
            INVOCATION
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "invocationId" => p.invocation_id})
                .await?,
        ))
    }

    /// 重放一条调用：用它记录下的入参与身份在当前激活版本上试跑（只记不做，同 functions_test）。修了 bug 后用它核对那条失败调用。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn functions_replay(&self, Parameters(p): Parameters<InvocationParams>) -> ToolResult {
        Ok(Reply(
            INVOCATION_REPLAY
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "invocationId" => p.invocation_id})
                .await?,
        ))
    }

    /// 一个函数的运行状况：调用量、成功率、耗时分位（p50 / p95 / p99）、Top 错误、按小时分桶。
    #[tool(meta = kind::read())]
    async fn functions_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(
            STATS
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .query(q! {"hours" => p.window_hours})
                .await?,
        ))
    }

    // ── 触发器 ──

    /// 触发器列表：种类（event 平台事件 / schedule 定时）、事件或 Cron 与时区、固定入参、启用、下次执行时间、最近触发结果。
    #[tool(meta = kind::read())]
    async fn functions_triggers(&self, Parameters(p): Parameters<TriggersParams>) -> ToolResult {
        if let Some(function_name) = non_empty(&p.function_name) {
            return Ok(Reply(TRIGGERS.at(path! {"appkey" => p.app, "functionName" => function_name}).await?));
        }
        Ok(Reply(APP_TRIGGERS.at(path! {"appkey" => p.app}).await?))
    }

    /// 给函数加一个事件或定时触发器（每个函数最多 16 个），启用后自动真实执行。
    ///
    /// 事件触发器在每个用户发生该事件时以他的身份执行，定时触发器到点执行，
    /// 写操作都是真实的。触发经持久队列执行、失败按退避重试。建之前先用 functions_test 的 trigger_kind 模拟一遍，并向用户确认。
    #[tool(meta = kind::write())]
    async fn functions_create_trigger(&self, Parameters(p): Parameters<CreateTriggerParams>) -> ToolResult {
        let (event, cron, timezone) = (p.event.trim(), p.cron.trim(), p.timezone.trim());
        if p.kind == "event" && event.is_empty() {
            fail!("事件触发器需要 event");
        }
        if p.kind == "schedule" && cron.is_empty() {
            fail!("定时触发器需要 cron");
        }
        if p.kind == "event" && (!cron.is_empty() || !timezone.is_empty()) {
            fail!("事件触发器不用 cron / timezone");
        }
        if p.kind == "schedule" && !event.is_empty() {
            fail!("定时触发器不用 event");
        }
        Ok(Reply(
            TRIGGER_CREATE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .body(body! {
                    "kind" => p.kind, "event" => or_none(event), "cron" => or_none(cron), "timezone" => or_none(timezone),
                    "description" => p.description, "input" => p.input, "enabled" => p.enabled,
                })
                .await?,
        ))
    }

    /// 修改触发器（种类不能改，要换种类请删了重建）。只传要改的字段；说明不传时沿用原值（后端会清空，这里先读后合并）。
    #[tool(meta = kind::write())]
    async fn functions_update_trigger(&self, Parameters(p): Parameters<UpdateTriggerParams>) -> ToolResult {
        let description = match p.description {
            Some(description) => Value::String(description),
            None => {
                let listed = TRIGGERS.at(path! {"appkey" => p.app, "functionName" => p.function_name}).await?;
                let items = match &listed {
                    Value::Object(_) => listed.get("items").cloned().unwrap_or(Value::Null),
                    other => other.clone(),
                };
                let current = items
                    .as_array()
                    .into_iter()
                    .flatten()
                    .find(|item| item.is_object() && item.get("id").and_then(Value::as_i64) == Some(p.trigger_id))
                    .cloned();
                let Some(current) = current else {
                    fail!("函数 {} 下没有 ID 为 {} 的触发器", p.function_name, p.trigger_id);
                };
                match current.get("description") {
                    None | Some(Value::Null) | Some(Value::Bool(false)) => Value::String(String::new()),
                    Some(Value::String(text)) if text.is_empty() => Value::String(String::new()),
                    Some(other) => other.clone(),
                }
            }
        };
        Ok(Reply(
            TRIGGER_UPDATE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "triggerId" => p.trigger_id})
                .body(body! {
                    "event" => non_empty(&p.event), "cron" => non_empty(&p.cron), "timezone" => non_empty(&p.timezone),
                    "description" => description, "input" => p.input, "enabled" => p.enabled,
                })
                .await?,
        ))
    }

    /// 删除触发器（不可恢复），之后不再自动拉起。只想暂停用 functions_update_trigger(enabled=false)。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn functions_delete_trigger(&self, Parameters(p): Parameters<TriggerParams>) -> ToolResult {
        Ok(Reply(
            TRIGGER_DELETE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "triggerId" => p.trigger_id})
                .await?,
        ))
    }

    /// 立即真实执行一次触发器（同步，不是试跑），脚本的写操作真实生效、写调用审计。
    ///
    /// 返回 {ok, eventId, output, effects, error, errorCode}，失败也正常返回、看 ok。只想验证逻辑用 functions_test（带 trigger_kind）。执行前向用户确认。
    #[tool(meta = kind::write())]
    async fn functions_trigger_fire(&self, Parameters(p): Parameters<TriggerFireParams>) -> ToolResult {
        Ok(Reply(
            TRIGGER_FIRE
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "triggerId" => p.trigger_id})
                .body(body! {"userId" => p.user_id, "data" => p.data})
                .await?,
        ))
    }

    /// 触发任务队列（新的在前）：哪个触发器、事件与用户、状态、已试次数、下次重试、最后错误。
    #[tool(meta = kind::read())]
    async fn functions_trigger_jobs(&self, Parameters(p): Parameters<TriggerJobsParams>) -> ToolResult {
        Ok(Reply(
            TRIGGER_JOBS
                .at(path! {"appkey" => p.app, "functionName" => p.function_name})
                .query(q! {"triggerId" => p.trigger_id, "status" => p.status, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 把一个失败的触发任务放回队列重新执行（真实执行，eventId 不变所以已成功的不会重复）。先看 last error，原因未消除时重试仍会失败。
    #[tool(meta = kind::write())]
    async fn functions_retry_trigger_job(&self, Parameters(p): Parameters<RetryTriggerJobParams>) -> ToolResult {
        Ok(Reply(
            TRIGGER_JOB_RETRY
                .at(path! {"appkey" => p.app, "functionName" => p.function_name, "jobId" => p.job_id})
                .await?,
        ))
    }

    // ── KV ──

    /// 浏览脚本的服务端状态 KV（应用级，多个函数共用）：键、值（过长截断）、作用域、过期时间（过期的也列出并标注）。查某个用户的配额计数用 scope=user + scope_id。
    #[tool(meta = kind::read())]
    async fn functions_kv(&self, Parameters(p): Parameters<KvParams>) -> ToolResult {
        Ok(Reply(
            KV.at(path! {"appkey" => p.app})
                .query(q! {
                    "scope" => p.scope, "scopeId" => p.scope_id, "prefix" => p.prefix, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 删除一个 KV 键（不可恢复）。计数、配额、已领取标记被删后，脚本会当作从未发生（如允许再领一次）。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn functions_delete_kv(&self, Parameters(p): Parameters<DeleteKvParams>) -> ToolResult {
        if p.scope == "user" && p.scope_id.unwrap_or(0) == 0 {
            fail!("scope=user 需要 scope_id");
        }
        Ok(Reply(
            KV_DELETE
                .at(path! {"appkey" => p.app})
                .query(q! {"scope" => p.scope, "scopeId" => p.scope_id, "key" => p.key})
                .await?,
        ))
    }

    // ── 调用密钥 ──

    /// 函数调用密钥（afk_ 开头，供接入方服务端调用）列表：名称、前缀、创建人、最近使用、是否已撤销。不含明文。
    #[tool(meta = kind::read())]
    async fn functions_keys(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(KEYS.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建一把函数调用密钥（afk_ 开头），明文只在这次返回、之后取不回。
    ///
    /// 它能以应用身份调用本应用全部已启用函数，只能放在服务端或 Worker Secret，
    /// 不能嵌进网页或安装包。把明文交给用户时提醒立即保存。
    #[tool(meta = kind::write())]
    async fn functions_create_key(&self, Parameters(p): Parameters<CreateKeyParams>) -> ToolResult {
        Ok(Reply(KEY_CREATE.at(path! {"appkey" => p.app}).body(json!({"name": p.name})).await?))
    }

    /// 撤销函数调用密钥（不可恢复），持有它的服务端此后调用一律 401。执行前先向用户确认密钥名称。
    #[tool(meta = kind::destructive())]
    async fn functions_revoke_key(&self, Parameters(p): Parameters<RevokeKeyParams>) -> ToolResult {
        Ok(Reply(KEY_REVOKE.at(path! {"appkey" => p.app, "keyId" => p.key_id}).await?))
    }
}
