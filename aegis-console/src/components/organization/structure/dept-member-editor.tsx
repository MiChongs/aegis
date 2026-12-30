"use client";

import { useId, useState } from "react";
import { Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import type { DepartmentMember, SetDeptMemberPayload } from "@/lib/api/organization";
import { fromLocalInputValue, toLocalInputValue } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { usePositionsQuery, useSetDepartmentMemberMutation } from "@/lib/org-hooks";
import { toastError } from "../org-kit-base";
import { MemberPicker } from "../org-pickers";
import { Field } from "../section-kit";

const NONE = "__none__";

/** 成员在这个部门里的任职信息，在行内展开编辑；只提交改过的项 */
export function DeptMemberEditor({ deptId, member, onClose }: { deptId: string; member: DepartmentMember; onClose: () => void }) {
  const id = useId();
  const { orgId, can } = useOrg();
  const { data: positions } = usePositionsQuery(orgId, { enabled: can("org:position:read") });
  const save = useSetDepartmentMemberMutation(orgId);
  const [form, setForm] = useState({
    isLeader: member.isLeader,
    positionId: member.positionId ?? "",
    jobTitle: member.jobTitle ?? "",
    reporting: member.reportingTo ? [member.reportingTo] : ([] as number[]),
    delegate: member.delegateTo ? [member.delegateTo] : ([] as number[]),
    delegateUntil: toLocalInputValue(member.delegateExpiresAt),
  });
  const patch = (next: Partial<typeof form>) => setForm((prev) => ({ ...prev, ...next }));

  const payload: SetDeptMemberPayload = {};
  if (form.isLeader !== member.isLeader) payload.isLeader = form.isLeader;
  if (form.positionId !== (member.positionId ?? "")) payload.positionId = form.positionId;
  if (form.jobTitle.trim() !== (member.jobTitle ?? "")) payload.jobTitle = form.jobTitle.trim();
  if ((form.reporting[0] ?? 0) !== (member.reportingTo ?? 0)) {
    if (form.reporting[0]) payload.reportingTo = form.reporting[0];
    else payload.clearReporting = true;
  }
  if ((form.delegate[0] ?? 0) !== (member.delegateTo ?? 0) || form.delegateUntil !== toLocalInputValue(member.delegateExpiresAt)) {
    if (form.delegate[0]) {
      payload.delegateTo = form.delegate[0];
      payload.delegateExpiresAt = fromLocalInputValue(form.delegateUntil);
    } else if (member.delegateTo) payload.clearDelegate = true;
  }
  const dirty = Object.keys(payload).length > 0;

  return (
    <form
      className="grid gap-4 border-t bg-muted/40 px-4 py-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (!dirty || save.isPending) return;
        save.mutate({ deptId, adminId: member.adminId, ...payload }, {
          onSuccess: () => {
            toast.success("已保存");
            onClose();
          },
          onError: toastError,
        });
      }}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        {can("org:position:read") ? (
          <Field label="岗位" htmlFor={`${id}-position`}>
            <Select value={form.positionId || NONE} onValueChange={(v) => patch({ positionId: v === NONE ? "" : v })}>
              <SelectTrigger id={`${id}-position`} className="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>无</SelectItem>
                {(positions ?? (member.positionId ? [{ id: member.positionId, name: member.positionName ?? "" }] : [])).map((p) => (
                  <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        ) : null}
        <Field label="职务" htmlFor={`${id}-job`}>
          <Input id={`${id}-job`} maxLength={100} value={form.jobTitle} onChange={(e) => patch({ jobTitle: e.target.value })} />
        </Field>
        <Field label="汇报对象">
          <MemberPicker value={form.reporting} onChange={(reporting) => patch({ reporting })} excludeIds={[member.adminId]} />
        </Field>
        <Field label="代理人">
          <MemberPicker value={form.delegate} onChange={(delegate) => patch({ delegate })} excludeIds={[member.adminId]} />
        </Field>
        {form.delegate[0] ? (
          <Field label="代理截止" htmlFor={`${id}-until`}>
            <Input id={`${id}-until`} type="datetime-local" value={form.delegateUntil} onChange={(e) => patch({ delegateUntil: e.target.value })} />
          </Field>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <label className="flex items-center gap-2 text-sm">
          <Switch checked={form.isLeader} onCheckedChange={(isLeader) => patch({ isLeader })} />
          部门负责人
        </label>
        <div className="flex gap-2">
          <Button type="button" size="sm" variant="outline" disabled={save.isPending} onClick={onClose}>取消</Button>
          <Button type="submit" size="sm" disabled={!dirty || save.isPending}>
            {save.isPending ? <Loader2 className="animate-spin" /> : null}
            保存
          </Button>
        </div>
      </div>
    </form>
  );
}
