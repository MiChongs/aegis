# 账号初始化与多标识登录

第三方（QQ、微信……）、短信、卡密这类快速登录在首次登录时直接建号：账号名由系统生成
（`qq_<openid>`、手机号、卡面），也没有密码。账号初始化在登录之后引导用户补设一次用户名和密码。
设好之后，用户可以用用户名、邮箱、手机号或用户 ID 加密码登录。

## 数据

- `user_account_setup`（迁移 000139）：每个快速登录建的号一行，自己注册的账号没有行。
  - `account_pending`：用户名还是系统生成的。用户自助设过一次，或管理员改过名，即为 false。
  - `prompted_at`：首次弹窗已展示。之后只出横幅。
  - `snoozed_until`：用户关掉横幅后，在此之前不再提醒。
  - `completed_at`：用户名已设且有密码。读状态时按 `users.password_hash` 对齐，所以改密、找回密码、
    管理员重置都不需要回头同步这张表。
- 存量回填只在建表那一次做：按 `user_profiles.extra.register_method` 认出 oauth / sms / cardkey 建的号；
  账号名仍是系统生成的（`<provider>_…`、等于档案手机号、卡密）才算用户名待设。
- 建号时登记：`createOAuthUser` / `createPhoneUser` / `createCardKeyUser` 调 `trackAccountSetup`。
  不管策略开没开都登记，策略只决定提不提醒。

## 应用策略

`apps.settings.accountSetup`，控制台应用详情「认证与安全 → 账号初始化」（`?tab=account-setup`）。没配置过时用默认策略。

| 字段 | 默认 | 说明 |
|---|---|---|
| `enabled` | true | 关闭后不再提醒 |
| `sources` | `oauth`、`sms` | 哪些建号方式要引导，可加 `cardkey` |
| `requireAccount` | true | 要求设置用户名 |
| `requirePassword` | true | 要求设置密码 |
| `firstPrompt` | `dialog` | `dialog`：第一次弹窗，之后横幅；`banner`：一律横幅 |
| `snoozeHours` | 72 | 关掉横幅后多久再出现；0 表示横幅不能关闭 |

开启时至少选一种建号方式，且至少要求用户名或密码之一（40968）。

## 网关接口（需要登录）

| 接口 | 说明 |
|---|---|
| `GET /me/account-setup` | 状态：`required`、`accountRequired`、`passwordRequired`、`prompt`（none / dialog / banner）、`dismissible`、`suggestions`、`rules` |
| `POST /me/account-setup` | `{account?, password?}`，两项可以分开提交 |
| `POST /me/account-setup/check` | `{account}` → `{available, message}` |
| `POST /me/account-setup/prompted` | 首次弹窗已展示 |
| `POST /me/account-setup/dismiss` | 关掉横幅；`snoozeHours = 0` 时无效 |

客户端流程：登录后（以及回到前台时）读状态。`prompt = dialog` 时弹窗并立即上报 `prompted`，
不管用户填没填；`prompt = banner` 时在首页显示横幅，关闭时上报 `dismiss`。

规则：

- 用户名 4–24 个字符，以字母或汉字开头，只含字母、汉字、数字、`_`、`.`、`-`，不能以点结尾或含连续的点，
  不能用保留名。所以用户名永远不是纯数字（不会和用户 ID、手机号混淆），也不含 `@`（不会和邮箱混淆）。
  占用按忽略大小写判断，注销后仍在保留期内的名字也算占用。
- 用户名只能自助设一次（40964）。传与当前相同的名字表示沿用，名字须符合规则。
- 密码只在还没有密码时能设（40967），已有密码走 `/auth/password/change`。
- 两项一起提交时先全部校验再落库：密码不合规时用户名也不改。
- 改名后同步已签发会话里的账号名（Redis，保留剩余有效期）、清资料缓存、更新管理端搜索索引。
  令牌里的 `account` 声明要到下次刷新才变。

错误码：40963 用户名已被使用，40964 用户名已设置，40967 已设置过密码，40005 用户名不合规。

## 修改用户名

用户名已经设过的账号（自己注册的、初始化过的）可以在账号安全里自助修改（`account_rename_service.go`）。

- `GET /me/account/rename`：`account`、`canRename`、`hasPassword`、`lastRenamedAt`、`nextAvailableAt`
  （冷却期内才有）、`cooldownDays`（180）、`reserveDays`（30）、`rules`。
- `POST /me/account/rename` `{account, currentPassword}`：核对当前密码（不对时返回 40106，同修改密码），新名字按上面的
  用户名规则校验，不能与当前相同。成功返回新的账号名与状态。
- **半年一次**：距上次自助改名不满 180 天返回 42925（HTTP 429），提示里写下次可改的日期。初始化时第一次设用户名
  不算次数；管理员改名不受限制，也不重置用户自己的冷却期。
