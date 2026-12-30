/** 每个动作在两个作用域里各自的权限代码。没有应用级代码的动作属于平台配置，在应用里恒为不可用。 */
export const RISK_PERMISSIONS = {
  "control.read": { platform: "system:risk:control:read", app: "app:risk:read" },
  "control.write": { platform: "system:risk:control:write", app: "app:risk:switch" },
  "overview.read": { platform: "system:risk:event:read", app: "app:risk:read" },
  "event.read": { platform: "system:risk:event:read", app: "app:user:risk:read" },
  "case.read": { platform: "system:risk:case:read", app: "app:user:risk:read" },
  "case.review": { platform: "system:risk:case:review", app: "app:user:risk:review" },
  "dispose": { platform: "system:risk:dispose", app: "app:user:risk:dispose" },
  "list.read": { platform: "system:risk:list:read", app: "app:risk:list:read" },
  "list.write": { platform: "system:risk:list:write", app: "app:risk:list:write" },
  "account.read": { platform: "system:risk_ops:read", app: "app:user:risk:read" },
  "account.release": { platform: "system:risk_ops:release", app: "app:user:risk:release" },
  "account.purge": { platform: "system:risk_ops:purge", app: "app:user:risk:purge" },
  "appeal.read": { platform: "system:platform_ban:read", app: "app:user:appeal:read" },
  "ban.read": { platform: "system:platform_ban:read", app: null },
  "scene.read": { platform: "system:risk:scene:read", app: null },
  "scene.write": { platform: "system:risk:scene:write", app: null },
  "scene.publish": { platform: "system:risk:scene:publish", app: null },
  "feature.read": { platform: "system:risk:feature:read", app: null },
  "feature.write": { platform: "system:risk:feature:write", app: null },
  "model.read": { platform: "system:risk:model:read", app: null },
  "model.write": { platform: "system:risk:model:write", app: null },
  "pattern.read": { platform: "system:risk:pattern:read", app: null },
  "pattern.write": { platform: "system:risk:pattern:write", app: null },
  "geo.read": { platform: "system:risk:geo:read", app: null },
  "geo.write": { platform: "system:risk:geo:write", app: null },
  "geo.publish": { platform: "system:risk:geo:publish", app: null },
  "status.read": { platform: "system:risk:status:read", app: null },
  "maintain": { platform: "system:risk:maintain", app: null }
} as const satisfies Record<string, { platform: string; app: string | null }>;

export type RiskAction = keyof typeof RISK_PERMISSIONS;
export type RiskScopeKind = "platform" | "app";

/** 进入某个作用域的风控页所需的权限（任意一项） */
export function riskReadCodes(kind: RiskScopeKind): string[] {
  const codes = (Object.keys(RISK_PERMISSIONS) as RiskAction[])
    .filter((action) => action.endsWith(".read"))
    .map((action) => RISK_PERMISSIONS[action][kind])
    .filter((code): code is NonNullable<typeof code> => code !== null);
  return [...new Set<string>(codes)];
}
