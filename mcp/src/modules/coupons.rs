//! 优惠券与优惠活动：目录、概览、券（模板）的增改与上下线、发券与收回、用户券、活动（限时折扣 / 满减 / 支付返券返积分）、订单优惠记录与试算。
//!
//! 契约见 docs/coupons.md。券与活动在支付下单时自动结算：活动自动生效，券由用户选；付款后核销，订单过期释放，全额退款时按券的设置返还。
//! 权限：读与试算需要 app:coupon:read；新建、修改、改状态需要 app:coupon:write；删除需要 app:coupon:delete；发券与收回需要 app:coupon:issue。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolResult, UserId, kind};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/coupons/catalog";
    OVERVIEW = GET "/api/admin/apps/:appkey/coupons/overview";
    TEMPLATES = GET "/api/admin/apps/:appkey/coupons/templates";
    TEMPLATE_CREATE = POST "/api/admin/apps/:appkey/coupons/templates";
    TEMPLATE = GET "/api/admin/apps/:appkey/coupons/templates/:templateId";
    TEMPLATE_UPDATE = PUT "/api/admin/apps/:appkey/coupons/templates/:templateId";
    TEMPLATE_STATUS = PUT "/api/admin/apps/:appkey/coupons/templates/:templateId/status";
    TEMPLATE_DELETE = DELETE "/api/admin/apps/:appkey/coupons/templates/:templateId";
    ISSUE = POST "/api/admin/apps/:appkey/coupons/templates/:templateId/issue";
    USER_COUPONS = GET "/api/admin/apps/:appkey/coupons/user-coupons";
    REVOKE = POST "/api/admin/apps/:appkey/coupons/user-coupons/:couponId/revoke";
    PROMOTIONS = GET "/api/admin/apps/:appkey/coupons/promotions";
    PROMOTION_CREATE = POST "/api/admin/apps/:appkey/coupons/promotions";
    PROMOTION = GET "/api/admin/apps/:appkey/coupons/promotions/:promotionId";
    PROMOTION_UPDATE = PUT "/api/admin/apps/:appkey/coupons/promotions/:promotionId";
    PROMOTION_STATUS = PUT "/api/admin/apps/:appkey/coupons/promotions/:promotionId/status";
    PROMOTION_DELETE = DELETE "/api/admin/apps/:appkey/coupons/promotions/:promotionId";
    ORDERS = GET "/api/admin/apps/:appkey/coupons/orders";
    QUOTE = POST "/api/admin/apps/:appkey/coupons/quote";
}

/// 修改券时从当前配置里沿用的字段。
const TEMPLATE_KEYS: [&str; 23] = [
    "name",
    "description",
    "theme",
    "kind",
    "amount",
    "rate",
    "maxDiscount",
    "minAmount",
    "scopes",
    "planIds",
    "stackWithPromotion",
    "validityMode",
    "validFrom",
    "validUntil",
    "validDays",
    "validDelayDays",
    "totalQuantity",
    "perUserLimit",
    "claimable",
    "claimStartsAt",
    "claimEndsAt",
    "audience",
    "refundReturn",
];

/// 修改活动时从当前配置里沿用的字段。
const PROMOTION_KEYS: [&str; 17] = [
    "name",
    "description",
    "tag",
    "theme",
    "kind",
    "rule",
    "priority",
    "scopes",
    "planIds",
    "packageIds",
    "audience",
    "stackWithCoupon",
    "startsAt",
    "endsAt",
    "perUserLimit",
    "totalLimit",
    "budget",
];

/// 先读后合并：取当前配置里的指定字段，再用 changes 覆盖。
fn merge_config(current: &Value, keys: &[&str], changes: &Map<String, Value>) -> Result<Map<String, Value>, String> {
    let Some(current) = current.as_object() else {
        return Err("读取当前配置失败".into());
    };
    let mut merged = Map::new();
    for key in keys {
        if let Some(value) = current.get(*key) {
            merged.insert((*key).into(), value.clone());
        }
    }
    for (key, value) in changes {
        merged.insert(key.clone(), value.clone());
    }
    Ok(merged)
}

fn default_tz() -> String {
    "Asia/Shanghai".into()
}