- **旧用户名保留一个月**：每次改名（自助或管理员）在 `user_account_renames`（迁移 000202）记一行，
  `reserved_until` 为改名时刻加 30 天。保留期内，别人注册（密码、短信、第三方、卡密建号）、改名、可用性检查
  都当作占用（40963「该用户名暂不可用」，注册返回 40901），本人可以改回。查询出错时放行，与注销保留期一致。
- 没有密码的账号（快速登录建的、没设过密码）返回 42249，先设置密码再改名。
- 改名后同样同步会话里的账号名、清资料缓存、更新搜索索引，并记一条登录审计 `account_rename`（`from`、`to`）。

## 名称敏感词

每个应用可以设一张敏感词表（`apps.settings.nameFilter`，`internal/domain/app/namefilter.go`），用户自己取的用户名
与昵称里含有其中任何一个词就拒绝，返回 42269（HTTP 422），提示「用户名 / 昵称包含不允许使用的词语，请换一个」，
不说出命中的是哪个词。

- **匹配**：名称与敏感词都经 `FoldName`：NFKC 规范化（全角、兼容字符变成普通字符）→ Unicode 大小写折叠 →
  只留字母与数字，再看名称是否包含敏感词。所以「Ｖｏｙａｇｅ」「v o y a g e」「Voy_age」都命中「Voyage」。
- **执行点**（都经 `AppService.CheckName`）：密码注册的账号与昵称、短信建号的昵称、账号初始化设用户名、
  用户名实时检查（`/me/account-setup/check` 返回不可用与提示）、推荐的用户名（命中的不推荐）、自助修改用户名、
  改资料的昵称（与当前昵称相同时不检查，客户端整份写回资料时不会因旧昵称被拒）。
- 第三方建号与第三方登录补空昵称时，第三方资料里的昵称命中敏感词就不采用（留空），不拦登录。
- 卡密建号的账号名与昵称由卡面派生，不检查。管理员改名、管理端改资料不受限制。
- 只管之后的取名与改名，已有的名字不变。读不到应用设置时放行，与注销保留期一致。
- 词表最多 500 个词，每个最多 32 个字符；保存时去掉首尾空白，按折叠后的形式去重，不含字母或数字的词
  （无法匹配）返回 42250。

## 多标识登录

`POST /auth/login`（password）的 `account` 可以是以下任意一种，按顺序认：

1. 账号名（始终可用，老账号可能就叫一个邮箱或一串数字）；
2. 用户 ID：16 位对外 ID（`identifiers` 含 `id`）；
3. 号码：5–12 位、不以 0 开头的纯数字，只在本应用里找（`identifiers` 含 `number` 或 `id`，见 [user-number.md](user-number.md)）；
4. 邮箱：含 `@`，忽略大小写（`identifiers` 含 `email`）；
5. 手机号（`identifiers` 含 `phone`）。

像号码的纯数字可能同时是老系统导入的纯数字账号名、别人的号码、11 位手机号：这时账号名命中也不提前返回，
三类候选合在一起由密码决定。换下来的旧号冻结期内不能再用来登录。

邮箱或手机号挂在多个账号上时最多取 5 个，密码对得上的那个就是要登录的人。都对不上时统一返回 40101，
不透露账号是否存在。`identifiers` 在接入策略里配置并随 `/config` 下发，客户端据此提示「用户名 / 邮箱 / ID」。
迁移 000139 给存量策略加上了 `id`，管理员可以在接入策略里关掉。

## 管理端

| 接口 | 权限 | 说明 |
|---|---|---|
| `GET / PUT /api/admin/apps/:appkey/account-setup` | app:read / app:write | 策略与统计 |
| `GET / PUT /api/admin/apps/:appkey/account-setup/name-filter` | app:account_setup:read / app:account_setup:write | 名称敏感词。`PUT` 体为 `{"filter": {"words": ["Voyage"]}}`，返回 `filter`、`maxWords`、`maxWordLength` |
| `PUT /api/admin/apps/:appkey/users/:userId/account` | app:user:write | 改用户名。沿用注册账号规则（3–64 字节、不含空白），不限次数，改完算用户名已设置；旧用户名保留一个月 |
| `GET /api/admin/apps/:appkey/users/:userId/account-setup` | app:user:read | 某个用户的初始化情况 |
| `POST /api/admin/apps/:appkey/users/:userId/account-setup/reset` | app:user:write | `{resetAccount}` 要求重新设置：提醒从首次弹窗重新开始，`resetAccount` 时用户名也重新算作待设置 |

测试：`TestAccountSetupIntegration`（真实 Postgres + miniredis + 假 graph.qq.com，含名称敏感词）；
名称敏感词的匹配与清洗 `TestNameFilterMatch`、`TestNormalizeNameFilter`、`TestNameFilterSettingsRoundTrip`；修改用户名
`TestBuildAccountRenameStatus`、`TestAccountRenameIntegration`。
