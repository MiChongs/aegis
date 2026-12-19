//! 用户号码模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/apps/demo/numbers";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn current() -> Value {
    json!({
        "enabled": true, "minLength": 5, "maxLength": 12, "defaultLength": 9, "selfPick": true, "cooldownDays": 7,
        "boostHours": 12, "freezeDays": 90, "drawCandidates": 6, "drawHoldMinutes": 15, "drawWeights": [70, 20, 7, 2.5, 0.5],
        "luckSpread": 0.3, "luckSupreme": true, "patternTiers": {"mirror": 1, "aabb": -1},
        "updatedBy": "admin", "updatedAt": "2026-11-20T00:00:00Z",
    })
}

/// 在 current() 上覆盖几个字段。
fn current_with(extra: Value) -> Value {
    let mut base = current();
    base.as_object_mut().unwrap().extend(extra.as_object().unwrap().clone());
    base
}

#[tokio::test]
async fn reads() {
    let h = Harness::new().await;
    for (tool, path) in
        [("numbers_catalog", "/catalog"), ("numbers_overview", "/overview"), ("numbers_settings", "/settings")]
    {
        h.call(tool, json!({"app": "demo"})).await;
        assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}{path}")));
    }
    h.call("numbers_inspect", json!({"app": "demo", "number": "88888"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{BASE}/inspect"), query(&[("number", "88888")])));
    h.call("numbers_user", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, format!("{BASE}/users/7"));
}

#[tokio::test]
async fn lists() {
    let h = Harness::new().await;
    h.call("numbers_history", json!({"app": "demo", "user_id": 7, "page": 2})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{BASE}/history"), query(&[("userId", "7"), ("page", "2"), ("limit", "20")]))
    );
    h.call("numbers_ledger", json!({"app": "demo", "kind": "ticket"})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{BASE}/ledger"), query(&[("kind", "ticket"), ("page", "1"), ("limit", "20")]))
    );
    h.call("numbers_draws", json!({"app": "demo"})).await;
    assert_eq!((h.last().path, h.last().query), (format!("{BASE}/draws"), query(&[("page", "1"), ("limit", "20")])));
    h.call("numbers_holds", json!({"app": "demo", "kind": "reserved", "limit": 50})).await;
    assert_eq!(
        (h.last().path, h.last().query),
        (format!("{BASE}/holds"), query(&[("kind", "reserved"), ("page", "1"), ("limit", "50")]))
    );
}

#[tokio::test]
async fn inspect_rejects_bad_number() {
    let h = Harness::new().await;
    h.call_error("numbers_inspect", json!({"app": "demo", "number": "12a"})).await;
    h.call_error("numbers_inspect", json!({"app": "demo", "number": ""})).await;
    h.call_error("numbers_inspect", json!({"app": "demo", "number": "1234567890123"})).await;
}

#[tokio::test]
async fn inspect_accepts_short_and_leading_zero_numbers() {
    let h = Harness::new().await;
    // 首位为 0 的号原样传：「007」与「7」是两个号
    for number in ["8", "66", "520", "1314", "0", "007", "012345678901"] {
        h.call("numbers_inspect", json!({"app": "demo", "number": number})).await;
        assert_eq!(h.last().query, query(&[("number", number)]));
    }
}

#[tokio::test]
async fn save_settings_merges_current() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/settings"), current());
    h.call(
        "numbers_save_settings",
        json!({"app": "demo", "cooldown_days": 0, "self_pick": false, "pattern_tiers": {"mirror": null, "len7": 4, "aabb": 1}}),
    )
    .await;
    let body = h.find("PUT", &format!("{BASE}/settings")).body();
    assert_eq!((body["cooldownDays"].clone(), body["selfPick"].clone()), (json!(0), json!(false)));
    assert_eq!(body["freezeDays"], json!(90));
    assert_eq!(body["drawWeights"], json!([70, 20, 7, 2.5, 0.5]));
    assert_eq!(body["boostHours"], json!(12), "整份保存时不能丢掉冷却加速卡的设置");
    assert_eq!(body["patternTiers"], json!({"len7": 4, "aabb": 1}));
    assert!(body.get("updatedBy").is_none() && body.get("updatedAt").is_none());

    h.call("numbers_save_settings", json!({"app": "demo", "draw_weights": [60, 25, 10, 4, 1]})).await;
    let body = h.last().body();
    assert_eq!(body["drawWeights"], json!([60.0, 25.0, 10.0, 4.0, 1.0]));
    assert_eq!(body["patternTiers"], json!({"mirror": 1, "aabb": -1}));

    h.call("numbers_save_settings", json!({"app": "demo", "pattern_tiers": {"mirror": null, "aabb": null}})).await;
    assert!(h.last().body().get("patternTiers").is_none());

    h.call("numbers_save_settings", json!({"app": "demo", "leading_zero": "admin"})).await;
    let body = h.last().body();
    assert_eq!((body["leadingZero"].clone(), body["cooldownDays"].clone()), (json!("admin"), json!(7)));
    h.call_error("numbers_save_settings", json!({"app": "demo", "leading_zero": "maybe"})).await;

    h.call("numbers_save_settings", json!({"app": "demo", "boost_hours": 0})).await;
    let body = h.last().body();
    assert_eq!((body["boostHours"].clone(), body["cooldownDays"].clone()), (json!(0), json!(7)));
    h.call_error("numbers_save_settings", json!({"app": "demo", "boost_hours": 9000})).await;

    h.call_error("numbers_save_settings", json!({"app": "demo"})).await;
    h.call_error("numbers_save_settings", json!({"app": "demo", "pattern_tiers": {"mirror": 7}})).await;
    h.call_error("numbers_save_settings", json!({"app": "demo", "draw_weights": [1, 2, 3]})).await;
}

#[tokio::test]
async fn preview_odds() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/settings"), current());
    h.call("numbers_preview_odds", json!({"app": "demo", "luck": 1.5, "luck_spread": 0.5})).await;
    let body = h.find("POST", &format!("{BASE}/settings/odds")).body();
    assert_eq!(body["luck"], json!(1.5));
    assert_eq!(body["settings"]["luckSpread"], json!(0.5));
    assert_eq!(body["settings"]["drawCandidates"], json!(6));
}

