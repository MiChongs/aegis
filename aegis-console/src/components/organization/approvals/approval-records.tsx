"use client";

import { useState, type ReactNode } from "react";
import { ArrowRightLeft, Loader2, RotateCw, Stamp } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import type { ApprovalInstance } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useApprovalInstancesQuery, useReassignApprovalMutation, useRetryApprovalMutation } from "@/lib/org-hooks";
import { EmptyState, MemberPicker, toastError } from "../org-kit";
import { ClearFilters, Field, FilterSelect, Loadable, LoadError, Pager, Panel, Toolbar, useOrgMeta } from "../section-kit";
import { APPROVAL_PLACEHOLDER, ApprovalList } from "./approval-list";
import { ApprovalSheet } from "./approval-sheet";
import type { ApprovalParams, SetApprovalParams } from "./approvals-view";

export function ApprovalRecords({ tabs, params, setParams }: { tabs: ReactNode; params: ApprovalParams; setParams: SetApprovalParams }) {
  const { orgId, canWide, writable } = useOrg();
  const { options } = useOrgMeta();
  const query = useApprovalInstancesQuery(orgId, {
    status: params.status || undefined, triggerType: params.trigger || undefined, page: Math.max(params.page, 1), limit: params.limit,
  });
  const retry = useRetryApprovalMutation(orgId);
  const [opened, setOpened] = useState<ApprovalInstance | null>(null);
  const [reassigning, setReassigning] = useState(false);
  // 列表刷新后抽屉跟着变；处理完被筛掉的那一条沿用打开时的数据
  const current = opened ? query.data?.items.find((i) => i.id === opened.id) ?? opened : null;
  const canManage = writable && canWide("org:approval:manage");
  const items = query.isLoading ? APPROVAL_PLACEHOLDER : query.data?.items ?? [];

  const doRetry = async (instance: ApprovalInstance) => {
    try {
      const next = await retry.mutateAsync(instance.id);
      setOpened(next);
      if (next.executeStatus === "failed") toast.error(next.executeError || "执行失败");
      else toast.success("已重新执行");
    } catch (error) {
      toastError(error);
    }
  };

  const showRetry = canManage && current?.executeStatus === "failed";
  const showReassign = canManage && current?.status === "pending";

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        {tabs}
        <FilterSelect label="状态" all="全部状态" value={params.status} options={options("approvalStatuses")} onChange={(status) => setParams({ status, page: null })} />
        <FilterSelect label="场景" all="全部场景" value={params.trigger} options={options("approvalTriggers")} onChange={(trigger) => setParams({ trigger, page: null })} />
        <ClearFilters show={Boolean(params.status || params.trigger)} onClear={() => setParams({ status: null, trigger: null, page: null })} />
      </Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : items.length === 0 ? <Panel><EmptyState icon={Stamp} title="暂无审批" /></Panel>
          : <Loadable loading={query.isLoading}><ApprovalList items={items} stale={query.isPlaceholderData} onOpen={setOpened} /></Loadable>}
      <Pager page={query.data} onPage={(page) => setParams({ page })} onLimit={(limit) => setParams({ limit, page: null })} />

      <ApprovalSheet
        instance={current}
        onClose={() => setOpened(null)}
        actions={current && (showRetry || showReassign) ? (
          <>
            {showReassign ? <Button size="sm" variant="outline" onClick={() => setReassigning(true)}><ArrowRightLeft />转交</Button> : null}
            {showRetry ? (
              <Button size="sm" disabled={retry.isPending} onClick={() => doRetry(current)}>
                {retry.isPending ? <Loader2 className="animate-spin" /> : <RotateCw />}
                重试执行
              </Button>
            ) : null}
          </>
        ) : null}
      />
      <Dialog open={reassigning && current !== null} onOpenChange={setReassigning}>
        <DialogContent className="sm:max-w-md" aria-describedby={undefined}>
          {reassigning && current ? <ReassignForm instance={current} onClose={() => setReassigning(false)} onDone={setOpened} /> : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function ReassignForm({ instance, onClose, onDone }: {
  instance: ApprovalInstance;
  onClose: () => void;
  onDone: (instance: ApprovalInstance) => void;
}) {
  const { orgId } = useOrg();
  const reassign = useReassignApprovalMutation(orgId);
  const [ids, setIds] = useState<number[]>([]);
  const [comment, setComment] = useState("");
  const submit = async () => {
    if (!ids[0] || reassign.isPending) return;
    try {
      onDone(await reassign.mutateAsync({ instanceId: instance.id, adminId: ids[0], comment: comment.trim() || undefined }));
      toast.success("已转交");
      onClose();
    } catch (error) {
      toastError(error);
    }
  };
  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader><DialogTitle>转交审批</DialogTitle></DialogHeader>
      {/* 发起人不能审批自己的申请 */}
      <Field label="审批人">
        <MemberPicker
          value={ids} onChange={setIds} placeholder="选择成员"
          excludeIds={[instance.requesterId, ...instance.pendingApprovers.map((a) => a.adminId)]}
        />
      </Field>
      <Field label="备注（可选）" htmlFor="reassign-comment">
        <Textarea id="reassign-comment" rows={3} maxLength={500} value={comment} onChange={(e) => setComment(e.target.value)} />
      </Field>
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!ids.length || reassign.isPending}>
          {reassign.isPending ? <Loader2 className="animate-spin" /> : null}
          转交
        </Button>
      </DialogFooter>
    </form>
  );
}
