//! Webhook 投递：`events/subscribe` / `events/unsubscribe`。
//!
//! - 订阅键为（主体、回调地址、事件名、参数），主体是 MCP 密钥的摘要；派生 ID 只用于路由，不能当凭证。
//! - 签名按 Standard Webhooks：`HMAC-SHA256(secret, id.timestamp.body)`，秘钥由客户端提供（`whsec_` + base64），
//!   刷新时换秘钥的十分钟内新旧两个一起签。
//! - 首次投递到某个（主体、地址）前做握手校验（回显 challenge），或命中运维登记的地址前缀；
//!   每次投递都重新解析域名并拒绝内网与保留地址（防 DNS 重绑定），不跟随重定向，只允许 https。
//! - 逐条顺序投递，失败按 5 秒 / 30 秒 / 2 分 / 5 分退避，共 5 次；410 与 413 不重试；
//!   载荷里的游标是水位（此前的事件都已确认或放弃），客户端可以放心保存。
//! - 一小时内至少 100 次投递且失败率超过 95% 时暂停投递，下一次刷新恢复；到期未刷新的订阅由清理任务回收。
//! - 订阅状态只在内存里，有效期上限一天；不授予「永不过期」（那要求跨重启持久保存）。

use std::collections::{BTreeMap, HashMap, VecDeque};
use std::net::{IpAddr, SocketAddr};
use std::sync::{Arc, LazyLock, Mutex, OnceLock};
use std::time::{Duration, Instant};

use base64::Engine;
use base64::engine::general_purpose::STANDARD as BASE64;
use chrono::{DateTime, SecondsFormat, Utc};
use hmac::{Hmac, KeyInit, Mac};
use ipnet::IpNet;
use rmcp::ErrorData;
use serde_json::{Map, Value, json};
use sha2::{Digest, Sha256};
use tokio::sync::Notify;
use tokio_util::sync::CancellationToken;
use url::Url;

use crate::client::{ApiError, fingerprint};
use crate::config::EventSettings;

use super::upstream::{self, FetchQuery, FetchResult, UpstreamEvent};
use super::{
    EventsHub, Subscription, codes, cursor, error, from_api, invalid_params, is_permission_error, millis, since,
};

/// 投递请求体的上限（256 KiB）。
const MAX_BODY: usize = 256 * 1024;
/// 每次投递的退避（第一次立即发）。
const BACKOFF: [Duration; 5] = [
    Duration::ZERO,
    Duration::from_secs(5),
    Duration::from_secs(30),
    Duration::from_secs(120),
    Duration::from_secs(300),
];
/// 换秘钥后旧秘钥继续参与签名的时长。
const ROTATION_GRACE: Duration = Duration::from_secs(600);
/// 握手通过后的缓存时长。
const VERIFIED_TTL: Duration = Duration::from_secs(86_400);
/// 每个目标主机每分钟最多发几次握手。
const VERIFY_PER_HOST_PER_MINUTE: usize = 10;
/// 暂停判定窗口与门槛。
const SUSPEND_WINDOW: Duration = Duration::from_secs(3600);
const SUSPEND_MIN_ATTEMPTS: usize = 100;
const SUSPEND_FAILURE_RATE: f64 = 0.95;
/// 每批从后端取多少条。
const BATCH: usize = 20;

type HmacSha256 = Hmac<Sha256>;

struct Secret {
    bytes: Vec<u8>,
    raw: String,
    /// 被新秘钥替换后到这个时刻停止参与签名
    retire_at: Option<Instant>,
}

struct State {
    secrets: Vec<Secret>,
    expires_at: DateTime<Utc>,
    /// 安全水位：此前的事件都已确认或放弃
    watermark: Option<String>,
    active: bool,
    last_delivery_at: Option<DateTime<Utc>>,
    last_error: Option<&'static str>,
    failed_since: Option<DateTime<Utc>>,
    outcomes: VecDeque<(Instant, bool)>,
}

