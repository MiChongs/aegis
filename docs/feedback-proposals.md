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

处理人在控制台「新功能提议」页签打开一条提议，用阶段胶囊改阶段，工单状态由后端跟着改
（`TicketService.SetProposalPhase`，改状态走 `ChangeStatus`，权限、重开、通知提议人与服务台改状态一致）：

| 改为 | 结论 | 投票 | 工单状态 |
|---|---|---|---|
| 投票中 | 清掉 | 已过截止时刻的重新开放 7 天 | 已有结论的重开为处理中 |
| 待做 | `planned` | 截止时刻提前到此刻 | 已有结论的重开为处理中 |
| 已上线 | 不动 | 不动 | 已解决，说明作为解决说明发给提议人 |
| 未通过 | `declined` | 截止时刻提前到此刻 | 不采纳，说明作为不采纳理由告知提议人 |
| 已结束 | 清掉 | 不动 | 已关闭；已上线的先重开再关闭（否则带着解决时间仍算已上线） |

每次阶段变化在时间线记一条 `proposal_phase`（「提议阶段 投票中 → 待做」），状态变化另有 `status_changed`。

## 反馈台与排队

意见反馈的反馈台不列提议：列表 `GET /api/admin/tickets`、统计 `GET /api/admin/tickets/stats`、
按应用计数 `GET /api/admin/tickets/apps` 带 `proposals=exclude` 时排除提议（仓储层 `ticketNotProposal`）。
不带这个参数时照旧包含提议（工单中心、导出、MCP 的工单列表都是这样）。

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
- 对外只露提议人的昵称与头像。联系方式、设备信息、之后的补充与处理人的回复都不公开。
- 不公开的提议（未通过、已结束）只有提议人自己还能打开详情，别人一律 40480。

错误码：40480 提议不存在（不是本应用的、已不公开的也这样回答）；40986 投票已结束（期满后投票或改票）；
`vote` 取值不对 40000。截止判定与写入在同一句 SQL 里，截止前后的并发投票不会漏网。

## 管理端

`GET /api/admin/tickets/proposals?appid=&phase=&sort=&page=&limit=`：可见范围内的全部提议（含未通过、已结束），
可见范围与工单列表同一套。`phase` 可为五个阶段之一；`sort` 为 `latest` / `want`（想要多的在前）/ `votes`（参与多的在前）。
返回工单列表项加 `proposal` 区块（`wantCount`、`unwantCount`、`votingEndsAt`、`phase`、`phaseText`、`public`），
另有 `phases`：各阶段条数（不受 `phase` 筛选影响）。

工单详情 `GET /api/admin/tickets/:id` 对提议也带同样的 `proposal` 区块（含 `decided`）。

`POST /api/admin/tickets/:id/proposal-phase`：`{"phase": "voting|planned|done|declined|closed", "note": "选填"}`，
规则见上面「处理人定阶段」，返回改完的详情。不是提议 40480，阶段不对 40000，无权改状态或重开 40311。

控制台在意见反馈的「新功能提议」页签；MCP 工具 `tickets_proposals`。
