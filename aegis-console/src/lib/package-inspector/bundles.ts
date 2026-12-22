/**
 * 包里还有包的格式，与服务端 pkg/pkginspect/bundle.go 规则一致。
 *
 *   APKS / XAPK / APKM  主包按 APK 解析，架构合并各分包；清单 manifest.json（XAPK）、info.json（APKM）补缺
 *   HarmonyOS .app      pack.info 与内含的各个 hap
 *   wgt                 uni-app 热更新资源包的 manifest.json
 */

import { abiForAndroid, asArray, asObject, BITMAP_RE, blobUrl, collectAbis, ICON_MAX_BYTES, looseInt, looseText, messageOf, readJson, sortAbis, warn } from "./common";
import type { PackageInfo } from "./inspect";
import { NestedBudget, type ZipReader } from "./zip";

type Inspector = (zip: ZipReader, info: PackageInfo) => Promise<void>;

const SPLIT_ABI_RE = /(?:^|[._-])(arm64_v8a|armeabi_v7a|armeabi|x86_64|x86|riscv64|mips64|mips)(?:[._-]|$)/;

function baseName(path: string) {
  return path.slice(path.lastIndexOf("/") + 1);
}

/** 从分包文件名认架构：split_config.arm64_v8a.apk、base-x86_64.apk → arm64-v8a、x86_64 */
function splitAbi(path: string) {
  const stem = baseName(path).toLowerCase().replace(/\.apk$/, "").replaceAll("arm64-v8a", "arm64_v8a").replaceAll("armeabi-v7a", "armeabi_v7a");
  return SPLIT_ABI_RE.exec(stem)?.[1].replace("arm64_v8a", "arm64-v8a").replace("armeabi_v7a", "armeabi-v7a");
}

/** 主包：清单指定的 → 约定的文件名 → 以包名命名的 → 不像配置分包的里面最大的一个 */
function pickBaseApk(zip: ZipReader, apks: string[], declared?: string, packageName?: string) {
  const known = [declared, "base.apk", "splits/base-master.apk", "universal.apk", `${packageName}.apk`].find((name) => name && apks.includes(name));
  if (known) return known;
  const isSplit = (path: string) => /^(split_|config\.|base-(?!master\.apk$))/.test(baseName(path).toLowerCase());
  const size = (path: string) => zip.entries.get(path)?.size ?? 0;
  return [...apks].sort((a, b) => Number(isSplit(a)) - Number(isSplit(b)) || size(b) - size(a))[0];
}

export async function inspectApkBundle(zip: ZipReader, info: PackageInfo, androidLabel: (api?: number) => string | undefined, inspectApk: Inspector) {
  const xapk = await readJson(zip, "manifest.json");
  const apkm = await readJson(zip, "info.json");
  if (!xapk && zip.has("manifest.json")) warn(info, "manifest.json 格式错误");
  if (!apkm && zip.has("info.json")) warn(info, "info.json 格式错误");
  const declared = asArray(xapk?.split_apks).map(asObject).filter((s) => s.id === "base").at(-1)?.file;

  const apks = zip.names().filter((n) => n.toLowerCase().endsWith(".apk"));
  const base = pickBaseApk(zip, apks, looseText(declared), looseText(xapk?.package_name));
  const fallbackVersion = info.versionName;
  if (!base) warn(info, "没有找到 APK 文件");
  else {
    try {
      const inner = await zip.openNested(base, new NestedBudget());
      if (!inner.has("AndroidManifest.xml")) throw new Error("没有 AndroidManifest.xml");
      await inspectApk(inner, info);
    } catch (error) {
      warn(info, `主安装包 ${baseName(base)} 无法解析：${messageOf(error)}`);
    }
  }
  const abis = new Set(info.nativeAbis);
  for (const abi of apks.map(splitAbi)) if (abi) abis.add(abi);
  info.nativeAbis = sortAbis(abis);
  info.abi = abiForAndroid(info.nativeAbis);

  info.packageName ||= looseText(xapk?.package_name) ?? looseText(apkm?.pname);
  info.appName ||= looseText(xapk?.name) ?? looseText(apkm?.app_name) ?? looseText(apkm?.apk_title);
  info.versionName ||= looseText(xapk?.version_name) ?? looseText(apkm?.release_version) ?? fallbackVersion;
  info.versionCode ||= looseInt(xapk?.version_code) ?? looseInt(apkm?.versioncode);
  if (!info.minSdk) {
    info.minSdk = looseInt(xapk?.min_sdk_version) ?? looseInt(apkm?.min_api);
    info.minOsLabel = androidLabel(info.minSdk);
  }
  info.targetSdk ||= looseInt(xapk?.target_sdk_version);
  if (!info.icon) {
    const name = [looseText(xapk?.icon), "icon.png"].find((n) => n && BITMAP_RE.test(n) && zip.has(n));
    const bytes = name ? await zip.read(name, ICON_MAX_BYTES).catch(() => null) : null;
    if (name && bytes?.length) info.icon = { src: blobUrl(bytes, name) };
  }
  warn(info, "分包安装包不能直接安装，需要用支持该格式的安装器");
}

