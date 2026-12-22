# 发布中心

应用的版本发布：多安装包、富文本与 Markdown 更新说明、定时发布、渠道、可见范围、定向规则与人群、万分位灰度与分阶段放量、
失败率熔断、发布前检查、操作历史、受众预估与更新漏斗统计。
与旧的 `/versions` 接口共用 `app_versions` 表；旧接口原样保留，旧的检测接口改走同一套检测引擎。

## 概念

| 概念 | 说明 |
|---|---|
| 版本 | 版本名 + 单调递增的版本码；同平台同渠道下未撤回的版本码不能重复 |
| 安装包 | 一个版本挂多个，按 `abi` 区分（`arm64-v8a`、`armeabi-v7a`、`x86`、`x86_64`、`universal` 或任意小写标识）；地址可以是外链，也可以是上传到对象存储得到的 `storage://` 引用 |
| 更新说明 | 两种撰写格式，见下节「更新说明」。无论哪种，`notes` 都是净化后的 HTML，服务端另提取纯文本摘要 `summary` |
| 更新类型 | `optional` 可选 / `recommended` 推荐 / `force` 强制 |
| 最低支持版本码 | `minSupportedCode`：低于它的客户端必须更新 |
| 渠道 | 版本挂在某个渠道上时，只有该渠道成员能收到；默认渠道 = 所有人；不挂渠道 = 所有渠道。渠道可开放「自助加入」（如 Beta 体验计划） |
| 可见范围 | `public` 任何人（含未登录与官网） / `signed_in` 仅登录用户 / `testers` 仅内测名单 |
| 定向 | 基本条件、规则树与人群，取交集，见「定向」 |
| 内测名单 | 用户 ID 或设备 ID；命中即收到，跳过可见范围、定向与灰度（排除名单仍然优先，平台、版本码与渠道仍然要符合） |
| 灰度 | `rolloutBps` 0–10000（万分位），稳定分桶，可手动调整或按计划分阶段放量，见「灰度」 |
| 熔断 | 失败率越线时自动暂停下发，见「熔断」 |

### 更新说明

| 字段 | 说明 |
|---|---|
| `notesFormat` | `html`（富文本编辑器）或 `markdown`；存量版本与旧接口改过正文的版本都是 `html` |
| `notesMarkdown` | `notesFormat=markdown` 时的 Markdown 原文，否则不出现 |
| `notes` | 净化后的 HTML。`markdown` 格式下由服务端从原文渲染再净化，只认 HTML 的客户端（官网、电脑版、iOS、旧版 App）照旧读它 |
| `summary` | 纯文本摘要，≤160 字 |

Markdown 的渲染规则（客户端自己排版时照这几条来，两边才长得一样）：

- CommonMark + GFM：表格、删除线、任务列表、裸链接自动识别；
- 段落里的单个换行就是换行，不折成空格；
- 允许行内 HTML，但只有白名单里的能留下：文字颜色写作 `<span style="color:#D32F2F">…</span>`
  或 `<font color="#D32F2F">…</font>`，`style` 只认 `color`、`background-color`，取值只认十六进制与 `rgb()`/`rgba()`；
- 原文 ≤20000 字符，换行统一为 `\n`。

白名单与公告共用：公告正文里的文字颜色同样会保留。旧接口（`/versions`）改了 `release_notes` 时格式退回 `html`、原文清空。

### 工具变更

工具箱类应用的版本除了更新说明，还按工具记录变更，写一次即可：客户端靠它点亮工具格子上的角标、列出各工具的更新日志，
说明正文末尾的「🧰 工具更新」一节也由它生成，作者不必在正文里再写一遍。

`toolChanges` 是数组，每项：

| 字段 | 说明 |
|---|---|
| `toolId` | 工具 id，必须在本应用的工具目录里 |
| `title` | 保存时从工具目录取的名称快照，提交时可省略；工具日后改名不影响已发布的说明 |
| `type` | `new`（新上架）、`improved`（功能更新）、`fixed`（问题修复） |
| `notes` | 变更点，一条一行，≤20 条、每条 ≤500 字；可以为空，客户端退回工具自己的描述 |

规则：同一版本里一个工具只出现一次；一个版本最多 200 项；数组顺序即说明里的先后。

生成的一节按新上架、功能更新、问题修复分组，一条说明写在工具名后面，多条列成下一级列表：

```markdown
### 🧰 工具更新

**新上架**

- **钢琴**：88 键与节拍器

**问题修复**

- **便签**
  - 保存不再丢字
  - 长文本滚动不再卡顿
```

各视图里的样子：

- 公开视图（检测、最新版本、历史）：`notes`、`summary` 与 `notesMarkdown` 都已含这一节，`toolChanges` 另外给出；
- 管理端视图：`notesMarkdown` 与 `notes` 只是作者写的正文，控制台编辑的就是它们，`toolChanges` 单独编辑；
- `html` 格式的版本，这一节夹在 `<!--aegis:tool-changes-->` 注释之间存进 `release_notes`，每次保存按注释去掉旧的再重新生成。

**工具目录**（`app_tool_catalogs`）每个应用一份：`{tools: [{id, title, category}], source, syncedAt, syncedBy}`。
由应用仓库的 CI 从源码推送（`PUT /releases/tool-catalog`，权限点 `version:release:catalog`，CI 用一把只有这一项权限、
限定这个应用的 MCP 密钥作 Bearer）；控制台选择工具与保存时校验 `toolId` 都以它为准。

控制台三处：发布编辑器的「工具变更」分区（可搜索的工具选择框、类型、一行一条的说明，可增删、拖动排序，
下方实时预览生成的一节）；版本详情只读列出工具变更；发布中心的「工具目录」页签列出目录里的工具与最近一次同步时间。id 只能由小写字母、数字与下划线组成，
目录 1–2000 个工具。还没推送过目录的应用不能记录工具变更。

### 状态

```
draft ──发布──▶ published ⇄ paused（暂停）
  │                │
  └─定时发布─▶ scheduled（到点即视为 published，无需定时任务）
任意状态 ──撤回──▶ revoked；只有非下发中的版本可以删除
```

`effectiveStatus` 是计入定时发布之后的实际状态。

暂停与撤回可以带原因 `reason`（≤200 字），存进 `statusReason` 并写入历史；熔断暂停时由服务端写入。恢复或重新发布后清空。

### 检测规则

