"use client";

import type { ReactNode } from "react";
import { useParams } from "next/navigation";

import { OrgShell } from "@/components/organization/org-shell";

/** 组织详情外壳：当前组织只由路径里的 orgId 决定 */
export default function OrganizationLayout({ children }: { children: ReactNode }) {
  const { orgId } = useParams<{ orgId: string }>();
  // 换组织时整棵子树重挂，上一个组织的草稿与选中项不会带过来
  return <OrgShell key={orgId} orgId={orgId}>{children}</OrgShell>;
}
