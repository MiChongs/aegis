//! 组织：目录与汇总、组织增改删、状态 / 层级 / 转让 / 配额 / 规则、部门与汇报线、成员与权限解释、邀请、岗位、自定义角色与授予、审批流程与审批、应用绑定、协作组、操作日志。
//!
//! 实体一律用 UUID 定位，只有管理员与应用是数字 ID。「整体覆盖」的保存接口（配额、规则、岗位、角色、协作组）先读后合并。
//! 架构的导入导出是 xlsx 文件，不提供工具。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{
    AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, app_id_of, field, is_query_blank, kind, merge,
    non_empty,
};
use crate::{body, fail, path, q, routes};

routes! {
    METADATA = GET "/api/admin/system/org-metadata";
    SUMMARY = GET "/api/admin/system/organizations/summary";
    ORGS = GET "/api/admin/system/organizations";
    TREE = GET "/api/admin/system/organizations/tree";
    BATCH_STATUS = POST "/api/admin/system/organizations/batch-status";
    ORG_CREATE = POST "/api/admin/system/organizations";
    ORG = GET "/api/admin/system/organizations/:orgId";
    ORG_UPDATE = PUT "/api/admin/system/organizations/:orgId";
    ORG_DELETE = DELETE "/api/admin/system/organizations/:orgId";
    ORG_STATUS = POST "/api/admin/system/organizations/:orgId/status";
    ORG_MOVE = POST "/api/admin/system/organizations/:orgId/move";
    ORG_TRANSFER = POST "/api/admin/system/organizations/:orgId/transfer";
    ORG_QUOTA = PUT "/api/admin/system/organizations/:orgId/quota";
    ORG_RULES = PUT "/api/admin/system/organizations/:orgId/rules";
    ORG_LEAVE = POST "/api/admin/system/organizations/:orgId/leave";
    OVERVIEW = GET "/api/admin/system/organizations/:orgId/overview";
    ACTIVITY = GET "/api/admin/system/organizations/:orgId/activity";

    DEPTS = GET "/api/admin/system/organizations/:orgId/departments";
    DEPT = GET "/api/admin/system/organizations/:orgId/departments/:deptId";
    DEPT_CREATE = POST "/api/admin/system/organizations/:orgId/departments";
    DEPT_BATCH = POST "/api/admin/system/organizations/:orgId/departments/batch";
    DEPT_UPDATE = PUT "/api/admin/system/organizations/:orgId/departments/:deptId";
    DEPT_MOVE = PUT "/api/admin/system/organizations/:orgId/departments/:deptId/move";
    DEPT_MERGE = POST "/api/admin/system/organizations/:orgId/departments/:deptId/merge";
    DEPT_DELETE = DELETE "/api/admin/system/organizations/:orgId/departments/:deptId";
    DEPT_MEMBERS = GET "/api/admin/system/organizations/:orgId/departments/:deptId/members";
    DEPT_MEMBERS_ADD = POST "/api/admin/system/organizations/:orgId/departments/:deptId/members";
    DEPT_MEMBER_SET = PUT "/api/admin/system/organizations/:orgId/departments/:deptId/members/:adminId";
    DEPT_MEMBER_REMOVE = DELETE "/api/admin/system/organizations/:orgId/departments/:deptId/members/:adminId";
    REPORTING_LINES = GET "/api/admin/system/organizations/:orgId/reporting-lines";

    MEMBERS = GET "/api/admin/system/organizations/:orgId/members";
    MEMBER = GET "/api/admin/system/organizations/:orgId/members/:adminId";
    MEMBER_ACCESS = GET "/api/admin/system/organizations/:orgId/members/:adminId/access";
    MEMBER_ADD = POST "/api/admin/system/organizations/:orgId/members";
    MEMBER_UPDATE = PUT "/api/admin/system/organizations/:orgId/members/:adminId";
    MEMBER_REMOVE = DELETE "/api/admin/system/organizations/:orgId/members/:adminId";
    MEMBERS_BATCH = POST "/api/admin/system/organizations/:orgId/members/batch";
    MEMBER_DEPTS = PUT "/api/admin/system/organizations/:orgId/members/:adminId/departments";
    ASSIGNABLE_ADMINS = GET "/api/admin/system/organizations/:orgId/assignable-admins";

    INVITATIONS = GET "/api/admin/system/organizations/:orgId/invitations";
    INVITE = POST "/api/admin/system/organizations/:orgId/invitations";
    INVITATION_MANAGE = POST "/api/admin/system/organizations/:orgId/invitations/:inviteId/:action";
    MY_INVITATIONS = GET "/api/admin/system/org-invitations";
    INVITATION_RESPOND = POST "/api/admin/system/org-invitations/:inviteId/:action";

    POSITIONS = GET "/api/admin/system/organizations/:orgId/positions";
    POSITION_CREATE = POST "/api/admin/system/organizations/:orgId/positions";
    POSITION_UPDATE = PUT "/api/admin/system/organizations/:orgId/positions/:posId";
    POSITION_DELETE = DELETE "/api/admin/system/organizations/:orgId/positions/:posId";
    ROLES = GET "/api/admin/system/organizations/:orgId/roles";
    ROLE_CREATE = POST "/api/admin/system/organizations/:orgId/roles";
    ROLE_UPDATE = PUT "/api/admin/system/organizations/:orgId/roles/:roleId";
    ROLE_DELETE = DELETE "/api/admin/system/organizations/:orgId/roles/:roleId";
    ROLE_GRANTS = GET "/api/admin/system/organizations/:orgId/roles/:roleId/grants";
    ROLE_GRANT = POST "/api/admin/system/organizations/:orgId/roles/:roleId/grants";
    ROLE_REVOKE = DELETE "/api/admin/system/organizations/:orgId/roles/:roleId/grants/:adminId";

    CHAINS = GET "/api/admin/system/organizations/:orgId/approval-chains";
    CHAIN_CREATE = POST "/api/admin/system/organizations/:orgId/approval-chains";
    CHAIN_UPDATE = PUT "/api/admin/system/organizations/:orgId/approval-chains/:chainId";
    CHAIN_DELETE = DELETE "/api/admin/system/organizations/:orgId/approval-chains/:chainId";
    APPROVALS = GET "/api/admin/system/organizations/:orgId/approvals";
    APPROVAL = GET "/api/admin/system/organizations/:orgId/approvals/:instanceId";
    APPROVAL_REASSIGN = POST "/api/admin/system/organizations/:orgId/approvals/:instanceId/reassign";
    APPROVAL_RETRY = POST "/api/admin/system/organizations/:orgId/approvals/:instanceId/retry";
    MY_APPROVALS = GET "/api/admin/system/org-approvals";
    APPROVAL_DECIDE = POST "/api/admin/system/org-approvals/:instanceId/decision";
    APPROVAL_WITHDRAW = POST "/api/admin/system/org-approvals/:instanceId/withdraw";

    APPS = GET "/api/admin/system/organizations/:orgId/apps";
    BINDABLE_APPS = GET "/api/admin/system/organizations/:orgId/bindable-apps";
    APP_BIND = POST "/api/admin/system/organizations/:orgId/apps";
    APP_UNBIND = DELETE "/api/admin/system/organizations/:orgId/apps/:appId";
    COLLABS = GET "/api/admin/system/organizations/:orgId/collab-groups";
    COLLAB_CREATE = POST "/api/admin/system/organizations/:orgId/collab-groups";
    COLLAB_UPDATE = PUT "/api/admin/system/organizations/:orgId/collab-groups/:groupId";
    COLLAB_DELETE = DELETE "/api/admin/system/organizations/:orgId/collab-groups/:groupId";
}

const UUID: &str = "^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$";
const UUID_OR_EMPTY: &str = "^([0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})?$";
const REVOKE_SCOPE: &str = "^(all|org|[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})$";

/// 组织当前的资料（改配额、规则、联系人前先读）。
async fn organization(org_id: &str) -> Result<Value, ToolError> {
    let data = ORG.at(path! {"orgId" => org_id}).await?;
    match field(&data, "organization") {
        Value::Null => fail!("没有读到组织 {org_id} 的资料"),
        found => Ok(found.clone()),
    }
}

