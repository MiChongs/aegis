# Aegis — AI 上下文索引

> 更新时间：2026-03-21 | 项目语言：Go 1.26 + TypeScript

## 项目概览

**Aegis** 是一套生产级多租户用户系统平台，提供：
- 完整的用户认证 / 授权 / OAuth2 / 多因子 / 会话管理
- 多应用（App）隔离，每个 App 独立用户库
- 积分、签到、等级、通知、存储等增值能力
- 管理后台 API + 管理前端（aegis-console）

## 架构总览

```mermaid
graph TD
  subgraph cmd["入口 (cmd/)"]
    API["cmd/api — API Only"]
    Server["cmd/server — Unified (API+Worker)"]
    Worker["cmd/worker — Worker Only"]
  end

  subgraph core["后端核心 (internal/)"]
    Bootstrap["bootstrap — 依赖组装 & 应用生命周期"]
    Config["config — 配置加载 (Viper/.env)"]
    DB["db — 连接层 (Postgres/Redis/NATS/MySQL)"]
    Domain["domain — 领域类型 (admin/auth/user/app/...)"]
    Event["event — NATS 事件主题 & 发布者"]
    Middleware["middleware — Gin 中间件栈"]
    Repository["repository — 数据访问层"]
    Service["service — 业务逻辑服务 (20+)"]
    Transport["transport/http — Gin 路由 & 处理器 & DTO"]
  end

  subgraph infra["基础设施"]
    PG[("PostgreSQL")]
    Redis[("Redis")]
    NATS[("NATS JetStream")]
    MySQL[("Legacy MySQL")]
    GeoIP[("IP 归属地接口<br/>美团 / 宝塔 / UAPIs")]
  end

  subgraph pkg["共享包 (pkg/)"]
    Errors["errors"]
    Logger["logger (Zap)"]
    Response["response (HTTP)"]
    Tracing["tracing (OpenTelemetry)"]
    Egress["egress (出海代理网关)"]
  end

  subgraph console["前端 (aegis-console/)"]
    NextApp["Next.js 16 + React 19 + Tailwind CSS 4"]
  end

  Server --> Bootstrap
  API --> Bootstrap
  Worker --> Bootstrap
  Bootstrap --> Config
  Bootstrap --> DB
  Bootstrap --> Service
  Bootstrap --> Middleware
  Bootstrap --> Transport
  Service --> Repository
  Service --> Event
  Repository --> PG
  Repository --> Redis
  Repository --> MySQL
  DB --> PG & Redis & NATS & MySQL
  Service --> GeoIP
  Service --> Egress
  Egress --> Overseas[(境外 API<br/>Stripe / Google / S3 …)]
  Transport --> Service
  console --> Transport
```

## 模块索引

