# aegis-mcp

Aegis 管理端的 MCP 服务（Rust，基于官方 SDK [rmcp](https://github.com/modelcontextprotocol/rust-sdk)）。AI 助手（Claude Desktop、Claude Code、Cursor 等）凭 **MCP 密钥**
以签发它的管理员身份查询与管理 Aegis：应用、用户、会员、积分、工单、内容、审计……并通过 [MCP Events](https://github.com/modelcontextprotocol/ext-events)
订阅「新出现的待办」（新工单、退款失败、兑换待发放……）。

后端的密钥模型与判定规则见 [docs/mcp.md](../docs/mcp.md)，事件出口见 [docs/mcp-events.md](../docs/mcp-events.md)。

## 1. 签发密钥

控制台 → 个人资料 → **MCP 密钥** → 签发密钥。默认只读、全部查看权限、90 天有效。
明文只显示一次，签发弹窗里同时给出安装命令与照抄即可用的客户端配置。

密钥能做的 = 你此刻的权限 ∩ 密钥范围（权限点、应用、只读、来源 IP、每分钟次数）。

## 2. 安装

需要 Rust 工具链（[rustup](https://rustup.rs)，1.95 及以上）：

```bash
cargo install --locked --git https://github.com/MiChongs/aegis aegis-mcp
```

可执行文件装在 `~/.cargo/bin/aegis-mcp`。仓库是私有的时，先让 git 能拉取（`CARGO_NET_GIT_FETCH_WITH_CLI=true` 走本机 git 凭证）；
用本地代码时改为 `cargo install --locked --path /path/to/aegis/mcp`。

## 3. 接入客户端

**JSON 配置**（Claude Desktop、Cursor、Cherry Studio 等）：

```json
{
  "mcpServers": {
    "aegis": {
      "command": "aegis-mcp",
      "env": {
        "AEGIS_BASE_URL": "https://aegis.example.com",
        "AEGIS_MCP_KEY": "aegis_mcp_..."
      }
    }
  }
}
```

`aegis-mcp` 不在 PATH 里时，`command` 写完整路径。

**Claude Code**：

```bash
claude mcp add aegis -e AEGIS_BASE_URL=https://aegis.example.com -e AEGIS_MCP_KEY=aegis_mcp_... -- aegis-mcp
```

`AEGIS_BASE_URL` 填后端地址或控制台地址都可以（控制台会把 `/api` 与 `/openapi.json` 反代到后端）。

## 4. HTTP 模式（团队共用一个服务）

```bash
AEGIS_BASE_URL=https://aegis.example.com aegis-mcp --transport http --host 0.0.0.0 --port 8765 --allowed-hosts mcp.example.com
```

Streamable HTTP，路径默认 `/mcp`（`--path` 改）。每个客户端在请求头里带自己的密钥：`Authorization: Bearer aegis_mcp_...`（也认 `X-Aegis-MCP-Key`）。
设置了 `AEGIS_MCP_KEY` 时它是没带请求头的客户端的缺省密钥，对外暴露时不要设。
服务只认 `--allowed-hosts` 里的 Host 请求头（默认只认本机名与监听地址，防 DNS 重绑定）；服务本身不做 TLS，放在反向代理后面。

## 5. 命令行开关

| 开关 | 作用 |
|---|---|
| `--read-only` | 只暴露只读工具（与密钥是否只读无关，双保险） |
| `--modules users,vip,lottery` | 只挂载这些模块（通用层恒挂载）；`--exclude-modules` 反之 |
| `--tool-search` | 只下发 `search_tools` / `run_tool` 与通用层，其余七百多个工具按需检索（BM25）后调用。客户端有工具数量上限或上下文紧张时用 |
| `--list-modules` | 列出可用模块 |
| `--base-url` | 覆盖 `AEGIS_BASE_URL` |

## 环境变量

| 变量 | 说明 |
|---|---|
| `AEGIS_BASE_URL` | 必填，Aegis 根地址 |
| `AEGIS_MCP_KEY` | stdio 模式必填，`aegis_mcp_` 开头 |
| `AEGIS_TIMEOUT` | 单次请求超时秒数，默认 30 |
| `AEGIS_MAX_RESULT_CHARS` | 单个工具结果的最大字符数，超出截断，默认 60000 |
| `AEGIS_VERIFY_TLS` | 设为 `0` 跳过证书校验（仅自签名测试环境） |
| `AEGIS_EVENTS_POLL_SECONDS` | 推荐给轮询客户端的间隔，默认 15 |
| `AEGIS_EVENTS_WEBHOOK_TTL_MAX_SECONDS` | Webhook 订阅最长有效期，默认 86400 |
| `AEGIS_EVENTS_WEBHOOK_ALLOW_PRIVATE` | 设为 `1` 允许投递到内网地址与 http 地址（仅自建测试环境） |
| `AEGIS_EVENTS_WEBHOOK_ALLOWLIST` | 逗号分隔的回调地址前缀，免握手校验（运维预先登记过的接收端） |
| `AEGIS_MCP_LOG` | 日志级别（写到 stderr），默认 `warn`，如 `info`、`aegis_mcp=debug` |

## 工具

共 779 个，按领域分 32 个模块加通用层，工具名前缀即模块：完整清单见 [TOOLS.md](TOOLS.md)（测试生成）。

新功能提议以 `proposal.phase` 为准，通过 `tickets_set_proposal_phase` 修改阶段。普通反馈通过 `tickets_set_status` 改状态。官方公开引用时给 `tickets_proposal_comment` 传入字符串 `quote_id`。

| 模块 | 覆盖 |
|---|---|
| 通用层 | `whoami`、`list_endpoints`、`describe_endpoint`、`call_api`：自述、接口目录（逐条标出能否调用）、参数说明、调用任意管理端接口——没有专门工具的接口（AI、邮件等）走这里 |
| `apps_` | 应用列表、详情、新建修改删除、开关、登录策略、统计、工作台、治理视图 |
| `users_` | 检索、详情、资料、启停（含批量）、删除、重置密码、会话、封禁（含批量）、OAuth2 授权、登录绑定、账号注销全流程、设备数控制、用户云存储 |
| `identity_` | 用户主档：跨应用身份、映射与同步、标签、分群、黑白名单、合并、申诉、注销、用户设置维护 |
| `audit_` / `risk_` | 登录与会话审计、平台审计日志、崩溃报告；风控平台（risk-admin）的场景、编译校验与模拟、发布 / 灰度 / 影子 / 回滚、特征、规则与模板、模型、名单、行为序列、大盘、决策留痕、事件与告警、案件复核、人工处置、关系图与画像、地理风控（区域、访问规则、异地判定、发布、回测、热力与轨迹）；IP 封禁、防火墙日志 |
| `register_` | 注册准入（IP 与设备）：概览、策略（只改给的字段）与按 ID 增改删配额规则（地址 / 网段 / 设备 / 地址下的设备 / 设备换的地址 / 城市 / 应用）、模拟、IP 查询与设备查询（两边关联互查）、解除限制、惩罚期、地址与设备名单、拦截记录、注册台账 |
| `points_` / `wallet_` / `payment_` | 积分与经验概况、流水、调整、批量、冲正；钱包与流水、余额调整；订单、退款、凭证、支付渠道配置、交易设置 |
| `store_` / `cardkey_` / `invite_` / `signin_` / `leaderboard_` | 积分商城、卡密、邀请、签到与奖励策略试算、自动签到、排行榜与结算 |
| `vip_` / `features_` / `ads_` / `lottery_` | 会员套餐、功能标识、发放（可预览）与收回、权益、流水、试用、折算策略；功能解锁；激励广告与广告服务策略；抽奖活动、奖品、出奖模拟、计算引擎（精确分析、奖盘求解、大规模推演任务）、审计与逐笔复算、记录与人工奖品发放 |
| `music_` | 音乐推荐：总览、听众排行与个人画像（实时状态、事件时间线、风格歌单、听歌报告）、全应用事件检索、推荐预览（分数拆解）、作品与歌手排行及详情、搜索分析、训练与发布（回滚）、应用配置（只改给的字段）、干预规则（屏蔽 / 加权 / 置顶）、A/B 实验与效果、清除用户听歌数据 |
| `numbers_` | 用户号码（可更换的展示号、靓号、摇号）：总览、目录、设置（只改给的字段）与摇号概率试算、查号、用户号码页、指定号码、回滚、改号卡 / 靓号券 / 摇号次数调整、换号记录、权益流水、摇号单、保留号与占用放出 |
| `coupons_` | 优惠券与优惠活动：目录、概览、券的新建 / 修改（只改给的字段）/ 上下线 / 删除、发券与收回、用户券、活动（限时折扣 / 满减 / 支付返券返积分）、订单优惠记录、替用户试算 |
| `grant_` | 物品发放：目录与模板、画布规则（完整画布或表单直线画布）新建修改启停删除、校验与预演（单人追踪 / 抽样估算）、立即执行与取消、执行记录、发放记录、人工物品处理与失败重试、总览 |
| `functions_` | 远程函数：能力目录（能力、分组、平台事件、可发物品、额度、模板）、函数增改删、静态检查与试跑（写只记录）、版本发布 / 激活 / 回滚、管理员真实调用、调用审计与详情、重放、运行统计与全景、触发器（事件 / 定时）增改删与立即执行、触发任务与重试、KV 浏览与删除、调用密钥。先 `functions_analyze` / `functions_test`，再发布与激活 |
| `egress_` | 出海网关（限超管）：总览、运行态（线路 TCP / UDP 健康）、画布按名字编辑（规则链增改移删、命中去向、网关设置、线路、mihomo 节点 / 策略组 / 订阅 / 分流 / 核心、连线）、校验、路由解释、TCP / UDP 自测、探测、导入 Clash / mihomo 配置与分享链接、导出 YAML、应用、版本与回滚；mihomo 核心状态、策略组测速与切换、订阅与规则集更新、连接、日志、DNS、安装与启停。编辑只改草稿，`egress_apply` 才生效 |
| `storage_` | 存储中心：提供商目录（每家要填的参数）、平台级与应用级存储配置的增改删（只改给的字段）、连通与深度检测、存储池与写入模拟、桶 CORS、迁移与读取转向、CDN 与防盗链、上传与图片规则、文件与回收站、限时地址、用量与历史、运行事件、Cloudflare R2 一键接入 |
| `organizations_` | 组织：取值与权限目录、跨组织汇总与层级树、组织的新建 / 修改 / 停用归档 / 移动 / 转让 / 配额 / 规则 / 删除、部门（批量建、移动、合并、按策略删除、部门成员）与汇报线、成员（批量处理、权限来源解释）、邀请、岗位、自定义角色与授予、审批流程与审批单（转交、重试、我的审批）、应用绑定、协作组、操作日志。架构的 xlsx 导入导出在控制台做 |
| `content_` / `tickets_` / `releases_` / `reports_` / `admins_` | 公告、Banner、站内信（发送、按已读 / 用户 / 任务筛选、清理）、站内信群发任务（全站或按会员 / 注册 / 活跃 / 等级 / 平台筛选、人数预览、定时、取消、撤回）、平台公告；工单与配置；发布中心（分阶段放量与熔断、定向规则与人群、受众预估、命中模拟、发布前检查、历史、批量操作、客户端分布、上传安装包时选择存储）；报表中心；管理员、角色、授权策略与判定解释、临时权限、委托、会话、在线 |

工具都带 MCP 注解：只读工具 `readOnlyHint`，不可逆或影响面大的写工具 `destructiveHint`，客户端据此要求确认。
后端「整体覆盖」的保存接口（设备数策略、折算策略、抽奖活动、发放规则、签到策略……）在工具里一律先读后合并，只传要改的字段即可。
参数在调用前按工具的 input schema 校验，不合法时直接返回说明。
所有调用记入 Aegis 审计日志，会话列为 `mcp:<密钥前缀>`，可用 `audit_logs(session_id=...)` 回查。

## 事件（MCP Events）

服务声明 `io.modelcontextprotocol/events` 扩展，事件类型来自后端 `/api/admin/mcp/events/catalog`，只列出这把密钥有处理权限的类型。
每个订阅可用 `app`（appKey 或数字应用 ID）限定到一个应用。

| 方式 | 方法 | 说明 |
|---|---|---|
| 轮询 | `events/poll` | 带上次的 `cursor` 取新事件；`cursor` 为 null 时返回当前位置，`maxAgeMs` 限定续读时回放的最早时间 |
| 推送流 | `events/stream` | 在请求的响应流里持续推送 `notifications/events/event`，空闲时发心跳；断开即结束 |
| Webhook | `events/subscribe` / `events/unsubscribe` | 服务端代为轮询并投递到 `https` 回调地址：Standard Webhooks 签名（`whsec_` 秘钥）、首次订阅握手校验、只投递公网地址、退避重试、持续失败挂起，订阅按 TTL 续期 |

游标来自后端的事件位置，续读不漏不重；位置已被清理（事件保留 7 天）时结果标记 `truncated`。
推送流与 Webhook 的投递都按订阅时的密钥判定权限，密钥失效或权限被收回时订阅以 `notifications/events/terminated` 结束。

## 开发

```
src/
  config.rs    环境变量与校验
  client.rs    HTTP 客户端：带密钥请求、拆信封、错误码说明、按密钥缓存
  scope.rs     按调用解析密钥（请求头优先，其次环境变量）
  route.rs     routes! 宏：接口声明（模板与后端路由表一字不差）与调用
  toolkit.rs   结果类型、读写类别 kind::read() / write() / write_idempotent() / destructive()、常用参数类型与辅助宏
  server.rs    组装：模块挂载、注解、只读过滤、参数校验、结果截断、检索模式
  search.rs    search_tools / run_tool
  events/      MCP Events 扩展：目录、轮询、推送流、Webhook
  modules/     每个领域一个文件：#[tool_router] 工具集，在 modules/mod.rs 登记
tests/
  common/      模拟后端（记录请求）与客户端夹具
  <模块>.rs    按模拟后端断言发出的请求
```

新增工具：在模块里用 `routes! { NAME = GET "/api/admin/..."; }` 声明接口，
写 `#[tool(meta = kind::read())]` 的方法（文档注释即工具说明），再在 `tests/<模块>.rs` 里断言发出的请求。

```bash
cargo test
AEGIS_UPDATE_TOOLS_DOC=1 cargo test --test tools_doc   # 增删或改名工具后重新生成 TOOLS.md
```

约定测试（`tests/conventions.rs`）检查：每个声明的接口都存在于后端 `routes.golden`；读写类别与注解一致；
只读工具引用的接口必须是 GET 或权限点为 `*:read` 的 POST 查询（依据 `internal/authz/testdata/route_permissions.json`）；中文说明；参数 snake_case；只读模式与检索模式。
不在 Aegis 仓库里运行时，用 `AEGIS_REPO_ROOT` 指向仓库根目录。对真实后端的端到端测法见 [docs/mcp.md](../docs/mcp.md#测法)。
