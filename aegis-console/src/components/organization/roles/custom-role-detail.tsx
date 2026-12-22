"use client";

import { useState } from "react";
import { Copy, Ellipsis, Loader2, Star, StarOff, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { OrgRole } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useDeleteOrgRoleMutation, useUpdateOrgRoleMutation } from "@/lib/org-hooks";
import { ConfirmDialog, PermissionTree, toastError } from "../org-kit";
import { Field, Panel } from "../section-kit";
import { RoleGrants } from "./role-grants";
import { useGrantablePermissions } from "./use-grantable-permissions";

type Draft = { name: string; description: string; permissions: string[] };

export function CustomRoleDetail({ role, onCopy, onDeleted }: { role: OrgRole; onCopy?: () => void; onDeleted: () => void }) {
  const { orgId, canWide, writable } = useOrg();
  const update = useUpdateOrgRoleMutation(orgId);
  const remove = useDeleteOrgRoleMutation(orgId);
  const allowed = useGrantablePermissions();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [deleting, setDeleting] = useState(false);
  const canWrite = writable && canWide("org:role:write");

  const form: Draft = draft ?? { name: role.name, description: role.description, permissions: role.permissions };
  const patch = (next: Partial<Draft>) => setDraft({ ...form, ...next });
  const before = new Set(role.permissions);
  const after = new Set(form.permissions);
  const added = form.permissions.filter((p) => !before.has(p)).length;
  const removed = role.permissions.filter((p) => !after.has(p)).length;
  const dirty = added + removed > 0 || form.name.trim() !== role.name || form.description.trim() !== role.description;

  const save = async () => {
    try {
      await update.mutateAsync({
        roleId: role.id, name: form.name.trim(), description: form.description.trim(), permissions: form.permissions, isDefault: role.isDefault,
      });
      toast.success("已保存");
      setDraft(null);
    } catch (error) {
      toastError(error);
    }
  };
  // 只改默认标记，未保存的草稿不跟着提交
  const toggleDefault = async () => {
    try {
      await update.mutateAsync({
        roleId: role.id, name: role.name, description: role.description, permissions: role.permissions, isDefault: !role.isDefault,
      });
      toast.success(role.isDefault ? "已取消默认" : "已设为默认");
    } catch (error) {
      toastError(error);
    }
  };
  const doDelete = async () => {
    try {
      await remove.mutateAsync(role.id);
      toast.success("已删除");
      setDeleting(false);
      onDeleted();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <Panel className="overflow-visible">
      <header className="flex flex-wrap items-center gap-2 px-5 pt-4 pb-3">
        <h2 className="min-w-0 truncate text-base font-semibold">{role.name}</h2>
        {role.isDefault ? <Badge variant="success" size="sm">新成员默认</Badge> : null}
        {canWrite ? (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button size="icon-sm" variant="ghost" className="ml-auto" aria-label={`${role.name} 的操作`}><Ellipsis /></Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-40">
              <DropdownMenuItem disabled={update.isPending} onClick={toggleDefault}>
                {role.isDefault ? <StarOff /> : <Star />}
                {role.isDefault ? "取消默认" : "设为默认"}
              </DropdownMenuItem>
              {onCopy ? <DropdownMenuItem onClick={onCopy}><Copy />复制</DropdownMenuItem> : null}
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onClick={() => setDeleting(true)}><Trash2 />删除</DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null}
      </header>
      <Tabs defaultValue="permissions" className="px-5 pb-5">
        <TabsList>
          <TabsTrigger value="permissions" className="px-4">权限</TabsTrigger>
          <TabsTrigger value="grants" className="px-4 tabular-nums">授予名单 {role.memberCount}</TabsTrigger>
        </TabsList>
        <TabsContent value="permissions" className="grid gap-4 pt-2">
          {canWrite ? (
            <div className="grid gap-3 sm:grid-cols-[14rem_minmax(0,1fr)]">
              <Field label="名称" htmlFor="role-name">
                <Input id="role-name" value={form.name} maxLength={64} onChange={(e) => patch({ name: e.target.value })} />
              </Field>
              <Field label="说明" htmlFor="role-desc">
                <Input id="role-desc" value={form.description} maxLength={200} onChange={(e) => patch({ description: e.target.value })} />
              </Field>
            </div>
          ) : role.description ? <p className="text-sm text-muted-foreground">{role.description}</p> : null}
          <PermissionTree
            readOnly={!canWrite}
            value={form.permissions}
            allowed={allowed}
            onChange={canWrite ? (permissions) => patch({ permissions }) : undefined}
          />
          {dirty ? (
            <div role="status" className="sticky bottom-4 z-10 flex items-center gap-3 rounded-2xl border bg-popover p-2 pl-4 shadow-lg">
              <span className="flex min-w-0 gap-2 text-xs tabular-nums">
                未保存
                {added ? <span className="text-emerald-600 dark:text-emerald-400">+{added}</span> : null}
                {removed ? <span className="text-red-600 dark:text-red-400">−{removed}</span> : null}
              </span>
              <Button size="sm" variant="ghost" className="ml-auto" onClick={() => setDraft(null)}>撤销</Button>
              <Button size="sm" disabled={!form.name.trim() || update.isPending} onClick={save}>
                {update.isPending ? <Loader2 className="animate-spin" /> : null}
                保存
              </Button>
            </div>
          ) : null}
        </TabsContent>
        <TabsContent value="grants" className="pt-2"><RoleGrants role={role} /></TabsContent>
      </Tabs>
      <ConfirmDialog
        open={deleting}
        onOpenChange={setDeleting}
        title={`删除角色「${role.name}」`}
        description={role.memberCount ? `${role.memberCount} 位成员将失去该角色带来的权限。` : undefined}
        confirmText="删除"
        danger
        pending={remove.isPending}
        onConfirm={doDelete}
      />
    </Panel>
  );
}
