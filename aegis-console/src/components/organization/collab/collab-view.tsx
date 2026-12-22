"use client";

import { useState } from "react";
import { Building2, Handshake, Pencil, Plus, Trash2, UsersRound } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { CollaborationGroup } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useCollabGroupsQuery, useDeleteCollabGroupMutation } from "@/lib/org-hooks";
import { ConfirmDialog, EmptyState, toastError } from "../org-kit";
import { allPermissions } from "../roles/permission-meta";
import { Loadable, LoadError, Panel, SearchInput, SectionPage, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import { CollabDialog } from "./collab-dialog";

const PLACEHOLDER: CollaborationGroup[] = placeholders(3, (i) => ({
  id: `p-${i}`, orgId: "", name: "协作组名称", description: "协作组说明文字", memberCount: 1, createdAt: "",
  departments: [{ id: "a", name: "部门名称" }, { id: "b", name: "部门名称" }], permissions: [],
}));

const SHOWN_PERMISSIONS = 4;

export function CollabView() {
  return <SectionPage title="协作组"><Content /></SectionPage>;
}

function Content() {
  const { orgId, canWide, writable } = useOrg();
  const query = useCollabGroupsQuery(orgId);
  const remove = useDeleteCollabGroupMutation(orgId);
  const [keyword, setKeyword] = useState("");
  const [editing, setEditing] = useState<{ group: CollaborationGroup | null } | null>(null);
  const [deleting, setDeleting] = useState<CollaborationGroup | null>(null);
  const canWrite = writable && canWide("org:collab:write");
  const text = keyword.toLowerCase();
  const groups = (query.isLoading ? PLACEHOLDER : query.data ?? [])
    .filter((g) => !text || g.name.toLowerCase().includes(text) || g.departments.some((d) => d.name.toLowerCase().includes(text)));

  const doDelete = async () => {
    if (!deleting) return;
    try {
      await remove.mutateAsync(deleting.id);
      toast.success("已删除");
      setDeleting(null);
    } catch (error) {
      toastError(error);
    }
  };
  const create = canWrite ? <Button size="sm" onClick={() => setEditing({ group: null })}><Plus />新建协作组</Button> : null;

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <SearchInput value={keyword} onChange={setKeyword} placeholder="名称、部门" />
        <div className="ml-auto">{create}</div>
      </Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : groups.length === 0 ? <Panel><EmptyState icon={Handshake} title="暂无协作组" action={keyword ? undefined : create} /></Panel>
          : (
            <Loadable loading={query.isLoading}>
              <ul className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
                {groups.map((g) => (
                  <GroupCard
                    key={g.id}
                    group={g}
                    onEdit={canWrite ? () => setEditing({ group: g }) : undefined}
                    onDelete={canWrite ? () => setDeleting(g) : undefined}
                  />
                ))}
              </ul>
            </Loadable>
          )}
      <CollabDialog target={editing} onClose={() => setEditing(null)} />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`删除协作组「${deleting?.name ?? ""}」`}
        description="组内部门之间的协作权限立即失效。"
        confirmText="删除"
        danger
        pending={remove.isPending}
        onConfirm={doDelete}
      />
    </div>
  );
}

function GroupCard({ group, onEdit, onDelete }: { group: CollaborationGroup; onEdit?: () => void; onDelete?: () => void }) {
  const { meta } = useOrgMeta();
  const names = new Map(allPermissions(meta).map((p) => [p.code, p.name]));
  const rest = group.permissions.length - SHOWN_PERMISSIONS;
  return (
    <li className="flex min-w-0 flex-col gap-3 rounded-2xl border bg-card p-4">
      <div className="flex items-start gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-teal-500/12 text-teal-700 dark:text-teal-300"><Handshake className="size-4.5" /></span>
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h3 className="truncate text-sm font-semibold">{group.name}</h3>
          <span className="inline-flex items-center gap-1 text-xs text-muted-foreground tabular-nums"><UsersRound className="size-3" />{group.memberCount} 人</span>
        </div>
        {onEdit ? <Button size="icon-xs" variant="ghost" aria-label={`编辑 ${group.name}`} onClick={onEdit}><Pencil /></Button> : null}
        {onDelete ? <Button size="icon-xs" variant="ghost" className="hover:text-destructive" aria-label={`删除 ${group.name}`} onClick={onDelete}><Trash2 /></Button> : null}
      </div>
      {group.description ? <p className="line-clamp-2 text-xs break-words text-muted-foreground">{group.description}</p> : null}
      <div className="flex flex-wrap gap-1.5">
        {group.departments.map((d) => (
          <span key={d.id} title={d.fullName} className="inline-flex h-7 max-w-full items-center gap-1.5 rounded-lg border px-2 text-xs">
            <Building2 className="size-3 shrink-0 text-muted-foreground" />
            <span className="truncate">{d.name}</span>
            {d.memberCount !== undefined ? <span className="text-muted-foreground tabular-nums">{d.memberCount}</span> : null}
          </span>
        ))}
      </div>
      <div className="mt-auto flex flex-wrap gap-1 border-t pt-3">
        {group.permissions.length === 0 ? <span className="text-xs text-muted-foreground">暂无权限</span> : null}
        {group.permissions.slice(0, SHOWN_PERMISSIONS).map((code) => <Badge key={code} variant="secondary" size="sm">{names.get(code) ?? code}</Badge>)}
        {rest > 0 ? (
          <Badge variant="outline" size="sm" title={group.permissions.slice(SHOWN_PERMISSIONS).map((c) => names.get(c) ?? c).join("、")}>+{rest}</Badge>
        ) : null}
      </div>
    </li>
  );
}
