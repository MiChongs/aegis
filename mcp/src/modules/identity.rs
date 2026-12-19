//! 用户主档（跨应用统一身份，仅超级管理员）：身份、应用映射与同步、标签、分群、黑白名单、合并、申诉、注销，以及用户设置的初始化与体检。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reason, Reply, ToolResult, UserId, app_id_of, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    IDENTITIES = GET "/api/admin/system/user-master/identities";
    IDENTITY = GET "/api/admin/system/user-master/identities/:id";
    IDENTITY_CREATE = POST "/api/admin/system/user-master/identities";
    IDENTITY_STATUS = PUT "/api/admin/system/user-master/identities/:id/status";
    IDENTITY_LIFECYCLE = PUT "/api/admin/system/user-master/identities/:id/lifecycle";
    IDENTITY_RISK = PUT "/api/admin/system/user-master/identities/:id/risk";
    IDENTITY_MAPPINGS = GET "/api/admin/system/user-master/identities/:id/mappings";
    IDENTITY_TAGS = GET "/api/admin/system/user-master/identities/:id/tags";
    MAPPING_CREATE = POST "/api/admin/system/user-master/mappings";
    MAPPING_DELETE = DELETE "/api/admin/system/user-master/mappings/:id";
    SYNC = POST "/api/admin/system/user-master/sync";
    SYNC_BATCH = POST "/api/admin/system/user-master/sync/batch";
    TAGS = GET "/api/admin/system/user-master/tags";
    TAG_CREATE = POST "/api/admin/system/user-master/tags";
    TAG_DELETE = DELETE "/api/admin/system/user-master/tags/:id";
    TAG_ASSIGN = POST "/api/admin/system/user-master/tags/assign";
    TAG_REMOVE = POST "/api/admin/system/user-master/tags/remove";
    SEGMENTS = GET "/api/admin/system/user-master/segments";
    SEGMENT_CREATE = POST "/api/admin/system/user-master/segments";
    SEGMENT_UPDATE = PUT "/api/admin/system/user-master/segments/:id";
    SEGMENT_DELETE = DELETE "/api/admin/system/user-master/segments/:id";
    SEGMENT_MEMBERS = GET "/api/admin/system/user-master/segments/:id/members";
    SEGMENT_MEMBER_ADD = POST "/api/admin/system/user-master/segments/:id/members";
    SEGMENT_MEMBER_REMOVE = DELETE "/api/admin/system/user-master/segments/:id/members/:identityId";
    LISTS = GET "/api/admin/system/user-master/lists";
    LIST_CREATE = POST "/api/admin/system/user-master/lists";
    LIST_DELETE = DELETE "/api/admin/system/user-master/lists/:id";
    LIST_CHECK = POST "/api/admin/system/user-master/lists/check";
    MERGES = GET "/api/admin/system/user-master/merges";
    MERGE = POST "/api/admin/system/user-master/merges";
    APPEALS = GET "/api/admin/system/user-master/appeals";
    APPEAL_CREATE = POST "/api/admin/system/user-master/appeals";
    APPEAL_REVIEW = PUT "/api/admin/system/user-master/appeals/:id";
    DEACTIVATIONS = GET "/api/admin/system/user-master/deactivations";
    DEACTIVATION_CREATE = POST "/api/admin/system/user-master/deactivations";
    DEACTIVATION_CANCEL = POST "/api/admin/system/user-master/deactivations/:id/cancel";

    SETTINGS_USER = GET "/api/admin/user-settings/user";
    SETTINGS_STATS = GET "/api/admin/user-settings/stats";
    SETTINGS_INTEGRITY = GET "/api/admin/user-settings/check-integrity";
    SETTINGS_INIT_USER = POST "/api/admin/user-settings/initialize-user";
    SETTINGS_BATCH_INIT = POST "/api/admin/user-settings/batch-initialize";
    SETTINGS_CLEANUP = DELETE "/api/admin/user-settings/cleanup";
}

// ── 身份 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SearchParams {
    /// 姓名、邮箱、手机号
    #[serde(default)]
    pub keyword: String,
    /// active / disabled 等
    #[serde(default)]
    pub status: String,
    /// 生命周期，如 registered / active / dormant / churned
    #[serde(default)]
    pub lifecycle_state: String,
    /// 风险等级，如 normal / low / medium / high
    #[serde(default)]
    pub risk_level: String,
    /// 只看带这个标签的身份（标签 ID）
    #[serde(default)]
    pub tag_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

