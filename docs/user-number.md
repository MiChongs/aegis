# 用户号码（可自定义外部 ID、靓号、摇号）

> 代码：`internal/domain/usernumber`（纯函数：等级、规律、造号、设置、权益选择；`rules.go` 号码规则的判定、造号、发号排除与体检，
> `rules_view.go` 摇号来源、规则说明与设置改动摘要）、
> `internal/repository/postgres/user_number_repository.go` 与 `user_number_rules_repository.go`、
> `internal/service/user_number_service.go` 与 `user_number_rules_service.go`（预览、统计、库存、巡检收回）、
> `internal/transport/http/user_number_handlers.go`；迁移 `000165_user_number`、`000184_user_number_boost`（冷却加速卡）、
> `000186_user_number_rules`（1–12 位、号码规则、设置改动日志）。

## 两层身份

| | 对外 ID（`users.public_id`，[user-public-id.md](user-public-id.md)） | 号码（`users.number`） |
|---|---|---|
| 形状 | 16 位随机数字 | 1–12 位数字串，首位可以是 0（`"007"` 与 `"7"` 是两个号）；1–4 位是短号 |
| 唯一范围 | 全站 | **按应用**（不同应用可以有同一个号） |
| 能不能改 | 终生不变 | 可以更换：改号卡、靓号券、摇号、管理员指定、物品发放「指定号码」 |
| 用途 | OAuth2 `sub`、头像与广告令牌、一起听、客户端本地数据的键（`/me` 的 `id`、登录结果的 `userId`） | **展示与查找**：资料页、会员卡、客服报号、管理端搜索 |

任何令牌、签名、第三方关联都不挂在号码上，换号不会让任何东西失效。客户端仍然用 `id` 做本地数据的键，展示改用 `number`。

号码在接口里**一律是 JSON 字符串**（`"number": "007"`），请求里也按字符串传；展示、比较、搜索都按原样，不要转成数字。

`/me` 增加 `number`、`numberTier`；登录结果增加 `number`；号码可以用来密码登录（见下文「登录」）；管理端用户视图增加 `number`、`numberTier`；
管理端用户搜索的关键字会匹配号码（1–12 位纯数字不走 Bleve 索引）。

## 发号

* 建号：`BEFORE INSERT` 触发器按应用的默认位数（设置 `defaultLength`，8–12，缺省 9）随机发一个**普通号**（并避开号码规则推出的 `plainDeny`，见「发号排除」）。
  默认号的首位永远不是 0。数据库函数 `aegis_user_number_plain` 是 Go 侧规律目录在默认位数下的超集过滤，放行的号在 Go 侧一定判普通
  （`TestPlainFilterIsSuperset` 钉住）：靓号不会被白送。
* 存量用户：迁移逐行回填，同样是默认位数的普通号。
* 删号（注销、管理员删除）：号码按应用的冻结天数冻结、不挂原主人，冻结期内谁都拿不到。

## 位数：普通号与短号

* **普通号**（5–12 位）：用户能换到的位数由 `minLength` / `maxLength`（5–12）决定。
* **短号**（1–4 位）：设置 `short` 管，默认全部关闭，老应用升级后行为不变。

| 字段 | 说明 |
|---|---|
| `short.enabled` | 用户能通过号码规则拿到短号；关闭时只有管理员能指定 |
| `short.lengths` | 开放哪几种位数（1–4） |
| `short.grant` | 物品发放「指定号码」可以发短号（关闭时那笔发放失败，`42941`） |
| `short.quotas` | 1–4 位各自最多发给用户几个（0 不限）。在用的号 + 别人摇号锁定中的候选都占名额；换号与摇号在事务里按「应用 + 位数」加咨询锁再数，并发抢最后一个名额不会都过；管理员指定不受限 |

开放了某个位数也**不等于谁都能拿**：位数在普通范围之外的号（短号也算）只有所属号码规则的匹配器**明确列出**这个位数才放行。
这样一条「尾号 88 给所有人」的规则不会顺手把 2 位的 88 放出去。获得途径：

| 途径 | 条件 |
|---|---|
| 管理员指定 | 任何时候都可以（`force` 可拿保留号） |
| 物品发放「指定号码」 | `short.grant` 开启，占配额 |
| 会员档位自选 / 摇号 | `short.enabled` 且位数开放 + 号码规则的对照允许这类人自选或摇到，占配额 |

