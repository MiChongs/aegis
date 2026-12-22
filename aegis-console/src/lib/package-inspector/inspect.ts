/**
 * 在浏览器里解析安装包，提取发布表单需要的全部信息。文件不离开本机。
 *
 *   APK   清单（包名、版本、SDK、权限）、资源表（应用名、图标）、lib/ 下的 ABI、v2/v3 签名证书
 *   AAB   protobuf 清单、base/lib/ 下的 ABI（应用名需要编译后的资源表，取不到时用包名）
 *   APKS / XAPK / APKM  主包按 APK 解析，架构合并各分包（bundles.ts）
 *   IPA   Info.plist（Bundle ID、版本、最低系统、应用名）、图标
 *   HAP   module.json（包名、版本、API 版本）、libs/ 下的 ABI；HarmonyOS 的 .app 读 pack.info 与内含的 hap（bundles.ts）
 *   EXE   架构、版本资源（产品名、版本、版本码）、图标、Authenticode 签名证书（windows.ts）
 *   MSI   Property 表与摘要信息（msi.ts）；MSIX / APPX 与合包读清单（msix.ts）
 *   macOS pkg 的 Distribution / PackageInfo、zip 里的 .app；dmg 只核对格式（apple.ts）
 *   Linux deb 的 control、rpm 的头部、AppImage 的 ELF 架构（linux.ts）
 *   wgt   uni-app 热更新包的 manifest.json（bundles.ts）
 *   其他  从文件名里找版本号
 */

import { ResourceTable, attrInt, attrString, findChildren, parseBinaryXml, type XmlElement } from "./android";
import { applyBundlePlist, findMacPlist, inspectDmg, inspectMacApp, inspectPkg, plistString, readInfoPlist, readIpaIcon } from "./apple";
import { inspectApkBundle, inspectHarmonyApp, inspectWgt } from "./bundles";
import { abiForAndroid, BITMAP_RE, blobUrl, collectAbis, messageOf, warn } from "./common";
import { parseProtoXml, readApkSigner, type PbElement, type SignerInfo } from "./formats";
import { inspectAppImage, inspectDeb, inspectRpm } from "./linux";
import { inspectMsi } from "./msi";
import { inspectMsix } from "./msix";
import { vectorToSvg } from "./vector";
import { inspectWindowsExe } from "./windows";
import { ZipReader } from "./zip";

export type PackageKind = "apk" | "aab" | "apks" | "ipa" | "hap" | "wgt" | "desktop" | "unknown";

export type PackageIcon = {
  /** 图标或自适应图标前景的 object URL */
  src?: string;
  /** 自适应图标的背景色（CSS） */
  background?: string;
  /** 自适应图标：前景需要放大到 108/72 才与系统显示一致 */
  adaptive?: boolean;
};

export type PackageInfo = {
  kind: PackageKind;
  platform: string;
  fileName: string;
  fileSize: number;
  appName?: string;
  packageName?: string;
  versionName?: string;
  versionCode?: number;
  /** 包里写的原始构建号：苹果的 CFBundleVersion、rpm 的 RELEASE */
  buildNumber?: string;
  /** 发布者：MSI 的 Manufacturer、MSIX 的发布者、deb 的 Maintainer、rpm 的 Vendor */
  publisher?: string;
  /** MSI 的产品代码（GUID） */
  productCode?: string;
  /** 安装后占用的字节数（deb、rpm、pkg） */
  installedSize?: number;
  minSdk?: number;
  targetSdk?: number;
  compileSdk?: number;
  /** 给人看的最低系统要求，如 Android 7.0 */
  minOsLabel?: string;
  /** 包里带的原生库架构；空数组表示没有原生库（任何架构都能装） */
  nativeAbis: string[];
  /** 建议的安装包类型（填进 abi 字段） */
  abi: string;
  icon?: PackageIcon;
  permissions: string[];
  features: string[];
  signer?: SignerInfo | null;
  /** 解析过程中值得提醒的事项 */
  warnings: string[];
};

const ANDROID_VERSIONS: Record<number, string> = {
  21: "5.0", 22: "5.1", 23: "6.0", 24: "7.0", 25: "7.1", 26: "8.0", 27: "8.1", 28: "9", 29: "10",
  30: "11", 31: "12", 32: "12L", 33: "13", 34: "14", 35: "15", 36: "16", 37: "17"
};

