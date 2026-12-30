# 地理风控

地理风控是风控平台（[risk-platform.md](risk-platform.md)）的一部分：区域、访问规则与异地登录判定在风控平台里编辑、整份发布，
主服务防火墙、决策服务、risk-ingest 读同一份发布、用同一段代码（`services/risk/geopolicy`）判定，位置都来自同一份离线数据（`services/risk/netgeo`）。

```mermaid
graph LR
  console["控制台 /risk-control/platform?tab=geo"] -->|"/api/admin/system/risk/geo/*"| admin["risk-admin<br/>草稿 · 发布 · 回测 · 态势"]
  admin -->|"整份发布"| etcd[("etcd<br/>/aegis/risk/release/geo")]
  etcd --> fw["主服务防火墙<br/>GeoAccess：访问规则"]
  etcd --> decision["risk-decision<br/>geo.* 变量"]
  etcd --> ingest["risk-ingest<br/>异地判定阈值与提醒"]
  fw -->|"geo.access（每分钟汇总）"| nats[("NATS RISK 流")]
  main["主服务登录成功"] -->|"login.success"| nats
  nats --> ingest
  ingest -->|"更新"| profile[("Redis Cluster<br/>登录地理画像")]
  decision -->|"读"| profile
  ingest -->|"geo.anomaly"| nats
  ingest -->|"geo_anomaly_notify"| cmd[("RISK_CMD")]
  cmd -->|"异常登录提醒站内信"| main
  nats --> ch[("ClickHouse<br/>位置 · 命中 · 轨迹")]
  admin --> ch
```

## 位置：属地与代表坐标

| 字段 | 来源 | 说明 |
| --- | --- | --- |
| 国家、省份、城市、运营商 | ip2region（`netgeo`） | 国内省市是中文全称，港澳台的国家代码是 HK / MO / TW |
| ASN 与机构名 | IPtoASN | |
| 代表坐标与精度 | `netgeo/db/coords.tsv.gz`，由 `netgeo/gen` 按 GeoNames 生成 | 城市认不出时取省会（省级精度），省份也认不出时取首都（国家级精度） |

一个城市的全部地址都在同一个代表点上。距离判断按精度扣除不确定半径：城市 50 公里、省份 300 公里、国家 1000 公里（`netgeo.PrecisionRadiusKM`）。
北京到天津约 110 公里，扣掉两端各 50 公里后只剩约 10 公里，不算移动；北京到上海约 1070 公里，30 分钟内出现是不可能旅行。

数据用 `scripts/update-network-data.sh` 刷新，许可与署名见 `services/risk/netgeo/db/NOTICE.md`。
主服务按自己的接口链（美团、宝塔、UAPIs）查的属地只用于登录记录展示等主服务业务，地理风控不用它。

## 三样配置

都存在风控平台的库（`aegis_risk`）里，编辑只改草稿，发布才生效。

### 区域

| 画法 | 判定 | 精度要求 |
| --- | --- | --- |
| 多边形（GeoJSON Polygon / MultiPolygon） | 代表点在多边形里（`orb/planar`），不支持跨 180° 经线 | 位置精度不低于区域的最低精度（默认城市级） |
| 圆形（圆心 + 半径，≤ 5000 公里） | 代表点到圆心的球面距离不超过半径 | 同上 |
| 行政区（国家、省份、城市的集合） | 属地名称一致 | 不要求坐标 |

只认到省份的地址代表点是省会，拿它判断在不在一个城市级的多边形里没有意义，所以多边形与圆形默认只对城市级位置判定；
覆盖整省、整国的大区域可以把最低精度降到省级或国家级。区域键在表达式里当字符串用：`"cn_core" in geo.zones`。

### 访问规则

主服务防火墙对每个请求判定（IP 精确封禁之后）。规则按对象分四种：地区、ASN、运营商关键词（匹配运营商名或 ASN 机构名）、区域。

1. 按优先级从高到低，第一条命中的**拦截**或**放行**规则定结论；**观察**规则命中只记录，不影响结论。
2. 都没定下结论时，只要有一条启用的放行规则，就拦截（不在允许的地区，原因 `geo_outside_allowed`）。
3. 认不出国家的地址（内网、数据缺失）一律放行。

