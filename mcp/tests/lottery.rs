//! 抽奖模块。

#![recursion_limit = "256"]

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/apps/demo/lottery";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn prizes() -> Value {
    json!([
        {"name": "谢谢参与", "reward": {"type": "none"}, "quantity": -1, "weight": 80, "position": 0},
        {"name": "10 积分", "reward": {"type": "points", "amount": 10}, "quantity": -1, "weight": 20, "position": 1},
    ])
}

fn current() -> Value {
    json!({
        "id": 5, "appid": 42, "name": "国庆", "description": "d", "rules": "r", "uiMode": "wheel", "status": "active",
        "startTime": "2026-10-01T00:00:00+08:00", "freeDaily": 1, "pointsCost": 0, "pointsDaily": 0, "videoScene": "",
        "pityThreshold": 10, "pityPrizeId": 12, "lifetimePolicy": "points", "lifetimePointsPerDay": 10,
        "lifetimePointsLifetime": 100, "lifetimeDraws": 0, "strategy": {}, "perks": [], "sortOrder": 0,
        "createdAt": "x", "updatedAt": "y", "totalDraws": 3, "pending": 0,
        "prizes": [
            {"id": 11, "activityId": 5, "name": "谢谢参与", "kind": "none", "reward": {"type": "none"}, "imageUrl": "", "quantity": -1,
             "used": 2, "weight": 80, "position": 0, "fallback": true, "dailyLimit": 0, "userLimit": 0, "userDailyLimit": 0, "value": 0,
             "createdAt": "x", "updatedAt": "y"},
            {"id": 12, "activityId": 5, "name": "10 积分", "kind": "points", "reward": {"type": "points", "amount": 10}, "imageUrl": "",
             "quantity": 100, "used": 1, "weight": 20, "position": 1, "fallback": false, "dailyLimit": 0, "userLimit": 0,
             "userDailyLimit": 0, "value": 10, "createdAt": "x", "updatedAt": "y"},
        ],
    })
}

#[tokio::test]
async fn catalog_list_get() {
    let h = Harness::new().await;
    h.call("lottery_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{BASE}/catalog"));
    h.call("lottery_activities", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{BASE}/activities"));
    h.call("lottery_get", json!({"app": "demo", "activity_id": 5})).await;
    assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}/activities/5")));
}

