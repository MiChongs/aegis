"use client";

import { useEffect, useMemo, useState, type ReactNode } from "react";
import { ChevronDown, Layers, Link2, Loader2, Rocket, Save, Sparkles } from "lucide-react";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import type { Release, ReleaseReachInput } from "@/lib/api/types";
import {
  usePublishReleaseMutation,
  useReleaseAudiencesQuery,
  useReleaseChannelsQuery,
  useReleaseDetailQuery,
  useReleaseStorageTargetsQuery,
  useSaveReleaseMutation
} from "@/lib/release-hooks";
import { useDebouncedValue } from "@/lib/use-debounced-value";
import { cn } from "@/lib/utils";
import { AppIcon, AssetCard, PackageDropzone } from "./release-assets";
import { ApiLevelRange, BrandPicker, DevicePicker, LocalePicker, ModelPicker, RegionPicker, SourceVersionRange, TokenPicker, UserPicker } from "./release-audience";
import { ReachView } from "./release-checklist";
import { ReleaseNotesEditor } from "./release-notes-editor";
import { RolloutPlanEditor } from "./release-rollout";
import { countConditions, RuleBuilder } from "./release-rule-builder";
import {
  Blank,
  ChannelDot,
  COMMON_ABIS,
  DATA_FONT,
  errorText,
  formatBps,
  platformLabel,
  RELEASE_PERMISSIONS,
  RELEASE_PLATFORMS,
  UPDATE_TYPES,
  VISIBILITIES
} from "./release-shared";
import { ReleaseStorageSelect } from "./release-storage-select";
import { ReleaseToolChangesEditor } from "./release-tool-changes";
import { BackButton } from "./release-workspace";
import { targetingOf, useReleaseDraft, type ReleaseForm, type ReleaseFormField } from "./use-release-draft";

const SECTIONS = [
  { id: "packages", label: "安装包" },
  { id: "basics", label: "版本信息" },
  { id: "notes", label: "更新说明" },
  { id: "tools", label: "工具变更" },
  { id: "policy", label: "更新策略" },
  { id: "audience", label: "受众" },
  { id: "rollout", label: "放量" }
] as const;
type SectionId = (typeof SECTIONS)[number]["id"];

const SECTION_OF: Partial<Record<ReleaseFormField, SectionId>> = {
  assets: "packages",
  notes: "notes",
  toolChanges: "tools",
  minSupportedCode: "policy",
  minOsApi: "audience",
  minSourceCode: "audience",
  rule: "audience",
  plan: "rollout"
};

function scrollToSection(id: SectionId) {
  document.getElementById(`release-section-${id}`)?.scrollIntoView({ block: "start", behavior: "smooth" });
}

type Props = { appKey: string; can: (permission: string) => boolean; onClose: () => void; onSaved: (release: Release) => void };

/** 整页编辑器；编辑已有版本时先取最新详情再挂载表单 */
export function ReleaseEditor({ releaseId, ...props }: Props & { releaseId: number | null }) {
  const query = useReleaseDetailQuery(props.appKey, releaseId);
  // 挂载后表单以打开那一刻的版本为底，后台刷新不冲掉正在填的内容
  if (releaseId && (!query.data || (query.isFetching && query.isStale && !query.isFetchedAfterMount))) {
    return (
      <div className="space-y-4">
        <BackButton label="返回" onClick={props.onClose} />
        {query.isError ? <Blank>{errorText(query.error, "加载失败")}</Blank> : <Skeleton className="h-[32rem] rounded-xl" />}
      </div>
    );
  }
  return <EditorForm key={releaseId ?? "new"} {...props} item={releaseId ? query.data : null} />;
}

