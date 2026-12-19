//! 物品发放模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/apps/demo/item-grants";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn graph() -> Value {
    json!({
        "nodes": [
            {"id": "trigger", "type": "trigger", "position": {"x": 0, "y": 120}, "data": {"kind": "manual"}},
            {"id": "grant", "type": "grant", "position": {"x": 320, "y": 120}, "data": {"items": [{"type": "points", "amount": 10}]}},
        ],
        "edges": [{"id": "e1", "source": "trigger", "sourceHandle": "next", "target": "grant"}],
    })
}

fn current() -> Value {
    json!({
        "id": 7, "appid": 42, "name": "补发", "description": "d", "status": "active", "trigger": "manual",
        "startsAt": "2026-10-01T00:00:00+08:00", "graph": graph(), "version": 3, "createdAt": "x", "updatedAt": "y",
    })
}

#[tokio::test]
async fn catalog_overview() {
    let h = Harness::new().await;
    h.call("grant_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{BASE}/catalog"));
    h.call("grant_overview", json!({"app": "demo", "days": 30})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{BASE}/overview"), query(&[("days", "30")])));
}

#[tokio::test]
async fn rules_filter_and_slim() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/rules"),
        json!([
            {"id": 1, "status": "active", "trigger": "event", "graph": graph()},
            {"id": 2, "status": "draft", "trigger": "manual", "graph": graph()},
        ]),
    );
    let data = h.call("grant_rules", json!({"app": "demo"})).await;
    assert_eq!(data["total"], 2);
    assert!(data["items"][0].get("graph").is_none());
    assert_eq!(data["items"][0]["nodeCount"], 2);
    let ids = |data: &Value| data["items"].as_array().unwrap().iter().map(|r| r["id"].clone()).collect::<Vec<_>>();
    let data = h.call("grant_rules", json!({"app": "demo", "status": "draft"})).await;
    assert_eq!(ids(&data), vec![json!(2)]);
    let data = h.call("grant_rules", json!({"app": "demo", "trigger": "event", "include_graph": true})).await;
    assert_eq!(ids(&data), vec![json!(1)]);
    assert_eq!(data["items"][0]["graph"], graph());
    assert_eq!(
        h.call("grant_rules", json!({"app": "demo", "status": "archived"})).await,
        json!({"items": [], "total": 0})
    );
    h.call("grant_get", json!({"app": "demo", "rule_id": 7})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("GET", format!("{BASE}/rules/7")));
}

#[tokio::test]
async fn create() {
    let h = Harness::new().await;
    h.call(
        "grant_create",
        json!({"app": "demo", "name": "补发", "graph": graph(), "starts_at": "2026-11-01T00:00:00+08:00"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        (
            "POST",
            format!("{BASE}/rules"),
            json!({"name": "补发", "startsAt": "2026-11-01T00:00:00+08:00", "graph": graph()})
        )
    );
    h.call("grant_create", json!({"app": "demo", "name": "空白"})).await;
    assert_eq!(h.last().body(), json!({"name": "空白"}));
    h.call_error("grant_create", json!({"app": "demo", "name": ""})).await;
    h.call_error("grant_create", json!({"app": "demo", "name": "x", "graph": graph(), "template": "welcome"})).await;
}

#[tokio::test]
async fn create_from_template() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/catalog"), json!({"templates": [{"key": "welcome", "graph": graph()}]}));
    h.call("grant_create", json!({"app": "demo", "name": "新人礼包", "template": "welcome"})).await;
    assert_eq!(h.find("POST", &format!("{BASE}/rules")).body(), json!({"name": "新人礼包", "graph": graph()}));
    let text = h.call_error("grant_create", json!({"app": "demo", "name": "x", "template": "nope"})).await;
    assert!(text.contains("welcome"), "{text}");
}

#[tokio::test]
async fn create_simple() {
    let h = Harness::new().await;
    h.call(
        "grant_create_simple",
        json!({
            "app": "demo", "name": "补发", "user_ids": [5, 6], "items": [{"type": "points", "amount": 100}],
            "per_user": 1, "notify_title": "补发到账", "notify_content": "{items}",
        }),
    )
    .await;
    let graph = h.last().body()["graph"].clone();
    let types =
        |graph: &Value| graph["nodes"].as_array().unwrap().iter().map(|n| n["type"].clone()).collect::<Vec<_>>();
    assert_eq!(
        types(&graph),
        vec![json!("trigger"), json!("audience"), json!("limit"), json!("grant"), json!("notify")]
    );
    assert_eq!(graph["nodes"][0]["data"], json!({"kind": "manual"}));
    assert_eq!(graph["nodes"][1]["data"], json!({"scope": "all", "userIds": [5, 6]}));
    assert_eq!(graph["nodes"][2]["data"], json!({"period": "total", "perUser": 1}));
    let edges: Vec<Value> = graph["edges"]
        .as_array()
        .unwrap()
        .iter()
        .map(|e| json!([e["source"], e["sourceHandle"], e["target"]]))
        .collect();
    assert_eq!(
        edges,
        vec![
            json!(["trigger", "next", "audience"]),
            json!(["audience", "next", "limit"]),
            json!(["limit", "pass", "grant"]),
            json!(["grant", "next", "notify"]),
        ]
    );
    h.call(
        "grant_create_simple",
        json!({"app": "demo", "name": "签到", "trigger": "event", "event": "signin", "items": [{"type": "lottery_draws", "amount": 1}]}),
    )
    .await;
    let graph = h.last().body()["graph"].clone();
    assert_eq!(types(&graph), vec![json!("trigger"), json!("audience"), json!("grant")]);
    assert_eq!(graph["nodes"][0]["data"], json!({"kind": "event", "event": "signin"}));
    let item = json!([{"type": "points", "amount": 1}]);
    h.call_error("grant_create_simple", json!({"app": "demo", "name": "x", "trigger": "schedule", "items": item}))
        .await;
    h.call_error("grant_create_simple", json!({"app": "demo", "name": "x", "trigger": "event", "items": item})).await;
    h.call_error("grant_create_simple", json!({"app": "demo", "name": "x", "cron": "0 10 * * *", "items": item})).await;
    h.call_error("grant_create_simple", json!({"app": "demo", "name": "x", "items": []})).await;
    h.call_error("grant_create_simple", json!({"app": "demo", "name": "x", "scope": "vip", "items": item})).await;
}

#[tokio::test]
async fn update_merges_current() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/rules/7"), current());
    h.call(
        "grant_update",
        json!({"app": "demo", "rule_id": 7, "name": "补发二期", "starts_at": "", "ends_at": "2026-12-01T00:00:00+08:00"}),
    )
    .await;
    let req = h.find("PUT", &format!("{BASE}/rules/7"));
    assert_eq!(
        req.body(),
        json!({"name": "补发二期", "description": "d", "startsAt": null, "endsAt": "2026-12-01T00:00:00+08:00", "graph": graph()})
    );
    let mut new_graph = graph();
    new_graph["edges"] = json!([]);
    h.call("grant_update", json!({"app": "demo", "rule_id": 7, "graph": new_graph})).await;
    let sent = h.last().body();
    assert_eq!(sent["graph"], new_graph);
    assert_eq!(sent["name"], "补发");
    assert_eq!(sent["startsAt"], current()["startsAt"]);
    assert!(sent.get("status").is_none() && sent.get("version").is_none());
}

