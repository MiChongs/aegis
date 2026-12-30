# aegis-mcp 工具清单

> 由 `tests/tools_doc.rs` 生成，勿手改：`AEGIS_UPDATE_TOOLS_DOC=1 cargo test --test tools_doc`。

共 779 个工具。类别：读 = 只读；写 = 可逆或增量的写；危险 = 不可逆或影响面大的写（客户端会要求确认）。

## admins（20）

管理员与权限：管理员账号与角色分配、自定义角色、授权策略与判定解释、临时权限、权限委托、管理员会话、在线统计。

| 工具 | 类别 | 说明 |
|---|---|---|
| `admins_authz` | 读 | 授权引擎自述：权限目录、内置角色、路由规则，或当前生效的策略。 |
| `admins_create` | 写 | 新建管理员账号。需要「管理员：新增」（system:admin:create）。授予超级管理员 / 系统管理员前务必与用户确认。 |
| `admins_delegate` | 写 | 创建权限委托（被委托人在期限内代行委托人的权限）。 |
| `admins_delegations` | 读 | 权限委托记录。 |
| `admins_delete_role` | 危险 | 删除自定义角色（持有者随即失去其权限）。 |
| `admins_explain` | 写 | 解释「某管理员在某作用域下能不能做某事、为什么」——排查 403 的首选。 |
| `admins_grant_temp_permission` | 写 | 授予临时权限，到期自动失效。 |
| `admins_list` | 读 | 管理员列表（含角色分配、状态、最近登录），或当前在线管理员。 |
| `admins_online` | 读 | 终端用户实时在线统计：全站或某个应用，可列在线用户。 |
| `admins_reload_policies` | 写 | 让所有实例重新加载授权策略（排障用，超级管理员）。 |
| `admins_revoke_delegation` | 危险 | 撤销一条权限委托。 |
| `admins_revoke_sessions` | 危险 | 强制管理员下线：撤销单个会话，或该管理员的全部会话。 |
| `admins_revoke_temp_permission` | 危险 | 提前收回一条临时权限。 |
| `admins_roles` | 读 | 角色与权限：目录、权限树、矩阵、继承图，或某个角色的变更影响预览。 |
| `admins_save_role` | 写 | 新建或修改自定义角色。改动立即影响所有持有该角色的管理员，修改前可先用 admins_roles(impact_of=...) 预览。 |
| `admins_sessions` | 读 | 管理员登录会话（设备、IP、最近活动）。 |
| `admins_set_access` | 危险 | 整体替换一个管理员的身份档位与角色分配（立即生效），超级管理员还可限定应用范围。只能管理档位低于自己的人，不能改自己。先用 admins_list 看清现状并向用户确认。 |
| `admins_set_policy` | 危险 | 修改授权策略（超级管理员）：对任意角色做增减，或对单个管理员直接授予 / 禁止。一条 allow 就是提权，先向用户确认。 |
| `admins_set_status` | 危险 | 启用或停用管理员账号。 |
| `admins_temp_permissions` | 读 | 临时权限（到点自动失效）列表。 |

## ads（20）

广告：激励广告（配置与场景、观看 / 回调记录、补发、统计）、广告服务策略（条款版本、用户选择、开屏记录、统计、用户详情）

| 工具 | 类别 | 说明 |
|---|---|---|
| `ads_consent_logs` | 读 | 用户广告服务选择的变更历史。 |
| `ads_consents` | 读 | 用户对广告服务的当前选择（同意 / 拒绝、条款版本、来源、设备、时间）。 |
| `ads_events` | 读 | 广告事件明细：每一次开屏 / 激励视频尝试的结局、各步是否发生（加载、展示、点击、播完、跳过、奖励）、失败阶段与原因、 |
| `ads_metrics` | 读 | 广告数据看板：请求、填充、展示、点击、正常播完、跳过、奖励、到账、各类失败的次数，填充率 / 展示率 / 点击率 / |
| `ads_metrics_breakdown` | 读 | 按一个维度分组的广告指标（每组一整套计数与比率，场景与广告位带控制台里配的名称），按尝试次数从多到少，最多 50 组。 |
| `ads_policy` | 读 | 广告服务策略：是否要求同意、条款版本、条款地址、会员是否豁免、基础服务可用的工具、开屏广告配置；configured 表示是否保存过。 |
| `ads_policy_stats` | 读 | 广告服务概览与按天趋势（同意 / 拒绝人数、开屏展示 / 点击 / 失败等）。 |
| `ads_rewarded_config` | 读 | 激励广告配置：开关、广告平台与应用 ID、校验模式、每日总上限、广告位（各自的 Key 状态 keySource、使用场景、近 7 天回调）、 |
| `ads_rewarded_delete_placement` | 危险 | 删除一个激励广告位及其 Key。还有场景在用的广告位不能删（先用 ads_rewarded_save_scene 给场景换广告位）。执行前先向用户确认。 |
| `ads_rewarded_delete_scene` | 危险 | 删除一个激励广告场景（其余配置原样保留）。客户端再上报这个场景会领不到奖，抽奖活动若引用它会失效。只想暂停请用 ads_rewarded_save_scene 设 enabled=false。执行前先向用户确认。 |
| `ads_rewarded_grant_view` | 写 | 给一条未发放（pending / rejected）的观看记录补发奖励，跳过次数与冷却限制，立即到账且不可撤回。执行前先向用户确认记录与场景。 |
| `ads_rewarded_save_config` | 写 | 修改激励广告的全局配置。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并）。 |
| `ads_rewarded_save_placement` | 写 | 登记或修改一个激励广告位及其 Security Key（其余广告位、场景与全局配置原样保留）。 |
| `ads_rewarded_save_scene` | 写 | 新增或修改一个激励广告场景（按 key 定位），其余场景与全局配置原样保留。修改只传要改的字段。 |
| `ads_rewarded_stats` | 读 | 激励广告概览与按天趋势（观看、发放、拒绝、人数等）。 |
| `ads_rewarded_views` | 读 | 激励广告观看记录（含平台回调核验时间、客户端上报、拒绝原因、发放结果与折算），排查「看了广告没到账」用。 |
| `ads_save_policy` | 写 | 修改广告服务策略（含开屏广告）。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并）。 |
| `ads_splash_events` | 读 | 开屏广告记录：每次开屏尝试的广告位、结果、错误、加载 / 展示耗时、设备与时间。 |
| `ads_user_metrics` | 读 | 一个用户的广告情况：全部 / 开屏 / 激励视频三组指标（展示、正常播完、跳过、点击、奖励、到账……）、最近 20 条记录、用过的设备与最近一次展示。 |
| `ads_user_policy` | 读 | 一个用户的广告服务情况：当前选择、服务档位（full / basic）、是否豁免、开屏频控与统计。 |

## apps（10）

应用：列表、详情、新建与修改、启停与注册登录开关、登录策略、统计、工作台、治理视图。

| 工具 | 类别 | 说明 |
|---|---|---|
| `apps_create` | 写 | 新建应用。创建者自动成为该应用的管理员。 |
| `apps_dashboard` | 读 | 管理工作台总览（内容按当前管理员身份裁剪）。 |
| `apps_delete` | 危险 | 删除应用及其全部数据（不可恢复）。务必先向用户确认应用名称与 ID。 |
| `apps_get` | 读 | 一个应用的完整信息与设置。 |
| `apps_governance` | 读 | 平台对该应用的治理状态（限制 / 冻结 / 停运等）与申诉情况。 |
| `apps_list` | 读 | 列出这把密钥可访问的应用（ID、名称、appKey、启用状态、注册 / 登录开关）。 |
| `apps_policy` | 读 | 应用的登录策略：多设备登录、设备 / IP / 账号校验、注册 IP 校验。 |
| `apps_stats` | 读 | 应用用户统计（总数、今日新增、活跃、登录成功失败），可附带增长趋势、地域分布、来源分布。 |
| `apps_update` | 写 | 修改应用基本信息与开关。只传要改的字段。关闭登录或停用应用会立刻影响全部用户，执行前先确认。 |
| `apps_update_policy` | 写 | 修改应用登录策略。只传要改的字段（未传的保持原值）。 |

## audit（11）

审计：应用与用户维度的登录 / 会话审计、平台管理审计日志、应用崩溃报告与服务端崩溃日志。

| 工具 | 类别 | 说明 |
|---|---|---|
| `audit_crash_facets` | 读 | 崩溃报告概况：总数、未处理、近 24 小时，各类型数量与出现过的版本（供筛选）。 |
| `audit_crash_reports` | 读 | 应用崩溃报告列表（不带正文），或给 crash_id 取一条详情。需要 app:read。 |
| `audit_crashlogs` | 读 | 服务端（Aegis 后端进程）的崩溃日志：列出文件，或读取一个文件的最后 N 行。仅超级管理员可查。 |
| `audit_delete_crashes` | 危险 | 删除崩溃报告（真删，不进回收站，不可恢复）。执行前先向用户确认。需要 app:write。 |
| `audit_delete_crashlog` | 危险 | 删除一个服务端崩溃日志文件（不可恢复）。仅超级管理员可操作，执行前先确认。 |
| `audit_facets` | 读 | 审计日志的筛选项取值（动作、资源、分类、管理员等出现过的值）。仅超级管理员可查。 |
| `audit_login` | 读 | 登录审计：应用全部用户或单个用户的登录记录（方式、结果、IP、设备、UA）。需要 audit:login:read。 |
| `audit_logs` | 读 | 平台管理审计日志：管理员在控制台 / API 上的操作记录，或给 log_id 取一条详情。仅超级管理员可查。 |
| `audit_overview` | 读 | 审计日志总览（近期操作量、高风险操作、活跃管理员等），可附带统计。仅超级管理员可查。 |
| `audit_resolve_crashes` | 写 | 把一批崩溃报告标记为已处理（或取消标记），可随时改回。返回 {updated}。需要 app:write。 |
| `audit_sessions` | 读 | 会话审计：令牌签发、刷新、撤销、改密等会话事件（应用全部或单个用户）。需要 audit:session:read。 |

## cardkey（20）

卡密：批次生成 / 导入 / 补发 / 提卡 / 启停 / 删除、单卡调整与作废恢复、设备解绑、管理员代兑、核销记录、统计与目录。

| 工具 | 类别 | 说明 |
|---|---|---|
| `cardkey_append` | 写 | 按原批次的前缀、段数、字符集再生成 N 张卡（批次总数随之增加）。导入的批次没有格式，不能补发。 |
| `cardkey_batch` | 读 | 单个批次的完整配置与进度。 |
| `cardkey_batches` | 读 | 卡密批次列表（随行带核销进度：总数、未用、已用、作废、过期、已提取）。 |
| `cardkey_catalog` | 读 | 卡密表单目录：权益类型与取值形态、卡面字符集、有效期模式、领取对象、可选套餐与功能标识。生成批次前先看它。 |
| `cardkey_delete` | 危险 | 删除选中的卡（不可恢复）。只删从没被用过的卡，用过的自动跳过（返回 skipped）。先向用户确认。 |
| `cardkey_delete_batch` | 危险 | 删除批次及其全部卡（不可恢复）。只能删从没被用过的批次（否则 40982，请改为停用）。先向用户确认。 |
| `cardkey_disable` | 危险 | 作废选中的卡（作废后不能兑换 / 登录，已核销的卡不参与）。可用 cardkey_restore 恢复，但作废期间用户会被拒绝。先确认。 |
| `cardkey_distribute` | 写 | 手动标记 / 取消选中卡的「已提取」状态（不改变卡能否使用）。 |
| `cardkey_extract` | 写 | 提卡：取出 N 张未使用、未提取、未过期的卡并标记为已提取，卡面随结果返回（交给渠道）。卡面是可兑换的凭证，注意保密。 |
| `cardkey_generate` | 写 | 生成一批卡密，或给 codes 导入已有卡面。生成后的卡立即可用（批次默认启用），用 cardkey_extract 取卡面交给渠道。 |
| `cardkey_get` | 读 | 单张卡密的详情（所属批次、权益、绑定用户、核销记录），可附带绑定设备列表。 |
| `cardkey_list` | 读 | 卡密列表（卡面、状态、使用次数、绑定用户、到期时间、是否已提取）。 |
| `cardkey_redeem` | 写 | 管理员代兑：替一个用户核销一张卡并发放权益（来源记为 admin，发站内信）。核销后不能撤回，先确认卡面与用户。 |
| `cardkey_redemptions` | 读 | 核销记录（谁在何时用哪张卡领了什么，含发放结果快照）。 |
| `cardkey_restore` | 写 | 恢复被作废的卡，使其重新可用。 |
| `cardkey_set_batch_status` | 写 | 启用 / 停用整个批次（停用后整批不能兑换或登录，单卡状态不变，可随时恢复）。 |
| `cardkey_stats` | 读 | 卡密统计：总量、可用、已提取、有效授权、面值（发出 / 已用）、按天核销趋势、来源分布与热门批次。 |
| `cardkey_unbind_devices` | 危险 | 解绑授权卡上的一台设备，或清空全部设备，把名额还回去（被解绑的设备下次登录需要重新占位）。先向用户确认。 |
| `cardkey_update` | 写 | 调整单张卡：备注、可绑设备数、到期时间。只传要改的字段。 |
| `cardkey_update_batch` | 写 | 修改批次（卡面格式、形态、有效期模式、单卡设备数不能改）。只传要改的字段：后端整体覆盖，这里先读批次再合并。 |

## content（23）

内容与通知：应用公告、Banner、用户站内信（发送与清理）、站内信群发任务（全站或按人群、定时、取消、撤回）、平台公告、内容总览。

| 工具 | 类别 | 说明 |
|---|---|---|
| `content_announcement_status` | 危险 | 发布、归档或删除平台公告。 |
| `content_announcements` | 读 | 平台公告（面向全部管理员的控制台公告）列表或详情。 |
| `content_banners` | 读 | 应用 Banner 列表（按展示顺序，不分页）。 |
| `content_campaign` | 读 | 一个群发任务的详情与进度，另现算已读人数 readCount。失败、取消、撤回的说明在 message。 |
| `content_campaign_catalog` | 读 | 群发任务的表单目录：预设人群（全站、会员、新用户、活跃、沉默、各平台……及其 audience）、平台、会员身份、账号状态、分类、任务状态、上限。 |
| `content_campaigns` | 读 | 站内信群发任务列表（新的在前）：标题、人群摘要、状态、人数 total、进度 processed / delivered / skipped、撤回条数。 |
| `content_cancel_campaign` | 写 | 取消定时、排队或发送中的群发任务。发送中的写完当前一批就停，已发出的消息保留（要收回请用 content_recall_campaign）。 |
| `content_create_banner` | 写 | 新建 Banner。图片上传是二进制接口，请提供已有图片地址。 |
| `content_create_campaign` | 危险 | 发起站内信群发任务（后台分批写入并实时推送，立刻返回 {campaign, created}）。可一键全站、指定用户或按条件筛选，可定时。 |
| `content_create_notice` | 写 | 新建应用公告。默认存为草稿，确认后再用 content_update_notice 发布。 |
| `content_delete_banners` | 危险 | 删除 Banner（一条或多条，不可恢复）。 |
| `content_delete_notices` | 危险 | 删除公告（一条或多条，不可恢复）。 |
| `content_delete_notifications` | 危险 | 删除已发出的站内信（用户端随之消失，不可恢复）。给 ID 就按 ID 删，否则按筛选条件删。 |
| `content_notices` | 读 | 应用公告列表（分页）。 |
| `content_notifications` | 读 | 应用里已发出的用户站内信（管理视图，分页，含已过期的）。列表项带 campaignId（单条投递为 null）。 |
| `content_notify_users` | 危险 | 给用户发站内信，实时推送到用户全部设备。可指定用户，也可按筛选条件群发。发送前务必向用户确认接收范围与内容。 |
| `content_overview` | 读 | 应用内容总览：Banner、公告的数量与状态分布。 |
| `content_preview_audience` | 读 | 预览群发人群（只数人、不写数据）：返回归一后的 audience、中文摘要 label、人数 total 与至多 10 个样例用户。 |
| `content_recall_campaign` | 危险 | 撤回群发任务：后台把这个任务发出的全部消息从每个收件人的消息中心删掉（不可恢复）；还没开始的直接取消。 |
| `content_reorder_banners` | 写 | 调整 Banner 展示顺序：提交完整顺序。 |
| `content_save_announcement` | 写 | 新建或修改平台公告（新建为草稿，用 content_announcement_status 发布）。需要超级管理员。 |
| `content_update_banner` | 写 | 修改 Banner（只传要改的字段），也用于启停。 |
| `content_update_notice` | 写 | 修改公告（只传要改的字段），也用于发布与归档。 |

