//! 组织模块。

mod common;

use aegis_mcp::toolkit::Kind;
use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/system";
const ORG: &str = "11111111-1111-4111-8111-111111111111";
const A: &str = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const B: &str = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";

fn at(rest: &str) -> String {
    format!("{BASE}/organizations/{ORG}{rest}")
}

fn org_reply() -> Value {
    json!({
        "organization": {
            "id": ORG, "expiresAt": "2027-01-01T00:00:00Z",
            "contact": {"name": "张三", "email": "a@example.com", "phone": "1"},
            "quota": {"memberLimit": 100, "deptLimit": 20, "appLimit": 5},
            "rules": {
                "employeeNo": {"auto": true, "prefix": "E", "digits": 4}, "leaderManage": true,
                "inviteExpireDays": 7, "allowSelfLeave": true, "memberVisibility": "all"
            }
        },
        "access": {}
    })
}

#[tokio::test]
async fn list_and_my_todo_filters() {
    let h = Harness::new().await;
    h.call("organizations_list", json!({"status": "expiring", "root_only": true, "parent_id": A})).await;
    let request = h.last();
    assert_eq!(request.path, format!("{BASE}/organizations"));
    assert_eq!(request.query["status"], "expiring");
    assert_eq!(request.query["rootOnly"], "true");
    assert_eq!(request.query["parentId"], A);
    assert!(!request.query.contains_key("onlyMine"));
    h.call("organizations_my_approvals", json!({"folder": "pending"})).await;
    assert_eq!(h.last().path, format!("{BASE}/org-approvals"));
    assert_eq!(h.last().query["box"], "pending");
}

#[tokio::test]
async fn ids_must_be_uuids() {
    let h = Harness::new().await;
    h.call_error("organizations_get", json!({"org_id": "研发中心"})).await;
    h.call_error("organizations_move", json!({"org_id": ORG, "parent_id": "root"})).await;
    assert!(h.requests().iter().all(|request| !request.path.contains("organizations")));
}

#[tokio::test]
async fn create_maps_nested_input() {
    let h = Harness::new().await;
    h.call(
        "organizations_create",
        json!({
            "name": "总部", "contact_name": "李四", "logo_url": "https://e.com/a.png",
            "member_limit": 10, "dept_limit": 5, "app_limit": 1,
            "copy_from": {"org_id": A, "roles": false},
            "departments": [{"name": "研发", "children": [{"name": "后端", "kind": "team"}]}]
        }),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({
            "name": "总部", "contact": {"name": "李四"}, "logoURL": "https://e.com/a.png",
            "quota": {"memberLimit": 10, "deptLimit": 5, "appLimit": 1},
            "copyFrom": {"orgId": A, "departments": true, "positions": true, "roles": false, "approvalChains": true},
            "departments": [{"name": "研发", "children": [{"name": "后端", "kind": "team"}]}]
        })
    );
    let text = h.call_error("organizations_create", json!({"name": "x", "member_limit": 1})).await;
    assert!(text.contains("一起给"), "{text}");
}

#[tokio::test]
async fn update_merges_contact_and_rejects_empty() {
    let h = Harness::new().await;
    h.reply("GET", &at(""), org_reply());
    h.call("organizations_update", json!({"org_id": ORG, "description": "", "contact_phone": "2"})).await;
    assert_eq!(
        h.find("PUT", &at("")).body(),
        json!({"description": "", "contact": {"name": "张三", "email": "a@example.com", "phone": "2"}})
    );
    let text = h.call_error("organizations_update", json!({"org_id": ORG})).await;
    assert!(text.contains("没有要修改的内容"), "{text}");
}

