//! MCP Events 扩展的协议测试：用手写的 JSON-RPC 客户端经内存管道与服务对话，按线上报文断言
//! `events/list`、`events/poll`、`events/stream`、`events/subscribe` / `unsubscribe` 的结果与通知。
//! 模拟后端按游标提供事件（位置是事件序号），长轮询在有新事件时提前返回；Webhook 接收端校验 Standard Webhooks 签名。

use std::collections::{BTreeMap, VecDeque};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use aegis_mcp::{AegisServer, Runtime, ServerOptions, Settings};
use axum::extract::{Query, State};
use axum::http::{HeaderMap, StatusCode};
use axum::response::{IntoResponse, Response};
use base64::Engine;
use base64::engine::general_purpose::STANDARD as BASE64;
use hmac::{Hmac, KeyInit, Mac};
use serde_json::{Value, json};
use sha2::Sha256;
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader, DuplexStream, ReadHalf, WriteHalf};
use tokio::sync::mpsc;

const KEY: &str = "aegis_mcp_ttttttttttttttttttttttttttttttttttttttttttt";

// ── 模拟后端 ────────────────────────────────────────────────────────────

#[derive(Default)]
struct Feed {
    /// (事件名, 应用, data)；位置 = 下标 + 1
    events: Vec<(String, String, Value)>,
    requests: Vec<BTreeMap<String, String>>,
}

#[derive(Clone)]
struct EventBackend {
    feed: Arc<Mutex<Feed>>,
    forbidden: Arc<AtomicBool>,
    base_url: String,
}

impl EventBackend {
    async fn start() -> Self {
        let feed = Arc::new(Mutex::new(Feed::default()));
        let forbidden = Arc::new(AtomicBool::new(false));
        let app = axum::Router::new()
            .route("/api/admin/mcp/events/catalog", axum::routing::get(catalog))
            .route("/api/admin/mcp/events", axum::routing::get(events))
            .with_state((feed.clone(), forbidden.clone()));
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.expect("绑定端口");
        let address = listener.local_addr().expect("本机地址");
        tokio::spawn(async move { axum::serve(listener, app).await.expect("模拟后端") });
        Self { feed, forbidden, base_url: format!("http://{address}") }
    }

    fn push(&self, name: &str, app: &str, data: Value) {
        self.feed.lock().unwrap().events.push((name.to_owned(), app.to_owned(), data));
    }

    fn requests(&self) -> Vec<BTreeMap<String, String>> {
        self.feed.lock().unwrap().requests.clone()
    }
}

type BackendState = (Arc<Mutex<Feed>>, Arc<AtomicBool>);

fn envelope(data: Value) -> Response {
    axum::Json(json!({"code": 200, "message": "ok", "data": data})).into_response()
}

async fn catalog(State((_, forbidden)): State<BackendState>) -> Response {
    if forbidden.load(Ordering::SeqCst) {
        return (StatusCode::FORBIDDEN, axum::Json(json!({"code": 40164, "message": "密钥的权限范围不包含这个操作"})))
            .into_response();
    }
    envelope(json!({"items": [
        {"name": "ticket.created", "title": "新工单", "description": "用户或管理员提交了新工单。", "permission": "ticket:read",
         "scope": "app", "payloadSchema": {"type": "object", "properties": {"ticketId": {"type": "integer"}}}},
        {"name": "refund.failed", "title": "退款失败", "description": "一笔退款失败。", "permission": "payment:write",
         "scope": "app", "payloadSchema": {"type": "object"}},
    ]}))
}

