"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { toast } from "sonner";
import { BellRing, ExternalLink, Gauge, Loader2, PackagePlus, RotateCcw, Save, Scale } from "lucide-react";

import { CardEmpty } from "@/components/overview/overview-kit";
import { Panel, SettingRow, TabStack } from "@/components/traffic/traffic-kit";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Skeleton } from "@/components/ui/skeleton";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import type { Rule } from "@/lib/api/risk";
import type { GeoAnomaly, GeoSignal } from "@/lib/api/risk-geo";
import { usePermissionChecker } from "@/lib/permissions";
import { useGeoAnomaly, useGeoMeta, useGeoSceneRules, useInvalidateGeoSceneRules, useSaveGeoAnomaly } from "@/lib/risk-geo-hooks";
import { useApplyTemplate, useRiskScenes, useRiskTemplates, useSaveRule } from "@/lib/risk-hooks";

import { SIGNAL_LABEL, errorText } from "./geo-kit";

/** 阈值滑块：取值范围与步长按各项的合理区间（与 geopolicy.Anomaly.Validate 一致的上限内） */
const SLIDERS: Array<{ key: Exclude<keyof GeoAnomaly, "notify">; title: string; min: number; max: number; step: number; unit: string }> = [
  { key: "maxSpeedKmh", title: "不可能旅行：移动速度超过", min: 200, max: 2000, step: 50, unit: "km/h" },
  { key: "minTravelKm", title: "至少移动多远才判速度（已扣定位误差）", min: 0, max: 1000, step: 10, unit: "公里" },
  { key: "maxGapHours", title: "两次登录间隔超过就不判速度", min: 1, max: 168, step: 1, unit: "小时" },
  { key: "minLogins", title: "有多少次登录后才判新地点与远离常住地", min: 1, max: 30, step: 1, unit: "次" },
  { key: "homeMinKm", title: "远离常住地的最小距离", min: 50, max: 5000, step: 50, unit: "公里" },
  { key: "homeRadiusFactor", title: "远离常住地：超过常住范围半径的倍数", min: 1, max: 10, step: 0.5, unit: "倍" },
  { key: "homeHalfLifeDays", title: "常住地权重减半的天数", min: 3, max: 180, step: 1, unit: "天" },
];

/**
 * ④ 异地判定：阈值（随地理策略一起发布）、要提醒本人的信号，以及各场景里地理规则的分值（随场景发布）。
 */
export function GeoAnomalySettings() {
  return (
    <TabStack>
      <div className="grid min-w-0 gap-4 @5xl:grid-cols-[minmax(0,7fr)_minmax(0,5fr)]">
        <Thresholds />
        <SceneScores />
      </div>
    </TabStack>
  );
}

function Thresholds() {
  const query = useGeoAnomaly();
  const meta = useGeoMeta();
  const save = useSaveGeoAnomaly();
  const can = usePermissionChecker();
  const canWrite = can("system:risk:write");
  const saved = query.data?.anomaly;
  const [draft, setDraft] = useState<GeoAnomaly | null>(null);
  const value = draft ?? saved;
  const dirty = !!draft && JSON.stringify(draft) !== JSON.stringify(saved);

  if (query.isLoading || !value) {
    return <Skeleton className="h-[480px] rounded-2xl" />;
  }
  const set = <K extends keyof GeoAnomaly>(k: K, v: GeoAnomaly[K]) => setDraft({ ...value, [k]: v });
  const toggleSignal = (s: GeoSignal, on: boolean) => set("notify", on ? [...value.notify, s] : value.notify.filter((x) => x !== s));

  return (
    <Panel
      icon={Gauge}
      tone="amber"
      title="异地判定阈值"
      aside={
        canWrite ? (
          <>
            <Button size="sm" variant="ghost" disabled={!meta.data} onClick={() => meta.data && setDraft(meta.data.defaultAnomaly)}>
              <RotateCcw />
              默认值
            </Button>
            <Button
              size="sm"
              disabled={!dirty || save.isPending}
              onClick={() =>
                draft &&
                save.mutate(draft, {
                  onSuccess: () => {
                    toast.success("已保存到草稿，发布后生效");
                    setDraft(null);
                  },
                  onError: (e) => toast.error(errorText(e, "保存失败")),
                })
              }
            >
              {save.isPending ? <Loader2 className="animate-spin" /> : <Save />}
              保存
            </Button>
          </>
        ) : null
      }
    >
      <div className="flex min-w-0 flex-col divide-y">
        {SLIDERS.map((s) => (
          <SettingRow key={s.key} title={s.title} value={`${value[s.key]} ${s.unit}`} stacked>
            <Slider
              min={s.min}
              max={s.max}
              step={s.step}
              value={[value[s.key]]}
              disabled={!canWrite}
              onValueChange={([v]) => set(s.key, v)}
              aria-label={s.title}
            />
          </SettingRow>
        ))}
        <SettingRow title="登录后给本人发「异常登录提醒」" stacked>
          <div className="flex min-w-0 flex-wrap gap-x-4 gap-y-2">
            {(meta.data?.signals ?? (Object.keys(SIGNAL_LABEL) as GeoSignal[])).map((sig) => (
              <label key={sig} className="flex items-center gap-1.5 text-sm">
                <Checkbox checked={value.notify.includes(sig)} disabled={!canWrite} onCheckedChange={(on) => toggleSignal(sig, !!on)} />
                {SIGNAL_LABEL[sig]}
              </label>
            ))}
          </div>
        </SettingRow>
      </div>
    </Panel>
  );
}