#[tokio::test]
async fn quota_keeps_or_clears_expiry() {
    let h = Harness::new().await;
    h.reply("GET", &at(""), org_reply());
    h.call("organizations_set_quota", json!({"org_id": ORG, "member_limit": 200})).await;
    assert_eq!(
        h.last().body(),
        json!({"memberLimit": 200, "deptLimit": 20, "appLimit": 5, "expiresAt": "2027-01-01T00:00:00Z"})
    );
    h.call("organizations_set_quota", json!({"org_id": ORG, "expires_at": ""})).await;
    let body = h.last().body();
    assert!(body.as_object().unwrap().contains_key("expiresAt"));
    assert_eq!(body["expiresAt"], Value::Null);
    assert_eq!(body["memberLimit"], 100);
}

#[tokio::test]
async fn rules_merge_into_current() {
    let h = Harness::new().await;
    h.reply("GET", &at(""), org_reply());
    h.call(
        "organizations_set_rules",
        json!({"org_id": ORG, "employee_no_digits": 6, "allow_self_leave": false, "member_visibility": "dept"}),
    )
    .await;
    assert_eq!(h.last().method, "PUT");
    assert_eq!(
        h.last().body(),
        json!({
            "employeeNo": {"auto": true, "prefix": "E", "digits": 6}, "leaderManage": true,
            "inviteExpireDays": 7, "allowSelfLeave": false, "memberVisibility": "dept"
        })
    );
    h.call_error("organizations_set_rules", json!({"org_id": ORG})).await;
}

#[tokio::test]
async fn organization_lifecycle_paths() {
    let h = Harness::new().await;
    h.call("organizations_set_status", json!({"org_id": ORG, "status": "suspended", "reason": "欠费"})).await;
    assert_eq!(h.find("POST", &at("/status")).body(), json!({"status": "suspended", "reason": "欠费"}));
    h.call("organizations_batch_set_status", json!({"org_ids": [ORG, A], "status": "active"})).await;
    assert_eq!(h.last().path, format!("{BASE}/organizations/batch-status"));
    assert_eq!(h.last().body(), json!({"orgIds": [ORG, A], "status": "active"}));
    h.call("organizations_move", json!({"org_id": ORG, "parent_id": ""})).await;
    assert_eq!(h.last().body(), json!({"parentId": ""}));
    h.call("organizations_transfer", json!({"org_id": ORG, "new_owner_admin_id": 9})).await;
    assert_eq!(h.last().body(), json!({"newOwnerAdminId": 9}));
    h.call("organizations_delete", json!({"org_id": ORG})).await;
    assert_eq!((h.last().method.as_str(), h.last().path), ("DELETE", at("")));
}

#[tokio::test]
async fn departments() {
    let h = Harness::new().await;
    h.call("organizations_batch_create_departments", json!({"org_id": ORG, "items": [{"name": "市场"}]})).await;
    assert_eq!(h.find("POST", &at("/departments/batch")).body(), json!({"items": [{"name": "市场"}]}));
    h.call("organizations_move_department", json!({"org_id": ORG, "dept_id": A, "parent_id": "", "position": 0})).await;
    assert_eq!(h.find("PUT", &at(&format!("/departments/{A}/move"))).body(), json!({"parentId": "", "position": 0}));
    h.call("organizations_merge_department", json!({"org_id": ORG, "dept_id": A, "target_id": B})).await;
    assert_eq!(h.last().body(), json!({"targetId": B}));
    h.call_error("organizations_merge_department", json!({"org_id": ORG, "dept_id": A, "target_id": A})).await;
    h.call("organizations_delete_department", json!({"org_id": ORG, "dept_id": A, "strategy": "reparent"})).await;
    assert_eq!(h.last().query["strategy"], "reparent");
    h.call_error("organizations_delete_department", json!({"org_id": ORG, "dept_id": A})).await;
    h.call("organizations_update_department", json!({"org_id": ORG, "dept_id": A, "clear_leader": true})).await;
    assert_eq!(h.last().body(), json!({"clearLeader": true}));
    let text = h
        .call_error(
            "organizations_update_department",
            json!({"org_id": ORG, "dept_id": A, "leader_id": 3, "clear_leader": true}),
        )
        .await;
    assert!(text.contains("不能同时给"), "{text}");
}

