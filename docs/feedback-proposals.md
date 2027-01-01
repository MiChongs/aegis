# 新功能提议

用户在「公开提议」分类下提交的意见反馈，同时公开为一条新功能提议：同一应用的所有用户都能看到，
投「想要」或「不想要」。投票期 7 天，期满想要多于不想要就进入「待做」，否则不再公开。
提议仍然是一条反馈（`kind=feedback` 的工单），但不和普通反馈一起处理：控制台意见反馈的反馈台不列提议，
提议在「新功能提议」页签里按阶段处理（回复、备注、发奖励与反馈台同一套），排队也不收提议。

## 分类开关

`ticket_categories.proposal`：只对反馈分类有效，工单分类保存时一律为假。
平台级「功能建议」（`feedback_feature`）由迁移 000189 打开，并改名为「新功能提议」（运营改过名字的保留原名）。
保存分类时不带 `proposal` 表示保持原值。

开关只影响之后的提交：打开以前在这个分类下提交的反馈不会补登为提议，提交时用户以为是私下反馈。

用户端分类接口 `GET /feedback/categories` 的每项带 `proposal`，客户端据此在提交前提示「提交后所有用户都能看到」。

## 按应用暂停提交

在「意见反馈 → 设置」顶部使用「允许提交新功能提议」。进入设置时沿用当前应用，选择平台级时提示先选择应用。该开关管理整个应用的提议提交，放在配置范围下方，切换分类筛选或设置分节时始终可见。「设置 → 分类」中的「公开提议」决定哪些分类产生公开提议。

管理接口为 `GET /api/admin/tickets/proposal-policy?appid=…` 和同地址的 `PUT`，写入正文为 `{"enabled":false}`。读取需该应用的工单查看或配置权限，修改需配置权限。

读写共用处理函数，使用 `ShouldBindQuery` 绑定 `AppIDQuery`，通过 `bind` 绑定 PUT 正文。直接读取查询字符串会让 `docsgen` 把 PUT 的开关值识别成 GET 查询参数。

`apps.proposal_submission_enabled` 默认开启。关闭后，提议列表与公开提议分类返回 `submissionPaused: true`。客户端保留入口和分类，提示「暂时停止接收新功能提议」。提交事务检查应用开关并持有共享行锁，暂停时返回 40973，不创建工单、提议或首票。普通反馈、已有提议的浏览、投票和评论规则保持不变。

## 数据

| 表 | 内容 |
|---|---|
| `feedback_proposals` | 一条提议一行：`ticket_id`（主键，随工单删除）、`appid`、`voting_ends_at`（提交时刻 + 7 天）、`decision`（处理人结论 `planned` / `declined`，空为没定过，迁移 000193） |
| `feedback_proposal_votes` | 每人每条一票：`vote` 为 1 想要、-1 不想要；随提议或账号删除 |

提交时与工单在同一事务里登记，提议人自动投一票「想要」，所以一条新提议是「1 人已参与」。
票数每次从投票表里数，账号注销后它的票随之删除，人数不会对不上。

## 阶段

阶段不落库，由工单状态、处理人结论、票数与截止时刻算出（`domain/ticket/proposal.go` 的 `ProposalPhase`，
仓储层 `proposalPhaseSQL` 是同一套规则的 SQL 写法，集成测试核对两边一致），所以不需要定时任务去结算。

| 阶段 | 条件（按顺序判定） | 对用户公开 |
|---|---|---|
| `done` 已上线 | 已解决，或解决后关闭 | 是 |
| `declined` 未通过 | 不采纳且处理人结论为未通过 | 否 |
| `closed` 已结束 | 其余不采纳、已撤销，或未解决就关闭 | 否 |
| `planned` 待做 | 处理人结论为待做 | 是 |
| `voting` 投票中 | 还没到截止时刻 | 是 |
| `planned` 待做 | 期满且想要多于不想要 | 是 |
| `declined` 未通过 | 期满且想要不多于不想要（含没人投） | 否 |

