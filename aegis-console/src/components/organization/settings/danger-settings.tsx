"use client";

import { useState, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import { TriangleAlert } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { useOrg } from "@/lib/org-context";
import { useLeaveOrganizationMutation, useTransferOrganizationMutation } from "@/lib/org-hooks";
import { FormDialog, OrgActionHost, type OrgAction } from "../lifecycle/org-dialogs";
import { ConfirmDialog, EmptyState, PersonAvatar, SectionCard, toastError } from "../org-kit-base";
import { MemberPicker } from "../org-pickers";
import { Field } from "../section-kit";

export function DangerSettings() {
  const { org, access, can, canPlatform, writable } = useOrg();
  const router = useRouter();
  const [action, setAction] = useState<OrgAction | null>(null);
  const [dialog, setDialog] = useState<"transfer" | "leave" | null>(null);

  const archived = org.effectiveStatus === "archived";
  // 归档后只剩平台侧能操作
  const allow = (permission: string) => (archived ? canPlatform(permission) : can(permission));
  const canStatus = allow("org:status:write");
  const owner = org.ownerName || org.ownerAccount || "";
  const canLeave = Boolean(access.orgRole) && access.orgRole !== "owner" && (org.rules.allowSelfLeave || access.isSuperAdmin);

  const rows: ReactNode[] = [];
  if (writable && can("org:transfer")) {
    rows.push(
      <Row
        key="transfer"
        label="转让组织"
        value={owner ? <span className="flex items-center gap-1.5"><PersonAvatar name={owner} avatar={org.ownerAvatar} size="xs" />{owner}</span> : "无所有者"}
      >
        <Button size="sm" variant="outline" onClick={() => setDialog("transfer")}>转让</Button>
      </Row>,
    );
  }
  if (writable && can("org:suborg:write")) {
    rows.push(
      <Row key="move" label="上级组织" value={org.parentName || "顶级组织"}>
        <Button size="sm" variant="outline" onClick={() => setAction({ kind: "move", org })}>调整</Button>
      </Row>,
    );
  }
  if (canStatus) {
    rows.push(
      org.status === "active" ? (
        <Row key="suspend" label="停用组织">
          <Button size="sm" variant="outline" onClick={() => setAction({ kind: "status", status: "suspended", orgs: [org] })}>停用</Button>
        </Row>
      ) : (
        <Row key="restore" label="恢复组织" value={org.statusReason}>
          <Button size="sm" variant="outline" onClick={() => setAction({ kind: "status", status: "active", orgs: [org] })}>恢复</Button>
        </Row>
      ),
    );
    if (org.status !== "archived") {
      rows.push(
        <Row key="archive" label="归档组织">
          <Button size="sm" variant="outline" onClick={() => setAction({ kind: "status", status: "archived", orgs: [org] })}>归档</Button>
        </Row>,
      );
    }
  }
  if (canLeave) {
    rows.push(
      <Row key="leave" label="退出组织">
        <Button size="sm" variant="outline" className="text-destructive hover:text-destructive" onClick={() => setDialog("leave")}>退出</Button>
      </Row>,
    );
  }
  if (allow("org:delete")) {
    rows.push(
      <Row key="delete" label="删除组织">
        <Button size="sm" variant="destructive" onClick={() => setAction({ kind: "delete", org })}>删除</Button>
      </Row>,
    );
  }

  return (
    <SectionCard title="危险操作" className={rows.length > 0 ? "border-destructive/40" : undefined}>
      {rows.length > 0 ? <ul className="divide-y">{rows}</ul> : <EmptyState icon={TriangleAlert} title="暂无可用操作" />}
      <OrgActionHost
        action={action}
        onClose={() => setAction(null)}
        onDone={(done) => {
          if (done.kind === "delete") router.replace("/organization");
        }}
      />
      {dialog === "transfer" ? <TransferDialog onClose={() => setDialog(null)} /> : null}
      <LeaveDialog open={dialog === "leave"} onClose={() => setDialog(null)} />
    </SectionCard>
  );
}

function Row({ label, value, children }: { label: string; value?: ReactNode; children: ReactNode }) {
  return (
    <li className="flex min-h-15 items-center justify-between gap-4 py-3">
      <div className="grid min-w-0 gap-0.5">
        <span className="text-sm font-medium">{label}</span>
        {value ? <span className="truncate text-xs text-muted-foreground">{value}</span> : null}
      </div>
      {children}
    </li>
  );
}

function TransferDialog({ onClose }: { onClose: () => void }) {
  const { org, orgId } = useOrg();
  const transfer = useTransferOrganizationMutation();
  const [ids, setIds] = useState<number[]>([]);
  return (
    <FormDialog
      title={`转让「${org.name}」`}
      submitText="转让"
      danger
      pending={transfer.isPending}
      disabled={!ids[0]}
      onClose={onClose}
      onSubmit={() =>
        transfer.mutate({ orgId, adminId: ids[0]! }, {
          onSuccess: () => {
            toast.success("已转让");
            onClose();
          },
          onError: toastError,
        })
      }
    >
      <Field label="新所有者">
        <MemberPicker value={ids} onChange={setIds} excludeIds={org.ownerId ? [org.ownerId] : []} />
      </Field>
      <p className="text-sm text-muted-foreground">原所有者将失去所有者权限</p>
    </FormDialog>
  );
}

function LeaveDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { org, orgId } = useOrg();
  const router = useRouter();
  const leave = useLeaveOrganizationMutation();
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => !next && onClose()}
      title={`退出「${org.name}」`}
      description="退出后失去全部部门、岗位与角色"
      confirmText="退出"
      danger
      pending={leave.isPending}
      onConfirm={() =>
        leave.mutate(orgId, {
          onSuccess: (result) => {
            if (result?.approval) {
              toast.info("已提交审批");
              onClose();
              return;
            }
            toast.success("已退出");
            router.replace("/organization");
          },
          onError: toastError,
        })
      }
    />
  );
}
