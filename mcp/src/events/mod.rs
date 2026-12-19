//! Events 扩展（`io.modelcontextprotocol/events`，SEP-3415）。
//!
//! 事件来自 Aegis 后端的事件出口（`/api/admin/mcp/events`）：工单、反馈、订单、退款、发放、申诉、注销、
//! 崩溃、治理等待处理事项进入队列时，后端在同一事务里记下一条事件，按处理权限点与应用范围对密钥过滤，
//! 带单调游标、可回放。本模块把它按协议提供给客户端：
//!
//! - `events/list`：事件类型目录（来自后端目录，附订阅参数与载荷 schema）；
//! - `events/poll`：轮询，游标原样透传后端游标；
//! - `events/stream`：推送流，向后端长轮询，按心跳间隔发送 `notifications/events/heartbeat`；
//! - `events/subscribe` / `events/unsubscribe`：webhook，Standard Webhooks 签名、端点握手校验、
//!   投递时防 SSRF、有效期、逐条重试与水位游标、失败过多时暂停。

mod stream;
mod upstream;
mod webhook;

use std::sync::Arc;
use std::time::Duration;

use rmcp::model::{CustomRequest, CustomResult, ErrorCode, RequestId};
use rmcp::service::RequestContext;
use rmcp::{ErrorData, RoleServer};
use serde_json::{Map, Value, json};

use crate::client::ApiError;
use crate::config::KEY_PREFIX;
use crate::scope::{Runtime, key_from_headers};
use crate::server::AegisServer;

pub use upstream::{EventType, FetchQuery, FetchResult, UpstreamEvent};

/// 扩展标识。
pub const EXTENSION_ID: &str = "io.modelcontextprotocol/events";
/// 推送通知里携带订阅 ID 的 `_meta` 键。
pub const SUBSCRIPTION_ID_META: &str = "io.modelcontextprotocol/subscriptionId";
/// 每个事件类型都支持的投递方式。
pub const DELIVERY_MODES: [&str; 3] = ["poll", "push", "webhook"];

/// 扩展定义的错误码。
pub mod codes {
    pub const INVALID_PARAMS: i32 = -32602;
    pub const INTERNAL: i32 = -32603;
    pub const NOT_FOUND: i32 = -32023;
    pub const FORBIDDEN: i32 = -32024;
    pub const RESOURCE_EXHAUSTED: i32 = -32025;
    pub const UNSUPPORTED: i32 = -32026;
    pub const CALLBACK_ENDPOINT_ERROR: i32 = -32027;
}

/// 构造扩展错误。
pub fn error(code: i32, message: &str, data: Option<Value>) -> ErrorData {
    ErrorData::new(ErrorCode(code), message.to_owned(), data)
}

pub fn invalid_params(reason: impl Into<String>) -> ErrorData {
    error(codes::INVALID_PARAMS, "InvalidParams", Some(json!({ "reason": reason.into() })))
}

pub fn forbidden(reason: impl Into<String>) -> ErrorData {
    error(codes::FORBIDDEN, "Forbidden", Some(json!({ "reason": reason.into() })))
}

pub fn unknown_event(name: &str) -> ErrorData {
    error(codes::NOT_FOUND, "NotFound", Some(json!({ "kind": "event", "name": name })))
}

/// 后端错误换成协议错误：凭证与权限类为 Forbidden，其余为上游错误。
pub fn from_api(error_value: &ApiError) -> ErrorData {
    if is_permission_error(error_value) {
        return forbidden(error_value.describe());
    }
    match error_value.status {
        404 => error(codes::NOT_FOUND, "NotFound", Some(json!({ "kind": "event", "reason": error_value.message }))),
        400 | 422 => invalid_params(error_value.message.clone()),
        _ => error(codes::INTERNAL, "UpstreamError", Some(json!({ "reason": error_value.describe() }))),
    }
}

/// 凭证失效、权限不足、应用不在密钥范围内：订阅应当终止。
pub fn is_permission_error(error_value: &ApiError) -> bool {
    matches!(error_value.status, 401 | 403) || matches!(error_value.code, 40110 | 40160..=40167 | 40301 | 40311 | 40315)
}