## core（4）

通用层：凭证自述、接口目录、参数说明、任意管理端接口调用。

| 工具 | 类别 | 说明 |
|---|---|---|
| `call_api` | 危险 | 直接调用任意一条 Aegis 管理端接口（通用出口）。先用 list_endpoints / describe_endpoint 确认路径与参数。写操作真实生效并记审计；不可逆操作前先征得用户确认。 |
| `describe_endpoint` | 读 | 一条管理端接口的参数说明：路径参数、查询参数、请求体字段（类型、枚举、必填带 *）、所需权限点，以及当前密钥能否调用。 |
| `list_endpoints` | 读 | 在 Aegis 管理端全部接口里查找（约 970 条）。每条带方法、路径模板、处理函数名、分组、所需权限点、是否按应用鉴权，以及当前密钥能不能调和原因。没有现成工具时用它，再用 describe_endpoint 看参数。 |
| `whoami` | 读 | 当前凭证代表哪个管理员、密钥的权限范围 / 应用范围 / 是否只读、生效权限点与可访问的应用列表。开始任何操作前先调用一次。 |

## cosmetics（23）

个性装扮：头像框、资料卡背景、昵称样式、勋章、号码铭牌、会员铭牌的目录、设置、设计稿草稿与发布、版本回退、素材库、用户的发放 / 收回 / 摘下、持有记录与统计。

| 工具 | 类别 | 说明 |
|---|---|---|
| `cosmetics_assets` | 读 | 素材库（设计稿 assets 里引用的素材编号来自这里），带尺寸、地址与被引用数。上传素材请在控制台进行。 |
| `cosmetics_catalog` | 读 | 装扮的表单目录：槽位（画布预设）、稀有度、获取方式、来源、设计稿规格枚举与上界、内置模板、本应用的会员档位与功能、当前设置。新建或设计前先看它。 |
| `cosmetics_create_item` | 写 | 新建一件装扮（草稿状态，需设计并发布后才能上架）。 |
| `cosmetics_delete_asset` | 危险 | 删除一个没被任何装扮引用的素材（连同存储里的文件，不可恢复）。 |
| `cosmetics_delete_item` | 危险 | 删除一件装扮（不可恢复）。有人持有过的不能删，请改为下架。 |
| `cosmetics_duplicate` | 写 | 复制一件装扮（基本信息 + 草稿），新编码自动加后缀，状态为草稿。 |
| `cosmetics_grant` | 写 | 给用户发一件装扮（站内信通知）。装扮须已上架；已永久持有时不重复发放。可用 cosmetics_revoke 收回。 |
| `cosmetics_item` | 读 | 单件装扮：基本信息、已发布的设计稿 design、设计器草稿 draft（素材地址已解析）。 |
| `cosmetics_items` | 读 | 装扮列表（不含设计稿），带持有人数与佩戴人数、是否有未发布的修改。 |
| `cosmetics_ownerships` | 读 | 装扮持有记录（谁从哪里得到了哪一件、到什么时候）。 |
| `cosmetics_publish` | 写 | 把草稿发布为新版本：上架中的装扮立即以新外观下发给所有用户（客户端按版本号刷新缓存）。可用 cosmetics_restore_revision 回退。 |
| `cosmetics_reorder` | 写 | 调整装扮在装扮中心的排序。 |
| `cosmetics_restore_revision` | 写 | 把某个历史版本放回草稿（不直接发布；确认后再调 cosmetics_publish）。会覆盖当前草稿。 |
| `cosmetics_revisions` | 读 | 发布历史（每个版本的设计稿，保留最近 50 份）。 |
| `cosmetics_revoke` | 危险 | 收回一条持有记录（立即失效，佩戴中的会消失；不可撤销，需要时重新发放）。 |
| `cosmetics_save_draft` | 写 | 保存设计器草稿（整份校验，错误信息会点名第几个图层哪个字段）。不影响已发布的版本，发布后才对用户生效。 |
| `cosmetics_save_settings` | 写 | 开启 / 关闭个性装扮并设置勋章位数。可随时改回。 |
| `cosmetics_set_status` | 写 | 上架 / 下架 / 回到草稿。下架后用户看不到、已持有的人也戴不上（重新上架即恢复）；未发布过的不能上架。 |
| `cosmetics_settings` | 读 | 装扮设置：是否开启、最多同时佩戴几枚勋章。 |
| `cosmetics_stats` | 读 | 装扮统计：件数、持有人数、佩戴人数、各槽位与来源分布、近 14 天发放、热门装扮、即将到期、素材占用、待发布草稿。 |
| `cosmetics_unequip` | 写 | 摘下用户某个槽位上的装扮（持有记录不变，用户可以重新佩戴）。 |
| `cosmetics_update_item` | 写 | 修改装扮的基本信息（没传的字段保持原值；槽位不能改）。已持有的人不受影响，获取方式变化即时生效。 |
| `cosmetics_user` | 读 | 一个用户的装扮：持有记录、佩戴行（各自是否生效与原因）、此刻身上的装扮、判定事实（会员、档位、等级、功能）。 |

## coupons（19）

优惠券与优惠活动：目录、概览、券（模板）的增改与上下线、发券与收回、用户券、活动（限时折扣 / 满减 / 支付返券返积分）、订单优惠记录与试算。

| 工具 | 类别 | 说明 |
|---|---|---|
| `coupons_catalog` | 读 | 优惠目录：券的优惠方式、适用范围、活动类型与折扣方式、人群、色调、状态与上限。建券、建活动前先看它。 |
| `coupons_create_promotion` | 写 | 新建一期活动（草稿，coupons_set_promotion_status 上线后对下单生效）。活动的完整配置（camelCase）：name、description、tag 角标（空则按规则生成）、theme、priority（同等优惠时高者优先）、kind 与 rule：discount 限时折扣 rule={discountMode: percent（rate 付款比例、maxDiscount）/ amount_off（amount）/ fixed_price（amount，只能用于指定会员套餐）}；threshold 满减 rule={tiers:[{minAmount, off}]}（1–5 档，门槛越高减得越多）；rebate 支付返券返积分 rule={minAmount, rebateCoupons:[{templateId, count}], rebateIntegral}（不改价格）。scopes（vip_purchase / integral_purchase / goods；rebate 另可 wallet_recharge）、planIds、packageIds（充值档位，rebate 用）、audience、stackWithCoupon 能否与券同享、startsAt / endsAt、perUserLimit 每人参与几次、totalLimit 总次数、budget 优惠总额上限（0 不限）。 |
| `coupons_create_template` | 写 | 新建一种券（草稿，coupons_set_template_status 上线后才能领、能发）。券的完整配置（camelCase，与控制台表单同形）：name 名称、description、theme（red/orange/gold/green/blue/purple）、kind（amount_off 立减：amount 元；percent_off 折扣：rate 付款比例 1–99，85 即 8.5 折，maxDiscount 封顶，0 不封顶）、minAmount 使用门槛（0 无门槛）、scopes 适用订单（vip_purchase 买会员 / integral_purchase 积分充值 / goods 普通商品；余额充值不能用券）、planIds 只限这些会员套餐（空为全部）、stackWithPromotion 能否与活动同享、validityMode（fixed：validFrom 可空 + validUntil；relative：领取后 validDelayDays 天生效、再过 validDays 天失效）、totalQuantity 发放总量（0 不限）、perUserLimit 领券中心每人限领（0 不限）、claimable 出现在领券中心、claimStartsAt / claimEndsAt、audience {kind: all/new_user/first_order/non_vip/vip, newUserDays}、refundReturn 全额退款后返还。已发过券的模板不能再改方式、面额、门槛、范围、叠加与有效期（42322）。 |
| `coupons_delete_promotion` | 危险 | 删除一期活动：只能删没有任何订单参与过的（否则 42324，请改为结束）。执行前向用户确认。 |
| `coupons_delete_template` | 危险 | 删除一种券：只能删一张都没发过的（否则 42324，请改为结束）。执行前向用户确认。 |
| `coupons_issue` | 写 | 给一批用户发券（暂停中的券也能发；每人一个事务，结果逐人列出）。会占用库存，执行前向用户复述人数与张数。 |
| `coupons_orders` | 读 | 订单优惠记录（新的在前）：原价、活动优惠、券优惠、应付、用的活动与券、返券状态与说明、订单状态。 |
| `coupons_overview` | 读 | 优惠概览：券与活动数、发出 / 已用 / 可用 / 过期张数、用了优惠的订单数与实付、券与活动各优惠了多少、返出的券与积分、逐日趋势、券与活动排行、发券来源。 |
| `coupons_promotion` | 读 | 一期活动的完整配置与统计。 |
| `coupons_promotions` | 读 | 活动列表：规则、范围、时段、人群、参与次数与累计优惠。 |
| `coupons_quote` | 读 | 替一个用户试算一笔订单（只算不写）：命中的活动、他每张券能不能用与原因、最后要付多少、返券预告。排查「为什么没打折」时用它。 |
| `coupons_revoke` | 危险 | 收回一张券：只能收回还没用、也没被待支付订单占用的。执行前向用户确认。 |
| `coupons_set_promotion_status` | 写 | 上线、暂停或结束一期活动（结束是终态）。上线即对所有之后的下单生效，执行前向用户复述。 |
| `coupons_set_template_status` | 写 | 上线（active）、暂停（paused：不能再领、再发，已发的照常能用）或结束（ended：终态，不能再上线）一种券。 |
| `coupons_template` | 读 | 一种券的完整配置与统计。 |
| `coupons_templates` | 读 | 券列表（进行中在前）：方式、面额、门槛、范围、有效期、库存与已发 / 已用张数、累计优惠金额。 |
| `coupons_update_promotion` | 写 | 修改一期活动：只传要改的字段，工具先读当前配置、合并后整份保存。改规则只影响之后的订单。 |
| `coupons_update_template` | 写 | 修改一种券：只传要改的字段，工具先读当前配置、合并后整份保存。 |
| `coupons_user_coupons` | 读 | 用户手里的券（新的在前）：券号、状态、来源、有效期、占用 / 使用的订单与抵扣金额、用户。 |

## egress（46）

出海网关：总览与运行态、画布（读、按名字增改节点与连线、校验、导入导出、应用、版本回滚）、路由解释与 TCP / UDP 自测、

| 工具 | 类别 | 说明 |
|---|---|---|
| `egress_add_rule` | 写 | 在规则链上新增一条网关路由规则并保存草稿（线上不变）。规则自上而下匹配，同一条规则内不同条件「同时满足」、同一条件多项「任一」。 |
| `egress_apply` | 危险 | 把当前草稿应用到线上：编译 → mihomo 核心校验并热重载（缺核心会先自动下载）→ 网关热替换路由表 → 记一个新版本。 |
| `egress_catalog` | 读 | 画布目录（按段取，避免一次返回过大）：节点类型与端口能连什么、网关协议与 UDP 承载方式、mihomo 各协议的字段（键、类型、选项、默认值、何时显示）、 |
| `egress_connect` | 写 | 在两个节点之间加一条连线并保存草稿（规则命中去向、网关未命中去向、线路经由、策略组成员、前置代理）。 |
| `egress_core_close_connections` | 危险 | 关闭经 mihomo 的一条或全部在途连接，调用方会收到连接错误并按各自策略重试。 |
| `egress_core_connections` | 读 | 经 mihomo 的在途连接：目标（域名或 IP:端口）、网络、经过的线路链、命中的核心规则、上下行字节、开始时间；附累计流量与内存。 |
| `egress_core_delay` | 写 | 经核心测延迟（毫秒，0 为超时）。结果会写进核心的延迟历史，url-test / fallback 组据此选路。 |
| `egress_core_dns` | 写 | 经 mihomo 的 DNS 模块解析（核心 DNS 关闭时走系统解析），用来排查节点域名解析或 DNS 污染。 |
| `egress_core_install` | 写 | 安装或升级 mihomo 核心：从 GitHub 发布页下载本机平台的包（镜像优先）并校验 sha256，装好后已有配置会自动重启核心。 |
| `egress_core_logs` | 读 | 核心日志（最近 2000 行）：核心自己的输出，以及网关托管核心时记下的事件（source=aegis：启动、热重载、安装、自动拉起、端口冲突）。 |
| `egress_core_maintenance` | 写 | 核心维护：重新下载 GeoIP / GeoSite 数据库，或清空 DNS 缓存。 |
| `egress_core_provider` | 写 | 立即更新订阅或规则集，或对订阅里的节点做一次健康检查。 |
| `egress_core_proxies` | 读 | 核心里的运行态：策略组（类型、当前选中、是否手动固定、成员与各自最近延迟）、节点（类型、是否存活、最近延迟、来自哪个订阅）、 |
| `egress_core_restart` | 危险 | 重启 mihomo 核心（配置不变；核心没在跑时按已应用的画布拉起）。经核心的在途连接会中断。 |
| `egress_core_rules` | 读 | 核心当前生效的分流规则（序号、类型、内容、目标、规则集条数、命中次数）。只有「交给 mihomo 分流」的流量按它们走。 |
| `egress_core_select` | 写 | 切换策略组当前使用的节点，立即生效、不需要应用画布（核心会记住选择，重启后保留）。 |
| `egress_core_status` | 读 | mihomo 核心状态：运行状态、版本、PID、启动与配置载入时间、配置摘要、节点 / 策略组 / 订阅 / 规则数、重启次数与最近错误、 |
| `egress_core_stop` | 危险 | 停止 mihomo 核心，直到下一次应用或重启。期间所有 mihomo 线路不可用，规则会按健康检查切到其它线路或失败。 |
| `egress_discard_draft` | 写 | 丢弃草稿的全部改动，回到已应用的版本（线上不变）。 |
| `egress_disconnect` | 写 | 去掉连线并保存草稿。 |
| `egress_explain` | 写 | 「这个目标会怎么出去」：按线上生效的路由表逐条判定，返回命中的规则与原因、动作、选中的线路与代理链、逐条匹配过程。不发请求。 |
| `egress_export_yaml` | 写 | 把当前草稿编译出的 mihomo 配置导出成 YAML（入站与控制器是示意值，运行时由网关注入）。 |
| `egress_graph` | 读 | 画布原样（nodes / edges，与控制台同形，密钥为占位）、来源（draft 草稿 / applied 已应用 / config 由当前配置生成）、 |
| `egress_history` | 读 | 应用记录（最近 20 个版本）：版本号、时间、操作人、备注、当时的规模概况。回滚用 egress_rollback，查看某一版的画布用 egress_version。 |
| `egress_import_config` | 写 | 导入 mihomo / Clash 配置或分享链接到画布（入站、控制器、TUN 等托管键自动剔除，按进程匹配的规则去掉）。 |
| `egress_move_rule` | 写 | 调整规则在规则链上的顺序（也能把没接入链的规则接进来）并保存草稿。规则自上而下匹配，越靠前优先级越高。 |
| `egress_nodes` | 读 | 画布节点的精简清单：规则按链上顺序带匹配条件、动作与命中去向；线路带协议地址、UDP 开关与经由；策略组带类型与成员； |
| `egress_overview` | 读 | 出海网关一屏总览：是否启用、配置来源（画布第几版 / 旧版控制台 / 环境变量）、草稿是否未应用、规则线路策略组节点订阅数量、 |
| `egress_probe` | 写 | 立即探测全部线路并写回健康状态：TCP 经线路请求探测地址，能承载 UDP 的线路另经它发一次 DNS 查询。返回每条线路两项结果与延迟。 |
| `egress_remove_node` | 写 | 从草稿画布删除一个节点及其连线（规则会从规则链摘出、前后自动接上）。只改草稿，应用前线上不变。 |
| `egress_reset_to_env` | 危险 | 撤掉画布与旧版控制台的配置，网关回到 .env 的 EGRESS_* 设置，mihomo 核心停止（画布草稿保留，之后可再应用）。 |
| `egress_rollback` | 危险 | 把某个历史版本重新应用到线上（记为新版本），mihomo 核心与网关路由表一起切换，当前草稿被它覆盖。 |
| `egress_runtime` | 读 | 网关运行态：每条线路的 TCP / UDP 健康、延迟、连接与失败次数、流量、UDP 会话与报文数、最近错误、所在代理链；每条规则的命中次数。 |
| `egress_save_graph` | 写 | 整体替换草稿画布（不影响线上）。小改动优先用按名字操作的工具；这个用于从 egress_version 取回旧版再存为草稿、或批量生成画布。 |
| `egress_set_core` | 写 | 修改「mihomo 核心」节点并保存草稿（没有就新建）：运行模式、日志级别、Geo 数据库、DNS 与其它顶层键。 |
| `egress_set_gateway` | 写 | 修改「网关设置」节点并保存草稿：总开关、未命中时的动作与去向、健康检查（含 UDP 探测）、超时。 |
| `egress_set_mihomo_rules` | 写 | 修改「mihomo 分流」表并保存草稿（没有就新建）：整表替换或插入规则、增删规则集。只有网关规则连到 mihomo_rules 的流量按这张表走。 |
| `egress_settings` | 读 | 当前生效的网关配置（编译后的路由表：端点、规则、健康检查、超时，密钥打码）与运行态、可选项目录。 |
| `egress_test` | 写 | 真实发一次出站请求（与业务同一条代码路径）：TCP 返回状态码、延迟、截断的响应体；UDP 返回往返延迟与解析结果。 |
| `egress_update_rule` | 写 | 修改一条规则并保存草稿：只改给了的字段，列表条件给了就整体替换（域名后缀也可用 add_ / remove_ 增减），targets 给了就整体替换去向。 |
| `egress_upsert_endpoint` | 写 | 新建或修改一条网关内置协议的线路并保存草稿（HTTP / HTTPS / SOCKS5 / SSH / Trojan / Shadowsocks / 直连）。 |
| `egress_upsert_group` | 写 | 新建或修改一个 mihomo 策略组并保存草稿：类型、成员（节点 / 策略组 / 订阅，按顺序）、内置出站、测速与筛选参数。 |
| `egress_upsert_provider` | 写 | 新建或修改一个 mihomo 订阅（proxy-provider，核心定时拉取，支持筛选、改名与健康检查）并保存草稿， |
| `egress_upsert_proxy` | 写 | 新建或修改一个 mihomo 节点（支持 mihomo 的全部协议）并保存草稿，可顺带加入策略组。 |
| `egress_validate` | 写 | 编译校验画布（与应用时同一套判据，不改任何东西）：错误与提醒、概况、编译出的网关路由表（规则顺序、每条规则去哪些线路、 |
| `egress_version` | 读 | 某个已应用版本的画布（密钥打码），可与当前草稿对比，或交给 egress_save_graph 存成草稿再改。 |

