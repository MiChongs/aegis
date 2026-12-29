//! 工单模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn list_resolves_app_and_flags() {
    let h = Harness::new().await;
    h.call("tickets_list", json!({"app": "demo", "status": "open", "mine": true, "tags": ["a", "b"]})).await;
    let req = h.find("GET", "/api/admin/tickets");
    assert_eq!(
        req.query,
        query(&[
            ("appid", "42"),
            ("status", "open"),
            ("tags", "a,b"),
            ("mine", "true"),
            ("page", "1"),
            ("limit", "20")
        ])
    );
}

#[tokio::test]
async fn get_create_update() {
    let h = Harness::new().await;
    h.call("tickets_get", json!({"ticket_id": 7})).await;
    assert_eq!(h.last().path, "/api/admin/tickets/7");
    h.call(
        "tickets_create",
        json!({"app": "12", "kind": "feedback", "title": "t", "content": "c", "requester_user_id": 5}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"appid": 12, "kind": "feedback", "title": "t", "content": "c", "requesterUserId": 5, "requesterType": "user", "source": "api"})
    );
    // 工单只对管理员开放：不能以用户为提单人建 kind=ticket
    let text = h
        .call_error("tickets_create", json!({"app": "12", "title": "t", "content": "c", "requester_user_id": 5}))
        .await;
    assert!(text.contains("工单只对管理员开放"), "{text}");
    h.call("tickets_update", json!({"ticket_id": 7, "priority": "high", "locked": true})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("PATCH", json!({"priority": "high", "locked": true})));
}

#[tokio::test]
async fn reply_status_assign() {
    let h = Harness::new().await;
    h.call("tickets_reply", json!({"ticket_id": 7, "content": "已处理", "next_status": "resolved"})).await;
    let req = h.last();
    assert_eq!(req.path, "/api/admin/tickets/7/replies");
    assert_eq!(req.body(), json!({"content": "已处理", "internal": false, "nextStatus": "resolved"}));
    h.call("tickets_set_status", json!({"ticket_id": 7, "status": "closed"})).await;
    assert_eq!(h.last().body(), json!({"status": "closed", "reason": "", "solution": ""}));
    h.call("tickets_assign", json!({"ticket_id": 7, "group_id": 3, "auto_pick": true})).await;
    assert_eq!(h.last().body(), json!({"groupId": 3, "autoPick": true, "reason": ""}));
    h.call_error("tickets_assign", json!({"ticket_id": 7})).await;
}

#[tokio::test]
async fn proposal_phase_and_comment() {
    let h = Harness::new().await;
    h.call("tickets_set_proposal_phase", json!({"ticket_id": 7, "phase": "done", "note": "已上线"})).await;
    let req = h.last();
    assert_eq!(req.method, "POST");
    assert_eq!(req.path, "/api/admin/tickets/7/proposal-phase");
    assert_eq!(req.body(), json!({"phase": "done", "note": "已上线"}));
    h.call_error("tickets_set_proposal_phase", json!({"ticket_id": 7, "phase": "resolved"})).await;
    h.call("tickets_proposal_comment", json!({"ticket_id": 7, "content": "收到", "quote_id": "35"})).await;
    assert_eq!(h.last().body(), json!({"content": "收到", "quoteId": "35"}));
}

#[tokio::test]
async fn watch_bulk_delete() {
    let h = Harness::new().await;
    h.call("tickets_watch", json!({"ticket_id": 7, "watch": false})).await;
    let req = h.last();
    assert_eq!((req.path.as_str(), req.query), ("/api/admin/tickets/7/watch", query(&[("watch", "false")])));
    h.call("tickets_watch", json!({"ticket_id": 7, "watcher_admin_ids": [1, 2]})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("PUT", "/api/admin/tickets/7/watchers", json!({"adminIds": [1, 2]}))
    );
    h.call("tickets_bulk", json!({"ticket_ids": [1, 2], "action": "close", "reason": "重复"})).await;
    assert_eq!(h.last().body(), json!({"ids": [1, 2], "action": "close", "reason": "重复"}));
    h.call("tickets_delete", json!({"ticket_id": 9})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("DELETE", "/api/admin/tickets/9"));
}

