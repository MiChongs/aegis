//! 积分与经验模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const U: &str = "/api/admin/apps/demo/users/7/points";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn summary_and_transactions() {
    let h = Harness::new().await;
    h.call("points_summary", json!({"app": "demo", "user_id": 7})).await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{U}/integral/summary"), query(&[("days", "30")])));
    h.call(
        "points_summary",
        json!({"app": "demo", "user_id": 7, "kind": "experience", "days": 0, "tz": "Asia/Shanghai"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.path, req.query), (format!("{U}/experience/summary"), query(&[("tz", "Asia/Shanghai")])));

    h.call(
        "points_transactions",
        json!({
            "app": "demo", "user_id": 7, "direction": "out", "category": "admin_adjust",
            "from_time": "2026-10-01T00:00:00+08:00", "to_time": "2026-10-28T00:00:00+08:00", "limit": 50,
        }),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("GET", format!("{U}/integral/transactions").as_str()));
    assert_eq!(
        req.query,
        query(&[
            ("direction", "out"),
            ("category", "admin_adjust"),
            ("from", "2026-10-01T00:00:00+08:00"),
            ("to", "2026-10-28T00:00:00+08:00"),
            ("page", "1"),
            ("limit", "50"),
        ])
    );
    h.call_error("points_transactions", json!({"app": "demo", "user_id": 7, "kind": "coins"})).await;
    h.call_error("points_transactions", json!({"app": "demo", "user_id": 7, "limit": 101})).await;
}

#[tokio::test]
async fn adjust_integral() {
    let h = Harness::new().await;
    h.call(
        "points_adjust_integral",
        json!({"app": "demo", "user_id": 7, "amount": -50, "reason": "补扣", "request_id": "3f1c0d9e-aaaa-bbbb"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", "/api/app/points/adjust-integral"));
    assert_eq!(
        req.body(),
        json!({"appid": 42, "user_id": 7, "amount": -50, "reason": "补扣", "request_id": "3f1c0d9e-aaaa-bbbb"})
    );
    h.call("points_adjust_integral", json!({"app": "9", "user_id": 7, "amount": 5})).await;
    assert_eq!(h.last().body(), json!({"appid": 9, "user_id": 7, "amount": 5}));

    assert!(
        h.call_error("points_adjust_integral", json!({"app": "demo", "user_id": 7, "amount": 0}))
            .await
            .contains("不能为 0")
    );
    h.call_error("points_adjust_integral", json!({"app": "demo", "user_id": 7, "amount": 100_000_001})).await;
    assert!(
        h.call_error("points_adjust_integral", json!({"app": "demo", "user_id": 7, "amount": 1, "request_id": "abc"}))
            .await
            .contains("request_id")
    );
    assert!(
        h.call_error("points_adjust_integral", json!({"app": "nope", "user_id": 7, "amount": 1}))
            .await
            .contains("apps_list")
    );
}

#[tokio::test]
async fn add_experience() {
    let h = Harness::new().await;
    h.call("points_add_experience", json!({"app": "demo", "user_id": 7, "amount": 20})).await;
    let req = h.last();
    assert_eq!(
        (req.path.as_str(), req.body()),
        ("/api/app/points/adjust-experience", json!({"appid": 42, "user_id": 7, "amount": 20}))
    );
    h.call_error("points_add_experience", json!({"app": "demo", "user_id": 7, "amount": -1})).await;
}

#[tokio::test]
async fn adjust_experience() {
    let h = Harness::new().await;
    h.call(
        "points_adjust_experience",
        json!({"app": "demo", "user_id": 7, "amount": -30, "level_mode": "recalc", "reason": "刷经验"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.as_str(), req.body()),
        (
            "/api/app/points/adjust-experience",
            json!({"appid": 42, "user_id": 7, "amount": -30, "reason": "刷经验", "level_mode": "recalc"})
        )
    );
    h.call("points_adjust_experience", json!({"app": "demo", "user_id": 7, "amount": 5})).await;
    assert_eq!(h.last().body(), json!({"appid": 42, "user_id": 7, "amount": 5}));
    assert!(
        h.call_error("points_adjust_experience", json!({"app": "demo", "user_id": 7, "amount": 0}))
            .await
            .contains("不能为 0")
    );
    h.call_error("points_adjust_experience", json!({"app": "demo", "user_id": 7, "amount": -1, "level_mode": "drop"}))
        .await;
}

#[tokio::test]
async fn batch_adjust() {
    let h = Harness::new().await;
    h.call(
        "points_batch_adjust",
        json!({"app": "demo", "user_ids": [1, 2, 3], "amount": 10, "operation": "consume", "reason": "回收"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", "/api/app/points/batch-adjust"));
    assert_eq!(
        req.body(),
        json!({"appid": 42, "user_ids": [1, 2, 3], "amount": 10, "operation_type": "consume", "reason": "回收"})
    );
    h.call(
        "points_batch_adjust",
        json!({"app": "demo", "user_ids": [1], "amount": 10, "operation": "consume", "kind": "experience", "level_mode": "recalc"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"appid": 42, "user_ids": [1], "amount": 10, "operation_type": "consume", "kind": "experience", "level_mode": "recalc"})
    );
    h.call_error("points_batch_adjust", json!({"app": "demo", "user_ids": [], "amount": 10})).await;
    h.call_error("points_batch_adjust", json!({"app": "demo", "user_ids": [1], "amount": 0})).await;
}

#[tokio::test]
async fn reverse() {
    let h = Harness::new().await;
    h.reply("POST", &format!("{U}/integral/transactions/ADI123/reverse"), json!({"replayed": false}));
    assert_eq!(
        h.call("points_reverse", json!({"app": "demo", "user_id": 7, "transaction_no": " ADI123 "})).await,
        json!({"replayed": false})
    );
    assert_eq!(h.last().body(), json!({}));
    h.call("points_reverse", json!({"app": "demo", "user_id": 7, "transaction_no": "ADI123", "reason": "误发"})).await;
    assert_eq!(h.last().body(), json!({"reason": "误发"}));
    h.reply("POST", &format!("{U}/experience/transactions/EXP9/reverse"), json!({"replayed": false}));
    h.call(
        "points_reverse",
        json!({"app": "demo", "user_id": 7, "transaction_no": "EXP9", "kind": "experience", "level_mode": "recalc"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{U}/experience/transactions/EXP9/reverse"), json!({"levelMode": "recalc"}))
    );
}

#[tokio::test]
async fn stats_and_backend_error() {
    let h = Harness::new().await;
    h.call("points_stats", json!({"app": "demo", "days": 7})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("POST", "/api/app/points/stats", json!({"appid": 42, "time_range": 7}))
    );
    h.reply_error("POST", "/api/app/points/adjust-integral", 400, 40000, "积分不足");
    assert!(
        h.call_error("points_adjust_integral", json!({"app": "demo", "user_id": 7, "amount": -5}))
            .await
            .contains("积分不足")
    );
}
