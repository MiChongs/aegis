"use client";

import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useOrg } from "@/lib/org-context";
import { useAddOrgMemberMutation, useBatchOrgMembersMutation } from "@/lib/org-hooks";
import { AdminPicker, DeptPicker, gatedToast, toastError } from "../org-kit";
import { BatchResultDialog, Field, RoleSelect, collectPeople, type BatchOutcome } from "../section-kit";

type Props = { open: boolean; onOpenChange: (open: boolean) => void; defaultDeptId?: string };

/** 加人：一个人走单人接口（能填职务），多人走批量接口并逐条列出结果 */
export function AddMembersDialog({ open, onOpenChange, defaultDeptId }: Props) {
  const [outcome, setOutcome] = useState<BatchOutcome | null>(null);
  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
          {open ? <AddForm defaultDeptId={defaultDeptId} onClose={() => onOpenChange(false)} onResult={setOutcome} /> : null}
        </DialogContent>
      </Dialog>
      <BatchResultDialog outcome={outcome} onClose={() => setOutcome(null)} />
    </>
  );
}

function AddForm({ defaultDeptId, onClose, onResult }: {
  defaultDeptId?: string;
  onClose: () => void;
  onResult: (outcome: BatchOutcome) => void;
}) {
  const { orgId, can, canWide, canInDept } = useOrg();
  const client = useQueryClient();
  const add = useAddOrgMemberMutation(orgId);
  const batch = useBatchOrgMembersMutation(orgId);
  const [adminIds, setAdminIds] = useState<number[]>([]);
  const [orgRole, setOrgRole] = useState("member");
  const [title, setTitle] = useState("");
  const [deptIds, setDeptIds] = useState<string[]>(
    defaultDeptId && canInDept("org:member:write", defaultDeptId) ? [defaultDeptId] : [],
  );
  const pending = add.isPending || batch.isPending;
  // 只在某些部门内有权限的人，加进来的成员必须落在这些部门里
  const needDept = !canWide("org:member:write");
  const valid = adminIds.length > 0 && (!needDept || deptIds.length > 0);

  const submit = async () => {
    if (!valid || pending) return;
    try {
      if (adminIds.length === 1) {
        const result = await add.mutateAsync({ adminId: adminIds[0]!, orgRole, title: title.trim() || undefined, deptIds });
        gatedToast(result, "已添加");
      } else {
        const people = collectPeople(client, orgId);
        const result = await batch.mutateAsync({ action: "add", adminIds, orgRole, deptIds });
        if (result.pending.length || result.failed.length) onResult({ title: "添加成员", result, people });
        else toast.success(`已添加 ${result.succeeded.length} 人`);
      }
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader>
        <DialogTitle>添加成员</DialogTitle>
      </DialogHeader>
      <Field label="管理员">
        <AdminPicker multiple value={adminIds} onChange={setAdminIds} placeholder="搜索姓名、账号" />
      </Field>
      {can("org:member:role") ? (
        <Field label="组织角色" htmlFor="add-role">
          <RoleSelect id="add-role" value={orgRole} onChange={setOrgRole} />
        </Field>
      ) : null}
      <Field label={needDept ? "部门" : "部门（可选）"}>
        <DeptPicker multiple permission="org:member:write" value={deptIds} onChange={setDeptIds} placeholder="选择部门" />
      </Field>
      {adminIds.length === 1 ? (
        <Field label="职务（可选）" htmlFor="add-title">
          <Input id="add-title" value={title} maxLength={64} onChange={(e) => setTitle(e.target.value)} />
        </Field>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!valid || pending}>
          {pending ? <Loader2 className="animate-spin" /> : null}
          {adminIds.length > 1 ? `添加 ${adminIds.length} 人` : "添加"}
        </Button>
      </DialogFooter>
    </form>
  );
}