1. 候选：下发中的版本，依次判：平台匹配（`all` 匹配一切）→ 版本码高于当前 → 渠道 → 排除名单 → 内测名单（命中即收到）→
   可见范围 → 定向 → 灰度，全部通过才算
2. 目标：候选中版本码最高的那个；按客户端 `abis` 的偏好顺序选包，没有匹配时用 `universal`，再没有用第一个
3. 更新类型取跨越的全部版本中最重的一档：中间任何一个是强制，结果就是强制（`forceReason=skipped`）；
   目标本身强制为 `release`；当前版本低于任一跨越版本的 `minSupportedCode` 为 `unsupported`
4. `changelog` 列出跨越的全部版本（最多 20 个，倒序）
5. 有更新时计一次「下发」；漏斗事件按「主体 + 版本 + 事件 + 天」去重

检测、最新版本、版本历史、模拟检测与受众预估走同一份判定（`internal/service/release_engine.go`）。

## 定向

`targeting` 由三部分组成，全部取交集：基本条件、人群、规则树。空字段表示不限；更新版本时 `targeting` 整份替换。

### 基本条件

| 字段 | 匹配方式 |
|---|---|
| `testerUserIds` / `testerDeviceIds` | 内测名单 |
| `excludeUserIds` / `excludeDeviceIds` | 排除名单，优先于内测名单。四份名单合计不超过 5000 条 |
| `regions` | 地区码，相等，不分大小写。客户端没报时用请求 IP 查到的国家代码 |
| `locales` | 语言标签前缀：`zh` 命中 `zh-CN` 与 `zh-TW`；`_` 与 `-` 等价 |
| `brands` | 品牌，相等，不分大小写 |
| `deviceModels` | 机型关键字，包含，不分大小写 |
| `abis` | 客户端支持的架构里至少有一个在列表里 |
| `minOsVersion` / `maxOsVersion` | 整数系统版本（Android 为 API Level），0 = 不限；客户端没报时不拦 |
| `minOsVersionName` / `maxOsVersionName` | 系统版本号文字（`17.4`、`10.0.22631`），按段比较；客户端没报 `osVersionName` 时用 `osVersion`，都没报则不下发 |
| `minSourceVersionCode` / `maxSourceVersionCode` | 只给从这些版本升级的客户端，0 = 不限；`latest` 与版本历史不看它 |
| `audienceIds` | 命中**任一**人群才下发 |
| `excludeAudienceIds` | 命中任一人群就不下发。两项合计不超过 20 个 |
| `rule` | 规则树 |

### 规则树

```json
{
  "match": "all",
  "conditions": [
    {"field": "country", "op": "in", "values": ["CN"]},
    {"field": "osVersion", "op": "gte", "values": ["14"]}
  ],
  "groups": [
    {"match": "any", "not": false, "conditions": [
      {"field": "vip", "op": "is", "values": ["true"]},
      {"field": "attr.store", "op": "in", "values": ["official"]}
    ]}
  ]
}
```

- `match`：`all` 全部满足 / `any` 任一满足；`not` 为真时整组取反；`groups` 嵌套，最多 4 层。整棵树最多 60 个条件，
  一个条件最多 500 个取值，每个不超过 200 字节。取值一律写成字符串。空组在保存时去掉。
- 字段、各字段可用的运算符与枚举取值以 `GET /releases/catalog` 为准（`internal/domain/app/release_rule.go`，保存校验、
  判定与控制台编辑器共用），不合规的条件保存时返回 40045。

| 分组 | 字段 | 事实来源 |
|---|---|---|
| 设备 | `platform`、`osName`、`osVersion`（版本号）、`osApi`（整数）、`brand`、`model`、`abi`、`deviceId`、`locale` | 客户端上报 |
| 应用 | `versionCode`、`versionName` | 客户端上报 |
| 地理 | `region` | 客户端上报，没报时用 IP 查到的国家 |
| 地理 | `country`、`province`、`city`、`isp` | 只按请求 IP 查离线库，客户端报了也不认 |
| 用户 | `signedIn`、`userId` | 登录态 |
| 用户 | `vip`、`vipTier`（档位 ID）、`level`、`registeredDays` | 服务端查登录用户，只有下发中的版本用到时才查 |
| 自定义 | `attr.<名>` | 客户端以 `attr.<名>` 查询参数上报 |

运算符：`in`、`not_in`、`contains`、`not_contains`、`prefix`、`eq`、`neq`、`gt`、`gte`、`lt`、`lte`、`between`（两个取值，含两端）、
`is`（`true` / `false`）、`exists`、`not_exists`。文本不分大小写。

- **取不到值时**：肯定式（属于、大于……）判不符合，否定式（不属于、不等于、不包含、无值）判符合。未登录用户的 `vip` 视为 `false`。
- 版本号按段比较，数字段按数值、缺的段补 0；带预发布后缀的更小（`2.0.0-beta` < `2.0.0`），`+` 后的构建号忽略。
- `attr.*` 的大小比较：两边都是数字按数值，都像版本号按版本号，否则按文本。

### 人群

人群（`app_release_audiences`）是起了名字、可以复用的一棵规则树：名称 1–60 字、同一应用内不重复，备注 ≤200 字，至少一个条件。

- 修改人群立即作用于引用它的下发中版本。
- 还有未撤回的版本引用时不能删除（40938），`usedBy` 是引用数。
- 人群若已不存在，引用它的条件按「谁都不在里面」处理：`audienceIds` 只剩它时没有人能收到，不会变成全量。检查清单会报错。

### 受众预估

`POST /releases/audience-estimate` 拿最近 `days` 天（默认 30，最多 90）检测过更新的客户端，逐个走一遍真实判定：

- `total` 活跃客户端数，`sampled` 实际参与计算的数量：最多取最近活跃的 20000 个，条件用到会员档位时最多 500 个，不按比例放大；
- `targeted` 符合渠道、可见范围与定向，`reached` 再叠加灰度，`reasons` 是没命中的原因与数量；
- `versionCode` 大于 0 时只有版本低于它的客户端才可能命中；`rolloutBps` 要显式给出，省略即 0；
- 灰度分桶与版本 ID 有关：已保存的版本传 `releaseId`，未保存的草稿算出来的 `reached` 只是量级参考。