## features（3）

功能权益：用户的功能解锁（列表、授予、收回）。

| 工具 | 类别 | 说明 |
|---|---|---|
| `features_grant_unlock` | 写 | 给用户授予一项功能解锁（来源记为管理员授予），立即生效。 |
| `features_revoke_unlock` | 危险 | 收回用户的一条功能解锁，立即失效（不可撤销，需要的话只能重新授予）。执行前先向用户确认功能与记录 ID。 |
| `features_unlocks` | 读 | 一个用户的功能解锁：全部记录（来源、天数、到期、是否已收回）与当前生效的功能。 |

## functions（31）

远程函数：能力目录、函数增改删、静态检查与试跑、版本发布激活与回滚、真实调用、调用审计与重放、运行统计与全景、触发器与触发任务、KV、调用密钥。

| 工具 | 类别 | 说明 |
|---|---|---|
| `functions_activate_version` | 写 | 激活一个版本（原子切换，之后的每次调用都跑它）；回滚就是重新激活旧版本。立即影响线上调用，执行前向用户确认版本号。 |
| `functions_analyze` | 写 | 静态检查脚本（不执行、无副作用），返回带行列的诊断；只有 error 挡发布。 |
| `functions_catalog` | 读 | 远程函数的能力目录、平台事件、可发物品、额度与模板；写脚本、声明能力、建触发器之前先看它。 |
| `functions_create` | 写 | 新建函数（草稿，没有版本，接入方还调不到）。名字建好后不能改。 |
| `functions_create_key` | 写 | 新建一把函数调用密钥（afk_ 开头），明文只在这次返回、之后取不回。 |
| `functions_create_trigger` | 写 | 给函数加一个事件或定时触发器（每个函数最多 16 个），启用后自动真实执行。 |
| `functions_delete` | 危险 | 删除函数及其全部版本与触发器（不可恢复），接入方此后调用一律失败。只想暂停用 functions_update(status=disabled)。执行前先向用户确认函数名。 |
| `functions_delete_kv` | 危险 | 删除一个 KV 键（不可恢复）。计数、配额、已领取标记被删后，脚本会当作从未发生（如允许再领一次）。执行前先向用户确认。 |
| `functions_delete_trigger` | 危险 | 删除触发器（不可恢复），之后不再自动拉起。只想暂停用 functions_update_trigger(enabled=false)。执行前先向用户确认。 |
| `functions_delete_version` | 危险 | 删除一个未激活的版本（不可恢复，激活中的版本删不掉）。删了就不能再回滚到它。执行前先向用户确认。 |
| `functions_get` | 读 | 一个函数的完整定义：能力、超时与并发 / 频次闸门、函数配置 config、入参契约 inputSchema（及生成的 TypeScript 类型）、激活版本。 |
| `functions_get_invocation` | 读 | 一条调用的完整记录：入参（过大会截断）、输出、脚本日志、实际发生的 effects、SDK 用量、错误与耗时。 |
| `functions_get_version` | 读 | 一个版本的详情，含脚本正文 source（仅管理端可见）。改脚本时先取回当前版本正文再改。 |
| `functions_invocations` | 读 | 调用审计（新的在前）：eventId、来源、调用者、版本、状态、耗时、错误码与错误。排障先 status=error；详情用 functions_get_invocation。 |
| `functions_invoke` | 写 | 以管理员身份真实调用激活版本（来源记为 console），写操作全部真实执行。 |
| `functions_keys` | 读 | 函数调用密钥（afk_ 开头，供接入方服务端调用）列表：名称、前缀、创建人、最近使用、是否已撤销。不含明文。 |
| `functions_kv` | 读 | 浏览脚本的服务端状态 KV（应用级，多个函数共用）：键、值（过长截断）、作用域、过期时间（过期的也列出并标注）。查某个用户的配额计数用 scope=user + scope_id。 |
| `functions_list` | 读 | 函数列表：名称、说明、运行时（script / wasm / http）、状态（draft / active / disabled）、激活版本、声明的能力与闸门。 |
| `functions_overview` | 读 | 应用下全部函数的运行全景：调用量、成功率、来源分布、触发器积压，以及「为什么调不通」。 |
| `functions_publish_version` | 写 | 发布一个新版本（不可修改，版本号不能重复）。script 版本发布前后端会跑一遍静态检查，有 error 直接拒绝。 |
| `functions_replay` | 写 | 重放一条调用：用它记录下的入参与身份在当前激活版本上试跑（只记不做，同 functions_test）。修了 bug 后用它核对那条失败调用。需要 app:write 权限。 |
| `functions_retry_trigger_job` | 写 | 把一个失败的触发任务放回队列重新执行（真实执行，eventId 不变所以已成功的不会重复）。先看 last error，原因未消除时重试仍会失败。 |
| `functions_revoke_key` | 危险 | 撤销函数调用密钥（不可恢复），持有它的服务端此后调用一律 401。执行前先向用户确认密钥名称。 |
| `functions_stats` | 读 | 一个函数的运行状况：调用量、成功率、耗时分位（p50 / p95 / p99）、Top 错误、按小时分桶。 |
| `functions_test` | 写 | 试跑脚本：不建版本、不写调用审计、不产生真实副作用，发布前必跑。 |
| `functions_trigger_fire` | 写 | 立即真实执行一次触发器（同步，不是试跑），脚本的写操作真实生效、写调用审计。 |
| `functions_trigger_jobs` | 读 | 触发任务队列（新的在前）：哪个触发器、事件与用户、状态、已试次数、下次重试、最后错误。 |
| `functions_triggers` | 读 | 触发器列表：种类（event 平台事件 / schedule 定时）、事件或 Cron 与时区、固定入参、启用、下次执行时间、最近触发结果。 |
| `functions_update` | 写 | 修改函数：只传要改的字段，其余不变。改动对之后的每次调用立即生效（不需要发新版本）。 |
| `functions_update_trigger` | 写 | 修改触发器（种类不能改，要换种类请删了重建）。只传要改的字段；说明不传时沿用原值（后端会清空，这里先读后合并）。 |
| `functions_versions` | 读 | 版本列表（新的在前）：版本号、产物摘要、备注、发布人、时间、是否激活。正文用 functions_get_version 取。 |

## grant（19）

物品发放：目录、画布规则（新建、修改、启停、删除）、校验与预演、立即执行与取消、执行记录、发放记录与人工处理、总览。

| 工具 | 类别 | 说明 |
|---|---|---|
| `grant_cancel_run` | 写 | 取消一次正在进行的执行：当前这批（≤200 人）处理完就停，已发出的物品不会收回，取消后不能续跑（需要时重新 grant_run，已发过的人按幂等跳过不会再发）。 |
| `grant_catalog` | 读 | 物品发放的目录：14 种物品（取值形态、单位、上下界、能否写表达式）、节点与端口、触发方式、事件（及事件字段）、条件字段与运算符、 |
| `grant_create` | 写 | 新建发放规则，状态为草稿（draft，不会触发、不会发放）。graph 与 template 都不给时后端给一张初始画布（手动执行 → 全部用户 → 10 积分）。 |
| `grant_create_simple` | 写 | 按表单生成一条直线画布（触发器 → 目标人群 → [频次限额] → 发放物品 → [站内信]）并新建为草稿规则，不会立即发放。 |
| `grant_delete` | 危险 | 删除发放规则（仅限没有发放记录的规则，不可恢复；有记录的返回 40900，请用 grant_set_status 归档）。执行前先向用户确认规则名称与 ID。 |
| `grant_fulfill` | 写 | 把一条人工发放（manual）的记录标记为已处理（fulfilled），并给用户发站内信（含 note）。消息发出后无法撤回，执行前先向用户确认 note 内容。 |
| `grant_get` | 读 | 一条发放规则的完整信息（含画布 graph、版本、生效期、下次执行时间）。 |
| `grant_get_record` | 读 | 一条发放记录的详情：判定路径（steps）、计划发放（items）、实际结果（results）、事件数据、错误、处理人与备注。 |
| `grant_get_run` | 读 | 一次执行的详情：进度（已处理 / 发放 / 跳过 / 失败、游标、心跳）、错误与执行时的画布快照。 |
| `grant_overview` | 读 | 物品发放总览：规则数与生效数、发放记录数与人数、今日发放、待人工处理、失败、执行中，近 N 天趋势与近 30 天按物品汇总。 |
| `grant_preview` | 写 | 预演发放规则（只判定、不发放、不写记录）。 |
| `grant_records` | 读 | 发放记录（新的在前）：谁、哪条规则 / 哪次执行 / 哪个事件、状态、计划发放的物品与实际结果（含折算说明、流水号）、失败原因。查待人工处理的用 status=pending。 |
| `grant_retry` | 写 | 重试一条失败的发放记录：按规则当前的画布对这个人重新判定并真实发放（成功即到账、不能通过本工具收回）。 |
| `grant_rules` | 读 | 发放规则列表：状态、触发方式（事件 / Cron）、生效期、版本、下次执行时间，附发放统计（记录、人数、今日、待处理、失败）与正在进行的执行。 |
| `grant_run` | 危险 | 立即执行一次规则：对目标人群逐人判定并真实发放物品（后台执行，返回这次执行；用 grant_get_run 看进度）。 |
| `grant_runs` | 读 | 执行记录（手动与定时，新的在前）：状态 running / succeeded / failed / cancelled，总人数、已处理、发放、跳过、失败、操作人与起止时间。 |
| `grant_set_status` | 写 | 上线、暂停、归档发放规则或退回草稿。上线前后端会完整校验画布与引用的套餐 / 功能。 |
| `grant_update` | 写 | 修改发放规则（版本号加一）。只传要改的字段，其余沿用当前值（后端整体覆盖，这里先读后合并；状态请用 grant_set_status）。 |
| `grant_validate` | 写 | 校验画布（不保存、不发放）：结构、端口、无环、配置、表达式、引用的套餐与功能。返回 {valid, issues: [{level, nodeId?, edgeId?, message}]}。需要 app:write 权限。 |

## identity（27）

用户主档（跨应用统一身份，仅超级管理员）：身份、应用映射与同步、标签、分群、黑白名单、合并、申诉、注销，以及用户设置的初始化与体检。

| 工具 | 类别 | 说明 |
|---|---|---|
| `identity_add_list_entry` | 写 | 加入黑名单或白名单（按身份、邮箱、手机号或 IP 之一）。 |
| `identity_appeal` | 写 | 提交或审核身份申诉。 |
| `identity_appeals` | 读 | 身份申诉列表。 |
| `identity_cancel_deactivation` | 写 | 撤销一个尚未执行的身份注销。 |
| `identity_check_list` | 写 | 检查邮箱、手机号或 IP 是否命中黑名单。 |
| `identity_cleanup_settings` | 危险 | 清理应用里孤立 / 无效的用户设置。默认只演练，确认后再 dry_run=false。 |
| `identity_create` | 写 | 手工建一个全局身份（通常由同步自动生成）。 |
| `identity_deactivate` | 危险 | 发起身份注销（冷静期满后执行，期间可撤销）。先向用户确认。 |
| `identity_deactivations` | 读 | 待执行的身份注销请求。 |
| `identity_delete_segment` | 危险 | 删除分群。 |
| `identity_get` | 读 | 一个全局身份的详情，可附带它在各应用的账号映射与标签。 |
| `identity_initialize_settings` | 写 | 为用户补齐默认个人设置（已有的不覆盖），或体检并自动修复。 |
| `identity_link_account` | 写 | 把某个应用的用户账号挂到全局身份下。 |
| `identity_lists` | 读 | 主档黑白名单条目。 |
| `identity_manage_tag` | 写 | 管理身份标签：新建、删除，给身份打标或摘标。 |
| `identity_merge` | 危险 | 合并两个全局身份（被并入的身份的映射、标签转到保留身份，不可撤销）。先向用户确认。 |
| `identity_merges` | 读 | 身份合并历史。 |
| `identity_remove_list_entry` | 危险 | 移除一条黑白名单条目。 |
| `identity_save_segment` | 写 | 新建或修改分群。 |
| `identity_search` | 读 | 检索全局身份（一个自然人在各应用里的账号归到同一身份下）。 |
| `identity_segment_member` | 写 | 把身份加入或移出静态分群。 |
| `identity_segments` | 读 | 分群列表，或某个分群的成员。 |
| `identity_sync` | 写 | 把应用用户同步进用户主档（建身份或更新映射）。整应用同步是后台批量任务。 |
| `identity_tags` | 读 | 全部身份标签。 |
| `identity_unlink_account` | 危险 | 解除一条应用账号与全局身份的映射。 |
| `identity_update` | 写 | 修改身份的状态、生命周期或风险等级（只传要改的）。 |
| `identity_user_settings` | 读 | 用户个人设置：查某个用户的设置、应用级统计，或做完整性体检。 |

## invite（12）

邀请：开关与配置、邀请码（个人码 / 活动码）管理、邀请关系与邀请人奖励的发放 / 取消、统计与目录。

| 工具 | 类别 | 说明 |
|---|---|---|
| `invite_cancel` | 危险 | 取消一条等待中（pending）的邀请人奖励（之后不会再发；被邀请人已到账的奖励不收回）。不可撤销，先向用户确认。 |
| `invite_catalog` | 读 | 邀请表单目录：可发的奖励类型与取值形态、各枚举（注册字段、码字符集、邀请人资格、发放时机）、默认配置与上限。 |
| `invite_codes` | 读 | 邀请码列表（个人码与活动码，含使用次数、码主、奖励与有效期）。 |
| `invite_create_codes` | 写 | 创建活动码：指定一个，或按应用的码格式批量生成。返回创建出的码。 |
| `invite_delete_code` | 危险 | 删除活动码（不可恢复；已成立的邀请关系保留码的快照）。只想暂停请用 invite_set_code_status。先向用户确认。 |
| `invite_relations` | 读 | 邀请关系（谁邀请了谁、通过哪个码、双方奖励的发放情况）。 |
| `invite_set_code_status` | 写 | 启用 / 停用一个邀请码（个人码也可以停用；停用后不能再被填写，已成立的邀请不受影响）。 |
| `invite_settings` | 读 | 应用的邀请开关与完整配置（注册表单、个人码格式、邀请人资格、双方奖励、里程碑、发放时机与上限、防刷、文案）。 |
| `invite_settle` | 写 | 立即发放一条等待中（pending）的邀请人奖励，不看发放条件与上限。发出后不能收回，先向用户确认。 |
| `invite_stats` | 读 | 邀请概览：总邀请数、成功数、按天趋势、邀请最多的人与用得最多的活动码。 |
| `invite_update_code` | 写 | 修改活动码（码本身不改）。只传要改的字段：后端整体覆盖，这里先查出现有配置再合并。 |
| `invite_update_settings` | 写 | 修改邀请开关与配置。只传要改的字段（后端整体覆盖，这里先读后合并）。奖励改动只影响之后的邀请。 |

