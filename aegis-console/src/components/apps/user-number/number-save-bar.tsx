"use client";

import { Loader2, RotateCcw, Save } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { ApiError } from "@/lib/api-client";
import type { NumberIssue, NumberSettings } from "@/lib/api/user-number";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useSaveNumberSettingsMutation } from "@/lib/user-number-hooks";
import { cn } from "@/lib/utils";

/**
 * 号码设置的保存条，「设置」与「规则」两个视图共用：两处改的是同一份草稿，保存的也是整份设置。
 *
 * 能不能保存看两件事：本地的边界校验（validateNumberSettings）与后端体检（/settings/preview 的 issues）。
 * 体检有 error 时后端保存会回 400，这里提前禁用并说出第一条；体检还在算的那一会儿同样不让保存，
 * 免得拿着上一份草稿的结论放行。
 */
export function NumberSaveBar({
  appKey,
  settings,
  saved,
  dirty,
  canWrite,
  localError,
  issues,
  checking,
  onReset,
  onSaved,
  onOpenIssues
}: {
  appKey: string;
  settings: NumberSettings;
  saved?: NumberSettings;
  dirty: boolean;
  canWrite: boolean;
  localError: string | null;
  issues: NumberIssue[];
  checking: boolean;
  onReset: () => void;
  onSaved: () => void;
  /** 体检有错误时「查看」跳到规则视图；当前就在规则视图时不传 */
  onOpenIssues?: () => void;
}) {
  const save = useSaveNumberSettingsMutation(appKey);
  const errors = issues.filter((issue) => issue.level === "error");
  const blocked = Boolean(localError) || errors.length > 0;
  const message = localError ?? (errors.length ? `体检有 ${errors.length} 条错误：${errors[0].message}` : null);

  const submit = async () => {
    if (blocked) {
      toast.error(message ?? "设置有误");
      return;
    }
    try {
      await save.mutateAsync(settings);
      toast.success("已保存");
      onSaved();
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "保存失败");
    }
  };

  return (
    <div className="sticky bottom-3 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-card px-4 py-3">
      <span className={cn("flex min-w-0 items-center gap-2 text-xs", message ? "text-red-600 dark:text-red-400" : "text-muted-foreground")}>
        <span className="line-clamp-2">
          {message ??
            (saved?.updatedAt
              ? `${saved.updatedBy ? `${saved.updatedBy} ` : ""}保存于 ${formatDateTimeMinute(saved.updatedAt)}`
              : "使用默认设置")}
        </span>
        {errors.length && !localError && onOpenIssues ? (
          <button type="button" className="shrink-0 underline underline-offset-2" onClick={onOpenIssues}>
            查看
          </button>
        ) : null}
      </span>
      {canWrite ? (
        <div className="flex items-center gap-2">
          {checking && dirty ? <span className="text-[11px] text-muted-foreground">体检中</span> : null}
          {dirty ? (
            <Button variant="outline" size="sm" className="h-8 gap-1.5" disabled={save.isPending} onClick={onReset}>
              <RotateCcw className="size-3.5" />
              放弃修改
            </Button>
          ) : null}
          <Button size="sm" className="h-8 gap-1.5" disabled={!dirty || save.isPending || blocked || checking} onClick={submit}>
            {save.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            保存
          </Button>
        </div>
      ) : null}
    </div>
  );
}
