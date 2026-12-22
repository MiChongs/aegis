"use client";

import { useState } from "react";
import { useDropzone } from "react-dropzone";
import { CircleCheck, Download, FileSpreadsheet, FileUp, Loader2, X } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { OrgImportResult } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useImportOrganizationMutation, useOrgDownloads } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { SectionCard, toastError } from "../org-kit-base";

const ACCEPT = { "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": [".xlsx"] };
const MAX_SIZE = 10 * 1024 * 1024;

function DownloadButton({ label, run }: { label: string; run: () => Promise<void> }) {
  const [pending, setPending] = useState(false);
  return (
    <Button
      size="sm"
      variant="outline"
      disabled={pending}
      onClick={async () => {
        setPending(true);
        try {
          await run();
        } catch (error) {
          toastError(error);
        } finally {
          setPending(false);
        }
      }}
    >
      {pending ? <Loader2 className="animate-spin" /> : <Download />}
      {label}
    </Button>
  );
}

export function DataSettings() {
  const { orgId, can, writable } = useOrg();
  const { exportXlsx, template } = useOrgDownloads(orgId);
  return (
    <div className="grid gap-4">
      {can("org:import") && writable ? (
        <SectionCard title="导入" actions={<DownloadButton label="下载模板" run={template} />}>
          <Importer orgId={orgId} />
        </SectionCard>
      ) : null}
      {can("org:export") ? (
        <section className="flex items-center justify-between rounded-2xl border bg-card p-4">
          <h2 className="text-sm font-semibold">导出</h2>
          <DownloadButton label="导出 xlsx" run={exportXlsx} />
        </section>
      ) : null}
    </div>
  );
}

/** 选文件即预检；没有阻断性问题才能确认导入 */
function Importer({ orgId }: { orgId: string }) {
  const run = useImportOrganizationMutation(orgId);
  const [file, setFile] = useState<File | null>(null);
  const [result, setResult] = useState<OrgImportResult | null>(null);

  const start = (next: File, dryRun: boolean) => {
    if (dryRun) setResult(null);
    setFile(next);
    run.mutate({ file: next, dryRun }, {
      onSuccess: (data) => {
        setResult(data);
        if (!dryRun && !data.issues.some((i) => i.fatal)) toast.success("导入完成");
      },
      onError: (error) => {
        toastError(error);
        if (dryRun) setFile(null);
      },
    });
  };
  const reset = () => {
    setFile(null);
    setResult(null);
  };

  const { getRootProps, getInputProps, isDragActive, isDragReject } = useDropzone({
    accept: ACCEPT,
    maxSize: MAX_SIZE,
    multiple: false,
    disabled: run.isPending,
    onDropAccepted: ([dropped]) => dropped && start(dropped, true),
    onDropRejected: () => toast.error("只支持 10 MB 以内的 xlsx 文件"),
  });

  if (!file) {
    return (
      <div
        {...getRootProps({ "aria-label": "选择 xlsx 文件" })}
        className={cn(
          "grid cursor-pointer place-items-center gap-2 rounded-xl border-2 border-dashed px-4 py-12 text-center transition-colors outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring/50",
          isDragActive && "border-foreground bg-accent",
          isDragReject && "border-destructive",
        )}
      >
        <input {...getInputProps()} />
        <FileUp className="size-6 text-muted-foreground" />
        <span className="text-sm font-medium">{isDragActive ? "松开即预检" : "拖入或选择 xlsx 文件"}</span>
      </div>
    );
  }

  const fatal = result?.issues.filter((i) => i.fatal).length ?? 0;
  const finished = result !== null && !result.dryRun && fatal === 0;
  return (
    <div className="grid gap-4">
      <div className="flex items-center gap-3 rounded-xl border px-3 py-2.5">
        <FileSpreadsheet className="size-5 shrink-0 text-emerald-600 dark:text-emerald-400" />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{file.name}</span>
        {run.isPending ? (
          <span className="flex items-center gap-1.5 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" />{result ? "导入中" : "预检中"}</span>
        ) : result ? (
          <Badge variant={finished ? "success" : fatal > 0 ? "danger" : "info"}>{finished ? "已导入" : fatal > 0 ? "未通过" : "预检通过"}</Badge>
        ) : null}
        <Button size="icon-xs" variant="ghost" aria-label="移除文件" disabled={run.isPending} onClick={reset}><X /></Button>
      </div>
      {result ? (
        <>
          <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-xl border bg-border sm:grid-cols-5">
            <Count label="总行数" value={result.totalRows} />
            <Count label="新建部门" value={result.deptCreated} />
            <Count label="新增成员" value={result.memberAdded} />
            <Count label="更新成员" value={result.memberUpdated} />
            <Count label="跳过" value={result.skipped} />
          </dl>
          <Issues issues={result.issues} />
          <div className="flex justify-end gap-2">
            {finished ? (
              <Button size="sm" onClick={reset}><CircleCheck />完成</Button>
            ) : (
              <>
                <Button size="sm" variant="outline" disabled={run.isPending} onClick={reset}>重新选择</Button>
                <Button size="sm" disabled={run.isPending || fatal > 0} onClick={() => start(file, false)}>确认导入</Button>
              </>
            )}
          </div>
        </>
      ) : null}
    </div>
  );
}

function Count({ label, value }: { label: string; value: number }) {
  return (
    <div className="grid gap-0.5 bg-card px-3 py-2.5 last:max-sm:col-span-2">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-lg font-semibold tabular-nums">{value.toLocaleString("zh-CN")}</dd>
    </div>
  );
}

function Issues({ issues }: { issues: OrgImportResult["issues"] }) {
  const [limit, setLimit] = useState(100);
  if (issues.length === 0) return null;
  const sorted = [...issues].sort((a, b) => Number(b.fatal) - Number(a.fatal) || a.rowNo - b.rowNo);
  const fatal = issues.filter((i) => i.fatal).length;
  return (
    <div className="overflow-hidden rounded-xl border">
      <div className="flex items-center gap-2 border-b px-3 py-2 text-sm font-medium">
        问题
        {fatal > 0 ? <Badge variant="danger" size="sm">错误 {fatal}</Badge> : null}
        {issues.length > fatal ? <Badge variant="warning" size="sm">提醒 {issues.length - fatal}</Badge> : null}
      </div>
      <div className="max-h-80 overflow-y-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-16 pl-3 text-right">行</TableHead>
              <TableHead className="w-16">级别</TableHead>
              <TableHead>列</TableHead>
              <TableHead>内容</TableHead>
              <TableHead>原因</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {sorted.slice(0, limit).map((issue, i) => (
              <TableRow key={`${issue.rowNo}-${issue.field}-${i}`}>
                <TableCell className="pl-3 text-right tabular-nums">{issue.rowNo > 0 ? issue.rowNo : "—"}</TableCell>
                <TableCell><Badge variant={issue.fatal ? "danger" : "warning"} size="sm">{issue.fatal ? "错误" : "提醒"}</Badge></TableCell>
                <TableCell>{issue.field || "—"}</TableCell>
                <TableCell className="max-w-48 truncate font-mono text-xs" title={issue.value}>{issue.value || "—"}</TableCell>
                <TableCell className="min-w-48 whitespace-normal">{issue.message}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {issues.length > limit ? (
          <div className="border-t p-2 text-center">
            <Button size="sm" variant="ghost" onClick={() => setLimit(limit + 200)}>再显示 {Math.min(200, issues.length - limit)} 条</Button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
