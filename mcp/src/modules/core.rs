//! 通用层：凭证自述、接口目录、参数说明、任意管理端接口调用。

use std::collections::BTreeMap;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::client::{build_path, normalize_template};
use crate::fail;
use crate::scope::{current_key, runtime};
use crate::server::AegisServer;
use crate::toolkit::{Reply, ToolResult, kind};

/// HTTP 方法。
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "UPPERCASE")]
pub enum HttpMethod {
    Get,
    Post,
    Put,
    Patch,
    Delete,
}

impl HttpMethod {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Get => "GET",
            Self::Post => "POST",
            Self::Put => "PUT",
            Self::Patch => "PATCH",
            Self::Delete => "DELETE",
        }
    }
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ListEndpointsParams {
    /// 关键词，空格分隔多个（匹配路径、处理函数名、分组、权限点），如 "lottery prize"
    #[serde(default)]
    pub query: String,
    /// 只看某个分组（中文分组名，见结果里的 groups）
    #[serde(default)]
    pub group: String,
    /// 只看某个 HTTP 方法
    #[serde(default)]
    #[schemars(extend("enum" = ["", "GET", "POST", "PUT", "PATCH", "DELETE"]))]
    pub method: String,
    /// 只列出当前密钥可调用的接口
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub allowed_only: bool,
    /// 最多返回条数
    #[serde(default = "default_endpoint_limit")]
    #[schemars(range(min = 1, max = 300))]
    pub limit: usize,
}

