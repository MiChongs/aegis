"use client";

import { Ban } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { useOrgMeta } from "../section-kit";
import { unscopable } from "./permission-meta";

/** 限定部门时失效的权限，用标记列出来 */
export function ScopeEffect({ permissions }: { permissions: string[] }) {
  const { meta } = useOrgMeta();
  const lost = unscopable(meta, permissions);
  if (lost.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5 rounded-xl border border-amber-500/30 bg-amber-500/8 p-3">
      <span className="mr-1 inline-flex items-center gap-1 text-xs font-medium text-amber-700 dark:text-amber-300">
        <Ban className="size-3.5" />
        限部门时不生效
      </span>
      {lost.map((p) => (
        <Badge key={p.code} variant="outline" size="sm" className="text-muted-foreground line-through">{p.name}</Badge>
      ))}
    </div>
  );
}
