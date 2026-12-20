//! 应用用户：检索与详情、资料与启停、删除、密码与头像、会话、封禁、OAuth2 授权、登录绑定、安全要素、账号注销、登录设备数、用户云存储。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, UserId, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    // ── 用户本体 ──
    USERS = GET "/api/admin/apps/:appkey/users";
    USER = GET "/api/admin/apps/:appkey/users/:userId";
    USER_DELETE = DELETE "/api/admin/apps/:appkey/users/:userId";
    USER_PROFILE = PUT "/api/admin/apps/:appkey/users/:userId/profile";
    USER_STATUS = PUT "/api/admin/apps/:appkey/users/:userId/status";
    USER_STATUS_BATCH = PUT "/api/admin/apps/:appkey/users/status/batch";
    USER_RESET_PASSWORD = POST "/api/admin/apps/:appkey/users/:userId/reset-password";
    USER_AVATAR_REMOVE = DELETE "/api/admin/apps/:appkey/users/:userId/avatar";
    USER_DEVICES = GET "/api/admin/apps/:appkey/users/devices";
    USER_WALLET = GET "/api/admin/apps/:appkey/users/:userId/wallet";
    USER_AD_POLICY = GET "/api/admin/apps/:appkey/users/:userId/ad-policy";

    // ── 会话 ──
    SESSIONS = GET "/api/admin/apps/:appkey/users/:userId/sessions";
    SESSION_REVOKE = DELETE "/api/admin/apps/:appkey/users/:userId/sessions/:tokenHash";
    SESSIONS_REVOKE_BATCH = POST "/api/admin/apps/:appkey/users/:userId/sessions/revoke-batch";
    SESSIONS_REVOKE_ALL = POST "/api/admin/apps/:appkey/users/:userId/revoke-sessions";

    // ── 封禁 ──
    BANS = GET "/api/admin/apps/:appkey/users/:userId/bans";
    BAN_ACTIVE = GET "/api/admin/apps/:appkey/users/:userId/bans/active";
    BAN_CREATE = POST "/api/admin/apps/:appkey/users/:userId/bans";
    BAN_BATCH = POST "/api/admin/apps/:appkey/users/bans/batch";
    BAN_REVOKE = POST "/api/admin/apps/:appkey/users/:userId/bans/:banId/revoke";

    // ── OAuth2 授权与登录绑定 ──
    OAUTH2_GRANTS = GET "/api/admin/apps/:appkey/users/:userId/oauth2-grants";
    OAUTH2_GRANTS_REVOKE = DELETE "/api/admin/apps/:appkey/users/:userId/oauth2-grants";
    LOGIN_BASELINE = GET "/api/admin/apps/:appkey/login-baseline/:userid";
    LOGIN_BASELINE_RESET = DELETE "/api/admin/apps/:appkey/login-baseline/:userid";

    // ── 安全要素 ──
    SECURITY = GET "/api/admin/apps/:appkey/users/:userId/security";
    SECURITY_TOTP_DISABLE = POST "/api/admin/apps/:appkey/users/:userId/security/totp/disable";
    SECURITY_RECOVERY_REVOKE = POST "/api/admin/apps/:appkey/users/:userId/security/recovery-codes/revoke";
    SECURITY_PASSKEY_REVOKE = POST "/api/admin/apps/:appkey/users/:userId/security/passkeys/:passkeyId/revoke";
    SECURITY_OAUTH_REVOKE = POST "/api/admin/apps/:appkey/users/:userId/security/oauth-bindings/:provider/revoke";
    SECURITY_RESET = POST "/api/admin/apps/:appkey/users/:userId/security/reset";

    // ── 账号注销 ──
    DELETION_CATALOG = GET "/api/admin/apps/:appkey/account-deletion/catalog";
    DELETION_SETTINGS = GET "/api/admin/apps/:appkey/account-deletion/settings";
    DELETION_SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/account-deletion/settings";
    DELETION_STATS = GET "/api/admin/apps/:appkey/account-deletion/stats";
    DELETION_REQUESTS = GET "/api/admin/apps/:appkey/account-deletion/requests";
    DELETION_REQUEST = GET "/api/admin/apps/:appkey/account-deletion/requests/:requestId";
    DELETION_APPROVE = POST "/api/admin/apps/:appkey/account-deletion/requests/:requestId/approve";
    DELETION_REJECT = POST "/api/admin/apps/:appkey/account-deletion/requests/:requestId/reject";
    DELETION_CANCEL = POST "/api/admin/apps/:appkey/account-deletion/requests/:requestId/cancel";
    DELETION_EXECUTE = POST "/api/admin/apps/:appkey/account-deletion/requests/:requestId/execute";
    DELETION_RESCHEDULE = POST "/api/admin/apps/:appkey/account-deletion/requests/:requestId/reschedule";
    DELETION_TOMBSTONES = GET "/api/admin/apps/:appkey/account-deletion/tombstones";
    DELETION_TOMBSTONE_RELEASE = DELETE "/api/admin/apps/:appkey/account-deletion/tombstones/:tombstoneId";
    USER_DELETION = GET "/api/admin/apps/:appkey/users/:userId/account-deletion";
    USER_DELETION_CREATE = POST "/api/admin/apps/:appkey/users/:userId/account-deletion";

    // ── 登录设备数控制 ──
    DL_OVERVIEW = GET "/api/admin/apps/:appkey/device-limit";
    DL_POLICY = GET "/api/admin/apps/:appkey/device-limit/policy";
    DL_POLICY_SAVE = PUT "/api/admin/apps/:appkey/device-limit/policy";
    DL_SIMULATE = POST "/api/admin/apps/:appkey/device-limit/simulate";
    DL_EVENTS = GET "/api/admin/apps/:appkey/device-limit/events";
    DL_OVERRIDES = GET "/api/admin/apps/:appkey/device-limit/overrides";
    DL_OVERRIDE_SAVE = PUT "/api/admin/apps/:appkey/device-limit/overrides/:userId";
    DL_OVERRIDE_DELETE = DELETE "/api/admin/apps/:appkey/device-limit/overrides/:userId";
    DL_USER = GET "/api/admin/apps/:appkey/device-limit/users/:userId";
    DL_REMOVE = POST "/api/admin/apps/:appkey/device-limit/users/:userId/remove";
    DL_ENFORCE = POST "/api/admin/apps/:appkey/device-limit/users/:userId/enforce";
    DL_LEDGER_RESET = DELETE "/api/admin/apps/:appkey/device-limit/users/:userId/ledger";

    // ── 用户云存储 ──
    CLOUD_USERS = GET "/api/admin/apps/:appkey/cloud-storage/users";
    CLOUD_USER = GET "/api/admin/apps/:appkey/users/:userId/cloud-storage";
    CLOUD_USER_SAVE = PUT "/api/admin/apps/:appkey/users/:userId/cloud-storage";
    CLOUD_USER_PURGE = DELETE "/api/admin/apps/:appkey/users/:userId/cloud-storage";
    CLOUD_ITEMS = GET "/api/admin/apps/:appkey/users/:userId/cloud-storage/items";
    CLOUD_ITEM = GET "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId";
    CLOUD_ITEM_DELETE = DELETE "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId";
    CLOUD_ITEM_REVISIONS = GET "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId/revisions";
    CLOUD_ITEM_LINK = POST "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId/link";
    CLOUD_ITEM_RESTORE = POST "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId/restore";
    CLOUD_ITEM_ROLLBACK = POST "/api/admin/apps/:appkey/users/:userId/cloud-storage/items/:itemId/rollback";
}

/// body! 的结果取成对象，便于继续追加字段。
fn into_map(value: Value) -> Map<String, Value> {
    match value {
        Value::Object(map) => map,
        _ => Map::new(),
    }
}

