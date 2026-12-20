"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  disableUserTOTP,
  resetUserSecurity,
  revokeUserOAuthBinding,
  revokeUserPasskey,
  revokeUserRecoveryCodes,
  type SecurityFactorKey,
  type SecurityFactorOptions
} from "@/lib/api/user-security";
import { useAdminToken } from "@/lib/admin-hooks";

/**
 * 安全要素的解除与重置。
 *
 * 用户详情的安全字段、第三方绑定列表都随之变化；勾选了下线会话时会话列表也变，一并失效。
 */

export type SecurityFactorAction =
  | { kind: "totp" }
  | { kind: "recovery_codes" }
  | { kind: "passkey"; passkeyId: number }
  | { kind: "oauth_binding"; provider: string }
  | { kind: "reset"; factors: SecurityFactorKey[] };

type Key = string | null | undefined;
type Id = number | string | null | undefined;

export function useUserSecurityFactorMutation(appKey?: Key, userId?: Id) {
  const token = useAdminToken();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ action, options }: { action: SecurityFactorAction; options: SecurityFactorOptions }) => {
      const args = [token as string, appKey as string, userId as number] as const;
      switch (action.kind) {
        case "totp":
          return disableUserTOTP(...args, options);
        case "recovery_codes":
          return revokeUserRecoveryCodes(...args, options);
        case "passkey":
          return revokeUserPasskey(...args, action.passkeyId, options);
        case "oauth_binding":
          return revokeUserOAuthBinding(...args, action.provider, options);
        case "reset":
          return resetUserSecurity(...args, action.factors, options);
      }
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["admin-app-user"] }),
        queryClient.invalidateQueries({ queryKey: ["app-oauth-bindings"] }),
        queryClient.invalidateQueries({ queryKey: ["admin-user-sessions"] })
      ]);
    }
  });
}
