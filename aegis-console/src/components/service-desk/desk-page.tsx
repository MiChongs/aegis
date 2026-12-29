"use client";

import { useState } from "react";
import { motion } from "motion/react";
import { parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import { Hash, Inbox, Keyboard, Lightbulb, Plus, Settings2, TrendingUp, type LucideIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { WidgetBoundary } from "@/components/ui/error-boundary";
import { TicketAnalytics } from "@/components/tickets/ticket-analytics";
import { TicketSettingsPanel } from "@/components/tickets/ticket-settings-panel";
import { deskKindChange, feedbackTabs, type FeedbackTab } from "@/lib/feedback-routing";
import { cn } from "@/lib/utils";
import { useDeskApps } from "./desk-app-rail";
import { DeskProvider, useDesk } from "./desk-context";
import { DeskCreateDialog } from "./desk-create-dialog";
import { DeskNumberApplications } from "./desk-number-applications";
import { ShortcutList } from "./desk-overview";
import { DeskProposals } from "./desk-proposals";
import { useDeskState, type DeskState, type SetDeskState } from "./desk-state";
import { DeskWorkspace } from "./desk-workspace";

const icons: Record<FeedbackTab, LucideIcon> = {
  desk: Inbox,
  proposals: Lightbulb,
  numbers: Hash,
  analytics: TrendingUp,
  settings: Settings2
};

const pageParams = {
  tab: parseAsStringLiteral(feedbackTabs.map((item) => item.tab)).withDefault("desk"),
  scope: parseAsString
};

export function DeskPage() {
  const [{ tab }, setPage] = useQueryStates(pageParams, { history: "replace", clearOnDefault: true });
  const [state, setState] = useDeskState();
  const onDesk = tab === "desk";

  return (
    <DeskProvider kind={state.kind}>
      <div className={cn("flex flex-col gap-4", onDesk && "h-[calc(100dvh-5.5rem)] min-h-[560px] lg:h-[calc(100dvh-6rem)]")}>
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
          <div className="min-w-0">
            <p className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">服务台</p>
            <h1 className="text-xl font-semibold tracking-tight text-foreground">意见反馈</h1>
          </div>

          <nav aria-label="意见反馈页签" className="flex max-w-full items-center gap-0.5 overflow-x-auto rounded-xl bg-muted/70 p-1">
            {feedbackTabs.map((item) => {
              const active = item.tab === tab;
              const Icon = icons[item.tab];
              return (
                <button
                  key={item.tab}
                  type="button"
                  onClick={() => {
                    if (!active) void setPage({ tab: item.tab, scope: null });
                  }}
                  aria-current={active ? "page" : undefined}
                  className={cn(
                    "relative flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-3 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring/40",
                    active ? "font-medium text-foreground" : "text-muted-foreground hover:text-foreground"
                  )}
                >
                  {active ? (
                    <motion.span
                      layoutId="feedback-tab"
                      className="absolute inset-0 rounded-lg bg-background shadow-sm ring-1 ring-border/60"
                      transition={{ type: "spring", stiffness: 500, damping: 40 }}
                    />
                  ) : null}
                  <Icon className="relative size-3.5" />
                  <span className="relative">{item.title}</span>
                  {item.tab === "desk" ? <DeskCount /> : null}
                </button>
              );
            })}
          </nav>

          {onDesk || tab === "analytics" ? (
            <ToggleGroup
              type="single"
              variant="outline"
              size="sm"
              aria-label="记录类型"
              value={state.kind}
              onValueChange={(kind) => {
                if (kind === "feedback" || kind === "ticket") void setState(deskKindChange(kind));
              }}
            >
              <ToggleGroupItem value="feedback">用户反馈</ToggleGroupItem>
              <ToggleGroupItem value="ticket">内部工单</ToggleGroupItem>
            </ToggleGroup>
          ) : null}
          {onDesk ? <DeskActions key={state.kind} state={state} setState={setState} /> : null}
        </div>

        {onDesk ? (
          <DeskWorkspace key={state.kind} state={state} setState={setState} />
        ) : (
          <WidgetBoundary key={tab} title="加载失败">
            {tab === "proposals" ? <DeskProvider kind="feedback"><DeskProposals /></DeskProvider> : null}
            {tab === "numbers" ? <DeskNumberApplications /> : null}
            {tab === "analytics" ? <TicketAnalytics kind={state.kind} /> : null}
            {tab === "settings" ? <TicketSettingsPanel /> : null}
          </WidgetBoundary>
        )}
      </div>
    </DeskProvider>
  );
}

function DeskCount() {
  const { totals } = useDeskApps();
  if (totals.active === 0) return null;
  return (
    <span className="relative rounded-full bg-primary/10 px-1.5 text-[11px] font-medium leading-4 tabular-nums text-primary">
      {totals.active > 999 ? "999+" : totals.active}
    </span>
  );
}

function DeskActions({ state, setState }: { state: DeskState; setState: SetDeskState }) {
  const desk = useDesk();
  const [open, setOpen] = useState(false);
  return (
    <div className="ml-auto flex shrink-0 items-center gap-1">
      <Popover>
        <Tooltip>
          <TooltipTrigger asChild>
            <PopoverTrigger asChild>
              <Button size="icon-sm" variant="ghost" aria-label="快捷键">
                <Keyboard />
              </Button>
            </PopoverTrigger>
          </TooltipTrigger>
          <TooltipContent>快捷键</TooltipContent>
        </Tooltip>
        <PopoverContent align="end" className="w-80">
          <ShortcutList />
        </PopoverContent>
      </Popover>
      <Button size="sm" onClick={() => setOpen(true)}>
        <Plus />
        新建{desk.noun}
      </Button>
      <DeskCreateDialog open={open} onClose={() => setOpen(false)} onCreated={(id) => void setState({ id })} defaultApp={state.app} />
    </div>
  );
}