/// 浅合并：patch 的每个键（含 null）覆盖 base，与 Python 的 `{**base, **patch}` 一致。
fn overlay(base: &Value, patch: &Map<String, Value>) -> Map<String, Value> {
    let mut out = base.as_object().cloned().unwrap_or_default();
    for (key, value) in patch {
        out.insert(key.clone(), value.clone());
    }
    out
}

// ═══════════════════════ 检索与详情 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SearchParams {
    pub app: AppRef,
    /// 模糊关键字（账号 / 昵称 / 邮箱 / 手机号等；5–12 位纯数字也按用户号码精确匹配）
    #[serde(default)]
    pub keyword: String,
    /// 账号（精确或前缀匹配，按后端实现）
    #[serde(default)]
    pub account: String,
    /// 昵称
    #[serde(default)]
    pub nickname: String,
    /// 邮箱
    #[serde(default)]
    pub email: String,
    /// 手机号
    #[serde(default)]
    pub phone: String,
    /// 邀请码
    #[serde(default)]
    pub invite_code: String,
    /// 注册 IP
    #[serde(default)]
    pub register_ip: String,
    /// 设备标识 markcode
    #[serde(default)]
    pub markcode: String,
    /// 自定义 ID
    #[serde(default)]
    pub custom_id: String,
    /// 按用户 ID 精确查
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 按一批用户 ID 取
    #[serde(default)]
    pub ids: Option<Vec<i64>>,
    /// 只看启用（true）或禁用（false）的用户，留空不限
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 注册时间起，ISO 8601 或 YYYY-MM-DD
    #[serde(default)]
    pub created_from: String,
    /// 注册时间止，ISO 8601 或 YYYY-MM-DD（只给日期时含当天全天）
    #[serde(default)]
    pub created_to: String,
    /// 排序字段，默认 createdAt
    #[serde(default)]
    #[schemars(extend("enum" = ["", "createdAt", "updatedAt", "id", "account", "integral", "experience", "vipExpireAt", "registerTime", "nickname", "email"]))]
    pub sort: String,
    /// 排序方向，默认 desc
    #[serde(default)]
    #[schemars(extend("enum" = ["", "asc", "desc"]))]
    pub order: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 附加信息：active_ban 当前封禁、bans 封禁记录、sessions 在线会话、wallet 钱包摘要、oauth2_grants 第三方授权、login_baseline 登录绑定、account_deletion 注销状况、device_limit 设备数视图、cloud_storage 云存储概况、ad_policy 广告策略画像
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["active_ban", "bans", "sessions", "wallet", "oauth2_grants", "login_baseline", "account_deletion", "device_limit", "cloud_storage", "ad_policy"]}))]
    pub include: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DevicesParams {
    pub app: AppRef,
    /// 设备关键字（设备码、型号等）
    #[serde(default)]
    pub keyword: String,
    /// 只看某个用户的设备
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 按设备 ID 批量取
    #[serde(default)]
    pub ids: Option<Vec<String>>,
    /// 最多返回条数
    #[serde(default = "crate::toolkit::limits::l30")]
    pub limit: Limit,
}

// ═══════════════════════ 资料、启停、删除 ═══════════════════════

/// 只带应用与用户的工具参数。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

pub type DeleteParams = UserParams;
pub type RemoveAvatarParams = UserParams;
pub type SessionsParams = UserParams;
pub type Oauth2GrantsParams = UserParams;
pub type SecurityParams = UserParams;
pub type LoginBaselineParams = UserParams;
pub type ResetLoginBaselineParams = UserParams;
pub type UserDeletionParams = UserParams;
pub type DeleteDeviceLimitOverrideParams = UserParams;
pub type DeviceLimitUserParams = UserParams;
pub type EnforceDeviceLimitParams = UserParams;
pub type CloudStorageParams = UserParams;
pub type PurgeCloudStorageParams = UserParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateProfileParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 昵称，不改留空
    #[serde(default)]
    pub nickname: Option<String>,
    /// 邮箱；传空串为解绑
    #[serde(default)]
    pub email: Option<String>,
    /// 手机号；传空串为解绑
    #[serde(default)]
    pub phone: Option<String>,
    /// 外部 http(s) 头像链接；空串回到默认头像
    #[serde(default)]
    pub avatar: Option<String>,
    /// 生日 YYYY-MM-DD；空串为清空
    #[serde(default)]
    pub birthday: Option<String>,
    /// 清空生日
    #[serde(default)]
    pub clear_birthday: bool,
    /// 个人简介
    #[serde(default)]
    pub bio: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 启用（true）或禁用（false）
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 禁用到期时间（ISO 8601），到期自动解禁；留空为不限期
    #[serde(default)]
    pub disabled_end_time: IsoTime,
    /// 清除禁用到期时间
    #[serde(default)]
    pub clear_disabled_end_time: bool,
    /// 禁用原因（用户可见）
    #[serde(default)]
    pub disabled_reason: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusBatchParams {
    pub app: AppRef,
    /// 用户 ID 列表（管理端主键）
    #[schemars(length(min = 1, max = 500), extend("items" = {"type": "integer", "minimum": 1}))]
    pub user_ids: Vec<i64>,
    /// 启用（true）或禁用（false）
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 禁用到期时间（ISO 8601）
    #[serde(default)]
    pub disabled_end_time: IsoTime,
    /// 清除禁用到期时间
    #[serde(default)]
    pub clear_disabled_end_time: bool,
    /// 禁用原因（用户可见）
    #[serde(default)]
    pub disabled_reason: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ResetPasswordParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 新密码（按应用密码规则校验）
    #[schemars(length(min = 1))]
    pub new_password: String,
}

/// 启停请求体：至少要有一个字段。
fn status_body(
    enabled: Option<bool>,
    disabled_end_time: &IsoTime,
    clear_disabled_end_time: bool,
    disabled_reason: &Option<String>,
) -> Result<Map<String, Value>, ToolError> {
    let mut payload = into_map(body! {"enabled" => enabled, "disabledReason" => disabled_reason});
    if !disabled_end_time.is_empty() {
        payload.insert("disabledEndTime".into(), json!(disabled_end_time));
    }
    if clear_disabled_end_time {
        payload.insert("clearDisabledEndTime".into(), json!(true));
    }
    if payload.is_empty() {
        return Err(ToolError::new(
            "需要 enabled / disabled_end_time / clear_disabled_end_time / disabled_reason 之一",
        ));
    }
    Ok(payload)
}

// ═══════════════════════ 会话 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeSessionsParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 要撤销的会话 tokenHash；一个走单个撤销，多个走批量撤销
    #[serde(default)]
    pub token_hashes: Option<Vec<String>>,
    /// 踢出该用户的全部会话（同时断开实时连接）
    #[serde(default)]
    pub all_sessions: bool,
}

// ═══════════════════════ 封禁 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BansParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 只取当前生效的那条封禁
    #[serde(default)]
    pub active_only: bool,
    /// 按状态过滤封禁记录
    #[serde(default)]
    #[schemars(extend("enum" = ["", "active", "expired", "revoked"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BanParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 封禁原因（用户被拒时可见，也进申诉记录）
    #[schemars(length(min = 1))]
    pub reason: String,
    /// 封禁类型：temporary 临时（必须给 end_at）、permanent 永久；留空按是否给 end_at 推断
    #[serde(default)]
    #[schemars(extend("enum" = ["", "temporary", "permanent"]))]
    pub ban_type: String,
    /// 封禁范围：all 全部访问（当场撤销全部会话与授权，默认）、login 只拦新登录
    #[serde(default)]
    #[schemars(extend("enum" = ["", "all", "login"]))]
    pub ban_scope: String,
    /// 封禁结束时间（ISO 8601），临时封禁必填
    #[serde(default)]
    pub end_at: IsoTime,
    /// 开始时间，留空为立即；不支持未来时间
    #[serde(default)]
    pub start_at: IsoTime,
    /// 证据（任意键值，存档用）
    #[serde(default)]
    pub evidence: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BanBatchParams {
    pub app: AppRef,
    /// 用户 ID 列表（管理端主键）
    #[schemars(length(min = 1, max = 500), extend("items" = {"type": "integer", "minimum": 1}))]
    pub user_ids: Vec<i64>,
    /// 封禁原因（用户被拒时可见，也进申诉记录）
    #[schemars(length(min = 1))]
    pub reason: String,
    /// 封禁类型：temporary 临时（必须给 end_at）、permanent 永久；留空按是否给 end_at 推断
    #[serde(default)]
    #[schemars(extend("enum" = ["", "temporary", "permanent"]))]
    pub ban_type: String,
    /// 封禁范围：all 全部访问（当场撤销全部会话与授权，默认）、login 只拦新登录
    #[serde(default)]
    #[schemars(extend("enum" = ["", "all", "login"]))]
    pub ban_scope: String,
    /// 封禁结束时间（ISO 8601），临时封禁必填
    #[serde(default)]
    pub end_at: IsoTime,
    /// 开始时间，留空为立即
    #[serde(default)]
    pub start_at: IsoTime,
    /// 证据（任意键值）
    #[serde(default)]
    pub evidence: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnbanParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 封禁记录 ID（users_bans 结果里的 id）
    #[schemars(range(min = 1))]
    pub ban_id: i64,
    /// 解除原因
    #[serde(default)]
    pub reason: String,
}

