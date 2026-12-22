"use client";

import { useState } from "react";
import { parseAsInteger, useQueryState } from "nuqs";
import { Globe, KeyRound, Loader2, ShieldCheck, Trash2, TriangleAlert } from "lucide-react";
import { SwitchRow } from "@/components/apps/app-config-primitives";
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
import { Skeleton } from "@/components/ui/skeleton";
import type { StorageCDNInput } from "@/lib/api/storage-resource";
import type { StorageSource } from "@/lib/api/storage-center";
import type { StorageCDNConfig } from "@/lib/api/types";
import {
  useCDNConfigQuery,
  useDeleteCDNConfigMutation,
  useStorageCatalog,
  useUpsertCDNConfigMutation
} from "@/lib/storage-center-hooks";
import { useStorageScope } from "@/lib/storage-scope";
import { cn } from "@/lib/utils";
import { StorageCard, StorageEmpty, attempt, errorText } from "./storage-kit";
import { StorageBrandBadge, providerMeta } from "./storage-shared";

type CDNForm = Omit<StorageCDNInput, "cacheMaxAge" | "signUrlTtl"> & { cacheMaxAge: string; signUrlTtl: string };

const CACHE_PRESETS = [
  { value: "0", label: "不缓存" },
  { value: "300", label: "5 分钟" },
  { value: "86400", label: "1 天" },
  { value: "2592000", label: "30 天" }
] as const;

function seed(cdn?: StorageCDNConfig | null): CDNForm {
  return {
    cdnDomain: cdn?.cdnDomain ?? "",
    cdnProtocol: cdn?.cdnProtocol === "http" ? "http" : "https",
    cacheMaxAge: String(cdn?.cacheMaxAge ?? 0),
    signUrlEnabled: Boolean(cdn?.signUrlEnabled),
    // 已配置的密钥不出网，留空即不修改
    signUrlSecret: "",
    signUrlTtl: String(cdn?.signUrlTtl ?? 3600),
    refererWhitelist: cdn?.refererWhitelist ?? [],
    refererBlacklist: cdn?.refererBlacklist ?? [],
    ipWhitelist: cdn?.ipWhitelist ?? []
  };
}

export function StorageCDNPanel() {
  const { sources, providers, loading, error, overview } = useStorageCatalog();
  const [selected, setSelected] = useQueryState("source", parseAsInteger.withOptions({ history: "replace" }));
  const source = sources.find((item) => item.id === selected) ?? sources[0];

  if (loading) return <Skeleton className="h-96 rounded-2xl" />;
  if (!overview) return <StorageEmpty icon={TriangleAlert} title={errorText(error, "加载失败")} />;
  if (!source) return <StorageEmpty icon={Globe} title="暂无存储源" />;

  return (
    <div className="grid items-start gap-4 lg:grid-cols-[256px_minmax(0,1fr)]">
      <nav aria-label="存储源" className="flex gap-1 overflow-x-auto rounded-2xl border bg-card p-1.5 lg:flex-col">
        {sources.map((item) => (
          <button
            key={item.id}
            type="button"
            aria-current={item.id === source.id ? "true" : undefined}
            onClick={() => setSelected(item.id)}
            className={cn(
              "flex shrink-0 items-center gap-2.5 rounded-xl px-2.5 py-2 text-left text-sm transition-colors hover:bg-muted/60",
              item.id === source.id && "bg-muted font-medium"
            )}
          >
            <StorageBrandBadge meta={providerMeta(providers, item.provider)} provider={item.provider} size="sm" />
            <span className="truncate">{item.config_name}</span>
          </button>
        ))}
      </nav>
      <CDNEditor key={source.id} source={source} />
    </div>
  );
}

