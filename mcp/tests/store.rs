//! 积分商城模块。

mod common;

use common::Harness;
use serde_json::{Value, json};

const B: &str = "/api/admin/apps/demo/points-store";

fn query(pairs: &[(&str, &str)]) -> std::collections::BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn item() -> Value {
    json!({
        "id": 5, "appid": 42, "title": "会员 7 天", "cost": 700, "rewards": [{"type": "vip_days", "amount": 7}],
        "stock": 10, "currentStock": 8, "restockPeriod": "day", "restockQuantity": 10, "globalLimitPeriod": "day",
        "globalLimitCount": 0, "limitPeriod": "day", "limitCount": 1, "userTotalLimit": 0, "audience": "all",
        "minLevel": 0, "status": "active", "sortOrder": 10, "soldCount": 3, "redemptions": 3, "createdAt": "2026-10-01T00:00:00Z",
        "endsAt": "2026-12-31T00:00:00Z",
    })
}

#[tokio::test]
async fn catalog_settings() {
    let h = Harness::new().await;
    h.call("store_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/catalog"));
    h.call("store_settings", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/settings"));
    h.call("store_set_enabled", json!({"app": "demo", "enabled": true})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{B}/settings"), json!({"enabled": true}))
    );
    h.call("store_stats", json!({"app": "demo", "tz": "Asia/Shanghai"})).await;
    let req = h.last();
    assert_eq!(req.path, format!("{B}/stats"));
    assert_eq!(req.query, query(&[("days", "14"), ("tz", "Asia/Shanghai")]));
}

#[tokio::test]
async fn create_item() {
    let h = Harness::new().await;
    h.call(
        "store_create_item",
        json!({
            "app": "demo", "title": "余额 5 元", "cost": 500,
            "rewards": [{"type": "balance", "money": "5.00"}, {"type": "feature", "tag": "music", "amount": 0}],
            "stock": 100, "limit_period": "week", "limit_count": 1, "daily_open_minute": 600, "daily_close_minute": 1320,
            "status": "inactive",
        }),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", format!("{B}/items").as_str()));
    assert_eq!(
        req.body(),
        json!({
            "title": "余额 5 元", "cost": 500, "stock": 100, "limitPeriod": "week", "limitCount": 1,
            "dailyOpenMinute": 600, "dailyCloseMinute": 1320, "status": "inactive",
            "rewards": [{"type": "balance", "money": "5.00"}, {"type": "feature", "amount": 0, "tag": "music"}],
        })
    );
    h.call_error("store_create_item", json!({"app": "demo", "title": "x", "cost": 1, "rewards": []})).await;
    h.call_error(
        "store_create_item",
        json!({"app": "demo", "title": "x", "cost": 1, "rewards": [{"type": "integral", "amount": 1}]}),
    )
    .await;
}

#[tokio::test]
async fn update_item_merges() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{B}/items"), json!([item()]));
    h.call("store_update_item", json!({"app": "demo", "item_id": 5, "cost": 600, "clear": ["ends_at"]})).await;
    let req = h.find("PUT", &format!("{B}/items/5"));
    assert_eq!(
        req.body(),
        json!({
            "title": "会员 7 天", "cost": 600, "stock": 8, "restockPeriod": "day", "restockQuantity": 10, "globalLimitPeriod": "day",
            "globalLimitCount": 0, "limitPeriod": "day", "limitCount": 1, "userTotalLimit": 0, "audience": "all", "minLevel": 0,
            "status": "active", "sortOrder": 10, "rewards": [{"type": "vip_days", "amount": 7}],
        })
    );
    h.call(
        "store_update_item",
        json!({"app": "demo", "item_id": 5, "rewards": [{"type": "vip_plan", "ref_id": 2}], "clear": ["stock"]}),
    )
    .await;
    let body = h.last().body();
    assert_eq!(body["rewards"], json!([{"type": "vip_plan", "refId": 2}]));
    assert!(body.get("stock").is_none());
    assert_eq!(body["endsAt"], json!("2026-12-31T00:00:00Z"));
    assert!(
        h.call_error("store_update_item", json!({"app": "demo", "item_id": 99, "cost": 1})).await.contains("找不到")
    );
}

#[tokio::test]
async fn status_order_delete() {
    let h = Harness::new().await;
    h.call("store_set_item_status", json!({"app": "demo", "item_id": 5, "active": false})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{B}/items/5/status"), json!({"active": false}))
    );
    h.call("store_reorder_items", json!({"app": "demo", "item_ids": [3, 1, 2]})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{B}/item-order"), json!({"itemIds": [3, 1, 2]})));
    h.call("store_delete_item", json!({"app": "demo", "item_id": 5})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("DELETE", format!("{B}/items/5")));
    h.call("store_items", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("GET", format!("{B}/items")));
}

#[tokio::test]
async fn redemptions() {
    let h = Harness::new().await;
    h.call(
        "store_redemptions",
        json!({"app": "demo", "user_id": 7, "status": "pending", "from_time": "2026-10-01T00:00:00Z"}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.path, format!("{B}/redemptions"));
    assert_eq!(
        req.query,
        query(&[
            ("userId", "7"),
            ("status", "pending"),
            ("from", "2026-10-01T00:00:00Z"),
            ("page", "1"),
            ("limit", "20")
        ])
    );
    h.call_error("store_redemptions", json!({"app": "demo", "status": "done"})).await;
    h.call("store_fulfill", json!({"app": "demo", "redemption_id": 11, "note": "兑换码 ABC"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{B}/redemptions/11/fulfill"), json!({"note": "兑换码 ABC"}))
    );
    h.call("store_cancel", json!({"app": "demo", "redemption_id": 11})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{B}/redemptions/11/cancel"), json!({"note": ""})));
}