impl State {
    fn record(&mut self, ok: bool, category: Option<&'static str>) {
        let now = Instant::now();
        self.outcomes.push_back((now, ok));
        while self.outcomes.front().is_some_and(|(at, _)| now.duration_since(*at) > SUSPEND_WINDOW) {
            self.outcomes.pop_front();
        }
        if ok {
            self.last_delivery_at = Some(Utc::now());
            self.last_error = None;
            self.failed_since = None;
            return;
        }
        self.last_error = category;
        self.failed_since.get_or_insert_with(Utc::now);
        let failures = self.outcomes.iter().filter(|(_, ok)| !ok).count();
        if self.outcomes.len() >= SUSPEND_MIN_ATTEMPTS
            && failures as f64 / self.outcomes.len() as f64 > SUSPEND_FAILURE_RATE
        {
            self.active = false;
        }
    }

    fn signature(&mut self, message_id: &str, timestamp: i64, body: &[u8]) -> String {
        let now = Instant::now();
        self.secrets.retain(|secret| secret.retire_at.is_none_or(|at| at > now));
        self.secrets
            .iter()
            .map(|secret| {
                let mut mac = <HmacSha256 as KeyInit>::new_from_slice(&secret.bytes).expect("HMAC 接受任意长度的秘钥");
                mac.update(format!("{message_id}.{timestamp}.").as_bytes());
                mac.update(body);
                format!("v1,{}", BASE64.encode(mac.finalize().into_bytes()))
            })
            .collect::<Vec<_>>()
            .join(" ")
    }

    fn status(&self) -> Value {
        let mut out = Map::new();
        out.insert("active".into(), self.active.into());
        out.insert("lastDeliveryAt".into(), self.last_delivery_at.map_or(Value::Null, |at| rfc3339(at).into()));
        out.insert("lastError".into(), self.last_error.map_or(Value::Null, Value::from));
        if let Some(since) = self.failed_since {
            out.insert("failedSince".into(), rfc3339(since).into());
        }
        Value::Object(out)
    }
}

struct Sub {
    id: String,
    key: String,
    url: Url,
    subscription: Subscription,
    cancel: CancellationToken,
    resume: Notify,
    state: Mutex<State>,
}

impl Sub {
    fn state(&self) -> std::sync::MutexGuard<'_, State> {
        self.state.lock().expect("订阅状态锁")
    }
}

/// 进程内的 webhook 订阅表。
pub(super) struct Registry {
    settings: EventSettings,
    http: reqwest::Client,
    subs: Mutex<HashMap<String, Arc<Sub>>>,
    verified: Mutex<HashMap<(String, String), Instant>>,
    verify_rate: Mutex<HashMap<String, VecDeque<Instant>>>,
    sweeper: OnceLock<()>,
}

enum Outcome {
    Delivered,
    Abandoned,
    Cancelled,
}

impl Registry {
    pub(super) fn new(settings: &EventSettings) -> Self {
        let http = reqwest::Client::builder()
            .dns_resolver(Arc::new(GuardedResolver { allow_private: settings.webhook_allow_private }))
            .redirect(reqwest::redirect::Policy::none())
            .connect_timeout(Duration::from_secs(5))
            .timeout(Duration::from_secs(10))
            .user_agent(concat!("aegis-mcp/", env!("CARGO_PKG_VERSION")))
            .build()
            .expect("构建 webhook 客户端");
        Self {
            settings: settings.clone(),
            http,
            subs: Mutex::new(HashMap::new()),
            verified: Mutex::new(HashMap::new()),
            verify_rate: Mutex::new(HashMap::new()),
            sweeper: OnceLock::new(),
        }
    }

