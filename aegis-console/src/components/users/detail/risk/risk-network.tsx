"use client";

/**
 * 「设备与网络」子页：设备卡片（型号、系统、风险标记、相似设备）与 IP 表（网络类型、属地、运营商）。
 */
import Link from "next/link";
import { Sparkles } from "lucide-react";

import { remaining } from "@/components/risk/kit/humanize";
import { KIND_LABEL } from "@/components/risk/kit/labels";
import { Badge } from "@/components/ui/badge";
import { CountryFlag } from "@/components/ui/country-flag";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import type { EntityUse } from "@/lib/api/risk";
import { cn } from "@/lib/utils";

import { Panel } from "../user-detail-shared";
import {
  DeviceIcon, Empty, LIST_TONE, Meta, MoreButton, NetBadge, Pill, RowsSkeleton, When, deviceSystem, deviceTitle, ipNetOf, ipOperator, ipPlace,
  languageName, placeText, twinName, uniqText, useExpand, type Lookup,
} from "./risk-kit";

export function RiskNetwork({ devices, ips, appKey, look, loading }: {
  devices: EntityUse[]; ips: EntityUse[]; appKey: string; look: Lookup; loading: boolean;
}) {
  return (
    <div className="flex flex-col gap-4">
      <Devices devices={devices} appKey={appKey} look={look} loading={loading} />
      <IPs ips={ips} loading={loading} />
    </div>
  );
}

function Devices({ devices, appKey, look, loading }: { devices: EntityUse[]; appKey: string; look: Lookup; loading: boolean }) {
  const more = useExpand(6);
  return (
    <Panel title="设备" action={devices.length ? <span className="text-xs text-muted-foreground tabular-nums">{devices.length}</span> : undefined}>
      {loading ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">{Array.from({ length: 3 }).map((_, i) => <Skeleton key={i} className="h-28 rounded-xl" />)}</div>
      ) : !devices.length ? (
        <Empty text="暂无设备" />
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {more.take(devices).map((d, i) => <DeviceCard key={d.value} use={d} latest={i === 0} appKey={appKey} look={look} />)}
          </div>
          <MoreButton total={devices.length} shown={more.limit} open={more.open} onToggle={more.toggle} />
        </>
      )}
    </Panel>
  );
}

