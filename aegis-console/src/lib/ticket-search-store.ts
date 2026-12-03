import { create } from "zustand";
import { persist } from "zustand/middleware";
import type { TicketKind } from "@/lib/api/tickets";

/**
 * 服务台搜索框的最近搜索与收藏的搜索，按工单 / 反馈分开、只存在本机。
 *
 * 一条最近搜索是一次「真正用上了」的搜索：按了回车，或者从结果里点开了一条。只是敲过的字不算，
 * 否则半截的输入会把列表挤满。收藏的搜索不会被挤掉，用来存每天都要看的那几句（「受理人:我 is:awaiting」）。
 */

export type DeskSearchEntry = { query: string; at: number };
export type DeskSavedSearch = { query: string; name: string; at: number };

const MAX_RECENT = 8;
const MAX_SAVED = 20;

type DeskSearchState = {
  recent: Partial<Record<TicketKind, DeskSearchEntry[]>>;
  saved: Partial<Record<TicketKind, DeskSavedSearch[]>>;
  record: (kind: TicketKind, query: string) => void;
  removeRecent: (kind: TicketKind, query: string) => void;
  clearRecent: (kind: TicketKind) => void;
  save: (kind: TicketKind, query: string, name?: string) => void;
  unsave: (kind: TicketKind, query: string) => void;
};

export const useDeskSearchStore = create<DeskSearchState>()(
  persist(
    (set) => ({
      recent: {},
      saved: {},
      record: (kind, raw) =>
        set((state) => {
          const query = raw.trim();
          if (!query) return state;
          const rest = (state.recent[kind] ?? []).filter((item) => item.query !== query);
          return { recent: { ...state.recent, [kind]: [{ query, at: Date.now() }, ...rest].slice(0, MAX_RECENT) } };
        }),
      removeRecent: (kind, query) =>
        set((state) => ({ recent: { ...state.recent, [kind]: (state.recent[kind] ?? []).filter((item) => item.query !== query) } })),
      clearRecent: (kind) => set((state) => ({ recent: { ...state.recent, [kind]: [] } })),
      save: (kind, raw, name) =>
        set((state) => {
          const query = raw.trim();
          if (!query) return state;
          const rest = (state.saved[kind] ?? []).filter((item) => item.query !== query);
          const entry = { query, name: name?.trim() || query, at: Date.now() };
          return { saved: { ...state.saved, [kind]: [entry, ...rest].slice(0, MAX_SAVED) } };
        }),
      unsave: (kind, query) =>
        set((state) => ({ saved: { ...state.saved, [kind]: (state.saved[kind] ?? []).filter((item) => item.query !== query) } }))
    }),
    { name: "aegis-console-desk-search", version: 1 }
  )
);
