//! 出海网关：总览与运行态、画布（读、按名字增改节点与连线、校验、导入导出、应用、版本回滚）、路由解释与 TCP / UDP 自测、
//! 托管的 mihomo 核心（安装、启停、策略组测速与切换、订阅与规则集、在途连接、日志、DNS）。
//!
//! 出海网关决定平台所有对外调用（支付、登录、存储、邮件、AI……）走直连、代理还是拒绝。配置是一张画布：
//! 网关设置 →（规则链）规则 → 规则 …；规则「命中」、网关「未命中」连到网关线路 / mihomo 策略组 / mihomo 节点 / mihomo 分流；
//! 线路「经由」上一跳；策略组「成员」连节点、策略组、订阅；节点与订阅「前置代理」连节点或策略组。
//! 本模块的编辑工具（egress_add_rule、egress_upsert_group……）只改**草稿**、不影响线上；egress_apply 才让草稿生效，
//! 生效前先用 egress_validate 看问题、egress_explain 核对某个域名会怎么走。
//!
//! 权限：全部接口限超级管理员（路由表的影响面等同防火墙）；写操作需要密钥授予全部权限，只读密钥只能用 GET 类工具。
//! 读回的画布里密钥都是占位 __AEGIS_SECRET_KEPT__，原样提交即保持原值，提交空串即清空。

use std::cmp::Ordering;
use std::collections::HashSet;

use rmcp::handler::server::wrapper::Parameters;
use rmcp::{tool, tool_router};
use schemars::JsonSchema;
use serde::Deserialize;
use serde_json::{Map, Value, json};

use crate::server::AegisServer;
use crate::toolkit::{Reply, ToolError, ToolResult, kind, to_json};
use crate::{body, fail, q, routes};

routes! {
    SETTINGS = GET "/api/admin/system/egress";
    SETTINGS_RESET = POST "/api/admin/system/egress/reset";
    TEST = POST "/api/admin/system/egress/test";
    EXPLAIN = POST "/api/admin/system/egress/explain";
    PROBE = POST "/api/admin/system/egress/probe";
    GRAPH = GET "/api/admin/system/egress/graph";
    GRAPH_SAVE = PUT "/api/admin/system/egress/graph";
    GRAPH_VALIDATE = POST "/api/admin/system/egress/graph/validate";
    GRAPH_APPLY = POST "/api/admin/system/egress/graph/apply";
    GRAPH_DISCARD = POST "/api/admin/system/egress/graph/discard";
    GRAPH_IMPORT = POST "/api/admin/system/egress/graph/import";
    GRAPH_EXPORT = POST "/api/admin/system/egress/graph/export";
    HISTORY = GET "/api/admin/system/egress/graph/history";
    HISTORY_VERSION = GET "/api/admin/system/egress/graph/history/:version";
    ROLLBACK = POST "/api/admin/system/egress/graph/rollback";
    CORE_STATUS = GET "/api/admin/system/egress/mihomo/status";
    CORE_INSTALL = POST "/api/admin/system/egress/mihomo/install";
    CORE_RESTART = POST "/api/admin/system/egress/mihomo/restart";
    CORE_STOP = POST "/api/admin/system/egress/mihomo/stop";
    CORE_PROXIES = GET "/api/admin/system/egress/mihomo/proxies";
    CORE_DELAY = POST "/api/admin/system/egress/mihomo/delay";
    CORE_SELECT = POST "/api/admin/system/egress/mihomo/select";
    CORE_CONNECTIONS = GET "/api/admin/system/egress/mihomo/connections";
    CORE_CLOSE = POST "/api/admin/system/egress/mihomo/connections/close";
    CORE_PROVIDERS = POST "/api/admin/system/egress/mihomo/providers";
    CORE_RULES = GET "/api/admin/system/egress/mihomo/rules";
    CORE_LOGS = GET "/api/admin/system/egress/mihomo/logs";
    CORE_DNS = POST "/api/admin/system/egress/mihomo/dns";
    CORE_MAINTENANCE = POST "/api/admin/system/egress/mihomo/maintenance";
}

const SECRET_KEPT: &str = "__AEGIS_SECRET_KEPT__";

/// 规则命中、网关未命中可以连到的节点类型。
const ROUTE_TARGETS: &[&str] = &["endpoint", "m_group", "m_proxy", "m_rules"];

/// `egress_nodes` 结果的类型排序。
const TYPE_ORDER: [&str; 8] = ["gateway", "rule", "endpoint", "m_group", "m_proxy", "m_provider", "m_rules", "m_core"];

/// 节点类型的中文名。
fn node_label(kind: &str) -> Option<&'static str> {
    Some(match kind {
        "gateway" => "网关设置",
        "rule" => "规则",
        "endpoint" => "网关线路",
        "m_proxy" => "mihomo 节点",
        "m_group" => "策略组",
        "m_provider" => "订阅",
        "m_rules" => "mihomo 分流",
        "m_core" => "mihomo 核心",
        _ => return None,
    })
}

/// 节点类型的中文名，不认识的类型原样返回。
fn label_or(kind: &str) -> String {
    node_label(kind).map(str::to_owned).unwrap_or_else(|| kind.to_owned())
}

/// 特殊写法 → 单例节点类型。
fn special(reference: &str) -> Option<&'static str> {
    Some(match reference {
        "gateway" => "gateway",
        "mihomo_rules" | "mihomo 分流" | "rules" => "m_rules",
        "mihomo_core" | "core" => "m_core",
        _ => return None,
    })
}

/// 新节点默认摆放的横坐标。
fn column(kind: &str) -> i64 {
    match kind {
        "endpoint" => 460,
        "m_group" | "m_rules" => 840,
        "m_proxy" => 1220,
        "m_provider" => 1600,
        "m_core" => -420,
        _ => 460,
    }
}

// ── 与 Python 一致的取值小工具 ──

/// 值的真假（None、false、0、空串、空数组、空对象为假）。
fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(flag) => *flag,
        Value::Number(number) => number.as_f64().is_some_and(|n| n != 0.0),
        Value::String(text) => !text.is_empty(),
        Value::Array(items) => !items.is_empty(),
        Value::Object(map) => !map.is_empty(),
    }
}

/// 字段值（缺失为 Null）。
fn at<'a>(value: &'a Value, key: &str) -> &'a Value {
    value.get(key).unwrap_or(&Value::Null)
}

/// `value or {}`：对象原样复制，其余为空对象。
fn dict(value: &Value) -> Map<String, Value> {
    value.as_object().cloned().unwrap_or_default()
}

/// `value or []`：数组原样复制，其余为空数组。
fn list(value: &Value) -> Vec<Value> {
    value.as_array().cloned().unwrap_or_default()
}

/// `a or b`。
fn either(a: &Value, b: &Value) -> Value {
    if truthy(a) { a.clone() } else { b.clone() }
}

/// 格式化进文本时的写法（与 Python 的 str() 一致）。
fn text(value: &Value) -> String {
    match value {
        Value::Null => "None".into(),
        Value::Bool(true) => "True".into(),
        Value::Bool(false) => "False".into(),
        Value::String(text) => text.clone(),
        other => other.to_string(),
    }
}

/// `str(value or "")`。
fn text_or_empty(value: &Value) -> String {
    if truthy(value) { text(value) } else { String::new() }
}

/// 与 Python `secrets.token_hex(n)` 同长的随机十六进制串。
fn token_hex(bytes: usize) -> String {
    uuid::Uuid::new_v4().simple().to_string()[..bytes * 2].to_owned()
}

/// 节点显示名：mihomo 节点与策略组取原生 name，单例节点取类型名，其余取 data.name。
fn name_of(node: &Value) -> String {
    let data = at(node, "data");
    let data = if truthy(data) { data } else { &Value::Null };
    match at(node, "type").as_str() {
        Some("m_proxy") => text_or_empty(at(at(data, "proxy"), "name")),
        Some("m_group") => text_or_empty(at(at(data, "group"), "name")),
        Some(kind @ ("gateway" | "m_rules" | "m_core")) => node_label(kind).unwrap_or_default().to_owned(),
        _ => text_or_empty(at(data, "name")),
    }
}

fn edge_id(source: &str, port: &str, target: &str) -> String {
    format!("{source}:{port}->{target}")
}

fn node_id(node: &Value) -> &str {
    at(node, "id").as_str().unwrap_or_default()
}

fn node_type(node: &Value) -> &str {
    at(node, "type").as_str().unwrap_or_default()
}

/// 编译问题里某个级别的条目。
fn issues_of(issues: &[Value], level: &str) -> Vec<Value> {
    issues.iter().filter(|issue| at(issue, "level").as_str() == Some(level)).cloned().collect()
}

/// 把 `patch` 里的键并入 `target`；值为 null 的键从 `target` 删除。
fn merge_or_delete(target: &mut Map<String, Value>, patch: &Map<String, Value>) {
    for (key, value) in patch {
        if value.is_null() {
            target.shift_remove(key);
        } else {
            target.insert(key.clone(), value.clone());
        }
    }
}

/// 读出来的草稿画布 + 按名字定位节点、改连线、维护规则链的小工具。改完调用 save()。
struct Draft {
    view: Value,
    nodes: Vec<Value>,
    edges: Vec<Value>,
    viewport: Value,
    revision: i64,
}

impl Draft {
    fn new(view: Value) -> Self {
        let graph = at(&view, "graph").clone();
        let nodes = list(at(&graph, "nodes"));
        let edges = list(at(&graph, "edges"));
        let viewport = at(&graph, "viewport").clone();
        let revision = match at(&view, "draftRevision") {
            Value::String(text) => text.trim().parse().unwrap_or(0),
            other => other.as_i64().or_else(|| other.as_f64().map(|n| n as i64)).unwrap_or(0),
        };
        Self { view, nodes, edges, viewport, revision }
    }

    // 查找

    fn index(&self, id: &str) -> Option<usize> {
        self.nodes.iter().position(|node| at(node, "id").as_str() == Some(id))
    }

    fn by_id(&self, id: &str) -> Option<&Value> {
        self.index(id).map(|index| &self.nodes[index])
    }

    fn of_type(&self, kind: &str) -> Vec<String> {
        self.nodes.iter().filter(|node| node_type(node) == kind).map(|node| node_id(node).to_owned()).collect()
    }

    fn type_of(&self, id: &str) -> String {
        self.by_id(id).map(|node| node_type(node).to_owned()).unwrap_or_default()
    }

    fn name_by_id(&self, id: &str) -> String {
        self.by_id(id).map(name_of).unwrap_or_default()
    }

    /// 节点的 data（没有就补一个空对象）。
    fn data_mut(&mut self, id: &str) -> &mut Map<String, Value> {
        let index = self.index(id).expect("节点存在");
        let node = self.nodes[index].as_object_mut().expect("节点是对象");
        let data = node.entry("data").or_insert_with(|| json!({}));
        if !data.is_object() {
            *data = json!({});
        }
        data.as_object_mut().expect("data 是对象")
    }

    fn data(&self, id: &str) -> Value {
        self.by_id(id).map(|node| at(node, "data").clone()).unwrap_or(Value::Null)
    }

    fn find(&self, reference: &str, kinds: Option<&[&str]>) -> Result<Option<String>, ToolError> {
        let reference = reference.trim();
        let allowed = |kind: &str| kinds.is_none_or(|kinds| kinds.contains(&kind));
        if let Some(special) = special(&reference.to_lowercase()).or_else(|| special(reference))
            && allowed(special)
        {
            return Ok(self.of_type(special).into_iter().next());
        }
        if let Some(node) = self.by_id(reference)
            && allowed(node_type(node))
        {
            return Ok(Some(node_id(node).to_owned()));
        }
        let matches: Vec<&Value> =
            self.nodes.iter().filter(|node| name_of(node) == reference && allowed(node_type(node))).collect();
        if matches.len() > 1 {
            let listing: Vec<String> =
                matches.iter().map(|node| format!("{} {}", label_or(node_type(node)), node_id(node))).collect();
            return Err(ToolError::new(format!(
                "名字「{reference}」对应多个节点（{}），请改用节点 ID",
                listing.join("、")
            )));
        }
        Ok(matches.first().map(|node| node_id(node).to_owned()))
    }

    fn require(&self, reference: &str, kinds: Option<&[&str]>) -> Result<String, ToolError> {
        match self.find(reference, kinds)? {
            Some(id) => Ok(id),
            None => {
                let mut sorted: Vec<&str> = kinds.unwrap_or_default().to_vec();
                sorted.sort_unstable();
                let wanted: Vec<String> = sorted.iter().map(|kind| label_or(kind)).collect();
                let wanted = if wanted.is_empty() { "节点".to_owned() } else { wanted.join("、") };
                Err(ToolError::new(format!("画布上没有叫「{reference}」的{wanted}（egress_nodes 可列出全部节点）")))
            }
        }
    }

    fn gateway(&mut self) -> String {
        if let Some(id) = self.of_type("gateway").into_iter().next() {
            return id;
        }
        let default = at(at(&self.view, "catalog"), "defaultGateway");
        let data = if truthy(default) {
            default.clone()
        } else {
            json!({"enabled": true, "defaultAction": "direct", "health": {"enabled": true, "passiveEnabled": true}})
        };
        let node = json!({"id": "gateway", "type": "gateway", "position": {"x": 0, "y": 0}, "data": data});
        self.nodes.insert(0, node);
        "gateway".into()
    }

    fn singleton(&mut self, kind: &str, default: Value) -> String {
        if let Some(id) = self.of_type(kind).into_iter().next() {
            return id;
        }
        self.add(kind, default, None)
    }

    // 增删

    fn add(&mut self, kind: &str, data: Value, position: Option<Value>) -> String {
        let position = position.unwrap_or_else(|| {
            let x = column(kind);
            let y = self
                .nodes
                .iter()
                .filter(|node| node_type(node) == kind)
                .map(|node| at(at(node, "position"), "y").as_f64().unwrap_or(0.0))
                .fold(-190.0_f64, f64::max)
                + 190.0;
            json!({"x": x, "y": y})
        });
        let id = format!("{kind}-{}", token_hex(4));
        self.nodes.push(json!({"id": id, "type": kind, "position": position, "data": data}));
        id
    }

    fn remove(&mut self, id: &str) {
        if self.type_of(id) == "rule" {
            self.unchain(id);
        }
        self.nodes.retain(|node| at(node, "id").as_str() != Some(id));
        self.edges.retain(|edge| at(edge, "source").as_str() != Some(id) && at(edge, "target").as_str() != Some(id));
    }

    // 连线

    /// 某个端口连出去的目标节点 ID。
    fn out(&self, source: &str, port: &str) -> Vec<String> {
        self.edges
            .iter()
            .filter(|edge| {
                at(edge, "source").as_str() == Some(source) && at(edge, "sourceHandle").as_str() == Some(port)
            })
            .map(|edge| text(at(edge, "target")))
            .collect()
    }

