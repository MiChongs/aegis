//! 发布中心：版本发布（灰度、定向、暂停 / 恢复 / 撤回、更新说明预览、命中模拟）、发布渠道与成员、旧版本记录。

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

fn default_update_type() -> String {
    "optional".into()
}

fn default_visibility() -> String {
    "public".into()
}

fn default_rollout() -> i64 {
    100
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
    /// 同时取下载 / 检查更新 / 升级统计
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub stats: bool,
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
    /// optional 可选 / recommended 推荐 / force 强制
    #[serde(default = "default_update_type")]
    #[schemars(extend("enum" = ["optional", "recommended", "force"]))]
    pub update_type: String,
    /// public 所有人 / signed_in 仅登录用户 / testers 仅内测名单
    #[serde(default = "default_visibility")]
    #[schemars(extend("enum" = ["public", "signed_in", "testers"]))]
    pub visibility: String,
    /// 挂到某个渠道（只有渠道成员能收到）
    #[serde(default)]
    pub channel_id: Option<i64>,
    /// 灰度比例
    #[serde(default = "default_rollout")]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: i64,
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
    /// 定向条件：regions / locales / deviceModels / abis / minOsVersion / maxOsVersion / minSourceVersionCode / maxSourceVersionCode / excludeUserIds / excludeDeviceIds / testerUserIds / testerDeviceIds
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
    /// publish 发布（可定时）/ pause 暂停 / resume 恢复 / revoke 撤回 / rollout 调整灰度 / delete 删除草稿
    #[schemars(extend("enum" = ["publish", "pause", "resume", "revoke", "rollout", "delete"]))]
    pub action: String,
    /// 定时发布时间，留空立即发布
    #[serde(default)]
    pub publish_at: IsoTime,
    /// action=rollout 时的新灰度比例
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: Option<i64>,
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
    /// 系统版本
    #[serde(default)]
    pub os_version: Option<i64>,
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
    /// 适用平台列表
    #[serde(default)]
    pub platforms: Option<Vec<String>>,
    /// 优先级
    #[serde(default)]
    pub priority: Option<i64>,
    /// 渠道灰度比例
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub rollout_pct: Option<i64>,
    /// 最低版本代码
    #[serde(default)]
    pub min_version_code: Option<i64>,
    /// 最高版本代码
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
    /// 自动入组规则：[{field, op, value}]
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
    /// mode=server：这个存储经服务器上传，按返回的 server_upload 用 multipart 提交文件，响应就是安装包信息，不用再确认。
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
                "keyword" => p.keyword, "page" => p.page, "limit" => p.limit,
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
            result.insert("stats".into(), RELEASE_STATS.at(path! {"appkey" => p.app, "rid" => p.release_id}).await?);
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
            "rolloutPct" => p.rollout_pct, "minSupportedCode" => p.min_supported_code,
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
        let value = match p.action.as_str() {
            "publish" => RELEASE_PUBLISH.at(at).body(body! {"publishAt" => or_none(&p.publish_at)}).await?,
            "pause" => RELEASE_PAUSE.at(at).await?,
            "resume" => RELEASE_RESUME.at(at).await?,
            "revoke" => RELEASE_REVOKE.at(at).await?,
            "rollout" => {
                let Some(rollout_pct) = p.rollout_pct else {
                    fail!("调整灰度需要 rollout_pct");
                };
                RELEASE_ROLLOUT.at(at).body(json!({"rolloutPct": rollout_pct})).await?
            }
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
                    "abis" => p.abis,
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
