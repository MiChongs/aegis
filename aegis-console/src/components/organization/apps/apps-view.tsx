"use client";

import { useState, type ReactNode } from "react";
import Link from "next/link";
import { AppWindow, KeyRound, Link2, Unlink } from "lucide-react";
import { toast } from "sonner";

import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Button } from "@/components/ui/button";
import type { OrgAppBinding } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useOrgAppsQuery, useUnbindOrgAppMutation } from "@/lib/org-hooks";
import { CodeChip, ConfirmDialog, EmptyState, SectionCard, toastError } from "../org-kit";
import { Loadable, LoadError, SearchInput, SectionPage, TimeText, Toolbar, placeholders } from "../section-kit";
import { BindAppDialog } from "./bind-app-dialog";

const PLACEHOLDER: OrgAppBinding[] = placeholders(4, (i) => ({
  orgId: "", appId: -i - 1, appName: "应用名称", appKey: "app-key", owned: i < 2, createdAt: "2026-01-01T00:00:00Z",
}));

export function AppsView() {
  return <SectionPage title="应用"><Content /></SectionPage>;
}

function Content() {
  const { orgId, canWide, writable } = useOrg();
  const query = useOrgAppsQuery(orgId);
  const unbind = useUnbindOrgAppMutation(orgId);
  const [keyword, setKeyword] = useState("");
  const [binding, setBinding] = useState<"owned" | "granted" | null>(null);
  const [unbinding, setUnbinding] = useState<OrgAppBinding | null>(null);
  const canBind = writable && canWide("org:app:bind");
  const text = keyword.toLowerCase();
  const apps = (query.isLoading ? PLACEHOLDER : query.data ?? [])
    .filter((a) => !text || a.appName.toLowerCase().includes(text) || a.appKey?.toLowerCase().includes(text));

  const doUnbind = async () => {
    if (!unbinding) return;
    try {
      await unbind.mutateAsync(unbinding.appId);
      toast.success("已解绑");
      setUnbinding(null);
    } catch (error) {
      toastError(error);
    }
  };

  const group = (owned: boolean, title: string, icon: typeof AppWindow, empty: string) => {
    const items = apps.filter((a) => a.owned === owned);
    const action: ReactNode = canBind ? (
      <Button size="sm" variant="outline" onClick={() => setBinding(owned ? "owned" : "granted")}><Link2 />绑定</Button>
    ) : null;
    return (
      <SectionCard title={<>{title}<span className="ml-2 font-normal text-muted-foreground tabular-nums">{items.length}</span></>} actions={action}>
        {items.length === 0 ? <EmptyState icon={icon} title={empty} /> : (
          <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
            {items.map((app) => <AppRow key={app.appId} app={app} onUnbind={canBind ? () => setUnbinding(app) : undefined} />)}
          </ul>
        )}
      </SectionCard>
    );
  };

  return (
    <div className="flex flex-col gap-4">
      <Toolbar><SearchInput value={keyword} onChange={setKeyword} placeholder="名称、App Key" /></Toolbar>
      {query.error && !query.data ? <LoadError error={query.error} onRetry={() => query.refetch()} /> : (
        <Loadable loading={query.isLoading}>
          <div className="grid gap-4">
            {group(true, "归属应用", AppWindow, "暂无归属应用")}
            {group(false, "授权应用", KeyRound, "暂无授权应用")}
          </div>
        </Loadable>
      )}
      <BindAppDialog mode={binding} onClose={() => setBinding(null)} />
      <ConfirmDialog
        open={unbinding !== null}
        onOpenChange={(open) => !open && setUnbinding(null)}
        title={`解绑「${unbinding?.appName ?? ""}」`}
        description={unbinding?.owned ? "应用不再归属本组织，数据不受影响。" : "本组织不再能访问该应用。"}
        confirmText="解绑"
        danger
        pending={unbind.isPending}
        onConfirm={doUnbind}
      />
    </div>
  );
}

function AppRow({ app, onUnbind }: { app: OrgAppBinding; onUnbind?: () => void }) {
  const title = <span className="truncate text-sm font-medium">{app.appName}</span>;
  return (
    <li className="group relative flex min-w-0 items-center gap-3 rounded-xl border p-3 transition-colors has-[a]:hover:border-foreground/25">
      <AppMark appid={app.appId} name={app.appName} className="size-9 rounded-xl text-sm" />
      <div className="grid min-w-0 flex-1 gap-1">
        {app.appKey ? (
          // 链接铺满整行，其上的复制与解绑各自抬高一层
          <Link href={`/apps/${encodeURIComponent(app.appKey)}`} className="flex min-w-0 rounded outline-none after:absolute after:inset-0 after:rounded-xl focus-visible:after:ring-2 focus-visible:after:ring-ring/50">
            {title}
          </Link>
        ) : title}
        <span className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
          {app.appKey ? <span className="relative z-[1] min-w-0"><CodeChip code={app.appKey} /></span> : null}
          <TimeText value={app.createdAt} className="relative z-[1]" />
        </span>
      </div>
      {onUnbind ? (
        <Button size="icon-sm" variant="ghost" className="relative z-[1] hover:text-destructive" aria-label={`解绑 ${app.appName}`} onClick={onUnbind}><Unlink /></Button>
      ) : null}
    </li>
  );
}
