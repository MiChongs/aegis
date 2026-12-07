"""用户号码：总览、目录、设置（只改给的字段）与概率试算、号码规则（会员档位的号码尾数档位）的增删改排与预览、
短号与档位方案、库存与按规则统计、设置改动日志、查号、用户号码页、指定 / 收回 / 回滚号码、结束冷却、豁免保留策略、
权益调整、换号记录、权益流水、摇号单、占用与保留号（含按位数批量保留短号）、短号申请的审核（列表、发放、不发放、批量）。

号码是按应用唯一的 1–12 位纯数字（1–4 位是短号，要应用开放并由号码规则授权），展示与查找用，与终生不变的对外 ID
是两层身份，契约见 docs/user-number.md。
权限：读与规则预览需要 app:number:read；改设置与规则、试算概率、保留号、立即巡检需要 app:number:write；放出占用需要
app:number:delete；指定、收回、回滚号码、结束冷却、豁免、调整权益、审核短号申请需要 app:number:grant。
"""

from __future__ import annotations

from typing import Annotated, Any, Literal

from fastmcp import FastMCP
from fastmcp.exceptions import ToolError
from pydantic import Field

from ..core import DELETE, DESTRUCTIVE, GET, POST, PUT, READ, WRITE, AppRef, IsoTime, Limit, Page, UserID, body, q

NAMESPACE = "numbers"
server = FastMCP("numbers")

B = "/api/admin/apps/:appkey/numbers"
CATALOG = GET(f"{B}/catalog")
OVERVIEW = GET(f"{B}/overview")
SETTINGS = GET(f"{B}/settings")
SETTINGS_SAVE = PUT(f"{B}/settings")
ODDS = POST(f"{B}/settings/odds")
INSPECT = GET(f"{B}/inspect")
USER = GET(f"{B}/users/:userId")
ASSIGN = POST(f"{B}/users/:userId/assign")
ROLLBACK = POST(f"{B}/users/:userId/rollback")
RIGHTS = POST(f"{B}/users/:userId/rights")
HISTORY = GET(f"{B}/history")
LEDGER = GET(f"{B}/ledger")
DRAWS = GET(f"{B}/draws")
HOLDS = GET(f"{B}/holds")
RESERVE = POST(f"{B}/holds")
RELEASE = DELETE(f"{B}/holds/:number")
RESERVE_BULK = POST(f"{B}/holds/bulk")
PREVIEW = POST(f"{B}/settings/preview")
SETTINGS_LOG = GET(f"{B}/settings/log")
RULE_STATS = GET(f"{B}/rules/stats")
INVENTORY = GET(f"{B}/inventory")
SWEEP = POST(f"{B}/retention/sweep")
RECLAIM = POST(f"{B}/users/:userId/reclaim")
COOLDOWN_RESET = POST(f"{B}/users/:userId/cooldown/reset")
RETENTION_EXEMPT = POST(f"{B}/users/:userId/retention/exempt")
APPLICATIONS = GET(f"{B}/applications")
APPLICATION_APPROVE = POST(f"{B}/applications/:applicationId/approve")
APPLICATION_REJECT = POST(f"{B}/applications/:applicationId/reject")
APPLICATIONS_BATCH = POST(f"{B}/applications/batch")

NUMBER_PATTERN = r"^[0-9]{1,12}$"
Number = Annotated[str, Field(pattern=NUMBER_PATTERN, description="号码：1–12 位纯数字字符串，首位可以是 0（「007」与「7」是两个号；1–4 位是短号）。一律用字符串传，前导零不能丢")]
OptionalUser = Annotated[int | None, Field(gt=0, description="只看这个用户（管理端用户 ID），留空为全部")]
RightKind = Literal["change", "ticket", "draw", "boost"]
HoldKind = Literal["reserved", "frozen", "candidate", "apply"]

TIERS_HELP = "等级：0 普通 / 1 精品 / 2 稀有 / 3 传说 / 4 至尊"
PATTERN_KEYS = (
    "all_same 全同号 / len1–len4 一到四位号 / len5 五位号 / len6 六位号 / len7 七位号 / leopard5 豹子号 / mirror 对称号 / run4 四连号 / "
    "straight4 顺子号 / year_tail 年份尾号 / run3_tail 尾号三连 / aabb / abab / leading_zero 零字头号 / lucky_tail 吉利尾号"
)

