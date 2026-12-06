"use client";

/**
 * 风控标签页顶部：一行结论。
 *
 * 左边是风险等级徽标与最近一次评估时间，右边是时间范围、「处置」「解除」；下面四个数字卡：
 * 最高风险分、被拦次数、关联账号、名单状态。处置的单项动作（拉黑、封号、观察、白名单、防火墙）走同一个确认弹窗，
 * 删除风险账号与解除风控走 RiskOpsFlow（风控中心「账号处置」同一套流程）。
 */
import { useState } from "react";
import { useRouter } from "next/navigation";
import NumberFlow from "@number-flow/react";
import { Ban, ChevronDown, Globe, Link2, ListChecks, ShieldAlert, ShieldCheck, ShieldQuestion, Siren, UserX, type LucideIcon } from "lucide-react";
import { toast } from "sonner";

import type { Relation } from "@/components/risk/graph/graph-model";
import { RiskOpsFlow, type RiskOpsMode } from "@/components/risk/ops/risk-ops-flow";
import { remaining, scoreWord } from "@/components/risk/kit/humanize";
import { DURATION_PRESETS, KIND_LABEL, formatWindow } from "@/components/risk/kit/labels";
import { Segmented } from "@/components/traffic/traffic-kit";
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter,
  AlertDialogHeader, AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { BanLevel, DisposeInput, ListEntry, UserRiskProfile } from "@/lib/api/risk";
import { useDispose } from "@/lib/risk-hooks";
import { cn } from "@/lib/utils";

import { StatTile } from "../user-detail-shared";
import { LIST_TONE, TILE_TONE, TONE_TEXT, When, scoreTone, type Lookup, type Tone } from "./risk-kit";

interface DisposeAction {
  key: string;
  title: string;
  icon: LucideIcon;
  danger: boolean;
  input: Omit<DisposeInput, "durationSeconds" | "reason">;
}

/** 名单状态：用户本人的名单优先，其次是用过的设备与 IP */
function listState(profile?: UserRiskProfile): { label: string; tone: Tone; hint: string } {
  const live = (es?: ListEntry[] | null) => (es ?? []).filter((e) => !remaining(e.exp).expired);
  const own = live(profile?.lists);
  const order = ["block", "watch", "allow"];
  const top = [...own].sort((a, b) => order.indexOf(a.kind) - order.indexOf(b.kind))[0];
  const devices = (profile?.devices ?? []).filter((d) => live(d.lists).some((e) => e.kind === "block")).length;
  const ips = (profile?.ips ?? []).filter((p) => live(p.lists).some((e) => e.kind === "block")).length;
  const others = [devices ? `设备 ${devices}` : "", ips ? `IP ${ips}` : ""].filter(Boolean).join(" · ");
  if (top) {
    return { label: KIND_LABEL[top.kind] ?? "名单", tone: LIST_TONE[top.kind] ?? "muted", hint: [remaining(top.exp).text, others && `另有${others}`].filter(Boolean).join(" · ") };
  }
  if (others) return { label: "设备或 IP 被拉黑", tone: "danger", hint: others };
  return { label: "无", tone: "muted", hint: "" };
}

