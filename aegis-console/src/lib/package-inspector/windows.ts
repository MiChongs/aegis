/**
 * Windows 可执行文件（exe 安装包）的解析，与服务端 pkg/pkginspect/windows.go 规则一致。
 *
 *   架构      文件头的 Machine 字段（x86 / x64 / arm64）
 *   版本      版本资源（VERSIONINFO）：ProductName、ProductVersion；版本码取自定义字符串 VersionCode，
 *             或 ProductVersion 的「+构建号」后缀（Flutter 的写法，1.4.2+42 → 42）
 *   图标      第一个图标组，组成 ICO 显示
 *   签名      Authenticode（PKCS#7）里签名者的证书
 *
 * PE 结构与资源用 pe-library / resedit（MIT），PKCS#7 用 pkijs / asn1js（BSD-3-Clause）。
 * 只读文件头、各节与签名目录：安装器追加在末尾的上百 MB 载荷不会读进内存。
 */

import * as asn1js from "asn1js";
import { Format, NtExecutable, NtExecutableResource } from "pe-library";
import * as pkijs from "pkijs";
import { Data, Resource } from "resedit";
import { describeCertificate, type SignerInfo } from "./formats";
import type { PackageInfo } from "./inspect";
import { sha256Hex } from "./sha256";

const VERSION_CODE_KEY = "VersionCode";
const HEADER_PROBE = 64 * 1024;
const CERT_MAX = 8 * 1024 * 1024;

const MACHINES: Record<number, string> = { 0x8664: "x64", 0x14c: "x86", 0xaa64: "arm64", 0x1c4: "arm" };

async function bytesOf(file: Blob, start: number, end: number) {
  return file.slice(start, end).arrayBuffer();
}

/** 1.4.2+42 → 1.4.2 与 42；没有构建号时版本码为 undefined。 */
export function splitWindowsVersion(text: string): { name: string; code?: number } {
  const match = text.trim().match(/^(\d+(?:\.\d+){0,3}(?:-[0-9A-Za-z.-]+)?)\+(\d+)$/);
  return match ? { name: match[1], code: Number(match[2]) } : { name: text.trim() };
}

function numericVersion(ms: number, ls: number) {
  const parts = [ms >>> 16, ms & 0xffff, ls >>> 16, ls & 0xffff];
  if (parts.every((p) => p === 0)) return "";
  while (parts.length > 3 && parts[parts.length - 1] === 0) parts.pop();
  return parts.join(".");
}

