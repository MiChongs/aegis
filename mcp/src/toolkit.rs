//! 写工具用的公共零件：返回值与错误、读写类别、参数类型、查询参数与请求体的组装、应用解析。
//!
//! 约定（tests/conventions.rs 会逐条检查）：
//!   - 每个工具用 `#[tool(meta = kind::read())]` / `kind::write()` / `kind::write_idempotent()` /
//!     `kind::destructive()` 标明类别，服务组装时据此统一生成 MCP 注解，不手写 annotations；
//!   - 工具说明（文档注释）用中文，第一行说清做什么；写工具说明影响与是否可逆；
//!   - 调后端一律经 [`routes!`](crate::routes) 声明的接口，不直接用 HTTP 客户端；
//!   - 时间参数用 ISO 8601 字符串（[`IsoTime`]），分页用 [`Page`] / [`Limit`]。

use std::borrow::Cow;
use std::fmt;
use std::ops::Deref;

use rmcp::handler::server::tool::IntoCallToolResult;
use rmcp::model::{
    CallToolResponse, CallToolResult, ContentBlock as Content, IntoContents, MetaObject, Tool, ToolAnnotations,
};
use schemars::{JsonSchema, Schema, SchemaGenerator, json_schema};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

use crate::client::ApiError;
use crate::scope::{current_key, runtime};

// ── 返回值与错误 ──

/// 工具的成功结果：任意 JSON。对象同时作为结构化内容返回。
#[derive(Debug, Clone)]
pub struct Reply(pub Value);

impl From<Value> for Reply {
    fn from(value: Value) -> Self {
        Self(value)
    }
}

impl IntoCallToolResult for Reply {
    fn into_call_tool_result(self) -> Result<CallToolResponse, rmcp::ErrorData> {
        let text = match &self.0 {
            Value::String(text) => text.clone(),
            other => serde_json::to_string(other).unwrap_or_default(),
        };
        let mut result = CallToolResult::success(vec![Content::text(text)]);
        if self.0.is_object() {
            result.structured_content = Some(self.0);
        }
        Ok(result.into())
    }
}

/// 交给模型的错误说明（工具结果里 `isError: true`）。
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ToolError(pub String);

impl ToolError {
    pub fn new(message: impl Into<String>) -> Self {
        Self(message.into())
    }
}

impl fmt::Display for ToolError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for ToolError {}

impl From<ApiError> for ToolError {
    fn from(error: ApiError) -> Self {
        Self(error.describe())
    }
}

impl IntoContents for ToolError {
    fn into_contents(self) -> Vec<Content> {
        vec![Content::text(self.0)]
    }
}

/// 工具函数的返回类型。
pub type ToolResult = Result<Reply, ToolError>;

/// 把任意可序列化的值包成成功结果。
pub fn reply(value: impl Serialize) -> ToolResult {
    Ok(Reply(serde_json::to_value(value).map_err(|error| ToolError::new(format!("结果无法序列化：{error}")))?))
}

/// 立即以工具错误返回：`fail!("金额不能为 0")`、`fail!("找不到 {name}")`。
#[macro_export]
macro_rules! fail {
    ($($arg:tt)+) => {
        return Err($crate::toolkit::ToolError::new(format!($($arg)+)))
    };
}

// ── 读写类别 ──

/// `_meta` 里标记工具类别的键。
pub const KIND_META_KEY: &str = "aegis/kind";

/// 工具类别：决定 MCP 注解、只读模式下是否暴露。
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// 只读
    Read,
    /// 可逆或增量的写（新建、修改、启停、发放）
    Write,
    /// 可逆的写，且同样的参数重复执行不会产生额外影响
    WriteIdempotent,
    /// 不可逆或影响面大的写（删除、封禁、撤销、扣减、批量推送）
    Destructive,
}

impl Kind {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Read => "read",
            Self::Write => "write",
            Self::WriteIdempotent => "write_idempotent",
            Self::Destructive => "destructive",
        }
    }

    fn parse(text: &str) -> Option<Self> {
        Some(match text {
            "read" => Self::Read,
            "write" => Self::Write,
            "write_idempotent" => Self::WriteIdempotent,
            "destructive" => Self::Destructive,
            _ => return None,
        })
    }

    /// 从工具定义里读出类别。
    pub fn of(tool: &Tool) -> Option<Self> {
        tool.meta.as_ref()?.0.get(KIND_META_KEY)?.as_str().and_then(Self::parse)
    }

    pub fn is_read(self) -> bool {
        self == Self::Read
    }

    /// 与类别一一对应的 MCP 注解。
    pub fn annotations(self) -> ToolAnnotations {
        match self {
            Self::Read => ToolAnnotations::from_raw(None, Some(true), None, Some(true), Some(false)),
            Self::Write => ToolAnnotations::from_raw(None, Some(false), Some(false), None, Some(false)),
            Self::WriteIdempotent => ToolAnnotations::from_raw(None, Some(false), Some(false), Some(true), Some(false)),
            Self::Destructive => ToolAnnotations::from_raw(None, Some(false), Some(true), None, Some(false)),
        }
    }
}

