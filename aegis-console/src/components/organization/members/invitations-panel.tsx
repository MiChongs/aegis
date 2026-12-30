"use client";

import { useState, type ReactNode } from "react";
import { MailPlus, RotateCw, Undo2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import type { OrgInvitation } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useManageOrgInvitationMutation, useOrgInvitationsQuery } from "@/lib/org-hooks";
import { InvitationCard } from "../inbox/invitation-card";
import { ConfirmDialog, EmptyState, toastError } from "../org-kit";
import { FilterSelect, Loadable, LoadError, Pager, Panel, SearchInput, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import { InviteDialog } from "./invite-dialog";
import type { MemberParams, SetMemberParams } from "./member-params";

const PLACEHOLDER: OrgInvitation[] = placeholders(5, (i) => ({
  id: `p-${i}`, orgId: "", orgName: "组织名称", deptName: "部门名称", inviterId: 0, inviterName: "邀请人", inviteeId: 0, inviteeName: "被邀请人",
  inviteeAccount: "account-name", inviteeAvatar: "", orgRole: "member", isLeader: false, status: "pending", message: "",
  expiresAt: "2026-01-01T00:00:00Z", createdAt: "2026-01-01T00:00:00Z",
}));

export function InvitationsPanel({ tabs, params, setParams }: { tabs: ReactNode; params: MemberParams; setParams: SetMemberParams }) {
  const { orgId, can, canWide, canInDept, writable } = useOrg();
  const { options } = useOrgMeta();
  const manage = useManageOrgInvitationMutation(orgId);
  const [inviting, setInviting] = useState(false);
  const [cancelling, setCancelling] = useState<OrgInvitation | null>(null);
  const query = useOrgInvitationsQuery(orgId, {
    status: params.status || undefined, keyword: params.q || undefined, page: Math.max(params.page, 1), limit: params.limit,
  });
  const loading = query.isLoading;
  const items = loading ? PLACEHOLDER : query.data?.items ?? [];
  const canInvite = writable && can("org:member:invite");
  const canManage = (inv: OrgInvitation) =>
    writable && (canWide("org:member:invite") || Boolean(inv.deptId && canInDept("org:member:invite", inv.deptId)));

  const run = async (inv: OrgInvitation, action: "cancel" | "resend") => {
    try {
      await manage.mutateAsync({ inviteId: inv.id, action });
      toast.success(action === "cancel" ? "已撤回" : "已重新发送");
      setCancelling(null);
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        {tabs}
        <SearchInput value={params.q} onChange={(q) => setParams({ q, page: null })} placeholder="姓名、账号" />
        <FilterSelect
          label="状态" all="全部状态" value={params.status} options={options("invitationStatuses")}
          onChange={(status) => setParams({ status, page: null })}
        />
        {canInvite ? (
          <Button size="sm" className="ml-auto" onClick={() => setInviting(true)}>
            <MailPlus />
            邀请成员
          </Button>
        ) : null}
      </Toolbar>

      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : items.length === 0 ? <Panel><EmptyState icon={MailPlus} title="暂无邀请" /></Panel>
          : (
            <Loadable loading={loading}>
              <Panel>
                <ul className="divide-y">
                  {items.map((inv) => (
                    <InvitationCard
                      key={inv.id}
                      invitation={inv}
                      perspective="org"
                      actions={canManage(inv) && (inv.status === "pending" || inv.status === "expired") ? (
                        <>
                          <Button
                            size="xs" variant="outline" onClick={() => run(inv, "resend")}
                            disabled={manage.isPending && manage.variables?.inviteId === inv.id}
                          >
                            <RotateCw />
                            重发
                          </Button>
                          {inv.status === "pending" ? (
                            <Button size="xs" variant="ghost" onClick={() => setCancelling(inv)}>
                              <Undo2 />
                              撤回
                            </Button>
                          ) : null}
                        </>
                      ) : null}
                    />
                  ))}
                </ul>
              </Panel>
            </Loadable>
          )}
      <Pager page={query.data} onPage={(page) => setParams({ page })} onLimit={(limit) => setParams({ limit, page: null })} />

      <InviteDialog open={inviting} onOpenChange={setInviting} />
      <ConfirmDialog
        open={cancelling !== null}
        onOpenChange={(open) => !open && setCancelling(null)}
        title={`撤回对「${cancelling?.inviteeName || cancelling?.inviteeAccount || ""}」的邀请`}
        confirmText="撤回"
        danger
        pending={manage.isPending}
        onConfirm={() => (cancelling ? run(cancelling, "cancel") : undefined)}
      />
    </div>
  );
}
