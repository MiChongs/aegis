# 平台治理（超级管理员 / 平台管理员）

> 面包屑：[Aegis](../CLAUDE.md) › docs/platform-governance

超级管理员与平台管理员对**全站应用**的强制管控：一次违规按**案件**办理 ——
立案取证 → 整改通知（逾期自动升级）→ 处置（限制、冻结、停运、封禁、归档，可预约）→
申诉（多轮对话、部分通过、二级复审）→ 结案记分。另有关注名单与标签、异常信号、治理策略与流水导出。

```mermaid
flowchart LR
  S[异常信号] -->|一键立案| C[案件]
  M[人工立案] --> C
  C --> E[证据]
  C --> N[整改通知]
  N -->|逾期未整改| A[治理动作]
  C --> A
  P[计划治理] -->|到点| A
  A --> G[(app_governance_states)]
  G -->|判定| X[七项能力执行点]
  A --> AP[申诉]
  AP -->|通过 / 部分通过| A
  C -->|结案| K[违规记分]
  K --> CR[信用分 → 建议档位]
```

## 为什么不复用 `apps.status`

`apps` 表上已有三个开关（`status` / `login_status` / `register_status`），
它们是**应用自治**的营业开关 —— 应用管理员自己就能开关，用来表达「我这两天不开放注册」。

如果平台的封禁结论也写在那里，被封的应用把开关拨回去就复活了。所以治理状态**单独存表、单独鉴权**：

| | 应用自治开关 | 平台治理状态 |
|---|---|---|
| 存储 | `apps.status` / `login_status` / `register_status` | `app_governance_states` |
| 谁能改 | 该应用的管理员（`app:write`） | 平台级管理员（全局作用域的 `platform:app:govern`） |
| 管理入口 | 控制台 `/apps` | 控制台 `/platform` |
| 判定顺序 | 后判 | **先判** |

两者是**与**的关系：任一为关都拒绝服务。治理先判，因此「把 status 打开」绕不过冻结。

案件、整改、记分、计划、申诉都**不新增判定入口**：一切限制的生效只经 `Apply` 写 `app_governance_states`，
判定仍只读内存快照。

## 六档状态

| 状态 | 动作 | 停用什么 | 期限 | 谁能解 |
|---|---|---|---|---|
| `active` 正常 | `restore` | — | — | — |
| `restricted` 部分受限 | `restrict` | 操作者逐项勾选 | 可设 | govern |
| `frozen` 冻结 | `freeze` | 登录 / 注册 / 接口 / 支付 / 存储 | 可设 | govern |
| `suspended` 停运 | `suspend` | 冻结 + 通知 + **管理端写操作** | 可设 | govern |
| `banned` 封禁 | `ban` | 同停运 | **永久** | danger |
| `archived` 归档 | `archive` | 同停运 | **永久** | danger |

两条刻意的设计：

- **冻结不锁管理端**。被冻结的应用，它的管理员还要能进控制台排查配置、看审计、提交申诉。
  把管理端一起锁死是停运档才做的事。
- **封禁与归档是永久的**，不接受到期时间。「永久封禁但三天后自动解封」这种状态没有意义，
  服务端直接拒绝带期限的封禁请求。

流水里的动作除了六档对应的动作，还有 `update`（调整）、`expire`（到期恢复）、`appeal_approved`（申诉通过）、
`appeal_partial`（申诉部分通过）、`escalate`（整改逾期升级）、`revoke_sessions`（强制下线）。
加重类与减轻类的划分是 `PunitiveAction` / `ReliefAction`，流水筛选、趋势图、案件状态推进共用。

动作的校验是纯函数 `planGovernanceAction`：立即执行、计划预约、整改逾期升级三条路径共用同一判据。

## 七项限制与它们的执行点

**每一项都必须有真实执行点**。只落库不生效的开关比没有这个开关更危险 ——
管理员会以为已经防住了。执行点索引（同时写在 `service.PlatformGovernanceService`
的文档注释与 `/api/admin/platform/catalog` 的返回值里，控制台工作台的「现行判定」逐项展示）：

