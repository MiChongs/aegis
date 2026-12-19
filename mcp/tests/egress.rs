//! 出海网关模块：按名字编辑画布（规则链、命中去向、线路、策略组、订阅、分流、核心）、应用、核心运行态。

mod common;

use std::collections::{BTreeMap, BTreeSet, HashSet};

use common::Harness;
use serde_json::{Value, json};

const BASE: &str = "/api/admin/system/egress";
const KEPT: &str = "__AEGIS_SECRET_KEPT__";

fn view(nodes: Value, edges: Value, extra: Value) -> Value {
    let mut out = json!({
        "graph": {"nodes": nodes, "edges": edges}, "origin": "draft", "draftRevision": 5, "dirty": true, "appliedVersion": 2,
        "active": true, "compile": {"issues": [], "summary": {"rules": 1}, "bindings": {"ep": "hk"}, "chain": ["r1"]},
        "catalog": {"defaultGateway": {"enabled": true, "defaultAction": "direct", "health": {"enabled": true}},
                    "defaultCore": {"settings": {"mode": "rule"}, "dnsEnabled": false}},
        "runtime": {"enabled": true, "source": "graph", "routed": 10, "routedUdp": 3, "proxied": 6, "direct": 4, "rejected": 0, "failed": 0,
                    "endpoints": [
                        {"name": "hk", "enabled": true, "healthy": true, "udp": true, "udpHealthy": false, "udpLastError": "UDP 无回应"},
                        {"name": "us", "enabled": true, "healthy": true, "udp": false},
                    ], "rules": []},
        "core": {"status": "running", "version": "v1.19.33"},
    });
    if let (Value::Object(map), Value::Object(extra)) = (&mut out, extra) {
        map.extend(extra);
    }
    out
}

fn node(id: &str, kind: &str, data: Value) -> Value {
    json!({"id": id, "type": kind, "position": {"x": 0, "y": 0}, "data": data})
}

fn base_nodes() -> Vec<Value> {
    vec![
        node("gw", "gateway", json!({"enabled": true, "defaultAction": "direct", "health": {"enabled": true}})),
        node("r1", "rule", json!({"name": "stripe", "action": "proxy", "match": {"domainSuffixes": ["stripe.com"]}})),
        node(
            "ep",
            "endpoint",
            json!({"name": "hk", "protocol": "socks5h", "address": "10.0.0.1:1080", "password": KEPT}),
        ),
        node("g1", "m_group", json!({"group": {"name": "节点选择", "type": "select"}})),
        node(
            "p1",
            "m_proxy",
            json!({"proxy": {"name": "香港 01", "type": "vless", "server": "hk.example.com", "port": 443, "uuid": KEPT}}),
        ),
    ]
}

fn base_edges() -> Vec<Value> {
    vec![
        json!({"id": "gw:rules->r1", "source": "gw", "sourceHandle": "rules", "target": "r1"}),
        json!({"id": "r1:hit->ep", "source": "r1", "sourceHandle": "hit", "target": "ep"}),
        json!({"id": "g1:members->p1", "source": "g1", "sourceHandle": "members", "target": "p1"}),
    ]
}

fn setup(h: &Harness, nodes: Option<Vec<Value>>, edges: Option<Vec<Value>>) {
    let nodes = nodes.unwrap_or_else(base_nodes);
    let edges = edges.unwrap_or_else(base_edges);
    h.reply("GET", &format!("{BASE}/graph"), view(Value::Array(nodes), Value::Array(edges), json!({})));
}

/// 最近一次保存的草稿：修订号、按 ID 索引的节点、连线。
fn saved(h: &Harness) -> (Value, BTreeMap<String, Value>, Vec<Value>) {
    let body = h.find("PUT", &format!("{BASE}/graph")).body();
    let graph = &body["graph"];
    let nodes =
        graph["nodes"].as_array().unwrap().iter().map(|n| (n["id"].as_str().unwrap().to_owned(), n.clone())).collect();
    (body["revision"].clone(), nodes, graph["edges"].as_array().unwrap().clone())
}

fn chain_of(edges: &[Value]) -> Vec<String> {
    let (mut out, mut port, mut current) = (Vec::new(), "rules", "gw".to_owned());
    loop {
        let next: Vec<String> = edges
            .iter()
            .filter(|e| e["source"] == current.as_str() && e["sourceHandle"] == port)
            .map(|e| e["target"].as_str().unwrap().to_owned())
            .collect();
        let Some(first) = next.first() else { return out };
        out.push(first.clone());
        current = first.clone();
        port = "next";
    }
}