## leaderboard（11）

排行榜：设置与目录、实时 / 往期榜单、移出名单、周期结算与快照、奖励重试、概览统计。

| 工具 | 类别 | 说明 |
|---|---|---|
| `leaderboard_board` | 读 | 管理端榜单：真实账号、取值、名次（被移出的人也列出、名次为空）、匿名偏好、最后获得积分时刻。 |
| `leaderboard_exclude` | 写 | 把用户移出所有排行榜（含未结算的周期，已结算的快照不改写）。可用 leaderboard_include 放回。返回 added 与不存在的 missing。 |
| `leaderboard_exclusions` | 读 | 移出名单（被管理员移出所有榜单的用户、原因、操作人）。 |
| `leaderboard_include` | 写 | 把一个用户从移出名单里放回，重新参与排名。不在名单里时返回 40454。 |
| `leaderboard_retry_snapshot` | 写 | 把一期快照里发放失败（failed）的奖励全部置回待发放，由结算循环重新发放（幂等键保证不重复发）。返回重新排队的条数。 |
| `leaderboard_settings` | 读 | 排行榜设置与目录：开关、各榜开关与顺序、上榜人数、最低值、展示身份、匿名、是否计入管理员调整、周期榜奖励档位； |
| `leaderboard_settle` | 危险 | 手动结算一个已结束的周期：生成快照并按档位发奖励（幂等：已结算过直接返回原快照，created=false）。 |
| `leaderboard_snapshot_entries` | 读 | 一期快照的名次条目（结算时冻结的名次、取值、展示名、应发奖励与发放结果 / 失败原因）。 |
| `leaderboard_snapshots` | 读 | 往期结算快照列表（期号、参与人数、结算人与时间、奖励发放统计）。 |
| `leaderboard_stats` | 读 | 排行榜概览：各榜参与人数、本期前 3、最近一次结算时间、移出人数、待发与失败的奖励数。 |
| `leaderboard_update_settings` | 写 | 修改排行榜设置，立即生效（缓存键含这些设置）。只传要改的字段，后端整体覆盖，这里先读后合并。 |

## lottery（25）

抽奖：表单目录、活动与奖品（新建、修改、启停、删除）、策略模拟、计算引擎（精确分析、奖盘求解、大规模推演）、统计与出奖审计、抽奖记录与人工奖品发放、抽奖次数、至尊加成。

| 工具 | 类别 | 说明 |
|---|---|---|
| `lottery_activities` | 读 | 抽奖活动列表（含奖品、总抽奖次数、人数、今日次数、待人工发放数与积分套利检查）。 |
| `lottery_adjust_tickets` | 写 | 给一个用户发放或扣减抽奖次数，返回调整后的账户。发放会给用户发站内信，扣减不可撤回：执行前先向用户确认数量与原因。 |
| `lottery_analyze` | 读 | 精确分析奖盘（不抽样、不写库，只读权限即可）：每种人群的综合概率（含保底、软保底、伪随机，longRun）对公示概率（nominal）、 |
| `lottery_audit` | 读 | 出奖审计：实际出奖分布与配置概率的整体检验（Mahalanobis χ²）和各奖品的边际检验，判断是否偏离配置。 |
| `lottery_catalog` | 读 | 抽奖活动表单的目录：奖品类型与取值形态、界面形态、活动状态、已拥有处理方式、可选的会员套餐 / 功能标识 / 激励广告场景、策略与特权的可选项。新建或修改活动前先看它。 |
| `lottery_compute_cancel` | 写 | 取消一个排队或执行中的推演任务（已经结束的原样返回）。执行中的任务几秒内停下，不留结果。 |
| `lottery_compute_delete` | 危险 | 删除一个已经结束的推演任务连同它的结果（不可恢复）。还在排队或执行的要先 lottery_compute_cancel。 |
| `lottery_compute_job` | 读 | 一个推演任务的状态、进度与结果。status：queued 排队 / running 执行中（progress / total 为已演完的平行世界数）/ |
| `lottery_compute_jobs` | 读 | 推演任务列表（新的在前；状态、规模摘要、进度，不带结果）。 |
| `lottery_compute_run` | 写 | 发起一次大规模推演（异步任务，立刻返回任务；不发奖、不扣次数，需要 app:write 权限）：一批人按各自的身份连续抽若干天， |
| `lottery_create` | 写 | 新建抽奖活动（连同全部奖品）。建议先以 draft 创建、用 lottery_simulate 验证中奖率，再用 lottery_set_status 上线。直接以 active 创建会立即对用户开放。 |
| `lottery_delete` | 危险 | 删除抽奖活动（仅限没有抽奖记录的活动，不可恢复）。有记录的活动请用 lottery_set_status 结束。执行前先向用户确认活动名称与 ID。 |
| `lottery_draws` | 读 | 抽奖记录 / 中奖记录（奖品快照、来源、发放结果与折算、状态）。查待人工发放的奖品用 status=pending。 |
| `lottery_fulfill` | 写 | 把一条人工发放的奖品标记为已发放，并给用户发站内信（含 note）。消息发出后无法撤回，执行前先向用户确认 note 内容。 |
| `lottery_get` | 读 | 一个抽奖活动的完整配置（奖品、策略、人群特权、已拥有处理方式）与汇总。 |
| `lottery_save_settings` | 写 | 保存应用的至尊加成（整体替换），会改变所有跟随应用设置的活动的出奖概率：执行前先向用户复述参数并确认。 |
| `lottery_set_status` | 写 | 上线、暂停或结束抽奖活动。上线前会按完整规则复核一遍（奖品、引用的套餐 / 功能 / 场景）；上线与结束立即对用户生效，执行前先确认。 |
| `lottery_settings` | 读 | 应用的抽奖设置：每日运气的至尊加成（supreme），附可选的会员档位与开了每日运气的活动各自的加成来源（activity / app）。 |
| `lottery_simulate` | 写 | 按出奖策略模拟抽奖（不写库、不发奖、不扣次数）：实际中奖率、各奖品分布、首中次数与连续未中分布。需要 app:write 权限。 |
| `lottery_solve` | 读 | 按目标反解奖盘权重（不保存，只读权限即可）：在满足全部目标的权重里取对现有奖盘改动最小的一组（KL 散度最小）， |
| `lottery_stats` | 读 | 一个活动的概览、按天趋势、次数来源与奖品分布。 |
| `lottery_ticket_accounts` | 读 | 有抽奖次数账户的用户（余额多的在前），含赠送 / 兑换两档与累计发放、使用。 |
| `lottery_ticket_ledger` | 读 | 抽奖次数流水（新的在前）：每一次发放、抽奖使用、扣减，带变动后余额与来源单号。 |
| `lottery_tickets` | 读 | 抽奖次数：留空 user_id 时为总览（持有人数、未用次数分赠送 / 兑换两档、今天发放与使用、各来源累计与剩余）； |
| `lottery_update` | 写 | 修改抽奖活动。只传要改的字段，其余沿用当前配置（后端整体覆盖，这里先读后合并；状态请用 lottery_set_status）。 |

## music（20）

音乐推荐：总览、听众与画像、推荐预览、作品与歌手排行、搜索分析、模型训练与发布、应用配置、干预规则、A/B 实验、清除听歌数据。

| 工具 | 类别 | 说明 |
|---|---|---|
| `music_artists` | 读 | 歌手排行（播放、听众、分钟、作品数、完播率、跳过率、收藏），或一位歌手的详情（统计、听众走势、代表作、模型里的相似歌手、 |
| `music_config` | 读 | 音乐推荐的应用配置：开关（推荐 / 采集）、打分权重、训练窗口与半衰期、ALS / ItemCF / 精排参数、通道融合权重、多样性、 |
| `music_delete_rule` | 危险 | 删除一条运营干预规则，立即不再生效，不可恢复（只想暂停用 music_save_rule 设 enabled=false）。执行前先向用户复述并取得确认。 |
| `music_experiment_action` | 危险 | 开始、停止或删除一个 A/B 实验。开始与停止立即改变线上用户拿到的推荐，删除不可恢复；执行前先向用户复述实验与动作并取得确认。 |
| `music_experiment_results` | 读 | A/B 实验效果：各变体的用户数、请求、曝光、点击、播放、完播、人均分钟，点击率与播放率相对对照组 A 的提升和显著性（两比例 z 检验 p 值）， |
| `music_experiments` | 读 | A/B 实验列表：名称、场景、状态（draft 草稿 / running 运行中 / stopped 已停止）、各变体流量与覆盖参数、开始与停止时间。 |
| `music_forget_user` | 危险 | 清除一个用户在本应用的全部听歌数据：事件与曝光、实时状态、模型里的向量与画像（下次训练前就不再使用），不可恢复。 |
| `music_models` | 读 | 训练记录列表（状态、触发方式、指标、规模、耗时、是否当前发布），或一次训练的详情（训练时的配置快照、指标对比热度基线、 |
| `music_overview` | 读 | 音乐推荐总览：每日事件与听歌人数 / 分钟 / 完播率 / 跳过率（含上一周期对比）、事件类型、时段、各场景曝光点击播放、 |
| `music_preview` | 读 | 以某个用户的身份预览推荐（不发曝光、不影响线上）：每首的分数、推荐理由与各通道分数拆解（als / itemcf / artist / trending / |
| `music_publish` | 写 | 发布一次训练成功的模型（回滚也用它：发布旧版本即可），立即影响本应用全部用户的推荐。只能发布训练成功且模型文件仍保留的版本（否则 40900）。 |
| `music_rules` | 读 | 运营干预规则列表：block 屏蔽 / boost 加权 / pin 置顶，目标（作品或歌手）、生效场景、权重或位置、生效时间段、启停、 |
| `music_save_experiment` | 写 | 新建（草稿）或修改一个 A/B 实验。用户按「实验 ID:用户 ID」哈希分到 0–99 的桶，命中的变体覆盖本次推荐参数。 |
| `music_save_rule` | 写 | 新建或修改一条运营干预规则，全应用立即生效（影响所有人的推荐）。修改时工具先读出原规则再合并，只改给出的字段。 |
| `music_search_stats` | 读 | 搜索分析：搜索次数与人数、搜索后点击率、热门搜索词、搜了没点的词（曲库或排序可能有问题）、每日走势。 |
| `music_track` | 读 | 作品详情：各音源版本、统计（含不感兴趣人数）、每日播放走势、相似作品（ItemCF 邻居与 ALS 近邻）。 |
| `music_tracks` | 读 | 作品排行：播放、听众、分钟、完播率、跳过率、收藏。作品以 workKey 区分（同一首歌的各音源版本合并）。 |
| `music_train` | 写 | 立即训练一次模型（进队列，同一应用同时只训练一个）。返回这条训练记录；autoPublish 打开且指标达标时训练完自动发布。 |
| `music_update_config` | 写 | 修改音乐推荐的应用配置，立即影响本应用全部用户的推荐（训练参数下次训练生效）。只传要改的字段：工具先读现有配置再合并保存 |
| `music_user` | 读 | 听众与个人画像。给 user_id：画像（与客户端同形）+ 实时状态（最近播放、正负反馈、不喜欢的歌手、曝光疲劳）+ 模型里的口味、 |

## numbers（35）

用户号码：总览、目录、设置（只改给的字段）与概率试算、号码规则（会员档位的号码尾数档位）的增删改排与预览、

| 工具 | 类别 | 说明 |
|---|---|---|
| `numbers_adjust_rights` | 危险 | 调整一个用户的号码权益余额，返回调整后的全部权益。 |
| `numbers_applications` | 读 | 短号申请的审核列表与各状态计数：每条带申请的号码与等级、理由、申请人的账号 / 昵称 / 当前号码 / 会员档位 / 注册时间 / 等级、 |
| `numbers_approve_application` | 写 | 发放一条待审核的短号申请：申请人换上这个号（不扣权益、不看冷却），旧号按设置冻结给本人，并发站内信。执行前向用户复述申请人与号码并确认。 |
| `numbers_assign` | 危险 | 给用户指定号码：不扣权益、不看冷却，用户原来的号按冻结天数冻结。 |
| `numbers_batch_applications` | 写 | 批量发放或不发放短号申请：逐条各自处理，返回成功的编号与失败的原因。执行前向用户复述条数与动作并确认。 |
| `numbers_catalog` | 读 | 号码目录：五个等级（名称与建议主色）、规律（带本应用生效的等级）、权益种类、流水来源与设置边界。改设置前先看它。 |
| `numbers_delete_rule` | 危险 | 删除一条号码规则，返回保存后的整份设置。 |
| `numbers_draws` | 读 | 摇号单（新的在前）：候选号与各自等级、当时的号运、状态、选中的号、锁定到期时间。 |
| `numbers_exempt_retention` | 写 | 让用户当前的号码脱离号码规则：不再受保留策略约束、会员到期也不会被收回（清掉已记的收回时间）。执行前向用户确认。 |
| `numbers_history` | 读 | 换号记录（新的在前）：旧号、新号、等级、来源（change 改号卡 / ticket 靓号券 / draw 摇号 / frozen 换回旧号 / admin 管理员指定 / grant 物品发放 / rollback 回滚）、用掉的权益。 |
| `numbers_holds` | 读 | 号码占用列表：保留号、冻结中的旧号（带原主人）、摇号锁定的候选号、短号申请锁定的号，含备注与到期时间。 |
| `numbers_inspect` | 读 | 查一个号码：等级、命中的规律、谁在用、是否被保留 / 冻结 / 锁定为候选。 |
| `numbers_inventory` | 读 | 号码库存：1–12 位每个位数在用、保留、冻结、摇号候选各多少、号码空间多大，短号是否开放、配额与剩余（-1 为不限）。 |
| `numbers_ledger` | 读 | 号码权益流水（新的在前）：每笔发放与使用的变动量、变动后余额、来源（item_grant / level / card_key / points_store / lottery / invite / leaderboard / promo / rewarded_ad / admin / change / draw / boost 用加速卡 / refund）与单号。 |
| `numbers_move_rule` | 写 | 调整一条号码规则的优先级（列表顺序），返回保存后的整份设置。 |
| `numbers_overview` | 读 | 号码总览：用户数、各级号码数、今日与近 7 天换号、今日摇号、打开的摇号单、各类占用数（保留 / 冻结 / 候选）、未用的权益合计。 |
| `numbers_preview_odds` | 写 | 试算摇号各级出现概率：以当前设置为底、套上给出的改动（不保存），算某个号运下 0–4 级各自的概率。只算不写。 |
| `numbers_preview_rules` | 读 | 预览号码规则（只算不写）：体检结论（错误 / 提醒 / 说明，含规则遮挡与等级冲突）、发号排除条件；给了号码时还有它的等级、 |
| `numbers_reclaim` | 危险 | 收回用户的号码：换成一个默认位数的普通号，原号冻结给本人（冻结期内恢复资格可免费换回）。不可直接撤销（可用 numbers_assign 指定回去）。执行前复述用户与原因并确认。 |
| `numbers_reject_application` | 写 | 不发放一条待审核的短号申请：号码放出，申请人收到带原因的站内信，并按设置开始再次申请的冷却。执行前向用户复述并确认。 |
| `numbers_release` | 危险 | 删掉一条号码占用：保留号放出（之后任何人可自选或摇到）、冻结的旧号提前解除（原主人失去免费换回的机会）、锁定的候选号释放。 |
| `numbers_reserve` | 写 | 把一批号码设为保留号：用户自选与摇号都拿不到，只能管理员 force 指定。已有人在用或格式不对的跳过，结果里分 reserved / skipped。 |
| `numbers_reserve_bulk` | 写 | 按位数一次保留一批短号（4 位最多 9000 个）：用户自选与摇号都拿不到，只能管理员指定；有人在用的跳过。执行前向用户复述位数与范围。 |
| `numbers_reset_cooldown` | 写 | 结束用户当前的换号冷却（上次换号时间不变，下一次自己换号重新计冷却）。 |
| `numbers_rollback` | 危险 | 把用户的号码回到某次换号之前的那个号（强制，不扣权益、不看冷却）。 |
| `numbers_rule_stats` | 读 | 按号码规则统计：当前按这条规则持有号码的人数、已失去资格等待收回的人数、近 7 天与累计按它换上的次数（已删除的规则也列出）。 |
| `numbers_rules` | 读 | 号码规则（按优先级排列）连同编辑用的目录：匹配方式、锚定、生日格式、受众（含本应用的会员档位 id 与名称）、花费、保留策略； |
| `numbers_save_rule_settings` | 写 | 修改短号设置、短号申请、档位方案与默认保留策略（只改给出的项），返回保存后的整份设置。执行前向用户复述改动。 |
| `numbers_save_settings` | 写 | 修改号码设置：只传要改的字段，工具先读当前设置、合并后整份保存。 |
| `numbers_set_rule_enabled` | 写 | 启用或停用一条号码规则（停用后它既不判定也不约束保留），返回保存后的整份设置。 |
| `numbers_settings` | 读 | 应用的号码设置：开关、可换位数范围、默认位数、是否允许自选、换号冷却与冷却加速卡每张缩短的小时数、旧号冻结、摇号候选数与锁定时长、各级权重、号运、规律等级覆盖。 |
| `numbers_settings_log` | 读 | 号码设置的改动日志（新的在前）：操作人、时间、改了哪些项（含规则的新增 / 修改 / 删除 / 顺序），以及改动前后的整份设置。 |
| `numbers_sweep_retention` | 写 | 立即对本应用跑一轮号码保留巡检（平时每十分钟一轮）：按规则取得号码、已失去资格的人记下收回时间并发站内信，宽限期到了的收回成普通号。 |
| `numbers_upsert_rule` | 写 | 新建或修改一条号码规则（按 id 匹配；没有 id 或 id 不存在就新建），返回保存后的整份设置。 |
| `numbers_user` | 读 | 一个用户的号码页：当前号码与等级、权益余额（改号卡 / 各级靓号券 / 摇号次数 / 冷却加速卡）、打开的摇号单、冻结中的旧号、最近换号与今日号运。 |