按位数批量保留：`POST /holds/bulk {lengths:[1–4], rule?, note, expiresAt}` 一次把这些位数（可再按规则筛）的空闲号全部设为保留号
（`leadingZero` 不是 `deny` 时含首位为 0 的号，3 位就是 `000`–`999` 共 1000 个）。

## 首位为 0 的号码

号码是数字串：`"007"`、`"0123"` 与 `"7"`、`"123"` 是不同的号，一位的 `"0"` 也是一个号。位数就是串长（`"007"` 是 3 位短号）。
库里 `users.number`、`user_number_holds.number`、换号记录的新旧号、摇号单的 `picked` 与候选都是 TEXT（迁移 000187），
约束 `ck_users_number_range` 为 `number ~ '^[0-9]{1,12}$'`，唯一索引 `(appid, number)` 按原样比较。

能不能拿由设置 `leadingZero` 决定（默认 `allow`）：

| 取值 | 用户自选 / 摇号 / 联想 | 管理员指定、保留、物品发放「指定号码」 |
|---|---|---|
| `allow` | 可以，按「零字头号」规律与号码规则判等级与花费 | 可以 |
| `admin` | 不可以：查号 `reason=leading_zero`，换号报 `42981`（号码格式或位数不对） | 可以 |
| `deny` | 不可以 | 不可以（保留时跳过） |

* 规律 `leading_zero`（零字头号）默认精品：首位为 0 的号至少是精品，靓号券才能换；应用可以在 `patternTiers` 里改它的等级或停用。
  停用后首位为 0 的号就是普通号，`allow` 时摇号的普通级里也会出现。
* 默认号（建号与收回时发的号）**永远不是**零字头：数据库的普通号过滤要求首位是 1–9。
* 已经持有首位为 0 的号的人，`leadingZero` 改成 `admin` / `deny` 后照常持有。
* 号码规则可以写 0 开头的号段（开头 `0`、模板 `0ABB`）；`leadingZero` 不是 `allow` 时这些规则对用户不生效，体检会提示「造不出号码」。
* 登录、管理端搜索、积分商城赠好友、远航号码、服务端会员查询都按原样认号码：输入 `007` 找的是 `"007"`，不是 `"7"`。

## 号码规则（会员档位的号码尾数档位）

设置 `rules` 是一张**有序**列表，**排在前面的优先级高**。一条规则：

| 字段 | 说明 |
|---|---|
| `id` / `name` / `enabled` / `note` | ID 留空时后端生成（`r` + 10 位十六进制） |
| `match` | 匹配器，见下表；`lengths` 对任何种类都是附加条件 |
| `tier` | 可选，命中的号算几级（0–4，可以提也可以降），对所有人一样；取第一条命中且写了等级的启用规则 |
| `exclusive` | 独占：命中的号只有对照里的人能拿；不独占时对照之外的人按后面的规则或默认规则走 |
| `access[]` | 对照：`audience`（`all` 所有人 / `nonmember` 非会员 / `member` 任意会员 / `lifetime` 永久会员 / `tier` 某个会员档位 + `tierId`）、`pick` 能自选、`draw` 能摇到、`drawWeight` 摇号权重、`cost` 自选花费 |
| `retention` | 失去资格后的处理：`inherit` 跟随应用默认 / `keep` 照常持有 / `reclaim` + `graceDays` 宽限期后收回 |

| 匹配方式 `match.kind` | 参数 | 例 |
|---|---|---|
| `length` | `lengths` | 6、7 位号 |
| `pattern` | `patterns`（内置规律键） | 豹子号、顺子号、AABB |
| `tail` / `prefix` / `contains` | `values`（数字串，最多 50 个） | 尾号 888、开头 520 |
| `template` | `template` + `anchor`（`tail` / `head` / `full` / `any`） | `AABB`、`ABCABC`、`xx88`：A–Z 同字母同数字、不同字母不同数字，`x` 任意数字 |
| `birthday` | `format`（`mmdd` / `yymmdd` / `yyyymmdd`） | 尾号是合法日期 |
| `regex` | `regex` | 只许数字、`\d`、`[]`、`()`、`(?:)`、`|`、`^$`、`.`、量词：这个子集在 Go 与 Postgres 里语义相同 |

