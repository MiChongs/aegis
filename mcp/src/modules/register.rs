//! 注册准入（IP 与设备）：策略与按规则编辑、模拟、IP 查询与设备查询（含两边关联）、解除限制、惩罚期、地址与设备名单、拦截记录、注册台账。

use std::collections::BTreeMap;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolError, ToolResult, kind, non_empty};
use crate::{body, fail, path, q, routes};

routes! {
    OVERVIEW = GET "/api/admin/apps/:appkey/register-ip";
    POLICY = GET "/api/admin/apps/:appkey/register-ip/policy";
    POLICY_SAVE = PUT "/api/admin/apps/:appkey/register-ip/policy";
    SIMULATE = POST "/api/admin/apps/:appkey/register-ip/simulate";
    INSPECT_IP = GET "/api/admin/apps/:appkey/register-ip/inspect";
    INSPECT_DEVICE = GET "/api/admin/apps/:appkey/register-ip/devices/inspect";
    RELEASE = POST "/api/admin/apps/:appkey/register-ip/release";
    PENALTIES = GET "/api/admin/apps/:appkey/register-ip/penalties";
    EVENTS = GET "/api/admin/apps/:appkey/register-ip/events";
    REGISTRATIONS = GET "/api/admin/apps/:appkey/register-ip/registrations";
    IP_LISTS = GET "/api/admin/apps/:appkey/register-ip/lists";
    IP_LISTS_ADD = POST "/api/admin/apps/:appkey/register-ip/lists";
    IP_LIST_UPDATE = PUT "/api/admin/apps/:appkey/register-ip/lists/:id";
    IP_LISTS_DELETE = POST "/api/admin/apps/:appkey/register-ip/lists/delete";
    DEVICE_LISTS = GET "/api/admin/apps/:appkey/register-ip/device-lists";
    DEVICE_LISTS_ADD = POST "/api/admin/apps/:appkey/register-ip/device-lists";
    DEVICE_LIST_UPDATE = PUT "/api/admin/apps/:appkey/register-ip/device-lists/:id";
    DEVICE_LISTS_DELETE = POST "/api/admin/apps/:appkey/register-ip/device-lists/delete";
}

fn default_target() -> String {
    "ip".to_owned()
}

fn default_password() -> String {
    "password".to_owned()
}

fn default_penalties_limit() -> i64 {
    100
}

/// 读取当前保存的策略（view.policy），没有时为空对象。
async fn current_policy(app: &AppRef) -> Result<Map<String, Value>, ToolError> {
    let view = POLICY.at(path! {"appkey" => app}).await?;
    Ok(view.get("policy").and_then(Value::as_object).cloned().unwrap_or_default())
}

/// 嵌套对象按字段合并：现有值在前，patch 覆盖。
fn merge_nested(current: &Map<String, Value>, key: &str, patch: &Map<String, Value>) -> Value {
    let mut out = current.get(key).and_then(Value::as_object).cloned().unwrap_or_default();
    out.extend(patch.clone());
    Value::Object(out)
}

/// 与 Python 真值判断一致：None、false、0、空串、空数组、空对象为假。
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