## organizations（71）

组织：目录与汇总、组织增改删、状态 / 层级 / 转让 / 配额 / 规则、部门与汇报线、成员与权限解释、邀请、岗位、自定义角色与授予、审批流程与审批、应用绑定、协作组、操作日志。

| 工具 | 类别 | 说明 |
|---|---|---|
| `organizations_activity` | 读 | 组织的操作日志：谁在什么时候做了什么。 |
| `organizations_add_department_members` | 写 | 把已在组织内的成员加入部门，逐个返回结果。 |
| `organizations_add_member` | 写 | 直接把管理员加入组织（不需要对方同意；要征得同意用 organizations_invite）。 |
| `organizations_approval` | 读 | 一张审批单的详情：申请内容、步骤、处理记录、当前待处理的人与自动执行结果。 |
| `organizations_approval_chains` | 读 | 审批流程配置：触发时机、步骤与是否启用。 |
| `organizations_approvals` | 读 | 组织的审批记录。 |
| `organizations_apps` | 读 | 组织绑定的应用，区分归组织所有与仅授权访问。 |
| `organizations_assign_member_departments` | 写 | 设置一位成员所在的部门：整体替换或追加，可同时指定主部门。 |
| `organizations_assignable_admins` | 读 | 搜索可以加入组织的管理员。 |
| `organizations_batch_create_departments` | 写 | 一次建多个部门，可嵌套下级。 |
| `organizations_batch_members` | 危险 | 批量处理成员：加入、移出、停用 / 恢复、改组织角色、分配部门。逐个返回成功、进入审批与失败原因。 |
| `organizations_batch_set_status` | 危险 | 批量停用、归档或恢复组织，逐个返回成功与失败原因。 |
| `organizations_bind_app` | 写 | 把应用绑定到组织：归组织所有，或只授权访问。 |
| `organizations_bindable_apps` | 读 | 可以绑定到这个组织的应用。 |
| `organizations_cancel_invitation` | 危险 | 撤回一条待处理的邀请，对方不能再接受。 |
| `organizations_collab_groups` | 读 | 跨部门协作组：参与的部门与互相开放的权限。 |
| `organizations_create` | 写 | 新建组织，可带初始部门，或复制另一个组织的部门、岗位、角色与审批流程。 |
| `organizations_create_department` | 写 | 新建一个部门。 |
| `organizations_decide_approval` | 危险 | 以当前管理员身份通过或拒绝一张审批单。决定不能撤回，最后一步通过后立即执行申请的操作；先让用户确认。 |
| `organizations_delete` | 危险 | 删除组织及其部门、成员关系、角色与审批流程。不可恢复，执行前先用 organizations_overview 核对并让用户确认。 |
| `organizations_delete_approval_chain` | 危险 | 删除审批流程，之后对应操作不再需要审批。进行中的审批不受影响。 |
| `organizations_delete_collab_group` | 危险 | 删除协作组，部门之间互相开放的权限随之失效。 |
| `organizations_delete_department` | 危险 | 删除部门，按 strategy 处理其中的成员与子部门。不可恢复。 |
| `organizations_delete_position` | 危险 | 删除岗位，担任这个岗位的成员变为没有岗位。 |
| `organizations_delete_role` | 危险 | 删除自定义角色，全部授予一并收回。不可恢复。 |
| `organizations_department` | 读 | 一个部门的详情。 |
| `organizations_department_members` | 读 | 一个部门的成员：负责人、岗位、职务、直属上级与代理人。 |
| `organizations_departments` | 读 | 部门树，带负责人与人数。 |
| `organizations_get` | 读 | 一个组织的资料、配额、规则、用量，以及当前管理员在其中的有效权限（access）。 |
| `organizations_grant_role` | 写 | 把自定义角色授予成员，可限定在一个部门及其下级内生效。 |
| `organizations_invitations` | 读 | 组织发出的邀请记录。 |
| `organizations_invite` | 写 | 邀请管理员加入组织，对方会收到通知，接受后才加入。 |
| `organizations_leave` | 危险 | 当前管理员自己退出组织，部门、角色授予随之失去；所有者要先转让。 |
| `organizations_list` | 读 | 组织列表：按关键词、状态、类型、上级筛选。 |
| `organizations_member` | 读 | 一位成员的档案：组织角色、所在部门、自定义角色、工号与状态。 |
| `organizations_member_access` | 读 | 解释一位成员的权限：逐项列出来源（组织角色、角色授予、部门负责人、代理、协作组、平台级授权），未持有的来源为空。 |
| `organizations_members` | 读 | 组织成员列表：按关键词、组织角色、自定义角色、岗位、部门、状态筛选。 |
| `organizations_merge_department` | 危险 | 把部门的成员与子部门并入目标部门，然后删除这个部门。不可撤销。 |
| `organizations_metadata` | 读 | 组织系统的取值目录：内置角色、权限点目录与角色预设、组织 / 部门类型、各种状态、审批触发时机、删除策略、操作日志动作、默认规则。 |
| `organizations_move` | 写 | 把组织移到另一个组织之下，或移为顶级组织（下级组织一起移动）。 |
| `organizations_move_department` | 写 | 移动部门到另一个上级之下，或调整同级顺序（下级部门一起移动）。 |
| `organizations_my_approvals` | 读 | 当前管理员跨组织的审批：待我审批、我发起的、我处理过的。 |
| `organizations_my_invitations` | 读 | 当前管理员跨组织收到或发出的邀请。 |
| `organizations_overview` | 读 | 一个组织的概览：人数与部门统计、角色分布、最大的部门、近 12 周加入趋势、下级组织、最近操作。 |
| `organizations_positions` | 读 | 岗位列表，带职级与人数。 |
| `organizations_reassign_approval` | 写 | 把审批单的当前步骤转交给另一位在职成员，需要 org:approval:manage。 |
| `organizations_remove_department_member` | 危险 | 把成员移出部门（仍在组织内），在这个部门的岗位、汇报与代理关系随之清除。 |
| `organizations_remove_member` | 危险 | 把成员移出组织，部门关系与角色授予随之失去。 |
| `organizations_reporting_lines` | 读 | 全组织的汇报关系：每个人在各部门的直属上级，一次取齐。 |
| `organizations_resend_invitation` | 写 | 重发待处理或已过期的邀请：重新计时并再次通知对方。 |
| `organizations_respond_invitation` | 危险 | 以当前管理员身份接受、拒绝收到的邀请，或撤回自己发出的邀请。处理后不能改。 |
| `organizations_retry_approval` | 危险 | 重新执行已通过但自动执行失败的审批单。会真正执行申请的操作（可能是移出成员或删除部门），先用 organizations_approval 核对。 |
| `organizations_revoke_role` | 危险 | 收回成员的自定义角色授予。 |
| `organizations_role_grants` | 读 | 一个自定义角色授予了谁、在哪个部门范围内生效。 |
| `organizations_roles` | 读 | 自定义角色列表（权限点、是否默认授予、人数）与各内置角色的人数。 |
| `organizations_save_approval_chain` | 写 | 新建或修改审批流程（修改时只传要改的）。启用后对应操作要审批通过才生效；修改只影响之后发起的审批。 |
| `organizations_save_collab_group` | 写 | 新建或修改协作组（修改时只传要改的）。 |
| `organizations_save_position` | 写 | 新建或修改岗位（修改时只传要改的）。 |
| `organizations_save_role` | 写 | 新建或修改自定义角色（修改时只传要改的）。改权限点对已授予的成员立即生效。 |
| `organizations_set_department_member` | 写 | 设置成员在部门内的负责人身份、岗位、职务、直属上级与代理人（只传要改的）。 |
| `organizations_set_quota` | 写 | 修改组织的配额与有效期（只传要改的），需要平台级 org:quota。到期后组织按停用处理。 |
| `organizations_set_rules` | 写 | 修改组织规则（只传要改的）：工号发放、负责人自动管理、邀请有效期、能否自行退出、成员可见范围。 |
| `organizations_set_status` | 危险 | 停用、归档或恢复一个组织。停用与归档后组织内的写操作全部停止，可再改回 active。 |
| `organizations_summary` | 读 | 跨组织汇总（范围是当前管理员看得到的组织）：总数、各状态、即将到期、成员 / 部门 / 应用数、我的待办。 |
| `organizations_transfer` | 危险 | 把组织所有权转让给另一位管理员。转让后原所有者不能自行收回。 |
| `organizations_tree` | 读 | 全部可见组织的层级树。 |
| `organizations_unbind_app` | 危险 | 解除应用与组织的绑定，组织成员随之失去经组织得到的访问权限。 |
| `organizations_update` | 写 | 修改组织资料（只传要改的）。状态、层级、所有者、配额与规则各有专门工具。 |
| `organizations_update_department` | 写 | 修改部门名称、类型、说明、启停、负责人或人数上限（只传要改的）。 |
| `organizations_update_member` | 写 | 修改成员的组织角色、头衔、停用 / 恢复或主部门（只传要改的）。所有者与自己的角色、状态不能改。 |
| `organizations_withdraw_approval` | 危险 | 撤回自己发起、还没审完的审批单，撤回后要重新发起。 |

## payment（17）

支付与交易：订单、退款、支付凭证、支付渠道配置、应用交易设置与交易概览。

| 工具 | 类别 | 说明 |
|---|---|---|
| `payment_commerce` | 读 | 应用的交易设置（积分兑换率、支付后自动寄凭证、凭证语言、钱包币种），可附带时间窗内的交易概览。 |
| `payment_config` | 读 | 一份支付配置的详情（含 config_data 原文，内有商户密钥，注意保密）。需要 payment:read。 |
| `payment_configs` | 读 | 应用的支付配置列表。注意：返回里含渠道密钥等敏感配置，不要原样转述给无关的人。需要 payment:read。 |
| `payment_create_config` | 写 | 新建一份支付配置（启用后用户即可用它下单付款）。执行前先向用户确认渠道与商户信息。需要 payment:write。 |
| `payment_delete_config` | 危险 | 删除一份支付配置（不可恢复，用它的渠道立即无法下单；已有订单不受影响）。务必先向用户确认配置名称。需要 payment:write。 |
| `payment_email_receipt` | 写 | 把一笔订单的 PDF 凭证寄到指定邮箱（客服代开、对账留档）。邮件发出后无法撤回，先确认收件地址。需要 payment:write。 |
| `payment_init_epay` | 写 | 一键初始化应用的默认易支付配置（epay 渠道）。会创建或覆盖默认的易支付配置，执行前先确认。需要 payment:write。 |
| `payment_methods` | 写 | 平台支持的支付渠道目录：每个渠道的标识、名称、子支付类型、配置字段说明与能力（是否支持退款等）。新建配置前先看它。 |
| `payment_order` | 读 | 一笔订单的详情（金额、状态、渠道、履约结果、用户），可附带退款记录与可退额度。需要 payment:read。 |
| `payment_orders` | 读 | 应用的支付订单列表（含退款状态与凭证入口）。需要 payment:read。 |
| `payment_receipt_options` | 写 | 凭证能力自述：可选的凭证语言、当前环境是否具备中日韩字体等。指定 locale 前可先看。 |
| `payment_refund` | 危险 | 对一笔已支付订单发起退款（向支付渠道提交，钱会真实退回，不可撤销）。 |
| `payment_refunds` | 读 | 应用的退款单列表。单笔订单的退款记录用 payment_order(include_refunds=true)。需要 payment:read。 |
| `payment_sync_refund` | 写 | 向支付渠道查询并同步一张退款单的最新状态（用于 processing 状态迟迟不变时）。需要 payment:write。 |
| `payment_test_config` | 写 | 连通性测试：用这份配置向渠道发起一次探测（不产生真实订单），返回是否可用与诊断信息。需要 payment:write。 |
| `payment_update_commerce` | 写 | 修改应用交易设置。只传要改的字段，其余保持原值（后端是整体覆盖，这里先读后合并）。改兑换率会影响之后的积分充值订单。 |
| `payment_update_config` | 写 | 修改支付配置。只传要改的字段；改密钥或停用会立即影响用户付款，执行前先确认。需要 payment:write。 |

## points（8）

积分与经验：用户积分 / 经验概况与流水、调整积分、调整经验（可扣减）、批量调整、冲正、应用积分统计。

| 工具 | 类别 | 说明 |
|---|---|---|
| `points_add_experience` | 写 | 给单个用户增加经验（可能触发升级）。要扣减经验用 points_adjust_experience。执行前先确认。需要 points:write。 |
| `points_adjust_experience` | 危险 | 给单个用户增加或扣减经验（立即生效，写入经验流水与审计）。 |
| `points_adjust_integral` | 危险 | 给单个用户增加或扣减积分（立即生效，写入积分流水与审计）。 |
| `points_batch_adjust` | 危险 | 批量给多个用户增加或扣减同样数量的积分或经验。返回逐人结果与失败清单（余额不足等不影响其他人）。 |
| `points_reverse` | 危险 | 冲正一笔积分或经验流水：按原数量反向调整一次（原来加的扣回、扣的退回）。 |
| `points_stats` | 读 | 应用级积分与经验统计：用户与活跃概览、按分类的发放 / 消耗、积分与经验排行前列、每日趋势。需要 points:read。 |
| `points_summary` | 读 | 某用户的积分或经验概况：当前余额、累计收支（含管理员调整部分）、分类聚合与每日走势。需要 app:user:read。 |
| `points_transactions` | 读 | 某用户的积分或经验流水，可按方向、分类、关键词与时间区间（RFC 3339，左闭右开）筛选。需要 app:user:read。 |

## register（16）

注册准入（IP 与设备）：策略与按规则编辑、模拟、IP 查询与设备查询（含两边关联）、解除限制、惩罚期、地址与设备名单、拦截记录、注册台账。