花费 `cost.kind`：`default` 按等级自动选权益（与没有规则时一样）、`free` 免费、`right` 指定权益（`right` = change / ticket / draw，`level`，`amount` 1–100）、
`points` 积分（`amount`，走积分账本，分类 `user_number`，不计入周期排行榜）。

**判定**（`Settings.Judge`，查号、联想、摇号、换号、预览共用）对一个号码、一个人只有一个结论：

1. 1–4 位而短号没开放这个位数 → 拿不到（`reason=short_closed`）。
2. 按顺序找第一条**命中且对这个人有对照**的启用规则，它就是所属规则：能不能自选、能不能摇到、花什么、取得后受哪种保留策略约束都看它。
3. 顺序上先遇到一条命中、独占、但对这个人没有对照的规则 → 拦下（`block=rule`，`needAudiences` 列出能拿的人；对照为空时 `block=admin_only`）。
4. 一条都不命中 → 默认规则（改号卡 / 靓号券按等级），与没有规则时一样。
5. 位数在普通范围之外的号只有所属规则明确列出这个位数才放行（否则 `invalid_length`）。

摇号的来源：各级（按规律造号，权重 `drawWeights`）加上对这个人 `draw=true` 且 `drawWeight > 0` 的规则（按规则造号），权重都乘今日号运。
造出来的号逐个判定，规则不让他摇到的剔掉；候选号带 `rule`。从摇号单里选中仍不扣别的权益。

自己冻结中的旧号换回仍免费，但同样先过规则：失去资格后被收回的号，恢复资格之前换不回去。

**体检**（`Settings.Inspect`，保存与预览都跑；有 error 不能保存）：规则自身的错误；规则抽样造出的号全被前面的独占规则拦下或接走（不起作用）；
两条规则都给等级且重叠；列出的短号位数没开放；对照指向已删除的会员档位；正则造不出号；规则把默认位数的号几乎全部排除（新用户发不出号，error）。

## 档位方案

设置 `profiles[]`：`{audience, tierId?, cooldownDays}`，一个人命中多条取**最短**的冷却，没命中用应用的 `cooldownDays`。
`/numbers/me` 的 `rules.cooldownDays`、`nextChangeAt`，换号、摇号与冷却加速卡的冷却判定都用覆盖后的天数。

## 保留策略（会员到期、降档）

* 按规则取得号码（自选或摇号）时，`users.number_rule` 记下所属规则；管理员指定、物品发放、回滚、收回都清空它（这些号永久持有）。
* 后台巡检（API 进程，每 10 分钟；管理端可 `POST /retention/sweep` 立即跑一轮）逐个看按规则持有号码的人：
  * 规则删了、停了、或生效的策略是 `keep`：不动号码，清掉已记的收回时间。
  * 仍在规则的对照里（任何一条，不论能否自选 / 摇号）：清掉收回时间。
  * 不在且策略是 `reclaim`：记下收回时间 `users.number_lapse_at` = 现在 + 宽限天数，发站内信（类型 `user_number`，分类「会员与订单」）；
    宽限期内恢复资格即取消；到点后收回：换成一个默认位数的普通号（与建号同一个发号函数），旧号冻结给本人
    （冻结天数取 `freezeDays`，为 0 时至少 1 天），换号记录 `source=reclaim`，再发一条站内信。
* `/numbers/me` 与管理端用户号码页给出 `rule`（所属规则）与 `lapseAt`（收回时间）。
* 管理员可以「改为永久持有」（`POST /users/:userId/retention/exempt`）让当前号码脱离规则。

## 发号排除

新用户的默认号由数据库触发器发放。规则可能让一些默认位数的号「不能白送」（独占，或把等级提到普通之上），
所以保存设置时 Go 侧把这些规则编成 Postgres 正则（超集：模板用反向引用、不表达「字母互不相同」），存进设置的 `plainDeny`；
`aegis_issue_user_number` 用 `aegis_user_number_plain(n, plainDeny)` 同时判内置规律与这些正则。
内置规律那一侧仍由 `TestPlainFilterIsSuperset` 核对，规则那一侧由 `TestPlainDenyIsSuperset`（不含反向引用的种类）
与集成测试（真实 Postgres 上逐个核对模板）核对。

