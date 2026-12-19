//! 推送流 `events/stream`：一个请求一个订阅。先发 `notifications/events/active` 确认，
//! 之后向后端长轮询，事件到达即发 `notifications/events/event`，空闲满一个心跳间隔发 `notifications/events/heartbeat`
//! （带已检查到的位置，客户端据此推进游标）。权限失效发 `notifications/events/terminated` 并结束；
//! 一次取数失败发 `notifications/events/error`，订阅保持。客户端断开（HTTP）或发 `notifications/cancelled`（stdio）即停止。

use std::time::Duration;

use rmcp::model::{CustomNotification, ServerNotification};
use rmcp::service::RequestContext;
use rmcp::{ErrorData, RoleServer};
use serde_json::{Map, Value, json};
use tokio::time::Instant;

use super::upstream::{self, FetchQuery, FetchResult};
use super::{EventsHub, Subscription, codes, cursor, from_api, is_permission_error, millis, since, subscription_meta};

/// 每批最多取多少条。
const BATCH: usize = 100;

pub(super) async fn run(
    hub: &EventsHub,
    key: &str,
    params: &Map<String, Value>,
    context: &RequestContext<RoleServer>,
) -> Result<Value, ErrorData> {
    let (subscription, _) = Subscription::parse(hub, key, params).await?;
    let settings = &hub.runtime().settings.events;
    let heartbeat = millis(params, "heartbeatMs")?
        .map(Duration::from_millis)
        .unwrap_or(settings.heartbeat_default)
        .clamp(settings.heartbeat_min, settings.heartbeat_max);
    let supplied = cursor(params)?;
    let max_age = millis(params, "maxAgeMs")?;
    let stream = Stream { hub, key, subscription: &subscription, context };

    // 订阅无效时直接以 JSON-RPC 错误回复，不建立流
    let first = stream
        .fetch(supplied.as_deref(), if supplied.is_some() { since(max_age) } else { None }, None)
        .await
        .map_err(|error_value| from_api(&error_value))?;
    let start = if supplied.is_none() {
        first.cursor.clone()
    } else if first.truncated {
        first.from.clone()
    } else {
        supplied.clone()
    };
    stream
        .notify(
            "notifications/events/active",
            json!({
                "cursor": start,
                "truncated": first.truncated,
                "heartbeatMs": heartbeat.as_millis() as u64,
            }),
        )
        .await?;

    let mut position = if supplied.is_none() { first.cursor.clone() } else { start.clone() };
    let mut last_sent = Instant::now();
    // 带游标时第一批就是回放的开头；截断已在确认通知里说明
    let mut pending = supplied.is_some().then_some(FetchResult { truncated: false, ..first });
    let mut failures: u32 = 0;
    loop {
        let batch = match pending.take() {
            Some(batch) => Ok(batch),
            None => {
                let due = heartbeat.saturating_sub(last_sent.elapsed());
                let wait = due.min(hub.upstream_wait()).max(Duration::from_secs(1));
                tokio::select! {
                    () = context.ct.cancelled() => break,
                    result = stream.fetch(position.as_deref(), None, Some(wait)) => result,
                }
            }
        };
        match batch {
            Ok(batch) => {
                failures = 0;
                if batch.truncated {
                    stream
                        .notify(
                            "notifications/events/active",
                            json!({
                                "cursor": batch.from,
                                "truncated": true,
                                "heartbeatMs": heartbeat.as_millis() as u64,
                            }),
                        )
                        .await?;
                    last_sent = Instant::now();
                }
                for event in &batch.events {
                    let params = event.occurrence(Some(event.cursor.as_deref()));
                    stream.notify("notifications/events/event", params).await?;
                    last_sent = Instant::now();
                }
                if batch.cursor.is_some() {
                    position = batch.cursor.clone();
                }
                if batch.has_more {
                    continue;
                }
                if last_sent.elapsed() >= heartbeat.saturating_sub(Duration::from_millis(500)) {
                    stream.notify("notifications/events/heartbeat", json!({ "cursor": position })).await?;
                    last_sent = Instant::now();
                }
            }
            Err(error_value) if is_permission_error(&error_value) => {
                let error = json!({
                    "code": codes::FORBIDDEN,
                    "message": "Forbidden",
                    "data": { "reason": error_value.describe() },
                });
                stream.notify("notifications/events/terminated", json!({ "error": error })).await?;
                break;
            }
            Err(error_value) => {
                failures = failures.saturating_add(1);
                let error = json!({
                    "code": codes::INTERNAL,
                    "message": "UpstreamError",
                    "data": { "reason": error_value.describe() },
                });
                stream.notify("notifications/events/error", json!({ "error": error })).await?;
                last_sent = Instant::now();
                // 退避后重试，最长不超过一个心跳间隔
                let backoff = Duration::from_secs(2u64.saturating_pow(failures.min(5))).min(heartbeat);
                tokio::select! {
                    () = context.ct.cancelled() => break,
                    () = tokio::time::sleep(backoff) => {}
                }
            }
        }
    }
    Ok(json!({ "resultType": "complete", "_meta": subscription_meta(&context.id) }))
}

struct Stream<'a> {
    hub: &'a EventsHub,
    key: &'a str,
    subscription: &'a Subscription,
    context: &'a RequestContext<RoleServer>,
}

impl Stream<'_> {
    async fn fetch(
        &self,
        cursor: Option<&str>,
        since: Option<chrono::DateTime<chrono::Utc>>,
        wait: Option<Duration>,
    ) -> Result<FetchResult, crate::client::ApiError> {
        let query = FetchQuery {
            name: &self.subscription.name,
            app: self.subscription.app.as_deref(),
            cursor,
            since,
            limit: BATCH,
            wait,
        };
        upstream::fetch(self.hub.runtime(), self.key, &query).await
    }

    /// 发一条本订阅的通知；连接已断开时以内部错误结束请求。
    async fn notify(&self, method: &str, mut params: Value) -> Result<(), ErrorData> {
        if let Value::Object(map) = &mut params {
            map.insert("_meta".into(), subscription_meta(&self.context.id));
        }
        let notification = ServerNotification::CustomNotification(CustomNotification::new(method, Some(params)));
        self.context
            .peer
            .send_notification(notification)
            .await
            .map_err(|error| ErrorData::internal_error(format!("推送流已断开：{error}"), None))
    }
}
