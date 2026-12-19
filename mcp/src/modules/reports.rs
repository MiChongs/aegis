//! 报表中心：总览、注册、活跃、留存、登录、渠道、设备、地域、付费、通知触达、参与度、漏斗、风险等运营报表。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::route::Route;
use crate::server::AegisServer;
use crate::toolkit::{AppRef, Reply, ToolResult, kind};
use crate::{fail, path, q, routes};

routes! {
    REPORT_OVERVIEW = GET "/api/admin/apps/:appkey/reports/overview";
    REPORT_REGISTRATION = GET "/api/admin/apps/:appkey/reports/registration";
    REPORT_ACTIVE = GET "/api/admin/apps/:appkey/reports/active";
    REPORT_RETENTION = GET "/api/admin/apps/:appkey/reports/retention";
    REPORT_LOGIN = GET "/api/admin/apps/:appkey/reports/login";
    REPORT_CHANNEL = GET "/api/admin/apps/:appkey/reports/channel";
    REPORT_DEVICE = GET "/api/admin/apps/:appkey/reports/device";
    REPORT_REGION = GET "/api/admin/apps/:appkey/reports/region";
    REPORT_PAYMENT = GET "/api/admin/apps/:appkey/reports/payment";
    REPORT_NOTIFICATION = GET "/api/admin/apps/:appkey/reports/notification";
    REPORT_ENGAGEMENT = GET "/api/admin/apps/:appkey/reports/engagement";
    REPORT_ACTIVITY = GET "/api/admin/apps/:appkey/reports/activity";
    REPORT_FUNNEL = GET "/api/admin/apps/:appkey/reports/funnel";
    REPORT_RISK = GET "/api/admin/apps/:appkey/reports/risk";
}

/// 报表名对应的接口；名字已经过参数枚举校验。
fn report_route(name: &str) -> Option<Route> {
    Some(match name {
        "overview" => REPORT_OVERVIEW,
        "registration" => REPORT_REGISTRATION,
        "active" => REPORT_ACTIVE,
        "retention" => REPORT_RETENTION,
        "login" => REPORT_LOGIN,
        "channel" => REPORT_CHANNEL,
        "device" => REPORT_DEVICE,
        "region" => REPORT_REGION,
        "payment" => REPORT_PAYMENT,
        "notification" => REPORT_NOTIFICATION,
        "engagement" => REPORT_ENGAGEMENT,
        "activity" => REPORT_ACTIVITY,
        "funnel" => REPORT_FUNNEL,
        "risk" => REPORT_RISK,
        _ => return None,
    })
}

fn default_tz() -> String {
    "Asia/Shanghai".to_owned()
}

fn default_reports() -> Vec<String> {
    ["overview", "registration", "active", "payment"].map(str::to_owned).to_vec()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GetParams {
    pub app: AppRef,
    /// 报表：overview 总览 / registration 注册 / active 活跃 / retention 留存 / login 登录 / channel 渠道 / device 设备 / region 地域 / payment 付费 / notification 通知触达 / engagement 参与度 / activity 活跃时段 / funnel 漏斗 / risk 风险
    #[schemars(extend("enum" = ["overview", "registration", "active", "retention", "login", "channel", "device", "region", "payment", "notification", "engagement", "activity", "funnel", "risk"]))]
    pub report: String,
    /// 日期 YYYY-MM-DD 或 RFC3339 时刻（按 tz 取日历日，含首尾两天）
    #[schemars(length(min = 8))]
    pub start: String,
    /// 日期 YYYY-MM-DD 或 RFC3339 时刻（按 tz 取日历日，含首尾两天）
    #[schemars(length(min = 8))]
    pub end: String,
    /// 时区，如 Asia/Shanghai；留空用服务器默认
    #[serde(default = "default_tz")]
    pub tz: String,
    /// 时间粒度
    #[serde(default)]
    #[schemars(extend("enum" = ["", "day", "week", "month"]))]
    pub granularity: String,
    /// 留存报表的周期单位
    #[serde(default)]
    #[schemars(extend("enum" = ["", "day", "week"]))]
    pub unit: String,
    /// 留存报表口径：exact 第 N 天当天 / rolling 第 N 天及以后
    #[serde(default)]
    #[schemars(extend("enum" = ["", "exact", "rolling"]))]
    pub mode: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DashboardParams {
    pub app: AppRef,
    /// 日期 YYYY-MM-DD 或 RFC3339 时刻（按 tz 取日历日，含首尾两天）
    #[schemars(length(min = 8))]
    pub start: String,
    /// 日期 YYYY-MM-DD 或 RFC3339 时刻（按 tz 取日历日，含首尾两天）
    #[schemars(length(min = 8))]
    pub end: String,
    /// 时区，如 Asia/Shanghai
    #[serde(default = "default_tz")]
    pub tz: String,
    /// 一次取多张报表
    #[serde(default = "default_reports")]
    #[schemars(extend("items" = {"type": "string", "enum": ["overview", "registration", "active", "retention", "login", "channel", "device", "region", "payment", "notification", "engagement", "activity", "funnel", "risk"]}))]
    pub reports: Vec<String>,
}

#[tool_router(router = reports_router, vis = "pub(crate)")]
impl AegisServer {
    /// 取一张运营报表（按日期区间）。导出 CSV 请在控制台操作。
    #[tool(meta = kind::read())]
    async fn reports_get(&self, Parameters(p): Parameters<GetParams>) -> ToolResult {
        let Some(route) = report_route(&p.report) else {
            fail!("未知报表：{}", p.report);
        };
        Ok(Reply(
            route
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "start" => p.start, "end" => p.end, "tz" => p.tz,
                    "granularity" => p.granularity, "unit" => p.unit, "mode" => p.mode,
                })
                .await?,
        ))
    }

    /// 一次取多张报表拼成运营看板，单张失败不影响其它（错误写在对应项里）。
    #[tool(meta = kind::read())]
    async fn reports_dashboard(&self, Parameters(p): Parameters<DashboardParams>) -> ToolResult {
        let mut result = Map::new();
        for name in &p.reports {
            // 去重并保留首次出现的顺序
            if result.contains_key(name) {
                continue;
            }
            let Some(route) = report_route(name) else {
                fail!("未知报表：{name}");
            };
            let item = route
                .at(path! {"appkey" => p.app})
                .query(q! {"start" => p.start, "end" => p.end, "tz" => p.tz})
                .await
                .unwrap_or_else(|error| json!({"error": error.0}));
            result.insert(name.clone(), item);
        }
        Ok(Reply(Value::Object(result)))
    }
}
