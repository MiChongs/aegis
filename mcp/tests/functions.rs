//! 远程函数模块。

mod common;

use std::collections::BTreeMap;

use aegis_mcp::toolkit::Kind;
use common::Harness;
use serde_json::json;

const A: &str = "/api/admin/apps/demo";
const F: &str = "/api/admin/apps/demo/functions/quota";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn catalog_overview_list_get() {
    let h = Harness::new().await;
    h.call("functions_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/function-catalog"));
    h.call("functions_overview", json!({"app": "demo", "window_hours": 48})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{A}/function-overview"), query(&[("windowHours", "48")])));
    h.call("functions_list", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("GET", format!("{A}/functions")));
    h.call("functions_get", json!({"app": "demo", "function_name": "quota"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("GET", F));
}

#[tokio::test]
async fn create_and_update() {
    let h = Harness::new().await;
    h.call(
        "functions_create",
        json!({"app": "demo", "name": "quota", "capabilities": ["kv.write"], "timeout_ms": 800, "config": {"dailyQuota": 100}}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{A}/functions")));
    assert_eq!(
        req.body(),
        json!({"name": "quota", "description": "", "runtime": "script", "capabilities": ["kv.write"], "timeoutMs": 800,
               "config": {"dailyQuota": 100}})
    );
    h.call(
        "functions_update",
        json!({"app": "demo", "function_name": "quota", "status": "active", "capabilities": []}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("PUT", F, json!({"status": "active", "capabilities": []}))
    );
    h.call_error("functions_update", json!({"app": "demo", "function_name": "quota"})).await;
    h.call_error("functions_create", json!({"app": "demo", "name": "Bad Name"})).await;
    h.call("functions_delete", json!({"app": "demo", "function_name": "quota"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("DELETE", F));
}

#[tokio::test]
async fn analyze_and_test_with_source() {
    let h = Harness::new().await;
    h.call("functions_analyze", json!({"app": "demo", "function_name": "quota", "source": "function handle(ctx){}"}))
        .await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{F}/analyze"), json!({"source": "function handle(ctx){}"})));
    h.call(
        "functions_test",
        json!({"app": "demo", "function_name": "quota", "source": "x", "as_user_id": 7,
               "trigger_kind": "event", "trigger_event": "user.signin", "trigger_data": {"consecutiveDays": 7}}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (
            format!("{F}/test"),
            json!({
                "source": "x", "input": {}, "asUserId": 7,
                "trigger": {"kind": "event", "event": "user.signin", "data": {"consecutiveDays": 7}},
            })
        )
    );
    h.call_error(
        "functions_test",
        json!({"app": "demo", "function_name": "quota", "source": "x", "trigger_event": "user.login"}),
    )
    .await;
    h.call_error(
        "functions_test",
        json!({"app": "demo", "function_name": "quota", "source": "x", "trigger_kind": "event"}),
    )
    .await;
}

#[tokio::test]
async fn analyze_falls_back_to_active_source() {
    let h = Harness::new().await;
    h.reply("GET", F, json!({"name": "quota", "activeVersion": "1.0.0"}));
    h.reply(
        "GET",
        &format!("{F}/versions/1.0.0"),
        json!({"version": "1.0.0", "source": "function handle(){return 1}"}),
    );
    h.call("functions_analyze", json!({"app": "demo", "function_name": "quota"})).await;
    assert_eq!(h.find("POST", &format!("{F}/analyze")).body(), json!({"source": "function handle(){return 1}"}));
    h.reply("GET", F, json!({"name": "quota"}));
    let error = h.call_error("functions_test", json!({"app": "demo", "function_name": "quota"})).await;
    assert!(error.contains("激活版本"), "{error}");
}

#[tokio::test]
async fn versions() {
    let h = Harness::new().await;
    h.call("functions_versions", json!({"app": "demo", "function_name": "quota"})).await;
    assert_eq!(h.last().path, format!("{F}/versions"));
    h.call("functions_get_version", json!({"app": "demo", "function_name": "quota", "version": "1.0.0"})).await;
    assert_eq!(h.last().path.clone(), format!("{F}/versions/1.0.0"));
    h.call(
        "functions_publish_version",
        json!({"app": "demo", "function_name": "quota", "version": "1.0.1", "source": "s", "notes": "n"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{F}/versions"), json!({"version": "1.0.1", "source": "s", "notes": "n"}))
    );
    h.call(
        "functions_publish_version",
        json!({"app": "demo", "function_name": "quota", "version": "2", "endpoint_url": "https://w.example/f", "response_public_key": "pk"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"version": "2", "endpointUrl": "https://w.example/f", "responsePublicKey": "pk"})
    );
    h.call_error("functions_publish_version", json!({"app": "demo", "function_name": "quota", "version": "3"})).await;
    h.call("functions_activate_version", json!({"app": "demo", "function_name": "quota", "version": "1.0.0"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{F}/versions/1.0.0/activate")));
    h.call("functions_delete_version", json!({"app": "demo", "function_name": "quota", "version": "0.9"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("DELETE", format!("{F}/versions/0.9")));
}

#[tokio::test]
async fn invoke_invocations_replay_stats() {
    let h = Harness::new().await;
    h.call(
        "functions_invoke",
        json!({"app": "demo", "function_name": "quota", "input": {"n": 1}, "as_user_id": 9, "event_id": "e-1"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{F}/invoke"), json!({"eventId": "e-1", "input": {"n": 1}, "asUserId": 9}))
    );
    h.call("functions_invoke", json!({"app": "demo", "function_name": "quota"})).await;
    assert_eq!(h.last().body(), json!({"input": {}}));
    h.call(
        "functions_invocations",
        json!({"app": "demo", "function_name": "quota", "status": "error", "caller_type": "app", "trigger_id": 3, "page": 2}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (
            format!("{F}/invocations"),
            query(&[("status", "error"), ("callerType", "app"), ("triggerId", "3"), ("page", "2"), ("limit", "20")])
        )
    );
    h.call("functions_get_invocation", json!({"app": "demo", "function_name": "quota", "invocation_id": 55})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("GET", format!("{F}/invocations/55")));
    h.call("functions_replay", json!({"app": "demo", "function_name": "quota", "invocation_id": 55})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{F}/invocations/55/replay")));
    h.call("functions_stats", json!({"app": "demo", "function_name": "quota", "window_hours": 72})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{F}/stats"), query(&[("hours", "72")])));
}

#[tokio::test]
async fn triggers() {
    let h = Harness::new().await;
    h.call("functions_triggers", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/function-triggers"));
    h.call("functions_triggers", json!({"app": "demo", "function_name": "quota"})).await;
    assert_eq!(h.last().path, format!("{F}/triggers"));
    h.call(
        "functions_create_trigger",
        json!({"app": "demo", "function_name": "quota", "kind": "schedule", "cron": "0 9 * * *",
               "timezone": "Asia/Shanghai", "input": {"mode": "daily"}}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        (
            "POST",
            format!("{F}/triggers"),
            json!({"kind": "schedule", "cron": "0 9 * * *", "timezone": "Asia/Shanghai", "input": {"mode": "daily"}, "enabled": true})
        )
    );
    h.call_error("functions_create_trigger", json!({"app": "demo", "function_name": "quota", "kind": "event"})).await;
    h.call_error(
        "functions_create_trigger",
        json!({"app": "demo", "function_name": "quota", "kind": "event", "event": "user.login", "cron": "* * * * *"}),
    )
    .await;

    h.reply("GET", &format!("{F}/triggers"), json!({"items": [{"id": 4, "kind": "event", "description": "注册礼"}]}));
    h.call(
        "functions_update_trigger",
        json!({"app": "demo", "function_name": "quota", "trigger_id": 4, "enabled": false}),
    )
    .await;
    let req = h.find("PUT", &format!("{F}/triggers/4"));
    assert_eq!(req.body(), json!({"description": "注册礼", "enabled": false}));
    h.call(
        "functions_update_trigger",
        json!({"app": "demo", "function_name": "quota", "trigger_id": 4, "description": ""}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"description": ""}));
    h.call_error(
        "functions_update_trigger",
        json!({"app": "demo", "function_name": "quota", "trigger_id": 99, "enabled": true}),
    )
    .await;

    h.call("functions_delete_trigger", json!({"app": "demo", "function_name": "quota", "trigger_id": 4})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{F}/triggers/4")));
    h.call(
        "functions_trigger_fire",
        json!({"app": "demo", "function_name": "quota", "trigger_id": 4, "user_id": 7, "data": {"orderId": "o1"}}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{F}/triggers/4/fire"), json!({"userId": 7, "data": {"orderId": "o1"}}))
    );
    h.call("functions_trigger_jobs", json!({"app": "demo", "function_name": "quota", "status": "failed"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{F}/trigger-jobs"), query(&[("status", "failed"), ("page", "1"), ("limit", "20")]))
    );
    h.call("functions_retry_trigger_job", json!({"app": "demo", "function_name": "quota", "job_id": 12})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{F}/trigger-jobs/12/retry")));
}

#[tokio::test]
async fn kv_and_keys() {
    let h = Harness::new().await;
    h.call("functions_kv", json!({"app": "demo", "scope": "user", "scope_id": 7, "prefix": "quota:"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (
            format!("{A}/function-kv"),
            query(&[("scope", "user"), ("scopeId", "7"), ("prefix", "quota:"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("functions_delete_kv", json!({"app": "demo", "key": "quota:20261122", "scope": "user", "scope_id": 7}))
        .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.query),
        ("DELETE", query(&[("scope", "user"), ("scopeId", "7"), ("key", "quota:20261122")]))
    );
    h.call_error("functions_delete_kv", json!({"app": "demo", "key": "k", "scope": "user"})).await;
    h.call("functions_keys", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/function-keys"));
    h.call("functions_create_key", json!({"app": "demo", "name": "worker"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("POST", json!({"name": "worker"})));
    h.call("functions_revoke_key", json!({"app": "demo", "key_id": 3})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{A}/function-keys/3")));
}

#[tokio::test]
async fn tool_classes() {
    let h = Harness::new().await;
    let kind_of = |name: &str| h.server.tool_entries().get(name).unwrap_or_else(|| panic!("缺少工具 {name}")).kind;
    for name in [
        "functions_delete",
        "functions_delete_version",
        "functions_delete_trigger",
        "functions_delete_kv",
        "functions_revoke_key",
    ] {
        assert_eq!(kind_of(name), Kind::Destructive, "{name}");
    }
    for name in
        ["functions_test", "functions_analyze", "functions_replay", "functions_invoke", "functions_trigger_fire"]
    {
        assert!(matches!(kind_of(name), Kind::Write | Kind::WriteIdempotent), "{name}");
    }
    for name in ["functions_catalog", "functions_invocations", "functions_kv", "functions_triggers"] {
        assert_eq!(kind_of(name), Kind::Read, "{name}");
    }
}