/// 封禁请求体：临时封禁必须给结束时间。
fn ban_body(
    ban_type: &str,
    ban_scope: &str,
    reason: &str,
    evidence: &Option<Map<String, Value>>,
    start_at: &IsoTime,
    end_at: &IsoTime,
) -> Result<Map<String, Value>, ToolError> {
    if ban_type == "temporary" && end_at.is_empty() {
        return Err(ToolError::new("临时封禁必须给 end_at"));
    }
    let mut payload = Map::new();
    payload.insert("reason".into(), json!(reason));
    payload.extend(q! {"banType" => ban_type, "banScope" => ban_scope, "startAt" => start_at, "endAt" => end_at});
    if let Some(evidence) = evidence.as_ref().filter(|map| !map.is_empty()) {
        payload.insert("evidence".into(), Value::Object(evidence.clone()));
    }
    Ok(payload)
}

// ═══════════════════════ OAuth2 授权与登录绑定 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeOauth2GrantsParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 只撤销对这个客户端的授权；留空撤销全部
    #[serde(default)]
    pub client_id: String,
}

// ═══════════════════════ 安全要素 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeSecurityFactorParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 要解除的要素：totp 关闭两步验证（恢复码一并作废）、recovery_codes 作废恢复码、passkey 删除一个 Passkey（需 passkey_id）、oauth_binding 解绑一个第三方登录（需 provider）
    #[schemars(extend("enum" = ["totp", "recovery_codes", "passkey", "oauth_binding"]))]
    pub factor: String,
    /// Passkey 记录 id（users_security 返回的 passkeys.items[].id），factor=passkey 时必填
    #[serde(default)]
    pub passkey_id: Option<i64>,
    /// 第三方登录渠道（users_security 返回的 oauthBindings[].provider），factor=oauth_binding 时必填
    #[serde(default)]
    pub provider: String,
    /// 仅 oauth_binding：允许解除没有密码的账号的最后一个登录方式
    #[serde(default)]
    pub force: bool,
    /// 原因，写进给用户的站内信（最多 200 字）
    #[serde(default)]
    pub reason: String,
    /// 同时下线该用户的全部会话
    #[serde(default)]
    pub revoke_sessions: bool,
    /// 是否给用户发站内信，默认发
    #[serde(default)]
    pub notify: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ResetSecurityParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 要清除的要素（可多选）：totp 两步验证（含恢复码）、recovery_codes 恢复码、passkeys 全部 Passkey、oauth_bindings 全部第三方登录
    #[schemars(length(min = 1), extend("items" = {"type": "string", "enum": ["totp", "recovery_codes", "passkeys", "oauth_bindings"]}))]
    pub factors: Vec<String>,
    /// 包含 oauth_bindings 且账号没有密码时必须为 true（否则用户将无法登录，服务端拒绝且不改动任何一项）
    #[serde(default)]
    pub force: bool,
    /// 原因，写进给用户的站内信（最多 200 字）
    #[serde(default)]
    pub reason: String,
    /// 同时下线该用户的全部会话
    #[serde(default)]
    pub revoke_sessions: bool,
    /// 是否给用户发站内信，默认发
    #[serde(default)]
    pub notify: Option<bool>,
}

// ═══════════════════════ 账号注销 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeletionSettingsParams {
    pub app: AppRef,
    /// 同时取配置目录（枚举、默认配置、取值范围与字数上限）
    #[serde(default)]
    pub catalog: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveDeletionSettingsParams {
    pub app: AppRef,
    /// 是否开放用户自助注销；留空保持原值
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 要修改的配置字段（与现有配置浅合并），如 allowImmediate、allowCooling、defaultMode、coolingDays、requireReview、verifyMethods、requireTotp、reasons、guards、loginDuringCooling、reregisterDays、notifyEmail；字段见 docs/account-deletion.md
    #[serde(default)]
    pub config: Option<Map<String, Value>>,
}