| 限制项 | 执行点 | 语义 |
|---|---|---|
| `blockLogin` | `AppService.EnsureLoginAllowed` | 密码 / 短信 / 第三方 / Passkey 全部登录入口 |
| `blockRegister` | `AppService.EnsureRegisterAllowed` | 含第三方与短信自动建号 |
| `blockApi` | `AuthService.ValidateAccessToken` + `Refresh` | 现存会话立即失效，刷新令牌也换不出新会话 |
| `blockPayment` | `PaymentService.CreateOrder` | **只挡新订单，不挡退款** |
| `blockStorage` | `StorageService.UploadForApp` | 上传与写入类操作，读取与下载不受影响 |
| `blockNotification` | `NotificationService`（站内信写入路径）+ `EmailService.sendMail` | 平台唯一的邮件出口 |
| `blockAdminWrite` | `middleware.AdminAccess` | 应用作用域的一切非 GET 请求 |

几处值得说明的取舍：

- **退款不挡**。冻结一个应用不该把用户已经付进去的钱一起锁死。停运 / 封禁档通过
  `blockAdminWrite` 把退款操作收归平台管理员，而不是让退款通道整个消失。
- **`blockApi` 挂在令牌校验上而不是只挂登录**。只在登录入口拦截是不够的 ——
  已经登录的人可以拿着令牌一直用到过期。
- **治理中心豁免 `blockAdminWrite`**。`/api/admin/apps/:appkey/governance/` 下的写接口（申诉、补充材料、
  复审、整改答复、附件上传）在中间件里按路由前缀放行，否则「停运的应用连喊冤、交整改材料都做不了」。
- **证据与申诉附件存平台存储**（`UploadForApp(0, …)`），不走被治理应用的存储：被冻结应用的存储写入是被禁的。
  库里只存 `storage://{configID}/{key}` 引用，读取时换算永久代理地址；客户端提交的附件只接受这种引用。

## 案件

一次违规事件的卷宗（`app_governance_cases`）：违规类别（9 类）、严重度（轻微 / 一般 / 严重 / 特别严重）、
内部案情与对外说明、承办人、立案时的**指标快照**（事后指标会变，案卷要留「当时为什么判断它有问题」）。

- 状态：`open` 调查中 → `rectifying` 整改中（有未结整改通知）→ `enforced` 已处置（挂了加重动作）→ `closed` 已结案。
  状态由动作、整改与结案在**同一事务**里推进（`advanceCaseForAction`、`reopenCaseAfterNotice`）。
- 结案结论：`violated` 违规成立（默认按严重度记分，可改分）/ `rectified` 整改完成 / `dismissed` 不成立（不能记分）。
  结案与记分同一事务；可重新打开（不撤销已记的分，撤分走记分撤销）。
- 证据：文字、链接（只收 http/https）、附件、指标快照（服务端取当下指标，不收客户端填写）。
  `visible_to_app` 为真的证据出现在应用侧案件说明里；删除证据在时间线留痕。
- 时间线 `app_governance_case_events` 只增不改：立案、修改、备注、承办、证据、整改进展、动作、计划、申诉、记分、结案、重开。
- 应用侧只看得到写了对外说明、有可见证据或已经影响到它（处置、整改、记分）的案件。

## 整改通知

处置之前先给应用一次自己改正的机会（`app_governance_notices` + `app_governance_notice_items`）：
期限（默认取策略、最长 180 天）+ 逐条要求；应用逐条答复（文字 + 附件），平台逐条验收（通过 / 退回并写原因）。

| 状态 | 含义 |
|---|---|
| `open` 待整改 | 还有待答复或被退回的条目 |
| `submitted` 待验收 | 已全部答复（`NoticeStatusAfterResponse`） |
| `accepted` 已通过 | 全部条目验收通过（`NoticeStatusAfterReview`） |
| `escalated` 逾期已升级 | 到期仍是 `open`，已按预设动作执行 |
| `overdue` 已逾期 | 到期仍是 `open`，没有预设动作或升级没执行 |
| `cancelled` 已撤销 | 平台撤销 |

- **逾期只看 `open`**：已全部答复、等平台验收的通知到期不升级 —— 平台验收慢不该算在应用头上。
  平台在期限之后退回条目，通知回到 `open`，下一轮巡检即按逾期处理；需要再给时间就先延期。
