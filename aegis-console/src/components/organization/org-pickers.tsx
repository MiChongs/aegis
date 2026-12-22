"use client";

import { useMemo, useState } from "react";

import { useAdminAccountsQuery } from "@/lib/admin-hooks";
import { useOrg } from "@/lib/org-context";
import { useAssignableAdminsQuery, useDepartmentTreeQuery, useOrgMemberQuery, useOrgMembersQuery } from "@/lib/org-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { PersonAvatar } from "./org-kit-base";
import { PickerChip, PickerShell, type PickerOption } from "./org-picker-shell";
import { flattenDepts, indexDepts, matchDept, pathText } from "./org-tree";

// ── 部门 ──

export function DeptPicker({ value, onChange, multiple, excludeIds, permission, placeholder = "选择部门" }: {
  value: string[];
  onChange: (value: string[]) => void;
  multiple?: boolean;
  excludeIds?: string[];
  /** 给定时只能选对该部门持有此权限的 */
  permission?: string;
  placeholder?: string;
}) {
  const { orgId, canInDept } = useOrg();
  const { data: tree, isLoading } = useDepartmentTreeQuery(orgId);
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");

  const index = useMemo(() => indexDepts(tree ?? []), [tree]);
  const rows = useMemo(() => flattenDepts(tree ?? []), [tree]);
  const excluded = new Set(excludeIds);
  const searching = keyword.trim() !== "";
  const options: PickerOption[] = rows
    .filter((row) => !excluded.has(row.node.id) && matchDept(row.node, keyword))
    .map(({ node, depth }) => ({
      key: node.id,
      disabled: permission ? !canInDept(permission, node.id) : false,
      label: searching ? (
        <span className="truncate">{pathText(index, node.id)}</span>
      ) : (
        <span className="truncate" style={{ paddingLeft: Math.min(depth, 8) * 14 }}>{node.name}</span>
      ),
    }));

  return (
    <PickerShell
      ariaLabel={placeholder}
      placeholder={placeholder}
      multiple={multiple}
      open={open}
      onOpenChange={setOpen}
      keyword={keyword}
      onKeyword={setKeyword}
      loading={isLoading}
      options={options}
      selected={new Set(value)}
      hasValue={value.length > 0}
      onClear={() => onChange([])}
      onSelect={(id) => onChange(nextValue(value, id, multiple))}
      chips={value.map((id) => {
        const name = index.byId.get(id)?.name ?? "部门";
        return (
          <PickerChip key={id} removeLabel={name} onRemove={() => onChange(value.filter((v) => v !== id))}>
            <span className="truncate">{name}</span>
          </PickerChip>
        );
      })}
    />
  );
}

// ── 人员 ──

type Person = { adminId: number; account: string; displayName: string; avatar?: string; extra?: string };

const personName = (p: Person) => p.displayName || p.account;

function nextValue<T>(value: T[], id: T, multiple?: boolean) {
  if (!multiple) return [id];
  return value.includes(id) ? value.filter((v) => v !== id) : [...value, id];
}

/** 人员选择的共同部分；候选从哪来由外层决定 */
function PeopleSelect({ value, onChange, multiple, placeholder, people, loading, keyword, onKeyword, open, onOpenChange, fallback }: {
  value: number[];
  onChange: (value: number[]) => void;
  multiple?: boolean;
  placeholder: string;
  people: Person[];
  loading?: boolean;
  keyword: string;
  onKeyword: (keyword: string) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** 已选但不在当前候选里的人怎么显示 */
  fallback: (id: number) => React.ReactNode;
}) {
  // 换关键字后候选会变，已选的人单独记着
  const [picked, setPicked] = useState<Record<number, Person>>({});
  const known = new Map(people.map((p) => [p.adminId, p]));
  return (
    <PickerShell
      ariaLabel={placeholder}
      placeholder={placeholder}
      multiple={multiple}
      rowHeight={44}
      open={open}
      onOpenChange={onOpenChange}
      keyword={keyword}
      onKeyword={onKeyword}
      loading={loading}
      options={people.map((p) => ({
        key: String(p.adminId),
        label: (
          <>
            <PersonAvatar name={personName(p)} avatar={p.avatar} size="sm" />
            <span className="grid min-w-0 flex-1 leading-tight">
              <span className="truncate">{personName(p)}</span>
              <span className="truncate text-xs text-muted-foreground">{[p.account, p.extra].filter(Boolean).join(" · ")}</span>
            </span>
          </>
        ),
      }))}
      selected={new Set(value.map(String))}
      hasValue={value.length > 0}
      onClear={() => onChange([])}
      onSelect={(key) => {
        const id = Number(key);
        const person = known.get(id);
        if (person) setPicked((prev) => ({ ...prev, [id]: person }));
        onChange(nextValue(value, id, multiple));
      }}
      chips={value.map((id) => {
        const person = picked[id] ?? known.get(id);
        return (
          <PickerChip key={id} removeLabel={person ? personName(person) : String(id)} onRemove={() => onChange(value.filter((v) => v !== id))}>
            {person ? <PersonLabel person={person} /> : fallback(id)}
          </PickerChip>
        );
      })}
    />
  );
}

