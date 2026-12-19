//! 审计：应用与用户维度的登录 / 会话审计、平台管理审计日志、应用崩溃报告与服务端崩溃日志。

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Value, json};

use crate::server::AegisServer;
use crate::toolkit::{AppRef, IsoTime, Limit, Page, Reply, ToolResult, kind};
use crate::{body, fail, path, q, routes};

routes! {
    // ── 应用 / 用户维度 ──
    APP_LOGIN = GET "/api/admin/apps/:appkey/audits/login";
    APP_SESSIONS = GET "/api/admin/apps/:appkey/audits/sessions";
    USER_LOGIN = GET "/api/admin/apps/:appkey/users/:userId/audits/login";
    USER_SESSIONS = GET "/api/admin/apps/:appkey/users/:userId/audits/sessions";
    // ── 平台管理审计日志（仅超级管理员） ──
    LOGS = GET "/api/admin/system/audit-logs";
    LOG = GET "/api/admin/system/audit-logs/:id";
    LOG_FACETS = GET "/api/admin/system/audit-logs/facets";
    LOG_OVERVIEW = GET "/api/admin/system/audit-logs/overview";
    LOG_STATS = GET "/api/admin/system/audit-logs/stats";
    // ── 应用崩溃报告 ──
    CRASHES = GET "/api/admin/apps/:appkey/crash-reports";
    CRASH = GET "/api/admin/apps/:appkey/crash-reports/:crashId";
    CRASH_FACETS = GET "/api/admin/apps/:appkey/crash-reports/facets";
    CRASH_RESOLVE = POST "/api/admin/apps/:appkey/crash-reports/resolve";
    CRASH_DELETE = DELETE "/api/admin/apps/:appkey/crash-reports/:crashId";
    CRASH_DELETE_BATCH = POST "/api/admin/apps/:appkey/crash-reports/delete";
    // ── 服务端崩溃日志文件（仅超级管理员） ──
    CRASHLOGS = GET "/api/admin/system/crashlogs";
    CRASHLOG = GET "/api/admin/system/crashlogs/:filename";
    CRASHLOG_DELETE = DELETE "/api/admin/system/crashlogs/:filename";
}

fn default_tail() -> i64 {
    200
}

// ═══════════════════════ 参数 ═══════════════════════

