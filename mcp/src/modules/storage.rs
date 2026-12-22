//! 存储中心：提供商目录、存储配置（平台级与应用级）、检测、存储池、桶 CORS、迁移、CDN 与防盗链、上传规则、对象与回收站、用量、Cloudflare R2 接入。

use std::time::Duration;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::route::{Call, Route};
use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolError, ToolResult, app_id_of, field, kind, limits, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    PROVIDERS = GET "/api/admin/app/storage-config/providers";
    APP_LIST = POST "/api/admin/app/storage-config/list";
    APP_DETAIL = POST "/api/admin/app/storage-config/detail";
    APP_CREATE = POST "/api/admin/app/storage-config/create";
    APP_UPDATE = POST "/api/admin/app/storage-config/update";
    APP_DELETE = POST "/api/admin/app/storage-config/delete";
    APP_TEST = POST "/api/admin/app/storage-config/test";
    GLOBAL_LIST = POST "/api/admin/platform/storage-config/list";
    GLOBAL_DETAIL = POST "/api/admin/platform/storage-config/detail";
    GLOBAL_CREATE = POST "/api/admin/platform/storage-config/create";
    GLOBAL_UPDATE = POST "/api/admin/platform/storage-config/update";
    GLOBAL_DELETE = POST "/api/admin/platform/storage-config/delete";
    GLOBAL_TEST = POST "/api/admin/platform/storage-config/test";

    OVERVIEW = GET "/api/admin/platform/storage/overview";
    EVENTS = GET "/api/admin/platform/storage/events";
    USAGE_COLLECT = POST "/api/admin/platform/storage/usage/collect";
    POOLS = GET "/api/admin/platform/storage/pools";
    POOL = GET "/api/admin/platform/storage/pools/:poolId";
    POOL_CREATE = POST "/api/admin/platform/storage/pools";
    POOL_UPDATE = PUT "/api/admin/platform/storage/pools/:poolId";
    POOL_DELETE = DELETE "/api/admin/platform/storage/pools/:poolId";
    POOL_SIMULATE = POST "/api/admin/platform/storage/pools/:poolId/simulate";
    PROBE = POST "/api/admin/platform/storage/configs/:configId/probe";
    RESET_HEALTH = POST "/api/admin/platform/storage/configs/:configId/reset-health";
    CORS = GET "/api/admin/platform/storage/configs/:configId/cors";
    CORS_SET = PUT "/api/admin/platform/storage/configs/:configId/cors";
    REDIRECT_CLEAR = DELETE "/api/admin/platform/storage/configs/:configId/redirect";
    MIGRATIONS = GET "/api/admin/platform/storage/migrations";
    MIGRATION = GET "/api/admin/platform/storage/migrations/:migrationId";
    MIGRATION_CREATE = POST "/api/admin/platform/storage/migrations";
    MIGRATION_PAUSE = POST "/api/admin/platform/storage/migrations/:migrationId/pause";
    MIGRATION_RESUME = POST "/api/admin/platform/storage/migrations/:migrationId/resume";
    MIGRATION_CANCEL = POST "/api/admin/platform/storage/migrations/:migrationId/cancel";
    CF_CONNECT = POST "/api/admin/platform/storage/cloudflare/connect";
    CF_RESOURCES = POST "/api/admin/platform/storage/cloudflare/resources";
    CF_BUCKET = POST "/api/admin/platform/storage/cloudflare/bucket";
    CF_BUCKET_CREATE = POST "/api/admin/platform/storage/cloudflare/buckets";
    CF_SETUP = POST "/api/admin/platform/storage/cloudflare/setup";

    OBJECTS = GET "/api/admin/system/storage/objects";
    OBJECT = GET "/api/admin/system/storage/objects/:objectId";
    OBJECT_LINK = POST "/api/admin/system/storage/objects/:objectId/link";
    OBJECTS_DELETE = POST "/api/admin/system/storage/objects/batch/delete";
    OBJECTS_RESTORE = POST "/api/admin/system/storage/objects/batch/restore";
    OBJECTS_PURGE = POST "/api/admin/system/storage/objects/batch/purge";
    TRASH_CLEANUP = POST "/api/admin/system/storage/trash/cleanup";
    RULES = GET "/api/admin/system/storage/rules";
    RULE_CREATE = POST "/api/admin/system/storage/rules";
    RULE_UPDATE = PUT "/api/admin/system/storage/rules/:ruleId";
    RULE_DELETE = DELETE "/api/admin/system/storage/rules/:ruleId";
    IMAGE_RULES = GET "/api/admin/system/storage/image-rules";
    IMAGE_RULE_CREATE = POST "/api/admin/system/storage/image-rules";
    IMAGE_RULE_DELETE = DELETE "/api/admin/system/storage/image-rules/:ruleId";
    CDN = GET "/api/admin/system/storage/cdn/:configId";
    CDN_SAVE = PUT "/api/admin/system/storage/cdn/:configId";
    CDN_DELETE = DELETE "/api/admin/system/storage/cdn/:configId";
    USAGE = GET "/api/admin/system/storage/usage";
    USAGE_HISTORY = GET "/api/admin/system/storage/usage/history";

    APP_OVERVIEW = GET "/api/admin/apps/:appkey/storage/overview";
    APP_EVENTS = GET "/api/admin/apps/:appkey/storage/events";
    APP_PROBE = POST "/api/admin/apps/:appkey/storage/configs/:configId/probe";
    APP_RESET_HEALTH = POST "/api/admin/apps/:appkey/storage/configs/:configId/reset-health";
    APP_CORS = GET "/api/admin/apps/:appkey/storage/configs/:configId/cors";
    APP_CORS_SET = PUT "/api/admin/apps/:appkey/storage/configs/:configId/cors";
    APP_REDIRECT_CLEAR = DELETE "/api/admin/apps/:appkey/storage/configs/:configId/redirect";
    APP_MIGRATIONS = GET "/api/admin/apps/:appkey/storage/migrations";
    APP_MIGRATION = GET "/api/admin/apps/:appkey/storage/migrations/:migrationId";
    APP_MIGRATION_CREATE = POST "/api/admin/apps/:appkey/storage/migrations";
    APP_MIGRATION_PAUSE = POST "/api/admin/apps/:appkey/storage/migrations/:migrationId/pause";
    APP_MIGRATION_RESUME = POST "/api/admin/apps/:appkey/storage/migrations/:migrationId/resume";
    APP_MIGRATION_CANCEL = POST "/api/admin/apps/:appkey/storage/migrations/:migrationId/cancel";
    APP_CF_CONNECT = POST "/api/admin/apps/:appkey/storage/cloudflare/connect";
    APP_CF_RESOURCES = POST "/api/admin/apps/:appkey/storage/cloudflare/resources";
    APP_CF_BUCKET = POST "/api/admin/apps/:appkey/storage/cloudflare/bucket";
    APP_CF_BUCKET_CREATE = POST "/api/admin/apps/:appkey/storage/cloudflare/buckets";
    APP_CF_SETUP = POST "/api/admin/apps/:appkey/storage/cloudflare/setup";
    APP_OBJECTS = GET "/api/admin/apps/:appkey/storage/objects";
    APP_OBJECT = GET "/api/admin/apps/:appkey/storage/objects/:objectId";
    APP_OBJECT_LINK = POST "/api/admin/apps/:appkey/storage/objects/:objectId/link";
    APP_OBJECTS_DELETE = POST "/api/admin/apps/:appkey/storage/objects/batch/delete";
    APP_OBJECTS_RESTORE = POST "/api/admin/apps/:appkey/storage/objects/batch/restore";
    APP_OBJECTS_PURGE = POST "/api/admin/apps/:appkey/storage/objects/batch/purge";
    APP_TRASH_CLEANUP = POST "/api/admin/apps/:appkey/storage/trash/cleanup";
    APP_RULES = GET "/api/admin/apps/:appkey/storage/rules";
    APP_RULE_CREATE = POST "/api/admin/apps/:appkey/storage/rules";
    APP_RULE_UPDATE = PUT "/api/admin/apps/:appkey/storage/rules/:ruleId";
    APP_RULE_DELETE = DELETE "/api/admin/apps/:appkey/storage/rules/:ruleId";
    APP_CDN = GET "/api/admin/apps/:appkey/storage/cdn/:configId";
    APP_CDN_SAVE = PUT "/api/admin/apps/:appkey/storage/cdn/:configId";
    APP_CDN_DELETE = DELETE "/api/admin/apps/:appkey/storage/cdn/:configId";
    APP_USAGE = GET "/api/admin/apps/:appkey/storage/usage";
    APP_USAGE_HISTORY = GET "/api/admin/apps/:appkey/storage/usage/history";
}

