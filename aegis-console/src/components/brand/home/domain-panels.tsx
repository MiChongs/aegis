"use client";

import type { ReactElement, ReactNode } from "react";
import { Area, AreaChart, Bar, BarChart, Cell } from "recharts";
import { ChartContainer, type ChartConfig } from "@/components/ui/chart";
import { domainPanels, type HomeDomainPanel } from "@/components/brand/home/home-content";
import { cn } from "@/lib/utils";

/**
 * 能力域右栏的四块示意面板。
 *
 * 每块都画这个能力域在控制台里**真正长什么样**（登录方式开关、部门树与策略判定、
 * 资金流水、规则命中），样例数据在 `home-content.ts` 的 `domainPanels`。
 * 颜色一律走 `--home-*` 令牌，深浅两色各自成立；面板不响应指针。
 */

function PanelFrame({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div
      inert
      aria-hidden
      className={cn(
        "flex size-full flex-col gap-4 overflow-hidden rounded-2xl border bg-card p-5 shadow-[0_30px_80px_-40px_rgb(0_0_0/0.3)] select-none md:p-6",
        className
      )}
    >
      {children}
    </div>
  );
}

function PanelTitle({ children }: { children: ReactNode }) {
  return <span className="text-xs font-medium text-muted-foreground">{children}</span>;
}

/** 开关的示意形态：只画轨道与圆点，不是可操作控件 */
function SwitchGlyph({ on }: { on: boolean }) {
  return (
    <span
      className={cn(
        "relative inline-flex h-4 w-7 shrink-0 rounded-full transition-colors",
        on ? "bg-(--home-accent)" : "bg-foreground/15"
      )}
    >
      <span
        className={cn(
          "absolute top-0.5 size-3 rounded-full bg-background shadow-sm",
          on ? "left-3.5" : "left-0.5"
        )}
      />
    </span>
  );
}

function IdentityPanel() {
  const data = domainPanels.identity;
  return (
    <PanelFrame>
      <PanelTitle>{data.title}</PanelTitle>
      <ul className="flex flex-col divide-y rounded-xl border">
        {data.methods.map((method) => (
          <li key={method.name} className="flex items-center gap-3 px-4 py-2.5 text-sm">
            <span className={method.on ? "" : "text-muted-foreground"}>{method.name}</span>
            <span className="ml-auto">
              <SwitchGlyph on={method.on} />
            </span>
          </li>
        ))}
      </ul>
      <PanelTitle>{data.sessionsTitle}</PanelTitle>
      <ul className="flex flex-col gap-2">
        {data.sessions.map((session) => (
          <li
            key={session.device}
            className="flex items-center gap-3 rounded-xl border bg-background/60 px-4 py-2.5 text-sm"
          >
            <span
              className="size-1.5 shrink-0 rounded-full"
              style={{ background: session.current ? "var(--home-accent-ok)" : "var(--border)" }}
            />
            <span className="truncate">{session.device}</span>
            <span className="ml-auto shrink-0 text-xs text-muted-foreground">{session.place}</span>
          </li>
        ))}
      </ul>
    </PanelFrame>
  );
}

/** 策略判定点阵：1 放行、2 显式拒绝、0 未命中。固定图样，刷新时不变 */
const POLICY_CELLS = [
  2, 1, 0, 1, 1, 0, 1, 2, 1, 0, 1, 1, 1, 0, 0, 1, 1, 2, 0, 1, 0, 1, 1, 0, 1, 1, 0, 2, 1, 1, 0, 1,
  1, 0, 1, 0, 1, 1, 0, 1, 2, 1, 1, 0, 1, 1, 0, 1,
];

const POLICY_COLOR = [
  "color-mix(in srgb, var(--foreground) 12%, transparent)",
  "color-mix(in srgb, var(--home-accent-ok) 75%, transparent)",
  "color-mix(in srgb, var(--destructive) 75%, transparent)",
];

