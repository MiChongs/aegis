"use client";

import { useState, type ReactNode } from "react";
import { ListChecks, Pencil, Plus, Stamp, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import type { ApprovalChain, ApprovalTrigger } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useApprovalChainsQuery, useDeleteApprovalChainMutation, useUpdateApprovalChainMutation } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { ConfirmDialog, toastError } from "../org-kit";
import { Loadable, LoadError, Panel, Toolbar, placeholders, useOrgMeta } from "../section-kit";
import { FlowStrip, TRIGGER_ICON } from "./approval-kit";
import { FlowEditorSheet } from "./flow-editor-sheet";

const PLACEHOLDER_TRIGGERS = placeholders(6, (i) => ({ value: `p-${i}`, label: "触发场景" }));

export type FlowTarget = { trigger: ApprovalTrigger; label: string; chain: ApprovalChain | null };

export function FlowsPanel({ tabs, onRecords }: { tabs: ReactNode; onRecords: (trigger: string) => void }) {
  const { orgId, canWide, writable } = useOrg();
  const { meta, options } = useOrgMeta();
  const query = useApprovalChainsQuery(orgId);
  const update = useUpdateApprovalChainMutation(orgId);
  const remove = useDeleteApprovalChainMutation(orgId);
  const [editing, setEditing] = useState<FlowTarget | null>(null);
  const [deleting, setDeleting] = useState<ApprovalChain | null>(null);
  const canManage = writable && canWide("org:approval:manage");
  const loading = query.isLoading || !meta;
  const triggers = loading ? PLACEHOLDER_TRIGGERS : options("approvalTriggers");

  const toggle = async (chain: ApprovalChain, isActive: boolean) => {
    try {
      await update.mutateAsync({ chainId: chain.id, isActive });
      toast.success(isActive ? "已启用" : "已停用");
    } catch (error) {
      toastError(error);
    }
  };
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

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>{tabs}</Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} /> : (
        <Loadable loading={loading}>
          <div className="grid gap-4 xl:grid-cols-2">
            {triggers.map((t) => {
              const trigger = t.value as ApprovalTrigger;
              const chains = (query.data ?? []).filter((c) => c.triggerType === trigger);
              const Icon = TRIGGER_ICON[trigger] ?? Stamp;
              const active = chains.some((c) => c.isActive);
              return (
                <Panel key={t.value} className="flex flex-col">
                  <header className="flex items-center gap-3 px-4 pt-4 pb-3">
                    <span className={cn("grid size-9 shrink-0 place-items-center rounded-xl", active ? "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400" : "bg-muted text-muted-foreground")}>
                      <Icon className="size-4.5" />
                    </span>
                    <div className="grid min-w-0 flex-1">
                      <h3 className="truncate text-sm font-semibold">{t.label}</h3>
                      <span className="text-xs text-muted-foreground">{active ? "需要审批" : "直接生效"}</span>
                    </div>
                    <Button size="icon-sm" variant="ghost" aria-label={`${t.label}的审批记录`} title="审批记录" onClick={() => onRecords(t.value)}><ListChecks /></Button>
                    {chains.length === 0 && canManage ? (
                      <Button size="sm" variant="outline" onClick={() => setEditing({ trigger, label: t.label, chain: null })}><Plus />配置</Button>
                    ) : null}
                  </header>
                  {chains.length === 0 ? (
                    <div className="mx-4 mb-4 grid min-h-16 place-items-center rounded-xl border border-dashed text-xs text-muted-foreground">暂无流程</div>
                  ) : chains.map((chain) => (
                    <div key={chain.id} className="mx-4 mb-4 grid gap-3 rounded-xl border p-3">
                      <div className="flex items-center gap-1.5">
                        <span className="min-w-0 flex-1 truncate text-sm font-medium">{chain.name}</span>
                        {canManage ? (
                          <>
                            <Button size="icon-xs" variant="ghost" aria-label={`编辑 ${chain.name}`} onClick={() => setEditing({ trigger, label: t.label, chain })}><Pencil /></Button>
                            <Button size="icon-xs" variant="ghost" className="hover:text-destructive" aria-label={`删除 ${chain.name}`} onClick={() => setDeleting(chain)}><Trash2 /></Button>
                          </>
                        ) : null}
                        <Switch
                          aria-label={`启用 ${chain.name}`}
                          checked={chain.isActive}
                          disabled={!canManage || (update.isPending && update.variables?.chainId === chain.id)}
                          onCheckedChange={(on) => toggle(chain, on)}
                        />
                      </div>
                      <FlowStrip steps={chain.steps} muted={!chain.isActive} />
                    </div>
                  ))}
                </Panel>
              );
            })}
          </div>
        </Loadable>
      )}
      <FlowEditorSheet target={editing} onClose={() => setEditing(null)} />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`删除流程「${deleting?.name ?? ""}」`}
        description="之后的操作直接生效，进行中的审批不受影响。"
        confirmText="删除"
        danger
        pending={remove.isPending}
        onConfirm={doDelete}
      />
    </div>
  );
}