    fn subs(&self) -> std::sync::MutexGuard<'_, HashMap<String, Arc<Sub>>> {
        self.subs.lock().expect("订阅表锁")
    }

    /// `events/subscribe`：新建或刷新。
    pub(super) async fn subscribe(
        &self,
        hub: &Arc<EventsHub>,
        key: &str,
        params: &Map<String, Value>,
    ) -> Result<Value, ErrorData> {
        let (subscription, _) = Subscription::parse(hub, key, params).await?;
        let delivery = params
            .get("delivery")
            .and_then(Value::as_object)
            .ok_or_else(|| invalid_params("缺少 delivery（url 与 secret）"))?;
        if let Some(mode) = delivery.get("mode").and_then(Value::as_str)
            && mode != "webhook"
        {
            return Err(error(
                codes::UNSUPPORTED,
                "Unsupported",
                Some(json!({"feature": "deliveryMode", "value": mode})),
            ));
        }
        let url = self.parse_url(delivery.get("url"))?;
        let secret = parse_secret(delivery.get("secret"))?;
        let ttl = self.grant_ttl(params)?;
        let supplied = cursor(params)?;
        let max_age = millis(params, "maxAgeMs")?;
        let principal = fingerprint(key);
        let id = derive_id(&principal, url.as_str(), &subscription.name, &subscription.arguments);
        let expires_at = Utc::now() + chrono::Duration::from_std(ttl).unwrap_or(chrono::Duration::hours(1));

        // 每次订阅与刷新都重新判定权限
        let probe = probe(hub, key, &subscription, None, None).await;
        if let Err(error_value) = &probe {
            if is_permission_error(error_value)
                && let Some(existing) = self.subs().remove(&id)
            {
                existing.cancel.cancel();
            }
            return Err(from_api(error_value));
        }

        let existing = self.subs().get(&id).cloned();
        if let Some(sub) = existing.filter(|sub| !sub.cancel.is_cancelled()) {
            let mut state = sub.state();
            if state.secrets.first().is_none_or(|current| current.raw != secret.raw) {
                for old in &mut state.secrets {
                    old.retire_at.get_or_insert(Instant::now() + ROTATION_GRACE);
                }
                state.secrets.insert(0, secret);
            }
            state.expires_at = expires_at;
            // 状态取自恢复之前：active 为 false 说明投递曾被暂停，这次刷新刚把它恢复
            let status = state.status();
            state.active = true;
            let response = json!({
                "resultType": "complete",
                "id": sub.id,
                "refreshBefore": rfc3339(expires_at),
                "cursor": state.watermark,
                "truncated": false,
                "deliveryStatus": status,
            });
            drop(state);
            sub.resume.notify_waiters();
            return Ok(response);
        }

        if self.subs().len() >= self.settings.webhook_max_subscriptions {
            return Err(error(
                codes::RESOURCE_EXHAUSTED,
                "ResourceExhausted",
                Some(json!({"limit": "subscriptions", "max": self.settings.webhook_max_subscriptions})),
            ));
        }
        self.verify_endpoint(&principal, &url, &id, &secret).await?;

        let (watermark, truncated) = match supplied.as_deref() {
            None => (probe.ok().and_then(|head| head.cursor), false),
            Some(start) => {
                let replay =
                    probe_from(hub, key, &subscription, start, since(max_age)).await.map_err(|e| from_api(&e))?;
                let from = if replay.truncated { replay.from.clone() } else { Some(start.to_owned()) };
                (from, replay.truncated)
            }
        };
        let sub = Arc::new(Sub {
            id: id.clone(),
            key: key.to_owned(),
            url,
            subscription,
            cancel: CancellationToken::new(),
            resume: Notify::new(),
            state: Mutex::new(State {
                secrets: vec![secret],
                expires_at,
                watermark: watermark.clone(),
                active: true,
                last_delivery_at: None,
                last_error: None,
                failed_since: None,
                outcomes: VecDeque::new(),
            }),
        });
        if let Some(previous) = self.subs().insert(id.clone(), sub.clone()) {
            previous.cancel.cancel();
        }
        tokio::spawn(worker(hub.clone(), sub));
        self.ensure_sweeper(hub);
        Ok(json!({
            "resultType": "complete",
            "id": id,
            "refreshBefore": rfc3339(expires_at),
            "cursor": watermark,
            "truncated": truncated,
        }))
    }

    /// `events/unsubscribe`：立即停止投递并删除。
    pub(super) async fn unsubscribe(
        &self,
        hub: &Arc<EventsHub>,
        key: &str,
        params: &Map<String, Value>,
    ) -> Result<Value, ErrorData> {
        let (subscription, _) = Subscription::parse(hub, key, params).await?;
        let url = params
            .get("delivery")
            .and_then(|delivery| delivery.get("url"))
            .ok_or_else(|| invalid_params("缺少 delivery.url"))
            .and_then(|value| self.parse_url(Some(value)))?;
        let id = derive_id(&fingerprint(key), url.as_str(), &subscription.name, &subscription.arguments);
        let Some(sub) = self.subs().remove(&id) else {
            return Err(error(codes::NOT_FOUND, "NotFound", Some(json!({"kind": "subscription"}))));
        };
        sub.cancel.cancel();
        Ok(json!({ "resultType": "complete" }))
    }

    fn grant_ttl(&self, params: &Map<String, Value>) -> Result<Duration, ErrorData> {
        let settings = &self.settings;
        Ok(match params.get("ttlMs") {
            None => settings.webhook_ttl_default,
            // 请求永不过期：订阅只存内存，授予上限时长
            Some(Value::Null) => settings.webhook_ttl_max,
            Some(value) => {
                let ms = value.as_u64().ok_or_else(|| invalid_params("ttlMs 必须是非负整数（毫秒）或 null"))?;
                Duration::from_millis(ms).clamp(settings.webhook_ttl_min, settings.webhook_ttl_max)
            }
        })
    }

    fn parse_url(&self, value: Option<&Value>) -> Result<Url, ErrorData> {
        let raw = value.and_then(Value::as_str).ok_or_else(|| invalid_params("缺少 delivery.url"))?;
        let url = Url::parse(raw).map_err(|_| invalid_params("delivery.url 不是合法的地址"))?;
        let scheme_ok = url.scheme() == "https" || (self.settings.webhook_allow_private && url.scheme() == "http");
        if !scheme_ok {
            return Err(invalid_params("delivery.url 必须使用 https"));
        }
        if url.host_str().is_none_or(str::is_empty) || !url.username().is_empty() || url.password().is_some() {
            return Err(invalid_params("delivery.url 必须带主机名且不能含账号密码"));
        }
        if let Some(ip) = literal_ip(&url)
            && !self.settings.webhook_allow_private
            && !is_global(ip)
        {
            return Err(invalid_params("delivery.url 指向内网或保留地址"));
        }
        Ok(url)
    }

    /// 端点校验：登记过的地址前缀、缓存的握手结果，或现在做一次握手。
    async fn verify_endpoint(&self, principal: &str, url: &Url, id: &str, secret: &Secret) -> Result<(), ErrorData> {
        if self.settings.webhook_allowlist.iter().any(|prefix| url.as_str().starts_with(prefix.as_str())) {
            return Ok(());
        }
        let cache_key = (principal.to_owned(), url.as_str().to_owned());
        if self.verified.lock().expect("握手缓存锁").get(&cache_key).is_some_and(|until| *until > Instant::now()) {
            return Ok(());
        }
        let host = url.host_str().unwrap_or_default().to_owned();
        {
            let mut rate = self.verify_rate.lock().expect("握手限速锁");
            let window = rate.entry(host).or_default();
            let now = Instant::now();
            while window.front().is_some_and(|at| now.duration_since(*at) > Duration::from_secs(60)) {
                window.pop_front();
            }
            if window.len() >= VERIFY_PER_HOST_PER_MINUTE {
                return Err(error(
                    codes::RESOURCE_EXHAUSTED,
                    "ResourceExhausted",
                    Some(json!({"limit": "verifications"})),
                ));
            }
            window.push_back(now);
        }
        let challenge = random_token();
        let body = serde_json::to_vec(&json!({"type": "verification", "challenge": challenge})).expect("握手请求体");
        let message_id = format!("msg_verification_{}", random_token());
        let timestamp = Utc::now().timestamp();
        let signature = {
            let mut state = State {
                secrets: vec![Secret { bytes: secret.bytes.clone(), raw: secret.raw.clone(), retire_at: None }],
                expires_at: Utc::now(),
                watermark: None,
                active: true,
                last_delivery_at: None,
                last_error: None,
                failed_since: None,
                outcomes: VecDeque::new(),
            };
            state.signature(&message_id, timestamp, &body)
        };
        let response = self.post(url, id, &message_id, timestamp, &signature, body).await.map_err(callback_error)?;
        if !(200..300).contains(&response.0) {
            return Err(callback_error(status_category(response.0)));
        }
        let echoed = serde_json::from_slice::<Value>(&response.1)
            .ok()
            .and_then(|value| value.get("challenge").and_then(Value::as_str).map(str::to_owned))
            .unwrap_or_default();
        if !constant_time_eq(echoed.as_bytes(), challenge.as_bytes()) {
            return Err(callback_error("challenge_failed"));
        }
        self.verified.lock().expect("握手缓存锁").insert(cache_key, Instant::now() + VERIFIED_TTL);
        Ok(())
    }

    /// 发一次 POST，返回状态码与（最多 4 KiB 的）响应体；失败时给出类别。
    async fn post(
        &self,
        url: &Url,
        subscription_id: &str,
        message_id: &str,
        timestamp: i64,
        signature: &str,
        body: Vec<u8>,
    ) -> Result<(u16, Vec<u8>), &'static str> {
        if let Some(ip) = literal_ip(url)
            && !self.settings.webhook_allow_private
            && !is_global(ip)
        {
            return Err("connection_refused");
        }
        let response = self
            .http
            .post(url.clone())
            .header(reqwest::header::CONTENT_TYPE, "application/json")
            .header("webhook-id", message_id)
            .header("webhook-timestamp", timestamp.to_string())
            .header("webhook-signature", signature)
            .header("X-MCP-Subscription-Id", subscription_id)
            .body(body)
            .send()
            .await
            .map_err(|error_value| transport_category(&error_value))?;
        let status = response.status().as_u16();
        let mut bytes = response.bytes().await.map(|b| b.to_vec()).unwrap_or_default();
        bytes.truncate(4096);
        Ok((status, bytes))
    }

    /// 投递一条消息（事件或控制信封），按退避重试。
    async fn deliver(&self, sub: &Sub, message_id: &str, body: Value) -> Outcome {
        let bytes = serde_json::to_vec(&body).expect("投递请求体");
        if bytes.len() > MAX_BODY {
            tracing::warn!(subscription = %sub.id, size = bytes.len(), "webhook 投递超过 256 KiB，放弃");
            return Outcome::Abandoned;
        }
        for delay in BACKOFF {
            loop {
                let active = sub.state().active;
                if active {
                    break;
                }
                // 暂停期间不消耗重试次数，等刷新恢复
                tokio::select! {
                    () = sub.cancel.cancelled() => return Outcome::Cancelled,
                    () = sub.resume.notified() => {}
                }
            }
            tokio::select! {
                () = sub.cancel.cancelled() => return Outcome::Cancelled,
                () = tokio::time::sleep(delay) => {}
            }
            let timestamp = Utc::now().timestamp();
            let signature = sub.state().signature(message_id, timestamp, &bytes);
            let result = self.post(&sub.url, &sub.id, message_id, timestamp, &signature, bytes.clone()).await;
            match result {
                Ok((status, _)) if (200..300).contains(&status) => {
                    sub.state().record(true, None);
                    return Outcome::Delivered;
                }
                Ok((status @ (410 | 413), _)) => {
                    sub.state().record(false, Some(status_category(status)));
                    return Outcome::Abandoned;
                }
                Ok((status, _)) => sub.state().record(false, Some(status_category(status))),
                Err(category) => sub.state().record(false, Some(category)),
            }
        }
        Outcome::Abandoned
    }

    /// 结束订阅：尽力发一个 terminated 信封后删除。
    async fn terminate(&self, sub: &Sub, reason: String) {
        let message_id = format!("msg_terminated_{}", random_token());
        let body = json!({
            "type": "terminated",
            "error": { "code": codes::FORBIDDEN, "message": "Forbidden", "data": { "reason": reason } },
        });
        let bytes = serde_json::to_vec(&body).expect("终止信封");
        let timestamp = Utc::now().timestamp();
        let signature = sub.state().signature(&message_id, timestamp, &bytes);
        let _ = self.post(&sub.url, &sub.id, &message_id, timestamp, &signature, bytes).await;
        self.remove(sub);
    }

    fn remove(&self, sub: &Sub) {
        let mut subs = self.subs();
        if subs.get(&sub.id).is_some_and(|current| std::ptr::eq(current.as_ref(), sub)) {
            subs.remove(&sub.id);
        }
        sub.cancel.cancel();
    }

    fn ensure_sweeper(&self, hub: &Arc<EventsHub>) {
        self.sweeper.get_or_init(|| {
            let hub = Arc::downgrade(hub);
            tokio::spawn(async move {
                let mut tick = tokio::time::interval(Duration::from_secs(30));
                loop {
                    tick.tick().await;
                    let Some(hub) = hub.upgrade() else { break };
                    let now = Utc::now();
                    let expired: Vec<Arc<Sub>> = {
                        let mut subs = hub.webhooks.subs();
                        let ids: Vec<String> = subs
                            .iter()
                            .filter(|(_, sub)| sub.state().expires_at <= now)
                            .map(|(id, _)| id.clone())
                            .collect();
                        ids.iter().filter_map(|id| subs.remove(id)).collect()
                    };
                    for sub in expired {
                        tracing::info!(subscription = %sub.id, "webhook 订阅到期，回收");
                        sub.cancel.cancel();
                    }
                }
            });
        });
    }
}

