//! 应用模块（原 test_core.py 里涉及 apps 的用例）。

mod common;

use common::{Harness, KEY};
use serde_json::json;

#[tokio::test]
async fn key_is_sent() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        "/api/admin/apps",
        json!([{"id": 1, "name": "默认应用", "appKey": "demo", "status": true, "settings": {"x": 1}}]),
    );
    assert_eq!(
        h.call("apps_list", json!({})).await,
        json!([{"id": 1, "name": "默认应用", "appKey": "demo", "status": true, "registerStatus": null, "loginStatus": null, "createdAt": null}])
    );
    assert_eq!(h.last().headers["authorization"], format!("Bearer {KEY}"));
}

#[tokio::test]
async fn permission_error_becomes_tool_error() {
    let h = Harness::new().await;
    h.reply_error("DELETE", "/api/admin/apps/demo", 403, 40166, "只读密钥");
    let text = h.call_error("apps_delete", json!({"app": "demo"})).await;
    assert!(text.contains("40166") && text.contains("只读"), "{text}");
}

#[tokio::test]
async fn app_policy_update_merges() {
    let h = Harness::new().await;
    h.reply("GET", "/api/admin/apps/demo/policy", json!({"multiDeviceLogin": true, "multiDeviceLimit": 3}));
    h.call("apps_update_policy", json!({"app": "demo", "multi_device_limit": 5})).await;
    assert_eq!(
        h.find("PUT", "/api/admin/apps/demo/policy").body(),
        json!({"multiDeviceLogin": true, "multiDeviceLimit": 5})
    );
}