export function androidVersionLabel(api?: number) {
  if (!api) return undefined;
  const name = ANDROID_VERSIONS[api];
  return name ? `Android ${name}（API ${api}）` : `API ${api}`;
}

function extOf(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith(".appimage")) return ".appimage";
  const dot = lower.lastIndexOf(".");
  return dot >= 0 ? lower.slice(dot) : "";
}

/** 从文件名里猜版本号与架构：Voyage-1.4.2-x64-setup.exe → 1.4.2、x64 */
function fromFileName(name: string) {
  const version = name.match(/(?:^|[^\d])(\d+\.\d+(?:\.\d+){0,2})(?:[^\d]|$)/)?.[1];
  const lower = name.toLowerCase();
  const arch =
    ["arm64-v8a", "armeabi-v7a", "x86_64", "universal"].find((a) => lower.includes(a)) ??
    (/(?:^|[-_.])(arm64|aarch64)(?:[-_.]|$)/.test(lower)
      ? "arm64"
      : /(?:^|[-_.])(x64|amd64|x86-64)(?:[-_.]|$)/.test(lower)
        ? "x64"
        : /(?:^|[-_.])(x86|i386|i686|win32)(?:[-_.]|$)/.test(lower)
          ? "x86"
          : undefined);
  return { version, arch };
}

function argbToCss(argb: number) {
  const a = ((argb >>> 24) & 0xff) / 255;
  return `rgba(${(argb >>> 16) & 0xff}, ${(argb >>> 8) & 0xff}, ${argb & 0xff}, ${a.toFixed(3)})`;
}

type IconLayer = { url?: string; color?: string };

function svgUrl(svg: string) {
  return URL.createObjectURL(new Blob([svg], { type: "image/svg+xml" }));
}

/** 一个 drawable 资源 → 可显示的图层：颜色、位图或矢量图（转 SVG）。 */
async function resolveLayer(zip: ZipReader, table: ResourceTable, ref: number, depth = 0): Promise<IconLayer | undefined> {
  if (depth > 3) return undefined;
  const color = table.resolveColor(ref);
  if (color !== undefined) return { color: argbToCss(color) };
  const files = table.resolveFiles(ref).filter((f) => zip.has(f.path));
  const bitmap = files.find((f) => BITMAP_RE.test(f.path));
  if (bitmap) {
    const bytes = await zip.read(bitmap.path, 4 * 1024 * 1024);
    if (bytes) return { url: blobUrl(bytes, bitmap.path) };
  }
  for (const file of files.filter((f) => f.path.endsWith(".xml"))) {
    const bytes = await zip.read(file.path, 1024 * 1024);
    const root = bytes ? parseBinaryXml(bytes) : null;
    if (!root) continue;
    if (root.name === "vector") {
      const svg = await vectorToSvg(zip, table, root);
      if (svg) return { url: svgUrl(svg) };
    }
    // <bitmap android:src="@drawable/x"/>、<inset android:drawable="..."/> 之类的包装
    const inner = root.attrs.src ?? root.attrs.drawable;
    if (inner?.kind === "ref") {
      const layer = await resolveLayer(zip, table, inner.value, depth + 1);
      if (layer) return layer;
    }
  }
  return undefined;
}

/**
 * 从图标资源 ID 解析出可显示的图片。
 *
 * 先看自适应图标（Android 8 起系统显示的就是它）：前景、背景各自可能是位图、矢量图或颜色；
 * 没有自适应图标再取最高密度的位图，最后按资源名找同名位图兜底。
 */
async function resolveAndroidIcon(zip: ZipReader, table: ResourceTable | null, iconRef: number | undefined): Promise<PackageIcon | undefined> {
  if (!table || !iconRef) return undefined;
  const files = table.resolveFiles(iconRef).filter((f) => zip.has(f.path));
  for (const file of files.filter((f) => f.path.endsWith(".xml"))) {
    const bytes = await zip.read(file.path, 1024 * 1024);
    const root = bytes ? parseBinaryXml(bytes) : null;
    if (root?.name !== "adaptive-icon") continue;
    const ref = (tag: string) => {
      const v = findChildren(root, tag)[0]?.attrs.drawable;
      return v?.kind === "ref" ? v.value : undefined;
    };
    const fgRef = ref("foreground");
    const bgRef = ref("background");
    const fg = fgRef ? await resolveLayer(zip, table, fgRef) : undefined;
    const bg = bgRef ? await resolveLayer(zip, table, bgRef) : undefined;
    if (fg?.url || bg?.url) {
      const background = bg?.color ?? (bg?.url ? `center / cover no-repeat url("${bg.url}")` : undefined);
      return { src: fg?.url, background, adaptive: true };
    }
  }
  const layer = await resolveLayer(zip, table, iconRef);
  if (layer?.url) return { src: layer.url };
  const key = table.keyName(iconRef);
  if (key) {
    const candidates = zip
      .names()
      .filter((n) => n.startsWith("res/") && BITMAP_RE.test(n) && n.split("/").pop()?.replace(BITMAP_RE, "") === key);
    const best = candidates.sort((a, b) => (zip.entries.get(b)?.size ?? 0) - (zip.entries.get(a)?.size ?? 0))[0];
    if (best) {
      const bytes = await zip.read(best, 4 * 1024 * 1024);
      if (bytes) return { src: blobUrl(bytes, best) };
    }
  }
  return undefined;
}