fn default_include() -> Vec<String> {
    vec!["mappings".into(), "tags".into()]
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    /// 全局身份 ID
    #[schemars(range(min = 1))]
    pub identity_id: i64,
    /// 附带应用账号映射与标签
    #[serde(default = "default_include")]
    #[schemars(extend("items" = {"type": "string", "enum": ["mappings", "tags"]}))]
    pub include: Vec<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateParams {
    /// 显示名称
    #[serde(default)]
    pub display_name: String,
    /// 邮箱
    #[serde(default)]
    pub email: String,
    /// 手机号
    #[serde(default)]
    pub phone: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    /// 全局身份 ID
    #[schemars(range(min = 1))]
    pub identity_id: i64,
    /// 身份状态，如 active / disabled
    #[serde(default)]
    pub status: Option<String>,
    /// 生命周期状态
    #[serde(default)]
    pub lifecycle_state: Option<String>,
    /// 风险等级
    #[serde(default)]
    pub risk_level: Option<String>,
    /// 风险分（与 risk_level 一起提交）
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub risk_score: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct LinkAccountParams {
    /// 全局身份 ID
    #[schemars(range(min = 1))]
    pub identity_id: i64,
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnlinkAccountParams {
    /// 映射 ID（identity_get 的 mappings 里）
    #[schemars(range(min = 1))]
    pub mapping_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SyncParams {
    pub app: AppRef,
    /// 只同步这个用户；不填则整个应用批量同步
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MergeParams {
    /// 保留的身份
    #[schemars(range(min = 1))]
    pub primary_id: i64,
    /// 被并入后消失的身份
    #[schemars(range(min = 1))]
    pub merged_id: i64,
}

// ── 标签与分群 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ManageTagParams {
    /// create 新建 / delete 删除标签 / assign 打标 / remove 摘标
    #[schemars(extend("enum" = ["create", "delete", "assign", "remove"]))]
    pub action: String,
    /// 新建时的标签名
    #[serde(default)]
    pub name: String,
    /// 新建时的标签颜色
    #[serde(default)]
    pub color: String,
    /// 新建时的标签说明
    #[serde(default)]
    pub description: String,
    /// 标签 ID（删除、打标、摘标时必填）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub tag_id: Option<i64>,
    /// 打标 / 摘标的身份
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub identity_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SegmentsParams {
    /// 给 ID 时列该分群成员
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub segment_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

fn default_segment_type() -> String {
    "static".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSegmentParams {
    /// 分群名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// 给 ID 即修改，不给即新建
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub segment_id: Option<i64>,
    /// 分群说明
    #[serde(default)]
    pub description: String,
    /// static 手工成员 / dynamic 按规则（仅新建时）
    #[serde(default = "default_segment_type")]
    #[schemars(extend("enum" = ["static", "dynamic"]))]
    pub segment_type: String,
    /// 动态分群规则
    #[serde(default)]
    pub rules: Option<Map<String, Value>>,
}

fn default_member_action() -> String {
    "add".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SegmentMemberParams {
    /// 分群 ID
    #[schemars(range(min = 1))]
    pub segment_id: i64,
    /// 全局身份 ID
    #[schemars(range(min = 1))]
    pub identity_id: i64,
    /// 加入 / 移出
    #[serde(default = "default_member_action")]
    #[schemars(extend("enum" = ["add", "remove"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteSegmentParams {
    /// 分群 ID
    #[schemars(range(min = 1))]
    pub segment_id: i64,
}

// ── 黑白名单 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListsParams {
    /// 名单类型
    #[serde(default)]
    #[schemars(extend("enum" = ["", "blacklist", "whitelist"]))]
    pub list_type: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddListEntryParams {
    /// 名单类型
    #[schemars(extend("enum" = ["blacklist", "whitelist"]))]
    pub list_type: String,
    pub reason: Reason,
    /// 按身份加入（全局身份 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub identity_id: Option<i64>,
    /// 按邮箱加入
    #[serde(default)]
    pub email: String,
    /// 按手机号加入
    #[serde(default)]
    pub phone: String,
    /// 按 IP 加入
    #[serde(default)]
    pub ip: String,
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RemoveListEntryParams {
    /// 名单条目 ID
    #[schemars(range(min = 1))]
    pub entry_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CheckListParams {
    /// 要检查的邮箱
    #[serde(default)]
    pub email: String,
    /// 要检查的手机号
    #[serde(default)]
    pub phone: String,
    /// 要检查的 IP
    #[serde(default)]
    pub ip: String,
}

// ── 申诉与注销 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppealsParams {
    /// 申诉状态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pending", "approved", "rejected", "cancelled"]))]
    pub status: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppealParams {
    /// create 代用户提交 / approved 通过 / rejected 驳回
    #[schemars(extend("enum" = ["create", "approved", "rejected"]))]
    pub action: String,
    /// 审核时的申诉 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub appeal_id: Option<i64>,
    /// 提交时的身份
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub identity_id: Option<i64>,
    /// 申诉类型（提交时必填）
    #[serde(default)]
    pub appeal_type: String,
    /// 申诉理由（提交时必填）
    #[serde(default)]
    pub reason: String,
    /// 申诉证据
    #[serde(default)]
    pub evidence: String,
    /// 审核意见
    #[serde(default)]
    pub comment: String,
}

fn default_cooling_days() -> i64 {
    7
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeactivateParams {
    /// 全局身份 ID
    #[schemars(range(min = 1))]
    pub identity_id: i64,
    pub reason: Reason,
    /// 冷静期天数，0 为立即
    #[serde(default = "default_cooling_days")]
    #[schemars(range(min = 0, max = 180))]
    pub cooling_days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CancelDeactivationParams {
    /// 注销请求 ID
    #[schemars(range(min = 1))]
    pub deactivation_id: i64,
}

// ── 用户设置 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserSettingsParams {
    pub app: AppRef,
    /// 给出时看这个用户的全部设置；不给则看应用的设置统计
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 改为做一次完整性体检（只检查不修复；修复用 identity_initialize_settings(repair=true)）
    #[serde(default)]
    pub check_integrity: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InitializeSettingsParams {
    pub app: AppRef,
    /// 只初始化这个用户；不填则整个应用批量初始化
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 只初始化这些分类
    #[serde(default)]
    pub categories: Option<Vec<String>>,
    /// 批量初始化每批人数
    #[serde(default)]
    #[schemars(range(min = 1, max = 5000))]
    pub batch_size: Option<i64>,
    /// 改为执行完整性体检并自动修复缺失的默认设置
    #[serde(default)]
    pub repair: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CleanupSettingsParams {
    pub app: AppRef,
    /// 只统计不删除
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub dry_run: bool,
}

#[tool_router(router = identity_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 身份 ──

    /// 检索全局身份（一个自然人在各应用里的账号归到同一身份下）。
    #[tool(meta = kind::read())]
    async fn identity_search(&self, Parameters(p): Parameters<SearchParams>) -> ToolResult {
        Ok(Reply(
            IDENTITIES
                .call()
                .query(q! {
                    "keyword" => p.keyword, "status" => p.status, "lifecycleState" => p.lifecycle_state,
                    "riskLevel" => p.risk_level, "tagId" => p.tag_id, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一个全局身份的详情，可附带它在各应用的账号映射与标签。
    #[tool(meta = kind::read())]
    async fn identity_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("identity".into(), IDENTITY.at(path! {"id" => p.identity_id}).await?);
        if p.include.iter().any(|item| item == "mappings") {
            result.insert("mappings".into(), IDENTITY_MAPPINGS.at(path! {"id" => p.identity_id}).await?);
        }
        if p.include.iter().any(|item| item == "tags") {
            result.insert("tags".into(), IDENTITY_TAGS.at(path! {"id" => p.identity_id}).await?);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 手工建一个全局身份（通常由同步自动生成）。
    #[tool(meta = kind::write())]
    async fn identity_create(&self, Parameters(p): Parameters<CreateParams>) -> ToolResult {
        if p.display_name.is_empty() && p.email.is_empty() && p.phone.is_empty() {
            fail!("至少给出名称、邮箱、手机号之一");
        }
        Ok(Reply(
            IDENTITY_CREATE
                .call()
                .body(body! {"displayName" => p.display_name, "email" => p.email, "phone" => p.phone})
                .await?,
        ))
    }

    /// 修改身份的状态、生命周期或风险等级（只传要改的）。
    #[tool(meta = kind::write())]
    async fn identity_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        if p.status.is_none() && p.lifecycle_state.is_none() && p.risk_level.is_none() {
            fail!("需要 status、lifecycle_state、risk_level 之一");
        }
        let mut result = Map::new();
        if let Some(status) = &p.status {
            let value = IDENTITY_STATUS.at(path! {"id" => p.identity_id}).body(json!({"status": status})).await?;
            result.insert("status".into(), value);
        }
        if let Some(state) = &p.lifecycle_state {
            let value = IDENTITY_LIFECYCLE.at(path! {"id" => p.identity_id}).body(json!({"state": state})).await?;
            result.insert("lifecycle".into(), value);
        }
        if let Some(level) = &p.risk_level {
            let value = IDENTITY_RISK
                .at(path! {"id" => p.identity_id})
                .body(body! {"level" => level, "score" => p.risk_score})
                .await?;
            result.insert("risk".into(), value);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 把某个应用的用户账号挂到全局身份下。
    #[tool(meta = kind::write())]
    async fn identity_link_account(&self, Parameters(p): Parameters<LinkAccountParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(
            MAPPING_CREATE
                .call()
                .body(json!({"identityId": p.identity_id, "appId": app_id, "userId": p.user_id}))
                .await?,
        ))
    }

    /// 解除一条应用账号与全局身份的映射。
    #[tool(meta = kind::destructive())]
    async fn identity_unlink_account(&self, Parameters(p): Parameters<UnlinkAccountParams>) -> ToolResult {
        Ok(Reply(MAPPING_DELETE.at(path! {"id" => p.mapping_id}).await?))
    }

    /// 把应用用户同步进用户主档（建身份或更新映射）。整应用同步是后台批量任务。
    #[tool(meta = kind::write_idempotent())]
    async fn identity_sync(&self, Parameters(p): Parameters<SyncParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        if let Some(user_id) = p.user_id {
            return Ok(Reply(SYNC.call().body(json!({"appId": app_id, "userId": user_id})).await?));
        }
        Ok(Reply(SYNC_BATCH.call().body(json!({"appId": app_id})).await?))
    }

    /// 合并两个全局身份（被并入的身份的映射、标签转到保留身份，不可撤销）。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn identity_merge(&self, Parameters(p): Parameters<MergeParams>) -> ToolResult {
        if p.primary_id == p.merged_id {
            fail!("不能把身份合并到自己");
        }
        Ok(Reply(MERGE.call().body(json!({"primaryId": p.primary_id, "mergedId": p.merged_id})).await?))
    }

    /// 身份合并历史。
    #[tool(meta = kind::read())]
    async fn identity_merges(&self) -> ToolResult {
        Ok(Reply(MERGES.call().await?))
    }

    // ── 标签与分群 ──

    /// 全部身份标签。
    #[tool(meta = kind::read())]
    async fn identity_tags(&self) -> ToolResult {
        Ok(Reply(TAGS.call().await?))
    }

    /// 管理身份标签：新建、删除，给身份打标或摘标。
    #[tool(meta = kind::write())]
    async fn identity_manage_tag(&self, Parameters(p): Parameters<ManageTagParams>) -> ToolResult {
        if p.action == "create" {
            if p.name.is_empty() {
                fail!("新建标签需要 name");
            }
            return Ok(Reply(
                TAG_CREATE
                    .call()
                    .body(body! {"name" => p.name, "color" => p.color, "description" => p.description})
                    .await?,
            ));
        }
        let Some(tag_id) = p.tag_id else {
            fail!("需要 tag_id");
        };
        if p.action == "delete" {
            return Ok(Reply(TAG_DELETE.at(path! {"id" => tag_id}).await?));
        }
        let Some(identity_id) = p.identity_id else {
            fail!("打标 / 摘标需要 identity_id");
        };
        let route = if p.action == "assign" { TAG_ASSIGN } else { TAG_REMOVE };
        Ok(Reply(route.call().body(json!({"identityId": identity_id, "tagId": tag_id})).await?))
    }

    /// 分群列表，或某个分群的成员。
    #[tool(meta = kind::read())]
    async fn identity_segments(&self, Parameters(p): Parameters<SegmentsParams>) -> ToolResult {
        if let Some(segment_id) = p.segment_id {
            return Ok(Reply(
                SEGMENT_MEMBERS.at(path! {"id" => segment_id}).query(q! {"page" => p.page, "limit" => p.limit}).await?,
            ));
        }
        Ok(Reply(SEGMENTS.call().await?))
    }

    /// 新建或修改分群。
    #[tool(meta = kind::write())]
    async fn identity_save_segment(&self, Parameters(p): Parameters<SaveSegmentParams>) -> ToolResult {
        if let Some(segment_id) = p.segment_id {
            return Ok(Reply(
                SEGMENT_UPDATE
                    .at(path! {"id" => segment_id})
                    .body(body! {"name" => p.name, "description" => p.description, "rules" => p.rules})
                    .await?,
            ));
        }
        Ok(Reply(
            SEGMENT_CREATE
                .call()
                .body(body! {
                    "name" => p.name, "description" => p.description, "segmentType" => p.segment_type, "rules" => p.rules,
                })
                .await?,
        ))
    }

    /// 把身份加入或移出静态分群。
    #[tool(meta = kind::write())]
    async fn identity_segment_member(&self, Parameters(p): Parameters<SegmentMemberParams>) -> ToolResult {
        if p.action == "add" {
            return Ok(Reply(
                SEGMENT_MEMBER_ADD.at(path! {"id" => p.segment_id}).body(json!({"identityId": p.identity_id})).await?,
            ));
        }
        Ok(Reply(SEGMENT_MEMBER_REMOVE.at(path! {"id" => p.segment_id, "identityId" => p.identity_id}).await?))
    }

    /// 删除分群。
    #[tool(meta = kind::destructive())]
    async fn identity_delete_segment(&self, Parameters(p): Parameters<DeleteSegmentParams>) -> ToolResult {
        Ok(Reply(SEGMENT_DELETE.at(path! {"id" => p.segment_id}).await?))
    }

    // ── 黑白名单 ──

    /// 主档黑白名单条目。
    #[tool(meta = kind::read())]
    async fn identity_lists(&self, Parameters(p): Parameters<ListsParams>) -> ToolResult {
        Ok(Reply(LISTS.call().query(q! {"listType" => p.list_type, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 加入黑名单或白名单（按身份、邮箱、手机号或 IP 之一）。
    #[tool(meta = kind::write())]
    async fn identity_add_list_entry(&self, Parameters(p): Parameters<AddListEntryParams>) -> ToolResult {
        if p.identity_id.is_none() && p.email.is_empty() && p.phone.is_empty() && p.ip.is_empty() {
            fail!("需要 identity_id、email、phone、ip 之一");
        }
        Ok(Reply(
            LIST_CREATE
                .call()
                .body(body! {
                    "listType" => p.list_type, "reason" => p.reason, "identityId" => p.identity_id,
                    "email" => non_empty(&p.email), "phone" => non_empty(&p.phone), "ip" => non_empty(&p.ip),
                    "expiresAt" => non_empty(&p.expires_at),
                })
                .await?,
        ))
    }

    /// 移除一条黑白名单条目。
    #[tool(meta = kind::destructive())]
    async fn identity_remove_list_entry(&self, Parameters(p): Parameters<RemoveListEntryParams>) -> ToolResult {
        Ok(Reply(LIST_DELETE.at(path! {"id" => p.entry_id}).await?))
    }

    /// 检查邮箱、手机号或 IP 是否命中黑名单。
    #[tool(meta = kind::write_idempotent())]
    async fn identity_check_list(&self, Parameters(p): Parameters<CheckListParams>) -> ToolResult {
        if p.email.is_empty() && p.phone.is_empty() && p.ip.is_empty() {
            fail!("需要 email、phone、ip 之一");
        }
        Ok(Reply(
            LIST_CHECK
                .call()
                .body(body! {"email" => non_empty(&p.email), "phone" => non_empty(&p.phone), "ip" => non_empty(&p.ip)})
                .await?,
        ))
    }

    // ── 申诉与注销 ──

    /// 身份申诉列表。
    #[tool(meta = kind::read())]
    async fn identity_appeals(&self, Parameters(p): Parameters<AppealsParams>) -> ToolResult {
        Ok(Reply(APPEALS.call().query(q! {"status" => p.status, "page" => p.page, "limit" => p.limit}).await?))
    }

    /// 提交或审核身份申诉。
    #[tool(meta = kind::write())]
    async fn identity_appeal(&self, Parameters(p): Parameters<AppealParams>) -> ToolResult {
        if p.action == "create" {
            let Some(identity_id) = p.identity_id.filter(|_| !p.appeal_type.is_empty() && !p.reason.is_empty()) else {
                fail!("提交申诉需要 identity_id、appeal_type、reason");
            };
            return Ok(Reply(
                APPEAL_CREATE
                    .call()
                    .body(body! {
                        "identityId" => identity_id, "appealType" => p.appeal_type, "reason" => p.reason,
                        "evidence" => non_empty(&p.evidence),
                    })
                    .await?,
            ));
        }
        let Some(appeal_id) = p.appeal_id else {
            fail!("审核需要 appeal_id");
        };
        Ok(Reply(
            APPEAL_REVIEW
                .at(path! {"id" => appeal_id})
                .body(body! {"action" => p.action, "comment" => p.comment})
                .await?,
        ))
    }

    /// 待执行的身份注销请求。
    #[tool(meta = kind::read())]
    async fn identity_deactivations(&self) -> ToolResult {
        Ok(Reply(DEACTIVATIONS.call().await?))
    }

    /// 发起身份注销（冷静期满后执行，期间可撤销）。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn identity_deactivate(&self, Parameters(p): Parameters<DeactivateParams>) -> ToolResult {
        Ok(Reply(
            DEACTIVATION_CREATE
                .call()
                .body(json!({"identityId": p.identity_id, "reason": p.reason, "coolingDays": p.cooling_days}))
                .await?,
        ))
    }

    /// 撤销一个尚未执行的身份注销。
    #[tool(meta = kind::write())]
    async fn identity_cancel_deactivation(&self, Parameters(p): Parameters<CancelDeactivationParams>) -> ToolResult {
        Ok(Reply(DEACTIVATION_CANCEL.at(path! {"id" => p.deactivation_id}).await?))
    }

    // ── 用户设置 ──

    /// 用户个人设置：查某个用户的设置、应用级统计，或做完整性体检。
    #[tool(meta = kind::read())]
    async fn identity_user_settings(&self, Parameters(p): Parameters<UserSettingsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        if p.check_integrity {
            return Ok(Reply(SETTINGS_INTEGRITY.call().query(q! {"appid" => app_id}).await?));
        }
        if let Some(user_id) = p.user_id {
            return Ok(Reply(SETTINGS_USER.call().query(q! {"appid" => app_id, "userId" => user_id}).await?));
        }
        Ok(Reply(SETTINGS_STATS.call().query(q! {"appid" => app_id}).await?))
    }

    /// 为用户补齐默认个人设置（已有的不覆盖），或体检并自动修复。
    #[tool(meta = kind::write_idempotent())]
    async fn identity_initialize_settings(&self, Parameters(p): Parameters<InitializeSettingsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        if p.repair {
            return Ok(Reply(SETTINGS_INTEGRITY.call().query(q! {"appid" => app_id, "autoRepair" => "true"}).await?));
        }
        if let Some(user_id) = p.user_id {
            return Ok(Reply(
                SETTINGS_INIT_USER
                    .call()
                    .body(body! {"appid" => app_id, "userId" => user_id, "categories" => p.categories})
                    .await?,
            ));
        }
        Ok(Reply(
            SETTINGS_BATCH_INIT
                .call()
                .body(body! {"appid" => app_id, "categories" => p.categories, "batchSize" => p.batch_size})
                .await?,
        ))
    }

    /// 清理应用里孤立 / 无效的用户设置。默认只演练，确认后再 dry_run=false。
    #[tool(meta = kind::destructive())]
    async fn identity_cleanup_settings(&self, Parameters(p): Parameters<CleanupSettingsParams>) -> ToolResult {
        let app_id = app_id_of(&p.app).await?;
        Ok(Reply(SETTINGS_CLEANUP.call().body(json!({"AppID": app_id, "DryRun": p.dry_run})).await?))
    }
}
