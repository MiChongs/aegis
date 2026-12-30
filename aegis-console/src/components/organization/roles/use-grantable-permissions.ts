import { useOrg } from "@/lib/org-context";
import { useOrgMeta } from "../section-kit";
import { allPermissions } from "./permission-meta";

/** 能放进角色里的权限：只有自己在全组织范围内持有的 */
export function useGrantablePermissions(): string[] {
  const { canWide } = useOrg();
  const { meta } = useOrgMeta();
  return allPermissions(meta).map((p) => p.code).filter(canWide);
}