- 逾期升级只允许**限制 / 冻结 / 停运**：永久性的封禁与归档必须由人来决定。
  当前治理已不轻于升级措施时不再执行（避免把停运「升级」成冻结），原因记在 `escalation_error`。
- 截止前按策略 `notice.remindBeforeHours` 提醒应用管理员一次（`reminded_at`），延期后重新提醒。

## 违规记分与信用分

`app_governance_strikes`：每条记分有到期时间（策略 `strike.validityDays`），可撤销（理由必填、留在记录上）。

- 信用分 = 100 − 未到期且未撤销的记分之和，最低 0（`ComputeCredit`）。
- 信用分**不直接触发处置**：处置永远是人做的决定。它的执行点是处置面板与工作台的「建议档位」
  （`Recommend`，阈值 `strike.thresholds` 必须严格递减）与总览列表的「信用偏低」筛选。
- 记分来源：结案（违规成立）与手动记分，两者都会通知应用管理员。

## 计划治理

`app_governance_schedules`：预约在某个时刻执行一次治理动作（最远一年）。

- 预约时以「执行时刻、从正常状态出发」跑一遍 `planGovernanceAction` 预检，不合法的计划不进库。
- 期限用时长表示、从执行时刻起算（不收绝对到期时间）。
- 危险档位按**预约那一刻**操作者的权限判定并随计划落库（`actor_can_danger`）。
- 到点由 API 实例的后台循环认领（`FOR UPDATE SKIP LOCKED`）执行，失败记 `failed` 与原因并提醒预约人。
- 应用侧只看得到平台选择了「通知应用管理员」的计划。

## 申诉

被治理应用的管理员在应用详情「平台治理」区块提交，平台管理员在 `/platform?tab=appeals` 审理。

```mermaid
stateDiagram-v2
  [*] --> pending: 提交（计时开始）
  pending --> reviewing: 受理
  reviewing --> pending: 放回队列
  pending --> need_info: 要求补充（计时暂停）
  reviewing --> need_info: 要求补充
  need_info --> reviewing: 补充材料（重新计时）
  reviewing --> approved: 通过（默认一并解除）
  reviewing --> partial: 部分通过（减轻措施）
  reviewing --> rejected: 驳回
  pending --> withdrawn: 撤回
  reviewing --> withdrawn
  need_info --> withdrawn
  rejected --> [*]: 窗口期内可申请复审（level 2）
```

- **资格**只有一个判据 `EvaluateAppealEligibility`（应用侧按钮与 `SubmitAppeal` 的拒绝理由同源）：
  同一应用同时只有一份进行中的申诉（DB 部分唯一索引兜底）；「一段治理」（从当前治理的 `start_at` 算起）
  最多 `appeal.maxPerEpisode` 次，**撤回也计次**（否则提交—撤回可以无限刷新审核队列）；
  驳回后 `appeal.cooldownHours` 内不能再交。
- **处理时限** `appeal.slaHours`：提交与补充材料后重新计时，要求补充期间暂停；超时由巡检提醒受理人
  （没有受理人时提醒超级管理员），每份只提醒一次。
- **对话**：`app_governance_appeal_messages`，平台可回复、要求补充、写内部备注（`internal`，应用侧看不到）；
  平台一方在应用侧统一显示为「平台」。回复与要求补充会顺带受理。
- **部分通过**：`ResolvePartialRelief` 校验减轻措施 —— 档位不能更重、限制项只能减少、期限不能晚于当前到期，
  且至少有一样真的更轻；经 `Apply` 以 `appeal_partial` 落流水，实际措施记在 `decision_detail`。
- **通过**时先解除再裁决：反过来一旦解除失败，被治理方看到的是「通过了却还是用不了」。
- **复审**：初审驳回后 `appeal.secondLevelWindowDays` 天内可申请一次（每份初审最多一份复审，唯一索引兜底）；
  复审须持危险操作权限，且**不能是初审裁决人**。
- 平台人工解除或治理到期时，还在办的申诉随之结案（`closeOpenAppealOnRestore`）。
- 部分通过与驳回必须写给申诉方的答复；裁决经管理员收件箱通知应用的全部管理员。

## 关注名单、标签与异常信号

