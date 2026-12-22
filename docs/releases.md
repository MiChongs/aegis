# 发布中心

应用的版本发布：多安装包、富文本与 Markdown 更新说明、定时发布、渠道、可见范围、定向、灰度与更新漏斗统计。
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
| 定向 | 地区、语言（前缀匹配）、机型（包含匹配）、ABI、系统版本范围、来源版本范围、排除名单，同时设置时取交集 |
| 内测名单 | 用户 ID 或设备 ID；命中即收到，跳过定向与灰度（排除名单仍然优先） |
| 灰度 | `rolloutPct` 0–100，按「版本 ID + 用户（未登录时为设备）」稳定哈希分桶：放量变大时已进入的人不会被踢出。未登录又没有设备 ID 的请求不参与非全量灰度 |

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

### 检测规则

1. 候选：下发中的版本、平台匹配（`all` 匹配一切）、版本码高于当前、渠道 / 可见范围 / 定向 / 灰度全部通过
2. 目标：候选中版本码最高的那个；按客户端 `abis` 的偏好顺序选包，没有匹配时用 `universal`，再没有用第一个
3. 更新类型取跨越的全部版本中最重的一档：中间任何一个是强制，结果就是强制（`forceReason=skipped`）；
   目标本身强制为 `release`；当前版本低于任一跨越版本的 `minSupportedCode` 为 `unsupported`
4. `changelog` 列出跨越的全部版本（最多 20 个，倒序）
5. 有更新时计一次「下发」；漏斗事件按「主体 + 版本 + 事件 + 天」去重

## 网关接口（`/api/v1/apps/{appKey}`）

检测、最新版本、历史与上报免登录；带 Bearer 令牌时按该用户定向，令牌无效按未登录处理。
Kotlin SDK：`client.releases.*`（已登录时自动带令牌）。

### `GET /releases/check`

| 参数 | 说明 |
|---|---|
| `versionCode` | 必填，当前版本码 |
| `platform` | 默认 `android`。取值：`android`、`android_tv`、`ios`、`harmony`、`windows`、`macos`、`linux`、`web`；版本的平台为 `all` 时各平台都收。电视版（另一个安装包）报 `android_tv`，与手机版的 `android` 互不下发 |
| `abis` | 逗号分隔，按偏好排序（Android：`Build.SUPPORTED_ABIS`） |
| `osVersion` | 系统版本（Android：API Level） |
| `deviceId` | 设备标识，同一设备保持不变；用于灰度与内测名单 |
| `model` / `locale` / `region` | 机型、语言标签（`zh-CN`）、地区码（`CN`） |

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

没有更新时只有 `hasUpdate=false`、`currentVersionCode`、`checkedAt`、`nextCheckAfter`。
`downloadUrl` 对存储中的安装包是永久代理地址（签名令牌，不依赖 Redis），安装包被删除后才会失效。

### `GET /releases/latest`

参数：`platform`、`deviceId`。返回这个人此刻能拿到的最新版本（不比较版本码，结构同 `release`）；没有时 `data` 为 `null`。
**未登录时只返回公开且已全量的版本**；登录后按用户的渠道、定向与灰度返回。官网下载区用它。

### `GET /releases`

参数：`page`、`limit`（≤50）、`platform`、`deviceId`。可见的版本历史，可见性规则同 `latest`。
`data`：`{items, page, limit, total, totalPages}`。

### `POST /releases/events`

```json
{"releaseId": 12, "event": "downloaded", "assetId": 40, "deviceId": "…"}
```

`event`：`downloaded`（开始下载）/ `installed`（新版本首次启动）/ `failed`（下载、校验或安装失败）/ `dismissed`（用户跳过此版本）/
`install_issue`（安装没有失败、但走了退路，例如确认页没弹出、改交系统安装器；不计漏斗）。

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

版本发布、修改（下发中）、暂停、恢复、撤回、调整灰度时，向该应用的全部在线连接推送 `release.changed`：
`data = {action, releaseId, version, versionCode, updateType, platform}`，`action` 为 `published` / `updated` / `paused` / `revoked`。
客户端收到后重新检测即可，事件本身不携带安装包地址。

