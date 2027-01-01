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

短号也可以由用户**申请**、管理员审核后发放，见下一节「短号申请」；申请走自己的开关与位数，与上面的 `short.enabled` / `short.lengths` 互相独立。

按位数批量保留：`POST /holds/bulk {lengths:[1–4], rule?, note, expiresAt}` 一次把这些位数（可再按规则筛）的空闲号全部设为保留号
（`leadingZero` 不是 `deny` 时含首位为 0 的号，3 位就是 `000`–`999` 共 1000 个）。

## 短号申请

> 代码：`internal/domain/usernumber/apply.go`（设置、状态、相关号码）、`internal/repository/postgres/user_number_apply_repository.go`、
> `internal/service/user_number_apply_service.go`、`internal/transport/http/user_number_apply_handlers.go`；迁移 `000191_user_number_applications`。
> 控制台：意见反馈的「短号申请」页签（`/feedback?tab=numbers`）。

用户在号码页的「短号」页签填一个 1–4 位短号和选填的理由提交，管理员在意见反馈的「短号申请」页签里**发放**或**不发放**。
所有登录用户都能申请，发放免费。

```mermaid
stateDiagram-v2
    [*] --> pending: 提交（号码立即锁定给申请人）
    pending --> approved: 发放
    pending --> rejected: 不发放（原因必填）
    pending --> withdrawn: 申请人撤回
    pending --> expired: 锁定期内没人处理
    approved --> [*]: 换上新号，旧号冻结给本人，发站内信
    rejected --> [*]: 号码放出，发站内信写明原因，开始再次申请的冷却
    withdrawn --> [*]: 号码放出
    expired --> [*]: 号码放出，发站内信
```

设置 `short.apply`：

| 字段 | 说明 |
|---|---|
| `enabled` | 用户能提交短号申请（默认关闭）；`/numbers/me` 的 `rules.applyEnabled` 随它，客户端据此显示入口 |
| `lengths` | 开放申请的位数（1–4，默认全部） |
| `holdDays` | 提交后号码锁定几天（1–30，默认 7）：到期没人处理的申请自动过期、号码放出 |
| `rejectCooldownHours` | 不发放之后隔几小时才能再申请（0–720，默认 24，0 不限）；撤回不受限 |
| `audience` / `tierId` | 谁能申请，受众与号码规则同一套（`all` / `nonmember` / `member` / `lifetime` / `tier`，默认 `all`；`tier` 必须给 `tierId`）。不在受众里的人 `/numbers/me` 的 `rules.applyEnabled` 为假、`rules.applyNotice` 为「短号只有…用户可以申请」（客户端照样显示入口，只写这句话），`/numbers/apply` 的 `enabled` 为假、空闲短号为空，查号返回 `closed` 与同一句话，提交报 `42942`；已提交的申请照常审核。申请没开放时 `applyNotice` 为空，客户端不显示入口 |

规则：

* **提交即锁号**：占用表多一种占用 `apply`（只给申请人，到期失效）。占用表的主键是 `(appid, number)`，两个人不可能同时锁到同一个号；
  别人查号看到 `reason=applied`「号码已有人申请，审核中」，自选、摇号、物品发放都拿不到；管理员指定要带 `force`。
  申请人自己也不能绕过审核用权益换上这个号。
* **每人同一时间只有一条待审核的申请**（部分唯一索引 `uq_user_number_applications_pending`），撤回后才能重新申请（`42943`）。
* 首位为 0 的号按 `leadingZero`：只有 `allow` 时能申请。`short.quotas` 照常生效，待审核的申请也占名额（`42959`）。
* 号码规则（会员档位）不参与申请的判定，是否合适由审核的管理员决定。
* **发放** = 管理员指定这个号（来源 `apply`，不扣权益、不看冷却、不写 `number_changed_at`），旧号按 `freezeDays` 冻结给本人。
  发放前核对锁着的号仍属于这条申请：期间被管理员保留或指定给别人时报 `42945`，只能选不发放。
* **不发放**原因必填（1–200 字），写进站内信。
* **到期巡检**挂在保留策略巡检的同一个循环里（每 10 分钟），每轮最多处理 500 条。
* 站内信类型都是 `user_number`：「短号申请已通过」「短号申请未通过」「短号申请已过期」。

**相关号码**：申请页查号时号码不能申请（已被使用、审核中、冻结、位数没开放等），`related` 给最多 12 个**空闲**的相关短号，
只在开放申请的位数里造。五类（以输入 `1` 为例）：相近 `near`（同位数数值相邻：2、0、3）、叠号 `repeat`（11、111、1111）、
同开头 `prefix`（10–19、100…）、同结尾 `suffix`（01、21…）、包含 `contains`（010、110…）。各类轮流取，再按位数从短到长排。
纯函数 `usernumber.RelatedNumbers` / `PickRelated`，单测 `apply_test.go`。

**空闲短号**：`/numbers/apply/free` 在开放位数的全部短号里（1–4 位一共 11110 个，`leadingZero` 不是 `allow` 时去掉首位为 0 的）
随机取空闲的；`/numbers/apply` 的 `stocks` 给每个位数的总数与空闲数。

