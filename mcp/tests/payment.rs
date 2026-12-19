//! 支付与交易模块。

mod common;

use std::collections::{BTreeMap, BTreeSet};

use common::Harness;
use serde_json::{Value, json};

const P: &str = "/api/admin/app/payment-config";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn keys(value: &Value) -> BTreeSet<String> {
    value.as_object().map(|map| map.keys().cloned().collect()).unwrap_or_default()
}

#[tokio::test]
async fn methods_and_configs() {
    let h = Harness::new().await;
    h.call("payment_methods", json!({})).await;
    assert_eq!(
        (h.last().method, h.last().path, h.last().body()),
        ("POST".to_owned(), format!("{P}/methods"), json!({}))
    );
    h.call("payment_configs", json!({"app": "demo", "payment_method": "epay", "enabled_only": true})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{P}/list"), json!({"appid": 42, "payment_method": "epay", "enabled_only": true}))
    );
    h.call("payment_configs", json!({"app": "demo"})).await;
    assert_eq!(h.last().body(), json!({"appid": 42}));
    h.call("payment_config", json!({"app": "demo", "config_id": 3})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{P}/detail"), json!({"appid": 42, "config_id": 3})));
}

#[tokio::test]
async fn create_update_delete_config() {
    let h = Harness::new().await;
    h.call(
        "payment_create_config",
        json!({"app": "demo", "payment_method": "stripe", "config_name": "main", "config_data": {"secretKey": "sk"}}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (
            format!("{P}/create"),
            json!({"appid": 42, "payment_method": "stripe", "config_name": "main", "config_data": {"secretKey": "sk"}, "enabled": true})
        )
    );

    h.reply("POST", &format!("{P}/detail"), json!({"id": 3, "config_data": {"pid": "1", "key": "old"}}));
    h.call(
        "payment_update_config",
        json!({"app": "demo", "config_id": 3, "config_data": {"key": "new"}, "enabled": false}),
    )
    .await;
    assert_eq!(
        h.find("POST", &format!("{P}/update")).body(),
        json!({"appid": 42, "config_id": 3, "config_data": {"pid": "1", "key": "new"}, "enabled": false})
    );
    h.call(
        "payment_update_config",
        json!({"app": "demo", "config_id": 3, "config_data": {"key": "only"}, "merge_config_data": false}),
    )
    .await;
    assert_eq!(h.last().body(), json!({"appid": 42, "config_id": 3, "config_data": {"key": "only"}}));
    h.call("payment_update_config", json!({"app": "demo", "config_id": 3, "description": "备用"})).await;
    assert_eq!(h.last().body(), json!({"appid": 42, "config_id": 3, "description": "备用"}));

    h.call("payment_delete_config", json!({"app": "demo", "config_id": 3})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{P}/delete"), json!({"appid": 42, "config_id": 3})));
    h.call("payment_test_config", json!({"app": "demo", "config_id": 3})).await;
    assert_eq!(h.last().path, format!("{P}/test"));
    h.call(
        "payment_init_epay",
        json!({"app": "demo", "epay_config": {"pid": "1001", "key": "k", "apiUrl": "https://pay.test"}}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (
            format!("{P}/epay/init"),
            json!({"appid": 42, "epay_config": {"pid": "1001", "key": "k", "apiUrl": "https://pay.test"}})
        )
    );
}

#[tokio::test]
async fn orders_and_receipts() {
    let h = Harness::new().await;
    h.call("payment_orders", json!({"app": "demo", "status": "paid", "user_id": 5, "limit": 10})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{P}/orders/list"), json!({"appid": 42, "status": "paid", "user_id": 5, "page": 1, "limit": 10}))
    );
    let data = h
        .call(
            "payment_order",
            json!({"app": "demo", "order_no": "P001", "include_refunds": true, "include_refundable": true}),
        )
        .await;
    assert_eq!(keys(&data), ["order", "refunds", "refundable"].iter().map(|k| (*k).to_owned()).collect());
    for path in ["orders/detail", "refunds/order", "refunds/refundable"] {
        assert_eq!(h.find("POST", &format!("{P}/{path}")).body(), json!({"appid": 42, "order_no": "P001"}));
    }
    h.call(
        "payment_email_receipt",
        json!({"app": "demo", "order_no": "P001", "email": "a@b.c", "document_type": "invoice"}),
    )
    .await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (
            format!("{P}/orders/receipt/email"),
            json!({"appid": 42, "order_no": "P001", "email": "a@b.c", "documentType": "invoice"})
        )
    );
    h.call("payment_receipt_options", json!({"app": "demo"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{P}/receipt/options"), json!({"appid": 42})));
}

#[tokio::test]
async fn refunds() {
    let h = Harness::new().await;
    h.call("payment_refunds", json!({"app": "demo", "status": "processing"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{P}/refunds/list"), json!({"appid": 42, "status": "processing", "page": 1, "limit": 20}))
    );
    h.call("payment_refund", json!({"app": "demo", "order_no": "P001"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{P}/refunds/create"), json!({"appid": 42, "order_no": "P001", "reverse_fulfillment": true}))
    );
    h.call(
        "payment_refund",
        json!({"app": "demo", "order_no": "P001", "amount": "5.00", "reason": "部分退款", "reverse_fulfillment": false}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"appid": 42, "order_no": "P001", "amount": "5.00", "reason": "部分退款", "reverse_fulfillment": false})
    );
    assert!(
        h.call_error("payment_refund", json!({"app": "demo", "order_no": "P001", "amount": "-1"}))
            .await
            .contains("大于 0")
    );
    h.call_error("payment_refund", json!({"app": "demo", "order_no": "P001", "amount": "abc"})).await;
    h.call("payment_sync_refund", json!({"app": "demo", "refund_no": "R001"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{P}/refunds/sync"), json!({"appid": 42, "refund_no": "R001"}))
    );
}

#[tokio::test]
async fn commerce() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        "/api/admin/apps/demo/commerce",
        json!({"integralPerCurrency": 100, "receiptEmailOnPaid": false, "walletCurrency": "CNY"}),
    );
    let data =
        h.call("payment_commerce", json!({"app": "demo", "include_overview": true, "start": "2026-10-01"})).await;
    assert_eq!(keys(&data), ["settings", "overview"].iter().map(|k| (*k).to_owned()).collect());
    assert_eq!(h.find("GET", "/api/admin/apps/demo/commerce/overview").query, query(&[("start", "2026-10-01")]));

    h.call("payment_update_commerce", json!({"app": "demo", "receipt_email_on_paid": true, "wallet_currency": "usd"}))
        .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", "/api/admin/apps/demo/commerce"));
    assert_eq!(
        req.body(),
        json!({"integralPerCurrency": 100, "receiptEmailOnPaid": true, "receiptLocale": "", "walletCurrency": "USD"})
    );
}
