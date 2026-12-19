//! 邀请：开关与配置、邀请码（个人码 / 活动码）管理、邀请关系与邀请人奖励的发放 / 取消、统计与目录。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Page, Reply, ToolError, ToolResult, kind};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/invite/catalog";
    SETTINGS = GET "/api/admin/apps/:appkey/invite/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/invite/settings";
    CODES = GET "/api/admin/apps/:appkey/invite/codes";
    CODES_CREATE = POST "/api/admin/apps/:appkey/invite/codes";
    CODE_UPDATE = PUT "/api/admin/apps/:appkey/invite/codes/:codeId";
    CODE_STATUS = PUT "/api/admin/apps/:appkey/invite/codes/:codeId/status";
    CODE_DELETE = DELETE "/api/admin/apps/:appkey/invite/codes/:codeId";
    RELATIONS = GET "/api/admin/apps/:appkey/invite/relations";
    RELATION_SETTLE = POST "/api/admin/apps/:appkey/invite/relations/:relationId/settle";
    RELATION_CANCEL = POST "/api/admin/apps/:appkey/invite/relations/:relationId/cancel";
    STATS = GET "/api/admin/apps/:appkey/invite/stats";
}

/// 一项邀请 / 排行榜奖励（与积分商城同一套账本）。取值字段由类型决定（见 invite_catalog 的 rewards）。
#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub(crate) struct Reward {
    /// points 积分（amount）/ vip_plan 会员套餐（ref_id）/ vip_days 会员天数（amount）/ feature 功能解锁（tag + amount 天，0 为永久）/ experience 经验（amount）/ balance 余额（money，单项不超过 100000）/ lottery_draws 抽奖次数（amount）/ number_change 改号卡（amount 张）/ number_ticket 靓号券（amount 张 + ref_id 等级 1 精品 2 稀有 3 传说 4 至尊）/ number_draw 摇号次数（amount 次）/ number_boost 冷却加速卡（amount 张）/ coupon 优惠券（ref_id 券编号 + amount 张，1–20）
    #[serde(rename = "type")]
    #[schemars(extend("enum" = [
        "points", "vip_plan", "vip_days", "feature", "experience", "balance", "lottery_draws",
        "number_change", "number_ticket", "number_draw", "number_boost", "coupon"
    ]))]
    pub kind: String,
    /// 数量：积分 / 天数 / 经验 / 次数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub amount: Option<i64>,
    /// 余额金额（十进制字符串，如 "2.00"）
    #[serde(default)]
    pub money: Option<String>,
    /// 会员套餐 ID（vip_plan 用，不能选试用套餐）；number_ticket 时为靓号券等级 1–4
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub ref_id: Option<i64>,
    /// 功能标识（feature 用）
    #[serde(default)]
    pub tag: Option<String>,
}

impl Reward {
    pub(crate) fn payload(&self) -> Value {
        body! {"type" => self.kind, "amount" => self.amount, "money" => self.money, "refId" => self.ref_id, "tag" => self.tag}
    }
}

/// 邀请人累计成功邀请满 count 人时的一档奖励（每档只发一次）。
#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub(crate) struct Milestone {
    /// 累计成功邀请人数
    #[schemars(range(min = 1, max = 100_000))]
    pub count: i64,
    /// 档位名称
    #[serde(default)]
    #[schemars(length(max = 16))]
    pub title: String,
    /// 这一档的奖励
    #[schemars(length(min = 1, max = 6))]
    pub rewards: Vec<Reward>,
}

impl Milestone {
    fn payload(&self) -> Value {
        json!({"count": self.count, "title": self.title, "rewards": self.rewards.iter().map(Reward::payload).collect::<Vec<_>>()})
    }
}

/// 奖励列表转请求体；None 保持 None（表示不改 / 跟随默认）。
pub(crate) fn rewards_payload(items: &Option<Vec<Reward>>) -> Option<Vec<Value>> {
    items.as_ref().map(|items| items.iter().map(Reward::payload).collect())
}

