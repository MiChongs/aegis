"use client";

import { useState } from "react";
import { Check, MailPlus, Undo2, X } from "lucide-react";
import { toast } from "sonner";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import type { OrgInvitation } from "@/lib/api/organization";
import { useMyInvitationsQuery, useRespondInvitationMutation } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { ConfirmDialog, EmptyState, gatedToast, toastError } from "../org-kit";
import { FilterSelect, Loadable, LoadError, Pager, Panel, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import type { InboxParams, SetInboxParams } from "./inbox-view";
import { InvitationCard } from "./invitation-card";

const PLACEHOLDER: OrgInvitation[] = placeholders(4, (i) => ({
  id: `p-${i}`, orgId: "", orgName: "组织名称", deptName: "部门名称", inviterId: 0, inviterName: "邀请人", inviteeId: 0, inviteeName: "被邀请人",
  inviteeAccount: "", inviteeAvatar: "", orgRole: "member", isLeader: false, status: "pending", message: "",
  expiresAt: "2026-01-01T00:00:00Z", createdAt: "2026-01-01T00:00:00Z",
}));

type Action = "accepted" | "rejected" | "cancelled";

export function MyInvitations({ params, setParams }: { params: InboxParams; setParams: SetInboxParams }) {
  const { options } = useOrgMeta();
  const box = params.box === "sent" ? "sent" : "received";
  const query = useMyInvitationsQuery({ role: box, status: params.status || undefined, page: Math.max(params.page, 1), limit: 20 });
  const respond = useRespondInvitationMutation();
  const [confirm, setConfirm] = useState<{ invitation: OrgInvitation; action: "rejected" | "cancelled" } | null>(null);
  const items = query.isLoading ? PLACEHOLDER : query.data?.items ?? [];

  const run = async (invitation: OrgInvitation, action: Action) => {
    try {
      const result = await respond.mutateAsync({ inviteId: invitation.id, action });
      if (action === "accepted") gatedToast(result, `已加入「${invitation.orgName}」`);
      else toast.success(action === "rejected" ? "已拒绝" : "已撤回");
      setConfirm(null);
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <Segmented
          ariaLabel="邀请方向"
          value={box}
          onChange={(next) => setParams({ box: next === "received" ? null : next, status: null, page: null })}
          options={[{ value: "received", label: "收到的" }, { value: "sent", label: "发出的" }]}
        />
        <FilterSelect label="状态" all="全部状态" value={params.status} options={options("invitationStatuses")} onChange={(status) => setParams({ status, page: null })} />
      </Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : items.length === 0 ? <Panel><EmptyState icon={MailPlus} title="暂无邀请" /></Panel>
          : (
            <Loadable loading={query.isLoading}>
              <Panel className={cn("transition-opacity", query.isPlaceholderData && "opacity-60")}>
                <ul className="divide-y">
                  {items.map((inv) => {
                    const busy = respond.isPending && respond.variables?.inviteId === inv.id;
                    return (
                      <InvitationCard
                        key={inv.id}
                        invitation={inv}
                        perspective={box}
                        actions={inv.status !== "pending" ? null : box === "received" ? (
                          <>
                            <Button size="sm" variant="outline" disabled={busy} onClick={() => setConfirm({ invitation: inv, action: "rejected" })}><X />拒绝</Button>
                            <Button size="sm" disabled={busy} onClick={() => run(inv, "accepted")}><Check />接受</Button>
                          </>
                        ) : (
                          <Button size="sm" variant="ghost" disabled={busy} onClick={() => setConfirm({ invitation: inv, action: "cancelled" })}><Undo2 />撤回</Button>
                        )}
                      />
                    );
                  })}
                </ul>
              </Panel>
            </Loadable>
          )}
      <Pager page={query.data} onPage={(page) => setParams({ page })} />
      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(open) => !open && setConfirm(null)}
        title={confirm?.action === "cancelled"
          ? `撤回对「${confirm.invitation.inviteeName || confirm.invitation.inviteeAccount}」的邀请`
          : `拒绝加入「${confirm?.invitation.orgName ?? ""}」`}
        confirmText={confirm?.action === "cancelled" ? "撤回" : "拒绝"}
        danger
        pending={respond.isPending}
        onConfirm={() => (confirm ? run(confirm.invitation, confirm.action) : undefined)}
      />
    </div>
  );
}
