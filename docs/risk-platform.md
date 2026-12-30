# 风控平台（Risk Platform）

取代 `internal/service/risk_*.go` 那一套进程内风控中心。风控从主服务里拆出来，成为一组独立微服务，
主服务只保留一个很薄的接入层（`RiskService.Guard` / `riskHook` 的签名不变，业务调用点不用改）。

## 组件分工

| 组件 | 在风控里干什么 | 为什么是它 |
|---|---|---|
| **CloudWeGo Kitex** | 决策服务的 RPC（主服务 → `risk-decision`、`risk-admin` → `risk-decision`） | 长连接多路复用 + 客户端负载均衡，决策是每个登录 / 下单都要走的热路径 |
| **CloudWeGo Hertz** | `risk-admin` 的 HTTP 管理接口（控制台经主服务反向代理过来） | 与 Kitex 同一套治理（注册发现、链路追踪） |
| **etcd** | ① Kitex / Hertz 服务注册与发现 ② 配置发布通道：发布版本写到 `/aegis/risk/release/…`，决策实例 watch 热加载 ③ 单例任务的选主（名单过期清理）④ Milvus 元数据 | 强一致 + watch，发布一次全部实例秒级生效 |
| **Redis Cluster** | 名单精确值索引、实时滑窗计数（决策服务自己维护）、RisingWave 写回的流式特征、图 / 向量特征缓存、请求幂等 | 决策热路径上唯一同步依赖的存储，分片水平扩展 |
| **RisingWave** | 流式特征：从 NATS JetStream 读事件，按控制台配置生成的物化视图做长窗口聚合（24h 支付金额、7d 设备数、网段注册数……），用 Redis Sink 写回 Redis Cluster | 写 SQL 就是写特征，窗口与去重由流引擎负责，不在决策路径上算 |
| **Flink CEP** | 行为序列模式：「失败 N 次后成功」「注册后 10 分钟内换 5 台设备登录」「改密后立刻支付」等，命中后发告警事件，由 `risk-ingest` 执行处置 | 跨事件、有时序、有 within 的模式只有 CEP 好写 |
| **NebulaGraph** | 关系图：用户 / 设备 / IP / 网段 / 手机 / 邮箱 / 邀请 / 支付账号。决策时取图特征（同设备账号数、二度黑邻居数、邀请树规模），用户详情页画完整关系图 | 多跳关联查询 |
| **Milvus** | 设备码向量：按设备码字符召回候选、再按编辑距离打分，找出「设备码只差一两个字符」的设备（脚本批量生成、改机改码），以及其中有多少已封禁。型号、系统版本不参与比较，同型号的正常手机不会被当成相似 | ANN 召回 + 精确重排 |
| **ClickHouse** | 决策流水（含完整轨迹）、业务事件、CEP 告警、处置记录；总览大盘、决策检索、用户风险时间线 | 列存分析，亿级流水秒级聚合 |
| **expr-lang/expr** | 规则条件与派生特征表达式（编译一次、零反射求值） | 已在项目里用，表达式语法与旧规则兼容 |
| **gorules/zen-go** | 决策流（JDM 决策表 / 决策图）：分数段 × 模型分 × 命中 → 处置。控制台用 `@gorules/jdm-editor` 可视化编辑 | 业务同学能看懂的决策表，有官方可视化编辑器 |
| **open-policy-agent/opa** | 最终裁决策略（Rego）：白名单兜底、会员保护、验证码可用性、哪些场景允许自动封禁……以库的形式嵌在决策服务里 | 护栏与合规规则需要可测试、可审计的策略语言 |
| **dmitryikh/leaves** | 树模型推理（LightGBM / XGBoost），模型文件在控制台上传、存对象存储（RustFS），按特征映射喂入 | 纯 Go 推理，无 CGO、微秒级 |

PostgreSQL（独立库 `aegis_risk`）是配置与名单的权威存储；NATS JetStream（与主服务共用）是全部事件的总线。

## 服务