async function inspectApk(zip: ZipReader, info: PackageInfo) {
  const manifestBytes = await zip.read("AndroidManifest.xml");
  const manifest = manifestBytes ? parseBinaryXml(manifestBytes) : null;
  if (!manifest) {
    info.warnings.push("没有找到可解析的 AndroidManifest.xml");
    return;
  }
  let table: ResourceTable | null = null;
  try {
    const arsc = await zip.read("resources.arsc", 128 * 1024 * 1024);
    table = arsc ? ResourceTable.parse(arsc) : null;
  } catch {
    info.warnings.push("资源表解析失败，应用名与图标可能缺失");
  }
  applyAndroidManifest(manifest, info, (ref) => table?.resolveString(ref));
  const app = findChildren(manifest, "application")[0];
  const iconValue = app?.attrs.icon ?? app?.attrs.roundIcon;
  info.icon = await resolveAndroidIcon(zip, table, iconValue?.kind === "ref" ? iconValue.value : undefined);
  info.nativeAbis = collectAbis(zip, "lib/");
  info.abi = abiForAndroid(info.nativeAbis);
  try {
    info.signer = await readApkSigner(zip);
    if (!info.signer) info.warnings.push(zip.names().some((n) => /^META-INF\/.+\.(RSA|DSA|EC)$/i.test(n)) ? "只有 v1 签名，Android 11 起部分设备会拒绝安装" : "安装包未签名，无法安装");
  } catch {
    info.signer = null;
  }
  if (attrString(app, "debuggable") === "true") info.warnings.push("这是可调试（debuggable）版本");
  if (app?.attrs.testOnly && (app.attrs.testOnly as { value: unknown }).value === true) info.warnings.push("这是 testOnly 安装包，普通方式无法安装");
}

function applyAndroidManifest(manifest: XmlElement, info: PackageInfo, resolve: (ref: number) => string | undefined) {
  info.packageName = attrString(manifest, "package");
  info.versionCode = attrInt(manifest, "versionCode");
  const versionName = manifest.attrs.versionName;
  info.versionName = versionName?.kind === "ref" ? resolve(versionName.value) : attrString(manifest, "versionName");
  info.compileSdk = attrInt(manifest, "compileSdkVersion");
  const sdk = findChildren(manifest, "uses-sdk")[0];
  info.minSdk = attrInt(sdk, "minSdkVersion") ?? 1;
  info.targetSdk = attrInt(sdk, "targetSdkVersion") ?? info.minSdk;
  info.minOsLabel = androidVersionLabel(info.minSdk);
  const app = findChildren(manifest, "application")[0];
  const label = app?.attrs.label;
  info.appName = label?.kind === "ref" ? resolve(label.value) : label?.kind === "string" ? label.value : undefined;
  info.permissions = findChildren(manifest, "uses-permission")
    .concat(findChildren(manifest, "uses-permission-sdk-23"))
    .map((el) => attrString(el, "name") ?? "")
    .filter(Boolean);
  const features = findChildren(manifest, "uses-feature");
  info.features = features.map((el) => attrString(el, "name") ?? "").filter(Boolean);
  if (features.some((el) => attrString(el, "name") === LEANBACK && attrString(el, "required") !== "false")) {
    info.platform = "android_tv";
  }
}

/**
 * 电视专用包的标志：清单里必需（required 不为 false）的 android.software.leanback。手机包要么不声明，要么声明成非必需；
 * 这样的包平台填 android_tv，检测时只发给报 android_tv 的电视版，不会被当成手机升级包。
 */
