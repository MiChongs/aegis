//! 报表中心模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::json;

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

#[tokio::test]
async fn single_report() {
    let h = Harness::new().await;
    h.call(
        "reports_get",
        json!({"app": "demo", "report": "retention", "start": "2026-10-01", "end": "2026-10-07", "unit": "week", "mode": "rolling"}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.path, "/api/admin/apps/demo/reports/retention");
    assert_eq!(
        req.query,
        query(&[
            ("start", "2026-10-01"),
            ("end", "2026-10-07"),
            ("tz", "Asia/Shanghai"),
            ("unit", "week"),
            ("mode", "rolling")
        ])
    );
}

#[tokio::test]
async fn dashboard_tolerates_failures() {
    let h = Harness::new().await;
    h.reply_error("GET", "/api/admin/apps/demo/reports/payment", 403, 40164, "范围不包含");
    let data = h
        .call(
            "reports_dashboard",
            json!({"app": "demo", "start": "2026-10-01", "end": "2026-10-07", "reports": ["overview", "payment"]}),
        )
        .await;
    assert_eq!(data["overview"], json!({"ok": true}));
    assert!(data["payment"]["error"].as_str().unwrap().contains("40164"));
}