/// 订阅的投递循环：长轮询后端，逐条投递，推进水位。
async fn worker(hub: Arc<EventsHub>, sub: Arc<Sub>) {
    let registry = &hub.webhooks;
    let mut position = sub.state().watermark.clone();
    let mut started = false;
    loop {
        if sub.cancel.is_cancelled() {
            break;
        }
        let query = FetchQuery {
            name: &sub.subscription.name,
            app: sub.subscription.app.as_deref(),
            cursor: position.as_deref(),
            since: None,
            limit: BATCH,
            // 第一批立即取（回放积压），之后长轮询
            wait: started.then(|| hub.upstream_wait()),
        };
        started = true;
        let batch = tokio::select! {
            () = sub.cancel.cancelled() => break,
            result = upstream::fetch(hub.runtime(), &sub.key, &query) => result,
        };
        let batch = match batch {
            Ok(batch) => batch,
            Err(error_value) if is_permission_error(&error_value) => {
                registry.terminate(&sub, error_value.describe()).await;
                break;
            }
            Err(error_value) => {
                tracing::warn!(subscription = %sub.id, error = %error_value, "取事件失败，稍后重试");
                tokio::select! {
                    () = sub.cancel.cancelled() => break,
                    () = tokio::time::sleep(Duration::from_secs(5)) => {}
                }
                continue;
            }
        };
        if batch.truncated {
            let gap = json!({ "type": "gap", "cursor": batch.from });
            let message_id = format!("msg_gap_{}", random_token());
            if matches!(registry.deliver(&sub, &message_id, gap).await, Outcome::Cancelled) {
                break;
            }
            position = batch.from.clone();
            sub.state().watermark = batch.from.clone();
        }
        for event in &batch.events {
            if deliver_event(registry, &sub, event).await {
                return;
            }
            position = event.cursor.clone();
            sub.state().watermark = event.cursor.clone();
        }
        if batch.events.is_empty() && batch.cursor.is_some() {
            position = batch.cursor.clone();
            sub.state().watermark = batch.cursor.clone();
        }
    }
}

