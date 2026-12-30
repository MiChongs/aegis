/**
 * Linux 安装包，与服务端 pkg/pkginspect/linux.go 规则一致。
 *
 *   deb       ar 归档里的 control.tar（不压缩 / gz / xz；zst 取决于浏览器）→ Package、Version、Architecture、Installed-Size
 *   rpm       主头部的 NAME、VERSION、RELEASE、ARCH、SIZE；RELEASE 记进 buildNumber
 *   AppImage  ELF 头里的架构；版本只在内嵌的 squashfs 里，取自文件名
 */

import { applyDesktopVersion, maintainerName, setArchs, warn, warnMissingVersionCode } from "./common";
import type { PackageInfo } from "./inspect";
import { decompress, readRange, viewOf } from "./stream";
import { decodeXz } from "./xz";

const CONTROL_MAX = 8 * 1024 * 1024;
const RPM_MAX_ENTRIES = 1 << 16;
const RPM_MAX_STORE = 256 * 1024 * 1024;

const latin1 = new TextDecoder("latin1");
const utf8 = new TextDecoder();

export async function inspectDeb(file: Blob, info: PackageInfo) {
  if (file.size < 8 || latin1.decode(await readRange(file, 0, 8, 8)) !== "!<arch>\n") throw new Error("不是有效的 deb 包");
  let offset = 8;
  // debian-binary、control.tar.*、data.tar.*，签名过的包会多几项
  for (let i = 0; i < 16 && offset + 60 <= file.size; i++) {
    const header = latin1.decode(await readRange(file, offset, 60, 60));
    const name = header.slice(0, 16).trim().replace(/\/$/, "");
    const sizeText = header.slice(48, 58).trim();
    if (!/^\d+$/.test(sizeText)) break;
    const length = Number(sizeText);
    if (name.startsWith("control.tar")) {
      const data = await readRange(file, offset + 60, length, CONTROL_MAX);
      applyControl(readTarControl(await unpackControl(data, name.slice("control.tar".length))), info);
      return;
    }
    offset += 60 + length + (length % 2);
  }
  throw new Error("没有找到 control.tar");
}

async function unpackControl(data: Uint8Array, suffix: string): Promise<Uint8Array> {
  if (suffix === "") return data;
  if (suffix === ".gz") return decompress(data, "gzip", CONTROL_MAX);
  if (suffix === ".xz") return decodeXz(data, CONTROL_MAX);
  if (suffix === ".zst") {
    try {
      return await decompress(data, "zstd", CONTROL_MAX);
    } catch {
      throw new Error("当前浏览器无法解压 zstd，可改用外部下载地址由服务端读取");
    }
  }
  throw new Error(`不支持的压缩格式 control.tar${suffix}`);
}

function readTarControl(tar: Uint8Array): string {
  for (let p = 0; p + 512 <= tar.length; ) {
    const field = (start: number, length: number) => latin1.decode(tar.subarray(p + start, p + start + length)).split("\0")[0].trim();
    const name = field(0, 100);
    if (!name) break;
    const size = parseInt(field(124, 12) || "0", 8);
    if (!Number.isFinite(size) || size < 0) break;
    if (name.replace(/^(\.?\/)+/, "") === "control") return utf8.decode(tar.subarray(p + 512, p + 512 + Math.min(size, 1024 * 1024)));
    p += 512 + Math.ceil(size / 512) * 512;
  }
  throw new Error("control.tar 里没有 control 文件");
}

function applyControl(control: string, info: PackageInfo) {
  const fields = new Map<string, string>();
  for (const line of control.split("\n")) {
    const colon = line.indexOf(":");
    if (colon <= 0 || /^[ \t]/.test(line)) continue; // 以空白开头的是上一个字段的续行
    fields.set(line.slice(0, colon).toLowerCase(), line.slice(colon + 1).trim());
  }
  info.packageName = fields.get("package") || undefined;
  info.publisher = maintainerName(fields.get("maintainer") ?? "");
  setArchs(info, [fields.get("architecture") ?? ""]);
  applyDesktopVersion(info, (fields.get("version") ?? "").replace(/^\d+:/, ""));
  // Installed-Size 的单位是 KiB
  const kib = Number(fields.get("installed-size"));
  if (Number.isSafeInteger(kib) && kib > 0 && kib < 2 ** 40) info.installedSize = kib * 1024;
}

