# 支付凭证（多语言 PDF）

> 面包屑：[Aegis](../CLAUDE.md) › docs/payment-receipt

用户和管理员都能为一笔支付订单导出一份 A4 凭证 PDF：
收款方、付款方、商品明细、税费与折扣、支付信息、退款记录、附注一应俱全，
**默认英文**，共 10 种语言。字体随二进制内嵌，Linux 容器里不装任何字体也能完整输出中文。

## 版式

一页 A4，从上到下：品牌与标题 → 票头 → 双方 → 明细 → 汇总 → 退款记录 → 交易信息 → 备注。

- **票头**是唯一有底色的区块：撕线以上是主金额，以下是编号、开具日期、支付时间、支付方式。
  主金额随类型变化：收据是合计，待支付账单是应付金额，退款凭证是退款金额；
  部分退款的收据在右侧同时给出实收净额。
- **明细表只用线、不用底色**。全部数量为 1 时不出「数量」「单价」两列。
- **标签在上、值在下**。俄语、德语的标签比中文长一倍，左右排会挤压单号。
- 长单号、长名称折行而不截断；中文折行遵守避头尾。跨页时明细表重画表头，每页都有页码。
- `Document.VerifyURL` 非空时，汇总左侧画一枚矢量二维码。

配色定义在 `pkg/receipt/palette.go`，`TestPaletteMeetsContrastRequirements` 穷举每一组
「文字色 / 底色」核对 WCAG 4.5:1，新增上色时要同步补一行。

出一批样张人工核对：

```bash
RECEIPT_SAMPLE_DIR=/tmp/receipts go test ./pkg/receipt -run TestWriteSamples -v
```

## 凭证上不会出现什么

凭证会被转给财务、上传到报销系统，拿到它的人不一定是付款人。

| 不印 | 印什么 |
|---|---|
| 账号、邮箱原文；形如手机号或邮箱的昵称 | 脱敏形式（`138****5678`、`z***n@example.com`） |
| 用户主键 | 对外用户 ID（`users.public_id`） |
| 应用编号 | 应用名 |
| 聚合渠道名（易支付、码支付、V免签等）与通道类型 | 付款人当时看到的支付方式；认不出时为「在线支付」 |
| 客户端 IP、退款原因、经办人、管理员调账备注 | — |
| 钱包变动前后余额 | — （核对余额走应用内的流水明细） |
| 默认的平台名「Aegis」 | 应用名；平台改过名称后用平台名 |

PDF 的文件属性（作者、生成程序）同样只写品牌名。邮件正文与 PDF 用同一份数据，规则一致。
订单号与上游交易流水号保留：前者用户在订单列表里就能看到，后者是向支付平台查账的唯一依据。

换算集中在 `payment_receipt.go` 的 `buildReceiptCustomer`、`receiptMethodKey`、`receiptBrand`，
由 `TestWalletReceiptDisclosesNoInternalData` 等测试钉住。

## 两类凭证主体

平台上有**两条并行的资金记录**，两条都能出凭证：

| 主体 | 表 | 覆盖的钱 |
|---|---|---|
| 支付订单 | `payment_orders` | 走支付渠道收进来的钱 |
| 钱包流水 | `wallet_transactions` | 从余额里花掉 / 进到余额里的钱 |

第二条是必需的，因为**有三种「用钱包付的钱」根本不产生订单**：
余额直购会员（`/vip/purchase`）、业务消费（`/wallet/consume`）、管理员调账。
只认订单的话，这几笔交易的用户手里只有一行流水，拿不到任何可归档、可报销、可对账的文件。

两者共用同一套排版、同一份译文与同一条导出/寄送/清理链路，
差别只在「文档从哪装配」（`payment_receipt.go` vs `payment_receipt_wallet.go`）。

### 同一笔钱只出一份凭证

钱包流水挂着 `related_order_no` 时（充值到账、余额支付订单），
凭证**由订单出具**，钱包这边只是把同一份文档再交付一次 ——
从 `/api/wallet/transactions/{no}/receipt` 下载到的，与从
`/api/pay/orders/{orderNo}/receipt` 下载到的是同一份文件（同编号、同金额、同退款明细）。

否则同一笔交易会有两个凭证编号，对账时无从判断哪个算数。
委派前会三重校验（订单存在、同应用、同用户）：`related_order_no` 是一列没有外键约束的文本，
只按单号取回就直接用，等于把「凭证给谁」交给一个字符串决定。

