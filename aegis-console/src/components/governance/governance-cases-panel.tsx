"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { FileStack, FolderPlus, FolderSearch, Gavel, Paperclip, Radar, Search } from "lucide-react";
import { ListPagination, ListState, RefreshButton, SearchBox } from "@/components/payment/payment-list-parts";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { GovernanceCaseParams, GovernanceSeverity } from "@/lib/api/platform-governance";
import { formatRelative } from "@/lib/datetime";
import { useGovernanceCasesQuery, usePlatformAppsQuery } from "@/lib/platform-governance-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { CaseDialog } from "./governance-dialogs";
import { CATEGORY_LABEL, CaseBadge, SEVERITY_META, SeverityBadge, StateBadge } from "./governance-kit";

type View = "open" | "mine" | "unassigned" | "closed" | "all";

/**
 * 案件页签：未结的按严重度排在前面，点一行进案件卷宗。
 */
export function GovernanceCasesPanel({ canGovern }: { canGovern: boolean }) {
  const router = useRouter();
  const [view, setView] = useState<View>("open");
  const [severity, setSeverity] = useState("all");
  const [category, setCategory] = useState("all");
  const [keyword, setKeyword] = useState("");
  const [page, setPage] = useState(1);
  const [picking, setPicking] = useState(false);
  const [createFor, setCreateFor] = useState<string | null>(null);
  const debounced = useDebouncedValue(keyword.trim());

  const params: GovernanceCaseParams = useMemo(() => {
    const base: GovernanceCaseParams = {
      keyword: debounced || undefined,
      severity: severity === "all" ? undefined : severity,
      category: category === "all" ? undefined : category,
      page,
      limit: 20
    };
    switch (view) {
      case "open":
        return { ...base, open: true };
      case "mine":
        return { ...base, open: true, assignee: "me" };
      case "unassigned":
        return { ...base, open: true, assignee: "none" };
      case "closed":
        return { ...base, status: "closed" };
      default:
        return base;
    }
  }, [view, severity, category, debounced, page]);

  const query = useGovernanceCasesQuery(params);
  const items = query.data?.items ?? [];
  const reset = (fn: () => void) => {
    fn();
    setPage(1);
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Segmented
          value={view}
          onChange={(value) => reset(() => setView(value))}
          options={[
            { value: "open", label: "未结" },
            { value: "mine", label: "我承办" },
            { value: "unassigned", label: "无人承办" },
            { value: "closed", label: "已结案" },
            { value: "all", label: "全部" }
          ]}
        />
        <Select value={severity} onValueChange={(value) => reset(() => setSeverity(value))}>
          <SelectTrigger className="h-8 w-28 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部严重度</SelectItem>
            {(Object.keys(SEVERITY_META) as GovernanceSeverity[]).map((key) => (
              <SelectItem key={key} value={key}>
                {SEVERITY_META[key].label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={category} onValueChange={(value) => reset(() => setCategory(value))}>
          <SelectTrigger className="h-8 w-36 text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">全部类别</SelectItem>
            {Object.entries(CATEGORY_LABEL).map(([key, label]) => (
              <SelectItem key={key} value={key}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <SearchBox value={keyword} onChange={(value) => reset(() => setKeyword(value))} placeholder="标题、案情、应用或编号" className="w-full sm:w-56" />
        <RefreshButton fetching={query.isFetching} onClick={() => void query.refetch()} />
        {canGovern ? (
          <Button size="sm" className="ml-auto h-8 gap-1 text-xs" onClick={() => setPicking(true)}>
            <FolderPlus className="size-3.5" />
            立案
          </Button>
        ) : null}
      </div>

      <div className="overflow-hidden rounded-xl border bg-card">
        {query.isLoading ? (
          <div className="space-y-2 p-4">
            {Array.from({ length: 5 }).map((_, i) => (
              <Skeleton key={i} className="h-12 w-full rounded-lg" />
            ))}
          </div>
        ) : items.length === 0 ? (
          <ListState icon={<FolderSearch className="size-5" />} title="暂无案件" />
        ) : (
          <Table>
            <TableHeader>
              <TableRow className="bg-muted/30">
                <TableHead className="w-16">编号</TableHead>
                <TableHead>案件</TableHead>
                <TableHead>类别</TableHead>
                <TableHead>严重度</TableHead>
                <TableHead>状态</TableHead>
                <TableHead>承办</TableHead>
                <TableHead>卷宗</TableHead>
                <TableHead className="text-right">更新</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {items.map((item) => (
                <TableRow key={item.id} className="cursor-pointer" onClick={() => router.push(`/platform/cases/${item.id}`)}>
                  <TableCell className="text-xs text-muted-foreground tabular-nums">#{item.id}</TableCell>
                  <TableCell className="max-w-72">
                    <div className="flex min-w-0 flex-col">
                      <span className="flex min-w-0 items-center gap-1.5">
                        {item.source === "signal" ? <Radar className="size-3.5 shrink-0 text-amber-500" /> : null}
                        <span className="truncate font-medium">{item.title}</span>
                      </span>
                      <Link
                        href={`/platform/apps/${item.appKey}`}
                        onClick={(event) => event.stopPropagation()}
                        className="truncate text-[11px] text-muted-foreground hover:underline"
                      >
                        {item.appName}
                      </Link>
                    </div>
                  </TableCell>
                  <TableCell className="text-xs">{CATEGORY_LABEL[item.category] ?? item.category}</TableCell>
                  <TableCell>
                    <SeverityBadge severity={item.severity} />
                  </TableCell>
                  <TableCell>
                    <CaseBadge status={item.status} outcome={item.outcome} />
                  </TableCell>
                  <TableCell className="text-xs">{item.assigneeName || <span className="text-muted-foreground">—</span>}</TableCell>
                  <TableCell>
                    <span className="flex items-center gap-2 text-[11px] text-muted-foreground tabular-nums">
                      <span className="inline-flex items-center gap-0.5" title="证据">
                        <Paperclip className="size-3" />
                        {item.evidenceCount}
                      </span>
                      <span className="inline-flex items-center gap-0.5" title="处置动作">
                        <Gavel className="size-3" />
                        {item.actionCount}
                      </span>
                      <span className="inline-flex items-center gap-0.5" title="整改中">
                        <FileStack className="size-3" />
                        {item.openNotices}
                      </span>
                      {item.strikePoints > 0 ? <span className="text-rose-500">−{item.strikePoints}</span> : null}
                    </span>
                  </TableCell>
                  <TableCell className="text-right text-[11px] text-muted-foreground">{formatRelative(item.updatedAt)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {query.data && query.data.total > 0 ? (
          <ListPagination page={query.data.page} totalPages={Math.max(1, query.data.totalPages)} total={query.data.total} unit="件" onPage={setPage} />
        ) : null}
      </div>

      <AppPickerDialog
        open={picking}
        onOpenChange={setPicking}
        onPick={(appKey) => {
          setPicking(false);
          setCreateFor(appKey);
        }}
      />
      <CaseDialog
        open={Boolean(createFor)}
        onOpenChange={(open) => !open && setCreateFor(null)}
        appKey={createFor ?? undefined}
        onCreated={(created) => router.push(`/platform/cases/${created.id}`)}
      />
    </div>
  );
}

/** 选应用：按名称、AppKey 或 ID 搜，不要求管理员背 AppKey。 */
export function AppPickerDialog({ open, onOpenChange, onPick }: { open: boolean; onOpenChange: (open: boolean) => void; onPick: (appKey: string) => void }) {
  const [keyword, setKeyword] = useState("");
  const debounced = useDebouncedValue(keyword.trim());
  const query = usePlatformAppsQuery({ keyword: debounced || undefined, limit: 8 }, { enabled: open });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>选择应用</DialogTitle>
        </DialogHeader>
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" value={keyword} onChange={(event) => setKeyword(event.target.value)} placeholder="应用名称、AppKey 或 ID" />
        </div>
        <ul className="-mx-2 max-h-80 overflow-y-auto">
          {(query.data?.items ?? []).map((item) => (
            <li key={item.appid}>
              <button
                type="button"
                className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left hover:bg-muted/50"
                onClick={() => item.appKey && onPick(item.appKey)}
              >
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{item.name}</span>
                  <span className="block text-[11px] text-muted-foreground tabular-nums">#{item.appid}</span>
                </span>
                <StateBadge state={item.state} size="sm" />
              </button>
            </li>
          ))}
        </ul>
      </DialogContent>
    </Dialog>
  );
}
