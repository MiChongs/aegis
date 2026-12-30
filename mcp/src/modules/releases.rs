//! 发布中心：版本发布（灰度与分阶段放量、熔断、定向与人群、暂停 / 恢复 / 撤回、批量、检查清单、历史、更新说明预览、
//! 命中模拟、受众预估、客户端分布）、发布渠道与成员、旧版本记录。

use std::time::Duration;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolResult, app_id_of, field, kind};
use crate::{body, fail, path, q, routes};

routes! {
    RELEASES = GET "/api/admin/apps/:appkey/releases";
    RELEASE = GET "/api/admin/apps/:appkey/releases/:rid";
    RELEASE_STATS = GET "/api/admin/apps/:appkey/releases/:rid/stats";
    RELEASE_OVERVIEW = GET "/api/admin/apps/:appkey/releases/overview";
    RELEASE_CREATE = POST "/api/admin/apps/:appkey/releases";
    RELEASE_UPDATE = PUT "/api/admin/apps/:appkey/releases/:rid";
    RELEASE_DELETE = DELETE "/api/admin/apps/:appkey/releases/:rid";
    RELEASE_PUBLISH = POST "/api/admin/apps/:appkey/releases/:rid/publish";
    RELEASE_PAUSE = POST "/api/admin/apps/:appkey/releases/:rid/pause";
    RELEASE_RESUME = POST "/api/admin/apps/:appkey/releases/:rid/resume";
    RELEASE_REVOKE = POST "/api/admin/apps/:appkey/releases/:rid/revoke";
    RELEASE_ROLLOUT = PUT "/api/admin/apps/:appkey/releases/:rid/rollout";
    RELEASE_SIMULATE = POST "/api/admin/apps/:appkey/releases/simulate";
    RELEASE_NOTES_PREVIEW = POST "/api/admin/apps/:appkey/releases/notes/preview";
    RELEASE_ASSET_INSPECT = POST "/api/admin/apps/:appkey/releases/assets/inspect";
    RELEASE_ASSET_PRESIGN = POST "/api/admin/apps/:appkey/releases/assets/presign";
    RELEASE_ASSET_COMPLETE = POST "/api/admin/apps/:appkey/releases/assets/complete";
    RELEASE_STORAGE_TARGETS = GET "/api/admin/apps/:appkey/releases/storage-targets";
    TOOL_CATALOG = GET "/api/admin/apps/:appkey/releases/tool-catalog";
    RULE_CATALOG = GET "/api/admin/apps/:appkey/releases/catalog";
    HISTORY = GET "/api/admin/apps/:appkey/releases/history";
    RELEASE_HISTORY = GET "/api/admin/apps/:appkey/releases/:rid/history";
    RELEASE_CHECKLIST = GET "/api/admin/apps/:appkey/releases/:rid/checklist";
    RELEASE_DUPLICATE = POST "/api/admin/apps/:appkey/releases/:rid/duplicate";
    RELEASE_ROLLOUT_PLAN = PUT "/api/admin/apps/:appkey/releases/:rid/rollout-plan";
    RELEASE_ADVANCE = POST "/api/admin/apps/:appkey/releases/:rid/advance";
    RELEASE_BULK = POST "/api/admin/apps/:appkey/releases/bulk";
    CLIENT_STATS = GET "/api/admin/apps/:appkey/releases/clients/stats";
    AUDIENCES = GET "/api/admin/apps/:appkey/releases/audiences";
    AUDIENCE_CREATE = POST "/api/admin/apps/:appkey/releases/audiences";
    AUDIENCE_UPDATE = PUT "/api/admin/apps/:appkey/releases/audiences/:aid";
    AUDIENCE_DELETE = DELETE "/api/admin/apps/:appkey/releases/audiences/:aid";
    AUDIENCE_ESTIMATE = POST "/api/admin/apps/:appkey/releases/audience-estimate";

    CHANNELS = GET "/api/admin/apps/:appkey/channels";
    CHANNEL = GET "/api/admin/apps/:appkey/channels/:cid";
    CHANNEL_CREATE = POST "/api/admin/apps/:appkey/channels";
    CHANNEL_UPDATE = PUT "/api/admin/apps/:appkey/channels/:cid";
    CHANNEL_DELETE = DELETE "/api/admin/apps/:appkey/channels/:cid";
    CHANNEL_USERS = GET "/api/admin/apps/:appkey/channels/:cid/users";
    CHANNEL_USERS_ADD = POST "/api/admin/apps/:appkey/channels/:cid/users";
    CHANNEL_USERS_REMOVE = DELETE "/api/admin/apps/:appkey/channels/:cid/users";

    VERSIONS = GET "/api/admin/apps/:appkey/versions";
    VERSION = GET "/api/admin/apps/:appkey/versions/:vid";
    VERSION_STATS = GET "/api/admin/apps/:appkey/versions/stats";
    VERSION_CREATE = POST "/api/admin/apps/:appkey/versions";
    VERSION_UPDATE = PUT "/api/admin/apps/:appkey/versions/:vid";
    VERSION_DELETE = DELETE "/api/admin/apps/:appkey/versions/:vid";
    VERSION_PUBLISH = POST "/api/admin/apps/:appkey/versions/:vid/publish";
    VERSION_REVOKE = POST "/api/admin/apps/:appkey/versions/:vid/revoke";
}

/// 空串转 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

fn default_visibility() -> String {
    "public".into()
}

/// 万分位的全量。
fn default_rollout_bps() -> i64 {
    10_000
}

