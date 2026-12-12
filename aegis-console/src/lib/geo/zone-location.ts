/**
 * IANA 时区 → 代表城市坐标（纯函数，数据由调用方传入，便于直接用 node --test 测）。
 *
 * 坐标来自 moment-timezone 的 `data/meta/latest.json`：它由 IANA 时区库的 zone1970.tab 生成，
 * 每个规范时区都带代表城市的经纬度（如 Asia/Tokyo → 35.65, 139.74）。
 * 浏览器可能返回已废弃的别名（Chrome 曾长期返回 Asia/Calcutta），别名先解析成规范名再查。
 * 两处都查不到（Etc/UTC、Etc/GMT+8 这类没有城市的时区）时，按 UTC 偏移推出经度、纬度取赤道，
 * 并标记为不精确。
 */

export type ZoneCoordinates = { lat: number; long: number };

export type ZoneLocation = {
  /** 浏览器报告的时区名 */
  zone: string;
  lat: number;
  lng: number;
  /** 是否命中了时区库里的代表城市；按偏移推算的为 false */
  exact: boolean;
};

/**
 * @param zone 浏览器时区名，`Intl.DateTimeFormat().resolvedOptions().timeZone`
 * @param offsetMinutes `Date#getTimezoneOffset()`：本地比 UTC 慢多少分钟（东九区为 -540）
 * @param zones 时区 → 坐标表
 * @param resolveAlias 别名 → 规范名，不是别名时返回 null
 */
export function locateZone(
  zone: string,
  offsetMinutes: number,
  zones: Readonly<Record<string, ZoneCoordinates | undefined>>,
  resolveAlias: (zone: string) => string | null | undefined
): ZoneLocation {
  const direct = zone ? zones[zone] : undefined;
  if (direct) return { zone, lat: direct.lat, lng: direct.long, exact: true };

  const canonical = zone ? resolveAlias(zone) : null;
  const aliased = canonical ? zones[canonical] : undefined;
  if (aliased) return { zone, lat: aliased.lat, lng: aliased.long, exact: true };

  // 每 4 分钟时差对应 1° 经度；东边的时区 offset 为负。写成 0 - x，偏移为 0 时不得到 -0
  const lng = Math.max(-180, Math.min(180, 0 - offsetMinutes / 4));
  return { zone, lat: 0, lng, exact: false };
}