数据来自 `app_release_clients`：调用过 `/releases/check`（含旧检测接口）的客户端，一个用户（未登录时为一台设备）一行，
只留最近一次的环境；环境没变时最多 6 小时更新一次最近出现时间，90 天没出现的由后台清理。既没登录也没报设备标识的不记录。
`GET /releases/clients/stats` 的客户端分布用的是同一份数据。

## 灰度

### 比例与分桶

- 比例的唯一依据是 `rolloutBps`（万分位，1 = 0.01%，10000 = 全量）。旧字段 `rolloutPct` 是取整后的只读投影：非零不显示成 0，
  未满不显示成 100。写接口两个都收，同时给出时以 `rolloutBps` 为准；保存版本时回传没变的 `rolloutPct` 不会改动比例。
- 分桶是「版本 ID + 用户（未登录时为设备）」的稳定哈希，取值 0–9999，小于 `rolloutBps` 即进入灰度。放量变大时已进入的人不会被踢出；
  版本 ID 参与哈希，每个版本先收到的是不同的一批人。桶的高两位沿用百分位时代的算法，升级到万分位时原有灰度名单不变。
- 同一个人登录前后的主体不同（设备 / 用户），会落在不同的桶里。
- 未登录又没有设备标识的请求不参与灰度，只能收到全量版本。

### 分阶段放量

```json
{
  "enabled": true,
  "stages": [
    {"bps": 50, "holdMinutes": 1440},
    {"bps": 1000, "holdMinutes": 1440},
    {"bps": 5000, "holdMinutes": 0},
    {"bps": 10000, "holdMinutes": 0}
  ],
  "guard": {"enabled": true, "minSamples": 100, "maxFailurePct": 5, "windowDays": 2}
}
```

- 1–12 个阶段，`bps` 逐级递增；`holdMinutes` 是停留时间（最长 30 天），`0` 表示停在这一阶段等手动推进；最后一个阶段的停留时间不起作用。
- 计划从发布时开始计时；定时发布的到点后由后台开始计时。后台每 30 秒检查一轮，到点进入下一阶段。
- **手动推进**：`POST /releases/{rid}/advance` 不等停留时间，立即进入下一阶段。只对下发中、计划启用且还有下一阶段的版本有效，否则 40938。
- **手动调整比例即停用计划**：`PUT /releases/{rid}/rollout`，或保存版本时给了不同的比例，计划变为 `enabled=false`，
  否则下次到点会把手动值盖掉；熔断保留。要继续按计划走就重新启用。
- 暂停、撤回与改成定时发布时停表；恢复或立即发布后留在原来的阶段，停留时间重新计算。
- 给已经发布过的版本设置或修改计划时，从不低于当前比例的第一个阶段接着走，不会把已经收到的人撤回去；各阶段都低于当前比例时落在最后一个阶段，
  比例会降到它的值。阶段没变时（编辑表单整份回传）不重置进度。
- 停用计划后比例停在当前值；计划与熔断都关闭且没有阶段时，计划清除。

版本视图里的进度：`rolloutPlan`、`rolloutStage`（当前阶段下标，从 0 起）、`rolloutStageAt`（进入时间，空表示没在计时）、
`rolloutNextAt`（下次自动推进的时间，空表示不会自动推进）。

## 熔断

`guard` 在计划里，但由 `guard.enabled` 单独决定，手动放量的版本也能用。

| 字段 | 说明 |
|---|---|
| `minSamples` | 最低样本数，1–1000000。样本 = 安装成功 + 失败，不足时不判 |
| `maxFailurePct` | 失败率上限（百分数，大于 0 且小于 100）。失败率 = 失败 ÷ 样本，**超过**它才触发 |
| `windowDays` | 统计窗口，1–14 天，含当天，按自然日 |

- 后台每 30 秒对下发中的版本判一次，先判熔断再推进阶段。触发时版本变为 `paused`，原因写进 `statusReason`，
  历史记一条 `guard_paused`，在线客户端收到 `paused` 事件。
- 恢复或立即发布时**重新计数**：记下当天已有的成功与失败数，之后只算新增的，避免窗口里的旧失败让版本刚恢复就再次暂停。
- 失败指客户端上报的 `failed`（下载、校验或安装失败），`install_issue` 不计。客户端不上报 `installed` / `failed` 时熔断不会触发。

## 发布前检查

`GET /releases/{rid}/checklist` 返回 `{items: [{key, title, level, message}], errors, warnings}`，`level` 为 `ok` / `warning` / `error`。
只提示，不拦发布；`publish` 自己的硬性要求只有「非 `web` 平台必须有安装包」。

| `key` | 检查 |
|---|---|
| `assets` | 没有安装包：错误 |
| `sha256` | 安装包缺少 SHA-256：警告 |
| `version` | 安装包里的版本码与版本不符：错误；版本名不符：警告 |
| `package` / `signer` | 包名、签名证书：各安装包不一致，或与同平台上一个发布过且带元信息的版本不同（无法覆盖安装）：错误 |
| `notes` | 没有更新说明：警告 |
| `force` | 强制更新：警告 |
| `audience` | 引用的人群已删除：错误 |
| `rollout` | 比例为 0，或首次发布即对全部用户下发：警告 |
| `superseded` | 同平台同渠道已有更高版本在下发：警告 |

`version`、`package`、`signer` 用的是安装包的 `meta`（解析安装包得到的事实），没有元信息的不检查。`meta` 只在管理端可见，不参与下发判定。

## 历史

`app_release_history` 记录每次操作：谁（`adminId`、`adminName`）、何时、对哪个版本做了什么（`action`）以及细节（`detail`）。
没有 `adminId` 的由放量计划或熔断自动执行。版本删除后历史仍在。

`action`：`created`、`updated`（`detail.fields` 列出改动的字段）、`duplicated`、`imported`、`published`、`scheduled`、`paused`、`resumed`、
`revoked`、`rollout`、`plan`、`stage_advanced`（手动推进时 `detail.manual` 为真）、`guard_paused`、`deleted`。

按 ID 倒序翻页：`cursor` 传上一页的 `nextCursor`，`nextCursor` 为 0 表示没有更多；`limit` 默认 30，最多 100。旧 `/versions` 接口的操作不进这份历史。

## 复制与批量

- `POST /releases/{rid}/duplicate`：复制成草稿。说明、工具变更、渠道、可见范围、定向与放量计划照搬，安装包不带过去；
  计划从头开始，没有启用计划的比例为全量。`version`、`versionCode`、`platform` 省略时沿用来源，但同平台同渠道下未撤回的版本码不能重复，
  所以至少要改版本码或平台（来源已撤回的除外）。
