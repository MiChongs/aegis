//! 管理员与权限：管理员账号与角色分配、自定义角色、授权策略与判定解释、临时权限、权限委托、管理员会话、在线统计。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{IsoTime, Limit, Page, Reason, Reply, ToolResult, app_id_of, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    ADMINS = GET "/api/admin/system/admins";
    ADMINS_ONLINE = GET "/api/admin/system/admins/online";
    ADMIN_CREATE = POST "/api/admin/system/admins";
    ADMIN_ACCESS = PUT "/api/admin/system/admins/:adminId/access";
    ADMIN_STATUS = PUT "/api/admin/system/admins/:adminId/status";
    ADMIN_SESSIONS = GET "/api/admin/system/admins/:adminId/sessions";
    ADMIN_FORCE_LOGOUT = POST "/api/admin/system/admins/:adminId/force-logout";
    SESSIONS = GET "/api/admin/system/sessions";
    SESSION_REVOKE = POST "/api/admin/system/sessions/:sessionId/revoke";

    ROLES = GET "/api/admin/system/roles";
    ROLE_TREE = GET "/api/admin/system/roles/permissions";
    ROLE_MATRIX = GET "/api/admin/system/roles/matrix";
    ROLE_GRAPH = GET "/api/admin/system/roles/graph";
    ROLE_IMPACT = GET "/api/admin/system/roles/:roleKey/impact";
    ROLE_CREATE = POST "/api/admin/system/roles";
    ROLE_UPDATE = PUT "/api/admin/system/roles/:roleKey";
    ROLE_DELETE = DELETE "/api/admin/system/roles/:roleKey";

    AUTHZ_MODEL = GET "/api/admin/system/authz/model";
    AUTHZ_POLICIES = GET "/api/admin/system/authz/policies";
    AUTHZ_SUBJECT = GET "/api/admin/system/authz/policies/subject";
    AUTHZ_EXPLAIN = POST "/api/admin/system/authz/explain";
    AUTHZ_RELOAD = POST "/api/admin/system/authz/reload";
    AUTHZ_ROLE_OVERRIDE = POST "/api/admin/system/authz/roles/override";
    AUTHZ_GRANTS = PUT "/api/admin/system/authz/admins/:adminId/grants";

    TEMP_PERMISSIONS = GET "/api/admin/system/temp-permissions";
    TEMP_GRANT = POST "/api/admin/system/temp-permissions";
    TEMP_REVOKE = POST "/api/admin/system/temp-permissions/:permId/revoke";
    DELEGATIONS = GET "/api/admin/system/delegations";
    DELEGATION_CREATE = POST "/api/admin/system/delegations";
    DELEGATION_REVOKE = POST "/api/admin/system/delegations/:delegationId/revoke";

    ONLINE_STATS = GET "/api/admin/system/online/stats";
    ONLINE_APP = GET "/api/admin/system/online/apps/:appkey";
    ONLINE_APP_USERS = GET "/api/admin/system/online/apps/:appkey/users";
}

fn default_tier() -> String {
    "admin".into()
}

// ── 管理员 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListParams {
    /// 只看当前在线的管理员
    #[serde(default)]
    pub online: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    /// 登录账号
    #[schemars(length(min = 3))]
    pub account: String,
    /// 初始密码（由用户提供；建议对方首次登录后修改）
    #[schemars(length(min = 8))]
    pub password: String,
    /// 显示名称
    #[serde(default)]
    pub display_name: String,
    /// 邮箱
    #[serde(default)]
    pub email: String,
    /// 身份：admin 管理员 / super 超级管理员 / system 系统管理员（后两者只有系统管理员能授予）
    #[serde(default = "default_tier")]
    #[schemars(extend("enum" = ["admin", "super", "system"]))]
    pub tier: String,
    /// 角色分配：[{roleKey, appid}]
    #[serde(default)]
    pub assignments: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetAccessParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 角色分配：[{roleKey, appid}]，appid 为空表示全局角色；角色见 admins_roles
    pub assignments: Vec<Map<String, Value>>,
    /// 身份档位；只有系统管理员能授予或收回 super / system
    #[serde(default = "default_tier")]
    #[schemars(extend("enum" = ["admin", "super", "system"]))]
    pub tier: String,
    /// 超级管理员的应用范围（应用 ID 列表）：限定后只在这些应用里有全部权限，平台级功能按个人授权（admins_set_policy target=admin）逐项放开；不填保持现状，传空列表为不限应用。只对 tier=super 有效
    #[serde(default)]
    #[schemars(extend("items" = {"type": "integer", "minimum": 1}))]
    pub app_scope: Option<Vec<i64>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// active 启用 / disabled 停用（停用即刻踢下线，其 MCP 密钥同时失效）
    #[schemars(extend("enum" = ["active", "disabled"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SessionsParams {
    /// 只看这个管理员的会话；不填看全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub admin_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeSessionsParams {
    /// 强制这个管理员全部下线
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub admin_id: Option<i64>,
    /// 只撤销这一个会话
    #[serde(default)]
    pub session_id: String,
}

