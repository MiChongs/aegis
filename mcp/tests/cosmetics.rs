//! 个性装扮模块。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const B: &str = "/api/admin/apps/demo/cosmetics";

fn query(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
    pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect()
}

fn item() -> Value {
    json!({
        "id": 7, "slot": "avatar_frame", "code": "halo", "name": "鎏金光环", "rarity": "legendary", "description": "",
        "series": "", "status": "active", "unlock": {"mode": "vip", "tierIds": [2]}, "revision": 1, "sortOrder": 10, "hidden": false,
    })
}

#[tokio::test]
async fn catalog_settings() {
    let h = Harness::new().await;
    h.call("cosmetics_catalog", json!({"app": "demo"})).await;
    assert_eq!(h.last().path, format!("{B}/catalog"));
    h.call("cosmetics_save_settings", json!({"app": "demo", "enabled": true, "badge_slots": 4})).await;
    let req = h.last();
    assert_eq!(
        (req.method.as_str(), req.path.clone(), req.body()),
        ("PUT", format!("{B}/settings"), json!({"enabled": true, "badgeSlots": 4}))
    );
}

#[tokio::test]
async fn create_and_update() {
    let h = Harness::new().await;
    h.call(
        "cosmetics_create_item",
        json!({"app": "demo", "slot": "badge", "code": "founder", "name": "元老",
               "unlock_mode": "level", "min_level": 10, "template": "badge_text"}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.clone()), ("POST", format!("{B}/items")));
    assert_eq!(
        req.body(),
        json!({"slot": "badge", "code": "founder", "name": "元老", "rarity": "common", "hidden": false,
               "template": "badge_text", "unlock": {"mode": "level", "minLevel": 10}})
    );
    h.call_error("cosmetics_create_item", json!({"app": "demo", "slot": "hat", "code": "x", "name": "x"})).await;

    h.reply("GET", &format!("{B}/items/7"), item());
    h.call(
        "cosmetics_update_item",
        json!({"app": "demo", "item_id": 7, "name": "新名字", "min_level": 3, "unlock_mode": "level"}),
    )
    .await;
    let sent = h.find("PUT", &format!("{B}/items/7")).body();
    assert_eq!(sent["name"], "新名字");
    assert_eq!(sent["code"], "halo");
    assert_eq!(sent["unlock"], json!({"mode": "level", "tierIds": [2], "minLevel": 3}));
}

#[tokio::test]
async fn design_flow() {
    let h = Harness::new().await;
    h.call("cosmetics_save_draft", json!({"app": "demo", "item_id": 7, "design": {"version": 1, "layers": []}})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path), ("PUT", format!("{B}/items/7/draft")));
    h.call("cosmetics_publish", json!({"app": "demo", "item_id": 7, "note": "首发"})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{B}/items/7/publish"), json!({"note": "首发"})));
    h.call("cosmetics_restore_revision", json!({"app": "demo", "item_id": 7, "revision": 2})).await;
    assert_eq!(h.last().path, format!("{B}/items/7/revisions/2/restore"));
    h.call("cosmetics_set_status", json!({"app": "demo", "item_id": 7, "status": "archived"})).await;
    assert_eq!(h.last().body(), json!({"status": "archived"}));
}

#[tokio::test]
async fn users() {
    let h = Harness::new().await;
    h.call("cosmetics_grant", json!({"app": "demo", "user_id": 3, "item_id": 7, "days": 30})).await;
    let req = h.last();
    assert_eq!(
        (req.path.clone(), req.body()),
        (format!("{B}/users/3/grant"), json!({"cosmeticId": 7, "days": 30, "equip": false}))
    );
    h.call("cosmetics_grant", json!({"app": "demo", "user_id": 3, "item_id": 8, "equip": true})).await;
    assert_eq!(h.last().body(), json!({"cosmeticId": 8, "days": 0, "equip": true}));
    h.call("cosmetics_revoke", json!({"app": "demo", "user_id": 3, "ownership_id": 9, "reason": "误发"})).await;
    let req = h.last();
    assert_eq!((req.path.clone(), req.body()), (format!("{B}/users/3/ownerships/9/revoke"), json!({"reason": "误发"})));
    h.call("cosmetics_unequip", json!({"app": "demo", "user_id": 3, "slot": "badge", "position": 1})).await;
    assert_eq!(h.last().body(), json!({"slot": "badge", "position": 1}));
    h.call("cosmetics_ownerships", json!({"app": "demo", "item_id": 7, "state": "live"})).await;
    assert_eq!(h.last().query, query(&[("cosmeticId", "7"), ("state", "live"), ("page", "1"), ("limit", "50")]));
}
