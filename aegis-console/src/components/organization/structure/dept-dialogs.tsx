"use client";

import { useId, useMemo, useState } from "react";
import { toast } from "sonner";

import { Input } from "@/components/ui/input";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import type { DeleteDeptStrategy, Department } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import {
  useBatchCreateDepartmentsMutation, useCreateDepartmentMutation, useDeleteDepartmentMutation, useDepartmentTreeQuery,
  useMergeDepartmentMutation, useUpdateDepartmentMutation,
} from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { FormDialog } from "../lifecycle/org-dialogs";
import { ConfirmDialog, gatedToast, toastError } from "../org-kit-base";
import { DeptPicker, MemberPicker } from "../org-pickers";
import { countOutline, indexDepts, outlineDuplicates, parseOutline, subtreeIds } from "../org-tree";
import { OutlineEditor } from "../outline-editor";
import { Field, useOrgMeta } from "../section-kit";
import { useDeptGate, type DeptAction } from "./dept-actions";
import { useMoveDepartment } from "./use-move-department";

export function DeptActionHost({ action, onClose, onSelect }: {
  action: DeptAction | null;
  onClose: () => void;
  /** 操作后该打开的部门；空串 = 关闭详情 */
  onSelect: (deptId: string) => void;
}) {
  if (!action) return null;
  switch (action.kind) {
    case "create":
      return <DeptFormDialog parentId={action.parentId} onClose={onClose} onSaved={onSelect} />;
    case "edit":
      return <DeptFormDialog dept={action.dept} onClose={onClose} />;
    case "batch":
      return <BatchDialog parentId={action.parentId} onClose={onClose} />;
    case "move":
      return <MoveDialog dept={action.dept} onClose={onClose} />;
    case "merge":
      return <MergeDialog dept={action.dept} onClose={onClose} onMerged={onSelect} />;
    case "status":
      return <StatusDialog dept={action.dept} onClose={onClose} />;
    case "delete":
      return <DeleteDialog dept={action.dept} onClose={onClose} onDeleted={() => onSelect(action.dept.parentId ?? "")} />;
  }
}

function ParentField({ value, onChange, excludeIds }: { value: string; onChange: (id: string) => void; excludeIds?: string[] }) {
  const root = useDeptGate();
  return (
    <Field label="上级部门">
      <DeptPicker
        value={value ? [value] : []}
        onChange={(ids) => onChange(ids[0] ?? "")}
        excludeIds={excludeIds}
        permission="org:dept:write"
        placeholder={root.write ? "顶级部门" : "选择部门"}
      />
    </Field>
  );
}