fn default_deletion_days() -> i64 {
    30
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeletionStatsParams {
    pub app: AppRef,
    /// 统计窗口天数
    #[serde(default = "default_deletion_days")]
    #[schemars(range(min = 7, max = 180))]
    pub days: i64,
    /// IANA 时区（如 Asia/Shanghai），用于按自然日划分趋势；留空用服务器默认
    #[serde(default)]
    pub tz: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeletionRequestsParams {
    pub app: AppRef,
    /// 给了就只取这一条申请的详情（含提交时的账号快照）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub request_id: Option<i64>,
    /// 申请状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "reviewing", "scheduled", "processing", "completed", "cancelled", "rejected", "failed"]))]
    pub status: String,
    /// 注销方式
    #[serde(default)]
    #[schemars(extend("enum" = ["", "immediate", "cooling"]))]
    pub mode: String,
    /// 发起方
    #[serde(default)]
    #[schemars(extend("enum" = ["", "user", "admin"]))]
    pub source: String,
    /// 只看某个用户
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 关键字（账号等）
    #[serde(default)]
    pub keyword: String,
    /// 提交时间起（RFC 3339）
    #[serde(default)]
    pub from_time: IsoTime,
    /// 提交时间止（RFC 3339）
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DecideDeletionParams {
    pub app: AppRef,
    /// 注销申请 ID（users_deletion_requests 结果里的 id）
    #[schemars(range(min = 1))]
    pub request_id: i64,
    /// approve 批准待审核申请（之后进入冷静期或立即执行）、reject 驳回（note 必填，用户可见）、cancel 撤销（待审核 / 冷静期 / 执行失败的申请）
    #[schemars(extend("enum" = ["approve", "reject", "cancel"]))]
    pub action: String,
    /// 备注；驳回时必填且用户可见
    #[serde(default)]
    pub note: String,
    /// 撤销时是否发信告知用户（默认发）
    #[serde(default)]
    pub notify: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExecuteDeletionParams {
    pub app: AppRef,
    /// 注销申请 ID（users_deletion_requests 结果里的 id）
    #[schemars(range(min = 1))]
    pub request_id: i64,
    /// 二次确认：填该申请的账号名
    #[schemars(length(min = 1))]
    pub confirm: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RescheduleDeletionParams {
    pub app: AppRef,
    /// 注销申请 ID（users_deletion_requests 结果里的 id）
    #[schemars(range(min = 1))]
    pub request_id: i64,
    /// 新的到期时刻（ISO 8601），晚于现在且不晚于一年后
    #[schemars(length(min = 1))]
    pub scheduled_at: String,
    /// 是否发信告知用户（默认发）
    #[serde(default)]
    pub notify: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateDeletionParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// cooling 进入冷静期、immediate 立即注销（须 confirm 账号名）
    #[schemars(extend("enum" = ["cooling", "immediate"]))]
    pub mode: String,
    /// 配置里的注销原因 code（与 reason 至少给一个）
    #[serde(default)]
    pub reason_code: String,
    /// 自定义原因（与 reason_code 至少给一个）
    #[serde(default)]
    pub reason: String,
    /// 冷静期天数，留空用应用配置
    #[serde(default)]
    #[schemars(range(min = 1, max = 180))]
    pub cooling_days: Option<i64>,
    /// 是否发信告知用户（默认发）
    #[serde(default)]
    pub notify: Option<bool>,
    /// 立即注销时必填：该用户的账号名
    #[serde(default)]
    pub confirm: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeletionTombstonesParams {
    pub app: AppRef,
    /// 关键字（打码后的账号 / 邮箱 / 手机号提示）
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReleaseTombstoneParams {
    pub app: AppRef,
    /// 墓碑 ID（users_deletion_tombstones 结果里的 id）
    #[schemars(range(min = 1))]
    pub tombstone_id: i64,
}

// ═══════════════════════ 登录设备数控制 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeviceLimitOverviewParams {
    pub app: AppRef,
    /// 统计天数，0 用默认
    #[serde(default)]
    #[schemars(range(min = 0, max = 365))]
    pub days: i64,
    /// IANA 时区（如 Asia/Shanghai），用于按自然日划分趋势；留空用服务器默认
    #[serde(default)]
    pub tz: String,
    /// 同时取当前策略
    #[serde(default)]
    pub policy: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateDeviceLimitPolicyParams {
    pub app: AppRef,
    /// 是否启用设备数控制
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 同时登录设备总数上限，0 为不限总数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_devices: Option<i64>,
    /// 各终端类别上限 {mobile, desktop, web, other}，0 为不单独限制；整体替换
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": "integer"}))]
    pub class_limits: Option<Map<String, Value>>,
    /// 超限处置：kick_oldest 下线最早登录、kick_idle 下线最久未活动、reject 拒绝登录、ask 让用户选择
    #[serde(default)]
    #[schemars(extend("enum" = ["kick_oldest", "kick_idle", "reject", "ask", null]))]
    pub overflow: Option<String>,
    /// ask 但客户端不支持选择时的处置
    #[serde(default)]
    #[schemars(extend("enum" = ["kick_oldest", "kick_idle", "reject", null]))]
    pub ask_fallback: Option<String>,
    /// 同一设备再登录：replace 顶掉旧登录、coexist 保留
    #[serde(default)]
    #[schemars(extend("enum" = ["replace", "coexist", null]))]
    pub same_device: Option<String>,
    /// 会员档位规则（整体替换），每条 {id, name, audience: trial|vip|lifetime|feature, featureTag, maxDevices, classLimits}
    #[serde(default)]
    pub tiers: Option<Vec<Map<String, Value>>>,
    /// 新设备频率 {enabled, windowDays, maxNew}（与现有值合并）
    #[serde(default)]
    pub new_device: Option<Map<String, Value>>,
    /// 设备被自动下线时给用户发站内信
    #[serde(default)]
    pub notify_kicked: Option<bool>,
    /// 拒绝登录时的提示，可用 {limit} 占位
    #[serde(default)]
    pub reject_message: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulateDeviceLimitParams {
    pub app: AppRef,
    /// 正在登录的设备平台（android / ios / harmonyos / windows / macos / linux / web 等）
    #[serde(default)]
    pub platform: String,
    /// 用这个真实用户的会员身份、例外与在线设备（给了就忽略 member 与 devices）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 草稿策略（结构同 users_device_limit_overview 的 policy）；留空用已保存的策略
    #[serde(default)]
    pub policy: Option<Map<String, Value>>,
    /// 虚构的会员身份
    #[serde(default)]
    pub member: Option<Map<String, Value>>,
    /// 虚构的单人例外 {exempt, maxDevices, classLimits}
    #[serde(default, rename = "override")]
    pub override_rule: Option<Map<String, Value>>,
    /// 虚构的已登录设备列表
    #[serde(default)]
    pub devices: Option<Vec<Map<String, Value>>>,
    /// 正在登录的设备 Key
    #[serde(default)]
    pub device_key: String,
    /// 正在登录的设备是否已在台账里
    #[serde(default)]
    pub known: bool,
    /// 虚构场景下窗口内已有的新设备数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub new_devices_in_window: i64,
    /// 客户端是否支持让用户选择
    #[serde(default)]
    pub can_ask: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeviceLimitEventsParams {
    pub app: AppRef,
    /// 处置类型
    #[serde(default)]
    #[schemars(extend("enum" = ["", "kicked", "rejected", "challenged", "resolved", "new_device", "user_removed", "admin_removed", "admin_enforced"]))]
    pub action: String,
    /// 触发维度
    #[serde(default)]
    #[schemars(extend("enum" = ["", "total", "class", "new_device"]))]
    pub dimension: String,
    /// 只看某个用户
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 关键字
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339）
    #[serde(default)]
    pub from_time: IsoTime,
    /// 结束时间（RFC 3339）
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeviceLimitOverridesParams {
    pub app: AppRef,
    /// 关键字（账号等）
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetDeviceLimitOverrideParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 豁免：不受任何设备数限制
    #[serde(default)]
    pub exempt: bool,
    /// 该用户的设备总数上限，0 为不限总数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_devices: i64,
    /// 该用户的类别上限 {mobile, desktop, web, other}
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": "integer"}))]
    pub class_limits: Option<Map<String, Value>>,
    /// 备注
    #[serde(default)]
    pub note: String,
    /// 到期时间（ISO 8601），留空长期有效
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RemoveDevicesParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 设备 Key 列表（users_device_limit_user 结果里 devices[].key）
    #[schemars(length(min = 1))]
    pub device_keys: Vec<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ResetDeviceLedgerParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 只删这一台设备的台账；留空清空全部
    #[serde(default)]
    pub key: String,
}

// ═══════════════════════ 用户云存储 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudUsersParams {
    pub app: AppRef,
    /// 关键字（账号等）
    #[serde(default)]
    pub keyword: String,
    /// 排序：usage 按用量（默认）、items 按条目数、recent 按最近写入
    #[serde(default)]
    #[schemars(extend("enum" = ["", "usage", "items", "recent"]))]
    pub sort: String,
    /// 只看冻结（true）或未冻结（false）的用户
    #[serde(default)]
    pub frozen: Option<bool>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveCloudStorageParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 冻结（只读，写入报 40361）；false 为解冻
    pub frozen: bool,
    /// 单独配额（字节）；留空用应用默认配额
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub quota_bytes: Option<i64>,
    /// 冻结原因（frozen=false 时忽略）
    #[serde(default)]
    pub frozen_reason: String,
    /// 管理员备注
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudItemsParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 给了就取这一条的内容
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub item_id: Option<i64>,
    /// 配合 item_id：取指定修订版本
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub revision: Option<i64>,
    /// 配合 item_id：列出该条目的全部修订
    #[serde(default)]
    pub revisions: bool,
    /// 命名空间
    #[serde(default)]
    pub namespace: String,
    /// 关键字（键名）
    #[serde(default)]
    pub keyword: String,
    /// active 正常、deleted 回收站、all 全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "active", "deleted", "all"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudItemLinkParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 云存储条目 ID（users_cloud_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 指定修订版本，留空为当前版本
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub revision: Option<i64>,
    /// 生成附件下载链接（而非内联查看）
    #[serde(default)]
    pub download: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteCloudItemParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 云存储条目 ID（users_cloud_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 永久删除（不可恢复）；默认只移入回收站
    #[serde(default)]
    pub permanent: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RestoreCloudItemParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 云存储条目 ID（users_cloud_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RollbackCloudItemParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 云存储条目 ID（users_cloud_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 回滚到的修订版本（users_cloud_items revisions=true 可查）
    #[schemars(range(min = 1))]
    pub revision: i64,
}

#[tool_router(router = users_router, vis = "pub(crate)")]
impl AegisServer {
    // ═══════════════════════ 检索与详情 ═══════════════════════

    /// 检索应用用户（支持账号、昵称、邮箱、手机号、邀请码、注册 IP、设备码、自定义 ID、启用状态、注册时间等过滤）。
    ///
    /// 返回分页结果，items[].id 即后续工具要用的用户 ID，items[].number / numberTier 为用户号码与等级（展示用，可更换，见 numbers_）。需要 app:user:read。
    #[tool(meta = kind::read())]
    async fn users_search(&self, Parameters(p): Parameters<SearchParams>) -> ToolResult {
        Ok(Reply(
            USERS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "keyword" => p.keyword, "account" => p.account, "nickname" => p.nickname, "email" => p.email,
                    "phone" => p.phone, "inviteCode" => p.invite_code, "registerIp" => p.register_ip,
                    "markcode" => p.markcode, "customId" => p.custom_id, "userId" => p.user_id, "ids" => p.ids,
                    "enabled" => p.enabled, "createdFrom" => p.created_from, "createdTo" => p.created_to,
                    "sort" => p.sort, "order" => p.order, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一个用户的完整资料，可按需附带封禁、会话、钱包、授权、注销、设备数、云存储、广告策略等。
    ///
    /// 资料里的 number / numberTier 是用户号码与等级（按应用唯一、可更换，权益与换号记录用 numbers_user 查）。
    ///
    /// 附加项单独失败时不影响主体，失败原因写在 errors 里。
    #[tool(meta = kind::read())]
    async fn users_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let detail = USER.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?;
        let include = p.include.unwrap_or_default();
        if include.is_empty() {
            return Ok(Reply(detail));
        }
        let mut result = Map::new();
        result.insert("user".into(), detail);
        let mut errors = Map::new();
        let mut seen: Vec<String> = Vec::new();
        for name in include {
            if seen.contains(&name) {
                continue;
            }
            seen.push(name.clone());
            let user = path! {"appkey" => p.app, "userId" => p.user_id};
            let call = match name.as_str() {
                "active_ban" => BAN_ACTIVE.at(user),
                "bans" => BANS.at(user).query(q! {"page" => 1, "limit" => 20}),
                "sessions" => SESSIONS.at(user),
                "wallet" => USER_WALLET.at(user),
                "oauth2_grants" => OAUTH2_GRANTS.at(user),
                "login_baseline" => LOGIN_BASELINE.at(path! {"appkey" => p.app, "userid" => p.user_id}),
                "account_deletion" => USER_DELETION.at(user),
                "device_limit" => DL_USER.at(user),
                "cloud_storage" => CLOUD_USER.at(user),
                "ad_policy" => USER_AD_POLICY.at(user),
                _ => continue,
            };
            match call.await {
                Ok(value) => {
                    result.insert(name, value);
                }
                Err(error) => {
                    errors.insert(name, Value::String(error.0));
                }
            }
        }
        if !errors.is_empty() {
            result.insert("errors".into(), Value::Object(errors));
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 应用内的用户设备列表（按关键字、用户或设备 ID 查）。
    #[tool(meta = kind::read())]
    async fn users_devices(&self, Parameters(p): Parameters<DevicesParams>) -> ToolResult {
        Ok(Reply(
            USER_DEVICES
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "userId" => p.user_id, "ids" => p.ids, "limit" => p.limit})
                .await?,
        ))
    }

    // ═══════════════════════ 资料、启停、删除 ═══════════════════════

    /// 修改用户资料（昵称、邮箱、手机号、头像链接、生日、简介）。只传要改的字段；可再次修改回去。
    #[tool(meta = kind::write_idempotent())]
    async fn users_update_profile(&self, Parameters(p): Parameters<UpdateProfileParams>) -> ToolResult {
        let mut payload = into_map(body! {
            "nickname" => p.nickname, "email" => p.email, "phone" => p.phone,
            "avatar" => p.avatar, "birthday" => p.birthday, "bio" => p.bio,
        });
        if p.clear_birthday {
            payload.insert("clearBirthday".into(), json!(true));
        }
        if payload.is_empty() {
            fail!("没有要修改的字段");
        }
        Ok(Reply(USER_PROFILE.at(path! {"appkey" => p.app, "userId" => p.user_id}).body(payload).await?))
    }

    /// 启用或禁用一个用户（旧式禁用开关，可随时改回）。需要更细的封禁范围与证据时用 users_ban。
    #[tool(meta = kind::write_idempotent())]
    async fn users_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        let payload = status_body(p.enabled, &p.disabled_end_time, p.clear_disabled_end_time, &p.disabled_reason)?;
        Ok(Reply(USER_STATUS.at(path! {"appkey" => p.app, "userId" => p.user_id}).body(payload).await?))
    }

    /// 批量启用或禁用用户。影响面大，执行前先向用户确认名单与原因。
    #[tool(meta = kind::destructive())]
    async fn users_set_status_batch(&self, Parameters(p): Parameters<SetStatusBatchParams>) -> ToolResult {
        let payload = status_body(p.enabled, &p.disabled_end_time, p.clear_disabled_end_time, &p.disabled_reason)?;
        let mut request = Map::new();
        request.insert("userIds".into(), json!(p.user_ids));
        request.extend(payload);
        Ok(Reply(USER_STATUS_BATCH.at(path! {"appkey" => p.app}).body(request).await?))
    }

    /// 彻底删除用户及其关联数据（会话、授权、云存储等，订单与审计留存）。不可恢复，务必先向用户确认账号。
    ///
    /// 想走冷静期、留墓碑防重新注册，用 users_create_deletion。
    #[tool(meta = kind::destructive())]
    async fn users_delete(&self, Parameters(p): Parameters<DeleteParams>) -> ToolResult {
        Ok(Reply(USER_DELETE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 把用户密码直接重置为指定值。原密码不可找回，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_reset_password(&self, Parameters(p): Parameters<ResetPasswordParams>) -> ToolResult {
        Ok(Reply(
            USER_RESET_PASSWORD
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({"newPassword": p.new_password}))
                .await?,
        ))
    }

    /// 移除用户头像（删除上传的头像文件，回到默认头像）。不可恢复。
    #[tool(meta = kind::destructive())]
    async fn users_remove_avatar(&self, Parameters(p): Parameters<RemoveAvatarParams>) -> ToolResult {
        Ok(Reply(USER_AVATAR_REMOVE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    // ═══════════════════════ 会话 ═══════════════════════

    /// 用户的在线会话（含设备、IP 与归属地）。items[].tokenHash 用于 users_revoke_sessions。
    #[tool(meta = kind::read())]
    async fn users_sessions(&self, Parameters(p): Parameters<SessionsParams>) -> ToolResult {
        Ok(Reply(SESSIONS.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 撤销用户会话：指定 token_hashes 撤销其中几个，或 all_sessions=true 全部踢下线。被撤销的设备需要重新登录。
    #[tool(meta = kind::destructive())]
    async fn users_revoke_sessions(&self, Parameters(p): Parameters<RevokeSessionsParams>) -> ToolResult {
        let hashes: Vec<String> = p
            .token_hashes
            .unwrap_or_default()
            .iter()
            .map(|item| item.trim().to_owned())
            .filter(|item| !item.is_empty())
            .collect();
        if p.all_sessions && !hashes.is_empty() {
            fail!("token_hashes 与 all_sessions 只能二选一");
        }
        if p.all_sessions {
            return Ok(Reply(SESSIONS_REVOKE_ALL.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?));
        }
        if hashes.is_empty() {
            fail!("需要 token_hashes 或 all_sessions=true");
        }
        if hashes.len() == 1 {
            return Ok(Reply(
                SESSION_REVOKE.at(path! {"appkey" => p.app, "userId" => p.user_id, "tokenHash" => hashes[0]}).await?,
            ));
        }
        Ok(Reply(
            SESSIONS_REVOKE_BATCH
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({"tokenHashes": hashes}))
                .await?,
        ))
    }

    // ═══════════════════════ 封禁 ═══════════════════════

    /// 用户的封禁记录（或只看当前生效的封禁）。
    #[tool(meta = kind::read())]
    async fn users_bans(&self, Parameters(p): Parameters<BansParams>) -> ToolResult {
        if p.active_only {
            return Ok(Reply(BAN_ACTIVE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?));
        }
        Ok(Reply(
            BANS.at(path! {"appkey" => p.app, "userId" => p.user_id})
                .query(q! {"status" => p.status, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 封禁一个用户。范围 all 会立刻踢下线并吊销第三方授权。可用 users_unban 解除，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_ban(&self, Parameters(p): Parameters<BanParams>) -> ToolResult {
        let payload = ban_body(&p.ban_type, &p.ban_scope, &p.reason, &p.evidence, &p.start_at, &p.end_at)?;
        Ok(Reply(BAN_CREATE.at(path! {"appkey" => p.app, "userId" => p.user_id}).body(payload).await?))
    }

    /// 批量封禁一批用户（同一原因与范围）。影响面大，执行前先向用户确认名单。
    #[tool(meta = kind::destructive())]
    async fn users_ban_batch(&self, Parameters(p): Parameters<BanBatchParams>) -> ToolResult {
        let payload = ban_body(&p.ban_type, &p.ban_scope, &p.reason, &p.evidence, &p.start_at, &p.end_at)?;
        let mut request = Map::new();
        request.insert("userIds".into(), json!(p.user_ids));
        request.extend(payload);
        Ok(Reply(BAN_BATCH.at(path! {"appkey" => p.app}).body(request).await?))
    }

    /// 解除（撤销）一条封禁。被吊销的会话不会恢复，用户需重新登录。
    #[tool(meta = kind::write())]
    async fn users_unban(&self, Parameters(p): Parameters<UnbanParams>) -> ToolResult {
        Ok(Reply(
            BAN_REVOKE
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "banId" => p.ban_id})
                .body(json!({"reason": p.reason}))
                .await?,
        ))
    }

    // ═══════════════════════ OAuth2 授权与登录绑定 ═══════════════════════

    /// 用户授予第三方客户端（本应用 OAuth2 服务端）的授权记录。
    #[tool(meta = kind::read())]
    async fn users_oauth2_grants(&self, Parameters(p): Parameters<Oauth2GrantsParams>) -> ToolResult {
        Ok(Reply(OAUTH2_GRANTS.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 撤销用户对第三方客户端的 OAuth2 授权（对应令牌失效，第三方需重新授权）。
    #[tool(meta = kind::destructive())]
    async fn users_revoke_oauth2_grants(&self, Parameters(p): Parameters<RevokeOauth2GrantsParams>) -> ToolResult {
        Ok(Reply(
            OAUTH2_GRANTS_REVOKE
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .query(q! {"clientId" => p.client_id})
                .await?,
        ))
    }

    /// 用户的登录绑定基线（首次登录记下的设备 / IP，登录策略开了设备或 IP 校验时据此比对）。
    #[tool(meta = kind::read())]
    async fn users_login_baseline(&self, Parameters(p): Parameters<LoginBaselineParams>) -> ToolResult {
        Ok(Reply(LOGIN_BASELINE.at(path! {"appkey" => p.app, "userid" => p.user_id}).await?))
    }

    /// 重置用户的登录绑定基线：下次登录重新记录设备 / IP（用户换机后登录不上时用）。
    #[tool(meta = kind::destructive())]
    async fn users_reset_login_baseline(&self, Parameters(p): Parameters<ResetLoginBaselineParams>) -> ToolResult {
        Ok(Reply(LOGIN_BASELINE_RESET.at(path! {"appkey" => p.app, "userid" => p.user_id}).await?))
    }

    // ═══════════════════════ 安全要素 ═══════════════════════

    /// 用户的全部安全要素：密码、两步验证、恢复码（数量与提示位）、Passkey 列表、第三方登录绑定与认证模块运行态。
    #[tool(meta = kind::read())]
    async fn users_security(&self, Parameters(p): Parameters<SecurityParams>) -> ToolResult {
        Ok(Reply(SECURITY.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 解除用户的一项安全要素（例如用户丢失手机时关闭两步验证、删除某个 Passkey）。默认给用户发站内信；不可恢复，用户需自行重新绑定。
    #[tool(meta = kind::destructive())]
    async fn users_revoke_security_factor(&self, Parameters(p): Parameters<RevokeSecurityFactorParams>) -> ToolResult {
        let factor = p.factor.trim();
        let payload = body! {
            "reason" => non_empty(&p.reason),
            "revokeSessions" => p.revoke_sessions.then_some(true),
            "notify" => p.notify,
            "force" => (factor == "oauth_binding" && p.force).then_some(true),
        };
        let request = match factor {
            "totp" => SECURITY_TOTP_DISABLE.at(path! {"appkey" => p.app, "userId" => p.user_id}),
            "recovery_codes" => SECURITY_RECOVERY_REVOKE.at(path! {"appkey" => p.app, "userId" => p.user_id}),
            "passkey" => {
                let Some(passkey_id) = p.passkey_id.filter(|id| *id > 0) else {
                    fail!("factor=passkey 时需要 passkey_id");
                };
                SECURITY_PASSKEY_REVOKE.at(path! {"appkey" => p.app, "userId" => p.user_id, "passkeyId" => passkey_id})
            }
            "oauth_binding" => {
                let Some(provider) = non_empty(&p.provider) else {
                    fail!("factor=oauth_binding 时需要 provider");
                };
                SECURITY_OAUTH_REVOKE.at(path! {"appkey" => p.app, "userId" => p.user_id, "provider" => provider})
            }
            other => fail!("不支持的 factor：{other}"),
        };
        Ok(Reply(request.body(payload).await?))
    }

    /// 一次重置用户的多项安全要素（用户丢失全部设备时用）。先校验再改动：没有密码的账号解除全部第三方登录需 force=true。默认给用户发站内信。
    #[tool(meta = kind::destructive())]
    async fn users_reset_security(&self, Parameters(p): Parameters<ResetSecurityParams>) -> ToolResult {
        let factors: Vec<String> =
            p.factors.iter().map(|item| item.trim().to_owned()).filter(|item| !item.is_empty()).collect();
        if factors.is_empty() {
            fail!("factors 至少选一项");
        }
        Ok(Reply(
            SECURITY_RESET
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {
                    "factors" => factors,
                    "force" => p.force.then_some(true),
                    "reason" => non_empty(&p.reason),
                    "revokeSessions" => p.revoke_sessions.then_some(true),
                    "notify" => p.notify,
                })
                .await?,
        ))
    }

    // ═══════════════════════ 账号注销 ═══════════════════════

    /// 账号注销的开关与配置（方式、冷静期、审核、验证方式、前置条件、重新注册限制等）。
    #[tool(meta = kind::read())]
    async fn users_deletion_settings(&self, Parameters(p): Parameters<DeletionSettingsParams>) -> ToolResult {
        let settings = DELETION_SETTINGS.at(path! {"appkey" => p.app}).await?;
        if !p.catalog {
            return Ok(Reply(settings));
        }
        let catalog = DELETION_CATALOG.at(path! {"appkey" => p.app}).await?;
        Ok(Reply(json!({"settings": settings, "catalog": catalog})))
    }

    /// 修改账号注销配置。只传要改的字段，其余沿用现有配置（工具会先读再合并保存）。
    #[tool(meta = kind::write_idempotent())]
    async fn users_save_deletion_settings(&self, Parameters(p): Parameters<SaveDeletionSettingsParams>) -> ToolResult {
        let config = p.config.unwrap_or_default();
        if p.enabled.is_none() && config.is_empty() {
            fail!("没有要修改的字段");
        }
        let current = DELETION_SETTINGS.at(path! {"appkey" => p.app}).await?;
        let merged_config = overlay(current.get("config").unwrap_or(&Value::Null), &config);
        let enabled = match p.enabled {
            Some(enabled) => Value::Bool(enabled),
            None => current.get("enabled").cloned().unwrap_or(Value::Bool(false)),
        };
        Ok(Reply(
            DELETION_SETTINGS_SAVE
                .at(path! {"appkey" => p.app})
                .body(json!({"enabled": enabled, "config": merged_config}))
                .await?,
        ))
    }

    /// 账号注销统计：进行中、即将到期、墓碑数、挽留率，以及最近 N 天按状态 / 方式 / 来源 / 原因的分布与趋势。
    #[tool(meta = kind::read())]
    async fn users_deletion_stats(&self, Parameters(p): Parameters<DeletionStatsParams>) -> ToolResult {
        Ok(Reply(DELETION_STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days, "tz" => p.tz}).await?))
    }

    /// 账号注销申请列表，或给 request_id 取一条详情。
    #[tool(meta = kind::read())]
    async fn users_deletion_requests(&self, Parameters(p): Parameters<DeletionRequestsParams>) -> ToolResult {
        if let Some(request_id) = p.request_id {
            return Ok(Reply(DELETION_REQUEST.at(path! {"appkey" => p.app, "requestId" => request_id}).await?));
        }
        Ok(Reply(
            DELETION_REQUESTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "status" => p.status, "mode" => p.mode, "source" => p.source, "userId" => p.user_id,
                    "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 审核或撤销一条账号注销申请。批准立即注销型申请会直接删除账号，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_decide_deletion(&self, Parameters(p): Parameters<DecideDeletionParams>) -> ToolResult {
        if p.action == "reject" && p.note.trim().is_empty() {
            fail!("驳回必须填写 note（用户可见）");
        }
        let route = match p.action.as_str() {
            "approve" => DELETION_APPROVE,
            "reject" => DELETION_REJECT,
            _ => DELETION_CANCEL,
        };
        let notify = if p.action == "cancel" { p.notify } else { None };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app, "requestId" => p.request_id})
                .body(body! {"note" => p.note, "notify" => notify})
                .await?,
        ))
    }

    /// 立即执行一条冷静期中或执行失败的注销申请：吊销会话、清空云存储、删除账号。不可恢复，务必先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_execute_deletion(&self, Parameters(p): Parameters<ExecuteDeletionParams>) -> ToolResult {
        Ok(Reply(
            DELETION_EXECUTE
                .at(path! {"appkey" => p.app, "requestId" => p.request_id})
                .body(json!({"confirm": p.confirm}))
                .await?,
        ))
    }

    /// 调整冷静期中注销申请的到期执行时刻。
    #[tool(meta = kind::write())]
    async fn users_reschedule_deletion(&self, Parameters(p): Parameters<RescheduleDeletionParams>) -> ToolResult {
        Ok(Reply(
            DELETION_RESCHEDULE
                .at(path! {"appkey" => p.app, "requestId" => p.request_id})
                .body(body! {"scheduledAt" => p.scheduled_at, "notify" => p.notify})
                .await?,
        ))
    }

    /// 某个用户的注销状况：进行中的申请与历史申请。
    #[tool(meta = kind::read())]
    async fn users_user_deletion(&self, Parameters(p): Parameters<UserDeletionParams>) -> ToolResult {
        Ok(Reply(USER_DELETION.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 管理员代用户发起账号注销（不过验证与前置条件）。立即注销直接删除账号且不可恢复，务必先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_create_deletion(&self, Parameters(p): Parameters<CreateDeletionParams>) -> ToolResult {
        if p.reason_code.is_empty() && p.reason.is_empty() {
            fail!("reason_code 与 reason 至少给一个");
        }
        if p.mode == "immediate" && p.confirm.is_empty() {
            fail!("立即注销必须用 confirm 填写该用户的账号名");
        }
        Ok(Reply(
            USER_DELETION_CREATE
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {
                    "mode" => p.mode, "coolingDays" => p.cooling_days, "reasonCode" => non_empty(&p.reason_code),
                    "reason" => non_empty(&p.reason), "notify" => p.notify, "confirm" => non_empty(&p.confirm),
                })
                .await?,
        ))
    }

    /// 未到期的重新注册限制（注销墓碑）：注销后 N 天内同一账号名、邮箱、手机号不能再注册。
    #[tool(meta = kind::read())]
    async fn users_deletion_tombstones(&self, Parameters(p): Parameters<DeletionTombstonesParams>) -> ToolResult {
        Ok(Reply(
            DELETION_TOMBSTONES
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 解除一条重新注册限制（删除墓碑后该账号名 / 邮箱 / 手机号可立即重新注册）。不可恢复。
    #[tool(meta = kind::destructive())]
    async fn users_release_tombstone(&self, Parameters(p): Parameters<ReleaseTombstoneParams>) -> ToolResult {
        Ok(Reply(DELETION_TOMBSTONE_RELEASE.at(path! {"appkey" => p.app, "tombstoneId" => p.tombstone_id}).await?))
    }

    // ═══════════════════════ 登录设备数控制 ═══════════════════════

    /// 登录设备数控制概览（处置统计与趋势），可附带当前策略。
    #[tool(meta = kind::read())]
    async fn users_device_limit_overview(&self, Parameters(p): Parameters<DeviceLimitOverviewParams>) -> ToolResult {
        let days = (p.days != 0).then_some(p.days);
        let overview = DL_OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"days" => days, "tz" => p.tz}).await?;
        if !p.policy {
            return Ok(Reply(overview));
        }
        let policy = DL_POLICY.at(path! {"appkey" => p.app}).await?;
        Ok(Reply(json!({"overview": overview, "policy": policy})))
    }

    /// 修改登录设备数策略。只传要改的字段（工具先读现有策略再合并保存）。需要 app:write；调低上限不会自动下线已登录设备，需要时对用户调用 users_enforce_device_limit。
    #[tool(meta = kind::write_idempotent())]
    async fn users_update_device_limit_policy(
        &self,
        Parameters(p): Parameters<UpdateDeviceLimitPolicyParams>,
    ) -> ToolResult {
        let view = DL_POLICY.at(path! {"appkey" => p.app}).await?;
        let current = view.get("policy").filter(|policy| policy.is_object()).cloned().unwrap_or(json!({}));
        let mut patch = into_map(body! {
            "enabled" => p.enabled, "maxDevices" => p.max_devices, "classLimits" => p.class_limits,
            "overflow" => p.overflow, "askFallback" => p.ask_fallback, "sameDevice" => p.same_device,
            "tiers" => p.tiers, "notifyKicked" => p.notify_kicked, "rejectMessage" => p.reject_message,
        });
        if let Some(new_device) = &p.new_device {
            let merged = overlay(current.get("newDevice").unwrap_or(&Value::Null), new_device);
            patch.insert("newDevice".into(), Value::Object(merged));
        }
        if patch.is_empty() {
            fail!("没有要修改的字段");
        }
        Ok(Reply(DL_POLICY_SAVE.at(path! {"appkey" => p.app}).body(overlay(&current, &patch)).await?))
    }

    /// 模拟一次登录在设备数策略下的判定结果（不落库、不影响用户）。改策略前先用它预览。
    #[tool(meta = kind::read())]
    async fn users_simulate_device_limit(&self, Parameters(p): Parameters<SimulateDeviceLimitParams>) -> ToolResult {
        Ok(Reply(
            DL_SIMULATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "policy" => p.policy, "userId" => p.user_id, "member" => p.member, "override" => p.override_rule,
                    "devices" => p.devices, "platform" => non_empty(&p.platform), "deviceKey" => non_empty(&p.device_key),
                    "known" => p.known, "newDevicesInWindow" => p.new_devices_in_window, "canAsk" => p.can_ask,
                })
                .await?,
        ))
    }

    /// 登录设备数的处置记录（自动下线、拒绝、选择页、管理员下线等）。
    #[tool(meta = kind::read())]
    async fn users_device_limit_events(&self, Parameters(p): Parameters<DeviceLimitEventsParams>) -> ToolResult {
        Ok(Reply(
            DL_EVENTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "action" => p.action, "dimension" => p.dimension, "userId" => p.user_id, "keyword" => p.keyword,
                    "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 登录设备数的单人例外名单。
    #[tool(meta = kind::read())]
    async fn users_device_limit_overrides(&self, Parameters(p): Parameters<DeviceLimitOverridesParams>) -> ToolResult {
        Ok(Reply(
            DL_OVERRIDES
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 为单个用户设置设备数例外（豁免或另配上限，优先于会员档位）。整体覆盖该用户原有例外。
    #[tool(meta = kind::write_idempotent())]
    async fn users_set_device_limit_override(
        &self,
        Parameters(p): Parameters<SetDeviceLimitOverrideParams>,
    ) -> ToolResult {
        let mut payload = Map::new();
        payload.insert("exempt".into(), json!(p.exempt));
        payload.insert("maxDevices".into(), json!(p.max_devices));
        payload.insert("note".into(), json!(p.note));
        if let Some(class_limits) = p.class_limits.filter(|map| !map.is_empty()) {
            payload.insert("classLimits".into(), Value::Object(class_limits));
        }
        if !p.expires_at.is_empty() {
            payload.insert("expiresAt".into(), json!(p.expires_at));
        }
        Ok(Reply(DL_OVERRIDE_SAVE.at(path! {"appkey" => p.app, "userId" => p.user_id}).body(payload).await?))
    }

    /// 删除用户的设备数例外，恢复按会员档位 / 默认策略限制（不会自动下线已登录设备）。
    #[tool(meta = kind::write())]
    async fn users_delete_device_limit_override(
        &self,
        Parameters(p): Parameters<DeleteDeviceLimitOverrideParams>,
    ) -> ToolResult {
        Ok(Reply(DL_OVERRIDE_DELETE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 用户的设备数视图：生效上限、在线设备（devices[].key）、台账、例外与最近处置。
    #[tool(meta = kind::read())]
    async fn users_device_limit_user(&self, Parameters(p): Parameters<DeviceLimitUserParams>) -> ToolResult {
        Ok(Reply(DL_USER.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 下线用户的指定设备（这些设备的令牌全部失效，下次请求报 40131）。
    #[tool(meta = kind::destructive())]
    async fn users_remove_devices(&self, Parameters(p): Parameters<RemoveDevicesParams>) -> ToolResult {
        Ok(Reply(
            DL_REMOVE
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({"deviceKeys": p.device_keys}))
                .await?,
        ))
    }

    /// 按当前策略收回该用户超出上限的设备（调低上限后立即生效用）。被收回的设备需要重新登录。
    #[tool(meta = kind::destructive())]
    async fn users_enforce_device_limit(&self, Parameters(p): Parameters<EnforceDeviceLimitParams>) -> ToolResult {
        Ok(Reply(DL_ENFORCE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 清空用户的设备台账（新设备频率从零算）。不会下线在线设备，不可恢复。
    #[tool(meta = kind::destructive())]
    async fn users_reset_device_ledger(&self, Parameters(p): Parameters<ResetDeviceLedgerParams>) -> ToolResult {
        Ok(Reply(
            DL_LEDGER_RESET.at(path! {"appkey" => p.app, "userId" => p.user_id}).query(q! {"key" => p.key}).await?,
        ))
    }

    // ═══════════════════════ 用户云存储 ═══════════════════════

    /// 使用云存储的用户列表（用量、条目数、配额、冻结状态）。
    #[tool(meta = kind::read())]
    async fn users_cloud_users(&self, Parameters(p): Parameters<CloudUsersParams>) -> ToolResult {
        let sort = if p.sort == "usage" { "" } else { p.sort.as_str() };
        let frozen = p.frozen.map(|frozen| if frozen { "true" } else { "false" });
        Ok(Reply(
            CLOUD_USERS
                .at(path! {"appkey" => p.app})
                .query(q! {"keyword" => p.keyword, "sort" => sort, "frozen" => frozen, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 单个用户的云存储概况：配额、用量、冻结、各命名空间用量与限额。
    #[tool(meta = kind::read())]
    async fn users_cloud_storage(&self, Parameters(p): Parameters<CloudStorageParams>) -> ToolResult {
        Ok(Reply(CLOUD_USER.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 设置用户云存储的配额覆盖、冻结与备注。整体覆盖：未给 quota_bytes 即回到应用默认配额。
    #[tool(meta = kind::write_idempotent())]
    async fn users_save_cloud_storage(&self, Parameters(p): Parameters<SaveCloudStorageParams>) -> ToolResult {
        Ok(Reply(
            CLOUD_USER_SAVE
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({
                    "quotaBytes": p.quota_bytes, "frozen": p.frozen, "frozenReason": p.frozen_reason, "note": p.note,
                }))
                .await?,
        ))
    }

    /// 清空用户的全部云存储（条目、修订与对象文件）。不可恢复，务必先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn users_purge_cloud_storage(&self, Parameters(p): Parameters<PurgeCloudStorageParams>) -> ToolResult {
        Ok(Reply(CLOUD_USER_PURGE.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 用户的云存储条目列表；给 item_id 取单条内容（可指定修订），或 revisions=true 列出修订历史。
    #[tool(meta = kind::read())]
    async fn users_cloud_items(&self, Parameters(p): Parameters<CloudItemsParams>) -> ToolResult {
        if let Some(item_id) = p.item_id {
            if p.revisions {
                return Ok(Reply(
                    CLOUD_ITEM_REVISIONS
                        .at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => item_id})
                        .await?,
                ));
            }
            return Ok(Reply(
                CLOUD_ITEM
                    .at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => item_id})
                    .query(q! {"revision" => p.revision})
                    .await?,
            ));
        }
        if p.revisions || p.revision.is_some() {
            fail!("revision / revisions 需要配合 item_id");
        }
        Ok(Reply(
            CLOUD_ITEMS
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .query(q! {
                    "namespace" => p.namespace, "keyword" => p.keyword, "status" => p.status,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 为用户的一条云存储文件签发临时访问链接。链接可直接读到用户私有数据，不要外传。
    #[tool(meta = kind::write())]
    async fn users_cloud_item_link(&self, Parameters(p): Parameters<CloudItemLinkParams>) -> ToolResult {
        Ok(Reply(
            CLOUD_ITEM_LINK
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => p.item_id})
                .body(body! {"revision" => p.revision, "download" => p.download})
                .await?,
        ))
    }

    /// 删除用户的一条云存储条目：默认移入回收站（可用 users_restore_cloud_item 恢复），permanent=true 永久删除。
    #[tool(meta = kind::destructive())]
    async fn users_delete_cloud_item(&self, Parameters(p): Parameters<DeleteCloudItemParams>) -> ToolResult {
        Ok(Reply(
            CLOUD_ITEM_DELETE
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => p.item_id})
                .query(q! {"permanent" => p.permanent.then_some(true)})
                .await?,
        ))
    }

    /// 把回收站里的一条云存储条目恢复为正常状态。
    #[tool(meta = kind::write())]
    async fn users_restore_cloud_item(&self, Parameters(p): Parameters<RestoreCloudItemParams>) -> ToolResult {
        Ok(Reply(CLOUD_ITEM_RESTORE.at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => p.item_id}).await?))
    }

    /// 把一条云存储条目回滚到指定修订（生成一条新修订，原有修订保留，可再回滚）。
    #[tool(meta = kind::write())]
    async fn users_rollback_cloud_item(&self, Parameters(p): Parameters<RollbackCloudItemParams>) -> ToolResult {
        Ok(Reply(
            CLOUD_ITEM_ROLLBACK
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "itemId" => p.item_id})
                .body(json!({"revision": p.revision}))
                .await?,
        ))
    }
}
