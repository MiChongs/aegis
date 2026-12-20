# Aegis 应用接入协议（App Protocol v1）

面向**接入方**的完整规格。控制台侧的配置说明见「应用 → 接入」页；
可直接运行的多语言示例在公开门户 `/developers`。

## 设计约束

接入方只需要认识一个命名空间：

```
/api/v1/apps/{appKey}/...
```

`appKey` 是公开标识符，可以安全地放进客户端；它不是密钥，也不参与任何密钥派生。

三档安全等级 **standard / signed / sealed** 共用同一批路径、同一份请求体与
同一份响应体。等级只决定请求**怎么包装**，因此客户端升档时只替换一层
transport 适配器，业务代码一行不动。

| 等级 | 客户端要做的事 | 适用场景 |
|---|---|---|
| `standard`（默认） | HTTPS + JSON。无密钥、无握手、无密码学库 | 绝大多数 App / Web / 小程序 |
| `signed` | 额外算一个 HMAC-SHA256 请求签名 | 有自己服务端，要防篡改与重放 |
| `sealed` | 在 signed 之上再叠端到端加密载荷 | 强合规 / 抗中间人解包 |

等级是**累加**的：`sealed = signed + 载荷加密`。

> **为什么 sealed 仍要签名**：AEAD 只证明"这段密文没被改过"。服务端公钥是公开的，
> 任何人都能生成临时密钥对造出一段合法密文。签名才证明"调用方确实持有 appSecret"。
> 两者相加才同时得到机密性与调用方身份。

## 官方 SDK

不想自己实现 transport 的话，直接用官方 Kotlin / Java SDK
（[sdk/kotlin](../sdk/kotlin)，Android 与 JVM 服务端共用一份产物）：

```kotlin
val client = AegisClient.builder("https://api.example.com", "demo_app").build()
val session = client.auth.loginWithPassword("alice", "secret")
val profile = client.me.profile()
```

它已经处理了本文档里最容易出错的三件事：**时钟校准**（从 `/config` 的 `serverTime`
学偏移量）、**传输密钥轮换**（`40074` 自动重拉 config 重试一次）、**令牌刷新**。
其余语言按本文档手写即可，规格逐字节写明。

## 接口清单

全部位于 `/api/v1/apps/{appKey}` 之下。**完整清单以 `/config` 的 `operations`
字段为准**（机器可读，带方法、是否需要 Bearer、是否是上传），下面按能力分组列出：

### 认证生命周期

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/config` | 应用能力与当前等级规格；**任何等级下都免包装可读** |
| `POST` | `/captcha` | 按策略签发图形验证码 |
| `POST` | `/auth/sms/code` | 申请短信验证码（`purpose`: `login` \| `register`） |
| `POST` | `/auth/register` | 注册（`method`: `password` \| `sms`） |
| `POST` | `/auth/login` | 登录（`method`: `password` \| `sms`） |
| `POST` | `/auth/refresh` | 刷新访问令牌 |
| `POST` | `/auth/logout` | 注销当前会话（Bearer） |
| `POST` | `/auth/2fa/verify` | 完成二次认证挑战 |
| `POST` | `/auth/oauth/url` | 取第三方登录授权地址 |
| `GET` | `/auth/oauth/callback` | 第三方授权回跳落点；**免包装** |
| `POST` | `/auth/oauth/exchange` | 原生 SDK 用第三方 `accessToken` 换会话（服务端核实身份） |
| `POST` | `/auth/oauth/link/register` | 第三方账号未关联时凭 `oauthLink` 凭证快速注册 |
| `POST` | `/auth/oauth/link/bind` | 登录已有账号后凭 `oauthLink` 凭证绑定（Bearer） |
| `POST` | `/auth/oauth/bind/url` | 取第三方账号绑定授权地址（Bearer） |
| `POST` | `/auth/oauth/bind/token` | 用原生 SDK 拿到的 `accessToken` 绑定（Bearer） |
| `GET` `DELETE` | `/auth/oauth/bindings[/{provider}]` | 查询 / 解绑第三方账号（Bearer；开了两步验证时解绑带 `code` 或 `recoveryCode`） |
| `POST` | `/auth/email/code`、`/auth/email/verify` | 邮箱验证码。位数、有效期、重发冷却（42961）、按邮箱 / IP 的频次上限（42962 / 42963）、错误次数（42964）由应用的邮件策略决定；`expireMinutes` 只能比策略里的短 |
| `POST` | `/auth/password/recovery/start`、`/status`、`/send`、`/verify`、`/complete` | 找回密码（见 1.10） |
| `POST` | `/me/password/recovery` | 已登录时找回密码，后续步骤同上（Bearer，见 1.10） |
| `POST` | `/auth/password/forgot`、`/auth/password/reset/verify` | 旧的邮件链接式重置：只寄信，响应不含令牌；`resetUrl` 必须落在邮件策略登记的前缀内（否则 42291），不存在的账号同样返回成功但不发信。新接入请用上一行 |
| `POST` | `/auth/password/verify`、`/auth/password/change` | 校验 / 修改密码（Bearer） |
| `POST` | `/auth/passkey/options`、`/auth/passkey/login` | Passkey 登录 |
| `POST` | `/auth/qr/create`、`/auth/qr/poll` | 网页扫码登录：网页申请票据、轮询并领取会话（见 1.8） |
| `POST` | `/auth/qr/scan`、`/auth/qr/confirm`、`/auth/qr/cancel` | 网页扫码登录：移动端扫码、确认、拒绝（Bearer） |

### 当前用户（均需 Bearer）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/me` | 当前登录用户资料 |
| `GET` `PUT` | `/me/profile` | 个人资料读写 |
| `POST` | `/me/profile/changes/confirm` | 确认敏感资料变更 |
| `POST` `DELETE` | `/me/avatar` | 上传 / 移除头像（上传为 `multipart/form-data`，可带 `crop_*` 裁剪框） |
| `GET` `POST` | `/me/avatar/history`、`/me/avatar/restore` | 头像历史与恢复上一张 |
| `GET` `PUT` | `/me/settings` | 用户设置 |
| `GET` | `/me/security` | 账户安全概览 |
| `POST` | `/me/2fa/totp/{enroll,enable,disable,reset}` | TOTP 绑定 / 启用 / 关闭 / 重新绑定（见 [security-factors.md](security-factors.md)） |
| `GET` `POST` | `/me/2fa/recovery-codes[/regenerate]` | 恢复码 |
| `GET` `POST` `DELETE` | `/me/passkeys[/options\|/{credentialId}]` | Passkey 管理（开了两步验证时删除带 `code` 或 `recoveryCode`） |
| `GET` `DELETE` `POST` | `/me/sessions[/{tokenHash}\|/revoke-all]` | 会话管理 |
| `GET` | `/me/audits/login`、`/me/audits/sessions` | 我的登录 / 会话记录 |

### 运营能力（均需 Bearer）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` `POST` | `/signin/status`、`/signin`、`/signin/history` | 签到 |
| `GET` | `/points/*` | 积分 / 经验 / 等级与流水 |
| `GET` | `/leaderboard/*` | 排行榜 |
| `GET` `POST` `DELETE` | `/notifications/*` | 站内信 |
| `GET` `POST` `DELETE` | `/wallet/*`、`/vip/*`、`/pay/methods`、`/pay/orders*` | 钱包 / 会员 / 支付（含试用、付款方式与删除订单，见下节） |
| `POST` | `/storage/upload`（`multipart`）、`/storage/object-link` | 存储 |
| `GET` `POST` | `/feedback/*` | 意见反馈（工单只对管理员开放，网关没有 `/tickets`） |

### 意见反馈的状态

应用用户的诉求只有意见反馈一个入口；工单（`kind=ticket`）是管理员之间的内部系统，只在 `/api/admin/tickets` 下。
反馈与工单共用一套状态，一律三个字，共七种：

