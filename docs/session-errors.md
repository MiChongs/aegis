# 应用端会话流程与错误码

终端用户的登录、刷新令牌、访问令牌校验与退出登录，以及这些环节对外答复的错误码与文案。
代码入口：`internal/service/session_errors.go`（码、文案、`AccessTokenFailure`）、`internal/middleware/auth.go`（鉴权中间件）、
`internal/service/auth_service.go`（`Refresh` / `ValidateAccessToken`）、`internal/service/auth_protocol_catalog.go`（`/config` 错误目录）。

## 文案规则

- `message` 写给终端用户：说发生了什么、用户该怎么做。不出现令牌、会话、Token、nonce、签名、载荷、appKey、deviceId、OAuth2 这类技术名词，
  不出现字段名、路径、服务商名称与内部错误原文。
- 接入方需要的细节放三处：错误码本身、`/config` 错误目录的 `name` 与 `hint`、服务端访问日志（`c.Error`）。
- 同一个码只有一种含义，码不改号、不复用。已发布客户端按码做判断（刷新令牌、回登录页、原样提示），改号等于改协议。
- `/config` 错误目录里的 `message` 与接口实际答复一致；接入网关（签名、加密、防重放）拒绝请求时，文案直接取目录（`service.PublicGatewayError`）。

### 响应层的改写与正式文案

`pkg/response` 对 429 与 5xx 默认按状态码改写成通用提示（「请求过于频繁，请稍后再试」「服务暂时不可用」「服务维护中，请稍后再试」），
防止服务商报错、数据库报错之类的原文漏给用户。写给用户的 429 / 5xx 文案用 `apperrors.NewPublic` 构造，
经 `response.AppError` 写出时原样保留，例如登录锁定的剩余时长、「登录服务暂时不可用，请稍后再试」。

传输层 `writeError` 遇到非业务错误（没有 `AppError` 包装的 Go error）时，终端用户接口只答「服务暂时不可用」，
原文记进访问日志；只有 `/api/admin` 下的管理端接口仍把错误摘要直接给到控制台。

## 会话错误码

| 码 | HTTP | 名称 | 对外文案 | 客户端 |
|---|---|---|---|---|
| 40100 | 401 | UNAUTHENTICATED | 请先登录 / 登录状态已失效，请重新登录 | 有刷新令牌就换一次再重发，没有就回登录页 |
| 40101 | 401 | CREDENTIALS_INVALID | 账号或密码错误 | 原样提示 |
| 40102 | 401 | SESSION_INVALID | 登录状态已失效，请重新登录 | 清本地令牌，回登录页 |
| 40103 | 401 | SESSION_ACCOUNT_UNAVAILABLE | 账号已不可用，请重新登录 | 同上 |
| 40104 | 401 | SESSION_REVOKED | 登录状态已失效，请重新登录 | 同上 |
| 40105 | 401 | SESSION_EXPIRED | 登录状态已过期，请重新登录 | 同上 |
| 40106 | 401 | CURRENT_PASSWORD_INCORRECT | 当前密码不正确 | 原样提示 |
| 40130 | 401 | DEVICE_LIMIT_SIGNED_OUT | 账号已在其他设备登录，当前设备已退出登录 | 不刷新，清登录态，提示后回登录页 |
| 40131 | 401 | DEVICE_REMOVED | 当前设备已在设备管理中被移除，请重新登录 | 同上 |
| 40372 | 403 | TOKEN_APP_MISMATCH | 登录状态已失效，请重新登录 | 令牌属于另一个应用，回登录页 |
| 42923 | 429 | LOGIN_ACCOUNT_LOCKED | 登录失败次数过多，该账号已被临时锁定，请 N 分钟后重试 | 原样展示 |
| 42924 | 429 | LOGIN_NETWORK_LOCKED | 当前网络环境登录异常已被临时限制，请 N 分钟后重试 | 原样展示 |
| 50320 | 503 | SESSION_SERVICE_UNAVAILABLE | 登录服务暂时不可用，请稍后再试 | 保留令牌，退避后重试，不回登录页 |

40102–40105 只会出现在刷新接口上：鉴权中间件把访问令牌的各种失效统一答复为 40100（客户端据此换令牌），
只有 40130 / 40131 原样透出（刷新令牌也一并失效了），非 401 的业务错误（应用被冻结等）原样透出，
会话存储连不上之类的基础设施故障答复 50320。翻译规则集中在 `service.AccessTokenFailure`，实时连接（`/api/ws`）同用这一份。

扫码登录、两步验证、通行密钥、找回密码依赖的安全存储不可用时同样用 50320，文案按场景说明（「安全验证服务暂时不可用」「找回密码服务暂时不可用」）。

## 刷新令牌

- 访问令牌默认 24 小时（`JWT_TTL`），刷新令牌默认 30 天（`JWT_REFRESH_TTL`），每次刷新重新计起。
  刷新令牌必须长于访问令牌：配置成不长于时，`config.NormalizeSessionLifetimes` 把 `JWT_REFRESH_TTL` 理解为「访问令牌过期后还能续期的时长」，取两者之和。
- 刷新令牌单次轮换：换发后旧的一份标记为已用，并吊销同一条登录链上的访问令牌。
- **重放宽限**（`JWT_REFRESH_REUSE_GRACE`，默认 60 秒，0 关闭）：刷新请求已送达、服务端已换发，响应却丢在路上（弱网、超时放弃、进程被杀），
  客户端下次仍带着旧令牌来。宽限期内同一设备的重放按「上一次的响应没送到」处理，在同一条登录链上再换发一份，不吊销；
  宽限期从第一次换发算起，期内的重放不顺延它。判定在 `refreshReuseWithinGrace`。
- 超出宽限期的重放、换了设备的刷新（设备码不连续，见 `devicedomain.Continues`）按盗用处理：吊销整条登录链，答复 40104。

## 客户端（Kotlin SDK）

- `AegisException.isSessionEnded`：`AUTH` 类且恢复动作为 `reauth`（40102–40105、40130、40131、40372）。
  旧服务端的错误目录里没有 40102–40105，SDK 按同样的结论归类。
- 自动刷新时刷新令牌换不出新令牌：SDK 清掉本地令牌并回调一次 `Builder.onSessionExpired`；
  被挤下线、被移除走 `Builder.onSignedOut`。网络失败与 50320 不清令牌。
- `auth.logout()` 无论服务端成败都清本地令牌。
- SDK 自己构造的异常同样用正式文案：「请先登录」「网络连接失败，请检查网络后重试」「服务暂时不可用，请稍后重试」，
  底层原因留在 `cause`、`networkReason`、`httpStatus` 里。

## 测试

- `internal/service/session_errors_test.go`：`AccessTokenFailure` 的翻译、会话文案与错误目录不含技术名词、目录里每个码只登记一次、`PublicGatewayError`、重放宽限判定。
- `internal/service/auth_refresh_grace_integration_test.go`（需要 `AEGIS_TEST_PG_DSN`）：宽限期内重放换发成功且登录链不吊销、换设备与超出宽限期吊销整条链、40102 / 40105 的码与文案。
- `pkg/response/app_error_test.go`：正式文案在 429 / 503 上保留，未标正式文案的照旧改写。
- `internal/config/session_lifetime_test.go`：默认有效期与「刷新令牌长于访问令牌」的归一。
- `sdk/kotlin/src/test/.../AegisSessionEndTest.kt`：刷新失败清令牌并回调、50320 与网关错误页不清、退出登录总清本地、40102–40105 的归类。
