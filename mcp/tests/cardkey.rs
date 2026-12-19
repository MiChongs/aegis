//! 卡密模块。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use common::Harness;
use serde_json::{Value, json};

const B: &str = "/api/admin/apps/demo/card-keys";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn keys(value: &Value) -> BTreeSet<String> {
    value.as_object().map(|map| map.keys().cloned().collect()).unwrap_or_default()
}

#[tokio::test]
async fn catalog_stats_batches() {
    let h = Harness::new().await;
    h.call("cardkey_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/catalog"));
    h.call("cardkey_stats", json!({"app": "demo", "days": 7})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/stats"), query(&[("days", "7")])));
    h.call("cardkey_batches", json!({"app": "demo", "kind": "login"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{B}/batches"), query(&[("kind", "login")])));
    h.call("cardkey_batch", json!({"app": "demo", "batch_id": 3})).await;
    assert_eq!(h.last().path, format!("{B}/batches/3"));
}

#[tokio::test]
async fn generate() {
    let h = Harness::new().await;
    h.call(
        "cardkey_generate",
        json!({
            "app": "demo", "name": "双十一", "kind": "redeem", "count": 100, "code_prefix": "GIFT", "max_uses": 1,
            "rewards": [{"type": "vip_days", "amount": 30}, {"type": "balance", "money": "10.00"}],
            "validity_mode": "days_from_first_use", "validity_days": 90,
        }),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", format!("{B}/batches").as_str()));
    assert_eq!(
        req.body(),
        json!({
            "name": "双十一", "kind": "redeem", "count": 100, "codePrefix": "GIFT", "maxUses": 1, "validityMode": "days_from_first_use",
            "validityDays": 90, "rewards": [{"type": "vip_days", "amount": 30}, {"type": "balance", "money": "10.00"}],
        })
    );
    h.call(
        "cardkey_generate",
        json!({"app": "demo", "name": "导入", "kind": "login", "count": 5, "codes": ["AAAA-BBBB"]}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"name": "导入", "kind": "login", "codes": ["AAAA-BBBB"]}));
    assert!(
        h.call_error("cardkey_generate", json!({"app": "demo", "name": "x", "kind": "redeem"})).await.contains("count")
    );
    h.call_error("cardkey_generate", json!({"app": "demo", "name": "x", "kind": "redeem", "count": 10001})).await;
}

#[tokio::test]
async fn update_batch_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{B}/batches/3"),
        json!({
            "id": 3, "name": "旧名", "kind": "redeem", "remark": "r", "faceValue": "9.9", "rewards": [{"type": "integral", "amount": 100}],
            "perUserLimit": 1, "audience": "all", "startsAt": "2026-10-01T00:00:00Z", "selfUnbindLimit": 0, "segments": 4, "total": 10,
        }),
    );
    h.call("cardkey_update_batch", json!({"app": "demo", "batch_id": 3, "name": "新名", "clear": ["starts_at"]})).await;
    let req = h.find("PUT", &format!("{B}/batches/3"));
    assert_eq!(
        req.body(),
        json!({"name": "新名", "remark": "r", "faceValue": "9.9", "rewards": [{"type": "integral", "amount": 100}],
               "perUserLimit": 1, "audience": "all", "selfUnbindLimit": 0})
    );
}

#[tokio::test]
async fn batch_operations() {
    let h = Harness::new().await;
    h.call("cardkey_append", json!({"app": "demo", "batch_id": 3, "count": 20})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{B}/batches/3/append"), json!({"count": 20})));
    h.call("cardkey_extract", json!({"app": "demo", "batch_id": 3, "count": 5, "note": "代理 A"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{B}/batches/3/extract"), json!({"count": 5, "note": "代理 A"}))
    );
    h.call("cardkey_set_batch_status", json!({"app": "demo", "batch_id": 3, "enabled": false})).await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()),
        ("PUT".to_owned(), format!("{B}/batches/3/status"), json!({"enabled": false}))
    );
    h.call("cardkey_delete_batch", json!({"app": "demo", "batch_id": 3})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/batches/3")));
}

#[tokio::test]
async fn cards() {
    let h = Harness::new().await;
    h.call("cardkey_list", json!({"app": "demo", "batch_id": 3, "status": "expired", "distributed": "no"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{B}/codes"),
            query(&[("batchId", "3"), ("status", "expired"), ("distributed", "no"), ("page", "1"), ("limit", "20")])
        )
    );
    let data = h.call("cardkey_get", json!({"app": "demo", "card_id": 8, "include_devices": true})).await;
    assert_eq!(keys(&data), ["card", "devices"].iter().map(|k| (*k).to_owned()).collect());
    h.find("GET", &format!("{B}/codes/8/devices"));

    h.call("cardkey_update", json!({"app": "demo", "card_id": 8, "expiry_action": "extend", "extend_days": 30})).await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()),
        ("PUT".to_owned(), format!("{B}/codes/8"), json!({"expiryAction": "extend", "extendDays": 30}))
    );
    h.call("cardkey_update", json!({"app": "demo", "card_id": 8, "remark": ""})).await;
    assert_eq!(h.last().body(), json!({"remark": ""}));
    h.call_error("cardkey_update", json!({"app": "demo", "card_id": 8})).await;
    h.call_error("cardkey_update", json!({"app": "demo", "card_id": 8, "expiry_action": "set"})).await;

    for (tool, path) in [("cardkey_disable", "disable"), ("cardkey_restore", "restore"), ("cardkey_delete", "delete")] {
        h.call(tool, json!({"app": "demo", "ids": [1, 2], "reason": "测试"})).await;
        assert_eq!(
            (h.last().path, h.last().body()),
            (format!("{B}/codes/{path}"), json!({"ids": [1, 2], "reason": "测试"}))
        );
    }
    h.call_error("cardkey_disable", json!({"app": "demo", "ids": []})).await;
    h.call("cardkey_distribute", json!({"app": "demo", "ids": [1], "distributed": false})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{B}/codes/distribute"), json!({"ids": [1], "distributed": false, "note": ""}))
    );
}

#[tokio::test]
async fn devices_redemptions_redeem() {
    let h = Harness::new().await;
    h.call("cardkey_unbind_devices", json!({"app": "demo", "card_id": 8, "device_id": " dev-1 "})).await;
    let req = h.last();
    assert_eq!((req.method, req.path), ("DELETE".to_owned(), format!("{B}/codes/8/devices/dev-1")));
    h.call("cardkey_unbind_devices", json!({"app": "demo", "card_id": 8})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{B}/codes/8/devices")));

    h.call(
        "cardkey_redemptions",
        json!({"app": "demo", "source": "admin", "to_time": "2026-10-28T00:00:00Z", "limit": 50}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().query),
        (
            format!("{B}/redemptions"),
            query(&[("source", "admin"), ("to", "2026-10-28T00:00:00Z"), ("page", "1"), ("limit", "50")])
        )
    );

    h.call("cardkey_redeem", json!({"app": "demo", "code": " VIP-AAAA ", "account": "alice"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{B}/redeem"), json!({"code": "VIP-AAAA", "account": "alice"}))
    );
    h.call("cardkey_redeem", json!({"app": "demo", "code": "VIP-AAAA", "user_id": 7})).await;
    assert_eq!(h.last().body(), json!({"code": "VIP-AAAA", "userId": 7}));
    h.call_error("cardkey_redeem", json!({"app": "demo", "code": "VIP-AAAA"})).await;
}