/// 投递一条事件；返回 true 表示订阅已取消。
async fn deliver_event(registry: &Registry, sub: &Sub, event: &UpstreamEvent) -> bool {
    let watermark = sub.state().watermark.clone();
    let body = event.occurrence(Some(watermark.as_deref()));
    let message_id = format!("msg_{}", random_token());
    matches!(registry.deliver(sub, &message_id, body).await, Outcome::Cancelled)
}

async fn probe(
    hub: &EventsHub,
    key: &str,
    subscription: &Subscription,
    cursor: Option<&str>,
    since: Option<DateTime<Utc>>,
) -> Result<FetchResult, ApiError> {
    let query =
        FetchQuery { name: &subscription.name, app: subscription.app.as_deref(), cursor, since, limit: 1, wait: None };
    upstream::fetch(hub.runtime(), key, &query).await
}

async fn probe_from(
    hub: &EventsHub,
    key: &str,
    subscription: &Subscription,
    start: &str,
    since: Option<DateTime<Utc>>,
) -> Result<FetchResult, ApiError> {
    probe(hub, key, subscription, Some(start), since).await
}

fn parse_secret(value: Option<&Value>) -> Result<Secret, ErrorData> {
    let raw = value.and_then(Value::as_str).ok_or_else(|| invalid_params("缺少 delivery.secret"))?;
    let encoded = raw.strip_prefix("whsec_").ok_or_else(|| invalid_params("delivery.secret 必须以 whsec_ 开头"))?;
    let bytes = BASE64.decode(encoded).map_err(|_| invalid_params("delivery.secret 不是合法的 base64"))?;
    if !(24..=64).contains(&bytes.len()) {
        return Err(invalid_params("delivery.secret 解码后必须是 24 到 64 字节"));
    }
    Ok(Secret { bytes, raw: raw.to_owned(), retire_at: None })
}

