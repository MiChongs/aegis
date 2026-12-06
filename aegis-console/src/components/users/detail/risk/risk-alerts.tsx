"use client";

/**
 * 「告警与复核」子页：行为模式告警与复核单。
 */
import Link from "next/link";
import { ChevronRight, ClipboardCheck, Siren } from "lucide-react";

import { ACTION_RESULT, decisionReason } from "@/components/risk/kit/humanize";
import { ACTION_LABEL, ENTITY_LABEL, SEVERITY_LABEL } from "@/components/risk/kit/labels";
import { Button } from "@/components/ui/button";
import type { AlertRow, RiskCase, RiskEntity } from "@/lib/api/risk";
import { cn } from "@/lib/utils";

import { Panel } from "../user-detail-shared";
import { Empty, Meta, Pill, RowsSkeleton, ScoreChip, TONE_SOFT, When, type Lookup, type Tone } from "./risk-kit";

const SEVERITY_TONE: Record<string, Tone> = { low: "info", medium: "warning", high: "danger", critical: "danger" };

function verdictOf(c: RiskCase): { label: string; tone: Tone } {
  if (c.status === "pending") return { label: "待复核", tone: "warning" };
  if (c.verdict === "reject") return { label: "确认有风险", tone: "danger" };
  if (c.verdict === "approve") return { label: "已放行", tone: "success" };
  return { label: "已结案", tone: "muted" };
}

export function RiskAlerts({ alerts, cases, appId, sceneName, look, loading, errors, onOpenDecision }: {
  alerts: AlertRow[]; cases: RiskCase[]; appId: number; sceneName: (k: string) => string; look: Lookup; loading: boolean;
  errors: Record<string, string>; onOpenDecision: (id: string) => void;
}) {
  const casesHref = `/risk-control?tab=cases&app=${appId}`;
  const subject = (a: AlertRow) => {
    if (!a.entity || a.entity === "user") return "";
    if (a.entity === "device") return look.deviceLabel(a.value || a.deviceId);
    return `${ENTITY_LABEL[a.entity as RiskEntity] ?? "对象"} ${a.value}`;
  };
  return (
    <div className="grid gap-4 xl:grid-cols-2">
      <Panel title="行为告警" action={alerts.length ? <span className="text-xs text-muted-foreground tabular-nums">{alerts.length}</span> : undefined}>
        {loading ? (
          <RowsSkeleton rows={3} />
        ) : errors.alerts ? (
          <Empty text="告警暂不可用" />
        ) : !alerts.length ? (
          <Empty text="暂无告警" />
        ) : (
          <ul className="space-y-3">
            {alerts.map((a) => {
              const tone = SEVERITY_TONE[a.severity] ?? "warning";
              return (
                <li key={a.id} className="flex items-start gap-3">
                  <span className={cn("grid size-8 shrink-0 place-items-center rounded-lg", TONE_SOFT[tone])}><Siren className="size-4" /></span>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-baseline justify-between gap-2">
                      <span className="min-w-0 truncate text-sm font-medium">{a.patternName || "未命名的行为模式"}</span>
                      <When iso={a.ts} className="shrink-0 text-xs text-muted-foreground" />
                    </div>
                    <Meta parts={[SEVERITY_LABEL[a.severity] ?? "未知", `事件 ${a.eventIds?.length ?? 0}`, subject(a)]} />
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </Panel>
      <Panel
        title="复核单"
        action={
          <Button asChild size="sm" variant="ghost" className="h-8 text-xs">
            <Link href={casesHref}>
              复核中心
              <ChevronRight className="size-3.5" />
            </Link>
          </Button>
        }
      >
        {loading ? (
          <RowsSkeleton rows={3} />
        ) : errors.cases ? (
          <Empty text="复核单暂不可用" />
        ) : !cases.length ? (
          <Empty text="暂无复核单" />
        ) : (
          <ul className="space-y-2">
            {cases.map((c) => {
              const v = verdictOf(c);
              return (
                <li key={c.id} className={cn("rounded-xl border px-3 py-2.5", c.status === "pending" && "border-amber-300/70 dark:border-amber-500/40")}>
                  <div className="flex items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2 text-sm">
                      <span className="truncate font-medium">{sceneName(c.scene)}</span>
                      <span className="shrink-0 text-muted-foreground">{ACTION_RESULT[c.action] ?? ACTION_LABEL[c.action]}</span>
                      <ScoreChip score={c.score} />
                    </div>
                    <Pill tone={v.tone}>{v.label}</Pill>
                  </div>
                  <p className="mt-0.5 truncate text-xs text-muted-foreground">{decisionReason({ ...c, hits: [] })}</p>
                  <div className="mt-1.5 flex flex-wrap items-center justify-between gap-2">
                    <Meta parts={[<When key="t" iso={c.createdAt} />, c.status !== "pending" && c.reviewer ? c.reviewer : null, c.status !== "pending" ? c.note : null]} />
                    <div className="flex gap-1">
                      {c.status === "pending" ? (
                        <Button asChild size="sm" variant="outline" className="h-7 text-xs">
                          <Link href={casesHref}>
                            <ClipboardCheck className="size-3.5" />
                            去复核
                          </Link>
                        </Button>
                      ) : null}
                      {c.decisionId ? (
                        <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={() => onOpenDecision(c.decisionId)}>决策</Button>
                      ) : null}
                    </div>
                  </div>
                </li>
              );
            })}
          </ul>
        )}
      </Panel>
    </div>
  );
}