```
            ┌───────────── 控制台 ─────────────┐
            │  /api/admin/system/risk/*        │
            ▼                                  │
     aegis-server ──反向代理（签名身份头）──► risk-admin (Hertz :8891)
       │  Guard() ── Kitex ──► risk-decision (:8890) ◄── Kitex ── risk-admin（模拟 / 回放）
       │                         │  │  │  │
       │                         │  │  │  └─ OPA / zen / expr / leaves（进程内）
       │                         │  │  └──── Redis Cluster（名单、滑窗、流式特征、缓存）
       │                         │  └─────── NebulaGraph（图特征）  Milvus（向量特征）
       │                         └────────── etcd（发布版本 watch、注册）
       │
       ├─ 业务事件 risk.event.*  ─┐
       │                         ▼
       │                  NATS JetStream (RISK 流) ──► RisingWave ──Redis Sink──► Redis Cluster
       │                         │  ▲                └► Flink CEP ──► risk.cep.alert.*
       │                         │  └── risk.decision.*（决策服务发布）
       │                         ▼
       │                  risk-ingest ──► ClickHouse / NebulaGraph / Milvus / 名单落库
       │
       └◄─ risk.command.*（RISK_CMD 流：封号、防火墙封禁、踢会话）── risk-decision / risk-ingest
```

| 服务 | 入口 | 职责 |
|---|---|---|
| `risk-decision` | `services/risk/cmd/risk-decision` | 在线决策：`Evaluate` / `Simulate` / `Explain`。无状态，可水平扩容 |
| `risk-admin` | `services/risk/cmd/risk-admin` | 管理接口：场景、特征、规则、决策流、策略、模型、名单、事件模式、发布、决策检索、复核、关系图；`migrate` 子命令初始化全部存储 |
| `risk-ingest` | `services/risk/cmd/risk-ingest` | 事件落地：ClickHouse 批量写、图与向量更新、名单命令持久化、CEP 告警处置 |
| `risk-cep` | `services/risk/cep`（Java / Maven） | Flink 作业，模式由 `risk-admin` 下发 |

所有 Go 服务与主服务在同一个 Go 模块里（同 `services/listentogether`），各自只编译自己的入口。

## 地理风控

区域、访问规则与异地登录判定是风控平台的一部分，整份发布到 etcd 的 `/aegis/risk/release/geo`，主服务防火墙、决策服务与 risk-ingest 共用 `services/risk/geopolicy` 判定，见 [risk-geo.md](risk-geo.md)。

## 多场景

**场景**是一等配置：键（`login`、`register`、`payment`……或自定义）、作用应用、入参字段（类型化）、超时预算、
失败策略（放行 / 拒绝）、是否接得了验证码、默认处置。主服务内置的 12 个接入点各对应一个内置场景；
自定义场景可由远程函数等调用方直接走 Kitex 接口评估。

每个场景的决策管线固定为 8 步，每一步的**内容**在控制台可视化配置：

1. **装配**：入参归一（IP → 网段 / 国家 / ASN，邮箱 → 域名，手机号 → 号段）
2. **名单**：精确值查 Redis Cluster，网段 / ASN / 国家 / UA 关键词 / 邮箱域名 / 号段 走内存快照
3. **特征**（并行、各有预算，超时记「降级」不阻塞）：实时滑窗计数、流式特征、图特征、向量特征
4. **派生特征**：expr 表达式
5. **规则**：expr 条件 → 命中、维度分、强制处置；观察模式只留痕
6. **模型**：leaves 推理 → 概率分
7. **决策流**：zen JDM（决策表 / 决策图），没配时按分数段
8. **策略**：OPA Rego 裁决最终处置与要执行的命令

之后：处置命令（名单立即写 Redis、持久化与封号走 `risk.command.*`），决策事件同步发 JetStream（NATS 不可用时
落本地 bbolt 待发队列，恢复后补发，`Nats-Msg-Id` 去重）。

### 国内网络

风控对一个地址的全部网络判断都离线完成，数据随代码嵌入，不调外部接口。两个包：

- `services/risk/netclass`（主服务也用）：地址属于哪类网络。
- `services/risk/netgeo`（只在风控服务里）：属地与 ASN。

数据用 `scripts/update-network-data.sh` 刷新，来源与许可见 `netclass/cidr/NOTICE.md`、`netgeo/db/NOTICE.md`：