# 工具参数名 → 后端 Settings 字段名
_SETTING_FIELDS = {
    "enabled": "enabled", "min_length": "minLength", "max_length": "maxLength", "default_length": "defaultLength",
    "self_pick": "selfPick", "cooldown_days": "cooldownDays", "boost_hours": "boostHours", "freeze_days": "freezeDays",
    "draw_candidates": "drawCandidates", "draw_hold_minutes": "drawHoldMinutes", "draw_weights": "drawWeights",
    "luck_spread": "luckSpread", "luck_supreme": "luckSupreme", "leading_zero": "leadingZero",
}
# 规则、短号、档位方案、默认保留策略都是整份设置的一部分：整份保存时必须原样带上，否则会被清掉
_SETTING_KEYS = (*_SETTING_FIELDS.values(), "patternTiers", "short", "rules", "profiles", "retention")

Weights = Annotated[
    list[Annotated[float, Field(ge=0)]] | None,
    Field(min_length=5, max_length=5, description="摇号里各级的基础权重，按等级 0–4 依次给 5 个非负数（默认 70 / 20 / 7 / 2.5 / 0.5）；非普通级会乘以今日号运"),
]
PatternTiers = Annotated[
    dict[str, int | None] | None,
    Field(description=f"规律等级覆盖：{{规律键: 等级 0–4，-1 停用，null 恢复默认}}，只改给出的键。规律键：{PATTERN_KEYS}"),
]


def _settings_body(current: dict[str, Any] | None) -> dict[str, Any]:
    """后端 Settings 只取可写字段（去掉 updatedBy / updatedAt）。"""
    current = current or {}
    return {key: current[key] for key in _SETTING_KEYS if key in current}


def _merge_settings(current: dict[str, Any] | None, values: dict[str, Any], pattern_tiers: dict[str, int | None] | None) -> dict[str, Any]:
    merged = _settings_body(current)
    for name, value in values.items():
        if value is not None:
            merged[_SETTING_FIELDS[name]] = value
    if pattern_tiers:
        tiers = dict(merged.get("patternTiers") or {})
        for key, tier in pattern_tiers.items():
            if tier is None:
                tiers.pop(key, None)
            elif tier == -1 or 0 <= tier <= 4:
                tiers[key] = tier
            else:
                raise ToolError(f"规律 {key} 的等级须为 0–4 或 -1（停用），实际 {tier}")
        merged["patternTiers"] = tiers or None
        if merged["patternTiers"] is None:
            merged.pop("patternTiers")
    return merged


# ── 目录、总览与设置 ──

@server.tool(**READ("numbers"))
async def catalog(app: AppRef) -> Any:
    """号码目录：五个等级（名称与建议主色）、规律（带本应用生效的等级）、权益种类、流水来源与设置边界。改设置前先看它。"""
    return await CATALOG(appkey=app)


@server.tool(**READ("numbers"))
async def overview(app: AppRef) -> Any:
    """号码总览：用户数、各级号码数、今日与近 7 天换号、今日摇号、打开的摇号单、各类占用数（保留 / 冻结 / 候选）、未用的权益合计。"""
    return await OVERVIEW(appkey=app)


@server.tool(**READ("numbers"))
async def settings(app: AppRef) -> Any:
    """应用的号码设置：开关、可换位数范围、默认位数、是否允许自选、换号冷却与冷却加速卡每张缩短的小时数、旧号冻结、摇号候选数与锁定时长、各级权重、号运、规律等级覆盖。"""
    return await SETTINGS(appkey=app)


