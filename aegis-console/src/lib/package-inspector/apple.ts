/**
 * 苹果平台，与服务端 pkg/pkginspect/apple.go 规则一致。
 *
 *   IPA 图标       Payload/*.app/AppIcon*.png，CgBI 私有格式还原成普通 PNG
 *   zip 里的 .app  Contents/Info.plist、主程序的 Mach-O 架构、icns 图标
 *   pkg            xar 归档：目录（TOC）里的 Distribution 与 PackageInfo
 *   dmg            只核对 koly 尾部；内容在 HFS+ / APFS 映像里，版本取自文件名
 */

import { applyDesktopVersion, blobUrl, ICON_MAX_BYTES, looseInt, setArchs, warn, warnMissingVersionCode } from "./common";
import { parsePlist, type PlistValue } from "./formats";
import type { PackageIcon, PackageInfo } from "./inspect";
import { compress, decompress, readRange, viewOf } from "./stream";
import { childrenOf, childText, parseXmlBytes, type XmlNode } from "./xml";
import type { ZipReader } from "./zip";

type PlistDict = Record<string, PlistValue>;

/** 读 Info.plist；读不出来时写进提醒并返回 null。 */
export async function readInfoPlist(zip: ZipReader, path: string, info: PackageInfo): Promise<PlistDict | null> {
  try {
    const bytes = await zip.read(path, 8 * 1024 * 1024);
    const doc = bytes ? parsePlist(bytes) : null;
    if (doc && typeof doc === "object" && !Array.isArray(doc)) return doc;
  } catch {
    // 与格式错误同样处理
  }
  warn(info, "Info.plist 格式错误");
  return null;
}

export function plistString(doc: PlistDict, key: string) {
  const value = doc[key];
  return typeof value === "string" && value ? value : undefined;
}

/** iOS 与 macOS 共有的字段；构建号是整数时同时作为版本码。 */
export function applyBundlePlist(doc: PlistDict, info: PackageInfo) {
  info.packageName = plistString(doc, "CFBundleIdentifier");
  info.appName = plistString(doc, "CFBundleDisplayName") ?? plistString(doc, "CFBundleName");
  info.versionName = plistString(doc, "CFBundleShortVersionString");
  const build = plistString(doc, "CFBundleVersion");
  info.buildNumber = build;
  if (build && /^\d+$/.test(build)) info.versionCode = Number(build);
  else if (build) warn(info, `构建号「${build}」不是整数，请手动填写版本码`);
}

// ── IPA 图标 ──────────────────────────

const ICON_MAX_EDGE = 2048;
const PNG_SIGNATURE = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];

function isPng(bytes: Uint8Array) {
  return PNG_SIGNATURE.every((b, i) => bytes[i] === b);
}

/** 取最大的一张 AppIcon；还原失败就换下一张，都不行时没有图标，不提醒。 */
export async function readIpaIcon(zip: ZipReader): Promise<PackageIcon | undefined> {
  const icons = [...zip.entries.values()]
    .filter((e) => /^Payload\/[^/]+\.app\/AppIcon[^/]*\.png$/.test(e.name) && e.size <= ICON_MAX_BYTES)
    .sort((a, b) => b.size - a.size)
    .slice(0, 4);
  for (const icon of icons) {
    try {
      const bytes = await zip.read(icon.name, ICON_MAX_BYTES);
      if (bytes) return { src: blobUrl(await normalizePng(bytes), icon.name) };
    } catch {
      continue;
    }
  }
  return undefined;
}

/**
 * 普通 PNG 原样返回；CgBI（Xcode 的 pngcrush 产物）还原成普通 PNG。
 * CgBI 与普通 PNG 的区别：IDAT 是没有 zlib 头的裸 deflate，像素按 BGRA 排列且预乘了透明度。
 */