function PersonLabel({ person }: { person: Person }) {
  return (
    <>
      <PersonAvatar name={personName(person)} avatar={person.avatar} size="xs" className="size-4 text-[9px]" />
      <span className="truncate">{personName(person)}</span>
    </>
  );
}

function MemberLabel({ orgId, adminId }: { orgId: string; adminId: number }) {
  const { data } = useOrgMemberQuery(orgId, adminId);
  return data ? <PersonLabel person={data} /> : <span className="font-mono">#{adminId}</span>;
}

/** 本组织在职成员 */
export function MemberPicker({ value, onChange, multiple, excludeIds, placeholder = "选择成员" }: {
  value: number[];
  onChange: (value: number[]) => void;
  multiple?: boolean;
  excludeIds?: number[];
  placeholder?: string;
}) {
  const { orgId } = useOrg();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const search = useDebouncedValue(keyword.trim(), 250);
  const { data, isFetching } = useOrgMembersQuery(
    orgId,
    { keyword: search || undefined, status: "active", page: 1, limit: 50 },
    { enabled: open },
  );
  const excluded = new Set(excludeIds);
  return (
    <PeopleSelect
      value={value}
      onChange={onChange}
      multiple={multiple}
      placeholder={placeholder}
      open={open}
      onOpenChange={setOpen}
      keyword={keyword}
      onKeyword={setKeyword}
      loading={isFetching}
      people={(data?.items ?? [])
        .filter((m) => !excluded.has(m.adminId))
        .map((m) => ({ ...m, extra: m.primaryDept?.name || m.title }))}
      fallback={(id) => <MemberLabel orgId={orgId} adminId={id} />}
    />
  );
}

/** 还没加入本组织的管理员 */
export function AdminPicker({ value, onChange, multiple, placeholder = "选择管理员" }: {
  value: number[];
  onChange: (value: number[]) => void;
  multiple?: boolean;
  placeholder?: string;
}) {
  const { orgId } = useOrg();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const search = useDebouncedValue(keyword.trim(), 250);
  const { data, isFetching } = useAssignableAdminsQuery(orgId, search, { enabled: open, excludeExisting: true });
  return (
    <PeopleSelect
      value={value}
      onChange={onChange}
      multiple={multiple}
      placeholder={placeholder}
      open={open}
      onOpenChange={setOpen}
      keyword={keyword}
      onKeyword={setKeyword}
      loading={isFetching}
      people={(data ?? []).map((m) => ({ ...m, extra: m.email }))}
      fallback={(id) => <span className="font-mono">#{id}</span>}
    />
  );
}

/** 全平台管理员（新建组织时指定所有者，此时还没有组织上下文） */
export function PlatformAdminPicker({ value, onChange, placeholder = "选择管理员" }: {
  value: number[];
  onChange: (value: number[]) => void;
  placeholder?: string;
}) {
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const { data, isLoading } = useAdminAccountsQuery();
  const text = keyword.trim().toLowerCase();
  const people = (data ?? [])
    .map((a) => ({ adminId: a.id, account: a.account, displayName: a.displayName, avatar: a.avatar, extra: a.email }))
    .filter((p) => !text || [p.account, p.displayName, p.extra].some((v) => v?.toLowerCase().includes(text)));
  return (
    <PeopleSelect
      value={value}
      onChange={onChange}
      placeholder={placeholder}
      open={open}
      onOpenChange={setOpen}
      keyword={keyword}
      onKeyword={setKeyword}
      loading={isLoading}
      people={people}
      fallback={(id) => <span className="font-mono">#{id}</span>}
    />
  );
}
