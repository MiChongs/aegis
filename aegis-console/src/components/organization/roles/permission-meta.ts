import type { OrgMetadata, OrgPermissionItem } from "@/lib/api/organization";

// 权限目录上的小计算，角色页与成员抽屉共用。

export const allPermissions = (meta?: OrgMetadata): OrgPermissionItem[] =>
  meta?.permissionCatalog.flatMap((g) => g.permissions) ?? [];

/** 把 "*" 展开成目录里的全部权限点 */
export function expandPermissions(meta: OrgMetadata | undefined, codes: string[]): string[] {
  return codes.includes("*") ? allPermissions(meta).map((p) => p.code) : codes;
}

/** 限定部门授予时不会生效的那些权限 */
export function unscopable(meta: OrgMetadata | undefined, codes: string[]): OrgPermissionItem[] {
  const held = new Set(codes);
  return allPermissions(meta).filter((p) => !p.scopable && held.has(p.code));
}