@server.tool(**WRITE("numbers", idempotent=True))
async def save_settings(
    app: AppRef,
    enabled: Annotated[bool | None, Field(description="开放换号与摇号；关闭时号码照常发、照常展示，只关掉更换入口")] = None,
    min_length: Annotated[int | None, Field(ge=5, le=12, description="用户能换到的最短位数（5–12）")] = None,
    max_length: Annotated[int | None, Field(ge=5, le=12, description="用户能换到的最长位数（5–12）")] = None,
    default_length: Annotated[int | None, Field(ge=8, le=12, description="新用户默认发的普通号位数（8–12，只影响之后建的号）")] = None,
    self_pick: Annotated[bool | None, Field(description="允许用改号卡 / 靓号券自选；关闭时只能摇号")] = None,
    cooldown_days: Annotated[int | None, Field(ge=0, le=365, description="两次换号之间至少隔几天（0 不限；管理员指定不受限）")] = None,
    boost_hours: Annotated[int | None, Field(ge=0, le=8760, description="一张冷却加速卡缩短几小时冷却（0 为一张直接结束冷却，默认 0）")] = None,
    freeze_days: Annotated[int | None, Field(ge=0, le=3650, description="换下来的旧号冻结几天（0 立即放出；冻结期内原主人可免费换回）")] = None,
    draw_candidates: Annotated[int | None, Field(ge=1, le=12, description="一次摇几个候选号（1–12）")] = None,
    draw_hold_minutes: Annotated[int | None, Field(ge=1, le=120, description="候选号锁定几分钟（1–120），过期作废、次数不退")] = None,
    draw_weights: Weights = None,
    luck_spread: Annotated[float | None, Field(ge=0, le=2, description="号运差异 σ（0 关闭号运，默认 0.3）")] = None,
    luck_supreme: Annotated[bool | None, Field(description="号运叠加抽奖设置里的应用级至尊加成")] = None,
    leading_zero: Annotated[
        Literal["allow", "admin", "deny"] | None,
        Field(description="首位为 0 的号码（含一位的 0）：allow 用户能自选与摇到（按「零字头」规律 leading_zero 的等级，默认精品）、admin 只能由管理员指定、deny 谁都拿不到。默认号的首位永远不是 0"),
    ] = None,
    pattern_tiers: PatternTiers = None,
) -> Any:
    """修改号码设置：只传要改的字段，工具先读当前设置、合并后整份保存。

    改摇号权重、号运或规律等级会影响之后所有用户的摇号概率与靓号判定（已换上的号不受影响），可先用 numbers_preview_odds 试算；执行前向用户复述改动。
    """
    values = {
        "enabled": enabled, "min_length": min_length, "max_length": max_length, "default_length": default_length,
        "self_pick": self_pick, "cooldown_days": cooldown_days, "boost_hours": boost_hours, "freeze_days": freeze_days,
        "draw_candidates": draw_candidates, "draw_hold_minutes": draw_hold_minutes, "draw_weights": draw_weights,
        "luck_spread": luck_spread, "luck_supreme": luck_supreme, "leading_zero": leading_zero,
    }
    if all(value is None for value in values.values()) and not pattern_tiers:
        raise ToolError("至少给一个要修改的字段")
    current = await SETTINGS(appkey=app)
    return await SETTINGS_SAVE(appkey=app, body=_merge_settings(current, values, pattern_tiers))


@server.tool(**WRITE("numbers", idempotent=True))
async def preview_odds(
    app: AppRef,
    luck: Annotated[float, Field(gt=0, le=10, description="号运系数（1 为平均水平，大于 1 走运）")] = 1,
    draw_weights: Weights = None,
    luck_spread: Annotated[float | None, Field(ge=0, le=2, description="试算用的号运差异 σ")] = None,
    luck_supreme: Annotated[bool | None, Field(description="试算时是否叠加至尊加成")] = None,
) -> Any:
    """试算摇号各级出现概率：以当前设置为底、套上给出的改动（不保存），算某个号运下 0–4 级各自的概率。只算不写。"""
    current = await SETTINGS(appkey=app)
    values = {"draw_weights": draw_weights, "luck_spread": luck_spread, "luck_supreme": luck_supreme}
    return await ODDS(appkey=app, body={"settings": _merge_settings(current, values, None), "luck": luck})


# ── 查询 ──

@server.tool(**READ("numbers"))
async def inspect(app: AppRef, number: Number) -> Any:
    """查一个号码：等级、命中的规律、谁在用、是否被保留 / 冻结 / 锁定为候选。"""
    return await INSPECT(appkey=app, query={"number": number})


@server.tool(name="user", **READ("numbers"))
async def user_numbers(app: AppRef, user_id: UserID) -> Any:
    """一个用户的号码页：当前号码与等级、权益余额（改号卡 / 各级靓号券 / 摇号次数 / 冷却加速卡）、打开的摇号单、冻结中的旧号、最近换号与今日号运。"""
    return await USER(appkey=app, userId=user_id)


@server.tool(**READ("numbers"))
async def history(app: AppRef, user_id: OptionalUser = None, page: Page = 1, limit: Limit = 20) -> Any:
    """换号记录（新的在前）：旧号、新号、等级、来源（change 改号卡 / ticket 靓号券 / draw 摇号 / frozen 换回旧号 / admin 管理员指定 / grant 物品发放 / rollback 回滚）、用掉的权益。

    items[].id 即 numbers_rollback 的 history_id。
    """
    return await HISTORY(appkey=app, query=q(userId=user_id, page=page, limit=limit))


@server.tool(**READ("numbers"))
async def ledger(
    app: AppRef,
    user_id: OptionalUser = None,
    kind: Annotated[Literal["", "change", "ticket", "draw", "boost"], Field(description="权益种类：change 改号卡 / ticket 靓号券 / draw 摇号次数 / boost 冷却加速卡，留空为全部")] = "",
    page: Page = 1,
    limit: Limit = 20,
) -> Any:
    """号码权益流水（新的在前）：每笔发放与使用的变动量、变动后余额、来源（item_grant / level / card_key / points_store / lottery / invite / leaderboard / promo / rewarded_ad / admin / change / draw / boost 用加速卡 / refund）与单号。"""
    return await LEDGER(appkey=app, query=q(userId=user_id, kind=kind, page=page, limit=limit))