fn targets_of(edges: &[Value], source: &str, port: &str) -> Vec<String> {
    edges
        .iter()
        .filter(|e| e["source"] == source && e["sourceHandle"] == port)
        .map(|e| e["target"].as_str().unwrap().to_owned())
        .collect()
}

#[tokio::test]
async fn overview_and_nodes() {
    let h = Harness::new().await;
    setup(&h, None, None);
    let data = h.call("egress_overview", json!({})).await;
    assert_eq!(data["counters"]["routedUdp"], 3);
    assert_eq!(data["core"]["status"], "running");
    let unhealthy: Vec<&Value> = data["unhealthy"].as_array().unwrap().iter().map(|u| &u["endpoint"]).collect();
    assert_eq!(unhealthy, vec![&json!("hk")]);
    assert_eq!(data["unhealthy"][0]["udp"], "down");
    let listing = h.call("egress_nodes", json!({})).await;
    let by_name: BTreeMap<String, Value> = listing["items"]
        .as_array()
        .unwrap()
        .iter()
        .map(|item| (item["name"].as_str().unwrap().to_owned(), item.clone()))
        .collect();
    assert_eq!(by_name["stripe"]["order"], 1);
    assert_eq!(by_name["stripe"]["targets"], json!(["hk"]));
    assert_eq!(by_name["节点选择"]["members"], json!(["香港 01"]));
    assert_eq!(by_name["hk"]["endpoint"], "hk");
    let only = h.call("egress_nodes", json!({"node_type": "m_proxy"})).await;
    let names: Vec<&Value> = only["items"].as_array().unwrap().iter().map(|i| &i["name"]).collect();
    assert_eq!(names, vec![&json!("香港 01")]);
    let graph = h.call("egress_graph", json!({})).await;
    assert!(graph.get("catalog").is_none());
    assert_eq!(graph["draftRevision"], 5);
}

#[tokio::test]
async fn add_rule_inserts_into_chain() {
    let h = Harness::new().await;
    setup(&h, None, None);
    let result = h
        .call(
            "egress_add_rule",
            json!({"name": "openai", "domain_suffixes": ["openai.com"], "networks": ["tcp"], "targets": ["节点选择", "hk"], "before": "stripe"}),
        )
        .await;
    let (revision, nodes, edges) = saved(&h);
    let new = result["nodeId"].as_str().unwrap().to_owned();
    assert_eq!(revision, 5);
    assert_eq!(result["saved"], true);
    assert!(nodes.contains_key(&new));
    assert_eq!(chain_of(&edges), vec![new.clone(), "r1".to_owned()]);
    assert_eq!(targets_of(&edges, &new, "hit"), vec!["g1", "ep"]);
    assert_eq!(nodes[&new]["data"]["order"], json!(["g1", "ep"]));
    assert_eq!(nodes[&new]["data"]["match"], json!({"domainSuffixes": ["openai.com"], "networks": ["tcp"]}));
    assert_eq!(nodes["ep"]["data"]["password"], KEPT, "没改的密钥占位要原样提交");
    let error = h.call_error("egress_add_rule", json!({"name": "stripe", "match_all": true, "action": "direct"})).await;
    assert!(error.contains("已经有"), "{error}");
    let error = h.call_error("egress_add_rule", json!({"name": "x", "match_all": true})).await;
    assert!(error.contains("targets"), "{error}");
    let error = h.call_error("egress_add_rule", json!({"name": "x", "action": "direct"})).await;
    assert!(error.contains("匹配条件"), "{error}");
    let error = h.call_error("egress_add_rule", json!({"name": "x", "match_all": true, "targets": ["nope"]})).await;
    assert!(error.contains("没有叫"), "{error}");
}

#[tokio::test]
async fn add_rule_to_mihomo_rules_creates_node() {
    let h = Harness::new().await;
    setup(&h, None, None);
    h.call(
        "egress_add_rule",
        json!({"name": "quic", "networks": ["udp"], "ports": [443], "targets": ["mihomo_rules"], "position": 1}),
    )
    .await;
    let (_, nodes, edges) = saved(&h);
    let rules_node = nodes.values().find(|n| n["type"] == "m_rules").expect("新建了 mihomo 分流");
    let new = nodes
        .values()
        .find(|n| n["type"] == "rule" && n["data"]["name"] == "quic")
        .map(|n| n["id"].as_str().unwrap().to_owned())
        .unwrap();
    assert_eq!(chain_of(&edges), vec![new.clone(), "r1".to_owned()]);
    assert!(edges.iter().any(|e| e["source"] == new.as_str() && e["target"] == rules_node["id"]));
}

