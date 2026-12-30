"use client";

import { useState } from "react";
import { Building2, Loader2, Plus, Star, X } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { DeptRef, OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useAssignMemberDepartmentsMutation, useRemoveDepartmentMemberMutation, useUpdateOrgMemberMutation } from "@/lib/org-hooks";
import { ConfirmDialog, DeptPicker, EmptyState, gatedToast, toastError } from "../org-kit";
import { Panel } from "../section-kit";

// 逐个加入、移出、设主部门，不做整组替换：只管得到部分部门的人，不能动他看不到的那些归属。

export function MemberDepartmentsTab({ member }: { member: OrgMember }) {
  const { orgId, can, canInDept, writable } = useOrg();
  const assign = useAssignMemberDepartmentsMutation(orgId);
  const leave = useRemoveDepartmentMemberMutation(orgId);
  const update = useUpdateOrgMemberMutation(orgId);
  const [picked, setPicked] = useState<string[]>([]);
  const [leaving, setLeaving] = useState<DeptRef | null>(null);
  const editable = writable && member.status !== "left";
  const primaryId = member.primaryDept?.id;

  const join = async () => {
    try {
      await assign.mutateAsync({ adminId: member.adminId, deptIds: picked, primaryDeptId: primaryId ? undefined : picked[0], replace: false });
      toast.success("已加入部门");
      setPicked([]);
    } catch (error) {
      toastError(error);
    }
  };
  const setPrimary = async (dept: DeptRef) => {
    try {
      gatedToast(await update.mutateAsync({ adminId: member.adminId, primaryDeptId: dept.id }), "已设为主部门");
    } catch (error) {
      toastError(error);
    }
  };
  const doLeave = async () => {
    if (!leaving) return;
    try {
      await leave.mutateAsync({ deptId: leaving.id, adminId: member.adminId });
      toast.success("已移出部门");
      setLeaving(null);
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <div className="grid gap-4">
      {editable && can("org:member:write") ? (
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <DeptPicker
              multiple permission="org:member:write" value={picked} onChange={setPicked}
              excludeIds={member.departments.map((d) => d.id)} placeholder="加入部门"
            />
          </div>
          <Button disabled={!picked.length || assign.isPending} onClick={join}>
            {assign.isPending ? <Loader2 className="animate-spin" /> : <Plus />}
            加入
          </Button>
        </div>
      ) : null}
      <Panel>
        {member.departments.length === 0 ? <EmptyState icon={Building2} title="暂无部门" /> : (
          <ul className="divide-y">
            {member.departments.map((dept) => {
              const mine = editable && canInDept("org:member:write", dept.id);
              return (
                <li key={dept.id} className="flex items-center gap-3 px-4 py-3">
                  <Building2 className="size-4 shrink-0 text-muted-foreground" />
                  <div className="grid min-w-0 flex-1">
                    <span className="flex items-center gap-1.5">
                      <span className="truncate text-sm font-medium">{dept.name}</span>
                      {dept.id === primaryId ? <Badge variant="success" size="sm">主部门</Badge> : null}
                      {dept.isLeader ? <Badge variant="info" size="sm">负责人</Badge> : null}
                    </span>
                    {dept.fullName && dept.fullName !== dept.name ? (
                      <span className="truncate text-xs text-muted-foreground">{dept.fullName}</span>
                    ) : null}
                  </div>
                  {mine && dept.id !== primaryId ? (
                    <Button size="xs" variant="ghost" disabled={update.isPending} onClick={() => setPrimary(dept)}>
                      <Star />
                      设为主部门
                    </Button>
                  ) : null}
                  {mine ? (
                    <Button size="icon-xs" variant="ghost" aria-label={`移出 ${dept.name}`} onClick={() => setLeaving(dept)}><X /></Button>
                  ) : null}
                </li>
              );
            })}
          </ul>
        )}
      </Panel>
      <ConfirmDialog
        open={leaving !== null}
        onOpenChange={(open) => !open && setLeaving(null)}
        title={`移出「${leaving?.name ?? ""}」`}
        description="其在该部门的岗位与汇报关系一并清除。"
        confirmText="移出"
        danger
        pending={leave.isPending}
        onConfirm={doLeave}
      />
    </div>
  );
}
