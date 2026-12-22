"use client";

import { useState } from "react";
import { Loader2, Plus, ShieldCheck, X } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useGrantOrgRoleMutation, useOrgRolesQuery, useRevokeOrgRoleMutation } from "@/lib/org-hooks";
import { ConfirmDialog, DeptPicker, EmptyState, gatedToast, toastError } from "../org-kit";
import { ScopeEffect } from "../roles/scope-effect";
import { Field, Panel, useMemberGate } from "../section-kit";

export function MemberRolesTab({ member }: { member: OrgMember }) {
  const { orgId, can, canWide, writable } = useOrg();
  const gate = useMemberGate();
  const roles = useOrgRolesQuery(orgId, { enabled: can("org:role:read") });
  const grant = useGrantOrgRoleMutation(orgId);
  const revoke = useRevokeOrgRoleMutation(orgId);
  const [roleId, setRoleId] = useState("");
  const [scope, setScope] = useState<string[]>([]);
  const [revoking, setRevoking] = useState<OrgMember["roles"][number] | null>(null);
  const editable = writable && canWide("org:role:grant") && member.status === "active" && !gate.isSelf(member);
  const picked = roles.data?.roles.find((r) => r.id === roleId);

  const doGrant = async () => {
    if (!roleId) return;
    try {
      gatedToast(await grant.mutateAsync({ roleId, adminIds: [member.adminId], scopeDeptId: scope[0] }), "已授予");
      setRoleId("");
      setScope([]);
    } catch (error) {
      toastError(error);
    }
  };
  const doRevoke = async () => {
    if (!revoking) return;
    try {
      // 空串只收回全组织的那条，不影响同一角色在部门上的授予
      await revoke.mutateAsync({ roleId: revoking.id, adminId: member.adminId, scopeDeptId: revoking.scopeDept?.id ?? "" });
      toast.success("已收回");
      setRevoking(null);
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <div className="grid gap-4">
      {editable && roles.data?.roles.length ? (
        <div className="grid gap-3 rounded-2xl border bg-card p-4">
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label="角色">
              <Select value={roleId} onValueChange={setRoleId}>
                <SelectTrigger className="w-full" aria-label="自定义角色"><SelectValue placeholder="选择角色" /></SelectTrigger>
                <SelectContent>
                  {roles.data.roles.map((r) => <SelectItem key={r.id} value={r.id}>{r.name}</SelectItem>)}
                </SelectContent>
              </Select>
            </Field>
            <Field label="范围">
              <DeptPicker value={scope} onChange={setScope} placeholder="全组织" />
            </Field>
          </div>
          {picked && scope.length ? <ScopeEffect permissions={picked.permissions} /> : null}
          <div className="flex justify-end">
            <Button size="sm" disabled={!roleId || grant.isPending} onClick={doGrant}>
              {grant.isPending ? <Loader2 className="animate-spin" /> : <Plus />}
              授予
            </Button>
          </div>
        </div>
      ) : null}
      <Panel>
        {member.roles.length === 0 ? <EmptyState icon={ShieldCheck} title="暂无自定义角色" /> : (
          <ul className="divide-y">
            {member.roles.map((role) => (
              <li key={`${role.id}-${role.scopeDept?.id ?? "org"}`} className="flex items-center gap-3 px-4 py-3">
                <ShieldCheck className="size-4 shrink-0 text-muted-foreground" />
                <span className="min-w-0 flex-1 truncate text-sm font-medium">{role.name}</span>
                <Badge variant={role.scopeDept ? "info" : "secondary"} size="sm">{role.scopeDept?.name ?? "全组织"}</Badge>
                {editable ? (
                  <Button size="icon-xs" variant="ghost" aria-label={`收回 ${role.name}`} onClick={() => setRevoking(role)}><X /></Button>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => !open && setRevoking(null)}
        title={`收回「${revoking?.name ?? ""}」`}
        description="该角色带来的权限立即失效。"
        confirmText="收回"
        danger
        pending={revoke.isPending}
        onConfirm={doRevoke}
      />
    </div>
  );
}
