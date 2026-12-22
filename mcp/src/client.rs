//! Aegis 管理端 HTTP 客户端。
//!
//! 只做三件事：带上 MCP 密钥发请求、拆开 `{code, message, data}` 信封、把失败变成带错误码的错误。
//! 权限一律以服务端判定为准，客户端不做任何预判放行。

use std::collections::HashMap;
use std::sync::{LazyLock, Mutex};
use std::time::{Duration, Instant};

use percent_encoding::{AsciiSet, NON_ALPHANUMERIC, utf8_percent_encode};
use regex::Regex;
use reqwest::{Method, StatusCode};
use serde_json::{Map, Value};
use sha2::{Digest, Sha256};

use crate::config::Settings;

/// 路径参数的编码字符集：与 RFC 3986 的非保留字符一致，字母数字与 `-._~` 原样保留。
const PATH_SEGMENT: &AsciiSet = &NON_ALPHANUMERIC.remove(b'-').remove(b'.').remove(b'_').remove(b'~');

static PATH_PARAM: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"[:{]([A-Za-z_][A-Za-z0-9_]*)\}?").expect("路径参数正则"));
static BRACE_PARAM: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"\{([A-Za-z_][A-Za-z0-9_]*)\}").expect("花括号参数正则"));

/// Aegis 返回的业务错误（或网络错误）。
#[derive(Debug, Clone, thiserror::Error)]
#[error("{}", self.describe())]
pub struct ApiError {
    pub status: u16,
    pub code: i64,
    pub message: String,
    pub request_id: String,
}

impl ApiError {
    pub fn new(status: u16, code: i64, message: impl Into<String>) -> Self {
        Self { status, code, message: message.into(), request_id: String::new() }
    }

    /// 带下一步提示的完整说明，直接交给模型。
    pub fn describe(&self) -> String {
        let mut text = format!("Aegis 拒绝了请求（HTTP {}，错误码 {}）：{}", self.status, self.code, self.message);
        if let Some(hint) = error_hint(self.code) {
            text.push_str("\n提示：");
            text.push_str(hint);
        }
        if !self.request_id.is_empty() {
            text.push_str("\n请求编号：");
            text.push_str(&self.request_id);
        }
        text
    }
}

/// 与后端 MCP 密钥错误码一一对应（docs/mcp.md），让模型知道下一步该怎么办而不是盲目重试。
pub fn error_hint(code: i64) -> Option<&'static str> {
    Some(match code {
        40110 => "凭证无效。检查 AEGIS_MCP_KEY 是否完整、是否以 aegis_mcp_ 开头。",
        40160 => "MCP 密钥无效。可能被轮换过，请到控制台重新复制明文。",
        40161 => "MCP 密钥已过期，需要在控制台延长有效期或签发新密钥。",
        40162 => "MCP 密钥已停用或撤销，需要在控制台重新启用或签发新密钥。",
        40163 => "当前来源 IP 不在密钥的允许列表里。",
        40164 => "密钥的权限范围不包含这个操作。不要重试，告诉用户需要在控制台为密钥追加对应权限点。",
        40165 => "密钥没有授权这个应用。用 whoami 查看密钥可访问的应用。",
        40166 => "这是只读密钥，只能调用查询接口，不能执行写操作。",
        40167 => "这个接口只接受控制台登录会话，MCP 不能调用。",
        40168 => "调用过于频繁，稍等一分钟再试。",
        40311 => "管理员本人没有这项权限，密钥无法超出签发人的权限。",
        40301 => "该接口只允许超级管理员调用，且密钥需授予「全部权限」。",
        40058 => "这个接口按应用作用域鉴权，需要在路径或参数里带上应用（appkey 或 appid）。",
        40315 => "该接口未在后端登记权限规则，任何凭证都无法调用。",
        _ => return None,
    })
}

struct Cached {
    value: Value,
    expires: Instant,
}

/// 管理端 HTTP 客户端，进程内共享。
pub struct AegisClient {
    http: reqwest::Client,
    base_url: String,
    timeout: Duration,
    cache: Mutex<HashMap<String, Cached>>,
}

