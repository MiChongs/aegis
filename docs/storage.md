# 存储中心

> 面包屑：[Aegis](../CLAUDE.md) › docs/storage

所有上传（用户上传、头像、云存储、工单附件、横幅、发布包）都经 `StorageService.UploadForApp`
写到一个**存储配置**或一个**存储池**；读取永远按对象记录里的 `config_id` 去原处读。
控制台入口：平台级 `/storage/platform`，应用级 `/storage/app/<appKey>`（`/storage` 按权限跳转）。

## 平台级与应用级

两个作用域各管各的，接口、权限点与控制台页面都分开。服务层统一用 `appID *int64` 表示（`nil` 为平台级），
按 ID 操作前先核对归属（`storage_scope.go` 的 `RequireConfig` / `RequireMigration`、
`ObjectInScope`、`RequireStorageRule`），不归它管的一律 404，不透露那个 ID 是否存在。

| | 平台级 | 应用级 |
|---|---|---|
| 存储源 | `scope = global` | 该应用的 `scope = app` |
| 存储池 | 有 | 无（可写入平台默认的池） |
| 文件 | 全部应用的文件 | 该应用的文件，含写在平台存储源里的 |
| 上传规则 | `scope = platform`，可限定存储源与应用 | 自己建的 `scope = app`；平台给它设的只读可见 |
| 迁移 | 平台存储源之间 | 该应用自有存储源之间 |
| 事件 | 平台存储源与存储池的 | 自有存储源的 |
| 用量 | 全部，另有按应用分布 | 该应用的 |
| CDN、CORS、检测、Cloudflare 接入 | 平台存储源 | 自有存储源（不能加入存储池） |

应用级批量操作里混着别的应用的文件时跳过它们，计入 `skipped`。两个应用的文件指向同一存储里的同一个键时，
彻底删除只删索引，物理文件留到最后一个引用者。平台设下的读取转向（目标是平台存储源）应用不能撤销。

### 权限点

| 平台级 | 应用级 | 管什么 |
|---|---|---|
| `platform:storage:config:{read,write,delete,probe}` | `storage:config:{read,write,delete,probe}` | 存储源、CORS、Cloudflare 接入；`probe` 是检测与恢复写入 |
| `platform:storage:pool:{read,write,delete}` | | 存储池 |
| `platform:storage:migration:{read,write}` | `storage:migration:{read,write}` | 迁移与读取转向 |
| `system:storage:file:{read,download,restore,delete}` | `storage:file:{read,download,restore,delete}` | 文件；`download` 签发访问链接 |
| `system:storage:purge` | `storage:file:purge` | 彻底删除与清空回收站，单独授予 |
| `system:storage:rule:{read,write,delete}` | `storage:rule:{read,write,delete}` | 上传规则 |
| `system:storage:cdn:{read,write,delete}` | `storage:cdn:{read,write,delete}` | CDN 与防盗链 |
| `system:storage:usage:read` | `storage:usage:read` | 用量 |

内置角色：平台管理员有平台级全部权限，彻底删除除外；应用管理员有自己应用的全部权限。

## 提供商

| provider | SDK / 协议 | 直传 | 删除 | CORS | 备注 |
|---|---|---|---|---|---|
| `r2` | aws-sdk-go-v2（S3 API） | ✓ | ✓ | ✓ | 填账户 ID 即可，端点自动拼；可选 API 令牌读真实用量 |
| `s3` | aws-sdk-go-v2 | ✓ | ✓ | ✓ | 任意 S3 兼容端点 |
| `minio` | minio-go | ✓ | ✓ | | |
| `rustfs` | minio-go（与 `minio` 同一实现，统一栈自带的 aegis-rustfs） | ✓ | ✓ | | |
| `aliyun_oss` / `tencent_cos` / `qiniu_kodo` | 各家官方 SDK | OSS、COS ✓ | ✓ | | |
| `webdav` / `onedrive` / `dropbox` / `google_drive` / `azure_blob` | | | ✓ | | Dropbox 超过 150 MB 自动走上传会话 |
| `openlist` | OpenList / AList v3 接口 | | ✓ | | 经 OpenList 使用它挂载的任意网盘 |
| `yun139` | 中国移动云盘个人云（网页版协议） | | ✓ | | 填网页版登录后的 Authorization，到期前自动续期 |
| `pan123` | 123 云盘开放平台 | | ✓ | | 可选直链空间；按接口限速 |
| `alipan` | 阿里云盘开放平台 | | ✓ | | Refresh Token 每次续期都会换新并自动写回 |
| `local` | 本地磁盘 | | ✓ | | 只能是平台级；放在容器里**必须挂持久卷** |