@server.tool(**READ("numbers"))
async def draws(app: AppRef, user_id: OptionalUser = None, page: Page = 1, limit: Limit = 20) -> Any:
    """摇号单（新的在前）：候选号与各自等级、当时的号运、状态、选中的号、锁定到期时间。"""
    return await DRAWS(appkey=app, query=q(userId=user_id, page=page, limit=limit))


@server.tool(**READ("numbers"))
async def holds(
    app: AppRef,
    kind: Annotated[Literal["", "reserved", "frozen", "candidate", "apply"], Field(description="reserved 保留号 / frozen 冻结的旧号 / candidate 摇号候选锁定 / apply 短号申请审核中锁定，留空为全部")] = "",
    page: Page = 1,
    limit: Limit = 20,
) -> Any:
    """号码占用列表：保留号、冻结中的旧号（带原主人）、摇号锁定的候选号、短号申请锁定的号，含备注与到期时间。"""
    return await HOLDS(appkey=app, query=q(kind=kind, page=page, limit=limit))


# ── 写操作 ──

@server.tool(**DESTRUCTIVE("numbers"))
async def assign(
    app: AppRef,
    user_id: UserID,
    number: Number,
    force: Annotated[bool, Field(description="允许拿保留号、别人冻结中的旧号与锁定的候选号（仍不能抢别人正在用的号）")] = False,
    note: Annotated[str, Field(max_length=200, description="备注（记入换号记录）")] = "",
) -> Any:
    """给用户指定号码：不扣权益、不看冷却，用户原来的号按冻结天数冻结。

    会立即改掉用户展示与被查找用的号码；force 会占用保留号或别人冻结中的旧号。执行前向用户复述用户、号码与是否 force 并确认；撤销用 numbers_rollback。
    """
    return await ASSIGN(appkey=app, userId=user_id, body=body(number=number, force=force, note=note or None))


@server.tool(**DESTRUCTIVE("numbers"))
async def rollback(
    app: AppRef,
    user_id: UserID,
    history_id: Annotated[int, Field(gt=0, description="换号记录 ID（numbers_history 或 numbers_user 结果里的 id）")],
) -> Any:
    """把用户的号码回到某次换号之前的那个号（强制，不扣权益、不看冷却）。

    当前号码会被换下并冻结，那次换号用掉的权益不退。执行前向用户复述用户与要回到的号码并确认。
    """
    return await ROLLBACK(appkey=app, userId=user_id, body={"historyId": history_id})


@server.tool(**DESTRUCTIVE("numbers"))
async def adjust_rights(
    app: AppRef,
    user_id: UserID,
    kind: Annotated[RightKind, Field(description="change 改号卡 / ticket 靓号券 / draw 摇号次数 / boost 冷却加速卡")],
    delta: Annotated[int, Field(ge=-100000, le=100000, description="正数为发放、负数为扣减（扣到负数会报 42953），不能为 0")],
    level: Annotated[int, Field(ge=0, le=4, description="靓号券等级 1 精品 / 2 稀有 / 3 传说 / 4 至尊；change、draw 与 boost 填 0")] = 0,
    note: Annotated[str, Field(max_length=200, description="原因（记入权益流水）")] = "",
) -> Any:
    """调整一个用户的号码权益余额，返回调整后的全部权益。

    扣减不可撤回（只能再发放补回）：执行前向用户复述种类、等级、数量与原因并确认。
    """
    if delta == 0:
        raise ToolError("delta 不能为 0")
    if kind == "ticket" and not 1 <= level <= 4:
        raise ToolError("靓号券的 level 须为 1–4（1 精品 2 稀有 3 传说 4 至尊）")
    if kind != "ticket" and level != 0:
        raise ToolError(f"{kind} 的 level 须为 0")
    return await RIGHTS(appkey=app, userId=user_id, body=body(kind=kind, level=level, delta=delta, note=note or None))


@server.tool(**WRITE("numbers", idempotent=True))
async def reserve(
    app: AppRef,
    numbers: Annotated[list[Annotated[str, Field(pattern=NUMBER_PATTERN)]], Field(min_length=1, max_length=500, description="要保留的号码（字符串，1–500 个）")],
    note: Annotated[str, Field(max_length=200, description="备注（如 运营活动预留）")] = "",
    expires_at: Annotated[IsoTime, Field(description="到期自动放出（ISO 8601），留空长期保留")] = "",
) -> Any:
    """把一批号码设为保留号：用户自选与摇号都拿不到，只能管理员 force 指定。已有人在用或格式不对的跳过，结果里分 reserved / skipped。"""
    return await RESERVE(appkey=app, body=body(numbers=numbers, note=note or None, expiresAt=expires_at or None))


