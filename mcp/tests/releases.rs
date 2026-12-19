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
    let data = h.call("releases_list", json!({"app": "demo", "status": "published", "overview": true})).await;
    let mut keys: Vec<&String> = data.as_object().unwrap().keys().collect();
    keys.sort();
    assert_eq!(keys, vec!["overview", "releases"]);
    assert_eq!(
        h.find("GET", &format!("{A}/releases")).query,
        query(&[("status", "published"), ("page", "1"), ("limit", "20")])
    );
    h.call("releases_get", json!({"app": "demo", "release_id": 3})).await;
    h.find("GET", &format!("{A}/releases/3/stats"));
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
        json!({"version": "2.0.0", "versionCode": 200, "platform": "android", "notesMarkdown": "# 新功能", "notesFormat": "markdown",
               "updateType": "optional", "visibility": "public", "rolloutPct": 100})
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
    h.call_error("releases_control", json!({"app": "demo", "release_id": 3, "action": "rollout"})).await;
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
