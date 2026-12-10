# 广告数据

开屏与激励视频的每一次尝试都由客户端上报一条**广告事件**，记下它走到了漏斗的哪一步。
填充率、展示率、点击率、正常播放率、跳过率、奖励达成率、到账率、失败率、预估收益都从这些事件算出来，
在控制台「应用 → 广告数据」查看，单个用户的情况在用户详情的「广告」页。

```mermaid
flowchart LR
  A[发起] -->|SDK 不可用| U[无法发起]
  A --> R[请求]
  R -->|没有填充 / 初始化失败| LF[加载失败]
  R -->|超时| TO[加载超时]
  R -->|页面没了| CA[展示前离开]
  R --> F[填充]
  F -->|展示出错| SF[展示失败]
  F --> I[展示]
  I --> C[正常播完]
  I --> S[跳过]
  I --> K[点击离开（开屏）]
  I -.激励视频.-> RW[得到奖励] -.-> G[服务端到账]
```

## 事件

一行一次尝试（表 `app_ad_events`，迁移 `000194_ad_events`），`UNIQUE (appid, event_id)` 保证离线重传不记两笔。

客户端只报**事实**，结局由服务端一处判定（`adevent.Classify`），新老客户端、开屏与激励视频都走它：

| 字段 | 含义 |
|---|---|
| `format` | `splash` 开屏 / `rewarded` 激励视频 |
| `scene` | 激励视频的奖励场景；开屏为 `launch` |
| `result` | 客户端看到的结束方式：`ok` / `failed` / `timeout` / `cancelled`（展示前页面没了）/ `unavailable`（未同意、设备不支持、SDK 无法启动） |
| `stage` | 失败或中止在哪一步：`init` / `load` / `show` |
| `loaded` `cached` `shown` `clicked` `completed` `rewarded` | 各步是否发生过；`cached` 为点击时已预加载就绪 |
| `loadMs` `showMs` | 从发起到就绪、从开始展示到关闭各用了多久 |
| `transId` `verified` | 激励视频的平台交易号与 SDK 的奖励校验结论 |
| `networkId` `networkName` `networkPlacementId` `ecpm` `currency` | 聚合平台给出的实际填充网络与 eCPM 原值 |
| `appVersion` `occurredAt` | 发生时的客户端版本与时间（超出 7 天前到 5 分钟后的按收到时间记） |

平台、系统版本、设备品牌、设备标识、IP 取上报请求的请求头（`X-Device-Platform`、`X-Device-OS-Version`、`X-Device-Brand`、`X-Device-Id`）。

### 结局

| outcome | 判定 |
|---|---|
| `completed` 正常播完 | 激励视频播到结尾（`completed`）；开屏展示时长不短于**开屏播完时长** |
| `skipped` 跳过 | 展示后提前关闭（激励视频没播到结尾，奖励可能已经拿到，`rewarded` 照记；展示中页面没了也算） |
| `clicked` 点击离开 | 开屏被点击（开屏点击即结束）。激励视频点击不结束播放，只记 `clicked` |
| `load_failed` | 没有填充、加载出错或 SDK 初始化失败（`stage` 区分 `init` / `load`） |
| `timeout` | 加载超时 |
| `show_failed` | 加载到了但展示或播放出错。激励视频播放出错前已经播完或拿到奖励的，按播放结局算 |
| `cancelled` | 展示前页面没了（用户离开），不是广告的问题 |
| `unavailable` | 没有向平台发出请求 |

开屏的跳过按钮与倒计时结束走 SDK 的同一个关闭回调，客户端分不出来，只能按展示时长判定。阈值在
「广告服务 → 策略 → 开屏广告」的「播完时长」里配（`splash.completeMs`，1000–30000 毫秒，0 为默认 4500：主流网络的开屏倒计时为 5 秒）。
判定在落库时做，改阈值只影响之后的记录。

## 账号绑定

登录状态下发生的广告一律记在**发生时**的账号上，与什么时候、以谁的身份补报无关：

1. 记录自带 `adUserId`：这次广告发生时登录账号的广告用户标识（`/ads/policy` 与 `/ads/rewarded` 下发的同一个带 HMAC 签名的标识，
   也是传给广告 SDK 的 `userId`）。验签通过即挂到这个账号上，`bindSource = tag`。换账号、退出登录后补报、
   离线攒下的记录都不会记错人。**验不过签的整条按未登录记**，不退回上报令牌的账号（那多半是别人的标识）。
2. 没带标识时用上报令牌的账号（`bindSource = token`），除非记录声明了 `anonymous`（老客户端的写法）。
3. 都没有时只有设备标识。

伪造他人标识需要拿到对方的标识，能造成的影响只是对方的指标与开屏频控（只会让对方少看开屏），拿不到任何奖励 ——
奖励只认激励广告的平台回调与 `transId`（见 [rewarded-ads.md](rewarded-ads.md)）。