/// `#[tool(meta = kind::read())]` 这类写法用到的构造函数。
pub mod kind {
    use super::{KIND_META_KEY, Kind, MetaObject};

    fn meta(kind: Kind) -> MetaObject {
        let mut meta = MetaObject::new();
        meta.0.insert(KIND_META_KEY.into(), kind.as_str().into());
        meta
    }

    /// 只读工具。
    pub fn read() -> MetaObject {
        meta(Kind::Read)
    }

    /// 可逆或增量的写工具。
    pub fn write() -> MetaObject {
        meta(Kind::Write)
    }

    /// 可逆、且重复执行无额外影响的写工具。
    pub fn write_idempotent() -> MetaObject {
        meta(Kind::WriteIdempotent)
    }

    /// 不可逆或影响面大的写工具。
    pub fn destructive() -> MetaObject {
        meta(Kind::Destructive)
    }
}

// ── 参数类型 ──

macro_rules! string_param {
    ($(#[$doc:meta])* $name:ident, $description:literal, min_length = $min:expr) => {
        $(#[$doc])*
        #[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
        #[serde(transparent)]
        pub struct $name(pub String);

        impl Deref for $name {
            type Target = str;
            fn deref(&self) -> &str {
                &self.0
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(&self.0)
            }
        }

        impl JsonSchema for $name {
            fn inline_schema() -> bool {
                true
            }
            fn schema_name() -> Cow<'static, str> {
                stringify!($name).into()
            }
            fn json_schema(_: &mut SchemaGenerator) -> Schema {
                let mut schema = json_schema!({ "type": "string", "description": $description });
                if $min > 0 {
                    schema.insert("minLength".into(), ($min as u64).into());
                }
                schema
            }
        }
    };
}

macro_rules! integer_param {
    ($(#[$doc:meta])* $name:ident, $description:literal, $min:expr, $max:expr, $default:expr) => {
        $(#[$doc])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
        #[serde(transparent)]
        pub struct $name(pub i64);

        impl Default for $name {
            fn default() -> Self {
                Self($default)
            }
        }

        impl Deref for $name {
            type Target = i64;
            fn deref(&self) -> &i64 {
                &self.0
            }
        }

        impl fmt::Display for $name {
            fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                write!(f, "{}", self.0)
            }
        }

        impl JsonSchema for $name {
            fn inline_schema() -> bool {
                true
            }
            fn schema_name() -> Cow<'static, str> {
                stringify!($name).into()
            }
            fn json_schema(_: &mut SchemaGenerator) -> Schema {
                let mut schema = json_schema!({ "type": "integer", "description": $description, "minimum": $min });
                let max: Option<i64> = $max;
                if let Some(max) = max {
                    schema.insert("maximum".into(), max.into());
                }
                schema
            }
        }
    };
}

string_param!(
    /// 应用：appKey 或数字应用 ID。
    AppRef,
    "应用：appKey 或数字应用 ID（apps_list 可查）",
    min_length = 1
);
string_param!(
    /// ISO 8601 时间，空串为不限。
    IsoTime,
    "时间，ISO 8601（如 2026-10-28T00:00:00+08:00），留空不限",
    min_length = 0
);
string_param!(
    /// 操作原因。
    Reason,
    "操作原因（记入流水 / 审计）",
    min_length = 1
);
string_param!(
    /// 幂等键。
    RequestId,
    "幂等键：同一个值重复提交只生效一次；留空不做幂等",
    min_length = 0
);
integer_param!(
    /// 管理端用户 ID。
    UserId,
    "管理端用户 ID（用户主键，users_search 结果里的 id）",
    1,
    None,
    0
);
integer_param!(
    /// 页码，从 1 开始。
    Page,
    "页码，从 1 开始",
    1,
    None,
    1
);
integer_param!(
    /// 每页条数，默认 20。
    Limit,
    "每页条数",
    1,
    Some(200),
    20
);

impl IsoTime {
    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

/// 每页条数的其他默认值，用在 `#[serde(default = "...")]`。
pub mod limits {
    use super::Limit;

    pub fn l10() -> Limit {
        Limit(10)
    }
    pub fn l30() -> Limit {
        Limit(30)
    }
    pub fn l50() -> Limit {
        Limit(50)
    }
    pub fn l100() -> Limit {
        Limit(100)
    }
    pub fn l200() -> Limit {
        Limit(200)
    }
}

/// `#[serde(default = "...")]` 常用的默认值。
pub mod defaults {
    pub fn yes() -> bool {
        true
    }
}

// ── 查询参数与请求体 ──

/// 序列化一个参数值；参数类型都可以序列化，失败说明代码写错了。
pub fn to_json(value: impl Serialize) -> Value {
    serde_json::to_value(value).expect("参数值可以序列化")
}

/// 查询参数是否省略：None、空串、空数组、空对象；`false` 与 `0` 保留（显式过滤条件）。
pub fn is_query_blank(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::String(text) => text.is_empty(),
        Value::Array(items) => items.is_empty(),
        Value::Object(map) => map.is_empty(),
        _ => false,
    }
}

/// 组路径参数：`path!{"appkey" => p.app, "userId" => p.user_id}`。
#[macro_export]
macro_rules! path {
    ($($key:literal => $value:expr),* $(,)?) => {{
        #[allow(unused_mut)]
        let mut map = ::serde_json::Map::new();
        $( map.insert($key.to_owned(), $crate::toolkit::to_json(&$value)); )*
        map
    }};
}

/// 组查询参数：去掉 None / 空串 / 空数组 / 空对象，`false` 与 `0` 保留。
#[macro_export]
macro_rules! q {
    ($($key:literal => $value:expr),* $(,)?) => {{
        #[allow(unused_mut)]
        let mut map = ::serde_json::Map::new();
        $(
            let value = $crate::toolkit::to_json(&$value);
            if !$crate::toolkit::is_query_blank(&value) {
                map.insert($key.to_owned(), value);
            }
        )*
        map
    }};
}

/// 组请求体：只去掉 None，空串与 `false` 原样保留（可能是有意清空）。
#[macro_export]
macro_rules! body {
    ($($key:literal => $value:expr),* $(,)?) => {{
        #[allow(unused_mut)]
        let mut map = ::serde_json::Map::new();
        $(
            let value = $crate::toolkit::to_json(&$value);
            if !value.is_null() {
                map.insert($key.to_owned(), value);
            }
        )*
        ::serde_json::Value::Object(map)
    }};
}

/// 空串转 None（「留空表示不改 / 不限」的参数传给后端时用）。
pub fn non_empty(text: &str) -> Option<&str> {
    let trimmed = text.trim();
    (!trimmed.is_empty()).then_some(trimmed)
}

/// 几个参数至少给一个：`require_one(&[("user_id", has_user), ("keyword", has_keyword)])`。
pub fn require_one(options: &[(&str, bool)]) -> Result<(), ToolError> {
    if options.iter().any(|(_, present)| *present) {
        return Ok(());
    }
    let names: Vec<&str> = options.iter().map(|(name, _)| *name).collect();
    Err(ToolError::new(format!("需要 {} 之一", names.join(" / "))))
}

/// 参数是否「给了」：非 None、非空串、非 false、非空数组 / 对象。
pub fn is_given(value: &Value) -> bool {
    !matches!(value, Value::Bool(false)) && !is_query_blank(value)
}

/// appKey → 数字应用 ID（少数旧接口只认 appid）。数字原样返回。
pub async fn app_id_of(app: &str) -> Result<i64, ToolError> {
    let app = app.trim();
    if !app.is_empty() && app.bytes().all(|byte| byte.is_ascii_digit()) {
        return app.parse().map_err(|_| ToolError::new(format!("应用 ID 超出范围：{app}")));
    }
    let key = current_key()?;
    let who = runtime().client.whoami(&key).await?;
    let found = who
        .get("apps")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .find(|item| item.get("appKey").and_then(Value::as_str) == Some(app))
        .and_then(|item| item.get("id").and_then(Value::as_i64));
    found.ok_or_else(|| {
        ToolError::new(format!("找不到 appKey 为 {app} 的应用（或这把密钥无权访问它），请用 apps_list 核对"))
    })
}

/// 把对象里的字段取出来（缺失时为 Null）。
pub fn field<'a>(value: &'a Value, name: &str) -> &'a Value {
    value.get(name).unwrap_or(&Value::Null)
}

