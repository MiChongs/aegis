//! 排行榜模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const B: &str = "/api/admin/apps/demo/leaderboard";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn settings_merge() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{B}/settings"),
        json!({"settings": {
            "appid": 42, "enabled": true, "boards": [{"key": "points_total", "enabled": true}], "topLimit": 100, "minValue": 1,
            "identity": "nickname", "allowAnonymous": true, "countAdminAdjust": false,
            "rewards": {"points_daily": {"enabled": true, "tiers": []}}, "configured": true,
        }, "catalog": []}),
    );
    h.call("leaderboard_settings", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/settings"));
    h.call(
        "leaderboard_update_settings",
        json!({
            "app": "demo", "top_limit": 50,
            "rewards": {"points_weekly": {"enabled": true, "tiers": [{"rank_from": 1, "rank_to": 3, "rewards": [{"type": "points", "amount": 100}]}]}},
        }),
    )
    .await;
    let req = h.find("PUT", &format!("{B}/settings"));
    assert_eq!(
        req.body(),
        json!({
            "enabled": true, "boards": [{"key": "points_total", "enabled": true}], "topLimit": 50, "minValue": 1, "identity": "nickname",
            "allowAnonymous": true, "countAdminAdjust": false, "rewards": {
                "points_daily": {"enabled": true, "tiers": []},
                "points_weekly": {"enabled": true, "tiers": [{"rankFrom": 1, "rankTo": 3, "rewards": [{"type": "points", "amount": 100}]}]},
            },
        })
    );
    h.call_error("leaderboard_update_settings", json!({"app": "demo", "rewards": {"points_total": {"enabled": true}}}))
        .await;
}

#[tokio::test]
async fn board() {
    let h = Harness::new().await;
    h.call("leaderboard_board", json!({"app": "demo", "key": "points_weekly", "period_key": "2026-W43"})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.query),
        (format!("{B}/boards/points_weekly"), query(&[("periodKey", "2026-W43"), ("page", "1"), ("limit", "20")]))
    );
    h.call("leaderboard_board", json!({"app": "demo", "key": "level"})).await;
    assert_eq!(h.last().query, query(&[("page", "1"), ("limit", "20")]));
    let error =
        h.call_error("leaderboard_board", json!({"app": "demo", "key": "points_daily", "period_key": "2026-10"})).await;
    assert!(error.contains("期号"), "{error}");
    h.call_error("leaderboard_board", json!({"app": "demo", "key": "nope"})).await;
}

#[tokio::test]
async fn exclusions() {
    let h = Harness::new().await;
    h.call("leaderboard_exclusions", json!({"app": "demo", "keyword": "bot"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{B}/exclusions"), query(&[("keyword", "bot"), ("page", "1"), ("limit", "20")]))
    );
    h.call("leaderboard_exclude", json!({"app": "demo", "user_ids": [1, 2], "reason": "刷分"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{B}/exclusions"), json!({"userIds": [1, 2], "reason": "刷分"}))
    );
    let too_many: Vec<i64> = (1..102).collect();
    h.call_error("leaderboard_exclude", json!({"app": "demo", "user_ids": too_many})).await;
    h.call("leaderboard_include", json!({"app": "demo", "user_id": 2})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{B}/exclusions/2")));
}

#[tokio::test]
async fn snapshots_settle_stats() {
    let h = Harness::new().await;
    h.call("leaderboard_snapshots", json!({"app": "demo", "board": "points_monthly"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{B}/snapshots"), query(&[("board", "points_monthly"), ("page", "1"), ("limit", "20")]))
    );
    h.call("leaderboard_snapshot_entries", json!({"app": "demo", "snapshot_id": 5, "status": "failed"})).await;
    let req = h.last();
    assert_eq!(
        (req.path, req.query),
        (format!("{B}/snapshots/5/entries"), query(&[("status", "failed"), ("page", "1"), ("limit", "20")]))
    );
    h.call("leaderboard_retry_snapshot", json!({"app": "demo", "snapshot_id": 5})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{B}/snapshots/5/retry")));
    h.call("leaderboard_settle", json!({"app": "demo", "board": "points_monthly", "period_key": "2026-09"})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{B}/settle"), json!({"board": "points_monthly", "periodKey": "2026-09"}))
    );
    h.call_error("leaderboard_settle", json!({"app": "demo", "board": "points_total", "period_key": "total"})).await;
    h.call_error("leaderboard_settle", json!({"app": "demo", "board": "points_weekly", "period_key": "2026-43"})).await;
    h.reply_error("POST", &format!("{B}/settle"), 409, 40922, "周期未结束");
    let error = h
        .call_error("leaderboard_settle", json!({"app": "demo", "board": "points_weekly", "period_key": "2026-W44"}))
        .await;
    assert!(error.contains("40922"), "{error}");
    h.call("leaderboard_stats", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/stats"));
}
