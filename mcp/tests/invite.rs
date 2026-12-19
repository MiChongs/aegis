//! 邀请模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const B: &str = "/api/admin/apps/demo/invite";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn catalog_settings_stats() {
    let h = Harness::new().await;
    h.call("invite_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/catalog"));
    h.call("invite_settings", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/settings"));
    h.call("invite_stats", json!({"app": "demo", "days": 30})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{B}/stats"), query(&[("days", "30")])));
}

#[tokio::test]
async fn update_settings_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{B}/settings"),
        json!({
            "appid": 42, "enabled": false, "registerField": "optional", "codeLength": 8, "inviteeRewards": [{"type": "points", "amount": 10}],
            "inviterRewards": [], "milestones": [], "inviterTrigger": "bind", "configured": true, "updatedBy": "root",
        }),
    );
    h.call(
        "invite_update_settings",
        json!({
            "app": "demo", "enabled": true, "inviter_rewards": [{"type": "vip_days", "amount": 3}],
            "milestones": [{"count": 5, "title": "五人", "rewards": [{"type": "points", "amount": 100}]}],
        }),
    )
    .await;
    let req = h.find("PUT", &format!("{B}/settings"));
    assert_eq!(
        req.body(),
        json!({
            "enabled": true, "registerField": "optional", "codeLength": 8, "inviteeRewards": [{"type": "points", "amount": 10}],
            "inviterRewards": [{"type": "vip_days", "amount": 3}],
            "milestones": [{"count": 5, "title": "五人", "rewards": [{"type": "points", "amount": 100}]}],
            "inviterTrigger": "bind",
        })
    );
    h.call_error("invite_update_settings", json!({"app": "demo", "register_field": "maybe"})).await;
}

#[tokio::test]
async fn codes() {
    let h = Harness::new().await;
    h.call("invite_codes", json!({"app": "demo", "kind": "campaign", "owner_id": 7})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{B}/codes"), query(&[("kind", "campaign"), ("ownerId", "7"), ("page", "1"), ("limit", "20")]))
    );

    h.call(
        "invite_create_codes",
        json!({"app": "demo", "title": "直播", "count": 10, "prefix": "LIVE", "rewards": []}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        (
            "POST",
            format!("{B}/codes"),
            json!({"count": 10, "prefix": "LIVE", "title": "直播", "rewards": [], "status": "active"})
        )
    );
    h.call(
        "invite_create_codes",
        json!({"app": "demo", "title": "指定", "code": "SPRING", "count": 3, "max_uses": 100}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"code": "SPRING", "title": "指定", "maxUses": 100, "status": "active"}));
    h.call_error("invite_create_codes", json!({"app": "demo", "title": "x"})).await;

    h.call("invite_set_code_status", json!({"app": "demo", "code_id": 4, "active": false})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{B}/codes/4/status"), json!({"active": false}))
    );
    h.call("invite_delete_code", json!({"app": "demo", "code_id": 4})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{B}/codes/4")));
}

#[tokio::test]
async fn update_code_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{B}/codes"),
        json!({"items": [
            {"id": 4, "code": "LIVE01", "kind": "campaign", "title": "直播", "ownerUserId": 7, "rewards": [], "maxUses": 50,
             "usedCount": 3, "status": "active", "endsAt": "2026-11-01T00:00:00Z"},
        ], "total": 1}),
    );
    h.call(
        "invite_update_code",
        json!({"app": "demo", "code_id": 4, "note": "加量", "max_uses": 80, "clear": ["owner_user_id", "rewards"]}),
    )
    .await;
    let req = h.find("PUT", &format!("{B}/codes/4"));
    assert_eq!(
        req.body(),
        json!({"title": "直播", "note": "加量", "maxUses": 80, "endsAt": "2026-11-01T00:00:00Z", "status": "active"})
    );
    assert_eq!(
        h.find("GET", &format!("{B}/codes")).query,
        query(&[("kind", "campaign"), ("page", "1"), ("limit", "100")])
    );
    let error = h.call_error("invite_update_code", json!({"app": "demo", "code_id": 99, "note": "x"})).await;
    assert!(error.contains("找不到"), "{error}");
}

#[tokio::test]
async fn relations() {
    let h = Harness::new().await;
    h.call("invite_relations", json!({"app": "demo", "inviter_id": 7, "status": "pending", "source": "bind"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (
            format!("{B}/relations"),
            query(&[("inviterId", "7"), ("status", "pending"), ("source", "bind"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("invite_settle", json!({"app": "demo", "relation_id": 9})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{B}/relations/9/settle")));
    h.call("invite_cancel", json!({"app": "demo", "relation_id": 9})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{B}/relations/9/cancel")));
}
