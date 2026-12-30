"use client";

import { useState } from "react";
import { DndContext, KeyboardSensor, PointerSensor, closestCenter, useSensor, useSensors, type DragEndEvent } from "@dnd-kit/core";
import { SortableContext, arrayMove, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { GripVertical, Loader2, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import type { ApprovalStep } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useCreateApprovalChainMutation, usePositionsQuery, useUpdateApprovalChainMutation } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { MemberPicker, toastError } from "../org-kit";
import { Field, useOrgMeta } from "../section-kit";
import { FlowStrip } from "./approval-kit";
import type { FlowTarget } from "./flows-panel";

/** 列表拖拽与 React key 都要稳定标识，步骤本身没有 ID */
type DraftStep = ApprovalStep & { uid: string };

const MAX_STEPS = 10;
const newStep = (): DraftStep => ({ uid: crypto.randomUUID(), approverType: "leader" });

function complete(step: ApprovalStep) {
  if (step.approverType === "admin") return Boolean(step.approverId);
  if (step.approverType === "position") return Boolean(step.positionId);
  if (step.approverType === "org_role") return Boolean(step.approverRole);
  return true;
}

export function FlowEditorSheet({ target, onClose }: { target: FlowTarget | null; onClose: () => void }) {
  return (
    <Sheet open={target !== null} onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-xl" aria-describedby={undefined}>
        {target ? <Editor target={target} onClose={onClose} /> : null}
      </SheetContent>
    </Sheet>
  );
}

function Editor({ target, onClose }: { target: FlowTarget; onClose: () => void }) {
  const { orgId } = useOrg();
  const create = useCreateApprovalChainMutation(orgId);
  const update = useUpdateApprovalChainMutation(orgId);
  const [name, setName] = useState(target.chain?.name ?? target.label);
  const [steps, setSteps] = useState<DraftStep[]>(() =>
    target.chain?.steps.length ? target.chain.steps.map((s) => ({ ...s, uid: crypto.randomUUID() })) : [newStep()],
  );
  const pending = create.isPending || update.isPending;
  const valid = name.trim() !== "" && steps.length > 0 && steps.every(complete);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return;
    setSteps((list) => arrayMove(list, list.findIndex((s) => s.uid === active.id), list.findIndex((s) => s.uid === over.id)));
  };

  const save = async () => {
    if (!valid || pending) return;
    // 只提交与类型对应的字段，换过类型的步骤不带旧值
    const payload: ApprovalStep[] = steps.map((s) => ({
      name: s.name?.trim() || undefined,
      approverType: s.approverType,
      ...(s.approverType === "admin" ? { approverId: s.approverId } : {}),
      ...(s.approverType === "position" ? { positionId: s.positionId } : {}),
      ...(s.approverType === "org_role" ? { approverRole: s.approverRole } : {}),
    }));
    try {
      if (target.chain) await update.mutateAsync({ chainId: target.chain.id, name: name.trim(), steps: payload });
      else await create.mutateAsync({ name: name.trim(), triggerType: target.trigger, steps: payload, isActive: true });
      toast.success(target.chain ? "已保存" : "已启用");
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="flex min-h-0 flex-1 flex-col" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <SheetHeader className="border-b p-5 pr-14"><SheetTitle>{target.label}</SheetTitle></SheetHeader>
      <div className="grid min-h-0 flex-1 content-start gap-5 overflow-y-auto p-5">
        <Field label="名称" htmlFor="flow-name">
          <Input id="flow-name" value={name} maxLength={64} onChange={(e) => setName(e.target.value)} />
        </Field>
        <div className="rounded-xl border border-dashed p-3"><FlowStrip steps={steps} orgId={orgId} /></div>
        <DndContext id="approval-steps" sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
          <SortableContext items={steps.map((s) => s.uid)} strategy={verticalListSortingStrategy}>
            <ol className="grid gap-3">
              {steps.map((step, index) => (
                <StepCard
                  key={step.uid}
                  step={step}
                  index={index}
                  onChange={(next) => setSteps((list) => list.map((s) => (s.uid === step.uid ? { ...s, ...next } : s)))}
                  onRemove={steps.length > 1 ? () => setSteps((list) => list.filter((s) => s.uid !== step.uid)) : undefined}
                />
              ))}
            </ol>
          </SortableContext>
        </DndContext>
        {steps.length < MAX_STEPS ? (
          <Button type="button" variant="outline" className="border-dashed" onClick={() => setSteps((list) => [...list, newStep()])}>
            <Plus />
            添加步骤
          </Button>
        ) : null}
      </div>
      <SheetFooter className="flex-row justify-end border-t px-5 py-3">
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!valid || pending}>
          {pending ? <Loader2 className="animate-spin" /> : null}
          {target.chain ? "保存" : "保存并启用"}
        </Button>
      </SheetFooter>
    </form>
  );
}

