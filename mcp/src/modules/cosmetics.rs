//! 个性装扮：头像框、资料卡背景、昵称样式、勋章、号码铭牌、会员铭牌的目录、设置、设计稿草稿与发布、版本回退、素材库、用户的发放 / 收回 / 摘下、持有记录与统计。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolResult, UserId, kind};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/cosmetics/catalog";
    SETTINGS = GET "/api/admin/apps/:appkey/cosmetics/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/cosmetics/settings";
    ASSETS = GET "/api/admin/apps/:appkey/cosmetics/assets";
    ASSET_DELETE = DELETE "/api/admin/apps/:appkey/cosmetics/assets/:assetId";
    ITEMS = GET "/api/admin/apps/:appkey/cosmetics/items";
    ITEM = GET "/api/admin/apps/:appkey/cosmetics/items/:itemId";
    ITEM_CREATE = POST "/api/admin/apps/:appkey/cosmetics/items";
    ITEM_UPDATE = PUT "/api/admin/apps/:appkey/cosmetics/items/:itemId";
    ITEM_DELETE = DELETE "/api/admin/apps/:appkey/cosmetics/items/:itemId";
    ITEM_DRAFT = PUT "/api/admin/apps/:appkey/cosmetics/items/:itemId/draft";
    ITEM_PUBLISH = POST "/api/admin/apps/:appkey/cosmetics/items/:itemId/publish";
    ITEM_STATUS = PUT "/api/admin/apps/:appkey/cosmetics/items/:itemId/status";
    ITEM_DUPLICATE = POST "/api/admin/apps/:appkey/cosmetics/items/:itemId/duplicate";
    ITEM_ORDER = PUT "/api/admin/apps/:appkey/cosmetics/item-order";
    REVISIONS = GET "/api/admin/apps/:appkey/cosmetics/items/:itemId/revisions";
    RESTORE = POST "/api/admin/apps/:appkey/cosmetics/items/:itemId/revisions/:revision/restore";
    OWNERSHIPS = GET "/api/admin/apps/:appkey/cosmetics/ownerships";
    STATS = GET "/api/admin/apps/:appkey/cosmetics/stats";
    USER = GET "/api/admin/apps/:appkey/cosmetics/users/:userId";
    GRANT = POST "/api/admin/apps/:appkey/cosmetics/users/:userId/grant";
    REVOKE = POST "/api/admin/apps/:appkey/cosmetics/users/:userId/ownerships/:ownershipId/revoke";
    UNEQUIP = POST "/api/admin/apps/:appkey/cosmetics/users/:userId/unequip";
}

fn default_badge_slots() -> i64 {
    3
}

fn default_rarity() -> String {
    "common".into()
}

fn default_unlock_mode() -> String {
    "grant".into()
}

fn default_asset_limit() -> Limit {
    Limit(60)
}

fn default_position() -> i64 {
    -1
}

