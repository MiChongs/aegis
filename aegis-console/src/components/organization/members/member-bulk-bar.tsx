"use client";

import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";
import { Building2, CirclePause, CirclePlay, Loader2, ShieldCheck, UserMinus, X } from "lucide-react";
import { toast } from "sonner";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { MemberBatchPayload, OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useBatchOrgMembersMutation } from "@/lib/org-hooks";
import { ConfirmDialog, DeptPicker, PersonAvatar, toastError } from "../org-kit";
import { BatchResultDialog, Field, RoleSelect, collectPeople, useMemberGate, type BatchOutcome } from "../section-kit";

type Action = "role" | "departments" | "suspend" | "restore" | "remove";

const TITLE: Record<Action, string> = {
  role: "修改角色", departments: "调整部门", suspend: "停用成员", restore: "恢复成员", remove: "移除成员",
};

export function MemberBulkBar({ selected, onClear }: { selected: OrgMember[]; onClear: () => void }) {
  const { orgId } = useOrg();
  const gate = useMemberGate();
  const client = useQueryClient();
  const batch = useBatchOrgMembersMutation(orgId);
  const reduced = useReducedMotion();
  const [action, setAction] = useState<Action | null>(null);
  const [outcome, setOutcome] = useState<BatchOutcome | null>(null);

  // 选中的人里有一个够不着，就不给这个动作：发出去也是整批里夹着失败
  const every = (permission: string) => selected.every((m) => gate.manage(m, permission));
  const active = selected.filter((m) => m.status === "active");
  const suspended = selected.filter((m) => m.status === "suspended");
  const targets = action === "suspend" ? active : action === "restore" ? suspended : selected;
  const ids = targets.map((m) => m.adminId);

  const run = async (payload: MemberBatchPayload) => {
    if (!action) return;
    const people = collectPeople(client, orgId);
    try {
      const result = await batch.mutateAsync(payload);
      if (result.pending.length || result.failed.length) setOutcome({ title: TITLE[action], result, people });
      else toast.success(`已处理 ${result.succeeded.length} 人`);
      setAction(null);
      onClear();
    } catch (error) {
      toastError(error);
    }
  };

  const buttons: { action: Action; label: string; icon: typeof X; show: boolean; danger?: boolean }[] = [
    { action: "role", label: "改角色", icon: ShieldCheck, show: every("org:member:role") },
    { action: "departments", label: "调部门", icon: Building2, show: every("org:member:write") },
    { action: "suspend", label: "停用", icon: CirclePause, show: active.length > 0 && every("org:member:write") },
    { action: "restore", label: "恢复", icon: CirclePlay, show: suspended.length > 0 && every("org:member:write") },
    { action: "remove", label: "移除", icon: UserMinus, show: every("org:member:remove"), danger: true },
  ];

  return (
    <>
      <AnimatePresence>
        {selected.length > 0 ? (
          <motion.div
            role="toolbar"
            aria-label="批量操作"
            initial={reduced ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: reduced ? 0 : 12 }}
            transition={{ duration: 0.16 }}
            className="sticky bottom-4 z-20 mx-auto flex max-w-full flex-wrap items-center gap-1 rounded-2xl border bg-popover p-1.5 pl-3 shadow-lg"
          >
            <span className="flex -space-x-1.5" aria-hidden>
              {selected.slice(0, 4).map((m) => (
                <PersonAvatar key={m.adminId} size="xs" name={m.displayName || m.account} avatar={m.avatar} className="ring-2 ring-popover" />
              ))}
            </span>
            <span className="mr-2 ml-1 text-xs font-medium tabular-nums" aria-live="polite">已选 {selected.length}</span>
            {buttons.filter((b) => b.show).map((b) => (
              <Button
                key={b.action}
                size="sm"
                variant="ghost"
                className={b.danger ? "text-destructive hover:text-destructive" : ""}
                onClick={() => setAction(b.action)}
              >
                <b.icon />
                {b.label}
              </Button>
            ))}
            <Button size="icon-sm" variant="ghost" aria-label="取消选择" onClick={onClear}><X /></Button>
          </motion.div>
        ) : null}
      </AnimatePresence>

      <Dialog open={action === "role" || action === "departments"} onOpenChange={(open) => !open && setAction(null)}>
        <DialogContent className="sm:max-w-md" aria-describedby={undefined}>
          {action === "role" ? (
            <RoleForm count={ids.length} pending={batch.isPending} onCancel={() => setAction(null)}
              onSubmit={(orgRole) => run({ action: "role", adminIds: ids, orgRole })} />
          ) : action === "departments" ? (
            <DeptForm count={ids.length} pending={batch.isPending} onCancel={() => setAction(null)}
              onSubmit={(deptIds, replace) => run({ action: "departments", adminIds: ids, deptIds, replace })} />
          ) : null}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={action === "suspend" || action === "restore" || action === "remove"}
        onOpenChange={(open) => !open && setAction(null)}
        title={action ? `${TITLE[action]}：${ids.length} 人` : ""}
        description={
          action === "suspend" ? "停用后这些成员在本组织内的权限立即失效。"
            : action === "remove" ? "移除后这些成员的部门、岗位与角色一并清除。"
              : undefined
        }
        confirmText={action === "suspend" ? "停用" : action === "restore" ? "恢复" : "移除"}
        danger={action !== "restore"}
        pending={batch.isPending}
        onConfirm={() =>
          action === "remove"
            ? run({ action: "remove", adminIds: ids })
            : run({ action: "status", adminIds: ids, status: action === "suspend" ? "suspended" : "active" })
        }
      />
      <BatchResultDialog outcome={outcome} onClose={() => setOutcome(null)} />
    </>
  );
}