@server.tool(**DESTRUCTIVE("numbers"))
async def release(app: AppRef, number: Number) -> Any:
    """删掉一条号码占用：保留号放出（之后任何人可自选或摇到）、冻结的旧号提前解除（原主人失去免费换回的机会）、锁定的候选号释放。

    不可撤回：放出后号码可能马上被别人换走。执行前向用户复述号码与占用种类并确认，可先用 numbers_inspect 查看。
    """
    return await RELEASE(appkey=app, number=number)


# ── 号码规则（会员档位的号码尾数档位） ──

RULE_HELP = (
    "规则对象（与后端 usernumber.Rule 同构，camelCase）：id（留空则新建并由后端生成）、name、enabled、"
    "match{kind: length|pattern|tail|prefix|contains|template|birthday|regex, lengths?: [1–12], patterns?: [规律键], "
    "values?: [数字串], template?: 'AABB'（A–Z 同字母同数字、不同字母不同数字，x 任意数字）, anchor?: tail|head|full|any, "
    "format?: mmdd|yymmdd|yyyymmdd, regex?}、tier?（0–4 覆盖等级，省略为不覆盖）、exclusive（独占：命中的号只有对照里的人能拿）、"
    "access[{audience: all|nonmember|member|lifetime|tier, tierId?, pick, draw, drawWeight?, "
    "cost{kind: default|free|right|points, right?: change|ticket|draw, level?, amount?}}]、"
    "retention{mode: inherit|keep|reclaim, graceDays?}、note。"
    "列表顺序就是优先级：对一个人，第一条命中且对他有对照的规则说了算；先遇到命中、独占但对他没有对照的规则则拿不到。"
    "1–4 位短号与普通范围之外的位数，只有所属规则的 match.lengths 明确列出才放行。"
)

RuleBody = Annotated[dict[str, Any], Field(description=RULE_HELP)]
RuleID = Annotated[str, Field(min_length=1, max_length=32, pattern=r"^[A-Za-z0-9_-]+$", description="规则 ID（numbers_rules 结果里的 id）")]


async def _save_rules(app: str, mutate) -> Any:
    current = await SETTINGS(appkey=app)
    body = _settings_body(current)
    rules = list(body.get("rules") or [])
    body["rules"] = mutate(rules)
    return await SETTINGS_SAVE(appkey=app, body=body)


def _rule_index(rules: list[dict[str, Any]], rule_id: str) -> int:
    for index, rule in enumerate(rules):
        if rule.get("id") == rule_id:
            return index
    raise ToolError(f"规则 {rule_id} 不存在，先用 numbers_rules 查看")


@server.tool(**READ("numbers"))
async def rules(app: AppRef) -> Any:
    """号码规则（按优先级排列）连同编辑用的目录：匹配方式、锚定、生日格式、受众（含本应用的会员档位 id 与名称）、花费、保留策略；
    另附短号设置、档位方案（各类人的换号冷却）、默认保留策略。改规则前先看它。"""
    current = await SETTINGS(appkey=app)
    catalog = await CATALOG(appkey=app)
    current = current or {}
    return {
        "rules": current.get("rules") or [],
        "short": current.get("short"),
        "profiles": current.get("profiles") or [],
        "retention": current.get("retention"),
        "catalog": (catalog or {}).get("rules"),
        "patterns": (catalog or {}).get("patterns"),
    }


@server.tool(**WRITE("numbers"))
async def upsert_rule(
    app: AppRef,
    rule: RuleBody,
    position: Annotated[int | None, Field(ge=1, le=100, description="放在第几位（1 为最高优先级）；新建时留空放到最后，修改时留空不动位置")] = None,
) -> Any:
    """新建或修改一条号码规则（按 id 匹配；没有 id 或 id 不存在就新建），返回保存后的整份设置。

    后端保存前会体检：规则写错、或把默认位数的号几乎全部排除（新用户发不出号）会被拒绝。改动会影响用户能自选 / 摇到哪些号、
    花什么，并可能让已持有的号进入收回流程，建议先用 numbers_preview_rules 预览；执行前向用户复述改动。
    """
    def mutate(rules: list[dict[str, Any]]) -> list[dict[str, Any]]:
        rule_id = rule.get("id")
        index = next((i for i, r in enumerate(rules) if rule_id and r.get("id") == rule_id), None)
        if index is None:
            target = len(rules) if position is None else min(position - 1, len(rules))
            rules.insert(target, rule)
            return rules
        merged = {**rules[index], **rule}
        rules.pop(index)
        target = index if position is None else min(position - 1, len(rules))
        rules.insert(target, merged)
        return rules

    return await _save_rules(app, mutate)