fn default_days() -> i64 {
    30
}

fn default_history_limit() -> i64 {
    30
}

fn default_member_action() -> String {
    "add".into()
}

/// 服务端读取外部地址最长 30 分钟，多留一分钟收尾。
const INSPECT_TIMEOUT: Duration = Duration::from_secs(31 * 60);

/// 读取一个外部下载地址，返回服务端的读取结果。
async fn inspect_asset(
    app: &AppRef,
    url: &str,
    file_size: Option<i64>,
    sha256: &str,
) -> Result<Value, crate::toolkit::ToolError> {
    RELEASE_ASSET_INSPECT
        .at(path! {"appkey" => app})
        .body(body! {"url" => url, "fileSize" => file_size, "sha256" => or_none(sha256)})
        .ndjson(INSPECT_TIMEOUT)
        .await
}

/// 外部地址（不是 storage:// 引用）且缺少大小或 SHA-256 的安装包，读取后补齐；类型没填时用读取结果。
async fn fill_assets(app: &AppRef, assets: &mut [Map<String, Value>]) -> Result<(), crate::toolkit::ToolError> {
    for asset in assets.iter_mut() {
        let Some(url) = asset.get("url").and_then(Value::as_str).map(str::trim).map(str::to_owned) else { continue };
        if url.is_empty() || url.starts_with("storage://") {
            continue;
        }
        let has_size = asset.get("fileSize").and_then(Value::as_i64).is_some_and(|size| size > 0);
        let has_hash = asset.get("sha256").and_then(Value::as_str).is_some_and(|hash| !hash.trim().is_empty());
        if has_size && has_hash {
            continue;
        }
        let result = inspect_asset(app, &url, None, "").await?;
        for (from, to) in [("fileSize", "fileSize"), ("sha256", "sha256")] {
            if let Some(value) = result.get(from) {
                asset.insert(to.into(), value.clone());
            }
        }
        let has_abi = asset.get("abi").and_then(Value::as_str).is_some_and(|abi| !abi.trim().is_empty());
        if !has_abi && let Some(abi) = result.get("abi") {
            asset.insert("abi".into(), abi.clone());
        }
    }
    Ok(())
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListParams {
    pub app: AppRef,
    /// 发布状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "draft", "scheduled", "published", "paused", "revoked"]))]
    pub status: String,
    /// 平台，如 android / android_tv / ios / windows / macos / linux / web
    #[serde(default)]
    pub platform: String,
    /// 只看挂在这个渠道上的发布
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 按版本号、标题搜索
    #[serde(default)]
    pub keyword: String,
    /// 排序：留空按版本码倒序 / updated 最近更新 / published 最近发布 / downloads 下载最多
    #[serde(default)]
    #[schemars(extend("enum" = ["", "updated", "published", "downloads"]))]
    pub sort: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
    /// 同时取发布总览（各平台最新版本、灰度中的发布）
    #[serde(default)]
    pub overview: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    pub app: AppRef,
    /// 发布 ID
    #[schemars(range(min = 1))]
    pub release_id: i64,
    /// 同时取更新漏斗（累计、窗口内合计、逐日）、按来源版本 / 系统 / 品牌 / 地区的分维度统计与安装问题明细
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub stats: bool,
    /// 统计窗口天数，默认 14
    #[serde(default)]
    #[schemars(range(min = 1, max = 180))]
    pub days: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveParams {
    pub app: AppRef,
    /// 版本号，如 2.3.0
    #[schemars(length(min = 1))]
    pub version: String,
    /// 递增的版本代码
    #[schemars(range(min = 1))]
    pub version_code: i64,
    /// 平台，如 android / android_tv / ios / windows
    #[schemars(length(min = 1))]
    pub platform: String,
    /// 给 ID 即修改草稿，不给即新建草稿
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub release_id: Option<i64>,
    /// 发布标题
    #[serde(default)]
    pub title: String,
    /// 更新说明（Markdown）
    #[serde(default)]
    pub notes_markdown: String,
    /// optional 可选 / recommended 推荐 / force 强制。不给时新建为 optional、修改不变
    #[serde(default)]
    #[schemars(extend("enum" = ["optional", "recommended", "force", null]))]
    pub update_type: Option<String>,
    /// public 所有人 / signed_in 仅登录用户 / testers 仅内测名单。不给时新建为 public、修改不变
    #[serde(default)]
    #[schemars(extend("enum" = ["public", "signed_in", "testers", null]))]
    pub visibility: Option<String>,
    /// 挂到某个渠道（只有渠道成员能收到）
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 灰度比例（整数百分比）。不给时新建为全量、修改不变；比例有变化时进行中的放量计划停用
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: Option<i64>,
    /// 灰度比例（万分位，50 = 0.5%，10000 = 全量），与 rollout_pct 同时给出时以它为准
    #[serde(default)]
    #[schemars(range(min = 0, max = 10000))]
    pub rollout_bps: Option<i64>,
    /// 分阶段放量计划与熔断，结构同 releases_set_rollout_plan 的 stages 与 guard：{enabled, stages: [{bps, holdMinutes}], guard: {enabled, minSamples, maxFailurePct, windowDays}}；不给即不修改
    #[serde(default)]
    pub rollout_plan: Option<Map<String, Value>>,
    /// 低于此版本代码的客户端强制更新
    #[serde(default)]
    pub min_supported_code: Option<i64>,
    /// 最低系统版本
    #[serde(default)]
    pub min_os_version: String,
    /// 安装包：[{url, abi, fileSize, sha256, label}]（文件上传请在控制台完成）。外部地址（如 OpenList 链接）可以只填 url 与 abi
    #[serde(default)]
    pub assets: Option<Vec<Map<String, Value>>>,
    /// 保存前由服务端读取缺少 fileSize 或 sha256 的外部地址并补齐（会完整下载文件）
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub inspect_assets: bool,
    /// 定向条件，整份替换、各项取交集：regions / locales / brands / deviceModels / abis / minOsVersion / maxOsVersion（整数，Android 为 API Level）/ minOsVersionName / maxOsVersionName（如 17.4）/ minSourceVersionCode / maxSourceVersionCode / excludeUserIds / excludeDeviceIds / testerUserIds / testerDeviceIds / audienceIds（命中任一人群才收到）/ excludeAudienceIds / rule（规则树 {match: all|any, not, conditions: [{field, op, values}], groups}，字段与运算符取自 releases_rule_catalog）
    #[serde(default)]
    pub targeting: Option<Map<String, Value>>,
    /// 工具变更，整组替换：[{toolId, type: new|improved|fixed, notes: [一行一条]}]，toolId 取自 releases_tool_catalog；说明正文末尾的「工具更新」一节由它自动生成，正文里不必重复
    #[serde(default)]
    pub tool_changes: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InspectAssetParams {
    pub app: AppRef,
    /// 外部下载地址（http / https，如 OpenList 的 /d/ 链接）
    #[schemars(length(min = 1))]
    pub url: String,
    /// 本地文件的大小（字节），填了就与远端核对
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub file_size: Option<i64>,
    /// 本地文件的 SHA-256，填了就与远端核对
    #[serde(default)]
    pub sha256: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ControlParams {
    pub app: AppRef,
    /// 发布 ID
    #[schemars(range(min = 1))]
    pub release_id: i64,
    /// publish 发布（可定时）/ pause 暂停 / resume 恢复 / revoke 撤回 / rollout 手动调整灰度（进行中的放量计划随之停用）/ advance 立即进入放量计划的下一阶段 / delete 删除（下发中的不能删）
    #[schemars(extend("enum" = ["publish", "pause", "resume", "revoke", "rollout", "advance", "delete"]))]
    pub action: String,
    /// 定时发布时间，留空立即发布
    #[serde(default)]
    pub publish_at: IsoTime,
    /// action=rollout 时的新灰度比例（整数百分比）
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: Option<i64>,
    /// action=rollout 时的新灰度比例（万分位，50 = 0.5%），与 rollout_pct 同时给出时以它为准
    #[serde(default)]
    #[schemars(range(min = 0, max = 10000))]
    pub rollout_bps: Option<i64>,
    /// 暂停或撤回的原因，显示在版本上并写进历史
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulateParams {
    pub app: AppRef,
    /// 客户端平台
    #[schemars(length(min = 1))]
    pub platform: String,
    /// 客户端当前版本代码
    #[schemars(range(min = 0))]
    pub version_code: i64,
    /// 用户 ID
    #[serde(default)]
    pub user_id: Option<i64>,
    /// 设备 ID
    #[serde(default)]
    pub device_id: String,
    /// 设备型号
    #[serde(default)]
    pub device_model: String,
    /// 系统版本（整数，Android 为 API Level）
    #[serde(default)]
    pub os_version: Option<i64>,
    /// 当前版本名，如 2.3.0
    #[serde(default)]
    pub version_name: String,
    /// 系统名，如 iOS / HarmonyOS / Windows
    #[serde(default)]
    pub os_name: String,
    /// 系统版本号文字，如 17.4.1
    #[serde(default)]
    pub os_version_name: String,
    /// 设备品牌
    #[serde(default)]
    pub brand: String,
    /// 国家代码（真实检测时按请求 IP 查得）
    #[serde(default)]
    pub country: String,
    /// 省份（真实检测时按请求 IP 查得）
    #[serde(default)]
    pub province: String,
    /// 城市（真实检测时按请求 IP 查得）
    #[serde(default)]
    pub city: String,
    /// 运营商（真实检测时按请求 IP 查得）
    #[serde(default)]
    pub isp: String,
    /// 应用自定义属性，规则里以 attr.<名> 引用：{名: 文本}
    #[serde(default)]
    pub attributes: Option<Map<String, Value>>,
    /// 语言区域，如 zh-CN
    #[serde(default)]
    pub locale: String,
    /// 地区代码
    #[serde(default)]
    pub region: String,
    /// 设备支持的 ABI 列表
    #[serde(default)]
    pub abis: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RolloutPlanParams {
    pub app: AppRef,
    /// 发布 ID
    #[schemars(range(min = 1))]
    pub release_id: i64,
    /// 是否启用分阶段放量；熔断由 guard.enabled 单独决定
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
    /// 阶段，比例逐级递增，最多 12 个：[{bps: 万分位比例, holdMinutes: 停留分钟数}]；holdMinutes 为 0 表示停在这一阶段等手动推进
    #[serde(default)]
    pub stages: Vec<Map<String, Value>>,
    /// 失败率熔断：{enabled, minSamples: 最低样本数, maxFailurePct: 失败率上限（百分数）, windowDays: 1–14}；计划整份替换，不给即关闭熔断
    #[serde(default)]
    pub guard: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReleaseIdParams {
    pub app: AppRef,
    /// 发布 ID
    #[schemars(range(min = 1))]
    pub release_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct HistoryParams {
    pub app: AppRef,
    /// 只看这个发布；不给即整个应用
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub release_id: Option<i64>,
    /// 上一页返回的 nextCursor
    #[serde(default)]
    pub cursor: Option<i64>,
    /// 每页条数
    #[serde(default = "default_history_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DuplicateParams {
    pub app: AppRef,
    /// 来源发布 ID
    #[schemars(range(min = 1))]
    pub release_id: i64,
    /// 新版本号，留空沿用来源
    #[serde(default)]
    pub version: String,
    /// 新版本代码，不给沿用来源；同平台同渠道下未撤回的版本码不能重复
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub version_code: Option<i64>,
    /// 新平台，留空沿用来源
    #[serde(default)]
    pub platform: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BulkParams {
    pub app: AppRef,
    /// 发布 ID 列表
    #[schemars(length(min = 1, max = 50))]
    pub release_ids: Vec<i64>,
    /// publish 立即发布 / pause 暂停 / resume 恢复 / revoke 撤回
    #[schemars(extend("enum" = ["publish", "pause", "resume", "revoke"]))]
    pub action: String,
    /// 暂停或撤回的原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ClientStatsParams {
    pub app: AppRef,
    /// 平台，留空为全部
    #[serde(default)]
    pub platform: String,
    /// 最近多少天做过检测的客户端
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveAudienceParams {
    pub app: AppRef,
    /// 人群名称，同一应用内不重复
    #[schemars(length(min = 1, max = 60))]
    pub name: String,
    /// 规则树，至少一个条件：{match: all|any, not, conditions: [{field, op, values: [文本]}], groups: [嵌套的规则]}，字段与运算符取自 releases_rule_catalog
    pub rule: Map<String, Value>,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub audience_id: Option<i64>,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteAudienceParams {
    pub app: AppRef,
    /// 人群 ID
    #[schemars(range(min = 1))]
    pub audience_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EstimateParams {
    pub app: AppRef,
    /// 平台
    #[schemars(length(min = 1))]
    pub platform: String,
    /// 已保存的发布 ID，只决定灰度分桶；其余条件以本次传入的为准
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub release_id: Option<i64>,
    /// 版本代码，给了就只算低于它的客户端
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub version_code: Option<i64>,
    /// public 所有人 / signed_in 仅登录用户 / testers 仅内测名单
    #[serde(default = "default_visibility")]
    #[schemars(extend("enum" = ["public", "signed_in", "testers"]))]
    pub visibility: String,
    /// 渠道 ID
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 定向条件，结构同 releases_save 的 targeting
    #[serde(default)]
    pub targeting: Option<Map<String, Value>>,
    /// 灰度比例（万分位）
    #[serde(default = "default_rollout_bps")]
    #[schemars(range(min = 0, max = 10000))]
    pub rollout_bps: i64,
    /// 拿最近多少天检测过更新的客户端来算
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewNotesParams {
    pub app: AppRef,
    /// Markdown 更新说明
    #[schemars(length(min = 1))]
    pub markdown: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ChannelsParams {
    pub app: AppRef,
    /// 给 ID 时取详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub channel_id: Option<i64>,
    /// 给 ID 时同时列成员
    #[serde(default)]
    pub members: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveChannelParams {
    pub app: AppRef,
    /// 渠道名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 渠道代码，如 beta / internal
    #[schemars(length(min = 1))]
    pub code: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub channel_id: Option<i64>,
    /// 渠道说明
    #[serde(default)]
    pub description: String,
    /// 渠道级别，如 stable / beta / alpha / internal
    #[serde(default)]
    pub level: String,
    /// 适用平台列表（旧字段，不参与新的检测）
    #[serde(default)]
    pub platforms: Option<Vec<String>>,
    /// 优先级
    #[serde(default)]
    pub priority: Option<i64>,
    /// 渠道灰度比例（旧字段，不参与新的检测，灰度设在版本上）
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: Option<i64>,
    /// 最低版本代码（旧字段，不参与新的检测）
    #[serde(default)]
    pub min_version_code: Option<i64>,
    /// 最高版本代码（旧字段，不参与新的检测）
    #[serde(default)]
    pub max_version_code: Option<i64>,
    /// 用户能否自行加入
    #[serde(default)]
    pub self_join: Option<bool>,
    /// 是否默认渠道
    #[serde(default)]
    pub is_default: Option<bool>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub status: bool,
    /// 标识颜色
    #[serde(default)]
    pub color: String,
    /// 自动入组规则：[{field, op, value}]（旧字段，不参与新的检测，定向设在版本上）
    #[serde(default)]
    pub rules: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ChannelMembersParams {
    pub app: AppRef,
    /// 渠道 ID
    #[schemars(range(min = 1))]
    pub channel_id: i64,
    /// 用户 ID 列表
    #[schemars(length(min = 1, max = 1000))]
    pub user_ids: Vec<i64>,
    /// 加入 / 移出
    #[serde(default = "default_member_action")]
    #[schemars(extend("enum" = ["add", "remove"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteChannelParams {
    pub app: AppRef,
    /// 渠道 ID
    #[schemars(range(min = 1))]
    pub channel_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct VersionsParams {
    pub app: AppRef,
    /// 给 ID 时取详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub version_id: Option<i64>,
    /// 版本状态
    #[serde(default)]
    pub status: String,
    /// 平台
    #[serde(default)]
    pub platform: String,
    /// 渠道 ID
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 改为取版本分布统计
    #[serde(default)]
    pub stats: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveVersionParams {
    pub app: AppRef,
    /// 版本号
    #[schemars(length(min = 1))]
    pub version: String,
    /// 版本代码
    #[schemars(range(min = 1))]
    pub version_code: i64,
    /// 平台
    #[schemars(length(min = 1))]
    pub platform: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub version_id: Option<i64>,
    /// 下载地址
    #[serde(default)]
    pub download_url: String,
    /// 更新说明
    #[serde(default)]
    pub release_notes: String,
    /// 版本说明
    #[serde(default)]
    pub description: String,
    /// 是否强制更新
    #[serde(default)]
    pub force_update: bool,
    /// 更新类型
    #[serde(default)]
    pub update_type: String,
    /// 渠道 ID
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 最低系统版本
    #[serde(default)]
    pub min_os_version: String,
    /// 安装包大小（字节）
    #[serde(default)]
    pub file_size: Option<i64>,
    /// 安装包哈希
    #[serde(default)]
    pub file_hash: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct VersionControlParams {
    pub app: AppRef,
    /// 旧版本记录 ID
    #[schemars(range(min = 1))]
    pub version_id: i64,
    /// 发布 / 撤回 / 删除
    #[schemars(extend("enum" = ["publish", "revoke", "delete"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StorageTargetsParams {
    /// 应用（appKey 或应用 ID）
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PrepareUploadParams {
    /// 应用（appKey 或应用 ID）
    pub app: AppRef,
    /// 文件名，带扩展名
    #[schemars(length(min = 1))]
    pub file_name: String,
    /// 文件大小（字节），须与实际上传的一致
    #[schemars(range(min = 1))]
    pub file_size: i64,
    /// MIME 类型，留空按扩展名判断
    #[serde(default)]
    pub content_type: String,
    /// 存到哪个存储配置或存储池，取自 releases_storage_targets 的 name；留空用默认存储
    #[serde(default)]
    pub storage: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CompleteUploadParams {
    /// 应用（appKey 或应用 ID）
    pub app: AppRef,
    /// releases_prepare_upload 返回的 token
    #[schemars(length(min = 1))]
    pub token: String,
    /// 文件的 SHA-256（十六进制），写进安装包信息供客户端校验
    #[serde(default)]
    pub sha256: String,
}

#[tool_router(router = releases_router, vis = "pub(crate)")]
impl AegisServer {
    /// 上传安装包时可选的存储：存储配置与存储池，以及不指定时的默认去向。
    #[tool(meta = kind::read())]
    async fn releases_storage_targets(&self, Parameters(p): Parameters<StorageTargetsParams>) -> ToolResult {
        Ok(Reply(RELEASE_STORAGE_TARGETS.at(path! {"appkey" => p.app}).await?))
    }

    /// 申请上传一个安装包，可指定存储。返回的 mode 决定下一步怎么传。
    ///
    /// mode=direct：按返回的 url、method、headers 把文件直接传到存储，再调用 releases_complete_upload。
    /// mode=server：这个存储经服务器上传，按返回的 server_upload 用 multipart 提交文件，响应就是安装包信息，不用再确认；大文件用其中的 chunked 分片。
    /// 两种方式得到的安装包信息放进 releases_save 的 assets。
    #[tool(meta = kind::write())]
    async fn releases_prepare_upload(&self, Parameters(p): Parameters<PrepareUploadParams>) -> ToolResult {
        let mut ticket = RELEASE_ASSET_PRESIGN
            .at(path! {"appkey" => p.app})
            .body(body! {
                "fileName" => p.file_name, "fileSize" => p.file_size,
                "contentType" => or_none(&p.content_type), "configName" => or_none(&p.storage),
            })
            .await?;
        if field(&ticket, "mode").as_str() == Some("server") {
            ticket["server_upload"] = json!({
                "method": "POST",
                "path": format!("/api/admin/apps/{}/releases/assets", p.app.0),
                "auth": "Authorization: Bearer <MCP 密钥>",
                "form": {"file": "安装包文件", "config_name": p.storage},
                "chunked": {
                    "when": "文件超过网关的请求体上限（返回 413）时改用分片",
                    "open": format!("POST /api/admin/apps/{}/releases/assets/uploads，JSON {{fileName, fileSize, sha256, contentType, configName}}，返回 id 与 received", p.app.0),
                    "part": "PUT …/uploads/{id}?offset=&size=，请求体为分片原文，Content-Type: application/octet-stream，每片不超过 16 MB，遇到 413 减小",
                    "complete": "POST …/uploads/{id}/complete，再轮询 GET …/uploads/{id}，status=done 时 result 就是安装包信息",
                },
            });
        }
        Ok(Reply(ticket))
    }

    /// 直传完成后确认：核对文件已到存储并返回安装包信息（引用、下载地址、大小、校验值、架构与所在存储）。
    #[tool(meta = kind::write_idempotent())]
    async fn releases_complete_upload(&self, Parameters(p): Parameters<CompleteUploadParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_ASSET_COMPLETE
                .at(path! {"appkey" => p.app})
                .body(body! {"token" => p.token, "sha256" => or_none(&p.sha256)})
                .timeout(Duration::from_secs(300))
                .await?,
        ))
    }

    /// 发布列表，可附带总览。
    #[tool(meta = kind::read())]
    async fn releases_list(&self, Parameters(p): Parameters<ListParams>) -> ToolResult {
        let result = RELEASES
            .at(path! {"appkey" => p.app})
            .query(q! {
                "status" => p.status, "platform" => p.platform, "channelId" => p.channel_id,
                "keyword" => p.keyword, "sort" => p.sort, "page" => p.page, "limit" => p.limit,
            })
            .await?;
        if p.overview {
            let overview = RELEASE_OVERVIEW.at(path! {"appkey" => p.app}).await?;
            return Ok(Reply(json!({"overview": overview, "releases": result})));
        }
        Ok(Reply(result))
    }

    /// 一个发布的详情（安装包、定向、灰度），可附带统计。
    #[tool(meta = kind::read())]
    async fn releases_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("release".into(), RELEASE.at(path! {"appkey" => p.app, "rid" => p.release_id}).await?);
        if p.stats {
            let stats =
                RELEASE_STATS.at(path! {"appkey" => p.app, "rid" => p.release_id}).query(q! {"days" => p.days}).await?;
            result.insert("stats".into(), stats);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 新建或修改发布草稿（不会推送给用户，发布用 releases_control）。外部地址的安装包缺少大小或 SHA-256 时先由服务端读取补齐。
    #[tool(meta = kind::write())]
    async fn releases_save(&self, Parameters(mut p): Parameters<SaveParams>) -> ToolResult {
        if p.inspect_assets
            && let Some(assets) = p.assets.as_mut()
        {
            fill_assets(&p.app, assets).await?;
        }
        let payload = body! {
            "version" => p.version, "versionCode" => p.version_code, "platform" => p.platform,
            "title" => or_none(&p.title), "notesMarkdown" => or_none(&p.notes_markdown),
            "notesFormat" => (!p.notes_markdown.is_empty()).then_some("markdown"),
            "toolChanges" => p.tool_changes,
            "updateType" => p.update_type, "visibility" => p.visibility, "channelId" => p.channel_id,
            "rolloutPct" => p.rollout_pct, "rolloutBps" => p.rollout_bps, "rolloutPlan" => p.rollout_plan,
            "minSupportedCode" => p.min_supported_code,
            "minOsVersion" => or_none(&p.min_os_version), "assets" => p.assets, "targeting" => p.targeting,
        };
        if let Some(rid) = p.release_id {
            return Ok(Reply(RELEASE_UPDATE.at(path! {"appkey" => p.app, "rid" => rid}).body(payload).await?));
        }
        Ok(Reply(RELEASE_CREATE.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 发布生命周期控制。发布与调高灰度会立刻推送给用户，撤回会让已推送的更新失效，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn releases_control(&self, Parameters(p): Parameters<ControlParams>) -> ToolResult {
        let at = path! {"appkey" => p.app, "rid" => p.release_id};
        let reason = body! {"reason" => or_none(&p.reason)};
        let value = match p.action.as_str() {
            "publish" => RELEASE_PUBLISH.at(at).body(body! {"publishAt" => or_none(&p.publish_at)}).await?,
            "pause" => RELEASE_PAUSE.at(at).body(reason).await?,
            "resume" => RELEASE_RESUME.at(at).body(reason).await?,
            "revoke" => RELEASE_REVOKE.at(at).body(reason).await?,
            "rollout" => {
                if p.rollout_bps.is_none() && p.rollout_pct.is_none() {
                    fail!("调整灰度需要 rollout_bps 或 rollout_pct");
                }
                RELEASE_ROLLOUT
                    .at(at)
                    .body(body! {"rolloutBps" => p.rollout_bps, "rolloutPct" => p.rollout_pct})
                    .await?
            }
            "advance" => RELEASE_ADVANCE.at(at).await?,
            _ => RELEASE_DELETE.at(at).await?,
        };
        Ok(Reply(value))
    }

    /// 服务端下载外部下载地址（如 OpenList 链接）上的安装包，返回大小、SHA-256 与解析出的安装包信息。
    ///
    /// 结果含文件名、建议的安装包类型（abi），以及 info 里的包名、版本名、版本码、最低与目标 SDK、架构、签名证书、权限；
    /// 给了本地文件的大小或 SHA-256 时，不一致的项列在 mismatches。文件会被完整下载，大文件需要几分钟。
    #[tool(meta = kind::read())]
    async fn releases_inspect_asset(&self, Parameters(p): Parameters<InspectAssetParams>) -> ToolResult {
        Ok(Reply(inspect_asset(&p.app, p.url.trim(), p.file_size, p.sha256.trim()).await?))
    }

    /// 模拟一个客户端检查更新：会命中哪个发布、为什么没命中（渠道、可见范围、定向、灰度逐项说明）。
    #[tool(meta = kind::read())]
    async fn releases_simulate(&self, Parameters(p): Parameters<SimulateParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_SIMULATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "platform" => p.platform, "versionCode" => p.version_code, "userId" => p.user_id,
                    "deviceId" => or_none(&p.device_id), "deviceModel" => or_none(&p.device_model),
                    "osVersion" => p.os_version, "locale" => or_none(&p.locale), "region" => or_none(&p.region),
                    "abis" => p.abis, "versionName" => or_none(&p.version_name), "osName" => or_none(&p.os_name),
                    "osVersionName" => or_none(&p.os_version_name), "brand" => or_none(&p.brand),
                    "country" => or_none(&p.country), "province" => or_none(&p.province), "city" => or_none(&p.city),
                    "isp" => or_none(&p.isp), "attributes" => p.attributes,
                })
                .await?,
        ))
    }

    /// 设置分阶段放量计划与失败率熔断，整份替换。下发中的版本立即按计划走：从不低于当前比例的那一阶段接着放量。
    ///
    /// 停用计划传 enabled=false（比例停在当前值）；计划、熔断都关且没有阶段时清除计划。手动推进用 releases_control 的 advance。
    #[tool(meta = kind::destructive())]
    async fn releases_set_rollout_plan(&self, Parameters(p): Parameters<RolloutPlanParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_ROLLOUT_PLAN
                .at(path! {"appkey" => p.app, "rid" => p.release_id})
                .body(body! {"enabled" => p.enabled, "stages" => p.stages, "guard" => p.guard})
                .await?,
        ))
    }

    /// 发布前检查清单：安装包与校验值、版本码 / 包名 / 签名是否与以往一致、说明、人群、放量与版本顺序。只提示，不拦发布。
    #[tool(meta = kind::read())]
    async fn releases_checklist(&self, Parameters(p): Parameters<ReleaseIdParams>) -> ToolResult {
        Ok(Reply(RELEASE_CHECKLIST.at(path! {"appkey" => p.app, "rid" => p.release_id}).await?))
    }

    /// 发布操作历史（谁在何时做了什么，含放量计划与熔断的自动动作），整个应用或某个发布，按时间倒序游标翻页。
    #[tool(meta = kind::read())]
    async fn releases_history(&self, Parameters(p): Parameters<HistoryParams>) -> ToolResult {
        let request = match p.release_id {
            Some(rid) => RELEASE_HISTORY.at(path! {"appkey" => p.app, "rid" => rid}),
            None => HISTORY.at(path! {"appkey" => p.app}),
        };
        Ok(Reply(request.query(q! {"cursor" => p.cursor, "limit" => p.limit}).await?))
    }

    /// 把一个发布复制成草稿：说明、工具变更、定向、渠道与放量计划照搬，安装包不带过去。
    #[tool(meta = kind::write())]
    async fn releases_duplicate(&self, Parameters(p): Parameters<DuplicateParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_DUPLICATE
                .at(path! {"appkey" => p.app, "rid" => p.release_id})
                .body(body! {
                    "version" => or_none(&p.version), "versionCode" => p.version_code,
                    "platform" => or_none(&p.platform),
                })
                .await?,
        ))
    }

    /// 批量发布、暂停、恢复或撤回，最多 50 个，逐个执行并逐个返回结果。会立刻影响用户能否收到更新，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn releases_bulk(&self, Parameters(p): Parameters<BulkParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_BULK
                .at(path! {"appkey" => p.app})
                .body(body! {"ids" => p.release_ids, "action" => p.action, "reason" => or_none(&p.reason)})
                .await?,
        ))
    }

    /// 最近检测过更新的客户端分布：总数、已登录数，按平台、版本、系统、品牌、地区、语言各取前 30。
    #[tool(meta = kind::read())]
    async fn releases_client_stats(&self, Parameters(p): Parameters<ClientStatsParams>) -> ToolResult {
        Ok(Reply(
            CLIENT_STATS.at(path! {"appkey" => p.app}).query(q! {"platform" => p.platform, "days" => p.days}).await?,
        ))
    }

    // ── 定向规则与人群 ──

    /// 定向规则的目录：可用字段（类型、运算符、取值、事实来源）、运算符含义、自定义属性前缀与嵌套上限。
    #[tool(meta = kind::read())]
    async fn releases_rule_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(RULE_CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 可复用的定向人群列表，带规则与引用它的版本数。
    #[tool(meta = kind::read())]
    async fn releases_audiences(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(AUDIENCES.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建或修改定向人群。修改立即作用于引用它的下发中版本。
    #[tool(meta = kind::write())]
    async fn releases_save_audience(&self, Parameters(p): Parameters<SaveAudienceParams>) -> ToolResult {
        let payload = body! {"name" => p.name, "description" => p.description, "rule" => p.rule};
        if let Some(aid) = p.audience_id {
            return Ok(Reply(AUDIENCE_UPDATE.at(path! {"appkey" => p.app, "aid" => aid}).body(payload).await?));
        }
        Ok(Reply(AUDIENCE_CREATE.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 删除定向人群；仍被未撤回的版本引用时不能删。
    #[tool(meta = kind::destructive())]
    async fn releases_delete_audience(&self, Parameters(p): Parameters<DeleteAudienceParams>) -> ToolResult {
        Ok(Reply(AUDIENCE_DELETE.at(path! {"appkey" => p.app, "aid" => p.audience_id}).await?))
    }

    /// 预估一份定向与灰度能覆盖多少客户端：拿最近检测过更新的客户端逐个走真实判定，返回符合定向数、收到数与未命中原因。
    #[tool(meta = kind::read())]
    async fn releases_estimate_audience(&self, Parameters(p): Parameters<EstimateParams>) -> ToolResult {
        Ok(Reply(
            AUDIENCE_ESTIMATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "platform" => p.platform, "releaseId" => p.release_id, "versionCode" => p.version_code,
                    "visibility" => p.visibility, "channelId" => p.channel_id, "targeting" => p.targeting,
                    "rolloutBps" => p.rollout_bps, "days" => p.days,
                })
                .await?,
        ))
    }

    /// 预览更新说明渲染后的净化 HTML（客户端看到的样子）。
    #[tool(meta = kind::read())]
    async fn releases_preview_notes(&self, Parameters(p): Parameters<PreviewNotesParams>) -> ToolResult {
        Ok(Reply(
            RELEASE_NOTES_PREVIEW
                .at(path! {"appkey" => p.app})
                .body(json!({"format": "markdown", "markdown": p.markdown}))
                .await?,
        ))
    }

    /// 应用的工具目录（id、名称、分类、最近一次同步时间），记录工具变更时 toolId 取自这里。目录由应用仓库的 CI 推送。
    #[tool(meta = kind::read())]
    async fn releases_tool_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(TOOL_CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    // ── 渠道 ──

    /// 发布渠道列表，或某个渠道的详情与成员。
    #[tool(meta = kind::read())]
    async fn releases_channels(&self, Parameters(p): Parameters<ChannelsParams>) -> ToolResult {
        let Some(cid) = p.channel_id.filter(|id| *id != 0) else {
            return Ok(Reply(CHANNELS.at(path! {"appkey" => p.app}).await?));
        };
        let mut result = Map::new();
        result.insert("channel".into(), CHANNEL.at(path! {"appkey" => p.app, "cid" => cid}).await?);
        if p.members {
            let members = CHANNEL_USERS
                .at(path! {"appkey" => p.app, "cid" => cid})
                .query(q! {"page" => p.page, "limit" => p.limit})
                .await?;
            result.insert("members".into(), members);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 新建或修改发布渠道。
    #[tool(meta = kind::write())]
    async fn releases_save_channel(&self, Parameters(p): Parameters<SaveChannelParams>) -> ToolResult {
        let payload = body! {
            "name" => p.name, "code" => p.code, "description" => p.description, "level" => or_none(&p.level),
            "platforms" => p.platforms, "priority" => p.priority, "rollout_pct" => p.rollout_pct,
            "min_version_code" => p.min_version_code, "max_version_code" => p.max_version_code,
            "self_join" => p.self_join, "is_default" => p.is_default, "status" => p.status,
            "color" => or_none(&p.color), "rules" => p.rules,
        };
        if let Some(cid) = p.channel_id {
            return Ok(Reply(CHANNEL_UPDATE.at(path! {"appkey" => p.app, "cid" => cid}).body(payload).await?));
        }
        Ok(Reply(CHANNEL_CREATE.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 把用户加入或移出发布渠道。
    #[tool(meta = kind::write())]
    async fn releases_channel_members(&self, Parameters(p): Parameters<ChannelMembersParams>) -> ToolResult {
        let route = if p.action == "add" { CHANNEL_USERS_ADD } else { CHANNEL_USERS_REMOVE };
        Ok(Reply(
            route.at(path! {"appkey" => p.app, "cid" => p.channel_id}).body(json!({"user_ids": p.user_ids})).await?,
        ))
    }

    /// 删除发布渠道（挂在上面的发布回到默认可见范围，先确认）。
    #[tool(meta = kind::destructive())]
    async fn releases_delete_channel(&self, Parameters(p): Parameters<DeleteChannelParams>) -> ToolResult {
        Ok(Reply(CHANNEL_DELETE.at(path! {"appkey" => p.app, "cid" => p.channel_id}).await?))
    }

    // ── 旧版本记录（旧控制台与 /api/user/check-version 的形状） ──

    /// 旧版本记录：列表、详情或分布统计（新功能优先用 releases_*）。
    #[tool(meta = kind::read())]
    async fn releases_versions(&self, Parameters(p): Parameters<VersionsParams>) -> ToolResult {
        if p.stats {
            return Ok(Reply(VERSION_STATS.at(path! {"appkey" => p.app}).await?));
        }
        if let Some(vid) = p.version_id.filter(|id| *id != 0) {
            return Ok(Reply(VERSION.at(path! {"appkey" => p.app, "vid" => vid}).await?));
        }
        Ok(Reply(
            VERSIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "status" => p.status, "platform" => p.platform, "channel_id" => p.channel_id,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 新建或修改旧版本记录。
    #[tool(meta = kind::write())]
    async fn releases_save_version(&self, Parameters(p): Parameters<SaveVersionParams>) -> ToolResult {
        let payload = body! {
            "appid" => app_id_of(&p.app).await?,
            "version" => p.version, "version_code" => p.version_code, "platform" => p.platform,
            "download_url" => or_none(&p.download_url), "release_notes" => or_none(&p.release_notes),
            "description" => or_none(&p.description), "force_update" => p.force_update,
            "update_type" => or_none(&p.update_type), "channel_id" => p.channel_id,
            "min_os_version" => or_none(&p.min_os_version), "file_size" => p.file_size,
            "file_hash" => or_none(&p.file_hash),
        };
        if let Some(vid) = p.version_id {
            return Ok(Reply(VERSION_UPDATE.at(path! {"appkey" => p.app, "vid" => vid}).body(payload).await?));
        }
        Ok(Reply(VERSION_CREATE.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 发布、撤回或删除旧版本记录。
    #[tool(meta = kind::destructive())]
    async fn releases_version_control(&self, Parameters(p): Parameters<VersionControlParams>) -> ToolResult {
        let route = match p.action.as_str() {
            "publish" => VERSION_PUBLISH,
            "revoke" => VERSION_REVOKE,
            "delete" => VERSION_DELETE,
            other => fail!("未知的动作：{other}"),
        };
        Ok(Reply(route.at(path! {"appkey" => p.app, "vid" => p.version_id}).await?))
    }
}