**审核列表**的每一行带：申请的号码与等级、理由、申请人的头像 / 昵称 / 账号 / 当前号码与等级 / 会员档位 / 注册时间 / 等级、
在本应用的申请次数与发放 / 未发放次数、封禁记录条数与是否封禁中、**同设备待审核**（与他用过同一台设备的其他账号里有几个人有待审核的申请，
数据来自 `user_login_devices`）。不带状态筛选时待审核的排前面、按提交先后（先来先审）。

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
| GET | `/numbers/apply` | 短号申请页：`enabled`、`lengths`、`holdDays`、`rejectCooldownHours`、`freezeDays`、`reasonMaxLength`、`number`（我现在的号码）、`pending`（待审核的那条）、`recent`（最近 5 条）、`cooldownUntil`（被拒冷却）、`stocks[{length,total,free}]` |
| GET | `/numbers/apply/check?number=` | 申请页查号：`valid`、`available`、`reason`（`available` / `invalid_format` / `closed` / `leading_zero` / `self` / `taken` / `reserved` / `frozen` / `locked` / `applied` / `mine`）、`message`、`tier`、`related[{number,kind,kindLabel}]` |
| GET | `/numbers/apply/free?length=&count=` | 随机取一批空闲短号（`length` 可选；`count` 1–30，默认 12）：`items` |
| POST | `/numbers/apply` | 提交申请：`{number, reason?}`（理由最多 100 字）→ 申请 |
| POST | `/numbers/apply/:applicationId/withdraw` | 撤回自己待审核的申请 |

号码在请求里用**字符串**传，响应里是整数（≤ 12 位，JS 与 Kotlin Long 都精确）。

错误码：`42980` 未开放、`42981` 格式或位数不对、`42982` 已被使用、`42983` 保留 / 冻结 / 锁定中、`42984` 冷却中（429）、
`42985` 没有够用的权益、`42986` 只能摇号、`42987` 摇号次数不足、`42988` 摇号单不存在或已过期、`42989` 不在这张摇号单里、
`42950` 与当前号码相同、`42951` 没摇到空闲候选（次数不扣）、`42952` 换号记录不存在、`42953` 扣减会变负、`42954` 用户不存在、
`42955` 不在冷却中（加速卡不扣）、`42956` 冷却加速卡不足、`42957` 号码规则只开放给某些会员档位（403）、`42958` 只能摇号获得（403）、
`42959` 这个位数的短号已经发完（409）、`42940` 积分不足（403）、`42941` 应用没有允许物品发放短号（403）；
短号申请：`42942` 未开放或这个位数不开放申请（403）、`42943` 已有一条待审核的申请（409）、`42944` 上次未通过、冷却中（429）、
`42945` 号码已被别人申请、审核中，或申请锁的号已被保留 / 指定给别人（409）、`42946` 申请不存在、已处理或已过期（404）、
`42947` 申请理由或不发放原因超长 / 为空（400）。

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
| GET | `/applications?status=&q=&page=&limit=` | 短号申请的审核列表：`items`（见「短号申请」的审核列表）、`counts`（各状态）、`statuses`、`policy` |
| POST | `/applications/:applicationId/approve` | `{note?}` 发放 |
| POST | `/applications/:applicationId/reject` | `{note}` 不发放（原因必填） |
| POST | `/applications/batch` | `{ids ≤ 100, action: approve / reject, note}` 逐条处理 → `done`、`failed[{id,message}]` |

`/catalog` 新增 `rules`（匹配方式、锚定、生日格式、受众含会员档位、花费、保留策略）与 `limits.regularMinLength` / `shortMaxLength`；
`/users/:userId` 新增 `membership`、`tiers`（名下档位）、`cooldownDays`、`rule`、`retention`、`qualified`、`lapseAt`、`access`、`points`；
换号记录新增 `ruleId`。

权限：读与 `settings/preview` 要 `app:number:read`，改设置 / 保留号 / 立即巡检 `app:number:write`，
指定 / 收回 / 回滚 / 结束冷却 / 豁免 / 调权益 / 审核短号申请 `app:number:grant`。

## 控制台

意见反馈里的短号申请按应用检查 `app:number:read`，发放和拒绝另需 `app:number:grant`。
工单数量和应用配置查看权限都不能代表号码审核范围。`GET /api/admin/tickets/apps?scope=numbers`
按有效号码权限提供应用编号、名称、链接和创建者分组，支持没有反馈记录的应用。切换应用时由 nuqs 在一次更新中
写入应用编号并清除旧页码、详情和分类，当前应用的审核记录和勾选状态按应用隔离。

应用配置页的号码区块：设置（位数、短号、默认保留策略、档位方案）、规则（列表排序启停、编辑器、尾数规则与会员档位对照表、预览、体检、改动日志）、
概览（库存、按规则统计、立即巡检）、占用（按位数批量保留）。用户详情的号码页签：会员事实、冷却、所属规则与保留状态、能用的规则、收回 / 结束冷却 / 改为永久持有。

MCP：`numbers_rules`、`numbers_upsert_rule`、`numbers_delete_rule`、`numbers_move_rule`、`numbers_set_rule_enabled`、`numbers_save_rule_settings`、
`numbers_preview_rules`、`numbers_settings_log`、`numbers_rule_stats`、`numbers_inventory`、`numbers_reserve_bulk`、`numbers_sweep_retention`、
`numbers_reclaim`、`numbers_reset_cooldown`、`numbers_exempt_retention`。
