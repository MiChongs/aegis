//! 钱包模块。

mod common;

use common::Harness;
use serde_json::json;

const A: &str = "/api/admin/apps/demo";

fn query(pairs: &[(&str, &str)]) -> std::collections::BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn get_wallet() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{A}/users/7/wallet"), json!({"balance": "12.50"}));
    assert_eq!(
        h.call("wallet_get", json!({"app": "demo", "user_id": 7})).await,
        json!({"wallet": {"balance": "12.50"}})
    );
    let data = h
        .call(
            "wallet_get",
            json!({"app": "demo", "user_id": 7, "include_transactions": true, "type": "admin_adjust", "limit": 5}),
        )
        .await;
    assert_eq!(data.as_object().unwrap().keys().collect::<Vec<_>>(), vec!["wallet", "transactions"]);
    let req = h.find("GET", &format!("{A}/users/7/wallet/transactions"));
    assert_eq!(req.query, query(&[("type", "admin_adjust"), ("page", "1"), ("limit", "5")]));
}

#[tokio::test]
async fn transactions_and_stats() {
    let h = Harness::new().await;
    h.call(
        "wallet_transactions",
        json!({"app": "demo", "user_id": 3, "direction": "in", "keyword": "WAL1", "start": "2026-10-01", "end": "2026-10-28"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("GET", "/api/admin/apps/demo/wallet/transactions"));
    assert_eq!(
        req.query,
        query(&[
            ("userId", "3"),
            ("direction", "in"),
            ("keyword", "WAL1"),
            ("start", "2026-10-01"),
            ("end", "2026-10-28"),
            ("page", "1"),
            ("limit", "20")
        ])
    );
    h.call_error("wallet_transactions", json!({"app": "demo", "type": "gift"})).await;
    h.call("wallet_stats", json!({"app": "demo"})).await;
    let req = h.last();
    assert_eq!(req.path, format!("{A}/wallet/stats"));
    assert!(req.query.is_empty());
}

#[tokio::test]
async fn adjust() {
    let h = Harness::new().await;
    h.call("wallet_adjust", json!({"app": "demo", "user_id": 7, "amount": "-3.50", "reason": "退还差价"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", "/api/admin/apps/demo/wallet/adjust"));
    assert_eq!(req.body(), json!({"userId": 7, "amount": "-3.50", "reason": "退还差价"}));
    assert!(
        h.call_error("wallet_adjust", json!({"app": "demo", "user_id": 7, "amount": "0.00"}))
            .await
            .contains("不能为 0")
    );
    assert!(
        h.call_error("wallet_adjust", json!({"app": "demo", "user_id": 7, "amount": "1.005"}))
            .await
            .contains("两位小数")
    );
    assert!(
        h.call_error("wallet_adjust", json!({"app": "demo", "user_id": 7, "amount": "abc"})).await.contains("格式无效")
    );
    h.call_error("wallet_adjust", json!({"app": "demo", "user_id": 7, "amount": "100000000.01"})).await;
    assert_eq!(h.count("POST", &format!("{A}/wallet/adjust")), 1);
}

#[tokio::test]
async fn email_receipt() {
    let h = Harness::new().await;
    h.call(
        "wallet_email_receipt",
        json!({"app": "demo", "transaction_no": "WAL001", "to": "a@b.c", "locale": "zh-Hans"}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.path, format!("{A}/wallet/receipt/email"));
    assert_eq!(req.body(), json!({"transactionNo": "WAL001", "to": "a@b.c", "locale": "zh-Hans"}));
}