async fn events(
    State((feed, forbidden)): State<BackendState>,
    Query(query): Query<BTreeMap<String, String>>,
) -> Response {
    feed.lock().unwrap().requests.push(query.clone());
    if forbidden.load(Ordering::SeqCst) {
        return (StatusCode::FORBIDDEN, axum::Json(json!({"code": 40311, "message": "没有订阅事件所需的处理权限"})))
            .into_response();
    }
    let types: Vec<String> = query.get("types").map(|t| t.split(',').map(str::to_owned).collect()).unwrap_or_default();
    let app = query.get("app").cloned();
    let limit: usize = query.get("limit").and_then(|l| l.parse().ok()).unwrap_or(50);
    let wait: u64 = query.get("wait").and_then(|w| w.parse().ok()).unwrap_or(0);
    let Some(cursor) = query.get("cursor").and_then(|c| c.parse::<usize>().ok()) else {
        let head = feed.lock().unwrap().events.len();
        return envelope(
            json!({"events": [], "cursor": head.to_string(), "from": null, "truncated": false, "hasMore": false}),
        );
    };
    let deadline = tokio::time::Instant::now() + Duration::from_secs(wait);
    loop {
        let (matched, head) = {
            let feed = feed.lock().unwrap();
            let matched: Vec<(usize, String, Value)> = feed
                .events
                .iter()
                .enumerate()
                .skip(cursor)
                .filter(|(_, (name, event_app, _))| types.contains(name) && app.as_ref().is_none_or(|a| a == event_app))
                .map(|(index, (name, _, data))| (index + 1, name.clone(), data.clone()))
                .collect();
            (matched, feed.events.len())
        };
        if !matched.is_empty() || tokio::time::Instant::now() >= deadline {
            let has_more = matched.len() > limit;
            let batch: Vec<Value> = matched
                .iter()
                .take(limit)
                .map(|(position, name, data)| {
                    json!({"id": format!("ae_{position}"), "name": name, "occurredAt": "2026-12-19T10:00:00+08:00",
                           "cursor": position.to_string(), "data": data})
                })
                .collect();
            let next = if has_more { matched[limit - 1].0 } else { head.max(cursor) };
            return envelope(json!({"events": batch, "cursor": next.to_string(), "from": cursor.to_string(),
                                   "truncated": false, "hasMore": has_more}));
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
}

// ── 手写 JSON-RPC 客户端 ─────────────────────────────────────────────────

struct Wire {
    writer: WriteHalf<DuplexStream>,
    incoming: mpsc::UnboundedReceiver<Value>,
    /// 等响应时收到的通知
    notifications: VecDeque<Value>,
    next_id: i64,
    /// initialize 的结果
    initialized: Value,
}

impl Wire {
    async fn connect(backend: &EventBackend, configure: impl FnOnce(&mut Settings)) -> Self {
        let mut settings = Settings::new(backend.base_url.clone(), KEY);
        configure(&mut settings);
        let server = AegisServer::build(Runtime::new(settings), &ServerOptions::default()).expect("组装服务");
        let (server_io, client_io) = tokio::io::duplex(1 << 20);
        tokio::spawn(async move {
            if let Ok(running) = rmcp::ServiceExt::serve(server, server_io).await {
                let _ = running.waiting().await;
            }
        });
        let (reader, writer): (ReadHalf<DuplexStream>, WriteHalf<DuplexStream>) = tokio::io::split(client_io);
        let (tx, incoming) = mpsc::unbounded_channel();
        tokio::spawn(async move {
            let mut lines = BufReader::new(reader).lines();
            while let Ok(Some(line)) = lines.next_line().await {
                if let Ok(value) = serde_json::from_str::<Value>(&line) {
                    let _ = tx.send(value);
                }
            }
        });
        let mut wire = Self { writer, incoming, notifications: VecDeque::new(), next_id: 1, initialized: Value::Null };
        let init = wire
            .request(
                "initialize",
                json!({
                    "protocolVersion": "2025-11-25",
                    "capabilities": {"extensions": {"io.modelcontextprotocol/events": {}}},
                    "clientInfo": {"name": "events-test", "version": "1.0.0"},
                }),
            )
            .await;
        wire.initialized = init.get("result").cloned().unwrap_or_else(|| panic!("初始化失败：{init}"));
        wire.notify("notifications/initialized", json!({})).await;
        wire
    }

    async fn send(&mut self, message: Value) {
        let mut line = serde_json::to_vec(&message).unwrap();
        line.push(b'\n');
        self.writer.write_all(&line).await.unwrap();
        self.writer.flush().await.unwrap();
    }

    async fn notify(&mut self, method: &str, params: Value) {
        self.send(json!({"jsonrpc": "2.0", "method": method, "params": params})).await;
    }

    /// 发出请求，不等响应；返回请求 ID。
    async fn start(&mut self, method: &str, params: Value) -> i64 {
        let id = self.next_id;
        self.next_id += 1;
        self.send(json!({"jsonrpc": "2.0", "id": id, "method": method, "params": params})).await;
        id
    }

    /// 等某个请求的响应（整条报文），期间的通知留给 next_notification。
    async fn response(&mut self, id: i64) -> Value {
        loop {
            let message = tokio::time::timeout(Duration::from_secs(20), self.incoming.recv())
                .await
                .expect("等响应超时")
                .expect("连接已断开");
            if message.get("id").and_then(Value::as_i64) == Some(id) && message.get("method").is_none() {
                return message;
            }
            if message.get("id").is_none() {
                self.notifications.push_back(message);
            }
        }
    }

    async fn request(&mut self, method: &str, params: Value) -> Value {
        let id = self.start(method, params).await;
        self.response(id).await
    }

    /// 成功结果；报错时测试失败。
    async fn ok(&mut self, method: &str, params: Value) -> Value {
        let message = self.request(method, params).await;
        message.get("result").cloned().unwrap_or_else(|| panic!("{method} 应当成功：{message}"))
    }

    /// 错误对象；成功时测试失败。
    async fn err(&mut self, method: &str, params: Value) -> Value {
        let message = self.request(method, params).await;
        message.get("error").cloned().unwrap_or_else(|| panic!("{method} 应当报错：{message}"))
    }

    async fn next_notification(&mut self, within: Duration) -> Value {
        if let Some(message) = self.notifications.pop_front() {
            return message;
        }
        loop {
            let message =
                tokio::time::timeout(within, self.incoming.recv()).await.expect("等通知超时").expect("连接已断开");
            if message.get("id").is_none() {
                return message;
            }
        }
    }
}

// ── 测试 ────────────────────────────────────────────────────────────────

#[tokio::test]
async fn initialize_declares_events_extension() {
    let backend = EventBackend::start().await;
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let extensions = &wire.initialized["capabilities"]["extensions"];
    assert!(extensions.get("io.modelcontextprotocol/events").is_some(), "能力声明里应有事件扩展：{extensions}");
    let listed = wire.ok("events/list", json!({})).await;
    assert_eq!(listed["resultType"], "complete");
    let events = listed["events"].as_array().unwrap();
    assert_eq!(events.len(), 2);
    let ticket = &events[0];
    assert_eq!(ticket["name"], "ticket.created");
    assert_eq!(ticket["title"], "新工单");
    assert_eq!(ticket["delivery"], json!(["poll", "push", "webhook"]));
    assert!(ticket["description"].as_str().unwrap().contains("ticket:read"));
    assert_eq!(ticket["inputSchema"]["properties"]["app"]["type"], "string");
    assert_eq!(ticket["inputSchema"]["additionalProperties"], false);
    assert_eq!(ticket["payloadSchema"]["properties"]["ticketId"]["type"], "integer");
}

#[tokio::test]
async fn poll_starts_from_now_then_reads_by_cursor() {
    let backend = EventBackend::start().await;
    backend.push("ticket.created", "demo", json!({"ticketId": 1}));
    let mut wire = Wire::connect(&backend, |_| {}).await;

    let head = wire
        .ok("events/poll", json!({"name": "ticket.created", "arguments": {}, "cursor": null, "maxAgeMs": 60000}))
        .await;
    assert_eq!(head["resultType"], "complete");
    assert_eq!(head["events"], json!([]));
    assert_eq!(head["cursor"], "1");
    assert_eq!(head["nextPollMs"], 15000);
    // 游标为 null 时不回放，maxAgeMs 不转给后端
    assert!(!backend.requests().last().unwrap().contains_key("since"));

    backend.push("ticket.created", "demo", json!({"ticketId": 2}));
    backend.push("refund.failed", "demo", json!({"refundNo": "R1"}));
    backend.push("ticket.created", "other", json!({"ticketId": 3}));
    let page = wire
        .ok(
            "events/poll",
            json!({"name": "ticket.created", "arguments": {"app": "demo"}, "cursor": "1", "maxAgeMs": 60000}),
        )
        .await;
    let events = page["events"].as_array().unwrap();
    assert_eq!(events.len(), 1);
    assert_eq!(events[0]["eventId"], "ae_2");
    assert_eq!(events[0]["name"], "ticket.created");
    assert_eq!(events[0]["timestamp"], "2026-12-19T02:00:00.000Z");
    assert_eq!(events[0]["data"], json!({"ticketId": 2}));
    assert!(events[0].get("cursor").is_none(), "轮询的游标在响应层");
    assert_eq!(page["cursor"], "4");
    assert_eq!(page["hasMore"], false);
    let sent = backend.requests().last().unwrap().clone();
    assert_eq!(sent["types"], "ticket.created");
    assert_eq!(sent["app"], "demo");
    assert_eq!(sent["cursor"], "1");
    assert!(sent.contains_key("since"));

    backend.push("ticket.created", "demo", json!({"ticketId": 5}));
    let first = wire.ok("events/poll", json!({"name": "ticket.created", "cursor": "1", "maxEvents": 1})).await;
    assert_eq!(first["events"].as_array().unwrap().len(), 1);
    assert_eq!(first["hasMore"], true);
    assert_eq!(first["cursor"], "2");
}

#[tokio::test]
async fn poll_reports_protocol_errors() {
    let backend = EventBackend::start().await;
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let unknown = wire.err("events/poll", json!({"name": "no.such", "cursor": null})).await;
    assert_eq!(unknown["code"], -32023);
    let invalid = wire.err("events/poll", json!({"name": "ticket.created", "arguments": {"bogus": 1}})).await;
    assert_eq!(invalid["code"], -32602);
    let bad_cursor = wire.err("events/poll", json!({"name": "ticket.created", "cursor": 5})).await;
    assert_eq!(bad_cursor["code"], -32602);
    backend.forbidden.store(true, Ordering::SeqCst);
    let forbidden = wire.err("events/poll", json!({"name": "ticket.created", "cursor": "0"})).await;
    assert_eq!(forbidden["code"], -32024);
}

#[tokio::test]
async fn stream_pushes_events_and_stops_on_cancel() {
    let backend = EventBackend::start().await;
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let id = wire
        .start("events/stream", json!({"name": "ticket.created", "arguments": {}, "cursor": null, "heartbeatMs": 5000}))
        .await;

    let active = wire.next_notification(Duration::from_secs(10)).await;
    assert_eq!(active["method"], "notifications/events/active");
    assert_eq!(active["params"]["cursor"], "0");
    assert_eq!(active["params"]["truncated"], false);
    assert_eq!(active["params"]["heartbeatMs"], 5000);
    assert_eq!(active["params"]["_meta"]["io.modelcontextprotocol/subscriptionId"], id);

    backend.push("ticket.created", "demo", json!({"ticketId": 7}));
    let event = wire.next_notification(Duration::from_secs(10)).await;
    assert_eq!(event["method"], "notifications/events/event");
    assert_eq!(event["params"]["eventId"], "ae_1");
    assert_eq!(event["params"]["data"], json!({"ticketId": 7}));
    assert_eq!(event["params"]["cursor"], "1");
    assert_eq!(event["params"]["_meta"]["io.modelcontextprotocol/subscriptionId"], id);

    // 空闲满一个心跳间隔：心跳带已检查到的位置
    let heartbeat = wire.next_notification(Duration::from_secs(10)).await;
    assert_eq!(heartbeat["method"], "notifications/events/heartbeat");
    assert_eq!(heartbeat["params"]["cursor"], "1");

    // 取消后服务端不再回响应（MCP 约定），推送停止、不再向后端取事件
    wire.notify("notifications/cancelled", json!({"requestId": id, "reason": "测试结束"})).await;
    tokio::time::sleep(Duration::from_millis(500)).await;
    let polled = backend.requests().len();
    backend.push("ticket.created", "demo", json!({"ticketId": 8}));
    let quiet = tokio::time::timeout(Duration::from_secs(2), wire.incoming.recv()).await;
    assert!(quiet.is_err(), "取消后不应再收到消息：{quiet:?}");
    assert_eq!(backend.requests().len(), polled, "取消后不应再向后端取事件");
}

#[tokio::test]
async fn stream_replays_from_cursor_and_terminates_on_permission_loss() {
    let backend = EventBackend::start().await;
    backend.push("ticket.created", "demo", json!({"ticketId": 1}));
    backend.push("ticket.created", "demo", json!({"ticketId": 2}));
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let id = wire.start("events/stream", json!({"name": "ticket.created", "cursor": "1", "heartbeatMs": 5000})).await;

    let active = wire.next_notification(Duration::from_secs(10)).await;
    assert_eq!(active["method"], "notifications/events/active");
    assert_eq!(active["params"]["cursor"], "1");
    let replayed = wire.next_notification(Duration::from_secs(10)).await;
    assert_eq!(replayed["params"]["eventId"], "ae_2");

    backend.forbidden.store(true, Ordering::SeqCst);
    let terminated = wire.next_notification(Duration::from_secs(15)).await;
    assert_eq!(terminated["method"], "notifications/events/terminated", "{terminated}");
    assert_eq!(terminated["params"]["error"]["code"], -32024);
    let done = wire.response(id).await;
    assert_eq!(done["result"]["resultType"], "complete");
}

#[tokio::test]
async fn stream_rejects_unknown_event_without_opening() {
    let backend = EventBackend::start().await;
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let error = wire.err("events/stream", json!({"name": "no.such"})).await;
    assert_eq!(error["code"], -32023);
}

// ── Webhook ─────────────────────────────────────────────────────────────

#[derive(Default)]
struct Inbox {
    received: Vec<(HeaderMap, Value, bool)>,
}

async fn hook(
    State((inbox, secret)): State<(Arc<Mutex<Inbox>>, Vec<u8>)>,
    headers: HeaderMap,
    body: axum::body::Bytes,
) -> Response {
    let header = |name: &str| headers.get(name).and_then(|v| v.to_str().ok()).unwrap_or_default().to_owned();
    let signed = format!("{}.{}.{}", header("webhook-id"), header("webhook-timestamp"), String::from_utf8_lossy(&body));
    let mut mac = <Hmac<Sha256> as KeyInit>::new_from_slice(&secret).unwrap();
    mac.update(signed.as_bytes());
    let expected = format!("v1,{}", BASE64.encode(mac.finalize().into_bytes()));
    let valid = header("webhook-signature").split(' ').any(|item| item == expected);
    let value: Value = serde_json::from_slice(&body).unwrap_or(Value::Null);
    inbox.lock().unwrap().received.push((headers.clone(), value.clone(), valid));
    if value["type"] == "verification" {
        return axum::Json(json!({"challenge": value["challenge"]})).into_response();
    }
    StatusCode::OK.into_response()
}

async fn receiver(secret: Vec<u8>) -> (String, Arc<Mutex<Inbox>>) {
    let inbox = Arc::new(Mutex::new(Inbox::default()));
    let app = axum::Router::new().route("/hook", axum::routing::post(hook)).with_state((inbox.clone(), secret));
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    tokio::spawn(async move { axum::serve(listener, app).await.unwrap() });
    (format!("http://{address}/hook"), inbox)
}

async fn wait_for(inbox: &Arc<Mutex<Inbox>>, count: usize) -> Vec<(HeaderMap, Value, bool)> {
    for _ in 0..200 {
        if inbox.lock().unwrap().received.len() >= count {
            break;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    inbox.lock().unwrap().received.clone()
}

#[tokio::test]
async fn webhook_verifies_endpoint_delivers_signed_events_and_unsubscribes() {
    let backend = EventBackend::start().await;
    let raw_secret = [9u8; 32];
    let secret = format!("whsec_{}", BASE64.encode(raw_secret));
    let (url, inbox) = receiver(raw_secret.to_vec()).await;
    let mut wire = Wire::connect(&backend, |settings| settings.events.webhook_allow_private = true).await;

    let params = json!({"name": "ticket.created", "arguments": {"app": "demo"}, "delivery": {"url": url, "secret": secret}, "cursor": null});
    let subscribed = wire.ok("events/subscribe", params.clone()).await;
    assert_eq!(subscribed["resultType"], "complete");
    let id = subscribed["id"].as_str().unwrap().to_owned();
    assert!(id.starts_with("sub_"));
    assert_eq!(subscribed["cursor"], "0");
    assert_eq!(subscribed["truncated"], false);
    assert!(subscribed["refreshBefore"].as_str().is_some());

    let received = wait_for(&inbox, 1).await;
    assert_eq!(received[0].1["type"], "verification");
    assert!(received[0].2, "握手请求的签名应当有效");

    backend.push("ticket.created", "demo", json!({"ticketId": 11}));
    let received = wait_for(&inbox, 2).await;
    let (headers, body, valid) = &received[1];
    assert!(valid, "事件投递的签名应当有效");
    assert_eq!(headers["x-mcp-subscription-id"], id.as_str());
    assert_eq!(body["eventId"], "ae_1");
    assert_eq!(body["data"], json!({"ticketId": 11}));
    // 投递里的游标是已确认的水位：这一条还没确认，所以是它之前的位置
    assert_eq!(body["cursor"], "0");

    // 同样的参数再订阅一次是刷新：同一个 ID，游标推进到已确认的位置
    tokio::time::sleep(Duration::from_millis(200)).await;
    let refreshed = wire.ok("events/subscribe", params.clone()).await;
    assert_eq!(refreshed["id"], id.as_str());
    assert_eq!(refreshed["cursor"], "1");
    assert_eq!(refreshed["deliveryStatus"]["active"], true);

    let removed = wire
        .ok(
            "events/unsubscribe",
            json!({"name": "ticket.created", "arguments": {"app": "demo"}, "delivery": {"url": url}}),
        )
        .await;
    assert_eq!(removed["resultType"], "complete");
    backend.push("ticket.created", "demo", json!({"ticketId": 12}));
    tokio::time::sleep(Duration::from_millis(1500)).await;
    assert_eq!(inbox.lock().unwrap().received.len(), 2, "取消订阅后不再投递");

    let again = wire
        .err(
            "events/unsubscribe",
            json!({"name": "ticket.created", "arguments": {"app": "demo"}, "delivery": {"url": url}}),
        )
        .await;
    assert_eq!(again["code"], -32023);
}

#[tokio::test]
async fn webhook_rejects_unsafe_callbacks() {
    let backend = EventBackend::start().await;
    let mut wire = Wire::connect(&backend, |_| {}).await;
    let secret = format!("whsec_{}", BASE64.encode([1u8; 32]));
    let http = wire
        .err(
            "events/subscribe",
            json!({"name": "ticket.created", "delivery": {"url": "http://example.com/hook", "secret": secret}}),
        )
        .await;
    assert_eq!(http["code"], -32602);
    let private = wire
        .err(
            "events/subscribe",
            json!({"name": "ticket.created", "delivery": {"url": "https://127.0.0.1/hook", "secret": secret}}),
        )
        .await;
    assert_eq!(private["code"], -32602);
    let weak = wire
        .err(
            "events/subscribe",
            json!({"name": "ticket.created", "delivery": {"url": "https://example.com/hook", "secret": "whsec_AAAA"}}),
        )
        .await;
    assert_eq!(weak["code"], -32602);
    let mode = wire.err("events/subscribe", json!({"name": "ticket.created", "delivery": {"mode": "email", "url": "https://example.com/hook", "secret": secret}})).await;
    assert_eq!(mode["code"], -32026);
}