// ── 角色 ──

fn default_roles_view() -> String {
    "catalog".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RolesParams {
    /// catalog 角色目录 / permissions 角色权限树 / matrix 权限矩阵 / graph 继承关系
    #[serde(default = "default_roles_view")]
    #[schemars(extend("enum" = ["catalog", "permissions", "matrix", "graph"]))]
    pub view: String,
    /// 给角色 key 时改为预览修改该角色会影响哪些管理员
    #[serde(default)]
    pub impact_of: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRoleParams {
    /// 角色 key（新建时自定义，修改时指定已有的自定义角色）
    #[schemars(length(min = 2))]
    pub role_key: String,
    /// 角色名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 权限点列表，支持 `ticket:*` 前缀通配
    pub permissions: Vec<String>,
    /// true 新建 / false 修改
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub create_new: bool,
    /// 角色说明
    #[serde(default)]
    pub description: String,
    /// 角色等级
    #[serde(default)]
    pub level: Option<i64>,
    /// 新建时的作用域
    #[serde(default)]
    #[schemars(extend("enum" = ["", "global", "app"]))]
    pub scope: String,
    /// 新建时继承的基础角色
    #[serde(default)]
    pub base_role: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteRoleParams {
    /// 要删除的自定义角色 key
    #[schemars(length(min = 2))]
    pub role_key: String,
}

// ── 授权策略 ──

fn default_authz_view() -> String {
    "model".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AuthzParams {
    /// model 授权模型 / policies 生效中的全部策略 / subject 某主体的策略
    #[serde(default = "default_authz_view")]
    #[schemars(extend("enum" = ["model", "policies", "subject"]))]
    pub view: String,
    /// view=subject 时的主体，如 admin:12 / role:app_admin
    #[serde(default)]
    pub subject: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExplainParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 权限点，如 app:user:write
    #[schemars(length(min = 3))]
    pub permission: String,
    /// 在哪个应用作用域下判定（appKey 或 ID）；空为平台级
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetPolicyParams {
    /// role 对角色增减 / admin 对某个管理员直接授予或禁止
    #[schemars(extend("enum" = ["role", "admin"]))]
    pub target: String,
    /// target=role 时的角色
    #[serde(default)]
    pub role_key: String,
    /// target=role：追加允许的权限点
    #[serde(default)]
    pub allow: Option<Vec<String>>,
    /// target=role：显式禁止的权限点
    #[serde(default)]
    pub deny: Option<Vec<String>>,
    /// target=role：继承的角色
    #[serde(default)]
    pub inherits: Option<Vec<String>>,
    /// target=admin 时的管理员
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub admin_id: Option<i64>,
    /// target=admin：整体替换的授予列表 [{permission, effect: allow|deny, appid, note}]
    #[serde(default)]
    pub grants: Option<Vec<Map<String, Value>>>,
    /// 策略备注
    #[serde(default)]
    pub note: String,
}

// ── 临时权限与委托 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TempPermissionsParams {
    /// 只看这个管理员的
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub admin_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GrantTempPermissionParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// 临时授予的权限点
    #[schemars(length(min = 3))]
    pub permission: String,
    /// 到期时间 ISO 8601
    #[schemars(length(min = 10))]
    pub expires_at: String,
    pub reason: Reason,
    /// 限定在某个应用（appKey 或 ID）；空为平台级
    #[serde(default)]
    pub app: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeTempPermissionParams {
    /// 临时权限 ID
    #[schemars(range(min = 1))]
    pub permission_id: i64,
}

fn default_delegation_role() -> String {
    "delegator".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DelegationsParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub admin_id: i64,
    /// delegator 他委托出去的 / delegate 委托给他的
    #[serde(default = "default_delegation_role")]
    #[schemars(extend("enum" = ["delegator", "delegate"]))]
    pub role: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DelegateParams {
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub delegator_id: i64,
    /// 管理员 ID
    #[schemars(range(min = 1))]
    pub delegate_id: i64,
    pub reason: Reason,
    #[serde(default)]
    pub expires_at: IsoTime,
    /// 委托范围，如 all / app
    #[serde(default)]
    pub scope: String,
    /// 范围对象 ID（如应用 ID）
    #[serde(default)]
    pub scope_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeDelegationParams {
    /// 权限委托 ID
    #[schemars(range(min = 1))]
    pub delegation_id: i64,
}

// ── 在线 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OnlineParams {
    /// 给应用时看该应用的在线情况；空为全站统计
    #[serde(default)]
    pub app: String,
    /// 给应用时同时列在线用户
    #[serde(default)]
    pub users: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[tool_router(router = admins_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 管理员 ──

    /// 管理员列表（含角色分配、状态、最近登录），或当前在线管理员。
    #[tool(meta = kind::read())]
    async fn admins_list(&self, Parameters(p): Parameters<ListParams>) -> ToolResult {
        let route = if p.online { ADMINS_ONLINE } else { ADMINS };
        Ok(Reply(route.call().await?))
    }

    /// 新建管理员账号。需要「管理员：新增」（system:admin:create）。授予超级管理员 / 系统管理员前务必与用户确认。
    #[tool(meta = kind::write())]
    async fn admins_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        let is_super = p.tier != "admin";
        Ok(Reply(
            ADMIN_CREATE
                .call()
                .body(body! {
                    "account" => p.account, "password" => p.password, "displayName" => p.display_name,
                    "email" => p.email, "tier" => p.tier, "isSuperAdmin" => is_super,
                    "assignments" => p.assignments.unwrap_or_default(),
                })
                .await?,
        ))
    }

    /// 整体替换一个管理员的身份档位与角色分配（立即生效），超级管理员还可限定应用范围。只能管理档位低于自己的人，不能改自己。先用 admins_list 看清现状并向用户确认。
    #[tool(meta = kind::destructive())]
    async fn admins_set_access(&self, Parameters(p): Parameters<SetAccessParams>) -> ToolResult {
        let mut payload = Map::new();
        payload.insert("assignments".into(), json!(p.assignments));
        payload.insert("isSuperAdmin".into(), json!(p.tier != "admin"));
        payload.insert("tier".into(), json!(p.tier));
        if let Some(app_scope) = &p.app_scope {
            payload.insert("appScope".into(), json!(app_scope));
        }
        Ok(Reply(ADMIN_ACCESS.at(path! {"adminId" => p.admin_id}).body(payload).await?))
    }

    /// 启用或停用管理员账号。
    #[tool(meta = kind::destructive())]
    async fn admins_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(ADMIN_STATUS.at(path! {"adminId" => p.admin_id}).body(json!({"status": p.status})).await?))
    }

    /// 管理员登录会话（设备、IP、最近活动）。
    #[tool(meta = kind::read())]
    async fn admins_sessions(&self, Parameters(p): Parameters<SessionsParams>) -> ToolResult {
        if let Some(admin_id) = p.admin_id {
            return Ok(Reply(ADMIN_SESSIONS.at(path! {"adminId" => admin_id}).await?));
        }
        Ok(Reply(SESSIONS.call().query(q! {"page" => p.page, "limit" => p.limit}).await?))
    }

    /// 强制管理员下线：撤销单个会话，或该管理员的全部会话。
    #[tool(meta = kind::destructive())]
    async fn admins_revoke_sessions(&self, Parameters(p): Parameters<RevokeSessionsParams>) -> ToolResult {
        if !p.session_id.is_empty() {
            return Ok(Reply(SESSION_REVOKE.at(path! {"sessionId" => p.session_id}).await?));
        }
        if let Some(admin_id) = p.admin_id {
            return Ok(Reply(ADMIN_FORCE_LOGOUT.at(path! {"adminId" => admin_id}).await?));
        }
        fail!("需要 admin_id 或 session_id");
    }

    // ── 角色 ──

    /// 角色与权限：目录、权限树、矩阵、继承图，或某个角色的变更影响预览。
    #[tool(meta = kind::read())]
    async fn admins_roles(&self, Parameters(p): Parameters<RolesParams>) -> ToolResult {
        if !p.impact_of.is_empty() {
            return Ok(Reply(ROLE_IMPACT.at(path! {"roleKey" => p.impact_of}).await?));
        }
        let route = match p.view.as_str() {
            "permissions" => ROLE_TREE,
            "matrix" => ROLE_MATRIX,
            "graph" => ROLE_GRAPH,
            _ => ROLES,
        };
        Ok(Reply(route.call().await?))
    }

    /// 新建或修改自定义角色。改动立即影响所有持有该角色的管理员，修改前可先用 admins_roles(impact_of=...) 预览。
    #[tool(meta = kind::write())]
    async fn admins_save_role(&self, Parameters(p): Parameters<SaveRoleParams>) -> ToolResult {
        if p.create_new {
            return Ok(Reply(
                ROLE_CREATE
                    .call()
                    .body(body! {
                        "roleKey" => p.role_key, "name" => p.name, "permissions" => p.permissions,
                        "description" => p.description, "level" => p.level, "scope" => non_empty(&p.scope),
                        "baseRole" => non_empty(&p.base_role),
                    })
                    .await?,
            ));
        }
        Ok(Reply(
            ROLE_UPDATE
                .at(path! {"roleKey" => p.role_key})
                .body(body! {
                    "name" => p.name, "permissions" => p.permissions, "description" => p.description, "level" => p.level,
                })
                .await?,
        ))
    }

    /// 删除自定义角色（持有者随即失去其权限）。
    #[tool(meta = kind::destructive())]
    async fn admins_delete_role(&self, Parameters(p): Parameters<DeleteRoleParams>) -> ToolResult {
        Ok(Reply(ROLE_DELETE.at(path! {"roleKey" => p.role_key}).await?))
    }

    // ── 授权策略 ──

    /// 授权引擎自述：权限目录、内置角色、路由规则，或当前生效的策略。
    #[tool(meta = kind::read())]
    async fn admins_authz(&self, Parameters(p): Parameters<AuthzParams>) -> ToolResult {
        if p.view == "subject" {
            if p.subject.is_empty() {
                fail!("view=subject 需要 subject");
            }
            return Ok(Reply(AUTHZ_SUBJECT.call().query(q! {"subject" => p.subject}).await?));
        }
        let route = if p.view == "model" { AUTHZ_MODEL } else { AUTHZ_POLICIES };
        Ok(Reply(route.call().await?))
    }

    /// 解释「某管理员在某作用域下能不能做某事、为什么」——排查 403 的首选。
    #[tool(meta = kind::write_idempotent())]
    async fn admins_explain(&self, Parameters(p): Parameters<ExplainParams>) -> ToolResult {
        let app_id = if p.app.is_empty() { None } else { Some(app_id_of(&p.app).await?) };
        Ok(Reply(
            AUTHZ_EXPLAIN
                .call()
                .body(body! {"adminId" => p.admin_id, "permission" => p.permission, "appid" => app_id})
                .await?,
        ))
    }

    /// 修改授权策略（超级管理员）：对任意角色做增减，或对单个管理员直接授予 / 禁止。一条 allow 就是提权，先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn admins_set_policy(&self, Parameters(p): Parameters<SetPolicyParams>) -> ToolResult {
        if p.target == "role" {
            if p.role_key.is_empty() {
                fail!("target=role 需要 role_key");
            }
            return Ok(Reply(
                AUTHZ_ROLE_OVERRIDE
                    .call()
                    .body(body! {
                        "roleKey" => p.role_key, "allow" => p.allow.unwrap_or_default(),
                        "deny" => p.deny.unwrap_or_default(), "inherits" => p.inherits, "note" => p.note,
                    })
                    .await?,
            ));
        }
        let (Some(admin_id), Some(grants)) = (p.admin_id, p.grants) else {
            fail!("target=admin 需要 admin_id 与 grants");
        };
        Ok(Reply(AUTHZ_GRANTS.at(path! {"adminId" => admin_id}).body(json!({"grants": grants})).await?))
    }

    /// 让所有实例重新加载授权策略（排障用，超级管理员）。
    #[tool(meta = kind::write_idempotent())]
    async fn admins_reload_policies(&self) -> ToolResult {
        Ok(Reply(AUTHZ_RELOAD.call().await?))
    }

    // ── 临时权限与委托 ──

    /// 临时权限（到点自动失效）列表。
    #[tool(meta = kind::read())]
    async fn admins_temp_permissions(&self, Parameters(p): Parameters<TempPermissionsParams>) -> ToolResult {
        Ok(Reply(TEMP_PERMISSIONS.call().query(q! {"adminId" => p.admin_id}).await?))
    }

    /// 授予临时权限，到期自动失效。
    #[tool(meta = kind::write())]
    async fn admins_grant_temp_permission(&self, Parameters(p): Parameters<GrantTempPermissionParams>) -> ToolResult {
        let app_id = if p.app.is_empty() { None } else { Some(app_id_of(&p.app).await?) };
        Ok(Reply(
            TEMP_GRANT
                .call()
                .body(body! {
                    "adminId" => p.admin_id, "permission" => p.permission, "expiresAt" => p.expires_at,
                    "reason" => p.reason, "appId" => app_id,
                })
                .await?,
        ))
    }

    /// 提前收回一条临时权限。
    #[tool(meta = kind::destructive())]
    async fn admins_revoke_temp_permission(&self, Parameters(p): Parameters<RevokeTempPermissionParams>) -> ToolResult {
        Ok(Reply(TEMP_REVOKE.at(path! {"permId" => p.permission_id}).await?))
    }

    /// 权限委托记录。
    #[tool(meta = kind::read())]
    async fn admins_delegations(&self, Parameters(p): Parameters<DelegationsParams>) -> ToolResult {
        Ok(Reply(DELEGATIONS.call().query(q! {"adminId" => p.admin_id, "role" => p.role}).await?))
    }

    /// 创建权限委托（被委托人在期限内代行委托人的权限）。
    #[tool(meta = kind::write())]
    async fn admins_delegate(&self, Parameters(p): Parameters<DelegateParams>) -> ToolResult {
        Ok(Reply(
            DELEGATION_CREATE
                .call()
                .body(body! {
                    "delegatorId" => p.delegator_id, "delegateId" => p.delegate_id, "reason" => p.reason,
                    "expiresAt" => non_empty(&p.expires_at), "scope" => non_empty(&p.scope), "scopeId" => p.scope_id,
                })
                .await?,
        ))
    }

    /// 撤销一条权限委托。
    #[tool(meta = kind::destructive())]
    async fn admins_revoke_delegation(&self, Parameters(p): Parameters<RevokeDelegationParams>) -> ToolResult {
        Ok(Reply(DELEGATION_REVOKE.at(path! {"delegationId" => p.delegation_id}).await?))
    }

    // ── 在线 ──

    /// 终端用户实时在线统计：全站或某个应用，可列在线用户。
    #[tool(meta = kind::read())]
    async fn admins_online(&self, Parameters(p): Parameters<OnlineParams>) -> ToolResult {
        if p.app.is_empty() {
            return Ok(Reply(ONLINE_STATS.call().await?));
        }
        let mut result = Map::new();
        result.insert("stats".into(), ONLINE_APP.at(path! {"appkey" => p.app}).await?);
        if p.users {
            let users =
                ONLINE_APP_USERS.at(path! {"appkey" => p.app}).query(q! {"page" => p.page, "limit" => p.limit}).await?;
            result.insert("users".into(), users);
        }
        Ok(Reply(Value::Object(result)))
    }
}
