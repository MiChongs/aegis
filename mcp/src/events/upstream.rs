//! 后端事件出口：事件类型目录与按游标取事件（可长轮询）。

use std::time::Duration;

use chrono::{DateTime, SecondsFormat, Utc};
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::client::{ApiError, fingerprint};
use crate::scope::Runtime;

use super::DELIVERY_MODES;

const CATALOG_PATH: &str = "/api/admin/mcp/events/catalog";
const EVENTS_PATH: &str = "/api/admin/mcp/events";

/// 后端目录里的一个事件类型。
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct EventType {
    pub name: String,
    #[serde(default)]
    pub title: Option<String>,
    #[serde(default)]
    pub description: String,
    /// 处理权限点（只有拥有它的管理员能订阅）
    #[serde(default)]
    pub permission: Option<String>,
    /// 作用域：app（按应用）/ platform（平台级）/ self（发给本人）
    #[serde(default)]
    pub scope: String,
    #[serde(default)]
    pub payload_schema: Value,
}

impl EventType {
    /// 订阅参数的 schema：所有事件类型都可以限定到一个应用。
    pub fn input_schema(&self) -> Value {
        json!({
            "type": "object",
            "properties": {
                "app": {
                    "type": "string",
                    "description": "只看某个应用：appKey 或数字应用 ID；留空为这把密钥可见的全部应用"
                }
            },
            "additionalProperties": false
        })
    }

    /// `events/list` 里的描述。
    pub fn descriptor(&self) -> Value {
        let mut description = self.description.clone();
        if let Some(permission) = self.permission.as_deref().filter(|p| !p.is_empty()) {
            description.push_str(&format!("（需要处理权限 {permission}）"));
        }
        let payload =
            if self.payload_schema.is_object() { self.payload_schema.clone() } else { json!({"type": "object"}) };
        let mut out = Map::new();
        out.insert("name".into(), self.name.clone().into());
        if let Some(title) = self.title.as_deref().filter(|t| !t.is_empty()) {
            out.insert("title".into(), title.into());
        }
        out.insert("description".into(), description.into());
        out.insert("delivery".into(), json!(DELIVERY_MODES));
        out.insert("inputSchema".into(), self.input_schema());
        out.insert("payloadSchema".into(), payload);
        Value::Object(out)
    }
}

/// 后端返回的一条事件。
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct UpstreamEvent {
    pub id: String,
    pub name: String,
    pub occurred_at: String,
    /// 这条事件之后的位置
    #[serde(default)]
    pub cursor: Option<String>,
    #[serde(default)]
    pub data: Value,
}

impl UpstreamEvent {
    /// 协议里的 EventOccurrence；`cursor` 为 None 时不带该字段（轮询的游标在响应层）。
    pub fn occurrence(&self, cursor: Option<Option<&str>>) -> Value {
        let mut out = Map::new();
        out.insert("eventId".into(), self.id.clone().into());
        out.insert("name".into(), self.name.clone().into());
        out.insert("timestamp".into(), normalize_time(&self.occurred_at).into());
        out.insert("data".into(), if self.data.is_object() { self.data.clone() } else { json!({}) });
        if let Some(cursor) = cursor {
            out.insert("cursor".into(), cursor.map_or(Value::Null, |c| c.into()));
        }
        Value::Object(out)
    }
}

fn normalize_time(raw: &str) -> String {
    DateTime::parse_from_rfc3339(raw)
        .map(|time| time.with_timezone(&Utc).to_rfc3339_opts(SecondsFormat::Millis, true))
        .unwrap_or_else(|_| raw.to_owned())
}

/// 一次取事件的条件。
#[derive(Debug, Clone)]
pub struct FetchQuery<'a> {
    pub name: &'a str,
    pub app: Option<&'a str>,
    /// None 表示从现在开始（只取当前位置）
    pub cursor: Option<&'a str>,
    /// 回放下限（maxAgeMs 换算）
    pub since: Option<DateTime<Utc>>,
    pub limit: usize,
    /// 没有事件时最多等多久（长轮询）
    pub wait: Option<Duration>,
}

/// 一次取事件的结果。
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct FetchResult {
    #[serde(default)]
    pub events: Vec<UpstreamEvent>,
    /// 这一批之后的位置
    #[serde(default)]
    pub cursor: Option<String>,
    /// 实际开始的位置（发生截断时比请求的游标靠后）
    #[serde(default)]
    pub from: Option<String>,
    #[serde(default)]
    pub truncated: bool,
    #[serde(default)]
    pub has_more: bool,
}

/// 事件类型目录（按密钥缓存五分钟）。
pub async fn catalog(runtime: &Runtime, key: &str) -> Result<Vec<EventType>, ApiError> {
    let cache_key = format!("events-catalog:{}", fingerprint(key));
    let data = runtime
        .client
        .cached(&cache_key, Duration::from_secs(300), || runtime.client.request("GET", CATALOG_PATH, key, None, None))
        .await?;
    let items = data.get("items").cloned().unwrap_or(Value::Array(Vec::new()));
    serde_json::from_value(items).map_err(|error| ApiError::new(502, 0, format!("事件目录格式无法识别：{error}")))
}

/// 按游标取一批事件。
pub async fn fetch(runtime: &Runtime, key: &str, query: &FetchQuery<'_>) -> Result<FetchResult, ApiError> {
    let mut params = Map::new();
    params.insert("types".into(), query.name.into());
    if let Some(app) = query.app {
        params.insert("app".into(), app.into());
    }
    if let Some(cursor) = query.cursor {
        params.insert("cursor".into(), cursor.into());
    }
    if let Some(since) = query.since {
        params.insert("since".into(), since.to_rfc3339_opts(SecondsFormat::Millis, true).into());
    }
    params.insert("limit".into(), (query.limit as u64).into());
    if let Some(wait) = query.wait {
        params.insert("wait".into(), wait.as_secs().max(1).into());
    }
    let data = runtime.client.request("GET", EVENTS_PATH, key, Some(&params), None).await?;
    serde_json::from_value(data).map_err(|error| ApiError::new(502, 0, format!("事件结果格式无法识别：{error}")))
}
