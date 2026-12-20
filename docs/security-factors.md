# 安全要素：查看、解除与重置

安全要素是账号上能证明「是本人」的每一样东西：两步验证（TOTP）、恢复码、Passkey、第三方登录绑定。
用户可以在客户端自助取消或重新设置；用户丢失设备、无法通过验证时，由管理员在控制台或经 MCP 解除。

实现：`internal/service/security_factors.go`（与 `security_service.go` 共用底层操作），
领域类型 `internal/domain/security/factors.go`，管理端处理器 `internal/transport/http/admin_security_factor_handlers.go`。

## 要素一览

| 键 | 是什么 | 用户自助 | 管理端 |
|---|---|---|---|
| `totp` | 身份验证器动态码 | 开启、关闭、重新绑定 | 关闭（恢复码一并作废） |
| `recovery_codes` | 一次性恢复码 | 重新生成（作废旧的一组） | 作废全部 |
| `passkeys` | 通行密钥 | 注册、删除 | 删除一个或全部 |
| `oauth_bindings` | 第三方登录 | 绑定、解绑 | 解绑一个或全部 |

密码不在这里：管理员重置密码走 `POST /api/admin/apps/:appkey/users/:userId/reset-password`。
登录设备与在线会话见 [device-limit.md](device-limit.md)，OAuth2 授权见 [oauth2-provider.md](oauth2-provider.md)。

## 用户自助（应用网关）

### 身份再验证

账号**开启了两步验证**时，改动任何安全要素都要带当前的动态码或恢复码之一：

```json
{ "code": "123456" }
```
```json
{ "recoveryCode": "abcd-efgh" }
```

缺了回 `40059`，动态码错误回 `40109`，恢复码无效回 `40108`；用掉的恢复码随即作废。
没开启两步验证时登录会话即为凭据，请求体可以省略。这条规则与关闭两步验证、重新生成恢复码的既有要求一致。

| 方法 | 路径 | 再验证 | 说明 |
|---|---|---|---|
| `GET` | `/me/security` | — | 全部安全要素概览（密码、两步验证、恢复码数量、Passkey 列表、第三方绑定） |
| `POST` | `/me/2fa/totp/disable` | 必带 | 关闭两步验证，恢复码一并作废 |
| `POST` | `/me/2fa/totp/reset` | 必带 | 重新绑定，见下节 |
| `POST` | `/me/2fa/recovery-codes/regenerate` | 必带 | 作废旧的一组，签发新的一组（明文只在这次响应里出现） |
| `DELETE` | `/me/passkeys/{credentialId}` | 开了两步验证时带 | 删除一个 Passkey |
| `DELETE` | `/auth/oauth/bindings/{provider}` | 开了两步验证时带 | 解绑第三方登录；没有密码的账号解绑最后一个会被拒（`40094`） |

`DELETE` 的凭据放在 JSON 请求体里，不放查询串（查询串会进访问日志）。

### 重新绑定两步验证

换手机时用：旧验证器还在手上，想换成新的。

1. `POST /me/2fa/totp/reset`，带旧验证器上的 `code`（或一枚恢复码）。返回与 `/me/2fa/totp/enroll` 相同的绑定信息，
   多一个 `replace: true`。
2. 用户在新验证器里扫码，`POST /me/2fa/totp/enable { enrollmentId, code }`，`code` 取新验证器上的码。
3. 成功后旧密钥失效，恢复码重新签发（响应里的 `recoveryCodes.codes`），用户收到站内信「双因子认证已重新绑定」。

第 2 步完成之前旧密钥照常可用，放弃重新绑定不影响登录。已开启时直接调 `/me/2fa/totp/enroll` 回 `40920`；
普通绑定的 `enrollmentId` 在两步验证已开启后提交也回 `40920`，只有经过再验证发起的重新绑定能替换密钥。

旧验证器已经丢失时，用户用恢复码完成第 1 步；恢复码也没有了，只能由管理员关闭两步验证后重新开启。

## 管理端

