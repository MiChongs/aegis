//! 广告模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const RA: &str = "/api/admin/apps/demo/rewarded-ads";
const AP: &str = "/api/admin/apps/demo/ad-policy";
const AM: &str = "/api/admin/apps/demo/ad-metrics";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

/// 在对象上覆盖几个字段。
fn with(base: Value, extra: Value) -> Value {
    let mut base = base;
    base.as_object_mut().unwrap().extend(extra.as_object().unwrap().clone());
    base
}

fn scene() -> Value {
    json!({"key": "draw", "name": "抽奖", "placementId": "p1", "enabled": true,
           "rewards": [{"type": "lottery_draws", "amount": 1}], "dailyLimit": 5, "cooldownSeconds": 0,
           "membership": {"features": []}, "lifetime": {"policy": "convert"}})
}

fn config() -> Value {
    json!({"enabled": true, "provider": "apex", "providerAppId": "a1", "hasSecurityKey": true, "securityKeyHint": "ab**",
           "verifyMode": "dual", "dailyLimit": 10, "scenes": [scene()], "callbackUrl": "/cb", "catalog": [], "verifyModes": []})
}

fn saved() -> Value {
    json!({"enabled": true, "provider": "apex", "providerAppId": "a1", "verifyMode": "dual", "dailyLimit": 10, "scenes": [scene()]})
}

#[tokio::test]
async fn rewarded_config_and_save_merges() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{RA}/config"), config());
    assert_eq!(h.call("ads_rewarded_config", json!({"app": "demo"})).await["callbackUrl"], json!("/cb"));
    h.call(
        "ads_rewarded_save_config",
        json!({"app": "demo", "enabled": false, "verify_mode": "server", "security_key": "s3"}),
    )
    .await;
    let req = h.find("PUT", &format!("{RA}/config"));
    assert_eq!(req.body(), with(saved(), json!({"enabled": false, "verifyMode": "server", "securityKey": "s3"})));
    h.call("ads_rewarded_save_config", json!({"app": "demo", "clear_security_key": true, "scenes": []})).await;
    assert_eq!(h.last().body(), with(saved(), json!({"scenes": [], "clearSecurityKey": true})));
}

#[tokio::test]
async fn rewarded_save_scene_update_and_add() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{RA}/config"), config());
    h.call("ads_rewarded_save_scene", json!({"app": "demo", "key": "draw", "daily_limit": 3, "enabled": false})).await;
    assert_eq!(h.last().body()["scenes"], json!([with(scene(), json!({"dailyLimit": 3, "enabled": false}))]));
    let rewards = json!([{"type": "feature_minutes", "amount": 60, "feature": "online_music"}]);
    h.call("ads_rewarded_save_scene", json!({"app": "demo", "key": "music", "name": "听歌", "rewards": rewards})).await;
    assert_eq!(
        h.last().body()["scenes"],
        json!([scene(), {"key": "music", "enabled": true, "name": "听歌", "rewards": rewards}])
    );
    assert!(
        h.call_error("ads_rewarded_save_scene", json!({"app": "demo", "key": "new", "rewards": rewards}))
            .await
            .contains("name")
    );
    assert!(
        h.call_error("ads_rewarded_save_scene", json!({"app": "demo", "key": "new", "name": "x"}))
            .await
            .contains("rewards")
    );
    h.call_error("ads_rewarded_save_scene", json!({"app": "demo", "key": "Bad Key", "name": "x"})).await;
}

#[tokio::test]
async fn rewarded_delete_scene() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{RA}/config"), config());
    h.call("ads_rewarded_delete_scene", json!({"app": "demo", "key": "draw"})).await;
    assert_eq!((h.last().method, h.last().body()), ("PUT".to_owned(), with(saved(), json!({"scenes": []}))));
    assert!(h.call_error("ads_rewarded_delete_scene", json!({"app": "demo", "key": "nope"})).await.contains("找不到"));
}