S3 与 R2 共用 `s3StorageProvider` 内核（`storage_provider_impl.go`），差异由构造时注入：端点解析、
SDK 选项、HTTP 客户端。两者都在 `StorageService` 上常驻，按配置指纹缓存 SDK 客户端。

### Cloudflare R2

- 端点：`https://<account>.r2.cloudflarestorage.com`，欧盟 / FedRAMP 管辖区是 `<account>.eu.` / `<account>.fedramp.`；
  地区固定 `auto`，路径风格访问。走出海网关（`newStorageOutboundTransport`）。
- **校验和**：aws-sdk-go-v2 s3 ≥ 1.73 默认给请求附 CRC32 尾部（`aws-chunked` + `x-amz-trailer`），
  分片上传器 transfermanager 还有自己的一份设置。R2 两处都改成 `WhenRequired`，见
  `TestR2ProviderSpeaksS3ToAccountEndpoint`（用记录型 Transport 断言请求形态，不出网）。
- **公开访问**：S3 端点只认签名请求。`base_url` 填自定义域名或 `r2.dev` 子域即可发直链；
  不填时公开链接给预签名 GET（≤ 7 天），永久地址给不出来 —— 所以「公开 + 不代理 + 无域名」保存时拒绝（42284）。
- **真实用量**：可选 `api_token`（Account Analytics 读权限），后台每 5 分钟经 GraphQL
  `r2StorageAdaptiveGroups` 取最新的 `payloadSize + metadataSize`；受管辖区限制的桶名带 `eu_` 前缀。
  与索引用量取大者（分析按小时采样会滞后，索引看不到不经 Aegis 写入的对象）。
- **CORS**：浏览器直传要求桶允许控制台来源 PUT，控制台「一键配置 CORS」调 `PutBucketCors`。

### Cloudflare 快速接入（cloudflare-go v7）

`storage_cloudflare.go`。管理员贴一个 Cloudflare API 令牌，其余经 SDK 代办，令牌只在请求里用、不落库
（请求体里的 `token` 由审计中间件按键名抹除）：

1. **连接**：`Accounts.List` 列账户；先按用户令牌 `User.Tokens.Verify` 校验，不行再逐个账户
   `Accounts.Tokens.Verify`（账户令牌）。SDK 会读 `CLOUDFLARE_API_KEY` 等环境变量，客户端显式删掉那几个头。
2. **选桶**：三个管辖区各 `R2.Buckets.List` 一次（默认区失败即令牌没有 R2 权限，欧盟 / FedRAMP 失败忽略），
   已接入的桶标出存储源名；`Zones.List` 按账户列域名；可直接 `R2.Buckets.New` 建桶。
3. **一键配置**（`/cloudflare/setup`）：
   - 凭据：签发只能读写这个桶（`com.cloudflare.edge.r2.bucket.<账户>_<管辖区>_<桶>`）外加账户分析读的令牌，
     权限组按名称查（`Workers R2 Storage Bucket Item Write` / `Account Analytics Read`）；按连接时识别的令牌种类先走
     账户令牌或用户令牌的签发接口，失败再试另一种。也可选「使用当前令牌」。S3 凭据由令牌派生：
     Access Key ID = 令牌 ID，Secret = 令牌值的 SHA-256；令牌值同时存为 `api_token` 读用量。
   - 公开访问：私有（经代理）/ `Domains.Managed.Update` 开 r2.dev / `Domains.Custom.New` 绑自定义域名（已绑跳过）。
   - CORS：`CORS.Get` 后保留其他规则，只替换 id 为 `aegis-direct-upload` 的那条。
   - 保存存储源（`ConfigID` 非 0 时更新原存储源，用于换凭据）→ 深度检测（新令牌要几秒才在 S3 端点生效，
     失败间隔 3 秒重试，至多 5 次）→ 可选加入存储池。
   凭据或保存失败就停；其余步骤失败只记在步骤里。