#[tokio::test]
async fn update_and_move_rule() {
    let h = Harness::new().await;
    let mut nodes = base_nodes();
    nodes.push(node("r2", "rule", json!({"name": "block", "action": "reject", "match": {"domains": ["bad.example"]}})));
    let mut edges = base_edges();
    edges.push(json!({"id": "r1:next->r2", "source": "r1", "sourceHandle": "next", "target": "r2"}));
    setup(&h, Some(nodes), Some(edges));
    h.call(
        "egress_update_rule",
        json!({"rule": "stripe", "add_domain_suffixes": ["stripe.network"], "profiles": ["payment.*"], "targets": ["节点选择"]}),
    )
    .await;
    let (_, saved_nodes, saved_edges) = saved(&h);
    assert_eq!(
        saved_nodes["r1"]["data"]["match"],
        json!({"domainSuffixes": ["stripe.com", "stripe.network"], "profiles": ["payment.*"]})
    );
    assert_eq!(targets_of(&saved_edges, "r1", "hit"), vec!["g1"]);
    h.call("egress_move_rule", json!({"rule": "block", "position": 1})).await;
    let (_, _, moved) = saved(&h);
    assert_eq!(chain_of(&moved), vec!["r2", "r1"]);
}

#[tokio::test]
async fn remove_rule_relinks_chain() {
    let h = Harness::new().await;
    let mut nodes = base_nodes();
    nodes.push(node("r2", "rule", json!({"name": "b", "match": {"matchAll": true}})));
    nodes.push(node("r3", "rule", json!({"name": "c", "match": {"matchAll": true}})));
    let mut edges = base_edges();
    edges.push(json!({"id": "a", "source": "r1", "sourceHandle": "next", "target": "r2"}));
    edges.push(json!({"id": "b", "source": "r2", "sourceHandle": "next", "target": "r3"}));
    setup(&h, Some(nodes), Some(edges));
    h.call("egress_remove_node", json!({"node": "b"})).await;
    let (_, saved_nodes, saved_edges) = saved(&h);
    assert!(!saved_nodes.contains_key("r2"));
    assert_eq!(chain_of(&saved_edges), vec!["r1", "r3"]);
    let error = h.call_error("egress_remove_node", json!({"node": "gateway"})).await;
    assert!(error.contains("不能删除"), "{error}");
}

#[tokio::test]
async fn gateway_endpoint_group_provider() {
    let h = Harness::new().await;
    setup(&h, None, None);
    h.call(
        "egress_set_gateway",
        json!({"fallback": ["节点选择"], "health": {"udpProbe": true, "udpProbeServer": "8.8.8.8:53"}}),
    )
    .await;
    let (_, nodes, edges) = saved(&h);
    assert_eq!(nodes["gw"]["data"]["defaultAction"], "proxy");
    assert_eq!(
        nodes["gw"]["data"]["health"],
        json!({"enabled": true, "udpProbe": true, "udpProbeServer": "8.8.8.8:53"})
    );
    assert_eq!(targets_of(&edges, "gw", "fallback"), vec!["g1"]);

    h.call(
        "egress_upsert_endpoint",
        json!({"name": "jump", "protocol": "ssh", "address": "10.0.0.9:22", "ssh": {"user": "root", "password": "pw"}}),
    )
    .await;
    let (_, nodes, _) = saved(&h);
    let jump = nodes.values().find(|n| n["type"] == "endpoint" && n["data"]["name"] == "jump").unwrap();
    assert_eq!(jump["data"]["ssh"], json!({"user": "root", "password": "pw"}));
    h.call("egress_upsert_endpoint", json!({"name": "hk", "udp": false, "via": "hk"})).await;
    let (_, nodes, _) = saved(&h);
    assert_eq!(nodes["ep"]["data"]["udp"], false);
    assert_eq!(nodes["ep"]["data"]["password"], KEPT);

    h.call(
        "egress_upsert_group",
        json!({"name": "自动", "group_type": "url-test", "members": ["香港 01"], "options": {"interval": 300}, "builtins": ["DIRECT"]}),
    )
    .await;
    let (_, nodes, edges) = saved(&h);
    let auto = nodes.values().find(|n| n["type"] == "m_group" && n["data"]["group"]["name"] == "自动").unwrap();
    assert_eq!(auto["data"]["group"], json!({"name": "自动", "type": "url-test", "interval": 300}));
    assert_eq!(auto["data"]["builtins"], json!(["DIRECT"]));
    let auto_targets: Vec<&Value> = edges.iter().filter(|e| e["source"] == auto["id"]).map(|e| &e["target"]).collect();
    assert_eq!(auto_targets, vec![&json!("p1")]);

    h.call(
        "egress_upsert_provider",
        json!({"name": "机场", "url": "https://sub.example.com/x", "exclude_filter": "(?i)过期", "auto_group": "机场 自动", "groups": ["节点选择"]}),
    )
    .await;
    let (_, nodes, edges) = saved(&h);
    let sub = nodes.values().find(|n| n["type"] == "m_provider").unwrap();
    assert_eq!(sub["data"]["provider"]["url"], "https://sub.example.com/x");
    assert_eq!(sub["data"]["provider"]["exclude-filter"], "(?i)过期");
    let group_ids: HashSet<&Value> = nodes.values().filter(|n| n["type"] == "m_group").map(|n| &n["id"]).collect();
    let incoming: Vec<&Value> = edges.iter().filter(|e| e["target"] == sub["id"]).collect();
    assert!(incoming.iter().all(|e| group_ids.contains(&e["source"])));
    assert_eq!(incoming.len(), 2);
}