/// 要实际读写外部存储的接口用的超时。
const SLOW: Duration = Duration::from_secs(300);

/// 按作用范围选接口：给了应用走应用级，否则走平台级。返回接口与 appid。
async fn scoped(app: Option<&AppRef>, for_app: &Route, global: &Route) -> Result<(Route, Option<i64>), ToolError> {
    match app {
        Some(app) => Ok((*for_app, Some(app_id_of(app).await?))),
        None => Ok((*global, None)),
    }
}

/// 路径里带应用的那组接口：给了应用走 `/apps/:appkey/storage/…`，否则走平台级，其余路径参数两边相同。
fn scoped_at(app: Option<&AppRef>, for_app: &Route, global: &Route, mut path: Map<String, Value>) -> Call {
    match app {
        Some(app) => {
            path.extend(path! {"appkey" => app});
            for_app.at(path)
        }
        None => global.at(path),
    }
}

/// 存储池的成员：读出来的成员带着用量与健康信息，保存时只取设置项。
fn pool_member_input(member: &Value) -> Value {
    json!({
        "configId": field(member, "configId"), "priority": field(member, "priority"), "weight": field(member, "weight"),
        "capacityBytes": field(member, "capacityBytes"), "mode": field(member, "mode"),
    })
}

fn default_active() -> String {
    "active".into()
}

fn default_weight() -> i64 {
    1
}

fn default_jurisdiction() -> String {
    "default".into()
}

fn default_credential() -> String {
    "create".into()
}

fn default_private() -> String {
    "private".into()
}

