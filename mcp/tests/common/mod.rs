//! 测试夹具：本机起一个模拟的 Aegis 后端（记录收到的请求、按「方法 + 路径」登记返回），
//! 再经内存管道用 rmcp 客户端调工具。
//!
//! 写模块测试的方式：
//!
//! ```ignore
//! #[tokio::test]
//! async fn search_passes_keyword() {
//!     let h = Harness::new().await;
//!     h.reply("GET", "/api/admin/apps/demo/users", json!({"items": [], "total": 0}));
//!     h.call("users_search", json!({"app": "demo", "keyword": "a"})).await;
//!     assert_eq!(h.last().query["keyword"], "a");
//! }
//! ```
//!
//! - `reply(method, path, data)`：data 包进 `{code, message, data}` 信封；`reply_error(method, path, status, code, message)` 模拟业务错误。
//!   同一「方法 + 路径」再次登记会覆盖（含 `reply_raw` 登记的正文）。未登记的请求返回 `{"ok": true}`；`/api/admin/mcp/whoami` 默认带应用 demo（ID 42）。
//! - `reply_raw(method, path, content_type, body)`：原样返回一段正文（如 `application/x-ndjson` 事件流）。
//! - `requests()` / `last()` / `find(method, path)`：记录下的请求，含 method、path、query、json、headers。
//! - `call(name, args)` 返回工具结果（结构化内容，或把文本按 JSON 解析）；`call_error(name, args)` 断言工具报错并返回错误文本。

#![allow(dead_code)]

use std::collections::{BTreeMap, HashMap};
use std::sync::{Arc, Mutex};

use aegis_mcp::{AegisServer, Runtime, ServerOptions, Settings};
use axum::body::Bytes;
use axum::extract::{RawQuery, State};
use axum::http::{HeaderMap, Method, StatusCode, Uri};
use axum::response::{IntoResponse, Response};
use rmcp::model::{CallToolRequestParams, CallToolResult, Tool};
use rmcp::service::RunningService;
use rmcp::{RoleClient, ServiceExt};
use serde_json::{Map, Value, json};

/// 测试用的 MCP 密钥。
pub const KEY: &str = "aegis_mcp_ttttttttttttttttttttttttttttttttttttttttttt";

/// 后端收到的一次请求。
#[derive(Debug, Clone)]
pub struct Recorded {
    pub method: String,
    pub path: String,
    pub query: BTreeMap<String, String>,
    pub json: Option<Value>,
    pub headers: HashMap<String, String>,
}

impl Recorded {
    /// 请求体（没有时为 Null）。
    pub fn body(&self) -> Value {
        self.json.clone().unwrap_or(Value::Null)
    }
}

#[derive(Default)]
struct BackendState {
    routes: HashMap<(String, String), (u16, Value)>,
    raw: HashMap<(String, String), (String, String)>,
    requests: Vec<Recorded>,
}

/// 模拟的 Aegis 后端。
#[derive(Clone)]
pub struct MockBackend {
    state: Arc<Mutex<BackendState>>,
    pub base_url: String,
}

impl MockBackend {
    pub async fn start() -> Self {
        let state = Arc::new(Mutex::new(BackendState::default()));
        let app = axum::Router::new().fallback(handle).with_state(state.clone());
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.expect("绑定端口");
        let address = listener.local_addr().expect("本机地址");
        tokio::spawn(async move {
            axum::serve(listener, app).await.expect("模拟后端");
        });
        Self { state, base_url: format!("http://{address}") }
    }

    pub fn reply(&self, method: &str, path: &str, data: Value) {
        let envelope = json!({"code": 200, "message": "ok", "data": data});
        let mut state = self.state.lock().unwrap();
        state.raw.remove(&(method.to_uppercase(), path.to_owned()));
        state.routes.insert((method.to_uppercase(), path.to_owned()), (200, envelope));
    }

    pub fn reply_error(&self, method: &str, path: &str, status: u16, code: i64, message: &str) {
        let envelope = json!({"code": code, "message": message});
        let mut state = self.state.lock().unwrap();
        state.raw.remove(&(method.to_uppercase(), path.to_owned()));
        state.routes.insert((method.to_uppercase(), path.to_owned()), (status, envelope));
    }

    pub fn reply_raw(&self, method: &str, path: &str, content_type: &str, body: &str) {
        self.state
            .lock()
            .unwrap()
            .raw
            .insert((method.to_uppercase(), path.to_owned()), (content_type.to_owned(), body.to_owned()));
    }

    pub fn requests(&self) -> Vec<Recorded> {
        self.state.lock().unwrap().requests.clone()
    }
}