function CDNEditor({ source }: { source: StorageSource }) {
  const { can } = useStorageScope();
  const query = useCDNConfigQuery(source.id);
  const upsert = useUpsertCDNConfigMutation();
  const remove = useDeleteCDNConfigMutation();
  const [draft, setDraft] = useState<CDNForm | null>(null);
  const [clearing, setClearing] = useState(false);
  const cdn = query.data;
  const form = draft ?? seed(cdn);
  const patch = (next: Partial<CDNForm>) => setDraft({ ...form, ...next });
  const editable = can("cdn.write");

  if (query.isLoading) return <Skeleton className="h-96 rounded-2xl" />;
  if (query.error) return <StorageEmpty icon={TriangleAlert} title={errorText(query.error, "加载失败")} />;

  async function save() {
    const done = await attempt(
      () =>
        upsert.mutateAsync({
          configId: source.id,
          data: {
            ...form,
            cdnDomain: form.cdnDomain.trim(),
            cacheMaxAge: Number.parseInt(form.cacheMaxAge, 10) || 0,
            signUrlTtl: Number.parseInt(form.signUrlTtl, 10) || 3600
          }
        }),
      { success: "已保存", failure: "保存失败" }
    );
    if (done) setDraft(null);
  }

  return (
    <div className="min-w-0 space-y-4">
      {/* 没有编辑权时整组控件只读 */}
      <fieldset disabled={!editable} className="min-w-0 space-y-4">
        <StorageCard
          title="CDN 加速"
          icon={Globe}
          aside={
            cdn ? (
              <Badge variant="success" size="sm">
                已配置
              </Badge>
            ) : null
          }
          bodyClassName="space-y-4"
        >
          <div className="grid gap-4 sm:grid-cols-[minmax(0,1fr)_auto]">
            <Field label="域名">
              <Input
                value={form.cdnDomain}
                aria-label="CDN 域名"
                placeholder="cdn.example.com"
                className="font-mono"
                onChange={(e) => patch({ cdnDomain: e.target.value })}
              />
            </Field>
            <Field label="协议">
              <Segmented
                ariaLabel="协议"
                size="default"
                value={form.cdnProtocol}
                onChange={(cdnProtocol) => patch({ cdnProtocol })}
                options={[
                  { value: "https", label: "HTTPS" },
                  { value: "http", label: "HTTP" }
                ]}
              />
            </Field>
          </div>
          <Field label="服务器转发的缓存时长">
            <div className="flex flex-wrap items-center gap-2">
              <Segmented ariaLabel="缓存时长" value={form.cacheMaxAge} onChange={(cacheMaxAge) => patch({ cacheMaxAge })} options={CACHE_PRESETS} />
              <Input
                value={form.cacheMaxAge}
                inputMode="numeric"
                aria-label="缓存秒数"
                className="h-8 w-28 font-mono text-xs"
                onChange={(e) => patch({ cacheMaxAge: e.target.value.replace(/[^\d]/g, "") })}
              />
              <span className="text-xs text-muted-foreground">秒</span>
            </div>
          </Field>
        </StorageCard>

        <StorageCard title="签名链接" icon={KeyRound} bodyClassName="space-y-4">
          <SwitchRow label="启用签名" checked={form.signUrlEnabled} disabled={!editable} onChange={(signUrlEnabled) => patch({ signUrlEnabled })} />
          {form.signUrlEnabled ? (
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="签名密钥">
                <Input
                  type="password"
                  autoComplete="new-password"
                  aria-label="签名密钥"
                  value={form.signUrlSecret}
                  placeholder={cdn?.signUrlSecretSet ? "已配置，留空不修改" : ""}
                  className="font-mono"
                  onChange={(e) => patch({ signUrlSecret: e.target.value })}
                />
              </Field>
              <Field label="有效期（秒）">
                <Input
                  value={form.signUrlTtl}
                  inputMode="numeric"
                  aria-label="有效期"
                  className="font-mono"
                  onChange={(e) => patch({ signUrlTtl: e.target.value.replace(/[^\d]/g, "") })}
                />
              </Field>
            </div>
          ) : null}
        </StorageCard>

        <StorageCard title="防盗链" icon={ShieldCheck} bodyClassName="space-y-4">
          <Field label="Referer 白名单">
            <ChipInput
              value={form.refererWhitelist}
              ariaLabel="Referer 白名单"
              placeholder="example.com *.example.com"
              onChange={(refererWhitelist) => patch({ refererWhitelist })}
            />
          </Field>
          <Field label="Referer 黑名单">
            <ChipInput
              value={form.refererBlacklist}
              ariaLabel="Referer 黑名单"
              placeholder="bad.example.com"
              onChange={(refererBlacklist) => patch({ refererBlacklist })}
            />
          </Field>
          <Field label="IP 白名单">
            <ChipInput
              value={form.ipWhitelist}
              ariaLabel="IP 白名单"
              placeholder="10.0.0.0/8 203.0.113.7"
              onChange={(ipWhitelist) => patch({ ipWhitelist })}
            />
          </Field>
        </StorageCard>
      </fieldset>

      <div className="flex items-center gap-2">
        {cdn && can("cdn.delete") ? (
          <Button variant="ghost" className="text-destructive hover:text-destructive" disabled={remove.isPending} onClick={() => setClearing(true)}>
            <Trash2 className="size-4" />
            清除配置
          </Button>
        ) : null}
        {editable ? (
          <div className="ml-auto flex gap-2">
            {draft ? (
              <Button variant="ghost" onClick={() => setDraft(null)}>
                还原
              </Button>
            ) : null}
            <Button onClick={save} disabled={!draft || upsert.isPending}>
              {upsert.isPending ? <Loader2 className="size-4 animate-spin" /> : null}
              保存
            </Button>
          </div>
        ) : null}
      </div>

      <AlertDialog open={clearing} onOpenChange={setClearing}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>清除 {source.config_name} 的 CDN 与防盗链配置？来源与 IP 限制随即失效。</AlertDialogTitle>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={async () => {
                if (await attempt(() => remove.mutateAsync(source.id), { success: "已清除", failure: "清除失败" })) setDraft(null);
                setClearing(false);
              }}
            >
              清除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
