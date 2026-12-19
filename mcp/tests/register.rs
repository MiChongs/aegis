//! register 模块：每个工具发出的请求（方法、路径、查询串、请求体）、先读后合并与前置校验。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const R: &str = "/api/admin/apps/demo/register-ip";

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
            "register_overview",
            json!({"app": "demo", "days": 14, "tz": "Asia/Shanghai"}),
            "GET",
            R.to_owned(),
            json!({"days": "14", "tz": "Asia/Shanghai"}),
            None,
        ),
        ("register_policy", json!({"app": "demo"}), "GET", format!("{R}/policy"), json!({}), None),
        (
            "register_inspect_ip",
            json!({"app": "demo", "ip": "1.2.3.4"}),
            "GET",
            format!("{R}/inspect"),
            json!({"ip": "1.2.3.4"}),
            None,
        ),
        (
            "register_inspect_device",
            json!({"app": "demo", "device": "a1b2c3d4e5f60718"}),
            "GET",
            format!("{R}/devices/inspect"),
            json!({"device": "a1b2c3d4e5f60718"}),
            None,
        ),
        (
            "register_penalties",
            json!({"app": "demo", "limit": 50}),
            "GET",
            format!("{R}/penalties"),
            json!({"limit": "50"}),
            None,
        ),
        (
            "register_simulate",
            json!({"app": "demo", "ip": "1.2.3.4", "device_id": "dev-abcdef12", "method": "sms", "counts": {"ip-day": 9},
                                     "location": {"country": "中国"}, "penalty_minutes": 5}),
            "POST",
            format!("{R}/simulate"),
            json!({}),
            Some(json!({"ip": "1.2.3.4", "deviceId": "dev-abcdef12", "method": "sms", "captchaPassed": false,
                     "counts": {"ip-day": 9}, "location": {"country": "中国", "resolved": true}, "penaltySeconds": 300})),
        ),
        (
            "register_release",
            json!({"app": "demo", "ip": "1.2.3.4", "device": "a1b2c3d4e5f60718", "scope": "subnet", "ledger": true, "note": "申诉"}),
            "POST",
            format!("{R}/release"),
            json!({}),
            Some(
                json!({"ip": "1.2.3.4", "device": "a1b2c3d4e5f60718", "scope": "subnet", "counters": true, "penalty": true,
                     "resetLevel": false, "ledger": true, "note": "申诉"}),
            ),
        ),
        (
            "register_events",
            json!({"app": "demo", "kind": "rejected", "reason": "rule", "device_id": "d1", "ip": "1.2.3.0/24", "from_time": "2026-11-01T00:00:00Z"}),
            "GET",
            format!("{R}/events"),
            json!({"kind": "rejected", "reason": "rule", "deviceId": "d1", "ip": "1.2.3.0/24", "from": "2026-11-01T00:00:00Z", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "register_registrations",
            json!({"app": "demo", "device_id": "d1", "released": false}),
            "GET",
            format!("{R}/registrations"),
            json!({"deviceId": "d1", "released": "false", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "register_lists",
            json!({"app": "demo", "kind": "deny", "keyword": "1.2.3.4"}),
            "GET",
            format!("{R}/lists"),
            json!({"kind": "deny", "keyword": "1.2.3.4", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "register_lists",
            json!({"app": "demo", "target": "device", "include_expired": true}),
            "GET",
            format!("{R}/device-lists"),
            json!({"expired": "true", "page": "1", "limit": "20"}),
            None,
        ),
        (
            "register_add_lists",
            json!({"app": "demo", "values": ["1.2.3.0/24"], "kind": "deny", "note": "工作室"}),
            "POST",
            format!("{R}/lists"),
            json!({}),
            Some(json!({"values": ["1.2.3.0/24"], "kind": "deny", "note": "工作室"})),
        ),
        (
            "register_add_lists",
            json!({"app": "demo", "target": "device", "values": ["a1b2c3d4e5f60718"], "kind": "elevated", "factor": 3, "expires_at": "2027-01-01T00:00:00Z"}),
            "POST",
            format!("{R}/device-lists"),
            json!({}),
            Some(
                json!({"values": ["a1b2c3d4e5f60718"], "kind": "elevated", "factor": 3.0, "note": "", "expiresAt": "2027-01-01T00:00:00Z"}),
            ),
        ),
        (
            "register_update_list",
            json!({"app": "demo", "entry_id": 9, "kind": "allow", "note": "公司"}),
            "PUT",
            format!("{R}/lists/9"),
            json!({}),
            Some(json!({"kind": "allow", "factor": 0, "note": "公司", "expiresAt": null})),
        ),
        (
            "register_update_list",
            json!({"app": "demo", "target": "device", "entry_id": 3, "kind": "deny"}),
            "PUT",
            format!("{R}/device-lists/3"),
            json!({}),
            Some(json!({"kind": "deny", "factor": 0, "note": "", "expiresAt": null})),
        ),
        (
            "register_delete_lists",
            json!({"app": "demo", "ids": [1, 2]}),
            "POST",
            format!("{R}/lists/delete"),
            json!({}),
            Some(json!({"ids": [1, 2]})),
        ),
        (
            "register_delete_lists",
            json!({"app": "demo", "target": "device", "ids": [4]}),
            "POST",
            format!("{R}/device-lists/delete"),
            json!({}),
            Some(json!({"ids": [4]})),
        ),
    ]
}

#[tokio::test]
async fn request_shape() {
    for (index, (tool, args, method, path, query, payload)) in cases().into_iter().enumerate() {
        let h = Harness::new().await;
        h.call(tool, args).await;
        let req = h.find(method, &path);
        let id = format!("{tool}-{index}");
        assert_eq!(req.query, query_of(&query), "{id}");
        assert_eq!(req.json, payload, "{id}");
    }
}

fn policy() -> Value {
    json!({
        "enabled": false,
        "mode": "enforce",
        "rules": [
            {"id": "ip-day", "name": "同一地址每天", "enabled": true, "scope": "ip", "windowSeconds": 86400, "limit": 10, "action": "reject"},
            {"id": "device-day", "name": "同一设备每天", "enabled": true, "scope": "device", "windowSeconds": 86400, "limit": 3, "action": "reject"},
        ],
        "penalty": {"enabled": true, "strikes": 5, "scope": "ip", "device": true},
        "device": {"missing": "allow", "invalid": "challenge", "minLength": 8},
    })
}

#[tokio::test]
async fn update_policy_merges_nested_fields() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/policy"), json!({"policy": policy(), "configured": true}));
    h.call(
        "register_update_policy",
        json!({"app": "demo", "enabled": true, "device": {"missing": "reject"}, "penalty": {"strikes": 3}}),
    )
    .await;
    let saved = h.find("PUT", &format!("{R}/policy")).body();
    assert_eq!(saved["enabled"], true);
    assert_eq!(saved["device"], json!({"missing": "reject", "invalid": "challenge", "minLength": 8}));
    assert_eq!(saved["penalty"], json!({"enabled": true, "strikes": 3, "scope": "ip", "device": true}));
    assert_eq!(saved["rules"], policy()["rules"]);
    assert!(h.call_error("register_update_policy", json!({"app": "demo"})).await.contains("没有要修改"));
}

#[tokio::test]
async fn upsert_rule_modifies_inserts_and_validates() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/policy"), json!({"policy": policy(), "configured": true}));
    h.call("register_upsert_rule", json!({"app": "demo", "rule_id": "device-day", "limit": 1, "methods": ["sms"]}))
        .await;
    let rules = h.find("PUT", &format!("{R}/policy")).body()["rules"].clone();
    assert_eq!(rules[1]["limit"], 1);
    assert_eq!(rules[1]["methods"], json!(["sms"]));
    assert_eq!(rules[0], policy()["rules"][0]);

    h.call(
        "register_upsert_rule",
        json!({"app": "demo", "rule_id": "farm", "scope": "ip_devices", "limit": 8, "action": "challenge", "position": 0}),
    )
    .await;
    let rules = h.last().body()["rules"].clone();
    let ids: Vec<&str> = rules.as_array().unwrap().iter().map(|rule| rule["id"].as_str().unwrap()).collect();
    assert_eq!(ids, ["farm", "ip-day", "device-day"]);
    assert_eq!(
        rules[0],
        json!({"id": "farm", "enabled": true, "windowSeconds": 3600, "action": "challenge", "name": "", "scope": "ip_devices", "limit": 8})
    );

    assert!(
        h.call_error("register_upsert_rule", json!({"app": "demo", "rule_id": "new", "limit": 3}))
            .await
            .contains("必填")
    );
}

#[tokio::test]
async fn remove_rule() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/policy"), json!({"policy": policy(), "configured": true}));
    h.call("register_remove_rule", json!({"app": "demo", "rule_id": "ip-day"})).await;
    let ids: Vec<String> = h.last().body()["rules"]
        .as_array()
        .unwrap()
        .iter()
        .map(|rule| rule["id"].as_str().unwrap().to_owned())
        .collect();
    assert_eq!(ids, ["device-day"]);
    assert!(h.call_error("register_remove_rule", json!({"app": "demo", "rule_id": "nope"})).await.contains("没有 ID"));
}

#[tokio::test]
async fn release_and_lists_validation() {
    let h = Harness::new().await;
    assert!(h.call_error("register_release", json!({"app": "demo"})).await.contains("至少给一个"));
    assert!(
        h.call_error(
            "register_add_lists",
            json!({"app": "demo", "values": ["1.2.3.4"], "kind": "elevated", "factor": 1})
        )
        .await
        .contains("factor")
    );
}
