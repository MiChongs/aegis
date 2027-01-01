export type NumberApplicationApp = { appid: number; appKey?: string; appName: string; owned: boolean };

// 号码审核目录提供可选应用。兼容旧服务端时用有权读取的应用目录补充，并逐项复核号码权限。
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

/** 明确指定的应用不在审核范围内时，不展示其他应用的待审记录。 */
export function selectedNumberApp(apps: readonly NumberApplicationApp[], requested?: number) {
  return requested ? apps.find((app) => app.appid === requested) : apps[0];
}
