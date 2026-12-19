//! 音乐推荐模块。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use aegis_mcp::toolkit::Kind;
use common::Harness;
use serde_json::{Value, json};

const B: &str = "/api/admin/apps/demo/music";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn overview_and_users() {
    let h = Harness::new().await;
    h.call("music_overview", json!({"app": "demo", "days": 30})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/overview"), query(&[("days", "30")])));
    h.call_error("music_overview", json!({"app": "demo", "days": 3})).await;

    h.call("music_user", json!({"app": "demo"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/users"), query(&[("days", "30"), ("page", "1"), ("pageSize", "20")]))
    );
    h.call("music_user", json!({"app": "demo", "limit": 150})).await;
    assert_eq!(h.last().query["pageSize"], "100");
    h.call("music_user", json!({"app": "demo", "user_id": 7, "days": 90})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/users/7"), query(&[("days", "90")])));
    assert!(
        h.call_error("music_user", json!({"app": "demo", "user_id": 7, "days": 14}))
            .await
            .contains("7 / 30 / 90 / 365")
    );

    h.call(
        "music_user",
        json!({"app": "demo", "user_id": 7, "view": "events", "event_type": "play_end", "before": "1763280000000"}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/users/7/events"), query(&[("type", "play_end"), ("before", "1763280000000"), ("limit", "20")]))
    );
    h.call(
        "music_user",
        json!({"app": "demo", "view": "events", "keyword": "晴天", "from_time": "2026-11-16T00:00:00+08:00", "to_time": "2026-11-17"}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.path, format!("{B}/events"));
    assert_eq!(
        req.query,
        query(&[("q", "晴天"), ("from", "1794758400000"), ("to", "1794844800000"), ("page", "1"), ("pageSize", "20")])
    );
    assert!(
        h.call_error("music_user", json!({"app": "demo", "view": "events", "from_time": "昨天"}))
            .await
            .contains("ISO 8601")
    );

    h.call("music_user", json!({"app": "demo", "user_id": 7, "view": "mixes"})).await;
    assert_eq!(h.last().path, format!("{B}/users/7/mixes"));
    h.call("music_user", json!({"app": "demo", "user_id": 7, "view": "report", "period": "month", "offset": 1})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/users/7/report"), query(&[("period", "month"), ("offset", "1")]))
    );
    assert!(h.call_error("music_user", json!({"app": "demo", "view": "report"})).await.contains("user_id"));
}

#[tokio::test]
async fn app_id_works_as_app() {
    let h = Harness::new().await;
    h.call("music_overview", json!({"app": "42"})).await;
    assert_eq!(h.last().path, "/api/admin/apps/42/music/overview");
}

#[tokio::test]
async fn preview() {
    let h = Harness::new().await;
    h.call("music_preview", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/users/7/recommendations"), query(&[("scene", "home"), ("limit", "20")]))
    );
    h.call(
        "music_preview",
        json!({"app": "demo", "user_id": 7, "scene": "similar", "source": "wy", "song_id": "186016", "artist": "忽略"}),
    )
    .await;
    assert_eq!(h.last().query, query(&[("scene", "similar"), ("limit", "20"), ("source", "wy"), ("songId", "186016")]));
    h.call(
        "music_preview",
        json!({"app": "demo", "user_id": 7, "scene": "autoplay", "seeds": ["wy:1", "tx:2"], "limit": 10}),
    )
    .await;
    assert_eq!(h.last().query, query(&[("scene", "autoplay"), ("limit", "10"), ("seeds", "wy:1,tx:2")]));
    h.call("music_preview", json!({"app": "demo", "user_id": 7, "scene": "mix", "mix_id": "m1"})).await;
    assert_eq!(h.last().query["mixId"], "m1");
    h.call("music_preview", json!({"app": "demo", "user_id": 7, "scene": "artist", "artist": "周杰伦"})).await;
    assert_eq!(h.last().query["artist"], "周杰伦");
    h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "similar", "source": "wy"})).await;
    h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "autoplay"})).await;
    assert!(
        h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "autoplay", "seeds": ["wy186016"]}))
            .await
            .contains("wy186016")
    );
    h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "mix"})).await;
    h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "artist"})).await;
    h.call_error("music_preview", json!({"app": "demo", "user_id": 7, "scene": "nope"})).await;
}