- `app_governance_profiles`：关注、关注理由、标签（最多 12 个、每个 24 字以内、不分大小写去重）、内部备注。只在平台侧可见。
- 异常信号（`EvaluateSignals`，阈值在策略 `signals`）：注册突增（今日 ÷ 前 7 天日均）、登录失败率、
  封禁比例、近 30 天退款率。每种都要同时满足「比例」与「最小基数」，否则只有三个用户的测试应用会天天报警。
  信号只提示不处置；一键立案的案件记 `signal_key`，同一应用同一信号同时只有一件未结案件（唯一索引）。

## 治理策略

`platform_settings` 键 `governance.policy`（`platformdomain.Policy`）。读取与保存都过 `Normalize`：
缺的键保持默认（解码到默认值上）、越界值拉回合理范围、阈值不递减时回到默认。每一项都有执行点：

| 项 | 执行点 |
|---|---|
| `appeal.minLength / maxLength` | `SubmitAppeal` / `EscalateAppeal` / 申诉消息 |
| `appeal.maxPerEpisode / cooldownHours / secondLevel*` | `EvaluateAppealEligibility` |
| `appeal.slaHours` | 提交、补充材料时重设 `due_at`；巡检超时提醒 |
| `strike.*` | 结案与手动记分的到期时间与默认分；信用分建议档位；「信用偏低」筛选 |
| `notice.defaultDays / maxItems / remindBeforeHours` | `CreateNotice`；巡检截止前提醒 |
| `signals.*` | `EvaluateSignals` |

修改需要危险操作权限：它决定全站应用的申诉权利与记分口径。

## 后台巡检

API 实例每 15 秒一轮（Worker 只收敛快照）：到期恢复 → 执行到点计划 → 整改逾期升级 → 整改截止提醒 →
申诉超时提醒 → 刷新快照与策略。各步失败互不影响；会抢同一批记录的步骤都用 `SKIP LOCKED` 或条件更新，
多实例不会重复执行。

## 权限模型

| 权限点 | 能做什么 | 默认授予 |
|---|---|---|
| `platform:app:read` | 总览、应用、工作台、案件、申诉、整改、记分、计划、流水、策略的查看与导出 | 平台管理员 |
| `platform:app:govern` | 限制 / 冻结 / 停运 / 解除；立案、取证、整改、记分、计划、关注与标签 | 平台管理员 |
| `platform:app:danger` | 封禁 / 归档 / 强制下线全站会话 / 修改治理策略 / 复审 | **仅超管** |
| `platform:appeal:review` | 申诉的受理、对话、要求补充与裁决 | 平台管理员 |

**这些权限点只在全局作用域下有意义。** `/api/admin/platform/*` 的整个前缀在
`resolveAdminPermission` 里恒返回 `appScoped=false`，原因是：`scopeMatches` 在
`requestAppID` 非空时会认可「绑定到该应用的角色」所持有的权限点 —— 一旦治理路由变成应用级，
被冻结应用自己的管理员只要拿到 `platform:app:govern` 就能给自己解封。
`internal/middleware/admin_permission_test.go` 里有用例钉住这条。

## 接口

### 平台侧（全局作用域）