/// 合并对象：`patch` 里的非 Null 字段覆盖 `base`（后端整体覆盖的保存接口「先读后合并」用）。
pub fn merge(base: &Value, patch: &Map<String, Value>) -> Value {
    let mut out = base.as_object().cloned().unwrap_or_default();
    for (key, value) in patch {
        if !value.is_null() {
            out.insert(key.clone(), value.clone());
        }
    }
    Value::Object(out)
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn query_macro_keeps_false_and_zero() {
        let missing: Option<i64> = None;
        let map = q! {"a" => missing, "b" => "", "c" => false, "d" => 0, "e" => Vec::<i64>::new(), "f" => "x"};
        assert_eq!(Value::Object(map), json!({"c": false, "d": 0, "f": "x"}));
    }

    #[test]
    fn body_macro_keeps_empty_string() {
        let missing: Option<&str> = None;
        let value = body! {"a" => missing, "b" => "", "c" => false};
        assert_eq!(value, json!({"b": "", "c": false}));
    }

    #[test]
    fn newtypes_are_transparent() {
        assert_eq!(to_json(AppRef("demo".into())), json!("demo"));
        assert_eq!(to_json(Page(3)), json!(3));
        let parsed: Limit = serde_json::from_value(json!(50)).unwrap();
        assert_eq!(*parsed, 50);
    }

    #[test]
    fn require_one_lists_names() {
        let error = require_one(&[("user_id", false), ("keyword", false)]).unwrap_err();
        assert_eq!(error.0, "需要 user_id / keyword 之一");
        assert!(require_one(&[("user_id", true)]).is_ok());
    }
}
