"use client";

import { useState } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import type { CollaborationGroup } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useSaveCollabGroupMutation } from "@/lib/org-hooks";
import { DeptPicker, PermissionTree, toastError } from "../org-kit";
import { useGrantablePermissions } from "../roles/use-grantable-permissions";
import { Field } from "../section-kit";

export function CollabDialog({ target, onClose }: { target: { group: CollaborationGroup | null } | null; onClose: () => void }) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="flex max-h-[90svh] flex-col gap-0 p-0 sm:max-w-2xl" aria-describedby={undefined}>
        {target ? <CollabForm group={target.group} onClose={onClose} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function CollabForm({ group, onClose }: { group: CollaborationGroup | null; onClose: () => void }) {
  const { orgId } = useOrg();
  const save = useSaveCollabGroupMutation(orgId);
  const allowed = useGrantablePermissions();
  const [name, setName] = useState(group?.name ?? "");
  const [description, setDescription] = useState(group?.description ?? "");
  const [deptIds, setDeptIds] = useState<string[]>(group?.departments.map((d) => d.id) ?? []);
  const [permissions, setPermissions] = useState<string[]>(group?.permissions ?? []);
  // 协作至少要两个部门
  const valid = name.trim() !== "" && deptIds.length >= 2;

  const submit = async () => {
    if (!valid || save.isPending) return;
    try {
      await save.mutateAsync({ groupId: group?.id, name: name.trim(), description: description.trim(), deptIds, permissions });
      toast.success(group ? "已保存" : "已新建");
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader className="border-b p-5"><DialogTitle>{group ? "编辑协作组" : "新建协作组"}</DialogTitle></DialogHeader>
      <div className="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto p-5">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="名称" htmlFor="collab-name"><Input id="collab-name" autoFocus value={name} maxLength={64} onChange={(e) => setName(e.target.value)} /></Field>
          <Field label="说明" htmlFor="collab-desc"><Input id="collab-desc" value={description} maxLength={200} onChange={(e) => setDescription(e.target.value)} /></Field>
        </div>
        <Field label="部门（至少 2 个）"><DeptPicker multiple value={deptIds} onChange={setDeptIds} placeholder="选择部门" /></Field>
        <Field label="互相拥有的权限"><PermissionTree scopableOnly value={permissions} onChange={setPermissions} allowed={allowed} /></Field>
      </div>
      <DialogFooter className="border-t p-4">
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!valid || save.isPending}>
          {save.isPending ? <Loader2 className="animate-spin" /> : null}
          {group ? "保存" : "新建"}
        </Button>
      </DialogFooter>
    </form>
  );
}
