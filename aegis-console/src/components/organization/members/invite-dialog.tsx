"use client";

import { useState } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { useOrg } from "@/lib/org-context";
import { useInviteOrgMembersMutation } from "@/lib/org-hooks";
import { AdminPicker, DeptPicker, toastError } from "../org-kit";
import { Field, RoleSelect } from "../section-kit";

export function InviteDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
        {open ? <InviteForm onClose={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function InviteForm({ onClose }: { onClose: () => void }) {
  const { orgId, org, can, canWide } = useOrg();
  const invite = useInviteOrgMembersMutation(orgId);
  const [adminIds, setAdminIds] = useState<number[]>([]);
  const [deptIds, setDeptIds] = useState<string[]>([]);
  const [orgRole, setOrgRole] = useState("member");
  const [isLeader, setIsLeader] = useState(false);
  const [message, setMessage] = useState("");
  const needDept = !canWide("org:member:invite");
  const valid = adminIds.length > 0 && (!needDept || deptIds.length > 0);
  // 一个部门只有一位负责人，多人邀请时不给这个选项
  const leaderAllowed = deptIds.length > 0 && adminIds.length <= 1;

  const submit = async () => {
    if (!valid || invite.isPending) return;
    try {
      const sent = await invite.mutateAsync({
        adminIds, deptId: deptIds[0], orgRole, isLeader: leaderAllowed && isLeader, message: message.trim() || undefined,
      });
      toast.success(`已邀请 ${sent.length} 人`);
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader><DialogTitle>邀请成员</DialogTitle></DialogHeader>
      <Field label="管理员"><AdminPicker multiple value={adminIds} onChange={setAdminIds} placeholder="搜索姓名、账号" /></Field>
      <Field label={needDept ? "部门" : "部门（可选）"}>
        <DeptPicker permission="org:member:invite" value={deptIds} onChange={setDeptIds} placeholder="选择部门" />
      </Field>
      {can("org:member:role") ? (
        <Field label="组织角色" htmlFor="invite-role"><RoleSelect id="invite-role" value={orgRole} onChange={setOrgRole} /></Field>
      ) : null}
      {leaderAllowed ? (
        <div className="flex items-center justify-between rounded-xl border bg-card px-3 py-2.5">
          <Label htmlFor="invite-leader">部门负责人</Label>
          <Switch id="invite-leader" checked={isLeader} onCheckedChange={setIsLeader} />
        </div>
      ) : null}
      <Field label="附言（可选）" htmlFor="invite-message">
        <Textarea id="invite-message" rows={3} maxLength={500} value={message} onChange={(e) => setMessage(e.target.value)} />
      </Field>
      <DialogFooter className="sm:items-center">
        <span className="mr-auto text-xs text-muted-foreground tabular-nums">{org.rules.inviteExpireDays} 天内有效</span>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!valid || invite.isPending}>
          {invite.isPending ? <Loader2 className="animate-spin" /> : null}
          {adminIds.length > 1 ? `邀请 ${adminIds.length} 人` : "邀请"}
        </Button>
      </DialogFooter>
    </form>
  );
}
