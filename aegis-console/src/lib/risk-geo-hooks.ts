"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import * as geo from "@/lib/api/risk-geo";
import { useAdminToken } from "@/lib/admin-hooks";
import { RISK_KEYS } from "@/lib/risk-hooks";
import { useRiskClient, useScopedQuery } from "@/lib/risk-scope";

/**
 * 地理风控的 React Query hooks（docs/risk-geo.md）。
 *
 * 草稿类写操作（区域、访问规则、异地判定）失效草稿与概况（运行条上的「未发布改动」跟着变）；
 * 发布、回滚、撤下另外失效发布记录；分值改的是场景规则，失效风控规则与场景。
 */

export const GEO_KEYS = {
  all: ["risk", "geo"] as const,
  meta: ["risk", "geo", "meta"] as const,
  overview: ["risk", "geo", "overview"] as const,
  zones: ["risk", "geo", "zones"] as const,
  rules: ["risk", "geo", "rules"] as const,
  anomaly: ["risk", "geo", "anomaly"] as const,
  sceneRules: ["risk", "geo", "scene-rules"] as const,
  draft: ["risk", "geo", "draft"] as const,
  releases: ["risk", "geo", "releases"] as const,
  areas: ["risk", "geo", "areas"] as const,
  heatmap: ["risk", "geo", "heatmap"] as const,
  clusters: ["risk", "geo", "clusters"] as const,
  trail: ["risk", "geo", "trail"] as const,
  locate: ["risk", "geo", "locate"] as const,
};

function useToken() {
  return useAdminToken() as string;
}

function useInvalidate() {
  const qc = useQueryClient();
  return (...keys: ReadonlyArray<readonly unknown[]>) => {
    for (const key of keys) qc.invalidateQueries({ queryKey: key });
    qc.invalidateQueries({ queryKey: RISK_KEYS.audit });
  };
}

const DRAFT_KEYS = [GEO_KEYS.draft, GEO_KEYS.overview] as const;

// ── 读 ──

export function useGeoMeta() {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.meta, queryFn: () => geo.getGeoMeta(t), enabled: !!t, staleTime: 10 * 60_000 });
}

export function useGeoOverview(app?: number) {
  const t = useToken();
  return useQuery({
    queryKey: [...GEO_KEYS.overview, app ?? 0],
    queryFn: () => geo.getGeoOverview(t, { app }),
    enabled: !!t,
    refetchInterval: 60_000,
    placeholderData: keepPreviousData,
  });
}

export function useGeoZones() {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.zones, queryFn: () => geo.listGeoZones(t), enabled: !!t });
}

export function useGeoRules() {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.rules, queryFn: () => geo.listGeoRules(t), enabled: !!t });
}

export function useGeoAnomaly() {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.anomaly, queryFn: () => geo.getGeoAnomaly(t), enabled: !!t });
}

export function useGeoSceneRules() {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.sceneRules], queryFn: () => geo.listGeoSceneRules(t), enabled: !!t });
}

export function useGeoDraft(enabled = true) {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.draft, queryFn: () => geo.getGeoDraft(t), enabled: !!t && enabled });
}

export function useGeoReleases(enabled = true) {
  const t = useToken();
  return useQuery({ queryKey: GEO_KEYS.releases, queryFn: () => geo.listGeoReleases(t), enabled: !!t && enabled });
}

export function useGeoRelease(id: number | null) {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.releases, id], queryFn: () => geo.getGeoRelease(t, id as number), enabled: !!t && !!id });
}

/** 属地目录：国家列表一份，省市按国家各一份；目录随数据版本变，会话内不重取 */
export function useGeoCountries() {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.areas, ""], queryFn: () => geo.listGeoCountries(t), enabled: !!t, staleTime: Infinity });
}

export function useGeoProvinces(country: string) {
  const t = useToken();
  return useQuery({
    queryKey: [...GEO_KEYS.areas, country],
    queryFn: () => geo.listGeoProvinces(t, country),
    enabled: !!t && country.length === 2,
    staleTime: Infinity,
  });
}

export function useGeoLocate(ip: string) {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.locate, ip], queryFn: () => geo.locateGeo(t, ip), enabled: !!t && !!ip, retry: false });
}

export function useGeoHeatmap(q: { kind: geo.HeatKind; hours: number; app?: number }) {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.heatmap, q], queryFn: () => geo.getGeoHeatmap(t, q), enabled: !!t, placeholderData: keepPreviousData });
}

export function useGeoClusters(q: { kind: geo.ClusterKind; hours: number; app?: number }) {
  const t = useToken();
  return useQuery({ queryKey: [...GEO_KEYS.clusters, q], queryFn: () => geo.getGeoClusters(t, q), enabled: !!t, placeholderData: keepPreviousData });
}

export function useGeoTrail(q: { app: number; user: number; days: number }) {
  const t = useRiskClient();
  return useScopedQuery(t, {
    queryKey: [...GEO_KEYS.trail, q],
    queryFn: () => geo.getGeoTrail(t, q),
    enabled: !!t.token && q.app > 0 && q.user > 0,
    placeholderData: keepPreviousData,
  });
}

// ── 写 ──

export function useSaveGeoZone() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: (z: geo.GeoZone) => geo.saveGeoZone(t, z), onSuccess: () => inv(GEO_KEYS.zones, ...DRAFT_KEYS) });
}

export function useDeleteGeoZone() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: (key: string) => geo.deleteGeoZone(t, key), onSuccess: () => inv(GEO_KEYS.zones, ...DRAFT_KEYS) });
}

export function usePreviewGeo() {
  const t = useToken();
  return useMutation({ mutationFn: (input: Parameters<typeof geo.previewGeo>[1]) => geo.previewGeo(t, input) });
}

export function useSaveGeoRule() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({
    mutationFn: ({ id, rule }: { id?: string; rule: geo.GeoRuleInput }) => (id ? geo.updateGeoRule(t, id, rule) : geo.createGeoRule(t, rule)),
    onSuccess: () => inv(GEO_KEYS.rules, GEO_KEYS.zones, ...DRAFT_KEYS),
  });
}

export function useBatchGeoRules() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({
    mutationFn: ({ ids, action }: { ids: string[]; action: "enable" | "disable" | "delete" }) => geo.batchGeoRules(t, ids, action),
    onSuccess: () => inv(GEO_KEYS.rules, GEO_KEYS.zones, ...DRAFT_KEYS),
  });
}

export function useSaveGeoAnomaly() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: (a: geo.GeoAnomaly) => geo.saveGeoAnomaly(t, a), onSuccess: () => inv(GEO_KEYS.anomaly, ...DRAFT_KEYS) });
}

export function usePublishGeo() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: (note: string) => geo.publishGeo(t, note), onSuccess: () => inv(GEO_KEYS.releases, ...DRAFT_KEYS) });
}

export function useRollbackGeo() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: (id: number) => geo.rollbackGeo(t, id), onSuccess: () => inv(GEO_KEYS.releases, ...DRAFT_KEYS) });
}

export function useWithdrawGeo() {
  const t = useToken();
  const inv = useInvalidate();
  return useMutation({ mutationFn: () => geo.withdrawGeo(t), onSuccess: () => inv(GEO_KEYS.releases, ...DRAFT_KEYS) });
}

/** 场景里地理规则的分值：存规则后失效地理规则列表与风控规则、场景（场景要重新发布才生效） */
export function useInvalidateGeoSceneRules() {
  const inv = useInvalidate();
  return () => inv(GEO_KEYS.sceneRules, RISK_KEYS.rules, RISK_KEYS.scenes, ["risk", "bundle"]);
}