截止时刻本身算期满。处理人结论只在工单状态与它相符时起作用（`ProposalDecisionInForce`）：
定为未通过后又被重开、定为待做后又被关闭，都回到按状态与票数判定。管理端的 `proposal.decided` 表示当前阶段由结论定出。

## 处理人定阶段

控制台和 MCP 通过 `POST /api/admin/tickets/:id/proposal-phase` 修改提议阶段，MCP 工具名为 `tickets_set_proposal_phase`。
提议的操作、时间线和通知使用 `proposal.phase`。服务端在同一事务里保存结论、截止时刻、上线说明、阶段事件以及供权限和统计使用的工单字段。

| 改为 | 结论 | 投票 | 工单状态 |
|---|---|---|---|
| 投票中 | 清掉 | 已过截止时刻的重新开放 7 天 | 已有结论的重开为处理中 |
| 待做 | `planned` | 截止时刻提前到此刻 | 已有结论的重开为处理中 |
| 已上线 | 不动 | 不动 | 已解决，说明作为解决说明发给提议人 |
| 未通过 | `declined` | 截止时刻提前到此刻 | 不采纳，说明作为不采纳理由告知提议人 |
| 已结束 | 清掉 | 不动 | 已关闭，同时清除原有的解决时间 |

每次阶段变化记录一条 `proposal_phase`。早期改阶段会调用普通工单的状态流程，同时写入状态与阶段事件。
读取历史详情时，将同一处理人连续操作产生的状态说明合并到阶段记录，原始审计数据保留。普通反馈仍显示工单状态。
直接改提议的工单状态、批量改状态或关闭、回复附带 `nextStatus` 均返回对应条目的错误（40974）。回复和指派保留当前提议阶段。并发修改出现阶段冲突时返回 40975，重新读取详情后处理。

## 控制台入口

「意见反馈」统一提供反馈台、新功能提议、短号申请、统计分析和设置。反馈和工单共用服务台，原来按类型各自注册页面，两处配置入口指向同一套设置。反馈台和统计分析现在用同一个类型选择器，默认显示用户反馈。切换类型保留应用，清除上一类型的详情、搜索、队列和筛选。内部工单继续按管理员权限和处理组归属控制，应用用户只访问反馈。

| 页面 | 控制台地址 |
| --- | --- |
| 用户反馈 | `/feedback?id=42` |
| 内部工单 | `/feedback?kind=ticket&id=42` |
| 内部工单统计 | `/feedback?tab=analytics&kind=ticket` |
| 应用设置 | `/feedback?tab=settings&app=10000` |
| 通知出口的投递记录 | `/feedback?tab=settings&section=notify&notify=deliveries` |

历史 `/tickets` 链接自动转到对应页面，保留原应用、记录编号和筛选条件。设置中单独选择的范围用 `scope` 表示，优先于 `app`。通知出口沿用平台统一配置及通知权限，子页面参数 `notify` 与设置分节 `section` 各自独立。

### 应用切换

应用选择器使用 `GET /api/admin/tickets/apps?kind=feedback`。按工单分组只能得到有可见记录的应用，
因此汇总还会补齐有 `ticket:read` 权限的应用和自己创建的应用，零条记录时计数为 0。
按人员或处理组获得的工单仍按可见记录统计。创建人决定分组和排序，只有显式选择 `own=true` 才筛选自建应用。

反馈台、新功能提议、短号申请与统计分析共用 `useAppScope`。原先切换应用与清除页码分别调用
Next.js 路由和 nuqs，两次写入可能读取不同的地址，导致新选择被旧地址覆盖。
现在用 `useQueryStates` 同时更新 `app`、`own`，清除 `id`、`pid`、`category`、`ppage` 和 `npage`，
保留阶段、排序、申请状态与搜索条件。切换应用时，列表只展示所选应用的数据。

## 反馈台与排队

