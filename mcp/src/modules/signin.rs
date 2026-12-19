//! 签到：签到统计与明细、签到奖励策略（查看 / 修改 / 试算 / 重置 / 模板）、自动签到开放策略。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, Page, Reply, ToolResult, kind};
use crate::{body, fail, path, q, routes};

routes! {
    STATS = GET "/api/admin/apps/:appkey/signin/stats";
    RECORDS = GET "/api/admin/apps/:appkey/signin/records";
    REWARD = GET "/api/admin/apps/:appkey/signin-reward";
    REWARD_UPDATE = PUT "/api/admin/apps/:appkey/signin-reward";
    REWARD_TEST = POST "/api/admin/apps/:appkey/signin-reward/test";
    REWARD_RESET = POST "/api/admin/apps/:appkey/signin-reward/reset";
    REWARD_TEMPLATES = GET "/api/admin/apps/signin-reward/templates";
    AUTO_SIGN = GET "/api/admin/apps/:appkey/auto-sign";
    AUTO_SIGN_UPDATE = PUT "/api/admin/apps/:appkey/auto-sign";
}

fn default_days() -> i64 {
    14
}

fn default_limit() -> i64 {
    20
}

fn default_one() -> i64 {
    1
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct StatsParams {
    pub app: AppRef,
    /// 统计最近 N 天
    #[serde(default = "default_days")]
    #[schemars(range(min = 1, max = 90))]
    pub days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RecordsParams {
    pub app: AppRef,
    /// 只看某个用户（管理端用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 按账号 / 昵称搜索
    #[serde(default)]
    pub keyword: String,
    /// 签到来源（取值见 signin_stats 的 sources），留空不限
    #[serde(default)]
    pub source: String,
    /// 命中的奖励规则类型（策略规则的 bonusType），留空不限
    #[serde(default)]
    pub bonus_type: String,
    /// 日期 YYYY-MM-DD（服务器时区），留空不限
    #[serde(default)]
    #[schemars(pattern(r"^(\d{4}-\d{2}-\d{2})?$"))]
    pub date_from: String,
    /// 日期 YYYY-MM-DD（服务器时区），留空不限
    #[serde(default)]
    #[schemars(pattern(r"^(\d{4}-\d{2}-\d{2})?$"))]
    pub date_to: String,
    #[serde(default)]
    pub page: Page,
    /// 每页条数
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 100))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TestRewardParams {
    pub app: AppRef,
    /// 草稿策略（与 policy 同形）；不传按应用已保存的策略试算
    #[serde(default)]
    pub policy: Option<Map<String, Value>>,
    /// 假设的连续签到天数（含这一次）
    #[serde(default = "default_one")]
    #[schemars(range(min = 1))]
    pub consecutive_days: i64,
    /// 假设的累计签到次数
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub total_sign_ins: i64,
    /// 假设的用户当前经验（影响等级倍率）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub user_experience: i64,
    /// 假设的签到时刻（ISO 8601），留空为现在（影响按星期 / 日期的规则）
    #[serde(default)]
    pub occurred_at: String,
    /// 从这一天起逐日推演连续签到 N 天的奖励，0 不推演
    #[serde(default)]
    #[schemars(range(min = 0, max = 120))]
    pub simulate_days: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateRewardPolicyParams {
    pub app: AppRef,
    /// 签到奖励策略（与 signin_reward_policy 返回的 policy 同形）：name、description、enabled、timezone、baseIntegral、baseExperience、firstSignInExperienceBonus、consecutiveExperienceStep、consecutiveExperienceStepCap、applyLevelExperienceMultiplier、maxIntegralReward、maxExperienceReward、rules[{key,name,enabled,priority,group,expression,bonusType,integralMultiplierDelta,integralBonus,experienceMultiplierDelta,…}]、milestones[…]
    pub policy: Map<String, Value>,
    /// true：policy 只写要改的顶层字段，与现有策略浅合并（rules / milestones 给了就整体替换）；false：policy 是完整策略，整体覆盖
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub merge: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateAutoSignParams {
    pub app: AppRef,
    /// 是否开放自动签到（关闭时所有人暂停，个人设置保留）
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 开放对象：all 所有用户 / vip 有效会员 / lifetime 仅永久会员 / feature 持有指定功能
    #[serde(default)]
    #[schemars(extend("enum" = ["all", "vip", "lifetime", "feature", null]))]
    pub audience: Option<String>,
    /// 开放对象为 vip 时，试用会员是否算在内
    #[serde(default)]
    pub include_trial: Option<bool>,
    /// 开放对象为 feature 时要求持有的功能标识
    #[serde(default)]
    pub feature_tag: Option<String>,
}

/// 从「签到奖励策略」视图里取出策略本体（视图可能直接就是策略）。
fn policy_of(view: &Value) -> Map<String, Value> {
    if let Some(policy) = view.get("policy").and_then(Value::as_object) {
        return policy.clone();
    }
    view.as_object().cloned().unwrap_or_default()
}

/// 值是否为「真」（与 Python 的真值判断一致）。
fn truthy(value: Option<&Value>) -> bool {
    match value {
        None | Some(Value::Null) => false,
        Some(Value::Bool(flag)) => *flag,
        Some(Value::Number(number)) => number.as_f64().is_some_and(|n| n != 0.0),
        Some(Value::String(text)) => !text.is_empty(),
        Some(Value::Array(items)) => !items.is_empty(),
        Some(Value::Object(map)) => !map.is_empty(),
    }
}

#[tool_router(router = signin_router, vis = "pub(crate)")]
impl AegisServer {
    /// 应用签到统计：今日 / 区间签到人数与次数、按天趋势、连签分布、来源分布、发放的积分与经验。
    #[tool(meta = kind::read())]
    async fn signin_stats(&self, Parameters(p): Parameters<StatsParams>) -> ToolResult {
        Ok(Reply(STATS.at(path! {"appkey" => p.app}).query(q! {"days" => p.days}).await?))
    }

    /// 签到明细：每次签到的用户、时间、连签天数、来源、获得的积分与经验、命中的规则。
    #[tool(meta = kind::read())]
    async fn signin_records(&self, Parameters(p): Parameters<RecordsParams>) -> ToolResult {
        if !p.date_from.is_empty() && !p.date_to.is_empty() && p.date_from > p.date_to {
            fail!("date_from 不能晚于 date_to");
        }
        Ok(Reply(
            RECORDS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "userId" => p.user_id, "keyword" => p.keyword, "source" => p.source, "bonusType" => p.bonus_type,
                    "dateFrom" => p.date_from, "dateTo" => p.date_to, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 应用当前的签到奖励策略（基础积分 / 经验、连签递增、上限、规则表达式与里程碑；isDefault 表示未自定义）。
    #[tool(meta = kind::read())]
    async fn signin_reward_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(REWARD.at(path! {"appkey" => p.app}).await?))
    }

    /// 平台内置的签到奖励策略模板（balanced 默认基线 / growth 拉新 / retention 长周期留存），可作为 signin_update_reward_policy 的起点。
    #[tool(meta = kind::read())]
    async fn signin_reward_templates(&self) -> ToolResult {
        Ok(Reply(REWARD_TEMPLATES.call().await?))
    }

    /// 试算签到奖励：给定连签天数等条件，算出能拿多少积分 / 经验、命中哪些规则；可逐日推演。不写入任何数据。
    ///
    /// 修改策略前先用草稿 policy 试算确认效果。后端按写权限（app:write）鉴权，只读密钥不可用。
    #[tool(meta = kind::write_idempotent())]
    async fn signin_test_reward(&self, Parameters(p): Parameters<TestRewardParams>) -> ToolResult {
        let simulate_days = (p.simulate_days != 0).then_some(p.simulate_days);
        Ok(Reply(
            REWARD_TEST
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "policy" => p.policy, "consecutiveDays" => p.consecutive_days, "totalSignIns" => p.total_sign_ins,
                    "userExperience" => p.user_experience,
                    "occurredAt" => (!p.occurred_at.is_empty()).then_some(&p.occurred_at),
                    "simulateDays" => simulate_days,
                })
                .await?,
        ))
    }

    /// 修改签到奖励策略，之后的签到立即按新策略发奖。执行前先用 signin_test_reward 试算，并向用户确认改动。
    ///
    /// 校验失败（表达式错误、数值越界）返回 40067 与逐项原因。想回到平台默认用 signin_reset_reward_policy。
    #[tool(meta = kind::write())]
    async fn signin_update_reward_policy(&self, Parameters(p): Parameters<UpdateRewardPolicyParams>) -> ToolResult {
        if p.policy.is_empty() {
            fail!("policy 不能为空");
        }
        let mut data = if p.merge {
            let mut data = policy_of(&REWARD.at(path! {"appkey" => p.app}).await?);
            data.extend(p.policy);
            data
        } else {
            p.policy
        };
        data.remove("isDefault");
        Ok(Reply(REWARD_UPDATE.at(path! {"appkey" => p.app}).body(json!({"policy": data})).await?))
    }

    /// 把签到奖励策略重置为平台默认（自定义的规则与里程碑全部丢弃，不可恢复）。执行前先用 signin_reward_policy 备份并向用户确认。
    #[tool(meta = kind::destructive())]
    async fn signin_reset_reward_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(REWARD_RESET.at(path! {"appkey" => p.app}).await?))
    }

    /// 自动签到的开放策略与使用情况：开放对象、开启了自动签到的用户数、今日自动签到次数、近期趋势。
    #[tool(meta = kind::read())]
    async fn signin_auto_sign(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(AUTO_SIGN.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改自动签到开放策略。只传要改的字段，其余保持原值。收紧范围不会改动任何人的个人设置，资格恢复后照常生效。
    #[tool(meta = kind::write())]
    async fn signin_update_auto_sign(&self, Parameters(p): Parameters<UpdateAutoSignParams>) -> ToolResult {
        let overview = AUTO_SIGN.at(path! {"appkey" => p.app}).await?;
        let mut merged = overview.get("policy").and_then(Value::as_object).cloned().unwrap_or_default();
        merged.remove("isDefault");
        let patch = body! {
            "enabled" => p.enabled, "audience" => p.audience, "includeTrial" => p.include_trial, "featureTag" => p.feature_tag,
        };
        if let Value::Object(patch) = patch {
            merged.extend(patch);
        }
        if merged.get("audience").and_then(Value::as_str) == Some("feature") && !truthy(merged.get("featureTag")) {
            fail!("开放对象为 feature 时需要 feature_tag");
        }
        Ok(Reply(AUTO_SIGN_UPDATE.at(path! {"appkey" => p.app}).body(json!({"policy": merged})).await?))
    }
}
