import { create } from "zustand";
import { persist } from "zustand/middleware";

/**
 * 应用用户搜索框的最近搜索，按应用隔离、只存在本机。
 *
 * 一条记录是一次「真正用上了」的搜索：按回车筛了列表，或者从联想里点开了某个人。
 * 只是敲过的字不算，否则半截的输入会把列表挤满。
 */

export type UserSearchHistoryEntry = {
  query: string;
  /** 当时的检索方式：keyword 或某个精确字段名 */
  scope: string;
  at: number;
};

/** 单应用上限：再多就翻不到想找的那条了 */
const MAX_ENTRIES_PER_APP = 8;

type HistoryState = {
  byApp: Record<string, UserSearchHistoryEntry[]>;
  record: (appKey: string, entry: Omit<UserSearchHistoryEntry, "at">) => void;
  remove: (appKey: string, query: string, scope: string) => void;
  clear: (appKey: string) => void;
};

export const useUserSearchHistoryStore = create<HistoryState>()(
  persist(
    (set) => ({
      byApp: {},
      record: (appKey, entry) =>
        set((state) => {
          const query = entry.query.trim();
          if (!query) return state;
          const rest = (state.byApp[appKey] ?? []).filter((item) => !(item.query === query && item.scope === entry.scope));
          return {
            byApp: {
              ...state.byApp,
              [appKey]: [{ query, scope: entry.scope, at: Date.now() }, ...rest].slice(0, MAX_ENTRIES_PER_APP)
            }
          };
        }),
      remove: (appKey, query, scope) =>
        set((state) => ({
          byApp: {
            ...state.byApp,
            [appKey]: (state.byApp[appKey] ?? []).filter((item) => !(item.query === query && item.scope === scope))
          }
        })),
      clear: (appKey) =>
        set((state) => {
          const next = { ...state.byApp };
          delete next[appKey];
          return { byApp: next };
        })
    }),
    { name: "aegis-console-app-user-search-history", version: 1 }
  )
);