意见反馈的反馈台不列提议：列表 `GET /api/admin/tickets`、统计 `GET /api/admin/tickets/stats`、
按应用计数 `GET /api/admin/tickets/apps` 带 `proposals=exclude` 时排除提议（仓储层 `ticketNotProposal`）。
导出和 MCP 查询省略该参数时，反馈结果包含提议。

提议不排队：建单时不入队；「在队列里」的判定（`ticketQueueWaiting`）也排除提议，排队上线前提交、早先入过队的提议同样不占位置。

## 用户端接口（需登录）

| 接口 | 说明 |
|---|---|
| `GET /feedback/proposals?phase=&sort=&page=&limit=` | 本应用公开阶段的提议。`phase` 可选 `voting` / `planned` / `done`，空为三者全部；`sort` 为 `latest`（默认）或 `hot`（参与人数多的在前）；`limit` 至多 50 |
| `GET /feedback/proposals/:id` | 详情：完整描述 `content` 与提议本身（首条消息）的图片 `images` |
| `PUT /feedback/proposals/:id/vote` | `{"vote": "want" \| "unwant" \| "none"}`，`none` 撤回；返回投完的提议 |

列表项与详情的字段：`id`（字符串）、`title`、`preview`（正文开头）、`author.name` / `author.avatar`、
`participants`（已参与人数）、`myVote`（`want` / `unwant` / 空串）、`phase` / `phaseText`、`votingEndsAt`、
`canVote`、`mine`（是不是我提的）、`imageCount`、`createdAt`。

- 投票中只给 `participants`，不给想要与不想要各多少，免得后来的人跟着票数投；投票结束后才有 `wantCount` / `unwantCount`。
- 对外只露提议人的昵称与头像。联系方式、设备信息、之后的补充与处理人的回复都不公开；要公开说明，处理人以官方身份发评论（见「评论」）。
- 不公开的提议（未通过、已结束）只有提议人自己还能打开详情，别人一律 40480。

错误码：40480 提议不存在（不是本应用的、已不公开的也这样回答）；40986 投票已结束（期满后投票或改票）；
`vote` 取值不对 40000。截止判定与写入在同一句 SQL 里，截止前后的并发投票不会漏网。

## 评论

能打开一条提议的人都能看它的评论。投票中与待做阶段可以发评论、点赞；已上线与不再公开的只能看，
发评论、点赞得到 40987（`ticketdomain.ProposalCommentsOpen`）。评论是一层平铺的，不做楼中楼。

| 表 | 内容 |
|---|---|
| `feedback_proposal_comments` | 一条评论一行：`ticket_id`（随提议删除）、`appid`、`author_type`（`user` / `admin`）、`user_id`（随账号删除）或 `admin_id`、`content`（迁移 000207） |
| `feedback_proposal_comment_likes` | 每人每条一个赞；赞数每次从这里数 |
| `feedback_proposal_comment_reports` | 每人每条举报一次，带选填理由 |
| `ticket_attachments.comment_id` | 评论配图：沿用反馈附件的上传通道，上传时三个归属都为空，发评论时在同一事务里挂上 |

- 作者署名是此刻的昵称（没有昵称用账号），改了昵称旧评论跟着变。提议人自己的评论 `role=author`。
- 处理人在控制台以官方身份发评论（`role=official`）：用户端以应用名署名、不带头像（客户端画应用图标），排序时总在最前。
- 正文去掉首尾空白后 1000 字内，配图至多 4 张；只发图不写字可以，两样都没有 40000。
- 配图只认本人上传、类型为图片、还没挂到任何地方的附件，对不上 42271，整条评论不落库。挂到评论上的图不能再用在反馈里，反之亦然。
- 同一用户每小时 20 条、每天 100 条，超了 42965。
- 自己的评论任何阶段都能删；删别人的 40316。别人的评论可以举报（自己的 40000），重复举报只记第一次。
- 列表项与提议详情多一个 `commentCount`（含官方评论）；管理端 `proposal` 区块同样有 `commentCount`。

