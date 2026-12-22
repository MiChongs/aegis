"use client";

import { useMemo, useState } from "react";

import type { OrganizationNode } from "@/lib/api/organization";
import { useOrganizationTreeQuery } from "@/lib/org-hooks";
import { OrgLogo } from "../org-kit-base";
import { PickerChip, PickerShell } from "../org-picker-shell";

type Row = { node: OrganizationNode; depth: number };

export function flattenOrgs(nodes: OrganizationNode[], collapsed?: ReadonlySet<string>, depth = 0): Row[] {
  return nodes.flatMap((node) => [
    { node, depth },
    ...(collapsed?.has(node.id) ? [] : flattenOrgs(node.children, collapsed, depth + 1)),
  ]);
}

export function orgSubtreeIds(nodes: OrganizationNode[], id: string): string[] {
  const row = flattenOrgs(nodes).find((r) => r.node.id === id);
  return row ? flattenOrgs([row.node]).map((r) => r.node.id) : [id];
}

/** 组织选择：看得到的组织，按层级缩进。清空即「无」 */
export function OrgPicker({ value, onChange, excludeSubtreeOf, placeholder = "选择组织" }: {
  value: string;
  onChange: (id: string) => void;
  /** 排除这个组织与它的全部下级（调整上级时防成环） */
  excludeSubtreeOf?: string;
  placeholder?: string;
}) {
  const { data: tree, isLoading } = useOrganizationTreeQuery();
  const [open, setOpen] = useState(false);
  const [keyword, setKeyword] = useState("");
  const rows = useMemo(() => flattenOrgs(tree ?? []), [tree]);
  const excluded = new Set(excludeSubtreeOf ? orgSubtreeIds(tree ?? [], excludeSubtreeOf) : []);
  const text = keyword.trim().toLowerCase();
  const options = rows.filter(
    ({ node }) => !excluded.has(node.id) && (!text || node.name.toLowerCase().includes(text) || node.code.toLowerCase().includes(text)),
  );
  const current = rows.find((r) => r.node.id === value)?.node;
  return (
    <PickerShell
      placeholder={placeholder}
      open={open}
      onOpenChange={setOpen}
      keyword={keyword}
      onKeyword={setKeyword}
      loading={isLoading}
      rowHeight={40}
      options={options.map(({ node, depth }) => ({
        key: node.id,
        disabled: node.effectiveStatus === "archived",
        label: (
          <span className="flex min-w-0 items-center gap-2" style={{ paddingLeft: text ? 0 : Math.min(depth, 6) * 14 }}>
            <OrgLogo name={node.name} logoURL={node.logoURL} size="sm" className="size-6" />
            <span className="truncate">{node.name}</span>
          </span>
        ),
      }))}
      selected={new Set(value ? [value] : [])}
      hasValue={Boolean(value)}
      onSelect={onChange}
      onClear={() => onChange("")}
      chips={value ? (
        <PickerChip removeLabel={current?.name ?? "组织"} onRemove={() => onChange("")}>
          <span className="truncate">{current?.name ?? "组织"}</span>
        </PickerChip>
      ) : null}
    />
  );
}