#[tokio::test]
async fn upsert_proxy_merges_and_joins_groups() {
    let h = Harness::new().await;
    setup(&h, None, None);
    h.call(
        "egress_upsert_proxy",
        json!({"proxy": {"name": "香港 01", "port": 8443, "flow": null}, "groups": ["节点选择"]}),
    )
    .await;
    let (_, nodes, _) = saved(&h);
    assert_eq!(nodes["p1"]["data"]["proxy"]["port"], 8443);
    assert_eq!(nodes["p1"]["data"]["proxy"]["uuid"], KEPT);
    h.call(
        "egress_upsert_proxy",
        json!({"proxy": {"name": "日本", "type": "hysteria2", "server": "jp.example.com", "port": 443, "password": "x"}, "dialer": "香港 01"}),
    )
    .await;
    let (_, nodes, edges) = saved(&h);
    let jp = nodes.values().find(|n| n["type"] == "m_proxy" && n["data"]["proxy"]["name"] == "日本").unwrap();
    assert!(edges.iter().any(|e| e["source"] == jp["id"] && e["sourceHandle"] == "dialer" && e["target"] == "p1"));
    let error = h.call_error("egress_upsert_proxy", json!({"proxy": {"name": "新"}})).await;
    assert!(error.contains("type"), "{error}");
}

#[tokio::test]
async fn mihomo_rules_and_core() {
    let h = Harness::new().await;
    let rules = node(
        "m",
        "m_rules",
        json!({"rules": [{"id": "a", "type": "GEOIP", "payload": "CN", "target": "DIRECT"}, {"id": "b", "type": "MATCH", "target": "节点选择"}]}),
    );
    let mut nodes = base_nodes();
    nodes.push(rules);
    setup(&h, Some(nodes), None);
    h.call(
        "egress_set_mihomo_rules",
        json!({"rules": ["GEOSITE,openai,节点选择", "AND,((DOMAIN-SUFFIX,a.com),(DST-PORT,443)),DIRECT"],
               "rule_providers": {"ai": {"type": "http", "behavior": "domain", "format": "mrs", "url": "https://x/ai.mrs"}}}),
    )
    .await;
    let (_, nodes, _) = saved(&h);
    let types: Vec<(Value, Value)> = nodes["m"]["data"]["rules"]
        .as_array()
        .unwrap()
        .iter()
        .map(|r| (r["type"].clone(), r.get("payload").cloned().unwrap_or(Value::Null)))
        .collect();
    assert_eq!(
        types,
        vec![
            (json!("GEOIP"), json!("CN")),
            (json!("GEOSITE"), json!("openai")),
            (json!("AND"), json!("((DOMAIN-SUFFIX,a.com),(DST-PORT,443))")),
            (json!("MATCH"), Value::Null),
        ]
    );
    assert!(nodes["m"]["data"]["ruleProviders"].get("ai").is_some());
    h.call(
        "egress_set_core",
        json!({"settings": {"logLevel": "debug"}, "dns_enabled": true, "dns": {"nameserver": ["https://1.1.1.1/dns-query"]}}),
    )
    .await;
    let (_, nodes, _) = saved(&h);
    let core = nodes.values().find(|n| n["type"] == "m_core").unwrap();
    assert_eq!(core["data"]["settings"], json!({"mode": "rule", "logLevel": "debug"}));
    assert_eq!(core["data"]["dnsEnabled"], true);
    assert_eq!(core["data"]["dns"], json!({"nameserver": ["https://1.1.1.1/dns-query"]}));
}

