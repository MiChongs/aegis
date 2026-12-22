import type { Organization } from "@/lib/api/organization";
import { useOrgMetadataQuery, useOrgSummaryQuery } from "@/lib/org-hooks";

/**
 * 列表里对某个组织能不能做某个动作。列表不带每个组织的完整权限，
 * 由平台级授权与「我在该组织的内置角色」两部分推出；进入详情后以 useOrg() 为准。
 */
export function useOrgListAccess() {
  const { data: summary } = useOrgSummaryQuery();
  const { data: meta } = useOrgMetadataQuery();
  const platform = new Set(summary?.platformPermissions);
  const canPlatform = (permission: string) => platform.has(permission);
  return {
    summary,
    canPlatform,
    canOn: (org: Organization, permission: string) => {
      if (canPlatform(permission)) return true;
      // 归档后组织内的角色不能再写，只有平台侧能恢复
      if (org.effectiveStatus === "archived" || !org.viewerRole) return false;
      const own = meta?.rolePermissions[org.viewerRole] ?? [];
      return own.includes("*") || own.includes(permission);
    },
  };
}