- `POST /releases/bulk`：`{ids, action, reason?}`，1–50 个版本，`action` 为 `publish`（立即发布）/ `pause` / `resume` / `revoke`。
  逐个执行，返回 `{results: [{id, ok, message}]}`，部分失败不影响其余。

## 检测快照与计数聚合

**快照**（`release_snapshot.go`）：每个应用此刻可下发的版本、人群与默认渠道在内存里留一份，定向条件预先编译。
命中快照的检测不查库；只有「有版本放在非默认渠道」或「规则用到会员、等级、注册天数」时，才按登录用户各查一次。
版本、渠道、渠道成员或人群改动（含旧 `/versions` 接口）后，本实例立即丢弃，其余实例经 Redis 频道 `aegis:release:invalidate` 收到通知后丢弃；
没有 Redis 或消息丢失时由 30 秒有效期兜底。

**计数**（`release_counter.go`）：漏斗、下载数、安装问题明细与活跃客户端先在内存里合并，约每 5 秒成批写库，积压过多时提前写。

- 进程正常退出时写完剩余计数；被强制结束时最多丢失最近几秒。写库失败的计数放回内存，下一轮再写。
- 读总览、统计、受众预估与客户端分布之前先写掉本实例的积压；多实例部署时，其余实例的最近几秒还看不到。

## 网关接口（`/api/v1/apps/{appKey}`）

检测、最新版本、历史与上报免登录；带 Bearer 令牌时按该用户定向，令牌无效按未登录处理。
Kotlin SDK：`client.releases.*`（已登录时自动带令牌）。

### `GET /releases/check`

| 参数 | 说明 |
|---|---|
| `versionCode` | 必填，当前版本码 |
| `platform` | 默认 `android`。取值：`android`、`android_tv`、`ios`、`harmony`、`windows`、`macos`、`linux`、`web`；版本的平台为 `all` 时各平台都收。电视版（另一个安装包）报 `android_tv`，与手机版的 `android` 互不下发 |
| `abis` | 逗号分隔，按偏好排序（Android：`Build.SUPPORTED_ABIS`） |
| `osVersion` | 整数系统版本（Android：API Level） |
| `osVersionName` | 系统版本号文字，如 `17.4.1`、`10.0.22631` |
| `osName` | 系统名，如 `iOS`、`HarmonyOS`、`Windows` |
| `versionName` | 当前版本名 |
| `brand` | 设备品牌 |
| `deviceId` | 设备标识，同一设备保持不变；用于灰度与内测名单 |
| `model` / `locale` / `region` | 机型、语言标签（`zh-CN`）、地区码（`CN`）。没报 `region` 时用请求 IP 查到的国家代码 |
| `attr.<名>` | 自定义属性，如 `attr.store=official`，规则里用同名字段引用。最多 20 个；名称为 1–32 位字母、数字、`_`、`-`，值不超过 200 字节，不合规的忽略 |

除 `versionCode` 外都可以不传，老客户端不必改；但按某一项定向时，没报这一项的客户端一般收不到（见「定向」）。

响应 `data`：

```json
{
  "hasUpdate": true,
  "currentVersionCode": 1000901,
  "updateType": "force",
  "forceReason": "skipped",
  "release": {
    "id": 12, "version": "1.1.0", "versionCode": 1010099, "title": "秋季更新",
    "notes": "<h2>修复</h2><ul><li>…</li></ul>", "notesFormat": "markdown", "notesMarkdown": "## 修复\n- …",
    "summary": "…", "platform": "android", "minOsVersion": "",
    "updateType": "optional", "channel": {"id": 3, "code": "beta", "name": "Beta", "level": "beta"},
    "assets": [{"id": 40, "abi": "arm64-v8a", "label": "", "downloadUrl": "https://…", "fileSize": 52428800, "sha256": "…", "position": 0, "downloadCount": 0}],
    "publishedAt": "2026-10-08T02:00:00Z"
  },
  "asset": {"id": 40, "abi": "arm64-v8a", "downloadUrl": "https://…", "fileSize": 52428800, "sha256": "…"},
  "changelog": [{"version": "1.1.0", "versionCode": 1010099, "title": "…", "summary": "…", "notes": "<p>…</p>", "notesFormat": "html", "updateType": "optional", "publishedAt": "…"}],
  "checkedAt": "2026-10-08T03:00:00Z",
  "nextCheckAfter": 3600
}
```

`nextCheckAfter` 是建议的下次自动检测间隔（秒）：强制更新时 3600，其余 21600。

没有更新时只有 `hasUpdate=false`、`currentVersionCode`、`checkedAt`、`nextCheckAfter`。
`downloadUrl` 对存储中的安装包是永久代理地址（签名令牌，不依赖 Redis），安装包被删除后才会失效。

### `GET /releases/latest`

参数：除 `versionCode` 外与 `check` 相同，都可省略。返回这个人此刻能拿到的最新版本（不比较版本码，结构同 `release`）；没有时 `data` 为 `null`。
**未登录又没带 `deviceId` 时只返回公开且已全量的版本**（设了定向的还要符合定向）；带 `deviceId` 时参与灰度与内测名单，
登录后按用户的渠道、定向与灰度返回。官网下载区用它。

### `GET /releases`

参数：`page`、`limit`（≤50），其余与 `latest` 相同。可见的版本历史，可见性规则同 `latest`。
`data`：`{items, page, limit, total, totalPages}`。

### `POST /releases/events`

```json
{"releaseId": 12, "event": "downloaded", "assetId": 40, "deviceId": "…"}
```

`event`：`downloaded`（开始下载）/ `installed`（新版本首次启动）/ `failed`（下载、校验或安装失败）/ `dismissed`（用户跳过此版本）/
`install_issue`（安装没有失败、但走了退路，例如确认页没弹出、改交系统安装器；不计漏斗）。

选填 `versionCode`（更新前的版本码）、`osName`、`osVersion`、`osVersionName`、`brand`，供按来源版本、系统与品牌看漏斗；
缺的项用这个用户（未登录时为设备）最近一次检测时的环境补齐，所以只报版本与事件的老客户端也有分维度统计。
`versionCode` 不低于目标版本时不计来源版本：那是装完之后的版本。

#### 安装问题明细