## 设置改动日志

每次保存设置在同一事务里写一条 `user_number_settings_log`：操作人、改了哪些项（`DiffSettings`：字段改动、规则的新增 / 修改 / 删除 / 顺序）、改动前后的整份设置。
管理端请求本身另由审计中间件留痕。

## 等级与规律

五级：`0 普通`、`1 精品`、`2 稀有`、`3 传说`、`4 至尊`（`usernumber.Tiers()` 带名称与建议主色）。

| 规律键 | 名称 | 默认等级 |
|---|---|---|
| `all_same` | 全同号 | 至尊 |
| `len1`–`len4` | 一位号 – 四位号（短号） | 至尊 |
| `len5` | 五位号 | 至尊 |
| `len6` / `len7` | 六位号 / 七位号 | 传说 |
| `leopard5` | 豹子号（五连及以上） | 传说 |
| `mirror` | 对称号（回文，至少 7 位） | 稀有 |
| `run4` | 四连号 | 稀有 |
| `straight4` | 顺子号（四位，升或降） | 稀有 |
| `year_tail` | 年份尾号（1950–2039） | 稀有 |
| `run3_tail` | 尾号三连 | 精品 |
| `aabb` / `abab` | AABB / ABAB | 精品 |
| `leading_zero` | 零字头号（首位为 0，含一位的 `0`） | 精品 |
| `lucky_tail` | 吉利尾号（520、1314、168、518、666、888、999） | 精品 |

一个号码命中多条时取最高的一级；应用可以在设置 `patternTiers` 里改某条规律的等级，或写 `-1` 停用。
等级在**换号那一刻**判定并记在 `users.number_tier`（统计用）；展示时按当前规则实时再判一次。

## 权益

| 种类 `kind` | `level` | 名称 | 用途 |
|---|---|---|---|
| `change` | 0 | 改号卡 | 自选一个普通号 |
| `ticket` | 1–4 | 精品 / 稀有 / 传说 / 至尊靓号券 | 自选不高于该级的号（也能换普通号） |
| `draw` | 0 | 摇号次数 | 摇一次给 N 个候选号，锁定若干分钟，任选其一直接换上（不再扣别的权益） |
| `boost` | 0 | 冷却加速卡 | 缩短当前剩余的换号冷却（见「冷却加速卡」），不能用来换号 |

自选时不指定用哪份权益，就自动选能用的里最便宜的：普通号先用改号卡，其余用等级最低的够用的靓号券。
客户端指定的那份用不了（种类不收这一级、或余额已经是 0）时同样改用自动选的那份，只有一份够用的都没有才报 `42985`。

账户 `user_number_rights`（`balance ≥ 0`、`earned`、`used`）+ 流水 `user_number_ledger`（`delta`、`balance_after`、`origin`、`ref`、`title`）。
流水来源 `origin`：`item_grant`、`level`、`card_key`、`points_store`、`lottery`、`invite`、`leaderboard`、`promo`、`rewarded_ad`、`admin`、`change`（换号用掉）、`draw`（摇号用掉）、`boost`（加速卡用掉，`ref` 是请求的 `requestId`，`title` 写「冷却已结束」或「冷却缩短 N 小时」）。

### 发放渠道

全部在各自的事务里调用仓储的 `grantUserNumberRightTx`。奖励类型在各渠道的目录里同名：

| 类型 | 取值形态 | 物品发放 / 等级 | 卡密 | 积分商城 | 邀请 / 排行榜 / 推广 | 抽奖 | 激励广告 |
|---|---|---|---|---|---|---|---|
| `number_change` 改号卡 | `amount`（张） | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `number_ticket` 靓号券 | `number_ticket`：`amount`（张）+ `refId`（等级 1–4） | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `number_draw` 摇号次数 | `amount`（次） | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `number_boost` 冷却加速卡 | `amount`（张） | ✓ | ✓ | ✓ | ✓ | ✓ | ✓ |
| `number_assign` 指定号码 | `text`（号码，1–12 位） | ✓ | | | | | |

`number_assign` 不扣权益、不看冷却，但不能拿保留号、别人的冻结号或正在用的号（那一笔发放失败、可重试）；
短号要 `short.grant` 开启并占配额。

## 换号规则