#[derive(Debug, Deserialize, JsonSchema)]
pub struct LoginParams {
    pub app: AppRef,
    /// 只看这个用户（走用户维度接口，支持时间范围并回填归属地坐标）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 登录结果过滤（如 success / failed，all 或留空为全部）
    #[serde(default)]
    pub status: String,
    /// 关键字：账号、昵称、IP、设备号、UA、登录方式
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339），仅 user_id 时生效
    #[serde(default)]
    pub from_time: IsoTime,
    /// 结束时间（RFC 3339），仅 user_id 时生效
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SessionsParams {
    pub app: AppRef,
    /// 只看这个用户（走用户维度接口，支持时间范围）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 事件类型（如 issued、refreshed、revoked、password_changed、password_reset；all 或留空为全部）
    #[serde(default)]
    pub event_type: String,
    /// 关键字：账号、昵称、令牌 JTI、事件类型、IP
    #[serde(default)]
    pub keyword: String,
    /// 起始时间（RFC 3339），仅 user_id 时生效
    #[serde(default)]
    pub from_time: IsoTime,
    /// 结束时间（RFC 3339），仅 user_id 时生效
    #[serde(default)]
    pub to_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct LogsParams {
    /// 给了就只取这一条审计日志的详情
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub log_id: Option<i64>,
    /// 视图：operation 操作（默认视图，不含查看）、read 查看、write 写入、export 导出、auth 鉴权；留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "operation", "read", "write", "export", "auth"]))]
    pub kind: String,
    /// 只看某个应用（数字应用 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub app_id: Option<i64>,
    /// 动作标识（如 user.ban.create；可选值见 audit_facets）
    #[serde(default)]
    pub action: String,
    /// 资源类型（如 user_ban）
    #[serde(default)]
    pub resource: String,
    /// 分类（可选值见 audit_facets）
    #[serde(default)]
    pub category: String,
    /// 风险等级
    #[serde(default)]
    #[schemars(extend("enum" = ["", "info", "low", "medium", "high", "critical"]))]
    pub severity: String,
    /// 结果（如 success / failed）
    #[serde(default)]
    pub status: String,
    /// HTTP 状态码
    #[serde(default)]
    #[schemars(range(min = 100, max = 599))]
    pub status_code: Option<i64>,
    /// 操作的管理员 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub admin_id: Option<i64>,
    /// 来源 IP
    #[serde(default)]
    pub ip: String,
    /// 来源国家
    #[serde(default)]
    pub country: String,
    /// 请求编号
    #[serde(default)]
    pub request_id: String,
    /// 链路编号
    #[serde(default)]
    pub trace_id: String,
    /// 管理员会话 ID
    #[serde(default)]
    pub session_id: String,
    /// 关键字（摘要、路径等）
    #[serde(default)]
    pub keyword: String,
    /// 起始时间
    #[serde(default)]
    pub start_time: IsoTime,
    /// 结束时间
    #[serde(default)]
    pub end_time: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct OverviewParams {
    /// 同时取统计数据（总量、按等级 / 分类分布等）
    #[serde(default)]
    pub stats: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CrashReportsParams {
    pub app: AppRef,
    /// 给了就取这一条的详情（含报告正文、上报账号与对外用户 ID）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub crash_id: Option<i64>,
    /// 类型：java 未捕获异常、native 原生信号、anr 无响应、exit 系统记录的异常退出
    #[serde(default)]
    #[schemars(extend("enum" = ["", "java", "native", "anr", "exit"]))]
    pub kind: String,
    /// App 版本
    #[serde(default)]
    pub app_version: String,
    /// 关键字：标题、详情、两种编号
    #[serde(default)]
    pub keyword: String,
    /// 只看已处理（true）或未处理（false）
    #[serde(default)]
    pub resolved: Option<bool>,
    /// 上报用户 ID
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub user_id: Option<i64>,
    /// 设备 ID
    #[serde(default)]
    pub device_id: String,
    /// 起始时间（RFC 3339 或 YYYY-MM-DD）
    #[serde(default)]
    pub start: IsoTime,
    /// 结束时间（RFC 3339 或 YYYY-MM-DD）
    #[serde(default)]
    pub end: IsoTime,
    #[serde(default)]
    pub page: Page,
    #[serde(default)]
    pub limit: Limit,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CrashFacetsParams {
    pub app: AppRef,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ResolveCrashesParams {
    pub app: AppRef,
    /// 崩溃报告 ID 列表（列表里的 id，一次最多 200 条）
    #[schemars(length(min = 1, max = 200), extend("items" = {"type": "integer", "minimum": 1}))]
    pub crash_ids: Vec<i64>,
    /// true 标记为已处理，false 取消标记
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub resolved: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteCrashesParams {
    pub app: AppRef,
    /// 崩溃报告 ID 列表（列表里的 id，一次最多 200 条）
    #[schemars(length(min = 1, max = 200), extend("items" = {"type": "integer", "minimum": 1}))]
    pub crash_ids: Vec<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CrashlogsParams {
    /// 给了就读取这个日志文件的内容（JSON Lines）
    #[serde(default)]
    pub filename: String,
    /// 读取文件时只返回最后 N 行
    #[serde(default = "default_tail")]
    #[schemars(range(min = 1, max = 2000))]
    pub tail: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DeleteCrashlogParams {
    /// 崩溃日志文件名（audit_crashlogs 列表里的文件名）
    #[schemars(length(min = 1))]
    pub filename: String,
}

// ═══════════════════════ 工具 ═══════════════════════

#[tool_router(router = audit_router, vis = "pub(crate)")]
impl AegisServer {
    /// 登录审计：应用全部用户或单个用户的登录记录（方式、结果、IP、设备、UA）。需要 audit:login:read。
    #[tool(meta = kind::read())]
    async fn audit_login(&self, Parameters(p): Parameters<LoginParams>) -> ToolResult {
        if let Some(user_id) = p.user_id {
            return Ok(Reply(
                USER_LOGIN
                    .at(path! {"appkey" => p.app, "userId" => user_id})
                    .query(q! {
                        "status" => p.status, "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time,
                        "page" => p.page, "limit" => p.limit,
                    })
                    .await?,
            ));
        }
        if !p.from_time.is_empty() || !p.to_time.is_empty() {
            fail!("应用维度的登录审计不支持时间范围；需要按时间筛选请指定 user_id");
        }
        Ok(Reply(
            APP_LOGIN
                .at(path! {"appkey" => p.app})
                .query(q! {"status" => p.status, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 会话审计：令牌签发、刷新、撤销、改密等会话事件（应用全部或单个用户）。需要 audit:session:read。
    #[tool(meta = kind::read())]
    async fn audit_sessions(&self, Parameters(p): Parameters<SessionsParams>) -> ToolResult {
        if let Some(user_id) = p.user_id {
            return Ok(Reply(
                USER_SESSIONS
                    .at(path! {"appkey" => p.app, "userId" => user_id})
                    .query(q! {
                        "eventType" => p.event_type, "keyword" => p.keyword, "from" => p.from_time, "to" => p.to_time,
                        "page" => p.page, "limit" => p.limit,
                    })
                    .await?,
            ));
        }
        if !p.from_time.is_empty() || !p.to_time.is_empty() {
            fail!("应用维度的会话审计不支持时间范围；需要按时间筛选请指定 user_id");
        }
        Ok(Reply(
            APP_SESSIONS
                .at(path! {"appkey" => p.app})
                .query(q! {"eventType" => p.event_type, "keyword" => p.keyword, "page" => p.page, "limit" => p.limit})
                .await?,
        ))
    }

    /// 平台管理审计日志：管理员在控制台 / API 上的操作记录，或给 log_id 取一条详情。仅超级管理员可查。
    #[tool(meta = kind::read())]
    async fn audit_logs(&self, Parameters(p): Parameters<LogsParams>) -> ToolResult {
        if let Some(log_id) = p.log_id {
            return Ok(Reply(LOG.at(path! {"id" => log_id}).await?));
        }
        Ok(Reply(
            LOGS.call()
                .query(q! {
                    "kind" => p.kind, "appId" => p.app_id, "action" => p.action, "resource" => p.resource,
                    "category" => p.category, "severity" => p.severity, "status" => p.status, "statusCode" => p.status_code,
                    "adminId" => p.admin_id, "ip" => p.ip, "country" => p.country, "requestId" => p.request_id,
                    "traceId" => p.trace_id, "sessionId" => p.session_id, "keyword" => p.keyword,
                    "startTime" => p.start_time, "endTime" => p.end_time, "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 审计日志的筛选项取值（动作、资源、分类、管理员等出现过的值）。仅超级管理员可查。
    #[tool(meta = kind::read())]
    async fn audit_facets(&self) -> ToolResult {
        Ok(Reply(LOG_FACETS.call().await?))
    }

    /// 审计日志总览（近期操作量、高风险操作、活跃管理员等），可附带统计。仅超级管理员可查。
    #[tool(meta = kind::read())]
    async fn audit_overview(&self, Parameters(p): Parameters<OverviewParams>) -> ToolResult {
        let data = LOG_OVERVIEW.call().await?;
        if !p.stats {
            return Ok(Reply(data));
        }
        Ok(Reply(json!({"overview": data, "stats": LOG_STATS.call().await?})))
    }

    /// 应用崩溃报告列表（不带正文），或给 crash_id 取一条详情。需要 app:read。
    #[tool(meta = kind::read())]
    async fn audit_crash_reports(&self, Parameters(p): Parameters<CrashReportsParams>) -> ToolResult {
        if let Some(crash_id) = p.crash_id {
            return Ok(Reply(CRASH.at(path! {"appkey" => p.app, "crashId" => crash_id}).await?));
        }
        Ok(Reply(
            CRASHES
                .at(path! {"appkey" => p.app})
                .query(q! {
                    "kind" => p.kind, "appVersion" => p.app_version, "keyword" => p.keyword, "resolved" => p.resolved,
                    "userId" => p.user_id, "deviceId" => p.device_id, "start" => p.start, "end" => p.end,
                    "page" => p.page, "limit" => p.limit,
                })
                .await?,
        ))
    }

    /// 崩溃报告概况：总数、未处理、近 24 小时，各类型数量与出现过的版本（供筛选）。
    #[tool(meta = kind::read())]
    async fn audit_crash_facets(&self, Parameters(p): Parameters<CrashFacetsParams>) -> ToolResult {
        Ok(Reply(CRASH_FACETS.at(path! {"appkey" => p.app}).await?))
    }

    /// 把一批崩溃报告标记为已处理（或取消标记），可随时改回。返回 {updated}。需要 app:write。
    #[tool(meta = kind::write_idempotent())]
    async fn audit_resolve_crashes(&self, Parameters(p): Parameters<ResolveCrashesParams>) -> ToolResult {
        Ok(Reply(
            CRASH_RESOLVE
                .at(path! {"appkey" => p.app})
                .body(body! {"ids" => p.crash_ids, "resolved" => p.resolved})
                .await?,
        ))
    }

    /// 删除崩溃报告（真删，不进回收站，不可恢复）。执行前先向用户确认。需要 app:write。
    #[tool(meta = kind::destructive())]
    async fn audit_delete_crashes(&self, Parameters(p): Parameters<DeleteCrashesParams>) -> ToolResult {
        if let [crash_id] = p.crash_ids[..] {
            return Ok(Reply(CRASH_DELETE.at(path! {"appkey" => p.app, "crashId" => crash_id}).await?));
        }
        Ok(Reply(CRASH_DELETE_BATCH.at(path! {"appkey" => p.app}).body(body! {"ids" => p.crash_ids}).await?))
    }

    /// 服务端（Aegis 后端进程）的崩溃日志：列出文件，或读取一个文件的最后 N 行。仅超级管理员可查。
    #[tool(meta = kind::read())]
    async fn audit_crashlogs(&self, Parameters(p): Parameters<CrashlogsParams>) -> ToolResult {
        if p.filename.is_empty() {
            return Ok(Reply(CRASHLOGS.call().await?));
        }
        let raw = match CRASHLOG.at(path! {"filename" => p.filename}).await? {
            Value::String(text) => text,
            other => other.to_string(),
        };
        let lines: Vec<&str> = raw.lines().filter(|line| !line.trim().is_empty()).collect();
        let tail = usize::try_from(p.tail).unwrap_or(0);
        let entries: Vec<Value> = lines[lines.len().saturating_sub(tail)..]
            .iter()
            .map(|line| serde_json::from_str(line).unwrap_or_else(|_| Value::String((*line).to_owned())))
            .collect();
        Ok(Reply(json!({
            "filename": p.filename,
            "totalLines": lines.len(),
            "returned": entries.len(),
            "entries": entries,
        })))
    }

    /// 删除一个服务端崩溃日志文件（不可恢复）。仅超级管理员可操作，执行前先确认。
    #[tool(meta = kind::destructive())]
    async fn audit_delete_crashlog(&self, Parameters(p): Parameters<DeleteCrashlogParams>) -> ToolResult {
        Ok(Reply(CRASHLOG_DELETE.at(path! {"filename" => p.filename}).await?))
    }
}
