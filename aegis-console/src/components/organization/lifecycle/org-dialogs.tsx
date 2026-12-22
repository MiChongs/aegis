"use client";

import { useId, useState, type ReactNode } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import type { Organization, OrgStatus } from "@/lib/api/organization";
import {
  useBatchOrgStatusMutation, useDeleteOrganizationMutation, useMoveOrganizationMutation, useOrganizationStatusMutation,
  useOrgQuotaMutation,
} from "@/lib/org-hooks";
import { ConfirmDialog, toastError } from "../org-kit-base";
import { Field } from "../section-kit";
import { useOrgListAccess } from "./org-access";
import { OrgPicker } from "./org-picker";
import { QuotaFields, quotaFormOf, quotaPayload } from "./quota-fields";

// 组织生命周期的弹窗：目录页的行内与批量操作、详情页头部、设置页共用一份。

export type OrgAction =
  | { kind: "status"; status: OrgStatus; orgs: Organization[] }
  | { kind: "move" | "quota" | "delete"; org: Organization };

export function OrgActionHost({ action, onClose, onDone }: {
  action: OrgAction | null;
  onClose: () => void;
  onDone?: (action: OrgAction) => void;
}) {
  if (!action) return null;
  const done = () => {
    onClose();
    onDone?.(action);
  };
  switch (action.kind) {
    case "status":
      return <StatusDialog orgs={action.orgs} status={action.status} onClose={onClose} onDone={done} />;
    case "move":
      return <MoveDialog org={action.org} onClose={onClose} onDone={done} />;
    case "quota":
      return <QuotaDialog org={action.org} onClose={onClose} onDone={done} />;
    case "delete":
      return <DeleteOrgDialog org={action.org} onClose={onClose} onDone={done} />;
  }
}

export function FormDialog({ title, onClose, onSubmit, submitText = "保存", pending, disabled, danger, className, children }: {
  title: ReactNode;
  onClose: () => void;
  onSubmit: () => void;
  submitText?: string;
  pending?: boolean;
  disabled?: boolean;
  danger?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent aria-describedby={undefined} className={className}>
        <form
          className="grid min-w-0 gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            e.stopPropagation();
            if (!pending && !disabled) onSubmit();
          }}
        >
          <DialogHeader>
            <DialogTitle className="pr-6 text-base leading-snug">{title}</DialogTitle>
          </DialogHeader>
          {children}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={pending} onClick={onClose}>取消</Button>
            <Button type="submit" variant={danger ? "destructive" : "default"} disabled={pending || disabled}>
              {pending ? <Loader2 className="animate-spin" /> : null}
              {submitText}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

const STATUS_COPY: Record<OrgStatus, { verb: string; effect: string; reason: boolean }> = {
  active: { verb: "恢复", effect: "成员可重新使用", reason: false },
  suspended: { verb: "停用", effect: "停用后成员只能查看", reason: true },
  archived: { verb: "归档", effect: "归档后全部内容只读", reason: true },
};

