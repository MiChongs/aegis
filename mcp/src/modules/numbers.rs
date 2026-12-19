//! 用户号码：总览、目录、设置（只改给的字段）与概率试算、号码规则（会员档位的号码尾数档位）的增删改排与预览、
//! 短号与档位方案、库存与按规则统计、设置改动日志、查号、用户号码页、指定 / 收回 / 回滚号码、结束冷却、豁免保留策略、
//! 权益调整、换号记录、权益流水、摇号单、占用与保留号（含按位数批量保留短号）、短号申请的审核（列表、发放、不发放、批量）。
//!
//! 号码是按应用唯一的 1–12 位纯数字（1–4 位是短号，要应用开放并由号码规则授权），展示与查找用，与终生不变的对外 ID
//! 是两层身份，契约见 docs/user-number.md。
//! 权限：读与规则预览需要 app:number:read；改设置与规则、试算概率、保留号、立即巡检需要 app:number:write；放出占用需要
//! app:number:delete；指定、收回、回滚号码、结束冷却、豁免、调整权益、审核短号申请需要 app:number:grant。

use std::collections::BTreeMap;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, UserId, kind, to_json};
use crate::{body, fail, path, q, routes};

routes! {
    CATALOG = GET "/api/admin/apps/:appkey/numbers/catalog";
    OVERVIEW = GET "/api/admin/apps/:appkey/numbers/overview";
    SETTINGS = GET "/api/admin/apps/:appkey/numbers/settings";
    SETTINGS_SAVE = PUT "/api/admin/apps/:appkey/numbers/settings";
    ODDS = POST "/api/admin/apps/:appkey/numbers/settings/odds";
    INSPECT = GET "/api/admin/apps/:appkey/numbers/inspect";
    USER = GET "/api/admin/apps/:appkey/numbers/users/:userId";
    ASSIGN = POST "/api/admin/apps/:appkey/numbers/users/:userId/assign";
    ROLLBACK = POST "/api/admin/apps/:appkey/numbers/users/:userId/rollback";
    RIGHTS = POST "/api/admin/apps/:appkey/numbers/users/:userId/rights";
    HISTORY = GET "/api/admin/apps/:appkey/numbers/history";
    LEDGER = GET "/api/admin/apps/:appkey/numbers/ledger";
    DRAWS = GET "/api/admin/apps/:appkey/numbers/draws";
    HOLDS = GET "/api/admin/apps/:appkey/numbers/holds";
    RESERVE = POST "/api/admin/apps/:appkey/numbers/holds";
    RELEASE = DELETE "/api/admin/apps/:appkey/numbers/holds/:number";
    RESERVE_BULK = POST "/api/admin/apps/:appkey/numbers/holds/bulk";
    PREVIEW = POST "/api/admin/apps/:appkey/numbers/settings/preview";
    SETTINGS_LOG = GET "/api/admin/apps/:appkey/numbers/settings/log";
    RULE_STATS = GET "/api/admin/apps/:appkey/numbers/rules/stats";
    INVENTORY = GET "/api/admin/apps/:appkey/numbers/inventory";
    SWEEP = POST "/api/admin/apps/:appkey/numbers/retention/sweep";
    RECLAIM = POST "/api/admin/apps/:appkey/numbers/users/:userId/reclaim";
    COOLDOWN_RESET = POST "/api/admin/apps/:appkey/numbers/users/:userId/cooldown/reset";
    RETENTION_EXEMPT = POST "/api/admin/apps/:appkey/numbers/users/:userId/retention/exempt";
    APPLICATIONS = GET "/api/admin/apps/:appkey/numbers/applications";
    APPLICATION_APPROVE = POST "/api/admin/apps/:appkey/numbers/applications/:applicationId/approve";
    APPLICATION_REJECT = POST "/api/admin/apps/:appkey/numbers/applications/:applicationId/reject";
    APPLICATIONS_BATCH = POST "/api/admin/apps/:appkey/numbers/applications/batch";
}

/// 后端 Settings 的可写字段：工具参数名对应的字段，加上规则、短号、档位方案、默认保留策略。
/// 后几项都是整份设置的一部分：整份保存时必须原样带上，否则会被清掉。
const SETTING_KEYS: &[&str] = &[
    "enabled",
    "minLength",
    "maxLength",
    "defaultLength",
    "selfPick",
    "cooldownDays",
    "boostHours",
    "freezeDays",
    "drawCandidates",
    "drawHoldMinutes",
    "drawWeights",
    "luckSpread",
    "luckSupreme",
    "leadingZero",
    "patternTiers",
    "short",
    "rules",
    "profiles",
    "retention",
];

/// `x or None`：空串为 None（不去空白）。
fn or_none(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

fn as_object(value: Option<&Value>) -> Map<String, Value> {
    match value {
        Some(Value::Object(map)) => map.clone(),
        _ => Map::new(),
    }
}

/// 后端 Settings 只取可写字段（去掉 updatedBy / updatedAt）。
fn settings_body(current: &Value) -> Map<String, Value> {
    let mut out = Map::new();
    if let Value::Object(map) = current {
        for key in SETTING_KEYS {
            if let Some(value) = map.get(*key) {
                out.insert((*key).to_owned(), value.clone());
            }
        }
    }
    out
}

fn merge_settings(
    current: &Value,
    values: &[(&str, Value)],
    pattern_tiers: Option<&BTreeMap<String, Option<i64>>>,
) -> Result<Map<String, Value>, ToolError> {
    let mut merged = settings_body(current);
    for (field, value) in values {
        if !value.is_null() {
            merged.insert((*field).to_owned(), value.clone());
        }
    }
    if let Some(pattern_tiers) = pattern_tiers.filter(|tiers| !tiers.is_empty()) {
        let mut tiers = as_object(merged.get("patternTiers").filter(|value| !is_falsy(value)));
        for (key, tier) in pattern_tiers {
            match tier {
                None => {
                    tiers.remove(key);
                }
                Some(tier) if *tier == -1 || (0..=4).contains(tier) => {
                    tiers.insert(key.clone(), json!(tier));
                }
                Some(tier) => fail!("规律 {key} 的等级须为 0–4 或 -1（停用），实际 {tier}"),
            }
        }
        if tiers.is_empty() {
            merged.remove("patternTiers");
        } else {
            merged.insert("patternTiers".into(), Value::Object(tiers));
        }
    }
    Ok(merged)
}

/// Python 的假值：null、false、0、空串、空数组、空对象。
fn is_falsy(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::Bool(flag) => !flag,
        Value::Number(number) => number.as_f64() == Some(0.0),
        Value::String(text) => text.is_empty(),
        Value::Array(items) => items.is_empty(),
        Value::Object(map) => map.is_empty(),
    }
}

