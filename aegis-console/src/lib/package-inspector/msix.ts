/**
 * MSIX / APPX 与它们的合包（msixbundle / appxbundle），与服务端 pkg/pkginspect/msix.go 规则一致。
 *
 *   单包  AppxManifest.xml：Identity、显示名、最低系统版本、图标
 *   合包  AppxMetadata/AppxBundleManifest.xml：Identity 与各架构的应用包；显示名与图标取自其中一个应用包
 */

import { applyDesktopVersion, BITMAP_RE, blobUrl, ICON_MAX_BYTES, setArchs } from "./common";
import type { PackageInfo } from "./inspect";
import { childrenOf, childText, parseXmlBytes } from "./xml";
import { NestedBudget, ZipReader } from "./zip";

const XML_MAX = 4 * 1024 * 1024;

export async function inspectMsix(file: Blob, info: PackageInfo) {
  const zip = await ZipReader.open(file).catch(() => {
    throw new Error("无法按 ZIP 读取");
  });
  const bundleBytes = await zip.read("AppxMetadata/AppxBundleManifest.xml", XML_MAX);
  if (!bundleBytes) return inspectAppx(zip, info);
  const bundle = parseXmlBytes(bundleBytes);
  if (!bundle) throw new Error("AppxBundleManifest.xml 格式错误");
  // resource 类型是语言与缩放资源包
  const apps = childrenOf(bundle, "Packages", "Package").filter((p) => p.attrs.Type?.toLowerCase() === "application");
  const appFile = apps[0]?.attrs.FileName?.replaceAll("\\", "/");
  if (appFile && zip.has(appFile)) {
    try {
      await inspectAppx(await zip.openNested(appFile, new NestedBudget()), info);
    } catch {
      // 显示名与图标缺失，合包清单里的信息照常使用
    }
  }
  setArchs(info, apps.map((p) => p.attrs.Architecture ?? ""));
  applyIdentity(childrenOf(bundle, "Identity")[0]?.attrs ?? {}, info);
}

async function inspectAppx(zip: ZipReader, info: PackageInfo) {
  const manifest = parseXmlBytes(await zip.read("AppxManifest.xml", XML_MAX));
  if (!manifest) throw new Error("没有找到可解析的 AppxManifest.xml");
  const identity = childrenOf(manifest, "Identity")[0]?.attrs ?? {};
  setArchs(info, [identity.ProcessorArchitecture ?? ""]);
  const visuals = childrenOf(manifest, "Applications", "Application", "VisualElements");
  info.appName = [childText(manifest, "Properties", "DisplayName"), ...visuals.map((v) => v.attrs.DisplayName ?? "")].map(literalResource).find(Boolean);
  info.publisher = literalResource(childText(manifest, "Properties", "PublisherDisplayName"));
  info.icon = await readLogo(zip, [...visuals.map((v) => v.attrs.Square150x150Logo ?? ""), childText(manifest, "Properties", "Logo")]);
  const families = childrenOf(manifest, "Dependencies", "TargetDeviceFamily");
  const family = families.filter((f) => f.attrs.Name === "Windows.Desktop").at(-1) ?? families[0];
  info.minOsLabel = windowsVersionLabel((family?.attrs.MinVersion ?? childText(manifest, "Prerequisites", "OSMinVersion")).trim());
  applyIdentity(identity, info);
}

function applyIdentity(identity: Record<string, string>, info: PackageInfo) {
  info.packageName = identity.Name || undefined;
  info.publisher ||= identity.Publisher || undefined;
  applyDesktopVersion(info, trimQuadVersion(identity.Version ?? ""));
}

/** 「ms-resource:」开头的是资源引用，编译在 resources.pri 里，取不到。 */
function literalResource(value: string) {
  const text = value.trim();
  return text && !text.toLowerCase().startsWith("ms-resource:") ? text : undefined;
}

/** MSIX 的版本恒为四段，末尾的 0 段去掉，至少保留三段；全 0 视为没有。与 exe 的数字版本同一规则。 */
function trimQuadVersion(text: string) {
  const parts = text.trim().split(".");
  if (parts.length !== 4 || !parts.every((p) => /^\d+$/.test(p) && Number(p) <= 0xffff)) return text.trim();
  const numbers = parts.map(Number);
  if (numbers.every((n) => n === 0)) return "";
  if (numbers[3] === 0) numbers.pop();
  return numbers.join(".");
}

/** 10.0.17763.0 → 「Windows 10（10.0.17763）」；内部版本 22000 起是 Windows 11。 */
function windowsVersionLabel(version: string) {
  if (!version) return undefined;
  const short = trimQuadVersion(version) || version;
  const parts = version.split(".");
  if (parts[0] !== "10") return `Windows（${short}）`;
  return `${Number(parts[2]) >= 22000 ? "Windows 11" : "Windows 10"}（${short}）`;
}

function decodePath(name: string) {
  try {
    return decodeURIComponent(name);
  } catch {
    return name;
  }
}

/** 清单里写的是 Assets\Logo.png，实际文件通常带限定词（Logo.scale-200.png）。取最大的一张，跳过高对比度版本。 */
async function readLogo(zip: ZipReader, refs: string[]) {
  for (const raw of refs) {
    const ref = raw.trim().replaceAll("\\", "/").toLowerCase();
    if (!BITMAP_RE.test(ref)) continue;
    const dot = ref.lastIndexOf(".");
    const best = [...zip.entries.values()]
      .filter((entry) => {
        const name = decodePath(entry.name.toLowerCase());
        const matches = name === ref || (name.startsWith(`${ref.slice(0, dot)}.`) && name.endsWith(ref.slice(dot)));
        return matches && !name.includes("contrast-") && entry.size <= ICON_MAX_BYTES;
      })
      .sort((a, b) => b.size - a.size)[0];
    const bytes = best ? await zip.read(best.name, ICON_MAX_BYTES).catch(() => null) : null;
    if (bytes?.length) return { src: blobUrl(bytes, ref) };
  }
  return undefined;
}