4. 控制台的「在 Cloudflare 创建令牌」用账户令牌模板链接预填权限：
   `workers_r2:edit`、`account_api_tokens:edit`、`account_settings:read`、`account_analytics:read`、`zone:read`。

测试：`TestCloudflareQuickSetupIntegration` 用假 Cloudflare API（httptest）与内存 S3（RoundTripper）走完全程，
断言令牌策略、CORS 合并、派生凭据、r2.dev、加入池、经池写入落到 R2。

## 下载方式（`download_mode`）

| 取值 | 交出去的地址 | 访问时 |
|---|---|---|
| `proxy` | `/api/storage/proxy/{token}` | Aegis 读出内容再转发 |
| `redirect` | 同上 | 现取一个真实下载链接，302 过去，流量不经过 Aegis |
| `public` | 存储的公开地址（自定义域名、CDN） | 与 Aegis 无关；只有公开访问的存储可选 |

`redirect`（`storage_direct_link.go`）交出去的仍是代理地址：它可以永久有效，IP / Referer 名单照常判定，
迁移之后也不用改。各家的真实链接都是短时的，过期后再访问一次代理地址就有新的。

| 提供商 | 真实链接的来源 |
|---|---|
| `r2` / `s3` / `minio` / `rustfs` / `aliyun_oss` / `tencent_cos` / `qiniu_kodo` / `azure_blob` | 本地签名的限时下载地址；配了 CDN（私有存储须开签名）或公开域名时走域名 |
| `onedrive` / `dropbox` | 对方接口给的临时下载地址 |
| `openlist` | `/api/fs/get` 的 `raw_url`，请求时带上访问者的 IP 与 User-Agent |
| `yun139` / `pan123` / `alipan` | 各自的下载地址接口；`pan123` 开了直链空间时用直链 |

`local`、`webdav`、`google_drive` 的下载地址离不开凭据，只能选 `proxy`（保存时返回 42300）。

出现下面的情况时，这一次下载由服务器转发，日志记「取直链失败，改由服务器转发」：对方接口报错；链接指向内网地址或只在内网有效的主机名；
客户端走 HTTPS 而链接是 HTTP。深度检测的「直链」一步会从真实链接下载探测文件，并说明是否会退回转发。

找对象的顺序与读取相同（原处 → 转向 → 池内其他成员），用的是对象所在那个存储的下载方式。需要请求对方接口才能拿到的链接在 Redis 里缓存到
临近过期；与访问者绑定的（`PerClient`）不缓存；对象删除或覆盖时清掉。跳转响应带 `Cache-Control: no-store` 与 `Referrer-Policy: no-referrer`。

`proxy_download` 由 `download_mode` 推出（`public` 为假，其余为真），只传 `proxy_download` 的旧调用照常可用。
新建时没有指定下载方式：四家网盘类用 `redirect`，其余用 `proxy`。

## 网盘类存储

`yun139`、`pan123`、`alipan` 共用一套驱动（`storage_drive.go`）：对象键的每一级目录对应网盘里的文件夹，文件夹 ID 有缓存；
上传按对方要求先算摘要（SHA-256 / MD5），内容不能回退时先写临时文件；分片上传；覆盖写在新文件传完之后再删旧文件。

凭据（`storage_drive_auth.go`）：访问令牌存 Redis，多个实例共用一次换取（按配置加锁）。会轮换的凭据写回数据库时比较旧值
（`PatchStorageConfigData`），管理员刚改过的凭据不会被覆盖。凭据失效时检测会报出原因，更新配置即可恢复。

协议参考 OpenList 的公开行为与各家开放平台文档，代码独立编写。`yun139` 使用网页版接口，移动云盘调整接口后可能需要更新。