| status | 中文 | 说明 |
|---|---|---|
| `open` | 待受理 | 刚提交，还没人处理 |
| `processing` | 处理中 | 客服已接手；反馈人在「等待中」或「已解决」时回复，自动回到这里 |
| `pending` | 等待中 | 在等进一步信息（反馈人补充或第三方答复），等谁写在客服回复里；客服回复后反馈人 3 天没有回复，系统自动关闭并发站内信 |
| `resolved` | 已解决 | 处理完成，到期自动关闭；可评价，仍可回复 |
| `rejected` | 不采纳 | 有结论但不采纳，原因见客服回复与站内信；可评价，不能再回复 |
| `closed` | 已关闭 | 结束；可评价，不能再回复 |
| `cancelled` | 已撤销 | 反馈人自己撤回 |

**等待中自动关闭。** 意见反馈处于等待中、最后一条对外消息是客服的回复、从计时起点起 3 天（`service.PendingAutoCloseAfter`）没有回复的，worker 每 10 分钟关闭一批（租约 `ticket.pending`）：状态改为已关闭并锁定，时间线记一条系统事件「等待回复超过 3 天，系统自动关闭」，按关闭事件通知反馈人。计时起点 `tickets.pending_since` 由触发器 `trg_tickets_pending_track`（迁移 000204）维护：进入等待中、或等待中时客服又发了一条对外回复，从那一刻重新算；内部备注不算；离开等待中清空（反馈人回复会让它回到处理中）。公开提议与内部工单（`kind=ticket`）不自动关闭。上线时已在等待中的反馈按「最后一次改成等待中」与「最后一条客服回复」中较晚的时刻补上起点。

列表与详情都带 `statusText`（上表的中文名）。客户端遇到不认识的 `status` 时直接显示它，不要显示成空白或「未知」。

### 会员与试用（`/vip/*`）

判断「用户是不是会员」只有一个接口：`GET /vip/status`。它回答的不只是是/否：

```jsonc
{
  "isVip": true,
  "isTrial": true,                 // 当前这段会员期是试用给的
  "source": "trial",               // none / trial / wallet / payment_order / admin_grant / unknown
  "planName": "7 天试用",
  "expireAt": "2026-03-08T12:00:00Z",
  "remainingSeconds": 518400,
  "remainingDays": 6,
  "trial": {                       // 领取过才有；过期后仍保留，用于把"免费试用"换成"续费"
    "active": true, "claimedAt": "...", "endsAt": "...", "durationDays": 7,
    "planId": 7, "planName": "7 天试用", "remainingSeconds": 518400
  },
  "trialOffer": {                  // 现在能不能领
    "available": false,
    "reason": "already_claimed",   // eligible / not_configured / already_claimed /
                                   // member_active / device_claimed / device_required
    "message": "试用资格已使用",
    "planId": 7, "planName": "7 天试用", "durationDays": 7
  }
}
```

**入口显隐读 `trialOffer.available`，文案分支读 `reason`**（不要匹配 `message`，
那是会随文案调整变化的中文）。领取：

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/vip/trial` | 领取试用，无请求体。资格由服务端判定，领哪个套餐也由服务端决定 |

- **一人一次**，没有幂等键 —— 唯一约束就是幂等键。仍在试用期内重复调用会原样返回
  上次结果（`replayed: true`），不会重复发放，也不会报错。
- 资格不足时返回业务码：`40373` 已领过 / `40374` 当前已是会员 /
  `40375` 该设备已领过 / `40040` 需要设备标识 / `40484` 应用未开放试用。
- **试用套餐不出现在 `/vip/plans` 里**：那是"能买什么"的列表，而试用不能买。
  它的套餐名、天数、描述都在 `trialOffer` 里。硬编码 planId 去买试用会被拒（`40376`）——
  它是 0 元的，走购买链路等于绕开全部资格判定。
- 试用期内购买正式套餐是**顺延**：剩余试用天数叠加到付费时长上。

官方 Kotlin SDK：`api.vipStatus()` / `api.claimVipTrial()`。

#### 永久会员

永久会员与限时会员是**并列的两条线**，不是一个很远的到期时间：

```jsonc
{
  "isVip": true,
  "isLifetime": true,               // 永久会员
  "lifetimeSince": "2026-03-01T08:00:00Z",
  "isTrial": false,
  "source": "wallet",               // 取最近一笔永久开通的渠道
  "planName": "永久会员",
  // expireAt 不出现，remainingSeconds / remainingDays 为 0 —— 永久会员没有到期时间
  "remainingSeconds": 0,
  "remainingDays": 0,
  "timedExpireAt": "2026-04-01T00:00:00Z", // 另买的限时会员仍在期内时才有
  "features": ["ai.chat", "export"]
}
```

- **先判 `isLifetime`，再看 `expireAt`。** 老客户端读到空的 `expireAt` 会显示「长期有效」，
  不会把永久会员当成到期。`/me` 同理：永久会员 `vipLifetime: true`、`isVip: true`，没有 `vipExpireAt`。
- 永久会员另买一段**限时**套餐照常顺延、照常到期，那段的功能只到 `timedExpireAt`；
  功能取两条线上仍生效各段的并集。
- `/vip/plans` 里的套餐带 `lifetime`（永久套餐，`durationDays` 为 0）。
  永久会员已经包含的套餐（同一个永久套餐、功能不超出永久会员的套餐）标 `included: true`，
  不要给它购买按钮 —— `/vip/purchase` 与会员直购下单都会以 `40378` 拒绝。
  含新功能的套餐（永久基础版 → 永久高级版、或一段限时高级版）照常可买。
- 永久会员不能领试用（`trialOffer.reason = member_active`）。
- 退款：永久套餐的订单全额退款会作废那笔永久开通；没有其它永久开通时，永久身份随之取消。
- 老系统迁移进来的永久会员（`vip_time = 999999999`）在部署时自动转成永久会员，来源为 `unknown`。

`/vip/status` 里还有一项 `features`：当前生效的**功能标识**（见下节）。
两档会员（基础版能导出、高级版还能用 AI）时按它决定界面上哪些入口可用，
不要拿 `planName` 做字符串比较 —— 那是运营随时会改的展示文案。

### 付款方式（`/pay/methods`）

应用在后台可以配置多条支付渠道，易支付这类聚合渠道一条配置下还能放行多种付款应用
（支付宝、微信、QQ 钱包）。**让用户选**之前先拉一次列表：

```jsonc
// GET /pay/methods?purpose=vip_purchase
{
  "items": [
    {
      "key": "epay:default:alipay",   // method:configName:type，用来记住用户上次的选择
      "method": "epay",               // ↓ 这三项原样带回下单请求
      "configName": "default",
      "type": "alipay",
      "label": "支付宝",
      "description": "跳转支付宝收银台",
      "channel": "易支付",             // 同一种付款应用出现在两条渠道下时靠它区分
      "isDefault": false,
      "currency": "CNY",
      "minAmount": "0.01",            // 单笔限额，缺省表示不限
      "maxAmount": "50000.00"
      // "payerMinAmount": "5.00"     // 付款页最低支付金额（爱发电自选金额），见下文
    },
    { "key": "epay:default:wxpay", "type": "wxpay", "label": "微信支付", "isDefault": true, ... }
  ],
  "defaultKey": "epay:default:wxpay"
}
```

下单时把选中项的三个字段带上：

```jsonc
// POST /pay/orders
{ "subject": "年度会员", "amount": "98.00", "metadata": { ... },
  "payment_method": "epay", "config_name": "default", "type": "alipay" }
