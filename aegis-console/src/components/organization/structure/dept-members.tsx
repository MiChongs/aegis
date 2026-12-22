"use client";

import { useState } from "react";
import Link from "next/link";
import { useQueryClient } from "@tanstack/react-query";
import { Pencil, UserMinus, UserPlus, UsersRound } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import type { Department, DepartmentMember } from "@/lib/api/organization";
import { formatDate } from "@/lib/datetime";
import { useOrg } from "@/lib/org-context";
import { useAddDepartmentMembersMutation, useDepartmentMembersQuery, useRemoveDepartmentMemberMutation } from "@/lib/org-hooks";
import { FormDialog } from "../lifecycle/org-dialogs";
import { ConfirmDialog, EmptyState, PersonAvatar, RoleBadge, SectionCard, toastError } from "../org-kit-base";
import { MemberPicker } from "../org-pickers";
import { orgHref } from "../org-sections";
import { BatchResultDialog, collectPeople, Field, Loadable, LoadError, placeholders, SearchInput, type BatchOutcome } from "../section-kit";
import { useDeptGate } from "./dept-actions";
import { DeptMemberEditor } from "./dept-member-editor";

const PAGE = 50;

const PLACEHOLDER: DepartmentMember[] = placeholders(4, (i) => ({
  adminId: -1 - i, account: "account-name", displayName: "成员姓名", avatar: "", orgRole: "member", isLeader: false, joinedAt: "", jobTitle: "职务名称",
}));