const RPM_TAG = { name: 1000, version: 1001, release: 1002, size: 1009, vendor: 1011, packager: 1015, arch: 1022, longSize: 5009 };

async function rpmHeader(file: Blob, offset: number) {
  const head = viewOf(await readRange(file, offset, 16, 16));
  if (head.getUint32(0) !== 0x8eade801) throw new Error("rpm 头部损坏");
  const count = head.getUint32(8);
  const storeSize = head.getUint32(12);
  if (count > RPM_MAX_ENTRIES || storeSize > RPM_MAX_STORE) throw new Error("rpm 头部过大");
  const index = viewOf(await readRange(file, offset + 16, count * 16, RPM_MAX_ENTRIES * 16));
  return { count, index, store: offset + 16 + count * 16, storeSize };
}

export async function inspectRpm(file: Blob, info: PackageInfo) {
  if (file.size < 96 || viewOf(await readRange(file, 0, 4, 4)).getUint32(0) !== 0xedabeedb) throw new Error("不是有效的 rpm 包");
  // 96 字节的 lead 之后是签名头部，按 8 字节对齐后才是主头部
  const signature = await rpmHeader(file, 96);
  const main = await rpmHeader(file, Math.ceil((signature.store + signature.storeSize) / 8) * 8);
  const text = new Map<number, string>();
  const textTags = [RPM_TAG.name, RPM_TAG.version, RPM_TAG.release, RPM_TAG.vendor, RPM_TAG.packager, RPM_TAG.arch];
  for (let i = 0; i < main.count; i++) {
    const tag = main.index.getUint32(i * 16);
    const type = main.index.getUint32(i * 16 + 4);
    const offset = main.index.getUint32(i * 16 + 8);
    if (offset >= main.storeSize) continue;
    if (textTags.includes(tag) && type === 6) {
      const bytes = await readRange(file, main.store + offset, Math.min(4096, main.storeSize - offset), 4096);
      const end = bytes.indexOf(0);
      text.set(tag, utf8.decode(end < 0 ? bytes : bytes.subarray(0, end)));
    } else if (tag === RPM_TAG.size || tag === RPM_TAG.longSize) {
      const wide = type === 5; // INT64
      const value = viewOf(await readRange(file, main.store + offset, wide ? 8 : 4, 8));
      const size = wide ? Number(value.getBigUint64(0)) : value.getUint32(0);
      if (size > (info.installedSize ?? 0)) info.installedSize = size;
    }
  }
  info.packageName = text.get(RPM_TAG.name);
  if (!info.packageName) throw new Error("rpm 头部没有包名");
  info.publisher = maintainerName(text.get(RPM_TAG.vendor) || text.get(RPM_TAG.packager) || "");
  info.buildNumber = text.get(RPM_TAG.release) || undefined;
  setArchs(info, [text.get(RPM_TAG.arch) ?? ""]);
  applyDesktopVersion(info, text.get(RPM_TAG.version) ?? "");
}

const ELF_MACHINES: Record<number, string> = { 62: "x64", 3: "x86", 183: "arm64", 40: "arm", 243: "riscv64" };

export async function inspectAppImage(file: Blob, info: PackageInfo) {
  const head = file.size >= 20 ? viewOf(await readRange(file, 0, 20, 20)) : null;
  if (head?.getUint32(0) !== 0x7f454c46) throw new Error("不是有效的 AppImage");
  const arch = ELF_MACHINES[head.getUint16(18, head.getUint8(5) !== 2)];
  if (arch) setArchs(info, [arch]);
  warn(info, "AppImage 的版本信息在内嵌文件系统里，版本号取自文件名，请确认");
  warnMissingVersionCode(info);
}