`failed` 与 `install_issue` 可以附带安装现场 `install`（`install_issue` 必带），按天聚合进 `app_version_install_issues`：

```json
{"releaseId": 12, "event": "install_issue", "deviceId": "…",
 "install": {"method": "session", "stage": "confirm_hidden", "status": 0, "message": "", "sdk": 36, "brand": "xiaomi"}}
```

| 字段 | 说明 |
|---|---|
| `method` | `session`（应用内安装会话）/ `system`（系统安装器）/ `chooser`（用户选的安装器应用）/ `download`（下载阶段） |
| `stage` | `download` 下载 / `verify` 校验 / `commit` 提交安装会话 / `confirm_launch` 打开确认页 / `confirm_hidden` 确认页没有弹出 / `session_status` 系统返回失败状态 / `stalled` 提交后迟迟没有结果 / `system_ui` 打开系统安装器或安装器应用 |
| `status` | 系统状态码（`PackageInstaller.STATUS_*`）或下载的 HTTP 状态码，没有为 0 |
| `message` | 系统给的原因文字，截断到 120 字符 |
| `sdk` / `brand` | 系统版本（API 级别）与厂商（小写） |

`method`、`stage` 不在上表时返回 40045。同一主体同一天同一事件、同一方式与步骤只计一次。管理端 `stats` 的 `issues` 给出近 14 天的明细，按次数从多到少，最多 50 组。

### 渠道自助加入（需登录）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/releases/channels` | 开放自助加入的渠道与默认渠道，带 `joined` |
| `POST` | `/releases/channels/{code}/join` | 加入，返回最新渠道列表 |
| `POST` | `/releases/channels/{code}/leave` | 退出，返回最新渠道列表 |

### 实时事件

版本发布、修改（下发中）、暂停、恢复、撤回、调整灰度、放量计划推进、熔断暂停时，向该应用的全部在线连接推送 `release.changed`：
`data = {action, releaseId, version, versionCode, updateType, platform}`，`action` 为 `published` / `updated` / `paused` / `revoked`。
客户端收到后重新检测即可，事件本身不携带安装包地址。

## 管理端接口（`/api/admin/apps/{appKey}`，权限 `version:read` / `version:write`）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/releases` | 列表：`status`、`platform`、`channelId`、`keyword`、`sort`、`page`、`limit`。`sort`：省略按版本码倒序，`updated` 最近更新，`published` 最近发布，`downloads` 下载最多 |
| `POST` | `/releases` | 新建（落在草稿） |
| `GET` | `/releases/overview` | 总览：各状态计数、灰度中数量、各渠道最新下发版本、近 14 天漏斗（合计 `last14d` 与逐日 `daily`） |
| `GET` | `/releases/catalog` | 定向规则的字段、运算符、取值与上限 |
| `GET` | `/releases/history` | 整个应用的操作历史：`cursor`、`limit` → `{items, nextCursor}` |
| `GET` | `/releases/clients/stats` | 客户端分布：`days`（默认 30，≤90）、`platform` → 总数、已登录数，按平台、版本、系统、品牌、地区、语言各取前 30 |
| `GET` | `/releases/audiences` | 人群列表 `{items}`，带 `usedBy` |
| `POST` | `/releases/audiences` | 新建人群：`{name, description?, rule}` |
| `PUT` | `/releases/audiences/{aid}` | 修改人群（整份替换） |
| `DELETE` | `/releases/audiences/{aid}` | 删除人群 |
| `POST` | `/releases/audience-estimate` | 受众预估：`{releaseId?, platform, versionCode?, visibility?, channelId?, targeting?, rolloutBps, days?}` → `{days, total, sampled, targeted, reached, reasons}` |
| `POST` | `/releases/bulk` | 批量操作，见「复制与批量」 |
| `GET` | `/releases/storage-targets` | 上传安装包可选的存储：`{options, default, defaultError}`，`options` 含应用级与平台级存储配置、存储池，`default` 是不指定时的去向 |
| `POST` | `/releases/assets` | 上传安装包（multipart，`file` 字段，≤2 GB；`config_name` 指定存储配置或存储池的名称，省略为默认），返回 `{reference, downloadUrl, fileName, fileSize, sha256, abi, storageName, storageProvider}`；`reference` 填进安装包的 `url`，`abi` 由文件名猜出 |
| `POST` | `/releases/assets/presign` | 申请浏览器直传：`{fileName, fileSize, contentType?, configName?}` → `{mode, method, uploadUrl, headers, token, expiresAt, provider, reason}`。`mode=direct` 时浏览器带 `headers` 直接 `PUT` 到 `uploadUrl`（1 小时内有效）；`mode=server` 表示当前存储不支持直传，改用分片上传 |
| `POST` | `/releases/assets/complete` | 直传完成：`{token, sha256?}` → 与 multipart 上传相同的结果。服务端 HEAD 一次确认对象存在且大小与申请时一致，令牌只能用一次 |
| `POST` | `/releases/assets/uploads` | 开始分片上传：`{fileName, fileSize, sha256, contentType?, configName?}` → `{id, status, fileSize, partMax, received}`。同一管理员再传同一文件时返回原会话，`received` 是已收到的区间 `[{offset, size}]` |
| `PUT` | `/releases/assets/uploads/{id}?offset=&size=` | 传一片，请求体是原文，`Content-Type: application/octet-stream`，单片 ≤16 MB |
| `GET` | `/releases/assets/uploads/{id}` | 查询进度：`status` 为 `uploading`、`storing`、`done`（`result` 与 multipart 上传的结果相同）、`failed`（`error`、`errorCode`） |
| `POST` | `/releases/assets/uploads/{id}/complete` | 分片齐了之后提交，立即返回，写入存储在后台进行，用上一个接口轮询 |
| `DELETE` | `/releases/assets/uploads/{id}` | 取消并删除已传的分片；正在写入存储时回 40939 |
| `POST` | `/releases/assets/inspect` | 读取外部下载地址：`{url, fileSize?, sha256?}`。服务端下载文件，算大小与 SHA-256 并解析安装包，见下文「外部下载地址的读取」。参数错误按普通 JSON 信封返回；开始下载后响应为 `application/x-ndjson` 事件流，最后一行是 `result`（`{url, finalUrl?, fileName, fileSize, sha256, contentType?, abi, info?, parseError?, mismatches}`）或 `error`（`{code, message}`） |
| `POST` | `/releases/notes/preview` | 更新说明预览：`{format, markdown, notes, toolChanges?}` → `{format, html, summary}`，与保存走同一条渲染与净化（含生成的「工具更新」一节），不落库 |
| `GET` | `/releases/tool-catalog` | 工具目录（见上文「工具变更」），还没推送过时 `tools` 为空 |
| `PUT` | `/releases/tool-catalog` | 整份替换工具目录：`{tools: [{id, title, category}], source}`；权限点 `version:release:catalog` |
| `POST` | `/releases/simulate` | 模拟检测：`{versionCode, platform, userId, deviceId, abis, osVersion, deviceModel, locale, region, versionName, osName, osVersionName, brand, country, province, city, isp, attributes}` → `{result, decisions}`，`decisions` 给出每个候选版本能否收到、原因与灰度分桶 `bucket`（0–9999）。属地直接用给定的值，不查 IP |
| `POST` | `/releases/import` | 导入历史版本，保留原始发布时间（见下文「导入历史版本」）；权限同发布（`version:release:publish`） |
| `GET` | `/releases/{rid}` | 详情 |
| `PUT` | `/releases/{rid}` | 更新（字段缺省不修改；`assets` 提交即整组替换，带 `id` 的保留下载计数；`channelId` 为 `null` 或 `0` 表示不限渠道；`rolloutPlan` 整份替换） |
| `DELETE` | `/releases/{rid}` | 删除（下发中的不能删） |
| `POST` | `/releases/{rid}/publish` | `{publishAt?}`：省略或已过去为立即发布，否则定时发布；没有安装包不能发布 |
| `POST` | `/releases/{rid}/pause` | 暂停下发，可带 `{reason}` |
| `POST` | `/releases/{rid}/resume` | 恢复下发 |
| `POST` | `/releases/{rid}/revoke` | 撤回，可带 `{reason}` |
| `PUT` | `/releases/{rid}/rollout` | `{rolloutBps}`（万分位）或旧的 `{rolloutPct}`，调整灰度并停用进行中的计划 |
| `PUT` | `/releases/{rid}/rollout-plan` | 设置、修改或停用放量计划与熔断，见「灰度」「熔断」 |
| `POST` | `/releases/{rid}/advance` | 立即进入下一阶段 |
| `GET` | `/releases/{rid}/stats` | `days`（默认 14，≤180）→ `{total, days, window, daily[], dimensions, issues[]}`：`total` 累计，`window` 窗口内合计，`dimensions` 按 `source`（来源版本码）/ `os` / `brand` / `region` 各取前 20，`issues` 恒为近 14 天 |
| `GET` | `/releases/{rid}/history` | 这个版本的操作历史，参数同 `/releases/history` |
| `GET` | `/releases/{rid}/checklist` | 发布前检查 |
| `POST` | `/releases/{rid}/duplicate` | 复制成草稿：`{version?, versionCode?, platform?}`（都不改时传 `{}`） |

