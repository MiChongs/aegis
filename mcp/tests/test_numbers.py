"""用户号码模块。"""

from __future__ import annotations

BASE = "/api/admin/apps/demo/numbers"

CURRENT = {
    "enabled": True, "minLength": 5, "maxLength": 12, "defaultLength": 9, "selfPick": True, "cooldownDays": 7,
    "boostHours": 12, "freezeDays": 90, "drawCandidates": 6, "drawHoldMinutes": 15, "drawWeights": [70, 20, 7, 2.5, 0.5],
    "luckSpread": 0.3, "luckSupreme": True, "patternTiers": {"mirror": 1, "aabb": -1},
    "updatedBy": "admin", "updatedAt": "2026-11-20T00:00:00Z",
}


async def test_reads(backend, call):
    for tool, path in (("numbers_catalog", "/catalog"), ("numbers_overview", "/overview"), ("numbers_settings", "/settings")):
        await call(tool, {"app": "demo"})
        assert (backend.last().method, backend.last().path) == ("GET", BASE + path)
    await call("numbers_inspect", {"app": "demo", "number": "88888"})
    assert (backend.last().path, backend.last().query) == (f"{BASE}/inspect", {"number": "88888"})
    await call("numbers_user", {"app": "demo", "user_id": 7})
    assert backend.last().path == f"{BASE}/users/7"


async def test_lists(backend, call):
    await call("numbers_history", {"app": "demo", "user_id": 7, "page": 2})
    assert (backend.last().path, backend.last().query) == (f"{BASE}/history", {"userId": "7", "page": "2", "limit": "20"})
    await call("numbers_ledger", {"app": "demo", "kind": "ticket"})
    assert (backend.last().path, backend.last().query) == (f"{BASE}/ledger", {"kind": "ticket", "page": "1", "limit": "20"})
    await call("numbers_draws", {"app": "demo"})
    assert (backend.last().path, backend.last().query) == (f"{BASE}/draws", {"page": "1", "limit": "20"})
    await call("numbers_holds", {"app": "demo", "kind": "reserved", "limit": 50})
    assert (backend.last().path, backend.last().query) == (f"{BASE}/holds", {"kind": "reserved", "page": "1", "limit": "50"})


async def test_inspect_rejects_bad_number(call_error):
    await call_error("numbers_inspect", {"app": "demo", "number": "12a"})
    await call_error("numbers_inspect", {"app": "demo", "number": ""})
    await call_error("numbers_inspect", {"app": "demo", "number": "1234567890123"})


async def test_inspect_accepts_short_and_leading_zero_numbers(backend, call):
    # 首位为 0 的号原样传：「007」不是「7」
    for number in ("8", "66", "520", "1314", "0", "007", "012345678901"):
        await call("numbers_inspect", {"app": "demo", "number": number})
        assert backend.last().query == {"number": number}


async def test_save_settings_merges_current(backend, call, call_error):
    backend.reply("GET", f"{BASE}/settings", CURRENT)
    await call("numbers_save_settings", {"app": "demo", "cooldown_days": 0, "self_pick": False,
                                         "pattern_tiers": {"mirror": None, "len7": 4, "aabb": 1}})
    req = backend.find("PUT", f"{BASE}/settings")
    assert req.json["cooldownDays"] == 0 and req.json["selfPick"] is False
    assert req.json["freezeDays"] == 90 and req.json["drawWeights"] == [70, 20, 7, 2.5, 0.5]
    assert req.json["boostHours"] == 12, "整份保存时不能丢掉冷却加速卡的设置"
    assert req.json["patternTiers"] == {"len7": 4, "aabb": 1}
    assert "updatedBy" not in req.json and "updatedAt" not in req.json

    await call("numbers_save_settings", {"app": "demo", "draw_weights": [60, 25, 10, 4, 1]})
    req = backend.last()
    assert req.json["drawWeights"] == [60, 25, 10, 4, 1] and req.json["patternTiers"] == {"mirror": 1, "aabb": -1}

    await call("numbers_save_settings", {"app": "demo", "pattern_tiers": {"mirror": None, "aabb": None}})
    assert "patternTiers" not in backend.last().json

    await call("numbers_save_settings", {"app": "demo", "leading_zero": "admin"})
    assert backend.last().json["leadingZero"] == "admin" and backend.last().json["cooldownDays"] == 7
    await call_error("numbers_save_settings", {"app": "demo", "leading_zero": "maybe"})

    await call("numbers_save_settings", {"app": "demo", "boost_hours": 0})
    assert backend.last().json["boostHours"] == 0 and backend.last().json["cooldownDays"] == 7
    await call_error("numbers_save_settings", {"app": "demo", "boost_hours": 9000})

    await call_error("numbers_save_settings", {"app": "demo"})
    await call_error("numbers_save_settings", {"app": "demo", "pattern_tiers": {"mirror": 7}})
    await call_error("numbers_save_settings", {"app": "demo", "draw_weights": [1, 2, 3]})