#[tokio::test]
async fn assign_rollback() {
    let h = Harness::new().await;
    h.call(
        "numbers_assign",
        json!({"app": "demo", "user_id": 7, "number": "520520", "force": true, "note": "活动奖励"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("POST", format!("{BASE}/users/7/assign"), json!({"number": "520520", "force": true, "note": "活动奖励"}))
    );
    h.call("numbers_assign", json!({"app": "demo", "user_id": 7, "number": "123456789"})).await;
    assert_eq!(h.last().body(), json!({"number": "123456789", "force": false}));
    h.call("numbers_rollback", json!({"app": "demo", "user_id": 7, "history_id": 3})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{BASE}/users/7/rollback"), json!({"historyId": 3})));
    h.call_error("numbers_rollback", json!({"app": "demo", "user_id": 7, "history_id": 0})).await;
}

#[tokio::test]
async fn assign_error_passthrough() {
    let h = Harness::new().await;
    h.reply_error("POST", &format!("{BASE}/users/7/assign"), 409, 42982, "号码已被使用");
    assert!(
        h.call_error("numbers_assign", json!({"app": "demo", "user_id": 7, "number": "88888"})).await.contains("42982")
    );
}

#[tokio::test]
async fn adjust_rights() {
    let h = Harness::new().await;
    h.call(
        "numbers_adjust_rights",
        json!({"app": "demo", "user_id": 7, "kind": "ticket", "level": 3, "delta": 2, "note": "补发"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{BASE}/users/7/rights"), json!({"kind": "ticket", "level": 3, "delta": 2, "note": "补发"}))
    );
    h.call("numbers_adjust_rights", json!({"app": "demo", "user_id": 7, "kind": "draw", "delta": -1})).await;
    assert_eq!(h.last().body(), json!({"kind": "draw", "level": 0, "delta": -1}));
    h.call("numbers_adjust_rights", json!({"app": "demo", "user_id": 7, "kind": "boost", "delta": 2})).await;
    assert_eq!(h.last().body(), json!({"kind": "boost", "level": 0, "delta": 2}));
    h.call_error("numbers_adjust_rights", json!({"app": "demo", "user_id": 7, "kind": "change", "delta": 0})).await;
    h.call_error("numbers_adjust_rights", json!({"app": "demo", "user_id": 7, "kind": "ticket", "delta": 1})).await;
    h.call_error(
        "numbers_adjust_rights",
        json!({"app": "demo", "user_id": 7, "kind": "change", "level": 2, "delta": 1}),
    )
    .await;
}

#[tokio::test]
async fn reserve_release() {
    let h = Harness::new().await;
    h.call(
        "numbers_reserve",
        json!({"app": "demo", "numbers": ["88888", "66666"], "note": "预留", "expires_at": "2027-01-01T00:00:00+08:00"}),
    )
    .await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        (
            "POST",
            format!("{BASE}/holds"),
            json!({"numbers": ["88888", "66666"], "note": "预留", "expiresAt": "2027-01-01T00:00:00+08:00"})
        )
    );
    h.call("numbers_reserve", json!({"app": "demo", "numbers": ["99999"]})).await;
    assert_eq!(h.last().body(), json!({"numbers": ["99999"]}));
    h.call_error("numbers_reserve", json!({"app": "demo", "numbers": []})).await;
    h.call_error("numbers_reserve", json!({"app": "demo", "numbers": ["09a9"]})).await;
    h.call("numbers_reserve", json!({"app": "demo", "numbers": ["0999"]})).await;
    assert_eq!(h.last().body(), json!({"numbers": ["0999"]}), "首位为 0 的号原样传");
    h.call("numbers_release", json!({"app": "demo", "number": "88888"})).await;
    assert_eq!((h.last().method, h.last().path), ("DELETE".to_owned(), format!("{BASE}/holds/88888")));
}

#[tokio::test]
async fn annotations() {
    let h = Harness::new().await;
    let tools = h.list_tools().await;
    let annotations = |name: &str| {
        tools
            .iter()
            .find(|tool| tool.name == name)
            .and_then(|tool| tool.annotations.clone())
            .unwrap_or_else(|| panic!("{name}"))
    };
    for name in ["numbers_assign", "numbers_rollback", "numbers_adjust_rights", "numbers_release"] {
        assert_eq!(annotations(name).destructive_hint, Some(true), "{name}");
    }
    for name in ["numbers_save_settings", "numbers_reserve", "numbers_preview_odds"] {
        let hints = annotations(name);
        assert_eq!((hints.read_only_hint, hints.idempotent_hint), (Some(false), Some(true)), "{name}");
    }
    assert_eq!(annotations("numbers_overview").read_only_hint, Some(true));
}

/// 本副本里只有 store_create_item 属于已移植的模块（cardkey_generate、invite_update_settings 在其他模块）。
#[tokio::test]
async fn reward_types_include_number_rights() {
    let h = Harness::new().await;
    let tools = h.list_tools().await;
    let tool = tools.iter().find(|tool| tool.name == "store_create_item").expect("store_create_item");
    let schema = serde_json::to_string(&*tool.input_schema).unwrap();
    for kind in ["number_change", "number_ticket", "number_draw", "number_boost"] {
        assert!(schema.contains(kind), "store_create_item 缺少 {kind}");
    }
}

fn rules() -> Value {
    json!([
        {"id": "svip4", "name": "SVIP 四位", "enabled": true, "exclusive": true,
         "match": {"kind": "template", "template": "AABB", "anchor": "full", "lengths": [4]},
         "access": [{"audience": "tier", "tierId": 12, "pick": true, "draw": false, "cost": {"kind": "free"}}],
         "retention": {"mode": "reclaim", "graceDays": 3}},
        {"id": "tail88", "name": "尾号 88", "enabled": true, "exclusive": false,
         "match": {"kind": "tail", "values": ["88"]}, "access": [], "retention": {"mode": "inherit"}},
    ])
}

fn with_rules() -> Value {
    current_with(json!({
        "rules": rules(), "short": {"enabled": true, "lengths": [4], "grant": false, "quotas": [0, 0, 0, 0]},
        "profiles": [], "retention": {"mode": "keep"},
    }))
}

fn rule_ids(body: &Value) -> Vec<Value> {
    body["rules"].as_array().unwrap().iter().map(|rule| rule.get("id").cloned().unwrap_or(Value::Null)).collect()
}

#[tokio::test]
async fn save_settings_keeps_rules() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/settings"), with_rules());
    h.call("numbers_save_settings", json!({"app": "demo", "cooldown_days": 3})).await;
    let body = h.find("PUT", &format!("{BASE}/settings")).body();
    assert_eq!(body["rules"], rules(), "整份保存时不能丢掉号码规则与短号设置");
    assert_eq!(body["short"]["lengths"], json!([4]));
}

#[tokio::test]
async fn rule_crud() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/settings"), with_rules());
    h.call(
        "numbers_upsert_rule",
        json!({"app": "demo", "rule": {"name": "生日号", "enabled": true, "match": {"kind": "birthday", "format": "mmdd"}, "access": []},
               "position": 1}),
    )
    .await;
    let body = h.last().body();
    assert_eq!(rule_ids(&body), vec![Value::Null, json!("svip4"), json!("tail88")]);
    assert_eq!(body["rules"][0]["name"], json!("生日号"));

    h.call("numbers_upsert_rule", json!({"app": "demo", "rule": {"id": "tail88", "name": "尾号 88 改"}})).await;
    let body = h.last().body();
    assert_eq!(rule_ids(&body), vec![json!("svip4"), json!("tail88")]);
    assert_eq!(body["rules"][1]["name"], json!("尾号 88 改"));
    assert_eq!(body["rules"][1]["match"]["values"], json!(["88"]));

    h.call("numbers_move_rule", json!({"app": "demo", "rule_id": "tail88", "position": 1})).await;
    assert_eq!(rule_ids(&h.last().body()), vec![json!("tail88"), json!("svip4")]);
    h.call("numbers_set_rule_enabled", json!({"app": "demo", "rule_id": "svip4", "enabled": false})).await;
    assert_eq!(h.last().body()["rules"][0]["enabled"], json!(false));
    h.call("numbers_delete_rule", json!({"app": "demo", "rule_id": "svip4"})).await;
    assert_eq!(rule_ids(&h.last().body()), vec![json!("tail88")]);
    h.call_error("numbers_delete_rule", json!({"app": "demo", "rule_id": "missing"})).await;

    h.call(
        "numbers_save_rule_settings",
        json!({"app": "demo", "short_lengths": [3, 4], "short_quotas": [0, 0, 10, 100], "retention_mode": "reclaim",
               "retention_grace_days": 7}),
    )
    .await;
    let body = h.last().body();
    assert_eq!(body["short"], json!({"enabled": true, "lengths": [3, 4], "grant": false, "quotas": [0, 0, 10, 100]}));
    assert_eq!(body["retention"], json!({"mode": "reclaim", "graceDays": 7}));
    assert_eq!(body["rules"], rules());
    h.call_error("numbers_save_rule_settings", json!({"app": "demo"})).await;
}

#[tokio::test]
async fn rule_reads_and_admin_actions() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{BASE}/settings"), with_rules());
    let result = h.call("numbers_rules", json!({"app": "demo"})).await;
    assert!(!result.is_null());
    h.call("numbers_preview_rules", json!({"app": "demo", "number": "8899", "user_id": 7})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{BASE}/settings/preview"), json!({"number": "8899", "userId": 7}))
    );
    h.call("numbers_preview_rules", json!({"app": "demo", "rules": []})).await;
    let body = h.last().body();
    assert_eq!(body["settings"]["rules"], json!([]));
    assert_eq!(body["settings"]["cooldownDays"], json!(7));
    for (tool, path) in [("numbers_rule_stats", "/rules/stats"), ("numbers_inventory", "/inventory")] {
        h.call(tool, json!({"app": "demo"})).await;
        assert_eq!((h.last().method, h.last().path), ("GET".to_owned(), format!("{BASE}{path}")));
    }
    h.call("numbers_settings_log", json!({"app": "demo", "page": 2})).await;
    assert_eq!(h.last().query, query(&[("page", "2"), ("limit", "20")]));
    h.call("numbers_reserve_bulk", json!({"app": "demo", "lengths": [3], "note": "预留"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{BASE}/holds/bulk"), json!({"lengths": [3], "note": "预留"}))
    );
    h.call("numbers_sweep_retention", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{BASE}/retention/sweep"));
    h.call("numbers_reclaim", json!({"app": "demo", "user_id": 7, "note": "违规"})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{BASE}/users/7/reclaim"), json!({"note": "违规"})));
    h.call("numbers_reset_cooldown", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, format!("{BASE}/users/7/cooldown/reset"));
    h.call("numbers_exempt_retention", json!({"app": "demo", "user_id": 7})).await;
    assert_eq!(h.last().path, format!("{BASE}/users/7/retention/exempt"));
}

#[tokio::test]
async fn applications() {
    let h = Harness::new().await;
    h.call("numbers_applications", json!({"app": "demo", "status": "pending", "keyword": "520"})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.query),
        (
            "GET",
            format!("{BASE}/applications"),
            query(&[("status", "pending"), ("q", "520"), ("page", "1"), ("limit", "20")])
        )
    );
    h.call("numbers_applications", json!({"app": "demo"})).await;
    assert_eq!(h.last().query, query(&[("page", "1"), ("limit", "20")]));
    h.call("numbers_approve_application", json!({"app": "demo", "application_id": 12})).await;
    assert_eq!((h.last().path, h.last().body()), (format!("{BASE}/applications/12/approve"), json!({})));
    h.call("numbers_reject_application", json!({"app": "demo", "application_id": 12, "reason": "号码保留自用"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{BASE}/applications/12/reject"), json!({"note": "号码保留自用"}))
    );
    h.call_error("numbers_reject_application", json!({"app": "demo", "application_id": 12, "reason": ""})).await;
    h.call("numbers_batch_applications", json!({"app": "demo", "ids": [1, 2], "action": "approve"})).await;
    assert_eq!(
        (h.last().path, h.last().body()),
        (format!("{BASE}/applications/batch"), json!({"ids": [1, 2], "action": "approve"}))
    );
    h.call_error("numbers_batch_applications", json!({"app": "demo", "ids": [1], "action": "reject", "note": " "}))
        .await;
}

#[tokio::test]
async fn save_apply_settings() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/settings"),
        current_with(json!({"short": {"enabled": false, "lengths": [], "grant": false, "quotas": [0, 0, 0, 0],
                                      "apply": {"enabled": false, "lengths": [1, 2, 3, 4], "holdDays": 7, "rejectCooldownHours": 24}}})),
    );
    h.call(
        "numbers_save_rule_settings",
        json!({"app": "demo", "apply_enabled": true, "apply_lengths": [3, 4], "apply_hold_days": 3}),
    )
    .await;
    let req = h.last();
    assert_eq!(req.method, "PUT");
    let sent = req.body();
    assert_eq!(
        sent["short"]["apply"],
        json!({"enabled": true, "lengths": [3, 4], "holdDays": 3, "rejectCooldownHours": 24})
    );
    assert_eq!(sent["short"]["enabled"], json!(false));
    assert_eq!(sent["cooldownDays"], json!(7));
}

#[tokio::test]
async fn save_apply_audience() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/settings"),
        current_with(json!({"short": {"enabled": false, "lengths": [], "grant": false, "quotas": [0, 0, 0, 0],
                                      "apply": {"enabled": true, "lengths": [1, 2, 3, 4], "holdDays": 7,
                                                "rejectCooldownHours": 24, "audience": "tier", "tierId": 2}}})),
    );
    h.call("numbers_save_rule_settings", json!({"app": "demo", "apply_audience": "member"})).await;
    assert_eq!(
        h.last().body()["short"]["apply"],
        json!({"enabled": true, "lengths": [1, 2, 3, 4], "holdDays": 7, "rejectCooldownHours": 24, "audience": "member"})
    );
    h.call("numbers_save_rule_settings", json!({"app": "demo", "apply_audience": "tier", "apply_tier_id": 5})).await;
    let apply = h.last().body()["short"]["apply"].clone();
    assert_eq!(apply["audience"], json!("tier"));
    assert_eq!(apply["tierId"], json!(5));
}
