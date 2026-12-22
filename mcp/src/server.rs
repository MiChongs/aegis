//! 组装：根服务、领域模块的工具路由、读写类别与注解、参数校验、结果截断、只读与模块过滤、检索模式。
//!
//! 每个领域模块是 `modules/<名>.rs` 里一段 `#[tool_router]` 的 `impl AegisServer`，
//! 在 [`crate::modules::MODULES`] 登记后按名字挂载。工具名自带模块前缀（如 users_search、vip_grant），
//! 通用层（core）的 whoami / call_api 不带前缀。

use std::collections::{BTreeMap, HashMap};
use std::panic::AssertUnwindSafe;
use std::sync::Arc;
use std::time::Instant;

use futures::FutureExt;
use rmcp::handler::server::router::tool::ToolRouter;
use rmcp::handler::server::tool::ToolCallContext;
use rmcp::model::{
    CallToolRequestParams, CallToolResponse, CallToolResult, ContentBlock as Content, CustomRequest, CustomResult,
    Implementation, ListToolsResult, PaginatedRequestParams, ServerCapabilities, ServerConfig, Tool,
};
use rmcp::service::RequestContext;
use rmcp::{ErrorData, RoleServer, ServerHandler};
use serde_json::{Map, Value};

use crate::events::EventsHub;
use crate::modules::{MODULES, ModuleInfo};
use crate::scope::{CallScope, Runtime, key_from_headers, with_scope};
use crate::search::SearchIndex;
use crate::toolkit::Kind;

/// 服务说明：随初始化结果下发给客户端。
pub const INSTRUCTIONS: &str = "\
你正在通过 MCP 密钥操作 Aegis 管理端（多租户用户系统：应用、用户、流水、会员、抽奖、积分商城、卡密、工单、内容、审计……）。

工作方式：
1. 先调用 whoami 看清这把密钥代表谁、能访问哪些应用、权限范围、是否只读。
2. 工具按领域分组，名字前缀即领域：apps_ / users_ / audit_ / points_ / wallet_ / payment_ / store_ / cardkey_ /
   vip_ / lottery_ / content_ / tickets_ / register_ / egress_ / storage_ ……。优先用这些带类型参数的工具。
   注册准入（register_）收紧规则前先 register_simulate，或把策略 mode 设为 observe 观察；查可疑注册时 register_inspect_ip
   与 register_inspect_device 互相跳（地址下的设备、设备用过的地址）。
   音乐推荐（music_）改配置、发布模型、动规则或实验前先 music_preview 拿具体用户看效果；实验结果看 music_experiment_results 的 p 值。
   远程函数（functions_）先 functions_analyze / functions_test 试跑，再发布版本与激活；functions_invoke 与触发器 functions_trigger_fire 是真实执行。
   出海网关（egress_）的编辑工具只改草稿，egress_apply 才影响线上全部出站：应用前先 egress_validate、egress_explain 核对。
   存储（storage_）配置前先 storage_providers 看该提供商要填哪些参数；保存后用 storage_test_config（deep=true）检测再投入使用。平台级与应用级分开管理：给 app 走应用级，留空走平台级。
   若只看到 search_tools / run_tool：先用 search_tools 按英文关键词（如 \"vip grant\"、\"lottery prize\"、\"users ban\"）检索，再用 run_tool 调用。
3. 没有现成工具时：list_endpoints 按关键词找接口 → describe_endpoint 看参数 → call_api 调用（覆盖全部约 970 条管理端接口）。
4. 应用参数 app 可填 appKey 或数字应用 ID；user_id 指管理端用户 ID（数据库主键）。
5. 写操作真实生效并记入审计日志（会话列 mcp:<密钥前缀>）。删除、封禁、扣减、撤销会员、退款、批量推送等
   不可逆或影响面大的操作前，先向用户复述将要做什么并取得确认；支持预览的（如 vip_grant_preview）先预览。
6. 遇到 40164 / 40165 / 40166 等权限错误不要换接口绕过，直接告诉用户需要在控制台调整密钥范围。
7. 事件（Events 扩展）：工单、反馈、订单、退款、发放、申诉、注销、崩溃、治理等待处理事项进入队列时产生事件，
   客户端可按事件名订阅（轮询、推送流或 webhook）。事件内容只够定位与分诊，处理前用对应工具读取最新状态；
   收到事件不等于获得授权，写操作照常确认。";

