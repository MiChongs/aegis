"use client";

import { useState } from "react";
import { Loader2, MoreHorizontal, Pencil, Plus, Trash2, UsersRound } from "lucide-react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import type { ReleaseAudience } from "@/lib/api/types";
import { useDeleteReleaseAudienceMutation, useReleaseAudiencesQuery, useReleaseRuleCatalogQuery, useSaveReleaseAudienceMutation } from "@/lib/release-hooks";
import { countConditions, describeRule, emptyRule, pruneRule, RuleBuilder, ruleError } from "./release-rule-builder";
import { Blank, errorText, RELEASE_PERMISSIONS } from "./release-shared";

export function ReleaseAudiences({ appKey, can }: { appKey: string; can: (permission: string) => boolean }) {
  const query = useReleaseAudiencesQuery(appKey);
  const catalog = useReleaseRuleCatalogQuery(appKey);
  const [editing, setEditing] = useState<{ item: ReleaseAudience | null } | null>(null);
  const [removing, setRemoving] = useState<ReleaseAudience | null>(null);
  const remove = useDeleteReleaseAudienceMutation(appKey);
  const canWrite = can(RELEASE_PERMISSIONS.write);
  const items = query.data ?? [];

  if (query.isPending) return <Skeleton className="h-48 rounded-xl" />;
  if (query.isError) return <Blank>{errorText(query.error, "加载失败")}</Blank>;
  return (
    <div className="space-y-4">
      {canWrite && items.length ? (
        <div className="flex justify-end">
          <Button size="sm" onClick={() => setEditing({ item: null })}>
            <Plus className="size-3.5" />
            新建人群
          </Button>
        </div>
      ) : null}
      {items.length === 0 ? (
        <div className="flex flex-col items-center gap-3 rounded-xl border bg-card py-16 text-sm text-muted-foreground">
          <UsersRound className="size-8 opacity-40" />
          暂无人群
          {canWrite ? (
            <Button size="sm" onClick={() => setEditing({ item: null })}>
              <Plus className="size-3.5" />
              新建人群
            </Button>
          ) : null}
        </div>
      ) : (
        <ul className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
          {items.map((item) => (
            <li key={item.id} className="flex flex-col gap-3 rounded-xl border bg-card p-4">
              <div className="flex items-start gap-3">
                <div className="min-w-0 flex-1">
                  <h3 className="truncate font-medium">{item.name}</h3>
                  {item.description ? <p className="truncate text-xs text-muted-foreground">{item.description}</p> : null}
                </div>
                {canWrite ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button size="icon" variant="ghost" className="-mr-1 -mt-1 size-8" aria-label={`${item.name} 的操作`}>
                        <MoreHorizontal className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => setEditing({ item })}>
                        <Pencil className="size-4" />
                        编辑
                      </DropdownMenuItem>
                      <DropdownMenuItem variant="destructive" disabled={item.usedBy > 0} onSelect={() => setRemoving(item)}>
                        <Trash2 className="size-4" />
                        {item.usedBy > 0 ? "使用中，不能删除" : "删除"}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : null}
              </div>
              <p className="line-clamp-3 flex-1 text-sm text-foreground/80">{describeRule(item.rule, catalog.data)}</p>
              <div className="flex gap-4 border-t pt-3 text-xs text-muted-foreground">
                <span>{countConditions(item.rule)} 个条件</span>
                <span>{item.usedBy} 个版本使用</span>
              </div>
            </li>
          ))}
        </ul>
      )}
      {editing ? <AudienceDialog appKey={appKey} item={editing.item} onClose={() => setEditing(null)} /> : null}
      <AlertDialog open={removing !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除「{removing?.name}」？</AlertDialogTitle>
            <AlertDialogDescription>删除后无法恢复。</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() =>
                removing &&
                remove.mutate(removing.id, {
                  onSuccess: () => toast.success("已删除"),
                  onError: (error) => toast.error(errorText(error, "删除失败"))
                })
              }
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function AudienceDialog({ appKey, item, onClose }: { appKey: string; item: ReleaseAudience | null; onClose: () => void }) {
  const save = useSaveReleaseAudienceMutation(appKey);
  const [name, setName] = useState(item?.name ?? "");
  const [description, setDescription] = useState(item?.description ?? "");
  const [rule, setRule] = useState(item?.rule ?? emptyRule());
  const submit = async () => {
    const pruned = pruneRule(rule);
    const issue = !name.trim() ? "填写人群名称" : !pruned ? "至少添加一个条件" : ruleError(pruned);
    if (issue || !pruned) return toast.error(issue);
    try {
      await save.mutateAsync({ id: item?.id ?? null, name: name.trim(), description: description.trim(), rule: pruned });
      toast.success("人群已保存");
      onClose();
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  };
  return (
    <Dialog open onOpenChange={(open) => !open && !save.isPending && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{item ? "编辑人群" : "新建人群"}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="audience-name">名称</Label>
            <Input id="audience-name" maxLength={60} value={name} onChange={(event) => setName(event.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="audience-description">备注</Label>
            <Input id="audience-description" maxLength={200} placeholder="选填" value={description} onChange={(event) => setDescription(event.target.value)} />
          </div>
        </div>
        <RuleBuilder appKey={appKey} value={rule} onChange={setRule} />
        <DialogFooter>
          <Button size="sm" variant="outline" disabled={save.isPending} onClick={onClose}>
            取消
          </Button>
          <Button size="sm" disabled={save.isPending} onClick={() => void submit()}>
            {save.isPending ? <Loader2 className="size-3.5 animate-spin" /> : null}
            保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
