//! 内核与通用层：信封、错误提示、按请求解析密钥、参数校验、结果截断、call_api 的边界。

mod common;

use aegis_mcp::{ServerOptions, Settings};
use common::{Harness, KEY, MockBackend};
use serde_json::json;

#[tokio::test]
async fn key_is_sent_and_envelope_unwrapped() {
    let h = Harness::new().await;
    h.reply("GET", "/api/admin/mcp/whoami", json!({"admin": {"id": 1}, "apps": []}));
    assert_eq!(h.call("whoami", json!({})).await, json!({"admin": {"id": 1}, "apps": []}));
    assert_eq!(h.last().headers["authorization"], format!("Bearer {KEY}"));
}

#[tokio::test]
async fn permission_error_becomes_tool_error_with_hint() {
    let h = Harness::new().await;
    h.reply_error("GET", "/api/admin/apps/demo/wallet/stats", 403, 40164, "范围不包含");
    let text = h.call_error("wallet_stats", json!({"app": "demo"})).await;
    assert!(text.contains("40164") && text.contains("范围不包含") && text.contains("控制台"), "{text}");
}

#[tokio::test]
async fn missing_key_is_reported() {
    let backend = MockBackend::start().await;
    let settings = Settings::new(backend.base_url.clone(), "");
    let h = Harness::with_settings(backend, settings, ServerOptions::default()).await;
    let text = h.call_error("whoami", json!({})).await;
    assert!(text.contains("AEGIS_MCP_KEY"), "{text}");
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn arguments_are_validated_against_schema() {
    let h = Harness::new().await;
    let text = h.call_error("wallet_transactions", json!({"app": "demo", "type": "gift"})).await;
    assert!(text.contains("参数不合法"), "{text}");
    let text = h.call_error("wallet_get", json!({"app": "demo", "user_id": 0})).await;
    assert!(text.contains("参数不合法"), "{text}");
    let text = h.call_error("wallet_get", json!({"user_id": 3})).await;
    assert!(text.contains("参数不合法") && text.contains("app"), "{text}");
    assert!(h.requests().is_empty(), "校验失败不应发出请求");
}

#[tokio::test]
async fn long_results_are_truncated() {
    let backend = MockBackend::start().await;
    let mut settings = Settings::new(backend.base_url.clone(), KEY);
    settings.max_result_chars = 100;
    let h = Harness::with_settings(backend, settings, ServerOptions::default()).await;
    h.reply("GET", "/api/admin/apps/demo/wallet/stats", json!({"blob": "x".repeat(500)}));
    let result = h.raw_call("wallet_stats", json!({"app": "demo"})).await;
    let text = common::text_of(&result);
    assert!(text.contains("结果过长已截断"), "{text}");
    assert!(result.structured_content.is_none());
}

#[tokio::test]
async fn call_api_fills_path_params() {
    let h = Harness::new().await;
    h.call(
        "call_api",
        json!({"method": "PUT", "path": "/api/admin/apps/{appkey}/notices/:noticeId",
               "path_params": {"appkey": "demo", "noticeId": 5}, "body": {"title": "t"}}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", "/api/admin/apps/demo/notices/5"));
    assert_eq!(req.body(), json!({"title": "t"}));
}

#[tokio::test]
async fn call_api_rejects_session_only_paths() {
    let h = Harness::new().await;
    h.call_error("call_api", json!({"method": "POST", "path": "/api/admin/profile/mcp-keys"})).await;
    h.call_error("call_api", json!({"method": "GET", "path": "/api/v1/apps/demo/config"})).await;
    h.call_error("call_api", json!({"method": "GET", "path": "/api/admin/apps/:appkey"})).await;
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn list_endpoints_filters() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        "/api/admin/mcp/endpoints",
        json!({"items": [
            {"method": "GET", "path": "/api/admin/apps/:appkey/users", "handler": "AdminAppUsers", "group": "应用", "permission": "app:user:read", "allowed": true},
            {"method": "POST", "path": "/api/admin/apps/:appkey/vip/grant", "handler": "AdminGrantAppUserVip", "group": "会员", "permission": "app:write", "allowed": false, "reason": "只读密钥不能调用写接口"}
        ]}),
    );
    assert_eq!(h.call("list_endpoints", json!({"query": "vip"})).await["total"], 0);
    let shown = h.call("list_endpoints", json!({"query": "vip", "allowed_only": false})).await;
    assert_eq!(shown["items"][0]["reason"], "只读密钥不能调用写接口");
    assert_eq!(shown["groups"], json!({"会员": 1}));
}

#[tokio::test]
async fn describe_endpoint_merges_catalog_and_openapi() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        "/api/admin/mcp/endpoints",
        json!({"items": [{"method": "POST", "path": "/api/admin/apps/:appkey/wallet/adjust", "handler": "AdminWalletAdjust",
                          "group": "钱包", "permission": "app:write", "appScoped": true, "allowed": true}]}),
    );
    // openapi.json 是公开资源，测试后端照样包信封，客户端拆开后得到 data
    h.reply(
        "GET",
        "/openapi.json",
        json!({"paths": {"/api/admin/apps/{appkey}/wallet/adjust": {"post": {
            "parameters": [{"name": "appkey", "in": "path"}],
            "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["userId"],
                "properties": {"userId": {"type": "integer"}, "amount": {"type": "string"}}}}}}
        }}}}),
    );
    let result =
        h.call("describe_endpoint", json!({"method": "POST", "path": "/api/admin/apps/{appkey}/wallet/adjust"})).await;
    assert_eq!(result["path"], "/api/admin/apps/:appkey/wallet/adjust");
    assert_eq!(result["handler"], "AdminWalletAdjust");
    assert_eq!(result["pathParams"], json!(["appkey"]));
    assert_eq!(result["body"], json!({"userId*": "integer", "amount": "string"}));
    assert!(result["appHint"].is_string());
    h.call_error("describe_endpoint", json!({"method": "GET", "path": "/api/admin/nothing"})).await;
}

#[tokio::test]
async fn header_key_is_preferred_over_environment() {
    use aegis_mcp::scope::key_from_headers;
    let mut headers = http::HeaderMap::new();
    headers.insert("authorization", "Bearer aegis_mcp_abc".parse().unwrap());
    assert_eq!(key_from_headers(&headers).as_deref(), Some("aegis_mcp_abc"));
    let mut headers = http::HeaderMap::new();
    headers.insert("x-aegis-mcp-key", "aegis_mcp_xyz".parse().unwrap());
    assert_eq!(key_from_headers(&headers).as_deref(), Some("aegis_mcp_xyz"));
    let mut headers = http::HeaderMap::new();
    headers.insert("authorization", "Bearer something-else".parse().unwrap());
    assert_eq!(key_from_headers(&headers), None);
}