/// 截断结果时追加的说明。
const TRUNCATION_SUFFIX: &str = "\n\n…（结果过长已截断：请缩小 limit、加过滤条件或分页查看）";

/// 检索模式下始终可见的工具。
pub const ALWAYS_VISIBLE: [&str; 4] = ["whoami", "list_endpoints", "describe_endpoint", "call_api"];

/// 组装选项（命令行开关）。
#[derive(Debug, Clone, Default)]
pub struct ServerOptions {
    /// 只暴露只读工具
    pub read_only: bool,
    /// 只挂载这些模块（通用层恒挂载）
    pub include_modules: Vec<String>,
    /// 不挂载这些模块
    pub exclude_modules: Vec<String>,
    /// 只下发 search_tools / run_tool 与通用层
    pub tool_search: bool,
}

/// 一个工具的登记信息。
pub struct ToolEntry {
    pub module: &'static str,
    pub kind: Kind,
    pub tool: Tool,
    validator: jsonschema::Validator,
}

struct Inner {
    runtime: Arc<Runtime>,
    router: ToolRouter<AegisServer>,
    tools: BTreeMap<String, ToolEntry>,
    search: Option<SearchIndex>,
    events: Arc<EventsHub>,
}

/// Aegis MCP 服务。克隆共享同一份状态。
#[derive(Clone)]
pub struct AegisServer {
    inner: Arc<Inner>,
}

/// 组装失败：模块名写错、工具缺少类别或 schema 不合法。
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct BuildError(pub String);

impl AegisServer {
    pub fn build(runtime: Arc<Runtime>, options: &ServerOptions) -> Result<Self, BuildError> {
        let include = normalize(&options.include_modules);
        let exclude = normalize(&options.exclude_modules);
        for name in include.iter().chain(exclude.iter()) {
            if !MODULES.iter().any(|module| module.name == name) {
                return Err(BuildError(format!("没有名为 {name} 的模块（--list-modules 查看）")));
            }
        }

        let mut router = ToolRouter::new();
        let mut tools = BTreeMap::new();
        for module in MODULES {
            // 通用层（core）恒挂载：没有它，模块之外的接口就无路可走
            let mounted = module.name == "core"
                || ((include.is_empty() || include.contains(&module.name.to_owned()))
                    && !exclude.contains(&module.name.to_owned()));
            if !mounted {
                continue;
            }
            for mut route in (module.router)() {
                let name = route.attr.name.to_string();
                let kind = Kind::of(&route.attr)
                    .ok_or_else(|| BuildError(format!("工具 {name} 没有标明读写类别（meta = kind::…）")))?;
                if options.read_only && !kind.is_read() {
                    continue;
                }
                route.attr.annotations = Some(kind.annotations());
                let validator = jsonschema::validator_for(&Value::Object((*route.attr.input_schema).clone()))
                    .map_err(|error| BuildError(format!("工具 {name} 的参数 schema 不合法：{error}")))?;
                if tools.contains_key(&name) {
                    return Err(BuildError(format!("工具名重复：{name}")));
                }
                tools.insert(name, ToolEntry { module: module.name, kind, tool: route.attr.clone(), validator });
                router.add_route(route);
            }
        }

        let search = options.tool_search.then(|| SearchIndex::new(&tools));
        if options.tool_search {
            for mut route in Self::search_router() {
                let name = route.attr.name.to_string();
                let kind = Kind::of(&route.attr).unwrap_or(Kind::Read);
                route.attr.annotations = Some(kind.annotations());
                let validator = jsonschema::validator_for(&Value::Object((*route.attr.input_schema).clone()))
                    .map_err(|error| BuildError(format!("工具 {name} 的参数 schema 不合法：{error}")))?;
                tools.insert(name, ToolEntry { module: "search", kind, tool: route.attr.clone(), validator });
                router.add_route(route);
            }
        }

        let events = EventsHub::new(runtime.clone());
        Ok(Self { inner: Arc::new(Inner { runtime, router, tools, search, events }) })
    }