    fn link(&mut self, source: &str, port: &str, target: &str) {
        let exists = self.edges.iter().any(|edge| {
            at(edge, "source").as_str() == Some(source)
                && at(edge, "sourceHandle").as_str() == Some(port)
                && at(edge, "target").as_str() == Some(target)
        });
        if !exists {
            self.edges.push(
                json!({"id": edge_id(source, port, target), "source": source, "sourceHandle": port, "target": target}),
            );
        }
    }

    fn unlink(&mut self, source: &str, port: &str, target: Option<&str>) {
        self.edges.retain(|edge| {
            !(at(edge, "source").as_str() == Some(source)
                && at(edge, "sourceHandle").as_str() == Some(port)
                && target.is_none_or(|target| at(edge, "target").as_str() == Some(target)))
        });
    }

    /// 整体替换某个端口的连线，按 refs 的顺序写进节点的 order。返回目标节点 ID。
    fn set_targets(
        &mut self,
        source: &str,
        port: &str,
        refs: &[String],
        kinds: &[&str],
    ) -> Result<Vec<String>, ToolError> {
        let mut ids: Vec<String> = Vec::new();
        for reference in refs {
            let target = self.resolve_target(reference, kinds)?;
            if !ids.contains(&target) {
                ids.push(target);
            }
        }
        self.unlink(source, port, None);
        for target in &ids {
            self.link(source, port, target);
        }
        self.data_mut(source).insert("order".into(), to_json(&ids));
        Ok(ids)
    }

    fn resolve_target(&mut self, reference: &str, kinds: &[&str]) -> Result<String, ToolError> {
        let mut found = self.find(reference, Some(kinds))?;
        if found.is_none() && kinds.contains(&"m_rules") && special(&reference.trim().to_lowercase()) == Some("m_rules")
        {
            let rules =
                json!({"rules": [{"id": token_hex(3), "type": "MATCH", "target": "DIRECT"}], "ruleProviders": {}});
            found = Some(self.add("m_rules", rules, None));
        }
        match found {
            Some(id) => Ok(id),
            None => {
                let mut sorted = kinds.to_vec();
                sorted.sort_unstable();
                let wanted: Vec<String> = sorted.iter().map(|kind| label_or(kind)).collect();
                Err(ToolError::new(format!(
                    "画布上没有叫「{reference}」的{}（egress_nodes 可列出全部节点）",
                    wanted.join("、")
                )))
            }
        }
    }

    // 规则链

    fn chain(&self) -> Vec<String> {
        let Some(gateway) = self.of_type("gateway").into_iter().next() else {
            return Vec::new();
        };
        let mut ids: Vec<String> = Vec::new();
        let mut targets = self.out(&gateway, "rules");
        while let Some(first) = targets.first() {
            if ids.contains(first) {
                break;
            }
            ids.push(first.clone());
            targets = self.out(first, "next");
        }
        ids
    }

    /// 把规则链重接成 ids 的顺序。只动链上（旧链与新链）规则的「下一条」，没接入链的规则保持原样。
    fn relink_chain(&mut self, ids: &[String]) {
        let gateway = self.gateway();
        let mut touched: HashSet<String> = self.chain().into_iter().collect();
        touched.extend(ids.iter().cloned());
        self.unlink(&gateway, "rules", None);
        for id in &touched {
            self.unlink(id, "next", None);
        }
        let (mut previous, mut port) = (gateway, "rules");
        for id in ids {
            self.link(&previous, port, id);
            previous = id.clone();
            port = "next";
        }
    }

    fn unchain(&mut self, id: &str) {
        let mut ids = self.chain();
        if let Some(index) = ids.iter().position(|item| item == id) {
            ids.remove(index);
            self.relink_chain(&ids);
        }
    }

    fn place_rule(
        &mut self,
        id: &str,
        position: Option<i64>,
        before: Option<&str>,
        after: Option<&str>,
    ) -> Result<Vec<String>, ToolError> {
        let mut ids: Vec<String> = self.chain().into_iter().filter(|item| item != id).collect();
        let index = if let Some(before) = before.filter(|text| !text.is_empty()) {
            let anchor = self.require(before, Some(&["rule"]))?;
            ids.iter().position(|item| *item == anchor).unwrap_or(ids.len())
        } else if let Some(after) = after.filter(|text| !text.is_empty()) {
            let anchor = self.require(after, Some(&["rule"]))?;
            ids.iter().position(|item| *item == anchor).map(|index| index + 1).unwrap_or(ids.len())
        } else if let Some(position) = position {
            (position - 1).min(ids.len() as i64).max(0) as usize
        } else {
            ids.len()
        };
        ids.insert(index, id.to_owned());
        self.relink_chain(&ids);
        Ok(ids)
    }

    /// 新规则放在规则链最后一条的正下方（画布上可再用「整理排版」）。
    fn rule_slot(&mut self) -> Value {
        let gateway = self.gateway();
        let chain = self.chain();
        let anchor = match chain.last() {
            Some(last) => self.by_id(last),
            None => self.by_id(&gateway),
        };
        let position = anchor.map(|node| at(node, "position").clone()).unwrap_or(Value::Null);
        let x = at(&position, "x").as_f64().unwrap_or(0.0);
        let y = at(&position, "y").as_f64().unwrap_or(0.0);
        json!({"x": x, "y": y + 230.0})
    }

    fn graph(&self) -> Value {
        let mut out = Map::new();
        out.insert("nodes".into(), Value::Array(self.nodes.clone()));
        out.insert("edges".into(), Value::Array(self.edges.clone()));
        if truthy(&self.viewport) {
            out.insert("viewport".into(), self.viewport.clone());
        }
        Value::Object(out)
    }

    async fn save(&self, revision: Option<i64>, changed: Vec<String>) -> Result<Map<String, Value>, ToolError> {
        let saved = GRAPH_SAVE
            .call()
            .body(json!({"graph": self.graph(), "revision": revision.unwrap_or(self.revision)}))
            .await?;
        Ok(saved_summary(&saved, changed))
    }
}

async fn draft() -> Result<Draft, ToolError> {
    let view = GRAPH.call().await?;
    if !view.is_object() {
        fail!("读取出海网关画布失败");
    }
    Ok(Draft::new(view))
}

fn saved_summary(view: &Value, changed: Vec<String>) -> Map<String, Value> {
    let mut out = Map::new();
    out.insert("saved".into(), Value::Bool(true));
    if !view.is_object() {
        return out;
    }
    let compile = at(view, "compile");
    let issues = list(at(compile, "issues"));
    let errors = issues_of(&issues, "error");
    out.insert("draftRevision".into(), at(view, "draftRevision").clone());
    out.insert("dirty".into(), at(view, "dirty").clone());
    out.insert("changed".into(), to_json(&changed));
    out.insert("summary".into(), at(compile, "summary").clone());
    out.insert("errors".into(), Value::Array(errors.clone()));
    out.insert("warnings".into(), Value::Array(issues_of(&issues, "warning")));
    let next = if errors.is_empty() {
        "草稿已保存，线上未变。确认无误后用 egress_apply 生效。"
    } else {
        "草稿有错误，应用前需要先修好。"
    };
    out.insert("next".into(), next.into());
    out
}

fn compact_node(node: &Value, draft: &Draft, chain: &[String], bindings: &Map<String, Value>) -> Value {
    let data = at(node, "data");
    let kind = at(node, "type");
    let id = node_id(node);
    let targets = |port: &str| -> Value {
        draft
            .out(id, port)
            .into_iter()
            .map(|target| {
                let name = draft.name_by_id(&target);
                Value::String(if name.is_empty() { target } else { name })
            })
            .collect()
    };
    let mut out = Map::new();
    out.insert("id".into(), at(node, "id").clone());
    out.insert("type".into(), kind.clone());
    out.insert("kind".into(), kind.as_str().and_then(node_label).map(Value::from).unwrap_or_else(|| kind.clone()));
    out.insert("name".into(), name_of(node).into());
    match kind.as_str().unwrap_or_default() {
        "rule" => {
            let order = chain.iter().position(|item| item == id).map(|index| json!(index + 1)).unwrap_or(Value::Null);
            let conditions: Map<String, Value> = dict(at(data, "match"))
                .into_iter()
                .filter(|(_, value)| {
                    !(value.is_null()
                        || value.as_array().is_some_and(Vec::is_empty)
                        || *value == Value::Bool(false)
                        || value.as_str() == Some("")
                        || value.as_f64() == Some(0.0))
                })
                .collect();
            out.insert("order".into(), order);
            out.insert("enabled".into(), data.get("enabled").cloned().unwrap_or(Value::Bool(true)));
            out.insert("action".into(), either(at(data, "action"), &json!("proxy")));
            out.insert("strategy".into(), at(data, "strategy").clone());
            out.insert("match".into(), Value::Object(conditions));
            out.insert("targets".into(), targets("hit"));
        }
        "gateway" => {
            out.insert("enabled".into(), at(data, "enabled").clone());
            out.insert("defaultAction".into(), at(data, "defaultAction").clone());
            out.insert("fallback".into(), targets("fallback"));
            out.insert("health".into(), at(data, "health").clone());
        }
        "endpoint" => {
            out.insert("protocol".into(), at(data, "protocol").clone());
            out.insert("address".into(), at(data, "address").clone());
            out.insert("enabled".into(), data.get("enabled").cloned().unwrap_or(Value::Bool(true)));
            out.insert("udp".into(), data.get("udp").cloned().unwrap_or(Value::Bool(true)));
            out.insert("via".into(), targets("via"));
            out.insert("region".into(), at(data, "region").clone());
        }
        "m_proxy" => {
            let proxy = at(data, "proxy");
            out.insert("proxyType".into(), at(proxy, "type").clone());
            out.insert("server".into(), at(proxy, "server").clone());
            out.insert("port".into(), at(proxy, "port").clone());
            out.insert("network".into(), at(proxy, "network").clone());
            out.insert("udp".into(), at(proxy, "udp").clone());
            out.insert("dialer".into(), targets("dialer"));
        }
        "m_group" => {
            let group = dict(at(data, "group"));
            let options: Map<String, Value> = group
                .iter()
                .filter(|(key, _)| *key != "name" && *key != "type")
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect();
            out.insert("groupType".into(), group.get("type").cloned().unwrap_or(Value::Null));
            out.insert("members".into(), targets("members"));
            out.insert("builtins".into(), Value::Array(list(at(data, "builtins"))));
            out.insert("options".into(), Value::Object(options));
        }
        "m_provider" => {
            let provider = at(data, "provider");
            let url = at(provider, "url");
            out.insert("source".into(), at(provider, "type").clone());
            out.insert("url".into(), if url.as_str() == Some(SECRET_KEPT) { json!("已保存") } else { url.clone() });
            out.insert("interval".into(), at(provider, "interval").clone());
            out.insert("filter".into(), at(provider, "filter").clone());
            out.insert("dialer".into(), targets("dialer"));
        }
        "m_rules" => {
            let mut providers: Vec<String> = dict(at(data, "ruleProviders")).keys().cloned().collect();
            providers.sort();
            out.insert("rules".into(), json!(list(at(data, "rules")).len()));
            out.insert("ruleProviders".into(), to_json(&providers));
        }
        "m_core" => {
            out.insert("settings".into(), at(data, "settings").clone());
            out.insert("dnsEnabled".into(), at(data, "dnsEnabled").clone());
        }
        _ => {}
    }
    if let Some(endpoint) = bindings.get(id) {
        out.insert("endpoint".into(), endpoint.clone());
    }
    if truthy(at(data, "note")) {
        out.insert("note".into(), at(data, "note").clone());
    }
    Value::Object(out)
}

/// 线路是否不健康（启用中且 TCP 或 UDP 任一不健康）。
fn is_unhealthy(endpoint: &Value) -> bool {
    truthy(at(endpoint, "enabled"))
        && (!truthy(at(endpoint, "healthy")) || (truthy(at(endpoint, "udp")) && !truthy(at(endpoint, "udpHealthy"))))
}

/// 规则匹配条件：列表给了就整体替换（空列表清空），match_all 同理。
fn match_of(base: &Value, lists: [(&str, Option<Value>); 10], match_all: Option<bool>) -> Map<String, Value> {
    let mut conditions = dict(base);
    for (key, value) in lists {
        if let Some(value) = value {
            if truthy(&value) {
                conditions.insert(key.to_owned(), value);
            } else {
                conditions.shift_remove(key);
            }
        }
    }
    if let Some(match_all) = match_all {
        if match_all {
            conditions.insert("matchAll".into(), Value::Bool(true));
        } else {
            conditions.shift_remove("matchAll");
        }
    }
    conditions
}

fn opt<T: serde::Serialize>(value: &Option<T>) -> Option<Value> {
    value.as_ref().map(to_json)
}

/// 解析一行 mihomo 分流规则：TYPE,内容,目标[,参数]（括号内的逗号不切分）。
fn parse_rule(raw: &str) -> Result<Value, ToolError> {
    let mut parts: Vec<String> = Vec::new();
    let (mut depth, mut start) = (0_i64, 0_usize);
    for (index, char) in raw.char_indices() {
        match char {
            '(' => depth += 1,
            ')' => depth -= 1,
            ',' if depth == 0 => {
                parts.push(raw[start..index].trim().to_owned());
                start = index + 1;
            }
            _ => {}
        }
    }
    parts.push(raw[start..].trim().to_owned());
    let kind = parts[0].to_uppercase();
    if kind == "MATCH" {
        if parts.len() < 2 {
            fail!("规则「{raw}」缺少目标");
        }
        return Ok(json!({"id": token_hex(3), "type": kind, "target": parts[1]}));
    }
    if parts.len() < 3 {
        fail!("规则「{raw}」格式应为 TYPE,内容,目标[,参数]");
    }
    Ok(
        json!({"id": token_hex(3), "type": kind, "payload": parts[1], "target": parts[2], "params": parts[3..].to_vec()}),
    )
}

/// 流量采样的平均与峰值。
fn speed(samples: &[Value]) -> Value {
    if samples.is_empty() {
        return json!({});
    }
    let number = |value: &Value| -> i64 {
        if !truthy(value) {
            return 0;
        }
        value.as_i64().or_else(|| value.as_f64().map(|n| n as i64)).unwrap_or(0)
    };
    let ups: Vec<i64> = samples.iter().map(|sample| number(at(sample, "up"))).collect();
    let downs: Vec<i64> = samples.iter().map(|sample| number(at(sample, "down"))).collect();
    let count = samples.len() as i64;
    json!({
        "seconds": samples.len(),
        "upAvg": ups.iter().sum::<i64>().div_euclid(count),
        "upMax": ups.iter().max(),
        "downAvg": downs.iter().sum::<i64>().div_euclid(count),
        "downMax": downs.iter().max(),
    })
}

/// 核心延迟历史里最近一次的延迟，没有记录为 0。
fn last_delay(info: &Value) -> Value {
    let history = at(info, "history");
    if !truthy(history) {
        return json!(0);
    }
    let last = history.as_array().and_then(|items| items.last()).cloned().unwrap_or(Value::Null);
    let last = if truthy(&last) { last } else { json!({}) };
    last.get("delay").cloned().unwrap_or(json!(0))
}

