"use client";

import Link from "next/link";
import { ArrowRight, ClipboardList, MessageSquareWarning } from "lucide-react";
import { AppealBadge, DeadlineTag, blockedLabels, isAppealOpen, stateMeta } from "@/components/governance/governance-kit";
import { Button } from "@/components/ui/button";
import { useAppGovernanceQuery } from "@/lib/platform-governance-hooks";
import { cn } from "@/lib/utils";

/**
 * 应用被平台治理或有待处理整改时的横幅。
 *
 * 为什么必须有这个东西：治理生效后，应用管理员看到的是一连串 403 ——
 * 登录不了、发不出信、改配置报错，却不知道发生了什么。横幅一句话说清现状，
 * 申诉、整改答复、记分与记录都在「平台治理」区块里。
 *
 * 正常且没有待处理整改时整个组件不渲染，不占版面。
 */
export function AppGovernanceNotice({ appKey }: { appKey?: string | null }) {
  const detailQuery = useAppGovernanceQuery(appKey ?? null);
  const detail = detailQuery.data;
  if (!appKey || !detail) return null;

  const { governance } = detail;
  const pendingNotices = detail.notices.filter((item) => item.status === "open" || item.status === "overdue");
  const active = governance.state === "active";
  if (active && pendingNotices.length === 0 && detail.schedules.length === 0) return null;

  const meta = stateMeta(governance.state);
  const blocked = blockedLabels(governance.restrictions);
  const openAppeal = detail.appeals.find((item) => isAppealOpen(item.status));

  return (
    <div className={cn("flex flex-col gap-3 rounded-2xl border p-4 sm:flex-row sm:items-center", active ? "border-amber-500/40 bg-amber-500/5" : "border-destructive/40 bg-destructive/5")}>
      <div className="flex min-w-0 flex-1 items-start gap-3">
        <meta.icon className={cn("mt-0.5 size-5 shrink-0", active ? "text-amber-600" : "text-destructive")} />
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm font-medium">
            {active ? "平台对本应用有待处理事项" : `本应用已被平台${meta.label}`}
            {!active ? governance.endAt ? <DeadlineTag value={governance.endAt} /> : <span className="text-xs font-normal text-muted-foreground">需平台解除</span> : null}
          </div>
          {governance.reason ? <p className="line-clamp-2 text-sm text-muted-foreground">{governance.reason}</p> : null}
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
            {blocked.length > 0 ? <span>停用：{blocked.join(" · ")}</span> : null}
            {pendingNotices.length > 0 ? (
              <span className="inline-flex items-center gap-1 text-amber-700 dark:text-amber-300">
                <ClipboardList className="size-3.5" />
                {pendingNotices.length} 份整改待答复
              </span>
            ) : null}
            {openAppeal ? (
              <span className="inline-flex items-center gap-1">
                <MessageSquareWarning className="size-3.5" />
                申诉 <AppealBadge status={openAppeal.status} />
              </span>
            ) : null}
            {detail.schedules.length > 0 ? <span>平台有 {detail.schedules.length} 项预约治理</span> : null}
          </div>
        </div>
      </div>
      <Button asChild size="sm" variant={active ? "outline" : "default"} className="shrink-0 gap-1">
        <Link href={`/apps/${encodeURIComponent(appKey)}?tab=governance`} scroll={false}>
          治理中心
          <ArrowRight className="size-3.5" />
        </Link>
      </Button>
    </div>
  );
}