#[tokio::test]
async fn status_delete_run() {
    let h = Harness::new().await;
    h.call("grant_set_status", json!({"app": "demo", "rule_id": 7, "status": "active"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{BASE}/rules/7/status"), json!({"status": "active"}))
    );
    h.call_error("grant_set_status", json!({"app": "demo", "rule_id": 7, "status": "ended"})).await;
    h.call("grant_delete", json!({"app": "demo", "rule_id": 7})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{BASE}/rules/7")));
    h.reply_error("DELETE", &format!("{BASE}/rules/8"), 409, 40900, "规则已有发放记录");
    let text = h.call_error("grant_delete", json!({"app": "demo", "rule_id": 8})).await;
    assert!(text.contains("40900"), "{text}");
    h.call("grant_run", json!({"app": "demo", "rule_id": 7})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{BASE}/rules/7/run")));
}

#[tokio::test]
async fn validate_and_preview() {
    let h = Harness::new().await;
    h.call("grant_validate", json!({"app": "demo", "graph": graph()})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/validate"), json!({"graph": graph()}))
    );
    h.reply("GET", &format!("{BASE}/rules/7"), current());
    h.call("grant_validate", json!({"app": "demo", "rule_id": 7})).await;
    assert_eq!(h.find("POST", &format!("{BASE}/validate")).body(), json!({"graph": graph()}));
    h.call_error("grant_validate", json!({"app": "demo"})).await;
    h.call_error("grant_validate", json!({"app": "demo", "graph": graph(), "rule_id": 7})).await;

    h.call("grant_preview", json!({"app": "demo", "rule_id": 7, "samples": 50})).await;
    assert_eq!(
        h.find("POST", &format!("{BASE}/preview")).body(),
        json!({"ruleId": 7, "graph": graph(), "samples": 50})
    );
    h.call(
        "grant_preview",
        json!({"app": "demo", "graph": graph(), "user": " alice ", "event_data": {"consecutiveDays": 7}}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"graph": graph(), "user": "alice", "eventData": {"consecutiveDays": 7}}));
    h.call_error("grant_preview", json!({"app": "demo"})).await;
    h.call_error("grant_preview", json!({"app": "demo", "graph": graph(), "samples": 5000})).await;
}

#[tokio::test]
async fn runs_records() {
    let h = Harness::new().await;
    h.call("grant_runs", json!({"app": "demo", "rule_id": 7, "page": 2})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{BASE}/runs"), query(&[("ruleId", "7"), ("page", "2"), ("limit", "20")]))
    );
    h.call("grant_get_run", json!({"app": "demo", "run_id": 3})).await;
    assert_eq!(h.last().path, format!("{BASE}/runs/3"));
    h.call("grant_cancel_run", json!({"app": "demo", "run_id": 3})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{BASE}/runs/3/cancel")));
    h.call(
        "grant_records",
        json!({"app": "demo", "status": "pending", "user_id": 5, "start": "2026-10-01T00:00:00+08:00"}),
    )
    .await;
    assert_eq!(
        h.last().query,
        query(&[
            ("userId", "5"),
            ("status", "pending"),
            ("start", "2026-10-01T00:00:00+08:00"),
            ("page", "1"),
            ("limit", "20")
        ])
    );
    h.call("grant_get_record", json!({"app": "demo", "record_id": 9})).await;
    assert_eq!(h.last().path, format!("{BASE}/records/9"));
    h.call("grant_fulfill", json!({"app": "demo", "record_id": 9, "note": "单号 SF123"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/records/9/fulfill"), json!({"note": "单号 SF123"}))
    );
    h.call("grant_retry", json!({"app": "demo", "record_id": 9})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{BASE}/records/9/retry")));
}
