"use client";

import { parseAsBoolean, parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";
import type { TicketKind, TicketListParams } from "@/lib/api/tickets";
import { browserTimeZone } from "@/lib/datetime";
import { deskAppChange } from "@/lib/feedback-routing";
import { useCallback } from "react";

// 服务台的页面状态全部放在地址栏里（nuqs）。
//
// 选中哪一条、看哪个应用、哪个视图、搜了什么、筛了什么、详情区是概览还是队列，都是「这一屏在看什么」的一部分：
// 放进 URL 之后刷新不丢、能发给同事、浏览器前进后退可用，站内信与飞书卡片的
// `?id=123` 深链也和页面内点击走同一条路径，不需要 useEffect 把 query 同步进本地 state。
// `app` 与统计分析页签共用：在工作台选了某个应用，切到统计看到的也是它。

// 状态共七个：进行中 open / processing / pending，已解决 resolved，终态 rejected / closed / cancelled。
// 「已关闭」视图把已撤销也算进去（统计接口的 closed 同口径），「不采纳」单列。
export const DESK_VIEWS = ["active", "open", "processing", "pending", "overdue", "resolved", "rejected", "closed", "all"] as const;
export type DeskView = (typeof DESK_VIEWS)[number];

// auto：默认排序——搜索里有关键词时按相关度（标题、单号、提单人命中的在前），否则按最近更新
// queue：排队顺序（在排的单按处理顺序在前，其余按更新时间；方向由后端固定）
export const DESK_SORTS = ["auto", "updated", "created", "priority", "due", "queue"] as const;
export type DeskSort = (typeof DESK_SORTS)[number];

export const DESK_SORT_LABEL: Record<DeskSort, string> = {
  auto: "默认",
  updated: "最近更新",
  created: "最新提交",
  priority: "优先级",
  due: "最先到期",
  queue: "排队顺序"
};

export const ACTIVE_STATUSES = "open,processing,pending";

const PRIORITIES = ["urgent", "high", "normal", "low"] as const;
const ASSIGNEES = ["me", "none"] as const;

const parsers = {
  kind: parseAsStringLiteral(["feedback", "ticket"] as const).withDefault("feedback"),
  /** 打开的那一条 */
  id: parseAsInteger,
  view: parseAsStringLiteral(DESK_VIEWS).withDefault("active"),
  q: parseAsString.withDefault(""),
  sort: parseAsStringLiteral(DESK_SORTS).withDefault("auto"),
  /** 应用；不选 = 全部应用（我创建的排前面） */
  app: parseAsInteger,
  /** 只看我创建的应用 */
  own: parseAsBoolean.withDefault(false),
  category: parseAsInteger,
  priority: parseAsStringLiteral(PRIORITIES),
  /** me 我受理的 / none 未指派 */
  assignee: parseAsStringLiteral(ASSIGNEES),
  /** 详情区没打开任何一条时显示当前应用的排队队列（而不是概览） */
  queue: parseAsBoolean.withDefault(false)
};

export function useDeskState() {
  // replace：切视图、打字搜索不该各占一条历史记录；默认值不写进地址栏
  return useQueryStates(parsers, { history: "replace", clearOnDefault: true });
}

const appScopeParams = {
  app: parsers.app,
  own: parsers.own,
  category: parsers.category,
  id: parsers.id,
  pid: parseAsInteger,
  ppage: parseAsInteger,
  npage: parseAsInteger
};

/** 各页签共用一次地址更新，清除旧应用的详情、分类和页码。 */
export function useAppScope() {
  const [{ app }, update] = useQueryStates(appScopeParams, { history: "replace", clearOnDefault: true });
  const selectApp = useCallback(
    (next: number | null | undefined, own = false) => void update(deskAppChange(next ?? null, own)),
    [update]
  );
  const appId = app !== null && Number.isSafeInteger(app) && app >= 0 ? app : undefined;
  return [appId, selectApp] as const;
}

export type DeskState = ReturnType<typeof useDeskState>[0];
export type SetDeskState = ReturnType<typeof useDeskState>[1];

/** 除搜索、视图与应用外，生效中的筛选条件数 */
export function countDeskFilters(state: DeskState) {
  return [state.category, state.priority, state.assignee].filter((value) => value !== null).length;
}

/**
 * 页面状态 → 列表接口参数。keyword 由调用方传防抖后的值，hasText 表示其中有普通关键词（不只是条件）。
 *
 * keyword 是一整句搜索（关键词 + 限定条件），由后端解析（docs/ticket-search.md）。
 * 搜索里自己写了状态、或只是按编号 / 单号找单时，后端让视图的状态限制让位（回传 search.statusFromQuery），这里照常传视图参数。
 */
export function deskListParams(
  kind: TicketKind,
  state: DeskState,
  keyword: string,
  hasText: boolean,
  /** exclude：不含新功能提议（意见反馈的反馈台，见 DeskConfig.proposals） */
  proposals?: "exclude"
): Omit<TicketListParams, "page"> {
  const sortBy = state.sort === "auto" ? (keyword && hasText ? "relevance" : undefined) : state.sort === "updated" ? undefined : state.sort;
  const params: Omit<TicketListParams, "page"> = {
    kind,
    proposals,
    keyword: keyword || undefined,
    // 「今天」「2026-11-01」按浏览器时区解读；搜索时第一页带回按状态分的命中数，页签计数改用它
    tz: keyword ? browserTimeZone() : undefined,
    facets: keyword ? true : undefined,
    appid: state.app ?? undefined,
    // 没选具体应用时：要么只看我创建的，要么我创建的排在前面
    owned: state.app === null && state.own ? true : undefined,
    ownedFirst: state.app === null && !state.own ? true : undefined,
    categoryId: state.category ?? undefined,
    priority: state.priority ?? undefined,
    mine: state.assignee === "me" || undefined,
    unassigned: state.assignee === "none" || undefined,
    sortBy,
    sortDir: state.sort === "due" ? "asc" : undefined,
    limit: 30
  };
  // 「待处理」要显式列出状态：后端不传状态时只排除终态（不采纳 / 已关闭 / 已撤销），已解决的仍会混进来，
  // 列表条数就和页签上的计数对不上
  if (state.view === "all") params.includeClosed = true;
  else if (state.view === "active") params.status = ACTIVE_STATUSES;
  else if (state.view === "overdue") {
    params.status = ACTIVE_STATUSES;
    params.overdueOnly = true;
  } else if (state.view === "closed") params.status = "closed,cancelled";
  else params.status = state.view;
  return params;
}
