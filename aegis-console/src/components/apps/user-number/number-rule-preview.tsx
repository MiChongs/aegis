"use client";

import { Eye, Search, UserRound } from "lucide-react";
import { InfoGrid, Section, StateBlock, errorMessage } from "@/components/users/detail/kit";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { NUMBER_PATTERN, type NumberPreview, type NumberPreviewCell, type NumberRetention, type NumberTierSpec } from "@/lib/api/user-number";
import { cn } from "@/lib/utils";
import { BLOCK_LABEL, retentionLabel } from "./number-rule-shared";
import { HoldKindBadge, NumberText, NumberTierBadge, NumberUserCell, PatternList } from "./number-shared";

/**
 * 规则预览：拿当前草稿（防抖后）问后端「这个号对每一类人、对这个人是什么结论」，与换号时的 Settings.Judge 同一个函数。
 * 输入框的值与请求放在区块骨架那一层，体检与预览是同一个请求，这里只负责输入与展示。
 */

export type NumberProbe = { number: string; userId: string };

export function NumberRulePreview({
  appKey,
  probe,
  onProbeChange,
  preview,
  fetching,
  error,
  tiers,
  defaultLength,
  appRetention,
  onSelectRule
}: {
  appKey: string;
  probe: NumberProbe;
  onProbeChange: (next: NumberProbe) => void;
  preview?: NumberPreview;
  fetching: boolean;
  error: unknown;
  tiers?: NumberTierSpec[] | null;
  defaultLength: number;
  appRetention?: NumberRetention;
  onSelectRule: (id: string) => void;
}) {
  const numberValid = NUMBER_PATTERN.test(probe.number);
  const data = numberValid ? preview?.number : undefined;

  return (
    <Section
      title="预览"
      icon={Eye}
      tone="info"
      toolbar={
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-full sm:w-52">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={probe.number}
              inputMode="numeric"
              maxLength={12}
              placeholder="号码（1–12 位）"
              onChange={(event) => onProbeChange({ ...probe, number: event.target.value.replace(/\D/g, "") })}
              className="h-8 pl-8 font-mono text-sm tabular-nums"
            />
          </div>
          <div className="relative w-full sm:w-40">
            <UserRound className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={probe.userId}
              inputMode="numeric"
              maxLength={19}
              placeholder="用户 ID（可选）"
              onChange={(event) => onProbeChange({ ...probe, userId: event.target.value.replace(/\D/g, "") })}
              className="h-8 pl-8 font-mono text-sm tabular-nums"
            />
          </div>
          {probe.number && !numberValid ? <span className="text-xs text-muted-foreground">号码须为 1–12 位且不以 0 开头</span> : null}
          {fetching ? <span className="text-[11px] text-muted-foreground">计算中</span> : null}
        </div>
      }
    >
      {!numberValid ? (
        <StateBlock compact icon={Eye} title="输入号码预览" />
      ) : error && !data ? (
        <StateBlock kind="error" compact description={errorMessage(error)} />
      ) : !data ? (
        <div className="py-8 text-center text-xs text-muted-foreground">计算中</div>
      ) : (
        <div className={cn("space-y-4 transition-opacity", fetching && "opacity-60")}>
          <div className="flex flex-wrap items-center gap-2">
            <NumberText number={data.number} size="lg" />
            <NumberTierBadge tier={data.tier} tiers={tiers} className="text-xs" />
            {data.short ? <Badge variant="warning">短号</Badge> : null}
            <Badge variant="outline">{data.length} 位</Badge>
            {data.length === defaultLength ? (
              <Badge variant={data.plainDefault ? "success" : "secondary"}>{data.plainDefault ? "可作默认号" : "不作默认号"}</Badge>
            ) : null}
          </div>
          <InfoGrid
            columns={3}
            items={[
              { label: "命中规律", value: <PatternList names={data.patternNames} />, wide: true },
              { label: "等级来源", value: data.tierRule ? `规则「${data.tierRule}」` : "按规律判定" },
              {
                label: "使用者",
                value: data.ownerId ? <NumberUserCell appKey={appKey} userId={data.ownerId} account={data.ownerAccount} /> : "无人使用"
              },
              { label: "占用", value: data.hold ? <HoldKindBadge kind={data.hold.kind} /> : "无" }
            ]}
          />

          <div className="space-y-1.5">
            <div className="text-[11px] font-medium text-muted-foreground">命中的规则</div>
            {data.matched?.length ? (
              <ul className="divide-y rounded-xl border">
                {data.matched.map((hit) => (
                  <li key={hit.rule}>
                    <button
                      type="button"
                      onClick={() => onSelectRule(hit.rule)}
                      className="flex w-full flex-wrap items-center gap-2 px-3 py-2 text-left text-xs hover:bg-accent/30"
                    >
                      <span className="font-mono text-[10px] text-muted-foreground tabular-nums">#{hit.priority}</span>
                      <span className="font-medium">{hit.name}</span>
                      {hit.exclusive ? <Badge variant="danger" size="sm">独占</Badge> : null}
                      {hit.tier !== undefined && hit.tier !== null ? <NumberTierBadge tier={hit.tier} tiers={tiers} /> : null}
                      <span className="ml-auto text-muted-foreground">{hit.audiences?.length ? hit.audiences.join("、") : "无对照"}</span>
                    </button>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-xs text-muted-foreground">没有命中任何规则，走默认规则</p>
            )}
          </div>

          <div className="space-y-1.5">
            <div className="text-[11px] font-medium text-muted-foreground">结论</div>
            <div className="-mx-4 overflow-x-auto sm:-mx-5">
              <table className="w-full min-w-[720px] text-xs">
                <thead>
                  <tr className="border-y bg-muted/30 text-muted-foreground">
                    <th className="h-8 px-4 text-left font-medium sm:pl-5">受众</th>
                    <th className="h-8 px-2 text-left font-medium">能否取得</th>
                    <th className="h-8 px-2 text-left font-medium">花费</th>
                    <th className="h-8 px-2 text-left font-medium">冷却</th>
                    <th className="h-8 px-2 text-left font-medium">所属规则</th>
                    <th className="h-8 px-4 text-left font-medium sm:pr-5">失去资格后</th>
                  </tr>
                </thead>
                <tbody>
                  {(data.matrix ?? []).map((cell) => (
                    <VerdictRow key={cell.key} cell={cell} appRetention={appRetention} onSelectRule={onSelectRule} />
                  ))}
                  {data.user ? <VerdictRow cell={data.user} appRetention={appRetention} onSelectRule={onSelectRule} highlight /> : null}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      )}
    </Section>
  );
}

function VerdictRow({
  cell,
  appRetention,
  highlight,
  onSelectRule
}: {
  cell: NumberPreviewCell;
  appRetention?: NumberRetention;
  highlight?: boolean;
  onSelectRule: (id: string) => void;
}) {
  const blocked = Boolean(cell.blocked);
  return (
    <tr className={cn("border-b last:border-b-0", highlight && "bg-sky-500/5")}>
      <td className="px-4 py-2 font-medium sm:pl-5">{cell.label}</td>
      <td className="px-2 py-2">
        {blocked ? (
          <div className="space-y-0.5">
            <Badge variant="danger" size="sm">
              {BLOCK_LABEL[cell.blocked ?? ""] ?? "拿不到"}
            </Badge>
            <div className="text-[10px] text-muted-foreground">{cell.message}</div>
          </div>
        ) : (
          <div className="flex flex-wrap gap-1">
            <Badge variant={cell.pick ? "success" : "secondary"} size="sm">
              {cell.pick ? "可自选" : "不可自选"}
            </Badge>
            <Badge variant={cell.draw ? "info" : "secondary"} size="sm">
              {cell.draw ? "可摇到" : "摇不到"}
            </Badge>
          </div>
        )}
      </td>
      <td className="px-2 py-2 text-muted-foreground">{blocked || !cell.pick ? "—" : cell.costLabel || "—"}</td>
      <td className="px-2 py-2 tabular-nums text-muted-foreground">{cell.cooldownDays ? `${cell.cooldownDays} 天` : "不限"}</td>
      <td className="px-2 py-2">
        {cell.rule ? (
          <button type="button" className="hover:underline" onClick={() => onSelectRule(cell.rule as string)}>
            {cell.ruleName || cell.rule}
          </button>
        ) : (
          <span className="text-muted-foreground">{blocked ? "—" : "默认规则"}</span>
        )}
      </td>
      <td className="px-4 py-2 text-muted-foreground sm:pr-5">
        {cell.retention ? retentionLabel(cell.retention, appRetention) : blocked ? "—" : "照常持有"}
      </td>
    </tr>
  );
}
