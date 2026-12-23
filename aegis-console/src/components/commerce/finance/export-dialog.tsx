"use client";

import { useState } from "react";
import { Download, FileSpreadsheet, FileText, Loader2, Table2, type LucideIcon } from "lucide-react";
import { toast } from "sonner";
import { errorText } from "@/components/releases/release-shared";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import type { FinanceFormat, FinanceListExport, FinanceQuery, FinanceSection } from "@/lib/api/finance";
import { useExportFinanceListMutation, useExportFinanceReportMutation } from "@/lib/finance-hooks";
import { cn } from "@/lib/utils";

const FORMATS: Array<{ value: FinanceFormat; label: string; hint: string; icon: LucideIcon }> = [
  { value: "xlsx", label: "Excel", hint: "公式、图表、明细", icon: FileSpreadsheet },
  { value: "pdf", label: "PDF", hint: "排版好的报告", icon: FileText },
  { value: "csv", label: "CSV", hint: "纯数据", icon: Table2 }
];

/** 明细只有工作簿装得下；对账结果 Excel 与 PDF 都能带 */
const SECTIONS: Array<{ value: FinanceSection; label: string; formats: FinanceFormat[] }> = [
  { value: "orders", label: "订单明细", formats: ["xlsx"] },
  { value: "refunds", label: "退款明细", formats: ["xlsx"] },
  { value: "wallet", label: "余额流水", formats: ["xlsx"] },
  { value: "vip", label: "会员记录", formats: ["xlsx"] },
  { value: "reconcile", label: "对账检查", formats: ["xlsx", "pdf"] }
];

export function ExportReportDialog({ appKey, query, rangeLabel }: { appKey: string; query: FinanceQuery; rangeLabel: string }) {
  const [open, setOpen] = useState(false);
  const [format, setFormat] = useState<FinanceFormat>("xlsx");
  const [sections, setSections] = useState<FinanceSection[]>(["orders", "refunds"]);
  const mutation = useExportFinanceReportMutation(appKey);
  const available = SECTIONS.filter((item) => item.formats.includes(format));
  const picked = sections.filter((value) => available.some((item) => item.value === value));

  async function run() {
    try {
      const name = await mutation.mutateAsync({ ...query, format, sections: picked });
      toast.success("已导出", { description: name });
      setOpen(false);
    } catch (error) {
      toast.error(errorText(error, "导出失败"));
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button size="sm" className="h-9">
          <Download className="size-3.5" />
          导出报表
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="text-base">导出财务报表</DialogTitle>
        </DialogHeader>
        <div className="space-y-5">
          <p className="text-sm text-muted-foreground tabular-nums">
            {rangeLabel}（{query.start} 至 {query.end}）
          </p>
          <div role="radiogroup" aria-label="格式" className="grid grid-cols-3 gap-2">
            {FORMATS.map((item) => {
              const on = item.value === format;
              return (
                <button
                  key={item.value}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  onClick={() => setFormat(item.value)}
                  className={cn(
                    "flex flex-col gap-2 rounded-xl border p-3 text-left outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                    on ? "border-foreground bg-muted/60" : "hover:bg-muted/40"
                  )}
                >
                  <item.icon className="size-5" strokeWidth={1.5} />
                  <span>
                    <span className="block text-sm font-medium">{item.label}</span>
                    <span className="block text-xs text-muted-foreground">{item.hint}</span>
                  </span>
                </button>
              );
            })}
          </div>
          {available.length ? (
            <fieldset className="space-y-2">
              <legend className="mb-2 text-xs text-muted-foreground">附带</legend>
              <div className="grid grid-cols-2 gap-x-4 gap-y-2.5">
                {available.map((item) => (
                  <label key={item.value} className="flex cursor-pointer items-center gap-2 text-sm">
                    <Checkbox
                      checked={picked.includes(item.value)}
                      onCheckedChange={(on) =>
                        setSections((current) => (on ? [...current, item.value] : current.filter((value) => value !== item.value)))
                      }
                    />
                    {item.label}
                  </label>
                ))}
              </div>
            </fieldset>
          ) : null}
        </div>
        <DialogFooter>
          <Button variant="ghost" onClick={() => setOpen(false)}>
            取消
          </Button>
          <Button disabled={mutation.isPending} onClick={() => void run()}>
            {mutation.isPending ? <Loader2 className="size-4 animate-spin" /> : <Download className="size-4" />}
            导出
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** 列表页的导出：导的就是当前筛选出来的全部行，不只这一页 */
export function ExportListButton({ appKey, query, disabled }: { appKey: string; query: Omit<FinanceListExport, "format">; disabled?: boolean }) {
  const mutation = useExportFinanceListMutation(appKey);

  async function run(format: "xlsx" | "csv") {
    try {
      const name = await mutation.mutateAsync({ ...query, format });
      toast.success("已导出", { description: name });
    } catch (error) {
      toast.error(errorText(error, "导出失败"));
    }
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="outline" size="sm" className="h-9" disabled={disabled || mutation.isPending}>
          {mutation.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Download className="size-3.5" />}
          导出
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => void run("xlsx")}>
          <FileSpreadsheet />
          Excel
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => void run("csv")}>
          <Table2 />
          CSV
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