| 方法 | 路径 | 权限 |
|---|---|---|
| GET | `/api/admin/platform/catalog` | 任意管理员（静态目录：状态、能力、时长、类别、严重度、信号） |
| GET | `/api/admin/platform/overview`、`/apps`（`keyword state focus tag sortBy sortOrder`） | read |
| GET | `/api/admin/platform/governance/dashboard?tz=` | read |
| GET | `/api/admin/platform/governance/signals`、`/tags` | read |
| GET / PUT | `/api/admin/platform/governance/settings` | read / **danger** |
| POST | `/api/admin/platform/governance/attachments`（multipart `file`） | govern |
| GET | `/api/admin/platform/governance/export/actions`、`/export/appeals`（CSV，与列表同一组筛选，上限一万条） | read |
| GET / POST | `/api/admin/platform/apps/:appkey/governance`（工作台 / 执行动作） | read / govern |
| POST | `/api/admin/platform/apps/batch-governance` | govern |
| POST | `/api/admin/platform/apps/:appkey/revoke-sessions` | danger |
| PUT | `/api/admin/platform/apps/:appkey/profile` | govern |
| POST | `/api/admin/platform/apps/:appkey/cases`（`signal` 有值时由信号立案） | govern |
| POST | `/api/admin/platform/apps/:appkey/notices`、`/strikes`、`/schedules` | govern |
| GET | `/api/admin/platform/governance/actions`（`appid caseId operatorId action state kind keyword from to`） | read |
| GET | `/api/admin/platform/governance/appeals`（`status open closed level assigneeId overdue keyword from to`） | read |
| GET | `/api/admin/platform/governance/appeals/:appealId` | read |
| POST | `…/appeals/:appealId/claim`、`/release`、`/messages`、`/review` | appeal:review |
| GET | `/api/admin/platform/governance/cases`（`status open severity category assignee=me\|none keyword`）、`/cases/:caseId` | read |
| PUT / POST | `…/cases/:caseId`、`/assign`、`/notes`、`/evidence`、`/close`、`/reopen` | govern |
| PATCH / DELETE | `…/cases/:caseId/evidence/:evidenceId` | govern |
| GET | `/api/admin/platform/governance/notices`（`appid caseId status open overdue`）、`/notices/:noticeId` | read |
| POST | `…/notices/:noticeId/review`、`/cancel`、`/extend` | govern |
| GET / POST | `/api/admin/platform/governance/strikes`、`/strikes/:strikeId/revoke` | read / govern |
| GET / POST | `/api/admin/platform/governance/schedules`、`/schedules/:scheduleId/cancel` | read / govern |

### 应用侧（应用作用域，治理中心）

| 方法 | 路径 | 权限 |
|---|---|---|
| GET | `/api/admin/apps/:appkey/governance`（治理中心：状态、信用、记分、公开案件、整改、申诉、计划、记录、申诉资格） | `app:read` |
| GET | `/api/admin/apps/:appkey/governance/history` | `app:read` |
| GET | `/api/admin/apps/:appkey/governance/appeals/:appealId` | `app:read` |
| POST | `/api/admin/apps/:appkey/governance/appeals` | `app:write` |
| POST | `…/appeals/:appealId/messages`、`/withdraw`、`/escalate` | `app:write` |
| POST | `/api/admin/apps/:appkey/governance/notices/:noticeId/respond` | `app:write` |
| POST | `/api/admin/apps/:appkey/governance/attachments`（multipart `file`，存平台存储） | `app:write` |

应用侧的返回都经过 `ForApp`：去掉内部备注、证据（除非标为可见）、操作者来源地址，平台工作人员显示为「平台」。

治理动作请求体：

```json
{
  "action": "freeze",
  "reason": "批量注册异常，风控命中 3 万次",
  "durationSeconds": 604800,
  "restrictions": { "blockRegister": true },
  "revokeSessions": true,
  "notifyAdmins": true,
  "caseId": 12,
  "note": "内部：与风控名单核对过"
}
```

`restrictions` 只在 `restrict` / `update` 生效，其余档位用服务端预设 ——
不让前端传一组限制、后端按另一组执行。`endAt` 与 `durationSeconds` 二选一，都不传即无限期。
`reason` 对被治理方可见，`note` 只在平台侧可见。

## 错误码

| 码 | 含义 |
|---|---|
| 40330–40336 | 对应七项能力被限制（登录 / 注册 / 接口 / 支付 / 存储 / 通知 / 管理端写） |
| 40337 / 40338 | 需要治理权限 / 需要危险操作权限（含复审） |
| 40339 | 状态机非法（如对未治理的应用执行「调整治理」） |
| 40031–40038 | 入参问题（动作 / 理由 / 期限 / 限制项 / 申诉内容 / 裁决 / 无需申诉） |
| 42232–42239 | 案件 / 整改 / 记分 / 计划 / 申诉消息 / 部分通过 / 档案 / 附件的入参问题 |
| 40493 / 40494 | 应用不存在 / 申诉不存在 |
| 40436 / 40437 / 40438 | 案件 / 整改通知 / 记分、计划或证据不存在 |
| 40904 | 该应用已有进行中的申诉 |
| 42223 / 42224 / 42225 / 42229 | 案件 / 整改 / 申诉 / 计划的状态不允许这个操作 |
| 42227 | 不能申请复审，或复审须由另一位审核人处理 |
| 42228 | 该应用就这个信号已有未结案件 |
| 42926 | 申诉次数已用完或在冷却期（HTTP 429） |