fn rule_index(rules: &[Value], rule_id: &str) -> Result<usize, ToolError> {
    rules
        .iter()
        .position(|rule| rule.get("id").and_then(Value::as_str) == Some(rule_id))
        .ok_or_else(|| ToolError::new(format!("规则 {rule_id} 不存在，先用 numbers_rules 查看")))
}

async fn save_rules(app: &AppRef, mutate: impl FnOnce(Vec<Value>) -> Result<Vec<Value>, ToolError>) -> ToolResult {
    let current = SETTINGS.at(path! {"appkey" => app}).await?;
    let mut body = settings_body(&current);
    let rules = match body.get("rules") {
        Some(Value::Array(list)) => list.clone(),
        _ => Vec::new(),
    };
    body.insert("rules".into(), Value::Array(mutate(rules)?));
    Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => app}).body(Value::Object(body)).await?))
}

fn d1() -> f64 {
    1.0
}

// ── 参数 ──

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveSettingsParams {
    pub app: AppRef,
    /// 开放换号与摇号；关闭时号码照常发、照常展示，只关掉更换入口
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 用户能换到的最短位数（5–12）
    #[serde(default)]
    #[schemars(range(min = 5, max = 12))]
    pub min_length: Option<i64>,
    /// 用户能换到的最长位数（5–12）
    #[serde(default)]
    #[schemars(range(min = 5, max = 12))]
    pub max_length: Option<i64>,
    /// 新用户默认发的普通号位数（8–12，只影响之后建的号）
    #[serde(default)]
    #[schemars(range(min = 8, max = 12))]
    pub default_length: Option<i64>,
    /// 允许用改号卡 / 靓号券自选；关闭时只能摇号
    #[serde(default)]
    pub self_pick: Option<bool>,
    /// 两次换号之间至少隔几天（0 不限；管理员指定不受限）
    #[serde(default)]
    #[schemars(range(min = 0, max = 365))]
    pub cooldown_days: Option<i64>,
    /// 一张冷却加速卡缩短几小时冷却（0 为一张直接结束冷却，默认 0）
    #[serde(default)]
    #[schemars(range(min = 0, max = 8760))]
    pub boost_hours: Option<i64>,
    /// 换下来的旧号冻结几天（0 立即放出；冻结期内原主人可免费换回）
    #[serde(default)]
    #[schemars(range(min = 0, max = 3650))]
    pub freeze_days: Option<i64>,
    /// 一次摇几个候选号（1–12）
    #[serde(default)]
    #[schemars(range(min = 1, max = 12))]
    pub draw_candidates: Option<i64>,
    /// 候选号锁定几分钟（1–120），过期作废、次数不退
    #[serde(default)]
    #[schemars(range(min = 1, max = 120))]
    pub draw_hold_minutes: Option<i64>,
    /// 摇号里各级的基础权重，按等级 0–4 依次给 5 个非负数（默认 70 / 20 / 7 / 2.5 / 0.5）；非普通级会乘以今日号运
    #[serde(default)]
    #[schemars(length(min = 5, max = 5), inner(range(min = 0.0)))]
    pub draw_weights: Option<Vec<f64>>,
    /// 号运差异 σ（0 关闭号运，默认 0.3）
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 2.0))]
    pub luck_spread: Option<f64>,
    /// 号运叠加抽奖设置里的应用级至尊加成
    #[serde(default)]
    pub luck_supreme: Option<bool>,
    /// 首位为 0 的号码（含一位的 0）：allow 用户能自选与摇到（按「零字头」规律 leading_zero 的等级，默认精品）、admin 只能由管理员指定、deny 谁都拿不到。默认号的首位永远不是 0
    #[serde(default)]
    #[schemars(extend("enum" = ["allow", "admin", "deny", null]))]
    pub leading_zero: Option<String>,
    /// 规律等级覆盖：{规律键: 等级 0–4，-1 停用，null 恢复默认}，只改给出的键。规律键：all_same 全同号 / len1–len4 一到四位号 / len5 五位号 / len6 六位号 / len7 七位号 / leopard5 豹子号 / mirror 对称号 / run4 四连号 / straight4 顺子号 / year_tail 年份尾号 / run3_tail 尾号三连 / aabb / abab / leading_zero 零字头号 / lucky_tail 吉利尾号
    #[serde(default)]
    pub pattern_tiers: Option<BTreeMap<String, Option<i64>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewOddsParams {
    pub app: AppRef,
    /// 号运系数（1 为平均水平，大于 1 走运）
    #[serde(default = "d1")]
    #[schemars(range(max = 10.0), extend("exclusiveMinimum" = 0))]
    pub luck: f64,
    /// 摇号里各级的基础权重，按等级 0–4 依次给 5 个非负数（默认 70 / 20 / 7 / 2.5 / 0.5）；非普通级会乘以今日号运
    #[serde(default)]
    #[schemars(length(min = 5, max = 5), inner(range(min = 0.0)))]
    pub draw_weights: Option<Vec<f64>>,
    /// 试算用的号运差异 σ
    #[serde(default)]
    #[schemars(range(min = 0.0, max = 2.0))]
    pub luck_spread: Option<f64>,
    /// 试算时是否叠加至尊加成
    #[serde(default)]
    pub luck_supreme: Option<bool>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InspectParams {
    pub app: AppRef,
    /// 号码：1–12 位纯数字字符串，首位可以是 0（「007」与「7」是两个号；1–4 位是短号）。一律用字符串传，前导零不能丢
    #[schemars(regex(pattern = r"^[0-9]{1,12}$"))]
    pub number: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserParams {
    pub app: AppRef,
    pub user_id: UserId,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UserPageParams {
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
pub struct LedgerParams {
    pub app: AppRef,
    /// 只看这个用户（管理端用户 ID），留空为全部
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 权益种类：change 改号卡 / ticket 靓号券 / draw 摇号次数 / boost 冷却加速卡，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "change", "ticket", "draw", "boost"]))]
    pub kind: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct HoldsParams {
    pub app: AppRef,
    /// reserved 保留号 / frozen 冻结的旧号 / candidate 摇号候选锁定 / apply 短号申请审核中锁定，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "reserved", "frozen", "candidate", "apply"]))]
    pub kind: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AssignParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 号码：1–12 位纯数字字符串，首位可以是 0（「007」与「7」是两个号；1–4 位是短号）。一律用字符串传，前导零不能丢
    #[schemars(regex(pattern = r"^[0-9]{1,12}$"))]
    pub number: String,
    /// 允许拿保留号、别人冻结中的旧号与锁定的候选号（仍不能抢别人正在用的号）
    #[serde(default)]
    pub force: bool,
    /// 备注（记入换号记录）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RollbackParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 换号记录 ID（numbers_history 或 numbers_user 结果里的 id）
    #[schemars(range(min = 1))]
    pub history_id: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AdjustRightsParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// change 改号卡 / ticket 靓号券 / draw 摇号次数 / boost 冷却加速卡
    #[schemars(extend("enum" = ["change", "ticket", "draw", "boost"]))]
    pub kind: String,
    /// 正数为发放、负数为扣减（扣到负数会报 42953），不能为 0
    #[schemars(range(min = -100000, max = 100000))]
    pub delta: i64,
    /// 靓号券等级 1 精品 / 2 稀有 / 3 传说 / 4 至尊；change、draw 与 boost 填 0
    #[serde(default)]
    #[schemars(range(min = 0, max = 4))]
    pub level: i64,
    /// 原因（记入权益流水）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReserveParams {
    pub app: AppRef,
    /// 要保留的号码（字符串，1–500 个）
    #[schemars(length(min = 1, max = 500), inner(regex(pattern = r"^[0-9]{1,12}$")))]
    pub numbers: Vec<String>,
    /// 备注（如 运营活动预留）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
    /// 到期自动放出（ISO 8601），留空长期保留
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReleaseParams {
    pub app: AppRef,
    /// 号码：1–12 位纯数字字符串，首位可以是 0（「007」与「7」是两个号；1–4 位是短号）。一律用字符串传，前导零不能丢
    #[schemars(regex(pattern = r"^[0-9]{1,12}$"))]
    pub number: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertRuleParams {
    pub app: AppRef,
    /// 规则对象（与后端 usernumber.Rule 同构，camelCase）：id（留空则新建并由后端生成）、name、enabled、match{kind: length|pattern|tail|prefix|contains|template|birthday|regex, lengths?: [1–12], patterns?: [规律键], values?: [数字串], template?: 'AABB'（A–Z 同字母同数字、不同字母不同数字，x 任意数字）, anchor?: tail|head|full|any, format?: mmdd|yymmdd|yyyymmdd, regex?}、tier?（0–4 覆盖等级，省略为不覆盖）、exclusive（独占：命中的号只有对照里的人能拿）、access[{audience: all|nonmember|member|lifetime|tier, tierId?, pick, draw, drawWeight?, cost{kind: default|free|right|points, right?: change|ticket|draw, level?, amount?}}]、retention{mode: inherit|keep|reclaim, graceDays?}、note。列表顺序就是优先级：对一个人，第一条命中且对他有对照的规则说了算；先遇到命中、独占但对他没有对照的规则则拿不到。1–4 位短号与普通范围之外的位数，只有所属规则的 match.lengths 明确列出才放行。
    pub rule: Map<String, Value>,
    /// 放在第几位（1 为最高优先级）；新建时留空放到最后，修改时留空不动位置
    #[serde(default)]
    #[schemars(range(min = 1, max = 100))]
    pub position: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RuleIdParams {
    pub app: AppRef,
    /// 规则 ID（numbers_rules 结果里的 id）
    #[schemars(length(min = 1, max = 32), regex(pattern = r"^[A-Za-z0-9_-]+$"))]
    pub rule_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MoveRuleParams {
    pub app: AppRef,
    /// 规则 ID（numbers_rules 结果里的 id）
    #[schemars(length(min = 1, max = 32), regex(pattern = r"^[A-Za-z0-9_-]+$"))]
    pub rule_id: String,
    /// 移到第几位（1 为最高优先级）
    #[schemars(range(min = 1, max = 100))]
    pub position: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetRuleEnabledParams {
    pub app: AppRef,
    /// 规则 ID（numbers_rules 结果里的 id）
    #[schemars(length(min = 1, max = 32), regex(pattern = r"^[A-Za-z0-9_-]+$"))]
    pub rule_id: String,
    /// 启用或停用
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveRuleSettingsParams {
    pub app: AppRef,
    /// 短号（1–4 位）对用户开放；关闭时只有管理员能指定
    #[serde(default)]
    pub short_enabled: Option<bool>,
    /// 开放的短号位数（1–4）
    #[serde(default)]
    #[schemars(inner(range(min = 1, max = 4)))]
    pub short_lengths: Option<Vec<i64>>,
    /// 物品发放「指定号码」可以发短号
    #[serde(default)]
    pub short_grant: Option<bool>,
    /// 1–4 位各自最多发给用户几个（0 不限），按位数 1、2、3、4 依次给 4 个数
    #[serde(default)]
    #[schemars(length(min = 4, max = 4), inner(range(min = 0, max = 100000)))]
    pub short_quotas: Option<Vec<i64>>,
    /// 档位方案（整份替换）：[{audience: all|nonmember|member|lifetime|tier, tierId?, cooldownDays: 0–365}]，一个人命中多条取最短的冷却
    #[serde(default)]
    pub profiles: Option<Vec<Map<String, Value>>>,
    /// 默认保留策略：keep 失去资格后照常持有 / reclaim 宽限期后收回成普通号（规则上写 inherit 的跟随它）
    #[serde(default)]
    #[schemars(extend("enum" = ["keep", "reclaim", null]))]
    pub retention_mode: Option<String>,
    /// 默认宽限天数（reclaim 时有效）
    #[serde(default)]
    #[schemars(range(min = 0, max = 3650))]
    pub retention_grace_days: Option<i64>,
    /// 开放短号申请：用户在号码页提交、管理员在意见反馈的「短号申请」里发放（与 short_enabled 互相独立）
    #[serde(default)]
    pub apply_enabled: Option<bool>,
    /// 开放申请的短号位数（1–4）
    #[serde(default)]
    #[schemars(inner(range(min = 1, max = 4)))]
    pub apply_lengths: Option<Vec<i64>>,
    /// 提交后号码锁定几天，到期没处理自动过期、号码放出
    #[serde(default)]
    #[schemars(range(min = 1, max = 30))]
    pub apply_hold_days: Option<i64>,
    /// 不发放后隔几小时才能再申请（0 不限）
    #[serde(default)]
    #[schemars(range(min = 0, max = 720))]
    pub apply_reject_cooldown_hours: Option<i64>,
    /// 谁能申请短号（缺省所有人）；tier 要同时给 apply_tier_id。不在其中的用户看不到申请入口、提交被拒
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "nonmember", "member", "lifetime", "tier", null]))]
    pub apply_audience: Option<String>,
    /// apply_audience 为 tier 时的会员档位 ID（vip_tiers 可查）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub apply_tier_id: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PreviewRulesParams {
    pub app: AppRef,
    /// 要看的号码（留空只体检规则）
    #[serde(default)]
    #[schemars(regex(pattern = r"^([0-9]{1,12})?$"))]
    pub number: String,
    /// 再按这个用户此刻的会员事实判一次（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 试算用的规则列表（整份替换当前规则，不保存）；留空用已保存的
    #[serde(default)]
    pub rules: Option<Vec<Map<String, Value>>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SettingsLogParams {
    pub app: AppRef,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReserveBulkParams {
    pub app: AppRef,
    /// 要保留的短号位数（1–4）
    #[schemars(length(min = 1, max = 4), inner(range(min = 1, max = 4)))]
    pub lengths: Vec<i64>,
    /// 只保留命中这条规则的号（留空为这些位数的全部空闲号）
    #[serde(default)]
    #[schemars(length(max = 32))]
    pub rule_id: String,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
    /// 到期自动放出（ISO 8601），留空长期保留
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReclaimParams {
    pub app: AppRef,
    pub user_id: UserId,
    /// 原因（记入换号记录）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApplicationsParams {
    pub app: AppRef,
    /// pending 待审核 / approved 已发放 / rejected 未发放 / withdrawn 已撤回 / expired 已过期，留空为全部（待审核的排前面）
    #[serde(default)]
    #[schemars(extend("enum" = ["", "pending", "approved", "rejected", "withdrawn", "expired"]))]
    pub status: String,
    /// 按申请的号码、申请人的账号、昵称或当前号码查找
    #[serde(default)]
    #[schemars(length(max = 64))]
    pub keyword: String,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApproveApplicationParams {
    pub app: AppRef,
    /// 短号申请的编号
    #[schemars(range(min = 1))]
    pub application_id: i64,
    /// 备注（选填，会写进给用户的站内信）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RejectApplicationParams {
    pub app: AppRef,
    /// 短号申请的编号
    #[schemars(range(min = 1))]
    pub application_id: i64,
    /// 不发放的原因（必填，会写进给用户的站内信）
    #[schemars(length(min = 1, max = 200))]
    pub reason: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct BatchApplicationsParams {
    pub app: AppRef,
    /// 申请编号（最多 100 个）
    #[schemars(length(min = 1, max = 100), inner(range(min = 1)))]
    pub ids: Vec<i64>,
    /// approve 发放 / reject 不发放
    #[schemars(extend("enum" = ["approve", "reject"]))]
    pub action: String,
    /// 发放时的备注（选填）或不发放的原因（必填）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
}

#[tool_router(router = numbers_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 目录、总览与设置 ──

    /// 号码目录：五个等级（名称与建议主色）、规律（带本应用生效的等级）、权益种类、流水来源与设置边界。改设置前先看它。
    #[tool(meta = kind::read())]
    async fn numbers_catalog(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(CATALOG.at(path! {"appkey" => p.app}).await?))
    }

    /// 号码总览：用户数、各级号码数、今日与近 7 天换号、今日摇号、打开的摇号单、各类占用数（保留 / 冻结 / 候选）、未用的权益合计。
    #[tool(meta = kind::read())]
    async fn numbers_overview(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(OVERVIEW.at(path! {"appkey" => p.app}).await?))
    }

    /// 应用的号码设置：开关、可换位数范围、默认位数、是否允许自选、换号冷却与冷却加速卡每张缩短的小时数、旧号冻结、摇号候选数与锁定时长、各级权重、号运、规律等级覆盖。
    #[tool(meta = kind::read())]
    async fn numbers_settings(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SETTINGS.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改号码设置：只传要改的字段，工具先读当前设置、合并后整份保存。
    ///
    /// 改摇号权重、号运或规律等级会影响之后所有用户的摇号概率与靓号判定（已换上的号不受影响），可先用 numbers_preview_odds 试算；执行前向用户复述改动。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_save_settings(&self, Parameters(p): Parameters<SaveSettingsParams>) -> ToolResult {
        let values = [
            ("enabled", to_json(p.enabled)),
            ("minLength", to_json(p.min_length)),
            ("maxLength", to_json(p.max_length)),
            ("defaultLength", to_json(p.default_length)),
            ("selfPick", to_json(p.self_pick)),
            ("cooldownDays", to_json(p.cooldown_days)),
            ("boostHours", to_json(p.boost_hours)),
            ("freezeDays", to_json(p.freeze_days)),
            ("drawCandidates", to_json(p.draw_candidates)),
            ("drawHoldMinutes", to_json(p.draw_hold_minutes)),
            ("drawWeights", to_json(&p.draw_weights)),
            ("luckSpread", to_json(p.luck_spread)),
            ("luckSupreme", to_json(p.luck_supreme)),
            ("leadingZero", to_json(&p.leading_zero)),
        ];
        let has_tiers = p.pattern_tiers.as_ref().is_some_and(|tiers| !tiers.is_empty());
        if values.iter().all(|(_, value)| value.is_null()) && !has_tiers {
            fail!("至少给一个要修改的字段");
        }
        let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let merged = merge_settings(&current, &values, p.pattern_tiers.as_ref())?;
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(merged)).await?))
    }

    /// 试算摇号各级出现概率：以当前设置为底、套上给出的改动（不保存），算某个号运下 0–4 级各自的概率。只算不写。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_preview_odds(&self, Parameters(p): Parameters<PreviewOddsParams>) -> ToolResult {
        let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let values = [
            ("drawWeights", to_json(&p.draw_weights)),
            ("luckSpread", to_json(p.luck_spread)),
            ("luckSupreme", to_json(p.luck_supreme)),
        ];
        let settings = merge_settings(&current, &values, None)?;
        Ok(Reply(ODDS.at(path! {"appkey" => p.app}).body(json!({"settings": settings, "luck": p.luck})).await?))
    }

    // ── 查询 ──

    /// 查一个号码：等级、命中的规律、谁在用、是否被保留 / 冻结 / 锁定为候选。
    #[tool(meta = kind::read())]
    async fn numbers_inspect(&self, Parameters(p): Parameters<InspectParams>) -> ToolResult {
        Ok(Reply(INSPECT.at(path! {"appkey" => p.app}).query(q! {"number" => p.number}).await?))
    }

    /// 一个用户的号码页：当前号码与等级、权益余额（改号卡 / 各级靓号券 / 摇号次数 / 冷却加速卡）、打开的摇号单、冻结中的旧号、最近换号与今日号运。
    #[tool(meta = kind::read())]
    async fn numbers_user(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(USER.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 换号记录（新的在前）：旧号、新号、等级、来源（change 改号卡 / ticket 靓号券 / draw 摇号 / frozen 换回旧号 / admin 管理员指定 / grant 物品发放 / rollback 回滚）、用掉的权益。
    ///
    /// items[].id 即 numbers_rollback 的 history_id。
    #[tool(meta = kind::read())]
    async fn numbers_history(&self, Parameters(p): Parameters<UserPageParams>) -> ToolResult {
        Ok(Reply(
            HISTORY
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 号码权益流水（新的在前）：每笔发放与使用的变动量、变动后余额、来源（item_grant / level / card_key / points_store / lottery / invite / leaderboard / promo / rewarded_ad / admin / change / draw / boost 用加速卡 / refund）与单号。
    #[tool(meta = kind::read())]
    async fn numbers_ledger(&self, Parameters(p): Parameters<LedgerParams>) -> ToolResult {
        Ok(Reply(
            LEDGER
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "kind" => p.kind, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 摇号单（新的在前）：候选号与各自等级、当时的号运、状态、选中的号、锁定到期时间。
    #[tool(meta = kind::read())]
    async fn numbers_draws(&self, Parameters(p): Parameters<UserPageParams>) -> ToolResult {
        Ok(Reply(
            DRAWS
                .at(path! {"appkey" => p.app})
                .query(q! {"userId" => p.user_id, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 号码占用列表：保留号、冻结中的旧号（带原主人）、摇号锁定的候选号、短号申请锁定的号，含备注与到期时间。
    #[tool(meta = kind::read())]
    async fn numbers_holds(&self, Parameters(p): Parameters<HoldsParams>) -> ToolResult {
        Ok(Reply(
            HOLDS
                .at(path! {"appkey" => p.app})
                .query(q! {"kind" => p.kind, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    // ── 写操作 ──

    /// 给用户指定号码：不扣权益、不看冷却，用户原来的号按冻结天数冻结。
    ///
    /// 会立即改掉用户展示与被查找用的号码；force 会占用保留号或别人冻结中的旧号。执行前向用户复述用户、号码与是否 force 并确认；撤销用 numbers_rollback。
    #[tool(meta = kind::destructive())]
    async fn numbers_assign(&self, Parameters(p): Parameters<AssignParams>) -> ToolResult {
        Ok(Reply(
            ASSIGN
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"number" => p.number, "force" => p.force, "note" => or_none(&p.note)})
                .await?,
        ))
    }

    /// 把用户的号码回到某次换号之前的那个号（强制，不扣权益、不看冷却）。
    ///
    /// 当前号码会被换下并冻结，那次换号用掉的权益不退。执行前向用户复述用户与要回到的号码并确认。
    #[tool(meta = kind::destructive())]
    async fn numbers_rollback(&self, Parameters(p): Parameters<RollbackParams>) -> ToolResult {
        Ok(Reply(
            ROLLBACK
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"historyId" => p.history_id})
                .await?,
        ))
    }

    /// 调整一个用户的号码权益余额，返回调整后的全部权益。
    ///
    /// 扣减不可撤回（只能再发放补回）：执行前向用户复述种类、等级、数量与原因并确认。
    #[tool(meta = kind::destructive())]
    async fn numbers_adjust_rights(&self, Parameters(p): Parameters<AdjustRightsParams>) -> ToolResult {
        if p.delta == 0 {
            fail!("delta 不能为 0");
        }
        if p.kind == "ticket" && !(1..=4).contains(&p.level) {
            fail!("靓号券的 level 须为 1–4（1 精品 2 稀有 3 传说 4 至尊）");
        }
        if p.kind != "ticket" && p.level != 0 {
            fail!("{} 的 level 须为 0", p.kind);
        }
        Ok(Reply(
            RIGHTS
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"kind" => p.kind, "level" => p.level, "delta" => p.delta, "note" => or_none(&p.note)})
                .await?,
        ))
    }

    /// 把一批号码设为保留号：用户自选与摇号都拿不到，只能管理员 force 指定。已有人在用或格式不对的跳过，结果里分 reserved / skipped。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_reserve(&self, Parameters(p): Parameters<ReserveParams>) -> ToolResult {
        Ok(Reply(
            RESERVE
                .at(path! {"appkey" => p.app})
                .body(body! {"numbers" => p.numbers, "note" => or_none(&p.note), "expiresAt" => or_none(&p.expires_at)})
                .await?,
        ))
    }

    /// 删掉一条号码占用：保留号放出（之后任何人可自选或摇到）、冻结的旧号提前解除（原主人失去免费换回的机会）、锁定的候选号释放。
    ///
    /// 不可撤回：放出后号码可能马上被别人换走。执行前向用户复述号码与占用种类并确认，可先用 numbers_inspect 查看。
    #[tool(meta = kind::destructive())]
    async fn numbers_release(&self, Parameters(p): Parameters<ReleaseParams>) -> ToolResult {
        Ok(Reply(RELEASE.at(path! {"appkey" => p.app, "number" => p.number}).await?))
    }

    // ── 号码规则（会员档位的号码尾数档位） ──

    /// 号码规则（按优先级排列）连同编辑用的目录：匹配方式、锚定、生日格式、受众（含本应用的会员档位 id 与名称）、花费、保留策略；
    /// 另附短号设置、档位方案（各类人的换号冷却）、默认保留策略。改规则前先看它。
    #[tool(meta = kind::read())]
    async fn numbers_rules(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let catalog = CATALOG.at(path! {"appkey" => p.app}).await?;
        let current = as_object(Some(&current).filter(|value| !is_falsy(value)));
        let catalog = as_object(Some(&catalog).filter(|value| !is_falsy(value)));
        let or_empty = |key: &str| current.get(key).filter(|value| !is_falsy(value)).cloned().unwrap_or(json!([]));
        let get = |map: &Map<String, Value>, key: &str| map.get(key).cloned().unwrap_or(Value::Null);
        Ok(Reply(json!({
            "rules": or_empty("rules"),
            "short": get(&current, "short"),
            "profiles": or_empty("profiles"),
            "retention": get(&current, "retention"),
            "catalog": get(&catalog, "rules"),
            "patterns": get(&catalog, "patterns"),
        })))
    }

    /// 新建或修改一条号码规则（按 id 匹配；没有 id 或 id 不存在就新建），返回保存后的整份设置。
    ///
    /// 后端保存前会体检：规则写错、或把默认位数的号几乎全部排除（新用户发不出号）会被拒绝。改动会影响用户能自选 / 摇到哪些号、
    /// 花什么，并可能让已持有的号进入收回流程，建议先用 numbers_preview_rules 预览；执行前向用户复述改动。
    #[tool(meta = kind::write())]
    async fn numbers_upsert_rule(&self, Parameters(p): Parameters<UpsertRuleParams>) -> ToolResult {
        let rule = p.rule;
        let position = p.position;
        save_rules(&p.app, move |mut rules| {
            let rule_id = rule.get("id").filter(|value| !is_falsy(value)).cloned();
            let index = rule_id.as_ref().and_then(|id| rules.iter().position(|r| r.get("id") == Some(id)));
            let Some(index) = index else {
                let target = match position {
                    None => rules.len(),
                    Some(position) => ((position - 1).max(0) as usize).min(rules.len()),
                };
                rules.insert(target, Value::Object(rule));
                return Ok(rules);
            };
            let mut merged = as_object(Some(&rules[index]));
            merged.extend(rule);
            rules.remove(index);
            let target = match position {
                None => index,
                Some(position) => ((position - 1).max(0) as usize).min(rules.len()),
            };
            rules.insert(target, Value::Object(merged));
            Ok(rules)
        })
        .await
    }

    /// 删除一条号码规则，返回保存后的整份设置。
    ///
    /// 已按这条规则取得的号码不受影响（不再受它的保留策略约束），之后命中它的号改按后面的规则或默认规则判。执行前向用户复述规则名并确认。
    #[tool(meta = kind::destructive())]
    async fn numbers_delete_rule(&self, Parameters(p): Parameters<RuleIdParams>) -> ToolResult {
        let rule_id = p.rule_id;
        save_rules(&p.app, move |mut rules| {
            let index = rule_index(&rules, &rule_id)?;
            rules.remove(index);
            Ok(rules)
        })
        .await
    }

    /// 调整一条号码规则的优先级（列表顺序），返回保存后的整份设置。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_move_rule(&self, Parameters(p): Parameters<MoveRuleParams>) -> ToolResult {
        let rule_id = p.rule_id;
        let position = p.position;
        save_rules(&p.app, move |mut rules| {
            let item = rules.remove(rule_index(&rules, &rule_id)?);
            let target = ((position - 1).max(0) as usize).min(rules.len());
            rules.insert(target, item);
            Ok(rules)
        })
        .await
    }

    /// 启用或停用一条号码规则（停用后它既不判定也不约束保留），返回保存后的整份设置。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_set_rule_enabled(&self, Parameters(p): Parameters<SetRuleEnabledParams>) -> ToolResult {
        let rule_id = p.rule_id;
        let enabled = p.enabled;
        save_rules(&p.app, move |mut rules| {
            let index = rule_index(&rules, &rule_id)?;
            if let Value::Object(rule) = &mut rules[index] {
                rule.insert("enabled".into(), Value::Bool(enabled));
            }
            Ok(rules)
        })
        .await
    }

    /// 修改短号设置、短号申请、档位方案与默认保留策略（只改给出的项），返回保存后的整份设置。执行前向用户复述改动。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_save_rule_settings(&self, Parameters(p): Parameters<SaveRuleSettingsParams>) -> ToolResult {
        let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
        let mut body = settings_body(&current);
        let original_short = as_object(body.get("short").filter(|value| !is_falsy(value)));
        let mut short = original_short.clone();
        let short_values = [
            ("enabled", to_json(p.short_enabled)),
            ("lengths", to_json(&p.short_lengths)),
            ("grant", to_json(p.short_grant)),
            ("quotas", to_json(&p.short_quotas)),
        ];
        for (key, value) in short_values {
            if !value.is_null() {
                short.insert(key.into(), value);
            }
        }
        let mut apply = as_object(short.get("apply").filter(|value| !is_falsy(value)));
        let apply_values = [
            ("enabled", to_json(p.apply_enabled)),
            ("lengths", to_json(&p.apply_lengths)),
            ("holdDays", to_json(p.apply_hold_days)),
            ("rejectCooldownHours", to_json(p.apply_reject_cooldown_hours)),
            ("audience", to_json(&p.apply_audience)),
        ];
        for (key, value) in apply_values {
            if !value.is_null() {
                apply.insert(key.into(), value);
            }
        }
        if p.apply_audience.as_deref().is_some_and(|audience| audience != "tier") {
            apply.remove("tierId");
        }
        if let Some(tier_id) = p.apply_tier_id {
            apply.insert("tierId".into(), json!(tier_id));
        }
        if !apply.is_empty() {
            short.insert("apply".into(), Value::Object(apply));
        }
        let mut changed = short != original_short;
        body.insert("short".into(), Value::Object(short));
        if let Some(profiles) = p.profiles {
            body.insert("profiles".into(), to_json(profiles));
            changed = true;
        }
        let mut retention = as_object(body.get("retention").filter(|value| !is_falsy(value)));
        if let Some(mode) = p.retention_mode {
            retention.insert("mode".into(), json!(mode));
            changed = true;
        }
        if let Some(grace_days) = p.retention_grace_days {
            retention.insert("graceDays".into(), json!(grace_days));
            changed = true;
        }
        body.insert("retention".into(), Value::Object(retention));
        if !changed {
            fail!("至少给一个要修改的项");
        }
        Ok(Reply(SETTINGS_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(body)).await?))
    }

    /// 预览号码规则（只算不写）：体检结论（错误 / 提醒 / 说明，含规则遮挡与等级冲突）、发号排除条件；给了号码时还有它的等级、
    /// 命中的规则（按优先级）、每类人（非会员 / 会员 / 永久会员 / 各会员档位）能不能自选或摇到、花什么、冷却与保留策略，以及指定用户的结论。
    #[tool(meta = kind::read())]
    async fn numbers_preview_rules(&self, Parameters(p): Parameters<PreviewRulesParams>) -> ToolResult {
        let mut payload = Map::new();
        if !p.number.is_empty() {
            payload.insert("number".into(), json!(p.number));
        }
        if let Some(user_id) = p.user_id.filter(|id| *id != 0) {
            payload.insert("userId".into(), json!(user_id));
        }
        if let Some(rules) = p.rules {
            let current = SETTINGS.at(path! {"appkey" => p.app}).await?;
            let mut draft = settings_body(&current);
            draft.insert("rules".into(), to_json(rules));
            payload.insert("settings".into(), Value::Object(draft));
        }
        Ok(Reply(PREVIEW.at(path! {"appkey" => p.app}).body(Value::Object(payload)).await?))
    }

    /// 号码设置的改动日志（新的在前）：操作人、时间、改了哪些项（含规则的新增 / 修改 / 删除 / 顺序），以及改动前后的整份设置。
    #[tool(meta = kind::read())]
    async fn numbers_settings_log(&self, Parameters(p): Parameters<SettingsLogParams>) -> ToolResult {
        Ok(Reply(SETTINGS_LOG.at(path! {"appkey" => p.app}).query(q! {"page" => p.page, "limit" => p.limit}).await?))
    }

    /// 按号码规则统计：当前按这条规则持有号码的人数、已失去资格等待收回的人数、近 7 天与累计按它换上的次数（已删除的规则也列出）。
    #[tool(meta = kind::read())]
    async fn numbers_rule_stats(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(RULE_STATS.at(path! {"appkey" => p.app}).await?))
    }

    /// 号码库存：1–12 位每个位数在用、保留、冻结、摇号候选各多少、号码空间多大，短号是否开放、配额与剩余（-1 为不限）。
    #[tool(meta = kind::read())]
    async fn numbers_inventory(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(INVENTORY.at(path! {"appkey" => p.app}).await?))
    }

    /// 按位数一次保留一批短号（4 位最多 9000 个）：用户自选与摇号都拿不到，只能管理员指定；有人在用的跳过。执行前向用户复述位数与范围。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_reserve_bulk(&self, Parameters(p): Parameters<ReserveBulkParams>) -> ToolResult {
        Ok(Reply(
            RESERVE_BULK
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "lengths" => p.lengths, "rule" => or_none(&p.rule_id), "note" => or_none(&p.note),
                    "expiresAt" => or_none(&p.expires_at),
                })
                .await?,
        ))
    }

    /// 立即对本应用跑一轮号码保留巡检（平时每十分钟一轮）：按规则取得号码、已失去资格的人记下收回时间并发站内信，宽限期到了的收回成普通号。
    /// 返回检查人数、新进入收回流程、恢复资格、已收回的数量。会真的收回号码，执行前向用户确认。
    #[tool(meta = kind::write())]
    async fn numbers_sweep_retention(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(SWEEP.at(path! {"appkey" => p.app}).await?))
    }

    /// 收回用户的号码：换成一个默认位数的普通号，原号冻结给本人（冻结期内恢复资格可免费换回）。不可直接撤销（可用 numbers_assign 指定回去）。执行前复述用户与原因并确认。
    #[tool(meta = kind::destructive())]
    async fn numbers_reclaim(&self, Parameters(p): Parameters<ReclaimParams>) -> ToolResult {
        Ok(Reply(
            RECLAIM
                .at(path! {"appkey" => p.app, "userId" => p.user_id})
                .body(body! {"note" => or_none(&p.note)})
                .await?,
        ))
    }

    /// 结束用户当前的换号冷却（上次换号时间不变，下一次自己换号重新计冷却）。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_reset_cooldown(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(COOLDOWN_RESET.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    /// 让用户当前的号码脱离号码规则：不再受保留策略约束、会员到期也不会被收回（清掉已记的收回时间）。执行前向用户确认。
    #[tool(meta = kind::write_idempotent())]
    async fn numbers_exempt_retention(&self, Parameters(p): Parameters<UserParams>) -> ToolResult {
        Ok(Reply(RETENTION_EXEMPT.at(path! {"appkey" => p.app, "userId" => p.user_id}).await?))
    }

    // ── 短号申请 ──

    /// 短号申请的审核列表与各状态计数：每条带申请的号码与等级、理由、申请人的账号 / 昵称 / 当前号码 / 会员档位 / 注册时间 / 等级、
    /// 在本应用的申请与发放次数、封禁记录、同设备其他账号的待审核申请数。待审核的按提交先后排（先来先审）。
    #[tool(meta = kind::read())]
    async fn numbers_applications(&self, Parameters(p): Parameters<ApplicationsParams>) -> ToolResult {
        Ok(Reply(
            APPLICATIONS
                .at(path! {"appkey" => p.app})
                .query(q! {"status" => p.status, "q" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 发放一条待审核的短号申请：申请人换上这个号（不扣权益、不看冷却），旧号按设置冻结给本人，并发站内信。执行前向用户复述申请人与号码并确认。
    #[tool(meta = kind::write())]
    async fn numbers_approve_application(&self, Parameters(p): Parameters<ApproveApplicationParams>) -> ToolResult {
        Ok(Reply(
            APPLICATION_APPROVE
                .at(path! {"appkey" => p.app, "applicationId" => p.application_id})
                .body(body! {"note" => or_none(&p.note)})
                .await?,
        ))
    }

    /// 不发放一条待审核的短号申请：号码放出，申请人收到带原因的站内信，并按设置开始再次申请的冷却。执行前向用户复述并确认。
    #[tool(meta = kind::write())]
    async fn numbers_reject_application(&self, Parameters(p): Parameters<RejectApplicationParams>) -> ToolResult {
        Ok(Reply(
            APPLICATION_REJECT
                .at(path! {"appkey" => p.app, "applicationId" => p.application_id})
                .body(body! {"note" => p.reason})
                .await?,
        ))
    }

    /// 批量发放或不发放短号申请：逐条各自处理，返回成功的编号与失败的原因。执行前向用户复述条数与动作并确认。
    #[tool(meta = kind::write())]
    async fn numbers_batch_applications(&self, Parameters(p): Parameters<BatchApplicationsParams>) -> ToolResult {
        if p.action == "reject" && p.note.trim().is_empty() {
            fail!("不发放要写原因");
        }
        Ok(Reply(
            APPLICATIONS_BATCH
                .at(path! {"appkey" => p.app})
                .body(body! {"ids" => p.ids, "action" => p.action, "note" => or_none(&p.note)})
                .await?,
        ))
    }
}