```

- **列表只含可用的项**：停用的配置、凭据不完整的配置不列；`purpose=wallet_recharge` 时不列余额支付
  （充值不能用余额付，`40092`）。
- 易支付、码支付、V免签按后台「启用的支付类型」逐项展开，顺序即后台填写的顺序；其余渠道
  （Stripe、PayPal 等）的托管收银台自己让用户选，只列一项，`type` 为空，下单时不带。
- **`type` 必须是同一条配置放行的类型**，否则返回 `40116`。后台关掉某个类型后，客户端记住的
  旧选择会失效，此时重新拉一次列表。
- 三项都不传就按应用默认配置下单，`type` 取默认类型（这条配置放行 `wxpay` 时沿用它，
  否则取第一项）。订单的 `provider_type` 记的是**实际使用**的类型。
- `minAmount` / `maxAmount` 是该渠道的单笔限额，超出时下单返回限额错误；客户端可以据此
  提前把不满足金额的项置灰。
- `payerMinAmount` 是付款页上平台的最低支付金额（目前只有爱发电自选金额，`"5.00"`；缺省表示没有）。
  订单金额低于它时照常下单，付款人在爱发电至少付这么多，订单按订单金额发货，多付部分结单后转入余额
  （`docs/payment-review.md`）。客户端可以在这一项下面提示「最低支付 ¥5.00，多付 ¥4.00 转入余额」。

官方 Kotlin SDK：`commerce.paymentMethods(purpose)`，下单 `commerce.createOrder(..., type, configName, paymentMethod = ...)`。

**付款后要自动发东西（会员、余额、积分），订单必须写明用途**，否则就是普通商品单：钱收了，什么都不发。
推荐 `{"purpose": "vip_purchase", "plan_id": 19}`、`{"purpose": "wallet_recharge", "package_id": 3}` 或
`{"purpose": "wallet_recharge", "amount": "10"}`，金额与标题由服务端按套餐 / 档位定；SDK 用 `createVipOrder` /
`createRechargeOrder`。`type: "vip"`、`metadata.planId` 这类写法也认，详见 [payment-fulfillment.md](payment-fulfillment.md)。

### 删除订单

`DELETE /pay/orders/{orderNo}`：用户把自己没付成的订单从「我的订单」里删掉（Kotlin SDK `commerce.deleteOrder(orderNo)`）。

- 只能删**已过期**、**支付失败**的订单，以及过了有效期还没被置为过期的待支付订单；待支付（未到期）与已支付的回 `40244`，
  查不到（别人的、已删过的）回 `40472`。
- 删除只在订单上记 `user_hidden_at`，订单与账务都不动，管理端订单列表、报表、对账照常可见。之后 `/pay/orders` 与
  `/pay/orders/{orderNo}` 都不再返回它。
- 删过的订单迟到付款（上游补推送、查单核实）变成已支付时，用户侧重新显示：查询条件是 `user_hidden_at IS NULL OR status = 'paid'`。

### 服务端校验会员（接入方后端调用）

上面那些接口的凭据都是**用户令牌**。接入方自己的服务器没有用户令牌，
也不该配管理员账号，于是只能相信客户端捎上来的那句「我是会员」——
而这句话客户端说了不算。服务端校验就是补这条路：

```http
POST /api/apps/{appKey}/vip/verify
X-Aegis-Function-Key: afk_xxxxxxxx          # 应用服务端密钥，控制台签发
Content-Type: application/json

{ "accessToken": "eyJhbGciOi...", "feature": "export" }
```

两样凭据各证明一件事，缺一不可：

| 凭据 | 证明 |
|---|---|
| `X-Aegis-Function-Key` | **谁在问** —— 只有你的后端持有 |
| `accessToken` | **问的是谁** —— 平台签发、平台验证 |

`accessToken` 就是用户登录后拿到的那个令牌，客户端调你的接口时带上来，你原样转发。
`feature` 留空即通用档（只问是不是会员）。

> **不接受 `userId` / `account`，这是刻意的。** 你的后端几乎一定会把
> 「当前请求是谁」交给它自己的客户端来说。一旦这个接口收 userId，那条链路就是
> 「客户端自报 42 → 你转发 42 → 我们回答 42 是会员 → 你放行**发起请求的那个人**」，
> 攻击者只要知道任意一个会员的 userId 就能白嫖 —— 而服务端密钥拦不住这件事，
> 因为犯错的正是持有密钥的那一方。
>
> 需要按 userId 批量查（对账、到期提醒、客服工单）走管理端
> `GET /api/admin/apps/{appKey}/vip/entitlement?userId=`，那条路有管理员鉴权与审计。

```jsonc
{
  "granted": true,                 // 放行只看这一个字段
  "matched": true,
  "userId": 42, "account": "zhangsan",
  "membership": {
    "isVip": true, "isLifetime": false, "isTrial": false, "source": "wallet",
    "planName": "高级版", "expireAt": "2026-04-01T00:00:00Z",
    "remainingSeconds": 2592000, "remainingDays": 30,
    "features": ["ai.chat", "export"]
  },
  "feature": { "tag": "export", "name": "批量导出", "granted": true },
  "checkedAt": "2026-03-02T03:00:00Z"
}
```

- **密钥只放服务器**。`afk_…` 打进 APK 或前端包等于把它公开。要求与 `appSecret` 同档。
  它与远程函数调用共用同一把钥匙 —— 再造一套"会员校验专用密钥"只会让你在服务器上
  配两份凭据，而它们的信任级别完全一样。
- **令牌无效 / 过期返回 401（40100）**，令牌不属于该应用返回 403（40372）。
  这两种都不要当成"不是会员"处理：前者该让客户端刷新令牌，后者是接入配置错了。
- **缓存结论按 `checkedAt` 算 TTL**，别用本地时间 —— 两端时钟差会直接变成
  权益的提前失效或延后失效。

#### 功能标识（feature tag）

`feature` 传的不是套餐名，而是**功能标识**：先在控制台的会员功能目录里登记
（`export` / `ai.chat` 这类短标识），再勾进套餐。这样套餐改名、拆分、合并
都不影响判定，接入方代码里那句 `feature == "export"` 永远成立。

传一个没登记的标识会得到 `40486` 而不是静默的 `false` ——
拼错一个字母和「他没有这项权益」是完全不同的两件事，
而后者在自由字符串方案里永远查不出来。

用户当前的功能权益是**仍生效的每一段开通的并集**：先买基础版再买高级版时
两段都没结束，两边的功能都生效；用完的那一段自动出局（先高级版后基础版的「降级」就是这样生效的）。
每一段的功能按套餐**当前**的配置算：运营给套餐加一项功能，老会员立刻能用；
拿掉一项，老会员立刻失去。套餐被删除时，功能定格为删除前的配置。
停用或删除一个功能标识对所有人同时生效；退款冲正的那笔开通不再贡献任何功能。

因此**别把功能列表长期缓存在客户端**：它会随运营改套餐而变。
缓存服务端校验的结论同样按上一节的 `checkedAt` 算 TTL。

官方 Kotlin SDK：`AegisServerClient.verifyMembership(userId = 42, feature = "export")`，
详见 [sdk/kotlin/README.md](../sdk/kotlin/README.md#服务端校验会员aegisserverclient)。

### 机器人查询永久会员

群机器人、客服机器人手里没有用户令牌，只有用户报给它的号码或邮箱。这条接口按号码、对外 ID 或邮箱
回答「当前是不是本应用的永久会员」，并给出这个用户累计被查询的次数。凭据同样是应用服务端密钥：

```http
POST /api/apps/{appKey}/vip/lifetime
X-Aegis-Function-Key: afk_xxxxxxxx
Content-Type: application/json

