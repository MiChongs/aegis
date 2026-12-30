//! 存储中心模块。

mod common;

use common::Harness;
use serde_json::{Value, json};

const APP: &str = "/api/admin/app/storage-config";
const GLOBAL: &str = "/api/admin/platform/storage-config";
const CENTER: &str = "/api/admin/platform/storage";
const SYSTEM: &str = "/api/admin/system/storage";
const OWN: &str = "/api/admin/apps/demo/storage";

#[tokio::test]
async fn providers_can_be_narrowed_to_one() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{APP}/providers"),
        json!({"providers": [{"provider": "s3"}, {"provider": "openlist", "defaultDownloadMode": "redirect"}]}),
    );
    let all = h.call("storage_providers", json!({})).await;
    assert_eq!(all["providers"].as_array().map(Vec::len), Some(2));
    let one = h.call("storage_providers", json!({"provider": "openlist"})).await;
    assert_eq!(one["defaultDownloadMode"], "redirect");
    let text = h.call_error("storage_providers", json!({"provider": "nope"})).await;
    assert!(text.contains("没有提供商 nope"), "{text}");
}

#[tokio::test]
async fn configs_follow_scope() {
    let h = Harness::new().await;
    h.reply("POST", &format!("{GLOBAL}/list"), json!([{"id": 1}]));
    let data = h.call("storage_configs", json!({"provider": "yun139"})).await;
    assert_eq!(data["configs"][0]["id"], 1);
    assert_eq!(h.last().body(), json!({"provider": "yun139"}));
    h.call("storage_configs", json!({"app": "demo", "config_id": 7})).await;
    assert_eq!(h.find("POST", &format!("{APP}/detail")).body(), json!({"appid": 42, "config_id": 7}));
}

