//! 管理员与权限模块。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use common::Harness;
use serde_json::{Value, json};

const S: &str = "/api/admin/system";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn keys(value: &Value) -> BTreeSet<String> {
    value.as_object().map(|map| map.keys().cloned().collect()).unwrap_or_default()
}

#[tokio::test]
async fn admins_and_access() {
    let h = Harness::new().await;
    h.call("admins_list", json!({"online": true})).await;
    assert_eq!(h.last().path, format!("{S}/admins/online"));
    h.call(
        "admins_create",
        json!({"account": "ops01", "password": "Passw0rd!x", "assignments": [{"roleKey": "app_operator", "appid": 3}]}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"account": "ops01", "password": "Passw0rd!x", "displayName": "", "email": "", "tier": "admin", "isSuperAdmin": false,
               "assignments": [{"roleKey": "app_operator", "appid": 3}]})
    );
    h.call("admins_set_access", json!({"admin_id": 4, "assignments": []})).await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()),
        (
            "PUT".to_owned(),
            format!("{S}/admins/4/access"),
            json!({"assignments": [], "tier": "admin", "isSuperAdmin": false})
        )
    );
    h.call("admins_set_access", json!({"admin_id": 27, "assignments": [], "tier": "super", "app_scope": [10000]}))
        .await;
    assert_eq!(h.last().body(), json!({"assignments": [], "tier": "super", "isSuperAdmin": true, "appScope": [10000]}));
    h.call("admins_set_access", json!({"admin_id": 27, "assignments": [], "tier": "super", "app_scope": []})).await;
    assert_eq!(h.last().body()["appScope"], json!([]));
    h.call("admins_set_status", json!({"admin_id": 4, "status": "disabled"})).await;
    assert_eq!(h.last().body(), json!({"status": "disabled"}));
}

#[tokio::test]
async fn sessions() {
    let h = Harness::new().await;
    h.call("admins_sessions", json!({})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{S}/sessions"), query(&[("page", "1"), ("limit", "50")])));
    h.call("admins_sessions", json!({"admin_id": 4})).await;
    assert_eq!(h.last().path, format!("{S}/admins/4/sessions"));
    h.call("admins_revoke_sessions", json!({"session_id": "abc"})).await;
    assert_eq!(h.last().path, format!("{S}/sessions/abc/revoke"));
    h.call("admins_revoke_sessions", json!({"admin_id": 4})).await;
    assert_eq!(h.last().path, format!("{S}/admins/4/force-logout"));
    h.call_error("admins_revoke_sessions", json!({})).await;
}

#[tokio::test]
async fn roles() {
    let h = Harness::new().await;
    h.call("admins_roles", json!({"view": "matrix"})).await;
    assert_eq!(h.last().path, format!("{S}/roles/matrix"));
    h.call("admins_roles", json!({"impact_of": "ops"})).await;
    assert_eq!(h.last().path, format!("{S}/roles/ops/impact"));
    h.call("admins_save_role", json!({"role_key": "ops", "name": "运营", "permissions": ["ticket:*"], "scope": "app"}))
        .await;
    assert_eq!(
        h.last().body(),
        json!({"roleKey": "ops", "name": "运营", "permissions": ["ticket:*"], "description": "", "scope": "app"})
    );
    h.call("admins_save_role", json!({"role_key": "ops", "name": "运营", "permissions": [], "create_new": false}))
        .await;
    assert_eq!((h.last().method, h.last().path), ("PUT".to_owned(), format!("{S}/roles/ops")));
    h.call("admins_delete_role", json!({"role_key": "ops"})).await;
    assert_eq!(h.last().method, "DELETE");
}

#[tokio::test]
async fn authz() {
    let h = Harness::new().await;
    h.call("admins_authz", json!({"view": "subject", "subject": "admin:4"})).await;
    assert_eq!(h.last().query, query(&[("subject", "admin:4")]));
    h.call_error("admins_authz", json!({"view": "subject"})).await;
    h.call("admins_explain", json!({"admin_id": 4, "permission": "app:user:write", "app": "demo"})).await;
    assert_eq!(
        h.find("POST", &format!("{S}/authz/explain")).body(),
        json!({"adminId": 4, "permission": "app:user:write", "appid": 42})
    );
    h.call("admins_set_policy", json!({"target": "role", "role_key": "app_viewer", "deny": ["app:user:read"]})).await;
    assert_eq!(h.last().body(), json!({"roleKey": "app_viewer", "allow": [], "deny": ["app:user:read"], "note": ""}));
    h.call(
        "admins_set_policy",
        json!({"target": "admin", "admin_id": 4, "grants": [{"permission": "ticket:read", "effect": "allow"}]}),
    )
    .await;
    assert_eq!((h.last().method, h.last().path), ("PUT".to_owned(), format!("{S}/authz/admins/4/grants")));
    h.call_error("admins_set_policy", json!({"target": "admin", "admin_id": 4})).await;
    h.call("admins_reload_policies", json!({})).await;
    assert_eq!(h.last().path, format!("{S}/authz/reload"));
}

#[tokio::test]
async fn temp_and_delegation() {
    let h = Harness::new().await;
    h.call("admins_temp_permissions", json!({"admin_id": 4})).await;
    assert_eq!(h.last().query, query(&[("adminId", "4")]));
    h.call(
        "admins_grant_temp_permission",
        json!({"admin_id": 4, "permission": "app:write", "expires_at": "2026-11-01T00:00:00Z", "reason": "排障", "app": "9"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"adminId": 4, "permission": "app:write", "expiresAt": "2026-11-01T00:00:00Z", "reason": "排障", "appId": 9})
    );
    h.call("admins_revoke_temp_permission", json!({"permission_id": 3})).await;
    assert_eq!(h.last().path, format!("{S}/temp-permissions/3/revoke"));
    h.call("admins_delegations", json!({"admin_id": 4, "role": "delegate"})).await;
    assert_eq!(h.last().query, query(&[("adminId", "4"), ("role", "delegate")]));
    h.call("admins_delegate", json!({"delegator_id": 4, "delegate_id": 5, "reason": "休假"})).await;
    assert_eq!(h.last().body(), json!({"delegatorId": 4, "delegateId": 5, "reason": "休假"}));
    h.call("admins_revoke_delegation", json!({"delegation_id": 2})).await;
    assert_eq!(h.last().path, format!("{S}/delegations/2/revoke"));
}

#[tokio::test]
async fn online() {
    let h = Harness::new().await;
    h.call("admins_online", json!({})).await;
    assert_eq!(h.last().path, format!("{S}/online/stats"));
    let data = h.call("admins_online", json!({"app": "demo", "users": true})).await;
    assert_eq!(keys(&data), ["stats", "users"].iter().map(|k| (*k).to_owned()).collect());
    assert_eq!(h.last().path, format!("{S}/online/apps/demo/users"));
}
