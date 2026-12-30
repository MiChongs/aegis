"use client";

import { useState } from "react";
import { Loader2, UserPlus, UsersRound, X } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { OrgRole, OrgRoleGrant } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useGrantOrgRoleMutation, useOrgRoleGrantsQuery, useRevokeOrgRoleMutation } from "@/lib/org-hooks";
import { ConfirmDialog, DeptPicker, EmptyState, MemberPicker, gatedToast, toastError } from "../org-kit";
import { Field, Loadable, LoadError, Panel, PersonLine, TimeText, placeholders } from "../section-kit";
import { ScopeEffect } from "./scope-effect";

const PLACEHOLDER: OrgRoleGrant[] = placeholders(4, (i) => ({
  id: `p-${i}`, roleId: "", roleName: "", adminId: -i, account: "account-name", displayName: "成员姓名", avatar: "",
  grantedByName: "授予人", grantedAt: "2026-01-01T00:00:00Z",
}));

export function RoleGrants({ role }: { role: OrgRole }) {
  const { orgId, access, canWide, writable } = useOrg();
  const query = useOrgRoleGrantsQuery(orgId, role.id);
  const revoke = useRevokeOrgRoleMutation(orgId);
  const [granting, setGranting] = useState(false);
  const [revoking, setRevoking] = useState<OrgRoleGrant | null>(null);
  const canGrant = writable && canWide("org:role:grant");
  if (query.error && !query.data) return <LoadError error={query.error} onRetry={() => query.refetch()} />;
  const items = query.isLoading ? PLACEHOLDER : query.data ?? [];

  const doRevoke = async () => {
    if (!revoking) return;
    try {
      await revoke.mutateAsync({ roleId: role.id, adminId: revoking.adminId, scopeDeptId: revoking.scopeDept?.id ?? "" });
      toast.success("已收回");
      setRevoking(null);
    } catch (error) {
      toastError(error);
    }
  };
  const add = canGrant ? <Button size="sm" onClick={() => setGranting(true)}><UserPlus />授予成员</Button> : null;

  return (
    <div className="grid gap-3">
      {items.length === 0 ? <EmptyState icon={UsersRound} title="暂无授予" action={add} /> : (
        <>
          {add ? <div className="flex justify-end">{add}</div> : null}
          <Loadable loading={query.isLoading}>
            <Panel>
              <ul className="divide-y">
                {items.map((g) => (
                  <li key={g.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-2.5">
                    <div className="min-w-0 flex-1 basis-40">
                      <PersonLine name={g.displayName || g.account} account={g.account} avatar={g.avatar} />
                    </div>
                    <Badge variant={g.scopeDept ? "info" : "secondary"} size="sm" className="max-w-48">
                      <span className="truncate">{g.scopeDept?.name ?? "全组织"}</span>
                    </Badge>
                    <span className="flex items-center gap-2 text-xs text-muted-foreground sm:w-40 sm:justify-end">
                      <span className="truncate">{g.grantedByName || "系统"}</span>
                      <TimeText value={g.grantedAt} />
                    </span>
                    {canGrant && g.adminId !== access.adminId ? (
                      <Button size="icon-xs" variant="ghost" aria-label={`收回 ${g.displayName || g.account}`} onClick={() => setRevoking(g)}><X /></Button>
                    ) : canGrant ? <span className="size-6" aria-hidden /> : null}
                  </li>
                ))}
              </ul>
            </Panel>
          </Loadable>
        </>
      )}
      <Dialog open={granting} onOpenChange={setGranting}>
        <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
          {granting ? <GrantForm role={role} onClose={() => setGranting(false)} /> : null}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => !open && setRevoking(null)}
        title={`收回「${revoking?.displayName || revoking?.account || ""}」的 ${role.name}`}
        description="该角色带来的权限立即失效。"
        confirmText="收回"
        danger
        pending={revoke.isPending}
        onConfirm={doRevoke}
      />
    </div>
  );
}

function GrantForm({ role, onClose }: { role: OrgRole; onClose: () => void }) {
  const { orgId, access } = useOrg();
  const grant = useGrantOrgRoleMutation(orgId);
  const [adminIds, setAdminIds] = useState<number[]>([]);
  const [scope, setScope] = useState<string[]>([]);
  const submit = async () => {
    if (!adminIds.length || grant.isPending) return;
    try {
      const result = await grant.mutateAsync({ roleId: role.id, adminIds, scopeDeptId: scope[0] });
      gatedToast(result, `已授予 ${result.granted ?? adminIds.length} 人`);
      onClose();
    } catch (error) {
      toastError(error);
    }
  };
  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader><DialogTitle>授予「{role.name}」</DialogTitle></DialogHeader>
      <Field label="成员"><MemberPicker multiple excludeIds={[access.adminId]} value={adminIds} onChange={setAdminIds} placeholder="选择成员" /></Field>
      <Field label="范围"><DeptPicker value={scope} onChange={setScope} placeholder="全组织" /></Field>
      {scope.length ? <ScopeEffect permissions={role.permissions} /> : null}
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!adminIds.length || grant.isPending}>
          {grant.isPending ? <Loader2 className="animate-spin" /> : null}
          授予
        </Button>
      </DialogFooter>
    </form>
  );
}
