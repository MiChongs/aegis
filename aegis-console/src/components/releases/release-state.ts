import { parseAsInteger, parseAsString, parseAsStringLiteral, useQueryStates } from "nuqs";

/** 发布中心的页面状态全在地址栏：刷新不丢，链接发给同事看到的是同一处。 */
export const RELEASE_TABS = [
  { value: "versions", label: "版本" },
  { value: "channels", label: "渠道" },
  { value: "audiences", label: "人群" },
  { value: "clients", label: "客户端分布" },
  { value: "simulate", label: "模拟检测" },
  { value: "history", label: "操作历史" },
  { value: "tools", label: "工具目录" }
] as const;

export const RELEASE_VIEWS = [
  { value: "analytics", label: "数据" },
  { value: "audience", label: "定向" },
  { value: "packages", label: "安装包" },
  { value: "notes", label: "更新说明" },
  { value: "history", label: "操作历史" }
] as const;

export const RELEASE_SORTS = [
  { value: "updated", label: "最近更新" },
  { value: "published", label: "最近发布" },
  { value: "downloads", label: "下载最多" }
] as const;

type Values<T extends ReadonlyArray<{ value: string }>> = T[number]["value"];
const values = <T extends ReadonlyArray<{ value: string }>>(items: T) => items.map((item) => item.value) as Values<T>[];

const parsers = {
  app: parseAsString,
  tab: parseAsStringLiteral(values(RELEASE_TABS)).withDefault("versions"),
  /** 打开的版本 */
  id: parseAsInteger,
  view: parseAsStringLiteral(values(RELEASE_VIEWS)).withDefault("analytics"),
  /** new 或正在编辑的版本 ID */
  edit: parseAsString,
  q: parseAsString.withDefault(""),
  status: parseAsString.withDefault("all"),
  platform: parseAsString.withDefault("all"),
  channel: parseAsString.withDefault("all"),
  sort: parseAsStringLiteral(values(RELEASE_SORTS)).withDefault("updated"),
  page: parseAsInteger.withDefault(1)
};

export function useReleaseState() {
  return useQueryStates(parsers, { history: "replace", clearOnDefault: true });
}

export type ReleaseState = ReturnType<typeof useReleaseState>[0];
export type SetReleaseState = ReturnType<typeof useReleaseState>[1];