/// 事件扩展的共享状态。
pub struct EventsHub {
    runtime: Arc<Runtime>,
    webhooks: webhook::Registry,
}

impl EventsHub {
    pub fn new(runtime: Arc<Runtime>) -> Arc<Self> {
        let webhooks = webhook::Registry::new(&runtime.settings.events);
        Arc::new(Self { runtime, webhooks })
    }

    pub(crate) fn runtime(&self) -> &Arc<Runtime> {
        &self.runtime
    }

    /// 推荐的轮询间隔（毫秒）。
    fn next_poll_ms(&self) -> u64 {
        self.runtime.settings.events.poll_interval.as_millis() as u64
    }

    /// 长轮询单次等待上限：留出余量，不超过 HTTP 客户端超时。
    pub(crate) fn upstream_wait(&self) -> Duration {
        let timeout = self.runtime.settings.timeout.saturating_sub(Duration::from_secs(5));
        self.runtime.settings.events.upstream_wait.min(timeout).max(Duration::from_secs(1))
    }

    /// 找到事件类型；不存在时 NotFound。
    pub(crate) async fn event_type(&self, key: &str, name: &str) -> Result<EventType, ErrorData> {
        let catalog = upstream::catalog(&self.runtime, key).await.map_err(|error_value| from_api(&error_value))?;
        catalog.into_iter().find(|item| item.name == name).ok_or_else(|| unknown_event(name))
    }
}

/// 一个订阅：事件名与订阅参数。
#[derive(Debug, Clone)]
pub(crate) struct Subscription {
    pub name: String,
    pub arguments: Map<String, Value>,
    /// 订阅参数里的应用（appKey 或应用 ID），空为密钥可见的全部应用
    pub app: Option<String>,
}

impl Subscription {
    /// 从请求参数里读出事件名与订阅参数，并按事件类型的 inputSchema 校验。
    pub(crate) async fn parse(
        hub: &EventsHub,
        key: &str,
        params: &Map<String, Value>,
    ) -> Result<(Self, EventType), ErrorData> {
        let name = params
            .get("name")
            .and_then(Value::as_str)
            .filter(|name| !name.is_empty())
            .ok_or_else(|| invalid_params("缺少事件名 name"))?
            .to_owned();
        let arguments = match params.get("arguments") {
            None | Some(Value::Null) => Map::new(),
            Some(Value::Object(map)) => map.clone(),
            Some(_) => return Err(invalid_params("arguments 必须是对象")),
        };
        let event_type = hub.event_type(key, &name).await?;
        let schema = event_type.input_schema();
        let validator = jsonschema::validator_for(&schema).map_err(|error_value| {
            error(codes::INTERNAL, "InternalError", Some(json!({ "reason": error_value.to_string() })))
        })?;
        let instance = Value::Object(arguments.clone());
        let problems: Vec<String> = validator.iter_errors(&instance).map(|item| item.to_string()).collect();
        if !problems.is_empty() {
            return Err(invalid_params(problems.join("; ")));
        }
        let app = arguments
            .get("app")
            .and_then(Value::as_str)
            .map(str::trim)
            .filter(|app| !app.is_empty())
            .map(str::to_owned);
        Ok((Self { name, arguments, app }, event_type))
    }
}

/// 读取可选的毫秒参数。
pub(crate) fn millis(params: &Map<String, Value>, name: &str) -> Result<Option<u64>, ErrorData> {
    match params.get(name) {
        None | Some(Value::Null) => Ok(None),
        Some(value) => value.as_u64().map(Some).ok_or_else(|| invalid_params(format!("{name} 必须是非负整数（毫秒）"))),
    }
}

/// 读取可选的游标（缺省与 null 等价）。
pub(crate) fn cursor(params: &Map<String, Value>) -> Result<Option<String>, ErrorData> {
    match params.get("cursor") {
        None | Some(Value::Null) => Ok(None),
        Some(Value::String(text)) if text.is_empty() => Ok(None),
        Some(Value::String(text)) => Ok(Some(text.clone())),
        Some(_) => Err(invalid_params("cursor 必须是字符串或 null")),
    }
}