自建 OpenList 要让 Aegis 能访问到：出站请求拒绝本机与私有网段，请给它一个公网域名。

## 时限

- 上传：30 秒起步，按每秒 256 KB 估算，最长 3 小时；内容能回退才重试，重试从头传。
- 下载转发：不限总时长，对方 60 秒没有数据即断开。

## 写入目标解析（`resolveWriteTarget`）

1. 指定了名称：先按存储配置名（应用级优先、平台级其次），找不到再按**池名**；
2. 没指定：应用有自己的存储配置就用应用的；否则走**默认池**；没有默认池再用平台默认配置。

云存储配置页的「存储」下拉里同时列出配置与池（`provider = "pool"`）。

## 存储池

一个池 = 多个**平台级**存储配置 + 选择策略。成员属性：优先级（小的先用）、权重、容量上限（0 不限）、
角色（`active` / `standby` 备用，所有 active 都不可写时才用 / `readonly` 只读排空）。

| 策略 | 行为 |
|---|---|
| `priority` | 按优先级写满一个再用下一个 |
| `round_robin` | 在可写成员间轮流 |
| `weighted` | 按权重无放回随机（Efraimidis–Spirakis） |
| `least_used` | 占用比例低的先写（不限容量按 1 PiB 折算） |

一次写入（`uploadToPool`）：

1. 内容做成可重读的（能 Seek 的记起点，否则落临时文件，不进内存）；
2. 按策略排出成员顺序，跳过停用、只读、退避中、放不下的成员；
3. 依次尝试，至多 `max_attempts` 个。**只有存储后端的错误**（`storageBackendError`：网络、鉴权、对方 5xx）
   才换下一个成员；规则、参数、治理类错误换谁都一样，直接返回；
4. 成功：就地累加用量，越过预警线 / 写满记事件；有成员失败过则记一条「切换」事件；
5. 一个都没试成：全因容量 → **50780 / 507**；否则 **50383 / 503**。

### 退避

健康记录按存储配置记（`storagePoolEngine`，进程内）。连续失败第 n 次冷却 `10s·2^(n-1)`，封顶 15 分钟，
±20% 抖动。冷却期满即半开放行一次；后台每 30 秒对冷却期满的成员做一次 `HealthCheck`，成功即恢复，
不必等真实写入去撞。控制台可以手动「恢复写入」清除退避。

### 用量与预警

容量按 `storage_objects` 汇总（含回收站里的，它们在清除前仍占空间），60 秒缓存，写入后就地累加。
后台每 5 分钟重算一次并检查各池成员：超过 `warn_percent` 记 `near_full`，写满记 `full`。
同一成员同一种事件 10 分钟内只记一条；事件保留 30 天。

## 读取：转向与池内回退（`openStoredObject`）

1. 配置启用时先在原处读；
2. 找不到（或配置已停用）且设了 `redirect_config_id`，去转向的配置读（至多 4 跳）；
3. 还找不到，且原配置在开了 `read_fallback` 的池里，去池里其他成员读同一个键。

只有「对象不存在」才往下找（`isStorageObjectNotFound`：本地 / 网盘的 404、`os.ErrNotExist`、
S3 的 `NoSuchKey` / `NotFound`、OSS / COS / Azure 各自的不存在错误）；网络、鉴权故障原样返回。
`DeleteObject` 同样跟着转向删目标配置里的对象与索引，免得修订裁剪在目标存储里留孤儿。

## 迁移

把一个配置里**已索引**的对象逐个复制到同一作用域的另一个配置（平台级之间，或同一应用自有的之间），键不变（`storage_migration.go`）。

- 复制成功：索引行改记到目标配置（文件管理、用量跟着走）；可选删除源对象。
- 完成后设读取转向：散落在各处的 `storage://` 引用、云存储修订、头像记录都不用改。
  **删除源对象必须同时开启转向**，否则那些引用就读不到了。