## 管理端接口（`/api/admin/apps/{appKey}`，权限 `version:read` / `version:write`）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/releases` | 列表：`status`、`platform`、`channelId`、`keyword`、`page`、`limit` |
| `POST` | `/releases` | 新建（落在草稿） |
| `GET` | `/releases/overview` | 总览：各状态计数、灰度中数量、各渠道最新下发版本、近 14 天漏斗 |
| `GET` | `/releases/storage-targets` | 上传安装包可选的存储：`{options, default, defaultError}`，`options` 含应用级与平台级存储配置、存储池，`default` 是不指定时的去向 |
| `POST` | `/releases/assets` | 上传安装包（multipart，`file` 字段，≤2 GB；`config_name` 指定存储配置或存储池的名称，省略为默认），返回 `{reference, downloadUrl, fileName, fileSize, sha256, abi, storageName, storageProvider}`；`reference` 填进安装包的 `url`，`abi` 由文件名猜出 |
| `POST` | `/releases/assets/presign` | 申请浏览器直传：`{fileName, fileSize, contentType?, configName?}` → `{mode, method, uploadUrl, headers, token, expiresAt, provider, reason}`。`mode=direct` 时浏览器带 `headers` 直接 `PUT` 到 `uploadUrl`（1 小时内有效）；`mode=server` 表示当前存储不支持直传，改用上面的 multipart 接口 |
| `POST` | `/releases/assets/complete` | 直传完成：`{token, sha256?}` → 与 multipart 上传相同的结果。服务端 HEAD 一次确认对象存在且大小与申请时一致，令牌只能用一次 |
| `POST` | `/releases/assets/inspect` | 读取外部下载地址：`{url, fileSize?, sha256?}`。服务端下载文件，算大小与 SHA-256 并解析安装包，见下文「外部下载地址的读取」。参数错误按普通 JSON 信封返回；开始下载后响应为 `application/x-ndjson` 事件流，最后一行是 `result`（`{url, finalUrl?, fileName, fileSize, sha256, contentType?, abi, info?, parseError?, mismatches}`）或 `error`（`{code, message}`） |
| `POST` | `/releases/notes/preview` | 更新说明预览：`{format, markdown, notes, toolChanges?}` → `{format, html, summary}`，与保存走同一条渲染与净化（含生成的「工具更新」一节），不落库 |
| `GET` | `/releases/tool-catalog` | 工具目录（见上文「工具变更」），还没推送过时 `tools` 为空 |
| `PUT` | `/releases/tool-catalog` | 整份替换工具目录：`{tools: [{id, title, category}], source}`；权限点 `version:release:catalog` |
| `POST` | `/releases/simulate` | 模拟检测：`{versionCode, platform, userId, deviceId, abis, osVersion, deviceModel, locale, region}` → `{result, decisions}`，`decisions` 给出每个候选版本能否收到与原因 |
| `POST` | `/releases/import` | 导入历史版本，保留原始发布时间（见下文「导入历史版本」）；权限同发布（`version:release:publish`） |
| `GET` | `/releases/{rid}` | 详情 |
| `PUT` | `/releases/{rid}` | 更新（字段缺省不修改；`assets` 提交即整组替换，带 `id` 的保留下载计数；`channelId` 为 `null` 或 `0` 表示不限渠道） |
| `DELETE` | `/releases/{rid}` | 删除（下发中的不能删） |
| `POST` | `/releases/{rid}/publish` | `{publishAt?}`：省略或已过去为立即发布，否则定时发布；没有安装包不能发布 |
| `POST` | `/releases/{rid}/pause` | 暂停下发 |
| `POST` | `/releases/{rid}/resume` | 恢复下发 |
| `POST` | `/releases/{rid}/revoke` | 撤回 |
| `PUT` | `/releases/{rid}/rollout` | `{rolloutPct}` 调整灰度 |
| `GET` | `/releases/{rid}/stats` | 漏斗与安装问题明细：`{total, daily[], issues[]}`，近 14 天 |

新建 / 更新的请求体：