export function RiskSummary({
  appKey, appId, userId, name, account, profile, relations, days, onDays, loading, refreshing, look,
}: {
  appKey: string; appId: number; userId: number; name: string; account?: string; profile?: UserRiskProfile;
  relations: Relation[]; days: number; onDays: (d: number) => void; loading: boolean; refreshing: boolean; look: Lookup;
}) {
  const s = profile?.summary;
  const total = s?.total ?? 0;
  const max = s?.maxScore ?? 0;
  const word = scoreWord(max);
  const level = total ? { label: word.label, tone: word.tone } : { label: "无评估", tone: "muted" as Tone };
  const list = listState(profile);
  const strong = relations.filter((r) => r.strength >= 85).length;
  const alerts = profile?.alerts?.length ?? 0;
  const pending = (profile?.cases ?? []).filter((c) => c.status === "pending").length;

  return (
    <Card className="gap-0 py-0">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b px-4 py-3 sm:px-5">
        <div className="flex min-w-0 items-center gap-2.5">
          {loading ? (
            <Skeleton className="h-6 w-20 rounded-full" />
          ) : (
            <Badge variant={TILE_TONE[level.tone] === "default" ? "secondary" : TILE_TONE[level.tone]} size="lg">
              <ShieldAlert />
              {level.label}
            </Badge>
          )}
          {s?.lastSeen ? <When iso={s.lastSeen} className="text-xs text-muted-foreground" /> : null}
          {alerts ? <Badge variant="danger" size="sm"><Siren />告警 {alerts}</Badge> : null}
          {pending ? <Badge variant="warning" size="sm"><ListChecks />待复核 {pending}</Badge> : null}
          {refreshing ? <span className="text-xs text-muted-foreground">更新中</span> : null}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <ToggleGroup type="single" size="sm" variant="outline" value={String(days)} onValueChange={(v) => v && onDays(Number(v))} aria-label="时间范围">
            {[7, 30, 90, 180].map((d) => (
              <ToggleGroupItem key={d} value={String(d)} className="px-3 text-xs">{d} 天</ToggleGroupItem>
            ))}
          </ToggleGroup>
          <DisposeMenu appKey={appKey} appId={appId} userId={userId} name={name} account={account} profile={profile} look={look} />
        </div>
      </div>
      <div className="grid grid-cols-2 gap-3 p-4 sm:px-5 lg:grid-cols-4">
        <StatTile
          label="最高风险分"
          icon={<ShieldAlert className="size-3.5" />}
          tone={total ? TILE_TONE[scoreTone(max)] : "default"}
          value={loading ? <Skeleton className="h-7 w-12 rounded" /> : <NumberFlow value={max} locales="zh-CN" />}
          hint={total ? `平均 ${Math.round(s?.avgScore ?? 0)} · 评估 ${total.toLocaleString("zh-CN")} 次` : `近 ${days} 天无评估`}
        />
        <StatTile
          label="被拦次数"
          icon={<Ban className="size-3.5" />}
          tone={s?.blocked ? "danger" : "default"}
          value={loading ? <Skeleton className="h-7 w-12 rounded" /> : <NumberFlow value={s?.blocked ?? 0} locales="zh-CN" />}
          hint={[s?.reviewed ? `复核 ${s.reviewed}` : "", s?.captcha ? `验证码 ${s.captcha}` : ""].filter(Boolean).join(" · ") || undefined}
        />
        <StatTile
          label="关联账号"
          icon={<Link2 className="size-3.5" />}
          tone={strong ? "warning" : "default"}
          value={loading ? <Skeleton className="h-7 w-12 rounded" /> : <NumberFlow value={relations.length} locales="zh-CN" />}
          hint={strong ? `强关联 ${strong}` : undefined}
        />
        <StatTile
          label="名单"
          icon={<ShieldCheck className="size-3.5" />}
          tone={TILE_TONE[list.tone]}
          value={loading ? <Skeleton className="h-7 w-16 rounded" /> : <span className={cn(list.tone !== "muted" && TONE_TEXT[list.tone])}>{list.label}</span>}
          hint={list.hint || undefined}
        />
      </div>
    </Card>
  );
}