fn default_overview_days() -> i64 {
    14
}

fn default_issue_count() -> i64 {
    1
}

fn default_purpose() -> String {
    "vip_purchase".into()
}

fn default_coupon_mode() -> String {
    "auto".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CatalogParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    pub app: AppRef,
    /// 分日时区（IANA，如 Asia/Shanghai）
    #[serde(default = "default_tz")]
    pub tz: String,
    /// 趋势天数
    #[serde(default = "default_overview_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

// ── 券（模板）──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TemplatesParams {
    pub app: AppRef,
    /// 状态筛选，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "draft", "active", "paused", "ended"]))]
    pub status: String,
    /// 关键词，留空为全部
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TemplateParams {
    pub app: AppRef,
    /// 券编号（coupons_templates 结果里的 id）
    #[schemars(range(min = 1))]
    pub template_id: i64,
}

pub type DeleteTemplateParams = TemplateParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateConfigParams {
    pub app: AppRef,
    /// 见工具说明
    pub config: Map<String, Value>,
}

pub type CreateTemplateParams = CreateConfigParams;
pub type CreatePromotionParams = CreateConfigParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateTemplateParams {
    pub app: AppRef,
    /// 券编号（coupons_templates 结果里的 id）
    #[schemars(range(min = 1))]
    pub template_id: i64,
    /// 见工具说明
    pub changes: Map<String, Value>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetTemplateStatusParams {
    pub app: AppRef,
    /// 券编号（coupons_templates 结果里的 id）
    #[schemars(range(min = 1))]
    pub template_id: i64,
    /// 目标状态：draft 草稿 / active 上线 / paused 暂停 / ended 结束
    #[schemars(extend("enum" = ["draft", "active", "paused", "ended"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct IssueParams {
    pub app: AppRef,
    /// 券编号（coupons_templates 结果里的 id）
    #[schemars(range(min = 1))]
    pub template_id: i64,
    /// 管理端用户 ID，一次最多 500 人
    #[schemars(length(min = 1, max = 500), extend("items" = {"type": "integer", "minimum": 1}))]
    pub user_ids: Vec<i64>,
    /// 每人发几张
    #[serde(default = "default_issue_count")]
    #[schemars(range(min = 1, max = 20))]
    pub count: i64,
    /// 发站内信告诉用户
    #[serde(default)]
    pub notify: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserCouponsParams {
    pub app: AppRef,
    /// 只看这种券
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub template_id: Option<i64>,
    /// 只看这个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 状态，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "usable", "available", "not_started", "locked", "used", "expired", "revoked"]))]
    pub status: String,
    /// 来源：claim / admin / rebate / card_key / points_store / lottery / item_grant / invite / leaderboard，留空为全部
    #[serde(default)]
    pub source: String,
    /// 券号、订单号、券名或用户账号
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeParams {
    pub app: AppRef,
    /// 用户券编号（coupons_user_coupons 结果里的 id）
    #[schemars(range(min = 1))]
    pub coupon_id: i64,
    /// 收回原因
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub reason: String,
}

// ── 活动 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PromotionsParams {
    pub app: AppRef,
    /// 类型：discount 限时折扣 / threshold 满减 / rebate 支付返券，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "discount", "threshold", "rebate"]))]
    pub kind: String,
    /// 状态筛选，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "draft", "active", "paused", "ended"]))]
    pub status: String,
    /// 关键词，留空为全部
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PromotionParams {
    pub app: AppRef,
    /// 活动编号（coupons_promotions 结果里的 id）
    #[schemars(range(min = 1))]
    pub promotion_id: i64,
}

pub type DeletePromotionParams = PromotionParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdatePromotionParams {
    pub app: AppRef,
    /// 活动编号（coupons_promotions 结果里的 id）
    #[schemars(range(min = 1))]
    pub promotion_id: i64,
    /// 见工具说明
    pub changes: Map<String, Value>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetPromotionStatusParams {
    pub app: AppRef,
    /// 活动编号（coupons_promotions 结果里的 id）
    #[schemars(range(min = 1))]
    pub promotion_id: i64,
    /// 目标状态：draft 草稿 / active 上线 / paused 暂停 / ended 结束
    #[schemars(extend("enum" = ["draft", "active", "paused", "ended"]))]
    pub status: String,
}

// ── 订单与试算 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OrdersParams {
    pub app: AppRef,
    /// 只看参与了这期活动（含返券活动）的
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub promotion_id: Option<i64>,
    /// 只看用了这种券的
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub template_id: Option<i64>,
    /// 只看这个用户
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// reserved 待付款 / settled 已结算 / released 未付款已释放 / refunded 已全额退款
    #[serde(default)]
    #[schemars(extend("enum" = ["", "reserved", "settled", "released", "refunded"]))]
    pub status: String,
    /// 订单号、商品名或用户账号
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct QuoteParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 订单用途；空为普通商品
    #[serde(default = "default_purpose")]
    #[schemars(extend("enum" = ["vip_purchase", "integral_purchase", "wallet_recharge", ""]))]
    pub purpose: String,
    /// 会员套餐 ID（vip_purchase）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub plan_id: Option<i64>,
    /// 充值档位 ID（wallet_recharge）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub package_id: Option<i64>,
    /// 原价（十进制字符串）；会员与按档位充值可留空，由服务端定价
    #[serde(default)]
    pub amount: String,
    /// 指定用这张券（用户券编号）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub coupon_id: Option<i64>,
    /// auto 自动选最优的券 / none 不用券（指定了 coupon_id 时忽略）
    #[serde(default = "default_coupon_mode")]
    #[schemars(extend("enum" = ["auto", "none"]))]
    pub coupon_mode: String,
}

#[tool_router(router = coupons_router, vis = "pub(crate)")]
impl AegisServer {
    /// 优惠目录：券的优惠方式、适用范围、活动类型与折扣方式、人群、色调、状态与上限。建券、建活动前先看它。
    #[tool(meta = kind::read())]
    async fn coupons_catalog(&self, Parameters(p): Parameters<CatalogParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 优惠概览：券与活动数、发出 / 已用 / 可用 / 过期张数、用了优惠的订单数与实付、券与活动各优惠了多少、返出的券与积分、逐日趋势、券与活动排行、发券来源。
    #[tool(meta = kind::read())]
    async fn coupons_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).query(q! {"tz" => p.tz, "days" => p.days}).await?))
    }

    // ── 券（模板）──

    /// 券列表（进行中在前）：方式、面额、门槛、范围、有效期、库存与已发 / 已用张数、累计优惠金额。
    #[tool(meta = kind::read())]
    async fn coupons_templates(&self, Parameters(p): Parameters<TemplatesParams>) -> ToolResult {
        Ok(Reply(
            TEMPLATES
                .at(path! {"appkey" => p.app})
                .query(q! {"status" => p.status, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 一种券的完整配置与统计。
    #[tool(meta = kind::read())]
    async fn coupons_template(&self, Parameters(p): Parameters<TemplateParams>) -> ToolResult {
        Ok(Reply(TEMPLATE.at(path! {"appkey" => p.app, "templateId" => p.template_id}).await?))
    }

    /// 新建一种券（草稿，coupons_set_template_status 上线后才能领、能发）。券的完整配置（camelCase，与控制台表单同形）：name 名称、description、theme（red/orange/gold/green/blue/purple）、kind（amount_off 立减：amount 元；percent_off 折扣：rate 付款比例 1–99，85 即 8.5 折，maxDiscount 封顶，0 不封顶）、minAmount 使用门槛（0 无门槛）、scopes 适用订单（vip_purchase 买会员 / integral_purchase 积分充值 / goods 普通商品；余额充值不能用券）、planIds 只限这些会员套餐（空为全部）、stackWithPromotion 能否与活动同享、validityMode（fixed：validFrom 可空 + validUntil；relative：领取后 validDelayDays 天生效、再过 validDays 天失效）、totalQuantity 发放总量（0 不限）、perUserLimit 领券中心每人限领（0 不限）、claimable 出现在领券中心、claimStartsAt / claimEndsAt、audience {kind: all/new_user/first_order/non_vip/vip, newUserDays}、refundReturn 全额退款后返还。已发过券的模板不能再改方式、面额、门槛、范围、叠加与有效期（42322）。
    #[tool(meta = kind::write())]
    async fn coupons_create_template(&self, Parameters(p): Parameters<CreateTemplateParams>) -> ToolResult {
        Ok(Reply(TEMPLATE_CREATE.at(path! {"appkey" => p.app}).body(p.config).await?))
    }

    /// 修改一种券：只传要改的字段，工具先读当前配置、合并后整份保存。
    #[tool(meta = kind::write_idempotent())]
    async fn coupons_update_template(&self, Parameters(p): Parameters<UpdateTemplateParams>) -> ToolResult {
        let current = TEMPLATE.at(path! {"appkey" => p.app, "templateId" => p.template_id}).await?;
        let merged = match merge_config(&current, &TEMPLATE_KEYS, &p.changes) {
            Ok(merged) => merged,
            Err(message) => fail!("{message}"),
        };
        Ok(Reply(TEMPLATE_UPDATE.at(path! {"appkey" => p.app, "templateId" => p.template_id}).body(merged).await?))
    }

    /// 上线（active）、暂停（paused：不能再领、再发，已发的照常能用）或结束（ended：终态，不能再上线）一种券。
    #[tool(meta = kind::write_idempotent())]
    async fn coupons_set_template_status(&self, Parameters(p): Parameters<SetTemplateStatusParams>) -> ToolResult {
        Ok(Reply(
            TEMPLATE_STATUS
                .at(path! {"appkey" => p.app, "templateId" => p.template_id})
                .body(body! {"status" => p.status})
                .await?,
        ))
    }

    /// 删除一种券：只能删一张都没发过的（否则 42324，请改为结束）。执行前向用户确认。
    #[tool(meta = kind::destructive())]
    async fn coupons_delete_template(&self, Parameters(p): Parameters<DeleteTemplateParams>) -> ToolResult {
        Ok(Reply(TEMPLATE_DELETE.at(path! {"appkey" => p.app, "templateId" => p.template_id}).await?))
    }

    /// 给一批用户发券（暂停中的券也能发；每人一个事务，结果逐人列出）。会占用库存，执行前向用户复述人数与张数。
    #[tool(meta = kind::write())]
    async fn coupons_issue(&self, Parameters(p): Parameters<IssueParams>) -> ToolResult {
        Ok(Reply(
            ISSUE
                .at(path! {"appkey" => p.app, "templateId" => p.template_id})
                .body(body! {"userIds" => p.user_ids, "count" => p.count, "notify" => p.notify})
                .await?,
        ))
    }

    /// 用户手里的券（新的在前）：券号、状态、来源、有效期、占用 / 使用的订单与抵扣金额、用户。
    #[tool(meta = kind::read())]
    async fn coupons_user_coupons(&self, Parameters(p): Parameters<UserCouponsParams>) -> ToolResult {
        Ok(Reply(
            USER_COUPONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "templateId" => p.template_id, "userId" => p.user_id, "status" => p.status, "source" => p.source,
                    "keyword" => p.keyword, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 收回一张券：只能收回还没用、也没被待支付订单占用的。执行前向用户确认。
    #[tool(meta = kind::destructive())]
    async fn coupons_revoke(&self, Parameters(p): Parameters<RevokeParams>) -> ToolResult {
        Ok(Reply(
            REVOKE.at(path! {"appkey" => p.app, "couponId" => p.coupon_id}).body(body! {"reason" => p.reason}).await?,
        ))
    }

    // ── 活动 ──

    /// 活动列表：规则、范围、时段、人群、参与次数与累计优惠。
    #[tool(meta = kind::read())]
    async fn coupons_promotions(&self, Parameters(p): Parameters<PromotionsParams>) -> ToolResult {
        Ok(Reply(
            PROMOTIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "kind" => p.kind, "status" => p.status, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一期活动的完整配置与统计。
    #[tool(meta = kind::read())]
    async fn coupons_promotion(&self, Parameters(p): Parameters<PromotionParams>) -> ToolResult {
        Ok(Reply(PROMOTION.at(path! {"appkey" => p.app, "promotionId" => p.promotion_id}).await?))
    }

    /// 新建一期活动（草稿，coupons_set_promotion_status 上线后对下单生效）。活动的完整配置（camelCase）：name、description、tag 角标（空则按规则生成）、theme、priority（同等优惠时高者优先）、kind 与 rule：discount 限时折扣 rule={discountMode: percent（rate 付款比例、maxDiscount）/ amount_off（amount）/ fixed_price（amount，只能用于指定会员套餐）}；threshold 满减 rule={tiers:[{minAmount, off}]}（1–5 档，门槛越高减得越多）；rebate 支付返券返积分 rule={minAmount, rebateCoupons:[{templateId, count}], rebateIntegral}（不改价格）。scopes（vip_purchase / integral_purchase / goods；rebate 另可 wallet_recharge）、planIds、packageIds（充值档位，rebate 用）、audience、stackWithCoupon 能否与券同享、startsAt / endsAt、perUserLimit 每人参与几次、totalLimit 总次数、budget 优惠总额上限（0 不限）。
    #[tool(meta = kind::write())]
    async fn coupons_create_promotion(&self, Parameters(p): Parameters<CreatePromotionParams>) -> ToolResult {
        Ok(Reply(PROMOTION_CREATE.at(path! {"appkey" => p.app}).body(p.config).await?))
    }

    /// 修改一期活动：只传要改的字段，工具先读当前配置、合并后整份保存。改规则只影响之后的订单。
    #[tool(meta = kind::write_idempotent())]
    async fn coupons_update_promotion(&self, Parameters(p): Parameters<UpdatePromotionParams>) -> ToolResult {
        let current = PROMOTION.at(path! {"appkey" => p.app, "promotionId" => p.promotion_id}).await?;
        let merged = match merge_config(&current, &PROMOTION_KEYS, &p.changes) {
            Ok(merged) => merged,
            Err(message) => fail!("{message}"),
        };
        Ok(Reply(PROMOTION_UPDATE.at(path! {"appkey" => p.app, "promotionId" => p.promotion_id}).body(merged).await?))
    }

    /// 上线、暂停或结束一期活动（结束是终态）。上线即对所有之后的下单生效，执行前向用户复述。
    #[tool(meta = kind::write_idempotent())]
    async fn coupons_set_promotion_status(&self, Parameters(p): Parameters<SetPromotionStatusParams>) -> ToolResult {
        Ok(Reply(
            PROMOTION_STATUS
                .at(path! {"appkey" => p.app, "promotionId" => p.promotion_id})
                .body(body! {"status" => p.status})
                .await?,
        ))
    }

    /// 删除一期活动：只能删没有任何订单参与过的（否则 42324，请改为结束）。执行前向用户确认。
    #[tool(meta = kind::destructive())]
    async fn coupons_delete_promotion(&self, Parameters(p): Parameters<DeletePromotionParams>) -> ToolResult {
        Ok(Reply(PROMOTION_DELETE.at(path! {"appkey" => p.app, "promotionId" => p.promotion_id}).await?))
    }

    // ── 订单与试算 ──

    /// 订单优惠记录（新的在前）：原价、活动优惠、券优惠、应付、用的活动与券、返券状态与说明、订单状态。
    #[tool(meta = kind::read())]
    async fn coupons_orders(&self, Parameters(p): Parameters<OrdersParams>) -> ToolResult {
        Ok(Reply(
            ORDERS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "promotionId" => p.promotion_id, "templateId" => p.template_id, "userId" => p.user_id,
                    "status" => p.status, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 替一个用户试算一笔订单（只算不写）：命中的活动、他每张券能不能用与原因、最后要付多少、返券预告。排查「为什么没打折」时用它。
    #[tool(meta = kind::read())]
    async fn coupons_quote(&self, Parameters(p): Parameters<QuoteParams>) -> ToolResult {
        Ok(Reply(
            QUOTE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "userId" => p.user_id, "purpose" => p.purpose, "planId" => p.plan_id, "packageId" => p.package_id,
                    "amount" => p.amount, "couponId" => p.coupon_id, "couponMode" => p.coupon_mode,
                })
                .await?,
        ))
    }
}
