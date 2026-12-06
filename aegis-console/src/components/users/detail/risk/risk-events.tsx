"use client";

/**
 * 「业务事件」子页：按天分组的事件流（登录、注册、支付、签到、邀请……）。
 */
import {
  Activity, Ban, CalendarCheck, Gift, KeyRound, Link2, LogIn, MapPin, QrCode, ScrollText, ShieldCheck, Siren, Ticket, UserCog, UserPlus, Users, Wallet,
  type LucideIcon,
} from "lucide-react";

import { eventName, when } from "@/components/risk/kit/humanize";
import { EVENT_LABEL } from "@/components/risk/kit/labels";
import type { EventRow } from "@/lib/api/risk";
import { formatClock, formatWith, localDateKey } from "@/lib/datetime";
import { cn } from "@/lib/utils";

import { Panel } from "../user-detail-shared";
import { Empty, Meta, MoreButton, RowsSkeleton, TONE_SOFT, TONE_TEXT, placeText, useExpand, type Lookup, type Tone } from "./risk-kit";

function eventLook(type: string): { icon: LucideIcon; tone: Tone } {
  if (type === "login.fail" || type === "login.locked") return { icon: LogIn, tone: "danger" };
  if (type.startsWith("login") || type === "oauth.login" || type === "qr.confirm") return { icon: type === "qr.confirm" ? QrCode : LogIn, tone: "info" };
  if (type.startsWith("register")) return { icon: UserPlus, tone: "success" };
  if (type === "payment.refund") return { icon: Wallet, tone: "warning" };
  if (type.startsWith("payment")) return { icon: Wallet, tone: "success" };
  if (type.startsWith("invite")) return { icon: Users, tone: "info" };
  if (type === "signin") return { icon: CalendarCheck, tone: "muted" };
  if (type === "lottery.draw" || type === "ad.reward" || type === "vip.trial") return { icon: Gift, tone: "muted" };
  if (type === "cardkey.redeem" || type === "points.redeem") return { icon: Ticket, tone: "muted" };
  if (type === "account.ban") return { icon: Ban, tone: "danger" };
  if (type === "account.unban") return { icon: ShieldCheck, tone: "success" };
  if (type === "cep.alert") return { icon: Siren, tone: "danger" };
  if (type === "geo.anomaly") return { icon: MapPin, tone: "warning" };
  if (type.startsWith("password") || type.startsWith("passkey") || type === "verify_code.sent") return { icon: KeyRound, tone: "muted" };
  if (type.startsWith("oauth")) return { icon: Link2, tone: "muted" };
  if (type.startsWith("profile") || type.startsWith("contact") || type.startsWith("account")) return { icon: UserCog, tone: type === "account.delete_request" ? "warning" : "muted" };
  if (type === "decision") return { icon: ScrollText, tone: "muted" };
  return { icon: Activity, tone: "muted" };
}

function eventTitle(e: EventRow, sceneName: (k: string) => string): string {
  if (e.type === "decision" && e.scene) return `${sceneName(e.scene)}评估`;
  return EVENT_LABEL[e.type] ? eventName(e.type) : "其他事件";
}

function dayTitle(iso: string) {
  const key = localDateKey(iso);
  const now = new Date();
  if (key === localDateKey(now)) return "今天";
  if (key === localDateKey(new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1))) return "昨天";
  return formatWith(iso, { month: "long", day: "numeric", weekday: "short" });
}

export function RiskEvents({ rows, sceneName, look, loading, error }: {
  rows: EventRow[]; sceneName: (k: string) => string; look: Lookup; loading: boolean; error?: string;
}) {
  const more = useExpand(20);
  const groups: Array<{ key: string; title: string; items: EventRow[] }> = [];
  for (const e of more.take(rows)) {
    const key = localDateKey(e.ts);
    const last = groups[groups.length - 1];
    if (last && last.key === key) last.items.push(e);
    else groups.push({ key, title: dayTitle(e.ts), items: [e] });
  }
  return (
    <Panel title="业务事件" action={rows.length ? <span className="text-xs text-muted-foreground tabular-nums">{rows.length}</span> : undefined}>
      {loading ? (
        <RowsSkeleton rows={6} />
      ) : error ? (
        <Empty text="业务事件暂不可用" />
      ) : !rows.length ? (
        <Empty text="暂无业务事件" />
      ) : (
        <>
          <div className="space-y-4">
            {groups.map((g) => (
              <section key={g.key}>
                <h4 className="mb-1.5 text-xs font-medium text-muted-foreground">{g.title}</h4>
                <ol className="relative space-y-2 before:absolute before:top-2 before:bottom-2 before:left-[13px] before:w-px before:bg-border">
                  {g.items.map((e) => {
                    const { icon: Icon, tone } = eventLook(e.type);
                    return (
                      <li key={e.id} className="relative flex items-center gap-3">
                        <span className={cn("relative z-10 grid size-7 shrink-0 place-items-center rounded-full ring-4 ring-card", TONE_SOFT[tone])}>
                          <Icon className="size-3.5" />
                        </span>
                        <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-3">
                          <span className={cn("min-w-0 truncate text-sm", tone === "danger" && TONE_TEXT.danger)}>
                            {eventTitle(e, sceneName)}
                            {e.amount ? <span className="ml-1.5 text-muted-foreground tabular-nums">金额 {e.amount.toLocaleString("zh-CN")}</span> : null}
                            {e.targetUserId ? <span className="ml-1.5 text-muted-foreground">→ #{e.targetUserId}</span> : null}
                          </span>
                          <time className="text-xs text-muted-foreground tabular-nums" title={when(e.ts).absolute}>{formatClock(e.ts)}</time>
                          <Meta className="col-span-2" parts={[placeText(e.country, null, e.city), e.ip, e.deviceId ? look.deviceLabel(e.deviceId) : null]} />
                        </div>
                      </li>
                    );
                  })}
                </ol>
              </section>
            ))}
          </div>
          <MoreButton total={rows.length} shown={more.limit} open={more.open} onToggle={more.toggle} />
        </>
      )}
    </Panel>
  );
}