| 路径 | 说明 | 详细文档 |
|---|---|---|
| `cmd/` | 三个可执行入口 | — |
| `internal/bootstrap/` | 应用启动 & CLI 命令 | [CLAUDE.md](internal/bootstrap/CLAUDE.md) |
| `internal/config/` | 配置结构 & 加载 | [CLAUDE.md](internal/config/CLAUDE.md) |
| `internal/db/` | 数据库/中间件连接 | — |
| `internal/authz/` | **授权引擎**：Casbin 模型 + 权限词汇 + 内置角色 + 路由规则表 + 策略存储 | [CLAUDE.md](internal/authz/CLAUDE.md) |
| `internal/domain/` | 所有领域类型定义 | [CLAUDE.md](internal/domain/CLAUDE.md) |
| `internal/domain/organization/` | **组织架构**：租户边界，组织、部门、岗位、角色代码与工号由数据库自动生成；有效权限 = 平台级（`org:*` 对全部组织生效）+ 全组织 + 部门范围三层，服务端与控制台读同一份；六类动作可配审批，预检后提交、通过后自动执行 | [docs](docs/organization.md) |
| `internal/domain/appfunction/` | **远程函数能力目录**：能力键 / 风险档 / TS 声明 / 内置模板，一份目录同时驱动服务端校验、SDK 绑定、控制台勾选框与编辑器提示；另有入参契约（JSON Schema → TypeScript）的唯一转换实现 | [docs](docs/app-functions.md) |
| `internal/event/` | NATS 事件主题常量 | — |
| `internal/middleware/` | Gin 中间件（防火墙/认证/加密/限流） | [CLAUDE.md](internal/middleware/CLAUDE.md) |
| `internal/repository/` | Postgres / Redis / LegacyMySQL 数据访问 | [CLAUDE.md](internal/repository/CLAUDE.md) |
| `internal/service/` | 所有业务逻辑服务 | [CLAUDE.md](internal/service/CLAUDE.md) |
| `internal/transport/http/` | Gin 路由、Handler、DTO、OpenAPI | [CLAUDE.md](internal/transport/http/CLAUDE.md) |
| **工作台待处理** | 概览页把各业务里等着管理员动手的 23 类队列（工单、反馈、短号、待履约订单、退款异常、商城发放与赠送审核、抽奖发奖、物品发放、推广审核、等级奖励、封禁申诉、注销审核、风控复核、崩溃问题、治理申诉与整改、角色申请、站点审核、部门邀请、组织审批）汇到一处：每类按「处理」权限点经生效权限集算可见应用，计数与目标页筛选同一口径，带按应用分布与最久的 5 条；一类取数失败只标记这一类 | [docs](docs/dashboard-attention.md) |
| **平台治理** | 全站应用的冻结 / 封禁 / 限制（超管与平台管理员）；一次违规按案件办理：立案取证、整改通知（逾期自动升级）、处置（可预约）、申诉（多轮对话、部分通过、二级复审、处理时限）、结案记分与信用分、关注标签、异常信号、治理策略 | [docs](docs/platform-governance.md) |
| `pkg/clientip/` | **真实客户端 IP**：受信代理网段 + 平台探测 + 转发链判定 | [docs](docs/client-ip.md) |
| `pkg/egress/` | **出海代理网关**：域名后缀路由 + 多协议端点 + 健康检查 | [docs](docs/egress-gateway.md) |
| **发布中心** | 应用版本发布：多安装包、渠道、可见范围与定时发布；定向 = 基本条件 + 规则树 + 可复用人群，灰度按万分位稳定分桶、可分阶段自动放量（手动调整比例即停用计划），失败率越线自动暂停。检测、模拟与受众预估同一份纯函数判定，走内存快照不查库（Redis 广播失效）；漏斗计数内存聚合约 5 秒落库、关机写完；发布前检查、操作历史、客户端分布 | [docs](docs/releases.md) |
| `pkg/pkginspect/` | **安装包解析**：APK / AAB / APKS·XAPK·APKM / HAP 与 HarmonyOS .app / IPA / EXE / MSI / MSIX·APPX 与合包 / macOS pkg 与 zip / deb / rpm / AppImage / wgt 的包名、版本、架构、最低系统、图标与签名证书（各格式能读到的项见支持矩阵），发布中心读取外部下载地址时使用，与控制台的浏览器端解析器同一套规则 | [docs](docs/releases.md#安装包解析) |
| `pkg/httpserve/` | **HTTPS + HTTP/3（QUIC）**：自己终止 TLS 时同端口号 TCP/UDP 双监听、Alt-Svc 宣告、证书热加载 / ACME、0-RTT 非幂等请求回 425；CDN 后面不必开 | [docs](docs/http3.md) |
| `pkg/banner/` | **启动横幅渲染引擎**：FIGlet 艺术字 + 明细表格 + 终端能力降级 | [bootstrap](internal/bootstrap/CLAUDE.md#启动横幅) |
| `pkg/montecarlo/` | **可复现的并行蒙特卡洛框架**：每次重复实验一条只由（种子，序号）决定的随机流，并行执行、按序号合并（同一个种子在几个核上都是逐字节相同的结果），内存有界、panic 变错误；配套可合并的统计件（Welford 均值方差与 Student t 置信区间、整数直方图、DDSketch 分位数、Wilson 区间）。抽奖的大规模推演建在它上面 | [docs](docs/lottery.md#大规模推演) |
| `pkg/routetable/` | **路由清单渲染**：分组表格 / 树形 / Markdown / CSV / HTML / JSON，宽度自适应 | [transport/http](internal/transport/http/CLAUDE.md#路由清单与分组规则) |
| `pkg/gifcaptcha/` | **动态图片验证码**：逐帧动画 GIF（字形位移/旋转/变色 + 漂移噪点 + 干扰线 + 水波扭曲），纯 Go、字体内嵌 | [service](internal/service/CLAUDE.md#动态图片验证码gifcaptcha) |
| **邮件系统** | 平台级 + 应用级两种作用域，十档服务商（SMTP / Cloud Mail / Zeabur / AWS SES / Resend / SendGrid / Mailgun / Postmark / 阿里云 / 腾讯云）一律优先官方 SDK；Cloud Mail 通道还能在控制台「邮局」里直接管收件箱、邮箱账号、用户与注册码；服务商目录自述驱动服务端校验与控制台表单 | [docs](docs/email.md) |
| **头像服务** | 地址**永久**不失效（编码的是「谁」不是「哪个对象」）+ EXIF 纠正 / 多尺寸 / blurhash + 服务端自绘默认头像 | [docs](docs/avatar.md) |
| **地图底图** | 13 家供应商自述式目录，默认档跟随**浏览器语言**（简体中文走境内、其余走全球）；GCJ-02 底图在瓦片管线里纠偏，业务坐标恒为 WGS-84 | [aegis-console](aegis-console/CLAUDE.md#地图底图多供应商--跟随浏览器语言) |
| `pkg/receipt/` | **支付凭证 PDF**：10 语言 A4 排版，中日韩字体内嵌（与系统无关），账号邮箱脱敏、不含平台内部信息 | [docs](docs/payment-receipt.md) |
| **财务报表与对账** | 交易中心的报表、导出与对账：现金口径收支表与权责口径收入确认表（余额支付不重复计收款，花掉本金才确认收入），渠道费率 / 税率 / 月度目标可配，按币种分开算、金额用整数「分」；对比期、付费用户分层与集中度、付款时段、异常波动、净收入预测。页面与 Excel（excelize：公式 + 原生图表）/ CSV / PDF 用同一份 `Report`；计算在 `financeengine`（不碰库）、排版在 `financebook`。账务自查 11 项，另可上传渠道账单逐笔比对。导出单独权限 `app:commerce:export` | [docs](docs/finance.md) |
| **交易与凭证** | 订单与钱包流水**两类主体**都能出凭证；同一笔钱只出一份（挂着订单的流水由订单出具） | [docs](docs/payment-receipt.md#两类凭证主体) |
| **会员与试用** | 会员判定收成一个入口（是不是会员 / 还剩多久 / 是不是**试用** / 试用还能不能领）；试用是套餐的一种，一人一次由唯一约束保证。功能权益**跟随套餐当前配置**（改套餐即对在期会员生效，含降级），退款冲正与扣减会让对应那段会员期不再算数 | [service](internal/service/CLAUDE.md#权益跟随套餐会员段segmentgo--vip_segment_repositorygo) |
| **会员权益折算** | 「已拥有」只有一个判据（`vip.Holdings`）。永久会员收到已包含的会员 / 功能时按应用策略折成积分、不记会员段；**开通永久时**被覆盖的限时会员、限时功能解锁、功能时长、免广告时长按剩余时间折成积分并结束（后面没被覆盖的段前移）；取消永久 / 退款时还回并收回积分。策略、记录、发放预览都有接口 | [docs](docs/vip-conversion.md) |
| **会员档位** | 权益只属于档位，套餐只是售卖规格；每段会员期记档位、按档位当前功能算，删套餐 / 重新上架不影响会员。不挂套餐的永久会员归入应用的永久档位；删档位须指定迁往。解析唯一入口 `resolveGrantTierTx` | [docs](docs/vip-tiers.md) |
| **存储中心** | 十七家提供商（含 Cloudflare R2，S3 与 R2 共用 aws-sdk-go-v2 内核；OpenList、中国移动云盘、123 云盘、阿里云盘等网盘）；下载可代理转发、302 跳转到真实链接或直接用公开地址；**存储池**按优先级 / 轮询 / 权重 / 最少占用选成员，满了或出错自动换成员，失败指数退避 + 后台探活恢复；读取支持迁移后的转向与池内回退；跨存储迁移断点续传；上传规则、CDN 防盗链、永久删除真删对象 | [docs](docs/storage.md) |
| **用户云存储** | 每个用户一块私有空间，按「命名空间 / 键」存任意文档；内容走应用的存储配置（各家提供商通用），库里只存索引与账目。修订号乐观并发、修订可回滚、删除先进回收站；配额计入全部留存修订，管理员可逐人覆盖与冻结 | [docs](docs/cloud-storage.md) |
| **激励广告** | 看完激励视频按场景发会员 / 积分 / 经验 / 抽奖次数。平台回调验签（`sha256(securityKey:transId)`）与客户端上报靠 `transId` 对上，默认**两方到齐才发**；限额与冷却在锁住用户行后判定，`UNIQUE(appid, trans_id)` 兜底一次一发。送出的会员带场景的**会员权益**（功能、是否免广告），跟随场景当前配置 | [docs](docs/rewarded-ads.md) |
| **广告服务策略** | 是否同意广告服务记在**账号**上：拒绝或未选择的用户只有应用配置的**基础服务**，有效会员可免除；条款版本只升不降，调高即全员重新选择。未登录时客户端记本机、登录后 `ifAbsent` 同步；开屏广告逐次记录并挂到账号上，`eventId` 去重、按账号/设备频控 | [docs](docs/ad-policy.md) |
| **广告数据** | 开屏与激励视频的每一次尝试一条事件（`app_ad_events`）：客户端只报事实（填充 / 展示 / 点击 / 播完 / 奖励 / 失败阶段 / 耗时 / 网络与 eCPM），结局由 `adevent.Classify` 一处判定；记录按自带的带签名广告用户标识挂到**发生时**的账号上。看板给填充率、展示率、点击率、正常播放率、跳过率、奖励达成率、到账率（按 `transId` 对上观看记录）、失败原因、时长分布、预估收益、环比与九个维度的分组 | [docs](docs/ad-metrics.md) |
| **崩溃报告** | 客户端在崩溃屏上经用户**逐份同意**后免登录上报一份纯文本报告（`POST /crash-reports`，带令牌时挂账号）：`reportId` 应用内去重、重传返回原来那条；同一设备 / 同一 IP 各自每小时 20 份（数库，重传不吃额度）；记客户端 IP、本地 GeoIP 位置与设备请求头。管理端按应用列表筛选、看正文、标记已处理、删除 | [docs](docs/crash-reports.md) |
| **OAuth2 授权服务器** | Ory Hydra 承载协议，Aegis 做 login / consent / logout provider：客户端按应用绑定（`owner=aegis-app:<id>`），`sub` 即对外用户 ID；登录页复用网关登录关卡，令牌钩子在每次签发与刷新时重判账号与应用状态；compose 的 `oauth2` profile 部署 | [docs](docs/oauth2-provider.md) |
| **卡密** | 一张卡两种形态：**授权卡**（卡即登录凭证，绑设备、有授权期、可自助解绑）与**兑换卡**（一卡一用或多人各用一次的活动码）。九档权益由目录驱动（含功能解锁、续费卡），每人限兑 / 领取对象 / 生效时间，导入、补发、提卡、统计；每人恰好一次由四道保证叠出来，输错卡密按账号与 IP 锁定 | [docs](docs/card-key.md) |
| **账号初始化与多标识登录** | 第三方 / 短信 / 卡密快速登录建的号登录后引导补设用户名与密码（应用策略：建号方式、要求项、首次弹窗之后横幅、横幅静默时长）；密码登录按接入策略 identifiers 认账号名 / 用户 ID / 邮箱 / 手机号，共享邮箱按密码区分；管理端改用户名与要求重新设置 | [docs](docs/account-setup.md) |
| **自动签到** | 开放策略（管理员：不开放 / 所有用户 / 会员 / 永久会员 / 持有指定功能）与个人设置（用户：开关、时刻、重试、通知）两层分开；资格判定一个纯函数四处共用，到点失去资格即暂停并通知、资格恢复自动续上。首次取用户信息时各类个人设置默认值落库 | [docs](docs/auto-sign.md) |
| **功能时长** | 按实际使用的秒数计量的功能权益（如非会员看激励广告换「在线听歌 60 分钟」）：客户端**先租后用**（每次 ≤ 600 秒，先从余额扣走），停用时结算退回没用完的；租约 2 小时过期、过期不退；会员或已拥有该功能免扣。发放只来自激励广告的 `feature_minutes` 权益 | [docs](docs/feature-time.md) |
| **积分商城** | 用积分兑换会员、**功能解锁**、经验、余额、抽奖次数与人工发放的权益。功能解锁是与会员段并列的第三条线：只往 `features` 里加东西、不让人成为会员。可兑换判定是一个纯函数，列表上「为什么灰着」与兑换失败的错误码同一套判据；兑换单事务（锁用户 → 锁商品）、`requestId` 幂等。**赠好友**：`delivery=gift` 的商品选人后同一事务扣积分、发给对方，带可配风控（新号、同设备 / 网络、频次与额度、风险决策平台）、审核队列与撤销追回 | [docs](docs/points-store.md) · [赠好友](docs/points-store-gift.md) |
| **有效反馈奖励** | 管理员在服务台给被采纳的意见反馈发积分：按应用的策略（默认关闭；按分类预填建议值、单条 / 每用户每日 / 每月上限），能处理这条反馈且有该应用积分调整权限才能发；一张反馈只发一次（重复点击原样返回、部分唯一索引兜底），积分流水 + 时间线一个事务、提交后发站内信；撤回扣回积分（余额不足整笔拒绝或扣到 0 记差额）、全程留档；用户侧反馈详情与列表带 `reward` | [docs](docs/feedback-rewards.md) |
| **新功能提议** | 反馈分类开「公开提议」后，用户提交的反馈同时公开给同应用的用户投「想要 / 不想要」7 天，提议人自动想要；期满想要多进「待做」，否则不再公开，标为已解决即「已上线」；阶段由状态、票数与截止时刻算出不落库（Go 与 SQL 两份规则由集成测试核对）；投票中只给参与人数；管理端提议列表带各阶段计数，详情带票数 | [docs](docs/feedback-proposals.md) |
| **抽奖** | 九宫格 / 转盘活动，次数三种来源：每日免费、抽奖次数余额（看激励视频的场景发次数，平台回调验过才算）、积分；连续 N 次未中必中的保底。抽中什么只在服务端一个事务里决定并到账（锁用户 → 判次数 → 扣次数 → 加权随机 / 保底 → 条件扣库存 → 发奖），`requestId` 幂等；奖品目录与积分商城同构、与发放分支双向钉死，用户端带公示概率。**计算引擎**（只算不写）：精确分析（马尔可夫链平稳分布给出含保底的综合概率、每抽价值、各奖品多少抽能出）、奖盘求解（给定综合中奖率 / 成本 / 某一格的概率，I-投影 + Broyden 反解权重）、大规模推演（各人群混在一起连续抽若干天、共享库存与预算、多个平行世界并行演、每个指标带置信区间，落库的异步任务）；每次抽样的随机种子随方案落库，审计逐笔复算 | [docs](docs/lottery.md#计算引擎) |
| **物品发放** | 运营在画布上编排规则（触发器 → 目标人群 / 条件 / 时间窗口 / 随机分流 / 频次限额 → 发放物品 / 随机礼包 → 站内信），手动、Cron 定时或在注册 / 登录 / 签到 / 支付时实时执行；全站 14 种物品逐档走各账本的事务内入口（会员折算、抽奖次数批次、排行榜分类照常生效）。判定是一个纯函数，预演与执行同一份；单人发放一个事务、幂等键防重、失败整笔回滚留记录可重试；批量执行按游标分批、可取消、重启后接管 | [docs](docs/item-grant.md) |
| **个性装扮** | 头像框、资料卡背景、昵称样式、勋章：外观是服务端下发的**设计稿**（图层 + 关键帧 + 确定性粒子 + 素材），控制台设计器编辑、发布成版本、客户端按设计稿实时绘制，不内置任何装扮。持有与功能解锁同构（限时顺延、永久无终点），积分商城 / 抽奖 / 卡密 / 物品发放（含等级奖励）/ 邀请（含排行榜、推广）/ 管理员授予都走 `grantCosmeticTx`；能不能戴只有 `cosmetic.Eligibility` 一个判据，佩戴时与读取时各判一次，过期 / 下架 / 会员到期后佩戴行不必清理。排行榜行内带装扮（匿名不带） | [docs](docs/cosmetics.md) |
| **邀请** | 个人码（一人一个、格式可配、可自定义）与活动码（渠道 / 推广、覆盖奖励、限次数与有效期）；注册时或注册后限时（默认 72 小时）填写，被邀请人、邀请人与阶梯奖励各自可配，邀请人奖励可等被邀请人签满 N 天再发。能不能填写是一个纯函数，填写单事务按 ID 升序锁双方 | [docs](docs/invite.md) |
| **推广活动** | 一期活动两项任务：活动期间邀请满 N 人自己领档位奖励（人数按时间段数邀请关系）；在允许的平台（默认公众号、小红书、酷安）发文提交链接，审核通过发奖。抖音系平台写死禁止。判定是纯函数，领取与提交锁用户行 | [docs](docs/promo.md) |
| **优惠券与优惠活动** | 券（模板 → 用户券：立减 / 折扣、门槛、范围、叠加、固定或领取后有效期、库存与每人限领、领券中心、退款返还）与活动（限时折扣 / 满减 / 支付返券返积分；人群、时段、每人与总次数、预算）。定价是 `coupon.PriceQuote` 一个纯函数：最多一个价格活动 + 一张券，按用户少付的钱选最优，试算与下单同一口径；下单时锁用户 → 预占名额与预算 → 占用券 → 写订单同一事务，付款后核销与返券（幂等），过期 15 分钟释放，全额退款按设置返还、收回返利。卡密、积分商城、抽奖、物品发放、邀请（含排行榜、推广）都能发券（`grantCouponTx`） | [docs](docs/coupons.md) |
| **积分排行榜** | 总榜 / 日榜 / ISO 周榜 / 月榜（另可开经验榜、等级榜）：`RANK()` 并列名次、只展示前 topLimit 名、`me` 实时算；周期榜只算「获得」的积分（退回、排行榜奖励不计，管理员调整可配），分类目录与全部写入方双向钉死。接口永不返回原始账号（昵称或脱敏）、可匿名上榜、管理员可移出；周期到期由 API 进程后台循环结算成快照（ON CONFLICT 抢占）并按名次档位发奖（复用邀请的权益目录，SKIP LOCKED 一人一事务、可重试） | [docs](docs/leaderboard.md) |
| **在线用户** | 在线有两种来源：实时连接（`/api/ws`），以及没有接实时的客户端按带登录态的接口请求推断（`PRESENCE_HTTP_*`，默认 5 分钟窗口）；同一台设备只算一次，连上实时后由实时连接接管，令牌失效即下线。控制台经一条加密 WebSocket 收快照、地理分布、动态与曲线，实时地图、跨应用搜索筛选、强制下线；推送只发给有实时连接的人 | [docs](docs/online-live.md) |
| **用户消息中心** | 应用用户站内信：六个分类（type 推分类，单一事实源 + 源码扫描钉死写入点）、跳转动作（路由键白名单 / https 链接）、配图与过期时间；列表 / 详情 / summary / 标已读未读 / 批量删除 / 按分类已读与清空，写操作都带回分类未读；按分类的提醒偏好（账号安全不可关）。一切写入只走 `NotificationService.Deliver`，新消息、已读、删除经 `/api/ws` 实时推到用户全部设备。管理员群发是**群发任务**：一键全站 / 指定用户 / 条件筛选（会员、注册、活跃与沉默、等级、平台、关键词、排除、上限），可定时、取消、撤回；任意实例 SKIP LOCKED 认领，每批 2000 人一条语句写入、同一事务推进游标，中断后接着发、唯一索引防重；缓存每人一个哈希键（失效是 DEL 不是 SCAN），事件只推在线的人 | [docs](docs/notification-center.md) |
| **地理风控** | 风控平台的一部分：区域（多边形 / 圆形 / 行政区）、访问规则（地区 / ASN / 运营商 / 区域，主服务防火墙对每个请求判定）、异地登录判定（登录地理画像在 Redis Cluster，不可能旅行 / 新国家 / 新省份 / 远离常住地进 `geo.*`）整份发布到 etcd，三处共用 `services/risk/geopolicy`；位置来自离线的 netgeo（ip2region + GeoNames 代表坐标） | [docs](docs/risk-geo.md) |
| **风控开关与两级权限** | 平台、应用各一份：总开关 + 六个模块（场景决策、自动处置、注册准入、地理访问、营销风控、行为分析），应用还能逐场景关闭；**应用总开关关闭后该应用的风控全部不生效**。判定只有 `services/risk/control` 的 `Resolve` 一个纯函数，主服务、risk-decision、risk-ingest 读同一份快照。平台 `system:risk:*` 与应用 `app:risk:*` / `app:user:risk:*` 两套权限点、两组接口，不要求超级管理员 | [docs](docs/risk-center.md#风控开关) |
| **风控中心** | 名单（黑 / 白 / 观察，十种对象）→ 规则（按应用与场景生效、八个维度汇总得分、观察模式、强制处置）→ 分数策略分层（应用优先）→ 执行（账号封禁、设备与 IP 黑名单、防火墙）。十二个业务场景经 `Guard` 统一接入，验证码处置走 40015 加验；规则模板一键装；规则 / 策略 / 名单在内存快照里，评估不查库 | [docs](docs/risk-center.md) |
| **音乐个性化** | 独立微服务 `services/music`（music-rec / music-ingest / music-trainer）：客户端行为事件经主服务校验后进 JetStream（`MUSIC` 流，全部确认才回 200、事件 ID 去重），落 ClickHouse 与 Redis 实时状态；隐式 ALS + ItemCF + 热度训练、离线评估胜过热度基线才自动发布；推荐（为你推荐 / 每日 / 电台 / 相似）、听歌画像、清除数据经 Connect，控制台 `/api/admin/apps/:appkey/music/*` 反代到 music-rec；第二期加实时折入、逻辑回归精排、续播 / 雷达 / 风格歌单 / 歌手场景、偏好与不喜欢撤销、听歌报告、热搜与重排、导出、运营干预规则、A/B 实验 | [docs](docs/music-personalization.md)、[第二期](docs/music-personalization-2.md) |
| **登录设备数控制** | 总数 / 终端类别（手机·电脑·网页）/ 会员档位 / 单人例外 / 新设备频率 / 同设备顶替多维叠加；超限自动下线最早或最久未活动的、拒绝，或让用户选择（登录结果带 `deviceLimit`、凭证完成登录）。按刷新令牌族聚合再按设备 Key 合并，被挤下线的令牌报 40130；唯一执行点 `issueSession`，判定是 `devicelimit.Plan` 纯函数 | [docs](docs/device-limit.md) |
| **注册准入（IP 与设备）** | 地址与设备两条互补的线：同一设备、同一地址下的不同设备（群控）、同一设备换的不同地址（代理池）与地址（IPv6 按 /64 聚合）/ 网段 / 属地 / 整个应用分别配滑动窗口或累计配额，超限拒绝、加验（40015）或观察；地址与设备名单合并判定、设备标识质量检查、两侧各自的屡犯指数递增惩罚期、EWMA 注册突增检测（突增时收紧全部配额）、运营商与属地限制、观察模式。一个 Lua 脚本原子地数完全部规则、都没超才占位（并发不超额），建号成功确认、失败归还；四条建号路径共用 `RegisterIPService.Admit`，判定是 `regip.Decide` 纯函数；名单是内存 IPSet 快照，台账与记录多协程批量写 | [docs](docs/register-ip.md) |
| **对外用户 ID** | 每个用户一个随机 16 位数字（`users.public_id`）：建号由列默认值发放、触发器禁止改号、删号退役永不复用。用户端与第三方看到的 `id` / `userId` / `sub` / 头像与广告令牌都是它，主键只在服务端与管理端；调用者自己的 ID 由响应层统一改写，别人的 ID 在各接口显式换算 | [docs](docs/user-public-id.md) |
| **用户号码** | 对外 ID 之上的第二层：每个应用一套、1–12 位**数字串**（首位可以是 0，`"007"` 与 `"7"` 是两个号，接口里恒为字符串；零字头由应用 `leadingZero` 开放 / 只许管理员指定 / 关闭；1–4 位短号由应用开放、按规则授权）、**可以更换**的展示号码（`users.number` TEXT，建号触发器按应用默认位数发首位非 0 的普通号、存量回填）。号码按规律自动分五级（普通 / 精品 / 稀有 / 传说 / 至尊，规律可按应用调级或停用）；改号卡、四级靓号券、摇号次数三种权益经物品发放、等级、卡密、积分商城、抽奖、邀请、排行榜、推广、激励广告九个渠道发放（`grantNumberRewardTx`）；摇号按乘过**号运**（每日运气 + 至尊加成）的权重造候选号并锁定；冷却、旧号冻结（原主人免费换回）、保留号、管理员指定与回滚。令牌与第三方关联不挂在号码上，换号不让任何东西失效。**号码规则**（会员档位的号码尾数档位）：有序规则 = 匹配器（位数 / 内置规律 / 尾号 / 开头 / 包含 / 模板 / 生日 / 正则）+ 等级覆盖 + 按受众（非会员 / 会员 / 永久 / 某档位）的自选、摇号与花费 + 独占 + 保留策略；判定只有 `Settings.Judge` 一个纯函数，失去资格后由巡检按宽限期收回；规则编出的 Postgres 正则让默认号避开独占号 | [docs](docs/user-number.md) |
| **账号注销** | 立即注销 / 冷静期注销（1–180 天）/ 可选人工审核；验证为密码、邮箱码、短信码任选其一（开了两步验证再加动态码），换绑 72 小时内的联系方式不算；前置条件（封禁、待支付订单、退款、余额、会员、积分）逐项 off / warn / block；到期由 API 进程后台循环 SKIP LOCKED 认领执行，硬删除并按配置写墓碑限制重新注册；冷静期内登录可配置为自动撤销 | [docs](docs/account-deletion.md) |
| **安全要素** | 两步验证、恢复码、Passkey、第三方登录的查看、解除与重置：用户自助时开了两步验证就要带动态码或恢复码再验证，可凭旧码重新绑定验证器；管理员按要素或一次多项解除（`app:user:security`），先校验再改动（无密码账号解除全部第三方登录要强制），可同时下线会话，默认发站内信写明原因 | [docs](docs/security-factors.md) |
| **AI 中转网关** | 应用的终端用户凭自己的 `sk-ag-` 密钥（或访问令牌）调 `/api/ai/v1` 的 OpenAI / Anthropic 兼容面（对话、嵌入、图像、语音、重排），按模型价格 × 会员与等级倍率，从免费额度、会员额度、赠送额度、积分、余额里按顺序扣。调用前**暂扣不写流水**、成功后各来源只写一条消费流水、**失败整笔放回不扣费**；积分与余额零头累计凑整，结算永不超过暂扣，超出部分从实时余额补、补不上记 shortfall | [docs](docs/ai-gateway.md) |
| **MCP 密钥与 MCP 服务** | 管理员给 AI 助手签发长期凭证（`aegis_mcp_` 前缀，只存摘要）：能做的是**签发人此刻的权限 ∩ 密钥范围**（权限点含 `组:*`、应用、只读、来源 IP、每分钟次数），范围判定落在 `Authorize` 第一道、超管密钥同样受约束；密钥管理只接受控制台会话。`mcp/` 是 Rust MCP 服务（官方 SDK rmcp，stdio / Streamable HTTP，HTTP 模式按请求头分密钥）：32 个领域模块 778 个带类型工具（用户、流水、会员、抽奖、商城、卡密、风控、注册准入、工单……），通用层经 `/api/admin/mcp/endpoints` + `/openapi.json` 覆盖其余全部管理端接口；`--read-only`、`--modules`、`--tool-search` 按需裁剪。支持 MCP Events（轮询、推送流、Webhook），事件由业务表触发器在同一事务写入 `admin_events`，经 `/api/admin/mcp/events` 按游标提供 | [docs](docs/mcp.md)、[事件](docs/mcp-events.md) |
| **远程函数** | 接入方把自定义 API 逻辑放进服务端 JS 沙箱；**试跑读真写假**、版本正文取得回、能力/闸门/配置随时可改；**发布前静态门禁**说出「第几行缺哪项能力」；**入参契约**一份 JSON Schema 同时驱动调用校验、试跑补全与 `ctx.input` 的类型 | [docs](docs/app-functions.md) |
| **服务端会员校验** | 接入方后端用应用密钥直接问「这个用户是不是会员」，可细到**功能标识**（`export` / `ai.chat`）；套餐改名不影响判定 | [service](internal/service/CLAUDE.md#服务端会员校验与功能标识) |
| `pkg/i18n/` | **通用国际化**：语言协商 + CLDR 复数 + 定点金额/日期格式化 | [docs](docs/payment-receipt.md#语言协商) |
| `pkg/fontkit/` | **字体归一化**：TTC 拆分成独立 sfnt + 字符覆盖度查询 | [docs](docs/payment-receipt.md#中日韩字体) |
| `pkg/` | 共享工具包（errors/logger/response/tracing） | — |
| `migrations/postgres/` | 顺序 SQL 迁移文件（000001–000082） | — |
| `sql/queries/` | **sqlc 查询源**：迁移目录即 schema，可空性由生成器算出（含 LEFT JOIN 污染的那些列），产物落 `internal/repository/postgres/sqlcgen` | [docs](docs/sqlc.md) |
| `scripts/docsgen/` | **OpenAPI 请求模型生成器**：运行时路由表 × `x/tools` 静态分析，推出每条路由的请求类型。gin 的 handler 签名擦掉了类型，没有哪个 OpenAPI 库能代劳 | [transport/http](internal/transport/http/CLAUDE.md#第-1-层为什么必须由生成器产出) |
| `sdk/kotlin/` | **官方 Kotlin/Java 客户端**：三档 transport 适配器 + 全量 API，Android 与 JVM 服务端共用 | [README](sdk/kotlin/README.md) |
| `aegis-console/` | Next.js 管理前端 | [CLAUDE.md](aegis-console/CLAUDE.md) |

## 开发命令

### 后端

```bash
# 启动（Unified 模式：API + Worker，推荐）
go run ./cmd/server

# 仅 API 服务
go run ./cmd/api

# 仅 Worker
go run ./cmd/worker

# 数据库迁移（顺序执行 migrations/postgres/*.up.sql）
go run ./cmd/server migrate

# 导出 OpenAPI 规范
go run ./cmd/server openapi docs/openapi.json

# 重新生成「路由 → 请求模型」映射表（改了 handler 的请求绑定后必须跑，产物要提交）
go generate ./internal/transport/http/
go run ./scripts/docsgen -check   # CI 跑的就是这条：产物过期即失败

# 导出 Postman 集合
go run ./cmd/server postman

# 路由清单（不连数据库，生产机器上也能安全跑一次）
go run ./cmd/server routes
go run ./cmd/server routes --format tree --group 管理端
go run ./cmd/server routes --format json --out docs/routes.json
go run ./cmd/server routes --method post,delete --path /platform

# 遗留用户迁移（需配置 LEGACY_MYSQL_DSN）
go run ./cmd/server sync-legacy-user <user_id>
go run ./cmd/server sync-legacy-batch [lastID] [limit]

# 旧 Node.js 系统 mysqldump 文件直导（无需 MySQL 实例；统一密码 + 指定应用，详见 docs/import-nodejs-dump.md）
go run ./cmd/server import-dump <dump.sql> --appid <id> --password <统一密码> [--dry-run]

# 运行测试
go test ./...
```

#### sqlc（从迁移文件生成类型安全的查询代码）

```bash
sqlc generate   # 改了 migrations/ 或 sql/queries/ 之后必须跑，产物要一起提交
sqlc vet        # 按 sqlc.yaml 的规则检查每条查询（不连库）
sqlc diff       # 产物是否与当前 schema/queries 一致；CI 跑的就是 vet + diff
```

版本钉在 `1.31.1`（与 CI 一致，浮动版本会让 `diff` 随机变红）：
`scoop install sqlc` / `brew install sqlc` / [Releases](https://github.com/sqlc-dev/sqlc/releases/tag/v1.31.1)。
定位是**渐进接管**：新查询优先写成 `.sql`，存量手写 pgx 保持原样，
两者共用同一个连接池。详见 [docs/sqlc.md](docs/sqlc.md)。

### 前端（aegis-console）

```bash
cd aegis-console
bun run dev         # 开发服务器
bun run build       # 生产构建 = tsc --noEmit && next build（类型检查已从 next build 内部前移）
bun run typecheck   # 类型检查（TS 7 原生编译器）
bun run lint        # ESLint
```

### 容器构建

```bash
# 后端（BuildKit cache mount 持有 GOMODCACHE + GOCACHE，改一个包不再全量重编 1800+ 个）
docker build -f deploy/docker/Dockerfile -t aegis-server .

# 前端（构建上下文是 aegis-console/，后端地址是构建期烘死的，必须传且必须是内网地址）
docker build -f deploy/docker/console.Dockerfile \
  --build-arg AEGIS_API_BACKEND=http://aegis-server:8088 \
  -t aegis-console aegis-console
```

前端镜像的两条硬约束（漏一条都是「容器起得来但功能静默失准」）见
[aegis-console/CLAUDE.md](aegis-console/CLAUDE.md#容器镜像deploydockerconsoledockerfile)。

## 必填环境变量

| 变量 | 说明 |
|---|---|
| `JWT_SECRET` | 管理员 JWT 签名密钥，并派生用户令牌等密钥 |
| `SESSION_TOKEN_KEY` | 用户登录令牌（PASETO v4.local）密钥，空则由 `JWT_SECRET` 派生；另有 `SESSION_TOKEN_PREVIOUS_KEYS`、`SESSION_TOKEN_ACCEPT_JWT` |
| `POSTGRES_DSN` | PostgreSQL 连接串 |
| `REDIS_ADDR` | Redis 地址 |
| `NATS_URL` | NATS 连接地址 |
| `ADMIN_API_TOKEN` | 管理员 API 静态令牌 |
| `ADMIN_BOOTSTRAP_*` | 超级管理员初始账号信息 |

详见 `.env.example`，默认端口 `8088`。

可选：`EGRESS_*` —— 出海代理网关。配好端点与域名后缀规则后，平台内所有出网调用
（OAuth / 支付 / 对象存储 / GeoIP / Webhook / 邮件）按同一张路由表决定走直连还是境外线路。
关闭时全部直连，详见 [docs/egress-gateway.md](docs/egress-gateway.md)。

可选：`TRUSTED_PROXIES` / `CLIENT_IP_*` —— 真实客户端 IP 的判定方式。
**默认值（`auto` + `infra`）在 Zeabur / Kubernetes / Docker / 同机反代下开箱即用**，
站在 Cloudflare 后面时填 `TRUSTED_PROXIES=infra,cloudflare`。
限流、封禁、地理风控、审计全部建立在它算出来的地址上，判错不报错只失效，
详见 [docs/client-ip.md](docs/client-ip.md)。

可选：`DOCS_PORTAL_URL`（默认 `/developers`）—— 后端 `/docs` 的 302 目标。
文档由 aegis-console 的公开门户承载，后端只保留 `/openapi.json`；前后端分域部署时填绝对地址。

## 全局规范

- **错误响应**：统一使用 `pkg/response` 的 `response.Error()` / `response.AppError()` / `response.OK()`，禁止裸 `c.JSON`
- **对外文案**：终端用户能看到的 `message` 是正式文案，不出现令牌、会话、签名、字段名、服务商名与内部错误原文；写给用户的 429 / 5xx 文案用 `apperrors.NewPublic`。会话流程的码与文案见 `docs/session-errors.md`
- **日志**：`go.uber.org/zap` 结构化日志，生产代码禁用 `fmt.Println`
- **分层严格性**：handler → service → repository，handler 禁止直接调用 repository
- **配置注入**：所有配置通过 `internal/config.Config` 传入，禁止业务代码调用 `os.Getenv`
- **数据库事务**：复杂写操作必须使用 pgx 显式事务
- **代码注释**：使用中文（与现有代码库保持一致）
- **配置项必须有执行点**：任何可配置的开关/阈值，落库的同时必须有代码真正读它。
  只存不读的配置比没有这个配置更危险 —— 管理员会以为已经防住了。
  同一件事也不允许有两处配置入口（接入方无从判断哪个生效）。

## 平台治理（谁说了算）

除了「应用级 / 平台级」这条**配置**的作用域线，还有一条**权力**的线：
应用自治的开关，和平台强制的结论。

| | 应用自治 | 平台治理 |
|---|---|---|
| 载体 | `apps.status` / `login_status` / `register_status` | `app_governance_states` 表 |
| 谁能改 | 该应用管理员（`app:write`） | 平台级管理员（全局作用域 `platform:app:govern`） |
| 入口 | 控制台 `/apps/{appKey}` | 控制台 `/platform` |

两者是**与**的关系，且治理先判 —— 被冻结的应用把自己的 `status` 打开也没用。
之所以分表存放，正是为了让应用管理员改不动平台的结论。

六档状态 `active / restricted / frozen / suspended / banned / archived`，
七项限制（登录 / 注册 / 接口 / 支付 / 存储 / 通知 / 管理端写）**每一项都有明确执行点**，
索引见 [docs/platform-governance.md](docs/platform-governance.md#七项限制与它们的执行点)。

`/api/admin/platform/*` 全前缀恒按**全局作用域**鉴权：一旦变成应用级，
被冻结应用自己的管理员就能给自己解封。这条有测试钉住。

案件、整改通知、记分、计划治理、申诉都**不新增判定入口**：限制的生效只经 `Apply` 写状态表。
应用侧治理中心（`/api/admin/apps/:appkey/governance/` 下的写接口）豁免管理端只读闸门，
证据与申诉附件存平台存储 —— 停运的应用仍能申诉、答复整改、提交材料。

## 配置的两种作用域

| 作用域 | 存储 | 管理入口 | 判据 |
|---|---|---|---|
| 应用级 | `apps.settings` JSONB（`policy` / `passwordPolicy` / `captcha` / `transportEncryption` / `integralPerCurrency`） | 控制台 `/apps/{appKey}`，路径里的 appKey 即作用域 | 换个应用这项会不同 |
| 平台级 | `platform_settings` K/V（firewall / security / adminCaptcha / ldap / oidc / saml / branding / selfService）；邮件通道另在 `app_email_configs` 里以 `appid IS NULL` 表示 | 控制台 `/configuration`（超管，无应用选择器） | 对所有应用一视同仁 |

新增配置项先确定归属，**不要两边都放**。应用级策略的逐项执行点索引见
[internal/service/CLAUDE.md](internal/service/CLAUDE.md#应用级认证策略的执行点)。

## 授权：一个引擎，一份策略表

管理端授权此前有**两个 Casbin enforcer、两套模型、都只活在内存里**，
外加一段 250 行的路由 switch。现在只有 [internal/authz](internal/authz/CLAUDE.md)：
一份模型、一张 `authz_policies` 表、一个引擎，平台/应用/组织三种作用域靠**域**区分。

| 维度 | 取值 |
|---|---|
| 主体 | `role:<key>` / `admin:<id>` / `orgrole:<key>` / `orgrole:<orgID>:<key>` |
| 域 | 请求侧 `platform` / `app:N` / `org:N`；策略侧另可用 `*`、`app:*` |
| 权限点 | 支持结尾通配 `ticket:*` / `*` |
| 效果 | `allow` / `deny`，**显式拒绝跨主体压倒放行** |

因此这四件以前做不到的事现在都是一条策略：给某人单独加一个权限点（不建角色）、
收回某人某项能力（不动他的角色）、给**内置角色**补一项或砍一项、让角色继承角色
（`base_role` 终于有执行点）。策略落库并经 NATS 跨实例广播 —— 改一次角色，所有实例立刻生效。

两处刻意**不进策略表**，因为策略带缓存而它们要的是即时性：
「谁有哪个角色、绑在哪个应用上」（撤销必须立刻生效）与临时权限（价值就是到点失效）。

排障入口：`POST /api/admin/system/authz/explain` 回答「某人在某作用域下能不能做某事，为什么」，
返回判定用到的全部主体与命中的策略行。

## 零权限账号的出口（自助能力）

管理端 RBAC 有一个起点问题：自助注册出来的管理员**一条角色分配都没有**。
在这里给他发角色是不行的（注册是匿名入口，等于谁都能给自己弄一份授权），
所以出口只能是一类**不读写任何既有租户数据、产物只属于发起人**的动作 ——
实际上就是「建自己的第一个应用、成为它的 app_admin」。

因此这个动作**不走权限点判定**（要求 `app:write` 会造出一个死锁：
唯一能拿到权限的动作本身要求权限），闸门换成开关 + 每人配额，
执行点只有一个 `AdminService.EnsureCanCreateApp`，配置只有一处
`platform_settings` 的 `admin.self_service`。详见
[internal/service/CLAUDE.md](internal/service/CLAUDE.md#自助能力零权限账号唯一的出口)。

## 应用接入协议（App Protocol v1）

接入方只需要认识一个命名空间：`/api/v1/apps/{appKey}/*`，覆盖登录之后客户端
真正要用的**全部**能力：认证生命周期、资料与设置、二次认证与 Passkey、会话与审计、
签到 / 积分 / 排行榜、站内信、钱包 / 会员 / 支付、存储上传、工单、轮播图 / 公告 / 版本检查。

接口目录是**单一事实源**（`internal/service/auth_protocol_catalog.go`），随 `/config`
以机器可读形式下发（`operations` 带方法与鉴权要求，`errors` 带错误码与恢复动作）。
目录与真实路由由 `TestGatewayCatalogMatchesRegisteredRoutes` 双向钉死：
目录多一条 → 生成式客户端会调出 404；路由多一条 → 那个能力对生成式客户端不存在。

官方客户端：[sdk/kotlin](sdk/kotlin) —— Kotlin/JVM 纯实现，Android 与 Java 服务端共用一份产物。

认证方式由 `loginMethods` / `registerMethods` 控制，两者可选集合刻意不同：

| 方式 | 登录 | 注册 | 入口 |
|---|:--:|:--:|---|
| `password` | ✅ | ✅ | `/auth/login`、`/auth/register`（`method` 字段分流） |
| `sms` | ✅ | ✅ | 先 `/auth/sms/code` 取码，再走同两个入口 |
| `oauth` | ✅ | — | `/auth/oauth/url` + `callback`，或原生 `exchange` |
| `cardkey` | ✅ | — | `/auth/login`，卡即凭证；首次使用自动建号并绑卡 |

**卡密没有独立的注册开关** —— 卡是运营发出去的，发出去就意味着允许它建号。
再加一个开关会造出「卡有效但登不进去」这种没人解释得清的状态；要停发就停用批次或作废卡。
启用 `cardkey` 时请求必须携带设备标识，否则登录被拒（`40343`），
因为「一卡几机」的限制离开设备标识就不存在。

**第三方没有应用级注册开关** —— 能否自动建号由每个渠道自己的 `allowRegister` 决定。
在这里再加一个开关会变成两处配同一件事，接入方无从判断哪个生效。
启用 `sms` 时 `identifiers` 必须含 `phone`（`40086`）。

`/config` 与 `/auth/oauth/callback` 是仅有的两条**免包装**路径：前者是
"要读配置得先按配置包装"的死锁出口，后者由第三方重定向浏览器发起、
客户端根本没机会包装它（因此 sealed 档下回跳也是明文的，需要全链路加密请走 `exchange`）。

三档安全等级 **standard / signed / sealed** 共用同一批路径与同一份 JSON 结构，
只改变请求"怎么包装"——升档只替换一层 transport 适配器，业务代码不动：

| 等级 | 客户端要做的事 |
|---|---|
| `standard`（默认） | HTTPS + JSON。无密钥、无握手、无密码学库 |
| `signed` | 额外算一个 HMAC-SHA256 请求签名（v2，**覆盖 query string**） |
| `sealed` | 在 signed 之上再叠 Transport v2 端到端加密载荷 |

等级累加：`sealed = signed + 加密`。AEAD 只证明密文没被改过（服务端公钥公开，
谁都能造合法密文），签名才证明调用方持有 `appSecret`，两者缺一不可。

三条覆盖全部 HTTP 形状的规则（缺一条就有一类接口进不了这个命名空间）：

| 形状 | 怎么包装 |
|---|---|
| 有请求体（POST/PUT） | 密文走 body |
| 无请求体（GET/DELETE/HEAD） | 密文走 `?_payload=`，明文是真正的 query string |
| 上传（multipart） | 整个 multipart 体加密，原始类型由 `X-Aegis-Plain-Content-Type` 声明 |

**GET 不能带 body** —— HTTP 允许，但 OkHttp / URLSession / fetch 全都拒绝构造，
恰好就是 Android / iOS / Web 三端。因此无请求体的方法只能走 query。

签名 v2 比 v1 多一行原样 query。v1 只在请求没有 query 时才被接受（否则 `40176`）：
不签 query 意味着 `?page=1` 能被改成 `?page=999` 而签名照过。

**包装规格有四处真实来源，改协议必须同步**，否则控制台的「接入自检」会立刻红掉：

| 位置 | 角色 |
|---|---|
| `internal/service/auth_protocol_service.go` | 服务端校验 |
| `internal/service/auth_protocol_selftest.go` | 参考客户端实现（自检实跑，body 与 query 两条链路各跑一次） |
| `aegis-console/src/lib/integration-snippets.ts` | 给接入方抄的示例（门户与控制台共用） |
| `sdk/kotlin/.../AegisCanonical.kt` | 官方 SDK 里唯一允许拼协议字符串的地方 |

前两处与最后一处另有**逐字节互锚**的测试：`auth_protocol_canonical_test.go`
与 Kotlin 的 `AegisCanonicalTest` 断言同一批字面量。签名对不上时错误只会说「不对」，
不会说「哪一行不对」，所以这串字节必须有测试直接盯着。

完整规格见 [docs/app-integration.md](docs/app-integration.md)。
旧 `/api/auth/*` 明文命名空间由每个应用的 `allowLegacy` 开关控制，与安全等级正交。

## 技术栈

| 层 | 技术 |
|---|---|
| HTTP 框架 | Gin v1.12 |
| 主数据库 | PostgreSQL + PostGIS（pgx/v5 连接池；PostGIS 只有历史迁移 000054 用到，地理风控在风控平台，镜像见 deploy/docker/postgres/Dockerfile） |
| 缓存/会话 | Redis v9 |
| 消息队列 | NATS JetStream |
| WAF | Coraza v3 + OWASP CRS v4 |
| 权限控制 | Casbin v2 (RBAC) |
| 密码强度 | zxcvbn（trustelem 端口，猜测次数估算）+ PRECIS RFC 8265 OpaqueString（x/text，归一化与合法性）+ 自带中文语境弱口令补充表，详见 [internal/service](internal/service/CLAUDE.md#密码强度评估--zxcvbn不是字符类规则) |
| 富文本净化 | bluemonday（公告正文写入时净化，白名单放行 tiptap 的排版标签与 class，拒绝 style 与事件属性）+ html2text（提取纯文本摘要），详见 [internal/service](internal/service/CLAUDE.md#应用级内容中心app_contentgo) |
| 多云存储 | Cloudflare R2 / AWS S3（aws-sdk-go-v2）/ MinIO / RustFS / Azure Blob / Aliyun OSS / Tencent COS / Qiniu / WebDAV / OneDrive / Dropbox / Google Drive / OpenList / 中国移动云盘 / 123 云盘 / 阿里云盘 / 本地磁盘，经存储池统一调度，详见 [docs/storage.md](docs/storage.md) |
| OAuth2 | QQ / 微信 / GitHub / Google / Microsoft / 微博 |
| 支付渠道 | 17 个内置渠道，均由 `Provider.Describe()` 自描述（详见 [internal/service/CLAUDE.md](internal/service/CLAUDE.md#支付网关)）：<br>内部钱包 / 支付宝 (smartwalle) / 微信支付 (官方 wechatpay-go) / 易支付系聚合（易支付·彩虹·虎皮椒·PAYJS·码支付·V免签）/ 爱发电 / Stripe (stripe-go) / PayPal (plutov) / Paddle / Lemon Squeezy / Square / Razorpay / Coinbase Commerce |
| 邮件出口 | 十档可插拔 provider，一律优先官方 SDK：`smtp` 直连（go-mail）/ `skymail` Cloud Mail 自建邮局（REST，令牌缓存 + 发件箱对账回填状态）/ `zeabur` REST / `ses`（aws-sdk-go-v2 sesv2，Raw MIME 带附件）/ `resend`（resend-go）/ `sendgrid`（sendgrid-go）/ `mailgun`（mailgun-go v5）/ `postmark`（REST，无官方 Go SDK）/ `aliyun`（dm-20151123）/ `tencent`（tencentcloud-sdk-go ses）。配置全部落库、控制台动态表单由服务商自述驱动，详见 [docs/email.md](docs/email.md)<br>**Zeabur 平台封禁出站 SMTP 端口**，部署在其上时不能用 `smtp` 档 |
| 出海代理 | 自研网关（`pkg/egress`）：域名后缀路由 + http/https/socks5/socks5h/ssh/trojan/shadowsocks，协议实现分别来自 x/net/proxy、x/crypto/ssh、go-shadowsocks2 |
| 启动横幅 | `pkg/banner`：go-figure（FIGlet 艺术字，内嵌 148 字体）+ go-pretty（表格/着色，自带 NO_COLOR 与 Windows VT 识别）+ gopsutil（主机事实）+ go-humanize + go-isatty/x/term（终端探测） |
| 支付凭证 | `pkg/receipt`：gopdf（PDF 引擎，子集嵌入）+ 内嵌 Noto Sans 静态字体（`scripts/receiptfonts` 由可变字体生成，逐字符选字型、按需解压）+ `pkg/fontkit`（字体归一化与字符覆盖）+ `pkg/i18n`（x/text 的语言协商与 CLDR 复数）+ boombuler/barcode（矢量二维码）。10 语言、默认 en，详见 [docs](docs/payment-receipt.md) |
| 客户端 IP | realclientip-go（XFF 与 RFC 7239 Forwarded 解析 + 五种取值策略 + 随库发布的 Cloudflare 网段）+ go4.org/netipx（受信网段集合运算），详见 [docs](docs/client-ip.md) |
| 验证码 | 静态图形 / 算术 / 数字走 base64Captcha；音频 WAV 走 dchest/captcha；**动态 GIF 是自研的 `pkg/gifcaptcha`**：image/gif（逐帧编码 + 全局色表）+ fogleman/gg（噪点与干扰曲线）+ x/image 的 opentype/gofont（内嵌字体）与 draw（仿射变换）+ go-colorful（HCL 取色）。外观按应用/平台分别动态配置，详见 [internal/service](internal/service/CLAUDE.md#动态图片验证码gifcaptcha) |
| 地理位置 | 远程归属地接口：美团、宝塔面板、UAPIs 按优先级合并 + 每来源熔断 + Redis 缓存，详见 [internal/service](internal/service/CLAUDE.md#locationservice) |
| 风控引擎 | expr-lang/expr（表达式规则，**类型化 Env + 编译缓存**，写错变量名在保存时即报错）+ mileusna/useragent（客户端解析：设备型号 / 桌面·移动·平板·Bot 分类 / 浏览器与系统版本）+ redis_rate GCRA 限流 + Redis HyperLogLog 基数统计（账号扩散速度），详见 [internal/service](internal/service/CLAUDE.md#riskservice--风控中心) |
| 可观测性 | OpenTelemetry + Zap |
| 前端 | Next.js 16 + React 19 + Tailwind CSS 4 + shadcn/ui |