function EditorForm({ appKey, can, item: opened, onClose, onSaved }: Props & { item?: Release | null }) {
  const [item] = useState(opened);
  const draft = useReleaseDraft(appKey, item);
  const { form, errors, auto, patch, assets, busyRows, failedRows } = draft;
  const channels = useReleaseChannelsQuery(appKey);
  const storageTargets = useReleaseStorageTargetsQuery(appKey);
  const save = useSaveReleaseMutation(appKey);
  const publish = usePublishReleaseMutation(appKey);
  const [confirming, setConfirming] = useState(false);
  const [dragging, setDragging] = useState(false);
  const saving = save.isPending || publish.isPending;
  const canPublish = can(RELEASE_PERMISSIONS.publish) && (!item || item.status === "draft");
  const primary = assets.find((asset) => asset.info)?.info;

  const submit = async (andPublish: boolean) => {
    if (saving) return;
    const result = draft.validate();
    if ("field" in result) return scrollToSection(SECTION_OF[result.field] ?? "basics");
    let saved: Release;
    try {
      saved = await save.mutateAsync({ releaseId: item?.id, payload: result.payload });
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
      return;
    }
    if (andPublish) {
      try {
        saved = await publish.mutateAsync({ releaseId: saved.id });
        toast.success(`${saved.version} 已发布`);
      } catch (error) {
        // 草稿已经保存，不能留在「新建」状态里再存出第二个
        toast.error(`已保存草稿，发布失败：${errorText(error, "请重试")}`);
      }
    } else toast.success(item ? "已保存" : "已保存草稿");
    onSaved(saved);
  };

  const close = () => (draft.dirty || busyRows.length ? setConfirming(true) : onClose());

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
        event.preventDefault();
        void submit(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  const unsaved = draft.dirty || busyRows.length > 0;
  useEffect(() => {
    if (!unsaved) return;
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [unsaved]);

  const hasFiles = (event: React.DragEvent) => Array.from(event.dataTransfer.types).includes("Files");

  return (
    <TooltipProvider>
      <div
        className="relative"
        onDragEnter={(event) => hasFiles(event) && setDragging(true)}
        onDragOver={(event) => hasFiles(event) && event.preventDefault()}
        onDragLeave={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
        }}
        onDropCapture={() => setDragging(false)}
        onDrop={(event) => {
          if (event.defaultPrevented || !hasFiles(event)) return;
          event.preventDefault();
          draft.addFiles(Array.from(event.dataTransfer.files));
        }}
      >
        <header className="sticky top-14 z-20 -mx-4 -mt-4 mb-4 flex flex-wrap items-center gap-x-4 gap-y-2 border-b bg-background px-4 py-3 lg:-mx-6 lg:-mt-5 lg:px-6">
          <BackButton label="返回" onClick={close} />
          <h2 className="min-w-0 truncate text-base font-semibold">{item ? <>编辑 <span className={DATA_FONT}>{item.version}</span></> : "新建版本"}</h2>
          <span className="mr-auto text-xs text-muted-foreground" role="status">
            {busyRows.length ? (
              <span className="flex items-center gap-1.5">
                <Loader2 className="size-3.5 animate-spin" />
                处理安装包 {Math.round(draft.progress * 100)}%
              </span>
            ) : failedRows.length ? (
              <span className="text-destructive">{failedRows.length} 个安装包处理失败</span>
            ) : draft.dirty ? (
              "未保存"
            ) : null}
          </span>
          <Tooltip>
            <TooltipTrigger asChild>
              <Button size="sm" variant={canPublish ? "outline" : "default"} disabled={saving} onClick={() => void submit(false)}>
                {save.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
                {canPublish ? "保存草稿" : "保存"}
              </Button>
            </TooltipTrigger>
            <TooltipContent>Ctrl / ⌘ + S</TooltipContent>
          </Tooltip>
          {canPublish ? (
            <Button size="sm" disabled={saving || (assets.length === 0 && form.platform !== "web")} onClick={() => void submit(true)}>
              {publish.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Rocket className="size-3.5" />}
              保存并发布
            </Button>
          ) : null}
        </header>

        <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_19rem] 2xl:grid-cols-[9rem_minmax(0,1fr)_21rem]">
          <nav aria-label="分区" className="sticky top-32 hidden space-y-0.5 2xl:block">
            {SECTIONS.map((section) => {
              const invalid = (Object.keys(errors) as ReleaseFormField[]).some((field) => errors[field] && (SECTION_OF[field] ?? "basics") === section.id);
              return (
                <button
                  key={section.id}
                  type="button"
                  className="flex w-full items-center justify-between rounded-md px-3 py-1.5 text-left text-sm text-muted-foreground outline-none transition-colors hover:bg-foreground/[0.05] hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
                  onClick={() => scrollToSection(section.id)}
                >
                  {section.label}
                  {invalid ? <span className="size-1.5 rounded-full bg-destructive" aria-label="有误" /> : null}
                </button>
              );
            })}
          </nav>

          <div className="min-w-0 space-y-4">
            <Section
              id="packages"
              title="安装包"
              action={
                <Button variant="ghost" size="sm" className="h-8 text-muted-foreground" onClick={draft.addExternal}>
                  <Link2 className="size-3.5" />
                  外部地址
                </Button>
              }
            >
              <ReleaseStorageSelect targets={storageTargets.data} value={draft.storageName} onChange={draft.setStorageName} />
              {assets.map((row) => (
                <AssetCard
                  key={row.key}
                  item={row}
                  issues={draft.issues[row.key]}
                  onChange={(changes) => draft.updateAsset(row.key, changes)}
                  onRemove={() => draft.removeAsset(row)}
                  onRetry={() => draft.retryAsset(row)}
                  onCancel={() => row.abort?.abort()}
                  onInspect={() => void draft.inspectAsset(row.key)}
                  onUseExternal={() => draft.switchToExternal(row)}
                />
              ))}
              <PackageDropzone onFiles={draft.addFiles} compact={assets.length > 0} />
              <ErrorLine>{errors.assets}</ErrorLine>
            </Section>

            <Section id="basics" title="版本信息">
              <div className="grid gap-4 sm:grid-cols-3">
                <Field label="版本名" error={errors.version} auto={auto.version}>
                  <Input aria-label="版本名" aria-invalid={Boolean(errors.version)} value={form.version} placeholder="1.2.0" onChange={(event) => patch("version", event.target.value)} />
                </Field>
                <Field label="版本码" error={errors.versionCode} auto={auto.versionCode}>
                  <Input
                    aria-label="版本码"
                    aria-invalid={Boolean(errors.versionCode)}
                    className={cn(DATA_FONT, "placeholder:font-sans")}
                    inputMode="numeric"
                    value={form.versionCode}
                    placeholder="1020099"
                    onChange={(event) => patch("versionCode", event.target.value.replace(/\D/g, ""))}
                  />
                </Field>
                <Field label="平台" auto={auto.platform}>
                  <Select value={form.platform} onValueChange={(value) => patch("platform", value)}>
                    <SelectTrigger className="w-full" aria-label="平台">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {RELEASE_PLATFORMS.map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              </div>
              <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
                <Field label="标题">
                  <Input aria-label="标题" value={form.title} placeholder={primary?.appName && form.version ? `${primary.appName} ${form.version}` : "选填"} onChange={(event) => patch("title", event.target.value)} />
                </Field>
                <Field label="最低系统要求" auto={auto.minOsVersion}>
                  <Input aria-label="最低系统要求" value={form.minOsVersion} placeholder="如 Android 7.0" onChange={(event) => patch("minOsVersion", event.target.value)} />
                </Field>
              </div>
            </Section>

            <Section id="notes" title="更新说明">
              <ReleaseNotesEditor
                appKey={appKey}
                format={form.notesFormat}
                markdown={form.notesMarkdown}
                html={form.notes}
                onFormatChange={(value) => patch("notesFormat", value)}
                onMarkdownChange={(value) => patch("notesMarkdown", value)}
                onHtmlChange={(value) => patch("notes", value)}
              />
              <ErrorLine>{errors.notes}</ErrorLine>
            </Section>

            <Section id="tools" title="工具变更">
              <ReleaseToolChangesEditor appKey={appKey} rows={form.toolChanges} error={errors.toolChanges} onChange={(rows) => patch("toolChanges", rows)} />
            </Section>

            <Section id="policy" title="更新策略">
              <Choices label="更新类型" value={form.updateType} onChange={(value) => patch("updateType", value)} options={UPDATE_TYPES} />
              <Field label="最低支持版本码" error={errors.minSupportedCode} className="sm:max-w-64">
                <Input
                  aria-label="最低支持版本码"
                  className={cn(DATA_FONT, "placeholder:font-sans")}
                  inputMode="numeric"
                  value={form.minSupportedCode}
                  placeholder="不限"
                  onChange={(event) => patch("minSupportedCode", event.target.value.replace(/\D/g, ""))}
                />
              </Field>
            </Section>

            <Section id="audience" title="受众">
              <Choices label="可见范围" value={form.visibility} onChange={(value) => patch("visibility", value)} options={VISIBILITIES} />
              <AudienceFields appKey={appKey} form={form} errors={errors} patch={patch} channels={channels.data ?? []} />
            </Section>

            <Section id="rollout" title="放量">
              <RolloutPlanEditor plan={form.plan} bps={form.rolloutBps} onPlan={(plan) => patch("plan", plan)} onBps={(bps) => patch("rolloutBps", bps)} />
              <ErrorLine>{errors.plan}</ErrorLine>
            </Section>
          </div>

          <aside className="space-y-4 lg:sticky lg:top-32 lg:max-h-[calc(100vh-9rem)] lg:overflow-y-auto">
            <Summary appKey={appKey} form={form} releaseId={item?.id} versionCode={draft.versionCode} icon={primary?.icon} channel={channels.data?.find((channel) => String(channel.id) === form.channelId)?.name} />
          </aside>
        </div>

        {dragging ? (
          <div className="pointer-events-none fixed inset-4 z-40 grid place-items-center rounded-2xl border-2 border-dashed border-primary bg-background/95">
            <div className="flex flex-col items-center gap-3 text-sm font-medium">
              <Layers className="size-8" />
              松开以添加安装包
            </div>
          </div>
        ) : null}

        <AlertDialog open={confirming} onOpenChange={setConfirming}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>放弃未保存的修改？</AlertDialogTitle>
              <AlertDialogDescription>{busyRows.length ? "正在处理的安装包会中止，填写的内容不会保存。" : "填写的内容不会保存。"}</AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>继续编辑</AlertDialogCancel>
              <AlertDialogAction variant="destructive" onClick={onClose}>
                放弃
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>
      </div>
    </TooltipProvider>
  );
}

type Patch = ReturnType<typeof useReleaseDraft>["patch"];

function AudienceFields({
  appKey,
  form,
  errors,
  patch,
  channels
}: {
  appKey: string;
  form: ReleaseForm;
  errors: ReturnType<typeof useReleaseDraft>["errors"];
  patch: Patch;
  channels: NonNullable<ReturnType<typeof useReleaseChannelsQuery>["data"]>;
}) {
  const audiences = useReleaseAudiencesQuery(appKey);
  const conditions = [
    form.regions.length,
    form.locales.length,
    form.brands.length,
    form.deviceModels.length,
    form.abis.length,
    form.minOsApi || form.maxOsApi,
    form.minOsName || form.maxOsName,
    form.minSourceCode || form.maxSourceCode
  ].filter(Boolean).length;
  const lists = form.testerUserIds.length + form.testerDeviceIds.length + form.excludeUserIds.length + form.excludeDeviceIds.length;
  const overlap =
    form.testerUserIds.filter((id) => form.excludeUserIds.includes(id)).length + form.testerDeviceIds.filter((id) => form.excludeDeviceIds.includes(id)).length;
  const toggle = (key: "audienceIds" | "excludeAudienceIds", id: number) => {
    const other = key === "audienceIds" ? "excludeAudienceIds" : "audienceIds";
    if (form[key].includes(id)) return patch(key, form[key].filter((value) => value !== id));
    patch(key, [...form[key], id]);
    if (form[other].includes(id)) patch(other, form[other].filter((value) => value !== id));
  };
  return (
    <div className="space-y-4">
      <Field label="渠道" className="sm:max-w-64">
        <Select value={form.channelId} onValueChange={(value) => patch("channelId", value)}>
          <SelectTrigger className="w-full" aria-label="渠道">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="none">不限渠道</SelectItem>
            {channels.map((channel) => (
              <SelectItem key={channel.id} value={String(channel.id)}>
                <span className="flex items-center gap-2">
                  <ChannelDot color={channel.color} />
                  {channel.name}
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      {audiences.data?.length ? (
        <div className="grid gap-4 sm:grid-cols-2">
          {(["audienceIds", "excludeAudienceIds"] as const).map((key) => (
            <Field key={key} label={key === "audienceIds" ? "人群" : "排除人群"}>
              <div className="flex flex-wrap gap-1.5">
                {audiences.data.map((audience) => (
                  <Chip key={audience.id} on={form[key].includes(audience.id)} onClick={() => toggle(key, audience.id)}>
                    {audience.name}
                  </Chip>
                ))}
              </div>
            </Field>
          ))}
        </div>
      ) : null}
      <Fold title="基本条件" count={conditions} open={conditions > 0 || Boolean(errors.minOsApi || errors.minSourceCode)}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="地区">
            <RegionPicker value={form.regions} onChange={(value) => patch("regions", value)} />
          </Field>
          <Field label="语言">
            <LocalePicker value={form.locales} onChange={(value) => patch("locales", value)} />
          </Field>
          <Field label="品牌">
            <BrandPicker value={form.brands} onChange={(value) => patch("brands", value)} />
          </Field>
          <Field label="机型">
            <ModelPicker value={form.deviceModels} onChange={(value) => patch("deviceModels", value)} />
          </Field>
          <Field label="系统 API" error={errors.minOsApi}>
            <ApiLevelRange min={form.minOsApi} max={form.maxOsApi} onMin={(value) => patch("minOsApi", value)} onMax={(value) => patch("maxOsApi", value)} />
          </Field>
          <Field label="系统版本">
            <div className="flex items-center gap-2">
              <Input aria-label="最低系统版本" className={cn(DATA_FONT, "placeholder:font-sans")} placeholder="不限" value={form.minOsName} onChange={(event) => patch("minOsName", event.target.value.replace(/[^\d.]/g, ""))} />
              <span className="text-xs text-muted-foreground">至</span>
              <Input aria-label="最高系统版本" className={cn(DATA_FONT, "placeholder:font-sans")} placeholder="不限" value={form.maxOsName} onChange={(event) => patch("maxOsName", event.target.value.replace(/[^\d.]/g, ""))} />
            </div>
          </Field>
          <Field label="来源版本" error={errors.minSourceCode}>
            <SourceVersionRange appKey={appKey} min={form.minSourceCode} max={form.maxSourceCode} onMin={(value) => patch("minSourceCode", value)} onMax={(value) => patch("maxSourceCode", value)} />
          </Field>
          <Field label="设备架构">
            <div className="flex flex-wrap gap-1.5">
              {COMMON_ABIS.filter((abi) => abi !== "universal").map((abi) => (
                <Chip key={abi} on={form.abis.includes(abi)} onClick={() => patch("abis", form.abis.includes(abi) ? form.abis.filter((value) => value !== abi) : [...form.abis, abi])}>
                  <span className={DATA_FONT}>{abi}</span>
                </Chip>
              ))}
            </div>
          </Field>
        </div>
      </Fold>
      <Fold title="高级规则" count={countConditions(form.rule)} open={countConditions(form.rule) > 0 || Boolean(errors.rule)}>
        <RuleBuilder appKey={appKey} value={form.rule} onChange={(rule) => patch("rule", rule)} />
        <ErrorLine>{errors.rule}</ErrorLine>
      </Fold>
      <Fold title="内测与排除名单" count={lists} open={lists > 0}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="内测用户">
            <UserPicker appKey={appKey} value={form.testerUserIds} onChange={(value) => patch("testerUserIds", value)} tone="include" />
          </Field>
          <Field label="内测设备">
            <DevicePicker appKey={appKey} value={form.testerDeviceIds} onChange={(value) => patch("testerDeviceIds", value)} tone="include" />
          </Field>
          <Field label="排除用户">
            <UserPicker appKey={appKey} value={form.excludeUserIds} onChange={(value) => patch("excludeUserIds", value)} tone="exclude" />
          </Field>
          <Field label="排除设备">
            <DevicePicker appKey={appKey} value={form.excludeDeviceIds} onChange={(value) => patch("excludeDeviceIds", value)} tone="exclude" />
          </Field>
        </div>
        {overlap ? <p className="mt-3 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">{overlap} 项同时在两份名单中，按排除处理</p> : null}
      </Fold>
    </div>
  );
}

function Summary({
  appKey,
  form,
  releaseId,
  versionCode,
  icon,
  channel
}: {
  appKey: string;
  form: ReleaseForm;
  releaseId?: number;
  versionCode: number;
  icon?: React.ComponentProps<typeof AppIcon>["icon"];
  channel?: string;
}) {
  const first = form.plan.enabled ? (form.plan.stages[0]?.bps ?? 0) : form.rolloutBps;
  // 先序列化再防抖：对象每次渲染都是新引用
  const serialized = JSON.stringify({
    releaseId,
    platform: form.platform,
    versionCode,
    visibility: form.visibility,
    channelId: form.channelId === "none" ? undefined : Number(form.channelId),
    targeting: targetingOf(form),
    rolloutBps: first
  } satisfies ReleaseReachInput);
  const settled = useDebouncedValue(serialized, 600);
  const input = useMemo(() => {
    const parsed = JSON.parse(settled) as ReleaseReachInput;
    return parsed.versionCode ? parsed : null;
  }, [settled]);
  return (
    <>
      <div className="rounded-xl border bg-card p-4">
        <div className="flex items-center gap-3">
          <AppIcon icon={icon} size={44} />
          <div className="min-w-0">
            <div className={cn("truncate text-lg font-semibold", form.version && DATA_FONT)}>{form.version || "未命名"}</div>
            <div className="truncate text-xs text-muted-foreground">
              {platformLabel(form.platform)}，{channel ?? "不限渠道"}
            </div>
          </div>
        </div>
        <dl className="mt-4 grid grid-cols-2 gap-3 border-t pt-3 text-xs">
          <div>
            <dt className="text-muted-foreground">更新类型</dt>
            <dd className="mt-0.5 text-sm">{UPDATE_TYPES.find((type) => type.value === form.updateType)?.label}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground">{form.plan.enabled ? `首阶段，共 ${form.plan.stages.length} 段` : "灰度比例"}</dt>
            <dd className={cn("mt-0.5 text-sm", DATA_FONT)}>{formatBps(first)}</dd>
          </div>
        </dl>
      </div>
      <div className="rounded-xl border bg-card p-4">
        <h3 className="mb-3 text-sm font-medium">受众预估</h3>
        <ReachView appKey={appKey} input={input} />
      </div>
    </>
  );
}

function Section({ id, title, action, children }: { id: SectionId; title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section id={`release-section-${id}`} className="scroll-mt-32 rounded-xl border bg-card">
      <header className="flex min-h-12 items-center justify-between gap-3 border-b px-5 py-2">
        <h3 className="text-sm font-semibold">{title}</h3>
        {action}
      </header>
      <div className="space-y-4 p-5">{children}</div>
    </section>
  );
}

function Field({ label, error, auto, className, children }: { label: string; error?: string; auto?: string; className?: string; children: ReactNode }) {
  return (
    <div className={cn("min-w-0 space-y-1.5", className)}>
      <div className="flex h-5 items-center gap-1.5">
        <span className="text-xs font-medium">{label}</span>
        {auto ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex items-center gap-0.5 rounded-full bg-foreground/[0.07] px-1.5 text-[10px] leading-4 text-muted-foreground">
                <Sparkles className="size-2.5" />
                自动
              </span>
            </TooltipTrigger>
            <TooltipContent>读取自 {auto}</TooltipContent>
          </Tooltip>
        ) : null}
      </div>
      {children}
      <ErrorLine>{error}</ErrorLine>
    </div>
  );
}

function ErrorLine({ children }: { children?: string }) {
  return children ? (
    <p className="text-xs text-destructive" role="alert">
      {children}
    </p>
  ) : null;
}

function Choices<T extends string>({ label, value, onChange, options }: { label: string; value: T; onChange: (value: T) => void; options: Array<{ value: T; label: string; hint: string }> }) {
  return (
    <div className="grid gap-2 sm:grid-cols-3" role="group" aria-label={label}>
      {options.map((option) => (
        <button
          key={option.value}
          type="button"
          aria-pressed={value === option.value}
          className={cn(
            "rounded-lg border px-3 py-2.5 text-left outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
            value === option.value ? "border-foreground bg-foreground/[0.04]" : "hover:bg-foreground/[0.03]"
          )}
          onClick={() => onChange(option.value)}
        >
          <div className="text-sm font-medium">{option.label}</div>
          <div className="mt-0.5 text-xs text-muted-foreground">{option.hint}</div>
        </button>
      ))}
    </div>
  );
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      className={cn(
        "rounded-md border px-2.5 py-1 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
        on ? "border-foreground bg-foreground text-background" : "hover:bg-foreground/[0.05]"
      )}
      onClick={onClick}
    >
      {children}
    </button>
  );
}

function Fold({ title, count, open, children }: { title: string; count: number; open: boolean; children: ReactNode }) {
  const [expanded, setExpanded] = useState(open);
  // 校验出错时把这一段展开
  const [seen, setSeen] = useState(open);
  if (seen !== open) {
    setSeen(open);
    if (open) setExpanded(true);
  }
  return (
    <Collapsible open={expanded} onOpenChange={setExpanded} className="rounded-lg border">
      <CollapsibleTrigger className="flex w-full items-center gap-2 px-4 py-3 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring">
        {title}
        {count ? <span className={cn("rounded-full bg-foreground px-1.5 text-[11px] leading-4 text-background", DATA_FONT)}>{count}</span> : null}
        <ChevronDown className={cn("ml-auto size-4 text-muted-foreground transition-transform", expanded && "rotate-180")} />
      </CollapsibleTrigger>
      <CollapsibleContent className="border-t p-4">{children}</CollapsibleContent>
    </Collapsible>
  );
}