/// `maxAgeMs` 换成回放下限时刻。
pub(crate) fn since(max_age_ms: Option<u64>) -> Option<chrono::DateTime<chrono::Utc>> {
    max_age_ms.map(|ms| chrono::Utc::now() - chrono::Duration::milliseconds(ms.min(i64::MAX as u64) as i64))
}

/// 处理一条 `events/*` 请求。
pub async fn handle_request(
    server: &AegisServer,
    request: CustomRequest,
    context: RequestContext<RoleServer>,
) -> Result<CustomResult, ErrorData> {
    let CustomRequest { method, params, .. } = request;
    let hub = server.events().clone();
    let params = match params {
        None | Some(Value::Null) => Map::new(),
        Some(Value::Object(map)) => map,
        Some(_) => return Err(invalid_params("params 必须是对象")),
    };
    let key = request_key(&hub, &context);
    let value = match method.as_str() {
        "events/list" => list(&hub, key.as_deref()).await?,
        "events/poll" => poll(&hub, &require_key(key)?, &params).await?,
        "events/stream" => stream::run(&hub, &require_key(key)?, &params, &context).await?,
        "events/subscribe" => hub.webhooks.subscribe(&hub, &require_key(key)?, &params).await?,
        "events/unsubscribe" => hub.webhooks.unsubscribe(&hub, &require_key(key)?, &params).await?,
        _ => return Err(ErrorData::new(ErrorCode::METHOD_NOT_FOUND, method, None)),
    };
    Ok(CustomResult::new(value))
}

/// 本次请求使用的 MCP 密钥：请求头优先，其次环境变量。
fn request_key(hub: &EventsHub, context: &RequestContext<RoleServer>) -> Option<String> {
    context.extensions.get::<http::request::Parts>().and_then(|parts| key_from_headers(&parts.headers)).or_else(|| {
        let key = &hub.runtime.settings.api_key;
        key.starts_with(KEY_PREFIX).then(|| key.clone())
    })
}

fn require_key(key: Option<String>) -> Result<String, ErrorData> {
    key.ok_or_else(|| forbidden("没有可用的 MCP 密钥：订阅事件需要以管理员身份鉴权"))
}

/// `events/list`：事件类型目录。
async fn list(hub: &EventsHub, key: Option<&str>) -> Result<Value, ErrorData> {
    let key = key.ok_or_else(|| forbidden("没有可用的 MCP 密钥：列出事件类型需要以管理员身份鉴权"))?;
    let catalog = upstream::catalog(&hub.runtime, key).await.map_err(|error_value| from_api(&error_value))?;
    let events: Vec<Value> = catalog.iter().map(EventType::descriptor).collect();
    Ok(json!({ "resultType": "complete", "events": events }))
}

/// `events/poll`：一次轮询。
async fn poll(hub: &EventsHub, key: &str, params: &Map<String, Value>) -> Result<Value, ErrorData> {
    let (subscription, _) = Subscription::parse(hub, key, params).await?;
    let cursor = cursor(params)?;
    let max_age = millis(params, "maxAgeMs")?;
    let max_events = millis(params, "maxEvents")?.map_or(50, |n| n.clamp(1, 200) as usize);
    let query = FetchQuery {
        name: &subscription.name,
        app: subscription.app.as_deref(),
        // null 表示从现在开始：后端返回当前位置，不回放
        since: if cursor.is_some() { since(max_age) } else { None },
        cursor: cursor.as_deref(),
        limit: max_events,
        wait: None,
    };
    let result = upstream::fetch(&hub.runtime, key, &query).await.map_err(|error_value| from_api(&error_value))?;
    let events: Vec<Value> = result.events.iter().map(|event| event.occurrence(None)).collect();
    Ok(json!({
        "resultType": "complete",
        "events": events,
        "cursor": result.cursor,
        "truncated": result.truncated,
        "hasMore": result.has_more,
        "nextPollMs": hub.next_poll_ms(),
    }))
}

/// 推送通知的 `_meta`。
pub(crate) fn subscription_meta(id: &RequestId) -> Value {
    json!({ SUBSCRIPTION_ID_META: id.clone().into_json_value() })
}