面向被拒方的文案只说「被平台怎么了、哪一项不可用、到什么时候」，
**不带操作者与证据** —— 那些是内部信息。

## 判定为什么走内存

登录与每次带令牌的请求都要判一次，打库不现实。因此：

- 状态表在内存里留一份快照（只装非 `active` 的行，绝大多数应用不占内存）
- 本实例的写操作立即刷新
- 跨实例靠后台 tick 收敛，默认 **15 秒**
- 需要强一致的场景（管理端读详情）走 `Get`，直接读库
- 快照里残留的过期记录按时间直接放行，用户不必多等一个 tick

治理表读不出来时快照为空 = 全部放行（fail-open），与防火墙同取向：
读不出规则就把整个平台锁死，代价远大于漏放一会儿。

## 到期与副作用

- 到期结算由 **API 实例唯一负责**（`RunExpiry`，`FOR UPDATE SKIP LOCKED`）。
  Worker 只 `StartReadOnly` 收敛快照，否则流水里会出现两条「到期自动恢复」。
- 状态与流水（以及挂着的案件推进）**同事务**落库：只写状态会失去追责依据，只写流水会让判定读到旧结论。
- 副作用（踢会话、发通知、结案进行中的申诉）在事务提交**之后**，且失败不回滚 ——
  治理结论已经生效，回滚反而会造成「库里没封、判定已封」的错位。
  会话数事后回写进流水（Redis 与 Postgres 不共享事务）。
- 通知一律走管理员收件箱：应用侧链接到 `/apps/{appKey}?tab=governance`，平台侧链接到工作台或申诉台。

## 数据表

| 表 | 作用 |
|---|---|
| `app_governance_states` | 每应用一行的当前状态（判定读它），`case_id` 指向依据的案件 |
| `app_governance_actions` | 只增不改的动作流水（`case_id`、内部备注 `note`） |
| `app_governance_appeals` | 申诉（层级、受理人、处理时限、部分通过措施、内部备注） |
| `app_governance_appeal_messages` | 申诉对话（含内部备注） |
| `app_governance_cases` / `_case_events` / `_evidence` | 案件、办案时间线、证据 |
| `app_governance_notices` / `_notice_items` | 整改通知与逐条要求 |
| `app_governance_strikes` | 违规记分 |
| `app_governance_schedules` | 计划治理 |
| `app_governance_profiles` | 关注名单、标签、内部备注 |

迁移：`000067_platform_governance`、`000192_platform_governance_cases`（存量申诉的陈述补进对话表）。

测试：纯规则在 `internal/domain/platform/rules_test.go`、`internal/service/platform_governance_*_test.go`；
端到端 `TestPlatformGovernanceIntegration`（真 Postgres，`AEGIS_TEST_PG_DSN`）走完立案、整改逾期升级、
申诉多轮与部分通过、复审、记分、计划、关注筛选、信号立案、总览与导出。

## 控制台

`/platform`（侧边栏「平台治理 → 治理台」，需 `platform:app:read`），页签同步到 URL：

- **总览** —— 待办口径的指标、30 天趋势、状态分布、异常信号（一键立案）、7 天内到期、信用偏低、待执行计划、近期动作
- **应用** —— 状态与焦点、标签、排序筛选；每行信用分与未办完的事；批量治理
- **案件** —— 未结 / 我承办 / 无人承办 / 已结案；点开 `/platform/cases/{id}` 卷宗
- **申诉** —— 三栏审理台（队列 / 对话 / 案情与裁决），`&appeal=ID` 直接打开
- **整改** —— 进行中、待验收、逾期；逐条验收、延期、撤销
- **记分与计划** / **治理流水**（展开看限制项与内部备注，导出 CSV）/ **策略**

单应用工作台 `/platform/apps/{appKey}`：页头（状态、信用分与建议档位、全部动作）、合并时间线、
现行判定、异常信号、关注与备注、申诉资格，以及案件、申诉、整改、记分、计划明细。

被治理应用的管理员在应用详情的「平台治理」区块（`?tab=governance`）答复整改、申诉、补充材料、申请复审，
查看记分、公开案件、平台已通知的计划与治理记录；应用页顶部横幅一句话说明现状并链接到这里。
