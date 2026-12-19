//! 卡密：批次生成 / 导入 / 补发 / 提卡 / 启停 / 删除、单卡调整与作废恢复、设备解绑、管理员代兑、核销记录、统计与目录。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Page, Reply, ToolResult, kind, non_empty, require_one};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/card-keys/catalog";
    STATS = GET "/api/admin/apps/:appkey/card-keys/stats";
    BATCHES = GET "/api/admin/apps/:appkey/card-keys/batches";
    BATCH = GET "/api/admin/apps/:appkey/card-keys/batches/:batchId";
    BATCH_CREATE = POST "/api/admin/apps/:appkey/card-keys/batches";
    BATCH_UPDATE = PUT "/api/admin/apps/:appkey/card-keys/batches/:batchId";
    BATCH_STATUS = PUT "/api/admin/apps/:appkey/card-keys/batches/:batchId/status";
    BATCH_DELETE = DELETE "/api/admin/apps/:appkey/card-keys/batches/:batchId";
    BATCH_APPEND = POST "/api/admin/apps/:appkey/card-keys/batches/:batchId/append";
    BATCH_EXTRACT = POST "/api/admin/apps/:appkey/card-keys/batches/:batchId/extract";
    CODES = GET "/api/admin/apps/:appkey/card-keys/codes";
    CODE = GET "/api/admin/apps/:appkey/card-keys/codes/:cardId";
    CODE_UPDATE = PUT "/api/admin/apps/:appkey/card-keys/codes/:cardId";
    CODES_DISABLE = POST "/api/admin/apps/:appkey/card-keys/codes/disable";
    CODES_RESTORE = POST "/api/admin/apps/:appkey/card-keys/codes/restore";
    CODES_DELETE = POST "/api/admin/apps/:appkey/card-keys/codes/delete";
    CODES_DISTRIBUTE = POST "/api/admin/apps/:appkey/card-keys/codes/distribute";
    DEVICES = GET "/api/admin/apps/:appkey/card-keys/codes/:cardId/devices";
    DEVICES_RESET = DELETE "/api/admin/apps/:appkey/card-keys/codes/:cardId/devices";
    DEVICE_UNBIND = DELETE "/api/admin/apps/:appkey/card-keys/codes/:cardId/devices/:deviceId";
    REDEMPTIONS = GET "/api/admin/apps/:appkey/card-keys/redemptions";
    REDEEM = POST "/api/admin/apps/:appkey/card-keys/redeem";
}

/// 修改批次时从现有配置里沿用的字段（后端整体覆盖）。
const BATCH_FIELDS: [&str; 10] = [
    "name",
    "remark",
    "channel",
    "faceValue",
    "rewards",
    "perUserLimit",
    "audience",
    "startsAt",
    "validUntil",
    "selfUnbindLimit",
];

/// 一项卡密权益。取值字段由权益类型决定（见 cardkey_catalog）。
#[derive(Debug, Deserialize, JsonSchema)]
pub struct Reward {
    /// vip_plan 会员套餐（ref_id）/ vip_days 会员天数 / feature 功能解锁（feature + amount 天，0 为永久）/ integral 积分 / experience 经验 / balance 余额（money）/ lottery_draws 抽奖次数 / license_days 续费卡：顺延名下授权卡天数 / device_slots 授权卡设备位 / number_change 改号卡（amount 张）/ number_ticket 靓号券（amount 张 + ref_id 等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount 次）/ number_boost 冷却加速卡（amount 张）/ coupon 优惠券（ref_id 券编号 + amount 张，1–20）
    #[serde(rename = "type")]
    #[schemars(extend("enum" = ["vip_plan", "vip_days", "feature", "integral", "experience", "balance", "lottery_draws", "license_days", "device_slots", "number_change", "number_ticket", "number_draw", "number_boost", "coupon"]))]
    pub kind: String,
    /// 数量（天数 / 点数 / 次数 / 设备位）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub amount: Option<i64>,
    /// 余额金额（十进制字符串，如 "10.00"）
    #[serde(default)]
    pub money: Option<String>,
    /// 会员套餐 ID（vip_plan 用）；number_ticket 时为靓号券等级 1–4
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub ref_id: Option<i64>,
    /// 功能标识（feature 用）
    #[serde(default)]
    pub feature: Option<String>,
}

impl Reward {
    fn payload(&self) -> Value {
        body! {
            "type" => self.kind, "amount" => self.amount, "money" => self.money,
            "refId" => self.ref_id, "feature" => self.feature,
        }
    }
}

