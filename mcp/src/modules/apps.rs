//! 应用：列表、详情、新建与修改、启停与注册登录开关、登录策略、统计、工作台、治理视图。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Reply, ToolResult, kind};
use crate::{body, path, q, routes};

routes! {
    APPS = GET "/api/admin/apps";
    APP = GET "/api/admin/apps/:appkey";
    APP_CREATE = POST "/api/admin/apps";
    APP_UPDATE = PUT "/api/admin/apps/:appkey";
    APP_DELETE = DELETE "/api/admin/apps/:appkey";
    APP_POLICY = GET "/api/admin/apps/:appkey/policy";
    APP_POLICY_UPDATE = PUT "/api/admin/apps/:appkey/policy";
    APP_STATS = GET "/api/admin/apps/:appkey/stats";
    APP_USER_TREND = GET "/api/admin/apps/:appkey/stats/user-trend";
    APP_REGIONS = GET "/api/admin/apps/:appkey/stats/regions";
    APP_AUTH_SOURCES = GET "/api/admin/apps/:appkey/stats/auth-sources";
    APP_GOVERNANCE = GET "/api/admin/apps/:appkey/governance";
    APP_GOVERNANCE_HISTORY = GET "/api/admin/apps/:appkey/governance/history";
    DASHBOARD = GET "/api/admin/dashboard";
}