```json
{
  "version": "1.1.0", "versionCode": 1010099, "title": "秋季更新",
  "notesFormat": "markdown", "notesMarkdown": "## 新增\n- **钢琴**\n- <span style=\"color:#D32F2F\">重要</span>",
  "toolChanges": [{"toolId": "piano", "type": "new", "notes": ["88 键与节拍器"]}],
  "platform": "android", "minOsVersion": "7.0", "updateType": "recommended", "minSupportedCode": 1000099,
  "visibility": "public", "rolloutPct": 20, "channelId": null,
  "targeting": {
    "testerUserIds": [1], "testerDeviceIds": [], "excludeUserIds": [], "excludeDeviceIds": [],
    "regions": ["CN"], "locales": ["zh"], "deviceModels": [], "abis": [],
    "minOsVersion": 24, "maxOsVersion": 0, "minSourceVersionCode": 0, "maxSourceVersionCode": 0
  },
  "assets": [{"id": 0, "abi": "arm64-v8a", "label": "", "url": "storage://1/apps%2F10000%2Freleases%2F…", "fileSize": 52428800, "sha256": "…"}]
}
```

管理端视图在公开视图之外还有：`status`、`effectiveStatus`、`visibility`、`targeting`、`rolloutPct`、`minSupportedCode`、
`publishAt`、`downloadCount`、`createdBy`、`createdAt`、`updatedAt`，以及安装包的落库地址 `url`。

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
`platforms`、`min/max_version_code` 不参与新的检测，灰度与定向一律设在版本上。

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

控制台发布编辑器在浏览器里解析安装包（APK 的清单、资源表、v2/v3 签名证书，AAB 的 protobuf 清单，
IPA 的 Info.plist，HAP 的 module.json，exe 的版本资源、图标与 Authenticode 签名），自动填写版本名、版本码、平台与最低系统要求，
并在本地计算 SHA-256。文件随后直接 `PUT` 到对象存储，不经过 Next.js 代理与 Aegis 进程。

- 存到哪里：编辑器「安装包」里的「上传到」选择存储配置或存储池，默认用应用的默认存储。选择只影响之后上传的文件，已上传的留在原处；
  客户端拿到的下载地址不变，是否跳转到真实链接由所在存储的下载方式决定（见 [storage.md](storage.md)「下载方式」）。
- 支持直传的存储：S3 兼容（含 R2）、MinIO、RustFS、阿里云 OSS、腾讯云 COS。其余存储（本地磁盘、WebDAV、网盘类）自动退回经服务器上传（受同源代理 1 GB 上限约束）。
- 存储桶需要允许控制台域名跨域 `PUT`（CORS：`AllowedOrigins` 为控制台地址，`AllowedMethods` 含 `PUT`，`AllowedHeaders` 含 `Content-Type`）。未配置时浏览器会拦下请求，控制台自动改为经服务器上传并提示原因。
- 直传时 SHA-256 由浏览器计算后随 `complete` 提交，服务端只能核对大小；经服务器上传时服务端先算出校验值再写入存储，与本地值不一致时控制台判为上传失败。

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
- 安装包解析在 `pkg/pkginspect`，字段与浏览器端解析器一致：APK 的清单与资源表用 `shogo82148/androidbinary`（MIT）解码，
  位图图标以 data URL 返回（只有矢量自适应图标的应用不返回图标）；v2 / v3 / v3.1 签名块按 Android 官方块结构读取第一张证书
  （宽松许可的 Go 库没有读签名块的实现），证书用 `crypto/x509` 解析；IPA 的 Info.plist 用 `howett.net/plist`；
  HAP 读 `module.json`；AAB 只记录文件与架构；Windows 的 exe 见「Windows 安装包」一节。
- 响应是一行一个 JSON 的事件流：`progress`（`received`、`total`，`total` 为 0 表示对方没有给出长度）至少每 15 秒一行，
  避免 Cloudflare 等反向代理因长时间没有数据断开连接；客户端断开即取消下载。
- MCP：`releases_inspect_asset` 读取单个地址；`releases_save` 默认先读取缺少 `fileSize` 或 `sha256` 的外部地址并补齐。

## 旧接口

`GET /version/check`（网关）与 `GET /api/user/check-version` 改走新引擎，响应仍是旧形状
`{version: AppVersion, channelName}`，没有更新时 40430。新接入请用 `/releases/check`。