impl AegisClient {
    pub fn new(settings: &Settings) -> Self {
        let http = reqwest::Client::builder()
            .timeout(settings.timeout)
            .danger_accept_invalid_certs(!settings.verify_tls)
            .redirect(reqwest::redirect::Policy::none())
            .user_agent(concat!("aegis-mcp/", env!("CARGO_PKG_VERSION")))
            .build()
            .expect("构建 HTTP 客户端");
        Self { http, base_url: settings.base_url.clone(), timeout: settings.timeout, cache: Mutex::new(HashMap::new()) }
    }

    fn build(
        &self,
        method: &str,
        path: &str,
        key: &str,
        query: Option<&Map<String, Value>>,
        body: Option<&Value>,
        accept: &str,
    ) -> Result<reqwest::RequestBuilder, ApiError> {
        if key.is_empty() {
            return Err(ApiError::new(401, 40110, "未提供 MCP 密钥"));
        }
        let method = Method::from_bytes(method.to_ascii_uppercase().as_bytes())
            .map_err(|_| ApiError::new(400, 0, format!("不支持的 HTTP 方法：{method}")))?;
        let mut request = self
            .http
            .request(method.clone(), format!("{}{}", self.base_url, path))
            .bearer_auth(key)
            .header(reqwest::header::ACCEPT, accept);
        let params = clean_query(query);
        if !params.is_empty() {
            request = request.query(&params);
        }
        if let Some(body) = body
            && method != Method::GET
            && method != Method::HEAD
        {
            request = request.json(body);
        }
        Ok(request)
    }

    /// 发一次管理端请求，返回信封里的 data（无信封时返回原始 JSON / 文本）。
    pub async fn request(
        &self,
        method: &str,
        path: &str,
        key: &str,
        query: Option<&Map<String, Value>>,
        body: Option<&Value>,
    ) -> Result<Value, ApiError> {
        self.request_within(method, path, key, query, body, self.timeout).await
    }

    /// 同 [`request`](Self::request)，单独指定超时：后端要实际读写外部存储等耗时较长的接口用。
    pub async fn request_within(
        &self,
        method: &str,
        path: &str,
        key: &str,
        query: Option<&Map<String, Value>>,
        body: Option<&Value>,
        timeout: Duration,
    ) -> Result<Value, ApiError> {
        let timeout = timeout.max(self.timeout);
        let request = self.build(method, path, key, query, body, "application/json")?.timeout(timeout);
        let response = request.send().await.map_err(|error| transport_error(error, timeout))?;
        unwrap(response).await
    }

    /// 事件流接口（`application/x-ndjson`，一行一个 `{type, ...}`）：忽略 progress 行，
    /// 返回 result 行的 data，error 行变成 [`ApiError`]。开始前就失败的请求仍是普通信封。
    /// 这类接口可能远超普通请求的超时，`timeout` 单独指定。
    pub async fn request_ndjson(
        &self,
        method: &str,
        path: &str,
        key: &str,
        body: Option<&Value>,
        timeout: Duration,
    ) -> Result<Value, ApiError> {
        let request =
            self.build(method, path, key, None, body, "application/x-ndjson, application/json")?.timeout(timeout);
        let mut response = request.send().await.map_err(|error| transport_error(error, timeout))?;
        let is_stream = response
            .headers()
            .get(reqwest::header::CONTENT_TYPE)
            .and_then(|value| value.to_str().ok())
            .is_some_and(|value| value.contains("ndjson"));
        if !is_stream {
            return unwrap(response).await;
        }
        let status = response.status().as_u16();
        let mut buffer: Vec<u8> = Vec::new();
        loop {
            let chunk = response.chunk().await.map_err(|error| transport_error(error, timeout))?;
            let done = chunk.is_none();
            if let Some(bytes) = chunk {
                buffer.extend_from_slice(&bytes);
            } else {
                buffer.push(b'\n');
            }
            while let Some(end) = buffer.iter().position(|byte| *byte == b'\n') {
                let line: Vec<u8> = buffer.drain(..=end).collect();
                if let Some(result) = stream_event(&line, status)? {
                    return Ok(result);
                }
            }
            if done {
                return Err(ApiError::new(502, 0, "连接中断，没有收到结果"));
            }
        }
    }

    /// 免鉴权的公开资源（/openapi.json）。
    pub async fn get_public(&self, path: &str) -> Result<Value, ApiError> {
        let response = self
            .http
            .get(format!("{}{}", self.base_url, path))
            .send()
            .await
            .map_err(|error| transport_error(error, self.timeout))?;
        unwrap(response).await
    }

