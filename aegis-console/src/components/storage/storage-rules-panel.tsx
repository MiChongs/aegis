"use client";

import { useState } from "react";
import { Building2, FileType2, FolderTree, Gauge, Loader2, Pencil, Plus, Ruler, ShieldCheck, Trash2, TriangleAlert, type LucideIcon } from "lucide-react";
import { toast } from "sonner";
import { ChipInput, Field, Segmented } from "@/components/traffic/traffic-kit";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet, SheetContent, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import type { StorageRule } from "@/lib/api/types";
import { useAdminAppsQuery } from "@/lib/admin-hooks";
import {
  useCreateStorageRuleMutation,
  useDeleteStorageRuleMutation,
  useStorageCatalog,
  useStorageRulesQuery,
  useUpdateStorageRuleMutation
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { GroupLabel, SizeInput, SourceSelect, StorageEmpty, attempt, errorText } from "./storage-kit";
import { formatSize, joinSize, splitSize, type SizeUnit } from "./storage-shared";

type RuleType = "upload_limit" | "file_type" | "path_pattern" | "quota";

const TYPE_META: Record<RuleType, { label: string; icon: LucideIcon; tone: string }> = {
  upload_limit: { label: "单文件上限", icon: Ruler, tone: "bg-sky-500/12 text-sky-600 dark:text-sky-400" },
  file_type: { label: "文件类型", icon: FileType2, tone: "bg-violet-500/12 text-violet-600 dark:text-violet-400" },
  path_pattern: { label: "路径", icon: FolderTree, tone: "bg-amber-500/12 text-amber-600 dark:text-amber-400" },
  quota: { label: "配额", icon: Gauge, tone: "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400" }
};

type RuleForm = {
  name: string;
  ruleType: RuleType;
  configId: number | null;
  appId: number | null;
  uploader: "all" | "user" | "admin";
  maxSize: string;
  maxUnit: SizeUnit;
  maxFiles: string;
  mode: "allow" | "deny";
  extensions: string[];
  mimeTypes: string[];
  patterns: string[];
};

const EMPTY: RuleForm = {
  name: "",
  ruleType: "upload_limit",
  configId: null,
  appId: null,
  uploader: "all",
  maxSize: "",
  maxUnit: "MB",
  maxFiles: "",
  mode: "allow",
  extensions: [],
  mimeTypes: [],
  patterns: []
};

function list(value: unknown): string[] {
  return Array.isArray(value) ? value.map(String) : [];
}

function seed(rule: StorageRule | null): RuleForm {
  if (!rule) return EMPTY;
  const data = rule.ruleData ?? {};
  const size = splitSize(Number(data.maxBytes ?? 0));
  const uploaders = list(data.uploaderTypes);
  return {
    name: rule.name,
    ruleType: rule.ruleType as RuleType,
    configId: rule.configId ?? null,
    appId: rule.appId ?? null,
    uploader: uploaders.length === 1 ? (uploaders[0] as "user" | "admin") : "all",
    maxSize: size.value,
    maxUnit: size.unit,
    maxFiles: data.maxFiles ? String(data.maxFiles) : "",
    mode: data.mode === "deny" ? "deny" : "allow",
    extensions: list(data.extensions),
    mimeTypes: list(data.mimeTypes),
    patterns: list(data.patterns)
  };
}

function toRuleData(form: RuleForm): Record<string, unknown> {
  const data: Record<string, unknown> = {};
  if (form.uploader !== "all") data.uploaderTypes = [form.uploader];
  switch (form.ruleType) {
    case "upload_limit":
      data.maxBytes = joinSize(form.maxSize, form.maxUnit);
      break;
    case "file_type":
      data.mode = form.mode;
      data.extensions = form.extensions;
      data.mimeTypes = form.mimeTypes;
      break;
    case "path_pattern":
      data.mode = form.mode;
      data.patterns = form.patterns;
      break;
    case "quota":
      data.maxBytes = joinSize(form.maxSize, form.maxUnit);
      data.maxFiles = Number.parseInt(form.maxFiles, 10) || 0;
      break;
  }
  return data;
}

/** 规则内容：一句条件加若干条目 */
function describe(rule: StorageRule): { text: string; items: string[] } {
  const data = rule.ruleData ?? {};
  const mode = data.mode === "deny" ? "禁止" : "只允许";
  switch (rule.ruleType) {
    case "upload_limit":
      return { text: `不超过 ${formatSize(Number(data.maxBytes ?? 0))}`, items: [] };
    case "file_type":
      return { text: mode, items: [...list(data.extensions), ...list(data.mimeTypes)] };
    case "path_pattern":
      return { text: mode, items: list(data.patterns) };
    case "quota": {
      const parts = [
        Number(data.maxBytes) ? formatSize(Number(data.maxBytes)) : "",
        Number(data.maxFiles) ? `${Number(data.maxFiles).toLocaleString()} 个文件` : ""
      ].filter(Boolean);
      return { text: `不超过 ${parts.join("、")}`, items: [] };
    }
    default:
      return { text: "", items: [] };
  }
}

export function StorageRulesPanel() {
  const { isPlatform, can } = useStorageScope();
  const query = useStorageRulesQuery();
  const [editing, setEditing] = useState<{ rule: StorageRule | null } | null>(null);
  const [deleting, setDeleting] = useState<StorageRule | null>(null);
  const remove = useDeleteStorageRuleMutation();

  if (query.isLoading) return <Skeleton className="h-56 rounded-2xl" />;
  if (!query.data) return <StorageEmpty icon={TriangleAlert} title={errorText(query.error, "加载失败")} />;

  const own = isPlatform ? query.data : query.data.filter((rule) => rule.scope === "app");
  // 平台给这个应用设的规则同样生效，列出来但不可改
  const inherited = isPlatform ? [] : query.data.filter((rule) => rule.scope === "platform");
  const createButton = can("rule.write") ? (
    <Button size="sm" onClick={() => setEditing({ rule: null })}>
      <Plus className="size-3.5" />
      新建规则
    </Button>
  ) : null;

  return (
    <div className="space-y-5">
      {own.length === 0 ? (
        <StorageEmpty icon={ShieldCheck} title={isPlatform ? "暂无规则" : "暂无应用规则"} action={createButton} />
      ) : (
        <section className="space-y-2.5">
          <div className="flex items-center justify-between">
            <GroupLabel count={own.length}>{isPlatform ? "规则" : "应用规则"}</GroupLabel>
            {createButton}
          </div>
          <RuleList
            rules={own}
            onEdit={can("rule.write") ? (rule) => setEditing({ rule }) : undefined}
            onDelete={can("rule.delete") ? setDeleting : undefined}
          />
        </section>
      )}
      {inherited.length > 0 ? (
        <section className="space-y-2.5">
          <GroupLabel count={inherited.length}>
            <Building2 className="size-3.5" />
            平台规则
          </GroupLabel>
          <RuleList rules={inherited} readOnly />
        </section>
      ) : null}

      <RuleSheet editing={editing} onClose={() => setEditing(null)} />
      <AlertDialog open={Boolean(deleting)} onOpenChange={(open) => !open && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>删除规则 {deleting?.name}？后续上传不再受它限制。</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={async () => {
                if (!deleting) return;
                await attempt(() => remove.mutateAsync(deleting.id), { success: "已删除", failure: "删除失败" });
                setDeleting(null);
              }}
            >
              删除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function RuleList({
  rules,
  readOnly,
  onEdit,
  onDelete
}: {
  rules: StorageRule[];
  readOnly?: boolean;
  onEdit?: (rule: StorageRule) => void;
  onDelete?: (rule: StorageRule) => void;
}) {
  const { isPlatform, can } = useStorageScope();
  const { nameOf } = useStorageCatalog();
  const apps = useAdminAppsQuery().data ?? [];
  const update = useUpdateStorageRuleMutation();
  const appName = (id: number) => apps.find((item) => item.id === id)?.name ?? `#${id}`;
  return (
    <ul className="divide-y overflow-hidden rounded-2xl border bg-card">
      {rules.map((rule) => {
        const meta = TYPE_META[rule.ruleType as RuleType] ?? { label: rule.ruleType, icon: Ruler, tone: "bg-muted text-muted-foreground" };
        const Icon = meta.icon;
        const uploaders = list(rule.ruleData?.uploaderTypes);
        const { text, items } = describe(rule);
        const scopes = [
          rule.configId ? nameOf(rule.configId) : "全部存储",
          isPlatform ? (rule.appId ? appName(rule.appId) : "全部应用") : "",
          uploaders.length === 1 ? (uploaders[0] === "admin" ? "管理员上传" : "用户上传") : ""
        ].filter(Boolean);
        return (
          <li key={rule.id} className="flex items-center gap-3 px-4 py-3">
            <span className={cn("grid size-9 shrink-0 place-items-center rounded-xl", meta.tone, !rule.isActive && "opacity-50")}>
              <Icon className="size-4" />
            </span>
            <div className={cn("min-w-0 flex-1", !rule.isActive && "opacity-60")}>
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="text-sm font-medium">{rule.name}</span>
                <span className="text-xs text-muted-foreground">{meta.label}</span>
              </div>
              <div className="mt-1 flex flex-wrap items-center gap-1 text-xs">
                <span>{text}</span>
                {items.slice(0, 8).map((item) => (
                  <code key={item} className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                    {item}
                  </code>
                ))}
                {items.length > 8 ? <span className="text-muted-foreground">等 {items.length} 项</span> : null}
              </div>
            </div>
            <div className="hidden flex-wrap justify-end gap-1 md:flex">
              {scopes.map((scope) => (
                <Badge key={scope} variant="outline" size="sm">
                  {scope}
                </Badge>
              ))}
            </div>
            {readOnly || !can("rule.write") ? (
              <Badge variant={rule.isActive ? "success" : "outline"} size="sm">
                {rule.isActive ? "启用" : "停用"}
              </Badge>
            ) : (
              <Switch
                aria-label={`启用 ${rule.name}`}
                checked={rule.isActive}
                disabled={update.isPending}
                onCheckedChange={(isActive) =>
                  attempt(() => update.mutateAsync({ id: rule.id, name: rule.name, ruleData: rule.ruleData, isActive }), {
                    failure: "更新失败"
                  })
                }
              />
            )}
            {onEdit ? (
              <Button size="icon-sm" variant="ghost" aria-label={`编辑 ${rule.name}`} onClick={() => onEdit(rule)}>
                <Pencil className="size-3.5" />
              </Button>
            ) : null}
            {onDelete ? (
              <Button
                size="icon-sm"
                variant="ghost"
                className="text-destructive hover:text-destructive"
                aria-label={`删除 ${rule.name}`}
                onClick={() => onDelete(rule)}
              >
                <Trash2 className="size-3.5" />
              </Button>
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}

function RuleSheet({ editing, onClose }: { editing: { rule: StorageRule | null } | null; onClose: () => void }) {
  const { isPlatform } = useStorageScope();
  const apps = useAdminAppsQuery().data ?? [];
  const create = useCreateStorageRuleMutation();
  const update = useUpdateStorageRuleMutation();
  const [draft, setDraft] = useState<{ key: string; value: RuleForm } | null>(null);
  const rule = editing?.rule ?? null;
  const key = String(rule?.id ?? "new");
  const form = draft?.key === key ? draft.value : seed(rule);
  const patch = (next: Partial<RuleForm>) => setDraft({ key, value: { ...form, ...next } });
  const saving = create.isPending || update.isPending;
  const sized = form.ruleType === "upload_limit" || form.ruleType === "quota";

  const close = () => {
    setDraft(null);
    onClose();
  };

  async function submit() {
    const name = form.name.trim();
    if (!name) {
      toast.error("请填写规则名称");
      return;
    }
    const ruleData = toRuleData(form);
    const done = await attempt(
      () =>
        rule
          ? update.mutateAsync({ id: rule.id, name, ruleData, isActive: rule.isActive })
          : create.mutateAsync({
              name,
              ruleType: form.ruleType,
              ruleData,
              configId: form.configId ?? undefined,
              appId: isPlatform ? (form.appId ?? undefined) : undefined
            }),
      { success: "已保存", failure: "保存失败" }
    );
    if (done) close();
  }

  return (
    <Sheet open={Boolean(editing)} onOpenChange={(open) => !open && close()}>
      <SheetContent side="right" className="w-[min(520px,100vw)] gap-0 p-0 sm:max-w-none">
        <SheetHeader className="border-b px-5 py-4">
          <SheetTitle className="text-base">{rule ? "编辑规则" : "新建规则"}</SheetTitle>
        </SheetHeader>
        <div className="min-h-0 flex-1 space-y-5 overflow-y-auto px-5 py-5">
          {!rule ? (
            <div className="grid grid-cols-2 gap-2" role="radiogroup" aria-label="规则类型">
              {(Object.keys(TYPE_META) as RuleType[]).map((type) => {
                const { icon: Icon, label, tone } = TYPE_META[type];
                const active = form.ruleType === type;
                return (
                  <button
                    key={type}
                    type="button"
                    role="radio"
                    aria-checked={active}
                    onClick={() => patch({ ruleType: type })}
                    className={cn(
                      "flex items-center gap-2.5 rounded-xl border bg-card px-3 py-2.5 text-sm font-medium transition-colors hover:border-foreground/25",
                      active && "border-foreground/60 bg-muted/50 hover:border-foreground/60"
                    )}
                  >
                    <span className={cn("grid size-7 place-items-center rounded-lg", tone)}>
                      <Icon className="size-3.5" />
                    </span>
                    {label}
                  </button>
                );
              })}
            </div>
          ) : null}

          <Field label="名称">
            <Input value={form.name} aria-label="名称" onChange={(e) => patch({ name: e.target.value })} />
          </Field>

          {sized ? (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={form.ruleType === "quota" ? "总大小" : "单文件上限"}>
                <SizeInput value={form.maxSize} unit={form.maxUnit} onChange={(maxSize, maxUnit) => patch({ maxSize, maxUnit })} />
              </Field>
              {form.ruleType === "quota" ? (
                <Field label="文件数">
                  <Input
                    value={form.maxFiles}
                    inputMode="numeric"
                    placeholder="不限"
                    aria-label="文件数"
                    className="font-mono"
                    onChange={(e) => patch({ maxFiles: e.target.value.replace(/[^\d]/g, "") })}
                  />
                </Field>
              ) : null}
            </div>
          ) : (
            <Field label="方式">
              <Segmented
                ariaLabel="方式"
                value={form.mode}
                onChange={(mode) => patch({ mode })}
                options={[
                  { value: "allow", label: "只允许" },
                  { value: "deny", label: "禁止" }
                ]}
              />
            </Field>
          )}

          {form.ruleType === "file_type" ? (
            <>
              <Field label="扩展名">
                <ChipInput value={form.extensions} ariaLabel="扩展名" placeholder=".png .jpg" onChange={(extensions) => patch({ extensions })} />
              </Field>
              <Field label="MIME 类型">
                <ChipInput value={form.mimeTypes} ariaLabel="MIME 类型" placeholder="image/*" onChange={(mimeTypes) => patch({ mimeTypes })} />
              </Field>
            </>
          ) : null}
          {form.ruleType === "path_pattern" ? (
            <Field label="路径模式">
              <ChipInput value={form.patterns} ariaLabel="路径模式" placeholder="avatars/** **/*.exe" onChange={(patterns) => patch({ patterns })} />
            </Field>
          ) : null}

          <div className="grid gap-4 border-t pt-5 sm:grid-cols-2">
            <Field label="存储">
              <SourceSelect
                all="全部存储"
                includeShared
                className="h-9 w-full text-sm"
                value={form.configId}
                disabled={Boolean(rule)}
                onChange={(configId) => patch({ configId })}
              />
            </Field>
            {isPlatform ? (
              <Field label="应用">
                <Select
                  value={form.appId === null ? "all" : String(form.appId)}
                  disabled={Boolean(rule)}
                  onValueChange={(value) => patch({ appId: value === "all" ? null : Number(value) })}
                >
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">全部应用</SelectItem>
                    {apps.map((app) => (
                      <SelectItem key={app.id} value={String(app.id)}>
                        {app.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            ) : null}
            <Field label="上传者">
              <Segmented
                ariaLabel="上传者"
                value={form.uploader}
                onChange={(uploader) => patch({ uploader })}
                options={[
                  { value: "all", label: "全部" },
                  { value: "user", label: "用户" },
                  { value: "admin", label: "管理员" }
                ]}
              />
            </Field>
          </div>
        </div>
        <div className="flex justify-end gap-2 border-t px-5 py-3">
          <Button variant="ghost" onClick={close}>
            取消
          </Button>
          <Button onClick={submit} disabled={saving}>
            {saving ? <Loader2 className="size-4 animate-spin" /> : null}
            保存
          </Button>
        </div>
      </SheetContent>
    </Sheet>
  );
}