async def test_preview_odds(backend, call):
    backend.reply("GET", f"{BASE}/settings", CURRENT)
    await call("numbers_preview_odds", {"app": "demo", "luck": 1.5, "luck_spread": 0.5})
    req = backend.find("POST", f"{BASE}/settings/odds")
    assert req.json["luck"] == 1.5
    assert req.json["settings"]["luckSpread"] == 0.5 and req.json["settings"]["drawCandidates"] == 6


async def test_assign_rollback(backend, call, call_error):
    await call("numbers_assign", {"app": "demo", "user_id": 7, "number": "520520", "force": True, "note": "活动奖励"})
    req = backend.last()
    assert (req.method, req.path, req.json) == ("POST", f"{BASE}/users/7/assign", {"number": "520520", "force": True, "note": "活动奖励"})
    await call("numbers_assign", {"app": "demo", "user_id": 7, "number": "123456789"})
    assert backend.last().json == {"number": "123456789", "force": False}
    await call("numbers_rollback", {"app": "demo", "user_id": 7, "history_id": 3})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/users/7/rollback", {"historyId": 3})
    await call_error("numbers_rollback", {"app": "demo", "user_id": 7, "history_id": 0})


async def test_assign_error_passthrough(backend, call_error):
    backend.reply("POST", f"{BASE}/users/7/assign", code=42982, status=409, message="号码已被使用")
    assert "42982" in await call_error("numbers_assign", {"app": "demo", "user_id": 7, "number": "88888"})