用户端接口（需登录）：

| 接口 | 说明 |
|---|---|
| `GET /feedback/proposals/:id/comments?sort=&page=&limit=` | `sort` 为 `hot`（默认，赞多的在前）或 `latest`；官方评论总在最前。`limit` 至多 50。另给 `canComment` |
| `POST /feedback/proposals/:id/comments` | `{"content": "", "imageIds": []}`，图片先经 `POST /feedback/attachments`（`kind=image`）上传；返回发出的评论 |
| `DELETE /feedback/proposals/:id/comments/:commentId` | 删除自己的评论 |
| `PUT /feedback/proposals/:id/comments/:commentId/like` | `{"liked": true \| false}`，幂等；返回改完的评论 |
| `POST /feedback/proposals/:id/comments/:commentId/report` | `{"reason": "选填，200 字内"}` |

评论字段：`id`（字符串）、`content`、`images`（同反馈附件）、`author.name` / `author.avatar`、`role`（`author` / `official` / 空串）、
`likeCount`、`liked`、`mine`、`createdAt`。40482 评论不存在（不属于这条提议的也这样回答）。

管理端接口（细粒度权限在 `TicketService`）：

| 接口 | 说明 |
|---|---|
| `GET /api/admin/tickets/:ticketId/proposal-comments?sort=&reported=&page=&limit=` | 能看这张单子即可。`reported=true` 只看被举报过的；每条带 `authorType`、`userId` / `adminId`、`authorName`（官方评论是发评论的处理人）、`reportCount`；`canComment` 为此刻能不能发官方评论 |
| `POST /api/admin/tickets/:ticketId/proposal-comments` | 以官方身份发评论，要求能回复这张单子（40311）；配图经 `POST /api/admin/tickets/attachments` 上传，**不带** `ticketId` |
| `DELETE /api/admin/tickets/:ticketId/proposal-comments/:commentId` | 删除任何一条评论，要求能编辑这张单子 |

发官方评论与删除评论都在时间线记一条（`proposal_comment`、`proposal_comment_deleted`）。
MCP 工具 `tickets_proposal_comments`、`tickets_proposal_comment`、`tickets_delete_proposal_comment`。

### 引用补充建议

提议人和有回复权限的处理人在评论区选择「引用」，可预览、取消并发送图文回复。两端创建评论时可传字符串 `quoteId`。普通用户仍可直接发表评论、点赞、举报。引用操作沿用投票中和待做两个阶段，官方评论继续置顶。

迁移 000219 用 `quote_id` 关联同一应用、同一提议的公开评论。服务端写入时锁定原评论，跨提议或已删除返回 40482，普通用户请求引用返回 40316。读取时按当前署名生成一层 `quote` 摘要，含字符串 `id`、`authorName`、前 160 字 `content` 和 `imageCount`，官方以应用名署名。删除原评论后保留回复并清除引用。反馈私信和内部备注独立保存。

## 管理端

`GET /api/admin/tickets/proposals?appid=&phase=&sort=&page=&limit=`：可见范围内的全部提议（含未通过、已结束），
可见范围与工单列表同一套。`phase` 可为五个阶段之一；`sort` 为 `latest` / `want`（想要多的在前）/ `votes`（参与多的在前）。
返回工单列表项加 `proposal` 区块（`wantCount`、`unwantCount`、`votingEndsAt`、`phase`、`phaseText`、`public`），
另有 `phases`：各阶段条数（不受 `phase` 筛选影响）。

工单详情 `GET /api/admin/tickets/:id` 对提议也带同样的 `proposal` 区块（含 `decided`）。

`POST /api/admin/tickets/:id/proposal-phase`：`{"phase": "voting|planned|done|declined|closed", "note": "选填"}`，
规则见上面「处理人定阶段」，返回改完的详情。不是提议 40480，阶段不对 40000，无权改状态或重开 40311。

控制台在意见反馈的「新功能提议」页签；MCP 工具 `tickets_proposals`。