/// apps_list 每个应用保留的字段。
const LIST_FIELDS: [&str; 7] = ["id", "name", "appKey", "status", "registerStatus", "loginStatus", "createdAt"];

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    /// 应用名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub status: bool,
    /// 是否开放注册
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub register_status: bool,
    /// 是否开放登录
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub login_status: bool,
    /// 应用设置（键值对）
    #[serde(default)]
    pub settings: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    pub app: AppRef,
    /// 新名称，不改留空
    #[serde(default)]
    pub name: Option<String>,
    /// 启用 / 停用整个应用（停用后用户无法使用）
    #[serde(default)]
    pub status: Option<bool>,
    /// 停用原因（用户可见）
    #[serde(default)]
    pub disabled_reason: Option<String>,
    /// 开放 / 关闭注册
    #[serde(default)]
    pub register_status: Option<bool>,
    /// 关闭注册的原因（用户可见）
    #[serde(default)]
    pub disabled_register_reason: Option<String>,
    /// 开放 / 关闭登录
    #[serde(default)]
    pub login_status: Option<bool>,
    /// 关闭登录的原因（用户可见）
    #[serde(default)]
    pub disabled_login_reason: Option<String>,
    /// 应用设置（键值对，按后端语义合并或覆盖）
    #[serde(default)]
    pub settings: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdatePolicyParams {
    pub app: AppRef,
    /// 是否允许多设备同时登录
    #[serde(default)]
    pub multi_device_login: Option<bool>,
    /// 同时在线设备上限，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub multi_device_limit: Option<i64>,
    /// 登录校验设备
    #[serde(default)]
    pub login_check_device: Option<bool>,
    /// 设备校验超时（秒）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub login_check_device_timeout: Option<i64>,
    /// 登录校验 IP
    #[serde(default)]
    pub login_check_ip: Option<bool>,
    /// 登录校验账号
    #[serde(default)]
    pub login_check_user: Option<bool>,
    /// 注册校验 IP
    #[serde(default)]
    pub register_check_ip: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 另取最近 N 天的用户增长趋势，0 为不取
    #[serde(default)]
    #[schemars(range(min = 0, max = 365))]
    pub trend_days: i64,
    /// 另取用户地域分布的维度，空为不取
    #[serde(default)]
    #[schemars(extend("enum" = ["", "country", "province", "city"]))]
    pub regions: String,
    /// 另取注册 / 登录来源分布
    #[serde(default)]
    pub auth_sources: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GovernanceParams {
    pub app: AppRef,
    /// 同时取治理历史
    #[serde(default)]
    pub history: bool,
}

#[tool_router(router = apps_router, vis = "pub(crate)")]
impl AegisServer {
    /// 列出这把密钥可访问的应用（ID、名称、appKey、启用状态、注册 / 登录开关）。
    #[tool(meta = kind::read())]
    async fn apps_list(&self) -> ToolResult {
        let items = APPS.call().await?;
        let list: Vec<Value> = items
            .as_array()
            .into_iter()
            .flatten()
            .map(|item| {
                let picked: Map<String, Value> = LIST_FIELDS
                    .iter()
                    .map(|key| ((*key).to_owned(), item.get(*key).cloned().unwrap_or(Value::Null)))
                    .collect();
                Value::Object(picked)
            })
            .collect();
        Ok(Reply(Value::Array(list)))
    }

    /// 一个应用的完整信息与设置。
    #[tool(meta = kind::read())]
    async fn apps_get(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(APP.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建应用。创建者自动成为该应用的管理员。
    #[tool(meta = kind::write())]
    async fn apps_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        Ok(Reply(
            APP_CREATE
                .call()
                .body(body! {
                    "name" => p.name, "status" => p.status, "registerStatus" => p.register_status,
                    "loginStatus" => p.login_status, "settings" => p.settings,
                })
                .await?,
        ))
    }

    /// 修改应用基本信息与开关。只传要改的字段。关闭登录或停用应用会立刻影响全部用户，执行前先确认。
    #[tool(meta = kind::write())]
    async fn apps_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        Ok(Reply(
            APP_UPDATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "name" => p.name, "status" => p.status, "disabledReason" => p.disabled_reason,
                    "registerStatus" => p.register_status, "disabledRegisterReason" => p.disabled_register_reason,
                    "loginStatus" => p.login_status, "disabledLoginReason" => p.disabled_login_reason, "settings" => p.settings,
                })
                .await?,
        ))
    }

    /// 删除应用及其全部数据（不可恢复）。务必先向用户确认应用名称与 ID。
    #[tool(meta = kind::destructive())]
    async fn apps_delete(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(APP_DELETE.at(path! {"appkey" => p.app}).await?))
    }

    /// 应用的登录策略：多设备登录、设备 / IP / 账号校验、注册 IP 校验。
    #[tool(meta = kind::read())]
    async fn apps_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(APP_POLICY.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改应用登录策略。只传要改的字段（未传的保持原值）。
    #[tool(meta = kind::write())]
    async fn apps_update_policy(&self, Parameters(p): Parameters<UpdatePolicyParams>) -> ToolResult {
        let current = APP_POLICY.at(path! {"appkey" => p.app}).await?;
        let mut merged = current.as_object().cloned().unwrap_or_default();
        let patch = body! {
            "multiDeviceLogin" => p.multi_device_login, "multiDeviceLimit" => p.multi_device_limit,
            "loginCheckDevice" => p.login_check_device, "loginCheckDeviceTimeOut" => p.login_check_device_timeout,
            "loginCheckIp" => p.login_check_ip, "loginCheckUser" => p.login_check_user, "registerCheckIp" => p.register_check_ip,
        };
        if let Value::Object(patch) = patch {
            merged.extend(patch);
        }
        Ok(Reply(APP_POLICY_UPDATE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }

    /// 应用用户统计（总数、今日新增、活跃、登录成功失败），可附带增长趋势、地域分布、来源分布。
    #[tool(meta = kind::read())]
    async fn apps_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("stats".into(), APP_STATS.at(path! {"appkey" => p.app}).await?);
        if p.trend_days != 0 {
            let trend = APP_USER_TREND.at(path! {"appkey" => p.app}).query(q! {"days" => p.trend_days}).await?;
            result.insert("userTrend".into(), trend);
        }
        if !p.regions.is_empty() {
            let regions =
                APP_REGIONS.at(path! {"appkey" => p.app}).query(q! {"type" => p.regions, "limit" => 50}).await?;
            result.insert("regions".into(), regions);
        }
        if p.auth_sources {
            result.insert("authSources".into(), APP_AUTH_SOURCES.at(path! {"appkey" => p.app}).await?);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 管理工作台总览（内容按当前管理员身份裁剪）。
    #[tool(meta = kind::read())]
    async fn apps_dashboard(&self) -> ToolResult {
        Ok(Reply(DASHBOARD.call().await?))
    }

    /// 平台对该应用的治理状态（限制 / 冻结 / 停运等）与申诉情况。
    #[tool(meta = kind::read())]
    async fn apps_governance(&self, Parameters(p): Parameters<GovernanceParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("governance".into(), APP_GOVERNANCE.at(path! {"appkey" => p.app}).await?);
        if p.history {
            result.insert("history".into(), APP_GOVERNANCE_HISTORY.at(path! {"appkey" => p.app}).await?);
        }
        Ok(Reply(Value::Object(result)))
    }
}