/// 列表里按 id 找一项。
fn item_of<'a>(items: &'a Value, id: &str, label: &str) -> Result<&'a Value, ToolError> {
    let found = items
        .as_array()
        .into_iter()
        .flatten()
        .find(|item| field(item, "id").as_str().is_some_and(|value| value.eq_ignore_ascii_case(id)));
    found.ok_or_else(|| ToolError::new(format!("这个组织里没有{label} {id}")))
}

/// 只取这几个字段。
fn pick(value: &Value, names: &[&str]) -> Value {
    names.iter().map(|name| ((*name).to_owned(), field(value, name).clone())).collect::<Map<_, _>>().into()
}

/// `body!` 的结果取成对象。
fn object(value: Value) -> Map<String, Value> {
    match value {
        Value::Object(map) => map,
        _ => Map::new(),
    }
}

/// 修改时至少要给一个字段。
fn ensure_changes(body: &Value) -> Result<(), ToolError> {
    if is_query_blank(body) {
        fail!("没有要修改的内容");
    }
    Ok(())
}

/// 新建时的必填字段。
fn require_new(fields: &[(&str, bool)]) -> Result<(), ToolError> {
    let missing: Vec<&str> = fields.iter().filter(|(_, given)| !given).map(|(name, _)| *name).collect();
    if !missing.is_empty() {
        fail!("新建需要 {}", missing.join("、"));
    }
    Ok(())
}

/// 两个参数不能同时给。
fn exclusive(a: &str, has_a: bool, b: &str, has_b: bool) -> Result<(), ToolError> {
    if has_a && has_b {
        fail!("{a} 与 {b} 不能同时给");
    }
    Ok(())
}

/// 联系人里给了的字段；都没给为 None。
fn contact_of(name: Option<String>, email: Option<String>, phone: Option<String>) -> Option<Map<String, Value>> {
    let contact = object(body! {"name" => name, "email" => email, "phone" => phone});
    (!contact.is_empty()).then_some(contact)
}

/// 审批步骤转成请求体，并检查审批人类型要求的字段。
fn step_body(step: ApprovalStepInput) -> Result<Value, ToolError> {
    let missing = match step.approver_type.as_str() {
        "admin" if step.approver_id.is_none() => "approver_id",
        "position" if step.position_id.is_none() => "position_id",
        "org_role" if step.approver_role.is_none() => "approver_role",
        _ => "",
    };
    if !missing.is_empty() {
        fail!("approver_type={} 的步骤需要 {missing}", step.approver_type);
    }
    Ok(body! {
        "name" => step.name, "approverType" => step.approver_type, "approverId" => step.approver_id,
        "positionId" => step.position_id, "approverRole" => step.approver_role,
    })
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OrgParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeptParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MemberParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeptMemberParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListParams {
    /// 按名称或组织代码搜索
    #[serde(default)]
    pub keyword: String,
    /// 状态：active 正常 / suspended 停用 / archived 归档 / expired 已到期 / expiring 30 天内到期 / near_quota 成员数达到配额九成
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "suspended", "archived", "expired", "expiring", "near_quota", null]))]
    pub status: Option<String>,
    /// 组织类型，取值见 organizations_metadata 的 orgKinds
    #[serde(default)]
    pub kind: String,
    /// 只看这个组织的直接下级
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub parent_id: Option<String>,
    /// 只看顶级组织
    #[serde(default)]
    pub root_only: Option<bool>,
    /// 只看我加入的组织
    #[serde(default)]
    pub only_mine: Option<bool>,
    /// 排序：留空按层级 / name 名称 / created 创建时间 / members 成员数 / expires 到期时间
    #[serde(default)]
    #[schemars(extend("enum" = ["", "name", "created", "members", "expires"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

/// 一个要建的部门，可嵌套。
#[derive(Debug, Serialize, Deserialize, JsonSchema)]
pub struct DeptOutline {
    /// 部门名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 部门类型，取值见 organizations_metadata 的 deptKinds
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub kind: Option<String>,
    /// 下级部门
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub children: Vec<DeptOutline>,
}