// ═══════════════════════ 参数 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    pub app: AppRef,
    /// 统计天数，0 用默认 7 天
    #[serde(default)]
    #[schemars(range(min = 0, max = 90))]
    pub days: i64,
    /// IANA 时区（如 Asia/Shanghai），按它划分自然日；留空用服务器默认
    #[serde(default)]
    pub tz: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AppParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdatePolicyParams {
    pub app: AppRef,
    /// 是否开启注册准入
    #[serde(default)]
    pub enabled: Option<bool>,
    /// enforce 拦截 / observe 只记录本该拦截的注册、一律放行（新规则先观察）
    #[serde(default)]
    #[schemars(extend("enum" = ["enforce", "observe", null]))]
    pub mode: Option<String>,
    /// 配额规则（整体替换；单条增改用 register_upsert_rule）。每条 {id, name, enabled, scope, windowSeconds（0 为累计，ip_devices / device_ips / app 必须有窗口）, limit, action: reject|challenge|observe, methods: [password|sms|oauth|cardkey]}
    #[serde(default)]
    pub rules: Option<Vec<Map<String, Value>>>,
    /// 地址聚合口径 {ipv4Subnet, ipv6Host, ipv6Subnet}（与现有值合并）
    #[serde(default)]
    pub network: Option<Map<String, Value>>,
    /// 惩罚期 {enabled, strikes, strikeWindowSeconds, baseSeconds, multiplier, maxSeconds, scope: ip|subnet, device: 设备规则拒绝时罚设备}（与现有值合并）
    #[serde(default)]
    pub penalty: Option<Map<String, Value>>,
    /// 突增检测 {enabled, windowMinutes, baselineMinutes, sensitivity, minRegistrations, action, tightenFactor}（与现有值合并）
    #[serde(default)]
    pub surge: Option<Map<String, Value>>,
    /// 运营商限制 {enabled, keywords, action}（与现有值合并；keywords 整体替换）
    #[serde(default)]
    pub isp: Option<Map<String, Value>>,
    /// 属地限制 {mode: off|allow|deny, regions: ["中国", "中国/广东"], action, unknown: allow|reject}（与现有值合并）
    #[serde(default)]
    pub geo: Option<Map<String, Value>>,
    /// 设备标识要求 {missing: allow|challenge|reject, invalid: allow|challenge|reject, minLength}（与现有值合并）
    #[serde(default)]
    pub device: Option<Map<String, Value>>,
    /// 拿不到注册 IP 时
    #[serde(default)]
    #[schemars(extend("enum" = ["allow", "reject", null]))]
    pub missing_ip: Option<String>,
    /// 计数存储故障时：open 放行 / closed 拒绝
    #[serde(default)]
    #[schemars(extend("enum" = ["open", "closed", null]))]
    pub fail_mode: Option<String>,
    /// 配额拒绝的提示，可用 {limit}、{window} 占位；空串恢复默认
    #[serde(default)]
    pub reject_message: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertRuleParams {
    pub app: AppRef,
    /// 规则 ID（字母、数字、横线）；已存在则修改，否则新增
    #[schemars(length(min = 1, max = 32))]
    pub rule_id: String,
    /// 统计主体：ip 同一地址（IPv6 按 /64 聚合）、subnet 同一网段、device 同一设备、ip_devices 同一地址下的不同设备数（群控）、device_ips 同一设备用过的不同地址数（代理池）、city 同一城市、app 整个应用
    #[serde(default)]
    #[schemars(extend("enum" = ["ip", "subnet", "device", "ip_devices", "device_ips", "city", "app", null]))]
    pub scope: Option<String>,
    /// 统计窗口秒数，0 为累计（不限时间）；至少 60
    #[serde(default)]
    #[schemars(range(min = 0, max = 31_536_000))]
    pub window_seconds: Option<i64>,
    /// 窗口内最多注册数（去重型主体为最多设备 / 地址数）
    #[serde(default)]
    #[schemars(range(min = 1, max = 1_000_000))]
    pub limit: Option<i64>,
    /// 超出后：reject 拒绝 / challenge 要求图形验证码 / observe 只记录
    #[serde(default)]
    #[schemars(extend("enum" = ["reject", "challenge", "observe", null]))]
    pub action: Option<String>,
    /// 规则名称，留空自动生成
    #[serde(default)]
    pub name: Option<String>,
    /// 是否启用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 只约束这些注册方式；空列表为全部
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["password", "sms", "oauth", "cardkey"]}))]
    pub methods: Option<Vec<String>>,
    /// 新增时插入的位置（0 为最前，留空追加）；规则顺序是同档处置的优先级
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub position: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RemoveRuleParams {
    pub app: AppRef,
    /// 要删除的规则 ID
    #[schemars(length(min = 1))]
    pub rule_id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SimulateParams {
    pub app: AppRef,
    /// 注册地址；留空模拟拿不到 IP
    #[serde(default)]
    pub ip: String,
    /// 设备标识；留空模拟没上报
    #[serde(default)]
    pub device_id: String,
    /// 注册方式
    #[serde(default = "default_password")]
    #[schemars(extend("enum" = ["password", "sms", "oauth", "cardkey"]))]
    pub method: String,
    /// 这次请求已通过图形验证码（加验型处置放行）
    #[serde(default)]
    pub captcha_passed: bool,
    /// 草稿策略（结构同 register_policy 的 policy）；留空用已保存的
    #[serde(default)]
    pub policy: Option<Map<String, Value>>,
    /// 改写某些规则的已有计数 {规则 ID: 数量}，模拟「如果已经注册了 N 个」
    #[serde(default)]
    pub counts: Option<BTreeMap<String, i64>>,
    /// 改写属地 {country, province, city, isp}
    #[serde(default)]
    pub location: Option<Map<String, Value>>,
    /// 假定正在突增；留空用真实状态
    #[serde(default)]
    pub surge_active: Option<bool>,
    /// 假定地址惩罚期剩余分钟；留空用真实值
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub penalty_minutes: Option<i64>,
    /// 假定设备惩罚期剩余分钟；留空用真实值
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub device_penalty_minutes: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InspectIpParams {
    pub app: AppRef,
    /// IPv4 或 IPv6 地址
    pub ip: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct InspectDeviceParams {
    pub app: AppRef,
    /// 设备标识（客户端上报的 X-Device-Id），不分大小写
    pub device: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ReleaseParams {
    pub app: AppRef,
    /// 要解除的地址；与 device 至少给一个
    #[serde(default)]
    pub ip: String,
    /// 要解除的设备标识
    #[serde(default)]
    pub device: String,
    /// 地址一侧：ip 只这个地址 / subnet 连同所在网段
    #[serde(default = "default_target")]
    #[schemars(extend("enum" = ["ip", "subnet"]))]
    pub scope: String,
    /// 清空窗口计数
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub counters: bool,
    /// 解除惩罚期
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub penalty: bool,
    /// 同时清空惩罚等级（再犯从首次时长算起）
    #[serde(default)]
    pub reset_level: bool,
    /// 台账标为已解除：不再计入累计上限（账号不受影响，不可撤回）
    #[serde(default)]
    pub ledger: bool,
    /// 备注，记入拦截记录
    #[serde(default)]
    pub note: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct PenaltiesParams {
    pub app: AppRef,
    /// 最多返回几条
    #[serde(default = "default_penalties_limit")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct EventsParams {
    pub app: AppRef,
    /// 记录类型
    #[serde(default)]
    #[schemars(extend("enum" = ["", "rejected", "challenged", "challenge_passed", "observed", "penalized", "released"]))]
    pub kind: String,
    /// 原因
    #[serde(default)]
    #[schemars(extend("enum" = ["", "missing_ip", "missing_device", "invalid_device", "list_deny", "penalty", "geo", "isp", "surge", "rule", "failure"]))]
    pub reason: String,
    /// 只看某条规则
    #[serde(default)]
    pub rule_id: String,
    /// 注册方式
    #[serde(default)]
    #[schemars(extend("enum" = ["", "password", "sms", "oauth", "cardkey"]))]
    pub method: String,
    /// 地址或网段（CIDR）
    #[serde(default)]
    pub ip: String,
    /// 设备标识（精确）
    #[serde(default)]
    pub device_id: String,
    /// 账号、设备、属地、详情、规则名
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339）
    #[serde(default)]
    pub from_time: IsoTime,
    /// 结束时间（RFC 3339）
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RegistrationsParams {
    pub app: AppRef,
    /// 地址或网段（CIDR）
    #[serde(default)]
    pub ip: String,
    /// 设备标识（精确）
    #[serde(default)]
    pub device_id: String,
    /// 注册方式
    #[serde(default)]
    #[schemars(extend("enum" = ["", "password", "sms", "oauth", "cardkey"]))]
    pub method: String,
    /// true 只看已解除 / false 只看计入上限的；留空全部
    #[serde(default)]
    pub released: Option<bool>,
    /// 账号、设备、属地、运营商
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339）
    #[serde(default)]
    pub from_time: IsoTime,
    /// 结束时间（RFC 3339）
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListsParams {
    pub app: AppRef,
    /// 名单对象：ip 地址名单（单个地址或 CIDR 网段）/ device 设备名单（设备标识）
    #[serde(default = "default_target")]
    #[schemars(extend("enum" = ["ip", "device"]))]
    pub target: String,
    /// 名单类型
    #[serde(default)]
    #[schemars(extend("enum" = ["", "allow", "deny", "elevated"]))]
    pub kind: String,
    /// 地址名单：填地址时列出包含它的网段，否则匹配网段文本与备注；设备名单：匹配标识与备注
    #[serde(default)]
    pub keyword: String,
    /// 包含已过期的
    #[serde(default)]
    pub include_expired: bool,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddListsParams {
    pub app: AppRef,
    /// 地址 / CIDR 网段，或设备标识；最多 500 项
    #[schemars(length(min = 1, max = 500))]
    pub values: Vec<String>,
    /// allow 放行（不受任何规则与惩罚期约束）/ deny 拒绝 / elevated 放宽（配额乘 factor）
    #[schemars(extend("enum" = ["allow", "deny", "elevated"]))]
    pub kind: String,
    /// 名单对象：ip 地址名单（单个地址或 CIDR 网段）/ device 设备名单（设备标识）
    #[serde(default = "default_target")]
    #[schemars(extend("enum" = ["ip", "device"]))]
    pub target: String,
    /// 放宽倍数（kind=elevated 时必填且大于 1）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub factor: f64,
    /// 备注
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
    /// 到期时间（ISO 8601），留空长期有效
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateListParams {
    pub app: AppRef,
    /// 名单项 ID（register_lists 结果里的 id）
    #[schemars(range(min = 1))]
    pub entry_id: i64,
    /// allow 放行（不受任何规则与惩罚期约束）/ deny 拒绝 / elevated 放宽（配额乘 factor）
    #[schemars(extend("enum" = ["allow", "deny", "elevated"]))]
    pub kind: String,
    /// 名单对象：ip 地址名单（单个地址或 CIDR 网段）/ device 设备名单（设备标识）
    #[serde(default = "default_target")]
    #[schemars(extend("enum" = ["ip", "device"]))]
    pub target: String,
    /// 放宽倍数（kind=elevated 时大于 1）
    #[serde(default)]
    #[schemars(range(min = 0, max = 1000))]
    pub factor: f64,
    /// 备注（整体替换）
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
    /// 到期时间，留空改为长期有效
    #[serde(default)]
    pub expires_at: IsoTime,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteListsParams {
    pub app: AppRef,
    /// 名单项 ID 列表
    #[schemars(length(min = 1, max = 500), extend("items" = {"type": "integer", "minimum": 1}))]
    pub ids: Vec<i64>,
    /// 名单对象：ip 地址名单（单个地址或 CIDR 网段）/ device 设备名单（设备标识）
    #[serde(default = "default_target")]
    #[schemars(extend("enum" = ["ip", "device"]))]
    pub target: String,
}

// ═══════════════════════ 工具 ═══════════════════════

#[tool_router(router = register_router, vis = "pub(crate)")]
impl AegisServer {
    /// 注册准入概览：注册与拦截趋势、拦截原因、规则命中、每地址 / 每设备账号数分布、地址 / 网段 / 设备排行、设备最多的地址与换地址最多的设备、正在惩罚期的地址与设备、此刻的突增状态、名单数量。结果里带当前策略。
    #[tool(meta = kind::read())]
    async fn register_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        Ok(Reply(
            OVERVIEW
                .at(path! {"appkey" => p.app})
                .query(q! {"days" => (p.days != 0).then_some(p.days), "tz" => p.tz})
                .await?,
        ))
    }

    /// 读取注册准入策略。configured=false 表示还没保存过、按旧开关「注册 IP 唯一」推导；defaults 是推荐起点。
    #[tool(meta = kind::read())]
    async fn register_policy(&self, Parameters(p): Parameters<AppParams>) -> ToolResult {
        Ok(Reply(POLICY.at(path! {"appkey" => p.app}).await?))
    }

    /// 修改注册准入策略。只传要改的字段：工具先读现有策略再合并保存（嵌套对象按字段合并，rules 整体替换）。需要 app:write。收紧规则前建议先 register_simulate 或把 mode 设为 observe 观察几天。
    #[tool(meta = kind::write_idempotent())]
    async fn register_update_policy(&self, Parameters(p): Parameters<UpdatePolicyParams>) -> ToolResult {
        let mut current = current_policy(&p.app).await?;
        let Value::Object(mut patch) = body!(
            "enabled" => p.enabled, "mode" => p.mode, "rules" => p.rules, "missingIp" => p.missing_ip,
            "failMode" => p.fail_mode, "rejectMessage" => p.reject_message,
        ) else {
            unreachable!("body! 总是返回对象")
        };
        let nested = [
            ("network", &p.network),
            ("penalty", &p.penalty),
            ("surge", &p.surge),
            ("isp", &p.isp),
            ("geo", &p.geo),
            ("device", &p.device),
        ];
        for (key, value) in nested {
            if let Some(value) = value {
                patch.insert(key.to_owned(), merge_nested(&current, key, value));
            }
        }
        if patch.is_empty() {
            fail!("没有要修改的字段");
        }
        current.extend(patch);
        Ok(Reply(POLICY_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(current)).await?))
    }

    /// 新增或修改一条配额规则（按 rule_id），其余规则不动。新增时 scope、limit 必填，window_seconds 默认 3600、action 默认 reject。
    #[tool(meta = kind::write_idempotent())]
    async fn register_upsert_rule(&self, Parameters(p): Parameters<UpsertRuleParams>) -> ToolResult {
        let mut current = current_policy(&p.app).await?;
        let mut rules: Vec<Map<String, Value>> = current
            .get("rules")
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .map(|rule| rule.as_object().cloned().unwrap_or_default())
            .collect();
        // methods 给了空列表表示「全部方式」：新增时不写、修改时去掉该字段
        let methods = p.methods.as_ref().filter(|items| !items.is_empty());
        let Value::Object(fields) = body!(
            "scope" => p.scope, "windowSeconds" => p.window_seconds, "limit" => p.limit, "action" => p.action,
            "name" => p.name, "enabled" => p.enabled, "methods" => methods,
        ) else {
            unreachable!("body! 总是返回对象")
        };
        let existing = rules.iter_mut().find(|rule| rule.get("id").and_then(Value::as_str) == Some(p.rule_id.as_str()));
        if let Some(rule) = existing {
            if fields.is_empty() && p.methods.is_none() {
                fail!("没有要修改的字段");
            }
            rule.extend(fields);
            if p.methods.as_ref().is_some_and(Vec::is_empty) {
                rule.remove("methods");
            }
        } else {
            if p.scope.is_none() || p.limit.is_none() {
                fail!("新增规则时 scope 与 limit 必填");
            }
            let Value::Object(mut rule) = json!({
                "id": p.rule_id, "enabled": true, "windowSeconds": 3600, "action": "reject", "name": "",
            }) else {
                unreachable!("字面量对象")
            };
            rule.extend(fields);
            match p.position.and_then(|position| usize::try_from(position).ok()) {
                Some(position) if position < rules.len() => rules.insert(position, rule),
                _ => rules.push(rule),
            }
        }
        current.insert("rules".into(), Value::Array(rules.into_iter().map(Value::Object).collect()));
        Ok(Reply(POLICY_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(current)).await?))
    }

    /// 删除一条配额规则（按 rule_id）。规则的计数随之失效，不影响已注册的账号。
    #[tool(meta = kind::write_idempotent())]
    async fn register_remove_rule(&self, Parameters(p): Parameters<RemoveRuleParams>) -> ToolResult {
        let mut current = current_policy(&p.app).await?;
        let before: Vec<Value> = current.get("rules").and_then(Value::as_array).cloned().unwrap_or_default();
        let total = before.len();
        let rules: Vec<Value> = before
            .into_iter()
            .filter(|rule| rule.get("id").and_then(Value::as_str) != Some(p.rule_id.as_str()))
            .collect();
        if rules.len() == total {
            fail!("没有 ID 为 {} 的规则；先用 register_policy 查看现有规则", p.rule_id);
        }
        current.insert("rules".into(), Value::Array(rules));
        Ok(Reply(POLICY_SAVE.at(path! {"appkey" => p.app}).body(Value::Object(current)).await?))
    }

    /// 模拟一次注册在注册准入下的判定（计数取真实值、只数不占：不写台账、不占名额、不进惩罚期），返回结论、原因、用户会看到的提示、每条规则的计数与上限，以及地址、设备、名单、属地、惩罚期、突增等事实。
    #[tool(meta = kind::read())]
    async fn register_simulate(&self, Parameters(p): Parameters<SimulateParams>) -> ToolResult {
        let location = p.location.map(|mut location| {
            let resolved = truthy(location.get("country"));
            location.insert("resolved".into(), Value::Bool(resolved));
            location
        });
        Ok(Reply(
            SIMULATE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "policy" => p.policy, "ip" => p.ip, "deviceId" => non_empty(&p.device_id), "method" => p.method,
                    "captchaPassed" => p.captcha_passed, "counts" => p.counts.filter(|counts| !counts.is_empty()),
                    "location" => location, "surgeActive" => p.surge_active,
                    "penaltySeconds" => p.penalty_minutes.map(|minutes| minutes * 60),
                    "devicePenaltySeconds" => p.device_penalty_minutes.map(|minutes| minutes * 60),
                })
                .await?,
        ))
    }

    /// 查一个地址此刻的全部状况：此刻用它注册会怎样、地址一侧各规则用量与腾出名额时间、名单、惩罚期、属地、该地址与同网段注册过的账号、地址下出现过的设备（devices，配合 register_inspect_device 顺藤摸瓜）、最近拦截。
    #[tool(meta = kind::read())]
    async fn register_inspect_ip(&self, Parameters(p): Parameters<InspectIpParams>) -> ToolResult {
        Ok(Reply(INSPECT_IP.at(path! {"appkey" => p.app}).query(q! {"ip" => p.ip}).await?))
    }

    /// 查一台设备此刻的全部状况：标识是否有效、设备名单、设备惩罚期、设备一侧各规则用量、这台设备注册的账号、用过的地址（addresses，配合 register_inspect_ip）、最近拦截。
    #[tool(meta = kind::read())]
    async fn register_inspect_device(&self, Parameters(p): Parameters<InspectDeviceParams>) -> ToolResult {
        Ok(Reply(INSPECT_DEVICE.at(path! {"appkey" => p.app}).query(q! {"device" => p.device}).await?))
    }

    /// 解除一个地址（或网段）和 / 或一台设备的注册限制。会放开对它的约束，执行前先向用户确认对象与范围。
    #[tool(meta = kind::destructive())]
    async fn register_release(&self, Parameters(p): Parameters<ReleaseParams>) -> ToolResult {
        if p.ip.trim().is_empty() && p.device.trim().is_empty() {
            fail!("ip 与 device 至少给一个");
        }
        Ok(Reply(
            RELEASE
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "ip" => non_empty(&p.ip), "device" => non_empty(&p.device), "scope" => p.scope,
                    "counters" => p.counters, "penalty" => p.penalty, "resetLevel" => p.reset_level,
                    "ledger" => p.ledger, "note" => p.note,
                })
                .await?,
        ))
    }

    /// 正在惩罚期的地址、网段与设备（subject 以 device: 开头的是设备），含等级与剩余秒数。
    #[tool(meta = kind::read())]
    async fn register_penalties(&self, Parameters(p): Parameters<PenaltiesParams>) -> ToolResult {
        Ok(Reply(PENALTIES.at(path! {"appkey" => p.app}).query(q! {"limit" => p.limit}).await?))
    }

    /// 注册准入的拦截记录：拒绝、加验、加验后放行、观察、进入惩罚期、管理员解除，最新的在前。
    #[tool(meta = kind::read())]
    async fn register_events(&self, Parameters(p): Parameters<EventsParams>) -> ToolResult {
        Ok(Reply(
            EVENTS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "kind" => p.kind, "reason" => p.reason, "ruleId" => p.rule_id, "method" => p.method, "ip" => p.ip,
                    "deviceId" => p.device_id, "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 注册台账：每个新账号从哪个地址、哪台设备、用什么方式注册的。累计型规则按它数；删号后行仍保留。
    #[tool(meta = kind::read())]
    async fn register_registrations(&self, Parameters(p): Parameters<RegistrationsParams>) -> ToolResult {
        Ok(Reply(
            REGISTRATIONS
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "ip" => p.ip, "deviceId" => p.device_id, "method" => p.method, "released" => p.released,
                    "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 地址名单或设备名单。判定时两边合并：任一边拒绝即拒绝，否则任一边放行即放行，否则取放宽倍数大的。
    #[tool(meta = kind::read())]
    async fn register_lists(&self, Parameters(p): Parameters<ListsParams>) -> ToolResult {
        let route = if p.target == "ip" { IP_LISTS } else { DEVICE_LISTS };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "kind" => p.kind, "keyword" => p.keyword, "expired" => p.include_expired.then_some(true),
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 批量加入地址名单或设备名单，已存在的按新值覆盖。拒绝名单立即生效，执行前先向用户确认对象；无效的设备标识只能加入拒绝名单。
    #[tool(meta = kind::write())]
    async fn register_add_lists(&self, Parameters(p): Parameters<AddListsParams>) -> ToolResult {
        let elevated = p.kind == "elevated";
        if elevated && p.factor <= 1.0 {
            fail!("放宽名单需要 factor 大于 1");
        }
        let route = if p.target == "ip" { IP_LISTS_ADD } else { DEVICE_LISTS_ADD };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app})
                .body(body! {
                    "values" => p.values, "kind" => p.kind, "factor" => elevated.then_some(p.factor),
                    "note" => p.note, "expiresAt" => non_empty(&p.expires_at),
                })
                .await?,
        ))
    }

    /// 修改一项名单的类型、倍数、备注与到期（整体覆盖这几项）。
    #[tool(meta = kind::write_idempotent())]
    async fn register_update_list(&self, Parameters(p): Parameters<UpdateListParams>) -> ToolResult {
        let elevated = p.kind == "elevated";
        if elevated && p.factor <= 1.0 {
            fail!("放宽名单需要 factor 大于 1");
        }
        let route = if p.target == "ip" { IP_LIST_UPDATE } else { DEVICE_LIST_UPDATE };
        let factor = if elevated { json!(p.factor) } else { json!(0) };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app, "id" => p.entry_id})
                .body(json!({
                    "kind": p.kind, "factor": factor, "note": p.note, "expiresAt": non_empty(&p.expires_at),
                }))
                .await?,
        ))
    }

    /// 删除地址名单或设备名单项。删掉放行项会让对应的地址 / 设备重新受规则约束，执行前先向用户确认。
    #[tool(meta = kind::destructive())]
    async fn register_delete_lists(&self, Parameters(p): Parameters<DeleteListsParams>) -> ToolResult {
        let route = if p.target == "ip" { IP_LISTS_DELETE } else { DEVICE_LISTS_DELETE };
        Ok(Reply(route.at(path! {"appkey" => p.app}).body(body! {"ids" => p.ids}).await?))
    }
}