async function normalizePng(data: Uint8Array): Promise<Uint8Array> {
  if (!isPng(data)) throw new Error("不是 PNG");
  const view = viewOf(data);
  let header: Uint8Array | undefined;
  let cgbi = false;
  const idat: Uint8Array[] = [];
  for (let p = 8; p + 12 <= data.length; ) {
    const length = view.getUint32(p);
    if (p + 12 + length > data.length) throw new Error("PNG 损坏");
    const kind = String.fromCharCode(...data.subarray(p + 4, p + 8));
    const body = data.subarray(p + 8, p + 8 + length);
    if (kind === "CgBI") cgbi = true;
    else if (kind === "IHDR") header = body;
    else if (kind === "IDAT") idat.push(body);
    p += 12 + length;
  }
  if (!cgbi) return data;
  if (header?.length !== 13) throw new Error("PNG 损坏");
  const width = viewOf(header).getUint32(0);
  const height = viewOf(header).getUint32(4);
  const channels = header[9] === 6 ? 4 : header[9] === 2 ? 3 : 0;
  if (!width || !height || width > ICON_MAX_EDGE || height > ICON_MAX_EDGE || header[8] !== 8 || !channels || header[12] !== 0) throw new Error("不支持的 CgBI 格式");

  const stride = width * channels;
  const packed = new Uint8Array(idat.reduce((n, c) => n + c.length, 0));
  idat.reduce((offset, chunk) => (packed.set(chunk, offset), offset + chunk.length), 0);
  const raw = await decompress(packed, "deflate-raw", height * (stride + 1), true);
  if (raw.length !== height * (stride + 1)) throw new Error("PNG 损坏");
  let previous = new Uint8Array(stride);
  for (let y = 0; y < height; y++) {
    const start = y * (stride + 1);
    const line = raw.subarray(start + 1, start + 1 + stride);
    unfilter(raw[start], line, previous, channels);
    previous = line.slice(); // 下一行按还原前的 BGRA 数据过滤
    raw[start] = 0;
    for (let x = 0; x < stride; x += channels) {
      const alpha = channels === 4 ? line[x + 3] : 255;
      const blue = line[x];
      line[x] = unpremultiply(line[x + 2], alpha);
      line[x + 1] = unpremultiply(line[x + 1], alpha);
      line[x + 2] = unpremultiply(blue, alpha);
    }
  }
  const parts = [new Uint8Array(PNG_SIGNATURE), pngChunk("IHDR", header), pngChunk("IDAT", await compress(raw, "deflate")), pngChunk("IEND", new Uint8Array())];
  return new Uint8Array(await new Blob(parts as Uint8Array<ArrayBuffer>[]).arrayBuffer());
}

function unpremultiply(value: number, alpha: number) {
  if (alpha === 0 || alpha === 255) return value;
  return Math.min(255, Math.floor((value * 255 + (alpha >> 1)) / alpha));
}

/** 就地还原一行的 PNG 行过滤 */
function unfilter(filter: number, line: Uint8Array, previous: Uint8Array, bpp: number) {
  if (filter === 0) return;
  if (filter > 4) throw new Error("PNG 行过滤类型错误");
  for (let i = 0; i < line.length; i++) {
    const left = i >= bpp ? line[i - bpp] : 0;
    const corner = i >= bpp ? previous[i - bpp] : 0;
    const up = previous[i];
    line[i] += filter === 1 ? left : filter === 2 ? up : filter === 3 ? (left + up) >> 1 : paeth(left, up, corner);
  }
}

function paeth(a: number, b: number, c: number) {
  const pa = Math.abs(b - c);
  const pb = Math.abs(a - c);
  const pc = Math.abs(a + b - 2 * c);
  return pa <= pb && pa <= pc ? a : pb <= pc ? b : c;
}

function pngChunk(kind: string, body: Uint8Array) {
  const out = new Uint8Array(12 + body.length);
  const view = viewOf(out);
  view.setUint32(0, body.length);
  for (let i = 0; i < 4; i++) out[4 + i] = kind.charCodeAt(i);
  out.set(body, 8);
  let crc = 0xffffffff;
  for (const byte of out.subarray(4, 8 + body.length)) {
    crc ^= byte;
    for (let k = 0; k < 8; k++) crc = crc & 1 ? (crc >>> 1) ^ 0xedb88320 : crc >>> 1;
  }
  view.setUint32(8 + body.length, ~crc >>> 0);
  return out;
}