fn number_key(value: &Value) -> f64 {
    if truthy(value) { value.as_f64().unwrap_or(0.0) } else { 0.0 }
}

// ── 参数 ──

fn default_catalog_section() -> String {
    "nodes".into()
}

fn default_port() -> i64 {
    443
}

fn default_tcp() -> String {
    "tcp".into()
}

fn default_test_timeout() -> i64 {
    15000
}

fn default_merge() -> String {
    "merge".into()
}

fn default_proxy() -> String {
    "proxy".into()
}

fn default_append() -> String {
    "append".into()
}

fn default_groups() -> String {
    "groups".into()
}

fn default_start() -> String {
    "start".into()
}

fn default_connections_limit() -> i64 {
    50
}

fn default_logs_limit() -> i64 {
    200
}

fn default_delay_timeout() -> i64 {
    5000
}

fn default_qtype() -> String {
    "A".into()
}

fn default_update() -> String {
    "update".into()
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RuntimeParams {
    /// 只看不健康的线路（TCP 或 UDP 任一不健康）
    #[serde(default)]
    pub unhealthy_only: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct GraphParams {
    /// 附带画布目录（节点端口、mihomo 各协议字段表，体积很大；一般用 egress_catalog 按需取）
    #[serde(default)]
    pub include_catalog: bool,
    /// 附带网关运行态与核心状态
    #[serde(default)]
    pub include_runtime: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct NodesParams {
    /// 只看这类节点，留空为全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "gateway", "rule", "endpoint", "m_proxy", "m_group", "m_provider", "m_rules", "m_core"]))]
    pub node_type: String,
    /// 按名字筛选（包含即可）
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CatalogParams {
    /// 取哪一段：nodes 节点与端口 / protocols 网关协议与 UDP 承载 / proxy_types mihomo 节点协议字段 / group_types 策略组类型 / rule_types 分流规则类型 / provider_fields 订阅字段 / rule_provider_fields 规则集字段 / dns_fields / profiles 平台调用方 / defaults 默认值 / all
    #[serde(default = "default_catalog_section")]
    #[schemars(extend("enum" = [
        "nodes", "protocols", "proxy_types", "group_types", "rule_types", "provider_fields", "rule_provider_fields",
        "dns_fields", "profiles", "defaults", "all"
    ]))]
    pub section: String,
    /// section=proxy_types 时只看这一种协议（如 vless、hysteria2）
    #[serde(default)]
    pub proxy_type: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct VersionParams {
    /// 版本号（egress_history 里的 version）
    #[schemars(range(min = 1))]
    pub version: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ValidateParams {
    /// 要校验的画布 {nodes, edges}；留空校验当前草稿
    #[serde(default)]
    pub graph: Option<Map<String, Value>>,
    /// 附带编译出的 mihomo 配置 YAML（密钥打码）
    #[serde(default)]
    pub include_yaml: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExplainParams {
    /// 目标域名或 IP，如 api.stripe.com
    #[schemars(length(min = 1))]
    pub host: String,
    /// 端口
    #[serde(default = "default_port")]
    #[schemars(range(min = 1, max = 65535))]
    pub port: i64,
    /// 模拟调用方标识（如 payment.stripe、auth.oauth），验证按调用方分流的规则
    #[serde(default)]
    pub profile: String,
    /// tcp 或 udp（QUIC / DNS 等）
    #[serde(default = "default_tcp")]
    #[schemars(extend("enum" = ["tcp", "udp"]))]
    pub network: String,
    /// 应用协议，留空按端口推断
    #[serde(default)]
    #[schemars(extend("enum" = ["", "http", "https", "tcp"]))]
    pub scheme: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct TestParams {
    /// TCP：要请求的 http(s) 地址，留空用健康探测地址（建议填查询出口 IP 的服务如 https://api.ipify.org）；UDP：DNS 服务器 host:port，留空用 UDP 探测服务器
    #[serde(default)]
    pub url: String,
    /// tcp 发一次 HTTP 请求；udp 经线路向 DNS 服务器查一次
    #[serde(default = "default_tcp")]
    #[schemars(extend("enum" = ["tcp", "udp"]))]
    pub network: String,
    /// 指定网关端点名（egress_runtime 里的 name）绕过规则直测这条线路；留空按路由表
    #[serde(default)]
    pub endpoint: String,
    /// 模拟调用方标识
    #[serde(default)]
    pub profile: String,
    /// UDP 自测查询的域名
    #[serde(default)]
    pub name: String,
    /// 超时（毫秒）
    #[serde(default = "default_test_timeout")]
    #[schemars(range(min = 1000, max = 60000))]
    pub timeout_ms: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SaveGraphParams {
    /// 整张画布 {nodes: [{id, type, position, data}], edges: [{id, source, sourceHandle, target}]}；节点 data 形态见 egress_catalog
    pub graph: Map<String, Value>,
    /// 草稿修订号（egress_graph 返回的 draftRevision）；留空自动取最新，并发编辑时填上可防止覆盖别人的改动
    #[serde(default)]
    pub revision: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ImportConfigParams {
    /// Clash / mihomo YAML 全文，或分享链接（ss / ssr / vmess / vless / trojan / hysteria / hy2 / tuic / anytls / socks / http，一行一条，也接受整段 base64 的订阅内容）；与 url 二选一
    #[serde(default)]
    pub content: String,
    /// 订阅地址：由服务器下载（带 clash.meta 标识、拒绝内网地址）后展开成节点；想让核心定时更新请改用 egress_upsert_provider
    #[serde(default)]
    pub url: String,
    /// merge 并入画布（重名加序号）/ replace 替换画布上的 mihomo 部分（网关规则按名字接回新节点）
    #[serde(default = "default_merge")]
    #[schemars(extend("enum" = ["merge", "replace"]))]
    pub mode: String,
    /// 把网关「未命中」改成走代理并接到导入的分流或第一个策略组——影响全部出站，谨慎
    #[serde(default)]
    pub route_fallback: bool,
    /// 导入结果直接保存为草稿；false 只预览导入了什么
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub save: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ExportYamlParams {
    /// 包含明文密钥（口令、UUID、订阅地址）；默认打码。导出明文前请确认用户确实需要
    #[serde(default)]
    pub include_secrets: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ApplyParams {
    /// 版本备注：改了什么
    #[serde(default)]
    #[schemars(length(max = 200))]
    pub note: String,
    /// 草稿修订号（egress_graph 返回的 draftRevision）；留空自动取最新，并发编辑时填上可防止覆盖别人的改动
    #[serde(default)]
    pub revision: Option<i64>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RollbackParams {
    /// 要回到的版本号（egress_history）
    #[schemars(range(min = 1))]
    pub version: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct AddRuleParams {
    /// 规则名（全画布唯一）
    #[schemars(length(min = 1, max = 64))]
    pub name: String,
    /// 命中后：proxy 走代理（需要 targets）/ direct 直连 / reject 拒绝
    #[serde(default = "default_proxy")]
    #[schemars(extend("enum" = ["proxy", "direct", "reject"]))]
    pub action: String,
    /// 命中后去哪些线路（按顺序即故障转移优先级）：网关线路名、mihomo 策略组名、mihomo 节点名，或 mihomo_rules（交给核心分流）。给了就整体替换原来的连线
    #[serde(default)]
    pub targets: Option<Vec<String>>,
    /// 多条线路时的选路策略，默认 failover 按顺序故障转移
    #[serde(default)]
    #[schemars(extend("enum" = ["failover", "round_robin", "random", "weighted", "latency", null]))]
    pub strategy: Option<String>,
    /// 域名后缀（按标签边界：google.com 命中 www.google.com，不命中 notgoogle.com）；给空列表清空
    #[serde(default)]
    pub domain_suffixes: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domains: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domain_keywords: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domain_regexps: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub cidrs: Option<Vec<String>>,
    /// 目标端口；给空列表清空
    #[serde(default)]
    pub ports: Option<Vec<i64>>,
    /// 应用协议；给空列表清空
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["http", "https", "tcp", "udp"]}))]
    pub schemes: Option<Vec<String>>,
    /// 调用方标识（如 payment.stripe、payment.* 前缀通配；egress_catalog section=profiles 可查平台已知的）；给空列表清空
    #[serde(default)]
    pub profiles: Option<Vec<String>>,
    /// 传输层：只填 udp 可单独管 QUIC / DNS；留空两者都匹配；给空列表清空
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["tcp", "udp"]}))]
    pub networks: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub exclude_domain_suffixes: Option<Vec<String>>,
    /// 无条件命中（兜底规则）
    #[serde(default)]
    pub match_all: Option<bool>,
    /// 插到规则链第几条（从 1 开始）；与 before / after 都不给时追加到最后
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub position: Option<i64>,
    /// 插到这条规则之前（规则名）
    #[serde(default)]
    pub before: Option<String>,
    /// 插到这条规则之后（规则名）
    #[serde(default)]
    pub after: Option<String>,
    /// 备注
    #[serde(default)]
    pub note: Option<String>,
    /// 是否启用
    #[serde(default = "crate::toolkit::defaults::yes")]
    pub enabled: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpdateRuleParams {
    /// 规则名或节点 ID
    #[schemars(length(min = 1))]
    pub rule: String,
    /// 改名
    #[serde(default)]
    pub rename: Option<String>,
    /// 命中后的动作
    #[serde(default)]
    #[schemars(extend("enum" = ["proxy", "direct", "reject", null]))]
    pub action: Option<String>,
    /// 命中后去哪些线路（按顺序即故障转移优先级）：网关线路名、mihomo 策略组名、mihomo 节点名，或 mihomo_rules（交给核心分流）。给了就整体替换原来的连线
    #[serde(default)]
    pub targets: Option<Vec<String>>,
    /// 选路策略
    #[serde(default)]
    #[schemars(extend("enum" = ["failover", "round_robin", "random", "weighted", "latency", null]))]
    pub strategy: Option<String>,
    /// 域名后缀（按标签边界：google.com 命中 www.google.com，不命中 notgoogle.com）；给空列表清空
    #[serde(default)]
    pub domain_suffixes: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domains: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domain_keywords: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub domain_regexps: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub cidrs: Option<Vec<String>>,
    /// 目标端口；给空列表清空
    #[serde(default)]
    pub ports: Option<Vec<i64>>,
    /// 应用协议；给空列表清空
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["http", "https", "tcp", "udp"]}))]
    pub schemes: Option<Vec<String>>,
    /// 调用方标识（如 payment.stripe、payment.* 前缀通配；egress_catalog section=profiles 可查平台已知的）；给空列表清空
    #[serde(default)]
    pub profiles: Option<Vec<String>>,
    /// 传输层：只填 udp 可单独管 QUIC / DNS；留空两者都匹配；给空列表清空
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["tcp", "udp"]}))]
    pub networks: Option<Vec<String>>,
    /// 给了就整体替换该条件；给空列表清空
    #[serde(default)]
    pub exclude_domain_suffixes: Option<Vec<String>>,
    /// 无条件命中
    #[serde(default)]
    pub match_all: Option<bool>,
    /// 在原有域名后缀上追加（不替换）
    #[serde(default)]
    pub add_domain_suffixes: Option<Vec<String>>,
    /// 从原有域名后缀里去掉
    #[serde(default)]
    pub remove_domain_suffixes: Option<Vec<String>>,
    /// 启用 / 停用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 移到规则链第几条
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub position: Option<i64>,
    /// 备注；空串清空
    #[serde(default)]
    pub note: Option<String>,
}