/// 订阅 ID：对（主体、地址、事件名、参数）的规范 JSON 取 SHA-256。
fn derive_id(principal: &str, url: &str, name: &str, arguments: &Map<String, Value>) -> String {
    let key = canonical(&json!({"principal": principal, "url": url, "name": name, "arguments": arguments}));
    let digest = Sha256::digest(serde_json::to_vec(&key).expect("订阅键"));
    format!("sub_{}", &hex::encode(digest)[..16])
}

/// 对象键排序后的规范形式（参数按规范 JSON 比较）。
fn canonical(value: &Value) -> Value {
    match value {
        Value::Object(map) => {
            let sorted: BTreeMap<&String, Value> = map.iter().map(|(k, v)| (k, canonical(v))).collect();
            Value::Object(sorted.into_iter().map(|(k, v)| (k.clone(), v)).collect())
        }
        Value::Array(items) => Value::Array(items.iter().map(canonical).collect()),
        other => other.clone(),
    }
}

fn rfc3339(at: DateTime<Utc>) -> String {
    at.to_rfc3339_opts(SecondsFormat::Secs, true)
}

fn random_token() -> String {
    uuid::Uuid::new_v4().simple().to_string()
}

fn constant_time_eq(left: &[u8], right: &[u8]) -> bool {
    if left.len() != right.len() {
        return false;
    }
    left.iter().zip(right).fold(0u8, |acc, (a, b)| acc | (a ^ b)) == 0
}