#[tokio::test]
async fn delete_message() {
    let h = Harness::new().await;
    h.call("tickets_delete_message", json!({"ticket_id": 395, "message_id": 811, "reason": "功能已撤回"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("DELETE", "/api/admin/tickets/395/messages/811", json!({"reason": "功能已撤回"}))
    );
    h.call("tickets_delete_message", json!({"ticket_id": 7, "message_id": 8})).await;
    assert_eq!(h.last().path, "/api/admin/tickets/7/messages/8");
}

#[tokio::test]
async fn reward() {
    let h = Harness::new().await;
    h.call("tickets_reward", json!({"ticket_id": 417, "points": 50, "reason": "定位到闪退原因", "request_id": "r-1"}))
        .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        (
            "POST",
            "/api/admin/tickets/417/reward",
            json!({"points": 50, "reason": "定位到闪退原因", "requestId": "r-1"})
        )
    );
    // 省略积分：按策略的建议值发
    h.call("tickets_reward", json!({"ticket_id": 417})).await;
    assert_eq!(h.last().body(), json!({"reason": ""}));
    h.call(
        "tickets_reward",
        json!({"ticket_id": 417, "action": "revoke", "reason": "重复反馈", "allow_partial": true}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("POST", "/api/admin/tickets/417/reward/revoke", json!({"reason": "重复反馈", "allowPartial": true}))
    );
    h.call_error("tickets_reward", json!({"ticket_id": 417, "action": "revoke", "points": 10})).await;
    h.call_error("tickets_reward", json!({"ticket_id": 417, "points": 0})).await;
}

#[tokio::test]
async fn stats_and_config() {
    let h = Harness::new().await;
    let data = h.call("tickets_stats", json!({"trend_days": 7, "agents": true})).await;
    let mut keys: Vec<&String> = data.as_object().unwrap().keys().collect();
    keys.sort();
    assert_eq!(keys, vec!["agents", "stats", "trend", "workbench"]);
    assert_eq!(h.find("GET", "/api/admin/tickets/trend").query, query(&[("days", "7")]));
    h.call("tickets_config", json!({"section": "categories", "kind": "feedback", "enabled_only": true})).await;
    assert_eq!(h.last().query, query(&[("kind", "feedback"), ("enabled", "true")]));
    h.call("tickets_config", json!({"section": "sla_policies"})).await;
    assert_eq!(h.last().path, "/api/admin/tickets/sla-policies");
}

#[tokio::test]
async fn save_configs() {
    let h = Harness::new().await;
    h.call("tickets_save_category", json!({"name": "退款", "key": "refund"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", "/api/admin/tickets/categories"));
    h.call(
        "tickets_save_category",
        json!({"name": "退款", "key": "refund", "category_id": 4, "default_priority": "high"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()["defaultPriority"].clone()),
        ("PUT", "/api/admin/tickets/categories/4", json!("high"))
    );
    h.reply("POST", "/api/admin/tickets/groups", json!({"id": 11}));
    let data = h
        .call(
            "tickets_save_group",
            json!({"name": "一线", "key": "tier1", "members": [{"adminId": 2, "role": "member"}]}),
        )
        .await;
    assert_eq!(h.last().path, "/api/admin/tickets/groups/11/members");
    assert_eq!(data["group"], json!({"id": 11}));
    h.call(
        "tickets_save_sla_policy",
        json!({"name": "默认", "first_response_minutes": {"urgent": 30}, "policy_id": 2}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.as_str(), req.body()["firstResponseMinutes"].clone()),
        ("/api/admin/tickets/sla-policies/2", json!({"urgent": 30}))
    );
    h.call("tickets_save_quick_reply", json!({"title": "t", "content": "c"})).await;
    assert_eq!(h.last().path, "/api/admin/tickets/quick-replies");
    h.call("tickets_delete_config", json!({"section": "sla_policy", "config_id": 2})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("DELETE", "/api/admin/tickets/sla-policies/2"));
}
