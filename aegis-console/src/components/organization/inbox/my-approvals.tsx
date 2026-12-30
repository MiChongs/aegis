"use client";

import { useState } from "react";
import { Check, CircleAlert, CircleCheck, Loader2, Stamp, Undo2, X } from "lucide-react";
import { toast } from "sonner";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import type { ApprovalInstance } from "@/lib/api/organization";
import { useDecideApprovalMutation, useMyApprovalsQuery, useWithdrawApprovalMutation } from "@/lib/org-hooks";
import { APPROVAL_PLACEHOLDER, ApprovalList } from "../approvals/approval-list";
import { ApprovalSheet } from "../approvals/approval-sheet";
import { ConfirmDialog, EmptyState, toastError } from "../org-kit";
import { Loadable, LoadError, Pager, Panel, Toolbar } from "../section-kit";
import { DecisionDialog, type Decision } from "./decision-dialog";
import type { InboxParams, SetInboxParams } from "./inbox-view";

const BOXES = [
  { value: "pending", label: "待我审批" },
  { value: "submitted", label: "我发起的" },
  { value: "handled", label: "我处理过的" },
] as const;
type Box = (typeof BOXES)[number]["value"];
type Outcome = { instance: ApprovalInstance; error?: string }[];

export function MyApprovals({ params, setParams }: { params: InboxParams; setParams: SetInboxParams }) {
  const box: Box = BOXES.find((b) => b.value === params.box)?.value ?? "pending";
  const query = useMyApprovalsQuery({ box, page: Math.max(params.page, 1), limit: 20 });
  const decide = useDecideApprovalMutation();
  const withdraw = useWithdrawApprovalMutation();
  const [opened, setOpened] = useState<ApprovalInstance | null>(null);
  const [decision, setDecision] = useState<Decision | null>(null);
  const [withdrawing, setWithdrawing] = useState<ApprovalInstance | null>(null);
  const [batch, setBatch] = useState<{ total: number; done: number } | null>(null);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const scope = `${box}:${params.page}`;
  const [selection, setSelection] = useState<{ scope: string; ids: string[] }>({ scope, ids: [] });

  const items = query.isLoading ? APPROVAL_PLACEHOLDER : query.data?.items ?? [];
  const current = opened ? query.data?.items.find((i) => i.id === opened.id) ?? opened : null;
  const selected = selection.scope === scope ? items.filter((i) => selection.ids.includes(i.id)) : [];
  const selectable = box === "pending" && !query.isLoading;
  const setIds = (ids: string[]) => setSelection({ scope, ids });

  const submitDecision = async (comment: string) => {
    if (!decision) return;
    try {
      const next = await decide.mutateAsync({ instanceId: decision.instance.id, action: decision.action, comment: comment || undefined });
      if (next.executeStatus === "failed") toast.error(next.executeError || "已通过，执行失败");
      else toast.success(decision.action === "approved" ? "已通过" : "已驳回");
      setDecision(null);
      setOpened(null);
    } catch (error) {
      toastError(error);
    }
  };

  // 没有批量接口：逐条提交，一条失败不影响后面的，结束后统一列出
  const approveAll = async () => {
    const results: Outcome = [];
    setBatch({ total: selected.length, done: 0 });
    for (const instance of selected) {
      try {
        const next = await decide.mutateAsync({ instanceId: instance.id, action: "approved" });
        results.push({ instance, error: next.executeStatus === "failed" ? next.executeError || "执行失败" : undefined });
      } catch (error) {
        results.push({ instance, error: error instanceof Error && error.message ? error.message : "操作失败" });
      }
      setBatch({ total: selected.length, done: results.length });
    }
    setBatch(null);
    setIds([]);
    if (results.some((r) => r.error)) setOutcome(results);
    else toast.success(`已通过 ${results.length} 条`);
  };

  const doWithdraw = async () => {
    if (!withdrawing) return;
    try {
      await withdraw.mutateAsync(withdrawing.id);
      toast.success("已撤回");
      setWithdrawing(null);
      setOpened(null);
    } catch (error) {
      toastError(error);
    }
  };

  const actionsFor = (item: ApprovalInstance, size: "xs" | "sm") => {
    if (item.status !== "pending") return null;
    if (box === "pending") {
      return (
        <span className="flex items-center gap-1.5">
          <Button size={size} variant="outline" disabled={batch !== null} onClick={() => setDecision({ instance: item, action: "rejected" })}><X />驳回</Button>
          <Button size={size} disabled={batch !== null} onClick={() => setDecision({ instance: item, action: "approved" })}><Check />通过</Button>
        </span>
      );
    }
    if (box === "submitted") return <Button size={size} variant="outline" onClick={() => setWithdrawing(item)}><Undo2 />撤回</Button>;
    return null;
  };

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <Segmented
          ariaLabel="审批范围"
          value={box}
          onChange={(next) => setParams({ box: next === "pending" ? null : next, page: null })}
          options={BOXES}
        />
        {selectable && items.length > 0 ? (
          <>
            <Label className="flex h-8 cursor-pointer items-center gap-2 text-xs font-normal">
              <Checkbox
                checked={selected.length === items.length ? true : selected.length > 0 ? "indeterminate" : false}
                disabled={batch !== null}
                onCheckedChange={(on) => setIds(on === true ? items.map((i) => i.id) : [])}
              />
              全选本页
            </Label>
            <Button size="sm" className="ml-auto tabular-nums" disabled={selected.length === 0 || batch !== null} onClick={approveAll}>
              {batch ? <Loader2 className="animate-spin" /> : <Check />}
              {batch ? `${batch.done}/${batch.total}` : `批量通过${selected.length ? ` ${selected.length}` : ""}`}
            </Button>
          </>
        ) : null}
      </Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : items.length === 0 ? <Panel><EmptyState icon={Stamp} title={box === "pending" ? "暂无待办" : "暂无审批"} /></Panel>
          : (
            <Loadable loading={query.isLoading}>
              <ApprovalList
                showOrg
                items={items}
                stale={query.isPlaceholderData}
                onOpen={setOpened}
                selection={selectable && batch === null ? { ids: selected.map((i) => i.id), onChange: setIds } : undefined}
                actions={(item) => actionsFor(item, "xs")}
              />
            </Loadable>
          )}
      <Pager page={query.data} onPage={(page) => setParams({ page })} />

      <ApprovalSheet showOrg instance={current} actions={current ? actionsFor(current, "sm") : null} onClose={() => setOpened(null)} />
      <DecisionDialog decision={decision} pending={decide.isPending} onClose={() => setDecision(null)} onSubmit={submitDecision} />
      <ConfirmDialog
        open={withdrawing !== null}
        onOpenChange={(open) => !open && setWithdrawing(null)}
        title="撤回申请"
        description={withdrawing?.summary}
        confirmText="撤回"
        danger
        pending={withdraw.isPending}
        onConfirm={doWithdraw}
      />
      <Dialog open={outcome !== null} onOpenChange={(open) => !open && setOutcome(null)}>
        <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="tabular-nums">通过 {outcome?.filter((r) => !r.error).length ?? 0}，失败 {outcome?.filter((r) => r.error).length ?? 0}</DialogTitle>
          </DialogHeader>
          <ul className="max-h-80 divide-y overflow-y-auto rounded-xl border">
            {outcome?.map(({ instance, error }) => (
              <li key={instance.id} className="flex items-start gap-2.5 px-3 py-2.5 text-sm">
                {error ? <CircleAlert className="mt-0.5 size-4 shrink-0 text-red-600 dark:text-red-400" /> : <CircleCheck className="mt-0.5 size-4 shrink-0 text-emerald-600 dark:text-emerald-400" />}
                <span className="grid min-w-0 gap-0.5">
                  <span className="break-words">{instance.summary}</span>
                  {error ? <span className="text-xs break-words text-red-600 dark:text-red-400">{error}</span> : null}
                </span>
              </li>
            ))}
          </ul>
          <DialogFooter><Button onClick={() => setOutcome(null)}>完成</Button></DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