    /// 带过期时间的读取缓存。
    pub async fn cached<F, Fut>(&self, cache_key: &str, ttl: Duration, loader: F) -> Result<Value, ApiError>
    where
        F: FnOnce() -> Fut,
        Fut: std::future::Future<Output = Result<Value, ApiError>>,
    {
        {
            let cache = self.cache.lock().expect("缓存锁");
            if let Some(hit) = cache.get(cache_key)
                && hit.expires > Instant::now()
            {
                return Ok(hit.value.clone());
            }
        }
        let value = loader().await?;
        self.cache
            .lock()
            .expect("缓存锁")
            .insert(cache_key.to_owned(), Cached { value: value.clone(), expires: Instant::now() + ttl });
        Ok(value)
    }

    /// 让某一类缓存立即失效（写操作之后权限快照可能变化）。
    pub fn invalidate(&self, prefix: &str) {
        self.cache.lock().expect("缓存锁").retain(|name, _| !name.starts_with(prefix));
    }

    pub async fn openapi(&self) -> Result<Value, ApiError> {
        self.cached("openapi", Duration::from_secs(600), || self.get_public("/openapi.json")).await
    }

    pub async fn whoami(&self, key: &str) -> Result<Value, ApiError> {
        let cache_key = format!("whoami:{}", fingerprint(key));
        self.cached(&cache_key, Duration::from_secs(60), || {
            self.request("GET", "/api/admin/mcp/whoami", key, None, None)
        })
        .await
    }

    pub async fn endpoints(&self, key: &str) -> Result<Vec<Value>, ApiError> {
        let cache_key = format!("endpoints:{}", fingerprint(key));
        let data = self
            .cached(&cache_key, Duration::from_secs(300), || {
                self.request("GET", "/api/admin/mcp/endpoints", key, None, None)
            })
            .await?;
        Ok(data.get("items").and_then(Value::as_array).cloned().unwrap_or_default())
    }
}

/// 把 `/api/admin/apps/:appkey/users/{userId}` 这种模板填成具体路径；用掉的参数从表里移除。
pub fn build_path(template: &str, params: &mut Map<String, Value>) -> Result<String, String> {
    let mut missing = Vec::new();
    let path = PATH_PARAM.replace_all(template, |caps: &regex::Captures<'_>| {
        let name = &caps[1];
        match params.remove(name) {
            Some(value) if !is_blank(&value) => {
                let text = match value {
                    Value::String(text) => text,
                    other => other.to_string(),
                };
                utf8_percent_encode(&text, PATH_SEGMENT).to_string()
            }
            _ => {
                missing.push(name.to_owned());
                caps[0].to_owned()
            }
        }
    });
    if !missing.is_empty() {
        return Err(format!("缺少路径参数：{}（模板 {template}）", missing.join(", ")));
    }
    let path = path.into_owned();
    Ok(if path.starts_with('/') { path } else { format!("/{path}") })
}

/// OpenAPI 的 `{x}` 与 gin 的 `:x` 统一成 gin 写法，便于两份目录对照。
pub fn normalize_template(path: &str) -> String {
    BRACE_PARAM.replace_all(path, ":$1").into_owned()
}

fn is_blank(value: &Value) -> bool {
    matches!(value, Value::Null) || value.as_str().is_some_and(str::is_empty)
}

/// 查询参数：去掉空值，布尔写成 true / false，数组用逗号连接。
fn clean_query(query: Option<&Map<String, Value>>) -> Vec<(String, String)> {
    let Some(query) = query else { return Vec::new() };
    query
        .iter()
        .filter_map(|(name, value)| {
            let text = match value {
                Value::Null => return None,
                Value::String(text) if text.is_empty() => return None,
                Value::String(text) => text.clone(),
                Value::Bool(flag) => flag.to_string(),
                Value::Array(items) => items
                    .iter()
                    .map(|item| match item {
                        Value::String(text) => text.clone(),
                        other => other.to_string(),
                    })
                    .collect::<Vec<_>>()
                    .join(","),
                other => other.to_string(),
            };
            Some((name.clone(), text))
        })
        .collect()
}

/// 请求没有得到响应时的错误。
fn transport_error(error: reqwest::Error, timeout: Duration) -> ApiError {
    if error.is_timeout() {
        ApiError::new(504, 0, format!("请求超时（{} 秒）：{error}", timeout.as_secs()))
    } else {
        ApiError::new(502, 0, format!("无法连接 Aegis：{error}"))
    }
}