const SETTINGS_FIELDS: [&str; 24] = [
    "enabled",
    "registerField",
    "fieldLabel",
    "fieldPlaceholder",
    "bindWindowHours",
    "codeLength",
    "codeCharset",
    "codePrefix",
    "allowCustomCode",
    "inviterAudience",
    "inviterMinLevel",
    "inviteeRewards",
    "inviterRewards",
    "milestones",
    "inviterTrigger",
    "triggerSignInDays",
    "inviterDailyLimit",
    "inviterTotalLimit",
    "notifyInviter",
    "deviceLimit",
    "ipDailyLimit",
    "rulesText",
    "shareTemplate",
    "landingUrl",
];

const CODE_FIELDS: [&str; 8] = ["ownerUserId", "title", "note", "rewards", "maxUses", "startsAt", "endsAt", "status"];

fn default_days() -> i64 {
    14
}

fn default_limit() -> i64 {
    20
}

fn default_active() -> String {
    "active".into()
}

/// 从现有配置里取出指定字段（去掉值为 null 的）。
fn pick(current: &Value, fields: &[&str]) -> Map<String, Value> {
    let mut out = Map::new();
    for key in fields {
        if let Some(value) = current.get(*key).filter(|value| !value.is_null()) {
            out.insert((*key).to_owned(), value.clone());
        }
    }
    out
}

