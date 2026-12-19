//! 会员模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/apps/demo/vip";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn plans_list_filter_and_detail() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/plans"),
        json!([{"id": 1, "name": "月卡", "isActive": true}, {"id": 2, "name": "旧卡", "isActive": false}]),
    );
    assert_eq!(h.call("vip_plans", json!({"app": "demo"})).await.as_array().unwrap().len(), 2);
    let active = h.call("vip_plans", json!({"app": "demo", "active_only": true})).await;
    let ids: Vec<Value> = active.as_array().unwrap().iter().map(|p| p["id"].clone()).collect();
    assert_eq!(ids, vec![json!(1)]);
    assert_eq!(h.call("vip_plans", json!({"app": "demo", "plan_id": 2})).await["name"], "旧卡");
    let text = h.call_error("vip_plans", json!({"app": "demo", "plan_id": 9})).await;
    assert!(text.contains("找不到"), "{text}");
}

#[tokio::test]
async fn save_plan_create_and_update() {
    let h = Harness::new().await;
    h.call(
        "vip_save_plan",
        json!({"app": "demo", "name": "月卡", "price": "9.90", "duration_days": 30, "features": ["export"], "bonus_integral": 10}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{BASE}/plans")));
    assert_eq!(
        req.body(),
        json!({"id": 0, "name": "月卡", "price": "9.90", "durationDays": 30, "features": ["export"], "bonusIntegral": 10})
    );
    h.call("vip_save_plan", json!({"app": "demo", "name": "永久", "price": "199", "lifetime": true})).await;
    assert_eq!(h.last().body(), json!({"id": 0, "name": "永久", "price": "199", "lifetime": true}));
    h.call(
        "vip_save_plan",
        json!({"app": "demo", "plan_id": 3, "description": "", "kind": "trial", "trial_device_limited": true}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"id": 3, "description": "", "kind": "trial", "trialDeviceLimited": true}));
    let text = h.call_error("vip_save_plan", json!({"app": "demo", "price": "1", "duration_days": 1})).await;
    assert!(text.contains("name"), "{text}");
    let text = h.call_error("vip_save_plan", json!({"app": "demo", "name": "x", "duration_days": 1})).await;
    assert!(text.contains("price"), "{text}");
    let text = h.call_error("vip_save_plan", json!({"app": "demo", "name": "x", "price": "1"})).await;
    assert!(text.contains("duration_days"), "{text}");
    h.call_error("vip_save_plan", json!({"app": "demo", "plan_id": 3, "price": "abc"})).await;
}

#[tokio::test]
async fn set_plan_active_and_delete() {
    let h = Harness::new().await;
    h.call("vip_set_plan_active", json!({"app": "demo", "plan_id": 4, "active": false})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{BASE}/plans"), json!({"id": 4, "isActive": false})));
    h.call("vip_delete_plan", json!({"app": "demo", "plan_id": 4})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{BASE}/plans/4")));
}

#[tokio::test]
async fn features() {
    let h = Harness::new().await;
    h.call("vip_features", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("GET", format!("{BASE}/features")));
    h.call("vip_save_feature", json!({"app": "demo", "tag": "online_music", "name": "在线听歌", "is_active": true}))
        .await;
    assert_eq!(h.last().body(), json!({"tag": "online_music", "name": "在线听歌", "isActive": true}));
    h.call_error("vip_save_feature", json!({"app": "demo", "tag": "Bad Tag"})).await;
    h.call("vip_delete_feature", json!({"app": "demo", "tag": "online_music"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{BASE}/features/online_music")));
}

#[tokio::test]
async fn grant_and_preview() {
    let h = Harness::new().await;
    h.call("vip_grant_preview", json!({"app": "demo", "user_id": 7, "plan_id": 2, "quantity": 3})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/grant/preview"), json!({"userId": 7, "planId": 2, "quantity": 3, "reason": ""}))
    );
    h.call(
        "vip_grant",
        json!({"app": "demo", "user_id": 7, "days": 30, "features": ["export"], "reason": "补偿", "owned_policy": "grant", "upgrade_policy": "keep"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (
            format!("{BASE}/grant"),
            json!({"userId": 7, "days": 30, "features": ["export"], "reason": "补偿", "ownedPolicy": "grant", "upgradePolicy": "keep"})
        )
    );
    h.call("vip_grant", json!({"app": "demo", "user_id": 7, "lifetime": true})).await;
    assert_eq!(h.last().body(), json!({"userId": 7, "lifetime": true, "reason": ""}));
    h.call_error("vip_grant", json!({"app": "demo", "user_id": 7})).await;
    h.call_error("vip_grant", json!({"app": "demo", "user_id": 7, "plan_id": 2, "days": 3})).await;
    h.call_error("vip_grant", json!({"app": "demo", "user_id": 7, "plan_id": 2, "quantity": 101})).await;
    h.call_error("vip_grant", json!({"app": "demo", "user_id": 7, "days": 3, "owned_policy": "keep"})).await;
}

#[tokio::test]
async fn grant_backend_error() {
    let h = Harness::new().await;
    h.reply_error("POST", &format!("{BASE}/grant"), 404, 40480, "套餐不存在");
    let text = h.call_error("vip_grant", json!({"app": "demo", "user_id": 7, "plan_id": 99})).await;
    assert!(text.contains("40480"), "{text}");
}

#[tokio::test]
async fn revoke() {
    let h = Harness::new().await;
    h.call("vip_revoke", json!({"app": "demo", "user_id": 7, "days": 5, "reason": "误发"})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{BASE}/revoke"), json!({"userId": 7, "lifetime": false, "days": 5, "reason": "误发"}))
    );
    h.call("vip_revoke", json!({"app": "demo", "user_id": 7, "lifetime": true, "days": 5})).await;
    assert_eq!(h.last().body(), json!({"userId": 7, "lifetime": true, "reason": ""}));
    h.call_error("vip_revoke", json!({"app": "demo", "user_id": 7})).await;
}

#[tokio::test]
async fn entitlement_transactions_conversions() {
    let h = Harness::new().await;
    h.call("vip_entitlement", json!({"app": "demo", "user_id": 7})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{BASE}/entitlement"), query(&[("userId", "7")])));
    h.call("vip_transactions", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{BASE}/transactions"), query(&[("page", "1"), ("limit", "20")])));
    h.call("vip_conversions", json!({"app": "demo", "user_id": 7, "page": 2, "limit": 50})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{BASE}/conversions"), query(&[("userId", "7"), ("page", "2"), ("limit", "50")]))
    );
}

#[tokio::test]
async fn trial() {
    let h = Harness::new().await;
    h.call("vip_trial_claims", json!({"app": "demo", "page": 3})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{BASE}/trial/claims"), query(&[("page", "3"), ("limit", "20")])));
    h.call("vip_claim_trial", json!({"app": "demo", "user_id": 7})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("POST", json!({"userId": 7})));
    h.call("vip_reset_trial", json!({"app": "demo", "user_id": 7})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{BASE}/trial/claims/7")));
}

#[tokio::test]
async fn conversion_policy_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/conversion-policy"),
        json!({
            "policy": {"appid": 42, "owned": "convert", "upgrade": "convert", "perVipDay": 10, "perFeatureDay": 5,
                       "perFeatureHour": 10, "perLifetime": 3650, "restoreOnRevoke": true, "configured": true},
            "ownedModes": [], "upgradeModes": [], "defaults": {},
        }),
    );
    assert_eq!(h.call("vip_conversion_policy", json!({"app": "demo"})).await["policy"]["perVipDay"], 10);
    h.call(
        "vip_save_conversion_policy",
        json!({"app": "demo", "upgrade": "keep", "per_vip_day": 20, "restore_on_revoke": false}),
    )
    .await;
    let req = h.find("PUT", &format!("{BASE}/conversion-policy"));
    assert_eq!(
        req.body(),
        json!({"owned": "convert", "upgrade": "keep", "perVipDay": 20, "perFeatureDay": 5,
               "perFeatureHour": 10, "perLifetime": 3650, "restoreOnRevoke": false})
    );
}

#[tokio::test]
async fn tiers() {
    let h = Harness::new().await;
    h.call("vip_tiers", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("GET", format!("{BASE}/tiers")));
    h.call("vip_save_tier", json!({"app": "demo", "name": "永久会员", "features": ["export"]})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{BASE}/tiers"), json!({"id": 0, "name": "永久会员", "features": ["export"]}))
    );
    let text = h.call_error("vip_save_tier", json!({"app": "demo"})).await;
    assert!(text.contains("name"), "{text}");
    h.call("vip_delete_tier", json!({"app": "demo", "tier_id": 3, "move_to": 5})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path, req.query.get("moveTo").cloned()),
        ("DELETE", format!("{BASE}/tiers/3"), Some("5".to_owned()))
    );
    h.call("vip_save_plan", json!({"app": "demo", "plan_id": 2, "tier_id": 5})).await;
    assert_eq!(h.last().body(), json!({"id": 2, "tierId": 5}));
    h.call("vip_grant", json!({"app": "demo", "user_id": 7, "lifetime": true, "tier_id": 5})).await;
    assert_eq!(h.last().body(), json!({"userId": 7, "lifetime": true, "tierId": 5, "reason": ""}));
    let text = h.call_error("vip_grant", json!({"app": "demo", "user_id": 7, "plan_id": 1, "tier_id": 5})).await;
    assert!(text.contains("tier_id"), "{text}");
}
