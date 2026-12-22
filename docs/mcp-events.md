# 管理端事件出口（MCP Events）

管理员关心的「新出现的待办」（新工单、退款失败、兑换待发放……）以事件的形式提供给 MCP 服务端，
MCP 服务端再按 [MCP Events 扩展](https://github.com/modelcontextprotocol/ext-events)（`io.modelcontextprotocol/events`）
以轮询、推送流、Webhook 三种方式交给 AI 助手。事件的种类与处理权限和工作台「待处理」（[dashboard-attention.md](dashboard-attention.md)）一一对应。

## 事件怎么产生

业务写入与事件记录在**同一个事务**里提交：迁移 `000210_admin_events` 在各来源表上建延迟约束触发器
（`DEFERRABLE INITIALLY DEFERRED`），触发器在提交前执行，读的是事务结束时的行。

- 同一事务里插入后又改掉的行不产生事件（例如提交后立刻撤回的申请）；回滚的事务什么都不留下。
- 状态变化类事件只在「从别的状态变成目标状态」时产生一次，之后对同一行的其他更新不再重复。
- 同一事务内同一事件只记一次（唯一索引 `(tx_id, name, dedupe_key)`）。
- 写入事件后 `pg_notify('admin_events', 事件名)`，等待中的长轮询立即醒来。

`order.unfulfilled` 是时间条件（付款 30 分钟仍未发货），没有对应的写入动作，由后台循环每分钟补记一次，每单只记一次，
条件与「待处理」的待履约队列同一段（`UnfulfilledOrderWhere`）。

## 事件目录

| 事件 | 何时产生 | 处理权限 | 放行范围 |
|---|---|---|---|
| `ticket.created` | 新工单 | `ticket:read` | 工单可见范围：有权限的应用、所在处理组、本人受理或提交的 |
| `feedback.created` | 新反馈（不含功能提议） | `ticket:read` | 同上 |
| `number_application.created` | 新号码申请 | `app:number:grant` | 按应用 |
| `order.unfulfilled` | 付款 30 分钟仍未履约 | `payment:write` | 按应用 |
| `order.review` | 订单标记为待人工处理 | `payment:write` | 按应用 |
| `refund.failed` | 退款变为失败 | `payment:write` | 按应用 |
| `store.redemption_pending` | 兑换进入待人工发放 | `app:points_store:fulfill` | 按应用 |
| `store.gift_review` | 赠送进入审核 | `app:points_store:gift_review` | 按应用 |
| `lottery.fulfill_pending` | 抽中需人工发放的奖品 | `app:lottery:fulfill` | 按应用 |
| `item_grant.attention` | 物品发放进入待人工处理或失败（`data.status` 区分） | `app:item_grant:fulfill` | 按应用 |
| `promo.submitted` | 推广活动新提交 | `app:promo:review` | 按应用 |
| `level_reward.failed` | 等级奖励发放失败 | `app:level:reward` | 按应用 |
| `ban_appeal.created` | 新封禁申诉 | `app:user:appeal:review` | 按应用 |
| `account_deletion.review` | 注销申请进入人工审核 | `app:user:deletion:review` | 按应用 |
| `crash.issue_opened` | 出现新崩溃问题（同应用、类型、标题此前没有未处理报告） | `app:crash:resolve` | 按应用 |
| `governance.appeal_created` | 应用方提交治理申诉 | `platform:appeal:review` | 平台级 |
| `governance.notice_submitted` | 应用方针对整改通知提交材料 | `platform:app:govern` | 平台级 |
| `governance.notice_received` | 平台向应用发出整改通知 | `app:governance:appeal` | 按应用 |
| `role_application.created` | 新角色申请 | `role_application:review` | 按应用 |
| `site.audit_pending` | 站点提交或修改后待审核 | `site:audit` | 按应用 |
| `org.invitation_received` | 收到组织或部门邀请 | 无 | 只给被邀请人 |

每类事件 `data` 的字段见目录接口返回的 `payloadSchema`（`internal/service/admin_event_catalog.go`），与触发器里 `jsonb_build_object` 的键一致。
风控复核单（在风控服务里）与组织审批（审批人按步骤解析）不产生事件。

## 游标：不漏、不重

事件的位置是 `(tx_id, id)`，对外写作 `"事务号.事件ID"`。读取只看 `tx_id` 小于当前快照 `xmin` 的行：
比 `xmin` 小的事务都已结束，之后提交的事件 `tx_id` 一定不小于这次的 `xmin`，排不到已读位置的前面。

- 取快照 `xmin` 与读事件在同一条语句里完成（`WITH h AS (SELECT pg_snapshot_xmin(pg_current_snapshot()))`）。
- 一批读完（没有更多）时游标推进到 `(xmin, 0)`，下次不再从头扫被过滤掉的事件。
- 代价：数据库里有长时间未提交的写事务时，它之后提交的事件要等它结束才出现。

## 接口

AdminAuth，MCP 密钥与控制台会话都能调；不进审计日志（订阅方持续长轮询）。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/admin/mcp/events/catalog` | 当前凭证能订阅的事件类型：`{items: [{name, title, description, permission, scope, payloadSchema}]}` |
| GET | `/api/admin/mcp/events` | 按游标取事件 |

`/events` 的参数：

| 参数 | 说明 |
|---|---|
| `types` | 逗号分隔的事件类型，必填 |
| `app` | appKey 或数字应用 ID，只看这个应用 |
| `cursor` | 上次返回的游标；不给且不给 `since` 时只返回当前位置（从现在开始订阅） |
| `since` | RFC 3339 时间，只要这之后发生的事件（回放） |
| `limit` | 每批条数，默认 50，上限 200 |
| `wait` | 没有新事件时最多等几秒（长轮询），上限 30 |

返回 `{events: [{id, name, occurredAt, cursor, data}], cursor, from, truncated, hasMore}`：
`cursor` 是这一批之后的位置；`truncated` 为真表示中间可能漏了事件：请求的位置已被清理（从 `from` 接着读），或续读时 `since` 跳过了游标之后的事件。

放行：

- 每类事件按处理权限点与生效权限集（`EffectivePermissions`，与「待处理」同一段 `attentionScopeFor`）算可见应用；没有权限时返回 40311。
- 工单与反馈沿用 `TicketService.ResolveScope`；密钥范围须含 `ticket:read`（40164）。
- 密钥限定了应用时，只放行这些应用的事件；`app` 落在密钥范围外返回 40165。
- 未知事件类型 40404，应用不存在 40402，游标格式不对 40000。

## 保留与清理

事件保留 7 天。后台循环每小时删除过期事件，并把清理到的位置记在 `admin_event_retention`；
落在清理位置之前的游标读取时标记 `truncated`。多实例同时运行时，清理与补记都靠事务级咨询锁只由一个实例动手；
新事件通知由每个实例各自 `LISTEN`（独占一条按池的连接参数单独建立、不挂查询追踪的连接，断开后退避重连），没收到通知时每秒复查一次。

## MCP 服务端

`mcp/src/events/` 把这两个接口实现为 MCP Events 扩展：

- `events/list`：读目录，每类事件给出 `inputSchema`（只有可选的 `app`）与 `payloadSchema`。
- `events/poll`：直接转成一次 `/events` 读取，游标原样传递。
- `events/stream`：按订阅长轮询 `/events`，事件以 `notifications/events/event` 推送，空闲时发心跳。
- `events/subscribe`（Webhook）：服务端代客户端轮询，按 Standard Webhooks 签名投递，含地址验证、防内网地址、退避重试与挂起。

## 文件

| 位置 | 内容 |
|---|---|
| `migrations/postgres/000210_admin_events.*` | 事件表、清理位置表、`admin_event_emit` 与各来源表的触发器 |
| `internal/repository/postgres/admin_event_repository.go` | 按游标读取、清理、补记未履约订单、LISTEN |
| `internal/service/admin_event_service.go`、`admin_event_catalog.go` | 放行判定、长轮询、后台循环；事件目录 |
| `internal/transport/http/admin_mcp_event_handlers.go` | 两个接口 |
| `internal/service/admin_event_integration_test.go` | 真库集成测试 |

## 测法

```
AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestAdminEventsIntegration
```

覆盖：触发器产生事件与内容、同事务改掉与回滚不产生事件、未提交的早事务挡住后面的事件且提交后按事务顺序出现、分页、
回放下限跳过事件时标记截断、提议不算反馈、崩溃问题只记第一份、退款失败只记一次、未履约补记只记一次、无权限 40311、未知类型 40404、
只给本人的邀请、密钥限定应用、长轮询被通知唤醒、清理后旧游标标记截断。迁移在测试库上连跑两遍，验证可重复执行。