权限点：读取、模拟、受众预估与说明预览为 `version:release:read`；发布、暂停、恢复、撤回、调整灰度、放量计划、推进、批量与导入为
`version:release:publish`；删除（含人群）为 `version:release:delete`；其余写操作为 `version:release:write`。

新建 / 更新的请求体：

```json
{
  "version": "1.1.0", "versionCode": 1010099, "title": "秋季更新",
  "notesFormat": "markdown", "notesMarkdown": "## 新增\n- **钢琴**\n- <span style=\"color:#D32F2F\">重要</span>",
  "toolChanges": [{"toolId": "piano", "type": "new", "notes": ["88 键与节拍器"]}],
  "platform": "android", "minOsVersion": "7.0", "updateType": "recommended", "minSupportedCode": 1000099,
  "visibility": "public", "rolloutBps": 2000, "channelId": null,
  "rolloutPlan": {"enabled": false, "stages": [], "guard": {"enabled": true, "minSamples": 100, "maxFailurePct": 5, "windowDays": 2}},
  "targeting": {
    "testerUserIds": [1], "testerDeviceIds": [], "excludeUserIds": [], "excludeDeviceIds": [],
    "regions": ["CN"], "locales": ["zh"], "brands": [], "deviceModels": [], "abis": [],
    "minOsVersion": 24, "maxOsVersion": 0, "minOsVersionName": "", "maxOsVersionName": "",
    "minSourceVersionCode": 0, "maxSourceVersionCode": 0,
    "audienceIds": [], "excludeAudienceIds": [], "rule": {"match": "all", "conditions": []}
  },
  "assets": [{"id": 0, "abi": "arm64-v8a", "label": "", "url": "storage://1/apps%2F10000%2Freleases%2F…", "fileSize": 52428800, "sha256": "…",
    "meta": {"kind": "apk", "packageName": "com.example", "versionName": "1.1.0", "versionCode": 1010099, "signerSha256": "…"}}]
}
```

安装包的 `meta` 供发布前检查使用；带 `id` 且省略 `meta` 时保留原值。

管理端视图在公开视图之外还有：`status`、`effectiveStatus`、`visibility`、`targeting`、`rolloutBps`、`rolloutPct`、`minSupportedCode`、
`rolloutPlan`、`rolloutStage`、`rolloutStageAt`、`rolloutNextAt`、`statusReason`、
`publishAt`、`downloadCount`、`createdBy`、`createdAt`、`updatedAt`，以及安装包的落库地址 `url` 与元信息 `meta`。

### 导入历史版本

把发布中心之前就发过的版本（旧后台、应用商店、GitHub Releases 上的）补进来，发布时间保留原来的，官网版本历史与
检测更新时的 `changelog` 按真实时间排列。

```json
{
  "skipExisting": true,
  "items": [
    {"version": "0.8.0", "versionCode": 800, "title": "春季版", "notesFormat": "markdown", "notesMarkdown": "- 首个公开版",
     "platform": "android", "publishedAt": "2026-03-01T08:00:00+08:00", "status": "published",
     "assets": [{"abi": "universal", "url": "https://cdn.example.com/0.8.0.apk", "fileSize": 52428800}]},
    {"version": "0.9.0", "versionCode": 900, "publishedAt": "2026-05-01T20:30:00+08:00", "status": "revoked"}
  ]
}
```