/// 把请求体对象并入 `target`。
fn extend_with(target: &mut Map<String, Value>, patch: Value) {
    if let Value::Object(patch) = patch {
        target.extend(patch);
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct UpdateSettingsParams {
    pub app: AppRef,
    /// 开启 / 关闭邀请
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 注册页邀请码字段：hidden 不出现（注册后可在时限内补填）/ optional 选填 / required 必填
    #[serde(default)]
    #[schemars(extend("enum" = ["hidden", "optional", "required", null]))]
    pub register_field: Option<String>,
    /// 字段标签
    #[serde(default)]
    #[schemars(length(max = 16))]
    pub field_label: Option<String>,
    /// 字段占位文字
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub field_placeholder: Option<String>,
    /// 注册后多少小时内可补填，0 为只能注册时填
    #[serde(default)]
    #[schemars(range(min = 0, max = 720))]
    pub bind_window_hours: Option<i64>,
    /// 个人码长度（纯数字至少 6）
    #[serde(default)]
    #[schemars(range(min = 4, max = 16))]
    pub code_length: Option<i64>,
    /// 个人码字符集
    #[serde(default)]
    #[schemars(extend("enum" = ["alnum", "digits", "letters", null]))]
    pub code_charset: Option<String>,
    /// 个人码前缀
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub code_prefix: Option<String>,
    /// 是否允许用户自定义个人码
    #[serde(default)]
    pub allow_custom_code: Option<bool>,
    /// 谁的个人码可以被填写：all 所有人 / vip 有效会员
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", null]))]
    pub inviter_audience: Option<String>,
    /// 邀请人等级门槛
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub inviter_min_level: Option<i64>,
    /// 被邀请人奖励（整体替换）
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub invitee_rewards: Option<Vec<Reward>>,
    /// 邀请人每次成功邀请的奖励（整体替换）
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub inviter_rewards: Option<Vec<Reward>>,
    /// 邀请人里程碑奖励（整体替换）
    #[serde(default)]
    #[schemars(length(max = 10))]
    pub milestones: Option<Vec<Milestone>>,
    /// 邀请人奖励发放时机：bind 填码即发 / signin 被邀请人累计签到满 N 天
    #[serde(default)]
    #[schemars(extend("enum" = ["bind", "signin", null]))]
    pub inviter_trigger: Option<String>,
    /// signin 时机要求的累计签到天数
    #[serde(default)]
    #[schemars(range(min = 1, max = 365))]
    pub trigger_signin_days: Option<i64>,
    /// 邀请人每天最多拿几次奖励，0 不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub inviter_daily_limit: Option<i64>,
    /// 邀请人累计最多拿几次奖励，0 不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub inviter_total_limit: Option<i64>,
    /// 邀请人拿到奖励时发站内信
    #[serde(default)]
    pub notify_inviter: Option<bool>,
    /// 同一设备最多填写几次（全应用），0 不限
    #[serde(default)]
    #[schemars(range(min = 0, max = 100))]
    pub device_limit: Option<i64>,
    /// 同一 IP 每天最多填写几次，0 不限
    #[serde(default)]
    #[schemars(range(min = 0, max = 10_000))]
    pub ip_daily_limit: Option<i64>,
    /// 活动规则文案
    #[serde(default)]
    #[schemars(length(max = 2000))]
    pub rules_text: Option<String>,
    /// 分享文案（可用 {code} {link} {app}）
    #[serde(default)]
    #[schemars(length(max = 300))]
    pub share_template: Option<String>,
    /// 落地页地址（可用 {code}），http / https
    #[serde(default)]
    #[schemars(length(max = 512))]
    pub landing_url: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CodesParams {
    pub app: AppRef,
    /// personal 个人码 / campaign 活动码，空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "personal", "campaign"]))]
    pub kind: String,
    /// 状态，空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "active", "disabled"]))]
    pub status: String,
    /// 只看某个推广人 / 码主（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub owner_id: Option<i64>,
    /// 按码 / 活动名称 / 码主账号搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct CreateCodesParams {
    pub app: AppRef,
    /// 活动名称
    #[schemars(length(min = 1, max = 32))]
    pub title: String,
    /// 指定一个码（4-16 位）；留空按应用格式批量生成 count 个
    #[serde(default)]
    pub code: String,
    /// 批量生成个数（code 为空时用）
    #[serde(default)]
    #[schemars(range(min = 1, max = 500))]
    pub count: Option<i64>,
    /// 批量生成时另给的前缀
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub prefix: String,
    /// 推广人（拿邀请人奖励），不传为纯渠道码
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub owner_user_id: Option<i64>,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 128))]
    pub note: String,
    /// 被邀请人奖励：不传为跟随应用默认；传空数组为这个码不发奖励
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub rewards: Option<Vec<Reward>>,
    /// 可使用次数，不传或 0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_uses: Option<i64>,
    /// 开始时间（ISO 8601）
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 结束时间（ISO 8601）
    #[serde(default)]
    pub ends_at: Option<String>,
    /// 创建后的状态
    #[serde(default = "default_active")]
    #[schemars(extend("enum" = ["active", "disabled"]))]
    pub status: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub(crate) struct UpdateCodeParams {
    pub app: AppRef,
    /// 邀请码 ID（invite_codes 结果里的 id，不是码本身）
    #[schemars(range(min = 1))]
    pub code_id: i64,
    /// 活动名称
    #[serde(default)]
    #[schemars(length(min = 1, max = 32))]
    pub title: Option<String>,
    /// 推广人
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub owner_user_id: Option<i64>,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 128))]
    pub note: Option<String>,
    /// 被邀请人奖励（整体替换；传空数组为不发）
    #[serde(default)]
    #[schemars(length(max = 6))]
    pub rewards: Option<Vec<Reward>>,
    /// 可使用次数，0 为不限
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub max_uses: Option<i64>,
    /// 开始时间（ISO 8601）
    #[serde(default)]
    pub starts_at: Option<String>,
    /// 结束时间（ISO 8601）
    #[serde(default)]
    pub ends_at: Option<String>,
    /// 状态
    #[serde(default)]
    #[schemars(extend("enum" = ["active", "disabled", null]))]
    pub status: Option<String>,
    /// 要清空的字段：owner_user_id（改为纯渠道码）、rewards（改为跟随应用默认）、max_uses（不限次）、starts_at、ends_at
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["owner_user_id", "rewards", "max_uses", "starts_at", "ends_at"]}))]
    pub clear: Option<Vec<String>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetCodeStatusParams {
    pub app: AppRef,
    /// 邀请码 ID（invite_codes 结果里的 id，不是码本身）
    #[schemars(range(min = 1))]
    pub code_id: i64,
    /// true 启用 / false 停用
    pub active: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CodeParams {
    pub app: AppRef,
    /// 邀请码 ID（invite_codes 结果里的 id，不是码本身）
    #[schemars(range(min = 1))]
    pub code_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RelationsParams {
    pub app: AppRef,
    /// 邀请人（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub inviter_id: Option<i64>,
    /// 被邀请人
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub invitee_id: Option<i64>,
    /// 通过哪个码
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub code_id: Option<i64>,
    /// 邀请人奖励状态：none 无邀请人 / pending 等条件达成 / granted 已发 / limited 达上限未发 / cancelled 已取消；空为不限
    #[serde(default)]
    #[schemars(extend("enum" = ["", "none", "pending", "granted", "limited", "cancelled"]))]
    pub status: String,
    /// register 注册时填写 / bind 注册后补填
    #[serde(default)]
    #[schemars(extend("enum" = ["", "register", "bind"]))]
    pub source: String,
    /// 按账号 / 码搜索
    #[serde(default)]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RelationParams {
    pub app: AppRef,
    /// 邀请关系 ID（invite_relations 结果里的 id）
    #[schemars(range(min = 1))]
    pub relation_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 按天趋势的天数
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

/// 按 ID 在活动码里查找（逐页翻，最多 50 页）。
async fn find_code(app: &AppRef, code_id: i64) -> Result<Value, ToolError> {
    for page in 1..=50 {
        let data =
            CODES.at(path! {"appkey" => app}).query(q! {"kind" => "campaign", "page" => page, "limit" => 100}).await?;
        let items = data.get("items").and_then(Value::as_array).cloned().unwrap_or_default();
        for item in &items {
            let id = match item.get("id") {
                Some(Value::String(text)) => text.trim().parse().unwrap_or(0),
                Some(value) => value.as_i64().unwrap_or(0),
                None => 0,
            };
            if id == code_id {
                return Ok(item.clone());
            }
        }
        if items.len() < 100 {
            break;
        }
    }
    Err(ToolError::new(format!("找不到 ID 为 {code_id} 的活动码（个人码不能用这个工具修改），请用 invite_codes 核对")))
}

#[tool_router(router = invite_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 目录与配置 ──

    /// 邀请表单目录：可发的奖励类型与取值形态、各枚举（注册字段、码字符集、邀请人资格、发放时机）、默认配置与上限。
    #[tool(meta = kind::read())]
    async fn invite_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 应用的邀请开关与完整配置（注册表单、个人码格式、邀请人资格、双方奖励、里程碑、发放时机与上限、防刷、文案）。
    #[tool(meta = kind::read())]
    async fn invite_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改邀请开关与配置。只传要改的字段（后端整体覆盖，这里先读后合并）。奖励改动只影响之后的邀请。
    #[tool(meta = kind::write())]
    async fn invite_update_settings(&self, Parameters(p): Parameters<UpdateSettingsParams>) -> ToolResult {
        let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let mut merged = pick(&current, &SETTINGS_FIELDS);
        let milestones: Option<Vec<Value>> =
            p.milestones.as_ref().map(|items| items.iter().map(Milestone::payload).collect());
        extend_with(
            &mut merged,
            body! {
                "enabled" => p.enabled, "registerField" => p.register_field, "fieldLabel" => p.field_label,
                "fieldPlaceholder" => p.field_placeholder, "bindWindowHours" => p.bind_window_hours, "codeLength" => p.code_length,
                "codeCharset" => p.code_charset, "codePrefix" => p.code_prefix, "allowCustomCode" => p.allow_custom_code,
                "inviterAudience" => p.inviter_audience, "inviterMinLevel" => p.inviter_min_level,
                "inviteeRewards" => rewards_payload(&p.invitee_rewards), "inviterRewards" => rewards_payload(&p.inviter_rewards),
                "milestones" => milestones, "inviterTrigger" => p.inviter_trigger, "triggerSignInDays" => p.trigger_signin_days,
                "inviterDailyLimit" => p.inviter_daily_limit, "inviterTotalLimit" => p.inviter_total_limit,
                "notifyInviter" => p.notify_inviter, "deviceLimit" => p.device_limit, "ipDailyLimit" => p.ip_daily_limit,
                "rulesText" => p.rules_text, "shareTemplate" => p.share_template, "landingUrl" => p.landing_url,
            },
        );
        merged.entry("enabled").or_insert(Value::Bool(false));
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }

    // ── 邀请码 ──

    /// 邀请码列表（个人码与活动码，含使用次数、码主、奖励与有效期）。
    #[tool(meta = kind::read())]
    async fn invite_codes(&self, Parameters(p): Parameters<CodesParams>) -> ToolResult {
        Ok(Reply(
            CODES
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "kind" => p.kind, "status" => p.status, "ownerId" => p.owner_id, "keyword" => p.keyword,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 创建活动码：指定一个，或按应用的码格式批量生成。返回创建出的码。
    #[tool(meta = kind::write())]
    async fn invite_create_codes(&self, Parameters(p): Parameters<CreateCodesParams>) -> ToolResult {
        let code = p.code.trim();
        if code.is_empty() && p.count.unwrap_or(0) == 0 {
            fail!("需要 code（指定一个码）或 count（批量生成个数）");
        }
        Ok(Reply(
            CODES_CREATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "code" => (!code.is_empty()).then_some(code),
                    "count" => if code.is_empty() { p.count } else { None },
                    "prefix" => (!p.prefix.is_empty()).then_some(&p.prefix),
                    "ownerUserId" => p.owner_user_id,
                    "title" => p.title,
                    "note" => (!p.note.is_empty()).then_some(&p.note),
                    "rewards" => rewards_payload(&p.rewards),
                    "maxUses" => p.max_uses,
                    "startsAt" => p.starts_at,
                    "endsAt" => p.ends_at,
                    "status" => p.status,
                })
                .await?,
        ))
    }

    /// 修改活动码（码本身不改）。只传要改的字段：后端整体覆盖，这里先查出现有配置再合并。
    #[tool(meta = kind::write())]
    async fn invite_update_code(&self, Parameters(p): Parameters<UpdateCodeParams>) -> ToolResult {
        let current = find_code(&p.app, p.code_id).await?;
        let mut merged = pick(&current, &CODE_FIELDS);
        extend_with(
            &mut merged,
            body! {
                "title" => p.title, "ownerUserId" => p.owner_user_id, "note" => p.note, "rewards" => rewards_payload(&p.rewards),
                "maxUses" => p.max_uses, "startsAt" => p.starts_at, "endsAt" => p.ends_at, "status" => p.status,
            },
        );
        for field in p.clear.iter().flatten() {
            let name = match field.as_str() {
                "owner_user_id" => "ownerUserId",
                "rewards" => "rewards",
                "max_uses" => "maxUses",
                "starts_at" => "startsAt",
                "ends_at" => "endsAt",
                _ => continue,
            };
            merged.shift_remove(name);
        }
        Ok(Reply(CODE_UPDATE.at(path! {"appkey" => p.app, "codeId" => p.code_id}).body(Value::Object(merged)).await?))
    }

    /// 启用 / 停用一个邀请码（个人码也可以停用；停用后不能再被填写，已成立的邀请不受影响）。
    #[tool(meta = kind::write_idempotent())]
    async fn invite_set_code_status(&self, Parameters(p): Parameters<SetCodeStatusParams>) -> ToolResult {
        Ok(Reply(
            CODE_STATUS.at(path! {"appkey" => p.app, "codeId" => p.code_id}).body(json!({"active": p.active})).await?,
        ))
    }

    /// 删除活动码（不可恢复；已成立的邀请关系保留码的快照）。只想暂停请用 invite_set_code_status。先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn invite_delete_code(&self, Parameters(p): Parameters<CodeParams>) -> ToolResult {
        Ok(Reply(CODE_DELETE.at(path! {"appkey" => p.app, "codeId" => p.code_id}).await?))
    }

    // ── 邀请关系 ──

    /// 邀请关系（谁邀请了谁、通过哪个码、双方奖励的发放情况）。
    #[tool(meta = kind::read())]
    async fn invite_relations(&self, Parameters(p): Parameters<RelationsParams>) -> ToolResult {
        Ok(Reply(
            RELATIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "inviterId" => p.inviter_id, "inviteeId" => p.invitee_id, "codeId" => p.code_id, "status" => p.status,
                    "source" => p.source, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 立即发放一条等待中（pending）的邀请人奖励，不看发放条件与上限。发出后不能收回，先向用户确认。
    #[tool(meta = kind::write())]
    async fn invite_settle(&self, Parameters(p): Parameters<RelationParams>) -> ToolResult {
        Ok(Reply(RELATION_SETTLE.at(path! {"appkey" => p.app, "relationId" => p.relation_id}).await?))
    }

    /// 取消一条等待中（pending）的邀请人奖励（之后不会再发；被邀请人已到账的奖励不收回）。不可撤销，先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn invite_cancel(&self, Parameters(p): Parameters<RelationParams>) -> ToolResult {
        Ok(Reply(RELATION_CANCEL.at(path! {"appkey" => p.app, "relationId" => p.relation_id}).await?))
    }

    /// 邀请概览：总邀请数、成功数、按天趋势、邀请最多的人与用得最多的活动码。
    #[tool(meta = kind::read())]
    async fn invite_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }
}