function DeptFormDialog({ dept, parentId = "", onClose, onSaved }: {
  dept?: Department;
  parentId?: string;
  onClose: () => void;
  onSaved?: (deptId: string) => void;
}) {
  const id = useId();
  const { orgId, can } = useOrg();
  const { options } = useOrgMeta();
  const root = useDeptGate();
  const kinds = options("deptKinds");
  const create = useCreateDepartmentMutation(orgId);
  const update = useUpdateDepartmentMutation(orgId);
  const [form, setForm] = useState({
    parentId,
    name: dept?.name ?? "",
    kind: dept?.kind ?? "",
    leader: dept?.leaderId ? [dept.leaderId] : ([] as number[]),
    memberLimit: dept?.memberLimit ? String(dept.memberLimit) : "",
    description: dept?.description ?? "",
  });
  const patch = (next: Partial<typeof form>) => setForm((prev) => ({ ...prev, ...next }));

  const submit = async () => {
    const base = {
      name: form.name.trim(),
      kind: form.kind || kinds[0]?.value,
      description: form.description.trim(),
      memberLimit: Number(form.memberLimit) || 0,
    };
    try {
      if (dept) {
        const leaderId = form.leader[0];
        await update.mutateAsync({
          deptId: dept.id,
          ...base,
          // 负责人没动就不提交，避免覆盖别人刚改的
          ...(leaderId === (dept.leaderId ?? undefined) ? {} : leaderId ? { leaderId } : { clearLeader: true }),
        });
        toast.success("已保存");
      } else {
        const result = await create.mutateAsync({ ...base, parentId: form.parentId || undefined, leaderId: form.leader[0] });
        gatedToast(result, "部门已创建");
        if (!result.approval && result.department) onSaved?.(result.department.id);
      }
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <FormDialog
      title={dept ? `编辑「${dept.name}」` : "新建部门"}
      submitText={dept ? "保存" : "创建"}
      pending={create.isPending || update.isPending}
      disabled={!form.name.trim() || (!dept && !form.parentId && !root.write)}
      onClose={onClose}
      onSubmit={() => void submit()}
    >
      <Field label="名称" htmlFor={`${id}-name`}>
        <Input id={`${id}-name`} autoFocus required maxLength={100} value={form.name} onChange={(e) => patch({ name: e.target.value })} />
      </Field>
      {dept ? null : <ParentField value={form.parentId} onChange={(next) => patch({ parentId: next })} />}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="类型" htmlFor={`${id}-kind`}>
          <Select value={form.kind || kinds[0]?.value || ""} onValueChange={(kind) => patch({ kind })}>
            <SelectTrigger id={`${id}-kind`} className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              {kinds.map((k) => <SelectItem key={k.value} value={k.value}>{k.label}</SelectItem>)}
            </SelectContent>
          </Select>
        </Field>
        <Field label="人数上限" htmlFor={`${id}-limit`}>
          <Input
            id={`${id}-limit`}
            inputMode="numeric"
            placeholder="不限"
            value={form.memberLimit}
            onChange={(e) => patch({ memberLimit: e.target.value.replace(/\D/g, "").slice(0, 7) })}
          />
        </Field>
      </div>
      {can("org:member:read") ? (
        <Field label="负责人">
          <MemberPicker value={form.leader} onChange={(leader) => patch({ leader })} />
        </Field>
      ) : null}
      <Field label="简介" htmlFor={`${id}-description`}>
        <Textarea id={`${id}-description`} rows={3} maxLength={500} value={form.description} onChange={(e) => patch({ description: e.target.value })} />
      </Field>
    </FormDialog>
  );
}

function BatchDialog({ parentId = "", onClose }: { parentId?: string; onClose: () => void }) {
  const { orgId } = useOrg();
  const root = useDeptGate();
  const [parent, setParent] = useState(parentId);
  const [text, setText] = useState("");
  const create = useBatchCreateDepartmentsMutation(orgId);
  const items = parseOutline(text);
  const count = countOutline(items);
  return (
    <FormDialog
      title="批量新建部门"
      submitText={count > 0 ? `创建 ${count} 个` : "创建"}
      className="max-h-[90dvh] overflow-y-auto sm:max-w-3xl"
      pending={create.isPending}
      disabled={count === 0 || outlineDuplicates(items).length > 0 || (!parent && !root.write)}
      onClose={onClose}
      onSubmit={() =>
        create.mutate({ parentId: parent || undefined, items }, {
          onSuccess: (result) => {
            gatedToast(result, `已创建 ${result.created} 个部门`);
            onClose();
          },
          onError: toastError,
        })
      }
    >
      <ParentField value={parent} onChange={setParent} />
      <OutlineEditor value={text} onChange={setText} />
    </FormDialog>
  );
}

/** 部门自己与全部下级，移动与合并时不可选 */
function useSubtree(deptId: string) {
  const { orgId } = useOrg();
  const { data: tree } = useDepartmentTreeQuery(orgId);
  return useMemo(() => {
    const node = indexDepts(tree ?? []).byId.get(deptId);
    return node ? subtreeIds(node) : [deptId];
  }, [tree, deptId]);
}

function MoveDialog({ dept, onClose }: { dept: Department; onClose: () => void }) {
  const { orgId } = useOrg();
  const root = useDeptGate();
  const blocked = useSubtree(dept.id);
  const [parentId, setParentId] = useState(dept.parentId ?? "");
  const { move, isPending } = useMoveDepartment(orgId);
  return (
    <FormDialog
      title={`移动「${dept.name}」`}
      submitText="移动"
      pending={isPending}
      disabled={parentId === (dept.parentId ?? "") || (!parentId && !root.write)}
      onClose={onClose}
      onSubmit={async () => {
        if (await move(dept.id, parentId)) onClose();
      }}
    >
      <ParentField value={parentId} onChange={setParentId} excludeIds={blocked} />
    </FormDialog>
  );
}

function MergeDialog({ dept, onClose, onMerged }: { dept: Department; onClose: () => void; onMerged: (targetId: string) => void }) {
  const { orgId } = useOrg();
  const blocked = useSubtree(dept.id);
  const [target, setTarget] = useState<string[]>([]);
  const merge = useMergeDepartmentMutation(orgId);
  return (
    <FormDialog
      title={`合并「${dept.name}」`}
      submitText="合并"
      danger
      pending={merge.isPending}
      disabled={!target[0]}
      onClose={onClose}
      onSubmit={() =>
        merge.mutate({ deptId: dept.id, targetId: target[0]! }, {
          onSuccess: () => {
            toast.success("已合并");
            onMerged(target[0]!);
            onClose();
          },
          onError: toastError,
        })
      }
    >
      <Field label="并入">
        <DeptPicker value={target} onChange={setTarget} excludeIds={blocked} permission="org:dept:write" />
      </Field>
      <p className="text-sm text-muted-foreground tabular-nums">
        {dept.memberCount} 名成员与 {dept.childCount} 个子部门并入后，本部门删除
      </p>
    </FormDialog>
  );
}

function StatusDialog({ dept, onClose }: { dept: Department; onClose: () => void }) {
  const { orgId } = useOrg();
  const update = useUpdateDepartmentMutation(orgId);
  const disable = dept.status === "active";
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && onClose()}
      title={`${disable ? "停用" : "启用"}「${dept.name}」`}
      description={disable ? `停用后不能再加入成员，现有 ${dept.memberCount} 人保留` : undefined}
      confirmText={disable ? "停用" : "启用"}
      danger={disable}
      pending={update.isPending}
      onConfirm={() =>
        update.mutate({ deptId: dept.id, status: disable ? "disabled" : "active" }, {
          onSuccess: () => {
            toast.success(disable ? "已停用" : "已启用");
            onClose();
          },
          onError: toastError,
        })
      }
    />
  );
}