function FormFooter({ disabled, pending, onCancel }: { disabled: boolean; pending: boolean; onCancel: () => void }) {
  return (
    <DialogFooter>
      <Button type="button" variant="ghost" onClick={onCancel}>取消</Button>
      <Button type="submit" disabled={disabled || pending}>
        {pending ? <Loader2 className="animate-spin" /> : null}
        确认
      </Button>
    </DialogFooter>
  );
}

function RoleForm({ count, pending, onSubmit, onCancel }: {
  count: number; pending: boolean; onSubmit: (role: string) => void; onCancel: () => void;
}) {
  const [role, setRole] = useState("");
  return (
    <form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); if (role) onSubmit(role); }}>
      <DialogHeader><DialogTitle>修改 {count} 人的角色</DialogTitle></DialogHeader>
      <Field label="组织角色" htmlFor="bulk-role"><RoleSelect id="bulk-role" value={role} onChange={setRole} /></Field>
      <FormFooter disabled={!role} pending={pending} onCancel={onCancel} />
    </form>
  );
}

function DeptForm({ count, pending, onSubmit, onCancel }: {
  count: number; pending: boolean; onSubmit: (deptIds: string[], replace: boolean) => void; onCancel: () => void;
}) {
  const [deptIds, setDeptIds] = useState<string[]>([]);
  const [mode, setMode] = useState<"append" | "replace">("append");
  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); if (deptIds.length) onSubmit(deptIds, mode === "replace"); }}>
      <DialogHeader><DialogTitle>调整 {count} 人的部门</DialogTitle></DialogHeader>
      <Field label="方式">
        <Segmented ariaLabel="调整方式" value={mode} onChange={setMode}
          options={[{ value: "append", label: "追加" }, { value: "replace", label: "替换原有部门" }]} />
      </Field>
      <Field label="部门">
        <DeptPicker multiple permission="org:member:write" value={deptIds} onChange={setDeptIds} placeholder="选择部门" />
      </Field>
      <FormFooter disabled={!deptIds.length} pending={pending} onCancel={onCancel} />
    </form>
  );
}