// ── zip 里的 macOS .app ──────────────────────────

/** 层级最浅的那个 .app：Electron 这类应用的 Frameworks 里还套着好几个辅助 .app。 */
export function findMacPlist(zip: ZipReader): string | undefined {
  const depth = (name: string) => name.split("/").length;
  let best: string | undefined;
  for (const name of zip.names()) {
    if (!name.endsWith(".app/Contents/Info.plist") || name.startsWith("__MACOSX/")) continue;
    if (!best || depth(name) < depth(best)) best = name;
  }
  return best;
}

export async function inspectMacApp(zip: ZipReader, plistPath: string, info: PackageInfo) {
  const doc = await readInfoPlist(zip, plistPath, info);
  if (!doc) return;
  const fallbackVersion = info.versionName;
  applyBundlePlist(doc, info);
  info.versionName ??= fallbackVersion;
  if (!info.versionName) warn(info, "桌面安装包无法读取内部版本信息，请确认版本号");
  if (!info.buildNumber) warnMissingVersionCode(info);
  const minOs = plistString(doc, "LSMinimumSystemVersion");
  if (minOs) info.minOsLabel = `macOS ${minOs}`;
  const contents = plistPath.slice(0, -"Info.plist".length);
  const head = await zip.readHead(`${contents}MacOS/${plistString(doc, "CFBundleExecutable")}`, 4096).catch(() => null);
  const archs = head ? machOArchs(head) : [];
  if (archs.length) setArchs(info, archs);
  const iconName = plistString(doc, "CFBundleIconFile");
  if (iconName) {
    const path = `${contents}Resources/${iconName.endsWith(".icns") ? iconName : `${iconName}.icns`}`;
    const icns = await zip.read(path, 8 * 1024 * 1024).catch(() => null);
    const png = icns ? icnsPng(icns) : undefined;
    if (png) info.icon = { src: blobUrl(png, "icon.png") };
  }
}

const CPU_TYPES: Record<number, string> = { 0x01000007: "x64", 0x0100000c: "arm64", 7: "x86" };

/** 单架构或 universal（fat）可执行文件头里的架构 */
function machOArchs(head: Uint8Array): string[] {
  if (head.length < 8) return [];
  const view = viewOf(head);
  const magic = view.getUint32(0);
  if (magic === 0xcffaedfe || magic === 0xcefaedfe) return [CPU_TYPES[view.getUint32(4, true)] ?? ""];
  if (magic !== 0xcafebabe && magic !== 0xcafebabf) return [];
  const width = magic === 0xcafebabf ? 32 : 20;
  const out: string[] = [];
  for (let i = 0; i < Math.min(view.getUint32(4), 16) && 12 + i * width <= head.length; i++) out.push(CPU_TYPES[view.getUint32(8 + i * width)] ?? "");
  return out;
}

/** icns 里适合做图标预览的一张 PNG（老式位图与 JPEG 2000 条目跳过） */
function icnsPng(data: Uint8Array): Uint8Array | undefined {
  const kindAt = (p: number) => String.fromCharCode(...data.subarray(p, p + 4));
  if (data.length < 8 || kindAt(0) !== "icns") return undefined;
  const view = viewOf(data);
  const found = new Map<string, Uint8Array>();
  for (let p = 8; p + 8 <= data.length; ) {
    const length = view.getUint32(p + 4);
    if (length < 8 || p + length > data.length) break;
    const body = data.subarray(p + 8, p + length);
    if (isPng(body)) found.set(kindAt(p), body);
    p += length;
  }
  const kind = ["ic08", "ic13", "ic07", "ic09", "ic14", "ic10", "ic12", "ic11"].find((k) => found.has(k));
  return kind ? found.get(kind) : undefined;
}

// ── pkg（xar） ──────────────────────────

const TOC_MAX = 32 * 1024 * 1024;
const DOCUMENT_MAX = 4 * 1024 * 1024;
const MAX_PACKAGES = 32;