macro_rules! match_lists {
    ($p:expr) => {
        [
            ("domainSuffixes", opt(&$p.domain_suffixes)),
            ("domains", opt(&$p.domains)),
            ("domainKeywords", opt(&$p.domain_keywords)),
            ("domainRegexps", opt(&$p.domain_regexps)),
            ("cidrs", opt(&$p.cidrs)),
            ("ports", opt(&$p.ports)),
            ("schemes", opt(&$p.schemes)),
            ("profiles", opt(&$p.profiles)),
            ("networks", opt(&$p.networks)),
            ("excludeDomainSuffixes", opt(&$p.exclude_domain_suffixes)),
        ]
    };
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct MoveRuleParams {
    /// 规则名或节点 ID
    #[schemars(length(min = 1))]
    pub rule: String,
    /// 移到第几条（从 1 开始）
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub position: Option<i64>,
    /// 移到这条规则之前
    #[serde(default)]
    pub before: Option<String>,
    /// 移到这条规则之后
    #[serde(default)]
    pub after: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetGatewayParams {
    /// 网关总开关；关闭后所有出站直连
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 未命中任何规则时：direct 直连（白名单出海，推荐）/ proxy 走代理（需要 fallback）/ reject 拒绝
    #[serde(default)]
    #[schemars(extend("enum" = ["proxy", "direct", "reject", null]))]
    pub default_action: Option<String>,
    /// 未命中时去哪些线路（按顺序）；给了就整体替换，给了且 default_action 未给时自动改为 proxy
    #[serde(default)]
    pub fallback: Option<Vec<String>>,
    /// 未命中多条线路时的选路策略
    #[serde(default)]
    #[schemars(extend("enum" = ["failover", "round_robin", "random", "weighted", "latency", null]))]
    pub default_strategy: Option<String>,
    /// 健康检查（只改给了的键）：enabled 主动探测、intervalSeconds、timeoutSeconds、failureThreshold、successThreshold、probeUrl、passiveEnabled 被动熔断、cooldownSeconds、allowUnhealthy 全部不健康仍尝试、udpProbe UDP 探测、udpProbeServer DNS 服务器、udpProbeName 查询域名
    #[serde(default)]
    pub health: Option<Map<String, Value>>,
    /// 连接参数（毫秒）：dialTimeoutMs、tlsHandshakeTimeoutMs、responseHeaderTimeoutMs、idleConnTimeoutMs，以及 maxIdleConnsPerHost
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": "integer"}))]
    pub timeouts: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertEndpointParams {
    /// 线路名（字母、数字、._-；不能以 mihomo. 开头），已存在则修改
    #[schemars(pattern(r"^[A-Za-z0-9._-]{1,64}$"))]
    pub name: String,
    /// 协议；新建时必填。socks5h 由代理解析域名（出海推荐）
    #[serde(default)]
    #[schemars(extend("enum" = ["http", "https", "socks5", "socks5h", "ssh", "trojan", "shadowsocks", "direct", null]))]
    pub protocol: Option<String>,
    /// host:port（direct 不需要）
    #[serde(default)]
    pub address: Option<String>,
    /// 用户名（http / https / socks5）
    #[serde(default)]
    pub username: Option<String>,
    /// 密码（http / https / socks5 / trojan）；不改就不传
    #[serde(default)]
    pub password: Option<String>,
    /// 先经由这条线路连出去（代理链：跳板 → 落地）；空串取消经由
    #[serde(default)]
    pub via: Option<String>,
    /// 承载 UDP：false 只走 TCP（服务端没开 UDP 时）；HTTP / SSH 本就不支持
    #[serde(default)]
    pub udp: Option<bool>,
    /// 启用 / 停用
    #[serde(default)]
    pub enabled: Option<bool>,
    /// 地区标记，如 hk
    #[serde(default)]
    pub region: Option<String>,
    /// 加权随机时的权重
    #[serde(default)]
    #[schemars(range(min = 1))]
    pub weight: Option<i64>,
    /// 备注
    #[serde(default)]
    pub remark: Option<String>,
    /// TLS（只改给了的键）：enabled、serverName、insecureSkipVerify、alpn、minVersion、caPem、clientCertPem、clientKeyPem
    #[serde(default)]
    pub tls: Option<Map<String, Value>>,
    /// SSH（只改给了的键）：user、password、privateKeyPem、passphrase、hostKeyFingerprint（SHA256:…）、keepAliveSeconds
    #[serde(default)]
    pub ssh: Option<Map<String, Value>>,
    /// Shadowsocks（只改给了的键）：method（aes-128-gcm / aes-256-gcm / chacha20-ietf-poly1305）、password
    #[serde(default)]
    pub shadowsocks: Option<Map<String, Value>>,
    /// 其它字段原样合并：dialTimeoutMs、probeUrl、httpForwardMode、headers
    #[serde(default)]
    pub extra: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertProxyParams {
    /// mihomo 节点的原生字段（与 mihomo 配置 proxies 下一项相同），必须有 name；新建还需 type 与 server / port。例：{name: 香港 01, type: vless, server: hk.example.com, port: 443, uuid: …, tls: true, flow: xtls-rprx-vision, reality-opts: {public-key: …, short-id: …}, servername: www.apple.com, client-fingerprint: chrome}。修改时只合并给了的键；值为 null 删除该键。各协议字段见 egress_catalog section=proxy_types。分享链接请用 egress_import_config
    pub proxy: Map<String, Value>,
    /// 前置代理：先经这个节点或策略组连出去（dialer-proxy）；空串取消
    #[serde(default)]
    pub dialer: Option<String>,
    /// 顺带加入这些策略组的成员（追加到末尾）
    #[serde(default)]
    pub groups: Option<Vec<String>>,
    /// 备注
    #[serde(default)]
    pub note: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertGroupParams {
    /// 策略组名，已存在则修改
    #[schemars(length(min = 1))]
    pub name: String,
    /// select 手动选择 / url-test 自动测速 / fallback 故障转移 / load-balance 负载均衡 / relay 链式中继；新建默认 select
    #[serde(default)]
    #[schemars(extend("enum" = ["select", "url-test", "fallback", "load-balance", "relay", null]))]
    pub group_type: Option<String>,
    /// 成员（按顺序）：mihomo 节点名、其它策略组名、订阅名；给了就整体替换
    #[serde(default)]
    pub members: Option<Vec<String>>,
    /// 追加成员（不替换）
    #[serde(default)]
    pub add_members: Option<Vec<String>>,
    /// 去掉成员
    #[serde(default)]
    pub remove_members: Option<Vec<String>>,
    /// 附加内置出站；给了就整体替换
    #[serde(default)]
    #[schemars(extend("items" = {"type": "string", "enum": ["DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE"]}))]
    pub builtins: Option<Vec<String>>,
    /// 内置出站排在成员之前
    #[serde(default)]
    pub builtins_first: Option<bool>,
    /// 其它 mihomo 字段（只合并给了的键，null 删除）：url、interval、timeout、tolerance、lazy、max-failed-times、expected-status、strategy（load-balance）、filter / exclude-filter（正则筛订阅节点）、exclude-type、include-all-proxies、include-all-providers、disable-udp、hidden、icon
    #[serde(default)]
    pub options: Option<Map<String, Value>>,
    /// 备注
    #[serde(default)]
    pub note: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct UpsertProviderParams {
    /// 订阅名，已存在则修改
    #[schemars(length(min = 1))]
    pub name: String,
    /// 订阅地址（http 来源）；按密钥保存，读回为占位
    #[serde(default)]
    pub url: Option<String>,
    /// 来源，新建默认 http
    #[serde(default)]
    #[schemars(extend("enum" = ["http", "file", "inline", null]))]
    pub source: Option<String>,
    /// 更新间隔（秒），新建默认 3600
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub interval: Option<i64>,
    /// 只保留名字匹配这个正则的节点，如 (?i)港|hk
    #[serde(default)]
    pub filter: Option<String>,
    /// 排除名字匹配这个正则的节点，如 (?i)过期|剩余|官网
    #[serde(default)]
    pub exclude_filter: Option<String>,
    /// 健康检查（只改给了的键）：enable、url、interval、timeout、lazy
    #[serde(default)]
    pub health_check: Option<Map<String, Value>>,
    /// 覆盖订阅节点的参数（只改给了的键）：additional-prefix、additional-suffix、udp、skip-cert-verify、ip-version、tfo
    #[serde(default, rename = "override")]
    pub override_fields: Option<Map<String, Value>>,
    /// 其它 mihomo 字段原样合并（path、proxy 下载经由、header、size-limit、payload、exclude-type），null 删除
    #[serde(default)]
    pub options: Option<Map<String, Value>>,
    /// 订阅节点的前置代理（节点或策略组名，写进 override.dialer-proxy）；空串取消
    #[serde(default)]
    pub dialer: Option<String>,
    /// 顺带作为这些策略组的成员
    #[serde(default)]
    pub groups: Option<Vec<String>>,
    /// 新建一个 url-test 自动测速组（给组名）并把这个订阅设为它的成员
    #[serde(default)]
    pub auto_group: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetMihomoRulesParams {
    /// 分流规则，一行一条 mihomo 写法：TYPE,内容,目标[,no-resolve]，如 GEOSITE,openai,节点选择 / GEOIP,CN,DIRECT,no-resolve / RULE-SET,ai,节点选择 / AND,((DOMAIN-SUFFIX,a.com),(DST-PORT,443)),节点选择 / MATCH,节点选择。目标是策略组名、节点名或内置出站
    #[serde(default)]
    pub rules: Option<Vec<String>>,
    /// replace 整表替换 / prepend 插到最前 / append 插到兜底（MATCH）之前
    #[serde(default = "default_append")]
    #[schemars(extend("enum" = ["replace", "prepend", "append"]))]
    pub mode: String,
    /// 规则集（名字 → mihomo 原生字段，值为 null 删除）：{ai: {type: http, behavior: domain, format: mrs, url: …, interval: 86400}}
    #[serde(default)]
    #[schemars(extend("additionalProperties" = {"type": ["object", "null"]}))]
    pub rule_providers: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct SetCoreParams {
    /// 核心全局设置（只改给了的键）：mode（rule / global / direct）、logLevel、ipv6、unifiedDelay、tcpConcurrent、globalClientFingerprint、keepAliveIdle、keepAliveInterval、geodataMode、geoAutoUpdate、geoUpdateInterval、geoxUrl {geoip, geosite, mmdb, asn}、globalUa
    #[serde(default)]
    pub settings: Option<Map<String, Value>>,
    /// 启用核心 DNS；关闭则用系统 DNS
    #[serde(default)]
    pub dns_enabled: Option<bool>,
    /// dns 段 mihomo 原生字段（只合并给了的键，null 删除）：nameserver、default-nameserver、proxy-server-nameserver、fallback、nameserver-policy、respect-rules……
    #[serde(default)]
    pub dns: Option<Map<String, Value>>,
    /// 其它顶层键（hosts、sniffer、ntp、experimental……，null 删除）；入站、控制器、TUN 由网关托管，写了会被忽略
    #[serde(default)]
    pub extra: Option<Map<String, Value>>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct ConnectParams {
    /// 节点：名字或节点 ID。名字按 规则名 / 网关线路名 / mihomo 策略组名 / mihomo 节点名 / 订阅名 查找；「mihomo 分流」写 mihomo_rules，网关设置写 gateway，核心设置写 mihomo_core
    #[schemars(length(min = 1))]
    pub source: String,
    /// 节点：名字或节点 ID。名字按 规则名 / 网关线路名 / mihomo 策略组名 / mihomo 节点名 / 订阅名 查找；「mihomo 分流」写 mihomo_rules，网关设置写 gateway，核心设置写 mihomo_core
    #[schemars(length(min = 1))]
    pub target: String,
    /// 从哪个端口连：规则 hit / 网关 fallback / 线路 via / 策略组 members / 节点与订阅 dialer；留空按源节点类型推断
    #[serde(default)]
    #[schemars(extend("enum" = ["hit", "fallback", "via", "members", "dialer", "next", "rules", null]))]
    pub port: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct DisconnectParams {
    /// 节点：名字或节点 ID。名字按 规则名 / 网关线路名 / mihomo 策略组名 / mihomo 节点名 / 订阅名 查找；「mihomo 分流」写 mihomo_rules，网关设置写 gateway，核心设置写 mihomo_core
    #[schemars(length(min = 1))]
    pub source: String,
    /// 去掉连到这个节点的线；留空去掉该端口的全部连线
    #[serde(default)]
    pub target: Option<String>,
    /// 端口；留空按源节点类型推断
    #[serde(default)]
    #[schemars(extend("enum" = ["hit", "fallback", "via", "members", "dialer", null]))]
    pub port: Option<String>,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct RemoveNodeParams {
    /// 节点：名字或节点 ID。名字按 规则名 / 网关线路名 / mihomo 策略组名 / mihomo 节点名 / 订阅名 查找；「mihomo 分流」写 mihomo_rules，网关设置写 gateway，核心设置写 mihomo_core
    #[schemars(length(min = 1))]
    pub node: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreStatusParams {
    /// 附带最近 5 分钟每秒的流量采样
    #[serde(default)]
    pub include_samples: bool,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreProxiesParams {
    /// 看哪部分
    #[serde(default = "default_groups")]
    #[schemars(extend("enum" = ["groups", "proxies", "providers", "rule_providers", "all"]))]
    pub kind: String,
    /// 按名字筛选
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreConnectionsParams {
    /// 按目标、线路链或规则筛选
    #[serde(default)]
    pub keyword: String,
    /// 排序：start 最新 / download 下行最多 / upload 上行最多
    #[serde(default = "default_start")]
    #[schemars(extend("enum" = ["start", "download", "upload"]))]
    pub sort: String,
    /// 最多返回多少条
    #[serde(default = "default_connections_limit")]
    #[schemars(range(min = 1, max = 500))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreRulesParams {
    /// 按类型、内容或目标筛选
    #[serde(default)]
    pub keyword: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreLogsParams {
    /// 只看这个级别（error 含 fatal），留空全部
    #[serde(default)]
    #[schemars(extend("enum" = ["", "error", "warning", "info", "debug"]))]
    pub level: String,
    /// 按内容筛选
    #[serde(default)]
    pub keyword: String,
    /// 只返回序号大于它的（增量拉取：上次结果的 lastSeq）
    #[serde(default)]
    #[schemars(range(min = 0))]
    pub after: i64,
    /// 最多返回多少行（取最新的）
    #[serde(default = "default_logs_limit")]
    #[schemars(range(min = 1, max = 2000))]
    pub limit: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreDelayParams {
    /// 节点或策略组名
    #[schemars(length(min = 1))]
    pub name: String,
    /// 测策略组内全部成员（否则只测这一个，或策略组当前选中的那个）
    #[serde(default)]
    pub group: bool,
    /// 测试地址，留空用默认 generate_204
    #[serde(default)]
    pub url: String,
    /// 超时（毫秒）
    #[serde(default = "default_delay_timeout")]
    #[schemars(range(min = 500, max = 30000))]
    pub timeout_ms: i64,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreDnsParams {
    /// 要解析的域名
    #[schemars(length(min = 1))]
    pub name: String,
    /// 记录类型
    #[serde(default = "default_qtype")]
    #[schemars(extend("enum" = ["A", "AAAA", "CNAME", "TXT", "MX", "NS"]))]
    pub qtype: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreSelectParams {
    /// 策略组名（select / url-test / fallback）
    #[schemars(length(min = 1))]
    pub group: String,
    /// 切到这个成员；留空表示取消手动固定、恢复自动选择（url-test / fallback）
    #[serde(default)]
    pub name: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreProviderParams {
    /// 订阅名或规则集名
    #[schemars(length(min = 1))]
    pub name: String,
    /// update 立即重新拉取 / healthcheck 对订阅节点做一次健康检查
    #[serde(default = "default_update")]
    #[schemars(extend("enum" = ["update", "healthcheck"]))]
    pub action: String,
    /// proxy 订阅 / rule 规则集（只能 update）
    #[serde(default = "default_proxy")]
    #[schemars(extend("enum" = ["proxy", "rule"]))]
    pub kind: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreMaintenanceParams {
    /// geo 重新下载 Geo 数据库 / flush-dns 清空 DNS 缓存
    #[schemars(extend("enum" = ["geo", "flush-dns"]))]
    pub action: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreInstallParams {
    /// 版本，如 v1.19.33；留空为最新正式版
    #[serde(default)]
    pub version: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
pub struct CoreCloseParams {
    /// 连接 ID（egress_core_connections）；留空关闭全部
    #[serde(default)]
    pub connection_id: String,
}

/// 源节点类型对应的默认输出端口。
fn inferred_port(kind: &str) -> Option<&'static str> {
    Some(match kind {
        "rule" => "hit",
        "gateway" => "fallback",
        "endpoint" => "via",
        "m_group" => "members",
        "m_proxy" | "m_provider" => "dialer",
        _ => return None,
    })
}

fn with(mut map: Map<String, Value>, pairs: &[(&str, Value)]) -> Value {
    for (key, value) in pairs {
        map.insert((*key).to_owned(), value.clone());
    }
    Value::Object(map)
}

#[tool_router(router = egress_router, vis = "pub(crate)")]
impl AegisServer {
    // ── 总览与运行态 ──

    /// 出海网关一屏总览：是否启用、配置来源（画布第几版 / 旧版控制台 / 环境变量）、草稿是否未应用、规则线路策略组节点订阅数量、
    /// 判定计数（走代理 / 直连 / 拒绝 / UDP / 选不出线路）、不健康的线路（含 UDP）、草稿里的错误与提醒数、mihomo 核心状态与速率。
    /// 排查「为什么某个境外接口调不通」先看它，再用 egress_explain 看那个域名的路由。
    #[tool(meta = kind::read())]
    async fn egress_overview(&self) -> ToolResult {
        let view = GRAPH.call().await?;
        if !view.is_object() {
            return Ok(Reply(view));
        }
        let runtime = at(&view, "runtime");
        let core = at(&view, "core");
        let compile = at(&view, "compile");
        let issues = list(at(compile, "issues"));
        let endpoints = list(at(runtime, "endpoints"));
        let unhealthy: Vec<Value> = endpoints
            .iter()
            .filter(|endpoint| is_unhealthy(endpoint))
            .map(|endpoint| {
                let name = if at(endpoint, "protocol").as_str() == Some("mihomo") {
                    at(endpoint, "remark")
                } else {
                    at(endpoint, "name")
                };
                let udp = if !truthy(at(endpoint, "udp")) {
                    Value::Null
                } else if truthy(at(endpoint, "udpHealthy")) {
                    json!("ok")
                } else {
                    json!("down")
                };
                json!({
                    "name": name,
                    "endpoint": at(endpoint, "name"),
                    "tcp": if truthy(at(endpoint, "healthy")) { "ok" } else { "down" },
                    "udp": udp,
                    "error": either(at(endpoint, "lastError"), at(endpoint, "udpLastError")),
                })
            })
            .collect();
        let counters: Map<String, Value> = ["routed", "routedUdp", "proxied", "direct", "rejected", "failed"]
            .iter()
            .map(|key| ((*key).to_owned(), at(runtime, key).clone()))
            .collect();
        let core_keys = [
            "status",
            "version",
            "binaryPresent",
            "lastError",
            "restarts",
            "proxies",
            "groups",
            "providers",
            "rules",
            "memoryInUse",
            "uploadSpeed",
            "downloadSpeed",
            "startedAt",
            "autoInstall",
        ];
        let core: Map<String, Value> = core_keys.iter().map(|key| ((*key).to_owned(), at(core, key).clone())).collect();
        Ok(Reply(json!({
            "enabled": at(runtime, "enabled"),
            "source": at(runtime, "source"),
            "appliedVersion": at(&view, "appliedVersion"),
            "appliedAt": at(&view, "appliedAt"),
            "graphActive": at(&view, "active"),
            "draftDirty": at(&view, "dirty"),
            "draftRevision": at(&view, "draftRevision"),
            "defaultAction": at(runtime, "defaultAction"),
            "summary": at(compile, "summary"),
            "counters": counters,
            "endpoints": endpoints.len(),
            "unhealthy": unhealthy,
            "draftErrors": issues_of(&issues, "error").len(),
            "draftWarnings": issues_of(&issues, "warning").len(),
            "core": core,
        })))
    }

    /// 网关运行态：每条线路的 TCP / UDP 健康、延迟、连接与失败次数、流量、UDP 会话与报文数、最近错误、所在代理链；每条规则的命中次数。
    /// 计数是本进程启动以来的（多进程部署时只是收到请求的那个进程）。
    #[tool(meta = kind::read())]
    async fn egress_runtime(&self, Parameters(p): Parameters<RuntimeParams>) -> ToolResult {
        let data = SETTINGS.call().await?;
        if !data.is_object() {
            return Ok(Reply(data));
        }
        let runtime = dict(at(&data, "runtime"));
        let mut endpoints = list(runtime.get("endpoints").unwrap_or(&Value::Null));
        if p.unhealthy_only {
            endpoints.retain(is_unhealthy);
        }
        let rules = list(runtime.get("rules").unwrap_or(&Value::Null));
        let mut out: Map<String, Value> =
            runtime.into_iter().filter(|(key, _)| key != "endpoints" && key != "rules").collect();
        out.insert("endpoints".into(), Value::Array(endpoints));
        out.insert("rules".into(), Value::Array(rules));
        Ok(Reply(Value::Object(out)))
    }

    /// 当前生效的网关配置（编译后的路由表：端点、规则、健康检查、超时，密钥打码）与运行态、可选项目录。
    /// 画布是配置的来源，改配置用画布工具；这里用来核对线上到底生效了什么。
    #[tool(meta = kind::read())]
    async fn egress_settings(&self) -> ToolResult {
        Ok(Reply(SETTINGS.call().await?))
    }

    /// 画布原样（nodes / edges，与控制台同形，密钥为占位）、来源（draft 草稿 / applied 已应用 / config 由当前配置生成）、
    /// 草稿修订号、已应用版本、草稿是否未应用、编译结果（问题、概况、规则链顺序、节点 → 网关端点 / 核心名字的映射）。
    /// 只想看结构用 egress_nodes 更省篇幅；改画布直接用 egress_add_rule / egress_upsert_* 这些按名字操作的工具。
    #[tool(meta = kind::read())]
    async fn egress_graph(&self, Parameters(p): Parameters<GraphParams>) -> ToolResult {
        let view = GRAPH.call().await?;
        let Value::Object(map) = &view else {
            return Ok(Reply(view));
        };
        let mut out: Map<String, Value> = map
            .iter()
            .filter(|(key, _)| !matches!(key.as_str(), "catalog" | "runtime" | "core"))
            .map(|(k, v)| (k.clone(), v.clone()))
            .collect();
        if p.include_catalog {
            out.insert("catalog".into(), at(&view, "catalog").clone());
        }
        if p.include_runtime {
            out.insert("runtime".into(), at(&view, "runtime").clone());
            out.insert("core".into(), at(&view, "core").clone());
        }
        Ok(Reply(Value::Object(out)))
    }

    /// 画布节点的精简清单：规则按链上顺序带匹配条件、动作与命中去向；线路带协议地址、UDP 开关与经由；策略组带类型与成员；
    /// 节点带协议与服务器；订阅带来源与更新间隔；另有草稿修订号与问题。按名字操作的编辑工具认这里的 name。
    #[tool(meta = kind::read())]
    async fn egress_nodes(&self, Parameters(p): Parameters<NodesParams>) -> ToolResult {
        let view = GRAPH.call().await?;
        if !view.is_object() {
            return Ok(Reply(view));
        }
        let draft = Draft::new(view.clone());
        let chain = draft.chain();
        let compile = at(&view, "compile");
        let bindings = dict(at(compile, "bindings"));
        let keyword = p.keyword.to_lowercase();
        let mut items: Vec<Value> = draft
            .nodes
            .iter()
            .filter(|node| {
                (p.node_type.is_empty() || node_type(node) == p.node_type)
                    && (p.keyword.is_empty() || name_of(node).to_lowercase().contains(&keyword))
            })
            .map(|node| compact_node(node, &draft, &chain, &bindings))
            .collect();
        items.sort_by_key(|item| {
            let kind = at(item, "type").as_str().unwrap_or_default();
            let rank =
                if node_label(kind).is_some() { TYPE_ORDER.iter().position(|t| *t == kind).unwrap_or(9) } else { 9 };
            let order = if truthy(at(item, "order")) { at(item, "order").as_i64().unwrap_or(0) } else { 0 };
            (rank, order)
        });
        let issues = list(at(compile, "issues"));
        Ok(Reply(json!({
            "origin": at(&view, "origin"),
            "draftRevision": at(&view, "draftRevision"),
            "dirty": at(&view, "dirty"),
            "total": items.len(),
            "items": items,
            "issues": issues,
        })))
    }

    /// 画布目录（按段取，避免一次返回过大）：节点类型与端口能连什么、网关协议与 UDP 承载方式、mihomo 各协议的字段（键、类型、选项、默认值、何时显示）、
    /// 策略组类型、分流规则类型、订阅与规则集字段、DNS 字段、平台已知的调用方标识（规则的 profiles 条件）、新节点默认值、密钥占位与保留键。
    #[tool(meta = kind::read())]
    async fn egress_catalog(&self, Parameters(p): Parameters<CatalogParams>) -> ToolResult {
        let view = GRAPH.call().await?;
        let info = at(&view, "catalog");
        let mihomo = at(info, "mihomo");
        let proxy_types: Vec<Value> = list(at(mihomo, "proxyTypes"))
            .into_iter()
            .filter(|item| p.proxy_type.is_empty() || at(item, "type").as_str() == Some(p.proxy_type.as_str()))
            .collect();
        let mut sections = Map::new();
        sections.insert("nodes".into(), json!({"nodes": at(info, "nodes"), "categories": at(info, "categories")}));
        sections.insert(
            "protocols".into(),
            json!({
                "protocols": at(info, "protocols"), "udpProtocols": at(info, "udpProtocols"), "strategies": at(info, "strategies"),
                "actions": at(info, "actions"), "shadowsocksMethods": at(info, "shadowsocksMethods"),
            }),
        );
        sections.insert("proxy_types".into(), Value::Array(proxy_types.clone()));
        sections.insert("group_types".into(), at(mihomo, "groupTypes").clone());
        sections.insert(
            "rule_types".into(),
            json!({"ruleTypes": at(mihomo, "ruleTypes"), "builtins": at(mihomo, "builtins")}),
        );
        sections.insert("provider_fields".into(), at(mihomo, "providerFields").clone());
        sections.insert("rule_provider_fields".into(), at(mihomo, "ruleProviderFields").clone());
        sections.insert("dns_fields".into(), at(mihomo, "dnsFields").clone());
        sections.insert("profiles".into(), at(info, "profiles").clone());
        sections.insert(
            "defaults".into(),
            json!({
                "defaultGateway": at(info, "defaultGateway"), "defaultCore": at(info, "defaultCore"), "secretKept": at(info, "secretKept"),
                "reservedKeys": at(mihomo, "reservedKeys"), "secretKeys": at(mihomo, "secretKeys"),
                "defaultTestUrl": at(mihomo, "defaultTestUrl"), "defaultProbeUrl": at(info, "defaultProbeUrl"),
            }),
        );
        if p.section == "all" {
            return Ok(Reply(Value::Object(sections)));
        }
        if p.section == "proxy_types" && !p.proxy_type.is_empty() && proxy_types.is_empty() {
            let known: Vec<String> = list(at(mihomo, "proxyTypes")).iter().map(|item| text(at(item, "type"))).collect();
            fail!(
                "没有 {} 这种协议的表单，可选：{}（其它协议可直接写 mihomo 原生字段）",
                p.proxy_type,
                known.join(", ")
            );
        }
        Ok(Reply(sections.get(&p.section).cloned().unwrap_or(Value::Null)))
    }

    /// 应用记录（最近 20 个版本）：版本号、时间、操作人、备注、当时的规模概况。回滚用 egress_rollback，查看某一版的画布用 egress_version。
    #[tool(meta = kind::read())]
    async fn egress_history(&self) -> ToolResult {
        let data = HISTORY.call().await?;
        let items = if data.is_object() { at(&data, "items").clone() } else { data };
        let items = if truthy(&items) { items } else { json!([]) };
        let total = match &items {
            Value::Array(list) => list.len(),
            Value::Object(map) => map.len(),
            Value::String(text) => text.chars().count(),
            _ => 0,
        };
        Ok(Reply(json!({"items": items, "total": total})))
    }

    /// 某个已应用版本的画布（密钥打码），可与当前草稿对比，或交给 egress_save_graph 存成草稿再改。
    #[tool(meta = kind::read())]
    async fn egress_version(&self, Parameters(p): Parameters<VersionParams>) -> ToolResult {
        Ok(Reply(HISTORY_VERSION.at(crate::path! {"version" => p.version}).await?))
    }

    // ── 校验、解释、自测、探测 ──

    /// 编译校验画布（与应用时同一套判据，不改任何东西）：错误与提醒、概况、编译出的网关路由表（规则顺序、每条规则去哪些线路、
    /// 未命中去向、每条线路的协议地址与经由）、可选的核心 YAML。应用前必看。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_validate(&self, Parameters(p): Parameters<ValidateParams>) -> ToolResult {
        let graph = match p.graph {
            Some(graph) => Value::Object(graph),
            None => draft().await?.graph(),
        };
        let result = GRAPH_VALIDATE.call().body(json!({"graph": graph})).await?;
        if let Value::Object(map) = &result
            && !p.include_yaml
        {
            let has_yaml = map.get("yaml").is_some_and(truthy);
            let mut out: Map<String, Value> =
                map.iter().filter(|(key, _)| *key != "yaml").map(|(k, v)| (k.clone(), v.clone())).collect();
            out.insert("hasYaml".into(), Value::Bool(has_yaml));
            return Ok(Reply(Value::Object(out)));
        }
        Ok(Reply(result))
    }

    /// 「这个目标会怎么出去」：按线上生效的路由表逐条判定，返回命中的规则与原因、动作、选中的线路与代理链、逐条匹配过程。不发请求。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_explain(&self, Parameters(p): Parameters<ExplainParams>) -> ToolResult {
        Ok(Reply(
            EXPLAIN
                .call()
                .body(body! {
                    "host" => p.host, "port" => p.port, "profile" => (!p.profile.is_empty()).then_some(&p.profile),
                    "network" => p.network, "scheme" => (!p.scheme.is_empty()).then_some(&p.scheme),
                })
                .await?,
        ))
    }

    /// 真实发一次出站请求（与业务同一条代码路径）：TCP 返回状态码、延迟、截断的响应体；UDP 返回往返延迟与解析结果。
    /// 附带走了哪条规则、哪条线路、代理链。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_test(&self, Parameters(p): Parameters<TestParams>) -> ToolResult {
        Ok(Reply(
            TEST.call()
                .body(body! {
                    "url" => (!p.url.is_empty()).then_some(&p.url), "network" => p.network,
                    "endpoint" => (!p.endpoint.is_empty()).then_some(&p.endpoint),
                    "profile" => (!p.profile.is_empty()).then_some(&p.profile),
                    "name" => (!p.name.is_empty()).then_some(&p.name), "timeoutMs" => p.timeout_ms,
                })
                .await?,
        ))
    }

    /// 立即探测全部线路并写回健康状态：TCP 经线路请求探测地址，能承载 UDP 的线路另经它发一次 DNS 查询。返回每条线路两项结果与延迟。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_probe(&self) -> ToolResult {
        let data = PROBE.call().await?;
        let results = if data.is_object() { at(&data, "results").clone() } else { data };
        let results = list(&results);
        let count = |key: &str| results.iter().filter(|item| truthy(at(item, key))).count();
        Ok(Reply(json!({
            "items": results,
            "total": results.len(),
            "tcpOk": count("ok"),
            "udpChecked": count("udpChecked"),
            "udpOk": count("udpOk"),
        })))
    }

    // ── 画布：整体保存、导入导出、应用、版本 ──

    /// 整体替换草稿画布（不影响线上）。小改动优先用按名字操作的工具；这个用于从 egress_version 取回旧版再存为草稿、或批量生成画布。
    #[tool(meta = kind::write())]
    async fn egress_save_graph(&self, Parameters(p): Parameters<SaveGraphParams>) -> ToolResult {
        let mut draft = draft().await?;
        let graph = Value::Object(p.graph);
        draft.nodes = list(at(&graph, "nodes"));
        draft.edges = list(at(&graph, "edges"));
        draft.viewport = at(&graph, "viewport").clone();
        Ok(Reply(Value::Object(draft.save(p.revision, vec!["整张画布".into()]).await?)))
    }

    /// 丢弃草稿的全部改动，回到已应用的版本（线上不变）。
    #[tool(meta = kind::write())]
    async fn egress_discard_draft(&self) -> ToolResult {
        let view = GRAPH_DISCARD.call().await?;
        Ok(Reply(Value::Object(saved_summary(&view, vec!["丢弃草稿".into()]))))
    }

    /// 导入 mihomo / Clash 配置或分享链接到画布（入站、控制器、TUN 等托管键自动剔除，按进程匹配的规则去掉）。
    /// 默认保存为草稿（线上不变），返回新增了多少节点、策略组、订阅、分流规则与说明。
    #[tool(meta = kind::write())]
    async fn egress_import_config(&self, Parameters(p): Parameters<ImportConfigParams>) -> ToolResult {
        if p.content.trim().is_empty() == p.url.trim().is_empty() {
            fail!("content 与 url 需要且只能给一个");
        }
        let mut draft = draft().await?;
        let result = GRAPH_IMPORT
            .call()
            .body(body! {
                "graph" => draft.graph(),
                "content" => (!p.content.is_empty()).then_some(&p.content),
                "url" => (!p.url.is_empty()).then_some(&p.url),
                "options" => json!({"mode": p.mode, "routeFallback": p.route_fallback}),
            })
            .await?;
        if !result.is_object() {
            fail!("导入失败");
        }
        let mut out = Map::new();
        out.insert("format".into(), at(&result, "format").clone());
        out.insert("added".into(), at(&result, "added").clone());
        out.insert("notes".into(), Value::Array(list(at(&result, "notes"))));
        if !p.save {
            let issues = list(at(at(&result, "compile"), "issues"));
            return Ok(Reply(with(
                out,
                &[("saved", Value::Bool(false)), ("errors", Value::Array(issues_of(&issues, "error")))],
            )));
        }
        let imported = at(&result, "graph");
        draft.nodes = list(at(imported, "nodes"));
        draft.edges = list(at(imported, "edges"));
        out.extend(draft.save(None, vec!["导入".into()]).await?);
        Ok(Reply(Value::Object(out)))
    }

    /// 把当前草稿编译出的 mihomo 配置导出成 YAML（入站与控制器是示意值，运行时由网关注入）。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_export_yaml(&self, Parameters(p): Parameters<ExportYamlParams>) -> ToolResult {
        let draft = draft().await?;
        Ok(Reply(GRAPH_EXPORT.call().body(json!({"graph": draft.graph(), "includeSecrets": p.include_secrets})).await?))
    }

    /// 把当前草稿应用到线上：编译 → mihomo 核心校验并热重载（缺核心会先自动下载）→ 网关热替换路由表 → 记一个新版本。
    /// 平台所有出站立即按新路由走；任何一步失败都停在旧配置上。应用前先 egress_validate 看错误、必要时 egress_explain 核对关键域名，
    /// 并向用户复述影响后再调用。可用 egress_rollback 回到之前的版本。
    #[tool(meta = kind::destructive())]
    async fn egress_apply(&self, Parameters(p): Parameters<ApplyParams>) -> ToolResult {
        let draft = draft().await?;
        let issues = list(at(at(&draft.view, "compile"), "issues"));
        let errors = issues_of(&issues, "error");
        if !errors.is_empty() {
            let messages: Vec<String> =
                errors.iter().take(5).map(|issue| issue.get("message").map(text).unwrap_or_default()).collect();
            fail!("草稿有错误，不能应用：{}", messages.join("；"));
        }
        let view = GRAPH_APPLY
            .call()
            .body(body! {
                "graph" => draft.graph(), "revision" => p.revision.unwrap_or(draft.revision),
                "note" => (!p.note.is_empty()).then_some(&p.note),
            })
            .await?;
        if !view.is_object() {
            return Ok(Reply(view));
        }
        Ok(Reply(json!({
            "applied": true,
            "appliedVersion": at(&view, "appliedVersion"),
            "appliedAt": at(&view, "appliedAt"),
            "summary": at(at(&view, "compile"), "summary"),
            "core": at(at(&view, "core"), "status"),
        })))
    }

    /// 把某个历史版本重新应用到线上（记为新版本），mihomo 核心与网关路由表一起切换，当前草稿被它覆盖。
    #[tool(meta = kind::destructive())]
    async fn egress_rollback(&self, Parameters(p): Parameters<RollbackParams>) -> ToolResult {
        let view = ROLLBACK.call().body(json!({"version": p.version})).await?;
        if !view.is_object() {
            return Ok(Reply(view));
        }
        Ok(Reply(json!({
            "applied": true,
            "appliedVersion": at(&view, "appliedVersion"),
            "summary": at(at(&view, "compile"), "summary"),
        })))
    }

    /// 撤掉画布与旧版控制台的配置，网关回到 .env 的 EGRESS_* 设置，mihomo 核心停止（画布草稿保留，之后可再应用）。
    #[tool(meta = kind::destructive())]
    async fn egress_reset_to_env(&self) -> ToolResult {
        Ok(Reply(SETTINGS_RESET.call().await?))
    }

    // ── 画布：按名字编辑（只改草稿） ──

    /// 在规则链上新增一条网关路由规则并保存草稿（线上不变）。规则自上而下匹配，同一条规则内不同条件「同时满足」、同一条件多项「任一」。
    /// 例：Stripe 走香港线路 → name=stripe, domain_suffixes=[stripe.com], targets=[hk-socks]；QUIC 拒绝 → networks=[udp], ports=[443], action=reject。
    #[tool(meta = kind::write())]
    async fn egress_add_rule(&self, Parameters(p): Parameters<AddRuleParams>) -> ToolResult {
        let mut draft = draft().await?;
        if draft.find(&p.name, Some(&["rule"]))?.is_some() {
            fail!("已经有叫「{}」的规则，改它请用 egress_update_rule", p.name);
        }
        let conditions = match_of(&Value::Null, match_lists!(p), p.match_all);
        if conditions.is_empty() {
            fail!("至少要给一个匹配条件，或 match_all=true");
        }
        let targets = p.targets.clone().unwrap_or_default();
        if p.action == "proxy" && targets.is_empty() {
            fail!("action=proxy 时需要 targets（命中后去哪些线路）");
        }
        let data = body! {
            "name" => p.name, "action" => p.action, "strategy" => p.strategy, "match" => conditions, "note" => p.note,
            "enabled" => if p.enabled { None } else { Some(false) },
        };
        let slot = draft.rule_slot();
        let id = draft.add("rule", data, Some(slot));
        if !targets.is_empty() {
            draft.set_targets(&id, "hit", &targets, ROUTE_TARGETS)?;
        }
        let chain = draft.place_rule(&id, p.position, p.before.as_deref(), p.after.as_deref())?;
        let index = chain.iter().position(|item| *item == id).unwrap_or(0) + 1;
        let result = draft.save(None, vec![format!("新增规则「{}」（第 {index} 条）", p.name)]).await?;
        Ok(Reply(with(result, &[("nodeId", Value::String(id))])))
    }

    /// 修改一条规则并保存草稿：只改给了的字段，列表条件给了就整体替换（域名后缀也可用 add_ / remove_ 增减），targets 给了就整体替换去向。
    #[tool(meta = kind::write())]
    async fn egress_update_rule(&self, Parameters(p): Parameters<UpdateRuleParams>) -> ToolResult {
        let mut draft = draft().await?;
        let id = draft.require(&p.rule, Some(&["rule"]))?;
        draft.data_mut(&id);
        if let Some(rename) = p.rename.as_deref().filter(|name| !name.is_empty())
            && Some(rename) != draft.data(&id).get("name").and_then(Value::as_str)
        {
            if draft.find(rename, Some(&["rule"]))?.is_some() {
                fail!("已经有叫「{rename}」的规则");
            }
            draft.data_mut(&id).insert("name".into(), rename.into());
        }
        let base = draft.data(&id).get("match").cloned().unwrap_or(Value::Null);
        let mut conditions = match_of(&base, match_lists!(p), p.match_all);
        let adds = p.add_domain_suffixes.clone().unwrap_or_default();
        let removes = p.remove_domain_suffixes.clone().unwrap_or_default();
        if !adds.is_empty() || !removes.is_empty() {
            let mut current: Vec<Value> = list(conditions.get("domainSuffixes").unwrap_or(&Value::Null))
                .into_iter()
                .filter(|suffix| !removes.iter().any(|remove| suffix.as_str() == Some(remove.as_str())))
                .collect();
            for suffix in adds {
                let suffix = Value::String(suffix);
                if !current.contains(&suffix) {
                    current.push(suffix);
                }
            }
            if current.is_empty() {
                conditions.shift_remove("domainSuffixes");
            } else {
                conditions.insert("domainSuffixes".into(), Value::Array(current));
            }
        }
        let data = draft.data_mut(&id);
        data.insert("match".into(), Value::Object(conditions));
        if let Some(action) = p.action.as_deref().filter(|text| !text.is_empty()) {
            data.insert("action".into(), action.into());
        }
        if let Some(strategy) = p.strategy.as_deref().filter(|text| !text.is_empty()) {
            data.insert("strategy".into(), strategy.into());
        }
        if let Some(enabled) = p.enabled {
            data.insert("enabled".into(), enabled.into());
        }
        if let Some(note) = &p.note {
            data.insert("note".into(), note.clone().into());
        }
        if let Some(targets) = &p.targets {
            draft.set_targets(&id, "hit", targets, ROUTE_TARGETS)?;
        }
        if p.position.is_some() {
            draft.place_rule(&id, p.position, None, None)?;
        }
        let name = text(at(&draft.data(&id), "name"));
        Ok(Reply(Value::Object(draft.save(None, vec![format!("修改规则「{name}」")]).await?)))
    }

    /// 调整规则在规则链上的顺序（也能把没接入链的规则接进来）并保存草稿。规则自上而下匹配，越靠前优先级越高。
    #[tool(meta = kind::write())]
    async fn egress_move_rule(&self, Parameters(p): Parameters<MoveRuleParams>) -> ToolResult {
        let mut draft = draft().await?;
        let id = draft.require(&p.rule, Some(&["rule"]))?;
        let has_before = p.before.as_deref().is_some_and(|text| !text.is_empty());
        let has_after = p.after.as_deref().is_some_and(|text| !text.is_empty());
        if p.position.is_none() && !has_before && !has_after {
            fail!("需要 position / before / after 之一");
        }
        let chain = draft.place_rule(&id, p.position, p.before.as_deref(), p.after.as_deref())?;
        let names: Vec<String> = chain.iter().map(|item| draft.name_by_id(item)).collect();
        Ok(Reply(Value::Object(draft.save(None, vec![format!("规则顺序：{}", names.join(" → "))]).await?)))
    }

    /// 修改「网关设置」节点并保存草稿：总开关、未命中时的动作与去向、健康检查（含 UDP 探测）、超时。
    #[tool(meta = kind::write())]
    async fn egress_set_gateway(&self, Parameters(p): Parameters<SetGatewayParams>) -> ToolResult {
        let mut draft = draft().await?;
        let id = draft.gateway();
        if let Some(enabled) = p.enabled {
            draft.data_mut(&id).insert("enabled".into(), enabled.into());
        }
        let mut default_action = p.default_action.clone();
        if let Some(fallback) = &p.fallback {
            draft.set_targets(&id, "fallback", fallback, ROUTE_TARGETS)?;
            if default_action.is_none() && !fallback.is_empty() {
                default_action = Some("proxy".into());
            }
        }
        let data = draft.data_mut(&id);
        if let Some(action) = default_action.filter(|text| !text.is_empty()) {
            data.insert("defaultAction".into(), action.into());
        }
        if let Some(strategy) = p.default_strategy.filter(|text| !text.is_empty()) {
            data.insert("defaultStrategy".into(), strategy.into());
        }
        if let Some(health) = p.health.filter(|map| !map.is_empty()) {
            let mut merged = dict(data.get("health").unwrap_or(&Value::Null));
            merged.extend(health);
            data.insert("health".into(), Value::Object(merged));
        }
        let allowed = [
            "dialTimeoutMs",
            "tlsHandshakeTimeoutMs",
            "responseHeaderTimeoutMs",
            "idleConnTimeoutMs",
            "maxIdleConnsPerHost",
        ];
        for (key, value) in p.timeouts.unwrap_or_default() {
            if !allowed.contains(&key.as_str()) {
                let mut names = allowed.to_vec();
                names.sort_unstable();
                fail!("不认识的连接参数 {key}，可选：{}", names.join(", "));
            }
            data.insert(key, value);
        }
        Ok(Reply(Value::Object(draft.save(None, vec!["网关设置".into()]).await?)))
    }

    /// 新建或修改一条网关内置协议的线路并保存草稿（HTTP / HTTPS / SOCKS5 / SSH / Trojan / Shadowsocks / 直连）。
    /// 要用 VLESS、Hysteria2 等更多协议请用 egress_upsert_proxy 建 mihomo 节点。新线路要被规则的 targets 引用才会有流量。
    #[tool(meta = kind::write())]
    async fn egress_upsert_endpoint(&self, Parameters(p): Parameters<UpsertEndpointParams>) -> ToolResult {
        let mut draft = draft().await?;
        let found = draft.find(&p.name, Some(&["endpoint"]))?;
        let created = found.is_none();
        let id = match found {
            Some(id) => id,
            None => {
                if p.protocol.as_deref().is_none_or(str::is_empty) {
                    fail!("新建线路需要 protocol");
                }
                draft.add(
                    "endpoint",
                    json!({"name": p.name, "tls": {"enabled": false}, "ssh": {}, "shadowsocks": {}}),
                    None,
                )
            }
        };
        let data = draft.data_mut(&id);
        if let Value::Object(fields) = body! {
            "protocol" => p.protocol, "address" => p.address, "username" => p.username, "password" => p.password,
            "enabled" => p.enabled, "region" => p.region, "weight" => p.weight, "remark" => p.remark,
        } {
            data.extend(fields);
        }
        if let Some(udp) = p.udp {
            if udp {
                data.shift_remove("udp");
            } else {
                data.insert("udp".into(), Value::Bool(false));
            }
        }
        for (key, value) in [("tls", &p.tls), ("ssh", &p.ssh), ("shadowsocks", &p.shadowsocks)] {
            if let Some(value) = value.as_ref().filter(|map| !map.is_empty()) {
                let mut merged = dict(data.get(key).unwrap_or(&Value::Null));
                merged.extend(value.clone());
                data.insert(key.into(), Value::Object(merged));
            }
        }
        data.extend(p.extra.unwrap_or_default());
        if let Some(via) = &p.via {
            draft.unlink(&id, "via", None);
            if !via.is_empty() {
                let target = draft.require(via, Some(&["endpoint"]))?;
                draft.link(&id, "via", &target);
            }
        }
        let verb = if created { "新增" } else { "修改" };
        let result = draft.save(None, vec![format!("{verb}线路「{}」", p.name)]).await?;
        Ok(Reply(with(result, &[("nodeId", Value::String(id)), ("endpoint", Value::String(p.name))])))
    }

    /// 新建或修改一个 mihomo 节点（支持 mihomo 的全部协议）并保存草稿，可顺带加入策略组。
    #[tool(meta = kind::write())]
    async fn egress_upsert_proxy(&self, Parameters(p): Parameters<UpsertProxyParams>) -> ToolResult {
        let name = text_or_empty(p.proxy.get("name").unwrap_or(&Value::Null)).trim().to_owned();
        if name.is_empty() {
            fail!("proxy 需要 name");
        }
        let mut draft = draft().await?;
        let found = draft.find(&name, Some(&["m_proxy"]))?;
        let created = found.is_none();
        let id = match found {
            Some(id) => id,
            None => {
                if !truthy(p.proxy.get("type").unwrap_or(&Value::Null)) {
                    fail!("新建节点需要 type（如 vless、hysteria2、trojan、ss）");
                }
                draft.add("m_proxy", json!({"proxy": {}}), None)
            }
        };
        let data = draft.data_mut(&id);
        let mut current = dict(data.get("proxy").unwrap_or(&Value::Null));
        merge_or_delete(&mut current, &p.proxy);
        data.insert("proxy".into(), Value::Object(current));
        if let Some(note) = &p.note {
            data.insert("note".into(), note.clone().into());
        }
        if let Some(dialer) = &p.dialer {
            draft.unlink(&id, "dialer", None);
            if !dialer.is_empty() {
                let target = draft.require(dialer, Some(&["m_proxy", "m_group"]))?;
                draft.link(&id, "dialer", &target);
            }
        }
        for group_ref in p.groups.iter().flatten() {
            let group = draft.require(group_ref, Some(&["m_group"]))?;
            draft.link(&group, "members", &id);
            let order = draft.data_mut(&group).entry("order").or_insert_with(|| json!([]));
            if let Value::Array(order) = order
                && !order.iter().any(|item| item.as_str() == Some(id.as_str()))
            {
                order.push(Value::String(id.clone()));
            }
        }
        let verb = if created { "新增" } else { "修改" };
        let result = draft.save(None, vec![format!("{verb}节点「{name}」")]).await?;
        Ok(Reply(with(result, &[("nodeId", Value::String(id))])))
    }

    /// 新建或修改一个 mihomo 策略组并保存草稿：类型、成员（节点 / 策略组 / 订阅，按顺序）、内置出站、测速与筛选参数。
    /// 策略组要被网关规则的 targets 引用（或作为别的组的成员）才会有流量。
    #[tool(meta = kind::write())]
    async fn egress_upsert_group(&self, Parameters(p): Parameters<UpsertGroupParams>) -> ToolResult {
        let mut draft = draft().await?;
        let found = draft.find(&p.name, Some(&["m_group"]))?;
        let created = found.is_none();
        let group_type = p.group_type.clone().filter(|text| !text.is_empty());
        let id = match found {
            Some(id) => id,
            None => {
                let kind = group_type.clone().unwrap_or_else(|| "select".into());
                draft.add("m_group", json!({"group": {"name": p.name, "type": kind}}), None)
            }
        };
        let data = draft.data_mut(&id);
        let mut group = dict(data.get("group").unwrap_or(&Value::Null));
        if let Some(kind) = &group_type {
            group.insert("type".into(), kind.clone().into());
        }
        for (key, value) in p.options.iter().flatten() {
            if matches!(key.as_str(), "name" | "type" | "proxies" | "use") {
                continue;
            }
            if value.is_null() {
                group.shift_remove(key);
            } else {
                group.insert(key.clone(), value.clone());
            }
        }
        data.insert("group".into(), Value::Object(group));
        let kinds: &[&str] = &["m_proxy", "m_group", "m_provider"];
        if let Some(members) = &p.members {
            draft.set_targets(&id, "members", members, kinds)?;
        }
        let mut current = draft.out(&id, "members");
        let adds = p.add_members.clone().unwrap_or_default();
        let removes = p.remove_members.clone().unwrap_or_default();
        for reference in &adds {
            let target = draft.require(reference, Some(kinds))?;
            if target == id {
                fail!("策略组不能把自己加为成员");
            }
            draft.link(&id, "members", &target);
            if !current.contains(&target) {
                current.push(target);
            }
        }
        for reference in &removes {
            let target = draft.require(reference, Some(kinds))?;
            draft.unlink(&id, "members", Some(&target));
            current.retain(|item| *item != target);
        }
        let data = draft.data_mut(&id);
        if !adds.is_empty() || !removes.is_empty() {
            let mut order: Vec<String> = list(data.get("order").unwrap_or(&Value::Null))
                .iter()
                .map(text)
                .filter(|item| current.contains(item))
                .collect();
            let missing: Vec<String> = current.iter().filter(|item| !order.contains(item)).cloned().collect();
            order.extend(missing);
            data.insert("order".into(), to_json(&order));
        }
        if let Some(builtins) = &p.builtins {
            data.insert("builtins".into(), to_json(builtins));
        }
        if let Some(first) = p.builtins_first {
            data.insert("builtinsFirst".into(), first.into());
        }
        if let Some(note) = &p.note {
            data.insert("note".into(), note.clone().into());
        }
        let verb = if created { "新增" } else { "修改" };
        let result = draft.save(None, vec![format!("{verb}策略组「{}」", p.name)]).await?;
        Ok(Reply(with(result, &[("nodeId", Value::String(id))])))
    }

    /// 新建或修改一个 mihomo 订阅（proxy-provider，核心定时拉取，支持筛选、改名与健康检查）并保存草稿，
    /// 可顺带加入已有策略组、或新建一个自动测速组。机场订阅推荐用它而不是一次性导入。
    #[tool(meta = kind::write())]
    async fn egress_upsert_provider(&self, Parameters(p): Parameters<UpsertProviderParams>) -> ToolResult {
        let mut draft = draft().await?;
        let found = draft.find(&p.name, Some(&["m_provider"]))?;
        let created = found.is_none();
        let source = p.source.clone().filter(|text| !text.is_empty());
        let id = match found {
            Some(id) => id,
            None => {
                let kind = source.clone().unwrap_or_else(|| "http".into());
                let id = draft.add(
                    "m_provider",
                    json!({"name": p.name, "provider": {
                        "type": kind, "interval": 3600,
                        "health-check": {"enable": true, "url": "https://www.gstatic.com/generate_204", "interval": 600, "lazy": true},
                    }}),
                    None,
                );
                if p.url.as_deref().is_none_or(str::is_empty) && kind == "http" {
                    fail!("新建 http 订阅需要 url");
                }
                id
            }
        };
        let data = draft.data_mut(&id);
        let mut provider = dict(data.get("provider").unwrap_or(&Value::Null));
        if let Value::Object(fields) = body! {
            "url" => p.url, "type" => p.source, "interval" => p.interval, "filter" => p.filter, "exclude-filter" => p.exclude_filter,
        } {
            provider.extend(fields);
        }
        for (key, value) in [("health-check", &p.health_check), ("override", &p.override_fields)] {
            if let Some(value) = value.as_ref().filter(|map| !map.is_empty()) {
                let mut merged = dict(provider.get(key).unwrap_or(&Value::Null));
                merged.extend(value.clone());
                provider.insert(key.into(), Value::Object(merged));
            }
        }
        merge_or_delete(&mut provider, &p.options.clone().unwrap_or_default());
        data.insert("provider".into(), Value::Object(provider));
        if let Some(dialer) = &p.dialer {
            draft.unlink(&id, "dialer", None);
            if !dialer.is_empty() {
                let target = draft.require(dialer, Some(&["m_proxy", "m_group"]))?;
                draft.link(&id, "dialer", &target);
            }
        }
        let verb = if created { "新增" } else { "修改" };
        let mut changed = vec![format!("{verb}订阅「{}」", p.name)];
        for group_ref in p.groups.iter().flatten() {
            let group = draft.require(group_ref, Some(&["m_group"]))?;
            draft.link(&group, "members", &id);
            let order = draft.data_mut(&group).entry("order").or_insert_with(|| json!([]));
            if let Value::Array(order) = order {
                order.push(Value::String(id.clone()));
            }
        }
        if let Some(auto_group) = p.auto_group.as_deref().filter(|text| !text.is_empty()) {
            if draft.find(auto_group, Some(&["m_group", "m_proxy"]))?.is_some() {
                fail!("已经有叫「{auto_group}」的策略组或节点");
            }
            let group = draft.add(
                "m_group",
                json!({"group": {"name": auto_group, "type": "url-test", "url": "https://www.gstatic.com/generate_204",
                                 "interval": 300, "tolerance": 50, "lazy": true}, "order": [id]}),
                None,
            );
            draft.link(&group, "members", &id);
            changed.push(format!("新增自动测速组「{auto_group}」"));
        }
        let result = draft.save(None, changed).await?;
        Ok(Reply(with(result, &[("nodeId", Value::String(id))])))
    }

    /// 修改「mihomo 分流」表并保存草稿（没有就新建）：整表替换或插入规则、增删规则集。只有网关规则连到 mihomo_rules 的流量按这张表走。
    #[tool(meta = kind::write())]
    async fn egress_set_mihomo_rules(&self, Parameters(p): Parameters<SetMihomoRulesParams>) -> ToolResult {
        let mut draft = draft().await?;
        let id = draft.singleton("m_rules", json!({"rules": [], "ruleProviders": {}}));
        let data = draft.data_mut(&id);
        let mut current = list(data.get("rules").unwrap_or(&Value::Null));
        let mut parsed = Vec::new();
        for line in p.rules.iter().flatten() {
            let trimmed = line.trim();
            if trimmed.is_empty() || trimmed.starts_with('#') {
                continue;
            }
            parsed.push(parse_rule(line)?);
        }
        if p.mode == "replace" && p.rules.is_some() {
            current = parsed;
        } else if p.mode == "prepend" {
            parsed.extend(current);
            current = parsed;
        } else {
            let match_at =
                current.iter().position(|rule| at(rule, "type").as_str() == Some("MATCH")).unwrap_or(current.len());
            let (incoming_match, normal): (Vec<Value>, Vec<Value>) =
                parsed.into_iter().partition(|rule| at(rule, "type").as_str() == Some("MATCH"));
            let tail = if incoming_match.is_empty() { current[match_at..].to_vec() } else { incoming_match };
            let mut next = current[..match_at].to_vec();
            next.extend(normal);
            next.extend(tail);
            current = next;
        }
        let rule_count = current.len();
        data.insert("rules".into(), Value::Array(current));
        let mut providers = dict(data.get("ruleProviders").unwrap_or(&Value::Null));
        for (key, value) in p.rule_providers.iter().flatten() {
            if value.is_null() {
                providers.shift_remove(key);
            } else {
                let mut merged = dict(providers.get(key).unwrap_or(&Value::Null));
                merged.extend(dict(value));
                providers.insert(key.clone(), Value::Object(merged));
            }
        }
        let provider_count = providers.len();
        data.insert("ruleProviders".into(), Value::Object(providers));
        Ok(Reply(Value::Object(
            draft.save(None, vec![format!("mihomo 分流：{rule_count} 条规则、{provider_count} 个规则集")]).await?,
        )))
    }

    /// 修改「mihomo 核心」节点并保存草稿（没有就新建）：运行模式、日志级别、Geo 数据库、DNS 与其它顶层键。
    #[tool(meta = kind::write())]
    async fn egress_set_core(&self, Parameters(p): Parameters<SetCoreParams>) -> ToolResult {
        let mut draft = draft().await?;
        let defaults = at(at(&draft.view, "catalog"), "defaultCore");
        let defaults = if truthy(defaults) {
            defaults.clone()
        } else {
            json!({"settings": {"mode": "rule", "logLevel": "info"}, "dnsEnabled": false})
        };
        let id = draft.singleton("m_core", defaults);
        let data = draft.data_mut(&id);
        if let Some(settings) = p.settings.filter(|map| !map.is_empty()) {
            let mut merged = dict(data.get("settings").unwrap_or(&Value::Null));
            merged.extend(settings);
            data.insert("settings".into(), Value::Object(merged));
        }
        if let Some(enabled) = p.dns_enabled {
            data.insert("dnsEnabled".into(), enabled.into());
        }
        for (key, value) in [("dns", &p.dns), ("extra", &p.extra)] {
            if let Some(value) = value.as_ref().filter(|map| !map.is_empty()) {
                let mut merged = dict(data.get(key).unwrap_or(&Value::Null));
                merge_or_delete(&mut merged, value);
                data.insert(key.into(), Value::Object(merged));
            }
        }
        if p.dns_enabled == Some(true) && !truthy(data.get("dns").unwrap_or(&Value::Null)) {
            data.insert("dns".into(), json!({"enable": true}));
        }
        Ok(Reply(Value::Object(draft.save(None, vec!["mihomo 核心设置".into()]).await?)))
    }

    /// 在两个节点之间加一条连线并保存草稿（规则命中去向、网关未命中去向、线路经由、策略组成员、前置代理）。
    /// 规则链顺序请用 egress_move_rule。单线端口（经由、前置代理）会替换原来的那条。
    #[tool(meta = kind::write())]
    async fn egress_connect(&self, Parameters(p): Parameters<ConnectParams>) -> ToolResult {
        let mut draft = draft().await?;
        let src = draft.require(&p.source, None)?;
        let dst = draft.require(&p.target, None)?;
        let src_type = draft.type_of(&src);
        let port = match p.port.as_deref().filter(|text| !text.is_empty()).or_else(|| inferred_port(&src_type)) {
            Some(port) => port.to_owned(),
            None => fail!("{}没有输出端口", label_or(&src_type)),
        };
        if port == "rules" || port == "next" {
            fail!("规则链请用 egress_move_rule 调整");
        }
        if port == "via" || port == "dialer" {
            draft.unlink(&src, &port, None);
        }
        draft.link(&src, &port, &dst);
        let data = draft.data_mut(&src);
        if matches!(port.as_str(), "hit" | "fallback" | "members")
            && let Value::Array(order) = data.entry("order").or_insert_with(|| json!([]))
            && !order.iter().any(|item| item.as_str() == Some(dst.as_str()))
        {
            order.push(Value::String(dst.clone()));
        }
        if port == "fallback"
            && either(data.get("defaultAction").unwrap_or(&Value::Null), &json!("direct")).as_str() != Some("proxy")
        {
            data.insert("defaultAction".into(), "proxy".into());
        }
        if port == "hit" && matches!(data.get("action").and_then(Value::as_str), Some("direct" | "reject")) {
            data.insert("action".into(), "proxy".into());
        }
        let changed = format!("连线 {} -[{port}]-> {}", draft.name_by_id(&src), draft.name_by_id(&dst));
        Ok(Reply(Value::Object(draft.save(None, vec![changed]).await?)))
    }

    /// 去掉连线并保存草稿。
    #[tool(meta = kind::write())]
    async fn egress_disconnect(&self, Parameters(p): Parameters<DisconnectParams>) -> ToolResult {
        let mut draft = draft().await?;
        let src = draft.require(&p.source, None)?;
        let src_type = draft.type_of(&src);
        let port = match p.port.as_deref().filter(|text| !text.is_empty()).or_else(|| inferred_port(&src_type)) {
            Some(port) => port.to_owned(),
            None => fail!("{}没有输出端口", label_or(&src_type)),
        };
        let target = match p.target.as_deref().filter(|text| !text.is_empty()) {
            Some(target) => Some(draft.require(target, None)?),
            None => None,
        };
        let before = draft.edges.len();
        draft.unlink(&src, &port, target.as_deref());
        if draft.edges.len() == before {
            fail!("没有这样的连线");
        }
        if let Some(target) = &target
            && let Some(Value::Array(order)) = draft.data_mut(&src).get_mut("order")
        {
            order.retain(|item| item.as_str() != Some(target.as_str()));
        }
        let changed = format!("去掉 {} 的 {port} 连线", draft.name_by_id(&src));
        Ok(Reply(Value::Object(draft.save(None, vec![changed]).await?)))
    }

    /// 从草稿画布删除一个节点及其连线（规则会从规则链摘出、前后自动接上）。只改草稿，应用前线上不变。
    #[tool(meta = kind::write())]
    async fn egress_remove_node(&self, Parameters(p): Parameters<RemoveNodeParams>) -> ToolResult {
        let mut draft = draft().await?;
        let id = draft.require(&p.node, None)?;
        let kind = draft.type_of(&id);
        if kind == "gateway" {
            fail!("网关设置不能删除（要关掉网关用 egress_set_gateway enabled=false）");
        }
        let name = draft.name_by_id(&id);
        draft.remove(&id);
        let label = node_label(&kind).unwrap_or("节点");
        Ok(Reply(Value::Object(draft.save(None, vec![format!("删除{label}「{name}」")]).await?)))
    }

    // ── mihomo 核心 ──

    /// mihomo 核心状态：运行状态、版本、PID、启动与配置载入时间、配置摘要、节点 / 策略组 / 订阅 / 规则数、重启次数与最近错误、
    /// 程序路径与是否已安装、是否自动安装、实时速率与内存，以及最近 5 分钟的平均 / 峰值速率。
    #[tool(meta = kind::read())]
    async fn egress_core_status(&self, Parameters(p): Parameters<CoreStatusParams>) -> ToolResult {
        let data = CORE_STATUS.call().await?;
        let Value::Object(map) = &data else {
            return Ok(Reply(data));
        };
        let samples = list(at(&data, "traffic"));
        let mut out: Map<String, Value> =
            map.iter().filter(|(key, _)| *key != "traffic").map(|(k, v)| (k.clone(), v.clone())).collect();
        out.insert("traffic".into(), speed(&samples));
        if p.include_samples {
            out.insert("samples".into(), Value::Array(samples));
        }
        Ok(Reply(Value::Object(out)))
    }

    /// 核心里的运行态：策略组（类型、当前选中、是否手动固定、成员与各自最近延迟）、节点（类型、是否存活、最近延迟、来自哪个订阅）、
    /// 订阅（节点数、更新时间、流量用量与到期）、规则集（条数、更新时间）。延迟 0 表示超时或未测。
    #[tool(meta = kind::read())]
    async fn egress_core_proxies(&self, Parameters(p): Parameters<CoreProxiesParams>) -> ToolResult {
        let data = CORE_PROXIES.call().await?;
        if !data.is_object() {
            return Ok(Reply(data));
        }
        let proxies = dict(at(&data, "proxies"));
        let keyword = p.keyword.to_lowercase();
        let hit = |name: &str| keyword.is_empty() || name.to_lowercase().contains(&keyword);
        let group_types = ["Selector", "URLTest", "Fallback", "LoadBalance", "Relay"];
        let is_group = |info: &Value| at(info, "type").as_str().is_some_and(|kind| group_types.contains(&kind));
        let groups: Vec<Value> = proxies
            .iter()
            .filter(|(name, info)| is_group(info) && *name != "GLOBAL" && hit(name))
            .map(|(name, info)| {
                let members: Vec<Value> = list(at(info, "all"))
                    .iter()
                    .map(|member| {
                        let detail = member.as_str().and_then(|key| proxies.get(key)).cloned().unwrap_or(Value::Null);
                        let detail = if truthy(&detail) { detail } else { json!({}) };
                        json!({"name": member, "delay": last_delay(&detail)})
                    })
                    .collect();
                let fixed = at(info, "fixed");
                json!({
                    "name": name, "type": at(info, "type"), "now": at(info, "now"),
                    "fixed": if truthy(fixed) { fixed.clone() } else { Value::Null },
                    "members": members,
                })
            })
            .collect();
        let nodes: Vec<Value> = proxies
            .iter()
            .filter(|(name, info)| !is_group(info) && hit(name))
            .map(|(name, info)| {
                json!({
                    "name": name, "type": at(info, "type"), "alive": at(info, "alive"), "delay": last_delay(info),
                    "udp": at(info, "udp"), "provider": at(info, "provider-name"),
                })
            })
            .collect();
        let name_hit = |item: &Value| {
            let name = item.get("name").map(text).unwrap_or_default();
            hit(&name)
        };
        let providers: Vec<Value> = dict(at(&data, "providers"))
            .values()
            .filter(|item| at(item, "vehicleType").as_str() != Some("Compatible") && name_hit(item))
            .map(|item| {
                let mut out: Map<String, Value> = dict(item).into_iter().filter(|(key, _)| key != "proxies").collect();
                out.insert("proxies".into(), json!(list(at(item, "proxies")).len()));
                Value::Object(out)
            })
            .collect();
        let rule_providers: Vec<Value> =
            dict(at(&data, "ruleProviders")).values().filter(|item| name_hit(item)).cloned().collect();
        let mut parts = Map::new();
        parts.insert("groups".into(), Value::Array(groups));
        parts.insert("proxies".into(), Value::Array(nodes));
        parts.insert("providers".into(), Value::Array(providers));
        parts.insert("rule_providers".into(), Value::Array(rule_providers));
        if p.kind == "all" {
            return Ok(Reply(Value::Object(parts)));
        }
        let items = parts.get(&p.kind).cloned().unwrap_or_else(|| json!([]));
        let total = items.as_array().map(Vec::len).unwrap_or(0);
        Ok(Reply(json!({"items": items, "total": total})))
    }

    /// 经 mihomo 的在途连接：目标（域名或 IP:端口）、网络、经过的线路链、命中的核心规则、上下行字节、开始时间；附累计流量与内存。
    #[tool(meta = kind::read())]
    async fn egress_core_connections(&self, Parameters(p): Parameters<CoreConnectionsParams>) -> ToolResult {
        let data = CORE_CONNECTIONS.call().await?;
        if !data.is_object() {
            return Ok(Reply(data));
        }
        let keyword = p.keyword.to_lowercase();
        let mut items: Vec<Value> = Vec::new();
        for connection in list(at(&data, "connections")) {
            let meta = at(&connection, "metadata");
            let host = [at(meta, "host"), at(meta, "sniffHost"), at(meta, "destinationIP")]
                .into_iter()
                .find(|value| truthy(value))
                .map(text)
                .unwrap_or_default();
            let target = format!("{host}:{}", text_or_empty(at(meta, "destinationPort")));
            let mut chains = list(at(&connection, "chains"));
            chains.reverse();
            let rule =
                format!("{} {}", text_or_empty(at(&connection, "rule")), text_or_empty(at(&connection, "rulePayload")))
                    .trim()
                    .to_owned();
            let chain_text: Vec<String> = chains.iter().map(text).collect();
            if !p.keyword.is_empty()
                && !format!("{target} {} {rule}", chain_text.join(" ")).to_lowercase().contains(&keyword)
            {
                continue;
            }
            items.push(json!({
                "id": at(&connection, "id"), "target": target, "network": at(meta, "network"), "chains": chains, "rule": rule,
                "upload": at(&connection, "upload"), "download": at(&connection, "download"), "start": at(&connection, "start"),
            }));
        }
        let sort = p.sort.as_str();
        items.sort_by(|a, b| {
            if sort == "start" {
                text_or_empty(at(b, "start")).cmp(&text_or_empty(at(a, "start")))
            } else {
                number_key(at(b, sort)).partial_cmp(&number_key(at(a, sort))).unwrap_or(Ordering::Equal)
            }
        });
        let total = items.len();
        items.truncate(p.limit as usize);
        Ok(Reply(json!({
            "total": total,
            "items": items,
            "uploadTotal": at(&data, "uploadTotal"),
            "downloadTotal": at(&data, "downloadTotal"),
            "memory": at(&data, "memory"),
        })))
    }

    /// 核心当前生效的分流规则（序号、类型、内容、目标、规则集条数、命中次数）。只有「交给 mihomo 分流」的流量按它们走。
    #[tool(meta = kind::read())]
    async fn egress_core_rules(&self, Parameters(p): Parameters<CoreRulesParams>) -> ToolResult {
        let data = CORE_RULES.call().await?;
        let items = if data.is_object() { at(&data, "items").clone() } else { data };
        let keyword = p.keyword.to_lowercase();
        let items: Vec<Value> = list(&items)
            .into_iter()
            .filter(|rule| {
                p.keyword.is_empty()
                    || format!("{} {} {}", text(at(rule, "type")), text(at(rule, "payload")), text(at(rule, "proxy")))
                        .to_lowercase()
                        .contains(&keyword)
            })
            .collect();
        Ok(Reply(json!({"total": items.len(), "items": items})))
    }

    /// 核心日志（最近 2000 行）：核心自己的输出，以及网关托管核心时记下的事件（source=aegis：启动、热重载、安装、自动拉起、端口冲突）。
    #[tool(meta = kind::read())]
    async fn egress_core_logs(&self, Parameters(p): Parameters<CoreLogsParams>) -> ToolResult {
        let after = (p.after != 0).then_some(p.after);
        let data = CORE_LOGS.call().query(q! {"after" => after, "limit" => 2000}).await?;
        let items = if data.is_object() { at(&data, "items").clone() } else { data };
        let keyword = p.keyword.to_lowercase();
        let filtered: Vec<Value> = list(&items)
            .into_iter()
            .filter(|line| {
                let level = at(line, "level").as_str();
                (p.level.is_empty()
                    || level == Some(p.level.as_str())
                    || (p.level == "error" && level == Some("fatal")))
                    && (p.keyword.is_empty()
                        || line.get("message").map(text).unwrap_or_default().to_lowercase().contains(&keyword))
            })
            .collect();
        let skip = filtered.len().saturating_sub(p.limit as usize);
        let items: Vec<Value> = filtered.into_iter().skip(skip).collect();
        let last_seq = items.last().map(|line| at(line, "seq").clone()).unwrap_or(json!(p.after));
        Ok(Reply(json!({"items": items, "total": items.len(), "lastSeq": last_seq})))
    }

    /// 经核心测延迟（毫秒，0 为超时）。结果会写进核心的延迟历史，url-test / fallback 组据此选路。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_core_delay(&self, Parameters(p): Parameters<CoreDelayParams>) -> ToolResult {
        let data = CORE_DELAY
            .call()
            .body(body! {
                "name" => p.name, "group" => p.group, "url" => (!p.url.is_empty()).then_some(&p.url), "timeoutMs" => p.timeout_ms,
            })
            .await?;
        let delays = if data.is_object() { at(&data, "delays").clone() } else { data };
        let mut ranked: Vec<(String, Value)> = dict(&delays).into_iter().collect();
        ranked.sort_by(|(_, a), (_, b)| {
            let (a_zero, b_zero) = (!truthy(a), !truthy(b));
            a_zero.cmp(&b_zero).then(number_key(a).partial_cmp(&number_key(b)).unwrap_or(Ordering::Equal))
        });
        let available = ranked.iter().filter(|(_, delay)| truthy(delay)).count();
        let items: Vec<Value> = ranked.iter().map(|(name, delay)| json!({"name": name, "delay": delay})).collect();
        Ok(Reply(json!({"delays": items, "available": available, "total": ranked.len()})))
    }

    /// 经 mihomo 的 DNS 模块解析（核心 DNS 关闭时走系统解析），用来排查节点域名解析或 DNS 污染。
    #[tool(meta = kind::write_idempotent())]
    async fn egress_core_dns(&self, Parameters(p): Parameters<CoreDnsParams>) -> ToolResult {
        Ok(Reply(CORE_DNS.call().body(json!({"name": p.name, "type": p.qtype})).await?))
    }

    /// 切换策略组当前使用的节点，立即生效、不需要应用画布（核心会记住选择，重启后保留）。
    #[tool(meta = kind::write())]
    async fn egress_core_select(&self, Parameters(p): Parameters<CoreSelectParams>) -> ToolResult {
        CORE_SELECT.call().body(json!({"group": p.group, "name": p.name})).await?;
        let now = if p.name.is_empty() { "（恢复自动选择）".to_owned() } else { p.name };
        Ok(Reply(json!({"ok": true, "group": p.group, "now": now})))
    }

    /// 立即更新订阅或规则集，或对订阅里的节点做一次健康检查。
    #[tool(meta = kind::write())]
    async fn egress_core_provider(&self, Parameters(p): Parameters<CoreProviderParams>) -> ToolResult {
        if p.kind == "rule" && p.action != "update" {
            fail!("规则集只能 update");
        }
        CORE_PROVIDERS.call().body(json!({"kind": p.kind, "name": p.name, "action": p.action})).await?;
        Ok(Reply(json!({"ok": true})))
    }

    /// 核心维护：重新下载 GeoIP / GeoSite 数据库，或清空 DNS 缓存。
    #[tool(meta = kind::write())]
    async fn egress_core_maintenance(&self, Parameters(p): Parameters<CoreMaintenanceParams>) -> ToolResult {
        CORE_MAINTENANCE.call().body(json!({"action": p.action})).await?;
        Ok(Reply(json!({"ok": true})))
    }

    /// 安装或升级 mihomo 核心：从 GitHub 发布页下载本机平台的包（镜像优先）并校验 sha256，装好后已有配置会自动重启核心。
    /// 升级会让核心重启一次，在途连接中断。
    #[tool(meta = kind::write())]
    async fn egress_core_install(&self, Parameters(p): Parameters<CoreInstallParams>) -> ToolResult {
        Ok(Reply(CORE_INSTALL.call().body(json!({"version": p.version})).await?))
    }

    /// 重启 mihomo 核心（配置不变；核心没在跑时按已应用的画布拉起）。经核心的在途连接会中断。
    #[tool(meta = kind::destructive())]
    async fn egress_core_restart(&self) -> ToolResult {
        CORE_RESTART.call().await?;
        Ok(Reply(json!({"ok": true})))
    }

    /// 停止 mihomo 核心，直到下一次应用或重启。期间所有 mihomo 线路不可用，规则会按健康检查切到其它线路或失败。
    #[tool(meta = kind::destructive())]
    async fn egress_core_stop(&self) -> ToolResult {
        CORE_STOP.call().await?;
        Ok(Reply(json!({"ok": true})))
    }

    /// 关闭经 mihomo 的一条或全部在途连接，调用方会收到连接错误并按各自策略重试。
    #[tool(meta = kind::destructive())]
    async fn egress_core_close_connections(&self, Parameters(p): Parameters<CoreCloseParams>) -> ToolResult {
        CORE_CLOSE.call().body(json!({"id": p.connection_id})).await?;
        let closed = if p.connection_id.is_empty() { "全部".to_owned() } else { p.connection_id };
        Ok(Reply(json!({"ok": true, "closed": closed})))
    }
}
