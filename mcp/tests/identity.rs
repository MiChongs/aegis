//! 用户主档模块。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use common::Harness;
use serde_json::{Value, json};

const B: &str = "/api/admin/system/user-master";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn keys(value: &Value) -> BTreeSet<String> {
    value.as_object().map(|map| map.keys().cloned().collect()).unwrap_or_default()
}

fn set(names: &[&str]) -> BTreeSet<String> {
    names.iter().map(|name| (*name).to_owned()).collect()
}

#[tokio::test]
async fn search_and_get() {
    let h = Harness::new().await;
    h.call("identity_search", json!({"keyword": "a", "risk_level": "high"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{B}/identities"), query(&[("keyword", "a"), ("riskLevel", "high"), ("page", "1"), ("limit", "20")]))
    );
    let data = h.call("identity_get", json!({"identity_id": 3})).await;
    assert_eq!(keys(&data), set(&["identity", "mappings", "tags"]));
    h.find("GET", &format!("{B}/identities/3/tags"));
}

#[tokio::test]
async fn create_and_update() {
    let h = Harness::new().await;
    h.call_error("identity_create", json!({})).await;
    h.call("identity_create", json!({"email": "a@b.c"})).await;
    assert_eq!(h.last().body(), json!({"displayName": "", "email": "a@b.c", "phone": ""}));
    h.call("identity_update", json!({"identity_id": 3, "status": "disabled", "risk_level": "high", "risk_score": 80}))
        .await;
    assert_eq!(h.find("PUT", &format!("{B}/identities/3/status")).body(), json!({"status": "disabled"}));
    assert_eq!(h.find("PUT", &format!("{B}/identities/3/risk")).body(), json!({"level": "high", "score": 80}));
    h.call_error("identity_update", json!({"identity_id": 3})).await;
}

#[tokio::test]
async fn mapping_sync_merge() {
    let h = Harness::new().await;
    h.call("identity_link_account", json!({"identity_id": 3, "app": "demo", "user_id": 9})).await;
    assert_eq!(h.find("POST", &format!("{B}/mappings")).body(), json!({"identityId": 3, "appId": 42, "userId": 9}));
    h.call("identity_unlink_account", json!({"mapping_id": 5})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/mappings/5")));
    h.call("identity_sync", json!({"app": "7"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{B}/sync/batch"), json!({"appId": 7})));
    h.call("identity_sync", json!({"app": "7", "user_id": 2})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{B}/sync"), json!({"appId": 7, "userId": 2})));
    h.call_error("identity_merge", json!({"primary_id": 1, "merged_id": 1})).await;
    h.call("identity_merge", json!({"primary_id": 1, "merged_id": 2})).await;
    assert_eq!(h.last().body(), json!({"primaryId": 1, "mergedId": 2}));
    h.call("identity_merges", json!({})).await;
    assert_eq!(h.last().path, format!("{B}/merges"));
}

#[tokio::test]
async fn tags_and_segments() {
    let h = Harness::new().await;
    h.call("identity_tags", json!({})).await;
    h.call("identity_manage_tag", json!({"action": "create", "name": "高价值"})).await;
    assert_eq!(h.last().body(), json!({"name": "高价值", "color": "", "description": ""}));
    h.call("identity_manage_tag", json!({"action": "assign", "tag_id": 2, "identity_id": 3})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{B}/tags/assign"), json!({"identityId": 3, "tagId": 2})));
    h.call("identity_manage_tag", json!({"action": "delete", "tag_id": 2})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/tags/2")));
    h.call_error("identity_manage_tag", json!({"action": "remove", "tag_id": 2})).await;
    h.call("identity_segments", json!({"segment_id": 4})).await;
    assert_eq!(h.last().path, format!("{B}/segments/4/members"));
    h.call("identity_save_segment", json!({"name": "s", "segment_type": "dynamic", "rules": {"a": 1}})).await;
    assert_eq!(h.last().body(), json!({"name": "s", "description": "", "segmentType": "dynamic", "rules": {"a": 1}}));
    h.call("identity_save_segment", json!({"name": "s", "segment_id": 4})).await;
    assert_eq!((h.last().method, h.last().path), ("PUT".to_owned(), format!("{B}/segments/4")));
    h.call("identity_segment_member", json!({"segment_id": 4, "identity_id": 3, "action": "remove"})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/segments/4/members/3")));
    h.call("identity_delete_segment", json!({"segment_id": 4})).await;
    assert_eq!(h.last().method, "DELETE");
}

#[tokio::test]
async fn lists_appeals_deactivation() {
    let h = Harness::new().await;
    h.call("identity_lists", json!({"list_type": "blacklist"})).await;
    assert_eq!(h.last().query, query(&[("listType", "blacklist"), ("page", "1"), ("limit", "20")]));
    h.call_error("identity_add_list_entry", json!({"list_type": "blacklist", "reason": "r"})).await;
    h.call("identity_add_list_entry", json!({"list_type": "blacklist", "reason": "r", "ip": "1.2.3.4"})).await;
    assert_eq!(h.last().body(), json!({"listType": "blacklist", "reason": "r", "ip": "1.2.3.4"}));
    h.call("identity_remove_list_entry", json!({"entry_id": 8})).await;
    h.call("identity_check_list", json!({"phone": "138"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{B}/lists/check"), json!({"phone": "138"})));
    h.call("identity_appeals", json!({"status": "pending"})).await;
    h.call("identity_appeal", json!({"action": "approved", "appeal_id": 6, "comment": "ok"})).await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()),
        ("PUT".to_owned(), format!("{B}/appeals/6"), json!({"action": "approved", "comment": "ok"}))
    );
    h.call_error("identity_appeal", json!({"action": "create"})).await;
    h.call("identity_deactivations", json!({})).await;
    h.call("identity_deactivate", json!({"identity_id": 3, "reason": "用户申请"})).await;
    assert_eq!(h.last().body(), json!({"identityId": 3, "reason": "用户申请", "coolingDays": 7}));
    h.call("identity_cancel_deactivation", json!({"deactivation_id": 2})).await;
    assert_eq!(h.last().path, format!("{B}/deactivations/2/cancel"));
}

#[tokio::test]
async fn user_settings() {
    let h = Harness::new().await;
    h.call("identity_user_settings", json!({"app": "demo", "user_id": 5})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        ("/api/admin/user-settings/user".to_owned(), query(&[("appid", "42"), ("userId", "5")]))
    );
    h.call("identity_user_settings", json!({"app": "demo", "check_integrity": true})).await;
    assert_eq!(h.last().query, query(&[("appid", "42")]));
    h.call("identity_initialize_settings", json!({"app": "demo", "repair": true})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        ("/api/admin/user-settings/check-integrity".to_owned(), query(&[("appid", "42"), ("autoRepair", "true")]))
    );
    h.call("identity_user_settings", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, "/api/admin/user-settings/stats");
    h.call("identity_initialize_settings", json!({"app": "demo", "batch_size": 100})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        ("/api/admin/user-settings/batch-initialize".to_owned(), json!({"appid": 42, "batchSize": 100}))
    );
    h.call("identity_cleanup_settings", json!({"app": "demo"})).await;
    assert_eq!((h.last().method, h.last().body()), ("DELETE".to_owned(), json!({"AppID": 42, "DryRun": true})));
}
