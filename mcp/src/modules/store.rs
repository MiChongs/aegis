//! 积分商城：开关、权益目录、商品增删改与上下架排序、兑换记录与人工发放 / 取消、统计、赠好友的赠送记录、审核队列、撤销追回与赠送风控（docs/points-store-gift.md）。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Page, Reply, ToolError, ToolResult, kind, to_json};
use crate::{body, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/points-store/catalog";
    SETTINGS = GET "/api/admin/apps/:appkey/points-store/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/points-store/settings";
    ITEMS = GET "/api/admin/apps/:appkey/points-store/items";
    ITEM_CREATE = POST "/api/admin/apps/:appkey/points-store/items";
    ITEM_UPDATE = PUT "/api/admin/apps/:appkey/points-store/items/:itemId";
    ITEM_STATUS = PUT "/api/admin/apps/:appkey/points-store/items/:itemId/status";
    ITEM_DELETE = DELETE "/api/admin/apps/:appkey/points-store/items/:itemId";
    ITEM_ORDER = PUT "/api/admin/apps/:appkey/points-store/item-order";
    REDEMPTIONS = GET "/api/admin/apps/:appkey/points-store/redemptions";
    FULFILL = POST "/api/admin/apps/:appkey/points-store/redemptions/:redemptionId/fulfill";
    CANCEL = POST "/api/admin/apps/:appkey/points-store/redemptions/:redemptionId/cancel";
    STATS = GET "/api/admin/apps/:appkey/points-store/stats";
    GIFTS = GET "/api/admin/apps/:appkey/points-store/gifts";
    GIFT = GET "/api/admin/apps/:appkey/points-store/gifts/:giftId";
    GIFT_APPROVE = POST "/api/admin/apps/:appkey/points-store/gifts/:giftId/approve";
    GIFT_REJECT = POST "/api/admin/apps/:appkey/points-store/gifts/:giftId/reject";
    GIFT_REVOKE = POST "/api/admin/apps/:appkey/points-store/gifts/:giftId/revoke";
    GIFT_POLICY = GET "/api/admin/apps/:appkey/points-store/gift-policy";
    GIFT_POLICY_SAVE = PUT "/api/admin/apps/:appkey/points-store/gift-policy";
}

/// 工具参数名 → 后端字段名（PointsStoreItemRequest）。
const FIELDS: &[(&str, &str)] = &[
    ("title", "title"),
    ("subtitle", "subtitle"),
    ("description", "description"),
    ("category", "category"),
    ("badge", "badge"),
    ("cost", "cost"),
    ("original_cost", "originalCost"),
    ("stock", "stock"),
    ("restock_period", "restockPeriod"),
    ("restock_quantity", "restockQuantity"),
    ("global_limit_period", "globalLimitPeriod"),
    ("global_limit_count", "globalLimitCount"),
    ("limit_period", "limitPeriod"),
    ("limit_count", "limitCount"),
    ("user_total_limit", "userTotalLimit"),
    ("daily_open_minute", "dailyOpenMinute"),
    ("daily_close_minute", "dailyCloseMinute"),
    ("audience", "audience"),
    ("min_level", "minLevel"),
    ("starts_at", "startsAt"),
    ("ends_at", "endsAt"),
    ("status", "status"),
    ("sort_order", "sortOrder"),
    ("delivery", "delivery"),
];

fn backend_field(name: &str) -> &'static str {
    FIELDS.iter().find(|(param, _)| *param == name).map(|(_, field)| *field).expect("字段表里有这个参数")
}

fn default_limit() -> i64 {
    20
}

fn default_days() -> i64 {
    14
}