function OrganizationPanel() {
  const data = domainPanels.organization;
  return (
    <PanelFrame>
      <PanelTitle>{data.title}</PanelTitle>
      <ul className="flex flex-col gap-1">
        {data.tree.map((node) => (
          <li
            key={node.name}
            className="flex items-center gap-2 rounded-lg py-1.5 text-sm"
            style={{ paddingLeft: `${node.depth * 1.25 + 0.75}rem` }}
          >
            <span
              className="size-1.5 shrink-0 rounded-[2px]"
              style={{ background: node.depth === 0 ? "var(--home-accent)" : "var(--border)" }}
            />
            {node.name}
          </li>
        ))}
      </ul>
      <PanelTitle>{data.policyTitle}</PanelTitle>
      <div className="grid grid-cols-16 gap-1.5">
        {POLICY_CELLS.map((state, index) => (
          <span
            key={index}
            className="aspect-square rounded-[3px]"
            style={{ background: POLICY_COLOR[state] }}
          />
        ))}
      </div>
      <div className="flex gap-4 text-xs text-muted-foreground">
        {(["allow", "deny", "none"] as const).map((key, index) => (
          <span key={key} className="flex items-center gap-1.5">
            <span
              className="size-2 rounded-[2px]"
              style={{ background: POLICY_COLOR[[1, 2, 0][index]!] }}
            />
            {data.legend[key]}
          </span>
        ))}
      </div>
    </PanelFrame>
  );
}

const ledgerConfig = {
  amount: { label: "金额", color: "var(--home-accent-ok)" },
} satisfies ChartConfig;

function CommercePanel() {
  const data = domainPanels.commerce;
  const bars = data.ledger.map((amount, index) => ({ d: index, amount }));
  return (
    <PanelFrame>
      <PanelTitle>{data.title}</PanelTitle>
      {/* 进项与出项分色：同一张图里「收了」和「退了」必须一眼分得开 */}
      <ChartContainer config={ledgerConfig} className="aspect-auto min-h-0 w-full flex-1">
        <BarChart data={bars} margin={{ top: 8, right: 4, bottom: 4, left: 4 }}>
          <Bar dataKey="amount" radius={3} isAnimationActive={false}>
            {bars.map((entry) => (
              <Cell
                key={entry.d}
                fill={entry.amount < 0 ? "var(--home-accent-warm)" : "var(--home-accent-ok)"}
              />
            ))}
          </Bar>
        </BarChart>
      </ChartContainer>
      <PanelTitle>{data.entriesTitle}</PanelTitle>
      <ul className="flex flex-col divide-y rounded-xl border">
        {data.entries.map((entry) => (
          <li key={entry.text} className="flex items-center px-4 py-2.5 text-sm">
            {entry.text}
            <span
              className="ml-auto font-mono text-xs tabular-nums"
              style={{ color: entry.out ? "var(--home-accent-warm)" : "var(--home-accent-ok)" }}
            >
              {entry.amount}
            </span>
          </li>
        ))}
      </ul>
    </PanelFrame>
  );
}

const riskConfig = {
  hits: { label: "命中", color: "var(--home-accent)" },
} satisfies ChartConfig;

function RiskPanel() {
  const data = domainPanels.risk;
  const points = data.hits.map((hits, index) => ({ t: index, hits }));
  return (
    <PanelFrame>
      <PanelTitle>{data.title}</PanelTitle>
      <ChartContainer config={riskConfig} className="aspect-auto min-h-0 w-full flex-1">
        <AreaChart data={points} margin={{ top: 8, right: 0, bottom: 0, left: 0 }}>
          <defs>
            <linearGradient id="home-domain-risk-fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--color-hits)" stopOpacity={0.3} />
              <stop offset="100%" stopColor="var(--color-hits)" stopOpacity={0} />
            </linearGradient>
          </defs>
          <Area
            dataKey="hits"
            type="natural"
            stroke="var(--color-hits)"
            strokeWidth={2}
            fill="url(#home-domain-risk-fill)"
            isAnimationActive={false}
          />
        </AreaChart>
      </ChartContainer>
      <PanelTitle>{data.rulesTitle}</PanelTitle>
      <ul className="flex flex-col divide-y rounded-xl border">
        {data.rules.map((rule) => (
          <li key={rule.name} className="flex items-center gap-3 px-4 py-2.5 text-sm">
            {rule.name}
            <span className="ml-auto font-mono text-xs text-muted-foreground tabular-nums">
              {rule.hits}
            </span>
            <span className="w-10 text-right text-xs" style={{ color: "var(--home-accent)" }}>
              {rule.action}
            </span>
          </li>
        ))}
      </ul>
    </PanelFrame>
  );
}

export const DOMAIN_PANELS: Record<HomeDomainPanel, () => ReactElement> = {
  identity: IdentityPanel,
  organization: OrganizationPanel,
  commerce: CommercePanel,
  risk: RiskPanel,
};