/// 给了新值用新值，否则沿用现值（现值缺失时为 None）。
fn pick<T: serde::Serialize>(new: Option<T>, current: &Map<String, Value>, key: &str) -> Option<Value> {
    match new {
        Some(value) => Some(json!(value)),
        None => current.get(key).cloned(),
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSettingsParams {
    pub app: AppRef,
    /// 是否开启个性装扮（关闭后用户端入口隐藏、身上的装扮不再显示，持有记录保留）
    pub enabled: bool,
    /// 最多同时佩戴几枚勋章；调少后超出的那几位会被摘下
    #[serde(default = "default_badge_slots")]
    #[schemars(range(min = 1, max = 5))]
    pub badge_slots: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ItemsParams {
    pub app: AppRef,
    /// 槽位：avatar_frame 头像框 / profile_card 资料卡背景 / name_style 昵称样式 / badge 勋章 / id_plate 号码铭牌 / vip_plate 会员铭牌
    #[serde(default)]
    #[schemars(extend("enum" = ["avatar_frame", "profile_card", "name_style", "badge", "id_plate", "vip_plate", null]))]
    pub slot: Option<String>,
    /// 状态：draft 草稿 / active 上架 / archived 下架
    #[serde(default)]
    #[schemars(extend("enum" = ["draft", "active", "archived", null]))]
    pub status: Option<String>,
    /// 稀有度：common 普通 / rare 稀有 / epic 史诗 / legendary 传说 / mythic 神话
    #[serde(default)]
    #[schemars(extend("enum" = ["common", "rare", "epic", "legendary", "mythic", null]))]
    pub rarity: Option<String>,
    /// 按名称、编码、系列搜索
    #[serde(default)]
    pub keyword: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ItemParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateItemParams {
    pub app: AppRef,
    /// 槽位：avatar_frame 头像框 / profile_card 资料卡背景 / name_style 昵称样式 / badge 勋章 / id_plate 号码铭牌 / vip_plate 会员铭牌
    #[schemars(extend("enum" = ["avatar_frame", "profile_card", "name_style", "badge", "id_plate", "vip_plate"]))]
    pub slot: String,
    /// 编码：小写字母、数字、下划线、短横线与点，应用内唯一
    #[schemars(length(min = 1, max = 48))]
    pub code: String,
    /// 名称
    #[schemars(length(min = 1, max = 32))]
    pub name: String,
    /// 稀有度：common 普通 / rare 稀有 / epic 史诗 / legendary 传说 / mythic 神话
    #[serde(default = "default_rarity")]
    #[schemars(extend("enum" = ["common", "rare", "epic", "legendary", "mythic"]))]
    pub rarity: String,
    /// 简介
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 系列名
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub series: Option<String>,
    /// 获取方式：grant 只能发放获得 / free 免费 / vip 会员专属 / level 等级解锁 / feature 持有功能
    #[serde(default = "default_unlock_mode")]
    #[schemars(extend("enum" = ["grant", "free", "vip", "level", "feature"]))]
    pub unlock_mode: String,
    /// vip 模式限定的会员档位 ID
    #[serde(default)]
    pub tier_ids: Option<Vec<i64>>,
    /// level 模式的最低等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 10000))]
    pub min_level: Option<i64>,
    /// feature 模式需要的功能标识
    #[serde(default)]
    pub feature: Option<String>,
    /// 给用户看的获取说明
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub hint: Option<String>,
    /// 不在装扮中心列出（活动限定、补偿专用；仍可发放、持有者仍可佩戴）
    #[serde(default)]
    pub hidden: bool,
    /// 套用的模板键（cosmetics_catalog 的 templates，槽位须一致）
    #[serde(default)]
    pub template: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateItemParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 名称
    #[serde(default)]
    #[schemars(length(min = 1, max = 32))]
    pub name: Option<String>,
    /// 编码：小写字母、数字、下划线、短横线与点，应用内唯一
    #[serde(default)]
    #[schemars(length(min = 1, max = 48))]
    pub code: Option<String>,
    /// 稀有度：common 普通 / rare 稀有 / epic 史诗 / legendary 传说 / mythic 神话
    #[serde(default)]
    #[schemars(extend("enum" = ["common", "rare", "epic", "legendary", "mythic", null]))]
    pub rarity: Option<String>,
    /// 简介
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub description: Option<String>,
    /// 系列名
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub series: Option<String>,
    /// 获取方式：grant 只能发放获得 / free 免费 / vip 会员专属 / level 等级解锁 / feature 持有功能
    #[serde(default)]
    #[schemars(extend("enum" = ["grant", "free", "vip", "level", "feature", null]))]
    pub unlock_mode: Option<String>,
    /// vip 模式限定的会员档位 ID
    #[serde(default)]
    pub tier_ids: Option<Vec<i64>>,
    /// level 模式的最低等级
    #[serde(default)]
    #[schemars(range(min = 1, max = 10000))]
    pub min_level: Option<i64>,
    /// feature 模式需要的功能标识
    #[serde(default)]
    pub feature: Option<String>,
    /// 给用户看的获取说明
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub hint: Option<String>,
    /// 不在装扮中心列出
    #[serde(default)]
    pub hidden: Option<bool>,
    /// 排序
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveDraftParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 整份设计稿（规格见 docs/cosmetics.md「设计稿」：version、canvas、avatar、duration、layers、nameStyle、assets；铭牌另有 plate（文字区域、template、可选 stretch 按字伸缩），且必须带 nameStyle）
    pub design: Map<String, Value>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PublishParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 发布说明
    #[serde(default)]
    #[schemars(length(max = 128))]
    pub note: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RestoreRevisionParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 版本号
    #[schemars(range(min = 1))]
    pub revision: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetStatusParams {
    pub app: AppRef,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// active 上架 / archived 下架 / draft 回到草稿
    #[schemars(extend("enum" = ["active", "archived", "draft"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReorderParams {
    pub app: AppRef,
    /// 按此顺序重排的装扮 ID
    #[schemars(length(min = 1))]
    pub item_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AssetsParams {
    pub app: AppRef,
    /// 素材类型：image 图片 / sprite 序列帧
    #[serde(default)]
    #[schemars(extend("enum" = ["image", "sprite", null]))]
    pub kind: Option<String>,
    /// 按名称搜索
    #[serde(default)]
    pub keyword: Option<String>,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "default_asset_limit")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteAssetParams {
    pub app: AppRef,
    /// 素材 ID
    #[schemars(range(min = 1))]
    pub asset_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OwnershipsParams {
    pub app: AppRef,
    /// 管理端用户 ID（用户主键，users_search 结果里的 id）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 装扮 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub item_id: Option<i64>,
    /// 来源：admin_grant / points_store / lottery / card_key / item_grant / invite / leaderboard / promo
    #[serde(default)]
    pub source: Option<String>,
    /// 持有状态：live 生效中 / ended 已到期 / revoked 已收回
    #[serde(default)]
    #[schemars(extend("enum" = ["live", "ended", "revoked", null]))]
    pub state: Option<String>,
    #[serde(default)]
    pub page: Page,
    #[serde(default = "crate::toolkit::limits::l50")]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GrantParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 装扮 ID（cosmetics_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 天数，0 为永久；同一件多次限时发放时顺延
    #[serde(default)]
    #[schemars(range(min = 0, max = 3650))]
    pub days: i64,
    /// 发放后顺手戴上：替换该槽位原有佩戴，勋章放第一个空位（满了不戴）；已永久持有也会戴上
    #[serde(default)]
    pub equip: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 持有记录 ID（cosmetics_user 的 ownerships）
    #[schemars(range(min = 1))]
    pub ownership_id: i64,
    /// 收回原因
    #[serde(default)]
    #[schemars(length(max = 256))]
    pub reason: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnequipParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 槽位：avatar_frame 头像框 / profile_card 资料卡背景 / name_style 昵称样式 / badge 勋章 / id_plate 号码铭牌 / vip_plate 会员铭牌
    #[schemars(extend("enum" = ["avatar_frame", "profile_card", "name_style", "badge", "id_plate", "vip_plate"]))]
    pub slot: String,
    /// 勋章位置（0 起）；-1 摘下整个槽位
    #[serde(default = "default_position")]
    #[schemars(range(min = -1, max = 4))]
    pub position: i64,
}

#[tool_router(router = cosmetics_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 目录与设置 ──

    /// 装扮的表单目录：槽位（画布预设）、稀有度、获取方式、来源、设计稿规格枚举与上界、内置模板、本应用的会员档位与功能、当前设置。新建或设计前先看它。
    #[tool(meta = kind::read())]
    async fn cosmetics_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 装扮设置：是否开启、最多同时佩戴几枚勋章。
    #[tool(meta = kind::read())]
    async fn cosmetics_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 开启 / 关闭个性装扮并设置勋章位数。可随时改回。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_save_settings(&self, Parameters(p): Parameters<SaveSettingsParams>) -> ToolResult {
        Ok(Reply(
            SETTINGS_SAVE
                .at(path! {"appkey" => p.app})
                .body(json!({"enabled": p.enabled, "badgeSlots": p.badge_slots}))
                .await?,
        ))
    }

    // ── 装扮 ──

    /// 装扮列表（不含设计稿），带持有人数与佩戴人数、是否有未发布的修改。
    #[tool(meta = kind::read())]
    async fn cosmetics_items(&self, Parameters(p): Parameters<ItemsParams>) -> ToolResult {
        Ok(Reply(
            ITEMS
                .at(path! {"appkey" => p.app})
                .query(q! {"slot" => p.slot, "status" => p.status, "rarity" => p.rarity, "keyword" => p.keyword})
                .await?,
        ))
    }

    /// 单件装扮：基本信息、已发布的设计稿 design、设计器草稿 draft（素材地址已解析）。
    #[tool(meta = kind::read())]
    async fn cosmetics_item(&self, Parameters(p): Parameters<ItemParams>) -> ToolResult {
        Ok(Reply(ITEM.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?))
    }

    /// 新建一件装扮（草稿状态，需设计并发布后才能上架）。
    #[tool(meta = kind::write())]
    async fn cosmetics_create_item(&self, Parameters(p): Parameters<CreateItemParams>) -> ToolResult {
        let unlock = body! {
            "mode" => p.unlock_mode, "tierIds" => p.tier_ids, "minLevel" => p.min_level,
            "feature" => p.feature, "hint" => p.hint,
        };
        Ok(Reply(
            ITEM_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "slot" => p.slot, "code" => p.code, "name" => p.name, "rarity" => p.rarity,
                    "description" => p.description, "series" => p.series, "hidden" => p.hidden,
                    "template" => p.template, "unlock" => unlock,
                })
                .await?,
        ))
    }

    /// 修改装扮的基本信息（没传的字段保持原值；槽位不能改）。已持有的人不受影响，获取方式变化即时生效。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_update_item(&self, Parameters(p): Parameters<UpdateItemParams>) -> ToolResult {
        let current = ITEM.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?;
        let Some(current) = current.as_object() else {
            fail!("找不到 ID 为 {} 的装扮", p.item_id);
        };
        let old_unlock = current.get("unlock").and_then(Value::as_object).cloned().unwrap_or_default();
        let touched = p.unlock_mode.is_some()
            || p.tier_ids.is_some()
            || p.min_level.is_some()
            || p.feature.is_some()
            || p.hint.is_some();
        let unlock = if touched {
            let mode = match p.unlock_mode.as_deref().filter(|mode| !mode.is_empty()) {
                Some(mode) => Some(json!(mode)),
                None => old_unlock.get("mode").cloned(),
            };
            body! {
                "mode" => mode,
                "tierIds" => pick(p.tier_ids, &old_unlock, "tierIds"),
                "minLevel" => pick(p.min_level, &old_unlock, "minLevel"),
                "feature" => pick(p.feature, &old_unlock, "feature"),
                "hint" => pick(p.hint, &old_unlock, "hint"),
            }
        } else {
            Value::Object(old_unlock)
        };
        Ok(Reply(
            ITEM_UPDATE
                .at(path! {"appkey" => p.app, "itemId" => p.item_id})
                .body(body! {
                    "code" => pick(p.code, current, "code"), "name" => pick(p.name, current, "name"),
                    "rarity" => pick(p.rarity, current, "rarity"),
                    "description" => pick(p.description, current, "description"),
                    "series" => pick(p.series, current, "series"), "unlock" => unlock,
                    "hidden" => pick(p.hidden, current, "hidden"), "sortOrder" => pick(p.sort_order, current, "sortOrder"),
                })
                .await?,
        ))
    }

    /// 保存设计器草稿（整份校验，错误信息会点名第几个图层哪个字段）。不影响已发布的版本，发布后才对用户生效。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_save_draft(&self, Parameters(p): Parameters<SaveDraftParams>) -> ToolResult {
        Ok(Reply(
            ITEM_DRAFT.at(path! {"appkey" => p.app, "itemId" => p.item_id}).body(json!({"design": p.design})).await?,
        ))
    }

    /// 把草稿发布为新版本：上架中的装扮立即以新外观下发给所有用户（客户端按版本号刷新缓存）。可用 cosmetics_restore_revision 回退。
    #[tool(meta = kind::write())]
    async fn cosmetics_publish(&self, Parameters(p): Parameters<PublishParams>) -> ToolResult {
        Ok(Reply(
            ITEM_PUBLISH
                .at(path! {"appkey" => p.app, "itemId" => p.item_id})
                .body(body! {"note" => p.note.unwrap_or_default()})
                .await?,
        ))
    }

    /// 发布历史（每个版本的设计稿，保留最近 50 份）。
    #[tool(meta = kind::read())]
    async fn cosmetics_revisions(&self, Parameters(p): Parameters<ItemParams>) -> ToolResult {
        Ok(Reply(REVISIONS.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?))
    }

    /// 把某个历史版本放回草稿（不直接发布；确认后再调 cosmetics_publish）。会覆盖当前草稿。
    #[tool(meta = kind::write())]
    async fn cosmetics_restore_revision(&self, Parameters(p): Parameters<RestoreRevisionParams>) -> ToolResult {
        Ok(Reply(RESTORE.at(path! {"appkey" => p.app, "itemId" => p.item_id, "revision" => p.revision}).await?))
    }

    /// 上架 / 下架 / 回到草稿。下架后用户看不到、已持有的人也戴不上（重新上架即恢复）；未发布过的不能上架。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_set_status(&self, Parameters(p): Parameters<SetStatusParams>) -> ToolResult {
        Ok(Reply(
            ITEM_STATUS.at(path! {"appkey" => p.app, "itemId" => p.item_id}).body(json!({"status": p.status})).await?,
        ))
    }

    /// 复制一件装扮（基本信息 + 草稿），新编码自动加后缀，状态为草稿。
    #[tool(meta = kind::write())]
    async fn cosmetics_duplicate(&self, Parameters(p): Parameters<ItemParams>) -> ToolResult {
        Ok(Reply(ITEM_DUPLICATE.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?))
    }

    /// 调整装扮在装扮中心的排序。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_reorder(&self, Parameters(p): Parameters<ReorderParams>) -> ToolResult {
        Ok(Reply(ITEM_ORDER.at(path! {"appkey" => p.app}).body(json!({"itemIds": p.item_ids})).await?))
    }

    /// 删除一件装扮（不可恢复）。有人持有过的不能删，请改为下架。
    #[tool(meta = kind::destructive())]
    async fn cosmetics_delete_item(&self, Parameters(p): Parameters<ItemParams>) -> ToolResult {
        Ok(Reply(ITEM_DELETE.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?))
    }

    // ── 素材 ──

    /// 素材库（设计稿 assets 里引用的素材编号来自这里），带尺寸、地址与被引用数。上传素材请在控制台进行。
    #[tool(meta = kind::read())]
    async fn cosmetics_assets(&self, Parameters(p): Parameters<AssetsParams>) -> ToolResult {
        Ok(Reply(
            ASSETS
                .at(path! {"appkey" => p.app})
                .query(q! {"kind" => p.kind, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 删除一个没被任何装扮引用的素材（连同存储里的文件，不可恢复）。
    #[tool(meta = kind::destructive())]
    async fn cosmetics_delete_asset(&self, Parameters(p): Parameters<DeleteAssetParams>) -> ToolResult {
        Ok(Reply(ASSET_DELETE.at(path! {"appkey" => p.app, "assetId" => p.asset_id}).await?))
    }

    // ── 用户与记录 ──

    /// 装扮持有记录（谁从哪里得到了哪一件、到什么时候）。
    #[tool(meta = kind::read())]
    async fn cosmetics_ownerships(&self, Parameters(p): Parameters<OwnershipsParams>) -> ToolResult {
        Ok(Reply(
            OWNERSHIPS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "cosmeticId" => p.item_id, "source" => p.source, "state" => p.state,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 装扮统计：件数、持有人数、佩戴人数、各槽位与来源分布、近 14 天发放、热门装扮、即将到期、素材占用、待发布草稿。
    #[tool(meta = kind::read())]
    async fn cosmetics_stats(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).await?))
    }

    /// 一个用户的装扮：持有记录、佩戴行（各自是否生效与原因）、此刻身上的装扮、判定事实（会员、档位、等级、功能）。
    #[tool(meta = kind::read())]
    async fn cosmetics_user(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(USER.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 给用户发一件装扮（站内信通知）。装扮须已上架；已永久持有时不重复发放。可用 cosmetics_revoke 收回。
    #[tool(meta = kind::write())]
    async fn cosmetics_grant(&self, Parameters(p): Parameters<GrantParams>) -> ToolResult {
        Ok(Reply(
            GRANT
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({"cosmeticId": p.item_id, "days": p.days, "equip": p.equip}))
                .await?,
        ))
    }

    /// 收回一条持有记录（立即失效，佩戴中的会消失；不可撤销，需要时重新发放）。
    #[tool(meta = kind::destructive())]
    async fn cosmetics_revoke(&self, Parameters(p): Parameters<RevokeParams>) -> ToolResult {
        Ok(Reply(
            REVOKE
                .at(path! {"appkey" => p.app, "userId" => p.user_id, "ownershipId" => p.ownership_id})
                .body(body! {"reason" => p.reason.unwrap_or_default()})
                .await?,
        ))
    }

    /// 摘下用户某个槽位上的装扮（持有记录不变，用户可以重新佩戴）。
    #[tool(meta = kind::write_idempotent())]
    async fn cosmetics_unequip(&self, Parameters(p): Parameters<UnequipParams>) -> ToolResult {
        Ok(Reply(
            UNEQUIP
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(json!({"slot": p.slot, "position": p.position}))
                .await?,
        ))
    }
}
