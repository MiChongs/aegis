"use client";

import { useMemo, useState } from "react";
import { Search } from "lucide-react";
import { useToolCatalogQuery } from "@/lib/release-hooks";
import { formatDateTime } from "@/components/content/content-shared";
import { Badge } from "@/components/ui/badge";
import { EmptyState, LoadingState } from "@/components/ui/data-state";
import { Input } from "@/components/ui/input";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { DATA_FONT } from "./release-shared";

/**
 * 工具目录（只读）：应用仓库的 CI 从源码读出全部工具推送上来（PUT /releases/tool-catalog），
 * 编辑版本时「工具变更」从这里选工具，保存时按它校验 toolId。
 */
export function ReleaseToolCatalog({ appKey }: { appKey: string }) {
  const query = useToolCatalogQuery(appKey);
  const [keyword, setKeyword] = useState("");
  const catalog = query.data;
  const tools = useMemo(() => {
    const all = catalog?.tools ?? [];
    const q = keyword.trim().toLowerCase();
    if (!q) return all;
    return all.filter((tool) => [tool.id, tool.title, tool.category ?? ""].some((field) => field.toLowerCase().includes(q)));
  }, [catalog, keyword]);
  const categories = useMemo(() => new Set((catalog?.tools ?? []).map((tool) => tool.category || "其他")).size, [catalog]);

  if (query.isLoading) return <LoadingState />;

  if (!catalog?.tools.length) {
    return (
      <EmptyState
        title="还没有同步工具目录"
        description="工具目录由应用仓库的 CI 推送：用一把只有「发布中心 → 同步工具目录」权限、限定这个应用的 MCP 密钥，PUT /releases/tool-catalog。推送之后这里列出全部工具，编辑版本时就能记录工具变更。"
      />
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="space-y-0.5 text-sm">
          <p>
            共 <span className={DATA_FONT}>{catalog.tools.length}</span> 个工具，<span className={DATA_FONT}>{categories}</span> 个分类
          </p>
          <p className="text-xs text-muted-foreground">
            最近一次同步 {catalog.syncedAt ? formatDateTime(catalog.syncedAt) : "—"}
            {catalog.source ? (
              <>
                {" · 来源 "}
                <span className="font-mono">{catalog.source}</span>
              </>
            ) : null}
          </p>
        </div>
        <div className="relative w-full sm:w-64">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input value={keyword} onChange={(e) => setKeyword(e.target.value)} placeholder="按 id、名称或分类搜索" className="h-9 pl-8" />
        </div>
      </div>

      <div className="overflow-hidden rounded-xl border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-[40%]">id</TableHead>
              <TableHead>名称</TableHead>
              <TableHead>分类</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {tools.map((tool) => (
              <TableRow key={tool.id}>
                <TableCell className="font-mono text-xs">{tool.id}</TableCell>
                <TableCell>{tool.title}</TableCell>
                <TableCell>{tool.category ? <Badge variant="outline">{tool.category}</Badge> : <span className="text-muted-foreground">—</span>}</TableCell>
              </TableRow>
            ))}
            {!tools.length ? (
              <TableRow>
                <TableCell colSpan={3} className="py-8 text-center text-sm text-muted-foreground">
                  没有匹配的工具
                </TableCell>
              </TableRow>
            ) : null}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}
