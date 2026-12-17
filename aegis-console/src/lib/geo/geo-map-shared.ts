// 地图面板（攻击飞线图、用户活动地图）与国旗组件共用的纯函数。

/** Twemoji 国旗 SVG 资源前缀（jdecked 维护版；国内 jsDelivr 可访问） */
const TWEMOJI_SVG_BASE = "https://cdn.jsdelivr.net/gh/jdecked/twemoji@15.1.0/assets/svg";

/** ISO 3166-1 alpha-2 → Twemoji 国旗 SVG 地址；无效代码返回 null */
export function flagTwemojiUrl(countryCode?: string | null): string | null {
  const code = (countryCode || "").trim().toUpperCase();
  if (!/^[A-Z]{2}$/.test(code)) return null;
  // 两个区域指示符的 codepoint（如 CN → 1f1e8-1f1f3）
  const cp = [...code].map((c) => (0x1f1e6 + c.charCodeAt(0) - 65).toString(16)).join("-");
  return `${TWEMOJI_SVG_BASE}/${cp}.svg`;
}

/** 未知国家的兜底图标：内联 lucide `globe` 线框 SVG（tooltip 是 HTML 串，用不了 React 组件） */
function globeSvg(sizeEm: number): string {
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor"` +
    ` stroke-width="2" stroke-linecap="round" stroke-linejoin="round"` +
    ` style="display:inline-block;width:${sizeEm}em;height:${sizeEm}em;vertical-align:-0.15em;margin-right:3px;opacity:.6">` +
    `<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/></svg>`
  );
}

/** 生成国旗的 <img> HTML 串，供 deck.gl / maplibre 的 HTML tooltip 使用。
 *  加载失败时（CDN 抖动）自动隐藏，不影响后续文本。 */
export function flagImgHtml(countryCode?: string | null, sizeEm = 1.05): string {
  const url = flagTwemojiUrl(countryCode);
  if (!url) return globeSvg(sizeEm);
  return `<img src="${url}" alt="${(countryCode || "").trim().toUpperCase()}" decoding="async" style="width:${sizeEm}em;height:${sizeEm}em;vertical-align:-0.15em;margin-right:3px" onerror="this.style.display='none'" />`;
}

export function fmtCount(value?: number | null) {
  if (value === null || typeof value === "undefined") return "—";
  return value.toLocaleString("zh-CN");
}

// ──────────────────────────────────────
// 几何工具
// ──────────────────────────────────────

const EARTH_RADIUS_KM = 6371;

export function haversineKm(lat1: number, lng1: number, lat2: number, lng2: number) {
  const toRad = (d: number) => (d * Math.PI) / 180;
  const dLat = toRad(lat2 - lat1);
  const dLng = toRad(lng2 - lng1);
  const a =
    Math.sin(dLat / 2) ** 2 + Math.cos(toRad(lat1)) * Math.cos(toRad(lat2)) * Math.sin(dLng / 2) ** 2;
  return 2 * EARTH_RADIUS_KM * Math.asin(Math.min(1, Math.sqrt(a)));
}

/** 计算一组坐标的包围盒，返回 [[west, south], [east, north]]；空集合返回 null */
export function coordsBounds(coords: Array<[number, number]>): [[number, number], [number, number]] | null {
  if (coords.length === 0) return null;
  let west = Infinity;
  let south = Infinity;
  let east = -Infinity;
  let north = -Infinity;
  for (const [lng, lat] of coords) {
    if (!Number.isFinite(lng) || !Number.isFinite(lat)) continue;
    west = Math.min(west, lng);
    east = Math.max(east, lng);
    south = Math.min(south, lat);
    north = Math.max(north, lat);
  }
  if (!Number.isFinite(west) || !Number.isFinite(south)) return null;
  return [
    [west, south],
    [east, north]
  ];
}
