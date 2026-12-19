//! 会员：套餐、会员档位、功能标识目录、发放与预览、收回、权益判定、会员流水、试用领取、折算策略与折算记录。
//!
//! 权限：读接口需要 app:read，其余（含发放预览）需要 app:write。

use std::collections::BTreeMap;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Limit, Page, Reply, ToolError, ToolResult, UserId, kind};
use crate::{body, fail, path, q, routes};

routes! {
    PLANS = GET "/api/admin/apps/:appkey/vip/plans";
    PLAN_SAVE = POST "/api/admin/apps/:appkey/vip/plans";
    PLAN_DELETE = DELETE "/api/admin/apps/:appkey/vip/plans/:planId";
    TIERS = GET "/api/admin/apps/:appkey/vip/tiers";
    TIER_SAVE = POST "/api/admin/apps/:appkey/vip/tiers";
    TIER_DELETE = DELETE "/api/admin/apps/:appkey/vip/tiers/:tierId";
    FEATURES = GET "/api/admin/apps/:appkey/vip/features";
    FEATURE_SAVE = POST "/api/admin/apps/:appkey/vip/features";
    FEATURE_DELETE = DELETE "/api/admin/apps/:appkey/vip/features/:tag";
    GRANT = POST "/api/admin/apps/:appkey/vip/grant";
    GRANT_PREVIEW = POST "/api/admin/apps/:appkey/vip/grant/preview";
    REVOKE = POST "/api/admin/apps/:appkey/vip/revoke";
    ENTITLEMENT = GET "/api/admin/apps/:appkey/vip/entitlement";
    TRANSACTIONS = GET "/api/admin/apps/:appkey/vip/transactions";
    TRIAL_CLAIMS = GET "/api/admin/apps/:appkey/vip/trial/claims";
    TRIAL_CLAIM = POST "/api/admin/apps/:appkey/vip/trial/claims";
    TRIAL_RESET = DELETE "/api/admin/apps/:appkey/vip/trial/claims/:userId";
    CONVERSION_POLICY = GET "/api/admin/apps/:appkey/vip/conversion-policy";
    CONVERSION_POLICY_SAVE = PUT "/api/admin/apps/:appkey/vip/conversion-policy";
    CONVERSIONS = GET "/api/admin/apps/:appkey/vip/conversions";
}

/// 折算策略里可以修改的字段。
const POLICY_KEYS: [&str; 7] =
    ["owned", "upgrade", "perVipDay", "perFeatureDay", "perFeatureHour", "perLifetime", "restoreOnRevoke"];

/// 空串转 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// JSON 值的真假：null、false、0、空串、空数组、空对象为假。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64() != Some(0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

