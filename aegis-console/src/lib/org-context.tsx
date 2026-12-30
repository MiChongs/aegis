"use client";

import { createContext, useContext, useMemo, type ReactNode } from "react";

import type { OrgAccess, Organization } from "@/lib/api/organization";

// 组织详情页的上下文：由 org-shell 在取到详情后提供，各分区组件只从这里取组织与权限。

type OrgContextValue = {
  org: Organization;
  orgId: string;
  access: OrgAccess;
  /** 在任意范围内持有该权限（决定入口显不显示） */
  can: (permission: string) => boolean;
  /** 对整个组织持有该权限 */
  canWide: (permission: string) => boolean;
  /** 对某个部门持有该权限：全组织的，或该部门落在某个范围内 */
  canInDept: (permission: string, deptId: string) => boolean;
  /** 平台级授权带来的权限（配额、跨组织操作） */
  canPlatform: (permission: string) => boolean;
  /** 归档、停用、到期时写操作会被服务端拒绝；平台侧在停用与到期时仍可写 */
  writable: boolean;
};

const OrgContext = createContext<OrgContextValue | null>(null);

export function OrgProvider({ org, access, children }: { org: Organization; access: OrgAccess; children: ReactNode }) {
  const value = useMemo<OrgContextValue>(() => {
    const any = new Set(access.permissions);
    const wide = new Set(access.wide);
    const platform = new Set(access.platformPermissions);
    const scopes = access.scopes.map((s) => ({ perms: new Set(s.permissions), depts: new Set(s.deptIds) }));
    return {
      org,
      orgId: org.id,
      access,
      can: (p) => any.has(p),
      canWide: (p) => wide.has(p),
      canInDept: (p, d) => wide.has(p) || scopes.some((s) => s.perms.has(p) && s.depts.has(d)),
      canPlatform: (p) => access.isSuperAdmin || platform.has(p),
      writable:
        org.effectiveStatus === "active" ||
        (org.effectiveStatus !== "archived" && (access.isSuperAdmin || access.isPlatformAdmin)),
    };
  }, [org, access]);
  return <OrgContext.Provider value={value}>{children}</OrgContext.Provider>;
}

export function useOrg() {
  const value = useContext(OrgContext);
  if (!value) throw new Error("useOrg 只能在组织详情页内使用");
  return value;
}