function StepCard({ step, index, onChange, onRemove }: {
  step: DraftStep;
  index: number;
  onChange: (next: Partial<ApprovalStep>) => void;
  onRemove?: () => void;
}) {
  const { options } = useOrgMeta();
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({ id: step.uid });
  return (
    <li
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn("grid gap-3 rounded-xl border bg-card p-3", isDragging && "relative z-10 shadow-lg")}
    >
      <div className="flex items-center gap-2">
        <button
          ref={setActivatorNodeRef}
          type="button"
          aria-label={`拖动第 ${index + 1} 步`}
          className="grid size-7 shrink-0 cursor-grab touch-none place-items-center rounded-md text-muted-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50 active:cursor-grabbing"
          {...attributes}
          {...listeners}
        >
          <GripVertical className="size-4" />
        </button>
        <span className="grid size-6 shrink-0 place-items-center rounded-full bg-foreground/[0.08] text-xs font-medium tabular-nums">{index + 1}</span>
        <Input
          aria-label={`第 ${index + 1} 步名称`} placeholder={`第 ${index + 1} 步`} className="h-8" maxLength={32}
          value={step.name ?? ""} onChange={(e) => onChange({ name: e.target.value })}
        />
        {onRemove ? (
          <Button type="button" size="icon-sm" variant="ghost" className="hover:text-destructive" aria-label={`删除第 ${index + 1} 步`} onClick={onRemove}><Trash2 /></Button>
        ) : null}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Select value={step.approverType} onValueChange={(type) => onChange({ approverType: type as ApprovalStep["approverType"] })}>
          <SelectTrigger className="w-full" aria-label="审批人类型"><SelectValue /></SelectTrigger>
          <SelectContent>
            {options("approverTypes").map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}
          </SelectContent>
        </Select>
        <ApproverField step={step} onChange={onChange} />
      </div>
    </li>
  );
}

function ApproverField({ step, onChange }: { step: DraftStep; onChange: (next: Partial<ApprovalStep>) => void }) {
  const { orgId } = useOrg();
  const { meta } = useOrgMeta();
  const positions = usePositionsQuery(orgId, { enabled: step.approverType === "position" });
  if (step.approverType === "org_role") {
    return (
      <Select value={step.approverRole ?? ""} onValueChange={(approverRole) => onChange({ approverRole })}>
        <SelectTrigger className="w-full" aria-label="组织角色"><SelectValue placeholder="选择角色" /></SelectTrigger>
        <SelectContent>{meta?.builtinRoles.map((r) => <SelectItem key={r.key} value={r.key}>{r.name}</SelectItem>)}</SelectContent>
      </Select>
    );
  }
  if (step.approverType === "position") {
    return (
      <Select
        value={step.positionId ?? ""}
        onValueChange={(positionId) => onChange({ positionId, positionName: positions.data?.find((p) => p.id === positionId)?.name })}
      >
        <SelectTrigger className="w-full" aria-label="岗位"><SelectValue placeholder={positions.data?.length === 0 ? "暂无岗位" : "选择岗位"} /></SelectTrigger>
        <SelectContent>{positions.data?.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}</SelectContent>
      </Select>
    );
  }
  if (step.approverType === "admin") {
    return (
      <MemberPicker
        value={step.approverId ? [step.approverId] : []}
        onChange={([approverId]) => onChange({ approverId, approverName: undefined })}
        placeholder="选择成员"
      />
    );
  }
  return null;
}