@server.tool(**DESTRUCTIVE("numbers"))
async def delete_rule(app: AppRef, rule_id: RuleID) -> Any:
    """删除一条号码规则，返回保存后的整份设置。

    已按这条规则取得的号码不受影响（不再受它的保留策略约束），之后命中它的号改按后面的规则或默认规则判。执行前向用户复述规则名并确认。
    """
    def mutate(rules: list[dict[str, Any]]) -> list[dict[str, Any]]:
        rules.pop(_rule_index(rules, rule_id))
        return rules

    return await _save_rules(app, mutate)


@server.tool(**WRITE("numbers", idempotent=True))
async def move_rule(
    app: AppRef,
    rule_id: RuleID,
    position: Annotated[int, Field(ge=1, le=100, description="移到第几位（1 为最高优先级）")],
) -> Any:
    """调整一条号码规则的优先级（列表顺序），返回保存后的整份设置。"""
    def mutate(rules: list[dict[str, Any]]) -> list[dict[str, Any]]:
        item = rules.pop(_rule_index(rules, rule_id))
        rules.insert(min(position - 1, len(rules)), item)
        return rules

    return await _save_rules(app, mutate)


@server.tool(**WRITE("numbers", idempotent=True))
async def set_rule_enabled(app: AppRef, rule_id: RuleID, enabled: Annotated[bool, Field(description="启用或停用")]) -> Any:
    """启用或停用一条号码规则（停用后它既不判定也不约束保留），返回保存后的整份设置。"""
    def mutate(rules: list[dict[str, Any]]) -> list[dict[str, Any]]:
        rules[_rule_index(rules, rule_id)]["enabled"] = enabled
        return rules

    return await _save_rules(app, mutate)


@server.tool(**WRITE("numbers", idempotent=True))
async def save_rule_settings(
    app: AppRef,
    short_enabled: Annotated[bool | None, Field(description="短号（1–4 位）对用户开放；关闭时只有管理员能指定")] = None,
    short_lengths: Annotated[list[Annotated[int, Field(ge=1, le=4)]] | None, Field(description="开放的短号位数（1–4）")] = None,
    short_grant: Annotated[bool | None, Field(description="物品发放「指定号码」可以发短号")] = None,
    short_quotas: Annotated[list[Annotated[int, Field(ge=0, le=100000)]] | None, Field(min_length=4, max_length=4, description="1–4 位各自最多发给用户几个（0 不限），按位数 1、2、3、4 依次给 4 个数")] = None,
    profiles: Annotated[list[dict[str, Any]] | None, Field(description="档位方案（整份替换）：[{audience: all|nonmember|member|lifetime|tier, tierId?, cooldownDays: 0–365}]，一个人命中多条取最短的冷却")] = None,
    retention_mode: Annotated[Literal["keep", "reclaim"] | None, Field(description="默认保留策略：keep 失去资格后照常持有 / reclaim 宽限期后收回成普通号（规则上写 inherit 的跟随它）")] = None,
    retention_grace_days: Annotated[int | None, Field(ge=0, le=3650, description="默认宽限天数（reclaim 时有效）")] = None,
    apply_enabled: Annotated[bool | None, Field(description="开放短号申请：用户在号码页提交、管理员在意见反馈的「短号申请」里发放（与 short_enabled 互相独立）")] = None,
    apply_lengths: Annotated[list[Annotated[int, Field(ge=1, le=4)]] | None, Field(description="开放申请的短号位数（1–4）")] = None,
    apply_hold_days: Annotated[int | None, Field(ge=1, le=30, description="提交后号码锁定几天，到期没处理自动过期、号码放出")] = None,
    apply_reject_cooldown_hours: Annotated[int | None, Field(ge=0, le=720, description="不发放后隔几小时才能再申请（0 不限）")] = None,
    apply_audience: Annotated[Literal["all", "nonmember", "member", "lifetime", "tier"] | None, Field(description="谁能申请短号（缺省所有人）；tier 要同时给 apply_tier_id。不在其中的用户看不到申请入口、提交被拒")] = None,
    apply_tier_id: Annotated[int | None, Field(gt=0, description="apply_audience 为 tier 时的会员档位 ID（vip_tiers 可查）")] = None,
) -> Any:
    """修改短号设置、短号申请、档位方案与默认保留策略（只改给出的项），返回保存后的整份设置。执行前向用户复述改动。"""
    current = await SETTINGS(appkey=app)
    body = _settings_body(current)
    short = dict(body.get("short") or {})
    for key, value in (("enabled", short_enabled), ("lengths", short_lengths), ("grant", short_grant), ("quotas", short_quotas)):
        if value is not None:
            short[key] = value
    apply = dict(short.get("apply") or {})
    for key, value in (("enabled", apply_enabled), ("lengths", apply_lengths), ("holdDays", apply_hold_days),
                       ("rejectCooldownHours", apply_reject_cooldown_hours), ("audience", apply_audience)):
        if value is not None:
            apply[key] = value
    if apply_audience is not None and apply_audience != "tier":
        apply.pop("tierId", None)
    if apply_tier_id is not None:
        apply["tierId"] = apply_tier_id
    if apply:
        short["apply"] = apply
    changed = short != (body.get("short") or {})
    body["short"] = short
    if profiles is not None:
        body["profiles"], changed = profiles, True
    retention = dict(body.get("retention") or {})
    if retention_mode is not None:
        retention["mode"], changed = retention_mode, True
    if retention_grace_days is not None:
        retention["graceDays"], changed = retention_grace_days, True
    body["retention"] = retention
    if not changed:
        raise ToolError("至少给一个要修改的项")
    return await SETTINGS_SAVE(appkey=app, body=body)


