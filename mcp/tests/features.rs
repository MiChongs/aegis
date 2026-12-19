//! 功能权益模块。

mod common;

use common::Harness;
use serde_json::json;

const BASE: &str = "/api/admin/apps/demo/users/7/feature-unlocks";

#[tokio::test]
async fn unlocks() {
    let h = Harness::new().await;
    h.reply("GET", BASE, json!({"items": [], "active": []}));
    assert_eq!(
        h.call("features_unlocks", json!({"app": "demo", "user_id": 7})).await,
        json!({"items": [], "active": []})
    );
    assert_eq!(h.last().method, "GET");
}

#[tokio::test]
async fn grant_unlock() {
    let h = Harness::new().await;
    h.call("features_grant_unlock", json!({"app": "demo", "user_id": 7, "tag": "export", "days": 30})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("POST", BASE, json!({"tag": "export", "days": 30}))
    );
    h.call("features_grant_unlock", json!({"app": "demo", "user_id": 7, "tag": "export"})).await;
    assert_eq!(h.last().body(), json!({"tag": "export", "days": 0}));
    h.call_error("features_grant_unlock", json!({"app": "demo", "user_id": 7, "tag": "export", "days": 4000})).await;
    h.call_error("features_grant_unlock", json!({"app": "demo", "user_id": 0, "tag": "export"})).await;
}

#[tokio::test]
async fn grant_unknown_feature() {
    let h = Harness::new().await;
    h.reply_error("POST", BASE, 404, 40486, "功能标识未登记");
    assert!(
        h.call_error("features_grant_unlock", json!({"app": "demo", "user_id": 7, "tag": "nope"}))
            .await
            .contains("40486")
    );
}

#[tokio::test]
async fn revoke_unlock() {
    let h = Harness::new().await;
    h.call("features_revoke_unlock", json!({"app": "demo", "user_id": 7, "unlock_id": 3, "reason": "误发"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("POST", format!("{BASE}/3/revoke").as_str(), json!({"reason": "误发"}))
    );
}
