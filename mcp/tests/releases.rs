//! 发布中心模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

const A: &str = "/api/admin/apps/demo";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn list_and_get() {
    let h = Harness::new().await;
    let data = h
        .call("releases_list", json!({"app": "demo", "status": "published", "sort": "downloads", "overview": true}))
        .await;
    let mut keys: Vec<&String> = data.as_object().unwrap().keys().collect();
    keys.sort();
    assert_eq!(keys, vec!["overview", "releases"]);
    assert_eq!(
        h.find("GET", &format!("{A}/releases")).query,
        query(&[("status", "published"), ("sort", "downloads"), ("page", "1"), ("limit", "20")])
    );
    h.call("releases_get", json!({"app": "demo", "release_id": 3, "days": 30})).await;
    assert_eq!(h.find("GET", &format!("{A}/releases/3/stats")).query, query(&[("days", "30")]));
}

#[tokio::test]
async fn save_release() {
    let h = Harness::new().await;
    h.call(
        "releases_save",
        json!({"app": "demo", "version": "2.0.0", "version_code": 200, "platform": "android", "notes_markdown": "# 新功能"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{A}/releases")));
    assert_eq!(
        req.body(),
        json!({"version": "2.0.0", "versionCode": 200, "platform": "android", "notesMarkdown": "# 新功能", "notesFormat": "markdown"})
    );
    h.call(
        "releases_save",
        json!({"app": "demo", "version": "2.0.0", "version_code": 200, "platform": "android", "release_id": 3, "rollout_pct": 10}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()["rolloutPct"].clone()),
        ("PUT", format!("{A}/releases/3"), json!(10))
    );
    let plan = json!({"enabled": true, "stages": [{"bps": 50, "holdMinutes": 1440}, {"bps": 10000, "holdMinutes": 0}],
                      "guard": {"enabled": true, "minSamples": 50, "maxFailurePct": 5, "windowDays": 2}});
    let targeting = json!({"brands": ["Xiaomi"], "minOsVersionName": "14.0", "audienceIds": [2],
                           "rule": {"match": "all", "conditions": [{"field": "level", "op": "gte", "values": ["3"]}]}});
    h.call(
        "releases_save",
        json!({"app": "demo", "version": "2.0.0", "version_code": 200, "platform": "android",
               "rollout_bps": 50, "rollout_plan": plan, "targeting": targeting}),
    )
    .await;
    let body = h.last().body();
    assert_eq!(
        (&body["rolloutBps"], &body["rolloutPlan"], &body["targeting"], body.get("rolloutPct")),
        (&json!(50), &plan, &targeting, None)
    );
}

#[tokio::test]
async fn control() {
    let h = Harness::new().await;
    h.call(
        "releases_control",
        json!({"app": "demo", "release_id": 3, "action": "publish", "publish_at": "2026-11-01T00:00:00Z"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{A}/releases/3/publish"), json!({"publishAt": "2026-11-01T00:00:00Z"}))
    );
    h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": "rollout", "rollout_pct": 50})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{A}/releases/3/rollout"), json!({"rolloutPct": 50}))
    );
    h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": "rollout", "rollout_bps": 25})).await;
    assert_eq!(h.last().body(), json!({"rolloutBps": 25}));
    h.call_error("releases_control", json!({"app": "demo", "release_id": 3, "action": "rollout"})).await;
    h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": "advance"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("POST", format!("{A}/releases/3/advance")));
    h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": "pause", "reason": "闪退"})).await;
    assert_eq!(h.last().body(), json!({"reason": "闪退"}));
    for action in ["pause", "resume", "revoke"] {
        h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": action})).await;
        assert_eq!(h.last().path, format!("{A}/releases/3/{action}"));
    }
    h.call("releases_control", json!({"app": "demo", "release_id": 3, "action": "delete"})).await;
    assert_eq!(h.last().method, "DELETE");
}

#[tokio::test]
async fn simulate_and_preview() {
    let h = Harness::new().await;
    h.call("releases_simulate", json!({"app": "demo", "platform": "android", "version_code": 100, "user_id": 5})).await;
    assert_eq!(h.last().body(), json!({"platform": "android", "versionCode": 100, "userId": 5}));
    h.call(
        "releases_simulate",
        json!({"app": "demo", "platform": "ios", "version_code": 1, "version_name": "1.0", "os_name": "iOS",
               "os_version_name": "17.4", "brand": "Apple", "country": "CN", "attributes": {"tier": "gold"}}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"platform": "ios", "versionCode": 1, "versionName": "1.0", "osName": "iOS", "osVersionName": "17.4",
               "brand": "Apple", "country": "CN", "attributes": {"tier": "gold"}})
    );
    h.call("releases_preview_notes", json!({"app": "demo", "markdown": "**x**"})).await;
    assert_eq!(h.last().body(), json!({"format": "markdown", "markdown": "**x**"}));
}

#[tokio::test]
async fn channels() {
    let h = Harness::new().await;
    h.call("releases_channels", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{A}/channels"));
    h.call("releases_channels", json!({"app": "demo", "channel_id": 2, "members": true})).await;
    assert_eq!(h.last().path, format!("{A}/channels/2/users"));
    h.call("releases_save_channel", json!({"app": "demo", "name": "内测", "code": "beta", "self_join": true})).await;
    assert_eq!(
        h.last().body(),
        json!({"name": "内测", "code": "beta", "description": "", "self_join": true, "status": true})
    );
    h.call("releases_channel_members", json!({"app": "demo", "channel_id": 2, "user_ids": [1], "action": "remove"}))
        .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("DELETE", json!({"user_ids": [1]})));
    h.call("releases_delete_channel", json!({"app": "demo", "channel_id": 2})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{A}/channels/2")));
}

#[tokio::test]
async fn versions() {
    let h = Harness::new().await;
    h.call("releases_versions", json!({"app": "demo", "stats": true})).await;
    assert_eq!(h.last().path, format!("{A}/versions/stats"));
    h.call("releases_versions", json!({"app": "demo", "channel_id": 2})).await;
    assert_eq!(h.last().query, query(&[("channel_id", "2"), ("page", "1"), ("limit", "20")]));
    h.call(
        "releases_save_version",
        json!({"app": "demo", "version": "1.0", "version_code": 1, "platform": "android", "force_update": true}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"appid": 42, "version": "1.0", "version_code": 1, "platform": "android", "force_update": true})
    );
    h.call("releases_version_control", json!({"app": "demo", "version_id": 4, "action": "revoke"})).await;
    assert_eq!(h.last().path, format!("{A}/versions/4/revoke"));
}

const NDJSON: &str = "application/x-ndjson; charset=utf-8";

fn inspect_stream(result: serde_json::Value) -> String {
    format!(
        "{}\n{}\n",
        json!({"type": "progress", "received": 1024, "total": 4096}),
        json!({"type": "result", "data": result})
    )
}

#[tokio::test]
async fn inspect_asset_reads_event_stream() {
    let h = Harness::new().await;
    let result = json!({"url": "https://dl.example.com/d/app.apk", "fileName": "app.apk", "fileSize": 4096,
                        "sha256": "ab".repeat(32), "abi": "arm64-v8a", "mismatches": [],
                        "info": {"packageName": "com.example", "versionCode": 42}});
    h.reply_raw("POST", &format!("{A}/releases/assets/inspect"), NDJSON, &inspect_stream(result.clone()));
    let data = h
        .call(
            "releases_inspect_asset",
            json!({"app": "demo", "url": " https://dl.example.com/d/app.apk ", "file_size": 4096}),
        )
        .await;
    assert_eq!(data, result);
    let req = h.last();
    assert_eq!(req.body(), json!({"url": "https://dl.example.com/d/app.apk", "fileSize": 4096}));
    assert!(req.headers["accept"].contains("application/x-ndjson"));

    h.reply_raw(
        "POST",
        &format!("{A}/releases/assets/inspect"),
        NDJSON,
        &format!("{}\n", json!({"type": "error", "code": 50284, "message": "下载地址返回 HTTP 404"})),
    );
    let error =
        h.call_error("releases_inspect_asset", json!({"app": "demo", "url": "https://dl.example.com/x.apk"})).await;
    assert!(error.contains("50284") && error.contains("HTTP 404"), "{error}");

    // 开始下载前的参数错误是普通信封
    h.reply_error("POST", &format!("{A}/releases/assets/inspect"), 400, 40045, "下载地址应为 http 或 https 链接");
    let error = h.call_error("releases_inspect_asset", json!({"app": "demo", "url": "ftp://x"})).await;
    assert!(error.contains("40045"), "{error}");
}

#[tokio::test]
async fn save_fills_external_assets() {
    let h = Harness::new().await;
    let sha = "cd".repeat(32);
    h.reply_raw(
        "POST",
        &format!("{A}/releases/assets/inspect"),
        NDJSON,
        &inspect_stream(json!({"url": "https://dl.example.com/d/app.apk", "fileSize": 4096, "sha256": sha, "abi": "arm64-v8a", "mismatches": []})),
    );
    let complete =
        json!({"url": "https://cdn.example.com/b.apk", "abi": "x86_64", "fileSize": 10, "sha256": "ef".repeat(32)});
    let stored = json!({"url": "storage://3/apps/1/a.apk", "abi": "universal"});
    h.call(
        "releases_save",
        json!({"app": "demo", "version": "1.4.2", "version_code": 42, "platform": "android",
               "assets": [{"url": "https://dl.example.com/d/app.apk"}, complete, stored]}),
    )
    .await;
    assert_eq!(h.count("POST", &format!("{A}/releases/assets/inspect")), 1);
    let saved = h.find("POST", &format!("{A}/releases")).body();
    assert_eq!(
        saved["assets"],
        json!([{"url": "https://dl.example.com/d/app.apk", "fileSize": 4096, "sha256": sha, "abi": "arm64-v8a"}, complete, stored])
    );

    let h = Harness::new().await;
    h.call(
        "releases_save",
        json!({"app": "demo", "version": "1.4.2", "version_code": 42, "platform": "android", "inspect_assets": false,
               "assets": [{"url": "https://dl.example.com/d/app.apk", "abi": "universal"}]}),
    )
    .await;
    assert_eq!(h.count("POST", &format!("{A}/releases/assets/inspect")), 0);
}

#[tokio::test]
async fn upload_to_chosen_storage() {
    let h = Harness::new().await;
    h.call("releases_storage_targets", json!({"app": "demo"})).await;
    h.find("GET", &format!("{A}/releases/storage-targets"));

    let presign = format!("{A}/releases/assets/presign");
    h.reply("POST", &presign, json!({"mode": "direct", "url": "https://s3.example.com/x", "token": "tk"}));
    let ticket = h
        .call(
            "releases_prepare_upload",
            json!({"app": "demo", "file_name": "a.apk", "file_size": 10, "storage": "备用"}),
        )
        .await;
    assert!(ticket.get("server_upload").is_none());
    assert_eq!(h.last().body(), json!({"fileName": "a.apk", "fileSize": 10, "configName": "备用"}));

    h.reply("POST", &presign, json!({"mode": "server"}));
    let ticket = h
        .call(
            "releases_prepare_upload",
            json!({"app": "demo", "file_name": "a.apk", "file_size": 10, "storage": "移动云盘"}),
        )
        .await;
    assert_eq!(ticket["server_upload"]["path"], format!("{A}/releases/assets"));
    assert_eq!(ticket["server_upload"]["form"]["config_name"], "移动云盘");

    h.call("releases_complete_upload", json!({"app": "demo", "token": "tk", "sha256": "ab"})).await;
    let req = h.find("POST", &format!("{A}/releases/assets/complete"));
    assert_eq!(req.body(), json!({"token": "tk", "sha256": "ab"}));
}

#[tokio::test]
async fn rollout_plan_and_lifecycle() {
    let h = Harness::new().await;
    let stages = json!([{"bps": 100, "holdMinutes": 60}, {"bps": 10000, "holdMinutes": 0}]);
    h.call("releases_set_rollout_plan", json!({"app": "demo", "release_id": 3, "stages": stages})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{A}/releases/3/rollout-plan"), json!({"enabled": true, "stages": stages}))
    );
    h.call("releases_checklist", json!({"app": "demo", "release_id": 3})).await;
    h.find("GET", &format!("{A}/releases/3/checklist"));
    h.call("releases_history", json!({"app": "demo"})).await;
    assert_eq!(h.find("GET", &format!("{A}/releases/history")).query, query(&[("limit", "30")]));
    h.call("releases_history", json!({"app": "demo", "release_id": 3, "cursor": 9, "limit": 5})).await;
    assert_eq!(h.find("GET", &format!("{A}/releases/3/history")).query, query(&[("cursor", "9"), ("limit", "5")]));
    h.call("releases_duplicate", json!({"app": "demo", "release_id": 3, "version_code": 201})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{A}/releases/3/duplicate"), json!({"versionCode": 201})));
    h.call("releases_bulk", json!({"app": "demo", "release_ids": [3, 4], "action": "pause", "reason": "闪退"})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{A}/releases/bulk"), json!({"ids": [3, 4], "action": "pause", "reason": "闪退"}))
    );
}

#[tokio::test]
async fn audiences_and_clients() {
    let h = Harness::new().await;
    h.call("releases_rule_catalog", json!({"app": "demo"})).await;
    h.find("GET", &format!("{A}/releases/catalog"));
    h.call("releases_audiences", json!({"app": "demo"})).await;
    h.find("GET", &format!("{A}/releases/audiences"));
    let rule = json!({"match": "any", "conditions": [{"field": "vip", "op": "is", "values": ["true"]}]});
    h.call("releases_save_audience", json!({"app": "demo", "name": "会员", "rule": rule})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{A}/releases/audiences"), json!({"name": "会员", "description": "", "rule": rule}))
    );
    h.call("releases_save_audience", json!({"app": "demo", "name": "会员", "rule": rule, "audience_id": 2})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("PUT", format!("{A}/releases/audiences/2")));
    h.call("releases_delete_audience", json!({"app": "demo", "audience_id": 2})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("DELETE", format!("{A}/releases/audiences/2")));
    h.call(
        "releases_estimate_audience",
        json!({"app": "demo", "platform": "android", "version_code": 200, "targeting": {"audienceIds": [2]}}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (
            format!("{A}/releases/audience-estimate"),
            json!({"platform": "android", "versionCode": 200, "visibility": "public",
                   "targeting": {"audienceIds": [2]}, "rolloutBps": 10000, "days": 30})
        )
    );
    h.call("releases_client_stats", json!({"app": "demo", "platform": "ios", "days": 7})).await;
    assert_eq!(
        h.find("GET", &format!("{A}/releases/clients/stats")).query,
        query(&[("platform", "ios"), ("days", "7")])
    );
}
