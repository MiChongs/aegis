"use client";

import { useState } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import type { OrgRole } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useCreateOrgRoleMutation } from "@/lib/org-hooks";
import { PermissionTree, toastError } from "../org-kit";
import { Field, useOrgMeta } from "../section-kit";
import { expandPermissions } from "./permission-meta";
import { useGrantablePermissions } from "./use-grantable-permissions";

export type RoleSource = { name: string; description: string; permissions: string[] };

type Props = {
  target: { source?: RoleSource } | null;
  roles: OrgRole[];
  onClose: () => void;
  onCreated: (roleId: string) => void;
};

export function CreateRoleDialog({ target, ...rest }: Props) {
  return (
    <Dialog open={target !== null} onOpenChange={(open) => !open && rest.onClose()}>
      <DialogContent className="flex max-h-[90svh] flex-col gap-0 p-0 sm:max-w-3xl" aria-describedby={undefined}>
        {target ? <CreateForm source={target.source} {...rest} /> : null}
      </DialogContent>
    </Dialog>
  );
}

const BLANK = "blank";
const COPIED = "copied";

function CreateForm({ source, roles, onClose, onCreated }: Omit<Props, "target"> & { source?: RoleSource }) {
  const { orgId } = useOrg();
  const { meta } = useOrgMeta();
  const create = useCreateOrgRoleMutation(orgId);
  const allowed = useGrantablePermissions();
  // 起点里自己没有的权限带不进来，服务端也会拒绝
  const usable = (codes: string[]) => {
    const mine = new Set(allowed);
    return expandPermissions(meta, codes).filter((code) => mine.has(code));
  };
  const [from, setFrom] = useState(source ? COPIED : BLANK);
  const [name, setName] = useState(source?.name ?? "");
  const [description, setDescription] = useState(source?.description ?? "");
  const [permissions, setPermissions] = useState<string[]>(() => usable(source?.permissions ?? []));
  const [isDefault, setIsDefault] = useState(false);

  const pick = (key: string) => {
    setFrom(key);
    const [kind, id] = [key.slice(0, key.indexOf(":")), key.slice(key.indexOf(":") + 1)];
    if (key === BLANK) setPermissions([]);
    else if (key === COPIED) setPermissions(usable(source?.permissions ?? []));
    else if (kind === "preset") {
      const preset = meta?.rolePresets.find((p) => p.key === id);
      if (!preset) return;
      setPermissions(usable(preset.permissions));
      if (!name.trim()) setName(preset.name);
      if (!description.trim()) setDescription(preset.description);
    } else if (kind === "builtin") setPermissions(usable(meta?.rolePermissions[id] ?? []));
    else setPermissions(usable(roles.find((r) => r.id === id)?.permissions ?? []));
  };

  const submit = async () => {
    if (!name.trim() || create.isPending) return;
    try {
      const role = await create.mutateAsync({ name: name.trim(), description: description.trim(), permissions, isDefault });
      toast.success("已新建");
      onClose();
      onCreated(role.id);
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader className="border-b p-5"><DialogTitle>新建角色</DialogTitle></DialogHeader>
      <div className="grid min-h-0 flex-1 content-start gap-4 overflow-y-auto p-5">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="起点" htmlFor="role-from">
            <Select value={from} onValueChange={pick}>
              <SelectTrigger id="role-from" className="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>
                {source ? <SelectItem value={COPIED}>{source.name}</SelectItem> : null}
                <SelectItem value={BLANK}>空白</SelectItem>
                {meta?.rolePresets.length ? (
                  <SelectGroup>
                    <SelectLabel>预设</SelectLabel>
                    {meta.rolePresets.map((p) => <SelectItem key={p.key} value={`preset:${p.key}`}>{p.name}</SelectItem>)}
                  </SelectGroup>
                ) : null}
                <SelectGroup>
                  <SelectLabel>内置角色</SelectLabel>
                  {meta?.builtinRoles.map((r) => <SelectItem key={r.key} value={`builtin:${r.key}`}>{r.name}</SelectItem>)}
                </SelectGroup>
                {roles.length ? (
                  <SelectGroup>
                    <SelectLabel>自定义角色</SelectLabel>
                    {roles.map((r) => <SelectItem key={r.id} value={`role:${r.id}`}>{r.name}</SelectItem>)}
                  </SelectGroup>
                ) : null}
              </SelectContent>
            </Select>
          </Field>
          <Field label="名称" htmlFor="new-org-role-name">
            <Input id="new-org-role-name" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label="说明" htmlFor="new-org-role-desc" className="sm:col-span-2">
            <Input id="new-org-role-desc" value={description} maxLength={200} onChange={(e) => setDescription(e.target.value)} />
          </Field>
        </div>
        <PermissionTree value={permissions} onChange={setPermissions} allowed={allowed} />
      </div>
      <DialogFooter className="border-t p-4 sm:items-center">
        <Label htmlFor="new-org-role-default" className="mr-auto flex items-center gap-2 text-sm font-normal">
          <Switch id="new-org-role-default" checked={isDefault} onCheckedChange={setIsDefault} />
          新成员默认
        </Label>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!name.trim() || create.isPending}>
          {create.isPending ? <Loader2 className="animate-spin" /> : null}
          新建
        </Button>
      </DialogFooter>
    </form>
  );
}