function DeleteDialog({ dept, onClose, onDeleted }: { dept: Department; onClose: () => void; onDeleted: () => void }) {
  const { orgId } = useOrg();
  const { options } = useOrgMeta();
  const subtree = useSubtree(dept.id);
  const remove = useDeleteDepartmentMutation(orgId);
  const occupied = dept.childCount > 0 || dept.memberCount > 0;
  const [strategy, setStrategy] = useState<DeleteDeptStrategy>(occupied ? "reparent" : "restrict");

  const effect: Record<DeleteDeptStrategy, string> = {
    restrict: occupied ? `还有 ${dept.childCount} 个子部门、${dept.memberCount} 名成员` : "删除 1 个部门",
    reparent: `${dept.childCount} 个子部门上移，${dept.memberCount} 人移出部门`,
    cascade: `删除 ${subtree.length} 个部门，${dept.totalMemberCount} 人移出部门`,
  };

  return (
    <FormDialog
      title={`删除「${dept.name}」`}
      submitText="删除"
      danger
      pending={remove.isPending}
      onClose={onClose}
      onSubmit={() =>
        remove.mutate({ deptId: dept.id, strategy }, {
          onSuccess: (result) => {
            gatedToast(result, "部门已删除");
            if (!result?.approval) onDeleted();
            onClose();
          },
          onError: toastError,
        })
      }
    >
      <RadioGroup value={strategy} onValueChange={(v) => setStrategy(v as DeleteDeptStrategy)} aria-label="删除方式" className="gap-2">
        {options("deleteStrategies").map(({ value, label }) => {
          const blocked = value === "restrict" && occupied;
          return (
            <label
              key={value}
              className={cn(
                "flex items-center gap-3 rounded-xl border p-3 transition-colors has-[[data-state=checked]]:border-foreground",
                blocked ? "cursor-not-allowed opacity-50" : "cursor-pointer hover:bg-accent",
              )}
            >
              <RadioGroupItem value={value} disabled={blocked} />
              <span className="grid min-w-0 gap-0.5">
                <span className="text-sm font-medium">{label}</span>
                <span className="text-xs text-muted-foreground tabular-nums">{effect[value as DeleteDeptStrategy]}</span>
              </span>
            </label>
          );
        })}
      </RadioGroup>
      <p className="text-sm text-muted-foreground">成员仍保留在组织中，部门删除后无法恢复</p>
    </FormDialog>
  );
}