{ "user": "123456789" }
```

`user` 可以填三种标识：

| 写法 | 按什么查 |
|---|---|
| 含 `@` 的地址，如 `alice@example.com` | 资料里的邮箱，不区分大小写；须是纯地址，不带显示名 |
| 16 位数字 | 对外 ID（`/me` 的 `id`） |
| 其余数字 | 用户号码（资料页展示的 5–12 位号码） |

号码与对外 ID 写成字符串或数字都可以。成功时响应体只有两个字段，不套 `code / message / data`：

```json
{ "status": true, "queryCount": 3 }
```

- `status`：当前是否为本应用的永久会员。
- `queryCount`：这个用户通过本接口累计被查询的次数，含本次。号码、对外 ID、邮箱查到同一个人时共用一个计数；
  计数存在 `vip_lifetime_lookups` 表，删号时一并删除。
- 查无此人返回 `{"status": false, "queryCount": 0}`，也不计数。
- 一个邮箱挂在多个账号上时，其中有永久会员就返回 `true`，计数记在被选中的账号上：优先永久会员，其次最早注册的账号。
- 缺少密钥、密钥无效、应用不存在、`user` 不是号码、对外 ID 或邮箱时按统一错误格式返回（40100、40404、40000 等），
  机器人据此区分「配置有误」与「查询结论」。
- 号码和邮箱由用户自己报出。机器人要据此发放群身份或其他权益时，先自行确认对方确实持有这个号码或邮箱。

### 免登录内容

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/banners`、`/notices` | 轮播图与公告 |
| `POST` | `/banners/{bannerId}/click` | 轮播图点击上报 |
| `GET` | `/version/check` | 版本检查（旧形状，新接入请用 `/releases/check`） |
| `GET` | `/releases/check`、`/releases/latest`、`/releases` | 发布中心：检测更新、最新版本、版本历史，详见 [releases.md](releases.md) |
| `POST` | `/releases/events` | 更新漏斗上报 |
| `POST` | `/client-control/check` | 版本管控：加密上报包名、版本与签名，取回签名裁决，详见 [client-control.md](client-control.md) |
| `GET` | `/client-control/watch` | 版本管控变更的长轮询（免登录） |

`/notices` 只返回**已发布且处于投放窗口内**的公告（置顶优先，再按发布时间倒序），
正文是净化过的 HTML，`summary` 是服务端提取的纯文本摘要。结果有 2 分钟缓存，
管理端保存后立即失效。已发布公告发生变化（发布、修改、撤回、删除）时，
该应用下所有在线的实时连接会收到一条 `notice.changed` 事件
（`data.action` 为 `published` / `updated` / `withdrawn` / `deleted`），
客户端收到后重拉 `/notices` 即可，事件本身不携带正文。

> 曝光由服务端在下发 `/banners` 时自己累加，**点击只有客户端知道**：
> 用户点开一条 Banner 时要显式调一次上报口。不调的表现是控制台上点击率恒为 0，
> 而那个数字是运营调整投放的唯一依据。

> 这一整套接口在网关命名空间下**共用同一套包装**。旧的 `/api/user/*`、
> `/api/points/*` 等命名空间仍然可用，但它们走的是另一套加密机制
> （`X-Aegis-Encrypted`），接入新客户端时不要混用两者。