#[tokio::test]
async fn create_config_defaults_to_private_and_not_default() {
    let h = Harness::new().await;
    h.call(
        "storage_save_config",
        json!({"provider": "openlist", "name": "list", "download_mode": "redirect",
               "config_data": {"endpoint": "https://list.example.com", "token": "t"}}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{GLOBAL}/create")).body(),
        json!({"provider": "openlist", "config_name": "list", "access_mode": "private", "download_mode": "redirect",
               "is_default": false, "config_data": {"endpoint": "https://list.example.com", "token": "t"}})
    );
    let text = h.call_error("storage_save_config", json!({"name": "x"})).await;
    assert!(text.contains("provider"), "{text}");
}

#[tokio::test]
async fn update_config_only_changes_given_fields() {
    let h = Harness::new().await;
    h.reply(
        "POST",
        &format!("{APP}/detail"),
        json!({"id": 7, "provider": "openlist", "config_data": {"endpoint": "https://a.example.com", "username": "u"}}),
    );
    h.call(
        "storage_save_config",
        json!({"app": "demo", "config_id": 7, "config_data": {"endpoint": "https://b.example.com"}}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{APP}/update")).body(),
        json!({"appid": 42, "config_id": 7, "config_data": {"endpoint": "https://b.example.com", "username": "u"}})
    );
    // 换提供商时，旧提供商的连接参数不带过去
    h.call(
        "storage_save_config",
        json!({"app": "demo", "config_id": 7, "provider": "webdav", "config_data": {"endpoint": "https://c.example.com"}}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{APP}/update")).body()["config_data"],
        json!({"endpoint": "https://c.example.com"})
    );
}

#[tokio::test]
async fn test_and_delete_config() {
    let h = Harness::new().await;
    h.call("storage_test_config", json!({"config_id": 3})).await;
    assert_eq!(h.find("POST", &format!("{GLOBAL}/test")).body(), json!({"config_id": 3}));
    h.call("storage_test_config", json!({"config_id": 3, "deep": true})).await;
    h.find("POST", &format!("{CENTER}/configs/3/probe"));
    h.call("storage_test_config", json!({"app": "demo", "config_id": 3, "deep": true})).await;
    h.find("POST", &format!("{OWN}/configs/3/probe"));
    h.call("storage_delete_config", json!({"app": "demo", "config_id": 3})).await;
    assert_eq!(h.find("POST", &format!("{APP}/delete")).body(), json!({"appid": 42, "config_id": 3}));
    h.call("storage_reset_health", json!({"config_id": 3})).await;
    h.find("POST", &format!("{CENTER}/configs/3/reset-health"));
}

#[tokio::test]
async fn pool_update_keeps_other_settings() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{CENTER}/pools/5"),
        json!({"id": 5, "name": "main", "description": "", "strategy": "priority", "enabled": true, "isDefault": true,
               "readFallback": true, "maxAttempts": 3, "warnPercent": 80,
               "members": [{"configId": 1, "priority": 0, "weight": 1, "capacityBytes": 0, "mode": "active", "usedBytes": 9}]}),
    );
    h.call("storage_save_pool", json!({"pool_id": 5, "strategy": "least_used"})).await;
    assert_eq!(
        h.find("PUT", &format!("{CENTER}/pools/5")).body(),
        json!({"name": "main", "description": "", "strategy": "least_used", "enabled": true, "isDefault": true,
               "readFallback": true, "maxAttempts": 3, "warnPercent": 80,
               "members": [{"configId": 1, "priority": 0, "weight": 1, "capacityBytes": 0, "mode": "active"}]})
    );
}

#[tokio::test]
async fn pool_create_simulate_delete() {
    let h = Harness::new().await;
    h.call("storage_save_pool", json!({"name": "p", "members": [{"config_id": 2, "mode": "standby"}]})).await;
    assert_eq!(
        h.find("POST", &format!("{CENTER}/pools")).body(),
        json!({"name": "p", "description": "", "strategy": "priority", "enabled": true, "isDefault": false, "readFallback": true,
               "members": [{"configId": 2, "priority": 0, "weight": 1, "capacityBytes": 0, "mode": "standby"}]})
    );
    h.call_error("storage_save_pool", json!({"name": "p"})).await;
    h.call("storage_simulate_pool", json!({"pool_id": 5, "size": 1024})).await;
    assert_eq!(h.find("POST", &format!("{CENTER}/pools/5/simulate")).body(), json!({"size": 1024}));
    h.call("storage_delete_pool", json!({"pool_id": 5})).await;
    h.find("DELETE", &format!("{CENTER}/pools/5"));
}

#[tokio::test]
async fn cors_migrations_and_redirect() {
    let h = Harness::new().await;
    h.call("storage_set_cors", json!({"config_id": 1, "origins": ["https://a.example.com"]})).await;
    assert_eq!(
        h.find("PUT", &format!("{CENTER}/configs/1/cors")).body(),
        json!({"origins": ["https://a.example.com"]})
    );
    h.call("storage_create_migration", json!({"source_config_id": 1, "target_config_id": 2})).await;
    assert_eq!(
        h.find("POST", &format!("{CENTER}/migrations")).body(),
        json!({"sourceConfigId": 1, "targetConfigId": 2, "setRedirect": true, "deleteSource": false})
    );
    let before = h.requests().len();
    h.call_error(
        "storage_create_migration",
        json!({"source_config_id": 1, "target_config_id": 2, "set_redirect": false, "delete_source": true}),
    )
    .await;
    assert_eq!(h.requests().len(), before);
    for action in ["pause", "resume", "cancel"] {
        h.call("storage_control_migration", json!({"migration_id": 9, "action": action})).await;
        h.find("POST", &format!("{CENTER}/migrations/9/{action}"));
    }
    h.call("storage_clear_redirect", json!({"config_id": 1})).await;
    h.find("DELETE", &format!("{CENTER}/configs/1/redirect"));
}

#[tokio::test]
async fn cdn_save_merges_current_settings() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{SYSTEM}/cdn/1"),
        json!({"id": 3, "configId": 1, "cdnDomain": "cdn.example.com", "cdnProtocol": "https", "cacheMaxAge": 60,
               "refererWhitelist": ["a.example.com"], "refererBlacklist": [], "ipWhitelist": null,
               "signUrlEnabled": true, "signUrlSecretSet": true, "signUrlTtl": 300}),
    );
    h.call("storage_save_cdn", json!({"config_id": 1, "cache_max_age": 0})).await;
    assert_eq!(
        h.find("PUT", &format!("{SYSTEM}/cdn/1")).body(),
        json!({"cdnDomain": "cdn.example.com", "cdnProtocol": "https", "cacheMaxAge": 0, "refererWhitelist": ["a.example.com"],
               "refererBlacklist": [], "signUrlEnabled": true, "signUrlTtl": 300})
    );
    // 还没有设置过时直接新建
    h.reply("GET", &format!("{SYSTEM}/cdn/2"), Value::Null);
    h.call("storage_save_cdn", json!({"config_id": 2, "domain": "c.example.com"})).await;
    assert_eq!(h.find("PUT", &format!("{SYSTEM}/cdn/2")).body(), json!({"cdnDomain": "c.example.com"}));
}

