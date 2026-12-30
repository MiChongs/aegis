"use client";

import { useCallback, useMemo } from "react";
import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import type { LiveFilterKey, LiveUserFilter } from "@/lib/online-live/types";

/** 在线会话页签的地址栏状态：视图、应用范围、搜索、筛选与页码。 */

export const ONLINE_VIEWS = ["live", "users", "admins"] as const;
export type OnlineView = (typeof ONLINE_VIEWS)[number];

const FILTER_KEYS = [
  "source",
  "platform",
  "os",
  "appVersion",
  "device",
  "country",
  "region",
  "isp",
  "countryCode",
  "point"
] as const satisfies readonly LiveFilterKey[];

const parsers = {
  view: parseAsStringLiteral(ONLINE_VIEWS).withDefault("live"),
  app: parseAsInteger.withDefault(0),
  q: parseAsString.withDefault(""),
  page: parseAsInteger.withDefault(1),
  // 筛选值可以是空串（未上报），与「没有这项筛选」的 null 不同
  source: parseAsString,
  platform: parseAsString,
  os: parseAsString,
  appVersion: parseAsString,
  device: parseAsString,
  country: parseAsString,
  region: parseAsString,
  isp: parseAsString,
  countryCode: parseAsString,
  point: parseAsString
};

const NO_FILTER = Object.fromEntries(FILTER_KEYS.map((key) => [key, null])) as Record<LiveFilterKey, null>;

export function useOnlineState() {
  const [state, setState] = useQueryStates(parsers, { history: "replace" });

  const filter = useMemo(() => {
    const out: LiveUserFilter = {};
    for (const key of FILTER_KEYS) {
      const value = state[key];
      if (value !== null) out[key] = value;
    }
    return out;
  }, [state]);

  const setView = useCallback((view: OnlineView) => void setState({ view }), [setState]);
  /** 换应用时筛选与页码不再适用 */
  const setApp = useCallback((app: number) => void setState({ ...NO_FILTER, app, q: null, page: null }), [setState]);
  const setSearch = useCallback((q: string) => void setState({ q, page: null }), [setState]);
  const setPage = useCallback((page: number) => void setState({ page }), [setState]);
  const setFilter = useCallback(
    (key: LiveFilterKey, value: string | null) => void setState({ [key]: value, page: null }),
    [setState]
  );
  const clearFilter = useCallback(() => void setState({ ...NO_FILTER, q: null, page: null }), [setState]);
  /** 从地图、排行、分布跳到用户列表，只带这一组条件 */
  const drill = useCallback(
    (next: LiveUserFilter, q?: string) => void setState({ ...NO_FILTER, ...next, q: q ?? null, page: null, view: "users" }),
    [setState]
  );

  return {
    view: state.view,
    app: Math.max(0, state.app),
    q: state.q,
    page: Math.max(1, state.page),
    filter,
    setView,
    setApp,
    setSearch,
    setPage,
    setFilter,
    clearFilter,
    drill
  };
}

export type OnlineState = ReturnType<typeof useOnlineState>;
