"use client";

import { useState, type ReactNode } from "react";
import { toast } from "sonner";
import { ClipboardList, Gauge, Loader2, MessageSquareWarning, Radar, Save } from "lucide-react";
import { DetailPanel } from "@/components/apps/detail/app-detail-kit";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import type { GovernancePolicy } from "@/lib/api/platform-governance";
import { formatDateTimeMinute } from "@/lib/datetime";
import { useGovernancePolicyQuery, useSaveGovernancePolicyMutation } from "@/lib/platform-governance-hooks";
import { CreditPill, SEVERITY_META, errorText } from "./governance-kit";

/**
 * 治理策略。每一项都有执行点（见后端 platformdomain.Policy 的注释），越界值由服务端拉回合理范围，
 * 保存后以服务端返回的值为准。修改需要危险操作权限：它决定全站应用的申诉权利与记分口径。
 */
export function GovernanceSettingsPanel({ canEdit }: { canEdit: boolean }) {
  const query = useGovernancePolicyQuery();
  if (query.isLoading || !query.data) {
    return (
      <div className="grid gap-4 xl:grid-cols-2">
        {Array.from({ length: 4 }).map((_, i) => (
          <Skeleton key={i} className="h-64 w-full rounded-2xl" />
        ))}
      </div>
    );
  }
  // 草稿按服务端版本绑定：保存成功后 meta.updatedAt 变化，表单以新值重新初始化
  return <PolicyForm key={query.data.meta?.updatedAt ?? "default"} policy={query.data} canEdit={canEdit} />;
}