* **冷却**：两次换号之间至少隔 `cooldownDays` 天（默认 7）；管理员指定、回滚、物品发放不受限。摇号也先判冷却，冷却中不扣次数。
  冷却结束时间 = `number_changed_at` + `cooldownDays` − `number_cooldown_boost_seconds`（加速卡减掉的秒数），
  换号、摇号、查号与联想的 `block=cooldown`、`/numbers/me` 与管理端的 `nextChangeAt` 都只认 `Settings.NextChangeAt` 这一个纯函数。
* **旧号冻结**：换下来的旧号冻结 `freezeDays` 天（默认 90），冻结期内只有原主人能换回、换回免费（`source=frozen`）。
* **保留号**：后台保留的号用户自选与摇号都拿不到，只能由管理员指定（`force`）。
* **摇号**：一次摇 `drawCandidates` 个（默认 6）候选号，锁定 `drawHoldMinutes` 分钟（默认 15）。各级出现的概率按 `drawWeights`（默认 70 / 20 / 7 / 2.5 / 0.5），
  非普通级的权重乘以**今日号运**：与抽奖的每日运气同一个模型（对数正态、按人按天哈希，`luckSpread` 默认 0.3，活动号 −1，与任何抽奖活动独立），
  `luckSupreme` 开启时叠加抽奖的应用级至尊加成（永久会员 / 指定档位）。新摇一次会作废上一张打开的单；放弃或过期次数不退。
  候选号在锁定期内只给摇出它的人。
* **开关**：`enabled=false` 时用户端不能换号与摇号（号码照常展示）；`selfPick=false` 时只能摇号。
* **冷却只算用户自己换的**（改号卡、靓号券、摇号、换回冻结号）：管理员指定、物品发放「指定号码」、回滚不写 `number_changed_at`，不占用户的换号额度。

## 冷却加速卡

新手换错号要等满冷却才能再改，加速卡（`boost`）把这段等待缩短：

* **每张减多少**：设置 `boostHours`（0–8760，默认 0）。0 表示一张直接结束冷却；大于 0 表示一张减这么多小时，
  不超过剩余（最后一张恰好结束）。`/numbers/me` 的 `rules.boostHours` 给客户端展示。
* **不改上次换号时间**：`number_changed_at` 照旧是「上次换号」，减掉的量另记在 `users.number_cooldown_boost_seconds`，
  用户下一次**自己**换号（写 `number_changed_at` 的那几种）时清零；管理员指定、物品发放、回滚不清零。
* **不在冷却中不能用**：报 `42955`，卡不扣。应用关闭换号（`enabled=false`）时报 `42980`。
* **幂等**：请求带 `requestId`（8–64 位）。事务里先锁用户行，再查这个人有没有 `origin=boost`、`ref=requestId` 的流水：
  有就不再扣、返回现状（`replayed=true`）；唯一索引 `uq_user_number_ledger_boost_request` 是最后一道。
* **来源**：与别的号码权益一样，七个渠道的目录里都有 `number_boost`（`amount` 张）。积分商城上架一件「冷却加速卡」商品，
  用户就能用积分换；人民币走钱包充值或直购积分间接兑换。

## 登录