| 数据 | 来源 | 用途 |
| --- | --- | --- |
| 各运营商与大陆地址段（IPv4、IPv6） | [gaoyifan/china-operator-ip](https://github.com/gaoyifan/china-operator-ip)（MIT，按 BGP 路径归类） | `net.operator`、`net.mainland`、接入网判定 |
| 机房地址段 `hosting.txt` | `netclass/gen` 生成：[IPtoASN](https://iptoasn.com)（PDDL）的 ASN 与机构名 + [ip2region](https://github.com/lionsoul2014/ip2region)（Apache-2.0 / MIT）的运营商名，规则见 `gen/rules.go` | `net.datacenter`、关系图 `hosting` |
| Tor 出口 | Tor Project | `net.tor` |
| 属地 xdb（IPv4、IPv6 到城市） | ip2region | `net.country/province/city/isp`，关系图与流水里的属地 |
| ASN 与机构名 | IPtoASN | `net.asn`、`net.as_name` |
| 属地代表坐标 `coords.tsv.gz` | `netgeo/gen` 生成：ip2region 的每个属地按 [GeoNames](https://www.geonames.org)（CC BY 4.0）的城市与国内一到三级行政区匹配坐标，城市认不出退到省会、再退到首都，每行记精度 | `geo.lat`、`geo.lng`、`geo.precision`，地理区域与异地判定（见 [risk-geo.md](risk-geo.md)） |

国内地址分两类，处理正好相反：

- **接入网**（`netclass.Access`）：大陆地址里不是机房的部分，包括家庭宽带、手机、校园网、单位专线、广电宽带。
  - IPv4 几乎都经过运营商级 NAT 或单位 NAT：成百上千个互不相关的人共用一个公网地址（例如中国移动的 `223.104.196.131`），同一个人几分钟后又换到另一个出口。
  - 这类 IPv4 是**共享出口**（`net.shared`）。
  - IPv6 运营商给每部手机、每户宽带一整段 /64（家宽前缀代理分到 /56 或 /60，家里的设备通常都在第一段 /64），后 64 位隔一阵就换。所以 IPv6 一律按 /64 这条线路计数。
  - 接入网的网段里是同一出口池、地址池的陌生人，**不按网段计数**，`net.subnet` 为空。
- **机房**（`netclass.Hosting`）：云主机、IDC、CDN、VPN 与代理服务，境内外都算。
  - 各地运营商的 IDC 大多用运营商自己的地址段，例如北京电信 IDC 的 `106.75.0.0/17`、金山云的 `120.92.0.0/18`。所以运营商地址先排除机房，剩下的才是接入网。
  - 机房地址后面通常只有一个操作者：按地址、按网段照常计数，也照常可以拉黑。

一部分 IDC 直接挂在省网的地址段与 ASN 下，公开数据里认不出来，这部分按接入网处理。

各处的处理：

| 位置 | 处理 |
| --- | --- |
| 滑窗计数、流式特征、CEP（以 IP 为主体） | 主体是 `netclass.Key`：<br>- 共享出口带了设备码时是「地址#d:设备码」，各台设备各算各的；没带设备码时按地址<br>- IPv6 是所在的 /64<br>- 其余是地址本身<br>滑窗的索引标签仍是 `i:<地址>`，解除一个地址时它名下各台设备的计数一起清掉 |
| 以网段为主体的计数 | 主体是 `netclass.Subnet`：IPv4 /24、IPv6 /56；接入网不计 |
| 去重成员（例如「账号 1 天用过的 IP 数」） | 仍是地址本身 |
| 表达式 | `net.operator`、`net.mainland`、`net.shared`、`net.datacenter`、`net.tor`、`net.asn`、`net.as_name`，说明见控制台的变量目录（`engine.Variables`） |
| 自动处置 | 共享出口：场景处置对象与策略命令里的 IP 拉黑、防火墙封禁都跳过，CEP 告警也不拉黑，只处置设备与账号<br>IPv6：拉黑写成所在 /64 的网段名单（`lists.Target`）<br>机房地址照常处置<br>控制台上管理员手动封禁不受限 |
| 关系图 | 见下文「关系图里的 IP」 |
| 主服务注册准入、登录防爆破 | 见 [register-ip.md](register-ip.md)：<br>- 注册准入的共享出口让出全部地址规则，IPv6 接入网让出网段规则<br>- 登录防爆破的 IP 维度同样按 `netclass.Key` 计（`LoginGuardIPKey`） |

属地以风控自己查的为准：

- 主服务给风控的评估请求只带外部 IP 情报（代理、VPN、Tor、机房、情报分），与 netclass 的判定取并集。
- 控制台模拟器填了属地时，整组属地以模拟器的为准（`engine.Geo.HasLocation`）。
- ip2region 把香港、澳门、台湾写在「中国」下，`net.country` 分别写成 `HK`、`MO`、`TW`。
- 简称的自治区写成全称，例如「广西壮族自治区」。

事件在 `Bus.PublishEvent` 里统一填 `ip_key`、`ip_shared`、`ip_subnet`（`Event.FillNetwork`）。RisingWave 的分组：

- 以 IP 为主体的视图按 `coalesce(nullif(ip_key, ''), ip)` 分组。
- 以网段为主体的视图按 `ip_subnet` 分组，并排除 `ip_shared`，留给升级前发出的事件。

这两类特征的对象名带取法版本 `N=2`。部署后 risk-admin 启动时（`SyncStreamsOnStart`）重建这两类视图，并从事件流回填 7 天，其余特征不重建。

#### 关系图里的 IP

IP 点带网络类型 `net`（`graph.NetKind`），关联判定按类型区分强弱（`graph.WeakIP`，控制台 `isWeakIP` 同一个口径）：

| `net` | 含义 | 关联 |
| --- | --- | --- |
| `shared` | 大陆家宽、手机的 IPv4 共享出口 | 弱：同一地址后面是整片基站或小区的陌生人 |
| `line` | 大陆家宽、手机的 IPv6 线路（/64） | 强：一部手机或一户宽带 |
| `idc` | 境内机房 | 强：国内用户正常上网不会从这里出来，多个账号挤在同一个境内机房地址上多半是同一个人在跑脚本；也不会因为用户多被算成共享出口 |
| `proxy` | 境外机房、代理、VPN | 弱：国内用户翻墙用的代理节点很多人共用 |
| `tor` | Tor 出口 | 弱 |
| `overseas` | 境外家宽、手机 | 用户数达到 5 个算共享出口（弱），否则强 |

- 写入：实时写图与回灌都用 `graph.IPNetSets` 写属地、ASN、`net`、`operator`、`as_name`、`mainland`、`hosting`；共享出口当场标 `shared`，其余地址等每日回灌数到 5 个用户。
- 读出：`fetchProps` 按地址重新判定网络类型、运营商与 ASN（`setNetProps`），覆盖点上存的值。网络数据随版本刷新后，控制台与展开时的弱关系判定马上用新结果。
- 图特征的 nGQL 条件读点上存的 `net`（`strongIP`），回灌把每个 IP 点改写一遍后生效。
- 接入网地址不挂网段点，回灌删掉以前建的（`accessSubnets`）。
- 「同 IP 其他账号」「两跳内被封账号」与账号处置的关联查找都不经弱关系的 IP。
- 控制台关系图里 IP 点按网络类型上色，图例第二行可以按网络类型隐藏 IP；节点详情写明网络类型、运营商、ASN 与机构名；关联叙述按网络类型分开说。

#### 规则

内置特征按网络类型分三个派生特征，取代「高危网络」：

- `net_idc_cn`：境内机房，基本是脚本与云手机。
- `net_proxy`：境外机房、代理或 VPN，多是国内用户翻墙用的代理节点。
- `net_tor`：Tor 出口。

内置模板「基础防护」对应三条规则：境内机房 40 分、境外代理 10 分、Tor 60 分。IP 类计数规则对境内机房收紧阈值，例如 `F.ip_accounts_1h > (F.net_idc_cn == 1 ? 1 : 10)`。网段规则只统计机房与境外网段，所以阈值按机房设。

### 计数可回退（解除风控、删除账号或设备时）

解除或删除一个对象时，计数只减掉它的那一份，别人的不动，也不扫全集群找键。

| 键 | 类型 | 内容 |
| --- | --- | --- |
| `rc:{计数键}:<桶>` | HASH | 滑窗次数。`#` 是本桶合计，其余字段是「贡献者组合 → 次数」（账号、登录名、设备三个标签；注册时还没有账号 ID，靠登录名与设备认人） |
| `rd:{计数键}` | ZSET | 去重计数，成员 → 最近一次出现的秒数。精确值，窗口按秒滑动（不再是 HyperLogLog 估算） |
| `rd:{计数键}:w` | ZSET | 去重成员的出处（成员 + 贡献者组合）。同一个成员可能由几个人带来，删掉其中一个人后靠它判断成员还在不在 |
| `ri:{标签}` | ZSET | 反向索引：这个对象作为主体（S）、贡献者（A）、去重成员（M）参与过哪些计数，随窗口过期 |

- 标签：`u:<账号 ID>`、`a:<应用>:<登录名>`、`d:<设备码>`、`i:<地址>`、`n:<网段>`、`p:<手机号>`（`engine.CounterTag`）。
- `sources.Redis.Forget(subjects, actors)`：以主体为键的计数整个删掉；它们在别的计数里的贡献按字段减掉。解除风控与删号时主体是账号和它的登录名，删号后没人再用的设备也算主体；从黑名单移除设备、地址、账号时主体是那个对象。
- 流式特征（RisingWave）：事件流只能追加，另有遗忘表 `rf_forget`（对象类型、应用、取值、截止毫秒），每个物化视图反连接它，截止时刻之前出自被遗忘对象的事件不参与聚合，之后的新事件照常计数。写一行，RisingWave 自己重算受影响的分组并改写 Redis。
- 计数与索引不在同一个槽，做不到一起成功或失败：索引写丢的那一次贡献回退不掉，会随窗口过期。
- 升级：旧的 `rv:` 次数桶由 risk-admin 启动时并进新键（记在「无法归属」名下，主体索引补上）；旧的 `rvd:` 去重桶在切换后的一个窗口内只读兜底，之后自然过期。流式特征的对象名带生成规则版本，升级后全部重建并从事件流回填（保留期 7 天）。

### 删号收尾与已删除账号清扫

关系图、设备向量、图特征缓存与滑窗计数里不能留着已经删除的账号，否则「关联的人」会一直列出它们。

- 主服务每条删号路径（管理员删除、批量删除、账号注销、风控关联删除）都走 `UserService.PurgeUsers`（单个删除是一个 id 的批）。一批账号只查一次登录名、每 100 个一个删除事务（`DeleteUsersByIDs`：工单联系方式清空 + 一条 `DELETE … WHERE id = ANY`），删号钩子（`UserPurgeHook`）按批调用：注册台账一次取、排行榜清一次、风控一次 `subjects/forget`。删号后由 `RiskService.PurgeHook` 在后台调 `subjects/forget`（并发上限 4）；风控关联删除自己带着设备拉黑参数调用，通用收尾不重复。
- 删号的库耗时主要在外键级联：触发器按 `WHERE user_id = $1` 查子表，PG17 用不上 `(appid, user_id, …)` 复合索引。迁移 `000179_fk_index_*` 给 61 个级联外键列补了单列索引（`CONCURRENTLY`，不挡写入）。本地 PG17 等价测量（100 万条通知、40 万条抽奖流水，删 100 个账号）：约 8 秒降到约 60 毫秒。
- `subjects/forget` 的收尾（`finishDeleted`）：待复核单结案；删用户点，只属于它的登录名、手机号、邮箱、第三方身份、付款账号、通行密钥一起删；设备还有人用就把向量挂到最近的使用者名下，没人用且没被拉黑就删，被拉黑的留着；IP 重数用户数，没人用又没被拉黑就删；图特征缓存与滑窗计数回退。
- 回灌只写主库现有的账号：登录记录、支付订单、业务流水等表在删号后可能还留着这个账号的行，按 `users` 表过滤，被拉黑设备的指纹照常写但不挂人。进度里 `skippedDeleted` 是因此没写入的记录数。
- 清扫（`SweepDeletedUsers`）：用户 ID 是全局自增，`users` 序列里的空缺（含序列尾部）就是删掉的账号；按应用（主库 `apps` 与风控流水里出现过的应用）到图里核对还有没有用户点或边（悬空边也算），删点前再查一次主库，确认不存在才按上面的收尾处理，审计记为 `subjects.sweep`。risk-admin 启动一分钟后跑一次，每次回灌之后再跑一次，进度里 `deletedUsers` 是收尾的账号数。主服务通知失败、改造前删掉的账号都由它补上。

### 登录失败（`login_failed` 边）

密码登录时，后端先按输入的账号名、号码、邮箱或手机号认出是哪个账号，再核对密码。密码不对时，登录记录（`login_audit_logs`，`status = 'failed'`）和风控事件 `login.fail` 都带着这个账号的 ID。但登录的人不一定是账号本人：知道账号或号码的任何人，在自己设备上输错一次密码，都会留下这样一条记录。

- 关系图把它记成 `login_failed`（用户 → 设备、用户 → IP），和 `uses_device` / `uses_ip`（用过）分开。实时事件（`graph.Statements`）与回灌（`srcLoginAudit` 按 `status` 分开）同一个口径。
- 登录失败钩子在 `account`（输入的标识，插件照旧收到）之外带 `accountName`（账号的用户名）；风控事件 `login.fail` 的账号用 `accountName`，输入的标识放进属性 `identifier`。
- 不参与判定：关联账号（`relatedEdges`，一键解除与关联删除用它）、同设备 / 同 IP 账号数、两跳内被封账号这些图特征只走「用过」的边。回灌写 `login_failed` 时，设备不挂这个账号（设备向量的使用者），IP 也不把它算进用户数（共享出口按用户数判定）。
- 应用设备目录（`ListAppDevices`，用户详情的设备列表、发布中心按设备 ID 取）只算登录成功的记录。
- 历史数据：以前回灌与实时事件都把登录失败记成「用过」。回灌在写入 IP、设备之前（`purgeFailedOnly`）删掉只由登录失败写出的 `uses_device` / `uses_ip` 边：某个账号和某台设备、某个 IP 之间有失败记录，又没有任何「用过」的来源（登录成功、会话、登录设备台账、业务流水……），旧边就删掉，进度里 `failedOnlyEdges` 是删掉的条数。上线后跑一次回灌即可。
- 控制台：红色虚线，标「登录失败 N 次」，图例里单列。悬停说明写明「密码错误，登录的人不一定是账号本人，不算用过」；设备、IP 的说明把「使用过的账号」和「在这里登录失败的账号」分开计数；摘要另起一句列出这些设备与 IP，不算进「用过 N 台设备」，也不算关联。

### 登录名只代表账号的用户名

风控请求、事件里的「账号」字段（`Account`）与关系图的登录名点（`account`）只放账号的用户名。对方输入的字符串（号码、邮箱、手机号、打错的名字）和第三方昵称不算登录名：号码「1」、QQ 昵称「1」和用户名「1」是三回事，以前被建成同一个登录名点，把互不相识的人连成「同一个登录名」的强关联。

- 密码登录核对之前的评估（`loginRiskAccount`）：只认出一个账号时用它的用户名，输入的标识放进附加信息 `identifier`；共享邮箱认出几个账号、或一个都没认出时，照旧用输入的标识（这时 `AccountUserID` 为 0 或不唯一，计数本来就只读）。
- 第三方登录（`oauthLoginRiskExtra`）：已绑定时带用户与用户名；还没绑定时不带登录名，附加信息带第三方身份摘要（`identity_provider` / `identity_key`），昵称只是身份属性 `identity_nickname`。
- 关系图写入（`graph.Statements`）：只有带用户 ID 的事件写登录名点与「登录名 → 用户」边。没有用户 ID 的评估不写登录名点；带第三方身份时，设备与 IP 连到第三方身份点（`oa:…`），建号后「用户 → 绑定 → 第三方身份」把它接到新账号。
- 历史数据：登录名点有标签索引 `account_all`。回灌收尾（`purgeStaleAccounts`）重建索引、列出全部登录名点，删掉不对应任何现有用户名的点（连同边），删之前从主库再读一遍用户名，回灌期间新注册的账号不会误删；改名前的旧名也在其中。进度里 `staleAccounts` 是删掉的点数。用户名一个都没读到、或索引重建超过两分钟时跳过这次清理。

名单与自动处置同一条规矩：

- 名单匹配（`engine/evaluate.go`）：登录名名单按上面的「账号」字段匹配，用号码、邮箱登录躲不开用户名上的名单；主服务登录前认出了账号（`AccountUserID`）时也按用户名单查。
- 自动处置（`Program.commands`）：没登录（`UserID` 为 0，核对密码、建号之前）时不对登录名、用户出处置命令，场景的处置对象与策略给的命令都一样。这时的登录名是对方输入的，拉黑它等于替爆破的人把账号主人挡在门外；爆破由主服务的登录防护锁定处理，设备与 IP 照常处置。

### 控制台关系图画布（`risk-graph.tsx`，AntV G6 5.1）

- 尺寸跟着容器走：G6 的 `autoResize` 只监听窗口 `resize`。进全屏时浏览器先处理窗口 resize、后切全屏，G6 读到的还是原来的高度；侧栏收起这类只改容器的变化也收不到。所以关掉 `autoResize`，用 `ResizeObserver` 盯住画布容器调 `graph.resize()`，进出全屏后再 `fitView` 一次。
- 小地图贴右下角：G6 的小地图只在创建时按当时的画布尺寸算一次 `left` / `top` 像素值，之后画布变大它不动，会压在图中间。`containerStyle` 在算出的位置之后合并，里面写 `left/top: auto`、`right/bottom: 0`，让它贴着容器右下角。

## 配置与发布

配置在 `aegis_risk` 库里编辑（草稿），**发布**把一个场景用到的全部东西编成一个不可变的发布包（规则、特征定义、
决策流、策略、模型引用、小名单版本），写进 `releases` 表并推到 etcd `/aegis/risk/release/scenes/<scene>`。
决策实例 watch 前缀、编译通过才切换（编译失败保留旧版本并上报）。支持：

- **灰度**：候选版本按主体哈希取百分比
- **影子**：候选版本只评估、不生效，结论写 ClickHouse 与正式版本对比
- **回滚**：重新发布任一历史版本

## 事件契约

JetStream 流 `RISK`（subjects `risk.event.>`、`risk.decision.>`、`risk.cep.alert.>`，按时间保留 7 天）与
`RISK_CMD`（`risk.command.>`，工作队列语义）。事件是扁平 JSON（RisingWave 直接解析）：

```json
{"id":"01J…","type":"login.success","scene":"login","ts":1731050000000,"app_id":10000,"user_id":42,
 "account":"alice","ip":"1.2.3.4","ip_subnet":"1.2.3.0/24","device_id":"d-…","ua":"…","country":"CN",
 "asn":4134,"phone_prefix":"1380013","email_domain":"qq.com","amount":0,"target_user_id":0,
 "action":"","score":0,"props":{}}
```

`ip_key`、`ip_shared` 由 `Bus.PublishEvent` 按地址与设备码补齐（见「国内运营商共享出口」），发送方不用填。

## 主服务接入

- `RiskService.Guard`：Kitex 调 `risk-decision`，场景超时预算内没回来按场景的失败策略处理（默认放行并记日志）。
  拦截 → 403/40398（业务可指定），验证码 → 40015，与旧实现一致，SDK 无需改动。
- 业务结果事件：`RiskService.Report` 发 `risk.event.*`（登录成功 / 失败、注册、支付、邀请、签到……）。
- 命令消费：`risk.command.account_ban` / `account_unban` / `firewall_ban` / `revoke_sessions`，按命令 ID 幂等执行。
- 管理接口按作用域分两组，都反向代理到 `risk-admin`（经 etcd 发现实例），逐条登记在 `router_risk.go`：
  `/api/admin/system/risk/*` → `/v1/*`（平台），`/api/admin/apps/:appkey/risk/*` → `/v1/apps/:app/*`（应用，`internal/admin/app_scope.go`）。
  权限点见 [两级权限](risk-center.md#两级权限)；请求带内部令牌 `X-Risk-Token` 与操作者 `X-Risk-Operator`。
- 审计目录按请求方法和完整路由匹配。平台和应用共用的 `GET /geo/trail` 需要在 `internal/auditcatalog/ops_security.go`
  分别登记为“查看用户登录轨迹”和“查看应用用户登录轨迹”。新增作用域时同步登记对应路径，运行
  `go test ./internal/auditcatalog` 核对管理端路由快照。
- 风控开关：主服务写 etcd，risk-decision 与 risk-ingest watch 同一份快照，见 [风控开关](risk-center.md#风控开关)。
- 升级顺序：先升 risk-admin 再升主服务；旧的 risk-admin 没有应用作用域接口，返回 404。

## 部署

`deploy/docker/docker-compose.yml` 的 `risk` profile：etcd ×3、Redis Cluster ×6（+ 初始化）、RustFS、Milvus、
NebulaGraph（metad / storaged / graphd）、ClickHouse、RisingWave、Flink（jobmanager 以 application 模式直接带作业 + taskmanager）、
`risk-migrate`（一次性初始化）、`risk-decision`、`risk-admin`、`risk-ingest`。Go 服务镜像 `deploy/docker/risk.Dockerfile`
（zen-go 需要 CGO，基于 Debian），Flink 作业镜像 `deploy/docker/risk-cep.Dockerfile`（Maven 构建）。

```bash
docker compose --env-file .env -f deploy/docker/docker-compose.yml --profile app --profile risk up -d
```