export async function inspectWindowsExe(file: File, info: PackageInfo) {
  info.kind = "desktop";
  info.platform = "windows";
  let exe: NtExecutable;
  let securityEntry: { virtualAddress: number; size: number };
  try {
    const head = await bytesOf(file, 0, Math.min(file.size, HEADER_PROBE));
    const dos = Format.ImageDosHeader.from(head);
    const nt = Format.ImageNtHeaders.from(head, dos.newHeaderAddress);
    if (!dos.isValid() || !nt.isValid()) throw new Error("invalid");
    const machine = MACHINES[nt.fileHeader.machine];
    if (machine) {
      info.abi = machine;
      info.nativeAbis = [machine];
    }
    securityEntry = nt.optionalHeaderDataDirectory.get(Format.ImageDirectoryEntry.Certificate);
    // 映像只到最后一节的末尾，之后是证书与安装器载荷
    const sectionOffset = dos.newHeaderAddress + nt.getSectionHeaderOffset();
    const sectionCount = nt.fileHeader.numberOfSections;
    const sectionTable = await bytesOf(file, sectionOffset, sectionOffset + sectionCount * Format.ImageSectionHeaderArray.itemSize);
    let imageEnd = sectionOffset + sectionTable.byteLength;
    Format.ImageSectionHeaderArray.from(sectionTable, sectionCount, 0).forEach((section) => {
      if (section.pointerToRawData && section.sizeOfRawData) imageEnd = Math.max(imageEnd, section.pointerToRawData + section.sizeOfRawData);
    });
    exe = NtExecutable.from(await bytesOf(file, 0, Math.min(file.size, imageEnd)), { ignoreCert: true });
  } catch {
    info.warnings.push("不是有效的 Windows 可执行文件，只记录文件本身");
    return;
  }

  let versionFound = false;
  try {
    const entries = NtExecutableResource.from(exe, true).entries;
    const version = Resource.VersionInfo.fromEntries(entries)[0];
    if (version) {
      const language = version.getAllLanguagesForStringValues()[0] ?? version.getAvailableLanguages()[0];
      const strings: Record<string, string> = language ? version.getStringValues(language) : {};
      info.appName = (strings.ProductName || strings.FileDescription || "").trim() || undefined;
      const split = splitWindowsVersion(strings.ProductVersion || strings.FileVersion || "");
      const name = split.name || numericVersion(version.fixedInfo.productVersionMS, version.fixedInfo.productVersionLS);
      if (name) {
        info.versionName = name;
        versionFound = true;
      }
      const custom = Number((strings[VERSION_CODE_KEY] ?? "").trim());
      info.versionCode = Number.isInteger(custom) && custom > 0 ? custom : split.code;
    }
    const group = Resource.IconGroupEntry.fromEntries(entries)[0];
    if (group) {
      const icon = new Data.IconFile();
      icon.icons = group.getIconItemsFromEntries(entries).map((data) => ({ data }));
      if (icon.icons.length) info.icon = { src: URL.createObjectURL(new Blob([icon.generate()], { type: "image/x-icon" })) };
    }
  } catch {
    info.warnings.push("资源解析失败，版本与图标可能缺失");
  }
  if (!versionFound) info.warnings.push("安装包没有版本资源，版本号取自文件名，请确认");
  if (!info.versionCode) info.warnings.push("安装包没有写入版本码，请手动填写");

  try {
    info.signer = await readAuthenticode(file, securityEntry);
    if (!info.signer) info.warnings.push("安装包没有数字签名，Windows 会提示发布者未知");
  } catch {
    info.signer = null;
    info.warnings.push("签名无法解析");
  }
}

/** 安全目录（地址是文件偏移）里的 WIN_CERTIFICATE → PKCS#7 → 与 SignerInfo 的颁发者和序列号对应的证书。 */
async function readAuthenticode(file: File, entry: { virtualAddress: number; size: number }): Promise<SignerInfo | null> {
  if (!entry.virtualAddress || entry.size < 8) return null;
  if (entry.size > CERT_MAX || entry.virtualAddress + entry.size > file.size) throw new Error("签名目录超出文件范围");
  const data = await bytesOf(file, entry.virtualAddress, entry.virtualAddress + entry.size);
  const view = new DataView(data);
  const length = view.getUint32(0, true);
  if (view.getUint16(6, true) !== 0x0002 || length < 8 || length > data.byteLength) throw new Error("不支持的签名类型");
  const parsed = asn1js.fromBER(data.slice(8, length));
  if (parsed.offset === -1) throw new Error("PKCS#7 结构异常");
  const content = new pkijs.ContentInfo({ schema: parsed.result });
  const signed = new pkijs.SignedData({ schema: content.content });
  const sid = signed.signerInfos[0]?.sid;
  const certificates = (signed.certificates ?? []).filter((c): c is pkijs.Certificate => c instanceof pkijs.Certificate);
  const signer =
    sid instanceof pkijs.IssuerAndSerialNumber
      ? certificates.find((c) => c.issuer.isEqual(sid.issuer) && c.serialNumber.isEqual(sid.serialNumber))
      : certificates[0];
  if (!signer) throw new Error("没有找到签名者证书");
  const der = new Uint8Array(signer.toSchema().toBER());
  return { scheme: "authenticode", sha256: await sha256Hex(der), ...describeCertificate(der) };
}