fn callback_error(category: &'static str) -> ErrorData {
    error(codes::CALLBACK_ENDPOINT_ERROR, "CallbackEndpointError", Some(json!({ "reason": category })))
}

fn status_category(status: u16) -> &'static str {
    if status >= 500 { "http_5xx" } else { "http_4xx" }
}

fn transport_category(error_value: &reqwest::Error) -> &'static str {
    if error_value.is_timeout() {
        return "timeout";
    }
    let mut source: Option<&dyn std::error::Error> = Some(error_value);
    while let Some(current) = source {
        let text = current.to_string().to_ascii_lowercase();
        if text.contains("certificate") || text.contains("tls") || text.contains("handshake") {
            return "tls_error";
        }
        source = current.source();
    }
    "connection_refused"
}

fn literal_ip(url: &Url) -> Option<IpAddr> {
    match url.host()? {
        url::Host::Ipv4(ip) => Some(IpAddr::V4(ip)),
        url::Host::Ipv6(ip) => Some(IpAddr::V6(ip)),
        url::Host::Domain(_) => None,
    }
}

/// IANA 特殊用途地址表里不可全局路由的网段。
static NON_GLOBAL: LazyLock<Vec<IpNet>> = LazyLock::new(|| {
    [
        "0.0.0.0/8",
        "10.0.0.0/8",
        "100.64.0.0/10",
        "127.0.0.0/8",
        "169.254.0.0/16",
        "172.16.0.0/12",
        "192.0.0.0/24",
        "192.0.2.0/24",
        "192.88.99.0/24",
        "192.168.0.0/16",
        "198.18.0.0/15",
        "198.51.100.0/24",
        "203.0.113.0/24",
        "224.0.0.0/4",
        "240.0.0.0/4",
        "255.255.255.255/32",
        "::/128",
        "::1/128",
        "64:ff9b:1::/48",
        "100::/64",
        "2001::/23",
        "2001:db8::/32",
        "fc00::/7",
        "fe80::/10",
        "ff00::/8",
    ]
    .iter()
    .map(|net| net.parse().expect("内置网段"))
    .collect()
});

