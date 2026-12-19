//! 检索模式（`--tool-search`）：六百多个工具一次性下发会挤爆部分客户端的工具上限与上下文，
//! 这时只露出检索入口与通用层，其余按 BM25 检索后经 run_tool 调用（权限、只读过滤照常生效）。

use std::collections::BTreeMap;

use bm25::{Document, Language, SearchEngine, SearchEngineBuilder};
use rmcp::handler::server::wrapper::Parameters;
use rmcp::model::CallToolResponse;
use rmcp::service::RequestContext;
use rmcp::{ErrorData, RoleServer, tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::{ALWAYS_VISIBLE, AegisServer, ToolEntry};
use crate::toolkit::{Reply, ToolError, ToolResult, kind};

/// 检索结果的默认条数。
const MAX_RESULTS: usize = 8;

/// 工具名与说明的 BM25 索引。
pub struct SearchIndex {
    engine: SearchEngine<String>,
}

impl SearchIndex {
    pub fn new(tools: &BTreeMap<String, ToolEntry>) -> Self {
        let documents =
            tools.iter().filter(|(name, _)| !ALWAYS_VISIBLE.contains(&name.as_str())).map(|(name, entry)| {
                let description = entry.tool.description.as_deref().unwrap_or_default();
                let params: Vec<&str> = entry
                    .tool
                    .input_schema
                    .get("properties")
                    .and_then(Value::as_object)
                    .map(|props| props.keys().map(String::as_str).collect())
                    .unwrap_or_default();
                // 名字按下划线分词并重复一次，让「vip grant」这样的检索优先命中工具名
                let words = name.replace('_', " ");
                Document::new(
                    name.clone(),
                    format!("{words} {words} {} {description} {}", entry.module, params.join(" ")),
                )
            });
        let engine = SearchEngineBuilder::<String>::with_documents(Language::English, documents).build();
        Self { engine }
    }

    pub fn search(&self, query: &str, limit: usize) -> Vec<String> {
        self.engine.search(query, limit).into_iter().map(|hit| hit.document.id).collect()
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SearchToolsParams {
    /// 检索词，英文关键词效果最好（如 "vip grant"、"lottery prize"、"users ban"），也可以写工具名片段
    #[schemars(length(min = 1))]
    pub query: String,
    /// 最多返回几个工具
    #[serde(default = "default_limit")]
    #[schemars(range(min = 1, max = 30))]
    pub limit: usize,
}

fn default_limit() -> usize {
    MAX_RESULTS
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RunToolParams {
    /// 工具名（search_tools 结果里的 name）
    #[schemars(length(min = 1))]
    pub name: String,
    /// 工具参数，按 search_tools 给出的 inputSchema 填写
    #[serde(default)]
    pub arguments: Map<String, Value>,
}

#[tool_router(router = search_router, vis = "pub(crate)")]
impl AegisServer {
    /// 按关键词检索可用工具，返回工具名、说明与参数 schema；再用 run_tool 调用。
    #[tool(meta = kind::read())]
    async fn search_tools(&self, Parameters(params): Parameters<SearchToolsParams>) -> ToolResult {
        let Some(index) = self.search_index() else {
            return Err(ToolError::new("当前不是检索模式，直接调用工具即可"));
        };
        let entries = self.tool_entries();
        let items: Vec<Value> = index
            .search(&params.query, params.limit)
            .into_iter()
            .filter_map(|name| entries.get(&name))
            .map(|entry| {
                json!({
                    "name": entry.tool.name,
                    "description": entry.tool.description,
                    "kind": entry.kind.as_str(),
                    "inputSchema": entry.tool.input_schema,
                })
            })
            .collect();
        Ok(Reply(json!({ "query": params.query, "items": items })))
    }

    /// 调用 search_tools 找到的工具（参数校验、权限与只读过滤照常生效）。写工具真实生效，不可逆操作前先征得用户确认。
    #[tool(meta = kind::destructive())]
    async fn run_tool(
        &self,
        Parameters(params): Parameters<RunToolParams>,
        context: RequestContext<RoleServer>,
    ) -> Result<CallToolResponse, ErrorData> {
        if params.name == "run_tool" || params.name == "search_tools" {
            return Ok(crate::server::error_result("run_tool 只用来调用检索到的业务工具"));
        }
        self.dispatch(params.name, Some(params.arguments), context).await
    }
}