#[tokio::test]
async fn forget_user() {
    let h = Harness::new().await;
    h.call("music_forget_user", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!((h.last().method, h.last().path), ("POST".to_owned(), format!("{B}/users/7/forget")));
}

#[tokio::test]
async fn tracks_artists_search() {
    let h = Harness::new().await;
    h.call("music_tracks", json!({"app": "demo", "keyword": "晴天", "sort": "skip"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{B}/tracks"),
            query(&[("days", "7"), ("q", "晴天"), ("sort", "skip"), ("page", "1"), ("pageSize", "20")])
        )
    );
    h.call("music_track", json!({"app": "demo", "work_key": "a1b2c3d4e5f60718"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/tracks/a1b2c3d4e5f60718"), query(&[("days", "30")])));
    h.call("music_artists", json!({"app": "demo", "keyword": "周"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/artists"), query(&[("days", "30"), ("q", "周"), ("page", "1"), ("pageSize", "20")]))
    );
    h.call("music_artists", json!({"app": "demo", "name": "周杰伦", "days": 90})).await;
    // 路径参数按 URL 编码发出，模拟后端记录的是编码后的原始路径
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/artists/%E5%91%A8%E6%9D%B0%E4%BC%A6"), query(&[("days", "90")]))
    );
    h.call("music_search_stats", json!({"app": "demo", "limit": 10})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/search"), query(&[("days", "7"), ("limit", "10")])));
}

#[tokio::test]
async fn models() {
    let h = Harness::new().await;
    h.call("music_models", json!({"app": "demo"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/models"), query(&[("page", "1"), ("pageSize", "20")])));
    h.call("music_models", json!({"app": "demo", "run_id": 12})).await;
    assert_eq!(h.last().path, format!("{B}/models/12"));
    h.call("music_train", json!({"app": "demo", "note": "调参后"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{B}/models/train"), json!({"note": "调参后"}))
    );
    h.call("music_train", json!({"app": "demo"})).await;
    assert_eq!(h.last().body(), json!({}));
    h.call("music_publish", json!({"app": "demo", "run_id": 12})).await;
    assert_eq!((h.last().method, h.last().path), ("POST".to_owned(), format!("{B}/models/12/publish")));
    h.reply_error("POST", &format!("{B}/models/11/publish"), 409, 40900, "只能发布训练成功且模型文件仍保留的版本");
    assert!(h.call_error("music_publish", json!({"app": "demo", "run_id": 11})).await.contains("40900"));
}

fn config() -> Value {
    json!({
        "enabled": true, "collectEnabled": true, "windowDays": 180, "halfLifeDays": 45, "minItemUsers": 2,
        "weights": {"complete": 1.0, "skip": -0.6, "playlistAdd": 2.0},
        "als": {"factors": 48, "iterations": 12, "regularization": 0.05, "alpha": 20},
        "itemcf": {"neighbors": 50, "sessionBoost": 0.3},
        "blend": {"als": 1.0, "itemcf": 0.8, "artist": 0.5, "trending": 0.3, "explore": 0.1},
        "artistCap": 2, "recentExcludeDays": 2, "exploreRatio": 0.1, "schedule": "0 4 * * *", "autoPublish": true, "minLift": 1.0,
        "ranker": {"enabled": true, "minSamples": 2000, "l2": 0.001, "epochs": 8},
        "updatedAt": 1763280000000_i64, "updatedBy": "root",
    })
}

#[tokio::test]
async fn config_merge() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{B}/config"), config());
    h.call("music_config", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/config"));
    h.call(
        "music_update_config",
        json!({
            "app": "demo", "window_days": 90, "schedule": "", "fold_in": false,
            "weights": {"skip": -1, "seek_back": -0.2}, "als": {"factors": 64}, "ranker": {"min_samples": 5000}, "mixes": {"max": 0},
        }),
    )
    .await;
    let req = h.find("PUT", &format!("{B}/config"));
    let mut expected = config();
    let map = expected.as_object_mut().unwrap();
    map.remove("updatedAt");
    map.remove("updatedBy");
    for (key, value) in [
        ("windowDays", json!(90)),
        ("schedule", json!("")),
        ("foldIn", json!(false)),
        ("weights", json!({"complete": 1.0, "skip": -1.0, "playlistAdd": 2.0, "seekBack": -0.2})),
        ("als", json!({"factors": 64, "iterations": 12, "regularization": 0.05, "alpha": 20})),
        ("ranker", json!({"enabled": true, "minSamples": 5000, "l2": 0.001, "epochs": 8})),
        ("mixes", json!({"max": 0})),
    ] {
        map.insert(key.to_owned(), value);
    }
    let body = req.body();
    assert_eq!(body, expected);
    assert!(body["als"]["factors"].is_i64() && body["ranker"]["minSamples"].is_i64());
    assert!(h.call_error("music_update_config", json!({"app": "demo"})).await.contains("没有要修改"));
    h.call_error("music_update_config", json!({"app": "demo", "als": {"factors": 4}})).await;
    h.call_error("music_update_config", json!({"app": "demo", "explore_ratio": 0.9})).await;
}

fn rule() -> Value {
    json!({
        "id": 3, "kind": "boost", "target": {"type": "work", "workKey": "w1", "title": "晴天", "track": null},
        "scenes": ["home"], "weight": 1.5, "position": 0, "startsAt": null, "endsAt": 1764000000000_i64,
        "enabled": true, "note": "推新歌", "createdAt": 1, "updatedAt": 1, "operator": "root", "stats": {"served": 0, "clicks": 0},
    })
}

#[tokio::test]
async fn rules() {
    let h = Harness::new().await;
    h.call("music_rules", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/rules"));

    h.call(
        "music_save_rule",
        json!({"app": "demo", "kind": "pin", "source": "wy", "song_id": "186016", "position": 3,
               "scenes": ["home", "daily"], "starts_at": "2026-11-17T00:00:00+08:00"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{B}/rules")));
    assert_eq!(
        req.body(),
        json!({"kind": "pin", "target": {"type": "work", "source": "wy", "songId": "186016"}, "scenes": ["home", "daily"],
               "weight": 1, "position": 3, "startsAt": 1794844800000_i64, "endsAt": null, "enabled": true, "note": ""})
    );
    h.call("music_save_rule", json!({"app": "demo", "kind": "block", "artist": "某歌手", "scenes": ["home"]})).await;
    let body = h.last().body();
    assert_eq!(body["target"], json!({"type": "artist", "artist": "某歌手"}));
    assert_eq!(body["scenes"], json!([]));
    h.call_error("music_save_rule", json!({"app": "demo", "kind": "boost", "work_key": "w1"})).await;
    h.call_error("music_save_rule", json!({"app": "demo", "kind": "pin", "work_key": "w1"})).await;
    h.call_error("music_save_rule", json!({"app": "demo", "kind": "block"})).await;
    assert!(
        h.call_error("music_save_rule", json!({"app": "demo", "kind": "block", "work_key": "w1", "artist": "x"}))
            .await
            .contains("三选一")
    );
    h.call_error("music_save_rule", json!({"app": "demo", "kind": "boost", "work_key": "w1", "weight": 20})).await;

    h.reply("GET", &format!("{B}/rules"), json!({"items": [rule()]}));
    h.call("music_save_rule", json!({"app": "demo", "rule_id": 3, "weight": 2, "ends_at": ""})).await;
    let req = h.find("PUT", &format!("{B}/rules/3"));
    assert_eq!(
        req.body(),
        json!({"kind": "boost", "target": {"type": "work", "workKey": "w1"}, "scenes": ["home"], "weight": 2.0, "position": 0,
               "startsAt": null, "endsAt": null, "enabled": true, "note": "推新歌"})
    );
    h.reply("GET", &format!("{B}/rules"), json!([rule()]));
    h.call("music_save_rule", json!({"app": "demo", "rule_id": 3, "enabled": false})).await;
    let body = h.last().body();
    assert_eq!(body["enabled"], json!(false));
    assert_eq!(body["endsAt"], json!(1764000000000_i64));
    assert!(
        h.call_error("music_save_rule", json!({"app": "demo", "rule_id": 9, "enabled": false}))
            .await
            .contains("music_rules")
    );

    h.call("music_delete_rule", json!({"app": "demo", "rule_id": 3})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/rules/3")));
}

fn experiment() -> Value {
    json!({
        "id": 5, "name": "精排对比", "description": "", "scenes": ["home"], "status": "draft",
        "variants": [{"key": "A", "name": "对照", "traffic": 50, "overrides": {}},
                     {"key": "B", "name": "精排", "traffic": 50, "overrides": {"ranker": true}}],
    })
}

#[tokio::test]
async fn experiments() {
    let h = Harness::new().await;
    h.call("music_experiments", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/experiments"));
    let variants = json!([
        {"key": "A", "name": "对照", "traffic": 45},
        {"key": "B", "name": "多探索", "traffic": 45, "overrides": {"explore_ratio": 0.3, "fold_in": false, "model_run_id": 12,
                                                              "blend": {"explore": 1.5}}},
    ]);
    h.call(
        "music_save_experiment",
        json!({"app": "demo", "name": "探索", "scenes": ["home", "radio"], "variants": variants}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{B}/experiments")));
    assert_eq!(
        req.body(),
        json!({"name": "探索", "description": "", "scenes": ["home", "radio"], "variants": [
            {"key": "A", "name": "对照", "traffic": 45, "overrides": {}},
            {"key": "B", "name": "多探索", "traffic": 45, "overrides": {"exploreRatio": 0.3, "foldIn": false, "modelRunId": 12, "blend": {"explore": 1.5}}},
        ]})
    );
    h.call_error("music_save_experiment", json!({"app": "demo", "name": "x", "scenes": ["home"]})).await;
    assert!(
        h.call_error(
            "music_save_experiment",
            json!({"app": "demo", "name": "x", "scenes": ["home"], "variants": [
                {"key": "A", "name": "a", "traffic": 60}, {"key": "B", "name": "b", "traffic": 60}]}),
        )
        .await
        .contains("100")
    );
    assert!(
        h.call_error(
            "music_save_experiment",
            json!({"app": "demo", "name": "x", "scenes": ["home"], "variants": [
                {"key": "B", "name": "b", "traffic": 10}, {"key": "C", "name": "c", "traffic": 10}]}),
        )
        .await
        .contains("对照组")
    );
    assert!(
        h.call_error(
            "music_save_experiment",
            json!({"app": "demo", "name": "x", "scenes": ["home"], "variants": [
                {"key": "A", "name": "a", "traffic": 10}, {"key": "A", "name": "b", "traffic": 10}]}),
        )
        .await
        .contains("重复")
    );

    h.reply("GET", &format!("{B}/experiments"), json!({"items": [experiment()]}));
    h.call("music_save_experiment", json!({"app": "demo", "experiment_id": 5, "description": "看精排能否提升点击"}))
        .await;
    let req = h.find("PUT", &format!("{B}/experiments/5"));
    assert_eq!(
        req.body(),
        json!({"name": "精排对比", "description": "看精排能否提升点击", "scenes": ["home"], "variants": experiment()["variants"]})
    );

    for (action, method, path) in [
        ("start", "POST", format!("{B}/experiments/5/start")),
        ("stop", "POST", format!("{B}/experiments/5/stop")),
        ("delete", "DELETE", format!("{B}/experiments/5")),
    ] {
        h.call("music_experiment_action", json!({"app": "demo", "experiment_id": 5, "action": action})).await;
        assert_eq!((h.last().method, h.last().path), (method.to_owned(), path));
    }
    h.call_error("music_experiment_action", json!({"app": "demo", "experiment_id": 5, "action": "pause"})).await;

    h.call("music_experiment_results", json!({"app": "demo", "experiment_id": 5})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/experiments/5/results"), query(&[])));
    h.call("music_experiment_results", json!({"app": "demo", "experiment_id": 5, "days": 14})).await;
    assert_eq!(h.last().query, query(&[("days", "14")]));
}

#[tokio::test]
async fn tags() {
    let h = Harness::new().await;
    let tools = h.list_tools().await;
    let kinds: BTreeMap<String, Kind> = tools
        .iter()
        .filter(|tool| tool.name.starts_with("music_"))
        .map(|tool| (tool.name.to_string(), Kind::of(tool).expect("标明了类别")))
        .collect();
    let names: BTreeSet<&str> = kinds.keys().map(String::as_str).collect();
    let expected: BTreeSet<&str> = [
        "music_overview",
        "music_user",
        "music_preview",
        "music_tracks",
        "music_track",
        "music_artists",
        "music_search_stats",
        "music_models",
        "music_train",
        "music_publish",
        "music_config",
        "music_update_config",
        "music_rules",
        "music_save_rule",
        "music_delete_rule",
        "music_experiments",
        "music_save_experiment",
        "music_experiment_action",
        "music_experiment_results",
        "music_forget_user",
    ]
    .into_iter()
    .collect();
    assert_eq!(names, expected);
    let destructive: BTreeSet<&str> =
        kinds.iter().filter(|(_, kind)| **kind == Kind::Destructive).map(|(name, _)| name.as_str()).collect();
    assert_eq!(
        destructive,
        ["music_forget_user", "music_delete_rule", "music_experiment_action"].into_iter().collect()
    );
    let writes: BTreeSet<&str> =
        kinds.iter().filter(|(_, kind)| !kind.is_read()).map(|(name, _)| name.as_str()).collect();
    let mut expected_writes = destructive.clone();
    expected_writes.extend([
        "music_train",
        "music_publish",
        "music_update_config",
        "music_save_rule",
        "music_save_experiment",
    ]);
    assert_eq!(writes, expected_writes);
}