管理端接口（管理员 Token + App 作用域授权）：

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/admin/apps/{appKey}/auth-protocol` | 读取接入配置 |
| `PUT` | `/api/admin/apps/{appKey}/auth-protocol` | 更新接入配置（含安全等级） |
| `POST` | `/api/admin/apps/{appKey}/auth-protocol/secret/rotate` | 轮换应用密钥，明文仅返回一次 |
| `POST` | `/api/admin/apps/{appKey}/auth-protocol/selftest` | 按当前等级实跑一遍接入链路 |
| `GET` | `/api/admin/apps/{appKey}/auth-protocol/transport/keys` | 列出传输公钥元数据 |
| `POST` | `/api/admin/apps/{appKey}/auth-protocol/transport/rotate` | 轮换传输密钥 |
| `DELETE` | `/api/admin/apps/{appKey}/auth-protocol/transport/keys/{keyId}` | 安全撤销传输密钥 |

## 1. 读取 /config

```http
GET /api/v1/apps/demo_app/config
```

响应可缓存 60 秒。关键字段：

- `auth.identifiers` —— 允许当账号用的标识类型；
- `auth.loginMethods` / `registerMethods` —— 启用的认证方式；
- `auth.registrationSchema` —— 客户端应动态渲染并提交的注册字段；
- `auth.captcha` —— **逐入口**给出是否必须先取图形验证码
  （`login` / `register` / `sms`，见下）；
- `auth.oauthProviders` —— 可用的第三方登录渠道；
- `security.level` —— 当前安全等级；
- `security.signature` —— 仅 signed / sealed 下发，含待签名字符串模板；
- `security.transport` —— 仅 sealed 下发，含 X25519 公钥与算法规格；
- `serverTime` —— 服务端时间（`unix` + `iso`），**客户端据此校准时钟**；
- `limits` —— 请求体上限、上传上限、允许的时钟偏差、nonce 长度区间；
- `endpoints` —— **完整相对路径清单**，客户端不需要自己拼 appKey；
- `operations` —— 带方法与鉴权要求的完整接口目录（机器可读）；
- `errors` —— 错误码目录，每项含 `recovery`（能不能自动重试、重试前要做什么）。

### `auth.captcha` —— 结论，不是配置

```json
"captcha": { "login": true, "register": false, "sms": true, "recovery": true }
```

「要不要图形验证码」在服务端由**三处独立开关**共同决定，分属三个管理入口：

| 开关 | 归属 | 作用 |
|---|---|---|
| 接入策略的 `requireCaptcha` | 应用（控制台「接入协议」） | 强制要求，无视场景 |
| 验证码配置的 `requireForLogin` / `requireForRegister` | 应用（控制台「验证码」） | 分场景要求 |
| 平台验证码配置的短信 `requireCaptcha` | 平台（超管） | 发短信前的前置验证码（防轰炸） |

三者是**或**的关系。接入方不需要理解它们，也**不要**把这套判断复制到客户端 ——
复制就意味着管理员改了配置而客户端不跟着改。`auth.captcha` 给的是
「调这个接口要不要先取验证码」的直接答案，照做即可。

服务端的闸门与这里下发的结论出自同一个函数（`service.ResolveCaptchaRequirement`），
因此不存在「config 说不用、服务端却拒」的情况。

`recovery` 对应 `/auth/password/recovery/start`，取验证码时 `purpose` 传 `reset_password`。
它没有单独的场景开关：应用启用了任一图形验证码类型（或策略强制）就要求。

**`login` 与 `sms` 可能同时为 true**：那时短信登录需要两个验证码 ——
一个用于 `/auth/sms/code`，一个用于 `/auth/login`。验证码是一次性消费，
不能共用同一个 `captchaId`。

### 一定要用 serverTime 校准时钟

signed / sealed 档最常见的线上故障是**设备时钟偏差超过 5 分钟**后一路 `40071`，
而客户端自己不知道慢了多少 —— 用户只看到「登录失败」。

`/config` 免包装可读，是唯一能在「还没签成功」时拿到服务端时间的地方：

```text
offset = config.serverTime.unix - 本地 Unix 秒
之后所有请求的 X-Aegis-Timestamp = 本地 Unix 秒 + offset
```

官方 SDK 已内置（`AegisClock`）。手写客户端请务必做这一步，
移动端尤其容易遇到用户手动改过时间。

除下面两条**免包装路径**外，所有接口都必须按 `security.level` 包装：

| 路径 | 为什么免包装 |
|---|---|
| `/config` | 客户端得先知道自己该用哪一档，否则陷入「要读配置得先按配置包装」的死锁 |
| `/auth/oauth/callback` | 由第三方平台重定向浏览器发起，客户端没有任何机会给它签名或加密 |

两者都不接受请求体；回跳的越权与 CSRF 由 OAuth `state` 校验兜住。

## 1.5 认证方式

`auth.loginMethods` 与 `auth.registerMethods` 的可选集合刻意不同：

| 方式 | 登录 | 注册 | 说明 |
|---|:--:|:--:|---|
| `password` | ✅ | ✅ | `account` + `password` |
| `sms` | ✅ | ✅ | `phone` + `code` |
| `oauth` | ✅ | — | 走 `/auth/oauth/*` 三个接口 |

**第三方没有应用级注册开关**：某个渠道能否自动建号，由该渠道自己的
`allowRegister`（控制台「第三方登录」页）决定。若在这里再开一个 `oauth` 注册开关，
同一件事就有两处配置，接入方无从判断哪个生效。

启用 `sms` 时 `identifiers` 必须包含 `phone`，否则保存策略会被拒（`40086`）——
短信认证以手机号为身份，标识符里没有它客户端就拿不到可用的登录入口。

## 1.6 短信登录与注册

```http
POST /api/v1/apps/{appKey}/auth/sms/code
{ "purpose": "login", "phone": "13800138000" }
```

`purpose` 决定这串码只能用于登录还是注册，与后续 `/auth/login`、`/auth/register`
的校验用途一一对应 —— 拿注册码去登录会被拒，防止用途混用绕过策略。
应用开启了图形验证码时，还需一并带上 `captchaId` / `captchaAnswer`（防短信轰炸）。

```http
POST /api/v1/apps/{appKey}/auth/login
{ "method": "sms", "phone": "13800138000", "code": "123456" }
```

响应结构与密码登录完全一致。手机号尚未注册时：

- 应用启用了短信注册 → 自动建号并直接返回会话；
- 未启用 → `40394「该手机号尚未注册」`。

短信建号以手机号为账号且**不设密码**，这类账号只能靠短信登录，
想用密码登录需要走「设置密码」流程。

显式注册（需要额外收集昵称或自定义字段时）走 `/auth/register`，`method` 同样为 `sms`；
此时 `registrationSchema` 里的 `account` / `password` 两项自动跳过必填判定，
其余自定义字段规则与密码注册完全一致。

短信依赖控制台「验证码」页配置好的短信服务商；未配置时 `/auth/sms/code` 直接报错。

## 1.7 第三方登录

两条路径，按客户端形态选：

**Web / 系统浏览器跳转**

1. `POST /auth/oauth/url` 取授权地址 → 跳转；
2. 第三方授权后回跳 `GET /auth/oauth/callback?provider=..&code=..&state=..`，
   直接返回登录结果信封。

> ⚠️ 回跳无法被客户端包装，**即使应用处于 sealed 档它也是明文的**。
> 要求全链路加密的应用请改用下面的原生 SDK 方案。

**原生 SDK**

端上用 QQ 互联 / 微信等官方 SDK 完成授权，把拿到的 `accessToken` 交给
`POST /auth/oauth/exchange` 换取 Aegis 会话。该路径受完整安全等级包装保护。

```json
{ "provider": "qq", "accessToken": "…", "openId": "…", "deferRegistration": true, "deviceId": "…" }
```

- **身份由服务端核实**：服务端拿 `accessToken` 向服务商查回身份，端上自报的昵称、头像、
  `providerUserId` 一概不作数。QQ 通过 `graph.qq.com/oauth2.0/me` 反查 openid（开通了权限时带 unionid），
  并核对 `client_id` 等于渠道配置的 APP ID —— 别的应用签出的令牌一律 `40380`。
  资料（昵称、头像）再用 `get_user_info` 拉取，拉不到不影响登录。
- **Google**：`accessToken` 位置放 Credential Manager（Sign in with Google）给的 **ID Token**。服务端用
  Google 公钥验签，核对 `iss`、`exp` 与 `aud` 等于渠道的 ClientID（控制台「Web 应用」类型的客户端 ID），
  身份取 `sub`，邮箱只在 `email_verified` 时收。传 access token 也行：服务端先问 tokeninfo 它签给了谁，
  受众不是本渠道 ClientID 一律 `40380`。端上要的 `serverClientId` 读 `/config` 里该渠道的 `clientId`
  （只有 Google 渠道下发，Client ID 不是秘密）。
- `openId`：QQ、Google 可不填；微信、微博必填（它们的资料接口按 openid / uid 查）。填了就必须与核实结果一致，否则 `40380`。
- 老字段 `providerUserId` 仍被接受，含义同 `openId`。

**未关联账号时：快速注册或绑定已有账号**

带 `deferRegistration: true` 且这个第三方账号还没关联任何账号时，不建号也不签发令牌，
响应里只有 `authenticationState: "oauth_link_required"` 与 `oauthLink`：

```json
{ "oauthLink": { "ticket": "…", "provider": "qq", "displayName": "QQ", "nickname": "…", "avatar": "…",
  "allowRegister": true, "allowBind": true, "expiresAt": "…" } }
```

- 用户选「快速注册」：`POST /auth/oauth/link/register { ticket }`，以第三方资料建号并登录（返回结构同登录）。
- 用户选「绑定已有账号」：先用已有账号走任意一种正常登录（含二次认证），再带新令牌调
  `POST /auth/oauth/link/bind { ticket }`。
- 凭证一次性、10 分钟有效，过期或用过报 `40495`，重新走一遍第三方授权即可。
- `allowRegister` 已经算上了渠道开关、应用注册开关与平台治理，为 `false` 时不要显示「快速注册」。
- 渠道不开放绑定（`allowBind=false`）时没有可选的，服务端直接按自动注册处理。

不带 `deferRegistration` 的老客户端沿用原行为：首次登录能否自动建号 = 渠道的
`allowLogin` ∧ `allowRegister` ∧ 应用注册开关；不允许时返回 `40393`。

自动建号的账号名是 `渠道_第三方ID`（例如 `qq_<openid>`，被占用时加随机后缀），没有密码；
昵称头像取第三方资料。已有账号用第三方登录时只补空着的昵称与头像，不覆盖用户自己的资料。

**已登录用户绑定 / 解绑**

- 原生 SDK：端上授权后 `POST /auth/oauth/bind/token { provider, accessToken, openId? }`。
- 浏览器跳转：`POST /auth/oauth/bind/url` 取授权地址。
- 同一渠道一个账号只能绑一个第三方账号（`40953`），一个第三方账号只能绑一个账号（`40950`）。
- `GET /auth/oauth/bindings` 列出已绑定的账号，`DELETE /auth/oauth/bindings/{provider}` 解绑；
  没有密码的账号解绑最后一个第三方账号会被拒（`40094`）；账号开启了两步验证时请求体带 `code` 或 `recoveryCode`
  （缺了 `40059`），规则见 [security-factors.md](security-factors.md)。

可用渠道读 `/config` 的 `auth.oauthProviders`；应用没启用 `oauth` 登录方式时
该数组为空。**不要在客户端硬编码渠道列表**，否则管理员改配置就得发版。

## 1.8 网页扫码登录

已在移动端登录的用户扫描网页上的二维码并确认，网页即获得一份**属于它自己的**新会话；
移动端的令牌从不离开移动端。

```text
网页（网站服务端） ── POST /auth/qr/create ──▶ { ticketId, pollToken, expiresAt, interval }
                     把 ticketId 画成二维码（内容由接入方决定，如 voyage://auth/qr?ticket=…）
移动端（Bearer）   ── POST /auth/qr/scan     { ticketId } ─▶ 发起端的设备、IP、位置与有效期
                  ── POST /auth/qr/confirm  { ticketId }      或 /auth/qr/cancel
网页（网站服务端） ── POST /auth/qr/poll    { ticketId, pollToken }
                     ─▶ { status: pending | scanned | confirmed | cancelled | expired, scanner?, session? }
```

- **create / poll 由网站服务端代为调用。** 它们不需要登录，但在 signed / sealed 档下与其他网关接口一样
  必须签名与加密，浏览器拿不到 `appSecret`。`ticketId` 是公开的（印在二维码上），`pollToken` 只留在
  发起端（例如写进 httpOnly cookie），领取会话必须两者同时出示。
- **确认时不签发令牌。** confirm 只记下「谁确认了」；网页下一次 poll 读到 `confirmed` 时才经统一的登录收口
  签发会话，绑定网页的 `deviceId`、IP 与 UA，`session` 与 `/auth/login` 的结果同形，且**只出现一次**。
  移动端会话已通过密码与二次认证，与 Passkey 同理不再叠加二次认证；登录一致性检查与设备数上限照常生效。
- **票据两分钟有效**，建议按 `interval` 秒轮询。票据不存在、已过期或已被领取时 poll 返回 `expired`，
  `pollToken` 不符返回 `40405`。`scanned` 状态附带扫码人的 `scanner.nickname` 与 `scanner.avatar`。
- **扫码幂等，归属唯一。** 同一用户重复扫码返回同一结果；已被他人扫过的票据返回 `40906`；
  确认与拒绝只接受扫码人本人。

## 1.9 设备信息（deviceInfo）

客户端登录时上报设备，Aegis 按控制台「设备字典」把机型翻译成可读名称，并在以下接口里
以 `deviceInfo` 给出字典的完整映射，用于在列表里区分同一用户的多台设备：

| 接口 | 位置 |
|---|---|
| `GET /me/sessions` | 每个会话的 `device`（展示名）与 `deviceInfo` |
| `GET /me/audits/login` | 每条登录记录的 `deviceInfo` |
| `POST /auth/qr/scan` | `requester.deviceInfo`：发起扫码登录的那台设备 |
| 控制台的会话列表与登录记录 | 同上 |

上报方式（任一即可，请求体优先）：

| 字段 | 请求体 | 请求头 | 说明 |
|---|---|---|---|
| 设备唯一码 | `deviceId` | `X-Device-Id` | 开启「登录设备检查」时必填 |
| 旧设备码 | — | `X-Device-Id-Previous` | 可选。客户端换了设备码生成方式时带上本机以前的设备码，见下文 |
| 原始型号 | `device` | `X-Device-Name` | **报原始型号而不是营销名**：Android 用 `Build.MODEL`（如 `SM-G998B`），iOS 用机器标识（如 `iPhone14,3`） |
| 平台 | — | `X-Device-Platform` | `android` / `ios` / `harmonyos` / `windows` / `macos` / `linux` / `web`；不报时按 UA 推断 |
| 厂商 | — | `X-Device-Manufacturer` | Android `Build.MANUFACTURER`；字典未命中时展示名为「厂商 型号」 |
| 品牌 | — | `X-Device-Brand` | Android `Build.BRAND`，区分同一厂商的子品牌（如 Xiaomi 与 Redmi） |
| 设备代号 | — | `X-Device-Codename` | Android `Build.DEVICE`（如 `houji`），型号查不到时作为字典的第二个查询键 |
| 系统 | — | `X-Device-OS` | 如 `Android`、`iOS`、`HarmonyOS`、`Windows` |
| 系统版本 | — | `X-Device-OS-Version` | Android `Build.VERSION.RELEASE`，iOS `UIDevice.systemVersion` |
| 应用版本 | — | `X-App-Version` | 客户端自己的版本号 |

设备唯一码要是本机自己的值。全零（关闭广告追踪后的 OAID，64 位、32 位、UUID 形式都有）、`9774d56d682e549c`、
`unknown`、`null` 这类占位值所有设备都一样，服务端一律按**没有上报**处理：设备登录数退回按 UA 区分，
开启「登录设备检查」时返回 `40024`（提示设备标识无效）；之前已绑定成占位值的用户，下次带上真实标识登录时直接重新绑定，
不触发换绑冷却。客户端拿到占位值时应改用 ANDROID_ID 或本机生成并持久化的随机 ID。

设备码要在卸载重装后保持不变（只在恢复出厂设置后变化）：Android 8 起的 ANDROID_ID 按签名密钥区分、重装不变，
是首选；MediaDRM（Widevine）设备码可作备选。换设备码生成方式时，客户端在 `X-Device-Id-Previous` 带上以前的码，
服务端在当前用户自己的数据里把旧码迁到新码：刷新令牌的设备绑定放行（否则返回 `40104` 并撤销该登录）、
登录设备检查的基线改记新码、设备登录数把旧码下的会话与新登录算作同一台、卡密的设备绑定改记新码。

后六项都可选、只用于展示，单项超过 64 字节截断，不参与任何安全判定。HTTP 头只能放 ASCII：
带中文等字符的值（部分国产机型的型号与品牌）按 UTF-8 百分号编码后发送，服务端会解码。它们默认在 CORS 允许的请求头里，
浏览器客户端跨域也能发送。官方 Kotlin SDK 用 `AegisClient.builder(…).device(AegisDevice(…))` 统一附加
到每个请求上，Android 可以直接用 `AegisDevice.android(deviceId, appVersion)`。

```json
"deviceInfo": {
  "name": "Samsung Galaxy S21 Ultra 5G",
  "identifier": "SM-G998B",
  "platform": "android",
  "marketingName": "Galaxy S21 Ultra 5G",
  "manufacturer": "Samsung",
  "manufacturerIconUrl": "https://…",
  "deviceImageUrl": "https://…",
  "brand": "samsung",
  "codename": "p3s",
  "os": "Android",
  "osVersion": "15",
  "appVersion": "2.3.0",
  "dictionaryId": 1024,
  "matched": true,
  "source": "dictionary"
}
```

- `manufacturer` 命中字典时取字典，未命中时取客户端上报；其余补充字段原样给出客户端上报的值。
- `source` 说明 `name` 的来由：`dictionary` 命中字典；`client` 未命中，用客户端上报的原值；
  `user_agent` 什么都没报，按 UA 推断（如 `Chrome on Windows`）；`unknown` 无从判断。
- 会话与登录记录只保存客户端上报的**原始型号与平台**，`deviceInfo` 在读取时按字典现查：
  管理员补录或修正一条字典后，已有会话与历史登录记录立刻显示新名称，无需用户重新登录。
- 字典按 `平台 + 型号` 查询，结果在每个实例内缓存 10 分钟；字典有写入时本实例立即失效，
  多实例部署下其他实例最多滞后 10 分钟。
- 本功能上线之前签发的会话、写入的登录记录没有原始型号，只能按当时翻译出的名称、`deviceId` 与 UA 尽量还原。

## 1.10 找回密码

一次找回是服务端保管的流程。客户端只拿到一个不透明的 `flowToken`；要过哪几项验证在发起时就按账号
当时的绑定情况定好，客户端不能挑、不能跳，全部满足后才能设新密码，设完流程即作废。

```text
未登录  POST /auth/password/recovery/start { account, captchaId?, captchaAnswer? }
已登录  POST /me/password/recovery          {}（Bearer，不要图形验证码）
        ─▶ { flowToken, mode, account, channels[], totp, requirements[], ready, attemptsLeft, expiresAt }
        POST /auth/password/recovery/send     { flowToken, channel: email|phone, target? } ─▶ { expiresAt, resendAt }
        POST /auth/password/recovery/verify   { flowToken, factor: email|phone|totp|recovery, code } ─▶ 同 start
        POST /auth/password/recovery/complete { flowToken, newPassword } ─▶ { account, signedOut, keptCurrentSession }
        POST /auth/password/recovery/status   { flowToken }（页面重建时读状态）
```

**要过哪几项。** `requirements` 每项的 `any` 里任选一种通过即满足：

| 发起方式 | 账号绑定 | 要求 |
|---|---|---|
| 未登录 | 只有邮箱或只有手机 | 那一项 |
| 未登录 | 邮箱与手机，未开两步验证 | 两项都要 |
| 未登录 | 开了两步验证 | 邮箱或手机任一，加动态码（恢复码可替代） |
| 未登录 | 没有可用的邮箱或手机 | 不能自助找回（`40327`） |
| 已登录 | 有邮箱或手机 | 任一；开了两步验证再加动态码 |
| 已登录 | 只开了两步验证 | 动态码 |

**安全规则。**

- `account` 可以是账号名、绑定的邮箱或手机号；一个邮箱或手机号挂在多个账号上时要求改填账号名（`40986`）。
  `account` 与 `channels[].masked` 都是打码后的样子，`complete` 才回完整账号名。
- 未登录发码时 `target` 必填：**完整**的邮箱或手机号，必须与绑定的一致。证明「知道」也证明「收得到」，
  这条接口因此不能被拿来给任意号码发短信。已登录时可省略。
- 流程绑定发起它的设备（`deviceId` 或 `X-Device-Id`），换设备继续返回 `40121`。流程 15 分钟有效，
  全部验证通过后再给 10 分钟设密码。
- 联系方式对不上、验证码或动态码错误都计入失败，8 次即作废流程（`42909`）。同一联系方式 60 秒
  内不能重发、一个流程最多发 5 次；每个 IP 每小时、每个账号每天的发起次数与每天的重置次数都有上限（`42908`）。
- 刚换绑 72 小时之内的邮箱或手机号不能用于找回：偷到会话的人可以先绑上自己的手机号再来改密码。
- 新密码走应用的密码策略（强度、不与当前相同、不与最近 N 个重复）；不合格时流程保留，换一个再交。

**完成之后。** 其余会话与刷新令牌全部吊销（已登录发起时保留当前会话），第三方应用授权一并撤销，账号维度的
登录锁定解除，站内信与绑定邮箱各收到一封告知（含时间、设备、IP 与位置）。响应不签发令牌：未登录找回的人
用新密码重新登录一次。

## 2. standard 档

除 HTTPS 外没有任何额外要求。`X-Aegis-App-Key` 头是可选的，
路径上的 appKey 才是唯一事实来源；两者同时出现且不一致时请求会被拒绝（`40084`）。

```bash
curl -X POST "https://api.example.com/api/v1/apps/demo_app/auth/login" \
  -H "Content-Type: application/json" \
  -d '{"account":"alice","password":"secret"}'
```

响应统一是 `{ code, message, data }` 信封，`code === 200` 表示成功。

## 3. signed 档

在 standard 之上增加四个请求头：

```http
X-Aegis-App-Key: {appKey}
X-Aegis-Timestamp: {Unix 秒级时间戳}
X-Aegis-Nonce: {随机值，8–128 字符}
X-Aegis-Signature: v2={hex(HMAC-SHA256(appSecret, canonical))}
```

待签名字符串 `canonical` 逐字节按下列格式构造，字段之间为 `\n`，**末尾没有换行**：

```text
aegis-hmac-sha256
{appKey}
{UPPERCASE_HTTP_METHOD}
{requestPath}
{rawQueryString}
{unixTimestampSeconds}
{nonce}
{sha256Hex(requestBodyBytes)}
```

- `requestPath` 不含 query string；
- **`rawQueryString` 是原样的查询串**（不含 `?`），不排序、不重新编码 ——
  签的就是放到线上的那串字节。**没有 query 时这一行是空行，不能省**：
  少一行，整串签名就全错了；
- `sha256Hex` 是请求体原始字节的 SHA-256 十六进制小写；空 body 也要算（即空串的哈希）；
- 时间戳与服务端相差超过 **5 分钟**会被拒绝（`40071`），先用 `serverTime` 校准；
- 同一个 nonce 在 5 分钟窗口内只能用一次（`40970`）。

> **v1 与 v2**：早期的 `v1=` 待签名字符串少 query 这一行，因此服务端**只在请求
> 没有 query 时**才接受它，带 query 的 v1 签名返回 `40176`。当年网关只有
> 「POST + JSON body」这一种形状，碰不到这个洞；接口面铺开到带分页、带筛选的 GET 之后，
> 不签 query 意味着 `?page=1` 能被中间人改成 `?page=999` 而签名照样通过。
> 新接入一律用 `v2=`；已有客户端不改也能继续跑，直到它们开始调带 query 的接口。

`appSecret` 由管理员在控制台轮换生成，格式为 `sk_` + 43 位 base64url。
**明文只在轮换响应里出现一次**，服务端只保留 AES-GCM 密文与提示串。

> appSecret 是真正的密钥，只能放在自己的服务端。移动端 / 前端场景请留在 standard 档。

## 4. sealed 档

在 signed 之上，把 JSON 请求体加密成 base64url 密文，再对**那串密文**签名。

算法套件固定为：

```text
x25519-xchacha20-poly1305
```

### 4.1 加密请求

每次请求都必须生成新的 X25519 临时密钥对和 24 字节随机 Nonce：

1. 用客户端临时私钥与 `/config` 下发的服务端公钥执行 X25519；
2. 构造请求 AAD；
3. 用 HKDF-SHA256 派生 32 字节请求密钥；
4. 用 XChaCha20-Poly1305 加密原始 JSON；
5. 密文经 base64url（无 padding）编码后作为整个 HTTP body。

请求 AAD 逐字节按下列格式构造，字段之间为 `\n`，末尾没有换行：

```text
aegis-transport-v2
{appKey}
{keyId}
{UPPERCASE_HTTP_METHOD}
{requestPath}
{unixTimestampSeconds}
{requestNonceBase64Url}
```

HKDF 参数：

```text
hash = SHA-256
IKM  = X25519 shared secret
salt = SHA-256("{appKey}:{keyId}")
info = 请求 AAD
L    = 32
```

> 盐取自公开的 `appKey` 而非内部数字主键：客户端手上本来就有 appKey，
> 不必再从 `/config` 里挖内部 ID，也就少了一处「数字还是字符串」对不齐的坑。

请求头：

```http
X-Aegis-Protocol: aegis-transport-v2
X-Aegis-App-Key: {appKey}
X-Aegis-Key-Id: {keyId}
X-Aegis-Client-Key: {客户端临时公钥 base64url}
X-Aegis-Timestamp: {Unix 秒级时间戳}
X-Aegis-Nonce: {24 字节随机 nonce 的 base64url}
X-Aegis-Signature: v2={对密文算出的 HMAC}
Content-Type: application/octet-stream
```

`X-Aegis-Nonce` 同时充当签名 nonce 与 XChaCha20 的 nonce，两处必须是同一个值。
`X-Aegis-Timestamp` 也一样：服务端用请求头里的时间戳重拼请求 AAD，所以它必须就是加密时拼进 AAD 的那个值，
整个请求只取一次时间。加密与签名各取一次时，两次之间跨过整秒，头里的时间就比 AAD 晚一秒，签名照样通过、
解密却返回 `40077`；请求体越大、加密越慢越容易碰上（Kotlin SDK 2026-12-11 之前就是这样，大图上传明显更常失败）。
为兼容已发出的这类客户端，按头里的时间解不开时，服务端再依次试早 1–5 秒的时间（`sealedTimestampLagSeconds`）；
密钥、nonce 与其余 AAD 字段照样要对上，防重放仍按头里的时间与 nonce。新写的客户端不要依赖这个窗口。

请求 AAD **不含 query**：无请求体的方法把密文放在 query 里（见下），
把 query 算进 AAD 会变成「要加密得先知道密文」的死循环。query 的完整性
由 v2 签名保证 —— 密文本身就在被签的那串字节里。

### 4.1.1 无请求体的方法（GET / DELETE / HEAD）

HTTP 允许 GET 带 body，但 **OkHttp、URLSession 与浏览器 fetch 全都拒绝构造这种请求**
—— 恰好就是 Android / iOS / Web 三端。因此这类方法的密文走查询参数：

```text
明文 = 真正的 query string（如 "page=3&pageSize=20"）
密文 = base64url(XChaCha20-Poly1305(明文))
请求 = GET /api/v1/apps/{appKey}/me/sessions?_payload={密文}
```

参数名由 `/config` 的 `security.transport.payloadParam` 下发（当前是 `_payload`），
适用方法由 `bodylessMethods` 下发。

**没有查询参数要传时，`_payload` 是空串的密文** —— AEAD 对空明文照样产出 16 字节 tag，
于是「有没有参数」不构成分支，客户端一套代码走到底。漏带 `_payload` 会返回 `40078`。

签名照旧覆盖最终发出的字节：此时 body 为空，而 canonical 的 query 行是
`_payload={密文}`，因此密文本身也被签名保护，改不动。

### 4.1.2 文件上传

`multipart/form-data` 在三档下都可用：

- **standard / signed**：正常发 multipart，signed 档只是多算一个签名；
- **sealed**：把整个 multipart 请求体当作明文加密，密文照旧走 body，
  原始 Content-Type 由 `X-Aegis-Plain-Content-Type` 头带过去
  （头名由 `security.transport.plainContentTypeHeader` 下发）。

上传上限见 `/config` 的 `limits.maxUploadBytes`（默认 32 MiB），
其余请求见 `limits.maxRequestBytes`（默认 8 MiB）。

### 4.2 解密响应

响应体是 base64url 密文，`X-Aegis-Response-Nonce` 头带回响应 nonce。

```text
responseKey = SHA-256(requestKey ‖ "aegis-response-v2")
```

响应 AAD 为 6 行，`\n` 分隔，末尾无换行：

```text
aegis-transport-v2
{appKey}
{keyId}
{HTTP 状态码}
{requestNonceBase64Url}
{responseNonceBase64Url}
```

### 4.3 密钥轮换

`/config` 会同时下发 `active` 与短期兼容的 `retiring` 公钥。客户端必须按
`activeKeyId` 选取公钥，**不能固定保存单个公钥**；遇到 `40074` 时重新拉取
`/config`，且最多自动重试一次。旧密钥在轮换后最多保留 24 小时。

## 5. 错误码

响应里的 `message` 是写给终端用户的正式文案，不出现令牌、签名、nonce 这类技术名词，可以直接展示；
下表的「含义」是写给接入方的，排查细节另看 `/config` 错误目录的 `hint` 与服务端访问日志。
会话相关各码（40100–40106、40130、40131、42923、42924、50320）的完整规则见 [session-errors.md](session-errors.md)。

| 业务码 | 含义 | 处理 |
|---|---|---|
| `40071` | 时间戳无效或过期 | 用 `/config` 的 `serverTime` 校准时钟，偏差需在 5 分钟内 |
| `40072` | nonce 格式无效 | signed 档 8–128 字符；sealed 档必须是 24 字节 base64url |
| `40073`–`40078` | 加密载荷构造有误 | 核对 AAD 拼接、HKDF 盐、临时公钥长度；无请求体的方法要把密文放进 `_payload` |
| `40084` | Header AppKey 与路由不一致 | 去掉头或改成与路径一致 |
| `40024` / `40026` | 应用开启了登录设备检查，请求没带设备标识 / 设备名 | 登录、注册请求带上 `deviceId`（或 `X-Device-Id`）与 `device`（或 `X-Device-Name`） |
| `40100` | 缺少访问令牌，或访问令牌失效、过期 | 用 refreshToken 换一次新令牌；没有 refreshToken 就回登录页 |
| `40101` | 账号或密码错误 | 原样提示；连续失败会触发 `42923` / `42924` |
| `40102`–`40105` | 刷新令牌无法识别、账号已不存在、登录被吊销、登录已过期 | 不要再刷新：清掉本地令牌回到登录页 |
| `40106` | 当前密码不正确 | 原样提示 |
| `40174` | 签名格式无效 | 必须是 `v2=` + 64 位十六进制 |
| `40175` | 签名校验失败 | 核对 canonical 的换行与字段顺序、确认用的是最新 appSecret |
| `40176` | 带 query 的请求用了 v1 签名 | 改用 v2：待签名字符串在 path 之后加一行原样 query |
| `40120` | 找回流程不存在、已过期或已用完 | 回到第一步重新发起 |
| `40121` | 换了设备继续找回 | 在发起找回的设备上继续 |
| `40122` | 填写的联系方式与绑定的不一致 | 提示用户核对；计入失败次数 |
| `40123` | 这一项不在本次要求里或已验证过 | 按 `requirements` 里未满足的项操作 |
| `40124` | 找回验证码错误 | 计入失败次数 |
| `40125` | 验证尚未全部完成 | 先满足所有 `requirements` |
| `40126` | 还没发码或验证码已失效 | 重新获取验证码 |
| `40327` | 账号没有可用于找回的验证方式 | 未绑定邮箱或手机、或刚换绑仍在冷静期，引导联系客服 |
| `40328` | 使用时长已用完 | 功能时长余额为 0，引导看激励广告领取或开通会员，见 [功能时长](feature-time.md) |
| `40370` | 未启用该认证方式 | 在控制台的认证策略里勾选 |
| `40372` | 访问令牌不属于该应用 | 用本应用的登录结果换取令牌，不要跨应用复用令牌 |
| `40391` | 该渠道仅开放绑定，未开放直接登录 | 在渠道配置里打开「允许登录」 |
| `40393` | 第三方账号未绑定且渠道未开放自动注册 | 引导用户先用已有账号登录再绑定 |
| `40394` | 手机号尚未注册且应用未开放短信注册 | 在注册方式里勾选短信，或引导改用其他方式 |
| `40405` | 登录二维码无效 | 票据不存在，或轮询时 `pollToken` 与票据不符 |
| `40406` | 功能时长租约不存在 | 租约号不存在或不属于当前用户 |
| `40414` | 找回密码：未找到该账号 | 提示核对账号、邮箱或手机号 |
| `40470` | 应用不存在或已停用 | 核对 appKey 与应用状态 |
| `40906` | 该二维码已被其他账号扫描 | 提示用户在网页上刷新二维码 |
| `40907` | 尚未扫码 | 确认与拒绝之前先调 `/auth/qr/scan` |
| `40908` | 二维码已失效 | 票据已确认、已拒绝或已被领取，在网页上刷新 |
| `40970` | nonce 已使用 | 每个请求换一个新的随机 nonce |
| `40986` | 该邮箱或手机号关联了多个账号 | 改用账号名找回 |
| `41005` | 登录二维码已过期 | 票据两分钟有效，在网页上刷新后重新扫描 |
| `42670` | 该应用要求加密载荷 | 应用处于 sealed 档，不能发明文 |
| `42907` | 找回验证码发送过于频繁 | 等 `resendAt` 之后再发 |
| `42923` / `42924` | 账号 / 当前网络登录失败过多，被临时锁定 | 原样展示 message（带剩余时长），锁定期内不要重试 |
| `50320` | 登录服务暂时不可用（会话存储或签发密钥故障） | 保留本地令牌，退避后重试，不要据此回登录页 |
| `42908` | 找回次数已达上限 | 按提示稍后或次日再试 |
| `42909` | 找回验证失败次数过多 | 流程已作废，重新发起 |
| `50372` | 尚未签发应用密钥 | 让管理员在控制台轮换一次密钥 |

网关层错误（`4007x` / `4017x` / `42670` / `40970`）表示请求还没进到业务逻辑
就被拦下了 —— 这类问题一定出在包装方式上，不是账号密码不对。

## 6. 接入自检

管理员可在控制台点「运行接入自检」，或直接调用：

```http
POST /api/admin/apps/{appKey}/auth-protocol/selftest
{ "baseUrl": "https://api.example.com" }
```

服务端会用与本文档完全相同的规格，按当前等级实跑一遍
`/config → 密钥就绪 → 传输公钥 → 登录 → 只读 GET → 注册开关`，逐步返回结果与修复建议。

**有请求体与无请求体是两条不同的包装链路**，自检各跑一次：
登录走 body，`GET /me` 走 `?_payload=`。只跑其中一条会漏掉另一条的问题。

两次探测都使用随机到不可能存在的账号 / 不带令牌：只要服务端回的是**业务级**拒绝
（账号不存在、未认证），就证明「网关拆包 → Handler → 响应封包」整条链路都通。
**不会创建任何账号，也不产生任何副作用。**

自检实现（`internal/service/auth_protocol_selftest.go`）同时是三档协议的
**参考实现**。它与门户示例代码、官方 SDK 必须逐字节一致 —— 任何一方改了
包装方式，自检会第一时间红掉。

包装规格另有两处逐字节测试互相锚定：服务端
`internal/service/auth_protocol_canonical_test.go` 与 Kotlin SDK 的
`AegisCanonicalTest`，两边断言同一批字面量。改协议的正确姿势是先改这两个测试，
两边同时变绿才算改完。

## 7. 与旧接口的关系

旧的明文命名空间 `/api/auth/*` 仍然可用，由每个应用的 `allowLegacy` 开关控制，
**与新协议的安全等级正交**：应用可以一边跑 sealed 的 v1，一边保留旧接口过渡；
全部接入方迁移完成后再关掉。

`/api/v2/apps/*` 已被移除，其能力全部并入 `/api/v1/apps/{appKey}` 的 sealed 档。
