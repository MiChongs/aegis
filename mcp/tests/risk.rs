//! risk 模块：风控平台（risk-admin 转发）与防火墙工具的请求形状与前置校验。

mod common;

use std::collections::BTreeMap;

use common::Harness;
use serde_json::{Value, json};

const R: &str = "/api/admin/system/risk";
const F: &str = "/api/admin/system/firewall";

/// (工具, 参数, 方法, 路径, 查询串, 请求体)
type Case = (&'static str, Value, &'static str, &'static str, Value, Option<Value>);

fn query_of(value: &Value) -> BTreeMap<String, String> {
    value
        .as_object()
        .expect("查询串写成对象")
        .iter()
        .map(|(k, v)| (k.clone(), v.as_str().expect("查询串的值是字符串").to_owned()))
        .collect()
}

// 浮点参数（特征值、模型输入、圆心与半径、异地阈值）按浮点序列化，期望值相应写成浮点
fn cases() -> Vec<Case> {
    vec![
        ("risk_metadata", json!({}), "GET", "/api/admin/system/risk/meta", json!({}), None),
        (
            "risk_validate_expression",
            json!({"expr": "F.ip_fail_1h > 5"}),
            "POST",
            "/api/admin/system/risk/expr/validate",
            json!({}),
            Some(json!({"expr": "F.ip_fail_1h > 5"})),
        ),
        ("risk_status", json!({}), "GET", "/api/admin/system/risk/status", json!({}), None),
        ("risk_audit", json!({"limit": 20}), "GET", "/api/admin/system/risk/audit", json!({"limit": "20"}), None),
        ("risk_scenes", json!({}), "GET", "/api/admin/system/risk/scenes", json!({}), None),
        ("risk_scenes", json!({"scene": "login"}), "GET", "/api/admin/system/risk/scenes/login", json!({}), None),
        (
            "risk_scenes",
            json!({"scene": "login", "bundle": true}),
            "GET",
            "/api/admin/system/risk/scenes/login/bundle",
            json!({}),
            None,
        ),
        (
            "risk_delete_scene",
            json!({"scene": "my_scene"}),
            "DELETE",
            "/api/admin/system/risk/scenes/my_scene",
            json!({}),
            None,
        ),
        (
            "risk_validate_scene",
            json!({"scene": "login"}),
            "POST",
            "/api/admin/system/risk/scenes/login/validate",
            json!({}),
            None,
        ),
        (
            "risk_simulate",
            json!({"scene": "register", "app": "demo", "ip": "1.1.1.1", "device": {"id": "d1", "emulator": true}, "geo": {"country": "CN", "proxy": true}, "captcha_passed": true, "request_fields": {"amount": 9.9}, "features": {"ip_fail_1h": 8}, "lists": [{"listType": "ip", "kind": "watch", "value": "1.1.1.1"}]}),
            "POST",
            "/api/admin/system/risk/scenes/register/simulate",
            json!({}),
            Some(
                json!({"request": {"appId": 42, "ip": "1.1.1.1", "device": {"id": "d1", "emulator": true}, "geo": {"country": "CN", "proxy": true}, "captchaPassed": true, "amount": 9.9}, "draft": true, "mode": "fixed", "features": {"ip_fail_1h": 8.0}, "lists": [{"listType": "ip", "kind": "watch", "value": "1.1.1.1"}]}),
            ),
        ),
        (
            "risk_simulate",
            json!({"scene": "login", "user_id": 7, "draft": false, "mode": "live"}),
            "POST",
            "/api/admin/system/risk/scenes/login/simulate",
            json!({}),
            Some(json!({"request": {"userId": 7}, "draft": false, "mode": "live"})),
        ),
        (
            "risk_releases",
            json!({"scene": "login"}),
            "GET",
            "/api/admin/system/risk/scenes/login/releases",
            json!({}),
            None,
        ),
        ("risk_releases", json!({"release_id": 12}), "GET", "/api/admin/system/risk/releases/12", json!({}), None),
        (
            "risk_publish",
            json!({"scene": "login", "note": "加机房规则"}),
            "POST",
            "/api/admin/system/risk/scenes/login/publish",
            json!({}),
            Some(json!({"note": "加机房规则", "mode": "full"})),
        ),
        (
            "risk_publish",
            json!({"scene": "login", "mode": "canary", "canary_percent": 10}),
            "POST",
            "/api/admin/system/risk/scenes/login/publish",
            json!({}),
            Some(json!({"note": "", "mode": "canary", "canaryPercent": 10})),
        ),
        (
            "risk_promote",
            json!({"scene": "login"}),
            "POST",
            "/api/admin/system/risk/scenes/login/promote",
            json!({}),
            None,
        ),
        (
            "risk_rollback",
            json!({"scene": "login", "release_id": 11}),
            "POST",
            "/api/admin/system/risk/scenes/login/rollback",
            json!({}),
            Some(json!({"releaseId": 11})),
        ),
        (
            "risk_withdraw",
            json!({"scene": "login"}),
            "POST",
            "/api/admin/system/risk/scenes/login/withdraw",
            json!({}),
            None,
        ),
        (
            "risk_set_traffic",
            json!({"scene": "login", "canary_percent": 50}),
            "POST",
            "/api/admin/system/risk/scenes/login/traffic",
            json!({}),
            Some(json!({"canaryPercent": 50, "shadow": false, "drop": false})),
        ),
        (
            "risk_set_traffic",
            json!({"scene": "login", "drop": true}),
            "POST",
            "/api/admin/system/risk/scenes/login/traffic",
            json!({}),
            Some(json!({"canaryPercent": 0, "shadow": false, "drop": true})),
        ),
        ("risk_features", json!({}), "GET", "/api/admin/system/risk/features", json!({}), None),
        (
            "risk_features",
            json!({"feature": "ip_fail_1h", "sql": true}),
            "GET",
            "/api/admin/system/risk/features/ip_fail_1h/sql",
            json!({}),
            None,
        ),
        (
            "risk_delete_feature",
            json!({"feature": "ip_fail_1h"}),
            "DELETE",
            "/api/admin/system/risk/features/ip_fail_1h",
            json!({}),
            None,
        ),
        ("risk_sync_features", json!({}), "POST", "/api/admin/system/risk/features/sync", json!({}), None),
        (
            "risk_rules",
            json!({"scene": "login"}),
            "GET",
            "/api/admin/system/risk/rules",
            json!({"scene": "login"}),
            None,
        ),
        (
            "risk_save_rule",
            json!({"scene": "*", "key": "dc_ip", "name": "机房 IP", "expr": "geo.datacenter", "score": 30, "mode": "observe", "reason": "机房 {{F.x}}"}),
            "POST",
            "/api/admin/system/risk/rules",
            json!({}),
            Some(
                json!({"scene": "*", "key": "dc_ip", "name": "机房 IP", "expr": "geo.datacenter", "score": 30, "mode": "observe", "reason": "机房 {{F.x}}", "enabled": true}),
            ),
        ),
        ("risk_delete_rule", json!({"rule_id": 8}), "DELETE", "/api/admin/system/risk/rules/8", json!({}), None),
        ("risk_templates", json!({}), "GET", "/api/admin/system/risk/templates", json!({}), None),
        (
            "risk_apply_template",
            json!({"template": "basic", "scene": "login"}),
            "POST",
            "/api/admin/system/risk/templates/apply",
            json!({}),
            Some(json!({"template": "basic", "scene": "login", "observe": true})),
        ),
        ("risk_models", json!({}), "GET", "/api/admin/system/risk/models", json!({}), None),
        (
            "risk_update_model",
            json!({"model": "fraud", "inputs": ["amount", "F.ip_fail_1h"], "transform": true, "description": "支付欺诈"}),
            "PUT",
            "/api/admin/system/risk/models/fraud",
            json!({}),
            Some(json!({"description": "支付欺诈", "inputs": ["amount", "F.ip_fail_1h"], "transform": true})),
        ),
        (
            "risk_delete_model",
            json!({"model": "fraud"}),
            "DELETE",
            "/api/admin/system/risk/models/fraud",
            json!({}),
            None,
        ),
        (
            "risk_predict_model",
            json!({"model": "fraud", "values": {"amount": 100}}),
            "POST",
            "/api/admin/system/risk/models/fraud/predict",
            json!({}),
            Some(json!({"values": {"amount": 100.0}})),
        ),
        (
            "risk_lists",
            json!({"list_type": "ip", "kind": "block", "active": false, "app": "42", "value": "1.1.1.1"}),
            "GET",
            "/api/admin/system/risk/lists",
            json!({"type": "ip", "kind": "block", "active": "false", "app": "42", "value": "1.1.1.1", "page": "1", "limit": "50"}),
            None,
        ),
        (
            "risk_add_list",
            json!({"list_type": "cidr", "values": ["10.0.0.0/8"], "kind": "block", "reason": "内网", "duration_seconds": 3600, "app": "demo"}),
            "POST",
            "/api/admin/system/risk/lists",
            json!({}),
            Some(
                json!({"listType": "cidr", "kind": "block", "values": ["10.0.0.0/8"], "appId": 42, "reason": "内网", "durationSeconds": 3600}),
            ),
        ),
        (
            "risk_remove_lists",
            json!({"entry_ids": ["a1", "b2"]}),
            "POST",
            "/api/admin/system/risk/lists/remove",
            json!({}),
            Some(json!({"ids": ["a1", "b2"]})),
        ),
        (
            "risk_check_lists",
            json!({"values": {"ip": "1.1.1.1"}, "scene": "login"}),
            "POST",
            "/api/admin/system/risk/lists/check",
            json!({}),
            Some(json!({"scene": "login", "values": {"ip": "1.1.1.1"}})),
        ),
        ("risk_rebuild_lists", json!({}), "POST", "/api/admin/system/risk/lists/rebuild", json!({}), None),
        ("risk_cep_patterns", json!({}), "GET", "/api/admin/system/risk/cep/patterns", json!({}), None),
        (
            "risk_delete_cep_pattern",
            json!({"pattern": "burst"}),
            "DELETE",
            "/api/admin/system/risk/cep/patterns/burst",
            json!({}),
            None,
        ),
        (
            "risk_dashboard",
            json!({"app": "demo", "start": "2026-10-01T00:00:00Z"}),
            "GET",
            "/api/admin/system/risk/dashboard",
            json!({"app": "42", "from": "2026-10-01T00:00:00Z"}),
            None,
        ),
        (
            "risk_decisions",
            json!({"user_id": 7, "action": "block", "rule": "dc_ip", "shadow": true, "start": "2026-10-01T00:00:00Z", "end": "2026-10-01T00:00:00Z"}),
            "GET",
            "/api/admin/system/risk/decisions",
            json!({"user": "7", "action": "block", "rule": "dc_ip", "shadow": "true", "from": "2026-10-01T00:00:00Z", "to": "2026-10-01T00:00:00Z", "page": "1", "limit": "50"}),
            None,
        ),
        (
            "risk_decisions",
            json!({"decision_id": "dec-1"}),
            "GET",
            "/api/admin/system/risk/decisions/dec-1",
            json!({}),
            None,
        ),
        (
            "risk_events",
            json!({"event_type": "login.fail", "device_id": "d1"}),
            "GET",
            "/api/admin/system/risk/events",
            json!({"type": "login.fail", "device": "d1", "limit": "50"}),
            None,
        ),
        (
            "risk_alerts",
            json!({"pattern": "burst", "user_id": 7}),
            "GET",
            "/api/admin/system/risk/alerts",
            json!({"pattern": "burst", "user": "7", "limit": "100"}),
            None,
        ),
        (
            "risk_cases",
            json!({}),
            "GET",
            "/api/admin/system/risk/cases",
            json!({"status": "pending", "page": "1", "limit": "50"}),
            None,
        ),
        (
            "risk_cases",
            json!({"status": "", "scene": "payment", "user_id": 7}),
            "GET",
            "/api/admin/system/risk/cases",
            json!({"scene": "payment", "user": "7", "page": "1", "limit": "50"}),
            None,
        ),
        (
            "risk_review_case",
            json!({"case_id": 5, "verdict": "approve", "allow": true}),
            "POST",
            "/api/admin/system/risk/cases/5/review",
            json!({}),
            Some(json!({"verdict": "approve", "note": "", "allow": true})),
        ),
        (
            "risk_review_case",
            json!({"case_id": 5, "verdict": "reject", "note": "团伙", "dispose_targets": ["device", "ban_account"], "dispose_duration_seconds": 600}),
            "POST",
            "/api/admin/system/risk/cases/5/review",
            json!({}),
            Some(
                json!({"verdict": "reject", "note": "团伙", "allow": false, "dispose": {"kind": "block", "targets": ["device", "ban_account"], "durationSeconds": 600}}),
            ),
        ),
        (
            "risk_dispose",
            json!({"targets": ["ip", "firewall"], "ip": "6.6.6.6", "duration_seconds": 600}),
            "POST",
            "/api/admin/system/risk/dispose",
            json!({}),
            Some(
                json!({"ip": "6.6.6.6", "kind": "block", "targets": ["ip", "firewall"], "durationSeconds": 600, "reason": ""}),
            ),
        ),
        (
            "risk_dispose",
            json!({"targets": ["user"], "kind": "allow", "app": "demo", "user_id": 7, "reason": "误报"}),
            "POST",
            "/api/admin/system/risk/dispose",
            json!({}),
            Some(
                json!({"appId": 42, "userId": 7, "kind": "allow", "targets": ["user"], "durationSeconds": 0, "reason": "误报"}),
            ),
        ),
        (
            "risk_graph",
            json!({"app": "demo", "user_id": 7}),
            "GET",
            "/api/admin/system/risk/graph",
            json!({"type": "user", "app": "42", "user": "7", "depth": "2", "fanout": "40", "max": "300"}),
            None,
        ),
        (
            "risk_graph",
            json!({"entity_type": "device", "value": "d1", "depth": 3, "max_nodes": 100}),
            "GET",
            "/api/admin/system/risk/graph",
            json!({"type": "device", "value": "d1", "depth": "3", "fanout": "40", "max": "100"}),
            None,
        ),
        (
            "risk_profile",
            json!({"app": "demo", "user_id": 7, "days": 7}),
            "GET",
            "/api/admin/system/risk/profile",
            json!({"app": "42", "user": "7", "days": "7"}),
            None,
        ),
        (
            "risk_ip_bans",
            json!({"status": "active", "source": "risk"}),
            "GET",
            "/api/admin/system/firewall/bans",
            json!({"status": "active", "source": "risk", "page": "1", "pageSize": "20"}),
            None,
        ),
        ("risk_ip_bans", json!({"modes": true}), "GET", "/api/admin/system/firewall/bans/modes", json!({}), None),
        (
            "risk_ban_ip",
            json!({"ip": "6.6.6.6", "duration": 3600, "mode": "tarpit", "delay_ms": 5000}),
            "POST",
            "/api/admin/system/firewall/bans",
            json!({}),
            Some(json!({"ip": "6.6.6.6", "reason": "", "duration": 3600, "mode": "tarpit", "delayMs": 5000})),
        ),
        ("risk_unban_ip", json!({"ban_id": 9}), "DELETE", "/api/admin/system/firewall/bans/9", json!({}), None),
        ("risk_ip_bans", json!({"stats": true}), "GET", "/api/admin/system/firewall/bans/stats", json!({}), None),
        (
            "risk_ip_bans",
            json!({"status": "active", "country": "CN", "keyword": "183.", "expiring_within": 86400, "sort": "expires_asc"}),
            "GET",
            "/api/admin/system/firewall/bans",
            json!({"status": "active", "country": "CN", "keyword": "183.", "expiringWithin": "86400", "sort": "expires_asc", "page": "1", "pageSize": "20"}),
            None,
        ),
        (
            "risk_inspect_ip",
            json!({"ip": "6.6.6.6"}),
            "GET",
            "/api/admin/system/firewall/bans/inspect",
            json!({"ip": "6.6.6.6"}),
            None,
        ),
        (
            "risk_ban_ips",
            json!({"ips": ["1.1.1.1", "2.2.2.2"], "duration": 600}),
            "POST",
            "/api/admin/system/firewall/bans/batch",
            json!({}),
            Some(json!({"ips": ["1.1.1.1", "2.2.2.2"], "reason": "", "duration": 600})),
        ),
        (
            "risk_unban_ips",
            json!({"ban_ids": [1, 2], "note": "误封"}),
            "POST",
            "/api/admin/system/firewall/bans/unban",
            json!({}),
            Some(json!({"ids": [1, 2], "note": "误封"})),
        ),
        (
            "risk_update_ip_ban",
            json!({"ban_ids": [3], "duration": 0}),
            "PATCH",
            "/api/admin/system/firewall/bans/3",
            json!({}),
            Some(json!({"duration": 0})),
        ),
        (
            "risk_update_ip_ban",
            json!({"ban_ids": [3, 4], "mode": ""}),
            "POST",
            "/api/admin/system/firewall/bans/update",
            json!({}),
            Some(json!({"ids": [3, 4], "mode": ""})),
        ),
        (
            "risk_geo_overview",
            json!({"app": "demo"}),
            "GET",
            "/api/admin/system/risk/geo/overview",
            json!({"app": "42"}),
            None,
        ),
        (
            "risk_geo_areas",
            json!({"country": "CN", "keyword": "山东"}),
            "GET",
            "/api/admin/system/risk/geo/areas",
            json!({"country": "CN", "q": "山东"}),
            None,
        ),
        (
            "risk_geo_locate",
            json!({"ip": "6.6.6.6"}),
            "GET",
            "/api/admin/system/risk/geo/locate",
            json!({"ip": "6.6.6.6"}),
            None,
        ),
        ("risk_geo_zones", json!({}), "GET", "/api/admin/system/risk/geo/zones", json!({}), None),
        (
            "risk_save_geo_zone",
            json!({"key": "cn_core", "name": "京津", "kind": "regions", "regions": [{"country": "CN", "province": "北京市"}]}),
            "PUT",
            "/api/admin/system/risk/geo/zones/cn_core",
            json!({}),
            Some(
                json!({"name": "京津", "kind": "regions", "regions": [{"country": "CN", "province": "北京市"}], "minPrecision": "city", "note": ""}),
            ),
        ),
        (
            "risk_save_geo_zone",
            json!({"key": "park", "name": "园区", "kind": "circle", "center_lat": 31.2, "center_lng": 121.5, "radius_km": 2, "min_precision": "province"}),
            "PUT",
            "/api/admin/system/risk/geo/zones/park",
            json!({}),
            Some(
                json!({"name": "园区", "kind": "circle", "centerLat": 31.2, "centerLng": 121.5, "radiusKm": 2.0, "minPrecision": "province", "note": ""}),
            ),
        ),
        (
            "risk_delete_geo_zone",
            json!({"key": "park"}),
            "DELETE",
            "/api/admin/system/risk/geo/zones/park",
            json!({}),
            None,
        ),
        ("risk_geo_rules", json!({}), "GET", "/api/admin/system/risk/geo/rules", json!({}), None),
        (
            "risk_save_geo_rule",
            json!({"name": "封朝鲜", "target": "region", "action": "block", "regions": [{"country": "KP"}], "priority": 10}),
            "POST",
            "/api/admin/system/risk/geo/rules",
            json!({}),
            Some(
                json!({"name": "封朝鲜", "target": "region", "action": "block", "regions": [{"country": "KP"}], "mode": "", "reason": "", "priority": 10, "enabled": true}),
            ),
        ),
        (
            "risk_save_geo_rule",
            json!({"rule_id": "geo-1", "name": "看机房", "target": "isp", "action": "monitor", "isps": ["阿里"], "enabled": false}),
            "PUT",
            "/api/admin/system/risk/geo/rules/geo-1",
            json!({}),
            Some(
                json!({"name": "看机房", "target": "isp", "action": "monitor", "isps": ["阿里"], "mode": "", "reason": "", "priority": 0, "enabled": false}),
            ),
        ),
        (
            "risk_batch_geo_rules",
            json!({"rule_ids": ["geo-1", "geo-2"], "action": "disable"}),
            "POST",
            "/api/admin/system/risk/geo/rules/batch",
            json!({}),
            Some(json!({"ids": ["geo-1", "geo-2"], "action": "disable"})),
        ),
        ("risk_geo_anomaly", json!({}), "GET", "/api/admin/system/risk/geo/anomaly", json!({}), None),
        (
            "risk_save_geo_anomaly",
            json!({"max_speed_kmh": 800, "notify": ["impossible_travel"]}),
            "PUT",
            "/api/admin/system/risk/geo/anomaly",
            json!({}),
            Some(
                json!({"maxSpeedKmh": 800.0, "minTravelKm": 100.0, "maxGapHours": 24.0, "minLogins": 3, "homeMinKm": 500.0, "homeRadiusFactor": 3.0, "homeHalfLifeDays": 30.0, "notify": ["impossible_travel"]}),
            ),
        ),
        (
            "risk_preview_geo",
            json!({"zone": {"key": "x1", "name": "x", "kind": "circle", "centerLat": 1, "centerLng": 2, "radiusKm": 3}, "days": 7, "app": "demo"}),
            "POST",
            "/api/admin/system/risk/geo/preview",
            json!({}),
            Some(
                json!({"zone": {"key": "x1", "name": "x", "kind": "circle", "centerLat": 1, "centerLng": 2, "radiusKm": 3}, "days": 7, "appId": 42}),
            ),
        ),
        ("risk_geo_draft", json!({}), "GET", "/api/admin/system/risk/geo/draft", json!({}), None),
        (
            "risk_publish_geo",
            json!({"note": "封朝鲜"}),
            "POST",
            "/api/admin/system/risk/geo/publish",
            json!({}),
            Some(json!({"note": "封朝鲜"})),
        ),
        ("risk_geo_releases", json!({}), "GET", "/api/admin/system/risk/geo/releases", json!({}), None),
        (
            "risk_rollback_geo",
            json!({"release_id": 3}),
            "POST",
            "/api/admin/system/risk/geo/rollback",
            json!({}),
            Some(json!({"id": 3})),
        ),
        ("risk_withdraw_geo", json!({}), "POST", "/api/admin/system/risk/geo/withdraw", json!({}), Some(json!({}))),
        (
            "risk_geo_heatmap",
            json!({"kind": "block", "hours": 48}),
            "GET",
            "/api/admin/system/risk/geo/heatmap",
            json!({"kind": "block", "hours": "48"}),
            None,
        ),
        (
            "risk_geo_clusters",
            json!({"kind": "anomaly", "app": "demo"}),
            "GET",
            "/api/admin/system/risk/geo/clusters",
            json!({"kind": "anomaly", "hours": "24", "app": "42"}),
            None,
        ),
        (
            "risk_geo_trail",
            json!({"app": "demo", "user_id": 7, "days": 60}),
            "GET",
            "/api/admin/system/risk/geo/trail",
            json!({"app": "42", "user": "7", "days": "60"}),
            None,
        ),
        (
            "risk_firewall_logs",
            json!({"ip": "6.6.6.6", "severity": "high", "sort_by": "ip", "waf_rule_id": 3}),
            "GET",
            "/api/admin/system/firewall/logs",
            json!({"ip": "6.6.6.6", "severity": "high", "sortBy": "ip", "wafRuleId": "3", "page": "1", "pageSize": "20"}),
            None,
        ),
        ("risk_firewall_logs", json!({"log_id": 77}), "GET", "/api/admin/system/firewall/logs/77", json!({}), None),
        (
            "risk_firewall_stats",
            json!({"granularity": "day"}),
            "GET",
            "/api/admin/system/firewall/stats",
            json!({"granularity": "day"}),
            None,
        ),
        (
            "risk_cleanup_firewall_logs",
            json!({"before": "2026-01-01T00:00:00Z"}),
            "DELETE",
            "/api/admin/system/firewall/logs",
            json!({}),
            Some(json!({"before": "2026-01-01T00:00:00Z"})),
        ),
        (
            "risk_firewall_logs",
            json!({"action": "observe", "stage": "payload", "transport": "sealed", "rule_ref": 4, "keyword": "curl", "sort_by": "score"}),
            "GET",
            "/api/admin/system/firewall/logs",
            json!({"action": "observe", "stage": "payload", "transport": "sealed", "ruleRef": "4", "keyword": "curl", "sortBy": "score", "page": "1", "pageSize": "20"}),
            None,
        ),
        (
            "risk_firewall_stats",
            json!({"granularity": "minute"}),
            "GET",
            "/api/admin/system/firewall/stats",
            json!({"granularity": "minute"}),
            None,
        ),
        ("risk_firewall_runtime", json!({}), "GET", "/api/admin/system/firewall/runtime", json!({}), None),
        ("risk_firewall_settings", json!({}), "GET", "/api/admin/system/firewall/settings", json!({}), None),
        (
            "risk_firewall_update_settings",
            json!({"patch": {"corazaDetectionOnly": true, "corazaRemovedRules": []}}),
            "PUT",
            "/api/admin/system/firewall/settings",
            json!({}),
            Some(json!({"corazaDetectionOnly": true, "corazaRemovedRules": []})),
        ),
        ("risk_firewall_rules", json!({}), "GET", "/api/admin/system/firewall/rules", json!({}), None),
        (
            "risk_firewall_save_rule",
            json!({"name": "拦 curl", "expression": "ua startsWith \"curl/\"", "action": "block", "ban_seconds": 600}),
            "POST",
            "/api/admin/system/firewall/rules",
            json!({}),
            Some(
                json!({"name": "拦 curl", "description": "", "enabled": true, "priority": 0, "expression": "ua startsWith \"curl/\"", "action": "block", "blockMode": "", "banSeconds": 600}),
            ),
        ),
        (
            "risk_firewall_save_rule",
            json!({"rule_id": 3, "name": "放行探针", "expression": "cidr(ip, \"10.0.0.0/8\")", "action": "allow", "enabled": false}),
            "PUT",
            "/api/admin/system/firewall/rules/3",
            json!({}),
            Some(
                json!({"name": "放行探针", "description": "", "enabled": false, "priority": 0, "expression": "cidr(ip, \"10.0.0.0/8\")", "action": "allow", "blockMode": "", "banSeconds": 0}),
            ),
        ),
        (
            "risk_firewall_toggle_rule",
            json!({"rule_id": 3, "enabled": true}),
            "PATCH",
            "/api/admin/system/firewall/rules/3",
            json!({}),
            Some(json!({"enabled": true})),
        ),
        (
            "risk_firewall_delete_rule",
            json!({"rule_id": 3}),
            "DELETE",
            "/api/admin/system/firewall/rules/3",
            json!({}),
            None,
        ),
        (
            "risk_firewall_validate_rule",
            json!({"expression": "ip =="}),
            "POST",
            "/api/admin/system/firewall/rules/validate",
            json!({}),
            Some(json!({"expression": "ip =="})),
        ),
        ("risk_firewall_exclusions", json!({}), "GET", "/api/admin/system/firewall/exclusions", json!({}), None),
        (
            "risk_firewall_save_exclusion",
            json!({"name": "富文本", "path": "/api/v1/apps/demo/cms/", "tags": ["attack-xss"], "targets": ["ARGS:json.html"]}),
            "POST",
            "/api/admin/system/firewall/exclusions",
            json!({}),
            Some(
                json!({"name": "富文本", "note": "", "enabled": true, "pathMatch": "prefix", "path": "/api/v1/apps/demo/cms/", "methods": [], "ruleIds": [], "tags": ["attack-xss"], "targets": ["ARGS:json.html"]}),
            ),
        ),
        (
            "risk_firewall_save_exclusion",
            json!({"exclusion_id": 8, "name": "探针", "path": "/probe", "path_match": "exact", "rule_ids": [920350], "methods": ["GET"]}),
            "PUT",
            "/api/admin/system/firewall/exclusions/8",
            json!({}),
            Some(
                json!({"name": "探针", "note": "", "enabled": true, "pathMatch": "exact", "path": "/probe", "methods": ["GET"], "ruleIds": [920350], "tags": [], "targets": []}),
            ),
        ),
        (
            "risk_firewall_toggle_exclusion",
            json!({"exclusion_id": 8, "enabled": false}),
            "PATCH",
            "/api/admin/system/firewall/exclusions/8",
            json!({}),
            Some(json!({"enabled": false})),
        ),
        (
            "risk_firewall_delete_exclusion",
            json!({"exclusion_id": 8}),
            "DELETE",
            "/api/admin/system/firewall/exclusions/8",
            json!({}),
            None,
        ),
        (
            "risk_firewall_catalog",
            json!({"rule_id": 942100}),
            "GET",
            "/api/admin/system/firewall/catalog/rules/942100",
            json!({}),
            None,
        ),
        (
            "risk_firewall_sandbox",
            json!({"url": "/api/v1/apps/demo/x?q=1", "method": "POST", "body_text": "{}", "transport": "sealed"}),
            "POST",
            "/api/admin/system/firewall/sandbox",
            json!({}),
            Some(
                json!({"method": "POST", "url": "/api/v1/apps/demo/x?q=1", "headers": {}, "body": "{}", "transport": "sealed"}),
            ),
        ),
    ]
}

#[tokio::test]
async fn request_shape() {
    for (index, (tool, args, method, path, query, payload)) in cases().into_iter().enumerate() {
        let h = Harness::new().await;
        h.call(tool, args).await;
        let req = h.last();
        let id = format!("{tool}-{index}");
        assert_eq!((req.method.as_str(), req.path.as_str()), (method, path), "{id}");
        assert_eq!(req.query, query_of(&query), "{id}");
        assert_eq!(req.json, payload, "{id}");
    }
}

fn scene() -> Value {
    json!({
        "key": "login", "name": "登录", "builtin": true, "timeoutMs": 50, "failMode": "open", "policy": "package aegis.risk.scene",
        "enforcement": {"targets": ["device"], "durationSeconds": 3600, "autoBanAllowed": false},
        "state": {"primaryId": 3}, "ruleCount": 4, "updatedAt": "2026-11-01T00:00:00Z", "updatedBy": "root",
    })
}

#[tokio::test]
async fn save_scene_merges_into_current() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/scenes/login"), scene());
    h.call("risk_save_scene", json!({"scene": "login", "timeout_ms": 80, "auto_ban_allowed": true})).await;
    let req = h.find("PUT", &format!("{R}/scenes/login"));
    assert_eq!(
        req.body(),
        json!({
            "key": "login", "name": "登录", "timeoutMs": 80, "failMode": "open", "policy": "package aegis.risk.scene",
            "enforcement": {"targets": ["device"], "durationSeconds": 3600, "autoBanAllowed": true},
        })
    );
}