开屏频控（每日次数、间隔）数的是这张表里 `format = 'splash' AND shown` 的行：登录用户按账号，未登录按设备。

## 指标

| 指标 | 定义 |
|---|---|
| 请求 | 尝试数 − 无法发起 |
| 填充率 | 填充 / 请求 |
| 展示率 | 展示 / 填充 |
| 请求展示率 | 展示 / 请求 |
| 点击率 | 点击 / 展示 |
| **正常播放率** | 正常播完 / 展示 |
| **跳过率** | 跳过 / 展示 |
| 奖励达成率 | 得到奖励 / 展示（激励视频） |
| 到账率 | 服务端已发放 / 得到奖励：按 `transId` 对上 `app_rewarded_ad_views.status = 'granted'` |
| 失败率 | （加载失败 + 超时 + 展示失败）/ 请求 |
| 超时率 | 超时 / 请求 |
| 预加载命中率 | 预加载就绪 / 填充 |
| 人均展示 | 展示 / 独立受众（登录按账号、未登录按设备） |
| 加载耗时 | 平均、P50、P90，只算真正等过加载的（不含预加载命中） |
| 平均 eCPM | 带 eCPM 的展示的平均值，按分换算成元 |
| 预估收益 | Σ eCPM / 1000，按分换算成元 |

所有比率由服务端 `adevent.Compute` 一处算出（0–1，分母为 0 时为 0），控制台不自己除。

eCPM 取聚合平台（Apex 底层 ToBid）在展示时给出的原值，**按「人民币分 / 千次展示」换算**。预估收益只用于看趋势与比较网络，
结算以 Apex 后台为准；与后台对账时先拿同一天的平均 eCPM 比一次，确认单位一致。

## 接口

### 客户端（App Protocol v1）

| 目录 key | 方法 | 路径 | 登录 | 说明 |
|---|---|---|---|---|
| `adEvents` | POST | `/ads/events` | 可选 | `{events: [...], deviceId?}`，每次最多 50 条；单条不合法时丢弃，不让整批失败 |

返回 `{received, recorded}`，重复的 `eventId` 不算新增。老客户端的 `/ads/splash/events` 照常可用，
按 `adevent.FromSplashStatus` 换成事实后走同一个判定与落库。

### 管理端（`app:ad_metrics:read`；用户详情为 `app_user:read`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/admin/apps/{appKey}/ad-metrics/overview` | 看板：`summary`、`previous`（上一段同长窗口）、`trend`、`outcomes`、`showDurations`、`loadDurations`、`errors` |
| GET | `/api/admin/apps/{appKey}/ad-metrics/breakdown?dimension=` | 按维度分组（`format` / `scene` / `placement` / `network` / `app_version` / `platform` / `brand` / `outcome` / `signed_in` / `hour`），最多 50 组 |
| GET | `/api/admin/apps/{appKey}/ad-metrics/events` | 明细，带账号、绑定来源与激励视频观看记录的结论（`rewardStatus` / `rewardReason` / `grantedAt`） |
| GET | `/api/admin/apps/{appKey}/users/{userId}/ad-metrics` | 一个用户：全部 / 开屏 / 激励视频三组指标、最近 20 条、用过的设备、最近一次展示 |

共用的筛选参数：`days`（1–90，默认 7，含今天）或 `start` + `end`（最长 90 天）、`tz`（IANA 时区，默认服务器时区）、
`interval`（`day` / `hour`，不传时 2 天以内按小时，最长 7 天按小时）、`format`、`scene`、`placementId`、`network`、
`appVersion`、`platform`、`outcome`、`userId`、`signedIn`。明细另有 `keyword`（账号、设备、错误码、交易号、事件 ID、网络、IP）与分页。

MCP：`ads_metrics`、`ads_metrics_breakdown`、`ads_events`、`ads_user_metrics`。

## 开屏旧表

开屏记录原先在 `app_splash_ad_events`。迁移 `000194` 把它已有的行搬进 `app_ad_events`（旧记录没有跳过与播完之分，
按 `shown_ms` 与 4500 毫秒判定；失败的按 `no_show` / `9903` / `not_ready` 区分展示阶段），之后旧表不再写入；
开屏频控、管理端开屏记录（`ad-policy/splash-events`，`status` 沿用四种并多给 `outcome`）、用户详情、报表中心都读新表。

## 测法

`TestAdEventsIntegration`（账号绑定的四种情形、开屏按时长判定、到账对上、看板与环比、按小时分桶、分组、失败原因、时长分布、
明细、用户指标、频控读新表、旧表搬迁可重跑），`internal/domain/adevent` 的单元测试钉住判定与比率。
