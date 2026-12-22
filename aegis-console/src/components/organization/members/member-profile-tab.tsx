"use client";

import { useState, type ReactNode } from "react";
import { Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import type { OrgMember, UpdateMemberPayload } from "@/lib/api/organization";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { useUpdateOrgMemberMutation } from "@/lib/org-hooks";
import { CodeChip, gatedToast, toastError } from "../org-kit";
import { Field, RoleSelect, useMemberGate, useOrgMeta } from "../section-kit";

export function MemberProfileTab({ member }: { member: OrgMember }) {
  const { orgId } = useOrg();
  const { roleName } = useOrgMeta();
  const gate = useMemberGate();
  const update = useUpdateOrgMemberMutation(orgId);
  const [draft, setDraft] = useState<{ title?: string; orgRole?: string }>({});

  const canTitle = member.status !== "left" && gate.reach(member, "org:member:write");
  const canRole = gate.manage(member, "org:member:role");
  const title = draft.title ?? member.title;
  const orgRole = draft.orgRole ?? member.orgRole;
  const payload: UpdateMemberPayload = {};
  if (title.trim() !== member.title) payload.title = title.trim();
  if (orgRole !== member.orgRole) payload.orgRole = orgRole;
  const dirty = Object.keys(payload).length > 0;

  const save = async () => {
    if (!dirty || update.isPending) return;
    try {
      gatedToast(await update.mutateAsync({ adminId: member.adminId, ...payload }), "已保存");
      setDraft({});
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="grid gap-5" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="职务" htmlFor="member-title">
          <Input id="member-title" value={title} maxLength={64} disabled={!canTitle} onChange={(e) => setDraft({ ...draft, title: e.target.value })} />
        </Field>
        <Field label="组织角色" htmlFor="member-role">
          {canRole ? (
            <RoleSelect id="member-role" value={orgRole} onChange={(role) => setDraft({ ...draft, orgRole: role })} />
          ) : (
            <Input id="member-role" value={roleName(member.orgRole)} disabled readOnly />
          )}
        </Field>
      </div>
      <dl className="divide-y rounded-xl border bg-card px-4">
        <Fact label="工号">{member.employeeNo ? <CodeChip code={member.employeeNo} /> : "—"}</Fact>
        <Fact label="邮箱">{member.email || "—"}</Fact>
        <Fact label="加入时间">{formatDateTimeMinute(member.joinedAt)}</Fact>
        {member.leftAt ? <Fact label="离开时间">{formatDateTimeMinute(member.leftAt)}</Fact> : null}
      </dl>
      {canTitle || canRole ? (
        <div className="flex justify-end gap-2">
          {dirty ? <Button type="button" size="sm" variant="ghost" onClick={() => setDraft({})}>撤销</Button> : null}
          <Button type="submit" size="sm" disabled={!dirty || update.isPending}>
            {update.isPending ? <Loader2 className="animate-spin" /> : null}
            保存
          </Button>
        </div>
      ) : null}
    </form>
  );
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-4 py-2 text-sm">
      <dt className="shrink-0 text-xs text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate text-right tabular-nums">{children}</dd>
    </div>
  );
}