fn default_endpoint_limit() -> usize {
    60
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DescribeEndpointParams {
    /// HTTP 方法
    pub method: HttpMethod,
    /// 路径模板，如 /api/admin/apps/:appkey/users/:userId（{x} 写法也可以）
    pub path: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CallApiParams {
    /// HTTP 方法
    pub method: HttpMethod,
    /// 路径模板或具体路径，必须以 /api/admin/ 或 /api/app/ 开头，如 /api/admin/apps/:appkey/users/:userId
    pub path: String,
    /// 路径参数，如 {"appkey": "demo", "userId": 12}
    #[serde(default)]
    pub path_params: Option<Map<String, Value>>,
    /// 查询参数
    #[serde(default)]
    pub query: Option<Map<String, Value>>,
    /// JSON 请求体（GET 忽略）
    #[serde(default)]
    pub body: Option<Value>,
}

fn text(item: &Value, name: &str) -> String {
    match item.get(name) {
        Some(Value::String(text)) => text.clone(),
        Some(Value::Null) | None => String::new(),
        Some(other) => other.to_string(),
    }
}

#[tool_router(router = core_router, vis = "pub(crate)")]
impl AegisServer {
    /// 当前凭证代表哪个管理员、密钥的权限范围 / 应用范围 / 是否只读、生效权限点与可访问的应用列表。开始任何操作前先调用一次。
    #[tool(meta = kind::read())]
    async fn whoami(&self) -> ToolResult {
        Ok(Reply(runtime().client.whoami(&current_key()?).await?))
    }

    /// 在 Aegis 管理端全部接口里查找（约 970 条）。每条带方法、路径模板、处理函数名、分组、所需权限点、是否按应用鉴权，以及当前密钥能不能调和原因。没有现成工具时用它，再用 describe_endpoint 看参数。
    #[tool(meta = kind::read())]
    async fn list_endpoints(&self, Parameters(p): Parameters<ListEndpointsParams>) -> ToolResult {
        let items = runtime().client.endpoints(&current_key()?).await?;
        let words: Vec<String> = p.query.split_whitespace().map(str::to_lowercase).collect();
        let mut groups: BTreeMap<String, usize> = BTreeMap::new();
        let mut matched = Vec::new();
        for item in &items {
            let allowed = item.get("allowed").and_then(Value::as_bool).unwrap_or(false);
            if p.allowed_only && !allowed {
                continue;
            }
            if !p.method.is_empty() && text(item, "method") != p.method {
                continue;
            }
            if !p.group.is_empty() && text(item, "group") != p.group {
                continue;
            }
            let haystack = ["method", "path", "handler", "group", "permission", "permissionName"]
                .iter()
                .map(|name| text(item, name))
                .collect::<Vec<_>>()
                .join(" ")
                .to_lowercase();
            if !words.iter().all(|word| haystack.contains(word.as_str())) {
                continue;
            }
            *groups.entry(text(item, "group")).or_default() += 1;
            matched.push(item);
        }
        let rows: Vec<Value> = matched
            .iter()
            .take(p.limit)
            .map(|item| {
                let mut row = Map::new();
                for name in ["method", "path", "handler", "group", "appScoped"] {
                    row.insert(name.into(), item.get(name).cloned().unwrap_or(Value::Null));
                }
                let permission = text(item, "permission");
                row.insert("permission".into(), if permission.is_empty() { Value::Null } else { permission.into() });
                let allowed = item.get("allowed").and_then(Value::as_bool).unwrap_or(false);
                let reason = item.get("reason").cloned().unwrap_or(Value::Null);
                if !allowed {
                    row.insert("allowed".into(), false.into());
                    row.insert("reason".into(), reason);
                } else if !text(item, "reason").is_empty() {
                    row.insert("note".into(), reason);
                }
                Value::Object(row)
            })
            .collect();
        Ok(Reply(json!({"total": matched.len(), "shown": rows.len(), "groups": groups, "items": rows})))
    }

    /// 一条管理端接口的参数说明：路径参数、查询参数、请求体字段（类型、枚举、必填带 *）、所需权限点，以及当前密钥能否调用。
    #[tool(meta = kind::read())]
    async fn describe_endpoint(&self, Parameters(p): Parameters<DescribeEndpointParams>) -> ToolResult {
        let method = p.method.as_str();
        let template = normalize_template(p.path.trim());
        let client = &runtime().client;
        let spec = client.openapi().await?;
        let endpoints = client.endpoints(&current_key()?).await?;
        let verdict = endpoints.iter().find(|item| text(item, "method") == method && text(item, "path") == template);
        let operation = spec
            .get("paths")
            .and_then(Value::as_object)
            .and_then(|paths| paths.iter().find(|(path, _)| normalize_template(path) == template))
            .and_then(|(_, item)| item.get(method.to_lowercase()));
        if operation.is_none() && verdict.is_none() {
            fail!("没有 {method} {template} 这条接口，请用 list_endpoints 查找");
        }
        let mut result = Map::new();
        result.insert("method".into(), method.into());
        result.insert("path".into(), template.clone().into());
        if let Some(verdict) = verdict {
            for name in ["handler", "group", "permission", "permissionName", "appScoped", "allowed", "reason"] {
                match verdict.get(name) {
                    None | Some(Value::Null) => {}
                    Some(Value::String(text)) if text.is_empty() => {}
                    Some(value) => {
                        result.insert(name.into(), value.clone());
                    }
                }
            }
        }
        if let Some(operation) = operation {
            let parameters: Vec<&Value> = operation
                .get("parameters")
                .and_then(Value::as_array)
                .map(|list| list.iter().collect())
                .unwrap_or_default();
            let path_params: Vec<Value> = parameters
                .iter()
                .filter(|item| text(item, "in") == "path")
                .map(|item| item.get("name").cloned().unwrap_or(Value::Null))
                .collect();
            result.insert("pathParams".into(), Value::Array(path_params));
            let mut query = Map::new();
            for item in parameters.iter().filter(|item| text(item, "in") == "query") {
                let schema = item.get("schema").cloned().unwrap_or_else(|| json!({}));
                query.insert(text(item, "name"), schema_brief(&spec, &schema, 1));
            }
            let query_empty = query.is_empty();
            result.insert("query".into(), Value::Object(query));
            let request_body = operation.get("requestBody");
            if let Some(request_body) = request_body {
                let content = request_body.get("content").and_then(Value::as_object);
                let schema = content
                    .and_then(|content| content.get("application/json").or_else(|| content.values().next()))
                    .and_then(|item| item.get("schema"))
                    .cloned()
                    .unwrap_or_else(|| json!({}));
                result.insert("body".into(), schema_brief(&spec, &schema, 3));
            }
            if query_empty && request_body.is_none() && method != "GET" {
                result.insert(
                    "note".into(),
                    "文档没有推导出请求体字段（处理函数可能手写解析或无参数）。可先按相近接口的结构试调，错误信息会指出缺哪个字段。".into(),
                );
            }
        }
        if result.get("appScoped").and_then(Value::as_bool) == Some(true) {
            result.insert(
                "appHint".into(),
                "按应用鉴权：路径里的 :appkey 填 appKey 或应用 ID；没有 :appkey 的接口在 query 或 body 里带 appid。"
                    .into(),
            );
        }
        Ok(Reply(Value::Object(result)))
    }

    /// 直接调用任意一条 Aegis 管理端接口（通用出口）。先用 list_endpoints / describe_endpoint 确认路径与参数。写操作真实生效并记审计；不可逆操作前先征得用户确认。
    #[tool(meta = kind::destructive())]
    async fn call_api(&self, Parameters(p): Parameters<CallApiParams>) -> ToolResult {
        let raw = p.path.trim();
        if !(raw.starts_with("/api/admin/") || raw.starts_with("/api/app/")) {
            fail!("call_api 只能调用管理端接口（/api/admin/… 或 /api/app/…）");
        }
        if raw.starts_with("/api/admin/profile") || raw.starts_with("/api/admin/auth/") {
            fail!("个人资料、登录与 MCP 密钥管理接口只接受控制台会话，MCP 不能调用");
        }
        let mut path_params = p.path_params.unwrap_or_default();
        let concrete = match build_path(&normalize_template(raw), &mut path_params) {
            Ok(path) => path,
            Err(message) => fail!("{message}"),
        };
        let method = p.method.as_str();
        let client = &runtime().client;
        let result = client.request(method, &concrete, &current_key()?, p.query.as_ref(), p.body.as_ref()).await?;
        if method != "GET" {
            client.invalidate("whoami:");
        }
        Ok(Reply(result))
    }
}

/// 把 OpenAPI schema 压成模型好读的简表：字段 → 类型（枚举、必填带 *、嵌套）。
pub fn schema_brief(spec: &Value, schema: &Value, depth: i32) -> Value {
    let schema = deref(spec, schema);
    let kind = match schema.get("type") {
        Some(Value::Array(kinds)) => kinds
            .iter()
            .find(|kind| kind.as_str() != Some("null"))
            .or_else(|| kinds.first())
            .and_then(Value::as_str)
            .map(str::to_owned),
        Some(Value::String(kind)) => Some(kind.clone()),
        _ => None,
    };
    if let Some(values) = schema.get("enum") {
        return json!({"type": kind.as_deref().unwrap_or("string"), "enum": values});
    }
    if kind.as_deref() == Some("object") || schema.get("properties").is_some() {
        let props = schema.get("properties").and_then(Value::as_object).cloned().unwrap_or_default();
        if props.is_empty() {
            return "object".into();
        }
        if depth <= 0 {
            return format!("object{{{}}}", props.keys().cloned().collect::<Vec<_>>().join(", ")).into();
        }
        let required: Vec<&str> = schema
            .get("required")
            .and_then(Value::as_array)
            .map(|list| list.iter().filter_map(Value::as_str).collect())
            .unwrap_or_default();
        let mut out = Map::new();
        for (name, sub) in &props {
            let label = if required.contains(&name.as_str()) { format!("{name}*") } else { name.clone() };
            out.insert(label, schema_brief(spec, sub, depth - 1));
        }
        return Value::Object(out);
    }
    if kind.as_deref() == Some("array") {
        let items = schema.get("items").cloned().unwrap_or_else(|| json!({}));
        return if depth > 0 { json!([schema_brief(spec, &items, depth - 1)]) } else { "array".into() };
    }
    let kind = kind.unwrap_or_else(|| "any".to_owned());
    match schema.get("format").and_then(Value::as_str) {
        Some(format) => format!("{kind}({format})").into(),
        None => kind.into(),
    }
}

fn deref(spec: &Value, schema: &Value) -> Value {
    let mut schema = schema.clone();
    let mut hops = 0;
    while let Some(reference) = schema.get("$ref").and_then(Value::as_str) {
        if hops >= 16 {
            break;
        }
        let name = reference.rsplit('/').next().unwrap_or_default();
        schema = spec.pointer(&format!("/components/schemas/{name}")).cloned().unwrap_or_else(|| json!({}));
        hops += 1;
    }
    for combo in ["allOf", "oneOf", "anyOf"] {
        if schema.get("properties").is_some() {
            break;
        }
        let Some(parts) = schema.get(combo).and_then(Value::as_array) else { continue };
        let parts: Vec<Value> = parts.iter().map(|part| deref(spec, part)).collect();
        let concrete: Vec<&Value> =
            parts.iter().filter(|part| part.get("type").and_then(Value::as_str) != Some("null")).collect();
        if combo == "allOf" {
            let mut properties = Map::new();
            for part in concrete {
                if let Some(props) = part.get("properties").and_then(Value::as_object) {
                    properties.extend(props.clone());
                }
            }
            return json!({"type": "object", "properties": properties});
        }
        if let Some(first) = concrete.first() {
            return (*first).clone();
        }
    }
    schema
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn schema_brief_marks_required_and_follows_refs() {
        let spec = json!({"components": {"schemas": {"Body": {
            "type": "object",
            "required": ["name"],
            "properties": {"name": {"type": "string"}, "kind": {"type": "string", "enum": ["a", "b"]},
                           "at": {"type": ["string", "null"], "format": "date-time"},
                           "tags": {"type": "array", "items": {"type": "string"}}}
        }}}});
        let brief = schema_brief(&spec, &json!({"$ref": "#/components/schemas/Body"}), 3);
        assert_eq!(
            brief,
            json!({"name*": "string", "kind": {"type": "string", "enum": ["a", "b"]}, "at": "string(date-time)", "tags": ["string"]})
        );
    }

    #[test]
    fn schema_brief_merges_all_of() {
        let spec = json!({});
        let schema =
            json!({"allOf": [{"properties": {"a": {"type": "integer"}}}, {"properties": {"b": {"type": "boolean"}}}]});
        assert_eq!(schema_brief(&spec, &schema, 0), json!("object{a, b}"));
    }
}
