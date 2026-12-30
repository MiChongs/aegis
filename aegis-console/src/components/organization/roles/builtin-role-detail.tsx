"use client";

import { Copy } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { OrgBuiltinRole } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { MemberRoster } from "../member-roster";
import { PermissionTree } from "../org-kit";
import { Panel, useOrgMeta } from "../section-kit";

export function BuiltinRoleDetail({ role, count, onCopy }: { role: OrgBuiltinRole; count: number; onCopy?: () => void }) {
  const { can } = useOrg();
  const { meta } = useOrgMeta();
  return (
    <Panel>
      <header className="flex flex-wrap items-center gap-2 px-5 pt-4 pb-3">
        <h2 className="text-base font-semibold">{role.name}</h2>
        <Badge variant="secondary" size="sm">内置</Badge>
        {onCopy ? <Button size="sm" variant="outline" className="ml-auto" onClick={onCopy}><Copy />复制为新角色</Button> : null}
      </header>
      <Tabs defaultValue="permissions" className="px-5 pb-5">
        <TabsList>
          <TabsTrigger value="permissions" className="px-4">权限</TabsTrigger>
          {can("org:member:read") ? <TabsTrigger value="members" className="px-4 tabular-nums">成员 {count}</TabsTrigger> : null}
        </TabsList>
        <TabsContent value="permissions" className="pt-2">
          <PermissionTree readOnly value={meta?.rolePermissions[role.key] ?? []} />
        </TabsContent>
        <TabsContent value="members" className="pt-2">
          <MemberRoster filter={{ orgRole: role.key }} empty="暂无成员" />
        </TabsContent>
      </Tabs>
    </Panel>
  );
}