@server.tool(**READ("numbers"))
async def preview_rules(
    app: AppRef,
    number: Annotated[str, Field(pattern=r"^([0-9]{1,12})?$", description="要看的号码（留空只体检规则）")] = "",
    user_id: Annotated[int | None, Field(gt=0, description="再按这个用户此刻的会员事实判一次（管理端用户 ID）")] = None,
    rules: Annotated[list[dict[str, Any]] | None, Field(description="试算用的规则列表（整份替换当前规则，不保存）；留空用已保存的")] = None,
) -> Any:
    """预览号码规则（只算不写）：体检结论（错误 / 提醒 / 说明，含规则遮挡与等级冲突）、发号排除条件；给了号码时还有它的等级、
    命中的规则（按优先级）、每类人（非会员 / 会员 / 永久会员 / 各会员档位）能不能自选或摇到、花什么、冷却与保留策略，以及指定用户的结论。"""
    payload: dict[str, Any] = {}
    if number:
        payload["number"] = number
    if user_id:
        payload["userId"] = user_id
    if rules is not None:
        current = await SETTINGS(appkey=app)
        draft = _settings_body(current)
        draft["rules"] = rules
        payload["settings"] = draft
    return await PREVIEW(appkey=app, body=payload)


@server.tool(**READ("numbers"))
async def settings_log(app: AppRef, page: Page = 1, limit: Limit = 20) -> Any:
    """号码设置的改动日志（新的在前）：操作人、时间、改了哪些项（含规则的新增 / 修改 / 删除 / 顺序），以及改动前后的整份设置。"""
    return await SETTINGS_LOG(appkey=app, query=q(page=page, limit=limit))


@server.tool(**READ("numbers"))
async def rule_stats(app: AppRef) -> Any:
    """按号码规则统计：当前按这条规则持有号码的人数、已失去资格等待收回的人数、近 7 天与累计按它换上的次数（已删除的规则也列出）。"""
    return await RULE_STATS(appkey=app)


@server.tool(**READ("numbers"))
async def inventory(app: AppRef) -> Any:
    """号码库存：1–12 位每个位数在用、保留、冻结、摇号候选各多少、号码空间多大，短号是否开放、配额与剩余（-1 为不限）。"""
    return await INVENTORY(appkey=app)


@server.tool(**WRITE("numbers", idempotent=True))
async def reserve_bulk(
    app: AppRef,
    lengths: Annotated[list[Annotated[int, Field(ge=1, le=4)]], Field(min_length=1, max_length=4, description="要保留的短号位数（1–4）")],
    rule_id: Annotated[str, Field(max_length=32, description="只保留命中这条规则的号（留空为这些位数的全部空闲号）")] = "",
    note: Annotated[str, Field(max_length=200, description="备注")] = "",
    expires_at: Annotated[IsoTime, Field(description="到期自动放出（ISO 8601），留空长期保留")] = "",
) -> Any:
    """按位数一次保留一批短号（4 位最多 9000 个）：用户自选与摇号都拿不到，只能管理员指定；有人在用的跳过。执行前向用户复述位数与范围。"""
    return await RESERVE_BULK(appkey=app, body=body(lengths=lengths, rule=rule_id or None, note=note or None, expiresAt=expires_at or None))


