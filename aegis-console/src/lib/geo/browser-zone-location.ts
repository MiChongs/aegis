import { locateZone, type ZoneCoordinates, type ZoneLocation } from "./zone-location";

/**
 * 当前浏览器时区所在的位置（登录进站时地球转向并降落的目标）。
 *
 * 坐标表（约 100KB）与别名表都按需动态加载，不进登录页首屏包；登录页挂载后空闲时会先调用一次预热。
 * 加载失败时退回按 UTC 偏移推算的经度，地球照样转到本地时区的经线上。
 */
let cached: Promise<ZoneLocation> | null = null;

export function browserZoneLocation(): Promise<ZoneLocation> {
  cached ??= load();
  return cached;
}

async function load(): Promise<ZoneLocation> {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone ?? "";
  const offset = new Date().getTimezoneOffset();
  try {
    const [meta, timezones] = await Promise.all([
      import("moment-timezone/data/meta/latest.json"),
      import("countries-and-timezones")
    ]);
    const zones = (meta.default as unknown as { zones: Record<string, ZoneCoordinates> }).zones;
    return locateZone(zone, offset, zones, (name) => timezones.getTimezone(name)?.aliasOf ?? null);
  } catch {
    return locateZone(zone, offset, {}, () => null);
  }
}