规则可以设到期时间与拦截时的响应方式（防火墙的封禁响应模式）。命中次数由主服务按「规则 + 动作 + 属地」逐分钟累加，
每分钟发一条 `geo.access` 事件（`Amount` 是次数），ClickHouse 的 `geo_access_minute` 汇总；一分钟里组合超过 5000 个的部分归到不带属地的那一格。

### 异地登录判定

| 阈值 | 默认 | 含义 |
| --- | --- | --- |
| `maxSpeedKmh` | 900 | 移动速度超过它算不可能旅行 |
| `minTravelKm` | 100 | 扣除不确定半径后至少移动这么远才判速度 |
| `maxGapHours` | 24 | 两次登录间隔超过它不判速度 |
| `minLogins` | 3 | 画像里至少这么多次登录才判新国家、新省份、新城市与远离常住地 |
| `homeMinKm` / `homeRadiusFactor` | 500 / 3 | 与常住地距离超过 max(最小距离, 常住范围半径 × 倍数) 算远离常住地 |
| `homeHalfLifeDays` | 30 | 常住地按「登录次数 × 时间衰减」加权，权重减半的天数 |
| `notify` | 不可能旅行、新国家 | 登录成功后发现这些信号时给本人发「异常登录提醒」站内信 |

分值不在这里：风控模板「地理异常」装进场景的规则（维度 `geo`）决定每个信号加多少分，改分值走规则与场景发布。

## 登录地理画像

每个账号一个键 `rgeo:{应用:用户}`（Redis Cluster，JSON，一年没有登录自然过期），内容：登录次数、上一次登录的位置与时刻、
最近 32 个地点（按城市归并，带次数与首末次时刻）、出现过的国家与省份。

- **更新**：risk-ingest 收到 `login.success`（全部登录方式在签发会话时都发这一条）后，先拿登录之前的画像判一次信号，再把这次登录记进去。
  画像记着最后处理的事件 ID 与时刻，重投的、比最后一次更早的登录都跳过。判出异常时发 `geo.anomaly`（ID 由登录事件派生），
  设置为要提醒的信号再发 `geo_anomaly_notify` 命令，主服务按命令 ID 去重后投递站内信（`RiskService.SetNotificationService`）。
- **读取**：决策评估时，账号确认存在（已登录，或登录前认出了账号）且位置有坐标才读，信号进 `geo.*`。登录前的决策与登录后 risk-ingest 的判定是同一个口径。
- **删除**：删号收尾（`subjects/forget` 与清扫）随账号一起删。

## 决策里的 `geo.*`

| 变量 | 类型 | 说明 |
| --- | --- | --- |
| `geo.located`、`geo.lat`、`geo.lng`、`geo.precision` | | 位置（模拟器在地图上选点时按城市精度用选的坐标） |
| `geo.zones` | []string | 位置所在的区域键 |
| `geo.profiled`、`geo.logins`、`geo.known_countries` | | 画像概况 |
| `geo.travel_km`、`geo.gap_minutes`、`geo.speed_kmh` | float | 与上一次登录相比 |
| `geo.home_km`、`geo.home_radius_km` | float | 与常住地相比 |
| `geo.impossible_travel`、`geo.new_country`、`geo.new_province`、`geo.new_city`、`geo.far_from_home` | bool | 信号 |

决策事件与 ClickHouse 的 `decisions`、`events` 带 `lat`、`lng`、`geo_precision`；主服务发来的业务事件只带 IP，由 risk-ingest 补齐属地与坐标。

## 发布、回滚与撤下

整份发布一个版本号（`v1`、`v2`……，表 `geo_releases`），区域与规则互相引用，分开发布会出现「规则引用的区域还没生效」的中间状态。
发布前 `geopolicy.Compile` 校验全部内容并一次给出全部问题；编辑时每条区域与规则也按同一个函数校验。

