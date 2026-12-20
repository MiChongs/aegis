//! users 模块：每个工具发出的请求（方法、路径、查询串、请求体）与前置校验。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use common::Harness;
use serde_json::{Value, json};

const A: &str = "/api/admin/apps/demo";
const U: &str = "/api/admin/apps/demo/users/7";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

/// (工具, 参数, 方法, 路径, 查询串, 请求体)
type Case = (&'static str, Value, &'static str, String, BTreeMap<String, String>, Option<Value>);

fn cases() -> Vec<Case> {
    vec![
        (
            "users_search",
            json!({"app": "demo", "keyword": "bob", "enabled": false, "ids": [1, 2], "sort": "integral", "order": "asc", "register_ip": "1.2.3.4", "markcode": "m1", "created_to": "2026-10-01"}),
            "GET",
            format!("{A}/users"),
            query(&[
                ("keyword", "bob"),
                ("enabled", "false"),
                ("ids", "1,2"),
                ("sort", "integral"),
                ("order", "asc"),
                ("registerIp", "1.2.3.4"),
                ("markcode", "m1"),
                ("createdTo", "2026-10-01"),
                ("page", "1"),
                ("limit", "20"),
            ]),
            None,
        ),
        ("users_get", json!({"app": "demo", "user_id": 7}), "GET", U.into(), query(&[]), None),
        (
            "users_devices",
            json!({"app": "demo", "user_id": 7, "ids": ["a", "b"]}),
            "GET",
            format!("{A}/users/devices"),
            query(&[("userId", "7"), ("ids", "a,b"), ("limit", "30")]),
            None,
        ),
        (
            "users_update_profile",
            json!({"app": "demo", "user_id": 7, "nickname": "N", "email": "", "clear_birthday": true}),
            "PUT",
            format!("{U}/profile"),
            query(&[]),
            Some(json!({"nickname": "N", "email": "", "clearBirthday": true})),
        ),
        (
            "users_set_status",
            json!({"app": "demo", "user_id": 7, "enabled": false, "disabled_reason": "spam", "disabled_end_time": "2026-11-01T00:00:00Z"}),
            "PUT",
            format!("{U}/status"),
            query(&[]),
            Some(json!({"enabled": false, "disabledReason": "spam", "disabledEndTime": "2026-11-01T00:00:00Z"})),
        ),
        (
            "users_set_status_batch",
            json!({"app": "demo", "user_ids": [1, 2], "enabled": true, "clear_disabled_end_time": true}),
            "PUT",
            format!("{A}/users/status/batch"),
            query(&[]),
            Some(json!({"userIds": [1, 2], "enabled": true, "clearDisabledEndTime": true})),
        ),
        ("users_delete", json!({"app": "demo", "user_id": 7}), "DELETE", U.into(), query(&[]), None),
        (
            "users_reset_password",
            json!({"app": "demo", "user_id": 7, "new_password": "Secret#1"}),
            "POST",
            format!("{U}/reset-password"),
            query(&[]),
            Some(json!({"newPassword": "Secret#1"})),
        ),
        (
            "users_remove_avatar",
            json!({"app": "demo", "user_id": 7}),
            "DELETE",
            format!("{U}/avatar"),
            query(&[]),
            None,
        ),
        ("users_sessions", json!({"app": "demo", "user_id": 7}), "GET", format!("{U}/sessions"), query(&[]), None),
        (
            "users_bans",
            json!({"app": "demo", "user_id": 7, "status": "revoked"}),
            "GET",
            format!("{U}/bans"),
            query(&[("status", "revoked"), ("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_bans",
            json!({"app": "demo", "user_id": 7, "active_only": true}),
            "GET",
            format!("{U}/bans/active"),
            query(&[]),
            None,
        ),
        (
            "users_ban",
            json!({"app": "demo", "user_id": 7, "reason": "外挂", "ban_type": "temporary", "ban_scope": "login", "end_at": "2026-12-01T00:00:00Z", "evidence": {"k": 1}}),
            "POST",
            format!("{U}/bans"),
            query(&[]),
            Some(
                json!({"reason": "外挂", "banType": "temporary", "banScope": "login", "endAt": "2026-12-01T00:00:00Z", "evidence": {"k": 1}}),
            ),
        ),
        (
            "users_ban_batch",
            json!({"app": "demo", "user_ids": [3, 4], "reason": "刷单"}),
            "POST",
            format!("{A}/users/bans/batch"),
            query(&[]),
            Some(json!({"userIds": [3, 4], "reason": "刷单"})),
        ),
        (
            "users_unban",
            json!({"app": "demo", "user_id": 7, "ban_id": 9, "reason": "误封"}),
            "POST",
            format!("{U}/bans/9/revoke"),
            query(&[]),
            Some(json!({"reason": "误封"})),
        ),
        (
            "users_oauth2_grants",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            format!("{U}/oauth2-grants"),
            query(&[]),
            None,
        ),
        (
            "users_revoke_oauth2_grants",
            json!({"app": "demo", "user_id": 7, "client_id": "c1"}),
            "DELETE",
            format!("{U}/oauth2-grants"),
            query(&[("clientId", "c1")]),
            None,
        ),
        (
            "users_login_baseline",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            format!("{A}/login-baseline/7"),
            query(&[]),
            None,
        ),
        (
            "users_reset_login_baseline",
            json!({"app": "demo", "user_id": 7}),
            "DELETE",
            format!("{A}/login-baseline/7"),
            query(&[]),
            None,
        ),
        ("users_security", json!({"app": "demo", "user_id": 7}), "GET", format!("{U}/security"), query(&[]), None),
        (
            "users_revoke_security_factor",
            json!({"app": "demo", "user_id": 7, "factor": "totp", "reason": "用户丢失手机", "revoke_sessions": true, "force": true}),
            "POST",
            format!("{U}/security/totp/disable"),
            query(&[]),
            Some(json!({"reason": "用户丢失手机", "revokeSessions": true})),
        ),
        (
            "users_revoke_security_factor",
            json!({"app": "demo", "user_id": 7, "factor": "recovery_codes", "notify": false}),
            "POST",
            format!("{U}/security/recovery-codes/revoke"),
            query(&[]),
            Some(json!({"notify": false})),
        ),
        (
            "users_revoke_security_factor",
            json!({"app": "demo", "user_id": 7, "factor": "passkey", "passkey_id": 12}),
            "POST",
            format!("{U}/security/passkeys/12/revoke"),
            query(&[]),
            Some(json!({})),
        ),
        (
            "users_revoke_security_factor",
            json!({"app": "demo", "user_id": 7, "factor": "oauth_binding", "provider": "wechat", "force": true}),
            "POST",
            format!("{U}/security/oauth-bindings/wechat/revoke"),
            query(&[]),
            Some(json!({"force": true})),
        ),
        (
            "users_reset_security",
            json!({"app": "demo", "user_id": 7, "factors": ["totp", "passkeys", "oauth_bindings"], "force": true, "reason": "设备全部丢失", "revoke_sessions": true}),
            "POST",
            format!("{U}/security/reset"),
            query(&[]),
            Some(
                json!({"factors": ["totp", "passkeys", "oauth_bindings"], "force": true, "reason": "设备全部丢失", "revokeSessions": true}),
            ),
        ),
        (
            "users_deletion_settings",
            json!({"app": "demo"}),
            "GET",
            format!("{A}/account-deletion/settings"),
            query(&[]),
            None,
        ),
        (
            "users_deletion_stats",
            json!({"app": "demo", "days": 14, "tz": "Asia/Shanghai"}),
            "GET",
            format!("{A}/account-deletion/stats"),
            query(&[("days", "14"), ("tz", "Asia/Shanghai")]),
            None,
        ),
        (
            "users_deletion_requests",
            json!({"app": "demo", "status": "scheduled", "source": "admin", "from_time": "2026-10-01T00:00:00Z"}),
            "GET",
            format!("{A}/account-deletion/requests"),
            query(&[
                ("status", "scheduled"),
                ("source", "admin"),
                ("from", "2026-10-01T00:00:00Z"),
                ("page", "1"),
                ("limit", "20"),
            ]),
            None,
        ),
        (
            "users_deletion_requests",
            json!({"app": "demo", "request_id": 5}),
            "GET",
            format!("{A}/account-deletion/requests/5"),
            query(&[]),
            None,
        ),
        (
            "users_decide_deletion",
            json!({"app": "demo", "request_id": 5, "action": "approve", "note": "ok"}),
            "POST",
            format!("{A}/account-deletion/requests/5/approve"),
            query(&[]),
            Some(json!({"note": "ok"})),
        ),
        (
            "users_decide_deletion",
            json!({"app": "demo", "request_id": 5, "action": "reject", "note": "资料不全"}),
            "POST",
            format!("{A}/account-deletion/requests/5/reject"),
            query(&[]),
            Some(json!({"note": "资料不全"})),
        ),
        (
            "users_decide_deletion",
            json!({"app": "demo", "request_id": 5, "action": "cancel", "notify": false}),
            "POST",
            format!("{A}/account-deletion/requests/5/cancel"),
            query(&[]),
            Some(json!({"note": "", "notify": false})),
        ),
        (
            "users_execute_deletion",
            json!({"app": "demo", "request_id": 5, "confirm": "bob"}),
            "POST",
            format!("{A}/account-deletion/requests/5/execute"),
            query(&[]),
            Some(json!({"confirm": "bob"})),
        ),
        (
            "users_reschedule_deletion",
            json!({"app": "demo", "request_id": 5, "scheduled_at": "2026-11-11T00:00:00Z", "notify": false}),
            "POST",
            format!("{A}/account-deletion/requests/5/reschedule"),
            query(&[]),
            Some(json!({"scheduledAt": "2026-11-11T00:00:00Z", "notify": false})),
        ),
        (
            "users_user_deletion",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            format!("{U}/account-deletion"),
            query(&[]),
            None,
        ),
        (
            "users_create_deletion",
            json!({"app": "demo", "user_id": 7, "mode": "cooling", "reason_code": "privacy", "cooling_days": 7}),
            "POST",
            format!("{U}/account-deletion"),
            query(&[]),
            Some(json!({"mode": "cooling", "reasonCode": "privacy", "coolingDays": 7})),
        ),
        (
            "users_create_deletion",
            json!({"app": "demo", "user_id": 7, "mode": "immediate", "reason": "本人要求", "confirm": "bob", "notify": false}),
            "POST",
            format!("{U}/account-deletion"),
            query(&[]),
            Some(json!({"mode": "immediate", "reason": "本人要求", "confirm": "bob", "notify": false})),
        ),
        (
            "users_deletion_tombstones",
            json!({"app": "demo", "keyword": "b"}),
            "GET",
            format!("{A}/account-deletion/tombstones"),
            query(&[("keyword", "b"), ("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_release_tombstone",
            json!({"app": "demo", "tombstone_id": 3}),
            "DELETE",
            format!("{A}/account-deletion/tombstones/3"),
            query(&[]),
            None,
        ),
        (
            "users_device_limit_overview",
            json!({"app": "demo", "days": 7, "tz": "UTC"}),
            "GET",
            format!("{A}/device-limit"),
            query(&[("days", "7"), ("tz", "UTC")]),
            None,
        ),
        (
            "users_simulate_device_limit",
            json!({"app": "demo", "platform": "android", "user_id": 7, "can_ask": true}),
            "POST",
            format!("{A}/device-limit/simulate"),
            query(&[]),
            Some(json!({"userId": 7, "platform": "android", "known": false, "newDevicesInWindow": 0, "canAsk": true})),
        ),
        (
            "users_device_limit_events",
            json!({"app": "demo", "action": "kicked", "dimension": "class", "to_time": "2026-10-28T00:00:00Z"}),
            "GET",
            format!("{A}/device-limit/events"),
            query(&[
                ("action", "kicked"),
                ("dimension", "class"),
                ("to", "2026-10-28T00:00:00Z"),
                ("page", "1"),
                ("limit", "20"),
            ]),
            None,
        ),
        (
            "users_device_limit_overrides",
            json!({"app": "demo"}),
            "GET",
            format!("{A}/device-limit/overrides"),
            query(&[("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_set_device_limit_override",
            json!({"app": "demo", "user_id": 7, "max_devices": 5, "class_limits": {"mobile": 2}, "expires_at": "2027-01-01T00:00:00Z"}),
            "PUT",
            format!("{A}/device-limit/overrides/7"),
            query(&[]),
            Some(
                json!({"exempt": false, "maxDevices": 5, "note": "", "classLimits": {"mobile": 2}, "expiresAt": "2027-01-01T00:00:00Z"}),
            ),
        ),
        (
            "users_delete_device_limit_override",
            json!({"app": "demo", "user_id": 7}),
            "DELETE",
            format!("{A}/device-limit/overrides/7"),
            query(&[]),
            None,
        ),
        (
            "users_device_limit_user",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            format!("{A}/device-limit/users/7"),
            query(&[]),
            None,
        ),
        (
            "users_remove_devices",
            json!({"app": "demo", "user_id": 7, "device_keys": ["k1", "k2"]}),
            "POST",
            format!("{A}/device-limit/users/7/remove"),
            query(&[]),
            Some(json!({"deviceKeys": ["k1", "k2"]})),
        ),
        (
            "users_enforce_device_limit",
            json!({"app": "demo", "user_id": 7}),
            "POST",
            format!("{A}/device-limit/users/7/enforce"),
            query(&[]),
            None,
        ),
        (
            "users_reset_device_ledger",
            json!({"app": "demo", "user_id": 7, "key": "ua:abc"}),
            "DELETE",
            format!("{A}/device-limit/users/7/ledger"),
            query(&[("key", "ua:abc")]),
            None,
        ),
        (
            "users_cloud_users",
            json!({"app": "demo", "sort": "items", "frozen": true}),
            "GET",
            format!("{A}/cloud-storage/users"),
            query(&[("sort", "items"), ("frozen", "true"), ("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_cloud_users",
            json!({"app": "demo", "sort": "usage", "frozen": false}),
            "GET",
            format!("{A}/cloud-storage/users"),
            query(&[("frozen", "false"), ("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_cloud_storage",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            format!("{U}/cloud-storage"),
            query(&[]),
            None,
        ),
        (
            "users_save_cloud_storage",
            json!({"app": "demo", "user_id": 7, "frozen": true, "frozen_reason": "滥用"}),
            "PUT",
            format!("{U}/cloud-storage"),
            query(&[]),
            Some(json!({"quotaBytes": null, "frozen": true, "frozenReason": "滥用", "note": ""})),
        ),
        (
            "users_purge_cloud_storage",
            json!({"app": "demo", "user_id": 7}),
            "DELETE",
            format!("{U}/cloud-storage"),
            query(&[]),
            None,
        ),
        (
            "users_cloud_items",
            json!({"app": "demo", "user_id": 7, "namespace": "notes", "status": "deleted"}),
            "GET",
            format!("{U}/cloud-storage/items"),
            query(&[("namespace", "notes"), ("status", "deleted"), ("page", "1"), ("limit", "20")]),
            None,
        ),
        (
            "users_cloud_items",
            json!({"app": "demo", "user_id": 7, "item_id": 11, "revision": 3}),
            "GET",
            format!("{U}/cloud-storage/items/11"),
            query(&[("revision", "3")]),
            None,
        ),
        (
            "users_cloud_items",
            json!({"app": "demo", "user_id": 7, "item_id": 11, "revisions": true}),
            "GET",
            format!("{U}/cloud-storage/items/11/revisions"),
            query(&[]),
            None,
        ),
        (
            "users_cloud_item_link",
            json!({"app": "demo", "user_id": 7, "item_id": 11, "download": true}),
            "POST",
            format!("{U}/cloud-storage/items/11/link"),
            query(&[]),
            Some(json!({"download": true})),
        ),
        (
            "users_delete_cloud_item",
            json!({"app": "demo", "user_id": 7, "item_id": 11}),
            "DELETE",
            format!("{U}/cloud-storage/items/11"),
            query(&[]),
            None,
        ),
        (
            "users_delete_cloud_item",
            json!({"app": "demo", "user_id": 7, "item_id": 11, "permanent": true}),
            "DELETE",
            format!("{U}/cloud-storage/items/11"),
            query(&[("permanent", "true")]),
            None,
        ),
        (
            "users_restore_cloud_item",
            json!({"app": "demo", "user_id": 7, "item_id": 11}),
            "POST",
            format!("{U}/cloud-storage/items/11/restore"),
            query(&[]),
            None,
        ),
        (
            "users_rollback_cloud_item",
            json!({"app": "demo", "user_id": 7, "item_id": 11, "revision": 2}),
            "POST",
            format!("{U}/cloud-storage/items/11/rollback"),
            query(&[]),
            Some(json!({"revision": 2})),
        ),
    ]
}

#[tokio::test]
async fn request_shape() {
    for (index, (tool, args, method, path, expected_query, payload)) in cases().into_iter().enumerate() {
        let h = Harness::new().await;
        h.call(tool, args).await;
        let req = h.last();
        let case = format!("{tool}-{index}");
        assert_eq!((req.method.as_str(), req.path.as_str()), (method, path.as_str()), "{case}");
        assert_eq!(req.query, expected_query, "{case}");
        assert_eq!(req.json, payload, "{case}");
    }
}

#[tokio::test]
async fn get_with_includes_collects_extras_and_errors() {
    let h = Harness::new().await;
    h.reply("GET", U, json!({"id": 7, "account": "bob"}));
    h.reply("GET", &format!("{U}/bans/active"), json!({"id": 1}));
    h.reply("GET", &format!("{U}/wallet"), json!({"balance": 10}));
    h.reply("GET", &format!("{A}/login-baseline/7"), json!({"bound": true}));
    h.reply_error("GET", &format!("{U}/cloud-storage"), 400, 50380, "云存储未启用");
    let data = h
        .call("users_get", json!({"app": "demo", "user_id": 7, "include": ["active_ban", "wallet", "login_baseline", "cloud_storage"]}))
        .await;
    assert_eq!(data["user"]["account"], "bob");
    assert_eq!(data["active_ban"], json!({"id": 1}));
    assert_eq!(data["wallet"], json!({"balance": 10}));
    assert_eq!(data["login_baseline"], json!({"bound": true}));
    assert!(data["errors"]["cloud_storage"].as_str().unwrap().contains("云存储未启用"));
    let paths: Vec<String> = h.requests().into_iter().map(|r| r.path).collect();
    assert_eq!(
        paths,
        vec![
            U.to_owned(),
            format!("{U}/bans/active"),
            format!("{U}/wallet"),
            format!("{A}/login-baseline/7"),
            format!("{U}/cloud-storage")
        ]
    );
}

#[tokio::test]
async fn get_includes_cover_every_route() {
    let h = Harness::new().await;
    let names = [
        "active_ban",
        "bans",
        "sessions",
        "wallet",
        "oauth2_grants",
        "login_baseline",
        "account_deletion",
        "device_limit",
        "cloud_storage",
        "ad_policy",
    ];
    let data = h.call("users_get", json!({"app": "demo", "user_id": 7, "include": names})).await;
    let keys: BTreeSet<&str> = data.as_object().unwrap().keys().map(String::as_str).collect();
    assert!(names.iter().all(|name| keys.contains(name)), "{keys:?}");
    let paths: BTreeSet<String> = h.requests().into_iter().map(|r| r.path).collect();
    for path in [
        format!("{U}/ad-policy"),
        format!("{U}/account-deletion"),
        format!("{A}/device-limit/users/7"),
        format!("{U}/oauth2-grants"),
    ] {
        assert!(paths.contains(&path), "{path}");
    }
}

#[tokio::test]
async fn revoke_sessions_routes() {
    let h = Harness::new().await;
    h.call("users_revoke_sessions", json!({"app": "demo", "user_id": 7, "token_hashes": ["h1"]})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{U}/sessions/h1")));
    h.call("users_revoke_sessions", json!({"app": "demo", "user_id": 7, "token_hashes": ["h1", "h2"]})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{U}/sessions/revoke-batch"), json!({"tokenHashes": ["h1", "h2"]}))
    );
    h.call("users_revoke_sessions", json!({"app": "demo", "user_id": 7, "all_sessions": true})).await;
    assert_eq!((h.last().method, h.last().path), ("POST".to_owned(), format!("{U}/revoke-sessions")));
    let count = h.requests().len();
    assert!(
        h.call_error(
            "users_revoke_sessions",
            json!({"app": "demo", "user_id": 7, "token_hashes": ["h"], "all_sessions": true})
        )
        .await
        .contains("二选一")
    );
    assert!(h.call_error("users_revoke_sessions", json!({"app": "demo", "user_id": 7})).await.contains("token_hashes"));
    assert_eq!(h.requests().len(), count);
}

#[tokio::test]
async fn deletion_settings_with_catalog() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{A}/account-deletion/settings"), json!({"enabled": true}));
    h.reply("GET", &format!("{A}/account-deletion/catalog"), json!({"limits": {}}));
    let data = h.call("users_deletion_settings", json!({"app": "demo", "catalog": true})).await;
    assert_eq!(data, json!({"settings": {"enabled": true}, "catalog": {"limits": {}}}));
}

#[tokio::test]
async fn save_deletion_settings_merges_config() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{A}/account-deletion/settings"),
        json!({"enabled": false, "config": {"coolingDays": 15, "requireReview": false}}),
    );
    h.call("users_save_deletion_settings", json!({"app": "demo", "config": {"requireReview": true}})).await;
    let req = h.find("PUT", &format!("{A}/account-deletion/settings"));
    assert_eq!(req.body(), json!({"enabled": false, "config": {"coolingDays": 15, "requireReview": true}}));
    assert!(h.call_error("users_save_deletion_settings", json!({"app": "demo"})).await.contains("没有要修改"));
}

#[tokio::test]
async fn device_limit_overview_with_policy() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{A}/device-limit/policy"), json!({"policy": {"enabled": true}}));
    let data = h.call("users_device_limit_overview", json!({"app": "demo", "policy": true})).await;
    assert_eq!(data["policy"], json!({"policy": {"enabled": true}}));
    assert!(h.find("GET", &format!("{A}/device-limit")).query.is_empty());
}

#[tokio::test]
async fn update_device_limit_policy_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{A}/device-limit/policy"),
        json!({"policy": {
            "enabled": true, "maxDevices": 3, "overflow": "kick_oldest", "newDevice": {"enabled": false, "windowDays": 7, "maxNew": 3},
        }, "configured": true}),
    );
    h.call(
        "users_update_device_limit_policy",
        json!({"app": "demo", "max_devices": 2, "overflow": "ask", "new_device": {"enabled": true}}),
    )
    .await;
    let req = h.find("PUT", &format!("{A}/device-limit/policy"));
    assert_eq!(
        req.body(),
        json!({"enabled": true, "maxDevices": 2, "overflow": "ask", "newDevice": {"enabled": true, "windowDays": 7, "maxNew": 3}})
    );
    assert!(h.call_error("users_update_device_limit_policy", json!({"app": "demo"})).await.contains("没有要修改"));
}

#[tokio::test]
async fn precondition_errors_send_nothing() {
    let h = Harness::new().await;
    let checks = [
        ("users_ban", json!({"app": "demo", "user_id": 7, "reason": "x", "ban_type": "temporary"}), "end_at"),
        ("users_ban_batch", json!({"app": "demo", "user_ids": [1], "reason": "x", "ban_type": "temporary"}), "end_at"),
        ("users_decide_deletion", json!({"app": "demo", "request_id": 1, "action": "reject"}), "note"),
        ("users_create_deletion", json!({"app": "demo", "user_id": 7, "mode": "cooling"}), "reason_code"),
        ("users_create_deletion", json!({"app": "demo", "user_id": 7, "mode": "immediate", "reason": "x"}), "confirm"),
        ("users_update_profile", json!({"app": "demo", "user_id": 7}), "没有要修改"),
        ("users_set_status", json!({"app": "demo", "user_id": 7}), "enabled"),
        ("users_cloud_items", json!({"app": "demo", "user_id": 7, "revisions": true}), "item_id"),
        ("users_revoke_security_factor", json!({"app": "demo", "user_id": 7, "factor": "passkey"}), "passkey_id"),
        ("users_revoke_security_factor", json!({"app": "demo", "user_id": 7, "factor": "oauth_binding"}), "provider"),
        ("users_revoke_security_factor", json!({"app": "demo", "user_id": 7, "factor": "sms"}), "factor"),
        ("users_reset_security", json!({"app": "demo", "user_id": 7, "factors": [" "]}), "factors"),
    ];
    for (tool, args, expected) in checks {
        let text = h.call_error(tool, args).await;
        assert!(text.contains(expected), "{tool}：{text}");
    }
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn backend_error_becomes_tool_error() {
    let h = Harness::new().await;
    h.reply_error("DELETE", U, 400, 40404, "用户不存在");
    let text = h.call_error("users_delete", json!({"app": "demo", "user_id": 7})).await;
    assert!(text.contains("40404") && text.contains("用户不存在"), "{text}");
}