## 三份不同的凭证

同一个接口按订单状态出具三种文件。这不是措辞差异 ——
**给一笔还没收到的钱开「收据」就是在伪造凭证**：

| 订单状态 | 凭证类型 | 抬头（en / zh-Hans） |
|---|---|---|
| 已支付 | `receipt` | Receipt / 收据 |
| 未支付 · 已过期 · 失败 | `invoice` | Invoice / 账单 |
| 全额退款 | `credit_note` | Credit Note / 退款凭证 |

部分退款仍是收据（钱确实收到过），但会多出退款区块与「实收净额」一行。
调用方可以用 `documentType` 显式指定，留空即按上表推导。

**钱包流水只有两档**：退款入账出 `credit_note`（这份文件此时证明的是一笔退回的钱），
其余一律 `receipt`。没有 `invoice` 档 —— 写进 `wallet_transactions` 的那一刻钱已经动了，
不存在「待支付的流水」。

凭证编号是 `RCP-<单号>` / `INV-…` / `CRN-…`，订单与钱包共用同一条规则
（单号本身就带出处：订单是 `P…`、钱包流水是 `WAL…`）。
**同一主体反复导出得到同一个编号** —— 凭证编号是给人对账用的，
每次下载都换一个号会让对账无从下手。

### 钱包凭证上写了什么

| 区块 | 内容 |
|---|---|
| 合计 | 流水金额的**绝对值**。方向由类型与附注表达 —— 印一个负数总额会让任何一款报销系统都拒收 |
| 商品栏 | 平台生成的标题走译文键（「余额支付订单」→ Order paid with balance）；`consume` 的标题是**接入方填的**消费说明，原样保留 |
| 票头 | 支付方式恒为「余额」，时间取流水创建时间。**没有「交易流水号」行** —— 内部账本没有上游单号，填一个会让人拿着它去找渠道对账 |
| 交易信息 | 流水号、类型、资金方向、关联订单、套餐快照 |
| 附注 | 出账「本笔款项从该账号的钱包余额中扣除，未经过任何第三方支付渠道」；入账则相反 |

## 接口

### 用户侧（`/api/pay`，需用户会话）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/orders` · `/orders/{orderNo}` | 订单查询，每条都带 `receipt` 区块（见下） |
| `GET` | `/orders/{orderNo}/receipt` | **直接返回 PDF**，最省事的一条 |
| `POST` | `/orders/{orderNo}/receipt/email` | 寄到账号绑定的邮箱 |
| `GET`·`POST` | `/orders/{orderNo}/bill` | 生成并落盘，返回一次性下载凭据（链接可分享） |
| `GET` | `/bills/{billId}/download` | 取回上一步生成的文件 |
| `GET` | `/receipt/options` | 可选语言 |

钱包流水的三条与订单**逐条同构**（`/api/wallet`，需用户会话）：

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/transactions` · `/transactions/{transactionNo}` | 流水查询，每条都带 `receipt` 区块 |
| `GET` | `/transactions/{transactionNo}/receipt` | 直接返回 PDF |
| `GET`·`POST` | `/transactions/{transactionNo}/bill` | 生成并落盘，返回一次性下载凭据 |
| `POST` | `/transactions/{transactionNo}/receipt/email` | 寄到账号绑定的邮箱 |

下载凭据仍走 `/api/pay/bills/{billId}/download`：那条路由校验的是
(应用, 用户, 凭证标识) 三元组，与凭证主体无关，另开一条只会多一处要同步的权限判定。

### 无需登录（邮件里的链接）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/pay/receipts/{appid}/{billId}/download?expires=&token=` | 凭签名下载，**不需要会话** |

两步式导出存在的意义只有一个：拿到一个可以发给别人的链接。
只想存一份文件的客户端走 `/receipt` 即可，不必在磁盘上多留一份含交易明细的副本。

请求参数（query 或 JSON body，全部可选）：

| 字段 | 说明 |
|---|---|
| `locale` | 期望语言，BCP 47（`zh-Hans` / `ja` / `pt-BR` …）。留空自动协商 |
| `documentType` | `receipt` / `invoice` / `credit_note`，留空按订单状态推导 |
| `timezone` | IANA 时区名（`Asia/Shanghai`）。留空按用户设置，再空则 UTC |
| `expireMinutes` | 仅两步式导出：下载凭据的有效期，上限为 `PAYMENT_RECEIPT_TTL` |

