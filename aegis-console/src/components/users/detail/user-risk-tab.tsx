"use client";

/**
 * 用户详情 → 风控。
 *
 * 版面：顶部一行结论（风险等级、最高风险分、被拦次数、关联账号、名单，右边「处置」「解除」）；
 * 中间是关系网络（左画布、右边选中点与关联的人）；下面六个子页签同步到 `?sub=`：
 * 决策、设备与网络、登录轨迹、规则与特征、告警与复核、业务事件。组件在 ./risk/ 下，登录轨迹在 components/risk/geo。
 */
import { useMemo, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { Fingerprint, History, ListChecks, Route, ScrollText, ShieldAlert, Siren } from "lucide-react";

import { DecisionDetailDialog, useSceneName } from "@/components/risk/decisions";
import { GeoTrailReplay } from "@/components/risk/geo/geo-trail";
import { analyze } from "@/components/risk/graph/graph-model";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { AdminAppUserDetail } from "@/lib/api/types";
import { useRiskUserProfile } from "@/lib/risk-hooks";
import { RiskScopeProvider } from "@/lib/risk-scope";

import { Panel } from "./user-detail-shared";
import { RiskAlerts } from "./risk/risk-alerts";
import { RiskDecisions } from "./risk/risk-decisions";
import { RiskEvents } from "./risk/risk-events";
import { RiskGraphSection } from "./risk/risk-graph-section";
import { Empty, useLookup } from "./risk/risk-kit";
import { RiskNetwork } from "./risk/risk-network";
import { RiskRules } from "./risk/risk-rules";
import { RiskSummary } from "./risk/risk-summary";

const SUBS = [
  { value: "decisions", label: "决策", icon: ScrollText },
  { value: "network", label: "设备与网络", icon: Fingerprint },
  { value: "geo", label: "登录轨迹", icon: Route },
  { value: "rules", label: "规则与特征", icon: ListChecks },
  { value: "alerts", label: "告警与复核", icon: Siren },
  { value: "events", label: "业务事件", icon: History },
] as const;

type Sub = (typeof SUBS)[number]["value"];

/** 用户详情走应用作用域：只要有这个应用的风控权限就能看，处置只影响本应用 */
export function UserRiskTab(props: { appKey: string; userId: number; user: AdminAppUserDetail }) {
  return (
    <RiskScopeProvider appId={props.user.appid || null}>
      <UserRisk {...props} />
    </RiskScopeProvider>
  );
}

function UserRisk({ appKey, userId, user }: { appKey: string; userId: number; user: AdminAppUserDetail }) {
  const appId = user.appid;
  const router = useRouter();
  const searchParams = useSearchParams();
  const raw = searchParams.get("sub");
  const sub: Sub = SUBS.some((s) => s.value === raw) ? (raw as Sub) : "decisions";
  const [days, setDays] = useState(30);
  const [openDecision, setOpenDecision] = useState<string | null>(null);
  const profile = useRiskUserProfile(appId, userId, days);
  const data = profile.data;
  const loading = profile.isLoading;
  const name = user.nickname || user.account || `用户 #${userId}`;
  const sceneName = useSceneName();
  const look = useLookup(data);
  const graph = data?.graph;
  const relations = useMemo(() => (graph ? analyze(graph).relations : []), [graph]);

  function select(next: string) {
    const params = new URLSearchParams(searchParams.toString());
    params.set("sub", next);
    router.replace(`?${params.toString()}`, { scroll: false });
  }

  if (!appId) {
    return <Panel title="风控" icon={<ShieldAlert className="size-4" />}><Empty text="读不到用户所属应用" /></Panel>;
  }
  if (profile.isError) {
    return (
      <Panel title="风控" icon={<ShieldAlert className="size-4" />}>
        <div className="flex flex-col items-center gap-3 py-6">
          <p className="text-sm text-muted-foreground">风控服务暂不可用</p>
          <Button size="sm" variant="outline" onClick={() => profile.refetch()} disabled={profile.isFetching}>重试</Button>
        </div>
      </Panel>
    );
  }

  const errors = data?.errors ?? {};
  const counts: Partial<Record<Sub, number>> = {
    decisions: (data?.decisions ?? []).filter((d) => d.action !== "pass").length,
    alerts: (data?.alerts?.length ?? 0) + (data?.cases ?? []).filter((c) => c.status === "pending").length,
  };

  return (
    <div className="flex flex-col gap-4">
      <RiskSummary
        appKey={appKey}
        appId={appId}
        userId={userId}
        name={name}
        account={user.account}
        profile={data}
        relations={relations}
        days={days}
        onDays={setDays}
        loading={loading}
        refreshing={profile.isFetching && !loading}
        look={look}
      />

      <RiskGraphSection appKey={appKey} appId={appId} graph={data?.graph} days={days} loading={loading} error={errors.graph} />

      <Tabs value={sub} onValueChange={select}>
        <TabsList className="w-full justify-start overflow-x-auto sm:w-auto">
          {SUBS.map(({ value, label, icon: Icon }) => (
            <TabsTrigger key={value} value={value} className="flex-none px-3 sm:px-4">
              <Icon />
              {label}
              {counts[value] ? <Badge variant={value === "alerts" ? "warning" : "secondary"} size="sm">{counts[value]}</Badge> : null}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {sub === "decisions" ? (
        <RiskDecisions
          timeline={data?.timeline ?? []}
          decisions={data?.decisions ?? []}
          days={days}
          appId={appId}
          userId={userId}
          sceneName={sceneName}
          look={look}
          loading={loading}
          errors={errors}
          onOpen={setOpenDecision}
        />
      ) : sub === "network" ? (
        <RiskNetwork devices={data?.devices ?? []} ips={data?.ips ?? []} appKey={appKey} look={look} loading={loading} />
      ) : sub === "geo" ? (
        <Panel title="登录轨迹" icon={<Route className="size-4" />}>
          <GeoTrailReplay appId={appId} userId={userId} />
        </Panel>
      ) : sub === "rules" ? (
        <RiskRules
          scenes={data?.scenes ?? []}
          rules={data?.rules ?? []}
          names={data?.names}
          ruleMeta={data?.ruleMeta}
          features={data?.features ?? []}
          total={data?.summary?.total ?? 0}
          sceneName={sceneName}
          loading={loading}
          errors={errors}
        />
      ) : sub === "alerts" ? (
        <RiskAlerts
          alerts={data?.alerts ?? []}
          cases={data?.cases ?? []}
          appId={appId}
          sceneName={sceneName}
          look={look}
          loading={loading}
          errors={errors}
          onOpenDecision={setOpenDecision}
        />
      ) : (
        <RiskEvents rows={data?.events ?? []} sceneName={sceneName} look={look} loading={loading} error={errors.events} />
      )}

      <DecisionDetailDialog id={openDecision} open={!!openDecision} onOpenChange={(o) => !o && setOpenDecision(null)} />
    </div>
  );
}
