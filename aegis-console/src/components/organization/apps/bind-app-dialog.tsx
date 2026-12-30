"use client";

import { useState } from "react";
import { AppWindow, Check, Loader2 } from "lucide-react";

import { AppMark } from "@/components/service-desk/desk-app-rail";
import { Segmented } from "@/components/traffic/traffic-kit";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import type { OrgBindableApp } from "@/lib/api/organization";
import { useOrg } from "@/lib/org-context";
import { useBindOrgAppMutation, useBindableAppsQuery } from "@/lib/org-hooks";
import { cn } from "@/lib/utils";
import { EmptyState, gatedToast, toastError } from "../org-kit";
import { Field, SearchInput } from "../section-kit";

type Mode = "owned" | "granted";

export function BindAppDialog({ mode, onClose }: { mode: Mode | null; onClose: () => void }) {
  return (
    <Dialog open={mode !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-lg" aria-describedby={undefined}>
        {mode ? <BindForm initial={mode} onClose={onClose} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function BindForm({ initial, onClose }: { initial: Mode; onClose: () => void }) {
  const { orgId } = useOrg();
  const [mode, setMode] = useState<Mode>(initial);
  const [keyword, setKeyword] = useState("");
  const [picked, setPicked] = useState<OrgBindableApp | null>(null);
  const query = useBindableAppsQuery(orgId, keyword);
  const bind = useBindOrgAppMutation(orgId);
  // 已归属别的组织的应用只能授权访问
  const blocked = (app: OrgBindableApp) => mode === "owned" && Boolean(app.ownerOrgName);
  const valid = picked !== null && !blocked(picked);

  const submit = async () => {
    if (!picked || !valid || bind.isPending) return;
    try {
      gatedToast(await bind.mutateAsync({ appId: picked.appId, owned: mode === "owned" }), "已绑定");
      onClose();
    } catch (error) {
      toastError(error);
    }
  };

  return (
    <form className="grid min-w-0 gap-4" onSubmit={(e) => { e.preventDefault(); void submit(); }}>
      <DialogHeader><DialogTitle>绑定应用</DialogTitle></DialogHeader>
      <Field label="方式">
        <Segmented ariaLabel="绑定方式" value={mode} onChange={setMode} options={[{ value: "owned", label: "归属" }, { value: "granted", label: "授权" }]} />
      </Field>
      <div className="grid min-w-0 gap-2">
        <SearchInput className="sm:w-full" value={keyword} onChange={setKeyword} placeholder="搜索应用" />
        <div role="radiogroup" aria-label="应用" className="h-72 overflow-y-auto rounded-xl border p-1">
          {query.isLoading ? (
            <div className="grid gap-1 p-1">{[0, 1, 2, 3, 4].map((i) => <Skeleton key={i} className="h-11 rounded-lg" />)}</div>
          ) : query.error && !query.data ? (
            <EmptyState icon={AppWindow} title={query.error.message || "加载失败"} />
          ) : query.data?.length ? query.data.map((app) => {
            const active = picked?.appId === app.appId;
            const disabled = blocked(app);
            return (
              <button
                key={app.appId}
                type="button"
                role="radio"
                aria-checked={active}
                disabled={disabled}
                onClick={() => setPicked(app)}
                className={cn(
                  "flex w-full items-center gap-3 rounded-lg px-2.5 py-2 text-left outline-none hover:bg-accent focus-visible:bg-accent disabled:cursor-not-allowed disabled:opacity-50",
                  active && !disabled && "bg-accent",
                )}
              >
                <AppMark appid={app.appId} name={app.appName} className="size-8 rounded-lg text-xs" />
                <span className="grid min-w-0 flex-1">
                  <span className="truncate text-sm font-medium">{app.appName}</span>
                  {app.appKey ? <span className="truncate font-mono text-xs text-muted-foreground">{app.appKey}</span> : null}
                </span>
                {app.ownerOrgName ? <span className="max-w-32 truncate text-xs text-muted-foreground">归属 {app.ownerOrgName}</span> : null}
                <Check className={cn("size-4 shrink-0", active && !disabled ? "" : "invisible")} />
              </button>
            );
          }) : <EmptyState icon={AppWindow} title="暂无应用" />}
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>取消</Button>
        <Button type="submit" disabled={!valid || bind.isPending}>
          {bind.isPending ? <Loader2 className="animate-spin" /> : null}
          绑定
        </Button>
      </DialogFooter>
    </form>
  );
}