| 工具 | 类别 | 说明 |
|---|---|---|
| `register_add_lists` | 写 | 批量加入地址名单或设备名单，已存在的按新值覆盖。拒绝名单立即生效，执行前先向用户确认对象；无效的设备标识只能加入拒绝名单。 |
| `register_delete_lists` | 危险 | 删除地址名单或设备名单项。删掉放行项会让对应的地址 / 设备重新受规则约束，执行前先向用户确认。 |
| `register_events` | 读 | 注册准入的拦截记录：拒绝、加验、加验后放行、观察、进入惩罚期、管理员解除，最新的在前。 |
| `register_inspect_device` | 读 | 查一台设备此刻的全部状况：标识是否有效、设备名单、设备惩罚期、设备一侧各规则用量、这台设备注册的账号、用过的地址（addresses，配合 register_inspect_ip）、最近拦截。 |
| `register_inspect_ip` | 读 | 查一个地址此刻的全部状况：此刻用它注册会怎样、地址一侧各规则用量与腾出名额时间、名单、惩罚期、属地、该地址与同网段注册过的账号、地址下出现过的设备（devices，配合 register_inspect_device 顺藤摸瓜）、最近拦截。 |
| `register_lists` | 读 | 地址名单或设备名单。判定时两边合并：任一边拒绝即拒绝，否则任一边放行即放行，否则取放宽倍数大的。 |
| `register_overview` | 读 | 注册准入概览：注册与拦截趋势、拦截原因、规则命中、每地址 / 每设备账号数分布、地址 / 网段 / 设备排行、设备最多的地址与换地址最多的设备、正在惩罚期的地址与设备、此刻的突增状态、名单数量。结果里带当前策略。 |
| `register_penalties` | 读 | 正在惩罚期的地址、网段与设备（subject 以 device: 开头的是设备），含等级与剩余秒数。 |
| `register_policy` | 读 | 读取注册准入策略。configured=false 表示还没保存过、按旧开关「注册 IP 唯一」推导；defaults 是推荐起点。 |
| `register_registrations` | 读 | 注册台账：每个新账号从哪个地址、哪台设备、用什么方式注册的。累计型规则按它数；删号后行仍保留。 |
| `register_release` | 危险 | 解除一个地址（或网段）和 / 或一台设备的注册限制。会放开对它的约束，执行前先向用户确认对象与范围。 |
| `register_remove_rule` | 写 | 删除一条配额规则（按 rule_id）。规则的计数随之失效，不影响已注册的账号。 |
| `register_simulate` | 读 | 模拟一次注册在注册准入下的判定（计数取真实值、只数不占：不写台账、不占名额、不进惩罚期），返回结论、原因、用户会看到的提示、每条规则的计数与上限，以及地址、设备、名单、属地、惩罚期、突增等事实。 |
| `register_update_list` | 写 | 修改一项名单的类型、倍数、备注与到期（整体覆盖这几项）。 |
| `register_update_policy` | 写 | 修改注册准入策略。只传要改的字段：工具先读现有策略再合并保存（嵌套对象按字段合并，rules 整体替换）。需要 app:write。收紧规则前建议先 register_simulate 或把 mode 设为 observe 观察几天。 |
| `register_upsert_rule` | 写 | 新增或修改一条配额规则（按 rule_id），其余规则不动。新增时 scope、limit 必填，window_seconds 默认 3600、action 默认 reject。 |

## releases（29）

发布中心：版本发布（灰度、定向、暂停 / 恢复 / 撤回、更新说明预览、命中模拟）、发布渠道与成员、旧版本记录。

| 工具 | 类别 | 说明 |
|---|---|---|
| `releases_audiences` | 读 | 可复用的定向人群列表，带规则与引用它的版本数。 |
| `releases_bulk` | 危险 | 批量发布、暂停、恢复或撤回，最多 50 个，逐个执行并逐个返回结果。会立刻影响用户能否收到更新，执行前先确认。 |
| `releases_channel_members` | 写 | 把用户加入或移出发布渠道。 |
| `releases_channels` | 读 | 发布渠道列表，或某个渠道的详情与成员。 |
| `releases_checklist` | 读 | 发布前检查清单：安装包与校验值、版本码 / 包名 / 签名是否与以往一致、说明、人群、放量与版本顺序。只提示，不拦发布。 |
| `releases_client_stats` | 读 | 最近检测过更新的客户端分布：总数、已登录数，按平台、版本、系统、品牌、地区、语言各取前 30。 |
| `releases_complete_upload` | 写 | 直传完成后确认：核对文件已到存储并返回安装包信息（引用、下载地址、大小、校验值、架构与所在存储）。 |
| `releases_control` | 危险 | 发布生命周期控制。发布与调高灰度会立刻推送给用户，撤回会让已推送的更新失效，执行前先确认。 |
| `releases_delete_audience` | 危险 | 删除定向人群；仍被未撤回的版本引用时不能删。 |
| `releases_delete_channel` | 危险 | 删除发布渠道（挂在上面的发布回到默认可见范围，先确认）。 |
| `releases_duplicate` | 写 | 把一个发布复制成草稿：说明、工具变更、定向、渠道与放量计划照搬，安装包不带过去。 |
| `releases_estimate_audience` | 读 | 预估一份定向与灰度能覆盖多少客户端：拿最近检测过更新的客户端逐个走真实判定，返回符合定向数、收到数与未命中原因。 |
| `releases_get` | 读 | 一个发布的详情（安装包、定向、灰度），可附带统计。 |
| `releases_history` | 读 | 发布操作历史（谁在何时做了什么，含放量计划与熔断的自动动作），整个应用或某个发布，按时间倒序游标翻页。 |
| `releases_inspect_asset` | 读 | 服务端下载外部下载地址（如 OpenList 链接）上的安装包，返回大小、SHA-256 与解析出的安装包信息。 |
| `releases_list` | 读 | 发布列表，可附带总览。 |
| `releases_prepare_upload` | 写 | 申请上传一个安装包，可指定存储。返回的 mode 决定下一步怎么传。 |
| `releases_preview_notes` | 读 | 预览更新说明渲染后的净化 HTML（客户端看到的样子）。 |
| `releases_rule_catalog` | 读 | 定向规则的目录：可用字段（类型、运算符、取值、事实来源）、运算符含义、自定义属性前缀与嵌套上限。 |
| `releases_save` | 写 | 新建或修改发布草稿（不会推送给用户，发布用 releases_control）。外部地址的安装包缺少大小或 SHA-256 时先由服务端读取补齐。 |
| `releases_save_audience` | 写 | 新建或修改定向人群。修改立即作用于引用它的下发中版本。 |
| `releases_save_channel` | 写 | 新建或修改发布渠道。 |
| `releases_save_version` | 写 | 新建或修改旧版本记录。 |
| `releases_set_rollout_plan` | 危险 | 设置分阶段放量计划与失败率熔断，整份替换。下发中的版本立即按计划走：从不低于当前比例的那一阶段接着放量。 |
| `releases_simulate` | 读 | 模拟一个客户端检查更新：会命中哪个发布、为什么没命中（渠道、可见范围、定向、灰度逐项说明）。 |
| `releases_storage_targets` | 读 | 上传安装包时可选的存储：存储配置与存储池，以及不指定时的默认去向。 |
| `releases_tool_catalog` | 读 | 应用的工具目录（id、名称、分类、最近一次同步时间），记录工具变更时 toolId 取自这里。目录由应用仓库的 CI 推送。 |
| `releases_version_control` | 危险 | 发布、撤回或删除旧版本记录。 |
| `releases_versions` | 读 | 旧版本记录：列表、详情或分布统计（新功能优先用 releases_*）。 |

## reports（2）

报表中心：总览、注册、活跃、留存、登录、渠道、设备、地域、付费、通知触达、参与度、漏斗、风险等运营报表。

| 工具 | 类别 | 说明 |
|---|---|---|
| `reports_dashboard` | 读 | 一次取多张报表拼成运营看板，单张失败不影响其它（错误写在对应项里）。 |
| `reports_get` | 读 | 取一张运营报表（按日期区间）。导出 CSV 请在控制台操作。 |

## risk（89）

风控与防火墙：风控平台（场景、发布与灰度、特征、规则、模型、名单、行为序列、决策留痕、案件复核、处置、关系图与画像、地理风控），以及 IP 封禁与防火墙（事件、设置、自定义规则、WAF 例外、规则目录、测试台）。

| 工具 | 类别 | 说明 |
|---|---|---|
| `risk_add_list` | 危险 | 批量写入风控名单，立即对线上决策生效（不需要发布）。执行前先向用户确认对象。 |
| `risk_alerts` | 读 | 行为序列（CEP）告警：哪个模式在什么对象上命中、涉及哪些事件。 |
| `risk_apply_template` | 写 | 把规则模板装到一个场景（装完即普通规则，进草稿，发布后生效）。 |
| `risk_audit` | 读 | 风控平台操作审计：谁在什么时候改了场景、规则、特征、名单，发布、回滚、处置、复核等。 |
| `risk_ban_ip` | 危险 | 在防火墙封禁一个 IP（全平台所有请求都被拦）。执行前先向用户确认，别封到自己的出口 IP。仅超级管理员。 |
| `risk_ban_ips` | 危险 | 批量封禁 IP（去重；已在封禁中的跳过；逐条返回结果）。执行前先向用户确认，别封到自己的出口 IP。仅超级管理员。 |
| `risk_batch_geo_rules` | 危险 | 批量启用、停用或删除访问规则草稿（删除不可恢复，发布后才影响线上）。仅超级管理员。 |
| `risk_cases` | 读 | 风控案件（review 处置与行为序列开出的人工复核单）。 |
| `risk_cep_patterns` | 读 | 行为序列模式（Flink CEP）：按用户 / 设备 / IP / 账号在时间窗内匹配事件序列，命中后加名单或开案件。 |
| `risk_check_lists` | 写 | 检测一组对象命中了哪些名单（不跑规则）。 |
| `risk_cleanup_firewall_logs` | 危险 | 清理指定时间之前的防火墙拦截日志（不可恢复）。仅超级管理员，执行前先向用户确认。 |
| `risk_dashboard` | 读 | 风控大盘：决策量、各处置 / 场景分布与趋势、命中最多的规则、决策耗时（均值 / P50 / P99）。 |
| `risk_decisions` | 读 | 风控决策留痕（排查起点：按用户 / 设备 / IP / 账号 / 规则 / 处置 / 时间筛），或给 decision_id 取详情。 |
| `risk_delete_cep_pattern` | 危险 | 删除一个行为序列模式（不可恢复；只想暂停用 risk_save_cep_pattern enabled=false）。 |
| `risk_delete_feature` | 危险 | 删除一个风控特征（不可恢复；还被场景或规则引用时草稿会编译失败）。 |
| `risk_delete_geo_zone` | 危险 | 删除一个区域草稿（还被访问规则引用时拒绝）。仅超级管理员。 |
| `risk_delete_model` | 危险 | 删除一个模型（不可恢复；还被场景引用时草稿会编译失败）。 |
| `risk_delete_rule` | 危险 | 删除一条风控规则（不可恢复；只想暂停用 risk_save_rule enabled=false）。发布后才从线上消失。 |
| `risk_delete_scene` | 危险 | 删除一个风控场景（不可恢复；还有生效发布的要先 risk_withdraw 下线）。 |
| `risk_dispose` | 危险 | 人工处置：把用户 / 账号 / 设备 / IP 拉黑、加白或观察，或封账号、防火墙封 IP。立即生效，执行前先向用户确认。 |
| `risk_events` | 读 | 风控行为事件流（业务上报的登录、支付、邀请等事件），流式特征与行为序列都基于它。 |
| `risk_features` | 读 | 风控特征列表（滑窗 velocity、流式 stream、关系图 graph、向量 vector、派生 derived），或单个特征 / 其流计算 SQL。 |
| `risk_firewall_catalog` | 读 | WAF 规则目录：规则组（启用状态）与规则（描述、严重性、偏执等级、是否被移除 / 生效）。仅超级管理员。 |
| `risk_firewall_delete_exclusion` | 危险 | 删除一条 WAF 例外（不可恢复；删后原本被排除的请求会重新被检查甚至拦截）。 |
| `risk_firewall_delete_rule` | 危险 | 删除一条防火墙自定义规则（不可恢复；只想暂停用 risk_firewall_toggle_rule）。 |
| `risk_firewall_exclusions` | 读 | WAF 例外列表（按路径与字段排除误报）。仅超级管理员。 |
| `risk_firewall_logs` | 读 | 防火墙事件列表（拦截、观察、记录），或给 log_id 取详情。仅超级管理员。 |
| `risk_firewall_rules` | 读 | 防火墙自定义规则列表（按求值顺序），含命中数与最近命中时间。仅超级管理员。 |
| `risk_firewall_runtime` | 读 | 防火墙在本副本的运行态：是否开启、拦截 / 观察模式、阈值、生效规则数、自定义规则与例外数、编译失败的规则、本副本检测与拦截计数。仅超级管理员。 |
| `risk_firewall_sandbox` | 读 | 防火墙测试台：在服务端进程内把一个请求过一遍自定义规则与 WAF，返回判定、异常分、命中的规则。不改任何状态、不落事件。 |
| `risk_firewall_save_exclusion` | 写 | 新建或修改一条 WAF 例外，保存即在所有副本生效（服务端先试编译整套例外）。优先指定 targets 只排除具体字段。 |
| `risk_firewall_save_rule` | 写 | 新建或修改一条防火墙自定义规则，保存即在所有副本生效。改前可先用 risk_firewall_sandbox 试请求。 |
| `risk_firewall_settings` | 读 | 防火墙设置全文（限流、IP 名单、签名、WAF 偏执等级与阈值、调优档、停用的规则组、全局移除的规则……）。仅超级管理员。 |
| `risk_firewall_stats` | 读 | 防火墙统计：拦截 / 观察 / 记录总量、独立 IP、环比，按原因、规则组、国家、IP、路径、阶段、载荷来源、自定义规则、应用排行，以及趋势。只数拦截的排行不含观察事件。仅超级管理员。 |
| `risk_firewall_toggle_exclusion` | 写 | 启用或停用一条 WAF 例外。 |
| `risk_firewall_toggle_rule` | 写 | 启用或停用一条防火墙自定义规则。 |
| `risk_firewall_update_settings` | 危险 | 修改防火墙设置并在所有副本生效（保存前服务端会试编译 WAF，失败返回 40090 与原因）。影响全站流量，执行前先向用户复述改动并确认。 |
| `risk_firewall_validate_rule` | 读 | 校验一条自定义规则表达式能否编译（返回 valid 与错误位置）。 |
| `risk_geo_anomaly` | 读 | 异地登录判定阈值（不可能旅行速度、最小移动距离、常住地范围、要提醒本人的信号）。分值在规则里（risk_rules 的 geo 维度）。 |
| `risk_geo_areas` | 读 | 属地目录：不带国家时列国家，带国家时列它的省份与城市（含代表坐标）。写行政区条件前先查准写法。 |
| `risk_geo_clusters` | 读 | 来源聚集区：位置按约 156 公里见方的格子归并，排前 50，带地址数、账号数与最常见的规则。 |
| `risk_geo_draft` | 读 | 草稿全貌：编出来的地理策略、编译问题、相对生效版本新增 / 修改 / 删除了哪些区域与规则。发布前先看。 |
| `risk_geo_heatmap` | 读 | 位置热力（按属地聚合，带代表坐标与次数，另给按国家的合计）。防火墙地理拦截是全平台的，不按应用筛。 |
| `risk_geo_locate` | 读 | 一个地址的属地与坐标、位于哪些区域，以及草稿与生效版本的访问规则各会怎么判。 |
| `risk_geo_overview` | 读 | 地理风控运行概况：生效版本、草稿改动与问题数、区域与规则数、近 24 小时防火墙命中与拦截、异地登录次数、地理规则参与的决策数、趋势与拦截最多的地方。 |
| `risk_geo_releases` | 读 | 地理策略的历史版本（带区域数、规则数），liveId 是当前生效的版本。 |
| `risk_geo_rules` | 读 | 地理访问规则草稿（优先级从高到低），带近 24 小时命中次数与是否已过期。 |
| `risk_geo_trail` | 读 | 一个账号的登录轨迹（每段移动的距离、速度、是否不可能旅行、登录后判出的异常）与当前地理画像（常住地、去过的地方）。 |
| `risk_geo_zones` | 读 | 地理区域草稿（多边形、圆形、行政区三种画法），带引用它的访问规则名。 |
| `risk_graph` | 读 | 以一个用户 / 设备 / IP / 账号为中心展开关联关系图（共用设备、共用 IP、邀请关系等，含被封标记），查团伙用。 |
| `risk_inspect_ip` | 读 | 查一个 IP 现在会不会被防火墙拦、被哪一层拦（IP 精确封禁 / 地理访问规则，geo 字段是地理规则的判定），以及它的封禁历史与 24 小时、7 天拦截次数。不改任何统计。仅超级管理员。 |
| `risk_ip_bans` | 读 | 防火墙 IP 封禁记录（多条件筛选），或 modes=true 列出封禁响应模式，或 stats=true 看概况。仅超级管理员。 |
| `risk_lists` | 读 | 风控名单（黑 / 白 / 观察 × 十种对象类型）。 |
| `risk_metadata` | 读 | 风控平台元数据：表达式变量、实体、维度、名单类型、事件类型、关系图模板、流式字段、处置动作、风险等级、Guard 策略与默认分数段。写规则 / 特征 / 场景前先看它。 |
| `risk_models` | 读 | 已上传的树模型（LightGBM / XGBoost）：输入顺序、输出变换、大小与更新人。模型文件上传是 multipart，只能在控制台操作。 |
| `risk_predict_model` | 写 | 用一组输入试算模型分数（不落库）。 |
| `risk_preview_geo` | 写 | 回测一个区域或一条访问规则草稿：最近 N 天的风控决策里会覆盖多少决策、账号、地址与登录（不保存）。 |
| `risk_profile` | 读 | 用户风险画像：近 N 天决策汇总与逐日趋势、用过的设备与 IP、最近的特征 / 模型分、所在名单、设备指纹与相似设备。 |
| `risk_promote` | 危险 | 把场景的候选版本（灰度 / 影子）转为正式版本，全量生效。 |
| `risk_publish` | 危险 | 把场景草稿编译后发布成新版本并下发到决策服务（立即影响线上）。先 risk_validate_scene、risk_simulate，并向用户确认。 |
| `risk_publish_geo` | 危险 | 把地理草稿整份发布（防火墙立刻按新的访问规则判定全部请求）。先 risk_geo_draft 核对改动并向用户确认。仅超级管理员。 |
| `risk_rebuild_lists` | 危险 | 从数据库全量重建名单的 Redis 索引（索引丢失或怀疑不一致时用，重建期间名单判定可能短暂不准）。 |
| `risk_releases` | 读 | 场景的发布历史与当前流量状态，或给 release_id 取单个版本详情。 |
| `risk_remove_lists` | 危险 | 移除风控名单条目，立即生效。移除黑名单即解除拦截。 |
| `risk_review_case` | 危险 | 复核一个风控案件并结案：reject 可按所选对象拉黑 / 封禁，approve 可把对象加白。执行前先向用户确认。 |
| `risk_rollback` | 危险 | 把场景的正式版本切回任一历史版本（立即生效，同时放弃候选版本）。 |
| `risk_rollback_geo` | 危险 | 让一个历史版本重新生效（草稿不动）。执行前向用户确认。仅超级管理员。 |
| `risk_rules` | 读 | 风控规则列表（按优先级），或给 rule_id 取一条。 |
| `risk_save_cep_pattern` | 写 | 新建或修改行为序列模式（只传要改的字段，其余沿用当前定义）。保存即被 Flink 作业拉取，不需要发布。 |
| `risk_save_feature` | 写 | 新建或修改风控特征（只传要改的字段，其余沿用当前定义；保存前服务端会编译校验）。场景引用后经发布生效。 |
| `risk_save_geo_anomaly` | 写 | 保存异地登录判定阈值草稿（发布后生效）。仅超级管理员。 |
| `risk_save_geo_rule` | 写 | 新建或覆盖一条访问规则草稿（发布前不影响线上）。保存前可用 risk_preview_geo 回测。仅超级管理员。 |
| `risk_save_geo_zone` | 写 | 新建或覆盖一个区域草稿（发布前不影响线上）。保存前可用 risk_preview_geo 回测覆盖面。仅超级管理员。 |
| `risk_save_rule` | 写 | 新建或修改风控规则。只改草稿，所属场景 risk_publish 后才影响线上；建议先以 observe 模式发布观察。 |
| `risk_save_scene` | 写 | 新建或修改风控场景（只传要改的字段，其余沿用当前配置；场景不存在则新建）。只改草稿，risk_publish 后才影响线上。 |
| `risk_scenes` | 读 | 风控场景列表（含发布状态与规则数），或单个场景的配置 / 草稿发布包。 |
| `risk_set_traffic` | 危险 | 调整候选版本的流量：改灰度比例、切影子，或放弃候选。 |
| `risk_simulate` | 写 | 模拟一次风控决策：返回处置、分数、命中规则、特征值与执行轨迹，不落库、不执行处置。改规则后、发布前先用它验证。 |
| `risk_status` | 读 | 风控平台各组件的运行状态（决策服务、存储、流计算、关系图、向量库等）与各场景生效版本。 |
| `risk_sync_features` | 写 | 按已发布版本重新同步流式特征的流计算作业（缺的建、多的删），作业状态不一致时用。 |
| `risk_templates` | 读 | 规则模板目录（成套的常用规则，可一键装到某个场景）。 |
| `risk_unban_ip` | 写 | 解除一条防火墙 IP 封禁。仅超级管理员。 |
| `risk_unban_ips` | 危险 | 批量解除防火墙 IP 封禁：给 ban_ids 解封选中的；否则按条件解封全部匹配的生效中封禁（先计数并向用户复述条数确认，服务端会核对条数）。单次最多 5000 条。仅超级管理员。 |
| `risk_update_ip_ban` | 写 | 修改生效中的 IP 封禁（响应模式、时长、原因、tarpit 延迟）。仅超级管理员。 |
| `risk_update_model` | 写 | 修改模型的名称、说明、输入映射与输出变换（不换模型文件；换文件到控制台上传）。 |
| `risk_validate_expression` | 写 | 校验一条风控表达式能否编译（不保存）。 |
| `risk_validate_scene` | 写 | 编译检查场景草稿（场景 + 规则 + 特征 + 模型），返回是否可发布与问题列表。发布前必跑。 |
| `risk_withdraw` | 危险 | 下线场景：不再评估，接入方按无发布处理（Guard 默认放行）。需要恢复时重新发布或回滚。 |
| `risk_withdraw_geo` | 危险 | 撤下地理策略：防火墙不再按地理规则拦截，决策里没有区域、异地阈值回到默认。执行前向用户确认。仅超级管理员。 |