#[tokio::test]
async fn department_member_profile() {
    let h = Harness::new().await;
    h.call(
        "organizations_set_department_member",
        json!({"org_id": ORG, "dept_id": A, "admin_id": 7, "position_id": "", "delegate_to": 8,
               "delegate_expires_at": "2027-01-01T00:00:00Z"}),
    )
    .await;
    assert_eq!(h.last().path, at(&format!("/departments/{A}/members/7")));
    assert_eq!(
        h.last().body(),
        json!({"positionId": "", "delegateTo": 8, "delegateExpiresAt": "2027-01-01T00:00:00Z"})
    );
}

#[tokio::test]
async fn members_batch_checks_action_fields() {
    let h = Harness::new().await;
    let text =
        h.call_error("organizations_batch_members", json!({"org_id": ORG, "action": "role", "admin_ids": [1]})).await;
    assert!(text.contains("org_role"), "{text}");
    h.call(
        "organizations_batch_members",
        json!({"org_id": ORG, "action": "departments", "admin_ids": [1, 2], "dept_ids": [A], "replace": false,
               "status": "active"}),
    )
    .await;
    assert_eq!(h.last().path, at("/members/batch"));
    assert_eq!(h.last().body(), json!({"action": "departments", "adminIds": [1, 2], "deptIds": [A], "replace": false}));
}

#[tokio::test]
async fn gated_result_is_passed_through() {
    let h = Harness::new().await;
    h.reply("POST", &at("/members"), json!({"approval": {"id": A, "status": "pending"}}));
    let data = h.call("organizations_add_member", json!({"org_id": ORG, "admin_id": 5, "dept_ids": [A]})).await;
    assert_eq!(data["approval"]["status"], "pending");
    assert_eq!(h.last().body(), json!({"adminId": 5, "deptIds": [A]}));
}

#[tokio::test]
async fn invitations_use_action_paths() {
    let h = Harness::new().await;
    h.call("organizations_resend_invitation", json!({"org_id": ORG, "invite_id": A})).await;
    assert_eq!(h.last().path, at(&format!("/invitations/{A}/resend")));
    h.call("organizations_cancel_invitation", json!({"org_id": ORG, "invite_id": A})).await;
    assert_eq!(h.last().path, at(&format!("/invitations/{A}/cancel")));
    h.call("organizations_respond_invitation", json!({"invite_id": A, "action": "accepted"})).await;
    assert_eq!(h.last().path, format!("{BASE}/org-invitations/{A}/accepted"));
}

#[tokio::test]
async fn save_tools_merge_when_updating() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &at("/positions"),
        json!([{"id": A, "name": "工程师", "code": "P1", "level": 3, "description": "x"}]),
    );
    h.call("organizations_save_position", json!({"org_id": ORG, "position_id": A, "level": 4})).await;
    assert_eq!(h.last().path, at(&format!("/positions/{A}")));
    assert_eq!(h.last().body(), json!({"name": "工程师", "level": 4, "description": "x"}));
    let text = h.call_error("organizations_save_position", json!({"org_id": ORG, "position_id": B, "level": 1})).await;
    assert!(text.contains("没有岗位"), "{text}");
    let text = h.call_error("organizations_save_position", json!({"org_id": ORG, "level": 1})).await;
    assert!(text.contains("新建需要 name"), "{text}");

    h.reply(
        "GET",
        &at("/roles"),
        json!({"roles": [{"id": A, "name": "审计", "description": "", "permissions": ["org:read"], "isDefault": true}],
               "builtinCounts": {}}),
    );
    h.call("organizations_save_role", json!({"org_id": ORG, "role_id": A, "name": "审计员"})).await;
    assert_eq!(
        h.last().body(),
        json!({"name": "审计员", "description": "", "permissions": ["org:read"], "isDefault": true})
    );

    h.reply(
        "GET",
        &at("/collab-groups"),
        json!([{"id": A, "name": "项目", "description": "", "departments": [{"id": B, "name": "研发"}],
                "permissions": ["org:dept:read"]}]),
    );
    h.call("organizations_save_collab_group", json!({"org_id": ORG, "group_id": A, "description": "d"})).await;
    assert_eq!(
        h.last().body(),
        json!({"name": "项目", "description": "d", "deptIds": [B], "permissions": ["org:dept:read"]})
    );
}

