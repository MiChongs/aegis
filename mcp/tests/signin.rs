//! 签到模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const A: &str = "/api/admin/apps/demo";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn stats_and_records() {
    let h = Harness::new().await;
    h.call("signin_stats", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{A}/signin/stats"), query(&[("days", "14")])));
    h.call(
        "signin_records",
        json!({"app": "demo", "user_id": 7, "bonus_type": "weekend", "date_from": "2026-10-01", "date_to": "2026-10-28"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (
            format!("{A}/signin/records"),
            query(&[
                ("userId", "7"),
                ("bonusType", "weekend"),
                ("dateFrom", "2026-10-01"),
                ("dateTo", "2026-10-28"),
                ("page", "1"),
                ("limit", "20"),
            ])
        )
    );
    let error = h
        .call_error("signin_records", json!({"app": "demo", "date_from": "2026-10-28", "date_to": "2026-10-01"}))
        .await;
    assert!(error.contains("晚于"), "{error}");
    h.call_error("signin_records", json!({"app": "demo", "date_from": "2026/10/01"})).await;
}

#[tokio::test]
async fn reward_policy_read_and_templates() {
    let h = Harness::new().await;
    h.call("signin_reward_policy", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/signin-reward"));
    h.call("signin_reward_templates", json!({})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("GET", "/api/admin/apps/signin-reward/templates"));
}

#[tokio::test]
async fn reward_test() {
    let h = Harness::new().await;
    h.call(
        "signin_test_reward",
        json!({"app": "demo", "consecutive_days": 7, "simulate_days": 30, "policy": {"baseIntegral": 5}}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", "/api/admin/apps/demo/signin-reward/test"));
    assert_eq!(
        req.body(),
        json!({"policy": {"baseIntegral": 5}, "consecutiveDays": 7, "totalSignIns": 0, "userExperience": 0, "simulateDays": 30})
    );
    h.call("signin_test_reward", json!({"app": "demo"})).await;
    assert_eq!(h.last().body(), json!({"consecutiveDays": 1, "totalSignIns": 0, "userExperience": 0}));
}

#[tokio::test]
async fn update_and_reset_reward_policy() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{A}/signin-reward"),
        json!({"appid": 42, "appName": "演示", "policy": {
            "name": "默认", "enabled": true, "baseIntegral": 1, "rules": [{"key": "r1"}], "isDefault": true}}),
    );
    h.call("signin_update_reward_policy", json!({"app": "demo", "policy": {"baseIntegral": 3}})).await;
    let req = h.find("PUT", &format!("{A}/signin-reward"));
    assert_eq!(
        req.body(),
        json!({"policy": {"name": "默认", "enabled": true, "baseIntegral": 3, "rules": [{"key": "r1"}]}})
    );
    h.call(
        "signin_update_reward_policy",
        json!({"app": "demo", "policy": {"name": "全新", "rules": []}, "merge": false}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"policy": {"name": "全新", "rules": []}}));
    h.call_error("signin_update_reward_policy", json!({"app": "demo", "policy": {}})).await;

    h.call("signin_reset_reward_policy", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{A}/signin-reward/reset")));
}

#[tokio::test]
async fn auto_sign() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{A}/auto-sign"),
        json!({"policy": {"enabled": false, "audience": "all", "includeTrial": true, "isDefault": true}, "enabledUsers": 3}),
    );
    h.call("signin_auto_sign", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/auto-sign"));
    h.call(
        "signin_update_auto_sign",
        json!({"app": "demo", "enabled": true, "audience": "vip", "include_trial": false}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        (
            "PUT",
            "/api/admin/apps/demo/auto-sign",
            json!({"policy": {"enabled": true, "audience": "vip", "includeTrial": false}})
        )
    );
    let error = h.call_error("signin_update_auto_sign", json!({"app": "demo", "audience": "feature"})).await;
    assert!(error.contains("feature_tag"), "{error}");
    h.call("signin_update_auto_sign", json!({"app": "demo", "audience": "feature", "feature_tag": "music"})).await;
    assert_eq!(h.last().body()["policy"]["featureTag"], json!("music"));
}