- 草稿相对生效版本的变化（`GET /geo/draft`）：新增、修改、删除的区域与规则，阈值是否改过。
- 回滚：让任一历史版本重新生效，草稿不动。
- 撤下：删掉 etcd 里的发布，防火墙不再按地理规则拦截，决策里没有区域、阈值回到默认。
- 监听方（主服务、risk-decision、risk-ingest）编译失败时沿用旧版本，状态里记着失败原因；risk-decision 的状态接口带 `geo_policy`（版本或错误）。

## 管理接口（risk-admin `/v1/geo/*`，控制台经 `/api/admin/system/risk/geo/*`）

| 接口 | 用途 |
| --- | --- |
| `GET overview` | 生效版本、草稿改动与问题数、区域与规则数、近 24 小时命中与拦截、异地登录次数、地理规则参与的决策数、逐小时趋势、拦截最多的地方 |
| `GET areas`、`GET locate` | 属地目录（国家 → 省份 → 城市，带代表坐标）；一个地址的属地、所在区域与草稿、生效版本的判定 |
| `GET/PUT/DELETE zones`、`POST preview` | 区域草稿；区域或规则草稿按近 1–90 天的风控决策回测覆盖的决策、账号、地址、登录与已被拦的次数 |
| `GET/POST/PUT/DELETE rules`、`POST rules/batch` | 访问规则草稿（带近 24 小时命中），批量启用、停用、删除 |
| `GET/PUT anomaly`、`GET scene-rules` | 异地判定阈值；各场景里地理维度的规则 |
| `GET draft`、`POST publish`、`GET releases`、`POST rollback`、`POST withdraw` | 草稿全貌、发布、历史、回滚、撤下 |
| `GET heatmap`、`GET clusters`、`GET trail` | 位置热力（登录、异地、风控拦截、防火墙拦截）；来源聚集区（geohash 3 位，约 156 公里见方）；账号登录轨迹与画像 |

权限点：查看 `system:risk:geo:read`，编辑 `system:risk:geo:write`，发布、回滚与撤下 `system:risk:geo:publish`。应用作用域只有 `GET trail`（`app:user:risk:read`）。
关闭地理访问见 [风控开关](risk-center.md#风控开关)。MCP 工具是 `risk_geo_*` 一组。

写态势查询时，聚合结果的别名不要和源表列名相同（例如用 `center_lat`、`total`，不用 `lat`、`hits`）。ClickHouse 会把别名代入同一条查询里的其他表达式：
聚类查询的分组键 `geohashEncode(lng, lat, 3)` 遇到 `avg(lat) AS lat` 会变成对聚合值分组，`hits[1]` 遇到 `count() AS hits` 会报
`arrayElement` 的第一个参数不是数组。`any(lat) AS lat` 这类别名只引用自身同名列、没被别的表达式用到时可以照常使用。

## 从主服务迁过来

以前主服务自己存地域封禁（`geo_bans`）与地理围栏（`geo_fences`），Worker 消费登录审计事件做异地判定并写 `login_geo_events`、`user_geo_profiles`、`geo_stats_hourly`。

- `risk-admin migrate` 把旧的地域封禁与地理围栏导成草稿（围栏成区域 + 引用它的规则），**导进来的规则是停用的、不发布**：属地写法换成了 netgeo 的口径（例如「北京」成了「北京市」），核对后再启用发布。只导一次，记在 `geo_settings.legacy_imported`。
- 主服务迁移 `000208` 删掉上述五张表、分区维护函数与 `firewall_logs.geom`，所以先部署风控平台（跑完 migrate）再升级主服务。
- 报表的登录地区改为按登录记录的地址离线查属地（`ReportService.loginRegions`），人数按（属地, 用户）去重。
- 关系图回灌不再读 `login_geo_events`：同一批登录的地址与设备在 `login_audit_logs` 里已经回灌。
- Worker 启动时删掉以前的持久消费者 `aegis-worker-geo-risk`。

## 测试

```bash
go test ./services/risk/geopolicy/ ./services/risk/netgeo/       # 区域、访问规则、画像与信号、坐标数据
go test ./services/risk/internal/engine/ -run Geo                # geo.* 变量（zen-go 需要 CGO）
go test ./services/risk/internal/ingest/ ./services/risk/internal/admin/ ./services/risk/internal/store/
```