| 方法 | 路径 | 权限点 | 审计等级 |
|---|---|---|---|
| `GET` | `/api/admin/apps/:appkey/users/:userId/security` | `app:user:info:read` | 查看 |
| `POST` | `…/security/totp/disable` | `app:user:security` | 高 |
| `POST` | `…/security/recovery-codes/revoke` | `app:user:security` | 高 |
| `POST` | `…/security/passkeys/:passkeyId/revoke` | `app:user:security` | 高 |
| `POST` | `…/security/oauth-bindings/:provider/revoke` | `app:user:security` | 高 |
| `POST` | `…/security/reset` | `app:user:security` | 严重 |

`app:user:security`（解除与重置安全要素）是危险操作，内置角色里持有旧权限点 `app:user:write` 的照常覆盖。
`:passkeyId` 是 Passkey 记录的 `id`（概览里 `passkeys.items[].id`），不是凭据 ID。

### 请求体

单项解除的请求体可以省略，字段都有默认值：

```json
{
  "reason": "用户丢失手机，经人工核验身份后解除",
  "revokeSessions": true,
  "notify": true,
  "force": false
}
```

| 字段 | 说明 |
|---|---|
| `reason` | 写进给用户的站内信，最多 200 字 |
| `revokeSessions` | 为真时同时下线该用户的全部会话并断开实时连接 |
| `notify` | 是否给用户发站内信，缺省为发 |
| `force` | 仅解绑第三方登录时有效：允许解除没有密码的账号的最后一个登录方式 |

`reset` 另带 `factors`（至少一项，取值 `totp` / `recovery_codes` / `passkeys` / `oauth_bindings`），
清除对应要素的全部内容；`totp` 自带作废恢复码。

### 返回

```json
{
  "totpDisabled": true,
  "recoveryCodesRevoked": 8,
  "passkeysRemoved": 2,
  "oauthUnbound": ["微信"],
  "sessionsRevoked": true,
  "notified": true
}
```

`recoveryCodesRevoked` 是作废前仍可用的个数。

### 规则

- **先校验再改动。** 账号没有密码时解除全部第三方登录会让用户登不进来：`reset` 含 `oauth_bindings` 且没带 `force`，
  在改动任何一项之前回 `40094`。单个解绑沿用 `AppOAuthService.Unbind` 的同一保护。
- 单独关闭未开启的两步验证回 `40051`；`reset` 里遇到没有内容的要素直接跳过，不报错。
- Passkey 不存在回 `40421`，第三方绑定不存在回 `40491`，用户不属于该应用回 `40401`。
- 实际清除了内容且 `notify` 不为假时，用户收到一条站内信「账号安全设置已被管理员调整」，正文列出调整项与原因，
  并提示「如果这不是你申请的，请尽快修改密码并联系客服」；点开跳转到账号安全页。
- 删除 Passkey、解绑第三方登录照常上报风控事件（`passkey.remove` 带 `byAdmin`、`oauth.unbind`）。

## 控制台

用户详情 › 安全页签：

- 安全评分卡片右上角「重置安全要素」：勾选两步验证、恢复码、全部 Passkey、全部第三方登录，打开时默认勾上已有的两步验证与 Passkey。
- 登录凭据卡片：二次验证一栏「关闭两步验证」，恢复码一栏「作废恢复码」。
- Passkey 表格每行末尾的删除按钮，详情侧栏底部「删除此 Passkey」。
- 第三方绑定面板的解绑走 `…/security/oauth-bindings/:provider/revoke`。

以上共用一个确认弹窗（`components/users/detail/user-security-factor-dialog.tsx`）：原因、同时下线全部会话、通知用户；
账号没有密码且选了第三方登录，或单个解绑被拒（`40094`）时，多出「强制解除」勾选，勾上才能提交。

## MCP

| 工具 | 类别 | 说明 |
|---|---|---|
| `users_security` | 读 | 用户的全部安全要素 |
| `users_revoke_security_factor` | 危险 | 解除一项：`factor` 取 `totp` / `recovery_codes` / `passkey`（带 `passkey_id`）/ `oauth_binding`（带 `provider`） |
| `users_reset_security` | 危险 | 一次重置多项（`factors` 多选） |