#[tokio::test]
async fn rewarded_save_placement() {
    let h = Harness::new().await;
    let placements = json!([
        {"id": "p1", "name": "激励视频", "hasSecurityKey": true, "keySource": "own", "scenes": ["draw"], "callbacks": 3},
        {"id": "p2", "name": "", "hasSecurityKey": false, "keySource": "default", "scenes": [], "callbacks": 0},
    ]);
    h.reply("GET", &format!("{RA}/config"), with(config(), json!({"placements": placements})));
    h.call(
        "ads_rewarded_save_placement",
        json!({"app": "demo", "id": "p2", "name": "激励视频2", "security_key": "k2"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        with(
            saved(),
            json!({"placements": [{"id": "p1", "name": "激励视频"}, {"id": "p2", "name": "激励视频2", "securityKey": "k2"}]})
        )
    );
    h.call("ads_rewarded_save_placement", json!({"app": "demo", "id": "p3", "security_key": "k3"})).await;
    let body = h.last().body();
    assert_eq!(
        body["placements"].as_array().unwrap().last().unwrap(),
        &json!({"id": "p3", "name": "", "securityKey": "k3"})
    );
    // 改 ID：Key 随 previousId 带过去，引用原 ID 的场景一并改
    h.call("ads_rewarded_save_placement", json!({"app": "demo", "id": "p9", "previous_id": "p1"})).await;
    let saved_body = h.last().body();
    assert_eq!(saved_body["placements"][0], json!({"id": "p9", "name": "激励视频", "previousId": "p1"}));
    assert_eq!(saved_body["scenes"][0]["placementId"], json!("p9"));
    assert!(
        h.call_error("ads_rewarded_save_placement", json!({"app": "demo", "id": "x", "previous_id": "nope"}))
            .await
            .contains("找不到")
    );
}

#[tokio::test]
async fn rewarded_delete_placement() {
    let h = Harness::new().await;
    let placements = json!([{"id": "p1", "name": "a", "scenes": ["draw"]}, {"id": "p2", "name": "b", "scenes": []}]);
    h.reply("GET", &format!("{RA}/config"), with(config(), json!({"placements": placements})));
    h.call("ads_rewarded_delete_placement", json!({"app": "demo", "id": "p2"})).await;
    assert_eq!(h.last().body()["placements"], json!([{"id": "p1", "name": "a"}]));
    assert!(
        h.call_error("ads_rewarded_delete_placement", json!({"app": "demo", "id": "p1"})).await.contains("仍被场景")
    );
    assert!(h.call_error("ads_rewarded_delete_placement", json!({"app": "demo", "id": "p9"})).await.contains("找不到"));
}

#[tokio::test]
async fn rewarded_views_stats_grant() {
    let h = Harness::new().await;
    h.call(
        "ads_rewarded_views",
        json!({"app": "demo", "user_id": 7, "status": "rejected", "start": "2026-10-01", "limit": 50}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{RA}/views"),
            query(&[("userId", "7"), ("status", "rejected"), ("start", "2026-10-01"), ("page", "1"), ("limit", "50")])
        )
    );
    h.call("ads_rewarded_stats", json!({"app": "demo", "days": 30})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{RA}/stats"), query(&[("days", "30")])));
    h.call("ads_rewarded_grant_view", json!({"app": "demo", "view_id": 9})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{RA}/views/9/grant"), json!({"scene": ""}))
    );
}

#[tokio::test]
async fn policy_save_merges() {
    let h = Harness::new().await;
    let current = json!({"appid": 42, "enabled": false, "consentVersion": 2, "policyUrl": "https://x/p", "vipExempt": true,
                         "basicTools": ["todo"], "splash": {"enabled": true, "placementId": "s1", "minIntervalSeconds": 60, "dailyLimit": 3},
                         "configured": true});
    h.reply("GET", &format!("{AP}/config"), current);
    assert_eq!(h.call("ads_policy", json!({"app": "demo"})).await["consentVersion"], json!(2));
    h.call("ads_save_policy", json!({"app": "demo", "enabled": true, "consent_version": 3, "splash_daily_limit": 5}))
        .await;
    assert_eq!(
        h.find("PUT", &format!("{AP}/config")).body(),
        json!({"enabled": true, "consentVersion": 3, "policyUrl": "https://x/p", "vipExempt": true, "basicTools": ["todo"],
               "splash": {"enabled": true, "placementId": "s1", "minIntervalSeconds": 60, "dailyLimit": 5}})
    );
    assert!(h.call_error("ads_save_policy", json!({"app": "demo", "consent_version": 1})).await.contains("只能调高"));
}

#[tokio::test]
async fn policy_save_exempt_feature() {
    let h = Harness::new().await;
    let mut current = json!({"enabled": true, "consentVersion": 1, "policyUrl": "", "vipExempt": true, "exemptFeature": "",
                             "basicTools": [], "splash": {"enabled": true, "placementId": "", "minIntervalSeconds": 0, "dailyLimit": 0}});
    h.reply("GET", &format!("{AP}/config"), current.clone());
    h.call("ads_save_policy", json!({"app": "demo", "exempt_feature": " NO_AD "})).await;
    assert_eq!(h.find("PUT", &format!("{AP}/config")).body()["exemptFeature"], json!("no_ad"));

    // 不传时原样带上已保存的值，后端不会把它清掉
    current["exemptFeature"] = json!("no_ad");
    h.reply("GET", &format!("{AP}/config"), current);
    h.call("ads_save_policy", json!({"app": "demo", "splash_daily_limit": 2})).await;
    assert_eq!(h.last().body()["exemptFeature"], json!("no_ad"));
}

#[tokio::test]
async fn consents_logs_splash_stats_user() {
    let h = Harness::new().await;
    h.call("ads_consents", json!({"app": "demo", "accepted": false, "outdated": true, "source": "web"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{AP}/consents"),
            query(&[("accepted", "false"), ("outdated", "true"), ("source", "web"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("ads_consents", json!({"app": "demo", "outdated": false})).await;
    assert_eq!(h.last().query, query(&[("page", "1"), ("limit", "20")]));
    h.call("ads_consent_logs", json!({"app": "demo", "user_id": 7, "keyword": "abc"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{AP}/consent-logs"), query(&[("userId", "7"), ("keyword", "abc"), ("page", "1"), ("limit", "20")]))
    );
    h.call("ads_splash_events", json!({"app": "demo", "status": "failed", "end": "2026-10-28"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{AP}/splash-events"),
            query(&[("status", "failed"), ("end", "2026-10-28"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("ads_policy_stats", json!({"app": "demo"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{AP}/stats"), query(&[("days", "14")])));
    h.call("ads_user_policy", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, "/api/admin/apps/demo/users/7/ad-policy");
}

#[tokio::test]
async fn policy_save_complete_ms() {
    let h = Harness::new().await;
    let current = json!({"enabled": true, "consentVersion": 1, "policyUrl": "", "vipExempt": true, "basicTools": [],
                         "splash": {"enabled": true, "placementId": "", "minIntervalSeconds": 0, "dailyLimit": 0, "completeMs": 0}});
    h.reply("GET", &format!("{AP}/config"), current);
    h.call("ads_save_policy", json!({"app": "demo", "splash_complete_ms": 3000})).await;
    assert_eq!(h.find("PUT", &format!("{AP}/config")).body()["splash"]["completeMs"], json!(3000));
}

#[tokio::test]
async fn metrics_breakdown_events_user() {
    let h = Harness::new().await;
    h.call("ads_metrics", json!({"app": "demo"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{AM}/overview"), query(&[("days", "7")])));
    h.call(
        "ads_metrics",
        json!({"app": "demo", "days": 30, "tz": "Asia/Shanghai", "format": "rewarded", "scene": "vip_day", "network": "快手",
               "signed_in": false, "interval": "day"}),
    )
    .await;
    assert_eq!(
        h.last().query,
        query(&[
            ("days", "30"),
            ("tz", "Asia/Shanghai"),
            ("format", "rewarded"),
            ("scene", "vip_day"),
            ("network", "快手"),
            ("signedIn", "false"),
            ("interval", "day"),
        ])
    );
    h.call(
        "ads_metrics_breakdown",
        json!({"app": "demo", "dimension": "app_version", "format": "splash", "outcome": "skipped"}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{AM}/breakdown"),
            query(&[("days", "7"), ("format", "splash"), ("outcome", "skipped"), ("dimension", "app_version")])
        )
    );
    h.call_error("ads_metrics_breakdown", json!({"app": "demo", "dimension": "colour"})).await;
    h.call("ads_events", json!({"app": "demo", "user_id": 7, "outcome": "load_failed", "keyword": "6000"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{AM}/events"),
            query(&[("userId", "7"), ("outcome", "load_failed"), ("keyword", "6000"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("ads_user_metrics", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, "/api/admin/apps/demo/users/7/ad-metrics");
}