- 每一项的字段与新建相同、走同一套校验；另带 `publishedAt`（必填，不能晚于现在，要定时发布请新建后走 `publish`）
  与 `status`（`published` / `paused` / `revoked`，缺省 `published`）。版本的 `publishedAt` 与 `createdAt` 都记成原始发布时间。
- 一次 1–200 个。整批先逐项校验，全部通过才在一个事务里写入，任何一项出错整批不写，错误文案前面写「第 N 个版本」。
  批内同平台、同渠道、同版本码不能重复。
- 库里已有同平台同渠道同版本码的：`skipExisting` 为真时略过，列在结果的 `skipped`（`index` 是它在 `items` 里的位置，
  从 0 起）；否则报 40936。
- `published`、`paused` 要有安装包（`web` 平台除外，同 `publish`），没有安装包的只能以 `revoked` 导入（40937）。
- 不推送 `release.changed` 实时事件：导入的是历史，不该让在线客户端据此弹更新。版本码高于现有版本的照样会被检测接口发出去，
  导入前请确认。
- 返回 `{imported: [管理端视图...], skipped: [{index, version, versionCode, platform, reason}]}`，HTTP 201。

渠道沿用 `/channels` 接口，新增字段 `self_join`（允许用户自助加入）。渠道上旧的 `rollout_pct`、`rules`、
`platforms`、`min_version_code` / `max_version_code` **不参与下发判定**，只为旧控制台保留；灰度与定向一律设在版本上。
停用的渠道上的版本不下发。

## 安装包解析

控制台（浏览器内解析本地文件，`aegis-console/src/lib/package-inspector`）与服务端（`pkg/pkginspect`，读取外部下载地址时）按同一套规则解析：

| 格式 | 平台 | 包名 / 应用名 | 版本名 / 版本码 | 架构 | 图标 | 其他 |
|---|---|---|---|---|---|---|
| APK | `android`，电视专用包为 `android_tv` | 清单、资源表 | 清单 | `lib/` | 位图图标 | SDK、权限、特性、v2 / v3 签名证书 |
| AAB | 同上 | protobuf 清单；名称是资源引用时取不到 | 清单 | `base/lib/` | — | SDK、权限、特性；只能交应用商店 |
| APKS / XAPK / APKM | 同上 | 主包按 APK 解析，`manifest.json` / `info.json` 补缺 | 同左 | 主包与各分包合并 | 主包或 `icon.png` | 不能直接安装 |
| HAP | `harmony` | `module.json` / `config.json` | 同左 | `libs/` | — | API 版本 |
| HarmonyOS `.app` | `harmony` | `pack.info`，入口模块补缺 | 同左 | 各模块合并 | — | API 版本；只能上架应用市场 |
| IPA | `ios` | Info.plist | `CFBundleShortVersionString` / 整数的 `CFBundleVersion` | — | AppIcon（还原 CgBI） | 最低系统、`buildNumber` |
| EXE | `windows` | 版本资源 | 见「Windows 安装包」 | 文件头 | 有 | Authenticode 签名证书 |
| MSI | `windows` | `ProductName` | `ProductVersion` / 自定义属性 `VersionCode` | 摘要信息 | — | `publisher`、`productCode` |
| MSIX / APPX 与合包（`.msixbundle`、`.appxbundle`） | `windows` | 清单 | 清单版本，末尾的 0 段去掉 | 清单，合包合并 | 有 | `publisher`、最低系统 |
| macOS `.pkg` | `macos` | Distribution / PackageInfo | 同左 / 整数构建号 | `hostArchitectures` | — | 最低系统、`buildNumber`、`installedSize` |
| macOS `.zip`（内含 `.app`） | `macos` | Info.plist | 同 IPA | Mach-O 文件头 | icns | 最低系统、`buildNumber` |
| DMG | `macos` | — | 文件名 | 文件名 | — | 只核对格式 |
| deb | `linux` | control 的 `Package`；没有应用名 | `Version`（去掉 epoch） | `Architecture` | — | `publisher`、`installedSize` |
| rpm | `linux` | 头部的 `NAME`；没有应用名 | `VERSION` | `ARCH` | — | `publisher`、`buildNumber`（RELEASE）、`installedSize` |
| AppImage | `linux` | — | 文件名 | ELF 头 | — | |
| wgt（uni-app 热更新包） | `all` | `manifest.json` | 同左 | 通用 | — | |
| 其他 | `all` | — | 文件名 | 文件名 | — | 只记录文件 |

- 桌面格式的版本名带「+构建号」后缀时，后缀作为版本码（与 exe 同一规则）。读不到版本码、版本取自文件名、包不能直接安装等情况列在 `warnings`。
- `buildNumber` 原始构建号，`publisher` 发布者，`productCode` MSI 产品代码，`installedSize` 安装后占用的字节数。
- 只有一种架构时填进安装包的 `abi`，没有原生库或多种架构时为 `universal`。桌面架构统一写作 `x64`、`x86`、`arm64`、`arm`。

## Windows 安装包

exe 安装包在浏览器端（本地拖入）与服务端（外部下载地址）按同一套规则读取：

| 项 | 来源 |
|---|---|
| 平台、安装包类型 | 平台为 `windows`；类型取自文件头的 Machine 字段：`x64`、`x86`、`arm64`、`arm` |
| 应用名 | 版本资源（VERSIONINFO）的 `ProductName`，没有时用 `FileDescription` |
| 版本名 | `ProductVersion` 字符串，没有时用 `FileVersion`，再没有时用定长数字版本（去掉末尾的 0 段）；都没有时取文件名里的版本号并提醒确认 |
| 版本码 | 版本资源里的自定义字符串 `VersionCode`；没有时取 `ProductVersion` 的「+构建号」后缀（Flutter 的写法，`1.4.2+42` → 42）；都没有时提醒手动填写 |
| 图标 | 第一个图标组，整组以 ICO 显示 |
| 签名 | Authenticode（PKCS#7）里与 SignerInfo 的颁发者和序列号对应的证书，`scheme` 为 `authenticode`；没有签名时提醒 Windows 会提示发布者未知 |

Windows 的四段数字版本每段只有 16 位，放不下 versionCode，所以版本码要写成自定义字符串。在 `.rc` 里这样写：

```rc
VALUE "ProductVersion", "1.1.5"
VALUE "VersionCode", "1010599"
```

