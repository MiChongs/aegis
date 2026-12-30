/** 各格式共用的小件：架构归一、版本写入、提醒去重、图标地址。规则与服务端 pkg/pkginspect 一致。 */

import type { PackageInfo } from "./inspect";
import { splitWindowsVersion } from "./windows";
import type { ZipReader } from "./zip";

const KNOWN_ABIS = ["arm64-v8a", "armeabi-v7a", "armeabi", "x86_64", "x86", "riscv64", "mips", "mips64"];

export const ICON_MAX_BYTES = 4 * 1024 * 1024;

export function warn(info: PackageInfo, message: string) {
  if (!info.warnings.includes(message)) info.warnings.push(message);
}

export function messageOf(error: unknown) {
  return error instanceof Error ? error.message : "结构异常";
}

export function abiForAndroid(nativeAbis: string[]) {
  // 只带一种架构才是分架构包；没有原生库或多架构合包都算通用包
  return nativeAbis.length === 1 && nativeAbis[0] !== "armeabi" ? nativeAbis[0] : "universal";
}

export function sortAbis(abis: Set<string>) {
  return KNOWN_ABIS.filter((abi) => abis.has(abi)).concat([...abis].filter((abi) => !KNOWN_ABIS.includes(abi)).sort());
}

export function collectAbis(zip: ZipReader, prefix: string) {
  const abis = new Set<string>();
  for (const name of zip.names()) {
    if (!name.startsWith(prefix)) continue;
    const abi = name.slice(prefix.length).split("/")[0];
    if (abi && name.endsWith(".so")) abis.add(abi);
  }
  return sortAbis(abis);
}

export function blobUrl(bytes: Uint8Array, path: string) {
  const lower = path.toLowerCase();
  const type = lower.endsWith(".webp") ? "image/webp" : lower.endsWith(".jpg") || lower.endsWith(".jpeg") ? "image/jpeg" : "image/png";
  return URL.createObjectURL(new Blob([bytes as Uint8Array<ArrayBuffer>], { type }));
}

export const BITMAP_RE = /\.(png|webp|jpe?g)$/i;

const ARCH_NAMES: Record<string, string[]> = {
  "": ["", "all", "any", "noarch", "neutral", "universal"],
  x64: ["x64", "amd64", "x86_64", "x86-64"],
  x86: ["x86", "i386", "i486", "i586", "i686", "intel"],
  arm64: ["arm64", "aarch64", "arm64e"],
  arm: ["arm", "armhf", "armel", "armv6hl", "armv7", "armv7l", "armv7hl"]
};

/** 各平台的架构写法收敛成 x64 / x86 / arm64 / arm；通用包返回空串，其余写法原样小写返回。 */
function normalizeArch(raw: string) {
  const arch = raw.trim().toLowerCase();
  for (const [name, aliases] of Object.entries(ARCH_NAMES)) if (aliases.includes(arch)) return name;
  return /^[a-z0-9][a-z0-9_.-]{0,31}$/.test(arch) ? arch : "";
}

/** 写入架构列表与建议的 abi：只有一种时用它，没有或多种时是 universal。 */
export function setArchs(info: PackageInfo, raw: string[]) {
  info.nativeAbis = [...new Set(raw.map(normalizeArch).filter(Boolean))];
  info.abi = info.nativeAbis.length === 1 ? info.nativeAbis[0] : "universal";
}

export function warnMissingVersionCode(info: PackageInfo) {
  if (!info.versionCode) warn(info, "安装包没有写入版本码，请手动填写");
}

/**
 * 写入包内的版本号；「1.4.2+42」这样的构建号后缀与 exe 同一规则作为版本码，已有版本码时不覆盖。
 * 包内没有版本号时保留从文件名猜到的那个。
 */
export function applyDesktopVersion(info: PackageInfo, text: string) {
  const { name, code } = splitWindowsVersion(text);
  info.versionName = name || info.versionName;
  info.versionCode ??= code;
  warnMissingVersionCode(info);
}

/** 正整数或它的字符串写法，其余返回 undefined：第三方打包工具写出来的类型并不统一。 */
export function looseInt(value: unknown): number | undefined {
  const n = typeof value === "number" ? value : typeof value === "string" && /^\d+$/.test(value.trim()) ? Number(value) : NaN;
  return Number.isSafeInteger(n) && n > 0 ? n : undefined;
}

export function looseText(value: unknown): string | undefined {
  return typeof value === "string" && value ? value : undefined;
}

export type JsonObject = Record<string, unknown>;

export function asObject(value: unknown): JsonObject {
  return value && typeof value === "object" && !Array.isArray(value) ? (value as JsonObject) : {};
}

export function asArray(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

/** 读 ZIP 里的 JSON 对象；没有或格式错误时返回 null。 */
export async function readJson(zip: ZipReader, name: string): Promise<JsonObject | null> {
  try {
    const bytes = await zip.read(name, 8 * 1024 * 1024);
    return bytes ? asObject(JSON.parse(new TextDecoder().decode(bytes))) : null;
  } catch {
    return null;
  }
}

/** 「名称 <邮箱>」→ 名称 */
export function maintainerName(raw: string) {
  const text = raw.trim();
  return text.replace(/<[^<>]*>$/, "").trim() || text || undefined;
}