const LEANBACK = "android.software.leanback";

function pbChildren(el: PbElement | undefined, name: string) {
  return el?.children.filter((c) => c.name === name) ?? [];
}

async function inspectAab(zip: ZipReader, info: PackageInfo) {
  info.nativeAbis = collectAbis(zip, "base/lib/");
  info.abi = "universal";
  warn(info, "AAB 需由应用商店生成安装包，手机无法直接安装");
  let manifest: PbElement | null = null;
  try {
    const bytes = await zip.read("base/manifest/AndroidManifest.xml", 16 * 1024 * 1024);
    manifest = bytes ? parseProtoXml(bytes) : null;
  } catch {
    // 与没有清单同样处理
  }
  if (!manifest) {
    warn(info, "没有找到可解析的清单");
    return;
  }
  const num = (v: unknown) => (typeof v === "number" ? v : typeof v === "string" && /^\d+$/.test(v) ? Number(v) : undefined);
  info.packageName = String(manifest.attrs.package ?? "") || undefined;
  info.versionCode = num(manifest.attrs.versionCode);
  const versionName = String(manifest.attrs.versionName ?? "");
  if (versionName && !versionName.startsWith("@")) info.versionName = versionName;
  info.compileSdk = num(manifest.attrs.compileSdkVersion);
  const sdk = pbChildren(manifest, "uses-sdk")[0];
  info.minSdk = num(sdk?.attrs.minSdkVersion);
  info.targetSdk = num(sdk?.attrs.targetSdkVersion);
  info.minOsLabel = androidVersionLabel(info.minSdk);
  const label = pbChildren(manifest, "application")[0]?.attrs.label;
  if (typeof label === "string" && label && !label.startsWith("@")) info.appName = label;
  info.permissions = pbChildren(manifest, "uses-permission").concat(pbChildren(manifest, "uses-permission-sdk-23")).map((el) => String(el.attrs.name ?? "")).filter(Boolean);
  const features = pbChildren(manifest, "uses-feature");
  info.features = features.map((el) => String(el.attrs.name ?? "")).filter(Boolean);
  if (features.some((el) => el.attrs.name === LEANBACK && el.attrs.required !== "false" && el.attrs.required !== 0)) {
    info.platform = "android_tv";
  }
}

async function inspectIpa(zip: ZipReader, info: PackageInfo) {
  const plistPath = zip.names().find((n) => /^Payload\/[^/]+\.app\/Info\.plist$/.test(n));
  if (!plistPath) {
    info.warnings.push("没有找到 Info.plist");
    return;
  }
  info.abi = "universal";
  const plist = await readInfoPlist(zip, plistPath, info);
  if (!plist) return;
  applyBundlePlist(plist, info);
  const minOs = plistString(plist, "MinimumOSVersion");
  if (minOs) info.minOsLabel = `iOS ${minOs}`;
  info.icon = await readIpaIcon(zip);
}

async function inspectHap(zip: ZipReader, info: PackageInfo) {
  const text = (await zip.readText("module.json")) ?? (await zip.readText("config.json"));
  if (!text) {
    info.warnings.push("没有找到 module.json");
    return;
  }
  try {
    const json = JSON.parse(text) as { app?: Record<string, unknown> };
    const app = json.app ?? {};
    const version = (app.version ?? {}) as Record<string, unknown>;
    info.packageName = typeof app.bundleName === "string" ? app.bundleName : undefined;
    info.versionName = typeof app.versionName === "string" ? app.versionName : typeof version.name === "string" ? version.name : undefined;
    const code = app.versionCode ?? version.code;
    info.versionCode = typeof code === "number" ? code : undefined;
    const minApi = app.minAPIVersion ?? (app.apiVersion as Record<string, unknown> | undefined)?.compatible;
    if (typeof minApi === "number") {
      info.minSdk = minApi;
      info.minOsLabel = `HarmonyOS API ${minApi}`;
    }
    if (typeof app.targetAPIVersion === "number") info.targetSdk = app.targetAPIVersion;
    if (typeof app.label === "string" && !app.label.startsWith("$")) info.appName = app.label;
  } catch {
    info.warnings.push("module.json 格式错误");
  }
  info.nativeAbis = collectAbis(zip, "libs/");
  info.abi = abiForAndroid(info.nativeAbis);
}