@server.tool(**WRITE("numbers"))
async def sweep_retention(app: AppRef) -> Any:
    """立即对本应用跑一轮号码保留巡检（平时每十分钟一轮）：按规则取得号码、已失去资格的人记下收回时间并发站内信，宽限期到了的收回成普通号。
    返回检查人数、新进入收回流程、恢复资格、已收回的数量。会真的收回号码，执行前向用户确认。"""
    return await SWEEP(appkey=app)


@server.tool(**DESTRUCTIVE("numbers"))
async def reclaim(
    app: AppRef,
    user_id: UserID,
    note: Annotated[str, Field(max_length=200, description="原因（记入换号记录）")] = "",
) -> Any:
    """收回用户的号码：换成一个默认位数的普通号，原号冻结给本人（冻结期内恢复资格可免费换回）。不可直接撤销（可用 numbers_assign 指定回去）。执行前复述用户与原因并确认。"""
    return await RECLAIM(appkey=app, userId=user_id, body=body(note=note or None))


@server.tool(**WRITE("numbers", idempotent=True))
async def reset_cooldown(app: AppRef, user_id: UserID) -> Any:
    """结束用户当前的换号冷却（上次换号时间不变，下一次自己换号重新计冷却）。"""
    return await COOLDOWN_RESET(appkey=app, userId=user_id)


@server.tool(**WRITE("numbers", idempotent=True))
async def exempt_retention(app: AppRef, user_id: UserID) -> Any:
    """让用户当前的号码脱离号码规则：不再受保留策略约束、会员到期也不会被收回（清掉已记的收回时间）。执行前向用户确认。"""
    return await RETENTION_EXEMPT(appkey=app, userId=user_id)


# ── 短号申请 ──

ApplicationID = Annotated[int, Field(gt=0, description="短号申请的编号")]


@server.tool(**READ("numbers"))
async def applications(
    app: AppRef,
    status: Annotated[Literal["", "pending", "approved", "rejected", "withdrawn", "expired"], Field(description="pending 待审核 / approved 已发放 / rejected 未发放 / withdrawn 已撤回 / expired 已过期，留空为全部（待审核的排前面）")] = "",
    keyword: Annotated[str, Field(max_length=64, description="按申请的号码、申请人的账号、昵称或当前号码查找")] = "",
    page: Page = 1,
    limit: Limit = 20,
) -> Any:
    """短号申请的审核列表与各状态计数：每条带申请的号码与等级、理由、申请人的账号 / 昵称 / 当前号码 / 会员档位 / 注册时间 / 等级、
    在本应用的申请与发放次数、封禁记录、同设备其他账号的待审核申请数。待审核的按提交先后排（先来先审）。"""
    return await APPLICATIONS(appkey=app, query=q(status=status, q=keyword, page=page, limit=limit))


@server.tool(**WRITE("numbers"))
async def approve_application(
    app: AppRef,
    application_id: ApplicationID,
    note: Annotated[str, Field(max_length=200, description="备注（选填，会写进给用户的站内信）")] = "",
) -> Any:
    """发放一条待审核的短号申请：申请人换上这个号（不扣权益、不看冷却），旧号按设置冻结给本人，并发站内信。执行前向用户复述申请人与号码并确认。"""
    return await APPLICATION_APPROVE(appkey=app, applicationId=application_id, body=body(note=note or None))


@server.tool(**WRITE("numbers"))
async def reject_application(
    app: AppRef,
    application_id: ApplicationID,
    reason: Annotated[str, Field(min_length=1, max_length=200, description="不发放的原因（必填，会写进给用户的站内信）")],
) -> Any:
    """不发放一条待审核的短号申请：号码放出，申请人收到带原因的站内信，并按设置开始再次申请的冷却。执行前向用户复述并确认。"""
    return await APPLICATION_REJECT(appkey=app, applicationId=application_id, body=body(note=reason))


@server.tool(**WRITE("numbers"))
async def batch_applications(
    app: AppRef,
    ids: Annotated[list[Annotated[int, Field(gt=0)]], Field(min_length=1, max_length=100, description="申请编号（最多 100 个）")],
    action: Annotated[Literal["approve", "reject"], Field(description="approve 发放 / reject 不发放")],
    note: Annotated[str, Field(max_length=200, description="发放时的备注（选填）或不发放的原因（必填）")] = "",
) -> Any:
    """批量发放或不发放短号申请：逐条各自处理，返回成功的编号与失败的原因。执行前向用户复述条数与动作并确认。"""
    if action == "reject" and not note.strip():
        raise ToolError("不发放要写原因")
    return await APPLICATIONS_BATCH(appkey=app, body=body(ids=ids, action=action, note=note or None))