async fn unwrap(response: reqwest::Response) -> Result<Value, ApiError> {
    let status = response.status();
    let header_request_id =
        response.headers().get("x-request-id").and_then(|value| value.to_str().ok()).unwrap_or_default().to_owned();
    let is_json = response
        .headers()
        .get(reqwest::header::CONTENT_TYPE)
        .and_then(|value| value.to_str().ok())
        .is_some_and(|value| value.contains("json"));
    let text = response.text().await.map_err(|error| ApiError::new(502, 0, format!("读取 Aegis 响应失败：{error}")))?;
    let payload =
        if is_json { serde_json::from_str::<Value>(&text).unwrap_or(Value::String(text)) } else { Value::String(text) };

    if let Value::Object(map) = &payload
        && map.contains_key("code")
        && map.contains_key("message")
    {
        let code = map.get("code").and_then(Value::as_i64).unwrap_or(0);
        if status.is_success() && code < 400 {
            return Ok(map.get("data").cloned().unwrap_or(Value::Null));
        }
        let request_id = map.get("requestId").and_then(Value::as_str).map(str::to_owned).unwrap_or(header_request_id);
        return Err(ApiError {
            status: status.as_u16(),
            code: if code == 0 { i64::from(status.as_u16()) } else { code },
            message: map.get("message").and_then(Value::as_str).unwrap_or_default().to_owned(),
            request_id,
        });
    }
    if !status.is_success() {
        let text = match &payload {
            Value::String(text) => text.clone(),
            other => other.to_string(),
        };
        let message: String = text.chars().take(500).collect();
        let message = if message.is_empty() { reason(status) } else { message };
        return Err(ApiError::new(status.as_u16(), i64::from(status.as_u16()), message));
    }
    Ok(payload)
}

/// 事件流的一行：result 返回 data，error 返回错误，其余（progress、空行）返回 None。
fn stream_event(line: &[u8], status: u16) -> Result<Option<Value>, ApiError> {
    let text = String::from_utf8_lossy(line);
    let text = text.trim();
    if text.is_empty() {
        return Ok(None);
    }
    let event: Value =
        serde_json::from_str(text).map_err(|error| ApiError::new(502, 0, format!("事件流格式错误：{error}")))?;
    match event.get("type").and_then(Value::as_str) {
        Some("result") => Ok(Some(event.get("data").cloned().unwrap_or(Value::Null))),
        Some("error") => {
            let code = event.get("code").and_then(Value::as_i64).unwrap_or(0);
            let message = event.get("message").and_then(Value::as_str).unwrap_or("请求失败");
            Err(ApiError::new(status, code, message))
        }
        _ => Ok(None),
    }
}

fn reason(status: StatusCode) -> String {
    status.canonical_reason().unwrap_or("请求失败").to_owned()
}

/// 缓存键用摘要：HTTP 模式下多把密钥共用一个进程，前缀相同的两把不能串了缓存。
pub fn fingerprint(key: &str) -> String {
    let digest = Sha256::digest(key.as_bytes());
    hex::encode(digest)[..24].to_owned()
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn build_path_fills_both_styles() {
        let mut params = json!({"appkey": "demo app", "userId": 12, "extra": 1}).as_object().cloned().unwrap();
        let path = build_path("/api/admin/apps/:appkey/users/{userId}", &mut params).unwrap();
        assert_eq!(path, "/api/admin/apps/demo%20app/users/12");
        assert!(params.contains_key("extra"));
        assert!(!params.contains_key("appkey"));
    }

    #[test]
    fn build_path_reports_missing() {
        let mut params = Map::new();
        let error = build_path("/api/admin/apps/:appkey", &mut params).unwrap_err();
        assert!(error.contains("appkey"));
    }

    #[test]
    fn normalize_converts_braces() {
        assert_eq!(normalize_template("/a/{x}/b/{y_1}"), "/a/:x/b/:y_1");
    }

    #[test]
    fn query_drops_empty_values() {
        let query = json!({"a": null, "b": "", "c": false, "d": [1, "x"], "e": 3});
        let cleaned = clean_query(query.as_object());
        assert_eq!(
            cleaned,
            vec![
                ("c".to_owned(), "false".to_owned()),
                ("d".to_owned(), "1,x".to_owned()),
                ("e".to_owned(), "3".to_owned())
            ]
        );
    }
}