const MAX_MODULES = 64;

export async function inspectHarmonyApp(zip: ZipReader, info: PackageInfo, inspectHap: Inspector) {
  const pack = await readJson(zip, "pack.info");
  if (!pack) warn(info, "没有找到可解析的 pack.info");
  const entryName = asArray(pack?.packages).map(asObject).find((p) => p.moduleType === "entry")?.name;
  // 入口模块排最前，应用名等信息以它为准
  const rank = (name: string) => (name === `${entryName}.hap` ? 0 : name.toLowerCase().endsWith(".hap") ? 1 : 2);
  const modules = zip
    .names()
    .filter((n) => /\.(hap|hsp)$/i.test(n))
    .sort((a, b) => rank(a) - rank(b))
    .slice(0, MAX_MODULES);

  const fallbackVersion = info.versionName;
  info.versionName = undefined;
  const budget = new NestedBudget();
  const abis = new Set<string>();
  let parsed = false;
  for (const name of modules) {
    try {
      const inner = await zip.openNested(name, budget);
      if (!parsed) {
        parsed = true;
        await inspectHap(inner, info);
      }
      for (const abi of collectAbis(inner, "libs/")) abis.add(abi);
    } catch (error) {
      warn(info, `模块 ${baseName(name)} 无法解析：${messageOf(error)}`);
    }
  }
  info.nativeAbis = sortAbis(abis);
  info.abi = abiForAndroid(info.nativeAbis);

  const summary = asObject(pack?.summary);
  const app = asObject(summary.app);
  const version = asObject(app.version);
  info.packageName = looseText(app.bundleName) ?? info.packageName;
  info.versionName = looseText(version.name) ?? info.versionName ?? fallbackVersion;
  info.versionCode = looseInt(version.code) ?? info.versionCode;
  const apis = asArray(summary.modules).map((m) => asObject(asObject(m).apiVersion));
  if (!info.minSdk) {
    info.minSdk = apis.map((a) => looseInt(a.compatible)).find(Boolean);
    if (info.minSdk) info.minOsLabel = `HarmonyOS API ${info.minSdk}`;
  }
  info.targetSdk ||= Math.max(0, ...apis.map((a) => looseInt(a.target) ?? 0)) || undefined;
  warn(info, "app 包用于上架应用市场，设备无法直接安装");
}

export async function inspectWgt(zip: ZipReader, info: PackageInfo) {
  info.abi = "universal";
  const manifest = await readJson(zip, "manifest.json");
  if (!manifest) {
    warn(info, "没有找到可解析的 manifest.json");
    return;
  }
  const version = asObject(manifest.version);
  info.packageName = looseText(manifest.id) ?? looseText(manifest.appid);
  info.appName = looseText(manifest.name);
  info.versionName = looseText(version.name) ?? looseText(manifest.versionName) ?? info.versionName;
  info.versionCode = looseInt(version.code) ?? looseInt(manifest.versionCode);
}