function StatusDialog({ orgs, status, onClose, onDone }: {
  orgs: Organization[];
  status: OrgStatus;
  onClose: () => void;
  onDone: () => void;
}) {
  const id = useId();
  const [reason, setReason] = useState("");
  const [failed, setFailed] = useState<{ orgId: string; message: string }[] | null>(null);
  const single = useOrganizationStatusMutation();
  const batch = useBatchOrgStatusMutation();
  const copy = STATUS_COPY[status];
  const only = orgs.length === 1 ? orgs[0]! : null;

  const submit = async () => {
    const payload = { status, reason: reason.trim() || undefined };
    try {
      if (only) {
        await single.mutateAsync({ orgId: only.id, ...payload });
      } else {
        const result = await batch.mutateAsync({ orgIds: orgs.map((o) => o.id), ...payload });
        if (result.failed.length > 0) {
          if (result.succeeded.length > 0) toast.success(`已${copy.verb} ${result.succeeded.length} 个组织`);
          setFailed(result.failed);
          return;
        }
      }
      toast.success(only ? `已${copy.verb}` : `已${copy.verb} ${orgs.length} 个组织`);
      onDone();
    } catch (error) {
      toastError(error);
    }
  };

  if (failed) {
    return (
      <Dialog open onOpenChange={(open) => !open && onDone()}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="text-base">{failed.length} 个组织未能{copy.verb}</DialogTitle>
          </DialogHeader>
          <ul className="max-h-72 divide-y overflow-y-auto rounded-xl border text-sm">
            {failed.map((item) => (
              <li key={item.orgId} className="grid gap-0.5 px-3 py-2">
                <span className="font-medium">{orgs.find((o) => o.id === item.orgId)?.name ?? item.orgId}</span>
                <span className="text-xs text-red-600 dark:text-red-400">{item.message}</span>
              </li>
            ))}
          </ul>
          <DialogFooter>
            <Button onClick={onDone}>完成</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <FormDialog
      title={only ? `${copy.verb}「${only.name}」` : `${copy.verb} ${orgs.length} 个组织`}
      submitText={copy.verb}
      danger={status !== "active"}
      pending={single.isPending || batch.isPending}
      onClose={onClose}
      onSubmit={() => void submit()}
    >
      <p className="text-sm text-muted-foreground">{copy.effect}</p>
      {copy.reason ? (
        <Field label="原因" htmlFor={id}>
          <Textarea id={id} rows={3} maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      ) : null}
    </FormDialog>
  );
}

function MoveDialog({ org, onClose, onDone }: { org: Organization; onClose: () => void; onDone: () => void }) {
  const { summary } = useOrgListAccess();
  const [parentId, setParentId] = useState(org.parentId ?? "");
  const move = useMoveOrganizationMutation();
  // 移为顶级等同于新建顶级组织，需要平台权限
  const rootBlocked = !parentId && !summary?.canCreateRoot;
  return (
    <FormDialog
      title={`调整「${org.name}」的上级`}
      pending={move.isPending}
      disabled={parentId === (org.parentId ?? "") || rootBlocked}
      onClose={onClose}
      onSubmit={() =>
        move.mutate({ orgId: org.id, parentId }, {
          onSuccess: () => {
            toast.success("已调整上级");
            onDone();
          },
          onError: toastError,
        })
      }
    >
      <Field label="上级组织">
        <OrgPicker value={parentId} onChange={setParentId} excludeSubtreeOf={org.id} placeholder={summary?.canCreateRoot ? "顶级组织" : "选择组织"} />
      </Field>
    </FormDialog>
  );
}

function QuotaDialog({ org, onClose, onDone }: { org: Organization; onClose: () => void; onDone: () => void }) {
  const [form, setForm] = useState(() => quotaFormOf(org));
  const save = useOrgQuotaMutation();
  return (
    <FormDialog
      title={`「${org.name}」的配额`}
      pending={save.isPending}
      onClose={onClose}
      onSubmit={() =>
        save.mutate({ orgId: org.id, ...quotaPayload(form) }, {
          onSuccess: () => {
            toast.success("配额已保存");
            onDone();
          },
          onError: toastError,
        })
      }
    >
      <QuotaFields
        value={form}
        onChange={setForm}
        usage={{ memberLimit: org.stats.memberCount, deptLimit: org.stats.deptCount, appLimit: org.stats.appCount }}
      />
    </FormDialog>
  );
}

function DeleteOrgDialog({ org, onClose, onDone }: { org: Organization; onClose: () => void; onDone: () => void }) {
  const remove = useDeleteOrganizationMutation();
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`删除「${org.name}」`}
      description={`${org.stats.memberCount} 名成员的组织关系与 ${org.stats.deptCount} 个部门将一并删除，无法恢复`}
      confirmText="删除"
      danger
      requireText={org.name}
      pending={remove.isPending}
      onConfirm={() =>
        remove.mutate(org.id, {
          onSuccess: () => {
            toast.success("组织已删除");
            onDone();
          },
          onError: toastError,
        })
      }
    />
  );
}