#[tokio::test]
async fn create() {
    let h = Harness::new().await;
    h.call(
        "lottery_create",
        json!({"app": "demo", "name": "国庆", "prizes": prizes(), "ui_mode": "wheel", "free_daily": 1,
               "start_time": "2026-10-01T00:00:00+08:00", "perks": [{"name": "会员加次", "audience": "member", "extraFree": 1}]}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{BASE}/activities")));
    assert_eq!(
        req.body(),
        json!({"name": "国庆", "uiMode": "wheel", "startTime": "2026-10-01T00:00:00+08:00", "freeDaily": 1,
               "perks": [{"name": "会员加次", "audience": "member", "extraFree": 1}], "prizes": prizes()})
    );
    h.call_error("lottery_create", json!({"app": "demo", "name": "x", "prizes": []})).await;
    h.call_error("lottery_create", json!({"app": "demo", "name": "x", "prizes": prizes(), "lifetime_policy": "keep"}))
        .await;
}

#[tokio::test]
async fn update_merges_current() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/activities/5"), current());
    h.call(
        "lottery_update",
        json!({"app": "demo", "activity_id": 5, "name": "国庆加码", "end_time": "2026-10-08T00:00:00+08:00", "start_time": ""}),
    )
    .await;
    let body = h.find("PUT", &format!("{BASE}/activities/5")).body();
    assert_eq!(body["name"], json!("国庆加码"));
    assert_eq!(body["status"], json!("active"));
    assert!(body.get("startTime").is_some_and(Value::is_null));
    assert_eq!(body["endTime"], json!("2026-10-08T00:00:00+08:00"));
    assert_eq!(body["pityPosition"], json!(1));
    assert!(body.get("pityPrizeId").is_none());
    let ids: Vec<Value> = body["prizes"].as_array().unwrap().iter().map(|p| p["id"].clone()).collect();
    assert_eq!(ids, vec![json!(11), json!(12)]);
    assert!(body["prizes"][0].get("used").is_none() && body["prizes"][0].get("kind").is_none());
    assert!(body.get("totalDraws").is_none() && body.get("createdAt").is_none());
    h.call("lottery_update", json!({"app": "demo", "activity_id": 5, "prizes": prizes()})).await;
    assert_eq!(h.last().body()["prizes"], prizes());
}

#[tokio::test]
async fn status_delete() {
    let h = Harness::new().await;
    h.call("lottery_set_status", json!({"app": "demo", "activity_id": 5, "status": "paused"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{BASE}/activities/5/status"), json!({"status": "paused"}))
    );
    h.call_error("lottery_set_status", json!({"app": "demo", "activity_id": 5, "status": "archived"})).await;
    h.call("lottery_delete", json!({"app": "demo", "activity_id": 5})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{BASE}/activities/5")));
}

#[tokio::test]
async fn delete_with_draws_errors() {
    let h = Harness::new().await;
    h.reply_error("DELETE", &format!("{BASE}/activities/5"), 409, 40990, "活动已有抽奖记录");
    assert!(h.call_error("lottery_delete", json!({"app": "demo", "activity_id": 5})).await.contains("40990"));
}

#[tokio::test]
async fn simulate() {
    let h = Harness::new().await;
    h.call(
        "lottery_simulate",
        json!({"app": "demo", "activity_id": 5, "users": 10, "draws_per_user": 5, "seed": 1, "perk": {"member": true}}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        (
            "POST",
            format!("{BASE}/simulate"),
            json!({"activityId": 5, "users": 10, "drawsPerUser": 5, "isolatedStock": false, "seed": 1, "perk": {"member": true}})
        )
    );
    h.call_error("lottery_simulate", json!({"app": "demo"})).await;
    h.call_error("lottery_simulate", json!({"app": "demo", "activity_id": 5, "users": 5000, "draws_per_user": 1000}))
        .await;
}

#[tokio::test]
async fn stats_audit() {
    let h = Harness::new().await;
    h.call("lottery_stats", json!({"app": "demo", "activity_id": 5, "days": 30})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{BASE}/activities/5/stats"), query(&[("days", "30")])));
    h.call("lottery_audit", json!({"app": "demo", "activity_id": 5})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{BASE}/activities/5/audit"), query(&[("days", "14")])));
}

#[tokio::test]
async fn analyze_and_solve() {
    let h = Harness::new().await;
    let personas = json!([{"key": "user", "share": 8}, {"key": "lifetime", "lifetime": true, "share": 2}]);
    h.call("lottery_analyze", json!({"app": "demo", "activity_id": 5, "personas": personas})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/analyze"), json!({"activityId": 5, "personas": personas}))
    );
    h.call("lottery_analyze", json!({"app": "demo", "activity": {"name": "草稿", "prizes": prizes()}})).await;
    assert_eq!(h.last().body(), json!({"activity": {"name": "草稿", "prizes": prizes()}}));
    h.call_error("lottery_analyze", json!({"app": "demo"})).await;

    let goal = json!({"realRate": 0.3, "pointsReturn": 18, "prizes": [{"position": 1, "mode": "target", "probability": 0.001}]});
    h.call(
        "lottery_solve",
        json!({"app": "demo", "activity_id": 5, "goal": goal, "persona": {"lifetime": true}, "fortune": "high"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{BASE}/solve")));
    assert_eq!(req.body(), json!({"activityId": 5, "persona": {"lifetime": true}, "fortune": "high", "goal": goal}));
    h.call("lottery_solve", json!({"app": "demo", "activity_id": 5, "goal": {"winRate": 0.4}})).await;
    assert_eq!(h.last().body(), json!({"activityId": 5, "fortune": "average", "goal": {"winRate": 0.4}}));
    h.call_error("lottery_solve", json!({"app": "demo", "goal": goal})).await;
    h.call_error("lottery_solve", json!({"app": "demo", "activity_id": 5, "goal": goal, "fortune": "best"})).await;
}

#[tokio::test]
async fn compute_jobs() {
    let h = Harness::new().await;
    h.call(
        "lottery_compute_run",
        json!({"app": "demo", "activity_id": 5, "users": 500, "days": 3, "draws_per_day": 4, "replications": 16,
               "seed": "20261120", "name": "上线前", "personas": [{"lifetime": true, "share": 1, "drawsPerDay": 10}]}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{BASE}/compute/jobs")));
    assert_eq!(
        req.body(),
        json!({"activityId": 5, "name": "上线前", "users": 500, "days": 3, "drawsPerDay": 4, "replications": 16,
               "personas": [{"lifetime": true, "share": 1, "drawsPerDay": 10}], "seed": "20261120"})
    );
    h.call("lottery_compute_run", json!({"app": "demo", "activity_id": 5})).await;
    assert_eq!(
        h.last().body(),
        json!({"activityId": 5, "users": 2000, "days": 7, "drawsPerDay": 5, "replications": 24})
    );
    h.call_error("lottery_compute_run", json!({"app": "demo"})).await;
    h.call_error("lottery_compute_run", json!({"app": "demo", "activity_id": 5, "seed": "abc"})).await;
    h.call_error("lottery_compute_run", json!({"app": "demo", "activity_id": 5, "users": 200_000})).await;

    h.call("lottery_compute_jobs", json!({"app": "demo", "activity_id": 5})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.query),
        ("GET", format!("{BASE}/compute/jobs"), query(&[("activityId", "5"), ("page", "1"), ("limit", "20")]))
    );
    h.call("lottery_compute_job", json!({"app": "demo", "job_id": 9})).await;
    assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}/compute/jobs/9")));
    h.call("lottery_compute_cancel", json!({"app": "demo", "job_id": 9})).await;
    assert_eq!((h.last().method, h.last().path), ("POST".to_owned(), format!("{BASE}/compute/jobs/9/cancel")));
    h.call("lottery_compute_delete", json!({"app": "demo", "job_id": 9})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{BASE}/compute/jobs/9")));
}

#[tokio::test]
async fn draws_and_fulfill() {
    let h = Harness::new().await;
    h.call(
        "lottery_draws",
        json!({"app": "demo", "activity_id": 5, "status": "pending", "winning": true, "start": "2026-10-01T00:00:00Z"}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{BASE}/draws"),
            query(&[
                ("activityId", "5"),
                ("status", "pending"),
                ("winning", "true"),
                ("start", "2026-10-01T00:00:00Z"),
                ("page", "1"),
                ("limit", "20"),
            ])
        )
    );
    h.call("lottery_draws", json!({"app": "demo", "winning": false})).await;
    assert_eq!(h.last().query, query(&[("page", "1"), ("limit", "20")]));
    h.call("lottery_fulfill", json!({"app": "demo", "draw_id": 8, "note": "兑换码 ABC"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/draws/8/fulfill"), json!({"note": "兑换码 ABC"}))
    );
}

#[tokio::test]
async fn tickets() {
    let h = Harness::new().await;
    h.call("lottery_tickets", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{BASE}/tickets"));
    h.call("lottery_tickets", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, format!("{BASE}/tickets/users/7"));
    h.call("lottery_ticket_accounts", json!({"app": "demo", "keyword": "fay"})).await;
    assert_eq!(h.last().path, format!("{BASE}/tickets/accounts"));
    assert_eq!(h.last().query["keyword"], "fay");
    h.call("lottery_ticket_ledger", json!({"app": "demo", "user_id": 7, "kind": "consume"})).await;
    assert_eq!((h.last().query["userId"].as_str(), h.last().query["kind"].as_str()), ("7", "consume"));
    h.call("lottery_adjust_tickets", json!({"app": "demo", "user_id": 7, "amount": -2, "reason": "多发"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{BASE}/tickets/users/7/adjust")));
    assert_eq!(req.body(), json!({"amount": -2, "reason": "多发"}));
    h.call_error("lottery_adjust_tickets", json!({"app": "demo", "user_id": 7, "amount": 0, "reason": "x"})).await;
}

#[tokio::test]
async fn settings() {
    let h = Harness::new().await;
    h.call("lottery_settings", json!({"app": "demo"})).await;
    assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}/settings")));
    h.call("lottery_save_settings", json!({"app": "demo", "enabled": true, "boost": 1.5, "floor": 1, "cap": 2.5}))
        .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("PUT", format!("{BASE}/settings")));
    assert_eq!(
        req.body(),
        json!({"supreme": {"enabled": true, "scope": "lifetime", "boost": 1.5, "floor": 1.0, "cap": 2.5}})
    );
    h.call(
        "lottery_save_settings",
        json!({"app": "demo", "enabled": true, "scope": "tiers", "tiers": [{"tierId": 3, "boost": 2, "lifetimeOnly": true}]}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"supreme": {"enabled": true, "scope": "tiers", "tiers": [{"tierId": 3, "boost": 2, "lifetimeOnly": true}]}})
    );
}
