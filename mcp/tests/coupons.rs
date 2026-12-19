//! 优惠券与优惠活动模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const BASE: &str = "/api/admin/apps/demo/coupons";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn reads() {
    let h = Harness::new().await;
    for (tool, path) in [
        ("coupons_catalog", "/catalog"),
        ("coupons_templates", "/templates"),
        ("coupons_promotions", "/promotions"),
        ("coupons_user_coupons", "/user-coupons"),
        ("coupons_orders", "/orders"),
    ] {
        h.call(tool, json!({"app": "demo"})).await;
        assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}{path}")));
    }
    h.call("coupons_overview", json!({"app": "demo", "days": 7})).await;
    assert_eq!(h.last().query, query(&[("tz", "Asia/Shanghai"), ("days", "7")]));
    h.call("coupons_user_coupons", json!({"app": "demo", "status": "usable", "template_id": 3})).await;
    assert_eq!(h.last().query, query(&[("status", "usable"), ("templateId", "3"), ("page", "1"), ("limit", "20")]));
}

#[tokio::test]
async fn template_writes() {
    let h = Harness::new().await;
    h.call("coupons_create_template", json!({"app": "demo", "config": {"name": "满 100 减 20", "kind": "amount_off"}}))
        .await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()["name"].clone()),
        ("POST".to_owned(), format!("{BASE}/templates"), json!("满 100 减 20"))
    );
    h.reply(
        "GET",
        &format!("{BASE}/templates/5"),
        json!({"id": 5, "name": "旧名", "kind": "amount_off", "amount": "20", "issuedCount": 3}),
    );
    h.call("coupons_update_template", json!({"app": "demo", "template_id": 5, "changes": {"name": "新名"}})).await;
    let req = h.find("PUT", &format!("{BASE}/templates/5"));
    let sent = req.body();
    assert!(sent["name"] == "新名" && sent["amount"] == "20" && sent.get("issuedCount").is_none(), "{sent}");
    h.call("coupons_set_template_status", json!({"app": "demo", "template_id": 5, "status": "active"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{BASE}/templates/5/status"), json!({"status": "active"})));
    h.call("coupons_issue", json!({"app": "demo", "template_id": 5, "user_ids": [1, 2], "count": 2})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{BASE}/templates/5/issue"), json!({"userIds": [1, 2], "count": 2, "notify": false}))
    );
    h.call_error("coupons_issue", json!({"app": "demo", "template_id": 5, "user_ids": [], "count": 1})).await;
    h.call("coupons_revoke", json!({"app": "demo", "coupon_id": 9, "reason": "误发"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{BASE}/user-coupons/9/revoke"), json!({"reason": "误发"})));
    h.call("coupons_delete_template", json!({"app": "demo", "template_id": 5})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{BASE}/templates/5")));
}

#[tokio::test]
async fn promotion_and_quote() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/promotions/4"),
        json!({"id": 4, "name": "8 折", "kind": "discount", "rule": {"discountMode": "percent", "rate": 80}, "usedCount": 9}),
    );
    h.call(
        "coupons_update_promotion",
        json!({"app": "demo", "promotion_id": 4, "changes": {"rule": {"discountMode": "percent", "rate": 75}}}),
    )
    .await;
    let sent = h.find("PUT", &format!("{BASE}/promotions/4")).body();
    assert!(sent["rule"]["rate"] == 75 && sent["name"] == "8 折" && sent.get("usedCount").is_none(), "{sent}");
    h.call("coupons_quote", json!({"app": "demo", "user_id": 7, "plan_id": 3})).await;
    assert_eq!((h.last().method, h.last().path), ("POST".to_owned(), format!("{BASE}/quote")));
    assert_eq!(
        h.last().body(),
        json!({"userId": 7, "purpose": "vip_purchase", "planId": 3, "amount": "", "couponMode": "auto"})
    );
}