export async function inspectPkg(file: Blob, info: PackageInfo) {
  const head = file.size >= 28 ? viewOf(await readRange(file, 0, 28, 28)) : null;
  if (head?.getUint32(0) !== 0x78617221) throw new Error("不是有效的 pkg 安装包");
  const headerSize = head.getUint16(4);
  const tocSize = Number(head.getBigUint64(8));
  const packed = await readRange(file, headerSize, tocSize, TOC_MAX);
  const toc = parseXmlBytes(
    await decompress(packed, "deflate", TOC_MAX).catch(() => {
      throw new Error("xar 目录损坏");
    })
  );
  const files = childrenOf(toc, "toc", "file");
  const heap = headerSize + tocSize;
  const read = async (node: XmlNode) => {
    try {
      return parseXmlBytes(await readXarFile(file, heap, node));
    } catch {
      return null;
    }
  };

  let dist: XmlNode | null = null;
  const packages: XmlNode[] = [];
  for (const node of files) {
    if (childText(node, "name") === "Distribution") dist = await read(node);
    // 组件包在顶层，产品包把每个组件放在 X.pkg/ 目录里
    for (const item of [node, ...childrenOf(node, "file")]) {
      if (childText(item, "name") !== "PackageInfo" || packages.length >= MAX_PACKAGES) continue;
      const pkg = await read(item);
      if (pkg?.attrs.identifier) packages.push(pkg);
    }
  }
  // 主组件：占用空间最大的那个
  const kbytes = (node?: XmlNode) => Number(childrenOf(node, "payload")[0]?.attrs.installKBytes) || 0;
  const main = packages.reduce<XmlNode | undefined>((best, p) => (!best || kbytes(p) > kbytes(best) ? p : best), undefined);
  const refs = childrenOf(dist, "pkg-ref").map((r) => r.attrs);
  const ref = refs.find((r) => r.version) ?? refs[0]; // 同一个 id 会出现多次，只有一处带版本
  const product = childrenOf(dist, "product")[0]?.attrs;
  info.packageName = product?.id || main?.attrs.identifier || ref?.id;
  if (!info.packageName) throw new Error("没有找到 Distribution 或 PackageInfo");
  const title = childText(dist, "title");
  if (title && !title.includes("_")) info.appName = title; // 带下划线的是本地化键，如 SU_TITLE
  const installed = kbytes(main);
  if (Number.isSafeInteger(installed) && installed > 0 && installed < 2 ** 40) info.installedSize = installed * 1024;
  setArchs(info, (childrenOf(dist, "options")[0]?.attrs.hostArchitectures ?? "").split(","));
  const minOs = childrenOf(dist, "volume-check", "allowed-os-versions", "os-version")[0]?.attrs.min;
  if (minOs) info.minOsLabel = `macOS ${minOs}`;
  const app = childrenOf(main, "bundle").find((b) => b.attrs.path?.endsWith(".app"));
  info.buildNumber = app?.attrs.CFBundleVersion || undefined;
  info.versionCode = looseInt(info.buildNumber);
  applyDesktopVersion(info, product?.version || (main ?? { attrs: ref })?.attrs?.version || "");
}

async function readXarFile(file: Blob, heap: number, node: XmlNode): Promise<Uint8Array> {
  const data = childrenOf(node, "data")[0];
  const offset = Number(childText(data, "offset"));
  const length = Number(childText(data, "length"));
  const bytes = await readRange(file, heap + offset, length, DOCUMENT_MAX);
  const style = childrenOf(data, "encoding")[0]?.attrs.style ?? "";
  if (style === "application/x-gzip") return decompress(bytes, "deflate", DOCUMENT_MAX); // 名为 gzip，实际是 zlib 流
  if (style === "" || style === "application/octet-stream") return bytes;
  throw new Error("不支持的压缩格式");
}

// ── dmg ──────────────────────────

export async function inspectDmg(file: Blob, info: PackageInfo) {
  const tail = file.size >= 512 ? viewOf(await readRange(file, file.size - 512, 512, 512)) : null;
  if (tail?.getUint32(0) !== 0x6b6f6c79) throw new Error("没有找到 DMG 的 koly 尾部");
  warn(info, "DMG 的应用信息在磁盘映像里，版本号与架构取自文件名，请确认");
  warnMissingVersionCode(info);
}
