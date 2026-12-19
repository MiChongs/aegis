//! 全体工具的约定检查：类别与注解、说明、参数命名、接口声明对得上后端路由表、只读工具只调读接口。

mod common;

use std::collections::{BTreeMap, HashMap, HashSet};
use std::path::{Path, PathBuf};

use aegis_mcp::ServerOptions;
use aegis_mcp::route::Route;
use aegis_mcp::toolkit::Kind;
use common::Harness;
use serde_json::{Value, json};
use syn::visit::Visit;

/// Aegis 仓库根目录：`AEGIS_REPO_ROOT` 优先，其次 crate 的上一级目录。
fn repo_root() -> PathBuf {
    std::env::var_os("AEGIS_REPO_ROOT")
        .map(PathBuf::from)
        .unwrap_or_else(|| Path::new(env!("CARGO_MANIFEST_DIR")).parent().expect("仓库根目录").to_path_buf())
}

fn has_cjk(text: &str) -> bool {
    text.chars().any(|c| ('\u{4e00}'..='\u{9fff}').contains(&c))
}

fn snake_case(name: &str) -> bool {
    let mut chars = name.chars();
    chars.next().is_some_and(|c| c.is_ascii_lowercase())
        && chars.all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_')
}

#[tokio::test]
async fn every_tool_follows_conventions() {
    let h = Harness::new().await;
    let tools = h.list_tools().await;
    assert!(tools.len() > 4, "工具太少：{}", tools.len());
    let mut names = HashSet::new();
    let mut problems = Vec::new();
    for tool in &tools {
        let name = tool.name.to_string();
        if !names.insert(name.clone()) {
            problems.push(format!("{name}：工具名重复"));
        }
        if !snake_case(&name) {
            problems.push(format!("{name}：工具名只能是小写字母、数字与下划线"));
        }
        let description = tool.description.as_deref().unwrap_or_default().trim();
        if description.is_empty() || !has_cjk(description.lines().next().unwrap_or_default()) {
            problems.push(format!("{name}：缺少中文说明"));
        }
        let Some(kind) = Kind::of(tool) else {
            problems.push(format!("{name}：没有标明读写类别"));
            continue;
        };
        let annotations = tool.annotations.as_ref().expect("组装时统一生成注解");
        if annotations.read_only_hint != Some(kind.is_read()) {
            problems.push(format!("{name}：read_only_hint 与类别 {} 不一致", kind.as_str()));
        }
        if kind == Kind::Destructive && annotations.destructive_hint != Some(true) {
            problems.push(format!("{name}：destructive 工具的 destructive_hint 必须为 true"));
        }
        let properties = tool.input_schema.get("properties").and_then(Value::as_object).cloned().unwrap_or_default();
        for (param, schema) in &properties {
            if !snake_case(param) {
                problems.push(format!("{name}.{param}：参数名用 snake_case"));
            }
            if schema.get("description").and_then(Value::as_str).is_none_or(|d| !has_cjk(d)) {
                problems.push(format!("{name}.{param}：参数缺少中文说明"));
            }
        }
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn every_module_has_a_chinese_summary() {
    let mut seen = HashMap::new();
    for module in aegis_mcp::modules::MODULES {
        assert!(has_cjk(module.summary), "模块 {} 缺少中文说明", module.name);
        if let Some(other) = seen.insert(module.namespace, module.name) {
            panic!("模块 {} 与 {other} 的命名空间重复：{:?}", module.name, module.namespace);
        }
    }
}

#[tokio::test]
async fn tool_names_carry_their_module_prefix() {
    let h = Harness::new().await;
    let mut problems = Vec::new();
    for (name, entry) in h.server.tool_entries() {
        let module = aegis_mcp::modules::MODULES.iter().find(|m| m.name == entry.module);
        let Some(module) = module else { continue };
        if !module.namespace.is_empty() && !name.starts_with(&format!("{}_", module.namespace)) {
            problems.push(format!("{name}：应以 {}_ 开头", module.namespace));
        }
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[test]
fn every_declared_route_exists_in_backend() {
    let golden = repo_root().join("internal/transport/http/testdata/routes.golden");
    let Ok(text) = std::fs::read_to_string(&golden) else {
        eprintln!("不在 Aegis 仓库里，跳过：找不到 {}", golden.display());
        return;
    };
    let mut registered = HashSet::new();
    // 通配路由（如风控平台的 /api/admin/system/risk/*path 整段转发到 risk-admin）：前缀对上即可
    let mut wildcards = Vec::new();
    for line in text.lines() {
        let parts: Vec<&str> = line.split('\t').collect();
        if parts.len() >= 2 {
            registered.insert((parts[0].to_owned(), parts[1].to_owned()));
            if let Some((prefix, _)) = parts[1].split_once("/*") {
                wildcards.push((parts[0].to_owned(), format!("{prefix}/")));
            }
        }
    }
    let mut missing: Vec<String> = Route::all()
        .filter(|route| {
            !registered.contains(&(route.method.to_owned(), route.template.to_owned()))
                && !wildcards.iter().any(|(m, p)| m == route.method && route.template.starts_with(p.as_str()))
        })
        .map(|route| format!("{} {}", route.method, route.template))
        .collect();
    missing.sort();
    missing.dedup();
    assert!(missing.is_empty(), "这些接口在后端路由表里不存在（写错路径或参数名？）：\n{}", missing.join("\n"));
}

/// 从模块源码里读出接口常量与只读工具用到的常量。
struct ModuleScan {
    routes: HashMap<String, (String, String)>,
    read_tools: Vec<(String, HashSet<String>)>,
}

struct PathCollector(HashSet<String>);

impl<'ast> Visit<'ast> for PathCollector {
    fn visit_path(&mut self, path: &'ast syn::Path) {
        if let Some(ident) = path.get_ident() {
            self.0.insert(ident.to_string());
        }
        syn::visit::visit_path(self, path);
    }

    fn visit_macro(&mut self, mac: &'ast syn::Macro) {
        // 宏参数里的常量（如 json! 里引用）按标识符收集
        for token in mac.tokens.clone() {
            collect_idents(token, &mut self.0);
        }
        syn::visit::visit_macro(self, mac);
    }
}

fn collect_idents(token: proc_macro2::TokenTree, out: &mut HashSet<String>) {
    match token {
        proc_macro2::TokenTree::Ident(ident) => {
            out.insert(ident.to_string());
        }
        proc_macro2::TokenTree::Group(group) => {
            for inner in group.stream() {
                collect_idents(inner, out);
            }
        }
        _ => {}
    }
}

fn scan_module(source: &str) -> ModuleScan {
    let file = syn::parse_file(source).expect("模块源码可以解析");
    let mut routes = HashMap::new();
    let mut read_tools = Vec::new();
    for item in &file.items {
        match item {
            syn::Item::Macro(item) if item.mac.path.is_ident("routes") => {
                let tokens: Vec<proc_macro2::TokenTree> = item.mac.tokens.clone().into_iter().collect();
                for chunk in tokens.split(|t| matches!(t, proc_macro2::TokenTree::Punct(p) if p.as_char() == ';')) {
                    if let [
                        proc_macro2::TokenTree::Ident(name),
                        _eq,
                        proc_macro2::TokenTree::Ident(method),
                        proc_macro2::TokenTree::Literal(template),
                    ] = chunk
                    {
                        let template = template.to_string().trim_matches('"').to_owned();
                        routes.insert(name.to_string(), (method.to_string(), template));
                    }
                }
            }
            syn::Item::Impl(block) => {
                for impl_item in &block.items {
                    let syn::ImplItem::Fn(function) = impl_item else { continue };
                    let is_read = function.attrs.iter().any(|attr| {
                        attr.path().is_ident("tool")
                            && quote::quote!(#attr).to_string().replace(' ', "").contains("kind::read()")
                    });
                    if !is_read {
                        continue;
                    }
                    let mut collector = PathCollector(HashSet::new());
                    collector.visit_block(&function.block);
                    read_tools.push((function.sig.ident.to_string(), collector.0));
                }
            }
            _ => {}
        }
    }
    ModuleScan { routes, read_tools }
}

#[test]
fn read_tools_only_hit_read_routes() {
    let permissions = repo_root().join("internal/authz/testdata/route_permissions.json");
    let Ok(text) = std::fs::read_to_string(&permissions) else {
        eprintln!("不在 Aegis 仓库里，跳过：找不到 {}", permissions.display());
        return;
    };
    let rows: Vec<Value> = serde_json::from_str(&text).expect("权限表");
    let read_routes: HashSet<(String, String)> = rows
        .iter()
        .filter(|row| row.get("unmapped").and_then(Value::as_bool) != Some(true))
        .filter(|row| row.get("permission").and_then(Value::as_str).is_some_and(|p| p.ends_with(":read")))
        .map(|row| {
            (row["method"].as_str().unwrap_or_default().to_owned(), row["path"].as_str().unwrap_or_default().to_owned())
        })
        .collect();
    let modules_dir = Path::new(env!("CARGO_MANIFEST_DIR")).join("src/modules");
    let mut problems = Vec::new();
    for entry in std::fs::read_dir(&modules_dir).expect("模块目录") {
        let path = entry.expect("目录项").path();
        if path.extension().and_then(|e| e.to_str()) != Some("rs") || path.file_name() == Some("mod.rs".as_ref()) {
            continue;
        }
        let scan = scan_module(&std::fs::read_to_string(&path).expect("模块源码"));
        for (tool, used) in &scan.read_tools {
            for name in used {
                let Some((method, template)) = scan.routes.get(name) else { continue };
                if method == "GET" || method == "HEAD" || read_routes.contains(&(method.clone(), template.clone())) {
                    continue;
                }
                problems.push(format!(
                    "{}::{tool}：只读工具调用了 {method} {template}（不是读权限点），应改用 kind::write_idempotent()",
                    path.file_stem().unwrap().to_string_lossy()
                ));
            }
        }
    }
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

#[tokio::test]
async fn read_only_mode_hides_write_tools() {
    let h = Harness::with_options(ServerOptions { read_only: true, ..Default::default() }).await;
    let tools = h.list_tools().await;
    assert!(!tools.is_empty());
    for tool in &tools {
        assert_eq!(Kind::of(tool), Some(Kind::Read), "{} 不是只读工具", tool.name);
    }
}

#[tokio::test]
async fn module_filters_keep_core() {
    let h = Harness::with_options(ServerOptions { include_modules: vec!["wallet".into()], ..Default::default() }).await;
    let modules: BTreeMap<&str, usize> = h.server.tool_entries().values().fold(BTreeMap::new(), |mut acc, entry| {
        *acc.entry(entry.module).or_default() += 1;
        acc
    });
    assert_eq!(modules.keys().copied().collect::<Vec<_>>(), vec!["core", "wallet"]);
}

#[tokio::test]
async fn tool_search_mode() {
    let h = Harness::with_options(ServerOptions { tool_search: true, ..Default::default() }).await;
    let names: HashSet<String> = h.list_tools().await.iter().map(|t| t.name.to_string()).collect();
    let expected: HashSet<String> =
        ["search_tools", "run_tool", "whoami", "list_endpoints", "describe_endpoint", "call_api"]
            .into_iter()
            .map(str::to_owned)
            .collect();
    assert_eq!(names, expected);
    let found = h.call("search_tools", json!({"query": "wallet adjust"})).await;
    let hits: Vec<&str> =
        found["items"].as_array().unwrap().iter().map(|item| item["name"].as_str().unwrap()).collect();
    assert_eq!(hits.first(), Some(&"wallet_adjust"), "检索结果：{hits:?}");
    h.call("run_tool", json!({"name": "wallet_stats", "arguments": {"app": "demo"}})).await;
    assert_eq!(h.last().path, "/api/admin/apps/demo/wallet/stats");
    let text = h.call_error("run_tool", json!({"name": "wallet_stats", "arguments": {}})).await;
    assert!(text.contains("参数不合法"), "{text}");
}
