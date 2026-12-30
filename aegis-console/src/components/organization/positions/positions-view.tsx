"use client";

import { useState } from "react";
import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import { BadgeCheck, Pencil, Plus, Trash2, UsersRound } from "lucide-react";
import { toast } from "sonner";

import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import type { Position } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useDeletePositionMutation, usePositionsQuery } from "@/lib/org-hooks";
import { CodeChip, ConfirmDialog, EmptyState, toastError } from "../org-kit";
import { Loadable, LoadError, Panel, SearchInput, SectionPage, Toolbar, placeholders } from "../section-kit";
import { PositionDialog } from "./position-dialog";
import { PositionHoldersSheet } from "./position-holders-sheet";

const PARAMS = {
  q: parseAsString.withDefault(""),
  sort: parseAsStringLiteral(["level", "members", "name"] as const).withDefault("level"),
  position: parseAsString.withDefault(""),
};

const PLACEHOLDER: Position[] = placeholders(6, (i) => ({
  id: `p-${i}`, orgId: "", name: "岗位名称", code: "POS-0001", level: i < 3 ? 2 : 1, description: "岗位说明文字", memberCount: 1, createdAt: "",
}));

export function PositionsView() {
  return <SectionPage title="岗位"><Content /></SectionPage>;
}

function Content() {
  const { orgId, can, canWide, writable } = useOrg();
  const [params, setParams] = useQueryStates(PARAMS, { history: "replace", clearOnDefault: true });
  const query = usePositionsQuery(orgId);
  const remove = useDeletePositionMutation(orgId);
  const [editing, setEditing] = useState<{ position: Position | null } | null>(null);
  const [deleting, setDeleting] = useState<Position | null>(null);
  const canWrite = writable && canWide("org:position:write");

  const all = query.isLoading ? PLACEHOLDER : query.data ?? [];
  const text = params.q.toLowerCase();
  const rows = all.filter((p) => !text || [p.name, p.code, p.description].some((v) => v?.toLowerCase().includes(text)));
  const byName = (a: Position, b: Position) => a.name.localeCompare(b.name, "zh-CN");
  // 职级数字越大越高；其余两种排法不分组
  const groups: { key: string; title?: string; items: Position[] }[] =
    params.sort === "level"
      ? [...new Set(rows.map((p) => p.level))].sort((a, b) => b - a).map((level) => ({
        key: String(level), title: `职级 ${level}`, items: rows.filter((p) => p.level === level).sort(byName),
      }))
      : [{ key: "all", items: [...rows].sort(params.sort === "members" ? (a, b) => b.memberCount - a.memberCount || byName(a, b) : byName) }];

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

  const create = canWrite ? (
    <Button size="sm" onClick={() => setEditing({ position: null })}><Plus />新建岗位</Button>
  ) : null;

  return (
    <div className="flex flex-col gap-4">
      <Toolbar>
        <SearchInput value={params.q} onChange={(q) => setParams({ q })} placeholder="名称、代码" />
        <Segmented
          ariaLabel="排序"
          value={params.sort}
          onChange={(sort) => setParams({ sort })}
          options={[{ value: "level", label: "职级" }, { value: "members", label: "人数" }, { value: "name", label: "名称" }]}
        />
        <div className="ml-auto">{create}</div>
      </Toolbar>

      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} />
        : rows.length === 0 ? <Panel><EmptyState icon={BadgeCheck} title="暂无岗位" action={all.length === 0 ? create : undefined} /></Panel>
          : (
            <Loadable loading={query.isLoading}>
              <div className="flex flex-col gap-5">
                {groups.map((group) => (
                  <section key={group.key} className="grid gap-2.5">
                    {group.title ? (
                      <h3 className="flex items-center gap-2 text-xs font-medium text-muted-foreground tabular-nums">
                        {group.title}
                        <span aria-hidden className="h-px flex-1 bg-border" />
                        {group.items.reduce((sum, p) => sum + p.memberCount, 0)} 人
                      </h3>
                    ) : null}
                    <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
                      {group.items.map((p) => (
                        <PositionCard
                          key={p.id}
                          position={p}
                          showLevel={!group.title}
                          onOpen={can("org:member:read") ? () => setParams({ position: p.id }) : undefined}
                          onEdit={canWrite ? () => setEditing({ position: p }) : undefined}
                          onDelete={canWrite ? () => setDeleting(p) : undefined}
                        />
                      ))}
                    </ul>
                  </section>
                ))}
              </div>
            </Loadable>
          )}

      <PositionDialog target={editing} onClose={() => setEditing(null)} />
      <PositionHoldersSheet position={query.data?.find((p) => p.id === params.position) ?? null} onClose={() => setParams({ position: null })} />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
        title={`删除岗位「${deleting?.name ?? ""}」`}
        description={deleting?.memberCount ? `${deleting.memberCount} 位持有人将失去该岗位。` : undefined}
        confirmText="删除"
        danger
        pending={remove.isPending}
        onConfirm={doDelete}
      />
    </div>
  );
}

function PositionCard({ position, showLevel, onOpen, onEdit, onDelete }: {
  position: Position;
  showLevel: boolean;
  onOpen?: () => void;
  onEdit?: () => void;
  onDelete?: () => void;
}) {
  const people = (
    <>
      <UsersRound className="size-3.5" />
      <span className="tabular-nums">{position.memberCount} 人</span>
    </>
  );
  return (
    <li className="flex min-w-0 flex-col gap-3 rounded-2xl border bg-card p-4 transition-colors hover:border-foreground/20">
      <div className="flex items-start gap-2">
        <div className="grid min-w-0 flex-1 gap-1.5">
          <span className="truncate text-sm font-semibold">{position.name}</span>
          <span className="flex flex-wrap items-center gap-2">
            <CodeChip code={position.code} />
            {showLevel ? <span className="text-xs text-muted-foreground tabular-nums">职级 {position.level}</span> : null}
          </span>
        </div>
        {onEdit ? <Button size="icon-xs" variant="ghost" aria-label={`编辑 ${position.name}`} onClick={onEdit}><Pencil /></Button> : null}
        {onDelete ? (
          <Button size="icon-xs" variant="ghost" className="hover:text-destructive" aria-label={`删除 ${position.name}`} onClick={onDelete}><Trash2 /></Button>
        ) : null}
      </div>
      {position.description ? <p className="line-clamp-2 text-xs break-words text-muted-foreground">{position.description}</p> : null}
      <div className="mt-auto">
        {onOpen ? (
          <Button size="xs" variant="outline" aria-label={`${position.name} 的持有人`} onClick={onOpen}>{people}</Button>
        ) : (
          <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">{people}</span>
        )}
      </div>
    </li>
  );
}
