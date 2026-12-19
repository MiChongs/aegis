//! audit 模块：登录 / 会话审计、平台审计日志、崩溃报告与崩溃日志的请求形状与前置校验。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const A: &str = "/api/admin/apps/demo";
const S: &str = "/api/admin/system";

/// (工具, 参数, 方法, 路径, 查询串, 请求体)
type Case = (&'static str, Value, &'static str, String, Value, Option<Value>);

fn query_of(value: &Value) -> BTreeMap<String, String> {
    value
        .as_object()
        .expect("查询串写成对象")
        .iter()
        .map(|(k, v)| (k.clone(), v.as_str().expect("查询串的值是字符串").to_owned()))
        .collect()
}

fn cases() -> Vec<Case> {
    vec![
        (
            "audit_login",
            json!({"app": "demo", "status": "failed", "keyword": "1.2.3.4"}),
            "GET",
            format!("{A}/audits/login"),
            json!({"status": "failed", "keyword": "1.2.3.4", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "audit_login",
            json!({"app": "demo", "user_id": 7, "from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-02T00:00:00Z", "limit": 50}),
            "GET",
            format!("{A}/users/7/audits/login"),
            json!({"from": "2026-10-01T00:00:00Z", "to": "2026-10-02T00:00:00Z", "page": "1", "limit": "50"}),
            None,
        ),
        (
            "audit_sessions",
            json!({"app": "demo", "event_type": "revoked"}),
            "GET",
            format!("{A}/audits/sessions"),
            json!({"eventType": "revoked", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "audit_sessions",
            json!({"app": "demo", "user_id": 7, "event_type": "issued", "page": 2}),
            "GET",
            format!("{A}/users/7/audits/sessions"),
            json!({"eventType": "issued", "page": "2", "limit": "20"}),
            None,
        ),
        (
            "audit_logs",
            json!({"kind": "write", "app_id": 42, "severity": "high", "status_code": 403, "admin_id": 3, "session_id": "s1", "start_time": "2026-10-01T00:00:00Z"}),
            "GET",
            format!("{S}/audit-logs"),
            json!({"kind": "write", "appId": "42", "severity": "high", "statusCode": "403", "adminId": "3", "sessionId": "s1", "startTime": "2026-10-01T00:00:00Z", "page": "1", "limit": "20"}),
            None,
        ),
        ("audit_logs", json!({"log_id": 99}), "GET", format!("{S}/audit-logs/99"), json!({}), None),
        ("audit_facets", json!({}), "GET", format!("{S}/audit-logs/facets"), json!({}), None),
        ("audit_overview", json!({}), "GET", format!("{S}/audit-logs/overview"), json!({}), None),
        (
            "audit_crash_reports",
            json!({"app": "demo", "kind": "anr", "resolved": false, "app_version": "1.2.0", "user_id": 7, "start": "2026-10-01"}),
            "GET",
            format!("{A}/crash-reports"),
            json!({"kind": "anr", "resolved": "false", "appVersion": "1.2.0", "userId": "7", "start": "2026-10-01", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "audit_crash_reports",
            json!({"app": "demo", "crash_id": 5}),
            "GET",
            format!("{A}/crash-reports/5"),
            json!({}),
            None,
        ),
        ("audit_crash_facets", json!({"app": "demo"}), "GET", format!("{A}/crash-reports/facets"), json!({}), None),
        (
            "audit_resolve_crashes",
            json!({"app": "demo", "crash_ids": [1, 2]}),
            "POST",
            format!("{A}/crash-reports/resolve"),
            json!({}),
            Some(json!({"ids": [1, 2], "resolved": true})),
        ),
        (
            "audit_resolve_crashes",
            json!({"app": "demo", "crash_ids": [1], "resolved": false}),
            "POST",
            format!("{A}/crash-reports/resolve"),
            json!({}),
            Some(json!({"ids": [1], "resolved": false})),
        ),
        (
            "audit_delete_crashes",
            json!({"app": "demo", "crash_ids": [5]}),
            "DELETE",
            format!("{A}/crash-reports/5"),
            json!({}),
            None,
        ),
        (
            "audit_delete_crashes",
            json!({"app": "demo", "crash_ids": [5, 6]}),
            "POST",
            format!("{A}/crash-reports/delete"),
            json!({}),
            Some(json!({"ids": [5, 6]})),
        ),
        ("audit_crashlogs", json!({}), "GET", format!("{S}/crashlogs"), json!({}), None),
        (
            "audit_delete_crashlog",
            json!({"filename": "crash-2026-10-28.jsonl"}),
            "DELETE",
            format!("{S}/crashlogs/crash-2026-10-28.jsonl"),
            json!({}),
            None,
        ),
    ]
}

#[tokio::test]
async fn request_shape() {
    for (index, (tool, args, method, path, query, payload)) in cases().into_iter().enumerate() {
        let h = Harness::new().await;
        h.call(tool, args).await;
        let req = h.last();
        let id = format!("{tool}-{index}");
        assert_eq!((req.method.as_str(), req.path.as_str()), (method, path.as_str()), "{id}");
        assert_eq!(req.query, query_of(&query), "{id}");
        assert_eq!(req.json, payload, "{id}");
    }
}

#[tokio::test]
async fn overview_with_stats() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{S}/audit-logs/overview"), json!({"today": 3}));
    h.reply("GET", &format!("{S}/audit-logs/stats"), json!({"total": 9}));
    assert_eq!(
        h.call("audit_overview", json!({"stats": true})).await,
        json!({"overview": {"today": 3}, "stats": {"total": 9}})
    );
}

#[tokio::test]
async fn app_level_audit_rejects_time_range() {
    let h = Harness::new().await;
    assert!(
        h.call_error("audit_login", json!({"app": "demo", "from_time": "2026-10-01T00:00:00Z"}))
            .await
            .contains("user_id")
    );
    assert!(
        h.call_error("audit_sessions", json!({"app": "demo", "to_time": "2026-10-01T00:00:00Z"}))
            .await
            .contains("user_id")
    );
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn crashlog_reads_ndjson_tail() {
    // 夹具只能回 JSON 信封：把 NDJSON 原文放在 data 里，工具拿到的同样是一段文本
    let h = Harness::new().await;
    let lines = ["{\"n\":1}", "{\"n\":2}", "not json", "{\"n\":4}"].join("\n") + "\n";
    h.reply("GET", &format!("{S}/crashlogs/a.jsonl"), Value::String(lines));
    let data = h.call("audit_crashlogs", json!({"filename": "a.jsonl", "tail": 3})).await;
    assert_eq!(data["totalLines"], 4);
    assert_eq!(data["entries"], json!([{"n": 2}, "not json", {"n": 4}]));
}

#[tokio::test]
async fn crash_ids_limit() {
    let h = Harness::new().await;
    h.call_error("audit_delete_crashes", json!({"app": "demo", "crash_ids": []})).await;
    let too_many: Vec<i64> = (1..202).collect();
    h.call_error("audit_resolve_crashes", json!({"app": "demo", "crash_ids": too_many})).await;
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn super_admin_error_surfaces() {
    let h = Harness::new().await;
    h.reply_error("GET", &format!("{S}/audit-logs"), 400, 40301, "仅超级管理员可查看全局审计日志");
    let text = h.call_error("audit_logs", json!({})).await;
    assert!(text.contains("40301") && text.contains("超级管理员"), "{text}");
}