### 管理端（`/api/admin/app/payment-config`，需管理员）

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/orders/receipt` | 代开任意订单的凭证（客服 / 对账留档），**不落盘** |
| `POST` | `/orders/receipt/email` | 寄到**指定**邮箱（走审计中间件） |
| `POST` | `/receipt/options` | 可选语言，另附 `fontStatus` |

钱包侧挂在应用命名空间下（`/api/admin/apps/{appkey}`，需管理员）：

| 方法 | 路径 | 说明 |
|---|---|---|
| `POST` | `/wallet/receipt` | 代开任意流水的凭证，**不落盘** |
| `POST` | `/wallet/receipt/email` | 寄到指定邮箱（走审计中间件） |
| `GET` | `/wallet/transactions` | 全应用流水（用户 / 类型 / 方向 / 关键词 / 时间窗） |
| `GET` | `/wallet/stats` | 资金面板：入账 / 出账 / 净额 / 余额合计 / 分类型 |
| `GET` | `/commerce/overview` | 交易概览：订单 + 钱包 + 趋势 + 凭证能力一次取齐 |

### 统计的时间口径

`/commerce/overview` 里每种口径**按自己的时间列筛**，这是刻意的：

| 指标 | 时间列 | 为什么 |
|---|---|---|
| 已支付金额 / 笔数 / 付费用户 | `paid_at` | 钱是什么时候到的 |
| 订单总数 / 待支付 / 状态与渠道分布 | `created_at` | 待支付的单没有 `paid_at`，只能按创建时刻 |
| 已退款 | `refunded_at` | 退款成功的时刻才是钱出去的时刻 |
| 钱包出入 | `created_at` | 流水写进表的那一刻钱就已经动了，没有第二个时刻 |

全部按 `created_at` 会让「月末下单、次月初付款」的收入落在错误的月份上，
而那正是对账时最容易被质疑的一格。

趋势的**分桶粒度由服务端按跨度决定**（≤62 天按日、≤730 天按周、再长按月）
并连标签一起下发。让调用方指定粒度的结果是「拉了两年、按天分桶、七百个点」。
空桶会被补齐 —— 缺口在折线图上会被连成一条斜线，读起来像「那几天缓慢下降」，
而事实是那几天一笔都没有。

## 订单查询里的凭证入口

`/api/pay/orders` 与 `/api/pay/orders/{orderNo}` 的每条订单都多了一个 `receipt` 区块：

```json
{
  "order_no": "P12202603211030001234",
  "amount": "1288.00",
  "status": "paid",
  "receipt": {
    "available": true,
    "documentType": "receipt",
    "locale": "zh-Hans",
    "currency": "CNY",
    "downloadUrl": "/api/pay/orders/P12202603211030001234/receipt",
    "exportUrl":   "/api/pay/orders/P12202603211030001234/bill",
    "emailUrl":    "/api/pay/orders/P12202603211030001234/receipt/email",
    "emailable": true
  }
}
```

订单本体是内嵌的，JSON 上完全扁平，对既有客户端是**纯增量**。

这几项由服务端算好而不是让客户端自己拼：`documentType` 随订单状态变化
（未支付出的是账单不是收据），`emailable` 取决于用户有没有绑邮箱、邮件通道通不通，
`locale` 是按当前请求真正协商出来的结果。放到客户端就会各端各写一套，而且很快就不一致。
不能寄送时 `emailHint` 会给出可直接展示的原因（「账号尚未绑定邮箱」）。

## 语言协商

优先级从高到低：

```
请求里的 locale  →  用户设置的语言（user_settings.ui.language）
                 →  Accept-Language 请求头
                 →  PAYMENT_RECEIPT_DEFAULT_LOCALE（默认 en）