fn default_upload() -> String {
    "upload".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ProvidersParams {
    /// 只看这一个提供商，如 openlist / yun139 / pan123 / alipan / r2 / s3 / aliyun_oss；留空列全部
    #[serde(default)]
    pub provider: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    /// 给了看这个应用的总览，留空看平台级
    #[serde(default)]
    pub app: Option<AppRef>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConfigsParams {
    /// 给了看这个应用的应用级配置，留空看平台级配置
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 给 ID 时取详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub config_id: Option<i64>,
    /// 按提供商过滤
    #[serde(default)]
    pub provider: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveConfigParams {
    /// 给了保存为这个应用的应用级配置，留空为平台级配置
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 给 ID 即修改（没给的字段保持原值），不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub config_id: Option<i64>,
    /// 提供商，新建必填，取自 storage_providers
    #[serde(default)]
    pub provider: Option<String>,
    /// 配置名称，上传时按它指定存储，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 连接参数，键取自 storage_providers 里该提供商的 fields。修改时只填要改的键，密钥不填即不变
    #[serde(default)]
    pub config_data: Option<Map<String, Value>>,
    /// 访问方式：private 私有 / public 公开；新建默认 private
    #[serde(default)]
    #[schemars(extend("enum" = ["private", "public", null]))]
    pub access_mode: Option<String>,
    /// 下载方式：proxy 经服务器转发 / redirect 跳转到存储的真实下载链接 / public 直接用公开地址（仅公开存储）；新建留空用该提供商的默认方式
    #[serde(default)]
    #[schemars(extend("enum" = ["proxy", "redirect", "public", null]))]
    pub download_mode: Option<String>,
    /// 公开访问域名（自定义域名或 CDN），空串为清除
    #[serde(default)]
    pub base_url: Option<String>,
    /// 根路径，对象都写在它下面
    #[serde(default)]
    pub root_path: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 是否启用，新建默认启用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 是否设为默认存储（平台默认或应用默认），新建默认否
    #[serde(default)]
    pub is_default: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConfigRefParams {
    /// 应用级配置要给应用，平台级配置留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 存储配置 ID
    #[schemars(range(min = 1))]
    pub config_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TestConfigParams {
    /// 应用级配置要给应用，平台级配置留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 存储配置 ID
    #[schemars(range(min = 1))]
    pub config_id: i64,
    /// 深度检测：写入一个探测文件、读回比对、检查直链，再删除；关闭时只检查连通与凭据
    #[serde(default)]
    pub deep: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EventsParams {
    /// 给了只看这个应用的事件，留空看平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 只看这个存储池
    #[serde(default)]
    pub pool_id: Option<i64>,
    /// 只看这个存储配置
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 按级别过滤，如 info / warn / error
    #[serde(default)]
    pub level: String,
    #[serde(default = "limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PoolsParams {
    /// 给 ID 时取详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub pool_id: Option<i64>,
}

#[derive(Debug, Deserialize, serde::Serialize, JsonSchema)]
pub struct PoolMember {
    /// 平台级存储配置 ID
    #[schemars(range(min = 1))]
    #[serde(rename(serialize = "configId"))]
    pub config_id: i64,
    /// 优先级，小的先用
    #[serde(default)]
    pub priority: i64,
    /// 权重，strategy=weighted 时使用
    #[serde(default = "default_weight")]
    pub weight: i64,
    /// 容量上限（字节），0 不限
    #[serde(default, rename(serialize = "capacityBytes"))]
    pub capacity_bytes: i64,
    /// active 参与写入 / standby 其他成员都不可写时才用 / readonly 只读
    #[serde(default = "default_active")]
    #[schemars(extend("enum" = ["active", "standby", "readonly"]))]
    pub mode: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SavePoolParams {
    /// 给 ID 即修改（没给的字段保持原值），不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub pool_id: Option<i64>,
    /// 存储池名称，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 选择策略：priority 按优先级写满再换 / round_robin 轮流 / weighted 按权重随机 / least_used 占用低的先写
    #[serde(default)]
    #[schemars(extend("enum" = ["priority", "round_robin", "weighted", "least_used", null]))]
    pub strategy: Option<String>,
    /// 是否启用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 是否设为默认存储池
    #[serde(default)]
    pub is_default: Option<bool>,
    /// 原处读不到时是否去池里其他成员找
    #[serde(default)]
    pub read_fallback: Option<bool>,
    /// 一次写入最多尝试几个成员
    #[serde(default)]
    pub max_attempts: Option<i64>,
    /// 用量预警线（百分比）
    #[serde(default)]
    #[schemars(range(min = 1, max = 100))]
    pub warn_percent: Option<i64>,
    /// 成员，给了就整组替换；新建必填
    #[serde(default)]
    pub members: Option<Vec<PoolMember>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PoolRefParams {
    /// 存储池 ID
    #[schemars(range(min = 1))]
    pub pool_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulatePoolParams {
    /// 存储池 ID
    #[schemars(range(min = 1))]
    pub pool_id: i64,
    /// 假设写入的文件大小（字节）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub size: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetCorsParams {
    /// 给了只操作这个应用的应用级存储，留空为平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 存储配置 ID
    #[schemars(range(min = 1))]
    pub config_id: i64,
    /// 允许直传的网页来源，如 https://console.example.com
    #[schemars(length(min = 1))]
    pub origins: Vec<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MigrationsParams {
    /// 给了只看这个应用的迁移，留空看平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 给 ID 时取这个任务的进度
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub migration_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateMigrationParams {
    /// 给了在这个应用自有的存储之间迁移，留空在平台级存储之间迁移
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 源存储配置 ID
    #[schemars(range(min = 1))]
    pub source_config_id: i64,
    /// 目标存储配置 ID
    #[schemars(range(min = 1))]
    pub target_config_id: i64,
    /// 完成后把读取转向目标，已发出的地址不用改
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub set_redirect: bool,
    /// 复制成功后删除源文件，必须同时开启 set_redirect
    #[serde(default)]
    pub delete_source: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ControlMigrationParams {
    /// 应用级迁移要给应用，平台级留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 迁移任务 ID
    #[schemars(range(min = 1))]
    pub migration_id: i64,
    /// pause 暂停 / resume 继续或重试 / cancel 取消
    #[schemars(extend("enum" = ["pause", "resume", "cancel"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveCdnParams {
    /// 应用级配置要给应用，平台级配置留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 存储配置 ID
    #[schemars(range(min = 1))]
    pub config_id: i64,
    /// CDN 域名，空串为不用 CDN
    #[serde(default)]
    pub domain: Option<String>,
    /// CDN 协议
    #[serde(default)]
    #[schemars(extend("enum" = ["https", "http", null]))]
    pub protocol: Option<String>,
    /// 缓存时长（秒），0 为不覆盖
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub cache_max_age: Option<i64>,
    /// Referer 白名单（域名、*.域名或完整地址），给了就整组替换
    #[serde(default)]
    pub referer_whitelist: Option<Vec<String>>,
    /// Referer 黑名单，给了就整组替换
    #[serde(default)]
    pub referer_blacklist: Option<Vec<String>>,
    /// IP 白名单（IP 或 CIDR），给了就整组替换
    #[serde(default)]
    pub ip_whitelist: Option<Vec<String>>,
    /// 是否给 CDN 地址签名（A 型鉴权）
    #[serde(default)]
    pub sign_enabled: Option<bool>,
    /// 签名密钥，不填即不变
    #[serde(default)]
    pub sign_secret: Option<String>,
    /// 签名有效期（秒）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub sign_ttl: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RulesParams {
    /// upload 上传规则 / image 图片处理规则
    #[serde(default = "default_upload")]
    #[schemars(extend("enum" = ["upload", "image"]))]
    pub category: String,
    /// 按存储配置过滤
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 给了列这个应用的上传规则，以及平台给它设的（scope=platform，只读）；留空列平台级规则
    #[serde(default)]
    pub app: Option<AppRef>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRuleParams {
    /// upload 上传规则 / image 图片处理规则（图片规则只能新建与删除）
    #[serde(default = "default_upload")]
    #[schemars(extend("enum" = ["upload", "image"]))]
    pub category: String,
    /// 给 ID 即修改上传规则，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub rule_id: Option<i64>,
    /// 规则名称，新建必填
    #[serde(default)]
    pub name: Option<String>,
    /// 新建必填。上传规则：upload_limit / file_type / path_pattern / quota；图片规则：thumbnail / watermark / format_convert
    #[serde(default)]
    pub rule_type: Option<String>,
    /// 规则内容。upload_limit：{maxBytes}；file_type：{mode: allow|deny, extensions, mimeTypes}；path_pattern：{mode, patterns}；quota：{maxBytes, maxFiles}；都可加 uploaderTypes: [user|admin]
    #[serde(default)]
    pub rule_data: Option<Map<String, Value>>,
    /// 只对这个存储配置生效，留空对全部生效（仅新建）
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 应用级上传规则要给应用，平台级规则留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 平台级规则只对这个应用生效，留空对全部应用生效（仅新建）
    #[serde(default)]
    pub target_app: Option<AppRef>,
    /// 启用或停用（仅修改）
    #[serde(default)]
    pub is_active: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteRuleParams {
    /// 应用级规则要给应用，平台级规则留空
    #[serde(default)]
    pub app: Option<AppRef>,
    /// upload 上传规则 / image 图片处理规则
    #[serde(default = "default_upload")]
    #[schemars(extend("enum" = ["upload", "image"]))]
    pub category: String,
    /// 规则 ID
    #[schemars(range(min = 1))]
    pub rule_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ObjectsParams {
    /// 给 ID 时取单个文件的详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub object_id: Option<i64>,
    /// 按存储配置过滤
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 给了只看这个应用的文件，留空看平台上的全部文件
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 按文件名或路径搜索
    #[serde(default)]
    pub keyword: String,
    /// 只看这个路径前缀下的文件
    #[serde(default)]
    pub prefix: String,
    /// 文件类型，可只写大类，如 image/
    #[serde(default)]
    pub content_type: String,
    /// 上传者类型，如 user / admin
    #[serde(default)]
    pub uploader_type: String,
    /// 只看回收站
    #[serde(default)]
    pub trash: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ObjectLinkParams {
    /// 文件所属应用；只有该应用的权限时必填，留空按平台级操作
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 文件 ID，取自 storage_objects
    #[schemars(range(min = 1))]
    pub object_id: i64,
    /// 以附件形式下载
    #[serde(default)]
    pub download: bool,
    /// 有效期（秒），最长 3600
    #[serde(default)]
    #[schemars(range(min = 1, max = 3600))]
    pub expires_in: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ManageObjectsParams {
    /// 文件所属应用；只有该应用的权限时必填，留空按平台级操作。给了应用时，不属于它的文件会被跳过
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 文件 ID 列表
    #[schemars(length(min = 1, max = 500))]
    pub object_ids: Vec<i64>,
    /// delete 移入回收站 / restore 恢复 / purge 永久删除存储里的文件（不可恢复，需要单独的彻底删除权限）
    #[schemars(extend("enum" = ["delete", "restore", "purge"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CleanupTrashParams {
    /// 给了只清理这个应用的回收站，留空清理全部应用的
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 清理移入回收站超过这么多天的文件
    #[schemars(range(min = 1))]
    pub older_than_days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UsageParams {
    /// 给了看这个应用的用量，留空看平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// 按存储配置过滤，取历史时必填
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 给了就取最近这么多天的用量历史
    #[serde(default)]
    #[schemars(range(min = 1, max = 365))]
    pub history_days: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudflareInspectParams {
    /// 给了接入为这个应用的应用级存储，留空为平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// Cloudflare API 令牌，只用于这一次请求，不保存
    #[schemars(length(min = 1))]
    pub token: String,
    /// 账户 ID；留空时返回令牌状态与能访问的账户
    #[serde(default)]
    pub account_id: String,
    /// 桶名；给了返回这个桶的公开访问与 CORS 现状，留空返回账户下的桶与域名
    #[serde(default)]
    pub bucket: String,
    /// 桶所在的管辖区
    #[serde(default = "default_jurisdiction")]
    #[schemars(extend("enum" = ["default", "eu", "fedramp"]))]
    pub jurisdiction: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudflareBucketParams {
    /// 给了接入为这个应用的应用级存储，留空为平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// Cloudflare API 令牌，只用于这一次请求，不保存
    #[schemars(length(min = 1))]
    pub token: String,
    /// 账户 ID
    #[schemars(length(min = 1))]
    pub account_id: String,
    /// 桶名
    #[schemars(length(min = 3, max = 63))]
    pub bucket: String,
    /// 管辖区
    #[serde(default = "default_jurisdiction")]
    #[schemars(extend("enum" = ["default", "eu", "fedramp"]))]
    pub jurisdiction: String,
    /// 位置提示，如 apac / wnam / weur
    #[serde(default)]
    pub location_hint: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CloudflareSetupParams {
    /// 给了接入为这个应用的应用级存储，留空为平台级
    #[serde(default)]
    pub app: Option<AppRef>,
    /// Cloudflare API 令牌
    #[schemars(length(min = 1))]
    pub token: String,
    /// 账户 ID
    #[schemars(length(min = 1))]
    pub account_id: String,
    /// 桶名
    #[schemars(length(min = 1))]
    pub bucket: String,
    /// 管辖区
    #[serde(default = "default_jurisdiction")]
    #[schemars(extend("enum" = ["default", "eu", "fedramp"]))]
    pub jurisdiction: String,
    /// create 签发只能读写这个桶的专用令牌 / reuse 使用当前令牌
    #[serde(default = "default_credential")]
    #[schemars(extend("enum" = ["create", "reuse"]))]
    pub credential_mode: String,
    /// private 私有 / r2dev 开放 r2.dev 子域 / custom 绑定自定义域名
    #[serde(default = "default_private")]
    #[schemars(extend("enum" = ["private", "r2dev", "custom"]))]
    pub public_access: String,
    /// public_access=custom 时的域名
    #[serde(default)]
    pub custom_domain: String,
    /// public_access=custom 时域名所在的 Zone ID
    #[serde(default)]
    pub zone_id: String,
    /// 允许浏览器直传的网页来源
    #[serde(default)]
    pub cors_origins: Vec<String>,
    /// 更新已有的存储配置（换凭据、改公开访问），不给即新建
    #[serde(default)]
    pub config_id: Option<i64>,
    /// 存储配置名称
    #[serde(default)]
    pub name: String,
    /// 是否设为默认存储（平台默认或应用默认）
    #[serde(default)]
    pub set_default: bool,
    /// 同时加入这个存储池，仅平台级
    #[serde(default)]
    pub pool_id: Option<i64>,
}

#[tool_router(router = storage_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 存储配置 ──

    /// 可用的存储提供商：对象存储（S3、R2、MinIO、OSS、COS、Kodo、Azure……）、网盘（移动云盘、123 云盘、阿里云盘、OneDrive……）、OpenList / AList、WebDAV。
    ///
    /// 每项给出连接参数（fields：键、是否必填、是否密钥、说明）、能力（直传、直链、删除、CORS）与默认下载方式，配置前先看这里。
    #[tool(meta = kind::read())]
    async fn storage_providers(&self, Parameters(p): Parameters<ProvidersParams>) -> ToolResult {
        let result = PROVIDERS.call().await?;
        let Some(wanted) = non_empty(&p.provider) else { return Ok(Reply(result)) };
        let found = field(&result, "providers")
            .as_array()
            .and_then(|items| items.iter().find(|item| field(item, "provider").as_str() == Some(wanted)));
        match found {
            Some(item) => Ok(Reply(item.clone())),
            None => fail!("没有提供商 {wanted}，不带参数调用可列出全部"),
        }
    }

    /// 存储总览。平台级：全部平台级配置（用量、健康、能力、所在池）、存储池、最近的迁移与默认写入目标；应用级：自有配置、可用的平台存储、写入目标与文件汇总。
    #[tool(meta = kind::read())]
    async fn storage_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(scoped_at(p.app.as_ref(), &APP_OVERVIEW, &OVERVIEW, path! {}).await?))
    }

    /// 存储配置列表或详情，平台级或某个应用的。密钥不会返回，secrets_set 列出已填写的密钥字段。
    #[tool(meta = kind::read())]
    async fn storage_configs(&self, Parameters(p): Parameters<ConfigsParams>) -> ToolResult {
        if let Some(config_id) = p.config_id {
            let (route, app_id) = scoped(p.app.as_ref(), &APP_DETAIL, &GLOBAL_DETAIL).await?;
            return Ok(Reply(route.call().body(body! {"appid" => app_id, "config_id" => config_id}).await?));
        }
        let (route, app_id) = scoped(p.app.as_ref(), &APP_LIST, &GLOBAL_LIST).await?;
        Ok(Reply(json!({
            "configs": route.call().body(body! {"appid" => app_id, "provider" => non_empty(&p.provider)}).await?
        })))
    }

    /// 新建或修改存储配置。修改连接参数会立刻影响这个存储上的读写；保存后用 storage_test_config 检测。
    #[tool(meta = kind::write())]
    async fn storage_save_config(&self, Parameters(p): Parameters<SaveConfigParams>) -> ToolResult {
        let creating = p.config_id.is_none();
        if creating && (p.provider.is_none() || p.name.is_none()) {
            fail!("新建存储配置需要 provider 与 name");
        }
        let mut config_data = p.config_data;
        if let (Some(config_id), Some(changes)) = (p.config_id, config_data.as_mut()) {
            // 后端按整份保存连接参数（密钥除外），先取现有的再合并
            let (route, app_id) = scoped(p.app.as_ref(), &APP_DETAIL, &GLOBAL_DETAIL).await?;
            let current = route.call().body(body! {"appid" => app_id, "config_id" => config_id}).await?;
            let same_provider =
                p.provider.as_deref().is_none_or(|provider| field(&current, "provider").as_str() == Some(provider));
            if same_provider && let Some(existing) = field(&current, "config_data").as_object() {
                for (key, value) in existing {
                    changes.entry(key.clone()).or_insert_with(|| value.clone());
                }
            }
        }
        let payload = |app_id: Option<i64>| {
            body! {
                "appid" => app_id, "config_id" => p.config_id, "provider" => p.provider, "config_name" => p.name,
                "access_mode" => p.access_mode.clone().or_else(|| creating.then(default_private)),
                "download_mode" => p.download_mode, "base_url" => p.base_url, "root_path" => p.root_path,
                "description" => p.description, "enabled" => p.enabled,
                "is_default" => p.is_default.or(creating.then_some(false)), "config_data" => config_data,
            }
        };
        let (route, app_id) = if creating {
            scoped(p.app.as_ref(), &APP_CREATE, &GLOBAL_CREATE).await?
        } else {
            scoped(p.app.as_ref(), &APP_UPDATE, &GLOBAL_UPDATE).await?
        };
        Ok(Reply(route.call().body(payload(app_id)).await?))
    }

    /// 删除存储配置。存在它上面的文件不会被删除，但会无法读取；仍有文件时先用 storage_create_migration 迁走，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_delete_config(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        let (route, app_id) = scoped(p.app.as_ref(), &APP_DELETE, &GLOBAL_DELETE).await?;
        Ok(Reply(route.call().body(body! {"appid" => app_id, "config_id" => p.config_id}).await?))
    }

    /// 检测存储配置是否可用。深度检测会写入一个探测文件并读回比对，下载方式为直链跳转时还会从真实链接下载一次，最后删除探测文件。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_test_config(&self, Parameters(p): Parameters<TestConfigParams>) -> ToolResult {
        if p.deep {
            let probe = scoped_at(p.app.as_ref(), &APP_PROBE, &PROBE, path! {"configId" => p.config_id});
            return Ok(Reply(probe.timeout(SLOW).await?));
        }
        let (route, app_id) = scoped(p.app.as_ref(), &APP_TEST, &GLOBAL_TEST).await?;
        Ok(Reply(route.call().body(body! {"appid" => app_id, "config_id" => p.config_id}).timeout(SLOW).await?))
    }

    /// 清除一个存储的失败退避，让它立刻重新参与写入。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_reset_health(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        Ok(Reply(scoped_at(p.app.as_ref(), &APP_RESET_HEALTH, &RESET_HEALTH, path! {"configId" => p.config_id}).await?))
    }

    /// 存储运行事件：切换、写满、预警、恢复、迁移。
    #[tool(meta = kind::read())]
    async fn storage_events(&self, Parameters(p): Parameters<EventsParams>) -> ToolResult {
        Ok(Reply(json!({"events": scoped_at(p.app.as_ref(), &APP_EVENTS, &EVENTS, path! {})
            .query(q! {"poolId" => p.pool_id, "configId" => p.config_id, "level" => p.level, "limit" => p.limit})
            .await?})))
    }

    // ── 存储池 ──

    /// 存储池列表，或某个池的详情（成员、用量、健康）。
    #[tool(meta = kind::read())]
    async fn storage_pools(&self, Parameters(p): Parameters<PoolsParams>) -> ToolResult {
        if let Some(pool_id) = p.pool_id {
            return Ok(Reply(POOL.at(path! {"poolId" => pool_id}).await?));
        }
        Ok(Reply(json!({"pools": POOLS.call().await?})))
    }

    /// 新建或修改存储池。改动立刻影响之后的写入，已写入的文件不受影响。
    #[tool(meta = kind::write())]
    async fn storage_save_pool(&self, Parameters(p): Parameters<SavePoolParams>) -> ToolResult {
        let given = body! {
            "name" => p.name, "description" => p.description, "strategy" => p.strategy, "enabled" => p.enabled,
            "isDefault" => p.is_default, "readFallback" => p.read_fallback, "maxAttempts" => p.max_attempts,
            "warnPercent" => p.warn_percent, "members" => p.members,
        };
        let Some(pool_id) = p.pool_id else {
            if p.name.is_none() || p.members.is_none() {
                fail!("新建存储池需要 name 与 members");
            }
            let mut payload = json!({"strategy": "priority", "enabled": true, "isDefault": false, "readFallback": true, "description": ""});
            for (key, value) in given.as_object().into_iter().flatten() {
                payload[key] = value.clone();
            }
            return Ok(Reply(POOL_CREATE.call().body(payload).await?));
        };
        let current = POOL.at(path! {"poolId" => pool_id}).await?;
        let mut payload = Map::new();
        for key in
            ["name", "description", "strategy", "enabled", "isDefault", "readFallback", "maxAttempts", "warnPercent"]
        {
            payload.insert(key.into(), field(&current, key).clone());
        }
        let members = field(&current, "members").as_array().into_iter().flatten().map(pool_member_input).collect();
        payload.insert("members".into(), Value::Array(members));
        for (key, value) in given.as_object().into_iter().flatten() {
            payload.insert(key.clone(), value.clone());
        }
        Ok(Reply(POOL_UPDATE.at(path! {"poolId" => pool_id}).body(Value::Object(payload)).await?))
    }

    /// 删除存储池，成员存储与文件保留。按池名指定写入目标的地方会找不到目标，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_delete_pool(&self, Parameters(p): Parameters<PoolRefParams>) -> ToolResult {
        Ok(Reply(POOL_DELETE.at(path! {"poolId" => p.pool_id}).await?))
    }

    /// 模拟一次写入：成员的尝试顺序，以及每个成员会不会被用到、为什么。不产生实际写入。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_simulate_pool(&self, Parameters(p): Parameters<SimulatePoolParams>) -> ToolResult {
        Ok(Reply(POOL_SIMULATE.at(path! {"poolId" => p.pool_id}).body(json!({"size": p.size})).await?))
    }

    // ── 桶与迁移 ──

    /// 存储桶当前的 CORS 规则（浏览器直传需要）。
    #[tool(meta = kind::read())]
    async fn storage_cors(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        Ok(Reply(
            json!({"rules": scoped_at(p.app.as_ref(), &APP_CORS, &CORS, path! {"configId" => p.config_id}).await?}),
        ))
    }

    /// 写入允许浏览器直传的 CORS 规则。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_set_cors(&self, Parameters(p): Parameters<SetCorsParams>) -> ToolResult {
        Ok(Reply(
            json!({"rules": scoped_at(p.app.as_ref(), &APP_CORS_SET, &CORS_SET, path! {"configId" => p.config_id})
            .body(json!({"origins": p.origins}))
            .await?}),
        ))
    }

    /// 迁移任务列表，或某个任务的进度。
    #[tool(meta = kind::read())]
    async fn storage_migrations(&self, Parameters(p): Parameters<MigrationsParams>) -> ToolResult {
        if let Some(migration_id) = p.migration_id {
            return Ok(Reply(
                scoped_at(p.app.as_ref(), &APP_MIGRATION, &MIGRATION, path! {"migrationId" => migration_id}).await?,
            ));
        }
        Ok(Reply(json!({"migrations": scoped_at(p.app.as_ref(), &APP_MIGRATIONS, &MIGRATIONS, path! {}).await?})))
    }

    /// 把一个存储里的全部文件迁到另一个存储，后台执行。delete_source 会删除源文件，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_create_migration(&self, Parameters(p): Parameters<CreateMigrationParams>) -> ToolResult {
        if p.delete_source && !p.set_redirect {
            fail!("删除源文件必须同时开启 set_redirect，否则已发出的地址会失效");
        }
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_MIGRATION_CREATE, &MIGRATION_CREATE, path! {})
                .body(json!({
                    "sourceConfigId": p.source_config_id, "targetConfigId": p.target_config_id,
                    "setRedirect": p.set_redirect, "deleteSource": p.delete_source,
                }))
                .await?,
        ))
    }

    /// 暂停、继续（失败后重试）或取消迁移任务。取消不会撤回已迁走的文件。
    #[tool(meta = kind::write())]
    async fn storage_control_migration(&self, Parameters(p): Parameters<ControlMigrationParams>) -> ToolResult {
        let (for_app, global) = match p.action.as_str() {
            "pause" => (APP_MIGRATION_PAUSE, MIGRATION_PAUSE),
            "resume" => (APP_MIGRATION_RESUME, MIGRATION_RESUME),
            "cancel" => (APP_MIGRATION_CANCEL, MIGRATION_CANCEL),
            other => fail!("未知的动作：{other}"),
        };
        Ok(Reply(scoped_at(p.app.as_ref(), &for_app, &global, path! {"migrationId" => p.migration_id}).await?))
    }

    /// 撤销迁移后设下的读取转向。文件已迁走时，用旧地址的内容会读不到，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_clear_redirect(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_REDIRECT_CLEAR, &REDIRECT_CLEAR, path! {"configId" => p.config_id}).await?,
        ))
    }

    // ── CDN 与规则 ──

    /// 一个存储的 CDN 域名、缓存、Referer 与 IP 名单、地址签名设置。
    #[tool(meta = kind::read())]
    async fn storage_cdn(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        Ok(Reply(json!({"cdn": scoped_at(p.app.as_ref(), &APP_CDN, &CDN, path! {"configId" => p.config_id}).await?})))
    }

    /// 修改 CDN 与防盗链设置，没给的字段保持原值，保存后立即生效。IP 白名单写错会挡住正常下载。
    #[tool(meta = kind::write())]
    async fn storage_save_cdn(&self, Parameters(p): Parameters<SaveCdnParams>) -> ToolResult {
        let current = scoped_at(p.app.as_ref(), &APP_CDN, &CDN, path! {"configId" => p.config_id}).await?;
        let mut payload = Map::new();
        for key in [
            "cdnDomain",
            "cdnProtocol",
            "cacheMaxAge",
            "refererWhitelist",
            "refererBlacklist",
            "ipWhitelist",
            "signUrlEnabled",
            "signUrlTtl",
        ] {
            if let Some(value) = current.get(key).filter(|value| !value.is_null()) {
                payload.insert(key.into(), value.clone());
            }
        }
        let given = body! {
            "cdnDomain" => p.domain, "cdnProtocol" => p.protocol, "cacheMaxAge" => p.cache_max_age,
            "refererWhitelist" => p.referer_whitelist, "refererBlacklist" => p.referer_blacklist,
            "ipWhitelist" => p.ip_whitelist, "signUrlEnabled" => p.sign_enabled, "signUrlSecret" => p.sign_secret,
            "signUrlTtl" => p.sign_ttl,
        };
        for (key, value) in given.as_object().into_iter().flatten() {
            payload.insert(key.clone(), value.clone());
        }
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_CDN_SAVE, &CDN_SAVE, path! {"configId" => p.config_id})
                .body(Value::Object(payload))
                .await?,
        ))
    }

    /// 删除一个存储的 CDN 与防盗链设置，名单与签名一并失效，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_delete_cdn(&self, Parameters(p): Parameters<ConfigRefParams>) -> ToolResult {
        Ok(Reply(scoped_at(p.app.as_ref(), &APP_CDN_DELETE, &CDN_DELETE, path! {"configId" => p.config_id}).await?))
    }

    /// 上传规则（大小、类型、路径、配额）或图片处理规则列表。
    #[tool(meta = kind::read())]
    async fn storage_rules(&self, Parameters(p): Parameters<RulesParams>) -> ToolResult {
        if p.category == "image" {
            if p.app.is_some() {
                fail!("图片处理规则只有平台级");
            }
            return Ok(Reply(json!({"rules": IMAGE_RULES.call().query(q! {"configId" => p.config_id}).await?})));
        }
        let rules = scoped_at(p.app.as_ref(), &APP_RULES, &RULES, path! {});
        Ok(Reply(json!({"rules": rules.query(q! {"configId" => p.config_id}).await?})))
    }

    /// 新建或修改上传规则，或新建图片处理规则。上传规则保存后立刻拦截不符合的上传。
    #[tool(meta = kind::write())]
    async fn storage_save_rule(&self, Parameters(p): Parameters<SaveRuleParams>) -> ToolResult {
        if let Some(rule_id) = p.rule_id {
            if p.category == "image" {
                fail!("图片处理规则不能修改，请删除后新建");
            }
            let payload = body! {"name" => p.name, "ruleData" => p.rule_data, "isActive" => p.is_active};
            return Ok(Reply(
                scoped_at(p.app.as_ref(), &APP_RULE_UPDATE, &RULE_UPDATE, path! {"ruleId" => rule_id})
                    .body(payload)
                    .await?,
            ));
        }
        if p.name.is_none() || p.rule_type.is_none() {
            fail!("新建规则需要 name 与 rule_type");
        }
        if p.app.is_some() && (p.category == "image" || p.target_app.is_some()) {
            fail!("图片处理规则与 target_app 只用于平台级，不要同时给 app");
        }
        let target = match &p.target_app {
            Some(app) => Some(app_id_of(app).await?),
            None => None,
        };
        let global = if p.category == "image" { IMAGE_RULE_CREATE } else { RULE_CREATE };
        let payload = body! {
            "name" => p.name, "ruleType" => p.rule_type, "ruleData" => p.rule_data.unwrap_or_default(),
            "configId" => p.config_id, "appId" => target,
        };
        Ok(Reply(scoped_at(p.app.as_ref(), &APP_RULE_CREATE, &global, path! {}).body(payload).await?))
    }

    /// 删除上传规则或图片处理规则，对应的限制随即失效，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_delete_rule(&self, Parameters(p): Parameters<DeleteRuleParams>) -> ToolResult {
        if p.app.is_some() && p.category == "image" {
            fail!("图片处理规则只有平台级");
        }
        let global = if p.category == "image" { IMAGE_RULE_DELETE } else { RULE_DELETE };
        Ok(Reply(scoped_at(p.app.as_ref(), &APP_RULE_DELETE, &global, path! {"ruleId" => p.rule_id}).await?))
    }

    // ── 文件与用量 ──

    /// 已上传的文件：按存储、应用、路径、类型检索，看单个文件的详情，或看回收站。
    #[tool(meta = kind::read())]
    async fn storage_objects(&self, Parameters(p): Parameters<ObjectsParams>) -> ToolResult {
        if let Some(object_id) = p.object_id {
            return Ok(Reply(scoped_at(p.app.as_ref(), &APP_OBJECT, &OBJECT, path! {"objectId" => object_id}).await?));
        }
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_OBJECTS, &OBJECTS, path! {})
                .query(q! {
                    "configId" => p.config_id, "keyword" => p.keyword, "prefix" => p.prefix, "contentType" => p.content_type,
                    "uploaderType" => p.uploader_type, "status" => p.trash.then_some("deleted"), "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 给一个文件签发限时访问地址。拿到地址的人在有效期内都能访问。
    #[tool(meta = kind::write())]
    async fn storage_object_link(&self, Parameters(p): Parameters<ObjectLinkParams>) -> ToolResult {
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_OBJECT_LINK, &OBJECT_LINK, path! {"objectId" => p.object_id})
                .body(body! {"download" => p.download, "expiresIn" => p.expires_in})
                .await?,
        ))
    }

    /// 批量把文件移入回收站、恢复或永久删除。永久删除会删掉存储里的文件，不可恢复，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_manage_objects(&self, Parameters(p): Parameters<ManageObjectsParams>) -> ToolResult {
        let (for_app, global) = match p.action.as_str() {
            "delete" => (APP_OBJECTS_DELETE, OBJECTS_DELETE),
            "restore" => (APP_OBJECTS_RESTORE, OBJECTS_RESTORE),
            "purge" => (APP_OBJECTS_PURGE, OBJECTS_PURGE),
            other => fail!("未知的动作：{other}"),
        };
        let call = scoped_at(p.app.as_ref(), &for_app, &global, path! {});
        Ok(Reply(call.body(json!({"ids": p.object_ids})).timeout(SLOW).await?))
    }

    /// 清理回收站：永久删除移入超过指定天数的文件，不可恢复，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_cleanup_trash(&self, Parameters(p): Parameters<CleanupTrashParams>) -> ToolResult {
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_TRASH_CLEANUP, &TRASH_CLEANUP, path! {})
                .body(json!({"olderThanDays": p.older_than_days}))
                .timeout(SLOW)
                .await?,
        ))
    }

    /// 存储用量：总数、近 30 天每日上传、按存储与应用分布、文件类型；或某个存储最近若干天的用量历史。
    #[tool(meta = kind::read())]
    async fn storage_usage(&self, Parameters(p): Parameters<UsageParams>) -> ToolResult {
        let Some(days) = p.history_days else {
            return Ok(Reply(
                json!({"usage": scoped_at(p.app.as_ref(), &APP_USAGE, &USAGE, path! {}).query(q! {"configId" => p.config_id}).await?}),
            ));
        };
        if p.config_id.is_none() {
            fail!("取用量历史需要 config_id");
        }
        Ok(Reply(
            json!({"history": scoped_at(p.app.as_ref(), &APP_USAGE_HISTORY, &USAGE_HISTORY, path! {}).query(q! {"configId" => p.config_id, "days" => days}).await?}),
        ))
    }

    /// 立即采集一次用量快照。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_collect_usage(&self) -> ToolResult {
        Ok(Reply(USAGE_COLLECT.call().await?))
    }

    // ── Cloudflare R2 接入 ──

    /// 用 Cloudflare API 令牌查看账户、桶与域名，或一个桶的公开访问与 CORS 现状。
    #[tool(meta = kind::write_idempotent())]
    async fn storage_cloudflare_inspect(&self, Parameters(p): Parameters<CloudflareInspectParams>) -> ToolResult {
        if p.account_id.is_empty() {
            return Ok(Reply(
                scoped_at(p.app.as_ref(), &APP_CF_CONNECT, &CF_CONNECT, path! {})
                    .body(json!({"token": p.token}))
                    .await?,
            ));
        }
        if p.bucket.is_empty() {
            return Ok(Reply(
                scoped_at(p.app.as_ref(), &APP_CF_RESOURCES, &CF_RESOURCES, path! {})
                    .body(json!({"token": p.token, "accountId": p.account_id}))
                    .await?,
            ));
        }
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_CF_BUCKET, &CF_BUCKET, path! {})
                .body(json!({
                    "token": p.token, "accountId": p.account_id, "bucket": p.bucket, "jurisdiction": p.jurisdiction,
                }))
                .await?,
        ))
    }

    /// 在 Cloudflare 账户里新建一个 R2 桶。
    #[tool(meta = kind::write())]
    async fn storage_cloudflare_create_bucket(&self, Parameters(p): Parameters<CloudflareBucketParams>) -> ToolResult {
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_CF_BUCKET_CREATE, &CF_BUCKET_CREATE, path! {})
                .body(json!({
                    "token": p.token, "accountId": p.account_id, "bucket": p.bucket,
                    "jurisdiction": p.jurisdiction, "locationHint": p.location_hint,
                }))
                .await?,
        ))
    }

    /// 一键接入 R2：准备凭据、设置公开访问与 CORS、保存存储配置并做深度检测，返回逐步结果。r2dev 与 custom 会让桶里的文件可公开访问，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn storage_cloudflare_setup(&self, Parameters(p): Parameters<CloudflareSetupParams>) -> ToolResult {
        Ok(Reply(
            scoped_at(p.app.as_ref(), &APP_CF_SETUP, &CF_SETUP, path! {})
                .body(body! {
                    "token" => p.token, "accountId" => p.account_id, "bucket" => p.bucket,
                    "jurisdiction" => p.jurisdiction, "credentialMode" => p.credential_mode,
                    "publicAccess" => p.public_access, "customDomain" => non_empty(&p.custom_domain),
                    "zoneId" => non_empty(&p.zone_id), "corsOrigins" => p.cors_origins, "configId" => p.config_id,
                    "configName" => non_empty(&p.name), "setDefault" => p.set_default, "poolId" => p.pool_id,
                })
                .timeout(SLOW)
                .await?,
        ))
    }
}