#[tokio::test]
async fn save_scene_creates_when_missing() {
    let h = Harness::new().await;
    h.reply_error("GET", &format!("{R}/scenes/vip_buy"), 404, 40400, "不存在");
    h.call(
        "risk_save_scene",
        json!({"scene": "vip_buy", "name": "会员购买", "fail_mode": "closed", "bands": [{"min": 80, "max": 0, "action": "block", "level": "high"}]}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", format!("{R}/scenes/vip_buy").as_str()));
    assert_eq!(
        req.body(),
        json!({"key": "vip_buy", "name": "会员购买", "failMode": "closed", "bands": [{"min": 80, "max": 0, "action": "block", "level": "high"}]})
    );
}

#[tokio::test]
async fn save_scene_other_errors_propagate() {
    let h = Harness::new().await;
    h.reply_error("GET", &format!("{R}/scenes/login"), 503, 50302, "风控管理服务不可用");
    assert!(h.call_error("risk_save_scene", json!({"scene": "login", "enabled": false})).await.contains("50302"));
    assert!(h.requests().iter().all(|r| r.method == "GET"));
}

#[tokio::test]
async fn save_feature_merges_or_creates() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{R}/features"),
        json!([{"key": "ip_fail_1h", "name": "IP 一小时失败", "kind": "velocity", "entity": "ip", "default": 0,
                "velocity": {"windowSeconds": 3600, "agg": "count"}, "updatedAt": "x", "updatedBy": "root"}]),
    );
    h.call(
        "risk_save_feature",
        json!({"feature": "ip_fail_1h", "cross_app": true, "velocity": {"windowSeconds": 600, "agg": "count"}}),
    )
    .await;
    assert_eq!(
        h.last().body(),
        json!({"key": "ip_fail_1h", "name": "IP 一小时失败", "kind": "velocity", "entity": "ip", "default": 0,
               "velocity": {"windowSeconds": 600, "agg": "count"}, "global": true})
    );
    h.call("risk_save_feature", json!({"feature": "risky", "kind": "derived", "expr": "F.ip_fail_1h * 2"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", format!("{R}/features/risky").as_str()));
    assert_eq!(req.body(), json!({"key": "risky", "kind": "derived", "expr": "F.ip_fail_1h * 2"}));
    assert!(h.call_error("risk_save_feature", json!({"feature": "nope", "expr": "1"})).await.contains("kind"));
}

#[tokio::test]
async fn features_single_lookup() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/features"), json!([{"key": "a"}, {"key": "b", "kind": "graph"}]));
    assert_eq!(h.call("risk_features", json!({"feature": "b"})).await, json!({"key": "b", "kind": "graph"}));
    assert!(h.call_error("risk_features", json!({"feature": "c"})).await.contains("没有特征"));
}

#[tokio::test]
async fn rules_lookup_and_update_merge() {
    let h = Harness::new().await;
    let rule = json!({"id": 8, "scene": "login", "key": "dc_ip", "name": "机房", "expr": "geo.datacenter", "score": 20, "mode": "observe",
                      "priority": 0, "enabled": true, "templateKey": "basic", "updatedAt": "x", "updatedBy": "root"});
    h.reply("GET", &format!("{R}/rules"), json!([rule]));
    assert_eq!(h.call("risk_rules", json!({"rule_id": 8})).await["key"], "dc_ip");
    h.call("risk_save_rule", json!({"rule_id": 8, "mode": "enforce", "decision": ""})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", format!("{R}/rules/8").as_str()));
    assert_eq!(
        req.body(),
        json!({"id": 8, "scene": "login", "key": "dc_ip", "name": "机房", "expr": "geo.datacenter", "score": 20,
               "mode": "enforce", "priority": 0, "enabled": true, "templateKey": "basic", "decision": ""})
    );
    assert!(h.call_error("risk_save_rule", json!({"rule_id": 9, "score": 1})).await.contains("没有规则"));
    assert!(h.call_error("risk_rules", json!({"rule_id": 9})).await.contains("没有规则"));
}

#[tokio::test]
async fn save_cep_pattern_merges() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{R}/cep/patterns"),
        json!([{"key": "burst", "name": "撞库", "enabled": true, "keyBy": "ip", "steps": [{"name": "a", "events": ["login.fail"], "times": 5}],
                "withinSeconds": 60, "severity": "high", "actions": [], "updatedAt": "x"}]),
    );
    h.call(
        "risk_save_cep_pattern",
        json!({"pattern": "burst", "enabled": false, "actions": [{"kind": "list_add", "target": "ip", "listKind": "block", "durationSeconds": 3600}]}),
    )
    .await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", format!("{R}/cep/patterns/burst").as_str()));
    assert_eq!(
        req.body(),
        json!({"key": "burst", "name": "撞库", "enabled": false, "keyBy": "ip", "steps": [{"name": "a", "events": ["login.fail"], "times": 5}],
               "withinSeconds": 60, "severity": "high", "actions": [{"kind": "list_add", "target": "ip", "listKind": "block", "durationSeconds": 3600}]})
    );
}

#[tokio::test]
async fn update_model_keeps_description() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{R}/models"), json!([{"key": "fraud", "name": "欺诈", "description": "旧说明"}]));
    h.call("risk_update_model", json!({"model": "fraud", "name": "支付欺诈"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("PUT", format!("{R}/models/fraud").as_str()));
    assert_eq!(req.body(), json!({"name": "支付欺诈", "description": "旧说明"}));
}

#[tokio::test]
async fn app_key_resolves_through_whoami() {
    let h = Harness::new().await;
    h.call("risk_cases", json!({"app": "demo"})).await;
    assert_eq!(h.requests()[0].path, "/api/admin/mcp/whoami");
    assert_eq!(h.last().query["app"], "42");
    let text = h.call_error("risk_cases", json!({"app": "nope"})).await;
    assert!(text.contains("nope"), "{text}");
}

#[tokio::test]
async fn precondition_errors_send_nothing() {
    let h = Harness::new().await;
    assert!(h.call_error("risk_scenes", json!({"bundle": true})).await.contains("scene"));
    assert!(h.call_error("risk_releases", json!({})).await.contains("release_id"));
    assert!(h.call_error("risk_publish", json!({"scene": "login", "mode": "canary"})).await.contains("canary_percent"));
    assert!(h.call_error("risk_set_traffic", json!({"scene": "login"})).await.contains("之一"));
    assert!(h.call_error("risk_features", json!({"sql": true})).await.contains("feature"));
    assert!(h.call_error("risk_save_rule", json!({"name": "x"})).await.contains("scene / key / expr"));
    assert!(h.call_error("risk_save_scene", json!({"scene": "login"})).await.contains("没有要修改"));
    assert!(h.call_error("risk_save_rule", json!({"rule_id": 1})).await.contains("没有要修改"));
    assert!(h.call_error("risk_update_model", json!({"model": "m"})).await.contains("没有要修改"));
    assert!(h.call_error("risk_save_cep_pattern", json!({"pattern": "p"})).await.contains("没有要修改"));
    assert!(
        h.call_error("risk_review_case", json!({"case_id": 1, "verdict": "approve", "dispose_targets": ["ip"]}))
            .await
            .contains("reject")
    );
    assert!(
        h.call_error("risk_review_case", json!({"case_id": 1, "verdict": "reject", "dispose_kind": "block"}))
            .await
            .contains("dispose_targets")
    );
    assert!(h.call_error("risk_dispose", json!({"targets": ["ip"]})).await.contains("user_id"));
    assert!(h.call_error("risk_graph", json!({"entity_type": "ip"})).await.contains("value"));
    assert!(h.call_error("risk_graph", json!({})).await.contains("user_id"));
    assert!(
        h.call_error("risk_save_geo_fence", json!({"name": "x", "mode": "deny", "center_lat": 1.0}))
            .await
            .contains("fence")
    );
    assert!(h.call_error("risk_preview_geo_fence", json!({"name": "x", "mode": "deny"})).await.contains("fence"));
    h.call_error("risk_add_list", json!({"list_type": "ip", "values": [], "kind": "block"})).await;
    h.call_error("risk_add_list", json!({"list_type": "nope", "values": ["1"], "kind": "block"})).await;
    h.call_error("risk_dispose", json!({"targets": ["nope"], "ip": "1.1.1.1"})).await;
    assert!(h.requests().is_empty());
}

#[tokio::test]
async fn backend_error_becomes_tool_error() {
    let h = Harness::new().await;
    h.reply_error("POST", &format!("{R}/scenes/login/publish"), 403, 40313, "仅超级管理员可管理风控配置");
    let text = h.call_error("risk_publish", json!({"scene": "login"})).await;
    assert!(text.contains("40313") && text.contains("超级管理员"), "{text}");
    h.reply_error("POST", &format!("{F}/bans"), 400, 40313, "仅超级管理员可管理 IP 封禁");
    let text = h.call_error("risk_ban_ip", json!({"ip": "6.6.6.6"})).await;
    assert!(text.contains("40313") && text.contains("超级管理员"), "{text}");
}

#[tokio::test]
async fn firewall_save_exclusion_needs_rule_or_tag() {
    let h = Harness::new().await;
    assert!(
        h.call_error("risk_firewall_save_exclusion", json!({"name": "空", "path": "/a"}))
            .await
            .contains("rule_ids 与 tags")
    );
}

#[tokio::test]
async fn firewall_catalog_filters_client_side() {
    let h = Harness::new().await;
    h.reply(
        "GET",
        &format!("{F}/catalog"),
        json!({"version": "4.25.0", "groups": [], "totalRules": 3, "activeRules": 2, "rules": [
            {"id": 942100, "group": "942", "message": "SQL Injection Attack Detected via libinjection", "active": true},
            {"id": 941100, "group": "941", "message": "XSS Attack Detected via libinjection", "active": true},
            {"id": 942430, "group": "942", "message": "Restricted SQL Character Anomaly", "active": false},
        ]}),
    );
    let result = h.call("risk_firewall_catalog", json!({"group": "942", "active_only": true})).await;
    assert_eq!(result["matched"], 1);
    assert_eq!(result["rules"][0]["id"], 942100);
}

#[tokio::test]
async fn unban_ips_by_filter_confirms_count() {
    let h = Harness::new().await;
    h.reply("GET", &format!("{F}/bans/count"), json!({"total": 7}));
    h.call("risk_unban_ips", json!({"source": "risk", "note": "清理"})).await;
    let req = h.last();
    assert_eq!((req.method.as_str(), req.path.as_str()), ("POST", format!("{F}/bans/unban").as_str()));
    assert_eq!(req.body(), json!({"filter": {"source": "risk", "status": "active"}, "expected": 7, "note": "清理"}));
    let count_req = h.find("GET", &format!("{F}/bans/count"));
    let expected: BTreeMap<String, String> =
        [("source", "risk"), ("status", "active")].iter().map(|(k, v)| (k.to_string(), v.to_string())).collect();
    assert_eq!(count_req.query, expected);
}

#[tokio::test]
async fn unban_ips_refuses_unfiltered() {
    let h = Harness::new().await;
    assert!(h.call_error("risk_unban_ips", json!({})).await.contains("至少要给一个条件"));
}