/// 从另一个组织复制哪些架构（不含成员）。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct CopyFromInput {
    /// 来源组织 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 复制部门
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub departments: bool,
    /// 复制岗位
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub positions: bool,
    /// 复制自定义角色
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub roles: bool,
    /// 复制审批流程
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub approval_chains: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    /// 组织名称；组织代码由系统生成
    #[schemars(length(min = 1))]
    pub name: String,
    /// 组织类型，取值见 organizations_metadata 的 orgKinds
    #[serde(default)]
    pub kind: Option<String>,
    /// 上级组织 ID；不给则建顶级组织（需要平台级 org:create）
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub parent_id: Option<String>,
    /// 组织说明
    #[serde(default)]
    pub description: Option<String>,
    /// Logo 地址
    #[serde(default)]
    pub logo_url: Option<String>,
    /// 行业
    #[serde(default)]
    pub industry: Option<String>,
    /// 地区
    #[serde(default)]
    pub region: Option<String>,
    /// 联系人
    #[serde(default)]
    pub contact_name: Option<String>,
    /// 联系邮箱
    #[serde(default)]
    pub contact_email: Option<String>,
    /// 联系电话
    #[serde(default)]
    pub contact_phone: Option<String>,
    /// 所有者的管理员 ID；不给则是当前管理员，指定他人需要平台级 org:transfer
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub owner_admin_id: Option<i64>,
    /// 成员数上限；三项配额要给就一起给，需要平台级 org:quota
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub member_limit: Option<i64>,
    /// 部门数上限；三项配额要给就一起给，需要平台级 org:quota
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub dept_limit: Option<i64>,
    /// 应用数上限；三项配额要给就一起给，需要平台级 org:quota
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub app_limit: Option<i64>,
    /// 到期时间，ISO 8601；留空长期有效
    #[serde(default)]
    pub expires_at: IsoTime,
    /// 复制另一个组织的架构（不含成员）
    #[serde(default)]
    pub copy_from: Option<CopyFromInput>,
    /// 同时建好的初始部门，可嵌套
    #[serde(default)]
    pub departments: Option<Vec<DeptOutline>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 组织名称
    #[serde(default)]
    pub name: Option<String>,
    /// 组织类型，取值见 organizations_metadata 的 orgKinds
    #[serde(default)]
    pub kind: Option<String>,
    /// 组织说明，空串清空
    #[serde(default)]
    pub description: Option<String>,
    /// Logo 地址，空串清空
    #[serde(default)]
    pub logo_url: Option<String>,
    /// 行业，空串清空
    #[serde(default)]
    pub industry: Option<String>,
    /// 地区，空串清空
    #[serde(default)]
    pub region: Option<String>,
    /// 联系人，空串清空
    #[serde(default)]
    pub contact_name: Option<String>,
    /// 联系邮箱，空串清空
    #[serde(default)]
    pub contact_email: Option<String>,
    /// 联系电话，空串清空
    #[serde(default)]
    pub contact_phone: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 目标状态：active 恢复 / suspended 停用 / archived 归档
    #[schemars(extend("enum" = ["active", "suspended", "archived"]))]
    pub status: String,
    /// 原因，会展示给组织成员
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchStatusParams {
    /// 组织 ID 列表（UUID）
    #[schemars(length(min = 1, max = 200), inner(regex(pattern = UUID)))]
    pub org_ids: Vec<String>,
    /// 目标状态：active 恢复 / suspended 停用 / archived 归档
    #[schemars(extend("enum" = ["active", "suspended", "archived"]))]
    pub status: String,
    /// 原因，会展示给组织成员
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MoveParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 新的上级组织 ID（UUID）；空串移为顶级组织
    #[schemars(regex(pattern = UUID_OR_EMPTY))]
    pub parent_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TransferParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 新所有者的管理员 ID
    #[schemars(range(min = 1))]
    pub new_owner_admin_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct QuotaParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 成员数上限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub member_limit: Option<i64>,
    /// 部门数上限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub dept_limit: Option<i64>,
    /// 应用数上限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub app_limit: Option<i64>,
    /// 到期时间，ISO 8601；空串改为长期有效，不给则不变
    #[serde(default)]
    pub expires_at: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RulesParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 加入时自动发放工号
    #[serde(default)]
    pub employee_no_auto: Option<bool>,
    /// 工号前缀
    #[serde(default)]
    pub employee_no_prefix: Option<String>,
    /// 工号流水的补零位数
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub employee_no_digits: Option<i64>,
    /// 部门负责人（及其代理人）自动拥有所辖部门与成员的管理权限
    #[serde(default)]
    pub leader_manage: Option<bool>,
    /// 邀请有效天数
    #[serde(default)]
    #[schemars(range(min = 1, max = 90))]
    pub invite_expire_days: Option<i64>,
    /// 成员能否自行退出组织
    #[serde(default)]
    pub allow_self_leave: Option<bool>,
    /// 普通成员与访客看得到的范围：all 全组织 / dept 仅所在部门及其下级
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "dept", null]))]
    pub member_visibility: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ActivityParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 动作代码，取值见 organizations_metadata 的 activityActions
    #[serde(default)]
    pub action: String,
    /// 操作人的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub actor_id: Option<i64>,
    /// 关键词
    #[serde(default)]
    pub keyword: String,
    /// 开始时间，ISO 8601，留空不限
    #[serde(default)]
    pub from: IsoTime,
    /// 结束时间，ISO 8601，留空不限
    #[serde(default)]
    pub to: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DepartmentsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 只看某种状态：active 启用 / disabled 停用
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "disabled", null]))]
    pub status: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateDepartmentParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门名称；部门代码由系统生成
    #[schemars(length(min = 1))]
    pub name: String,
    /// 上级部门 ID；不给则建在组织根
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub parent_id: Option<String>,
    /// 部门类型，取值见 organizations_metadata 的 deptKinds
    #[serde(default)]
    pub kind: Option<String>,
    /// 部门说明
    #[serde(default)]
    pub description: Option<String>,
    /// 负责人的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub leader_id: Option<i64>,
    /// 人数上限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub member_limit: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchCreateDepartmentsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 建在哪个部门下；不给则建在组织根
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub parent_id: Option<String>,
    /// 要建的部门，可嵌套
    #[schemars(length(min = 1))]
    pub items: Vec<DeptOutline>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateDepartmentParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 部门名称
    #[serde(default)]
    pub name: Option<String>,
    /// 部门类型，取值见 organizations_metadata 的 deptKinds
    #[serde(default)]
    pub kind: Option<String>,
    /// 部门说明，空串清空
    #[serde(default)]
    pub description: Option<String>,
    /// active 启用 / disabled 停用
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "disabled", null]))]
    pub status: Option<String>,
    /// 负责人的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub leader_id: Option<i64>,
    /// 清除负责人，不能与 leader_id 同时给
    #[serde(default)]
    pub clear_leader: bool,
    /// 人数上限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub member_limit: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MoveDepartmentParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 新的上级部门 ID（UUID）；空串移到组织根
    #[schemars(regex(pattern = UUID_OR_EMPTY))]
    pub parent_id: String,
    /// 移动后在同级中的下标，从 0 开始；不给排到末尾
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub position: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MergeDepartmentParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 被并入并删除的部门 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 并入的目标部门 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub target_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteDepartmentParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 有成员或子部门时怎么办：restrict 拒绝删除 / reparent 子部门与成员归到上级 / cascade 连同子部门一起删除
    #[schemars(extend("enum" = ["restrict", "reparent", "cascade"]))]
    pub strategy: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddDepartmentMembersParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 管理员 ID 列表
    #[schemars(length(min = 1, max = 500), inner(range(min = 1)))]
    pub admin_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetDepartmentMemberParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 部门 ID（UUID，organizations_departments 可查）
    #[schemars(regex(pattern = UUID))]
    pub dept_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 是否部门负责人
    #[serde(default)]
    pub is_leader: Option<bool>,
    /// 岗位 ID（UUID），空串清除岗位
    #[serde(default)]
    #[schemars(regex(pattern = UUID_OR_EMPTY))]
    pub position_id: Option<String>,
    /// 在这个部门的职务，空串清空
    #[serde(default)]
    pub job_title: Option<String>,
    /// 直属上级的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub reporting_to: Option<i64>,
    /// 清除直属上级，不能与 reporting_to 同时给
    #[serde(default)]
    pub clear_reporting: bool,
    /// 代理人的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub delegate_to: Option<i64>,
    /// 代理到期时间，ISO 8601
    #[serde(default)]
    pub delegate_expires_at: IsoTime,
    /// 取消代理，不能与 delegate_to 同时给
    #[serde(default)]
    pub clear_delegate: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MembersParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 按姓名、账号或工号搜索
    #[serde(default)]
    pub keyword: String,
    /// 组织内置角色：owner / admin / manager / member / viewer
    #[serde(default)]
    #[schemars(extend("enum" = ["owner", "admin", "manager", "member", "viewer", null]))]
    pub org_role: Option<String>,
    /// 自定义角色 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub role_id: Option<String>,
    /// 岗位 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub position_id: Option<String>,
    /// 成员状态：active 在职 / suspended 停用 / left 已离开
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "suspended", "left", null]))]
    pub status: Option<String>,
    /// 部门 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub dept_id: Option<String>,
    /// dept_id 是否包含下级部门
    #[serde(default)]
    pub include_sub_depts: Option<bool>,
    /// 只看没有部门的成员
    #[serde(default)]
    pub unassigned: Option<bool>,
    /// 排序：留空按角色 / joined 加入时间 / name 姓名 / employeeNo 工号
    #[serde(default)]
    #[schemars(extend("enum" = ["", "joined", "name", "employeeNo"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddMemberParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 要加入的管理员 ID（organizations_assignable_admins 可查）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 组织角色：admin / manager / member / viewer，名称与说明见 organizations_metadata 的 builtinRoles
    #[serde(default)]
    #[schemars(extend("enum" = ["admin", "manager", "member", "viewer", null]))]
    pub org_role: Option<String>,
    /// 头衔
    #[serde(default)]
    pub title: Option<String>,
    /// 加入哪些部门
    #[serde(default)]
    #[schemars(inner(regex(pattern = UUID)))]
    pub dept_ids: Option<Vec<String>>,
    /// 主部门 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub primary_dept_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateMemberParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 组织角色：admin / manager / member / viewer，名称与说明见 organizations_metadata 的 builtinRoles
    #[serde(default)]
    #[schemars(extend("enum" = ["admin", "manager", "member", "viewer", null]))]
    pub org_role: Option<String>,
    /// 头衔，空串清空
    #[serde(default)]
    pub title: Option<String>,
    /// active 恢复 / suspended 停用；移出组织用 organizations_remove_member
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "suspended", null]))]
    pub status: Option<String>,
    /// 主部门 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub primary_dept_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchMembersParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 动作：add 加入 / remove 移出 / status 停用或恢复 / role 改组织角色 / departments 分配部门
    #[schemars(extend("enum" = ["add", "remove", "status", "role", "departments"]))]
    pub action: String,
    /// 管理员 ID 列表
    #[schemars(length(min = 1, max = 500), inner(range(min = 1)))]
    pub admin_ids: Vec<i64>,
    /// 组织角色（action=role 必填，add 可选）：admin / manager / member / viewer，名称与说明见 organizations_metadata 的 builtinRoles
    #[serde(default)]
    #[schemars(extend("enum" = ["admin", "manager", "member", "viewer", null]))]
    pub org_role: Option<String>,
    /// 目标状态（action=status 必填）
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "suspended", null]))]
    pub status: Option<String>,
    /// 部门 ID 列表（action=departments 必填，add 可选）
    #[serde(default)]
    #[schemars(inner(regex(pattern = UUID)))]
    pub dept_ids: Option<Vec<String>>,
    /// action=departments 时：true 整体替换原有部门，false 只追加
    #[serde(default)]
    pub replace: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AssignDepartmentsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 部门 ID 列表
    #[schemars(inner(regex(pattern = UUID)))]
    pub dept_ids: Vec<String>,
    /// 主部门 ID
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub primary_dept_id: Option<String>,
    /// true 整体替换原有部门 / false 只追加
    pub replace: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AssignableAdminsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 按姓名、账号或邮箱搜索
    #[serde(default)]
    pub keyword: String,
    /// 排除已在组织内的管理员
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub exclude_existing: bool,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InviteParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 管理员 ID 列表
    #[schemars(length(min = 1, max = 500), inner(range(min = 1)))]
    pub admin_ids: Vec<i64>,
    /// 加入后所在部门
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub dept_id: Option<String>,
    /// 加入后的组织角色：admin / manager / member / viewer，名称与说明见 organizations_metadata 的 builtinRoles
    #[serde(default)]
    #[schemars(extend("enum" = ["admin", "manager", "member", "viewer", null]))]
    pub org_role: Option<String>,
    /// 加入后是否为部门负责人
    #[serde(default)]
    pub is_leader: Option<bool>,
    /// 附言
    #[serde(default)]
    pub message: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InvitationsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 邀请状态：pending 待处理 / accepted 已接受 / rejected 已拒绝 / expired 已过期 / cancelled 已撤回
    #[serde(default)]
    #[schemars(extend("enum" = ["pending", "accepted", "rejected", "expired", "cancelled", null]))]
    pub status: Option<String>,
    /// 按被邀请人搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InvitationParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 邀请 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub invite_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MyInvitationsParams {
    /// received 我收到的 / sent 我发出的
    #[serde(default)]
    #[schemars(extend("enum" = ["received", "sent", null]))]
    pub role: Option<String>,
    /// 邀请状态：pending 待处理 / accepted 已接受 / rejected 已拒绝 / expired 已过期 / cancelled 已撤回
    #[serde(default)]
    #[schemars(extend("enum" = ["pending", "accepted", "rejected", "expired", "cancelled", null]))]
    pub status: Option<String>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RespondInvitationParams {
    /// 邀请 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub invite_id: String,
    /// accepted 接受 / rejected 拒绝 / cancelled 撤回我发出的邀请
    #[schemars(extend("enum" = ["accepted", "rejected", "cancelled"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SavePositionParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub position_id: Option<String>,
    /// 岗位名称，新建必填；岗位代码由系统生成
    #[serde(default)]
    pub name: Option<String>,
    /// 职级
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub level: Option<i64>,
    /// 岗位说明
    #[serde(default)]
    pub description: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PositionParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 岗位 ID（UUID，organizations_positions 可查）
    #[schemars(regex(pattern = UUID))]
    pub position_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRoleParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub role_id: Option<String>,
    /// 角色名称，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 角色说明
    #[serde(default)]
    pub description: Option<String>,
    /// 权限点，整体替换；新建必填，取值见 organizations_metadata 的 permissionCatalog
    #[serde(default)]
    pub permissions: Option<Vec<String>>,
    /// 新成员加入时自动授予
    #[serde(default)]
    pub is_default: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RoleParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 自定义角色 ID（UUID，organizations_roles 可查）
    #[schemars(regex(pattern = UUID))]
    pub role_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GrantRoleParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 自定义角色 ID（UUID，organizations_roles 可查）
    #[schemars(regex(pattern = UUID))]
    pub role_id: String,
    /// 管理员 ID 列表
    #[schemars(length(min = 1, max = 500), inner(range(min = 1)))]
    pub admin_ids: Vec<i64>,
    /// 只在这个部门及其下级内生效；不给则对全组织生效
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub scope_dept_id: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeRoleParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 自定义角色 ID（UUID，organizations_roles 可查）
    #[schemars(regex(pattern = UUID))]
    pub role_id: String,
    /// 管理员 ID（数字，成员列表里的 adminId）
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 收回哪一条：all 该成员的全部授予 / org 只收回全组织的那条 / 部门 UUID 只收回那个部门的
    #[schemars(regex(pattern = REVOKE_SCOPE))]
    pub scope: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApprovalStepInput {
    /// 步骤名称
    #[serde(default)]
    pub name: Option<String>,
    /// 审批人类型：leader 部门负责人 / position 岗位 / admin 指定管理员 / org_role 组织角色
    #[schemars(extend("enum" = ["leader", "position", "admin", "org_role"]))]
    pub approver_type: String,
    /// 管理员 ID（approver_type=admin 必填）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub approver_id: Option<i64>,
    /// 岗位 ID（approver_type=position 必填）
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub position_id: Option<String>,
    /// 组织角色（approver_type=org_role 必填）
    #[serde(default)]
    #[schemars(extend("enum" = ["owner", "admin", "manager", "member", "viewer", null]))]
    pub approver_role: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveChainParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub chain_id: Option<String>,
    /// 流程名称，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 触发时机：member_join 加入 / member_leave 离开 / dept_create 建部门 / dept_delete 删部门 / role_change 改角色 / app_bind 绑定应用；新建必填，建好后不能改
    #[serde(default)]
    #[schemars(extend("enum" = ["member_join", "member_leave", "dept_create", "dept_delete", "role_change", "app_bind", null]))]
    pub trigger_type: Option<String>,
    /// 审批步骤，按顺序，整体替换；新建必填
    #[serde(default)]
    pub steps: Option<Vec<ApprovalStepInput>>,
    /// 是否启用
    #[serde(default)]
    pub is_active: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ChainParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 审批流程 ID（UUID，organizations_approval_chains 可查）
    #[schemars(regex(pattern = UUID))]
    pub chain_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApprovalsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 状态：pending 待审批 / approved 已通过 / rejected 已拒绝 / cancelled 已撤回
    #[serde(default)]
    #[schemars(extend("enum" = ["pending", "approved", "rejected", "cancelled", null]))]
    pub status: Option<String>,
    /// 触发时机：member_join 加入 / member_leave 离开 / dept_create 建部门 / dept_delete 删部门 / role_change 改角色 / app_bind 绑定应用
    #[serde(default)]
    #[schemars(extend("enum" = ["member_join", "member_leave", "dept_create", "dept_delete", "role_change", "app_bind", null]))]
    pub trigger_type: Option<String>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApprovalParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 审批单 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub approval_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReassignApprovalParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 审批单 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub approval_id: String,
    /// 转交给哪位在职成员的管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 说明
    #[serde(default)]
    pub comment: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MyApprovalsParams {
    /// pending 待我审批 / submitted 我发起的 / handled 我处理过的
    #[serde(default)]
    #[schemars(extend("enum" = ["pending", "submitted", "handled", null]))]
    pub folder: Option<String>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DecideApprovalParams {
    /// 审批单 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub approval_id: String,
    /// approved 通过 / rejected 拒绝
    #[schemars(extend("enum" = ["approved", "rejected"]))]
    pub action: String,
    /// 审批意见
    #[serde(default)]
    pub comment: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MyApprovalParams {
    /// 审批单 ID（UUID）
    #[schemars(regex(pattern = UUID))]
    pub approval_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BindableAppsParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 按应用名称或 appKey 搜索
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BindAppParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 应用：appKey 或数字应用 ID
    pub app: AppRef,
    /// true 归该组织所有 / false 只授权访问
    #[serde(default)]
    pub owned: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnbindAppParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 应用：appKey 或数字应用 ID
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveCollabParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(regex(pattern = UUID))]
    pub group_id: Option<String>,
    /// 协作组名称，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 协作组说明
    #[serde(default)]
    pub description: Option<String>,
    /// 参与的部门，整体替换；新建必填
    #[serde(default)]
    #[schemars(inner(regex(pattern = UUID)))]
    pub dept_ids: Option<Vec<String>>,
    /// 组内部门的成员互相拥有的权限点，整体替换；新建必填，只能用 permissionCatalog 里 scopable 的
    #[serde(default)]
    pub permissions: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CollabParams {
    /// 组织 ID（UUID，organizations_list 可查）
    #[schemars(regex(pattern = UUID))]
    pub org_id: String,
    /// 协作组 ID（UUID，organizations_collab_groups 可查）
    #[schemars(regex(pattern = UUID))]
    pub group_id: String,
}

#[tool_router(router = organizations_router, vis = "pub(crate)")]
impl AegisServer {
    /// 组织系统的取值目录：内置角色、权限点目录与角色预设、组织 / 部门类型、各种状态、审批触发时机、删除策略、操作日志动作、默认规则。
    #[tool(meta = kind::read())]
    async fn organizations_metadata(&self) -> ToolResult {
        Ok(Reply(METADATA.call().await?))
    }

    /// 跨组织汇总（范围是当前管理员看得到的组织）：总数、各状态、即将到期、成员 / 部门 / 应用数、我的待办。
    #[tool(meta = kind::read())]
    async fn organizations_summary(&self) -> ToolResult {
        Ok(Reply(SUMMARY.call().await?))
    }

    /// 组织列表：按关键词、状态、类型、上级筛选。
    #[tool(meta = kind::read())]
    async fn organizations_list(&self, Parameters(p): Parameters<ListParams>) -> ToolResult {
        Ok(Reply(ORGS.call().query(q! {"keyword" => p.keyword, "status" => p.status, "kind" => p.kind, "parentId" => p.parent_id, "rootOnly" => p.root_only, "onlyMine" => p.only_mine, "sort" => p.sort, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 全部可见组织的层级树。
    #[tool(meta = kind::read())]
    async fn organizations_tree(&self) -> ToolResult {
        Ok(Reply(TREE.call().await?))
    }

    /// 一个组织的资料、配额、规则、用量，以及当前管理员在其中的有效权限（access）。
    #[tool(meta = kind::read())]
    async fn organizations_get(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(ORG.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 一个组织的概览：人数与部门统计、角色分布、最大的部门、近 12 周加入趋势、下级组织、最近操作。
    #[tool(meta = kind::read())]
    async fn organizations_overview(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 新建组织，可带初始部门，或复制另一个组织的部门、岗位、角色与审批流程。
    #[tool(meta = kind::write())]
    async fn organizations_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        let contact = contact_of(p.contact_name, p.contact_email, p.contact_phone);
        let quota = match (p.member_limit, p.dept_limit, p.app_limit) {
            (None, None, None) => None,
            (Some(members), Some(depts), Some(apps)) => {
                Some(json!({"memberLimit": members, "deptLimit": depts, "appLimit": apps}))
            }
            _ => fail!("member_limit、dept_limit、app_limit 要一起给"),
        };
        let copy_from = p.copy_from.map(|from| {
            json!({
                "orgId": from.org_id, "departments": from.departments, "positions": from.positions,
                "roles": from.roles, "approvalChains": from.approval_chains,
            })
        });
        Ok(Reply(
            ORG_CREATE
                .call()
                .body(body! {
                    "name" => p.name, "kind" => p.kind, "parentId" => p.parent_id, "description" => p.description,
                    "logoURL" => p.logo_url, "industry" => p.industry, "region" => p.region, "contact" => contact,
                    "ownerAdminId" => p.owner_admin_id, "quota" => quota, "expiresAt" => non_empty(&p.expires_at),
                    "copyFrom" => copy_from, "departments" => p.departments,
                })
                .await?,
        ))
    }

    /// 修改组织资料（只传要改的）。状态、层级、所有者、配额与规则各有专门工具。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        let contact = contact_of(p.contact_name, p.contact_email, p.contact_phone);
        let mut body = body! {
            "name" => p.name, "kind" => p.kind, "description" => p.description, "logoURL" => p.logo_url,
            "industry" => p.industry, "region" => p.region,
        };
        if let Some(contact) = contact {
            let current = organization(&p.org_id).await?;
            body["contact"] = merge(field(&current, "contact"), &contact);
        }
        ensure_changes(&body)?;
        Ok(Reply(ORG_UPDATE.at(path! {"orgId" => p.org_id}).body(body).await?))
    }

    /// 停用、归档或恢复一个组织。停用与归档后组织内的写操作全部停止，可再改回 active。
    #[tool(meta = kind::destructive())]
    async fn organizations_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(
            ORG_STATUS
                .at(path! {"orgId" => p.org_id})
                .body(body! {"status" => p.status, "reason" => non_empty(&p.reason)})
                .await?,
        ))
    }

    /// 批量停用、归档或恢复组织，逐个返回成功与失败原因。
    #[tool(meta = kind::destructive())]
    async fn organizations_batch_set_status(&self, Parameters(p): Parameters<BatchStatusParams>) -> ToolResult {
        Ok(Reply(
            BATCH_STATUS
                .call()
                .body(body! {"orgIds" => p.org_ids, "status" => p.status, "reason" => non_empty(&p.reason)})
                .await?,
        ))
    }

    /// 把组织移到另一个组织之下，或移为顶级组织（下级组织一起移动）。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_move(&self, Parameters(p): Parameters<MoveParams>) -> ToolResult {
        Ok(Reply(ORG_MOVE.at(path! {"orgId" => p.org_id}).body(body! {"parentId" => p.parent_id}).await?))
    }

    /// 把组织所有权转让给另一位管理员。转让后原所有者不能自行收回。
    #[tool(meta = kind::destructive())]
    async fn organizations_transfer(&self, Parameters(p): Parameters<TransferParams>) -> ToolResult {
        Ok(Reply(
            ORG_TRANSFER
                .at(path! {"orgId" => p.org_id})
                .body(body! {"newOwnerAdminId" => p.new_owner_admin_id})
                .await?,
        ))
    }

    /// 修改组织的配额与有效期（只传要改的），需要平台级 org:quota。到期后组织按停用处理。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_set_quota(&self, Parameters(p): Parameters<QuotaParams>) -> ToolResult {
        if p.member_limit.is_none() && p.dept_limit.is_none() && p.app_limit.is_none() && p.expires_at.is_none() {
            fail!("没有要修改的内容");
        }
        let current = organization(&p.org_id).await?;
        let patch = path! {"memberLimit" => p.member_limit, "deptLimit" => p.dept_limit, "appLimit" => p.app_limit};
        let mut body = merge(field(&current, "quota"), &patch);
        // expiresAt 必须带上：null 表示长期有效
        body["expiresAt"] = match &p.expires_at {
            Some(text) => json!(non_empty(text)),
            None => field(&current, "expiresAt").clone(),
        };
        Ok(Reply(ORG_QUOTA.at(path! {"orgId" => p.org_id}).body(body).await?))
    }

    /// 修改组织规则（只传要改的）：工号发放、负责人自动管理、邀请有效期、能否自行退出、成员可见范围。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_set_rules(&self, Parameters(p): Parameters<RulesParams>) -> ToolResult {
        let employee_no = body! {
            "auto" => p.employee_no_auto, "prefix" => p.employee_no_prefix, "digits" => p.employee_no_digits,
        };
        let mut patch = body! {
            "leaderManage" => p.leader_manage, "inviteExpireDays" => p.invite_expire_days,
            "allowSelfLeave" => p.allow_self_leave, "memberVisibility" => p.member_visibility,
        };
        if is_query_blank(&employee_no) {
            ensure_changes(&patch)?;
        }
        let current = organization(&p.org_id).await?;
        let rules = field(&current, "rules");
        patch["employeeNo"] = merge(field(rules, "employeeNo"), &object(employee_no));
        Ok(Reply(ORG_RULES.at(path! {"orgId" => p.org_id}).body(merge(rules, &object(patch))).await?))
    }

    /// 当前管理员自己退出组织，部门、角色授予随之失去；所有者要先转让。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::destructive())]
    async fn organizations_leave(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(ORG_LEAVE.at(path! {"orgId" => p.org_id}).body(json!({})).await?))
    }

    /// 删除组织及其部门、成员关系、角色与审批流程。不可恢复，执行前先用 organizations_overview 核对并让用户确认。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(ORG_DELETE.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 组织的操作日志：谁在什么时候做了什么。
    #[tool(meta = kind::read())]
    async fn organizations_activity(&self, Parameters(p): Parameters<ActivityParams>) -> ToolResult {
        Ok(Reply(ACTIVITY.at(path! {"orgId" => p.org_id}).query(q! {"action" => p.action, "actorId" => p.actor_id, "keyword" => p.keyword, "from" => p.from, "to" => p.to, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 部门树，带负责人与人数。
    #[tool(meta = kind::read())]
    async fn organizations_departments(&self, Parameters(p): Parameters<DepartmentsParams>) -> ToolResult {
        Ok(Reply(DEPTS.at(path! {"orgId" => p.org_id}).query(q! {"status" => p.status}).await?))
    }

    /// 一个部门的详情。
    #[tool(meta = kind::read())]
    async fn organizations_department(&self, Parameters(p): Parameters<DeptParams>) -> ToolResult {
        Ok(Reply(DEPT.at(path! {"orgId" => p.org_id, "deptId" => p.dept_id}).await?))
    }

    /// 新建一个部门。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write())]
    async fn organizations_create_department(&self, Parameters(p): Parameters<CreateDepartmentParams>) -> ToolResult {
        Ok(Reply(DEPT_CREATE.at(path! {"orgId" => p.org_id}).body(body! {"parentId" => p.parent_id, "name" => p.name, "kind" => p.kind, "description" => p.description, "leaderId" => p.leader_id, "memberLimit" => p.member_limit}).await?))
    }

    /// 一次建多个部门，可嵌套下级。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write())]
    async fn organizations_batch_create_departments(
        &self,
        Parameters(p): Parameters<BatchCreateDepartmentsParams>,
    ) -> ToolResult {
        Ok(Reply(
            DEPT_BATCH
                .at(path! {"orgId" => p.org_id})
                .body(body! {"parentId" => p.parent_id, "items" => p.items})
                .await?,
        ))
    }

    /// 修改部门名称、类型、说明、启停、负责人或人数上限（只传要改的）。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_update_department(&self, Parameters(p): Parameters<UpdateDepartmentParams>) -> ToolResult {
        exclusive("leader_id", p.leader_id.is_some(), "clear_leader", p.clear_leader)?;
        let body = body! {
            "name" => p.name, "kind" => p.kind, "description" => p.description, "status" => p.status,
            "leaderId" => p.leader_id, "clearLeader" => p.clear_leader.then_some(true), "memberLimit" => p.member_limit,
        };
        ensure_changes(&body)?;
        Ok(Reply(DEPT_UPDATE.at(path! {"orgId" => p.org_id, "deptId" => p.dept_id}).body(body).await?))
    }

    /// 移动部门到另一个上级之下，或调整同级顺序（下级部门一起移动）。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_move_department(&self, Parameters(p): Parameters<MoveDepartmentParams>) -> ToolResult {
        Ok(Reply(
            DEPT_MOVE
                .at(path! {"orgId" => p.org_id, "deptId" => p.dept_id})
                .body(body! {"parentId" => p.parent_id, "position" => p.position})
                .await?,
        ))
    }

    /// 把部门的成员与子部门并入目标部门，然后删除这个部门。不可撤销。
    #[tool(meta = kind::destructive())]
    async fn organizations_merge_department(&self, Parameters(p): Parameters<MergeDepartmentParams>) -> ToolResult {
        if p.dept_id == p.target_id {
            fail!("不能把部门并入自己");
        }
        Ok(Reply(
            DEPT_MERGE
                .at(path! {"orgId" => p.org_id, "deptId" => p.dept_id})
                .body(body! {"targetId" => p.target_id})
                .await?,
        ))
    }

    /// 删除部门，按 strategy 处理其中的成员与子部门。不可恢复。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete_department(&self, Parameters(p): Parameters<DeleteDepartmentParams>) -> ToolResult {
        Ok(Reply(
            DEPT_DELETE
                .at(path! {"orgId" => p.org_id, "deptId" => p.dept_id})
                .query(q! {"strategy" => p.strategy})
                .await?,
        ))
    }

    /// 一个部门的成员：负责人、岗位、职务、直属上级与代理人。
    #[tool(meta = kind::read())]
    async fn organizations_department_members(&self, Parameters(p): Parameters<DeptParams>) -> ToolResult {
        Ok(Reply(DEPT_MEMBERS.at(path! {"orgId" => p.org_id, "deptId" => p.dept_id}).await?))
    }

    /// 把已在组织内的成员加入部门，逐个返回结果。
    #[tool(meta = kind::write())]
    async fn organizations_add_department_members(
        &self,
        Parameters(p): Parameters<AddDepartmentMembersParams>,
    ) -> ToolResult {
        Ok(Reply(
            DEPT_MEMBERS_ADD
                .at(path! {"orgId" => p.org_id, "deptId" => p.dept_id})
                .body(body! {"adminIds" => p.admin_ids})
                .await?,
        ))
    }

    /// 设置成员在部门内的负责人身份、岗位、职务、直属上级与代理人（只传要改的）。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_set_department_member(
        &self,
        Parameters(p): Parameters<SetDepartmentMemberParams>,
    ) -> ToolResult {
        exclusive("reporting_to", p.reporting_to.is_some(), "clear_reporting", p.clear_reporting)?;
        exclusive("delegate_to", p.delegate_to.is_some(), "clear_delegate", p.clear_delegate)?;
        let body = body! {
            "isLeader" => p.is_leader, "positionId" => p.position_id, "jobTitle" => p.job_title,
            "reportingTo" => p.reporting_to, "clearReporting" => p.clear_reporting.then_some(true),
            "delegateTo" => p.delegate_to, "delegateExpiresAt" => non_empty(&p.delegate_expires_at),
            "clearDelegate" => p.clear_delegate.then_some(true),
        };
        ensure_changes(&body)?;
        Ok(Reply(
            DEPT_MEMBER_SET
                .at(path! {"orgId" => p.org_id, "deptId" => p.dept_id, "adminId" => p.admin_id})
                .body(body)
                .await?,
        ))
    }

    /// 把成员移出部门（仍在组织内），在这个部门的岗位、汇报与代理关系随之清除。
    #[tool(meta = kind::destructive())]
    async fn organizations_remove_department_member(&self, Parameters(p): Parameters<DeptMemberParams>) -> ToolResult {
        Ok(Reply(
            DEPT_MEMBER_REMOVE.at(path! {"orgId" => p.org_id, "deptId" => p.dept_id, "adminId" => p.admin_id}).await?,
        ))
    }

    /// 全组织的汇报关系：每个人在各部门的直属上级，一次取齐。
    #[tool(meta = kind::read())]
    async fn organizations_reporting_lines(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(REPORTING_LINES.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 组织成员列表：按关键词、组织角色、自定义角色、岗位、部门、状态筛选。
    #[tool(meta = kind::read())]
    async fn organizations_members(&self, Parameters(p): Parameters<MembersParams>) -> ToolResult {
        Ok(Reply(MEMBERS.at(path! {"orgId" => p.org_id}).query(q! {"keyword" => p.keyword, "orgRole" => p.org_role, "roleId" => p.role_id, "positionId" => p.position_id, "status" => p.status, "deptId" => p.dept_id, "includeSubDepts" => p.include_sub_depts, "unassigned" => p.unassigned, "sort" => p.sort, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 一位成员的档案：组织角色、所在部门、自定义角色、工号与状态。
    #[tool(meta = kind::read())]
    async fn organizations_member(&self, Parameters(p): Parameters<MemberParams>) -> ToolResult {
        Ok(Reply(MEMBER.at(path! {"orgId" => p.org_id, "adminId" => p.admin_id}).await?))
    }

    /// 解释一位成员的权限：逐项列出来源（组织角色、角色授予、部门负责人、代理、协作组、平台级授权），未持有的来源为空。
    #[tool(meta = kind::read())]
    async fn organizations_member_access(&self, Parameters(p): Parameters<MemberParams>) -> ToolResult {
        Ok(Reply(MEMBER_ACCESS.at(path! {"orgId" => p.org_id, "adminId" => p.admin_id}).await?))
    }

    /// 直接把管理员加入组织（不需要对方同意；要征得同意用 organizations_invite）。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write())]
    async fn organizations_add_member(&self, Parameters(p): Parameters<AddMemberParams>) -> ToolResult {
        Ok(Reply(MEMBER_ADD.at(path! {"orgId" => p.org_id}).body(body! {"adminId" => p.admin_id, "orgRole" => p.org_role, "title" => p.title, "deptIds" => p.dept_ids, "primaryDeptId" => p.primary_dept_id}).await?))
    }

    /// 修改成员的组织角色、头衔、停用 / 恢复或主部门（只传要改的）。所有者与自己的角色、状态不能改。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_update_member(&self, Parameters(p): Parameters<UpdateMemberParams>) -> ToolResult {
        let body = body! {"orgRole" => p.org_role, "title" => p.title, "status" => p.status, "primaryDeptId" => p.primary_dept_id};
        ensure_changes(&body)?;
        Ok(Reply(MEMBER_UPDATE.at(path! {"orgId" => p.org_id, "adminId" => p.admin_id}).body(body).await?))
    }

    /// 把成员移出组织，部门关系与角色授予随之失去。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::destructive())]
    async fn organizations_remove_member(&self, Parameters(p): Parameters<MemberParams>) -> ToolResult {
        Ok(Reply(MEMBER_REMOVE.at(path! {"orgId" => p.org_id, "adminId" => p.admin_id}).await?))
    }

    /// 批量处理成员：加入、移出、停用 / 恢复、改组织角色、分配部门。逐个返回成功、进入审批与失败原因。
    #[tool(meta = kind::destructive())]
    async fn organizations_batch_members(&self, Parameters(p): Parameters<BatchMembersParams>) -> ToolResult {
        let missing = match p.action.as_str() {
            "status" if p.status.is_none() => "status",
            "role" if p.org_role.is_none() => "org_role",
            "departments" if p.dept_ids.is_none() => "dept_ids",
            _ => "",
        };
        if !missing.is_empty() {
            fail!("action={} 需要 {missing}", p.action);
        }
        let mut body = body! {"action" => p.action, "adminIds" => p.admin_ids};
        let extra = match p.action.as_str() {
            "add" => body! {"orgRole" => p.org_role, "deptIds" => p.dept_ids},
            "status" => body! {"status" => p.status},
            "role" => body! {"orgRole" => p.org_role},
            "departments" => body! {"deptIds" => p.dept_ids, "replace" => p.replace},
            _ => json!({}),
        };
        body = merge(&body, &object(extra));
        Ok(Reply(MEMBERS_BATCH.at(path! {"orgId" => p.org_id}).body(body).await?))
    }

    /// 设置一位成员所在的部门：整体替换或追加，可同时指定主部门。
    #[tool(meta = kind::write_idempotent())]
    async fn organizations_assign_member_departments(
        &self,
        Parameters(p): Parameters<AssignDepartmentsParams>,
    ) -> ToolResult {
        Ok(Reply(
            MEMBER_DEPTS
                .at(path! {"orgId" => p.org_id, "adminId" => p.admin_id})
                .body(body! {"deptIds" => p.dept_ids, "primaryDeptId" => p.primary_dept_id, "replace" => p.replace})
                .await?,
        ))
    }

    /// 搜索可以加入组织的管理员。
    #[tool(meta = kind::read())]
    async fn organizations_assignable_admins(&self, Parameters(p): Parameters<AssignableAdminsParams>) -> ToolResult {
        Ok(Reply(
            ASSIGNABLE_ADMINS
                .at(path! {"orgId" => p.org_id})
                .query(q! {"keyword" => p.keyword, "excludeExisting" => p.exclude_existing, "limit" => p.limit})
                .await?,
        ))
    }

    /// 邀请管理员加入组织，对方会收到通知，接受后才加入。
    #[tool(meta = kind::write())]
    async fn organizations_invite(&self, Parameters(p): Parameters<InviteParams>) -> ToolResult {
        Ok(Reply(INVITE.at(path! {"orgId" => p.org_id}).body(body! {"adminIds" => p.admin_ids, "deptId" => p.dept_id, "orgRole" => p.org_role, "isLeader" => p.is_leader, "message" => p.message}).await?))
    }

    /// 组织发出的邀请记录。
    #[tool(meta = kind::read())]
    async fn organizations_invitations(&self, Parameters(p): Parameters<InvitationsParams>) -> ToolResult {
        Ok(Reply(
            INVITATIONS
                .at(path! {"orgId" => p.org_id})
                .query(q! {"status" => p.status, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 重发待处理或已过期的邀请：重新计时并再次通知对方。
    #[tool(meta = kind::write())]
    async fn organizations_resend_invitation(&self, Parameters(p): Parameters<InvitationParams>) -> ToolResult {
        Ok(Reply(
            INVITATION_MANAGE
                .at(path! {"orgId" => p.org_id, "inviteId" => p.invite_id, "action" => "resend"})
                .body(json!({}))
                .await?,
        ))
    }

    /// 撤回一条待处理的邀请，对方不能再接受。
    #[tool(meta = kind::destructive())]
    async fn organizations_cancel_invitation(&self, Parameters(p): Parameters<InvitationParams>) -> ToolResult {
        Ok(Reply(
            INVITATION_MANAGE
                .at(path! {"orgId" => p.org_id, "inviteId" => p.invite_id, "action" => "cancel"})
                .body(json!({}))
                .await?,
        ))
    }

    /// 当前管理员跨组织收到或发出的邀请。
    #[tool(meta = kind::read())]
    async fn organizations_my_invitations(&self, Parameters(p): Parameters<MyInvitationsParams>) -> ToolResult {
        Ok(Reply(
            MY_INVITATIONS
                .call()
                .query(q! {"role" => p.role, "status" => p.status, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 以当前管理员身份接受、拒绝收到的邀请，或撤回自己发出的邀请。处理后不能改。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::destructive())]
    async fn organizations_respond_invitation(&self, Parameters(p): Parameters<RespondInvitationParams>) -> ToolResult {
        Ok(Reply(INVITATION_RESPOND.at(path! {"inviteId" => p.invite_id, "action" => p.action}).body(json!({})).await?))
    }

    /// 岗位列表，带职级与人数。
    #[tool(meta = kind::read())]
    async fn organizations_positions(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(POSITIONS.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 新建或修改岗位（修改时只传要改的）。
    #[tool(meta = kind::write())]
    async fn organizations_save_position(&self, Parameters(p): Parameters<SavePositionParams>) -> ToolResult {
        let patch = body! {"name" => p.name, "level" => p.level, "description" => p.description};
        let Some(id) = p.position_id else {
            require_new(&[("name", p.name.is_some())])?;
            return Ok(Reply(POSITION_CREATE.at(path! {"orgId" => p.org_id}).body(patch).await?));
        };
        ensure_changes(&patch)?;
        let data = POSITIONS.at(path! {"orgId" => p.org_id}).await?;
        let current = item_of(&data, &id, "岗位")?;
        let base = pick(current, &["name", "level", "description"]);
        Ok(Reply(
            POSITION_UPDATE.at(path! {"orgId" => p.org_id, "posId" => id}).body(merge(&base, &object(patch))).await?,
        ))
    }

    /// 删除岗位，担任这个岗位的成员变为没有岗位。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete_position(&self, Parameters(p): Parameters<PositionParams>) -> ToolResult {
        Ok(Reply(POSITION_DELETE.at(path! {"orgId" => p.org_id, "posId" => p.position_id}).await?))
    }

    /// 自定义角色列表（权限点、是否默认授予、人数）与各内置角色的人数。
    #[tool(meta = kind::read())]
    async fn organizations_roles(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(ROLES.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 新建或修改自定义角色（修改时只传要改的）。改权限点对已授予的成员立即生效。
    #[tool(meta = kind::write())]
    async fn organizations_save_role(&self, Parameters(p): Parameters<SaveRoleParams>) -> ToolResult {
        let patch = body! {"name" => p.name, "description" => p.description, "permissions" => p.permissions, "isDefault" => p.is_default};
        let Some(id) = p.role_id else {
            require_new(&[("name", p.name.is_some()), ("permissions", p.permissions.is_some())])?;
            return Ok(Reply(ROLE_CREATE.at(path! {"orgId" => p.org_id}).body(patch).await?));
        };
        ensure_changes(&patch)?;
        let data = ROLES.at(path! {"orgId" => p.org_id}).await?;
        let current = item_of(field(&data, "roles"), &id, "角色")?;
        let base = pick(current, &["name", "description", "permissions", "isDefault"]);
        Ok(Reply(ROLE_UPDATE.at(path! {"orgId" => p.org_id, "roleId" => id}).body(merge(&base, &object(patch))).await?))
    }

    /// 删除自定义角色，全部授予一并收回。不可恢复。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete_role(&self, Parameters(p): Parameters<RoleParams>) -> ToolResult {
        Ok(Reply(ROLE_DELETE.at(path! {"orgId" => p.org_id, "roleId" => p.role_id}).await?))
    }

    /// 一个自定义角色授予了谁、在哪个部门范围内生效。
    #[tool(meta = kind::read())]
    async fn organizations_role_grants(&self, Parameters(p): Parameters<RoleParams>) -> ToolResult {
        Ok(Reply(ROLE_GRANTS.at(path! {"orgId" => p.org_id, "roleId" => p.role_id}).await?))
    }

    /// 把自定义角色授予成员，可限定在一个部门及其下级内生效。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write())]
    async fn organizations_grant_role(&self, Parameters(p): Parameters<GrantRoleParams>) -> ToolResult {
        Ok(Reply(
            ROLE_GRANT
                .at(path! {"orgId" => p.org_id, "roleId" => p.role_id})
                .body(body! {"adminIds" => p.admin_ids, "scopeDeptId" => p.scope_dept_id})
                .await?,
        ))
    }

    /// 收回成员的自定义角色授予。
    #[tool(meta = kind::destructive())]
    async fn organizations_revoke_role(&self, Parameters(p): Parameters<RevokeRoleParams>) -> ToolResult {
        let scope = (p.scope != "all").then_some(p.scope);
        Ok(Reply(
            ROLE_REVOKE
                .at(path! {"orgId" => p.org_id, "roleId" => p.role_id, "adminId" => p.admin_id})
                .query(q! {"scopeDeptId" => scope})
                .await?,
        ))
    }

    /// 审批流程配置：触发时机、步骤与是否启用。
    #[tool(meta = kind::read())]
    async fn organizations_approval_chains(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(CHAINS.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 新建或修改审批流程（修改时只传要改的）。启用后对应操作要审批通过才生效；修改只影响之后发起的审批。
    #[tool(meta = kind::write())]
    async fn organizations_save_approval_chain(&self, Parameters(p): Parameters<SaveChainParams>) -> ToolResult {
        let steps = p.steps.map(|steps| steps.into_iter().map(step_body).collect::<Result<Vec<_>, _>>()).transpose()?;
        let Some(id) = p.chain_id else {
            require_new(&[
                ("name", p.name.is_some()),
                ("trigger_type", p.trigger_type.is_some()),
                ("steps", steps.is_some()),
            ])?;
            return Ok(Reply(
                CHAIN_CREATE
                    .at(path! {"orgId" => p.org_id})
                    .body(body! {
                        "name" => p.name, "triggerType" => p.trigger_type, "steps" => steps, "isActive" => p.is_active,
                    })
                    .await?,
            ));
        };
        if p.trigger_type.is_some() {
            fail!("审批流程建好后不能改 trigger_type，请另建一条");
        }
        let body = body! {"name" => p.name, "steps" => steps, "isActive" => p.is_active};
        ensure_changes(&body)?;
        Ok(Reply(CHAIN_UPDATE.at(path! {"orgId" => p.org_id, "chainId" => id}).body(body).await?))
    }

    /// 删除审批流程，之后对应操作不再需要审批。进行中的审批不受影响。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete_approval_chain(&self, Parameters(p): Parameters<ChainParams>) -> ToolResult {
        Ok(Reply(CHAIN_DELETE.at(path! {"orgId" => p.org_id, "chainId" => p.chain_id}).await?))
    }

    /// 组织的审批记录。
    #[tool(meta = kind::read())]
    async fn organizations_approvals(&self, Parameters(p): Parameters<ApprovalsParams>) -> ToolResult {
        Ok(Reply(
            APPROVALS
                .at(path! {"orgId" => p.org_id})
                .query(q! {"status" => p.status, "triggerType" => p.trigger_type, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一张审批单的详情：申请内容、步骤、处理记录、当前待处理的人与自动执行结果。
    #[tool(meta = kind::read())]
    async fn organizations_approval(&self, Parameters(p): Parameters<ApprovalParams>) -> ToolResult {
        Ok(Reply(APPROVAL.at(path! {"orgId" => p.org_id, "instanceId" => p.approval_id}).await?))
    }

    /// 把审批单的当前步骤转交给另一位在职成员，需要 org:approval:manage。
    #[tool(meta = kind::write())]
    async fn organizations_reassign_approval(&self, Parameters(p): Parameters<ReassignApprovalParams>) -> ToolResult {
        Ok(Reply(
            APPROVAL_REASSIGN
                .at(path! {"orgId" => p.org_id, "instanceId" => p.approval_id})
                .body(body! {"adminId" => p.admin_id, "comment" => p.comment})
                .await?,
        ))
    }

    /// 重新执行已通过但自动执行失败的审批单。会真正执行申请的操作（可能是移出成员或删除部门），先用 organizations_approval 核对。
    #[tool(meta = kind::destructive())]
    async fn organizations_retry_approval(&self, Parameters(p): Parameters<ApprovalParams>) -> ToolResult {
        Ok(Reply(APPROVAL_RETRY.at(path! {"orgId" => p.org_id, "instanceId" => p.approval_id}).body(json!({})).await?))
    }

    /// 当前管理员跨组织的审批：待我审批、我发起的、我处理过的。
    #[tool(meta = kind::read())]
    async fn organizations_my_approvals(&self, Parameters(p): Parameters<MyApprovalsParams>) -> ToolResult {
        Ok(Reply(MY_APPROVALS.call().query(q! {"box" => p.folder, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 以当前管理员身份通过或拒绝一张审批单。决定不能撤回，最后一步通过后立即执行申请的操作；先让用户确认。
    #[tool(meta = kind::destructive())]
    async fn organizations_decide_approval(&self, Parameters(p): Parameters<DecideApprovalParams>) -> ToolResult {
        Ok(Reply(
            APPROVAL_DECIDE
                .at(path! {"instanceId" => p.approval_id})
                .body(body! {"action" => p.action, "comment" => p.comment})
                .await?,
        ))
    }

    /// 撤回自己发起、还没审完的审批单，撤回后要重新发起。
    #[tool(meta = kind::destructive())]
    async fn organizations_withdraw_approval(&self, Parameters(p): Parameters<MyApprovalParams>) -> ToolResult {
        Ok(Reply(APPROVAL_WITHDRAW.at(path! {"instanceId" => p.approval_id}).body(json!({})).await?))
    }

    /// 组织绑定的应用，区分归组织所有与仅授权访问。
    #[tool(meta = kind::read())]
    async fn organizations_apps(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(APPS.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 可以绑定到这个组织的应用。
    #[tool(meta = kind::read())]
    async fn organizations_bindable_apps(&self, Parameters(p): Parameters<BindableAppsParams>) -> ToolResult {
        Ok(Reply(BINDABLE_APPS.at(path! {"orgId" => p.org_id}).query(q! {"keyword" => p.keyword}).await?))
    }

    /// 把应用绑定到组织：归组织所有，或只授权访问。
    ///
    /// 命中审批流程时不会立即生效：结果里 approval 非空表示已提交审批。
    #[tool(meta = kind::write())]
    async fn organizations_bind_app(&self, Parameters(p): Parameters<BindAppParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(APP_BIND.at(path! {"orgId" => p.org_id}).body(body! {"appId" => app_id, "owned" => p.owned}).await?))
    }

    /// 解除应用与组织的绑定，组织成员随之失去经组织得到的访问权限。
    #[tool(meta = kind::destructive())]
    async fn organizations_unbind_app(&self, Parameters(p): Parameters<UnbindAppParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(APP_UNBIND.at(path! {"orgId" => p.org_id, "appId" => app_id}).await?))
    }

    /// 跨部门协作组：参与的部门与互相开放的权限。
    #[tool(meta = kind::read())]
    async fn organizations_collab_groups(&self, Parameters(p): Parameters<OrgParams>) -> ToolResult {
        Ok(Reply(COLLABS.at(path! {"orgId" => p.org_id}).await?))
    }

    /// 新建或修改协作组（修改时只传要改的）。
    #[tool(meta = kind::write())]
    async fn organizations_save_collab_group(&self, Parameters(p): Parameters<SaveCollabParams>) -> ToolResult {
        let patch = body! {"name" => p.name, "description" => p.description, "deptIds" => p.dept_ids, "permissions" => p.permissions};
        let Some(id) = p.group_id else {
            require_new(&[
                ("name", p.name.is_some()),
                ("dept_ids", p.dept_ids.is_some()),
                ("permissions", p.permissions.is_some()),
            ])?;
            return Ok(Reply(COLLAB_CREATE.at(path! {"orgId" => p.org_id}).body(patch).await?));
        };
        ensure_changes(&patch)?;
        let data = COLLABS.at(path! {"orgId" => p.org_id}).await?;
        let current = item_of(&data, &id, "协作组")?;
        let base = {
            let mut base = pick(current, &["name", "description", "permissions"]);
            let depts = field(current, "departments").as_array().into_iter().flatten();
            base["deptIds"] = depts.map(|dept| field(dept, "id").clone()).collect();
            base
        };
        Ok(Reply(
            COLLAB_UPDATE.at(path! {"orgId" => p.org_id, "groupId" => id}).body(merge(&base, &object(patch))).await?,
        ))
    }

    /// 删除协作组，部门之间互相开放的权限随之失效。
    #[tool(meta = kind::destructive())]
    async fn organizations_delete_collab_group(&self, Parameters(p): Parameters<CollabParams>) -> ToolResult {
        Ok(Reply(COLLAB_DELETE.at(path! {"orgId" => p.org_id, "groupId" => p.group_id}).await?))
    }
}