export function DeptMembers({ dept }: { dept: Department }) {
  const { orgId, access, canWide } = useOrg();
  const gate = useDeptGate(dept.id);
  const query = useDepartmentMembersQuery(orgId, dept.id);
  const remove = useRemoveDepartmentMemberMutation(orgId);
  const [keyword, setKeyword] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const [editing, setEditing] = useState<number | null>(null);
  const [removing, setRemoving] = useState<DepartmentMember | null>(null);
  const [adding, setAdding] = useState(false);

  const members = query.data ?? PLACEHOLDER;
  const text = keyword.toLowerCase();
  const matched = members.filter(
    (m) => !text || [m.displayName, m.account, m.jobTitle, m.positionName].some((v) => v?.toLowerCase().includes(text)),
  );
  // 负责人排最前，其余保持服务端顺序
  const shown = [...matched].sort((a, b) => Number(b.isLeader) - Number(a.isLeader)).slice(0, limit);
  // 所有者的归属只有本人与平台侧能动
  const editable = (m: DepartmentMember) =>
    gate.member && (m.orgRole !== "owner" || access.isSuperAdmin || access.isPlatformAdmin || m.adminId === access.adminId);

  return (
    <SectionCard
      title={<>成员 <span className="font-normal text-muted-foreground tabular-nums">{dept.memberCount}</span></>}
      actions={
        <>
          {members.length > 10 ? <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索成员" className="sm:w-44" /> : null}
          {gate.member && dept.status === "active" ? (
            <Button size="xs" variant="outline" onClick={() => setAdding(true)}>
              <UserPlus />
              添加
            </Button>
          ) : null}
        </>
      }
    >
      {query.isError ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : shown.length === 0 ? (
        <EmptyState icon={UsersRound} title={keyword ? "暂无匹配的成员" : "暂无成员"} />
      ) : (
        <Loadable loading={query.isPending}>
          <ul className="-mx-4 -mb-4 divide-y border-t">
            {shown.map((m) => (
              <li key={m.adminId}>
                <MemberRow
                  member={m}
                  href={canWide("org:member:read") ? orgHref(orgId, `members?member=${m.adminId}`) : undefined}
                  editable={editable(m)}
                  editing={editing === m.adminId}
                  onEdit={() => setEditing(editing === m.adminId ? null : m.adminId)}
                  onRemove={() => setRemoving(m)}
                />
                {editing === m.adminId ? <DeptMemberEditor deptId={dept.id} member={m} onClose={() => setEditing(null)} /> : null}
              </li>
            ))}
            {matched.length > limit ? (
              <li className="p-2 text-center">
                <Button size="sm" variant="ghost" onClick={() => setLimit(limit + PAGE)}>再显示 {Math.min(PAGE, matched.length - limit)} 人</Button>
              </li>
            ) : null}
          </ul>
        </Loadable>
      )}

      {adding ? <AddDialog dept={dept} existing={members.map((m) => m.adminId)} onClose={() => setAdding(false)} /> : null}
      <ConfirmDialog
        open={Boolean(removing)}
        onOpenChange={(open) => !open && setRemoving(null)}
        title={`将 ${removing?.displayName || removing?.account || ""} 移出「${dept.name}」`}
        description="在本部门的岗位、职务与汇报关系一并清除，组织成员身份保留"
        confirmText="移出"
        danger
        pending={remove.isPending}
        onConfirm={() => {
          if (!removing) return;
          remove.mutate({ deptId: dept.id, adminId: removing.adminId }, {
            onSuccess: () => {
              toast.success("已移出");
              setRemoving(null);
            },
            onError: toastError,
          });
        }}
      />
    </SectionCard>
  );
}

function MemberRow({ member: m, href, editable, editing, onEdit, onRemove }: {
  member: DepartmentMember;
  href?: string;
  editable: boolean;
  editing: boolean;
  onEdit: () => void;
  onRemove: () => void;
}) {
  const name = m.displayName || m.account;
  const job = [m.positionName, m.jobTitle].filter(Boolean).join(" · ");
  return (
    <div className="flex items-center gap-3 px-4 py-2.5">
      <PersonAvatar name={name} avatar={m.avatar} size="md" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          {href ? (
            <Link href={href} className="truncate text-sm font-medium outline-none hover:underline focus-visible:underline">{name}</Link>
          ) : <span className="truncate text-sm font-medium">{name}</span>}
          {m.isLeader ? <Badge variant="info" size="sm">负责人</Badge> : null}
          {m.orgRole !== "member" ? <RoleBadge role={m.orgRole} /> : null}
        </div>
        <div className="flex min-w-0 flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
          <span className="truncate">{job || m.account}</span>
          {m.reportingTo ? <span className="truncate">汇报给 {m.reportingName || `#${m.reportingTo}`}</span> : null}
          {m.delegateTo ? (
            <span className="truncate">
              代理 {m.delegateName || `#${m.delegateTo}`}
              {m.delegateExpiresAt ? ` 至 ${formatDate(m.delegateExpiresAt)}` : ""}
            </span>
          ) : null}
        </div>
      </div>
      {editable ? (
        <div className="flex shrink-0 items-center gap-1">
          <Button size="icon-sm" variant={editing ? "secondary" : "ghost"} aria-label={`编辑 ${name}`} aria-expanded={editing} onClick={onEdit}>
            <Pencil />
          </Button>
          <Button size="icon-sm" variant="ghost" aria-label={`移出 ${name}`} className="text-muted-foreground hover:text-destructive" onClick={onRemove}>
            <UserMinus />
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function AddDialog({ dept, existing, onClose }: { dept: Department; existing: number[]; onClose: () => void }) {
  const { orgId } = useOrg();
  const client = useQueryClient();
  const add = useAddDepartmentMembersMutation(orgId);
  const [ids, setIds] = useState<number[]>([]);
  const [outcome, setOutcome] = useState<BatchOutcome | null>(null);
  if (outcome) return <BatchResultDialog outcome={outcome} onClose={onClose} />;
  const over = dept.memberLimit > 0 && dept.memberCount + ids.length > dept.memberLimit;
  return (
    <FormDialog
      title={`添加成员到「${dept.name}」`}
      submitText={ids.length > 0 ? `添加 ${ids.length} 人` : "添加"}
      pending={add.isPending}
      disabled={ids.length === 0 || over}
      onClose={onClose}
      onSubmit={() => {
        const people = collectPeople(client, orgId);
        add.mutate({ deptId: dept.id, adminIds: ids }, {
          onSuccess: (result) => {
            if (result.failed.length > 0 || result.pending.length > 0) {
              setOutcome({ title: "添加结果", result, people });
              return;
            }
            toast.success(`已添加 ${result.succeeded.length} 人`);
            onClose();
          },
          onError: toastError,
        });
      }}
    >
      <Field
        label="成员"
        aside={dept.memberLimit > 0 ? (
          <span className={over ? "text-xs text-destructive tabular-nums" : "text-xs text-muted-foreground tabular-nums"}>
            {dept.memberCount + ids.length} / {dept.memberLimit}
          </span>
        ) : undefined}
      >
        <MemberPicker value={ids} onChange={setIds} multiple excludeIds={existing} />
      </Field>
    </FormDialog>
  );
}