- 源对象已丢失（提供商答复不存在；本地存储的根目录整个不存在也算，典型是容器本地盘随部署清空、
  新挂的卷是空的）：先找数据库里的字节副本 —— 头像副本 `avatar_asset_blobs`（size 0 对应
  `base_key`，其余对应 `variants` 里同尺寸的键）、云存储修订 `content` —— 写回目标，
  计入 `copiedObjects` 与 `recoveredObjects`；没有副本的索引改到目标并标记 `status = 'missing'`，
  计入 `skippedObjects`（控制台显示「源已丢失」）。两种都不算失败，任务照常推进。
- 断点：按 `storage_objects.id` 游标推进，进程重启从游标继续；并发 4，单对象 30 分钟超时。
  整批全失败（多半是目标不可用）就停在 `failed`。「继续 / 重试」（`resume`）把游标归零、
  失败计数清零后重扫源配置：已迁走的对象索引早不在源配置，重扫只会碰到失败和还没处理的那些。

## 上传规则（`storage_rules.go`）

规则按 `config_id` / `app_id` 叠加（为空即全部），平台级与应用级（`scope`）的同时生效，可用 `uploaderTypes` 限定只管 `user` 或 `admin`
（免得「只许图片」把云存储的 JSON、发布包一起拦掉）。在 `uploadWithConfig` 里、魔数识别之后执行。

| 类型 | rule_data | 拦截 |
|---|---|---|
| `upload_limit` | `{maxBytes}` | 41300 / 413 |
| `file_type` | `{mode: allow\|deny, extensions, mimeTypes}`（`image/*` 通配） | 41500 / 415 |
| `path_pattern` | `{mode, patterns}`（`*` 不跨目录，`**` 跨任意层） | 42278 / 422 |
| `quota` | `{maxBytes, maxFiles}`（按应用，可再限定存储） | 41301 / 413 |

## CDN 与防盗链（`storage_cdn.go`）

- 公开直链：配了 CDN 域名就用 `协议://域名/对象键`；开了签名附 A 型鉴权 `auth_key`
  （阿里云 / 腾讯云等通用）。永久地址不签名（签了就不永久），改发代理地址。
- 代理下载：IP 白名单（IP / CIDR）、Referer 黑白名单（域名、`*.域名`、完整地址；**空 Referer 放行**）、
  缓存时长覆盖 `Cache-Control`。设置 30 秒缓存，保存即失效。

## 文件管理

「永久删除」与回收站清理会**真正删除存储里的对象**（经 `StorageService.DeleteObject`）；
删除失败的对象索引保留在回收站，可再试，不会变成桶里没人知道的孤儿。用量快照每天采集一次，
控制台也能手动采集。

## 接口

