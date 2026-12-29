export type NumberApplicationApp = { appid: number; appKey?: string; appName: string; owned: boolean };

// 工单汇总只包含有可见工单或自己创建的应用。短号申请独立于工单。
export function numberApplicationApps(
  summaries: readonly NumberApplicationApp[],
  apps: readonly { id: number; appKey: string; name: string }[],
  canRead: (id: number) => boolean
) {
  const choices = new Map<number, NumberApplicationApp>();
  for (const item of summaries) {
    if (item.appid > 0 && canRead(item.appid)) choices.set(item.appid, item);
  }
  for (const app of apps) {
    if (app.id <= 0 || !canRead(app.id)) continue;
    const summary = choices.get(app.id);
    choices.set(app.id, { appid: app.id, appName: app.name, appKey: app.appKey, owned: summary?.owned ?? false });
  }
  return [...choices.values()];
}
