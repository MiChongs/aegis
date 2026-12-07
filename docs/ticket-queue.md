# 工单排队

按应用开启。开启后指定类型（默认只有意见反馈 `kind=feedback`）的新单先进队列，按会员档位与优先级排出处理顺序；
处理人「领取下一张」或由系统按容量自动派单。用户端能看到「您的反馈正在排队中，前面还有 N 位」、所在通道与预计等待。
默认关闭：应用没有策略、或策略未开启时，一切与原来一样（建单即按处理组策略派人）。

代码：规则 `internal/domain/ticket/queue.go`，存取 `internal/repository/postgres/ticket_queue_repository.go`，
业务 `internal/service/ticket_queue_service.go`，接口 `internal/transport/http/ticket_queue_handlers.go`，迁移 `000183_ticket_queue`。

## 什么算「在队列里」

`queued_at` 非空 + 状态「待受理」(`open`) + 没有受理人 + 不是新功能提议。四者缺一即不在队列。

- **入队**：建单时策略覆盖这种类型、且没有明确指定受理人。管理员代用户登记的反馈同样入队。
  新功能提议不入队：它靠投票推进、在提议页处理（docs/feedback-proposals.md），早先入过队的也不算在队列里。
- **出队**：被指派、被领取、被自动派单（受理人落上时状态自动转「处理中」）、状态改走，任何路径都经 `UPDATE tickets`，
  由触发器 `trg_tickets_queue_track` 记下 `queue_left_at` 并清掉置顶。出过队又回到「待受理、无人认领」的单回到原位
  （保留原入队时刻，不重新排到队尾）。
- **开启时补队**：已在待受理、无人认领的单按建单时刻补进队列，并按提单人此刻的会员档位定级。

## 策略（一个应用一行，`ticket_queue_policies`）

| 字段 | 含义 |
|---|---|
| `enabled` | 开关 |
| `kinds` | 哪些类型进队列：`feedback` / `ticket`（工单只对管理员开放，提单人是管理员，一律普通通道） |
| `mode` | `weighted` 提前量 / `strict` 严格分级，见下 |
| `levels` | 会员通道：`[{tierId, label, boostMinutes}]`，**靠前的档位高**；`label` 为空时用户看到档位名 |
| `baseLabel` | 不持有任何已配档位的人所在的通道名，默认「普通通道」 |
| `priorityBoost` | 优先级提前量（分钟）：`{"urgent":240,"high":60}`，两种模式都生效 |
| `autoDispatch` / `agentCapacity` | 自动派单；每人手上未结（待受理 / 处理中 / 等待中）的单少于上限才派 |
| `maxLength` | 队列上限，满了新单拒收（42961）；0 = 不限 |
| `showPosition` / `showEstimate` | 用户端是否显示前面几位、预计等待 |
| `notice` | 排队卡片上的说明（≤200 字），如「工作日 9:00–18:00 处理」 |

没有配置时接口返回推荐默认值（未开启；只排反馈、提前量模式、紧急提前 4 小时 / 高提前 1 小时、每人 5 张、显示位置与预计等待），`configured=false`。
通道只能挂本应用的档位。改策略后全部在排单按新规则重排（记过档位的按记录的档位，补进来的现查会员）。

## 排序

两种模式都折算成同一组排序键，查询、索引与名次只有一套：

```
ORDER BY queue_pinned DESC, queue_rank DESC, queue_order_at ASC, id ASC
```

- **提前量 `weighted`**：`queue_rank = 0`，`queue_order_at = 入队时刻 − (档位提前量 + 优先级提前量)`。
  领航者提前 600 分钟 = 当作比实际早 10 小时提交。普通用户等得够久照样排到会员前面，不会饿死。
- **严格分级 `strict`**：`queue_rank = 档位级别`（`levels` 第一个最高），`queue_order_at = 入队时刻 − 优先级提前量`。
  会员永远在前，普通用户可能一直排不到——量大的应用慎用。