安装器在文件末尾追加的载荷不影响读取：浏览器端只读文件头、各节与签名目录。
实现：服务端 `pkg/pkginspect/windows.go`（`debug/pe`、`tc-hib/winres`（0BSD）、`go.mozilla.org/pkcs7`（MIT）），
浏览器端 `aegis-console/src/lib/package-inspector/windows.ts`（`pe-library`、`resedit`（MIT）、`pkijs`、`asn1js`（BSD-3-Clause））。

## 浏览器直传与本地解析

控制台发布编辑器在浏览器里解析安装包（支持的格式见「安装包解析」），自动填写版本名、版本码、平台与最低系统要求，
并在本地计算 SHA-256。文件随后直接 `PUT` 到对象存储，不经过 Next.js 代理与 Aegis 进程。

- 存到哪里：编辑器「安装包」里的「上传到」选择存储配置或存储池，默认用应用的默认存储。选择只影响之后上传的文件，已上传的留在原处；
  客户端拿到的下载地址不变，是否跳转到真实链接由所在存储的下载方式决定（见 [storage.md](storage.md)「下载方式」）。
- 支持直传的存储：S3 兼容（含 R2）、MinIO、RustFS、阿里云 OSS、腾讯云 COS。其余存储（本地磁盘、WebDAV、网盘类）自动改为分片经服务器上传。
- 存储桶需要允许控制台域名跨域 `PUT`（CORS：`AllowedOrigins` 为控制台地址，`AllowedMethods` 含 `PUT`，`AllowedHeaders` 含 `Content-Type`）。未配置时浏览器会拦下请求，控制台自动改为分片经服务器上传并提示原因。
- 直传时 SHA-256 由浏览器计算后随 `complete` 提交，服务端只能核对大小；经服务器上传时服务端先算出校验值再写入存储，与本地值不一致即判为失败。

### 分片上传

整包 multipart 上传的请求体等于文件大小，会被沿途网关的请求体上限以 413 拦下（nginx、openresty 默认 1 MB）。
控制台因此只用分片：每片 8 MB 起、3 片并发，遇到 413 或反复断线就减半，最小 256 KB，不需要改网关配置。
  响应头里的剩余请求额度低于 60 时自动等到下个限流窗口。

- 断点续传：失败重试、刷新页面后再选同一个文件，只补缺的区间。主动取消会删掉已传部分。
- 分片暂存在 PostgreSQL 的 `app_release_upload_parts`（UNLOGGED，不写 WAL），任意 API 副本都能收；数据库异常重启后分片清空，会话仍在，重新补传即可。
- 完成时先核对 SHA-256，再写入所选存储。每 10 秒一次心跳，停 1 分钟以上可由别的副本接管。
- 未完成的上传合计最多 16 GB，超出回 50383；24 小时没有动静的会话自动清理。数据库所在磁盘要留出相应空间。
- 自己写脚本上传大文件同样用这组接口，`/releases/assets` 的 multipart 接口只适合网关上限以内的文件。

## 外部下载地址的读取

安装包放在自己的网盘或下载站（如 OpenList 的 `/d/…` 链接）时，不必上传到对象存储：

- 只有链接：编辑器里点「改用外部下载地址」，粘贴地址后点「读取」（或按回车）。服务端下载这个文件，
  算出大小与 SHA-256，解析安装包，卡片上显示与上传文件相同的应用信息，并按同一套规则自动填写版本信息。
  读取期间显示下载进度，可以取消；失败时显示原因，可以重试。大小与 SHA-256 仍可手改。
- 手上有文件：照常拖入，本地解析与计算 SHA-256 后点卡片上的「改用外部地址」。上传随即停止，
  解析结果、大小与 SHA-256 保留；粘贴地址再点「读取」时，服务端把远端文件的大小与 SHA-256 与本地文件核对，
  不一致时卡片上标红列出，保存的大小与 SHA-256 以远端文件为准（客户端下载后按它校验）。
- 保存进安装包的是填写的原地址，不是重定向后的临时地址（`finalUrl` 只用于展示）。

服务端实现：

- `ReleaseService.InspectRemoteAsset`（`internal/service/release_asset_inspect.go`）。下载走出海网关的 `release.asset`
  线路，直连时拒绝解析到本机与内网的目标（`BlockPrivateTargets`），最多跟随 10 次重定向。
  文件边下载边算 SHA-256，写进临时文件后解析，结束即删除；上限 2 GB，总时长 30 分钟，连续 60 秒收不到数据即放弃，
  同一进程最多同时读取 3 个（超出返回 42950）。返回网页（`text/html`）且无法解析时提示链接可能需要登录或已经过期。
- 安装包解析在 `pkg/pkginspect`，支持的格式见「安装包解析」：APK 的清单与资源表用 `shogo82148/androidbinary`（MIT）解码，
  位图图标以 data URL 返回（只有矢量自适应图标的应用不返回图标）；v2 / v3 / v3.1 签名块按 Android 官方块结构读取第一张证书
  （宽松许可的 Go 库没有读签名块的实现），证书用 `crypto/x509` 解析；苹果平台的 Info.plist 用 `howett.net/plist`；
  Windows 的 exe 见「Windows 安装包」一节。所有读取都有上限，结构异常的文件按「读不出」处理，能读多少返回多少。
- 响应是一行一个 JSON 的事件流：`progress`（`received`、`total`，`total` 为 0 表示对方没有给出长度）至少每 15 秒一行，
  避免 Cloudflare 等反向代理因长时间没有数据断开连接；客户端断开即取消下载。
- MCP：`releases_inspect_asset` 读取单个地址；`releases_save` 默认先读取缺少 `fileSize` 或 `sha256` 的外部地址并补齐。

## MCP 工具

`releases_*`：列表与详情、保存、`releases_control`（发布、暂停、恢复、撤回、调整灰度、推进阶段、删除）、`releases_set_rollout_plan`、
`releases_bulk`、`releases_duplicate`、`releases_checklist`、`releases_history`、`releases_rule_catalog`、`releases_audiences` /
`releases_save_audience` / `releases_delete_audience`、`releases_estimate_audience`、`releases_client_stats`、`releases_simulate`，
以及上传、渠道与旧版本记录。完整清单见 [mcp/TOOLS.md](../mcp/TOOLS.md)。

## 旧接口

`GET /version/check`（网关）与 `GET /api/user/check-version` 改走新引擎，响应仍是旧形状
`{version: AppVersion, channelName}`，没有更新时 40430。新接入请用 `/releases/check`。