应用级前缀 `/api/admin/apps/:appkey/storage`（处理函数与平台级共用，作用域取自路径）：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/overview` | 自有存储源（用量、健康、能力）、可用的平台存储、写入目标、文件汇总、最近迁移 |
| GET / POST | `/configs` | 自有存储源列表 / 新建 |
| GET / PUT / DELETE | `/configs/:configId` | 详情 / 修改（没给的字段不变）/ 删除 |
| POST | `/configs/:configId/{test,probe,reset-health}` | 连通测试 / 深度检测 / 恢复写入 |
| GET / PUT | `/configs/:configId/cors` | 桶 CORS |
| DELETE | `/configs/:configId/redirect` | 撤销读取转向 |
| POST | `/cloudflare/{connect,resources,buckets,bucket,setup}` | Cloudflare 接入 |
| GET / POST | `/migrations`、`/migrations/:migrationId`、`…/{pause,resume,cancel}` | 迁移 |
| GET | `/events`、`/usage`、`/usage/history` | 事件与用量 |
| GET | `/objects`、`/objects/:objectId`、`…/thumbnail` | 文件 |
| POST / DELETE | `/objects/:objectId`、`…/{link,restore,permanent}`、`/objects/batch/{delete,restore,purge}`、`/trash/cleanup` | 文件操作 |
| GET / POST / PUT / DELETE | `/rules`、`/rules/:ruleId` | 上传规则 |
| GET / PUT / DELETE | `/cdn/:configId` | CDN 与防盗链 |

平台级的文件、规则、CDN 与用量在 `/api/admin/system/storage` 下，路径与上表相同；批量操作按动作分成
`/objects/batch/{delete,restore,purge}`，各用各的权限点（`/objects/batch` 把动作写在请求体里，同样按动作核对）。

其余平台级接口的前缀是 `/api/admin/platform/storage`：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/overview` | 全部平台级配置（密钥打码）+ 用量 + 健康 + 能力 + 所在池；全部池；最近迁移；默认写入目标 |
| GET | `/events?poolId=&configId=&level=&limit=` | 运行事件 |
| POST | `/usage/collect` | 立即采集用量快照 |
| GET / POST | `/pools` | 列表 / 新建 |
| GET / PUT / DELETE | `/pools/:poolId` | 详情 / 整体替换（含成员）/ 删除 |
| POST | `/pools/:poolId/simulate` | `{size}` → 成员顺序与每个成员会不会被尝试 |
| POST | `/configs/:configId/probe` | 深度检测：连通 → 写入探测对象 → 读回比对 → 直链（下载方式为 `redirect` 时）→ 删除 |
| POST | `/configs/:configId/reset-health` | 清除退避 |
| GET / PUT | `/configs/:configId/cors` | 读 / 写桶 CORS（`{origins}`） |
| DELETE | `/configs/:configId/redirect` | 撤销读取转向 |
| POST | `/cloudflare/connect` | `{token}` → 令牌种类、状态、能访问的账户 |
| POST | `/cloudflare/resources` | `{token, accountId}` → 三个管辖区的桶（标出已接入的）与域名 |
| POST | `/cloudflare/buckets` | 建桶 `{token, accountId, bucket, jurisdiction, locationHint}` |
| POST | `/cloudflare/bucket` | 桶的 r2.dev、自定义域名与 CORS 现状 |
| POST | `/cloudflare/setup` | 一键配置，返回逐步结果、存储源与检测结果 |
| GET / POST | `/migrations` | 列表 / 新建（`{sourceConfigId, targetConfigId, deleteSource, setRedirect}`） |
| GET | `/migrations/:migrationId` | 进度 |
| POST | `/migrations/:migrationId/{pause,resume,cancel}` | 控制 |

存储配置的增删改查在 `/api/admin/platform/storage-config/{list,detail,create,update,delete,test}`（平台级）与
`/api/admin/app/storage-config/…`（应用级，另有 `GET providers` 返回提供商目录）；`config_data` 整份保存，密钥留空表示不改。

MCP 的 `storage_` 工具覆盖本页全部接口，清单见 [mcp/TOOLS.md](../mcp/TOOLS.md)。

## 测试

- 作用域隔离（真实 PG）：`… -run TestStorageScopeIntegration`，两个应用共用一个平台存储源，
  逐项核对存储源、文件、规则、迁移、转向、事件与用量互不越界；
  权限侧是 `go test ./internal/authz -run 'TestStorageScopesAreSeparate|TestStorageFilePermissionsAreIndependent'`。

- 网盘与直链（本机模拟各家协议，不出网）：
  `go test ./internal/service -run 'TestOpenList|TestYun139|TestPan123|TestAlipan|TestDropbox|TestStorageCredentials|TestDirectLink|TestClientReachable|TestApplyDownloadMode'`
- 直链跳转集成（真实 PG）：`… -run TestStorageDirectLinkIntegration`，覆盖跳转、链接打不开时转发、切换下载方式、删除后失效、凭据写回。
- 单元：`go test ./internal/service -run 'TestBackoff|TestPlan|TestR2|TestDecodeR2|TestCDN|TestNormalizeAndEnforce|TestRewindable'`
- 集成（真实 PG + 三个本地存储，一个故意坏掉）：
  `AEGIS_TEST_PG_DSN=postgres://postgres@127.0.0.1:55432/postgres go test ./internal/service -run TestStoragePoolIntegration`
  覆盖故障切换与退避、写满换成员、507、上传规则、迁移 + 转向（源停用后旧永久地址照样可读）、永久删除真删文件。
- 迁移丢失恢复：`… -run TestStorageMigrationRecoveryIntegration`（根目录不存在的本地源、头像与云修订副本写回、
  missing 标记、重试从头扫）。
