"use client";

import { Area, AreaChart } from "recharts";
import { ChartContainer, type ChartConfig } from "@/components/ui/chart";
import { consolePreview } from "@/components/brand/home/home-content";
import { cn } from "@/lib/utils";

/**
 * 首屏的控制台概览示意画面。
 *
 * 用排版画出来，不用截图：截图在深浅两色之间只能二选一，放大到满宽时
 * 文字还会发虚；这里每一块都走语义令牌，跟随主题，任何尺寸都清晰。
 * 画面不响应指针（`inert`），它只是一张图。
 */

const chartConfig = {
  logins: { label: "登录", color: "var(--home-accent)" },
} satisfies ChartConfig;

const chartData = consolePreview.chart.map((logins, index) => ({ d: index, logins }));

export function ConsolePreview({ className }: { className?: string }) {
  return (
    <div
      inert
      aria-hidden
      className={cn(
        "flex flex-col overflow-hidden rounded-2xl border bg-card text-left shadow-[0_40px_120px_-40px_rgb(0_0_0/0.35)] select-none",
        className
      )}
    >
      {/* 窗口标题栏 */}
      <div className="flex h-9 shrink-0 items-center gap-2 border-b bg-muted/40 px-4">
        <span className="size-2.5 rounded-full bg-foreground/15" />
        <span className="size-2.5 rounded-full bg-foreground/15" />
        <span className="size-2.5 rounded-full bg-foreground/15" />
        <span className="ml-3 text-[11px] text-muted-foreground">{consolePreview.windowTitle}</span>
      </div>

      <div className="flex min-h-0 flex-1">
        {/* 侧栏 */}
        <div className="hidden w-40 shrink-0 flex-col gap-1 border-r p-3 sm:flex">
          {consolePreview.nav.map((item, index) => (
            <span
              key={item}
              className={cn(
                "rounded-md px-2.5 py-1.5 text-[11px]",
                index === 0 ? "bg-muted font-medium text-foreground" : "text-muted-foreground"
              )}
            >
              {item}
            </span>
          ))}
        </div>

        {/* 主区 */}
        <div className="flex min-w-0 flex-1 flex-col gap-3 p-3 sm:gap-4 sm:p-5">
          <span className="text-sm font-semibold">{consolePreview.heading}</span>

          <div className="grid grid-cols-2 gap-2 sm:gap-3 lg:grid-cols-4">
            {consolePreview.kpis.map((kpi) => (
              <div key={kpi.label} className="rounded-lg border bg-background/60 p-2.5 sm:p-3">
                <span className="block text-[10px] text-muted-foreground sm:text-[11px]">
                  {kpi.label}
                </span>
                <span
                  className="mt-1 block text-base font-semibold tabular-nums sm:text-xl"
                  style={{ fontFamily: "var(--font-data)" }}
                >
                  {kpi.value}
                </span>
              </div>
            ))}
          </div>

          <div className="grid min-h-0 flex-1 gap-2 sm:gap-3 lg:grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)]">
            <div className="flex min-h-28 flex-col rounded-lg border bg-background/60 p-3">
              <span className="text-[11px] text-muted-foreground">{consolePreview.chartTitle}</span>
              <ChartContainer config={chartConfig} className="mt-2 aspect-auto min-h-0 w-full flex-1">
                <AreaChart data={chartData} margin={{ top: 4, right: 0, bottom: 0, left: 0 }}>
                  <defs>
                    <linearGradient id="home-preview-fill" x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="var(--color-logins)" stopOpacity={0.3} />
                      <stop offset="100%" stopColor="var(--color-logins)" stopOpacity={0} />
                    </linearGradient>
                  </defs>
                  <Area
                    dataKey="logins"
                    type="natural"
                    stroke="var(--color-logins)"
                    strokeWidth={2}
                    fill="url(#home-preview-fill)"
                    isAnimationActive={false}
                  />
                </AreaChart>
              </ChartContainer>
            </div>

            <div className="hidden flex-col rounded-lg border bg-background/60 p-3 lg:flex">
              <span className="text-[11px] text-muted-foreground">{consolePreview.eventsTitle}</span>
              <ul className="mt-2 flex flex-col">
                {consolePreview.events.map((event) => (
                  <li
                    key={`${event.app}-${event.text}`}
                    className="flex items-center gap-2 border-b py-2 text-[11px] last:border-b-0"
                  >
                    <span
                      className="size-1.5 shrink-0 rounded-full"
                      style={{ background: "var(--home-accent)" }}
                    />
                    <span className="truncate">{event.text}</span>
                    <span className="ml-auto shrink-0 font-mono text-[10px] text-muted-foreground">
                      {event.time}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
