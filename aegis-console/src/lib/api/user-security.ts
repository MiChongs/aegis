import { apiRequest } from "@/lib/api/client";

/**
 * 应用用户的安全要素：管理员解除或重置两步验证、恢复码、Passkey、第三方登录。
 *
 * 每次操作默认给用户发站内信（`notify: false` 不发），`revokeSessions` 为真时同时下线该用户的全部会话。
 * 账号没有密码时解除全部第三方登录会让用户登不进来，后端回 40094 且不改动任何一项，带 `force` 才放行。
 * 契约见 docs/security-factors.md。
 */

export type SecurityFactorKey = "totp" | "recovery_codes" | "passkeys" | "oauth_bindings";

export type SecurityFactorOptions = {
  /** 写进给用户的站内信，最多 200 字 */
  reason?: string;
  revokeSessions?: boolean;
  notify?: boolean;
  /** 解除没有密码的账号的最后一个登录方式 */
  force?: boolean;
};

export type SecurityFactorResult = {
  totpDisabled: boolean;
  recoveryCodesRevoked: number;
  passkeysRemoved: number;
  oauthUnbound: string[];
  sessionsRevoked: boolean;
  notified: boolean;
};

/** 后端「解除后该账号将无法登录」的保护码。 */
export const SECURITY_LAST_LOGIN_METHOD = 40094;

const base = (appKey: string, userId: number | string) => `/api/admin/apps/${encodeURIComponent(appKey)}/users/${userId}/security`;

function post(token: string, path: string, body: unknown) {
  return apiRequest<SecurityFactorResult>(path, { method: "POST", token, body: JSON.stringify(body) });
}

export function disableUserTOTP(token: string, appKey: string, userId: number | string, options: SecurityFactorOptions) {
  return post(token, `${base(appKey, userId)}/totp/disable`, options);
}

export function revokeUserRecoveryCodes(token: string, appKey: string, userId: number | string, options: SecurityFactorOptions) {
  return post(token, `${base(appKey, userId)}/recovery-codes/revoke`, options);
}

/** `passkeyId` 是 Passkey 记录的 id（PasskeyItem.id），不是凭据 ID */
export function revokeUserPasskey(token: string, appKey: string, userId: number | string, passkeyId: number, options: SecurityFactorOptions) {
  return post(token, `${base(appKey, userId)}/passkeys/${passkeyId}/revoke`, options);
}

export function revokeUserOAuthBinding(token: string, appKey: string, userId: number | string, provider: string, options: SecurityFactorOptions) {
  return post(token, `${base(appKey, userId)}/oauth-bindings/${encodeURIComponent(provider)}/revoke`, options);
}

export function resetUserSecurity(token: string, appKey: string, userId: number | string, factors: SecurityFactorKey[], options: SecurityFactorOptions) {
  return post(token, `${base(appKey, userId)}/reset`, { ...options, factors });
}
