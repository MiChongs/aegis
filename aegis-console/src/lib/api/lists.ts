/**
 * 补齐响应里缺失或为 null 的列表字段。
 *
 * 控制台与后端分开发布，后端也会把空切片编码成 null；
 * 在 API 层补成空数组，页面里就不必处处判空。
 */
export function withLists<T extends object>(data: T, keys: readonly (keyof T)[]): T {
  const next = { ...data };
  for (const key of keys) {
    if (!Array.isArray(next[key])) next[key] = [] as T[keyof T];
  }
  return next;
}

export function asList<T>(data: T[] | null | undefined): T[] {
  return Array.isArray(data) ? data : [];
}