```

用户设置排在请求头**前面**：用户在应用里选过语言，那是一次明确表达，
不该被浏览器的 `Accept-Language` 覆盖掉。
每一级都按 `Accept-Language` 语法解析，因此可以直接把整个请求头塞进 `locale`。

内置 10 种语言：

English（默认，`en`）、简体中文（`zh-Hans`）、繁體中文（`zh-Hant`）、日本語（`ja`）、한국어（`ko`）、
Deutsch（`de`）、Español（`es`）、Français（`fr`）、Português do Brasil（`pt-BR`）、Русский（`ru`）。

金额按币种的 **ISO 4217 标准小数位**格式化（日元 / 韩元没有小数位，给它们补两位是外行错误），
千位与小数分隔符、货币符号位置、日期格式都随语言变化：

| 语言 | 同一笔金额 | 同一个日期 |
|---|---|---|
| `en` | `$1,234.56` | `Mar 21, 2026` |
| `de` | `1.234,56 $` | `21.03.2026` |
| `ru` | `1 234,56 ₽` | `21.03.2026` |
| `zh-Hans` | `¥1,234.56` | `2026年3月21日` |

合计行额外附上 ISO 代码（`¥1,234.56 CNY`）—— `¥` 既是人民币也是日元，`$` 有十几个国家在用。

**新增语言不需要改 Go 代码**：往 `pkg/receipt/locales/` 放一份 `<标签>.json` 即可。
`TestLocaleCatalogsAreKeyComplete` 会以英文目录为基准，钉住每个语言的键完整性 ——
少一条译文，凭证上就会露出原始 key。

## 字体

字体内嵌在二进制里（`pkg/receipt/fonts/*.ttf.gz`，共约 10MB），凭证与运行环境无关。

此前依赖系统字体，而 Linux 发行版的 Noto CJK（Alpine `font-noto-cjk`、Debian `fonts-noto-cjk`）
是 CFF 轮廓，PDF 引擎只能嵌 TrueType 轮廓 —— 装了也用不上，中文凭证会整份变成英文。

| 文件 | 覆盖 |
|---|---|
| `sc-regular` / `sc-bold` | 简繁中文（GBK、Big5 全部汉字，常规体另含扩展 A 区）、日文假名、拉丁、希腊、西里尔 |
| `kr-regular` / `kr-bold` | 韩文 |
| `ext-regular` / `ext-bold` | 拉丁扩展与 ₽ ₹ ฿ 等货币符号 |

- **逐字符选字型**：一份凭证里中韩俄混排也各自用对的字形。粗体没有的生僻字用常规体。
- **按需解压**：用到哪个字型才解压哪个，进程内只做一次，之后复用。
- PDF 只嵌入用到的字符，一份收据约 80–120KB。
- 表情与双向控制字符会被去掉；画不出来的文字印成 `□`，列在 `degradedGlyphs` 里并记一条 warn。

重新生成字体（需要 Python 与 fontTools）：`python scripts/receiptfonts/build.py --help`。
字体许可为 SIL OFL 1.1，见 `pkg/receipt/fonts/OFL.txt`。

### 补充字体

只有要印内嵌字体没有的字符（扩展 B 区生僻字、泰文、阿拉伯文等）时才需要：

```bash
PAYMENT_RECEIPT_FONT_PATH=        # .ttf / .ttc，须为 TrueType 轮廓；启动时会试读，不可用则告警
PAYMENT_RECEIPT_FONT_BOLD_PATH=   # 第二个补充字体文件
PAYMENT_RECEIPT_FONT_DIRS=        # 额外搜索目录，逗号分隔
PAYMENT_RECEIPT_DISABLE_SYSTEM_FONTS=false
```

查找顺序：内嵌字体 → 显式路径 → `PAYMENT_RECEIPT_FONT_DIRS` → `assets/fonts` → `data/fonts` → 系统字体目录。
排版引擎不做复杂文字整形，阿拉伯文等需要连写的文字只能逐字印出。

## 邮件寄送

一封凭证邮件由三部分构成，缺一不可：

| 组成 | 说明 |
|---|---|
| **PDF 附件** | 渠道支持附件时直接附上（SMTP 支持，Zeabur 不支持，见下） |
| **签名下载链接** | **恒附带**，即使已经带了附件 —— 邮件会被转发、附件会被网关剥离、手机客户端未必肯下载附件 |
| **与 PDF 同语言的正文** | 邮件文案与 PDF 共用同一份译文与**同一次**语言协商结果 |

最后一条是刻意的：一封中文邮件配一份英文 PDF 是最难向用户解释的错位。
因此邮件正文的标题、摘要、金额格式、`<html lang>` 全部跟着 PDF 走。

### 附件能力是如实声明的

`emailSender` 接口上有一项 `SupportsAttachments()`，调用方**先问能力再写正文**：
能带附件的写「收据见附件」，不能的写「点下面的按钮下载」。顺序反过来，
正文已经写着「见附件」了才发现带不了。

| 通道 | 附件 | 说明 |
|---|:--:|---|
| `smtp` | ✅ | MIME 附件，go-mail 直接挂 |
| `zeabur` | ❌ | REST 接口没有公开的附件字段 |

Zeabur 的请求体与 Resend 高度同构，附件**很可能**也用同一套 `attachments` 字段 ——
但「很可能」不足以拿来发凭证：未知字段被服务端忽略的表现是「邮件正常送达、附件不翼而飞」，
用户和运维都收不到任何错误。因此如实声明为不支持，改用签名链接投递。
等 Zeabur 正式文档化该字段，把 `SupportsAttachments` 改成 `true` 并在 `Send` 里带上即可。

同样的取向贯穿这条链路：**通道带不了附件时当场报错，绝不静默把附件丢掉再把信发出去**。

### 签名下载链接

链接形如：

```
https://api.example.com/api/pay/receipts/12/9f2c…/download?expires=1774000000&token=…
```

授权来自两处叠加：128 位随机的凭证标识（猜不到）+ 服务端 HMAC 签名（改不动），
与密码重置链接是同一套模型 —— 拿到链接的人即被视为获授权。因此：

- 签名覆盖 **(应用, 凭证标识, 失效时刻)** 三者。少签任何一项，
  拿到一条合法链接的人就能改出另一条合法链接（换应用、换单号、把有效期改到十年后）。
- 密钥派生自 `SECURITY_MASTER_KEY`（用途盐 `aegis.payment-receipt.link`），
  轮换主密钥会让所有已发出的链接立即失效。
- 有效期默认 7 天（`PAYMENT_RECEIPT_EMAIL_LINK_TTL`），明显长于普通导出的 30 分钟 ——
  邮件可能几天后才被打开，一条半小时就失效的链接等于没发。
- 绝对地址由 `API_BASE_URL` 拼出。未配置时不放链接（邮件里的相对路径点不开），
  若同时又不支持附件，寄送会直接报错而不是发一封空信。

### 收件地址

| 入口 | 收件人 | 理由 |
|---|---|---|
| 用户自助 | **恒为账号绑定的邮箱**，不接受请求指定 | 允许任意填写等于把平台变成一个能带 PDF 附件的转发器：注册一个账号就能以你的域名向任意邮箱发信 |
| 管理端 | 操作者指定 | 客服代发 / 补发到财务邮箱；这条路径走审计中间件 |
| 自动寄送 | 下单用户的绑定邮箱 | 没绑邮箱静默跳过 —— 那不是错误，只是这条链路无处可送 |

用户自助补发有频次上限（`PAYMENT_RECEIPT_EMAIL_PER_DAY`，默认每邮箱每天 10 封）。
统计口径直接取 `email_deliveries` 投递留痕，不另建计数表 ——
多存一份计数只会多一处可能和事实对不上的数字。失败的投递同样计入：
反复触发失败发信一样在消耗上游配额与发信域名的信誉分。

### 支付成功自动寄送

应用级开关，在既有的「交易设置」里（控制台 `/apps`，或 `PUT /api/admin/apps/{appkey}/commerce`）：

```json
{
  "integralPerCurrency": 100,
  "receiptEmailOnPaid": true,
  "receiptLocale": "zh-Hans",
  "walletCurrency": "CNY"
}
```

> 这四项**必须整体提交**：`PUT` 是全量覆盖，只发一个字段会把其余三个静默重置。

`receiptLocale` 留空则按用户设置协商。填了会**当场校验**是不是渲染器认识的语言 ——
存一个不认识的语言，表现是几个月后某封凭证邮件悄悄变成了英文，那时候没人会想到是这里配错了。

只在**首次**确认支付时触发（回调会重复到达，挂在每次回调上会让一次重放多出一封收据），
且全程异步、失败不反噬支付链路：钱已经收到、履约也已完成，
此时因为发信失败让回调返回错误，只会让上游反复重放一笔已完成的支付。

**同一个开关也管余额直购会员**：用钱包付的钱与用支付宝付的钱，
收不收得到收据不该有区别。幂等重放不再寄一次 —— 用户重试一下网络请求不该多收到一封收据。

但**不挂钱包消费与调账**：`consume` 是接入方自定义的业务扣费，一天可能发生几百次，
每次寄一封信会先把邮件出口的配额烧光、再把用户的收件箱埋掉。这两类的凭证按需自取。

## 币种

`payment_orders.currency` 在**下单时**按渠道配置固化（迁移 `000068`）。
不在开凭证时回读 `payment_configs`：商户随时可能把 Stripe 的计价货币从 USD 改成 EUR，
配置改了不该让三个月前已经收过的那笔钱在凭证上变成另一种货币。

取值顺序：渠道配置的 `currency` → 渠道 `Describe()` 自述的 `Currencies` 首项。
走自述而不是在支付服务里另建一张 method → 货币的表 ——
两处各维护一份，早晚会出现凭证上印着渠道根本不支持的货币。
`TestEveryProviderDeclaresCurrency` 钉住「每个渠道都必须自述至少一种货币」。

历史订单（`currency` 为空串）按同样的顺序推断。迁移刻意不给默认值：
直接写死 `'CNY'` 会让一笔真实的美元订单在凭证上变成人民币，那是伪造凭证。

### 钱包的币种

钱包余额没有币种列（余额只是一个数），因此钱包凭证的币种来自**应用级**配置
`walletCurrency`（默认 `CNY`，形状校验为 3 位 ISO 4217 大写字母）。
未配置时退回余额渠道自述的首选货币，与订单那条是同一规则。

它是应用级而不是平台级的：同一个平台上完全可能一个应用收人民币、另一个收美元。
只校验形状不比对币种全表 —— ISO 4217 每年都在增删，维护一张会过期的白名单
只会让某天上线的合法币种被拒；形状校验已经挡住了「人民币」「￥」这类真正会印坏凭证的输入。

## 退款怎么显示

凭证上的「已退款」只统计**退款单里已成功**的部分，
而不是订单上的 `refunded_amount` —— 后者记的是「已占用额度」，包含还在途中的退款，
拿它去印凭证会让用户看到一笔还没到账的退款，直接引发客诉。

尚未提交上游的 `pending` 退款单不出现在凭证上：它还不是一笔已发生的资金往来。

## 落盘与清理

两步式导出的文件落在 `PAYMENT_RECEIPT_ROOT_DIR/<appid>/<billId>.pdf`，
同目录下一份 `.meta.json` 记录归属与过期时间。

- 下载时**同时核对 appid 与 userId**：只把 billId 随机化不足以防越权；
- billId 必须是纯十六进制，挡住 `../` 路径穿越；
- 过期文件由后台清扫协程按 `PAYMENT_RECEIPT_CLEANUP_INTERVAL` 删除；
- 管理端代开**不落盘** —— 那是一次性下载，没有分享场景，落盘只会在磁盘上多留一份交易明细。

## 相关代码

| 位置 | 职责 |
|---|---|
| `pkg/i18n` | 通用国际化：语言协商、CLDR 复数、定点金额与日期格式化 |
| `pkg/fontkit` | sfnt 归一化（TTC 拆分 / CFF 拒绝）与字符覆盖度查询 |
| `pkg/receipt` | 凭证文档模型、内嵌字体、A4 排版渲染、10 份语言目录 |
| `scripts/receiptfonts` | 由 Noto 可变字体生成内嵌字体 |
| `internal/service/payment_receipt.go` | 订单 → 凭证文档的装配，语言 / 时区 / 币种解析，落盘与清理，订单上的凭证入口 |
| `internal/service/payment_receipt_wallet.go` | 钱包流水 → 凭证文档的装配，订单委派判定，流水上的凭证入口 |
| `internal/service/payment_receipt_email.go` | 邮件投递：签名链接、本地化正文、频次限制、支付成功自动寄送 |
| `internal/service/email_sender.go` | `emailSender` 的附件能力声明 |
| `migrations/postgres/000068_*` | `payment_orders.currency` |

版式与字体的问题（换行、缺字、分页）与支付业务毫无关系，
因此 `pkg/receipt` 只认识一个与业务无关的 `Document`，
装配它是 `payment_receipt.go` 的事 —— 混在一起会让两边都难改。
