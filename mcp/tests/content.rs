//! 内容与通知模块。

mod common;

use std::collections::BTreeMap;

use aegis_mcp::toolkit::Kind;
use common::Harness;
use serde_json::json;

const CAMPAIGNS: &str = "/api/admin/apps/demo/notifications/campaigns";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn overview_and_notice_list() {
    let h = Harness::new().await;
    h.call("content_overview", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, "/api/admin/apps/demo/content/overview");
    h.call("content_notices", json!({"app": "demo", "status": "published", "keyword": "维护"})).await;
    let req = h.last();
    assert_eq!(req.path, "/api/admin/apps/demo/notices");
    assert_eq!(req.query, query(&[("status", "published"), ("keyword", "维护"), ("page", "1"), ("limit", "20")]));
}

#[tokio::test]
async fn create_and_update_notice() {
    let h = Harness::new().await;
    h.call(
        "content_create_notice",
        json!({"app": "demo", "title": "t", "content": "c", "start_time": "2026-11-01T00:00:00Z"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"title": "t", "content": "c", "type": "notice", "level": "normal", "status": "draft", "pinned": false, "startTime": "2026-11-01T00:00:00Z"})
    );
    h.call("content_update_notice", json!({"app": "demo", "notice_id": 3, "status": "published"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("PUT", "/api/admin/apps/demo/notices/3", json!({"status": "published"}))
    );
}

#[tokio::test]
async fn delete_notices_single_and_bulk() {
    let h = Harness::new().await;
    h.call("content_delete_notices", json!({"app": "demo", "notice_ids": [5]})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("DELETE", "/api/admin/apps/demo/notices/5"));
    h.call("content_delete_notices", json!({"app": "demo", "notice_ids": [5, 6]})).await;
    let req = h.last();
    assert_eq!((req.path.as_str(), req.body()), ("/api/admin/apps/demo/notices", json!({"ids": [5, 6]})));
}

#[tokio::test]
async fn banners() {
    let h = Harness::new().await;
    h.call("content_banners", json!({"app": "demo", "status": "enabled"})).await;
    assert_eq!(h.last().query, query(&[("status", "enabled")]));
    h.call("content_create_banner", json!({"app": "demo", "title": "b", "header": "https://img/x.png"})).await;
    assert_eq!(
        h.last().body(),
        json!({"header": "https://img/x.png", "title": "b", "content": "", "url": "", "status": true})
    );
    h.call("content_update_banner", json!({"app": "demo", "banner_id": 2, "status": false})).await;
    let req = h.last();
    assert_eq!((req.path.as_str(), req.body()), ("/api/admin/apps/demo/banners/2", json!({"status": false})));
    h.call("content_reorder_banners", json!({"app": "demo", "banner_ids": [3, 1, 2]})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("PUT", "/api/admin/apps/demo/banners/order", json!({"ids": [3, 1, 2]}))
    );
    h.call("content_delete_banners", json!({"app": "demo", "banner_ids": [1, 2]})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("DELETE", json!({"ids": [1, 2]})));
}

#[tokio::test]
async fn notify_users() {
    let h = Harness::new().await;
    h.call(
        "content_notify_users",
        json!({"app": "demo", "title": "t", "content": "c", "user_ids": [1, 2], "action_type": "route", "action_target": "vip"}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.path, "/api/admin/apps/demo/notifications/bulk");
    assert_eq!(
        req.body(),
        json!({"userIds": [1, 2], "type": "system", "title": "t", "content": "c", "level": "info", "action": {"type": "route", "target": "vip"}})
    );
    let text = h.call_error("content_notify_users", json!({"app": "demo", "title": "t", "content": "c"})).await;
    assert!(text.contains("群发范围"), "{text}");
}

#[tokio::test]
async fn notifications_list_and_delete() {
    let h = Harness::new().await;
    h.call("content_notifications", json!({"app": "demo", "category": "activity"})).await;
    assert_eq!(h.last().query["category"], "activity");
    h.call("content_delete_notifications", json!({"app": "demo", "notification_ids": [9]})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.body()),
        ("DELETE", "/api/admin/apps/demo/notifications", json!({"ids": [9]}))
    );
    h.call("content_delete_notifications", json!({"app": "demo", "keyword": "测试", "max_count": 10})).await;
    let req = h.last();
    assert_eq!(
        (req.path.as_str(), req.body()),
        ("/api/admin/apps/demo/notifications/delete-by-filter", json!({"keyword": "测试", "limit": 10}))
    );
    h.call_error("content_delete_notifications", json!({"app": "demo"})).await;
}

#[tokio::test]
async fn notifications_new_filters() {
    let h = Harness::new().await;
    h.call("content_notifications", json!({"app": "demo", "status": "unread", "user_id": 7, "campaign_id": 3})).await;
    assert_eq!(
        h.last().query,
        query(&[("status", "unread"), ("userId", "7"), ("campaignId", "3"), ("page", "1"), ("limit", "20")])
    );
}

#[tokio::test]
async fn campaign_catalog_preview_and_list() {
    let h = Harness::new().await;
    h.call("content_campaign_catalog", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("GET", format!("{CAMPAIGNS}/catalog")));

    h.call("content_preview_audience", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{CAMPAIGNS}/preview"), json!({"audience": {"scope": "all", "account": "available"}}))
    );
    h.call(
        "content_preview_audience",
        json!({"app": "demo", "scope": "filter", "membership": "non_member", "inactive_days": 30,
               "platforms": ["android", "ios"], "exclude_user_ids": [9], "max_recipients": 500}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"audience": {"scope": "filter", "excludeUserIds": [9], "account": "available",
                            "membership": "non_member", "inactiveDays": 30,
                            "platforms": ["android", "ios"], "limit": 500}})
    );
    let text =
        h.call_error("content_preview_audience", json!({"app": "demo", "scope": "all", "membership": "member"})).await;
    assert!(text.contains("scope=filter"), "{text}");
    let text = h.call_error("content_preview_audience", json!({"app": "demo", "scope": "users"})).await;
    assert!(text.contains("user_ids"), "{text}");
    h.call_error("content_preview_audience", json!({"app": "demo", "scope": "filter"})).await;
    h.call_error(
        "content_preview_audience",
        json!({"app": "demo", "scope": "filter", "active_within_days": 7, "inactive_days": 30}),
    )
    .await;
    h.call_error("content_preview_audience", json!({"app": "demo", "scope": "filter", "min_level": 9, "max_level": 3}))
        .await;
    h.call_error("content_preview_audience", json!({"app": "demo", "scope": "filter", "platforms": ["symbian"]})).await;

    h.call("content_campaigns", json!({"app": "demo", "status": "running"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.as_str(), req.query),
        ("GET", CAMPAIGNS, query(&[("status", "running"), ("page", "1"), ("limit", "20")]))
    );
    h.call_error("content_campaigns", json!({"app": "demo", "limit": 101})).await;
    h.call("content_campaign", json!({"app": "demo", "campaign_id": 12})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("GET", format!("{CAMPAIGNS}/12")));
}

#[tokio::test]
async fn create_campaign() {
    let h = Harness::new().await;
    h.call("content_create_campaign", json!({"app": "demo", "title": "双十一", "scope": "all"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", CAMPAIGNS));
    let mut sent = req.body();
    let generated = sent.as_object_mut().unwrap().remove("requestId").unwrap();
    assert_eq!(generated.as_str().unwrap().len(), 32);
    assert_eq!(sent, json!({"title": "双十一", "level": "info", "audience": {"scope": "all", "account": "available"}}));

    h.call(
        "content_create_campaign",
        json!({"app": "demo", "title": "召回", "content": "回来看看", "scope": "filter",
               "active_within_days": 7, "min_level": 3, "keyword": "vip",
               "category": "activity", "level": "success", "action_type": "route",
               "action_target": "points", "action_label": "去看看",
               "image": "https://img/x.png", "scheduled_at": "2026-11-21T10:00:00+08:00",
               "expires_at": "2026-11-28T10:00:00+08:00", "metadata": {"src": "mcp"},
               "request_id": "camp-1"}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({
            "requestId": "camp-1", "category": "activity", "title": "召回", "content": "回来看看", "level": "success",
            "action": {"type": "route", "target": "points", "label": "去看看"}, "image": "https://img/x.png",
            "expiresAt": "2026-11-28T10:00:00+08:00", "metadata": {"src": "mcp"}, "scheduledAt": "2026-11-21T10:00:00+08:00",
            "audience": {"scope": "filter", "account": "available", "keyword": "vip", "activeWithinDays": 7, "minLevel": 3},
        })
    );

    h.call(
        "content_create_campaign",
        json!({"app": "demo", "title": "t", "scope": "users", "user_ids": [1, 2], "account": "all"}),
    )
    .await;
    assert_eq!(h.last().body()["audience"], json!({"scope": "users", "userIds": [1, 2], "account": "all"}));

    let count = h.requests().len();
    h.call_error("content_create_campaign", json!({"app": "demo", "title": "t"})).await;
    h.call_error("content_create_campaign", json!({"app": "demo", "title": "t", "scope": "users"})).await;
    h.call_error("content_create_campaign", json!({"app": "demo", "title": "t", "scope": "all", "inactive_days": 30}))
        .await;
    h.call_error("content_create_campaign", json!({"app": "demo", "title": "t", "scope": "all", "level": "fatal"}))
        .await;
    assert_eq!(h.requests().len(), count);
}

#[tokio::test]
async fn cancel_and_recall_campaign() {
    let h = Harness::new().await;
    h.call("content_cancel_campaign", json!({"app": "demo", "campaign_id": 12})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{CAMPAIGNS}/12/cancel")));
    h.call("content_recall_campaign", json!({"app": "demo", "campaign_id": 12})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{CAMPAIGNS}/12/recall")));
}

#[tokio::test]
async fn campaign_tool_categories() {
    let h = Harness::new().await;
    let tools = h.list_tools().await;
    let kind_of = |name: &str| {
        let tool = tools.iter().find(|tool| tool.name == name).unwrap_or_else(|| panic!("没有工具 {name}"));
        Kind::of(tool).expect("工具类别")
    };
    for name in ["content_campaign_catalog", "content_campaigns", "content_campaign"] {
        assert_eq!(kind_of(name), Kind::Read, "{name}");
    }
    // 预览走 POST 接口，后端判为 app:notification:read，只读密钥也能调
    assert_eq!(kind_of("content_preview_audience"), Kind::Read);
    assert_eq!(kind_of("content_create_campaign"), Kind::Destructive);
    assert_eq!(kind_of("content_recall_campaign"), Kind::Destructive);
    let cancel = kind_of("content_cancel_campaign");
    assert!(!cancel.is_read() && cancel != Kind::Destructive);
}

#[tokio::test]
async fn announcements() {
    let h = Harness::new().await;
    h.call("content_announcements", json!({})).await;
    assert_eq!(h.last().path, "/api/admin/system/announcements");
    h.call("content_announcements", json!({"announcement_id": 4})).await;
    assert_eq!(h.last().path, "/api/admin/system/announcements/4");
    h.call("content_save_announcement", json!({"title": "t", "content": "c"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.body()), ("POST", json!({"title": "t", "content": "c", "pinned": false})));
    h.call("content_save_announcement", json!({"title": "t", "content": "c", "announcement_id": 4})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", "/api/admin/system/announcements/4"));
    for (action, method, suffix) in
        [("publish", "POST", "/publish"), ("archive", "POST", "/archive"), ("delete", "DELETE", "")]
    {
        h.call("content_announcement_status", json!({"announcement_id": 4, "action": action})).await;
        let req = h.last();
        assert_eq!(
            (req.method.as_str(), req.path.clone()),
            (method, format!("/api/admin/system/announcements/4{suffix}"))
        );
    }
}