#[tokio::test]
async fn connect_disconnect() {
    let h = Harness::new().await;
    setup(&h, None, None);
    h.call("egress_connect", json!({"source": "stripe", "target": "节点选择"})).await;
    let (_, _, edges) = saved(&h);
    let hits: BTreeSet<String> = targets_of(&edges, "r1", "hit").into_iter().collect();
    assert_eq!(hits, BTreeSet::from(["ep".to_owned(), "g1".to_owned()]));
    h.call("egress_disconnect", json!({"source": "节点选择", "target": "香港 01"})).await;
    let (_, _, edges) = saved(&h);
    assert!(!edges.iter().any(|e| e["source"] == "g1"));
    let error = h.call_error("egress_connect", json!({"source": "gateway", "target": "stripe", "port": "rules"})).await;
    assert!(error.contains("规则链"), "{error}");
}

#[tokio::test]
async fn validate_apply_and_errors() {
    let h = Harness::new().await;
    setup(&h, None, None);
    h.reply(
        "POST",
        &format!("{BASE}/graph/validate"),
        json!({"compile": {"issues": []}, "yaml": "proxies: []", "routes": {}}),
    );
    let data = h.call("egress_validate", json!({})).await;
    assert_eq!(data["hasYaml"], true);
    assert!(data.get("yaml").is_none());
    assert_eq!(h.last().body()["graph"]["nodes"][0]["id"], "gw");
    h.reply(
        "POST",
        &format!("{BASE}/graph/apply"),
        json!({"appliedVersion": 3, "compile": {"summary": {}}, "core": {"status": "running"}}),
    );
    let result = h.call("egress_apply", json!({"note": "加 OpenAI"})).await;
    let req = h.find("POST", &format!("{BASE}/graph/apply"));
    assert_eq!(result["appliedVersion"], 3);
    assert_eq!(req.body()["revision"], 5);
    assert_eq!(req.body()["note"], "加 OpenAI");
    let mut broken = view(Value::Array(base_nodes()), Value::Array(base_edges()), json!({}));
    broken["compile"]["issues"] = json!([{"level": "error", "message": "策略组没有成员"}]);
    h.reply("GET", &format!("{BASE}/graph"), broken);
    let error = h.call_error("egress_apply", json!({})).await;
    assert!(error.contains("策略组没有成员"), "{error}");
}

#[tokio::test]
async fn explain_test_probe() {
    let h = Harness::new().await;
    h.call("egress_explain", json!({"host": "api.stripe.com", "network": "udp", "profile": "payment.stripe"})).await;
    assert_eq!(
        h.last().body(),
        json!({"host": "api.stripe.com", "port": 443, "profile": "payment.stripe", "network": "udp"})
    );
    h.call("egress_test", json!({"network": "udp", "url": "8.8.8.8:53", "name": "google.com"})).await;
    assert_eq!(
        h.last().body(),
        json!({"url": "8.8.8.8:53", "network": "udp", "name": "google.com", "timeoutMs": 15000})
    );
    h.reply(
        "POST",
        &format!("{BASE}/probe"),
        json!({"results": [{"endpoint": "hk", "ok": true, "udpChecked": true, "udpOk": false}]}),
    );
    let data = h.call("egress_probe", json!({})).await;
    assert_eq!(
        (data["tcpOk"].clone(), data["udpChecked"].clone(), data["udpOk"].clone()),
        (json!(1), json!(1), json!(0))
    );
}

#[tokio::test]
async fn import_and_export() {
    let h = Harness::new().await;
    setup(&h, None, None);
    let mut imported_nodes = base_nodes();
    imported_nodes.push(node("p9", "m_proxy", json!({"proxy": {"name": "新节点", "type": "ss"}})));
    let imported = json!({"nodes": imported_nodes, "edges": base_edges()});
    h.reply(
        "POST",
        &format!("{BASE}/graph/import"),
        json!({"graph": imported, "format": "uri", "added": {"proxies": 1}, "notes": [], "compile": {"issues": []}}),
    );
    let data = h.call("egress_import_config", json!({"content": "ss://abc"})).await;
    let req = h.find("POST", &format!("{BASE}/graph/import"));
    assert_eq!(req.body()["options"], json!({"mode": "merge", "routeFallback": false}));
    assert_eq!(req.body()["content"], "ss://abc");
    let (_, nodes, _) = saved(&h);
    assert_eq!(data["saved"], true);
    assert!(nodes.contains_key("p9"));
    let error = h.call_error("egress_import_config", json!({"content": "a", "url": "https://x"})).await;
    assert!(error.contains("只能给一个"), "{error}");
    h.call("egress_export_yaml", json!({})).await;
    assert_eq!(h.last().body()["includeSecrets"], false);
}