/// 一项权益。取值字段由权益类型决定（见 store_catalog）。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct Reward {
    /// vip_plan 会员套餐（ref_id）/ vip_days 会员天数（amount）/ feature 功能解锁（tag + amount 天，0 为永久）/ experience 经验（amount）/ balance 余额（money）/ lottery_draws 抽奖次数（amount）/ manual 人工发放（text，只能单独成为一件商品）/ number_change 改号卡（amount 张）/ number_ticket 靓号券（amount 张 + ref_id 等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount 次）/ number_boost 冷却加速卡（amount 张）/ cosmetic 个性装扮（ref_id 装扮编号 + amount 天，0 为永久）/ coupon 优惠券（ref_id 券编号 + amount 张，1–20，见 coupons_templates）。赠送商品（delivery=gift）只能配 vip_plan（限时）、vip_days、feature、cosmetic
    #[serde(rename = "type")]
    #[schemars(extend("enum" = ["vip_plan", "vip_days", "feature", "experience", "balance", "lottery_draws", "manual", "number_change", "number_ticket", "number_draw", "number_boost", "cosmetic", "coupon"]))]
    pub kind: String,
    /// 数量：天数 / 经验点 / 次数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub amount: Option<i64>,
    /// 余额金额（十进制字符串，如 "5.00"）
    #[serde(default)]
    pub money: Option<String>,
    /// 会员套餐 ID（vip_plan 用）；number_ticket 时为靓号券等级 1–4；cosmetic 时为装扮编号
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub ref_id: Option<i64>,
    /// 功能标识（feature 用）
    #[serde(default)]
    pub tag: Option<String>,
    /// 人工发放的内容说明（manual 用，用户可见）
    #[serde(default)]
    pub text: Option<String>,
}

impl Reward {
    fn payload(&self) -> Value {
        body! {
            "type" => self.kind, "amount" => self.amount, "money" => self.money,
            "refId" => self.ref_id, "tag" => self.tag, "text" => self.text,
        }
    }
}

/// 可清空的商品字段。
#[derive(Debug, Clone, Copy, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum Nullable {
    OriginalCost,
    Stock,
    RestockQuantity,
    DailyOpenMinute,
    DailyCloseMinute,
    StartsAt,
    EndsAt,
}

impl Nullable {
    fn param(self) -> &'static str {
        match self {
            Self::OriginalCost => "original_cost",
            Self::Stock => "stock",
            Self::RestockQuantity => "restock_quantity",
            Self::DailyOpenMinute => "daily_open_minute",
            Self::DailyCloseMinute => "daily_close_minute",
            Self::StartsAt => "starts_at",
            Self::EndsAt => "ends_at",
        }
    }
}