function PolicyForm({ policy, canEdit }: { policy: GovernancePolicy; canEdit: boolean }) {
  const [draft, setDraft] = useState<GovernancePolicy>(policy);
  const save = useSaveGovernancePolicyMutation();
  const dirty = JSON.stringify(draft) !== JSON.stringify(policy);

  const set = <K extends keyof GovernancePolicy>(section: K, patch: Partial<GovernancePolicy[K]>) =>
    setDraft((prev) => ({ ...prev, [section]: { ...(prev[section] as object), ...patch } }));

  const submit = async () => {
    try {
      await save.mutateAsync({ ...draft, meta: undefined });
      toast.success("治理策略已保存");
    } catch (error) {
      toast.error(errorText(error, "保存失败"));
    }
  };

  const t = draft.strike.thresholds;

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-xs text-muted-foreground">{policy.meta ? `最近修改 ${formatDateTimeMinute(policy.meta.updatedAt)}` : "默认策略"}</span>
        {canEdit ? (
          <div className="flex items-center gap-2">
            <Button size="sm" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(policy)}>
              还原
            </Button>
            <Button size="sm" className="gap-1" disabled={!dirty || save.isPending} onClick={submit}>
              {save.isPending ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
              保存
            </Button>
          </div>
        ) : (
          <span className="text-xs text-muted-foreground">只读</span>
        )}
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <DetailPanel icon={MessageSquareWarning} tone="violet" title="申诉">
          <Rows>
            <NumberRow label="说明最少字数" value={draft.appeal.minLength} disabled={!canEdit} onChange={(v) => set("appeal", { minLength: v })} />
            <NumberRow label="说明最多字数" value={draft.appeal.maxLength} disabled={!canEdit} onChange={(v) => set("appeal", { maxLength: v })} />
            <NumberRow label="每段治理可申诉次数" value={draft.appeal.maxPerEpisode} disabled={!canEdit} onChange={(v) => set("appeal", { maxPerEpisode: v })} />
            <NumberRow label="驳回后冷却" unit="小时" value={draft.appeal.cooldownHours} disabled={!canEdit} onChange={(v) => set("appeal", { cooldownHours: v })} />
            <NumberRow label="处理时限" unit="小时" value={draft.appeal.slaHours} disabled={!canEdit} onChange={(v) => set("appeal", { slaHours: v })} />
            <Row label="允许申请复审">
              <Switch checked={draft.appeal.secondLevel} disabled={!canEdit} onCheckedChange={(v) => set("appeal", { secondLevel: v })} />
            </Row>
            <NumberRow
              label="复审申请期限"
              unit="天"
              value={draft.appeal.secondLevelWindowDays}
              disabled={!canEdit || !draft.appeal.secondLevel}
              onChange={(v) => set("appeal", { secondLevelWindowDays: v })}
            />
          </Rows>
        </DetailPanel>

        <DetailPanel icon={Gauge} tone="rose" title="违规记分与信用分">
          <Rows>
            <NumberRow label="记分有效期" unit="天" value={draft.strike.validityDays} disabled={!canEdit} onChange={(v) => set("strike", { validityDays: v })} />
            {(Object.keys(SEVERITY_META) as (keyof typeof SEVERITY_META)[]).map((key) => (
              <NumberRow
                key={key}
                label={`${SEVERITY_META[key].label}违规记分`}
                unit="分"
                value={draft.strike.points[key]}
                disabled={!canEdit}
                onChange={(v) => set("strike", { points: { ...draft.strike.points, [key]: v } })}
              />
            ))}
          </Rows>
          <div className="mt-4 rounded-xl border border-border/70 p-3">
            <div className="mb-2 text-[11px] text-muted-foreground">信用分不高于以下值时建议</div>
            <Rows>
              {(
                [
                  ["restrict", "部分受限"],
                  ["freeze", "冻结"],
                  ["suspend", "停运"],
                  ["ban", "封禁"]
                ] as const
              ).map(([key, label]) => (
                <NumberRow
                  key={key}
                  label={label}
                  value={t[key]}
                  disabled={!canEdit}
                  onChange={(v) => set("strike", { thresholds: { ...t, [key]: v } })}
                  aside={<CreditPill score={t[key]} thresholds={t} />}
                />
              ))}
            </Rows>
            {!(t.restrict > t.freeze && t.freeze > t.suspend && t.suspend > t.ban) ? (
              <p className="mt-2 text-[11px] text-rose-500">阈值需从上到下递减，否则保存后回到默认值</p>
            ) : null}
          </div>
        </DetailPanel>

        <DetailPanel icon={ClipboardList} tone="amber" title="整改通知">
          <Rows>
            <NumberRow label="默认整改期限" unit="天" value={draft.notice.defaultDays} disabled={!canEdit} onChange={(v) => set("notice", { defaultDays: v })} />
            <NumberRow label="整改要求最多条数" value={draft.notice.maxItems} disabled={!canEdit} onChange={(v) => set("notice", { maxItems: v })} />
            <NumberRow label="截止前提醒" unit="小时" value={draft.notice.remindBeforeHours} disabled={!canEdit} onChange={(v) => set("notice", { remindBeforeHours: v })} />
          </Rows>
        </DetailPanel>

        <DetailPanel icon={Radar} tone="sky" title="异常信号">
          <Rows>
            <NumberRow label="注册突增倍数" unit="倍" step={0.5} value={draft.signals.registerSurgeRatio} disabled={!canEdit} onChange={(v) => set("signals", { registerSurgeRatio: v })} />
            <NumberRow label="注册突增最少人数" value={draft.signals.registerSurgeMin} disabled={!canEdit} onChange={(v) => set("signals", { registerSurgeMin: v })} />
            <PercentRow label="登录失败率" value={draft.signals.loginFailureRatio} disabled={!canEdit} onChange={(v) => set("signals", { loginFailureRatio: v })} />
            <NumberRow label="登录失败最少次数" value={draft.signals.loginFailureMin} disabled={!canEdit} onChange={(v) => set("signals", { loginFailureMin: v })} />
            <PercentRow label="封禁用户比例" value={draft.signals.bannedRatio} disabled={!canEdit} onChange={(v) => set("signals", { bannedRatio: v })} />
            <NumberRow label="封禁用户最少人数" value={draft.signals.bannedMin} disabled={!canEdit} onChange={(v) => set("signals", { bannedMin: v })} />
            <PercentRow label="退款率" value={draft.signals.refundRatio} disabled={!canEdit} onChange={(v) => set("signals", { refundRatio: v })} />
            <NumberRow label="退款最少单数" value={draft.signals.refundMin} disabled={!canEdit} onChange={(v) => set("signals", { refundMin: v })} />
          </Rows>
        </DetailPanel>
      </div>
    </div>
  );
}

function Rows({ children }: { children: ReactNode }) {
  return <div className="flex flex-col divide-y divide-border/60">{children}</div>;
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-3 py-1.5">
      <span className="text-xs">{label}</span>
      <div className="flex shrink-0 items-center gap-2">{children}</div>
    </div>
  );
}

function NumberRow({
  label,
  value,
  unit,
  step = 1,
  disabled,
  aside,
  onChange
}: {
  label: string;
  value: number;
  unit?: string;
  step?: number;
  disabled?: boolean;
  aside?: ReactNode;
  onChange: (value: number) => void;
}) {
  return (
    <Row label={label}>
      {aside}
      <Input
        type="number"
        step={step}
        min={0}
        className="h-8 w-24 text-right text-xs tabular-nums"
        value={Number.isFinite(value) ? value : 0}
        disabled={disabled}
        onChange={(event) => onChange(Number(event.target.value))}
      />
      {unit ? <span className="w-6 text-[11px] text-muted-foreground">{unit}</span> : <span className="w-6" />}
    </Row>
  );
}

function PercentRow({ label, value, disabled, onChange }: { label: string; value: number; disabled?: boolean; onChange: (value: number) => void }) {
  return (
    <NumberRow
      label={label}
      unit="%"
      value={Math.round(value * 1000) / 10}
      disabled={disabled}
      onChange={(v) => onChange(Math.max(0, v) / 100)}
    />
  );
}