密码登录的账号框可以填号码（接入策略 `identifiers` 含 `number` 或 `id`，新应用默认含 `number`）：
只在**本应用**里按 `(appid, number)` 找人，别的应用里同一个号是另一个人。号码与纯数字老账号、11 位手机号撞上时
几类候选合在一起由密码决定（[account-setup.md](account-setup.md#多标识登录)）。换号后旧号立即不能登录。

1–4 位短号与首位为 0 的号走同一条路径（`isUserNumberText` 认 1–12 位数字，按原样查）：自助设的用户名不许纯数字，不会与短号相撞；
老系统导入的纯数字账号名（如 `8888`）与短号撞上时，两个候选合在一起由密码决定；短号到不了 11 位，与手机号不冲突。

## 多应用隔离

号码、占用（保留 / 冻结 / 候选）、设置、权益、流水、摇号单、换号记录全部以 `appid` 为界：
`users(appid, number)` 唯一索引、`user_number_holds(appid, number)` 主键、发号函数按应用查重、删号冻结按应用。
同一个号码可以同时出现在不同应用里（各属一人），一个应用里的保留、冻结、摇号锁定不影响别的应用。

## 用户端接口（`/api/v1/apps/:appkey`，需登录）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/numbers/me` | 我的号码页：`number`、`tier`、`tierName`、`patterns`、`patternNames`、`changedAt`、`nextChangeAt`、`rights`、`draw`（打开的摇号单）、`luck`（今日号运 + 各级概率 `odds` / `baseOdds`）、`frozen`（自己冻结中的旧号）、`rules`（含 `shortLengths`、档位方案覆盖后的 `cooldownDays`）、`tiers`、`catalog`（生效的规律）、`rule`（号码按哪条规则取得）、`lapseAt`（收回时间）、`access`（我的会员档位能用的号码规则：`rule` / `name` / `match` / `pick` / `draw` / `cost` / `costLabel` / `audience`） |
| GET | `/numbers/check?number=` | 查号：`valid`、`available`、`reason`（`available` / `invalid_format` / `invalid_length` / `short_closed` / `self` / `taken` / `reserved` / `frozen` / `locked`）、`message`、`tier`、`patterns`、`short`、`ownFrozen`、`needKind` / `needLevel` / `needName`、`canChange`、`block`（空闲但换不了的原因：`disabled` / `cooldown` / `rule` / `admin_only` / `self_pick_off` / `draw_only` / `quota` / `no_right` / `no_points`）、`needAudiences`（`block=rule` 时能拿的人）、`rule` / `ruleName`（所属号码规则）、`cost` / `costLabel`（按规则的花费）、`useKind` / `useLevel` / `useName`（现在换会扣的那份） |
| GET | `/numbers/suggest?q=&tier=&count=&rule=` | 自选联想：含 `q` 的空闲号码；`q` 为空时按 `rule` 或 `tier` 给一组空闲号码（`items` 同查号结构；规则拦下的也给出，便于展示「开通某某会员可选」） |
| POST | `/numbers/draw` | 摇号：`draw`（`id`、`candidates[{number,tier,patterns}]`、`luck`、`expiresAt`）、`luck`、`rights` |
| POST | `/numbers/draws/:drawId/discard` | 放弃打开的摇号单（次数不退） |
| POST | `/numbers/change` | 换号：`{number: "字符串", drawId?, useKind?, useLevel?}` → `number`、`tier`、`oldNumber`、`source`（新增 `rule`：按规则免费 / 积分 / 摇号次数自选）、`used`、`charged`（按规则的实际花费）、`rule`、`rights`、`nextChangeAt` |
| POST | `/numbers/boost` | 用一张冷却加速卡：`{requestId}` → `nextChangeAt`（冷却结束时为空）、`boostedSeconds`（这一张减掉的秒数，重放时为 0）、`remaining`（剩余张数）、`rights`、`replayed` |
| GET | `/numbers/history?page=&limit=` | 我的换号记录 |
| GET | `/numbers/ledger?page=&limit=` | 我的号码权益流水 |

号码在请求里用**字符串**传，响应里是整数（≤ 12 位，JS 与 Kotlin Long 都精确）。

错误码：`42980` 未开放、`42981` 格式或位数不对、`42982` 已被使用、`42983` 保留 / 冻结 / 锁定中、`42984` 冷却中（429）、
`42985` 没有够用的权益、`42986` 只能摇号、`42987` 摇号次数不足、`42988` 摇号单不存在或已过期、`42989` 不在这张摇号单里、
`42950` 与当前号码相同、`42951` 没摇到空闲候选（次数不扣）、`42952` 换号记录不存在、`42953` 扣减会变负、`42954` 用户不存在、
`42955` 不在冷却中（加速卡不扣）、`42956` 冷却加速卡不足、`42957` 号码规则只开放给某些会员档位（403）、`42958` 只能摇号获得（403）、
`42959` 这个位数的短号已经发完（409）、`42940` 积分不足（403）、`42941` 应用没有允许物品发放短号（403）。

`/numbers/me` 的 `rights` 里 `boost` 是加速卡余额（`items` 末尾也有一项 `kind=boost`）。

## 管理端接口（`/api/admin/apps/:appkey/numbers`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/catalog` | 等级、规律（带本应用等级）、权益种类、流水来源、设置边界 |
| GET | `/overview` | 用户数、各级号码数、今日与近 7 天换号、今日摇号、打开的摇号单、各类占用数、未用的权益合计 |
| GET / PUT | `/settings` | 读 / 保存设置（整份） |
| POST | `/settings/odds` | `{settings, luck}` 试算各级概率 |
| GET | `/inspect?number=` | 查一个号码：等级、规律、谁在用、占用 |
| GET | `/users/:userId` | 一个用户的号码、权益、摇号单、冻结的旧号、最近换号与今日号运（`userId` 为主键） |
| POST | `/users/:userId/assign` | `{number, force, note}` 指定号码 |
| POST | `/users/:userId/rollback` | `{historyId}` 回到那次换号之前的号码 |
| POST | `/users/:userId/rights` | `{kind, level, delta, note}` 调整权益余额 |
| GET | `/history?userId=&page=&limit=` | 换号记录 |
| GET | `/ledger?userId=&kind=&page=&limit=` | 权益流水 |
| GET | `/draws?userId=&page=&limit=` | 摇号单 |
| GET | `/holds?kind=&page=&limit=` | 占用（`reserved` / `frozen` / `candidate`） |
| POST | `/holds` | `{numbers: ["..."], note, expiresAt?}` 保留一批号码（≤ 500，有人在用的跳过） |
| DELETE | `/holds/:number` | 删掉一条占用（保留号放出、冻结提前解除、候选释放） |
| POST | `/holds/bulk` | `{lengths: [1–4], rule?, note, expiresAt?}` 按位数（可再按规则筛）批量保留短号 |
| POST | `/settings/preview` | `{settings?, number?, userId?}` 只算不写：`issues`（体检）、`plainDeny`、`columns`（非会员 / 会员 / 永久会员 / 各会员档位）、`number`（等级、命中的规则 `matched`、每类人的结论 `matrix`、指定用户的结论 `user`、`plainDefault`、当前占用） |
| GET | `/settings/log?page=&limit=` | 设置改动日志 |
| GET | `/rules/stats` | 按规则统计：`holders`、`lapsing`、`taken7d`、`takenTotal` |
| GET | `/inventory` | 1–12 位各位数：`inUse`、`reserved`、`frozen`、`candidate`、`space`、`open`、`quota`、`remaining`（-1 不限） |
| POST | `/retention/sweep` | 立即跑一轮本应用的保留巡检 → `checked` / `lapsing` / `restored` / `reclaimed` |
| POST | `/users/:userId/reclaim` | `{note}` 收回号码（换成默认普通号，旧号冻结给本人） |
| POST | `/users/:userId/cooldown/reset` | 结束当前换号冷却 |
| POST | `/users/:userId/retention/exempt` | 当前号码脱离规则，永久持有 |

`/catalog` 新增 `rules`（匹配方式、锚定、生日格式、受众含会员档位、花费、保留策略）与 `limits.regularMinLength` / `shortMaxLength`；
`/users/:userId` 新增 `membership`、`tiers`（名下档位）、`cooldownDays`、`rule`、`retention`、`qualified`、`lapseAt`、`access`、`points`；
换号记录新增 `ruleId`。

权限：读与 `settings/preview` 要 `app:number:read`，改设置 / 保留号 / 立即巡检 `app:number:write`，
指定 / 收回 / 回滚 / 结束冷却 / 豁免 / 调权益 `app:number:grant`。

## 控制台

应用配置页的号码区块：设置（位数、短号、默认保留策略、档位方案）、规则（列表排序启停、编辑器、尾数规则与会员档位对照表、预览、体检、改动日志）、
概览（库存、按规则统计、立即巡检）、占用（按位数批量保留）。用户详情的号码页签：会员事实、冷却、所属规则与保留状态、能用的规则、收回 / 结束冷却 / 改为永久持有。

MCP：`numbers_rules`、`numbers_upsert_rule`、`numbers_delete_rule`、`numbers_move_rule`、`numbers_set_rule_enabled`、`numbers_save_rule_settings`、
`numbers_preview_rules`、`numbers_settings_log`、`numbers_rule_stats`、`numbers_inventory`、`numbers_reserve_bulk`、`numbers_sweep_retention`、
`numbers_reclaim`、`numbers_reset_cooldown`、`numbers_exempt_retention`。
