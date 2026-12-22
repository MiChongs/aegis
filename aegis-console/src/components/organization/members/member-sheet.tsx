"use client";

import { useState } from "react";
import { CirclePause, CirclePlay, UserMinus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Sheet, SheetContent, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { OrgMember } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgMemberQuery, useRemoveOrgMemberMutation, useUpdateOrgMemberMutation } from "@/lib/org-hooks";
import { CodeChip, ConfirmDialog, PersonAvatar, RoleBadge, gatedToast, toastError } from "../org-kit";
import { Loadable, LoadError, useMemberGate } from "../section-kit";
import { MemberAccessTab } from "./member-access-tab";
import { MemberDepartmentsTab } from "./member-departments-tab";
import { MemberProfileTab } from "./member-profile-tab";
import { MemberRolesTab } from "./member-roles-tab";
import { MemberStatus } from "./member-table";

const PLACEHOLDER: OrgMember = {
  id: "", orgId: "", adminId: 0, account: "account-name", displayName: "成员姓名", email: "name@example.com", avatar: "",
  orgRole: "member", departments: [], roles: [], employeeNo: "EMP-0001", title: "", status: "active", joinedAt: "2026-01-01T00:00:00Z",
};

/** 成员详情抽屉：资料、部门、自定义角色与权限解释 */
export function MemberSheet({ adminId, onClose }: { adminId: number | null; onClose: () => void }) {
  return (
    <Sheet open={adminId !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-xl" aria-describedby={undefined}>
        {adminId !== null ? <Body key={adminId} adminId={adminId} onClose={onClose} /> : null}
      </SheetContent>
    </Sheet>
  );
}

function Body({ adminId, onClose }: { adminId: number; onClose: () => void }) {
  const { orgId, can } = useOrg();
  const query = useOrgMemberQuery(orgId, adminId);
  const member = query.data ?? PLACEHOLDER;
  const loading = !query.data;

  if (query.error && !query.data) {
    return (
      <div className="p-4 pt-14">
        <SheetTitle className="sr-only">成员详情</SheetTitle>
        <LoadError error={query.error} onRetry={() => query.refetch()} />
      </div>
    );
  }

  return (
    <>
      <SheetHeader className="border-b p-5 pr-14">
        <SheetTitle className="sr-only">{loading ? "成员详情" : member.displayName || member.account}</SheetTitle>
        <Loadable loading={loading}>
          <div className="flex items-center gap-4">
            <PersonAvatar size="lg" name={member.displayName || member.account} avatar={member.avatar} />
            <div className="grid min-w-0 gap-1">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <span className="truncate text-base font-semibold">{member.displayName || member.account}</span>
                <RoleBadge role={member.orgRole} />
                <MemberStatus status={member.status} />
              </div>
              <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <span className="truncate">{member.account}</span>
                {member.employeeNo ? <CodeChip code={member.employeeNo} /> : null}
              </div>
            </div>
          </div>
        </Loadable>
      </SheetHeader>

      <Tabs defaultValue="profile" className="min-h-0 flex-1 gap-0">
        <div className="border-b px-5 py-2">
          <TabsList className="w-full">
            <TabsTrigger value="profile">资料</TabsTrigger>
            <TabsTrigger value="departments">部门</TabsTrigger>
            <TabsTrigger value="roles">自定义角色</TabsTrigger>
            {can("org:role:read") ? <TabsTrigger value="access">权限</TabsTrigger> : null}
          </TabsList>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-5">
          <TabsContent value="profile">
            <Loadable loading={loading}><MemberProfileTab key={member.id} member={member} /></Loadable>
          </TabsContent>
          <TabsContent value="departments">
            <Loadable loading={loading}><MemberDepartmentsTab member={member} /></Loadable>
          </TabsContent>
          <TabsContent value="roles">
            <Loadable loading={loading}><MemberRolesTab member={member} /></Loadable>
          </TabsContent>
          <TabsContent value="access"><MemberAccessTab adminId={adminId} /></TabsContent>
        </div>
      </Tabs>

      {loading ? null : <Actions member={member} onRemoved={onClose} />}
    </>
  );
}

function Actions({ member, onRemoved }: { member: OrgMember; onRemoved: () => void }) {
  const { orgId } = useOrg();
  const gate = useMemberGate();
  const update = useUpdateOrgMemberMutation(orgId);
  const remove = useRemoveOrgMemberMutation(orgId);
  const [confirm, setConfirm] = useState<"suspend" | "remove" | null>(null);
  const canStatus = gate.manage(member, "org:member:write");
  const canRemove = gate.manage(member, "org:member:remove");
  if (!canStatus && !canRemove) return null;
  const name = member.displayName || member.account;

  const setStatus = async (status: "active" | "suspended") => {
    try {
      gatedToast(await update.mutateAsync({ adminId: member.adminId, status }), status === "active" ? "已恢复" : "已停用");
      setConfirm(null);
    } catch (error) {
      toastError(error);
    }
  };
  const doRemove = async () => {
    try {
      gatedToast(await remove.mutateAsync(member.adminId), "已移除");
      setConfirm(null);
      onRemoved();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <SheetFooter className="flex-row justify-end border-t px-5 py-3">
      {canRemove ? (
        <Button size="sm" variant="ghost" className="text-destructive hover:text-destructive" onClick={() => setConfirm("remove")}>
          <UserMinus />
          移除
        </Button>
      ) : null}
      {canStatus && member.status === "active" ? (
        <Button size="sm" variant="outline" onClick={() => setConfirm("suspend")}><CirclePause />停用</Button>
      ) : null}
      {canStatus && member.status === "suspended" ? (
        <Button size="sm" disabled={update.isPending} onClick={() => setStatus("active")}><CirclePlay />恢复</Button>
      ) : null}
      <ConfirmDialog
        open={confirm !== null}
        onOpenChange={(open) => !open && setConfirm(null)}
        title={`${confirm === "remove" ? "移除" : "停用"}「${name}」`}
        description={confirm === "remove" ? "其部门、岗位与角色一并清除。" : "其在本组织内的权限立即失效。"}
        confirmText={confirm === "remove" ? "移除" : "停用"}
        danger
        pending={update.isPending || remove.isPending}
        onConfirm={() => (confirm === "remove" ? doRemove() : setStatus("suspended"))}
      />
    </SheetFooter>
  );
}