/// 套餐 ID：数字或数字字符串，缺失为 0。
fn id_of(item: &Value) -> i64 {
    match item.get("id") {
        Some(Value::Number(number)) => number.as_i64().unwrap_or(0),
        Some(Value::String(text)) => text.trim().parse().unwrap_or(0),
        _ => 0,
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PlansParams {
    pub app: AppRef,
    /// 只取这一个套餐的详情，留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub plan_id: Option<i64>,
    /// 只列上架中的套餐
    #[serde(default)]
    pub active_only: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SavePlanParams {
    pub app: AppRef,
    /// 要修改的套餐 ID；0 为新建
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub plan_id: i64,
    /// 套餐名称（新建必填）
    #[serde(default)]
    pub name: Option<String>,
    /// paid 付费 / trial 试用（试用价格须为 0，每个应用最多一个上架的试用套餐）；不传沿用原值，新建默认 paid
    #[serde(default)]
    #[schemars(extend("enum" = ["paid", "trial", null]))]
    pub kind: Option<String>,
    /// 永久套餐（不带时长）。只能在新建时指定，之后不能切换
    #[serde(default)]
    pub lifetime: Option<bool>,
    /// 仅试用套餐：同一设备只能领一次
    #[serde(default)]
    pub trial_device_limited: Option<bool>,
    /// 套餐卖的会员档位（vip_tiers）。新建时不传：功能完全相同的档位就并进去，否则按套餐名新建一个
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub tier_id: Option<i64>,
    /// 改的是所属档位的功能（同档位的套餐与全部在期会员一起变）；须已登记，不改留空
    #[serde(default)]
    pub features: Option<Vec<String>>,
    /// 时长（天）；非永久套餐新建必填
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub duration_days: Option<i64>,
    /// 金额（元，十进制字符串，如 "9.90"）
    #[serde(default)]
    #[schemars(pattern(r"^\d+(\.\d{1,2})?$"))]
    pub price: Option<String>,
    /// 金额（元，十进制字符串，如 "9.90"）
    #[serde(default)]
    #[schemars(pattern(r"^\d+(\.\d{1,2})?$"))]
    pub original_price: Option<String>,
    /// 购买时赠送的积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub bonus_integral: Option<i64>,
    /// 套餐说明
    #[serde(default)]
    pub description: Option<String>,
    /// 是否上架
    #[serde(default)]
    pub is_active: Option<bool>,
    /// 排序，小的在前
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetPlanActiveParams {
    pub app: AppRef,
    /// 套餐 ID（vip_plans 结果里的 id）
    #[schemars(range(min = 1))]
    pub plan_id: i64,
    /// true 上架 / false 下架
    pub active: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PlanParams {
    pub app: AppRef,
    /// 套餐 ID（vip_plans 结果里的 id）
    #[schemars(range(min = 1))]
    pub plan_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveTierParams {
    pub app: AppRef,
    /// 要修改的档位 ID；0 为新建
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub tier_id: i64,
    /// 档位名称（新建必填）
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 功能标识列表（须已在功能目录登记，见 vip_features）；不改留空，传空数组即清空
    #[serde(default)]
    pub features: Option<Vec<String>>,
    /// 补充权益标签（只用于会员页展示，与功能标识无关），每项 {label, detail?}：最多 12 个、label ≤ 16 字、detail ≤ 60 字；不改留空，传空数组即清空。AI 优惠标签由计费设置自动生成，不用手填
    #[serde(default)]
    pub perks: Option<Vec<BTreeMap<String, String>>>,
    /// 排序，小的在前
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteTierParams {
    pub app: AppRef,
    /// 会员档位 ID（vip_tiers 结果里的 id）
    #[schemars(range(min = 1))]
    pub tier_id: i64,
    /// 迁往的档位 ID：档位下还有套餐或在期会员时必填，套餐与全部开通记录改挂它
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub move_to: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveFeatureParams {
    pub app: AppRef,
    /// 功能标识：小写字母开头，可含数字、点、下划线、连字符，2–64 位。已存在即修改，否则新建；创建后不可改
    #[schemars(pattern(r"^[a-z][a-z0-9._-]{1,63}$"))]
    pub tag: String,
    /// 显示名称（新建时必填，修改时可省略）
    #[serde(default)]
    pub name: Option<String>,
    /// 说明
    #[serde(default)]
    pub description: Option<String>,
    /// 是否启用
    #[serde(default)]
    pub is_active: Option<bool>,
    /// 排序，小的在前
    #[serde(default)]
    pub sort_order: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteFeatureParams {
    pub app: AppRef,
    /// 要删除的功能标识
    #[schemars(length(min = 1))]
    pub tag: String,
}

/// 发放与预览共用的参数。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct GrantParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 按套餐发放：套餐 ID（试用套餐请用 vip_claim_trial）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub plan_id: Option<i64>,
    /// 按套餐发放的份数（时长 × 份数），默认 1；永久套餐只能 1 份
    #[serde(default)]
    #[schemars(range(min = 1, max = 100))]
    pub quantity: Option<i64>,
    /// 自定义发放：会员天数
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub days: Option<i64>,
    /// 自定义发放：发永久会员（days 忽略）
    #[serde(default)]
    pub lifetime: bool,
    /// 自定义发放归入的会员档位（vip_tiers），权益随档位变化。不传：永久会员归入应用的永久档位，限时的只带 features
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub tier_id: Option<i64>,
    /// 自定义发放时附带的功能标识（须已登记）；给了 tier_id 时是档位之外另给的
    #[serde(default)]
    pub features: Option<Vec<String>>,
    /// 发放原因（记入会员流水；自定义发放时也作为套餐名显示）
    #[serde(default)]
    pub reason: String,
    /// 额外赠送的积分
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub bonus_integral: Option<i64>,
    /// 这笔对他已是空的（永久会员已包含 / 已永久解锁）时：空为按应用折算策略，convert 折成积分，grant 照常发放
    #[serde(default)]
    #[schemars(extend("enum" = ["", "convert", "grant"]))]
    pub owned_policy: String,
    /// 发永久会员时被覆盖的存量（限时会员、限时功能等）：空为按应用折算策略，convert 折算为积分并结束存量，keep 保留
    #[serde(default)]
    #[schemars(extend("enum" = ["", "convert", "keep"]))]
    pub upgrade_policy: String,
}

impl GrantParams {
    /// 发放请求体：两种方式二选一，并检查参数组合。
    fn body(&self) -> Result<Value, ToolError> {
        let plan_id = self.plan_id.filter(|id| *id != 0);
        let days = self.days.filter(|d| *d != 0);
        let has_features = self.features.as_ref().is_some_and(|items| !items.is_empty());
        let has_tier = self.tier_id.is_some_and(|id| id != 0);
        if plan_id.is_none() && !self.lifetime && days.is_none() {
            fail!("需要 plan_id（按套餐发放）、days（自定义天数）或 lifetime=true（永久会员）之一");
        }
        if plan_id.is_some() && (days.is_some() || self.lifetime || has_features || has_tier) {
            fail!("按套餐发放时时长与权益取自套餐，不要同时给 days / lifetime / features / tier_id");
        }
        Ok(body! {
            "userId" => self.user_id, "planId" => self.plan_id, "quantity" => self.quantity, "days" => self.days,
            "lifetime" => self.lifetime.then_some(true), "tierId" => self.tier_id, "features" => self.features,
            "reason" => self.reason, "bonusIntegral" => self.bonus_integral,
            "ownedPolicy" => or_none(&self.owned_policy), "upgradePolicy" => or_none(&self.upgrade_policy),
        })
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RevokeParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 从限时会员到期时间往回扣的天数；扣过此刻即立即结束
    #[serde(default)]
    #[schemars(range(min = 1, max = 36500))]
    pub days: Option<i64>,
    /// 取消永久会员（作废全部仍生效的永久开通，days 忽略）
    #[serde(default)]
    pub lifetime: bool,
    /// 收回原因（记入会员流水）
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RecordsParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TrialClaimsParams {
    pub app: AppRef,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveConversionPolicyParams {
    pub app: AppRef,
    /// 已拥有的权益被发放时：convert 折算为积分 / grant 照常发放
    #[serde(default)]
    #[schemars(extend("enum" = ["convert", "grant", null]))]
    pub owned: Option<String>,
    /// 开通永久会员时被覆盖的存量：convert 折算为积分并结束存量 / keep 保留
    #[serde(default)]
    #[schemars(extend("enum" = ["convert", "keep", null]))]
    pub upgrade: Option<String>,
    /// 会员每 1 天折多少积分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000))]
    pub per_vip_day: Option<i64>,
    /// 限时功能解锁 / 免广告时长每 1 天折多少积分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000))]
    pub per_feature_day: Option<i64>,
    /// 功能使用时长每 60 分钟折多少积分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000))]
    pub per_feature_hour: Option<i64>,
    /// 已包含的永久套餐 / 已永久解锁的功能再被发放时给的固定积分
    #[serde(default)]
    #[schemars(range(min = 0, max = 1_000_000))]
    pub per_lifetime: Option<i64>,
    /// 取消或退款永久会员时，还回开通时折掉的存量并收回折给的积分
    #[serde(default)]
    pub restore_on_revoke: Option<bool>,
}

#[tool_router(router = vip_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 套餐 ──

    /// 会员套餐列表（含下架的）：名称、类型（paid / trial）、是否永久、时长、价格、赠送积分、功能标识、上架状态。给 plan_id 返回单个套餐。
    #[tool(meta = kind::read())]
    async fn vip_plans(&self, Parameters(p): Parameters<PlansParams>) -> ToolResult {
        let items = match PLANS.at(path! {"appkey" => p.app}).await? {
            Value::Array(items) => items,
            _ => Vec::new(),
        };
        if let Some(plan_id) = p.plan_id {
            if let Some(found) = items.iter().find(|item| id_of(item) == plan_id) {
                return Ok(Reply(found.clone()));
            }
            fail!("找不到 ID 为 {plan_id} 的套餐，请先用 vip_plans 核对");
        }
        let items: Vec<Value> = if p.active_only {
            items.into_iter().filter(|item| item.get("isActive").is_some_and(truthy)).collect()
        } else {
            items
        };
        Ok(Reply(Value::Array(items)))
    }

    /// 新建或修改会员套餐。plan_id 为 0 时新建（需 name、price，非永久还需 duration_days）；修改时只传要改的字段。
    ///
    /// 权益属于会员档位，套餐只是档位的售卖规格：改价格、时长只影响之后的购买；改 tier_id 只影响之后的售卖；
    /// 传 features 改的是档位的功能，对该档位全部在期会员立即生效。重新上架删掉的套餐时，用 tier_id 选回原档位。
    #[tool(meta = kind::write())]
    async fn vip_save_plan(&self, Parameters(p): Parameters<SavePlanParams>) -> ToolResult {
        if p.plan_id == 0 {
            if p.name.as_deref().unwrap_or_default().trim().is_empty() {
                fail!("新建套餐需要 name");
            }
            if p.price.is_none() {
                fail!("新建套餐需要 price（0 元也要显式填 \"0\"）");
            }
            if p.lifetime != Some(true) && p.duration_days.is_none() {
                fail!("新建非永久套餐需要 duration_days");
            }
        }
        Ok(Reply(
            PLAN_SAVE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "id" => p.plan_id, "name" => p.name, "kind" => p.kind, "lifetime" => p.lifetime,
                    "trialDeviceLimited" => p.trial_device_limited, "tierId" => p.tier_id, "features" => p.features,
                    "durationDays" => p.duration_days, "price" => p.price, "originalPrice" => p.original_price,
                    "bonusIntegral" => p.bonus_integral, "description" => p.description, "isActive" => p.is_active,
                    "sortOrder" => p.sort_order,
                })
                .await?,
        ))
    }

    /// 上架或下架一个套餐。下架后用户端不再展示、不能购买，已开通的会员不受影响；可随时重新上架。
    #[tool(meta = kind::write_idempotent())]
    async fn vip_set_plan_active(&self, Parameters(p): Parameters<SetPlanActiveParams>) -> ToolResult {
        Ok(Reply(PLAN_SAVE.at(path! {"appkey" => p.app}).body(json!({"id": p.plan_id, "isActive": p.active})).await?))
    }

    /// 删除会员套餐（不可恢复）。已开通的会员仍在原档位、权益不变。只想停售请用 vip_set_plan_active 下架。执行前先向用户确认套餐名称与 ID。
    #[tool(meta = kind::destructive())]
    async fn vip_delete_plan(&self, Parameters(p): Parameters<PlanParams>) -> ToolResult {
        Ok(Reply(PLAN_DELETE.at(path! {"appkey" => p.app, "planId" => p.plan_id}).await?))
    }

    // ── 会员档位 ──

    /// 会员档位：权益的唯一来源。每个档位的功能、卖它的套餐、在期会员数（含永久）、是否永久会员默认档位。
    ///
    /// 每段会员期记的是档位，权益按档位当前的功能算；删套餐、重新上架、调价都不影响已开通的会员。
    #[tool(meta = kind::read())]
    async fn vip_tiers(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(TIERS.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建或修改会员档位。改 features 即对档位下全部在期会员立即生效（卖这个档位的套餐一起变），修改前先向用户说明影响人数（vip_tiers 的 members）。perks 只是展示用的补充权益标签。
    #[tool(meta = kind::write())]
    async fn vip_save_tier(&self, Parameters(p): Parameters<SaveTierParams>) -> ToolResult {
        if p.tier_id == 0 && p.name.as_deref().unwrap_or_default().trim().is_empty() {
            fail!("新建档位需要 name");
        }
        Ok(Reply(
            TIER_SAVE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "id" => p.tier_id, "name" => p.name, "description" => p.description, "features" => p.features,
                    "perks" => p.perks, "sortOrder" => p.sort_order,
                })
                .await?,
        ))
    }

    /// 删除会员档位（不可恢复）。档位下还有套餐或在期会员时必须给 move_to，否则报 40996；迁移后这些会员按目标档位的功能算。执行前向用户确认档位、迁往目标与影响人数。
    #[tool(meta = kind::destructive())]
    async fn vip_delete_tier(&self, Parameters(p): Parameters<DeleteTierParams>) -> ToolResult {
        Ok(Reply(
            TIER_DELETE.at(path! {"appkey" => p.app, "tierId" => p.tier_id}).query(q! {"moveTo" => p.move_to}).await?,
        ))
    }

    // ── 功能标识目录 ──

    /// 会员功能标识目录：每个标识的 tag、名称、说明、启用状态与排序。套餐、功能解锁、抽奖与激励广告引用的功能都要先在这里登记。
    #[tool(meta = kind::read())]
    async fn vip_features(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(FEATURES.at(path! {"appkey" => p.app}).await?))
    }

    /// 新建或修改一个会员功能标识（按 tag 定位）。只传要改的字段。
    #[tool(meta = kind::write())]
    async fn vip_save_feature(&self, Parameters(p): Parameters<SaveFeatureParams>) -> ToolResult {
        Ok(Reply(
            FEATURE_SAVE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "tag" => p.tag, "name" => p.name, "description" => p.description, "isActive" => p.is_active,
                    "sortOrder" => p.sort_order,
                })
                .await?,
        ))
    }

    /// 删除功能标识（不可恢复）。引用它的套餐会随之失去这一项权益，返回的 affectedPlans 是受影响的套餐数。执行前先向用户确认；只想停用请用 vip_save_feature 设 is_active=false。
    #[tool(meta = kind::destructive())]
    async fn vip_delete_feature(&self, Parameters(p): Parameters<DeleteFeatureParams>) -> ToolResult {
        Ok(Reply(FEATURE_DELETE.at(path! {"appkey" => p.app, "tag" => p.tag}).await?))
    }

    // ── 发放与收回 ──

    /// 发放会员前的预览（不落账、不改任何数据）：这一笔对他是否已拥有、会不会被折成积分、折多少；发永久会员时他原有存量会怎样。
    ///
    /// 参数与 vip_grant 完全相同。需要 app:write 权限。
    #[tool(meta = kind::write_idempotent())]
    async fn vip_grant_preview(&self, Parameters(p): Parameters<GrantParams>) -> ToolResult {
        let payload = p.body()?;
        Ok(Reply(GRANT_PREVIEW.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 给用户发放会员（不收费）。两种方式二选一：plan_id 按套餐发放；或 days / lifetime 自定义发放，可附带功能标识。
    ///
    /// 立即生效并记入会员流水；对已拥有的权益可能按折算策略折成积分，发永久会员可能结束并折算原有存量。
    /// 发错了只能用 vip_revoke 扣回（赠送的积分不会自动收回）。执行前先调 vip_grant_preview 预览，并向用户复述用户、时长与折算结论后再执行。
    #[tool(meta = kind::write())]
    async fn vip_grant(&self, Parameters(p): Parameters<GrantParams>) -> ToolResult {
        let payload = p.body()?;
        Ok(Reply(GRANT.at(path! {"appkey" => p.app}).body(payload).await?))
    }

    /// 收回会员：扣减限时会员天数，或取消永久会员。只收权益不退钱（付过款的请走订单退款）。
    ///
    /// 取消永久会员时，若折算策略开启了 restoreOnRevoke，会还回开通时折掉的存量并收回折给的积分。不可撤销，执行前务必向用户确认。
    #[tool(meta = kind::destructive())]
    async fn vip_revoke(&self, Parameters(p): Parameters<RevokeParams>) -> ToolResult {
        if !p.lifetime && p.days.is_none_or(|d| d == 0) {
            fail!("需要 days（扣减天数）或 lifetime=true（取消永久会员）");
        }
        let days = if p.lifetime { None } else { p.days };
        Ok(Reply(
            REVOKE
                .at(path! {"appkey" => p.app})
                .body(body! {"userId" => p.user_id, "lifetime" => p.lifetime, "days" => days, "reason" => p.reason})
                .await?,
        ))
    }

    // ── 判定与记录 ──

    /// 用户当前的会员权益判定：是不是会员、是否永久、到期时间、拥有的功能（含功能解锁）。与用户端 /vip/status 同一个判定入口。
    #[tool(meta = kind::read())]
    async fn vip_entitlement(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(ENTITLEMENT.at(path! {"appkey" => p.app}).query(q! {"userId" => p.user_id}).await?))
    }

    /// 会员流水：购买、管理员发放、扣减、取消永久、试用、折算等每一笔开通记录。
    #[tool(meta = kind::read())]
    async fn vip_transactions(&self, Parameters(p): Parameters<RecordsParams>) -> ToolResult {
        Ok(Reply(
            TRANSACTIONS
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 折算记录：已拥有发放折成积分、开通永久时存量折算、取消永久时还回的每一笔。
    #[tool(meta = kind::read())]
    async fn vip_conversions(&self, Parameters(p): Parameters<RecordsParams>) -> ToolResult {
        Ok(Reply(
            CONVERSIONS
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    // ── 试用 ──

    /// 试用领取记录与汇总（领取人数等）。
    #[tool(meta = kind::read())]
    async fn vip_trial_claims(&self, Parameters(p): Parameters<TrialClaimsParams>) -> ToolResult {
        Ok(Reply(TRIAL_CLAIMS.at(path! {"appkey" => p.app}).query(q! {"page" => p.page, "limit" => p.limit}).await?))
    }

    /// 代用户领取试用会员（按应用上架中的试用套餐，占用他的试用资格）。需要应用已配置上架的试用套餐。
    #[tool(meta = kind::write())]
    async fn vip_claim_trial(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(TRIAL_CLAIM.at(path! {"appkey" => p.app}).body(json!({"userId": p.user_id})).await?))
    }

    /// 恢复用户的试用资格（删除他的试用领取记录，之后可以再领一次）。已开通的试用时长不受影响。执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn vip_reset_trial(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(TRIAL_RESET.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    // ── 折算策略 ──

    /// 应用的会员折算策略（policy）、两种处理方式的可选项与说明（ownedModes / upgradeModes）以及默认值（defaults）。
    #[tool(meta = kind::read())]
    async fn vip_conversion_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CONVERSION_POLICY.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改会员折算策略。只传要改的字段，其余沿用当前值（后端是整体覆盖，这里先读后合并）。
    ///
    /// 影响之后所有入口（购买、卡密、抽奖、激励广告、管理员发放等）的折算结果，已发生的折算不受影响。
    #[tool(meta = kind::write())]
    async fn vip_save_conversion_policy(&self, Parameters(p): Parameters<SaveConversionPolicyParams>) -> ToolResult {
        let current = CONVERSION_POLICY.at(path! {"appkey" => p.app}).await?;
        // 现值：policy 为空时退回 defaults
        let policy = [current.get("policy"), current.get("defaults")]
            .into_iter()
            .flatten()
            .find(|value| truthy(value))
            .and_then(Value::as_object)
            .cloned()
            .unwrap_or_default();
        let mut merged = Map::new();
        for key in POLICY_KEYS {
            if let Some(value) = policy.get(key) {
                merged.insert(key.into(), value.clone());
            }
        }
        let patch = body! {
            "owned" => p.owned, "upgrade" => p.upgrade, "perVipDay" => p.per_vip_day,
            "perFeatureDay" => p.per_feature_day, "perFeatureHour" => p.per_feature_hour,
            "perLifetime" => p.per_lifetime, "restoreOnRevoke" => p.restore_on_revoke,
        };
        if let Value::Object(patch) = patch {
            merged.extend(patch);
        }
        Ok(Reply(CONVERSION_POLICY_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }
}