const DESKTOP: Record<string, string> = {
  ".exe": "windows",
  ".msi": "windows",
  ".msix": "windows",
  ".appx": "windows",
  ".msixbundle": "windows",
  ".appxbundle": "windows",
  ".dmg": "macos",
  ".pkg": "macos",
  ".appimage": "linux",
  ".deb": "linux",
  ".rpm": "linux"
};

const DESKTOP_INSPECTORS: Record<string, (file: File, info: PackageInfo) => Promise<void>> = {
  ".msi": inspectMsi,
  ".msix": inspectMsix,
  ".appx": inspectMsix,
  ".msixbundle": inspectMsix,
  ".appxbundle": inspectMsix,
  ".dmg": inspectDmg,
  ".pkg": inspectPkg,
  ".deb": inspectDeb,
  ".rpm": inspectRpm,
  ".appimage": inspectAppImage
};

/** 必须能按 ZIP 打开的扩展名，打不开就是坏文件 */
const ZIP_EXTENSIONS = [".apk", ".apks", ".xapk", ".apkm", ".aab", ".ipa", ".hap", ".app", ".wgt", ".zip"];

/** 解析一个安装包。抛出的错误都带可读的中文说明。 */
export async function inspectPackage(file: File): Promise<PackageInfo> {
  const ext = extOf(file.name);
  const fromName = fromFileName(file.name);
  const info: PackageInfo = {
    kind: "unknown",
    platform: "android",
    fileName: file.name,
    fileSize: file.size,
    nativeAbis: [],
    abi: fromName.arch ?? "universal",
    permissions: [],
    features: [],
    warnings: []
  };

  if (DESKTOP[ext]) {
    info.kind = "desktop";
    info.platform = DESKTOP[ext];
    info.versionName = fromName.version;
    if (ext === ".exe") {
      await inspectWindowsExe(file, info);
      return info;
    }
    try {
      await DESKTOP_INSPECTORS[ext]?.(file, info);
    } catch (error) {
      warn(info, `安装包内部信息读取失败：${messageOf(error)}`);
    }
    if (!info.versionName) warn(info, "桌面安装包无法读取内部版本信息，请确认版本号");
    return info;
  }

  if (ZIP_EXTENSIONS.includes(ext)) {
    let zip: ZipReader;
    try {
      zip = await ZipReader.open(file);
    } catch {
      throw new Error("文件不是有效的安装包（无法按 ZIP 读取）");
    }
    if (ext === ".aab" || zip.has("base/manifest/AndroidManifest.xml")) {
      info.kind = "aab";
      info.versionName = fromName.version;
      await inspectAab(zip, info);
    } else if (zip.has("AndroidManifest.xml")) {
      info.kind = "apk";
      await inspectApk(zip, info);
    } else if ([".apks", ".xapk", ".apkm"].includes(ext)) {
      info.kind = "apks";
      info.versionName = fromName.version;
      await inspectApkBundle(zip, info, androidVersionLabel, inspectApk);
    } else if (ext === ".app") {
      info.kind = "hap";
      info.platform = "harmony";
      info.versionName = fromName.version;
      await inspectHarmonyApp(zip, info, inspectHap);
    } else if (ext === ".wgt") {
      info.kind = "wgt";
      info.platform = "all";
      info.versionName = fromName.version;
      await inspectWgt(zip, info);
    } else if (ext === ".ipa" || zip.names().some((n) => n.startsWith("Payload/"))) {
      info.kind = "ipa";
      info.platform = "ios";
      await inspectIpa(zip, info);
    } else if (ext === ".hap" || zip.has("module.json")) {
      info.kind = "hap";
      info.platform = "harmony";
      await inspectHap(zip, info);
    } else {
      info.versionName = fromName.version;
      info.platform = "all";
      const plistPath = findMacPlist(zip);
      if (plistPath) {
        info.kind = "desktop";
        info.platform = "macos";
        await inspectMacApp(zip, plistPath, info);
      }
    }
    return info;
  }

  info.versionName = fromName.version;
  info.platform = "all";
  info.warnings.push("无法识别的文件类型，只记录文件本身");
  return info;
}

/** 释放解析时为图标创建的 object URL。 */
export function releasePackageInfo(info?: PackageInfo | null) {
  if (info?.icon?.src?.startsWith("blob:")) URL.revokeObjectURL(info.icon.src);
  const bg = info?.icon?.background?.match(/url\("(blob:[^"]+)"\)/)?.[1];
  if (bg) URL.revokeObjectURL(bg);
}
