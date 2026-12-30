"use client";

import { useState } from "react";
import { ChevronRight, HardDrive, Loader2 } from "lucide-react";
import { useStorageCatalog, useStorageObjectsQuery } from "@/lib/storage-center-hooks";
import { cn } from "@/lib/utils";
import { FolderIcon } from "./file-shared";
import { StorageBrandBadge, formatSize, providerMeta } from "./storage-shared";

type Selection = { source: number | null; folder: string };
type Scope = { appId?: number; status?: string };

/**
 * 存储源与目录树。目录按 object_key 的斜杠分段现算，展开一层才请求一层。
 */
export function FileTree({
  selection,
  scope,
  onSelect
}: {
  selection: Selection;
  scope: Scope;
  onSelect: (next: Selection) => void;
}) {
  const { sources, shared, providers } = useStorageCatalog();
  const roots = [
    ...sources.map((item) => ({ id: item.id, name: item.config_name, provider: item.provider })),
    // 应用的文件也写在平台存储源里
    ...shared.filter((item) => item.configId > 0).map((item) => ({ id: item.configId, name: item.configName, provider: item.provider }))
  ];
  const all = selection.source === null && !selection.folder;
  return (
    <div role="tree" aria-label="存储源与目录" className="space-y-0.5 p-2">
      <button
        type="button"
        role="treeitem"
        aria-selected={all}
        onClick={() => onSelect({ source: null, folder: "" })}
        className={cn("flex h-9 w-full items-center gap-2 rounded-lg px-2 text-left text-sm transition-colors hover:bg-muted/60", all && "bg-muted font-medium")}
      >
        <span className="grid size-6 place-items-center">
          <HardDrive className="size-4 text-muted-foreground" />
        </span>
        全部文件
      </button>
      {roots.map((root) => (
        <TreeNode
          key={root.id}
          source={root.id}
          folder=""
          name={root.name}
          depth={0}
          icon={<StorageBrandBadge meta={providerMeta(providers, root.provider)} provider={root.provider} size="sm" className="size-6 rounded-md" />}
          selection={selection}
          scope={scope}
          onSelect={onSelect}
        />
      ))}
    </div>
  );
}

function TreeNode({
  source,
  folder,
  name,
  size,
  depth,
  icon,
  selection,
  scope,
  onSelect
}: {
  source: number;
  folder: string;
  name: string;
  size?: number;
  depth: number;
  icon: React.ReactNode;
  selection: Selection;
  scope: Scope;
  onSelect: (next: Selection) => void;
}) {
  const active = selection.source === source && selection.folder === folder;
  // 当前目录的各级上层默认展开；手动开合过之后以手动为准
  const onPath = selection.source === source && (folder === "" ? selection.folder !== "" : selection.folder.startsWith(`${folder}/`));
  const [toggled, setToggled] = useState<boolean | null>(null);
  const open = toggled ?? onPath;
  const query = useStorageObjectsQuery(
    { configId: source, folder, folderView: true, limit: 1, ...scope },
    { enabled: open, keepPrevious: false }
  );
  const folders = query.data?.folders ?? [];
  const empty = open && query.isSuccess && folders.length === 0;
  return (
    <div role="treeitem" aria-expanded={open} aria-selected={active}>
      <div
        className={cn("group flex h-8 items-center rounded-lg pr-2 transition-colors hover:bg-muted/60", active && "bg-muted font-medium")}
        style={{ paddingLeft: depth * 14 }}
      >
        <button
          type="button"
          aria-label={`${open ? "收起" : "展开"} ${name}`}
          onClick={() => setToggled(!open)}
          className="grid size-6 shrink-0 place-items-center text-muted-foreground hover:text-foreground"
        >
          {open && query.isLoading ? (
            <Loader2 className="size-3 animate-spin" />
          ) : (
            <ChevronRight className={cn("size-3.5 transition-transform", open && "rotate-90", empty && "opacity-30")} />
          )}
        </button>
        <button type="button" onClick={() => onSelect({ source, folder })} className="flex h-full min-w-0 flex-1 items-center gap-2 text-left text-sm">
          {icon}
          <span className="min-w-0 flex-1 truncate">{name}</span>
          {size !== undefined ? <span className="text-[11px] font-normal text-muted-foreground tabular-nums">{formatSize(size)}</span> : null}
        </button>
      </div>
      {open && folders.length > 0 ? (
        <div role="group">
          {folders.map((item) => (
            <TreeNode
              key={item.path}
              source={source}
              folder={item.path}
              name={item.name}
              size={item.totalSize}
              depth={depth + 1}
              icon={<FolderIcon />}
              selection={selection}
              scope={scope}
              onSelect={onSelect}
            />
          ))}
        </div>
      ) : null}
    </div>
  );
}