async def test_adjust_rights(backend, call, call_error):
    await call("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "ticket", "level": 3, "delta": 2, "note": "补发"})
    req = backend.last()
    assert (req.path, req.json) == (f"{BASE}/users/7/rights", {"kind": "ticket", "level": 3, "delta": 2, "note": "补发"})
    await call("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "draw", "delta": -1})
    assert backend.last().json == {"kind": "draw", "level": 0, "delta": -1}
    await call("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "boost", "delta": 2})
    assert backend.last().json == {"kind": "boost", "level": 0, "delta": 2}
    await call_error("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "change", "delta": 0})
    await call_error("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "ticket", "delta": 1})
    await call_error("numbers_adjust_rights", {"app": "demo", "user_id": 7, "kind": "change", "level": 2, "delta": 1})


async def test_reserve_release(backend, call, call_error):
    await call("numbers_reserve", {"app": "demo", "numbers": ["88888", "66666"], "note": "预留",
                                   "expires_at": "2027-01-01T00:00:00+08:00"})
    req = backend.last()
    assert (req.method, req.path, req.json) == ("POST", f"{BASE}/holds", {
        "numbers": ["88888", "66666"], "note": "预留", "expiresAt": "2027-01-01T00:00:00+08:00",
    })
    await call("numbers_reserve", {"app": "demo", "numbers": ["99999"]})
    assert backend.last().json == {"numbers": ["99999"]}
    await call_error("numbers_reserve", {"app": "demo", "numbers": []})
    await call_error("numbers_reserve", {"app": "demo", "numbers": ["09a9"]})
    await call("numbers_reserve", {"app": "demo", "numbers": ["0999"]})
    assert backend.last().json == {"numbers": ["0999"]}, "首位为 0 的号原样传"
    await call("numbers_release", {"app": "demo", "number": "88888"})
    assert (backend.last().method, backend.last().path) == ("DELETE", f"{BASE}/holds/88888")


async def test_annotations(mcp):
    tools = {tool.name: tool for tool in await mcp.list_tools()}
    for name in ("numbers_assign", "numbers_rollback", "numbers_adjust_rights", "numbers_release"):
        assert tools[name].annotations.destructive_hint is True, name
    for name in ("numbers_save_settings", "numbers_reserve", "numbers_preview_odds"):
        assert tools[name].annotations.read_only_hint is False and tools[name].annotations.idempotent_hint is True, name
    assert tools["numbers_overview"].annotations.read_only_hint is True


async def test_reward_types_include_number_rights(mcp):
    import json

    tools = {tool.name: tool for tool in await mcp.list_tools()}
    for name in ("cardkey_generate", "store_create_item", "invite_update_settings"):
        schema = json.dumps(tools[name].input_schema, ensure_ascii=False)
        for kind in ("number_change", "number_ticket", "number_draw", "number_boost"):
            assert kind in schema, f"{name} 缺少 {kind}"


RULES = [
    {"id": "svip4", "name": "SVIP 四位", "enabled": True, "exclusive": True,
     "match": {"kind": "template", "template": "AABB", "anchor": "full", "lengths": [4]},
     "access": [{"audience": "tier", "tierId": 12, "pick": True, "draw": False, "cost": {"kind": "free"}}],
     "retention": {"mode": "reclaim", "graceDays": 3}},
    {"id": "tail88", "name": "尾号 88", "enabled": True, "exclusive": False,
     "match": {"kind": "tail", "values": ["88"]}, "access": [], "retention": {"mode": "inherit"}},
]
WITH_RULES = {**CURRENT, "rules": RULES, "short": {"enabled": True, "lengths": [4], "grant": False, "quotas": [0, 0, 0, 0]},
              "profiles": [], "retention": {"mode": "keep"}}


async def test_save_settings_keeps_rules(backend, call):
    backend.reply("GET", f"{BASE}/settings", WITH_RULES)
    await call("numbers_save_settings", {"app": "demo", "cooldown_days": 3})
    req = backend.find("PUT", f"{BASE}/settings")
    assert req.json["rules"] == RULES and req.json["short"]["lengths"] == [4], "整份保存时不能丢掉号码规则与短号设置"


async def test_rule_crud(backend, call, call_error):
    backend.reply("GET", f"{BASE}/settings", WITH_RULES)
    await call("numbers_upsert_rule", {"app": "demo", "rule": {"name": "生日号", "enabled": True,
                                       "match": {"kind": "birthday", "format": "mmdd"}, "access": []}, "position": 1})
    rules = backend.last().json["rules"]
    assert [r.get("id") for r in rules] == [None, "svip4", "tail88"] and rules[0]["name"] == "生日号"

    await call("numbers_upsert_rule", {"app": "demo", "rule": {"id": "tail88", "name": "尾号 88 改"}})
    rules = backend.last().json["rules"]
    assert [r["id"] for r in rules] == ["svip4", "tail88"] and rules[1]["name"] == "尾号 88 改" and rules[1]["match"]["values"] == ["88"]

    await call("numbers_move_rule", {"app": "demo", "rule_id": "tail88", "position": 1})
    assert [r["id"] for r in backend.last().json["rules"]] == ["tail88", "svip4"]
    await call("numbers_set_rule_enabled", {"app": "demo", "rule_id": "svip4", "enabled": False})
    assert backend.last().json["rules"][0]["enabled"] is False
    await call("numbers_delete_rule", {"app": "demo", "rule_id": "svip4"})
    assert [r["id"] for r in backend.last().json["rules"]] == ["tail88"]
    await call_error("numbers_delete_rule", {"app": "demo", "rule_id": "missing"})

    await call("numbers_save_rule_settings", {"app": "demo", "short_lengths": [3, 4], "short_quotas": [0, 0, 10, 100],
                                              "retention_mode": "reclaim", "retention_grace_days": 7})
    req = backend.last()
    assert req.json["short"] == {"enabled": True, "lengths": [3, 4], "grant": False, "quotas": [0, 0, 10, 100]}
    assert req.json["retention"] == {"mode": "reclaim", "graceDays": 7} and req.json["rules"] == RULES
    await call_error("numbers_save_rule_settings", {"app": "demo"})


async def test_rule_reads_and_admin_actions(backend, call):
    backend.reply("GET", f"{BASE}/settings", WITH_RULES)
    result = await call("numbers_rules", {"app": "demo"})
    assert result is not None
    await call("numbers_preview_rules", {"app": "demo", "number": "8899", "user_id": 7})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/settings/preview", {"number": "8899", "userId": 7})
    await call("numbers_preview_rules", {"app": "demo", "rules": []})
    assert backend.last().json["settings"]["rules"] == [] and backend.last().json["settings"]["cooldownDays"] == 7
    for tool, path in (("numbers_rule_stats", "/rules/stats"), ("numbers_inventory", "/inventory")):
        await call(tool, {"app": "demo"})
        assert (backend.last().method, backend.last().path) == ("GET", BASE + path)
    await call("numbers_settings_log", {"app": "demo", "page": 2})
    assert backend.last().query == {"page": "2", "limit": "20"}
    await call("numbers_reserve_bulk", {"app": "demo", "lengths": [3], "note": "预留"})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/holds/bulk", {"lengths": [3], "note": "预留"})
    await call("numbers_sweep_retention", {"app": "demo"})
    assert backend.last().path == f"{BASE}/retention/sweep"
    await call("numbers_reclaim", {"app": "demo", "user_id": 7, "note": "违规"})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/users/7/reclaim", {"note": "违规"})
    await call("numbers_reset_cooldown", {"app": "demo", "user_id": 7})
    assert backend.last().path == f"{BASE}/users/7/cooldown/reset"
    await call("numbers_exempt_retention", {"app": "demo", "user_id": 7})
    assert backend.last().path == f"{BASE}/users/7/retention/exempt"


async def test_applications(backend, call, call_error):
    await call("numbers_applications", {"app": "demo", "status": "pending", "keyword": "520"})
    assert (backend.last().method, backend.last().path, backend.last().query) == (
        "GET", f"{BASE}/applications", {"status": "pending", "q": "520", "page": "1", "limit": "20"})
    await call("numbers_applications", {"app": "demo"})
    assert backend.last().query == {"page": "1", "limit": "20"}
    await call("numbers_approve_application", {"app": "demo", "application_id": 12})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/applications/12/approve", {})
    await call("numbers_reject_application", {"app": "demo", "application_id": 12, "reason": "号码保留自用"})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/applications/12/reject", {"note": "号码保留自用"})
    await call_error("numbers_reject_application", {"app": "demo", "application_id": 12, "reason": ""})
    await call("numbers_batch_applications", {"app": "demo", "ids": [1, 2], "action": "approve"})
    assert (backend.last().path, backend.last().json) == (f"{BASE}/applications/batch", {"ids": [1, 2], "action": "approve"})
    await call_error("numbers_batch_applications", {"app": "demo", "ids": [1], "action": "reject", "note": " "})


async def test_save_apply_settings(backend, call):
    backend.reply("GET", f"{BASE}/settings", {**CURRENT, "short": {"enabled": False, "lengths": [], "grant": False, "quotas": [0, 0, 0, 0],
                                                                  "apply": {"enabled": False, "lengths": [1, 2, 3, 4], "holdDays": 7, "rejectCooldownHours": 24}}})
    await call("numbers_save_rule_settings", {"app": "demo", "apply_enabled": True, "apply_lengths": [3, 4], "apply_hold_days": 3})
    sent = backend.last().json
    assert backend.last().method == "PUT"
    assert sent["short"]["apply"] == {"enabled": True, "lengths": [3, 4], "holdDays": 3, "rejectCooldownHours": 24}
    assert sent["short"]["enabled"] is False and sent["cooldownDays"] == 7


async def test_save_apply_audience(backend, call):
    backend.reply("GET", f"{BASE}/settings", {**CURRENT, "short": {"enabled": False, "lengths": [], "grant": False, "quotas": [0, 0, 0, 0],
                                                                  "apply": {"enabled": True, "lengths": [1, 2, 3, 4], "holdDays": 7,
                                                                            "rejectCooldownHours": 24, "audience": "tier", "tierId": 2}}})
    await call("numbers_save_rule_settings", {"app": "demo", "apply_audience": "member"})
    assert backend.last().json["short"]["apply"] == {"enabled": True, "lengths": [1, 2, 3, 4], "holdDays": 7,
                                                     "rejectCooldownHours": 24, "audience": "member"}
    await call("numbers_save_rule_settings", {"app": "demo", "apply_audience": "tier", "apply_tier_id": 5})
    assert backend.last().json["short"]["apply"]["audience"] == "tier"
    assert backend.last().json["short"]["apply"]["tierId"] == 5