/// 一条赠送风控判据（键与含义见 store_gift_policy 的 catalog）。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct GiftRule {
    #[schemars(extend("enum" = ["sender_age", "recipient_age", "same_device", "same_network", "sender_daily_count", "sender_daily_points", "recipient_daily_count", "pair_frequency", "mutual", "large_gift", "risk_platform"]))]
    pub key: String,
    pub enabled: bool,
    /// review 送审核（积分先扣）/ reject 直接拒绝（不扣积分）
    #[schemars(extend("enum" = ["review", "reject"]))]
    pub action: String,
    /// 阈值：天数 / 次数 / 积分（没有阈值的判据不传）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub threshold: Option<i64>,
    /// 时间窗（小时，只有 same_network / pair_frequency / mutual 有）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub window_hours: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetEnabledParams {
    pub app: AppRef,
    /// 开启或关闭积分商城
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CreateItemParams {
    pub app: AppRef,
    /// 商品名称（最多 32 字）
    #[schemars(length(min = 1, max = 32))]
    pub title: String,
    /// 兑换所需积分
    #[schemars(range(min = 0, max = 1_000_000_000))]
    pub cost: i64,
    /// 权益清单（最多 6 项；manual 只能单独一项）
    #[schemars(length(min = 1, max = 6))]
    pub rewards: Vec<Reward>,
    /// 副标题
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub subtitle: Option<String>,
    /// 详细说明
    #[serde(default)]
    #[schemars(length(max = 1000))]
    pub description: Option<String>,
    /// 分类（用户端按它分组）
    #[serde(default)]
    #[schemars(length(max = 16))]
    pub category: Option<String>,
    /// 角标文字（如「热门」）
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub badge: Option<String>,
    /// 划线价（高于 cost 才显示）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub original_cost: Option<i64>,
    /// 剩余库存，不传为不限；开了补货时是本周期剩余
    #[serde(default)]
    #[schemars(range(min = 0, max = 100_000_000))]
    pub stock: Option<i64>,
    /// 补货周期：none / day / week / month
    #[serde(default)]
    #[schemars(extend("enum" = ["none", "day", "week", "month", null]))]
    pub restock_period: Option<String>,
    /// 每个补货周期补到多少
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub restock_quantity: Option<i64>,
    /// 全站名额周期：total / day / week / month
    #[serde(default)]
    #[schemars(extend("enum" = ["total", "day", "week", "month", null]))]
    pub global_limit_period: Option<String>,
    /// 全站每周期最多兑出多少份，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub global_limit_count: Option<i64>,
    /// 每人限兑周期：total / day / week / month
    #[serde(default)]
    #[schemars(extend("enum" = ["total", "day", "week", "month", null]))]
    pub limit_period: Option<String>,
    /// 每人每周期限兑次数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0, max = 10_000))]
    pub limit_count: Option<i64>,
    /// 每人累计上限，0 为不限（limit_period=total 时无意义）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub user_total_limit: Option<i64>,
    /// 每日开放时刻（自零点起的分钟数，应用默认时区）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1440))]
    pub daily_open_minute: Option<i64>,
    /// 每日关闭时刻（分钟数，1440 即 24:00；早于开放表示跨零点）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1440))]
    pub daily_close_minute: Option<i64>,
    /// 兑换对象：all / vip 仅会员 / non_vip 仅非会员 / lifetime 仅永久会员
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", "non_vip", "lifetime", null]))]
    pub audience: Option<String>,
    /// 等级门槛，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub min_level: Option<i64>,
    /// 上架开始时间（ISO 8601），不传为立即
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 下架时间（ISO 8601），不传为长期
    #[serde(default)]
    pub ends_at: Option<String>,
    /// active 上架 / inactive 下架
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "inactive", null]))]
    pub status: Option<String>,
    /// 排序值，越小越靠前
    #[serde(default)]
    pub sort_order: Option<i64>,
    /// 发给谁：self 兑换人自己（默认）/ gift 赠好友（用户兑换时先选人，权益发给对方）
    #[serde(default)]
    #[schemars(extend("enum" = ["self", "gift", null]))]
    pub delivery: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateItemParams {
    pub app: AppRef,
    /// 商品 ID（store_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// 商品名称
    #[serde(default)]
    #[schemars(length(min = 1, max = 32))]
    pub title: Option<String>,
    /// 兑换所需积分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000_000))]
    pub cost: Option<i64>,
    /// 新的权益清单（整体替换），不改留空
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub rewards: Option<Vec<Reward>>,
    /// 副标题
    #[serde(default)]
    pub subtitle: Option<String>,
    /// 详细说明
    #[serde(default)]
    pub description: Option<String>,
    /// 分类（用户端按它分组）
    #[serde(default)]
    pub category: Option<String>,
    /// 角标文字
    #[serde(default)]
    pub badge: Option<String>,
    /// 划线价
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub original_cost: Option<i64>,
    /// 剩余库存（本周期）
    #[serde(default)]
    #[schemars(range(min = 0, max = 100_000_000))]
    pub stock: Option<i64>,
    /// 补货周期
    #[serde(default)]
    #[schemars(extend("enum" = ["none", "day", "week", "month", null]))]
    pub restock_period: Option<String>,
    /// 每周期补到多少
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub restock_quantity: Option<i64>,
    /// 全站名额周期
    #[serde(default)]
    #[schemars(extend("enum" = ["total", "day", "week", "month", null]))]
    pub global_limit_period: Option<String>,
    /// 全站每周期名额，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub global_limit_count: Option<i64>,
    /// 每人限兑周期
    #[serde(default)]
    #[schemars(extend("enum" = ["total", "day", "week", "month", null]))]
    pub limit_period: Option<String>,
    /// 每人每周期限兑次数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0, max = 10_000))]
    pub limit_count: Option<i64>,
    /// 每人累计上限，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub user_total_limit: Option<i64>,
    /// 每日开放时刻（分钟）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1440))]
    pub daily_open_minute: Option<i64>,
    /// 每日关闭时刻（分钟）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1440))]
    pub daily_close_minute: Option<i64>,
    /// 兑换对象
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", "non_vip", "lifetime", null]))]
    pub audience: Option<String>,
    /// 等级门槛
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub min_level: Option<i64>,
    /// 上架开始时间（ISO 8601）
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 下架时间（ISO 8601）
    #[serde(default)]
    pub ends_at: Option<String>,
    /// active 上架 / inactive 下架
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "inactive", null]))]
    pub status: Option<String>,
    /// 排序值
    #[serde(default)]
    pub sort_order: Option<i64>,
    /// 发给谁：self / gift（赠好友）
    #[serde(default)]
    #[schemars(extend("enum" = ["self", "gift", null]))]
    pub delivery: Option<String>,
    /// 要清空的可空字段：stock（改为不限库存）、original_cost、restock_quantity、daily_open_minute / daily_close_minute（两者都清空为全天开放）、starts_at、ends_at
    #[serde(default)]
    pub clear: Option<Vec<Nullable>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetItemStatusParams {
    pub app: AppRef,
    /// 商品 ID（store_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
    /// true 上架 / false 下架
    pub active: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReorderItemsParams {
    pub app: AppRef,
    /// 商品 ID，按期望的展示顺序排列
    #[schemars(length(min = 1), inner(range(min = 1)))]
    pub item_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteItemParams {
    pub app: AppRef,
    /// 商品 ID（store_items 结果里的 id）
    #[schemars(range(min = 1))]
    pub item_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RedemptionsParams {
    pub app: AppRef,
    /// 只看某个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 只看某件商品
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub item_id: Option<i64>,
    /// completed 已到账 / pending 待人工发放（或赠送审核中）/ cancelled 已取消 / revoked 赠送已撤销且未退积分；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "completed", "pending", "cancelled", "revoked"]))]
    pub status: String,
    /// 按用户账号 / 商品标题等搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub from_time: IsoTime,
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct FulfillParams {
    pub app: AppRef,
    /// 兑换记录 ID（store_redemptions 结果里的 id）
    #[schemars(range(min = 1))]
    pub redemption_id: i64,
    /// 给用户的话（兑换码、快递单号等），随站内信发给用户
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CancelParams {
    pub app: AppRef,
    /// 兑换记录 ID（store_redemptions 结果里的 id）
    #[schemars(range(min = 1))]
    pub redemption_id: i64,
    /// 取消原因（随站内信发给用户）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 按天趋势的天数
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
    /// 切日时区（IANA，如 Asia/Shanghai），留空用服务器默认
    #[serde(default)]
    pub tz: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GiftsParams {
    pub app: AppRef,
    /// reviewing 审核中（即审核队列）/ delivered 已送达 / rejected 已驳回 / revoked 已撤销 / blocked 风控拦截（未扣积分）；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "reviewing", "delivered", "rejected", "revoked", "blocked"]))]
    pub status: String,
    /// 作为赠送人或接收人（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 只看这个赠送人
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub sender_id: Option<i64>,
    /// 只看这个接收人
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub recipient_id: Option<i64>,
    /// 只看某件商品
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub item_id: Option<i64>,
    /// 赠送单号、兑换单号、商品标题、双方账号 / 昵称 / 号码
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub from_time: IsoTime,
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GiftParams {
    pub app: AppRef,
    /// 赠送记录 ID（store_gifts 结果里的 id）
    #[schemars(range(min = 1))]
    pub gift_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GiftNoteParams {
    pub app: AppRef,
    /// 赠送记录 ID（store_gifts 结果里的 id）
    #[schemars(range(min = 1))]
    pub gift_id: i64,
    /// 备注（随站内信发给用户）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeGiftParams {
    pub app: AppRef,
    /// 赠送记录 ID（store_gifts 结果里的 id）
    #[schemars(range(min = 1))]
    pub gift_id: i64,
    /// 是否把积分退给赠送人：误送、客诉退；套利、欺诈不退
    #[serde(default)]
    pub refund_sender: bool,
    /// 备注（随站内信发给用户）
    #[serde(default)]
    #[schemars(length(max = 500))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGiftPolicyParams {
    pub app: AppRef,
    /// 是否允许赠送（关掉后赠送商品照列但不能提交）
    pub enabled: bool,
    /// 要配置的判据；没给的判据按推荐默认值
    #[serde(default)]
    pub rules: Option<Vec<GiftRule>>,
}

/// 商品字段（参数名 → 值），按字段表组装请求体，只留给了值的字段。
fn item_payload(fields: &[(&str, Value)], rewards: Option<&[Reward]>) -> Map<String, Value> {
    let mut out = Map::new();
    for (name, value) in fields {
        if !value.is_null() {
            out.insert(backend_field(name).to_owned(), value.clone());
        }
    }
    if let Some(rewards) = rewards {
        out.insert("rewards".into(), Value::Array(rewards.iter().map(Reward::payload).collect()));
    }
    out
}

async fn find_item(app: &AppRef, item_id: i64) -> Result<Value, ToolError> {
    let items = ITEMS.at(path! {"appkey" => app}).await?;
    let list = match &items {
        Value::Array(list) => list.clone(),
        Value::Object(map) => map.get("items").and_then(Value::as_array).cloned().unwrap_or_default(),
        _ => Vec::new(),
    };
    for item in list {
        let id = item.get("id").and_then(Value::as_i64).unwrap_or(0);
        if id == item_id {
            return Ok(item);
        }
    }
    Err(ToolError::new(format!("找不到 ID 为 {item_id} 的商品，请用 store_items 核对")))
}

#[tool_router(router = store_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 开关与目录 ──

    /// 积分商城的表单目录：权益类型与取值形态、限兑 / 补货周期、兑换对象、已有分类、应用时区与各项上限。新建商品前先看它。
    #[tool(meta = kind::read())]
    async fn store_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 积分商城开关（enabled；configured=false 表示从未保存过，按关闭处理）。
    #[tool(meta = kind::read())]
    async fn store_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 开启 / 关闭积分商城。关闭后用户端入口隐藏、无法兑换（已有兑换记录不受影响），可随时再打开。
    #[tool(meta = kind::write_idempotent())]
    async fn store_set_enabled(&self, Parameters(p): Parameters<SetEnabledParams>) -> ToolResult {
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(body! {"enabled" => p.enabled}).await?))
    }

    // ── 商品 ──

    /// 商品列表（含下架的），带兑换笔数 / 人数、累计消耗积分、待发放数、此刻库存与名额使用情况。
    #[tool(meta = kind::read())]
    async fn store_items(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(ITEMS.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建积分商城商品。权益引用（套餐、功能标识）在保存时校验。status=active 时用户立即可兑，执行前确认价格与权益。
    #[tool(meta = kind::write())]
    async fn store_create_item(&self, Parameters(p): Parameters<CreateItemParams>) -> ToolResult {
        let fields = [
            ("title", to_json(&p.title)),
            ("cost", to_json(p.cost)),
            ("subtitle", to_json(&p.subtitle)),
            ("description", to_json(&p.description)),
            ("category", to_json(&p.category)),
            ("badge", to_json(&p.badge)),
            ("original_cost", to_json(p.original_cost)),
            ("stock", to_json(p.stock)),
            ("restock_period", to_json(&p.restock_period)),
            ("restock_quantity", to_json(p.restock_quantity)),
            ("global_limit_period", to_json(&p.global_limit_period)),
            ("global_limit_count", to_json(p.global_limit_count)),
            ("limit_period", to_json(&p.limit_period)),
            ("limit_count", to_json(p.limit_count)),
            ("user_total_limit", to_json(p.user_total_limit)),
            ("daily_open_minute", to_json(p.daily_open_minute)),
            ("daily_close_minute", to_json(p.daily_close_minute)),
            ("audience", to_json(&p.audience)),
            ("min_level", to_json(p.min_level)),
            ("starts_at", to_json(&p.starts_at)),
            ("ends_at", to_json(&p.ends_at)),
            ("status", to_json(&p.status)),
            ("sort_order", to_json(p.sort_order)),
            ("delivery", to_json(&p.delivery)),
        ];
        let payload = item_payload(&fields, Some(&p.rewards));
        Ok(Reply(ITEM_CREATE.at(path! {"appkey" => p.app}).body(Value::Object(payload)).await?))
    }

    /// 修改商品。只传要改的字段（后端是整体覆盖，这里先取现有商品再合并）。已兑出的记录是快照，不受影响；改价立即对新兑换生效。
    #[tool(meta = kind::write())]
    async fn store_update_item(&self, Parameters(p): Parameters<UpdateItemParams>) -> ToolResult {
        let current = find_item(&p.app, p.item_id).await?;
        let mut merged = Map::new();
        for (_, field) in FIELDS {
            if let Some(value) = current.get(*field).filter(|value| !value.is_null()) {
                merged.insert((*field).to_owned(), value.clone());
            }
        }
        if let Some(stock) = current.get("currentStock").filter(|value| !value.is_null()) {
            merged.insert("stock".into(), stock.clone());
        }
        let rewards = current.get("rewards").filter(|value| truthy(value)).cloned().unwrap_or(Value::Array(Vec::new()));
        merged.insert("rewards".into(), rewards);
        let fields = [
            ("title", to_json(&p.title)),
            ("cost", to_json(p.cost)),
            ("subtitle", to_json(&p.subtitle)),
            ("description", to_json(&p.description)),
            ("category", to_json(&p.category)),
            ("badge", to_json(&p.badge)),
            ("original_cost", to_json(p.original_cost)),
            ("stock", to_json(p.stock)),
            ("restock_period", to_json(&p.restock_period)),
            ("restock_quantity", to_json(p.restock_quantity)),
            ("global_limit_period", to_json(&p.global_limit_period)),
            ("global_limit_count", to_json(p.global_limit_count)),
            ("limit_period", to_json(&p.limit_period)),
            ("limit_count", to_json(p.limit_count)),
            ("user_total_limit", to_json(p.user_total_limit)),
            ("daily_open_minute", to_json(p.daily_open_minute)),
            ("daily_close_minute", to_json(p.daily_close_minute)),
            ("audience", to_json(&p.audience)),
            ("min_level", to_json(p.min_level)),
            ("starts_at", to_json(&p.starts_at)),
            ("ends_at", to_json(&p.ends_at)),
            ("status", to_json(&p.status)),
            ("sort_order", to_json(p.sort_order)),
            ("delivery", to_json(&p.delivery)),
        ];
        merged.extend(item_payload(&fields, p.rewards.as_deref()));
        for name in p.clear.iter().flatten() {
            merged.remove(backend_field(name.param()));
        }
        Ok(Reply(ITEM_UPDATE.at(path! {"appkey" => p.app, "itemId" => p.item_id}).body(Value::Object(merged)).await?))
    }

    /// 上架 / 下架一件商品（可随时切回，不影响已有兑换记录）。
    #[tool(meta = kind::write_idempotent())]
    async fn store_set_item_status(&self, Parameters(p): Parameters<SetItemStatusParams>) -> ToolResult {
        Ok(Reply(
            ITEM_STATUS.at(path! {"appkey" => p.app, "itemId" => p.item_id}).body(body! {"active" => p.active}).await?,
        ))
    }

    /// 按给定顺序重排商品（排序值写成 10、20、30……，只改排序不碰库存）。
    #[tool(meta = kind::write_idempotent())]
    async fn store_reorder_items(&self, Parameters(p): Parameters<ReorderItemsParams>) -> ToolResult {
        Ok(Reply(ITEM_ORDER.at(path! {"appkey" => p.app}).body(body! {"itemIds" => p.item_ids}).await?))
    }

    /// 删除商品（不可恢复；兑换记录保留快照，商品关联置空）。只想暂停兑换请用 store_set_item_status 下架。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn store_delete_item(&self, Parameters(p): Parameters<DeleteItemParams>) -> ToolResult {
        Ok(Reply(ITEM_DELETE.at(path! {"appkey" => p.app, "itemId" => p.item_id}).await?))
    }

    // ── 兑换记录 ──

    /// 兑换记录（快照：当时的标题、积分、权益与发放结果），可按用户、商品、状态与下单时间（RFC 3339，左闭右开）筛选。
    #[tool(meta = kind::read())]
    async fn store_redemptions(&self, Parameters(p): Parameters<RedemptionsParams>) -> ToolResult {
        Ok(Reply(
            REDEMPTIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "itemId" => p.item_id, "status" => p.status, "keyword" => p.keyword,
                    "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 把一笔待人工发放（pending）的兑换标记为已发放，并站内信通知用户。处理后不能再改回或取消，先确认已经实际发出。
    /// 赠送的兑换（带 giftNo）不能在这里处理（40969），用 store_approve_gift / store_reject_gift。
    #[tool(meta = kind::write())]
    async fn store_fulfill(&self, Parameters(p): Parameters<FulfillParams>) -> ToolResult {
        Ok(Reply(
            FULFILL
                .at(path! {"appkey" => p.app, "redemptionId" => p.redemption_id})
                .body(body! {"note" => p.note})
                .await?,
        ))
    }

    /// 取消一笔待人工发放（pending）的兑换：退回积分、本周期库存加回、站内信通知用户。不可撤销；已到账的兑换不能取消。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn store_cancel(&self, Parameters(p): Parameters<CancelParams>) -> ToolResult {
        Ok(Reply(
            CANCEL
                .at(path! {"appkey" => p.app, "redemptionId" => p.redemption_id})
                .body(body! {"note" => p.note})
                .await?,
        ))
    }

    /// 积分商城概览与按天趋势：兑换笔数、人数、消耗积分、待发放、上架商品数、今日与取消笔数、热门商品。
    #[tool(meta = kind::read())]
    async fn store_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days, "tz" => p.tz}).await?))
    }

    // ── 赠好友 ──

    /// 赠送记录与各状态笔数（summary）。每条带双方、发了什么、风控结论（riskAction / riskHits / riskFacts）与审核撤销记录。
    #[tool(meta = kind::read())]
    async fn store_gifts(&self, Parameters(p): Parameters<GiftsParams>) -> ToolResult {
        Ok(Reply(
            GIFTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "status" => p.status, "userId" => p.user_id, "senderId" => p.sender_id,
                    "recipientId" => p.recipient_id, "itemId" => p.item_id, "keyword" => p.keyword,
                    "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 一笔赠送的详情：双方、权益与发放结果、命中的风控判据与当时的事实（注册天数、共用设备与地址、当日次数）、审核与追回记录。
    #[tool(meta = kind::read())]
    async fn store_gift(&self, Parameters(p): Parameters<GiftParams>) -> ToolResult {
        Ok(Reply(GIFT.at(path! {"appkey" => p.app, "giftId" => p.gift_id}).await?))
    }

    /// 审核通过一笔 reviewing 的赠送：在一个事务里把权益发给接收人并通知双方。发放前复核对方状态与是否已拥有，不满足时报错，应改为驳回。
    #[tool(meta = kind::write())]
    async fn store_approve_gift(&self, Parameters(p): Parameters<GiftNoteParams>) -> ToolResult {
        Ok(Reply(
            GIFT_APPROVE.at(path! {"appkey" => p.app, "giftId" => p.gift_id}).body(body! {"note" => p.note}).await?,
        ))
    }

    /// 驳回一笔 reviewing 的赠送：积分原路退回赠送人、库存加回、通知赠送人。不可撤销，先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn store_reject_gift(&self, Parameters(p): Parameters<GiftNoteParams>) -> ToolResult {
        Ok(Reply(
            GIFT_REJECT.at(path! {"appkey" => p.app, "giftId" => p.gift_id}).body(body! {"note" => p.note}).await?,
        ))
    }

    /// 撤销一笔 delivered 的赠送并从接收人处追回：会员扣掉还没走完的时长、功能解锁与装扮收回；通知双方。不可撤销，先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn store_revoke_gift(&self, Parameters(p): Parameters<RevokeGiftParams>) -> ToolResult {
        Ok(Reply(
            GIFT_REVOKE
                .at(path! {"appkey" => p.app, "giftId" => p.gift_id})
                .body(body! {"note" => p.note, "refundSender" => p.refund_sender})
                .await?,
        ))
    }

    /// 赠送风控策略（policy）、判据目录（catalog：每条判据的含义、阈值范围、可选处置）与推荐默认值（defaults）。改之前先看它。
    #[tool(meta = kind::read())]
    async fn store_gift_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(GIFT_POLICY.at(path! {"appkey" => p.app}).await?))
    }

    /// 保存赠送风控策略，立即对新的赠送生效。放宽判据（关掉、改为审核、调高上限）前先向用户确认。
    #[tool(meta = kind::write_idempotent())]
    async fn store_save_gift_policy(&self, Parameters(p): Parameters<SaveGiftPolicyParams>) -> ToolResult {
        let rules: Vec<Value> = p
            .rules
            .iter()
            .flatten()
            .map(|rule| {
                body! {
                    "key" => rule.key, "enabled" => rule.enabled, "action" => rule.action,
                    "threshold" => rule.threshold, "windowHours" => rule.window_hours,
                }
            })
            .collect();
        Ok(Reply(
            GIFT_POLICY_SAVE
                .at(path! {"appkey" => p.app})
                .body(body! {"enabled" => p.enabled, "rules" => rules})
                .await?,
        ))
    }
}

/// Python 的真值判断：null、false、0、空串、空数组、空对象为假。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64().is_some_and(|n| n != 0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}
