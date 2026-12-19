//! 进程级运行时，以及「这次调用用哪把密钥」。
//!
//! stdio 模式只有一把密钥（环境变量）；HTTP 模式下每个 MCP 客户端可以在请求头里带自己的密钥，
//! 同一进程服务多个管理员，因此密钥按请求解析，经任务局部变量传给工具，绝不放进全局状态。

use std::future::Future;
use std::sync::Arc;

use crate::client::AegisClient;
use crate::config::{KEY_PREFIX, Settings};
use crate::toolkit::ToolError;

/// 配置与共享的 HTTP 客户端。
pub struct Runtime {
    pub settings: Settings,
    pub client: AegisClient,
}

impl Runtime {
    pub fn new(settings: Settings) -> Arc<Self> {
        let client = AegisClient::new(&settings);
        Arc::new(Self { settings, client })
    }
}

/// 一次工具调用的上下文。
#[derive(Clone)]
pub struct CallScope {
    pub runtime: Arc<Runtime>,
    /// 请求头里带的密钥；为空时回退到环境变量里的密钥
    pub header_key: Option<String>,
}

tokio::task_local! {
    static SCOPE: CallScope;
}

/// 在给定上下文里执行一次调用。
pub async fn with_scope<F: Future>(scope: CallScope, future: F) -> F::Output {
    SCOPE.scope(scope, future).await
}

fn scope() -> CallScope {
    SCOPE.try_with(Clone::clone).expect("工具只能在 with_scope 建立的调用上下文里运行")
}

/// 当前调用的运行时。
pub fn runtime() -> Arc<Runtime> {
    scope().runtime
}

/// 本次工具调用使用的 MCP 密钥：请求头优先，其次环境变量。
pub fn current_key() -> Result<String, ToolError> {
    let scope = scope();
    if let Some(key) = scope.header_key.filter(|key| key.starts_with(KEY_PREFIX)) {
        return Ok(key);
    }
    let key = scope.runtime.settings.api_key.clone();
    if key.is_empty() {
        return Err(ToolError::new(
            "没有可用的 MCP 密钥：在 Aegis 控制台「个人资料 → MCP 密钥」签发后，设置环境变量 AEGIS_MCP_KEY\
             （或在 HTTP 请求头 Authorization 中携带 Bearer aegis_mcp_…）",
        ));
    }
    Ok(key)
}

/// 从 HTTP 请求头里取密钥：`Authorization: Bearer …` 或 `X-Aegis-MCP-Key`。
pub fn key_from_headers(headers: &http::HeaderMap) -> Option<String> {
    ["authorization", "x-aegis-mcp-key"].into_iter().find_map(|name| {
        let raw = headers.get(name)?.to_str().ok()?.trim();
        let value = if raw.len() > 7 && raw[..7].eq_ignore_ascii_case("bearer ") { raw[7..].trim() } else { raw };
        value.starts_with(KEY_PREFIX).then(|| value.to_owned())
    })
}