function SceneScores() {
  const rules = useGeoSceneRules();
  const scenes = useRiskScenes();
  const templates = useRiskTemplates();
  const meta = useGeoMeta();
  const apply = useApplyTemplate();
  const can = usePermissionChecker();
  const canWrite = can("system:risk:write");
  const sceneName = useMemo(() => new Map((scenes.data ?? []).map((s) => [s.key, s.name])), [scenes.data]);
  const template = (templates.data ?? []).find((t) => t.key === (meta.data?.templateKey ?? "geo"));
  const list = useMemo(() => rules.data ?? [], [rules.data]);
  const byScene = useMemo(() => {
    const out = new Map<string, Rule[]>();
    for (const r of list) out.set(r.scene, [...(out.get(r.scene) ?? []), r]);
    return [...out.entries()];
  }, [list]);
  const missing = (template?.scenes ?? []).filter((s) => s !== "*" && !list.some((r) => r.scene === s));
  const [installing, setInstalling] = useState(false);

  const install = async () => {
    if (!template) return;
    setInstalling(true);
    let installed = 0;
    try {
      for (const scene of missing) {
        const r = await apply.mutateAsync({ template: template.key, scene, observe: false });
        installed += r.installed;
      }
      toast.success(`已装 ${installed} 条规则，场景发布后生效`);
    } catch (e) {
      toast.error(errorText(e, "安装失败"));
    } finally {
      setInstalling(false);
    }
  };

  return (
    <Panel
      icon={Scale}
      tone="sky"
      title="各场景的地理规则分值"
      aside={
        canWrite && template && missing.length ? (
          <Button size="sm" variant="outline" disabled={installing} onClick={install}>
            {installing ? <Loader2 className="animate-spin" /> : <PackagePlus />}
            装到 {missing.length} 个场景
          </Button>
        ) : null
      }
    >
      {rules.isLoading ? (
        <Skeleton className="h-40" />
      ) : byScene.length === 0 ? (
        <CardEmpty icon={BellRing} title="场景里还没有地理规则" />
      ) : (
        <div className="flex min-w-0 flex-col gap-4">
          {byScene.map(([scene, rs]) => (
            <section key={scene} className="flex min-w-0 flex-col gap-1">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium">{scene === "*" ? "全部场景" : (sceneName.get(scene) ?? scene)}</span>
                {scene !== "*" ? (
                  <Link href={`/risk-control/scenes/${encodeURIComponent(scene)}`} className="flex items-center gap-0.5 text-xs text-muted-foreground hover:text-foreground">
                    发布
                    <ExternalLink className="size-3" />
                  </Link>
                ) : null}
              </div>
              <div className="flex min-w-0 flex-col divide-y rounded-xl border">
                {rs.map((r) => (
                  <ScoreRow key={r.id} rule={r} canWrite={canWrite} />
                ))}
              </div>
            </section>
          ))}
        </div>
      )}
    </Panel>
  );
}

function ScoreRow({ rule, canWrite }: { rule: Rule; canWrite: boolean }) {
  const save = useSaveRule();
  const refresh = useInvalidateGeoSceneRules();
  const [score, setScore] = useState<number | null>(null);
  const value = score ?? rule.score;
  const commit = (patch: Partial<Rule>) =>
    save.mutate(
      { ...rule, ...patch },
      {
        onSuccess: () => {
          setScore(null);
          refresh();
          toast.success("已保存，场景发布后生效");
        },
        onError: (e) => toast.error(errorText(e, "保存失败")),
      }
    );

  return (
    <div className="flex min-w-0 flex-col gap-2 px-3 py-2.5">
      <div className="flex min-w-0 items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-sm">{rule.name}</span>
        {rule.mode === "observe" ? <Badge variant="info" size="sm">观察</Badge> : null}
        <span className="w-10 text-right text-xs tabular-nums text-muted-foreground">{value} 分</span>
        <Switch checked={rule.enabled} disabled={!canWrite || save.isPending} onCheckedChange={(on) => commit({ enabled: on })} aria-label="启用" />
      </div>
      <Slider
        min={0}
        max={100}
        step={5}
        value={[value]}
        disabled={!canWrite || !rule.enabled}
        onValueChange={([v]) => setScore(v)}
        onValueCommit={([v]) => v !== rule.score && commit({ score: v })}
        aria-label={`${rule.name}分值`}
      />
    </div>
  );
}