## signin（9）

签到：签到统计与明细、签到奖励策略（查看 / 修改 / 试算 / 重置 / 模板）、自动签到开放策略。

| 工具 | 类别 | 说明 |
|---|---|---|
| `signin_auto_sign` | 读 | 自动签到的开放策略与使用情况：开放对象、开启了自动签到的用户数、今日自动签到次数、近期趋势。 |
| `signin_records` | 读 | 签到明细：每次签到的用户、时间、连签天数、来源、获得的积分与经验、命中的规则。 |
| `signin_reset_reward_policy` | 危险 | 把签到奖励策略重置为平台默认（自定义的规则与里程碑全部丢弃，不可恢复）。执行前先用 signin_reward_policy 备份并向用户确认。 |
| `signin_reward_policy` | 读 | 应用当前的签到奖励策略（基础积分 / 经验、连签递增、上限、规则表达式与里程碑；isDefault 表示未自定义）。 |
| `signin_reward_templates` | 读 | 平台内置的签到奖励策略模板（balanced 默认基线 / growth 拉新 / retention 长周期留存），可作为 signin_update_reward_policy 的起点。 |
| `signin_stats` | 读 | 应用签到统计：今日 / 区间签到人数与次数、按天趋势、连签分布、来源分布、发放的积分与经验。 |
| `signin_test_reward` | 写 | 试算签到奖励：给定连签天数等条件，算出能拿多少积分 / 经验、命中哪些规则；可逐日推演。不写入任何数据。 |
| `signin_update_auto_sign` | 写 | 修改自动签到开放策略。只传要改的字段，其余保持原值。收紧范围不会改动任何人的个人设置，资格恢复后照常生效。 |
| `signin_update_reward_policy` | 写 | 修改签到奖励策略，之后的签到立即按新策略发奖。执行前先用 signin_test_reward 试算，并向用户确认改动。 |

## storage（33）

存储中心：提供商目录、存储配置与检测、存储池、桶 CORS、迁移、CDN 与防盗链、上传与图片规则、文件与回收站、用量、运行事件、Cloudflare R2 接入。

| 工具 | 类别 | 说明 |
|---|---|---|
| `storage_cdn` | 读 | 一个存储的 CDN 域名、缓存、Referer 与 IP 名单、地址签名设置。 |
| `storage_cleanup_trash` | 危险 | 清理回收站：永久删除移入超过指定天数的文件，不可恢复，执行前先确认。 |
| `storage_clear_redirect` | 危险 | 撤销迁移后设下的读取转向。文件已迁走时，用旧地址的内容会读不到，执行前先确认。 |
| `storage_cloudflare_create_bucket` | 写 | 在 Cloudflare 账户里新建一个 R2 桶。 |
| `storage_cloudflare_inspect` | 写 | 用 Cloudflare API 令牌查看账户、桶与域名，或一个桶的公开访问与 CORS 现状。 |
| `storage_cloudflare_setup` | 危险 | 一键接入 R2：准备凭据、设置公开访问与 CORS、保存存储配置并做深度检测，返回逐步结果。r2dev 与 custom 会让桶里的文件可公开访问，执行前先确认。 |
| `storage_collect_usage` | 写 | 立即采集一次用量快照。 |
| `storage_configs` | 读 | 存储配置列表或详情，平台级或某个应用的。密钥不会返回，secrets_set 列出已填写的密钥字段。 |
| `storage_control_migration` | 写 | 暂停、继续（失败后重试）或取消迁移任务。取消不会撤回已迁走的文件。 |
| `storage_cors` | 读 | 存储桶当前的 CORS 规则（浏览器直传需要）。 |
| `storage_create_migration` | 危险 | 把一个存储里的全部文件迁到另一个存储，后台执行。delete_source 会删除源文件，执行前先确认。 |
| `storage_delete_cdn` | 危险 | 删除一个存储的 CDN 与防盗链设置，名单与签名一并失效，执行前先确认。 |
| `storage_delete_config` | 危险 | 删除存储配置。存在它上面的文件不会被删除，但会无法读取；仍有文件时先用 storage_create_migration 迁走，执行前先确认。 |
| `storage_delete_pool` | 危险 | 删除存储池，成员存储与文件保留。按池名指定写入目标的地方会找不到目标，执行前先确认。 |
| `storage_delete_rule` | 危险 | 删除上传规则或图片处理规则，对应的限制随即失效，执行前先确认。 |
| `storage_events` | 读 | 存储运行事件：切换、写满、预警、恢复、迁移。 |
| `storage_manage_objects` | 危险 | 批量把文件移入回收站、恢复或永久删除。永久删除会删掉存储里的文件，不可恢复，执行前先确认。 |
| `storage_migrations` | 读 | 迁移任务列表，或某个任务的进度。 |
| `storage_object_link` | 写 | 给一个文件签发限时访问地址。拿到地址的人在有效期内都能访问。 |
| `storage_objects` | 读 | 已上传的文件：按存储、应用、路径、类型检索，看单个文件的详情，或看回收站。 |
| `storage_overview` | 读 | 存储总览。平台级：全部平台级配置（用量、健康、能力、所在池）、存储池、最近的迁移与默认写入目标；应用级：自有配置、可用的平台存储、写入目标与文件汇总。 |
| `storage_pools` | 读 | 存储池列表，或某个池的详情（成员、用量、健康）。 |
| `storage_providers` | 读 | 可用的存储提供商：对象存储（S3、R2、MinIO、OSS、COS、Kodo、Azure……）、网盘（移动云盘、123 云盘、阿里云盘、OneDrive……）、OpenList / AList、WebDAV。 |
| `storage_reset_health` | 写 | 清除一个存储的失败退避，让它立刻重新参与写入。 |
| `storage_rules` | 读 | 上传规则（大小、类型、路径、配额）或图片处理规则列表。 |
| `storage_save_cdn` | 写 | 修改 CDN 与防盗链设置，没给的字段保持原值，保存后立即生效。IP 白名单写错会挡住正常下载。 |
| `storage_save_config` | 写 | 新建或修改存储配置。修改连接参数会立刻影响这个存储上的读写；保存后用 storage_test_config 检测。 |
| `storage_save_pool` | 写 | 新建或修改存储池。改动立刻影响之后的写入，已写入的文件不受影响。 |
| `storage_save_rule` | 写 | 新建或修改上传规则，或新建图片处理规则。上传规则保存后立刻拦截不符合的上传。 |
| `storage_set_cors` | 写 | 写入允许浏览器直传的 CORS 规则。 |
| `storage_simulate_pool` | 写 | 模拟一次写入：成员的尝试顺序，以及每个成员会不会被用到、为什么。不产生实际写入。 |
| `storage_test_config` | 写 | 检测存储配置是否可用。深度检测会写入一个探测文件并读回比对，下载方式为直链跳转时还会从真实链接下载一次，最后删除探测文件。 |
| `storage_usage` | 读 | 存储用量：总数、近 30 天每日上传、按存储与应用分布、文件类型；或某个存储最近若干天的用量历史。 |

## store（20）

积分商城：开关、权益目录、商品增删改与上下架排序、兑换记录与人工发放 / 取消、统计、赠好友的赠送记录、审核队列、撤销追回与赠送风控（docs/points-store-gift.md）。

| 工具 | 类别 | 说明 |
|---|---|---|
| `store_approve_gift` | 写 | 审核通过一笔 reviewing 的赠送：在一个事务里把权益发给接收人并通知双方。发放前复核对方状态与是否已拥有，不满足时报错，应改为驳回。 |
| `store_cancel` | 危险 | 取消一笔待人工发放（pending）的兑换：退回积分、本周期库存加回、站内信通知用户。不可撤销；已到账的兑换不能取消。先向用户确认。 |
| `store_catalog` | 读 | 积分商城的表单目录：权益类型与取值形态、限兑 / 补货周期、兑换对象、已有分类、应用时区与各项上限。新建商品前先看它。 |
| `store_create_item` | 写 | 新建积分商城商品。权益引用（套餐、功能标识）在保存时校验。status=active 时用户立即可兑，执行前确认价格与权益。 |
| `store_delete_item` | 危险 | 删除商品（不可恢复；兑换记录保留快照，商品关联置空）。只想暂停兑换请用 store_set_item_status 下架。先向用户确认。 |
| `store_fulfill` | 写 | 把一笔待人工发放（pending）的兑换标记为已发放，并站内信通知用户。处理后不能再改回或取消，先确认已经实际发出。 |
| `store_gift` | 读 | 一笔赠送的详情：双方、权益与发放结果、命中的风控判据与当时的事实（注册天数、共用设备与地址、当日次数）、审核与追回记录。 |
| `store_gift_policy` | 读 | 赠送风控策略（policy）、判据目录（catalog：每条判据的含义、阈值范围、可选处置）与推荐默认值（defaults）。改之前先看它。 |
| `store_gifts` | 读 | 赠送记录与各状态笔数（summary）。每条带双方、发了什么、风控结论（riskAction / riskHits / riskFacts）与审核撤销记录。 |
| `store_items` | 读 | 商品列表（含下架的），带兑换笔数 / 人数、累计消耗积分、待发放数、此刻库存与名额使用情况。 |
| `store_redemptions` | 读 | 兑换记录（快照：当时的标题、积分、权益与发放结果），可按用户、商品、状态与下单时间（RFC 3339，左闭右开）筛选。 |
| `store_reject_gift` | 危险 | 驳回一笔 reviewing 的赠送：积分原路退回赠送人、库存加回、通知赠送人。不可撤销，先向用户确认。 |
| `store_reorder_items` | 写 | 按给定顺序重排商品（排序值写成 10、20、30……，只改排序不碰库存）。 |
| `store_revoke_gift` | 危险 | 撤销一笔 delivered 的赠送并从接收人处追回：会员扣掉还没走完的时长、功能解锁与装扮收回；通知双方。不可撤销，先向用户确认。 |
| `store_save_gift_policy` | 写 | 保存赠送风控策略，立即对新的赠送生效。放宽判据（关掉、改为审核、调高上限）前先向用户确认。 |
| `store_set_enabled` | 写 | 开启 / 关闭积分商城。关闭后用户端入口隐藏、无法兑换（已有兑换记录不受影响），可随时再打开。 |
| `store_set_item_status` | 写 | 上架 / 下架一件商品（可随时切回，不影响已有兑换记录）。 |
| `store_settings` | 读 | 积分商城开关（enabled；configured=false 表示从未保存过，按关闭处理）。 |
| `store_stats` | 读 | 积分商城概览与按天趋势：兑换笔数、人数、消耗积分、待发放、上架商品数、今日与取消笔数、热门商品。 |
| `store_update_item` | 写 | 修改商品。只传要改的字段（后端是整体覆盖，这里先取现有商品再合并）。已兑出的记录是快照，不受影响；改价立即对新兑换生效。 |

## tickets（27）

工单与反馈：检索、详情、建单、回复与内部备注、状态流转、指派、关注、批量处理、统计，以及分类 / 处理组 / SLA / 快捷回复配置。