/// 地址是否可全局路由（IPv4 映射的 IPv6 地址按其中的 IPv4 判断）。
pub(super) fn is_global(ip: IpAddr) -> bool {
    let ip = match ip {
        IpAddr::V6(v6) => v6.to_ipv4_mapped().map_or(IpAddr::V6(v6), IpAddr::V4),
        v4 => v4,
    };
    !NON_GLOBAL.iter().any(|net| net.contains(&ip))
}

/// 解析域名时就过滤掉内网与保留地址：连接只会用到通过校验的地址，Host 与 SNI 保持原域名。
struct GuardedResolver {
    allow_private: bool,
}

impl reqwest::dns::Resolve for GuardedResolver {
    fn resolve(&self, name: reqwest::dns::Name) -> reqwest::dns::Resolving {
        let allow_private = self.allow_private;
        Box::pin(async move {
            let addresses: Vec<SocketAddr> = tokio::net::lookup_host((name.as_str(), 0)).await?.collect();
            let allowed: Vec<SocketAddr> =
                addresses.into_iter().filter(|address| allow_private || is_global(address.ip())).collect();
            if allowed.is_empty() {
                return Err("回调地址解析到内网或保留地址".into());
            }
            let iter: reqwest::dns::Addrs = Box::new(allowed.into_iter());
            Ok(iter)
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn private_ranges_are_not_global() {
        for ip in
            ["10.1.2.3", "127.0.0.1", "169.254.1.1", "192.168.0.1", "::1", "fe80::1", "fd00::1", "::ffff:10.0.0.1"]
        {
            assert!(!is_global(ip.parse().unwrap()), "{ip} 应判为非全局");
        }
        for ip in ["8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"] {
            assert!(is_global(ip.parse().unwrap()), "{ip} 应判为全局");
        }
    }

    #[test]
    fn secret_must_be_standard_webhooks_format() {
        let good = format!("whsec_{}", BASE64.encode([7u8; 32]));
        assert!(parse_secret(Some(&Value::String(good))).is_ok());
        let short = format!("whsec_{}", BASE64.encode([7u8; 8]));
        assert!(parse_secret(Some(&Value::String(short))).is_err());
        assert!(parse_secret(Some(&Value::String("secret".into()))).is_err());
    }

    #[test]
    fn subscription_id_ignores_argument_order() {
        let a = json!({"app": "demo", "x": 1}).as_object().cloned().unwrap();
        let b = json!({"x": 1, "app": "demo"}).as_object().cloned().unwrap();
        assert_eq!(
            derive_id("p", "https://h/x", "ticket.created", &a),
            derive_id("p", "https://h/x", "ticket.created", &b)
        );
        assert_ne!(
            derive_id("p", "https://h/x", "ticket.created", &a),
            derive_id("q", "https://h/x", "ticket.created", &a)
        );
    }

    #[test]
    fn signature_follows_standard_webhooks() {
        // Standard Webhooks 规范里的示例
        let secret = parse_secret(Some(&Value::String("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw".into()))).unwrap();
        let mut state = State {
            secrets: vec![secret],
            expires_at: Utc::now(),
            watermark: None,
            active: true,
            last_delivery_at: None,
            last_error: None,
            failed_since: None,
            outcomes: VecDeque::new(),
        };
        let body = br#"{"test": 2432232314}"#;
        let signature = state.signature("msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, body);
        assert_eq!(signature, "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=");
    }

    #[test]
    fn suspension_needs_enough_attempts() {
        let mut state = State {
            secrets: Vec::new(),
            expires_at: Utc::now(),
            watermark: None,
            active: true,
            last_delivery_at: None,
            last_error: None,
            failed_since: None,
            outcomes: VecDeque::new(),
        };
        for _ in 0..99 {
            state.record(false, Some("http_5xx"));
        }
        assert!(state.active, "不足 100 次不暂停");
        state.record(false, Some("http_5xx"));
        assert!(!state.active);
        assert_eq!(state.last_error, Some("http_5xx"));
    }
}
