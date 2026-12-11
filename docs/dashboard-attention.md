# 工作台「待处理」

控制台概览页的「待处理」把各业务里等着管理员动手的队列汇到一处：服务台、交易、发放、用户与安全、平台五组，共 23 类。
每类给条数、紧急条数、等得最久的时刻、按应用的分布与最该先看的 5 条，点进去落在目标页已经筛好的列表。

接口：`GET /api/admin/dashboard/attention?app=<appKey>&owned=true`（任意已登录管理员可调，内容按处理权限裁剪）。
实现：`internal/service/dashboard_attention.go`（队列目录、权限范围、并发取数），
`internal/repository/postgres/dashboard_attention_repository.go`（通用计数与预览）。

```mermaid
flowchart LR
  A[控制台 待处理卡片] -->|GET /dashboard/attention| B[DashboardService.Attention]
  B --> C{每类队列的处理权限点}
  C -->|EffectivePermissions| D[可见应用范围]
  D -->|与 app / owned 取交集| E[并发取数 每类 3 秒]
  E --> F[(Postgres 各业务表)]
  E --> G[TicketService 工单可见范围]
  E --> H[风控服务 /v1/cases]
  E --> I[按应用分布 · 最久 · 紧急 · 预览 5 条]
```

## 三条约定

1. **只给能处理的人看。** 每类队列挂一个「处理」权限点。可见应用由会话展开出的生效权限集
   （`AdminService.EffectivePermissions`，与真实判定同一段代码）算出：超管与「任意应用」生效的看全部应用，
   其余只看权限集里列出该权限点的应用；平台作用域的权限点看全局集合。工单与反馈沿用 `TicketService.ResolveScope`
   （含处理组归属），与服务台的计数一致。
2. **计数与目标页一致。** 条件与目标页的筛选同一口径，能共用的直接用仓储层导出的同一段条件
   （已付款待履约用 `UnfulfilledOrderWhere`，与订单台 `status=unfulfilled` 同一个 SQL 片段）。
3. **一类失败只标记这一类。** 每类取数有 3 秒时限，出错的那类返回 `failed: true`，其余照常；界面上那一行显示「—」。

同一管理员同时打开几个页签时的重复请求经 singleflight 合并成一次取数；不做过期缓存，处理完回到概览就是新数字。

## 队列目录

| 分组 | key | 队列 | 计数口径 | 紧急 | 处理权限 |
|---|---|---|---|---|---|
| 服务台 | `ticket_open` | 工单待受理 | `kind=ticket` 且 `status=open`，工单可见范围 | 待受理里时效已超时的（与收件箱「已超时」同一条件；应用汇总的 overdue 含处理中的单，不能拿来配待受理的条数） | 工单可见范围 |
| | `feedback_open` | 意见反馈待受理 | `kind=feedback` 且 `status=open`，不含新功能提议 | 同上 | 同上 |
| | `number_application` | 短号申请 | `pending` 且未过期 | — | `app:number:grant` |
| 交易 | `order_unfulfilled` | 已付款待履约 | 订单台「待履约」同一条件 | 付款超过 30 分钟（后台每 2 分钟自动补发，超过说明没补上） | `payment:write` |
| | `order_review` | 金额待人工处理 | `review_reason` 非空、未付款、近 30 天标记 | — | `payment:write` |
| | `refund_abnormal` | 退款异常 | 失败且之后没有再发起过；或处理中超过 24 小时 | 失败 | `payment:write` |
| | `store_redemption` | 积分商城待发放 | 兑换 `pending` | — | `app:points_store:fulfill` |
| | `store_gift` | 积分赠送待审核 | 赠送 `reviewing` | — | `app:points_store:gift_review` |
| 发放 | `lottery_fulfill` | 抽奖待发奖 | 抽奖记录 `pending` | — | `app:lottery:fulfill` |
| | `item_grant` | 物品发放待处理 | 发放记录 `pending` / `failed` | 失败 | `app:item_grant:fulfill` |
| | `promo_review` | 推广提交待审核 | 提交 `pending` | — | `app:promo:review` |
| | `level_reward` | 等级奖励发放失败 | 等级奖励 `failed` | 全部 | `app:level:reward` |
| 用户与安全 | `ban_appeal` | 封禁申诉 | `pending` / `reviewing`；facet `suggested` 为模型已给结论的条数 | — | `app:user:appeal:review` |
| | `account_deletion` | 账号注销待审核 | 申请 `reviewing` | — | `app:user:deletion:review` |
| | `risk_case` | 风控复核单 | 风控服务 `/v1/cases/stats` 的待复核数 | 风险分 ≥ 60 | 超管（风控写操作经代理只放行超管） |
| | `crash_issue` | 未处理崩溃 | 未标记处理的报告按「应用、类型、标题」合并成问题数；facet `reports` 为报告份数 | 24 小时内第一次出现 | `app:crash:resolve` |
| 平台 | `governance_appeal` | 治理申诉 | `pending` / `reviewing`（`need_info` 在等申诉方补材料，不算） | — | `platform:appeal:review` |
| | `governance_notice_review` | 整改材料待审核 | 整改通知 `submitted` | — | `platform:app:govern` |
| | `governance_notice_todo` | 整改通知待提交 | 发给本应用的 `open` / `overdue` 通知 | 截止不足 3 天或已逾期 | `app:governance:appeal` |
| | `role_application` | 角色申请 | `pending` | — | `role_application:review` |
| | `site_audit` | 站点审核 | `audit_status = pending` | — | `site:audit` |
| | `org_invitation` | 部门邀请 | 发给本人、`pending`、未过期 | — | 本人 |
| | `org_approval` | 组织审批 | 当前步骤审批人是本人的 `pending` 实例 | — | `system:org_flow:handle` |

另带两条安全提醒（仅超管、只在不限应用时）：近 24 小时防火墙拦截次数（大于 0 时），近 24 小时登录失败次数（超过 10 次时）。
它们是量，不是一条条待办，不计入待处理总数。

不接入的：激励广告与邀请的 `pending` 在等系统自动完成；用户主档的申诉与注销在控制台没有处理界面。

## 预览的 ID

预览行的 `id` 是该业务自己的主键，前端据此拼深链：订单为订单号（订单台按订单号搜索）、退款为退款单号、
崩溃问题为最近一份报告的 ID、组织审批为实例 UUID，其余为数字 ID。

## 新增一类队列

1. 在 `attentionSpecs()` 加一项：key、分组、处理权限点（与 `internal/authz/tree.go` 里处理动作的权限点一致）、作用域、`AttentionSource`。
   条件里有顶层 `OR` 也没关系：通用代码会把条件整体加括号再追加应用范围。
2. 计数条件与目标页的筛选写成同一口径；目标页的筛选是仓储层常量时导出来共用。
3. 看执行计划：大表上的待处理条件要有部分索引（`000197` 崩溃、`000198` 待履约订单）。部分索引用 `CONCURRENTLY` 建，一个迁移文件只放一句。
4. `dashboard_attention_integration_test.go` 会对每一项在「全部应用」与「指定应用」两种范围下各跑一遍计数与预览。
5. 控制台在 `components/overview/attention/attention-catalog.ts` 补名称、紧急标签与跳转（图标按分组取，不用单独配）。