| 工具 | 类别 | 说明 |
|---|---|---|
| `tickets_assign` | 写 | 指派工单给管理员或处理组。 |
| `tickets_bulk` | 危险 | 批量处理工单（指派、改状态、关闭、改优先级、打标签、删除）。影响多张工单，先向用户确认。 |
| `tickets_config` | 读 | 工单配置：元数据（状态 / 优先级枚举）、分类、处理组、SLA 策略、快捷回复。 |
| `tickets_create` | 写 | 以管理员身份新建内部工单，或代用户登记一条意见反馈。工单只对管理员开放，不能以用户为提单人。 |
| `tickets_delete` | 危险 | 删除工单（不可恢复）。 |
| `tickets_delete_config` | 危险 | 删除工单分类、处理组、SLA 策略或快捷回复。 |
| `tickets_delete_message` | 危险 | 撤回工单里的一条回复或内部备注（软删除，原文留档）。执行前先向用户复述要撤回的内容。 |
| `tickets_delete_proposal_comment` | 危险 | 删除新功能提议下的一条评论（用户的或官方的），赞、举报与配图随之删除，时间线留一条记录。删除前先向用户复述并确认。 |
| `tickets_get` | 读 | 一张工单的详情、往来回复、内部备注（有权限时）与事件流。 |
| `tickets_list` | 读 | 工单列表（可见范围由服务端按权限裁剪，结果里的 scope 说明可见范围）。 |
| `tickets_proposal_comment` | 写 | 以官方身份在新功能提议下发评论：所有能看到这条提议的用户都看得到，用户端以应用名署名、标为「官方」、置顶。 |
| `tickets_proposal_comments` | 读 | 一条新功能提议下的评论：作者（authorType user / admin，用户评论带 userId 与此刻的昵称）、身份（role：author 提议人 / official 官方）、 |
| `tickets_proposals` | 读 | 新功能提议：公开分类下的反馈，同应用的用户投票 7 天，期满想要多于不想要进「待做」，否则不再公开。 |
| `tickets_queue` | 读 | 工单排队：策略（开关、通道、提前量、自动派单、上限）与队列现状（在排数、各通道数量、等得最久、近 24 小时出队与平均等待、 |
| `tickets_queue_action` | 写 | 排队操作：领取下一张（交给当前密钥代表的管理员）、立即派单、置顶 / 取消置顶。 |
| `tickets_reply` | 写 | 回复工单或添加内部备注。对提单人可见的回复发出前，先让用户确认内容。 |
| `tickets_reward` | 危险 | 给被采纳的意见反馈发放积分奖励，或撤回已发的奖励（扣回积分）。会改用户资产，执行前先向用户复述反馈、对象与积分数。 |
| `tickets_save_category` | 写 | 新建或修改工单分类。 |
| `tickets_save_group` | 写 | 新建或修改工单处理组，可同时设置成员。 |
| `tickets_save_queue_policy` | 写 | 修改应用的排队策略（整体覆盖，先用 tickets_queue policy_only=true 读出现值再改）。开启时已在待受理、无人认领的单会被补进队列， |
| `tickets_save_quick_reply` | 写 | 新建或修改快捷回复。 |
| `tickets_save_sla_policy` | 写 | 新建或修改 SLA 策略。 |
| `tickets_set_proposal_phase` | 写 | 修改新功能提议阶段，返回更新后的提议详情。公开范围和投票期限随阶段变化。 |
| `tickets_set_status` | 写 | 修改普通工单或反馈状态。新功能提议请使用 tickets_set_proposal_phase。 |
| `tickets_stats` | 读 | 工单统计：各状态数量、SLA、满意度；可附带趋势与受理人排行、我的待办数。 |
| `tickets_update` | 写 | 修改工单标题、分类、优先级、标签或锁定状态（只传要改的）。 |
| `tickets_watch` | 写 | 关注 / 取消关注工单，或整体设置关注人。 |

## users（53）

应用用户：检索与详情、资料与启停、删除、密码与头像、会话、封禁、OAuth2 授权、登录绑定、安全要素、账号注销、登录设备数、用户云存储。

| 工具 | 类别 | 说明 |
|---|---|---|
| `users_ban` | 危险 | 封禁一个用户。范围 all 会立刻踢下线并吊销第三方授权。可用 users_unban 解除，执行前先向用户确认。 |
| `users_ban_batch` | 危险 | 批量封禁一批用户（同一原因与范围）。影响面大，执行前先向用户确认名单。 |
| `users_bans` | 读 | 用户的封禁记录（或只看当前生效的封禁）。 |
| `users_cloud_item_link` | 写 | 为用户的一条云存储文件签发临时访问链接。链接可直接读到用户私有数据，不要外传。 |
| `users_cloud_items` | 读 | 用户的云存储条目列表；给 item_id 取单条内容（可指定修订），或 revisions=true 列出修订历史。 |
| `users_cloud_storage` | 读 | 单个用户的云存储概况：配额、用量、冻结、各命名空间用量与限额。 |
| `users_cloud_users` | 读 | 使用云存储的用户列表（用量、条目数、配额、冻结状态）。 |
| `users_create_deletion` | 危险 | 管理员代用户发起账号注销（不过验证与前置条件）。立即注销直接删除账号且不可恢复，务必先向用户确认。 |
| `users_decide_deletion` | 危险 | 审核或撤销一条账号注销申请。批准立即注销型申请会直接删除账号，执行前先向用户确认。 |
| `users_delete` | 危险 | 彻底删除用户及其关联数据（会话、授权、云存储等，订单与审计留存）。不可恢复，务必先向用户确认账号。 |
| `users_delete_cloud_item` | 危险 | 删除用户的一条云存储条目：默认移入回收站（可用 users_restore_cloud_item 恢复），permanent=true 永久删除。 |
| `users_delete_device_limit_override` | 写 | 删除用户的设备数例外，恢复按会员档位 / 默认策略限制（不会自动下线已登录设备）。 |
| `users_deletion_requests` | 读 | 账号注销申请列表，或给 request_id 取一条详情。 |
| `users_deletion_settings` | 读 | 账号注销的开关与配置（方式、冷静期、审核、验证方式、前置条件、重新注册限制等）。 |
| `users_deletion_stats` | 读 | 账号注销统计：进行中、即将到期、墓碑数、挽留率，以及最近 N 天按状态 / 方式 / 来源 / 原因的分布与趋势。 |
| `users_deletion_tombstones` | 读 | 未到期的重新注册限制（注销墓碑）：注销后 N 天内同一账号名、邮箱、手机号不能再注册。 |
| `users_device_limit_events` | 读 | 登录设备数的处置记录（自动下线、拒绝、选择页、管理员下线等）。 |
| `users_device_limit_overrides` | 读 | 登录设备数的单人例外名单。 |
| `users_device_limit_overview` | 读 | 登录设备数控制概览（处置统计与趋势），可附带当前策略。 |
| `users_device_limit_user` | 读 | 用户的设备数视图：生效上限、在线设备（devices[].key）、台账、例外与最近处置。 |
| `users_devices` | 读 | 应用内的用户设备列表（按关键字、用户或设备 ID 查）。 |
| `users_enforce_device_limit` | 危险 | 按当前策略收回该用户超出上限的设备（调低上限后立即生效用）。被收回的设备需要重新登录。 |
| `users_execute_deletion` | 危险 | 立即执行一条冷静期中或执行失败的注销申请：吊销会话、清空云存储、删除账号。不可恢复，务必先向用户确认。 |
| `users_get` | 读 | 一个用户的完整资料，可按需附带封禁、会话、钱包、授权、注销、设备数、云存储、广告策略等。 |
| `users_login_baseline` | 读 | 用户的登录绑定基线（首次登录记下的设备 / IP，登录策略开了设备或 IP 校验时据此比对）。 |
| `users_oauth2_grants` | 读 | 用户授予第三方客户端（本应用 OAuth2 服务端）的授权记录。 |
| `users_purge_cloud_storage` | 危险 | 清空用户的全部云存储（条目、修订与对象文件）。不可恢复，务必先向用户确认。 |
| `users_release_tombstone` | 危险 | 解除一条重新注册限制（删除墓碑后该账号名 / 邮箱 / 手机号可立即重新注册）。不可恢复。 |
| `users_remove_avatar` | 危险 | 移除用户头像（删除上传的头像文件，回到默认头像）。不可恢复。 |
| `users_remove_devices` | 危险 | 下线用户的指定设备（这些设备的令牌全部失效，下次请求报 40131）。 |
| `users_reschedule_deletion` | 写 | 调整冷静期中注销申请的到期执行时刻。 |
| `users_reset_device_ledger` | 危险 | 清空用户的设备台账（新设备频率从零算）。不会下线在线设备，不可恢复。 |
| `users_reset_login_baseline` | 危险 | 重置用户的登录绑定基线：下次登录重新记录设备 / IP（用户换机后登录不上时用）。 |
| `users_reset_password` | 危险 | 把用户密码直接重置为指定值。原密码不可找回，执行前先向用户确认。 |
| `users_reset_security` | 危险 | 一次重置用户的多项安全要素（用户丢失全部设备时用）。先校验再改动：没有密码的账号解除全部第三方登录需 force=true。默认给用户发站内信。 |
| `users_restore_cloud_item` | 写 | 把回收站里的一条云存储条目恢复为正常状态。 |
| `users_revoke_oauth2_grants` | 危险 | 撤销用户对第三方客户端的 OAuth2 授权（对应令牌失效，第三方需重新授权）。 |
| `users_revoke_security_factor` | 危险 | 解除用户的一项安全要素（例如用户丢失手机时关闭两步验证、删除某个 Passkey）。默认给用户发站内信；不可恢复，用户需自行重新绑定。 |
| `users_revoke_sessions` | 危险 | 撤销用户会话：指定 token_hashes 撤销其中几个，或 all_sessions=true 全部踢下线。被撤销的设备需要重新登录。 |
| `users_rollback_cloud_item` | 写 | 把一条云存储条目回滚到指定修订（生成一条新修订，原有修订保留，可再回滚）。 |
| `users_save_cloud_storage` | 写 | 设置用户云存储的配额覆盖、冻结与备注。整体覆盖：未给 quota_bytes 即回到应用默认配额。 |
| `users_save_deletion_settings` | 写 | 修改账号注销配置。只传要改的字段，其余沿用现有配置（工具会先读再合并保存）。 |
| `users_search` | 读 | 检索应用用户（支持账号、昵称、邮箱、手机号、注册 IP、设备码、自定义 ID、启用状态、注册时间等过滤）。 |
| `users_security` | 读 | 用户的全部安全要素：密码、两步验证、恢复码（数量与提示位）、Passkey 列表、第三方登录绑定与认证模块运行态。 |
| `users_sessions` | 读 | 用户的在线会话（含设备、IP 与归属地）。items[].tokenHash 用于 users_revoke_sessions。 |
| `users_set_device_limit_override` | 写 | 为单个用户设置设备数例外（豁免或另配上限，优先于会员档位）。整体覆盖该用户原有例外。 |
| `users_set_status` | 写 | 启用或禁用一个用户（旧式禁用开关，可随时改回）。需要更细的封禁范围与证据时用 users_ban。 |
| `users_set_status_batch` | 危险 | 批量启用或禁用用户。影响面大，执行前先向用户确认名单与原因。 |
| `users_simulate_device_limit` | 读 | 模拟一次登录在设备数策略下的判定结果（不落库、不影响用户）。改策略前先用它预览。 |
| `users_unban` | 写 | 解除（撤销）一条封禁。被吊销的会话不会恢复，用户需重新登录。 |
| `users_update_device_limit_policy` | 写 | 修改登录设备数策略。只传要改的字段（工具先读现有策略再合并保存）。需要 app:write；调低上限不会自动下线已登录设备，需要时对用户调用 users_enforce_device_limit。 |
| `users_update_profile` | 写 | 修改用户资料（昵称、邮箱、手机号、头像链接、生日、简介）。只传要改的字段；可再次修改回去。 |
| `users_user_deletion` | 读 | 某个用户的注销状况：进行中的申请与历史申请。 |

## vip（21）

会员：套餐、会员档位、功能标识目录、发放与预览、收回、权益判定、会员流水、试用领取、折算策略与折算记录。

| 工具 | 类别 | 说明 |
|---|---|---|
| `vip_claim_trial` | 写 | 代用户领取试用会员（按应用上架中的试用套餐，占用他的试用资格）。需要应用已配置上架的试用套餐。 |
| `vip_conversion_policy` | 读 | 应用的会员折算策略（policy）、两种处理方式的可选项与说明（ownedModes / upgradeModes）以及默认值（defaults）。 |
| `vip_conversions` | 读 | 折算记录：已拥有发放折成积分、开通永久时存量折算、取消永久时还回的每一笔。 |
| `vip_delete_feature` | 危险 | 删除功能标识（不可恢复）。引用它的套餐会随之失去这一项权益，返回的 affectedPlans 是受影响的套餐数。执行前先向用户确认；只想停用请用 vip_save_feature 设 is_active=false。 |
| `vip_delete_plan` | 危险 | 删除会员套餐（不可恢复）。已开通的会员仍在原档位、权益不变。只想停售请用 vip_set_plan_active 下架。执行前先向用户确认套餐名称与 ID。 |
| `vip_delete_tier` | 危险 | 删除会员档位（不可恢复）。档位下还有套餐或在期会员时必须给 move_to，否则报 40996；迁移后这些会员按目标档位的功能算。执行前向用户确认档位、迁往目标与影响人数。 |
| `vip_entitlement` | 读 | 用户当前的会员权益判定：是不是会员、是否永久、到期时间、拥有的功能（含功能解锁）。与用户端 /vip/status 同一个判定入口。 |
| `vip_features` | 读 | 会员功能标识目录：每个标识的 tag、名称、说明、启用状态与排序。套餐、功能解锁、抽奖与激励广告引用的功能都要先在这里登记。 |
| `vip_grant` | 写 | 给用户发放会员（不收费）。两种方式二选一：plan_id 按套餐发放；或 days / lifetime 自定义发放，可附带功能标识。 |
| `vip_grant_preview` | 写 | 发放会员前的预览（不落账、不改任何数据）：这一笔对他是否已拥有、会不会被折成积分、折多少；发永久会员时他原有存量会怎样。 |
| `vip_plans` | 读 | 会员套餐列表（含下架的）：名称、类型（paid / trial）、是否永久、时长、价格、赠送积分、功能标识、上架状态。给 plan_id 返回单个套餐。 |
| `vip_reset_trial` | 危险 | 恢复用户的试用资格（删除他的试用领取记录，之后可以再领一次）。已开通的试用时长不受影响。执行前先向用户确认。 |
| `vip_revoke` | 危险 | 收回会员：扣减限时会员天数，或取消永久会员。只收权益不退钱（付过款的请走订单退款）。 |
| `vip_save_conversion_policy` | 写 | 修改会员折算策略。只传要改的字段，其余沿用当前值（后端是整体覆盖，这里先读后合并）。 |
| `vip_save_feature` | 写 | 新建或修改一个会员功能标识（按 tag 定位）。只传要改的字段。 |
| `vip_save_plan` | 写 | 新建或修改会员套餐。plan_id 为 0 时新建（需 name、price，非永久还需 duration_days）；修改时只传要改的字段。 |
| `vip_save_tier` | 写 | 新建或修改会员档位。改 features 即对档位下全部在期会员立即生效（卖这个档位的套餐一起变），修改前先向用户说明影响人数（vip_tiers 的 members）。perks 只是展示用的补充权益标签。 |
| `vip_set_plan_active` | 写 | 上架或下架一个套餐。下架后用户端不再展示、不能购买，已开通的会员不受影响；可随时重新上架。 |
| `vip_tiers` | 读 | 会员档位：权益的唯一来源。每个档位的功能、卖它的套餐、在期会员数（含永久）、是否永久会员默认档位。 |
| `vip_transactions` | 读 | 会员流水：购买、管理员发放、扣减、取消永久、试用、折算等每一笔开通记录。 |
| `vip_trial_claims` | 读 | 试用领取记录与汇总（领取人数等）。 |

## wallet（5）

钱包：用户余额与流水、应用级资金流水与统计、管理员调整余额、把流水凭证寄到邮箱。

| 工具 | 类别 | 说明 |
|---|---|---|
| `wallet_adjust` | 危险 | 管理员调整用户钱包余额（类型 admin_adjust，立即生效，余额不足时扣减被拒绝）。 |
| `wallet_email_receipt` | 写 | 把一笔钱包流水的 PDF 凭证寄到指定邮箱（客服代开、对账留档）。邮件发出后无法撤回，先确认收件地址。 |
| `wallet_get` | 读 | 某用户的钱包：余额、冻结金额、累计充值与累计消费，可附带该用户的流水分页。需要 app:user:read。 |
| `wallet_stats` | 读 | 应用资金面板：时间窗内的入账 / 出账汇总、按类型分布、余额总量。 |
| `wallet_transactions` | 读 | 按应用查钱包流水（全部用户的资金往来），可按用户、类型、方向、关键词、时间窗筛选。时间也接受 YYYY-MM-DD 或 Unix 秒。 |