- **置顶**：管理员手动置顶的单在一切之前；出队时自动清掉。

同时持有多个已配档位时取最高的那个。**定级按提单那一刻的会员档位**；用户查看自己的反馈（详情、`/feedback/:id/queue`）时
再按他此刻的档位重新定级——刚开通会员的人立刻换到会员通道，入队时刻不变。档位快照记在 `queue_tier_id` / `queue_level`，
不挂外键：档位改名、删掉后照样按入队时的记录排。

## 预计等待

用处理速度而不是平均等待：近 24 小时出队 `r` 张、前面还有 `n` 位，预计 `(n+1) / (r / 1440)` 分钟，向上取整；
近 24 小时出队不足 3 张时不给估计。

## 领取与派单

- **领取下一张**（`POST /api/admin/tickets/queue/claim`）：有该应用回复权限的人领全队列；只是处理组成员的只领挂在自己组里的单。
  比较交换（`WHERE status='open' AND assignee_admin_id IS NULL`），两人同时领不会领到同一张，输的一方换下一张。
- **自动派单**：建单入队后立刻派一轮；worker 每 30 秒再派一轮（租约 `ticket.queue`，全集群一份），兜住「处理人结单腾出空位」
  「新成员加入处理组」。按处理顺序逐张派给手上未结单最少、且少于上限的人；挂了处理组的单只派该组成员，没挂组的派给应用下
  （含平台级）任一启用处理组的成员。一轮一个应用至多派 200 张。也可以在控制台「立即派单」。

## 接口

管理端（`/api/admin/tickets`，权限都在 TicketService 里判）：

| 接口 | 说明 | 权限 |
|---|---|---|
| `GET /queue-policy?appid=` | 读策略（通道回填档位名 `tierName`） | `ticket:read` 或 `ticket:manage` |
| `PUT /queue-policy?appid=` | 改策略，开启时补队并重排 | `ticket:manage` |
| `GET /queue?appid=&kind=&limit=` | 队列视图：概览、各通道数量、按顺序的在排单、处理人负载 | 可见该应用的工单 |
| `POST /queue/claim` `{appid, kind}` | 领取下一张；没有可领的 40469 | 回复权限或处理组成员 |
| `POST /queue/dispatch` `{appid}` | 立刻派一轮；返回 `{dispatched}` | `ticket:assign` |
| `POST /:ticketId/queue/pin` `{pinned}` | 置顶 / 取消置顶；不在队列 409 | 能指派这张单 |

列表每项带 `queuePosition`（在排时第几位），`sortBy=queue` 按排队顺序；详情带 `queue`。
时间线事件：`queued`（进入排队 / 通道调整）、`queue_pinned`、`queue_unpinned`、`queue_claimed`、`queue_dispatched`。

用户端（App 网关）：

| 接口 | 说明 |
|---|---|
| `GET /feedback/queue` | 提交前的概况：`enabled`、`length`、我的通道 `level` / `priority`、`estimatedMinutes`、`full`、`notice`、会员通道 `channels`（`current` 标出我所在的） |
| `GET /feedback/:id/queue` | 单条排队状态（轮询用）；没在排队时 `state` 为空串 |

`GET /feedback`、`GET /feedback/:id` 与提交返回的详情里每条带 `queue`（在排或已安排处理时）：

```json
{"state":"queued","position":3,"ahead":2,"length":15,"level":"SVIP 优先通道","priority":true,
 "estimatedMinutes":40,"queuedAt":"…","waitedMinutes":12,"notice":"工作日处理","text":"正在排队中，前面还有 2 位"}
```

`state=serving`：已出队、有人在处理（`text` = 「已安排专人处理，请留意回复」）；单子有了结论后不再下发 `queue`。
`showPosition=false` 时不下发 `position` / `ahead` / `length`，`text` 只说「正在排队中，请耐心等待」。

错误码：42961 `FEEDBACK_QUEUE_FULL`（429，排队人数已满）、40469（队列里没有可领取的单）。