function DeviceCard({ use, latest, appKey, look }: { use: EntityUse; latest: boolean; appKey: string; look: Lookup }) {
  const fp = look.fingerprint(use.value);
  const lists = (use.lists ?? []).filter((l) => !remaining(l.exp).expired);
  const blocked = lists.some((l) => l.kind === "block") || look.deviceNode(use.value)?.props?.banned === true;
  const similar = (use.similar ?? []).filter((n) => n.score >= 0.9).sort((a, b) => Number(b.banned) - Number(a.banned) || b.score - a.score);
  const bannedTwins = similar.filter((n) => n.banned).length;
  const risky = blocked || bannedTwins > 0;
  const env = uniqText([fp.app_version ? `v${fp.app_version}` : "", languageName(fp.locale), placeText(use.country, null, use.city)]);

  return (
    <article className={cn("flex min-w-0 flex-col gap-2.5 rounded-xl border p-3.5", risky && "border-rose-300/70 dark:border-rose-500/40")}>
      <header className="flex items-start gap-3">
        <span className={cn("grid size-9 shrink-0 place-items-center rounded-lg bg-muted", risky && "bg-rose-500/10 text-rose-600 dark:text-rose-400")}>
          <DeviceIcon fp={fp} className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-1.5">
            <h4 className="truncate text-sm font-medium" title={deviceTitle(fp)}>{deviceTitle(fp) || "未知型号"}</h4>
            {latest ? <Badge variant="secondary" size="sm">最近</Badge> : null}
          </div>
          <Meta parts={[deviceSystem(fp), ...env]} />
        </div>
      </header>
      {fp.emulator === "true" || fp.rooted === "true" || lists.length ? (
        <div className="flex flex-wrap gap-1">
          {fp.emulator === "true" ? <Pill tone="danger">模拟器</Pill> : null}
          {fp.rooted === "true" ? <Pill tone="warning">Root</Pill> : null}
          {lists.map((l) => <Pill key={l.id} tone={LIST_TONE[l.kind] ?? "muted"} title={l.reason}>{KIND_LABEL[l.kind] ?? "名单"}</Pill>)}
        </div>
      ) : null}
      {similar.length ? (
        <div className={cn("rounded-lg px-2.5 py-2 text-xs", bannedTwins ? "bg-rose-500/10" : "bg-muted/60")}>
          <div className="flex items-center gap-1.5 font-medium">
            <Sparkles className="size-3.5 shrink-0" />
            相似设备 {similar.length}
            {bannedTwins ? <span className="text-rose-600 dark:text-rose-400">· 已封 {bannedTwins}</span> : null}
          </div>
          <ul className="mt-1 space-y-0.5">
            {similar.slice(0, 3).map((n) => (
              <li key={n.deviceId} className="flex items-center justify-between gap-2">
                {n.userId ? (
                  <Link href={`/app-users/${appKey}/${n.userId}?tab=risk`} className="min-w-0 truncate underline-offset-4 hover:underline">{twinName(n)}</Link>
                ) : (
                  <span className="min-w-0 truncate">{twinName(n)}</span>
                )}
                <span className={cn("shrink-0 tabular-nums", n.banned ? "text-rose-600 dark:text-rose-400" : "text-muted-foreground")}>{Math.round(n.score * 100)}%</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <footer className="mt-auto flex items-center justify-between gap-2 border-t pt-2 text-[11px] text-muted-foreground">
        <span className="min-w-0 truncate font-mono" title={use.value}>{use.value}</span>
        <span className="shrink-0 tabular-nums"><When iso={use.lastSeen} /> · {use.count}</span>
      </footer>
    </article>
  );
}

function IPs({ ips, loading }: { ips: EntityUse[]; loading: boolean }) {
  const more = useExpand(12);
  return (
    <Panel title="IP" action={ips.length ? <span className="text-xs text-muted-foreground tabular-nums">{ips.length}</span> : undefined} bodyClassName="px-0 py-0">
      {loading ? (
        <div className="p-4"><RowsSkeleton rows={5} /></div>
      ) : !ips.length ? (
        <Empty text="暂无 IP" />
      ) : (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="pl-4 sm:pl-5">地址</TableHead>
                <TableHead>网络</TableHead>
                <TableHead>属地</TableHead>
                <TableHead>运营商</TableHead>
                <TableHead className="text-right">次数</TableHead>
                <TableHead className="pr-4 text-right sm:pr-5">最近</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {more.take(ips).map((p) => {
                const lists = (p.lists ?? []).filter((l) => !remaining(l.exp).expired);
                const line = p.net?.v6 && p.net.line && p.net.line !== p.value ? p.net.line : "";
                return (
                  <TableRow key={p.value}>
                    <TableCell className="max-w-[18rem] pl-4 sm:pl-5">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <span className="truncate font-mono text-[13px]" title={line ? `线路 ${line}` : p.value}>{p.value}</span>
                        {lists.map((l) => <Pill key={l.id} tone={LIST_TONE[l.kind] ?? "muted"} title={l.reason}>{KIND_LABEL[l.kind] ?? "名单"}</Pill>)}
                        {p.net?.vpn ? <Pill tone="warning">VPN</Pill> : p.net?.proxy ? <Pill tone="warning">代理</Pill> : null}
                      </div>
                    </TableCell>
                    <TableCell><NetBadge net={ipNetOf(p)} /></TableCell>
                    <TableCell>
                      <span className="inline-flex items-center gap-1.5">
                        {/^[A-Za-z]{2}$/.test(p.country) ? <CountryFlag code={p.country} size={14} /> : null}
                        <span className="truncate">{ipPlace(p) || "—"}</span>
                      </span>
                    </TableCell>
                    <TableCell className="max-w-[14rem]">
                      <span className="block truncate" title={p.net?.asName || undefined}>{ipOperator(p) || "—"}</span>
                    </TableCell>
                    <TableCell className="text-right tabular-nums">{p.count}</TableCell>
                    <TableCell className="pr-4 text-right text-muted-foreground sm:pr-5"><When iso={p.lastSeen} /></TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
          <div className="px-3 pb-2"><MoreButton total={ips.length} shown={more.limit} open={more.open} onToggle={more.toggle} /></div>
        </>
      )}
    </Panel>
  );
}