#[tokio::test]
async fn revoke_scope_is_explicit() {
    let h = Harness::new().await;
    let args = |scope: &str| json!({"org_id": ORG, "role_id": A, "admin_id": 7, "scope": scope});
    h.call("organizations_revoke_role", args("all")).await;
    assert_eq!(h.last().path, at(&format!("/roles/{A}/grants/7")));
    assert!(h.last().query.is_empty());
    h.call("organizations_revoke_role", args("org")).await;
    assert_eq!(h.last().query["scopeDeptId"], "org");
    h.call("organizations_revoke_role", args(B)).await;
    assert_eq!(h.last().query["scopeDeptId"], B);
    h.call_error("organizations_revoke_role", json!({"org_id": ORG, "role_id": A, "admin_id": 7})).await;
}

#[tokio::test]
async fn approval_chains_and_decisions() {
    let h = Harness::new().await;
    h.call(
        "organizations_save_approval_chain",
        json!({"org_id": ORG, "name": "入职", "trigger_type": "member_join",
               "steps": [{"approver_type": "leader"}, {"approver_type": "admin", "approver_id": 3}]}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"name": "入职", "triggerType": "member_join",
               "steps": [{"approverType": "leader"}, {"approverType": "admin", "approverId": 3}]})
    );
    let text = h
        .call_error(
            "organizations_save_approval_chain",
            json!({"org_id": ORG, "chain_id": A, "steps": [{"approver_type": "position"}]}),
        )
        .await;
    assert!(text.contains("position_id"), "{text}");
    h.call("organizations_save_approval_chain", json!({"org_id": ORG, "chain_id": A, "is_active": false})).await;
    assert_eq!((h.last().method.as_str(), h.last().body()), ("PUT", json!({"isActive": false})));
    h.call("organizations_decide_approval", json!({"approval_id": A, "action": "rejected", "comment": "不行"})).await;
    assert_eq!(h.last().path, format!("{BASE}/org-approvals/{A}/decision"));
    assert_eq!(h.last().body(), json!({"action": "rejected", "comment": "不行"}));
    h.call("organizations_retry_approval", json!({"org_id": ORG, "approval_id": A})).await;
    assert_eq!(h.last().path, at(&format!("/approvals/{A}/retry")));
}

#[tokio::test]
async fn apps_accept_app_key() {
    let h = Harness::new().await;
    h.call("organizations_bind_app", json!({"org_id": ORG, "app": "demo", "owned": false})).await;
    assert_eq!(h.find("POST", &at("/apps")).body(), json!({"appId": 42, "owned": false}));
    h.call("organizations_unbind_app", json!({"org_id": ORG, "app": "demo"})).await;
    assert_eq!(h.last().path, at("/apps/42"));
}

#[tokio::test]
async fn irreversible_tools_are_destructive() {
    let h = Harness::new().await;
    let mut destructive: Vec<String> = h
        .list_tools()
        .await
        .iter()
        .filter(|tool| tool.name.starts_with("organizations_") && Kind::of(tool) == Some(Kind::Destructive))
        .map(|tool| tool.name.trim_start_matches("organizations_").to_owned())
        .collect();
    destructive.sort();
    assert_eq!(
        destructive,
        [
            "batch_members",
            "batch_set_status",
            "cancel_invitation",
            "decide_approval",
            "delete",
            "delete_approval_chain",
            "delete_collab_group",
            "delete_department",
            "delete_position",
            "delete_role",
            "leave",
            "merge_department",
            "remove_department_member",
            "remove_member",
            "respond_invitation",
            "retry_approval",
            "revoke_role",
            "set_status",
            "transfer",
            "unbind_app",
            "withdraw_approval",
        ]
    );
}