    pub fn runtime(&self) -> &Arc<Runtime> {
        &self.inner.runtime
    }

    pub fn tool_entries(&self) -> &BTreeMap<String, ToolEntry> {
        &self.inner.tools
    }

    pub(crate) fn search_index(&self) -> Option<&SearchIndex> {
        self.inner.search.as_ref()
    }

    pub(crate) fn events(&self) -> &Arc<EventsHub> {
        &self.inner.events
    }

    /// 对外列出的工具：检索模式下只有检索入口与通用层。
    fn visible_tools(&self) -> Vec<Tool> {
        self.inner
            .tools
            .values()
            .filter(|entry| {
                self.inner.search.is_none() || entry.module == "search" || ALWAYS_VISIBLE.contains(&&*entry.tool.name)
            })
            .map(|entry| entry.tool.clone())
            .collect()
    }

    /// 执行一次工具调用（含校验、密钥解析与结果截断）；run_tool 也经这里。
    pub(crate) async fn dispatch(
        &self,
        name: String,
        arguments: Option<Map<String, Value>>,
        context: RequestContext<RoleServer>,
    ) -> Result<CallToolResponse, ErrorData> {
        let Some(entry) = self.inner.tools.get(&name) else {
            return Ok(error_result(format!("没有名为 {name} 的工具")));
        };
        let arguments = arguments.unwrap_or_default();
        let instance = Value::Object(arguments.clone());
        let problems: Vec<String> = entry
            .validator
            .iter_errors(&instance)
            .map(|error| {
                let at = error.instance_path().to_string();
                if at.is_empty() { error.to_string() } else { format!("{at}：{error}") }
            })
            .collect();
        if !problems.is_empty() {
            return Ok(error_result(format!("参数不合法：\n{}", problems.join("\n"))));
        }

        let header_key =
            context.extensions.get::<http::request::Parts>().and_then(|parts| key_from_headers(&parts.headers));
        let scope = CallScope { runtime: self.inner.runtime.clone(), header_key };
        let params = CallToolRequestParams::new(name.clone()).with_arguments(arguments);
        let started = Instant::now();
        let call = ToolCallContext::new(self, params, context);
        // 单个工具里的意外（越界、断言不成立）只让这一次调用失败，连接与其他调用照常
        let response = match AssertUnwindSafe(with_scope(scope, self.inner.router.call(call))).catch_unwind().await {
            Ok(response) => response,
            Err(panic) => {
                let reason = panic
                    .downcast_ref::<&str>()
                    .map(|text| (*text).to_owned())
                    .or_else(|| panic.downcast_ref::<String>().cloned())
                    .unwrap_or_default();
                tracing::error!(tool = %name, %reason, "tool panicked");
                Ok(error_result(format!("工具 {name} 内部出错：{reason}")))
            }
        };
        let elapsed = started.elapsed();
        match &response {
            Ok(CallToolResponse::Complete(result)) if result.is_error == Some(true) => {
                tracing::info!(tool = %name, ?elapsed, "tool error");
            }
            Ok(_) => tracing::info!(tool = %name, ?elapsed, "tool ok"),
            Err(error) => tracing::warn!(tool = %name, ?elapsed, %error, "tool failed"),
        }
        response.map(|response| self.limit(response))
    }

    /// 结果超过上限时截断文本、去掉结构化内容。
    fn limit(&self, response: CallToolResponse) -> CallToolResponse {
        let max = self.inner.runtime.settings.max_result_chars;
        let CallToolResponse::Complete(mut result) = response else { return response };
        let total: usize =
            result.content.iter().filter_map(|block| block.as_text()).map(|t| t.text.chars().count()).sum();
        if total <= max {
            return CallToolResponse::Complete(result);
        }
        let mut budget = max;
        let mut content = Vec::new();
        for block in result.content {
            let Some(text) = block.as_text() else { continue };
            if budget == 0 {
                break;
            }
            let kept: String = text.text.chars().take(budget).collect();
            budget -= kept.chars().count();
            content.push(Content::text(kept));
        }
        content.push(Content::text(TRUNCATION_SUFFIX.trim_start()));
        result.content = content;
        result.structured_content = None;
        CallToolResponse::Complete(result)
    }
}

