"use client";

import { useState } from "react";
import { toast } from "sonner";
import { CheckCircle2, FlaskConical, Plus, X, XCircle } from "lucide-react";
import type { ReleaseSimulation } from "@/lib/api/types";
import { useSimulateReleaseMutation } from "@/lib/release-hooks";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RichContent } from "@/components/ui/rich-editor";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import { UserPicker } from "./release-audience";
import { COMMON_ABIS, DATA_FONT, errorText, formatBytes, RELEASE_PLATFORMS, UpdateTypeBadge } from "./release-shared";

const FORCE_REASONS: Record<string, string> = {
  release: "目标版本为强制更新",
  skipped: "跨越的版本中有强制更新",
  unsupported: "当前版本低于最低支持版本"
};

const EMPTY = {
  versionCode: "",
  versionName: "",
  platform: "android",
  userId: "",
  deviceId: "",
  osVersion: "",
  osName: "",
  osVersionName: "",
  brand: "",
  deviceModel: "",
  locale: "zh-CN",
  region: "CN",
  country: "",
  province: "",
  city: "",
  isp: ""
};

/**
 * 模拟检测：以指定的客户端身份跑一遍真实的检测引擎，并列出每个候选版本的判定理由。
 */
export function ReleaseSimulator({ appKey }: { appKey: string }) {
  const simulate = useSimulateReleaseMutation(appKey);
  const [form, setForm] = useState(EMPTY);
  const [abis, setAbis] = useState<string[]>(["arm64-v8a"]);
  const [users, setUsers] = useState<number[]>([]);
  const [attributes, setAttributes] = useState<Array<{ key: string; value: string }>>([]);
  const [result, setResult] = useState<ReleaseSimulation | null>(null);

  const patch = (key: keyof typeof form, value: string) => setForm((state) => ({ ...state, [key]: value }));
  const text = (key: keyof typeof form, label: string, placeholder = "选填") => (
    <SimField label={label}>
      <Input aria-label={label} value={form[key]} placeholder={placeholder} onChange={(event) => patch(key, event.target.value)} />
    </SimField>
  );

  async function run() {
    try {
      setResult(
        await simulate.mutateAsync({
          versionCode: Number(form.versionCode) || 0,
          versionName: form.versionName.trim(),
          platform: form.platform,
          userId: users[0] ?? 0,
          deviceId: form.deviceId.trim(),
          abis,
          osVersion: Number(form.osVersion) || 0,
          osName: form.osName.trim(),
          osVersionName: form.osVersionName.trim(),
          brand: form.brand.trim(),
          deviceModel: form.deviceModel.trim(),
          locale: form.locale.trim(),
          region: form.region.trim().toUpperCase(),
          country: form.country.trim(),
          province: form.province.trim(),
          city: form.city.trim(),
          isp: form.isp.trim(),
          attributes: Object.fromEntries(attributes.filter((item) => item.key.trim()).map((item) => [item.key.trim(), item.value.trim()]))
        })
      );
    } catch (error) {
      toast.error(errorText(error, "模拟失败"));
    }
  }

  const check = result?.result;

  return (
    <div className="grid items-start gap-4 lg:grid-cols-[24rem_minmax(0,1fr)]">
      <form
        className="space-y-5 rounded-xl border bg-card p-4"
        onSubmit={(event) => {
          event.preventDefault();
          void run();
        }}
      >
        <SimGroup title="客户端">
          <SimField label="平台">
            <Select value={form.platform} onValueChange={(value) => patch("platform", value)}>
              <SelectTrigger className="w-full" aria-label="平台">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {RELEASE_PLATFORMS.filter((item) => item.value !== "all").map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </SimField>
          <SimField label="当前版本码">
            <Input aria-label="当前版本码" className={cn(DATA_FONT, "placeholder:font-sans")} inputMode="numeric" value={form.versionCode} placeholder="0" onChange={(event) => patch("versionCode", event.target.value.replace(/\D/g, ""))} />
          </SimField>
          {text("versionName", "当前版本名")}
          {text("deviceId", "设备 ID")}
          <div className="col-span-2">
            <SimField label="用户">
              <UserPicker appKey={appKey} tone="include" value={users} onChange={(value) => setUsers(value.slice(-1))} />
            </SimField>
          </div>
        </SimGroup>
        <SimGroup title="设备">
          {text("brand", "品牌")}
          {text("deviceModel", "机型")}
          {text("osName", "系统名称")}
          {text("osVersionName", "系统版本", "如 15")}
          <SimField label="系统 API">
            <Input aria-label="系统 API" className={cn(DATA_FONT, "placeholder:font-sans")} inputMode="numeric" value={form.osVersion} placeholder="选填" onChange={(event) => patch("osVersion", event.target.value.replace(/\D/g, ""))} />
          </SimField>
          <div className="col-span-2">
            <SimField label="架构">
              <div className="flex flex-wrap gap-1.5">
                {COMMON_ABIS.filter((abi) => abi !== "universal").map((abi) => (
                  <button
                    key={abi}
                    type="button"
                    aria-pressed={abis.includes(abi)}
                    className={cn(
                      "rounded-md border px-2.5 py-1 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring",
                      DATA_FONT,
                      abis.includes(abi) ? "border-foreground bg-foreground text-background" : "hover:bg-foreground/[0.05]"
                    )}
                    onClick={() => setAbis((list) => (list.includes(abi) ? list.filter((item) => item !== abi) : [...list, abi]))}
                  >
                    {abi}
                  </button>
                ))}
              </div>
            </SimField>
          </div>
        </SimGroup>
        <SimGroup title="地区">
          {text("locale", "语言")}
          {text("region", "地区码")}
          {text("country", "国家")}
          {text("province", "省份")}
          {text("city", "城市")}
          {text("isp", "运营商")}
        </SimGroup>
        <div className="space-y-2">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-medium">自定义属性</h3>
            <Button type="button" size="sm" variant="ghost" className="h-7" onClick={() => setAttributes((list) => [...list, { key: "", value: "" }])}>
              <Plus className="size-3.5" />
              添加
            </Button>
          </div>
          {attributes.map((item, index) => {
            const update = (next: Partial<typeof item>) => setAttributes((list) => list.map((row, i) => (i === index ? { ...row, ...next } : row)));
            return (
              <div key={index} className="flex gap-2">
                <Input aria-label="属性名" className={cn(DATA_FONT, "placeholder:font-sans")} placeholder="属性名" value={item.key} onChange={(event) => update({ key: event.target.value })} />
                <Input aria-label="属性值" placeholder="值" value={item.value} onChange={(event) => update({ value: event.target.value })} />
                <Button type="button" size="icon" variant="ghost" className="shrink-0" aria-label="移除属性" onClick={() => setAttributes((list) => list.filter((_, i) => i !== index))}>
                  <X className="size-4" />
                </Button>
              </div>
            );
          })}
        </div>
        <Button type="submit" className="w-full" disabled={simulate.isPending}>
          <FlaskConical className="size-4" />
          {simulate.isPending ? "检测中" : "模拟检测"}
        </Button>
      </form>

      <div className="space-y-4">
        {simulate.isPending ? (
          <div className="space-y-3">
            <Skeleton className="h-24 w-full rounded-xl" />
            <Skeleton className="h-48 w-full rounded-xl" />
          </div>
        ) : !check ? (
          <div className="flex h-full min-h-48 items-center justify-center rounded-xl border border-dashed text-sm text-muted-foreground">
            暂无检测结果
          </div>
        ) : (
          <>
            <div className="rounded-xl border bg-card p-4">
              {check.hasUpdate && check.release ? (
                <div className="space-y-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <CheckCircle2 className="size-4 text-emerald-600 dark:text-emerald-400" />
                    <span className="text-sm font-semibold">
                      收到 <span className={DATA_FONT}>{check.release.version}</span>
                    </span>
                    <UpdateTypeBadge value={check.updateType} />
                    {check.release.channel ? <Badge variant="outline">{check.release.channel.name}</Badge> : null}
                  </div>
                  {check.forceReason ? <p className="text-xs text-muted-foreground">{FORCE_REASONS[check.forceReason]}</p> : null}
                  {check.asset ? (
                    <p className="text-xs text-muted-foreground">
                      安装包 <span className={DATA_FONT}>{check.asset.abi}</span>，{formatBytes(check.asset.fileSize)}
                    </p>
                  ) : (
                    <p className="text-xs text-destructive">该版本没有可用的安装包</p>
                  )}
                  {check.changelog && check.changelog.length > 1 ? (
                    <div className="space-y-2 border-t pt-3">
                      <p className="text-xs text-muted-foreground">将跨越 {check.changelog.length} 个版本</p>
                      {check.changelog.map((entry) => (
                        <div key={entry.versionCode} className="space-y-1">
                          <div className="flex items-center gap-2 text-xs">
                            <span className={cn("font-medium", DATA_FONT)}>{entry.version}</span>
                            {entry.updateType !== "optional" ? <UpdateTypeBadge value={entry.updateType} /> : null}
                          </div>
                          {entry.notes ? <RichContent html={entry.notes} className="text-xs" /> : null}
                        </div>
                      ))}
                    </div>
                  ) : null}
                </div>
              ) : (
                <div className="flex items-center gap-2 text-sm">
                  <XCircle className="size-4 text-muted-foreground" />
                  没有可下发的新版本
                </div>
              )}
            </div>

            <div className="overflow-hidden rounded-xl border bg-card">
              <div className="border-b px-4 py-2 text-xs font-medium text-muted-foreground">候选版本判定</div>
              {result.decisions.length === 0 ? (
                <p className="px-4 py-6 text-center text-sm text-muted-foreground">当前没有下发中或待发布的版本</p>
              ) : (
                <div className="divide-y">
                  {result.decisions.map((decision) => (
                    <div key={decision.releaseId} className="flex items-center gap-3 px-4 py-2.5 text-sm">
                      {decision.eligible ? (
                        <CheckCircle2 className="size-4 shrink-0 text-emerald-600 dark:text-emerald-400" />
                      ) : (
                        <XCircle className="size-4 shrink-0 text-muted-foreground" />
                      )}
                      <span className={cn("w-24 shrink-0 font-medium", DATA_FONT)}>{decision.version}</span>
                      <span className={cn("w-24 shrink-0 text-xs text-muted-foreground", DATA_FONT)}>{decision.versionCode}</span>
                      <span className="min-w-0 flex-1 text-muted-foreground">{decision.reason}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  );
}

function SimGroup({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <fieldset>
      <legend className="mb-2 text-sm font-medium">{title}</legend>
      <div className="grid grid-cols-2 gap-3">{children}</div>
    </fieldset>
  );
}

function SimField({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0 space-y-1.5">
      <Label className="text-xs text-muted-foreground">{label}</Label>
      {children}
    </div>
  );
}