#[tokio::test]
async fn rules_by_category() {
    let h = Harness::new().await;
    h.call("storage_rules", json!({})).await;
    h.find("GET", &format!("{SYSTEM}/rules"));
    h.call(
        "storage_save_rule",
        json!({"name": "限制大小", "rule_type": "upload_limit", "rule_data": {"maxBytes": 1024}, "target_app": "demo"}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{SYSTEM}/rules")).body(),
        json!({"name": "限制大小", "ruleType": "upload_limit", "ruleData": {"maxBytes": 1024}, "appId": 42})
    );
    h.call("storage_save_rule", json!({"rule_id": 4, "is_active": false})).await;
    assert_eq!(h.find("PUT", &format!("{SYSTEM}/rules/4")).body(), json!({"isActive": false}));
    // 应用级规则走应用自己的接口，应用取自路径
    h.call("storage_rules", json!({"app": "demo"})).await;
    h.find("GET", &format!("{OWN}/rules"));
    h.call(
        "storage_save_rule",
        json!({"app": "demo", "name": "限制大小", "rule_type": "upload_limit", "rule_data": {"maxBytes": 1024}}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{OWN}/rules")).body(),
        json!({"name": "限制大小", "ruleType": "upload_limit", "ruleData": {"maxBytes": 1024}})
    );
    h.call("storage_delete_rule", json!({"app": "demo", "rule_id": 5})).await;
    h.find("DELETE", &format!("{OWN}/rules/5"));
    h.call_error("storage_delete_rule", json!({"app": "demo", "category": "image", "rule_id": 5})).await;
    h.call_error("storage_save_rule", json!({"category": "image", "rule_id": 4, "name": "x"})).await;
    h.call("storage_delete_rule", json!({"category": "image", "rule_id": 4})).await;
    h.find("DELETE", &format!("{SYSTEM}/image-rules/4"));
}

#[tokio::test]
async fn objects_and_usage() {
    let h = Harness::new().await;
    h.call("storage_objects", json!({"app": "demo", "prefix": "releases/", "limit": 5})).await;
    let query = h.find("GET", &format!("{OWN}/objects")).query;
    assert_eq!((query["prefix"].as_str(), query["limit"].as_str()), ("releases/", "5"));
    h.call("storage_objects", json!({"trash": true, "config_id": 1})).await;
    let query = h.find("GET", &format!("{SYSTEM}/objects")).query;
    assert_eq!((query["configId"].as_str(), query["status"].as_str()), ("1", "deleted"));
    h.call("storage_object_link", json!({"object_id": 8, "download": true})).await;
    assert_eq!(h.find("POST", &format!("{SYSTEM}/objects/8/link")).body(), json!({"download": true}));
    h.call("storage_manage_objects", json!({"object_ids": [8, 9], "action": "delete"})).await;
    assert_eq!(h.find("POST", &format!("{SYSTEM}/objects/batch/delete")).body(), json!({"ids": [8, 9]}));
    h.call("storage_manage_objects", json!({"app": "demo", "object_ids": [8], "action": "purge"})).await;
    assert_eq!(h.find("POST", &format!("{OWN}/objects/batch/purge")).body(), json!({"ids": [8]}));
    h.call("storage_cleanup_trash", json!({"older_than_days": 30})).await;
    assert_eq!(h.find("POST", &format!("{SYSTEM}/trash/cleanup")).body(), json!({"olderThanDays": 30}));
    h.call("storage_usage", json!({"config_id": 1, "history_days": 7})).await;
    assert_eq!(h.find("GET", &format!("{SYSTEM}/usage/history")).query["days"], "7");
    h.call_error("storage_usage", json!({"history_days": 7})).await;
}

#[tokio::test]
async fn cloudflare_goes_one_level_deeper_with_each_argument() {
    let h = Harness::new().await;
    h.call("storage_cloudflare_inspect", json!({"token": "t"})).await;
    assert_eq!(h.find("POST", &format!("{CENTER}/cloudflare/connect")).body(), json!({"token": "t"}));
    h.call("storage_cloudflare_inspect", json!({"token": "t", "account_id": "a"})).await;
    h.find("POST", &format!("{CENTER}/cloudflare/resources"));
    h.call("storage_cloudflare_inspect", json!({"token": "t", "account_id": "a", "bucket": "b"})).await;
    assert_eq!(h.find("POST", &format!("{CENTER}/cloudflare/bucket")).body()["jurisdiction"], "default");
    h.call("storage_cloudflare_setup", json!({"token": "t", "account_id": "a", "bucket": "b", "name": "r2"})).await;
    let body = h.find("POST", &format!("{CENTER}/cloudflare/setup")).body();
    assert_eq!((&body["publicAccess"], &body["credentialMode"]), (&json!("private"), &json!("create")));
}