#[tokio::test]
async fn core_tools() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{BASE}/mihomo/proxies"),
        json!({
            "proxies": {
                "节点选择": {"name": "节点选择", "type": "Selector", "now": "香港 01", "all": ["香港 01", "DIRECT"]},
                "香港 01": {"name": "香港 01", "type": "Vless", "alive": true, "history": [{"delay": 120}]},
                "DIRECT": {"name": "DIRECT", "type": "Direct"},
                "GLOBAL": {"name": "GLOBAL", "type": "Selector", "all": []},
            },
            "providers": {"default": {"name": "default", "vehicleType": "Compatible"}, "机场": {"name": "机场", "vehicleType": "HTTP", "proxies": [{}, {}]}},
            "ruleProviders": {},
        }),
    );
    let groups = h.call("egress_core_proxies", json!({})).await;
    assert_eq!(groups["total"], 1);
    assert_eq!(groups["items"][0]["members"][0], json!({"name": "香港 01", "delay": 120}));
    let providers = h.call("egress_core_proxies", json!({"kind": "providers"})).await;
    assert_eq!(providers["items"], json!([{"name": "机场", "vehicleType": "HTTP", "proxies": 2}]));
    h.reply("POST", &format!("{BASE}/mihomo/delay"), json!({"delays": {"a": 0, "b": 80, "c": 30}}));
    let delays = h.call("egress_core_delay", json!({"name": "节点选择", "group": true})).await;
    let order: Vec<&Value> = delays["delays"].as_array().unwrap().iter().map(|d| &d["name"]).collect();
    assert_eq!(order, vec![&json!("c"), &json!("b"), &json!("a")]);
    assert_eq!(delays["available"], 2);
    h.call("egress_core_select", json!({"group": "节点选择", "name": "DIRECT"})).await;
    assert_eq!(h.last().body(), json!({"group": "节点选择", "name": "DIRECT"}));
    h.reply(
        "GET",
        &format!("{BASE}/mihomo/connections"),
        json!({"connections": [
            {"id": "1", "metadata": {"host": "a.com", "destinationPort": 443, "network": "tcp"}, "chains": ["香港 01", "节点选择"], "download": 10, "start": "2026-10-30T00:00:00Z"},
            {"id": "2", "metadata": {"destinationIP": "8.8.8.8", "destinationPort": 53, "network": "udp"}, "chains": ["DIRECT"], "download": 99, "start": "2026-10-30T00:00:01Z"},
        ]}),
    );
    let conns = h.call("egress_core_connections", json!({"sort": "download"})).await;
    let ids: Vec<&Value> = conns["items"].as_array().unwrap().iter().map(|c| &c["id"]).collect();
    assert_eq!(ids, vec![&json!("2"), &json!("1")]);
    assert_eq!(conns["items"][1]["chains"], json!(["节点选择", "香港 01"]));
    h.reply(
        "GET",
        &format!("{BASE}/mihomo/logs"),
        json!({"items": [{"seq": 1, "level": "info", "message": "a"}, {"seq": 2, "level": "fatal", "message": "boom"}]}),
    );
    let logs = h.call("egress_core_logs", json!({"level": "error"})).await;
    let seqs: Vec<&Value> = logs["items"].as_array().unwrap().iter().map(|line| &line["seq"]).collect();
    assert_eq!(seqs, vec![&json!(2)]);
    assert_eq!(logs["lastSeq"], 2);
    h.reply(
        "GET",
        &format!("{BASE}/mihomo/status"),
        json!({"status": "running", "traffic": [{"up": 1, "down": 4}, {"up": 3, "down": 8}]}),
    );
    let status = h.call("egress_core_status", json!({})).await;
    assert_eq!(status["traffic"], json!({"seconds": 2, "upAvg": 2, "upMax": 3, "downAvg": 6, "downMax": 8}));
    assert!(status.get("samples").is_none());
    h.call("egress_core_close_connections", json!({})).await;
    assert_eq!(h.last().body(), json!({"id": ""}));
}