async fn handle(
    State(state): State<Arc<Mutex<BackendState>>>,
    method: Method,
    uri: Uri,
    RawQuery(raw_query): RawQuery,
    headers: HeaderMap,
    body: Bytes,
) -> Response {
    let query: BTreeMap<String, String> = raw_query
        .as_deref()
        .map(|raw| url::form_urlencoded::parse(raw.as_bytes()).into_owned().collect())
        .unwrap_or_default();
    let json = if body.is_empty() { None } else { serde_json::from_slice(&body).ok() };
    let headers = headers
        .iter()
        .map(|(name, value)| (name.as_str().to_owned(), value.to_str().unwrap_or_default().to_owned()))
        .collect();
    let path = uri.path().to_owned();
    let mut state = state.lock().unwrap();
    state.requests.push(Recorded { method: method.to_string(), path: path.clone(), query, json, headers });
    if let Some((content_type, body)) = state.raw.get(&(method.to_string(), path.clone())).cloned() {
        return (StatusCode::OK, [(axum::http::header::CONTENT_TYPE, content_type)], body).into_response();
    }
    let reply = state.routes.get(&(method.to_string(), path.clone())).cloned();
    let (status, envelope) = match reply {
        Some(hit) => hit,
        None if path == "/api/admin/mcp/whoami" => {
            (200, json!({"code": 200, "message": "ok", "data": {"apps": [{"id": 42, "appKey": "demo"}]}}))
        }
        None => (200, json!({"code": 200, "message": "ok", "data": {"ok": true}})),
    };
    (StatusCode::from_u16(status).unwrap(), axum::Json(envelope)).into_response()
}

/// 后端 + 服务 + 客户端。
pub struct Harness {
    pub backend: MockBackend,
    pub server: AegisServer,
    client: RunningService<RoleClient, ()>,
}

impl Harness {
    pub async fn new() -> Self {
        Self::with_options(ServerOptions::default()).await
    }

    pub async fn with_options(options: ServerOptions) -> Self {
        let backend = MockBackend::start().await;
        let settings = Settings::new(backend.base_url.clone(), KEY);
        Self::with_settings(backend, settings, options).await
    }

    pub async fn with_settings(backend: MockBackend, settings: Settings, options: ServerOptions) -> Self {
        let server = AegisServer::build(Runtime::new(settings), &options).expect("组装服务");
        let (server_io, client_io) = tokio::io::duplex(1 << 20);
        let serving = server.clone();
        tokio::spawn(async move {
            if let Ok(running) = serving.serve(server_io).await {
                let _ = running.waiting().await;
            }
        });
        let client = ().serve(client_io).await.expect("客户端连接");
        Self { backend, server, client }
    }

    pub fn reply(&self, method: &str, path: &str, data: Value) {
        self.backend.reply(method, path, data);
    }

    pub fn reply_error(&self, method: &str, path: &str, status: u16, code: i64, message: &str) {
        self.backend.reply_error(method, path, status, code, message);
    }

    pub fn reply_raw(&self, method: &str, path: &str, content_type: &str, body: &str) {
        self.backend.reply_raw(method, path, content_type, body);
    }

    pub fn requests(&self) -> Vec<Recorded> {
        self.backend.requests()
    }

    pub fn last(&self) -> Recorded {
        self.requests().pop().expect("没有发出任何请求")
    }

    pub fn find(&self, method: &str, path: &str) -> Recorded {
        let requests = self.requests();
        requests.iter().rev().find(|item| item.method == method && item.path == path).cloned().unwrap_or_else(|| {
            let seen: Vec<(String, String)> = requests.iter().map(|r| (r.method.clone(), r.path.clone())).collect();
            panic!("没有发出 {method} {path}；实际：{seen:?}")
        })
    }

    /// 发出过的同一「方法 + 路径」请求次数。
    pub fn count(&self, method: &str, path: &str) -> usize {
        self.requests().iter().filter(|item| item.method == method && item.path == path).count()
    }

    pub fn peer(&self) -> &rmcp::Peer<RoleClient> {
        self.client.peer()
    }

    pub async fn raw_call(&self, name: &str, args: Value) -> CallToolResult {
        let arguments: Map<String, Value> = match args {
            Value::Object(map) => map,
            Value::Null => Map::new(),
            other => panic!("工具参数必须是对象：{other}"),
        };
        self.client
            .peer()
            .call_tool(CallToolRequestParams::new(name.to_owned()).with_arguments(arguments))
            .await
            .expect("工具调用")
    }

    pub async fn call(&self, name: &str, args: Value) -> Value {
        let result = self.raw_call(name, args).await;
        assert_ne!(result.is_error, Some(true), "{name} 不应报错，实际：{}", text_of(&result));
        if let Some(structured) = result.structured_content {
            return structured;
        }
        let text = text_of(&result);
        serde_json::from_str(&text).unwrap_or(Value::String(text))
    }

    pub async fn call_error(&self, name: &str, args: Value) -> String {
        let result = self.raw_call(name, args).await;
        assert_eq!(result.is_error, Some(true), "{name} 应当报错，实际返回：{}", text_of(&result));
        text_of(&result)
    }

    pub async fn list_tools(&self) -> Vec<Tool> {
        self.client.peer().list_all_tools().await.expect("列出工具")
    }
}

/// 工具结果里的全部文本。
pub fn text_of(result: &CallToolResult) -> String {
    result.content.iter().filter_map(|block| block.as_text().map(|text| text.text.clone())).collect()
}