impl ServerHandler for AegisServer {
    fn get_info(&self) -> ServerConfig {
        let mut extensions = rmcp::model::ExtensionCapabilities::new();
        extensions.insert(crate::events::EXTENSION_ID.to_owned(), Map::new());
        ServerConfig::new(ServerCapabilities::builder().enable_tools().enable_extensions_with(extensions).build())
            .with_server_info(Implementation::new("aegis", env!("CARGO_PKG_VERSION")).with_title("Aegis 管理端"))
            .with_instructions(INSTRUCTIONS)
    }

    async fn list_tools(
        &self,
        _request: Option<PaginatedRequestParams>,
        _context: RequestContext<RoleServer>,
    ) -> Result<ListToolsResult, ErrorData> {
        Ok(ListToolsResult::with_all_items(self.visible_tools()))
    }

    fn get_tool(&self, name: &str) -> Option<Tool> {
        self.inner.tools.get(name).map(|entry| entry.tool.clone())
    }

    async fn call_tool(
        &self,
        request: CallToolRequestParams,
        context: RequestContext<RoleServer>,
    ) -> Result<CallToolResponse, ErrorData> {
        self.dispatch(request.name.to_string(), request.arguments, context).await
    }

    async fn on_custom_request(
        &self,
        request: CustomRequest,
        context: RequestContext<RoleServer>,
    ) -> Result<CustomResult, ErrorData> {
        crate::events::handle_request(self, request, context).await
    }
}

/// 工具错误结果。
pub fn error_result(message: impl Into<String>) -> CallToolResponse {
    CallToolResult::error(vec![Content::text(message.into())]).into()
}

fn normalize(names: &[String]) -> Vec<String> {
    names.iter().map(|name| name.trim().to_owned()).filter(|name| !name.is_empty()).collect()
}

/// 全部模块的说明（`--list-modules`）。
pub fn module_summaries() -> Vec<(&'static str, &'static str)> {
    MODULES.iter().map(|ModuleInfo { name, summary, .. }| (*name, *summary)).collect()
}

/// 按模块分组的工具（文档生成用），组内按工具名排序。
pub fn tools_by_module(server: &AegisServer) -> HashMap<&'static str, Vec<&ToolEntry>> {
    let mut out: HashMap<&'static str, Vec<&ToolEntry>> = HashMap::new();
    for entry in server.inner.tools.values() {
        out.entry(entry.module).or_default().push(entry);
    }
    out
}

/// 生成 TOOLS.md：按模块列出全部工具、读写类别与说明的第一行。
pub fn tools_markdown(server: &AegisServer) -> String {
    let by_module = tools_by_module(server);
    let total: usize = by_module.values().map(Vec::len).sum();
    let mut lines = vec![
        "# aegis-mcp 工具清单".to_owned(),
        String::new(),
        "> 由 `tests/tools_doc.rs` 生成，勿手改：`AEGIS_UPDATE_TOOLS_DOC=1 cargo test --test tools_doc`。".to_owned(),
        String::new(),
        format!(
            "共 {total} 个工具。类别：读 = 只读；写 = 可逆或增量的写；危险 = 不可逆或影响面大的写（客户端会要求确认）。"
        ),
        String::new(),
    ];
    for module in MODULES {
        let Some(entries) = by_module.get(module.name) else { continue };
        lines.push(format!("## {}（{}）", module.name, entries.len()));
        lines.push(String::new());
        lines.push(module.summary.to_owned());
        lines.push(String::new());
        lines.push("| 工具 | 类别 | 说明 |".to_owned());
        lines.push("|---|---|---|".to_owned());
        for entry in entries {
            let kind = match entry.kind {
                Kind::Read => "读",
                Kind::Destructive => "危险",
                Kind::Write | Kind::WriteIdempotent => "写",
            };
            let description = entry.tool.description.as_deref().unwrap_or_default();
            let first = description.trim().lines().next().unwrap_or_default().replace('|', "\\|");
            lines.push(format!("| `{}` | {kind} | {first} |", entry.tool.name));
        }
        lines.push(String::new());
    }
    lines.join("\n")
}