/** 「处置」下拉 +「解除」按钮 */
function DisposeMenu({ appKey, appId, userId, name, account, profile, look }: {
  appKey: string; appId: number; userId: number; name: string; account?: string; profile?: UserRiskProfile; look: Lookup;
}) {
  const dispose = useDispose();
  const router = useRouter();
  const [opsMode, setOpsMode] = useState<RiskOpsMode | null>(null);
  const [pending, setPending] = useState<DisposeAction | null>(null);
  const [reason, setReason] = useState("");
  const [duration, setDuration] = useState(86400);
  const [banLevel, setBanLevel] = useState<BanLevel>("app");
  const device = profile?.devices?.[0]?.value;
  const ip = profile?.ips?.[0]?.value;
  const base = { appId, userId, account, deviceId: device, ip };
  const actions: DisposeAction[] = [
    { key: "block", title: "拉黑用户与最近设备", icon: Ban, danger: true, input: { ...base, kind: "block", targets: ["user", ...(device ? (["device"] as const) : [])] } },
    { key: "ban", title: "封号并踢下线", icon: ShieldAlert, danger: true, input: { ...base, kind: "block", targets: ["ban_account"] } },
    { key: "watch", title: "加入观察名单", icon: ShieldQuestion, danger: false, input: { ...base, kind: "watch", targets: ["user"] } },
    { key: "allow", title: "加入白名单", icon: ShieldCheck, danger: false, input: { ...base, kind: "allow", targets: ["user"] } },
    ...(ip ? [{ key: "firewall", title: "防火墙封最近 IP", icon: Globe, danger: true, input: { ...base, kind: "block" as const, targets: ["firewall" as const] } }] : []),
  ];
  const objects = (input: DisposeAction["input"]) => {
    const out: string[] = [];
    if (input.targets.includes("user") || input.targets.includes("ban_account")) out.push(name);
    if (input.targets.includes("device") && device) out.push(look.deviceLabel(device));
    if (input.targets.includes("firewall") && ip) out.push(ip);
    return out.join("、");
  };
  const close = () => {
    setPending(null);
    setReason("");
    setBanLevel("app");
  };
  const bansAccount = !!pending?.input.targets.includes("ban_account");

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button size="sm" variant="outline">
            处置
            <ChevronDown className="size-3.5" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-48">
          {actions.map((a) => (
            <DropdownMenuItem key={a.key} variant={a.danger ? "destructive" : "default"} onSelect={() => setPending(a)}>
              <a.icon />
              {a.title}
            </DropdownMenuItem>
          ))}
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onSelect={() => setOpsMode("purge")}>
            <UserX />
            删除风险账号
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button size="sm" variant="outline" onClick={() => setOpsMode("release")}>
        <ShieldCheck className="size-3.5" />
        解除
      </Button>

      <RiskOpsFlow
        open={!!opsMode}
        onOpenChange={(o) => !o && setOpsMode(null)}
        mode={opsMode ?? "release"}
        appId={appId}
        userIds={[userId]}
        onFinished={({ mode, done }) => {
          // 当前账号被删掉了：详情页已经没有内容，关闭对话框后回到用户列表
          if (mode === "purge" && done.includes(userId)) {
            setTimeout(() => router.replace(`/app-users?app=${encodeURIComponent(appKey)}`), 0);
          }
        }}
      />

      <AlertDialog open={!!pending} onOpenChange={(o) => !o && close()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{pending?.title}</AlertDialogTitle>
            <AlertDialogDescription>{pending ? `对象：${objects(pending.input)}` : null}</AlertDialogDescription>
          </AlertDialogHeader>
          <div className="space-y-4">
            <div className="space-y-2">
              <Label className="text-xs text-muted-foreground">期限</Label>
              <Segmented
                value={String(duration)}
                onChange={(v) => setDuration(Number(v))}
                options={DURATION_PRESETS.map((p) => ({ value: String(p.seconds), label: p.label }))}
                ariaLabel="期限"
              />
            </div>
            {bansAccount ? (
              <div className="space-y-2">
                <Label className="text-xs text-muted-foreground">范围</Label>
                <Segmented
                  value={banLevel}
                  onChange={setBanLevel}
                  options={[{ value: "app", label: "本应用" }, { value: "platform", label: "全站" }]}
                  ariaLabel="封禁范围"
                />
              </div>
            ) : null}
            <div className="space-y-2">
              <Label htmlFor="risk-dispose-reason" className="text-xs text-muted-foreground">原因</Label>
              <Textarea id="risk-dispose-reason" value={reason} onChange={(e) => setReason(e.target.value)} rows={3} />
            </div>
          </div>
          <AlertDialogFooter>
            <AlertDialogCancel>取消</AlertDialogCancel>
            <AlertDialogAction
              disabled={dispose.isPending}
              className={cn(pending?.danger && "bg-destructive text-white hover:bg-destructive/90")}
              onClick={() => {
                if (!pending) return;
                dispose.mutate({ ...pending.input, durationSeconds: duration, reason: reason.trim() || pending.title, ...(bansAccount ? { level: banLevel } : {}) }, {
                  onSuccess: (res) => toast.success("已处置", { description: Object.values(res ?? {}).join("，") || undefined }),
                  onError: (e) => toast.error("处置失败", { description: (e as Error).message }),
                });
                close();
              }}
            >
              确认{duration ? `，${formatWindow(duration)}` : "，永久"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