fn rewards_payload(items: &Option<Vec<Reward>>) -> Option<Vec<Value>> {
    items.as_ref().map(|items| items.iter().map(Reward::payload).collect())
}

fn default_page_limit() -> i64 {
    20
}

fn default_stats_days() -> i64 {
    30
}

// ── 目录与统计 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CatalogParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 核销趋势的天数
    #[serde(default = "default_stats_days")]
    #[schemars(range(min = 1, max = 365))]
    pub days: i64,
    /// 切日时区（IANA），留空用服务器默认
    #[serde(default)]
    pub tz: String,
}

// ── 批次 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchesParams {
    pub app: AppRef,
    /// 按批次名称 / 备注 / 渠道搜索
    #[serde(default)]
    pub keyword: String,
    /// login 授权卡 / redeem 兑换卡，空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "login", "redeem"]))]
    pub kind: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchParams {
    pub app: AppRef,
    /// 批次 ID（cardkey_batches 结果里的 id）
    #[schemars(range(min = 1))]
    pub batch_id: i64,
}

pub type DeleteBatchParams = BatchParams;

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GenerateParams {
    pub app: AppRef,
    /// 批次名称
    #[schemars(length(min = 1))]
    pub name: String,
    /// login 授权卡（卡即登录凭证）/ redeem 兑换卡（给已登录用户发权益）
    #[schemars(extend("enum" = ["login", "redeem"]))]
    pub kind: String,
    /// 生成张数（1-10000）；导入时不填
    #[serde(default)]
    #[schemars(range(min = 1, max = 10000))]
    pub count: Option<i64>,
    /// 导入已有卡面（给了就按导入处理，count 与卡面格式不生效）
    #[serde(default)]
    #[schemars(length(max = 10000))]
    pub codes: Option<Vec<String>>,
    /// 权益清单（兑换卡必填，授权卡可附带首登权益），最多 8 项
    #[serde(default)]
    #[schemars(length(max = 8))]
    pub rewards: Option<Vec<Reward>>,
    /// 备注
    #[serde(default)]
    pub remark: Option<String>,
    /// 卡面前缀（大写字母与数字，如 VIP）
    #[serde(default)]
    #[schemars(length(max = 16))]
    pub code_prefix: Option<String>,
    /// 随机段数，默认 4
    #[serde(default)]
    #[schemars(range(min = 1, max = 8))]
    pub segments: Option<i64>,
    /// 每段位数，默认 4
    #[serde(default)]
    #[schemars(range(min = 3, max = 12))]
    pub segment_length: Option<i64>,
    /// 卡面字符集：safe 去掉易混字符（默认）/ digits 纯数字 / letters 纯字母
    #[serde(default)]
    #[schemars(extend("enum" = ["safe", "digits", "letters", null]))]
    pub charset: Option<String>,
    /// 授权卡可绑设备数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_devices: Option<i64>,
    /// 每张可被多少人各用一次：1 为一卡一用，大于 1 为活动码
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub max_uses: Option<i64>,
    /// 这一批每人限兑张数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub per_user_limit: Option<i64>,
    /// 领取对象：all / vip 仅会员 / non_vip 仅非会员
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", "non_vip", null]))]
    pub audience: Option<String>,
    /// 生效时间（ISO 8601），之前不能兑换 / 激活
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 有效期：permanent 永久 / fixed_until 统一到期（valid_until）/ days_from_first_use 首次使用起 validity_days 天
    #[serde(default)]
    #[schemars(extend("enum" = ["permanent", "fixed_until", "days_from_first_use", null]))]
    pub validity_mode: Option<String>,
    /// 首次使用起有效天数（days_from_first_use 用）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub validity_days: Option<i64>,
    /// 统一到期时间（ISO 8601，fixed_until 用）
    #[serde(default)]
    pub valid_until: Option<String>,
    /// 每 30 天允许用户自助解绑设备的次数，0 为不允许
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub self_unbind_limit: Option<i64>,
    /// 渠道（如 淘宝店 / 代理商 A）
    #[serde(default)]
    pub channel: Option<String>,
    /// 面值（十进制字符串，用于统计）
    #[serde(default)]
    pub face_value: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateBatchParams {
    pub app: AppRef,
    /// 批次 ID（cardkey_batches 结果里的 id）
    #[schemars(range(min = 1))]
    pub batch_id: i64,
    /// 批次名称
    #[serde(default)]
    #[schemars(length(min = 1))]
    pub name: Option<String>,
    /// 备注
    #[serde(default)]
    pub remark: Option<String>,
    /// 渠道
    #[serde(default)]
    pub channel: Option<String>,
    /// 面值（十进制字符串）
    #[serde(default)]
    pub face_value: Option<String>,
    /// 新的权益清单（整体替换，只影响之后的核销）
    #[serde(default)]
    #[schemars(length(max = 8))]
    pub rewards: Option<Vec<Reward>>,
    /// 每人限兑张数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub per_user_limit: Option<i64>,
    /// 领取对象
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", "non_vip", null]))]
    pub audience: Option<String>,
    /// 生效时间（ISO 8601）
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 统一到期时间（ISO 8601，同步改这一批里还没用过的卡）
    #[serde(default)]
    pub valid_until: Option<String>,
    /// 每 30 天自助解绑次数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub self_unbind_limit: Option<i64>,
    /// 要清空的时间字段
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["starts_at", "valid_until"]}))]
    pub clear: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppendParams {
    pub app: AppRef,
    /// 批次 ID（cardkey_batches 结果里的 id）
    #[schemars(range(min = 1))]
    pub batch_id: i64,
    /// 补发张数
    #[schemars(range(min = 1, max = 10000))]
    pub count: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExtractParams {
    pub app: AppRef,
    /// 批次 ID（cardkey_batches 结果里的 id）
    #[schemars(range(min = 1))]
    pub batch_id: i64,
    /// 提取张数
    #[schemars(range(min = 1, max = 10000))]
    pub count: i64,
    /// 提取备注（交给了哪个渠道）
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetBatchStatusParams {
    pub app: AppRef,
    /// 批次 ID（cardkey_batches 结果里的 id）
    #[schemars(range(min = 1))]
    pub batch_id: i64,
    /// 启用或停用整批
    pub enabled: bool,
}

// ── 单卡 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListParams {
    pub app: AppRef,
    /// 只看某个批次
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub batch_id: Option<i64>,
    /// 只看绑定 / 兑换过的用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// unused 未用 / active 授权中 / used 已用完 / disabled 已作废 / expired 已过期；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "unused", "active", "used", "disabled", "expired"]))]
    pub status: String,
    /// 卡密形态
    #[serde(default)]
    #[schemars(extend("enum" = ["", "login", "redeem"]))]
    pub kind: String,
    /// 按卡面 / 备注搜索
    #[serde(default)]
    pub keyword: String,
    /// yes 只看已提取 / no 只看未提取
    #[serde(default)]
    #[schemars(extend("enum" = ["", "yes", "no"]))]
    pub distributed: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_page_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    pub app: AppRef,
    /// 卡密 ID（cardkey_list 结果里的 id，不是卡面）
    #[schemars(range(min = 1))]
    pub card_id: i64,
    /// 同时取这张卡绑定的设备
    #[serde(default)]
    pub include_devices: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateParams {
    pub app: AppRef,
    /// 卡密 ID（cardkey_list 结果里的 id，不是卡面）
    #[schemars(range(min = 1))]
    pub card_id: i64,
    /// 备注（传空串清空）
    #[serde(default)]
    pub remark: Option<String>,
    /// 可绑设备数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_devices: Option<i64>,
    /// 到期时间调整：extend 延长 extend_days 天 / set 设为 expires_at / permanent 改为永久；空为不改
    #[serde(default)]
    #[schemars(extend("enum" = ["", "extend", "set", "permanent"]))]
    pub expiry_action: String,
    /// 延长天数（extend 用，从原到期与现在较晚者起算）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub extend_days: Option<i64>,
    /// 新的到期时间（ISO 8601，set 用）
    #[serde(default)]
    pub expires_at: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DisableParams {
    pub app: AppRef,
    /// 卡密 ID 列表（按选中的卡执行，不按筛选条件）
    #[schemars(length(min = 1, max = 1000), extend("items" = {"type": "integer", "minimum": 1}))]
    pub ids: Vec<i64>,
    /// 作废原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RestoreParams {
    pub app: AppRef,
    /// 卡密 ID 列表（按选中的卡执行，不按筛选条件）
    #[schemars(length(min = 1, max = 1000), extend("items" = {"type": "integer", "minimum": 1}))]
    pub ids: Vec<i64>,
    /// 恢复原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteParams {
    pub app: AppRef,
    /// 卡密 ID 列表（按选中的卡执行，不按筛选条件）
    #[schemars(length(min = 1, max = 1000), extend("items" = {"type": "integer", "minimum": 1}))]
    pub ids: Vec<i64>,
    /// 删除原因
    #[serde(default)]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DistributeParams {
    pub app: AppRef,
    /// 卡密 ID 列表（按选中的卡执行，不按筛选条件）
    #[schemars(length(min = 1, max = 1000), extend("items" = {"type": "integer", "minimum": 1}))]
    pub ids: Vec<i64>,
    /// true 标记为已提取（交给渠道）/ false 取消标记
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub distributed: bool,
    /// 备注
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UnbindDevicesParams {
    pub app: AppRef,
    /// 卡密 ID（cardkey_list 结果里的 id，不是卡面）
    #[schemars(range(min = 1))]
    pub card_id: i64,
    /// 要解绑的设备标识；留空则清空这张卡的全部设备
    #[serde(default)]
    pub device_id: String,
}

// ── 核销 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RedemptionsParams {
    pub app: AppRef,
    /// 只看某个批次
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub batch_id: Option<i64>,
    /// 只看某张卡
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub card_id: Option<i64>,
    /// 只看某个用户
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// redeem 用户兑换 / login 卡密登录 / admin 管理员代兑；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "redeem", "login", "admin"]))]
    pub source: String,
    /// 按卡面 / 账号搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub from_time: IsoTime,
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_page_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RedeemParams {
    pub app: AppRef,
    /// 卡面
    #[schemars(length(min = 1))]
    pub code: String,
    /// 替哪个用户兑换（管理端用户 ID），与 account 二选一
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 替哪个账号兑换，与 user_id 二选一
    #[serde(default)]
    pub account: String,
}

#[tool_router(router = cardkey_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 目录与统计 ──

    /// 卡密表单目录：权益类型与取值形态、卡面字符集、有效期模式、领取对象、可选套餐与功能标识。生成批次前先看它。
    #[tool(meta = kind::read())]
    async fn cardkey_catalog(&self, Parameters(p): Parameters<CatalogParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 卡密统计：总量、可用、已提取、有效授权、面值（发出 / 已用）、按天核销趋势、来源分布与热门批次。
    #[tool(meta = kind::read())]
    async fn cardkey_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days, "tz" => p.tz}).await?))
    }

    // ── 批次 ──

    /// 卡密批次列表（随行带核销进度：总数、未用、已用、作废、过期、已提取）。
    #[tool(meta = kind::read())]
    async fn cardkey_batches(&self, Parameters(p): Parameters<BatchesParams>) -> ToolResult {
        Ok(Reply(BATCHES.at(path! {"appkey" => p.app}).query(q! {"keyword" => p.keyword, "kind" => p.kind}).await?))
    }

    /// 单个批次的完整配置与进度。
    #[tool(meta = kind::read())]
    async fn cardkey_batch(&self, Parameters(p): Parameters<BatchParams>) -> ToolResult {
        Ok(Reply(BATCH.at(path! {"appkey" => p.app, "batchId" => p.batch_id}).await?))
    }

    /// 生成一批卡密，或给 codes 导入已有卡面。生成后的卡立即可用（批次默认启用），用 cardkey_extract 取卡面交给渠道。
    #[tool(meta = kind::write())]
    async fn cardkey_generate(&self, Parameters(p): Parameters<GenerateParams>) -> ToolResult {
        let codes = p.codes.clone().filter(|codes| !codes.is_empty());
        if codes.is_none() && p.count.is_none() {
            fail!("生成需要 count（1-10000），导入需要 codes");
        }
        let count = if codes.is_some() { None } else { p.count };
        Ok(Reply(
            BATCH_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "name" => p.name, "kind" => p.kind, "remark" => p.remark, "count" => count, "codes" => codes,
                    "codePrefix" => p.code_prefix, "segments" => p.segments, "segmentLength" => p.segment_length,
                    "charset" => p.charset, "rewards" => rewards_payload(&p.rewards), "maxDevices" => p.max_devices,
                    "maxUses" => p.max_uses, "perUserLimit" => p.per_user_limit, "audience" => p.audience,
                    "startsAt" => p.starts_at, "validityMode" => p.validity_mode, "validityDays" => p.validity_days,
                    "validUntil" => p.valid_until, "selfUnbindLimit" => p.self_unbind_limit, "channel" => p.channel,
                    "faceValue" => p.face_value,
                })
                .await?,
        ))
    }

    /// 修改批次（卡面格式、形态、有效期模式、单卡设备数不能改）。只传要改的字段：后端整体覆盖，这里先读批次再合并。
    #[tool(meta = kind::write())]
    async fn cardkey_update_batch(&self, Parameters(p): Parameters<UpdateBatchParams>) -> ToolResult {
        let current = BATCH.at(path! {"appkey" => p.app, "batchId" => p.batch_id}).await?;
        let mut merged = Map::new();
        for key in BATCH_FIELDS {
            if let Some(value) = current.get(key).filter(|value| !value.is_null()) {
                merged.insert(key.into(), value.clone());
            }
        }
        let changes = body! {
            "name" => p.name, "remark" => p.remark, "channel" => p.channel, "faceValue" => p.face_value,
            "rewards" => rewards_payload(&p.rewards), "perUserLimit" => p.per_user_limit, "audience" => p.audience,
            "startsAt" => p.starts_at, "validUntil" => p.valid_until, "selfUnbindLimit" => p.self_unbind_limit,
        };
        if let Value::Object(changes) = changes {
            merged.extend(changes);
        }
        for field in p.clear.iter().flatten() {
            let key = if field == "starts_at" { "startsAt" } else { "validUntil" };
            merged.remove(key);
        }
        if let Some(Value::Number(number)) = merged.get("faceValue") {
            let text = number.to_string();
            merged.insert("faceValue".into(), Value::String(text));
        }
        Ok(Reply(BATCH_UPDATE.at(path! {"appkey" => p.app, "batchId" => p.batch_id}).body(merged).await?))
    }

    /// 按原批次的前缀、段数、字符集再生成 N 张卡（批次总数随之增加）。导入的批次没有格式，不能补发。
    #[tool(meta = kind::write())]
    async fn cardkey_append(&self, Parameters(p): Parameters<AppendParams>) -> ToolResult {
        Ok(Reply(
            BATCH_APPEND.at(path! {"appkey" => p.app, "batchId" => p.batch_id}).body(json!({"count": p.count})).await?,
        ))
    }

    /// 提卡：取出 N 张未使用、未提取、未过期的卡并标记为已提取，卡面随结果返回（交给渠道）。卡面是可兑换的凭证，注意保密。
    #[tool(meta = kind::write())]
    async fn cardkey_extract(&self, Parameters(p): Parameters<ExtractParams>) -> ToolResult {
        Ok(Reply(
            BATCH_EXTRACT
                .at(path! {"appkey" => p.app, "batchId" => p.batch_id})
                .body(json!({"count": p.count, "note": p.note}))
                .await?,
        ))
    }

    /// 启用 / 停用整个批次（停用后整批不能兑换或登录，单卡状态不变，可随时恢复）。
    #[tool(meta = kind::write_idempotent())]
    async fn cardkey_set_batch_status(&self, Parameters(p): Parameters<SetBatchStatusParams>) -> ToolResult {
        Ok(Reply(
            BATCH_STATUS
                .at(path! {"appkey" => p.app, "batchId" => p.batch_id})
                .body(json!({"enabled": p.enabled}))
                .await?,
        ))
    }

    /// 删除批次及其全部卡（不可恢复）。只能删从没被用过的批次（否则 40982，请改为停用）。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn cardkey_delete_batch(&self, Parameters(p): Parameters<DeleteBatchParams>) -> ToolResult {
        Ok(Reply(BATCH_DELETE.at(path! {"appkey" => p.app, "batchId" => p.batch_id}).await?))
    }

    // ── 单卡 ──

    /// 卡密列表（卡面、状态、使用次数、绑定用户、到期时间、是否已提取）。
    #[tool(meta = kind::read())]
    async fn cardkey_list(&self, Parameters(p): Parameters<ListParams>) -> ToolResult {
        Ok(Reply(
            CODES
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "batchId" => p.batch_id, "userId" => p.user_id, "status" => p.status, "kind" => p.kind,
                    "keyword" => p.keyword, "distributed" => p.distributed, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 单张卡密的详情（所属批次、权益、绑定用户、核销记录），可附带绑定设备列表。
    #[tool(meta = kind::read())]
    async fn cardkey_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let mut result = Map::new();
        result.insert("card".into(), CODE.at(path! {"appkey" => p.app, "cardId" => p.card_id}).await?);
        if p.include_devices {
            result.insert("devices".into(), DEVICES.at(path! {"appkey" => p.app, "cardId" => p.card_id}).await?);
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 调整单张卡：备注、可绑设备数、到期时间。只传要改的字段。
    #[tool(meta = kind::write())]
    async fn cardkey_update(&self, Parameters(p): Parameters<UpdateParams>) -> ToolResult {
        if p.expiry_action == "extend" && p.extend_days.is_none() {
            fail!("expiry_action=extend 需要 extend_days");
        }
        if p.expiry_action == "set" && p.expires_at.as_deref().is_none_or(str::is_empty) {
            fail!("expiry_action=set 需要 expires_at");
        }
        if p.remark.is_none() && p.max_devices.is_none() && p.expiry_action.is_empty() {
            fail!("需要 remark / max_devices / expiry_action 之一");
        }
        Ok(Reply(
            CODE_UPDATE
                .at(path! {"appkey" => p.app, "cardId" => p.card_id})
                .body(body! {
                    "remark" => p.remark, "maxDevices" => p.max_devices, "expiryAction" => non_empty(&p.expiry_action),
                    "extendDays" => p.extend_days, "expiresAt" => p.expires_at,
                })
                .await?,
        ))
    }

    /// 作废选中的卡（作废后不能兑换 / 登录，已核销的卡不参与）。可用 cardkey_restore 恢复，但作废期间用户会被拒绝。先确认。
    #[tool(meta = kind::destructive())]
    async fn cardkey_disable(&self, Parameters(p): Parameters<DisableParams>) -> ToolResult {
        Ok(Reply(CODES_DISABLE.at(path! {"appkey" => p.app}).body(json!({"ids": p.ids, "reason": p.reason})).await?))
    }

    /// 恢复被作废的卡，使其重新可用。
    #[tool(meta = kind::write())]
    async fn cardkey_restore(&self, Parameters(p): Parameters<RestoreParams>) -> ToolResult {
        Ok(Reply(CODES_RESTORE.at(path! {"appkey" => p.app}).body(json!({"ids": p.ids, "reason": p.reason})).await?))
    }

    /// 删除选中的卡（不可恢复）。只删从没被用过的卡，用过的自动跳过（返回 skipped）。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn cardkey_delete(&self, Parameters(p): Parameters<DeleteParams>) -> ToolResult {
        Ok(Reply(CODES_DELETE.at(path! {"appkey" => p.app}).body(json!({"ids": p.ids, "reason": p.reason})).await?))
    }

    /// 手动标记 / 取消选中卡的「已提取」状态（不改变卡能否使用）。
    #[tool(meta = kind::write_idempotent())]
    async fn cardkey_distribute(&self, Parameters(p): Parameters<DistributeParams>) -> ToolResult {
        Ok(Reply(
            CODES_DISTRIBUTE
                .at(path! {"appkey" => p.app})
                .body(json!({"ids": p.ids, "distributed": p.distributed, "note": p.note}))
                .await?,
        ))
    }

    /// 解绑授权卡上的一台设备，或清空全部设备，把名额还回去（被解绑的设备下次登录需要重新占位）。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn cardkey_unbind_devices(&self, Parameters(p): Parameters<UnbindDevicesParams>) -> ToolResult {
        let device_id = p.device_id.trim();
        if !device_id.is_empty() {
            return Ok(Reply(
                DEVICE_UNBIND.at(path! {"appkey" => p.app, "cardId" => p.card_id, "deviceId" => device_id}).await?,
            ));
        }
        Ok(Reply(DEVICES_RESET.at(path! {"appkey" => p.app, "cardId" => p.card_id}).await?))
    }

    // ── 核销 ──

    /// 核销记录（谁在何时用哪张卡领了什么，含发放结果快照）。
    #[tool(meta = kind::read())]
    async fn cardkey_redemptions(&self, Parameters(p): Parameters<RedemptionsParams>) -> ToolResult {
        Ok(Reply(
            REDEMPTIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "batchId" => p.batch_id, "cardId" => p.card_id, "userId" => p.user_id, "source" => p.source,
                    "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 管理员代兑：替一个用户核销一张卡并发放权益（来源记为 admin，发站内信）。核销后不能撤回，先确认卡面与用户。
    #[tool(meta = kind::write())]
    async fn cardkey_redeem(&self, Parameters(p): Parameters<RedeemParams>) -> ToolResult {
        require_one(&[("user_id", p.user_id.is_some()), ("account", !p.account.is_empty())])?;
        Ok(Reply(
            REDEEM
                .at(path! {"appkey" => p.app})
                .body(body! {"code" => p.code.trim(), "userId" => p.user_id, "account" => non_empty(&p.account)})
                .await?,
        ))
    }
}
