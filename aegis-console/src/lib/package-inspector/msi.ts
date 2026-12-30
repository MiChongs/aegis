/**
 * MSI 安装包，与服务端 pkg/pkginspect/msi.go 规则一致。
 *
 * MSI 是 OLE 复合文档，里面是一个小型关系数据库：
 *   Property 表          ProductName、ProductVersion、Manufacturer、ProductCode；版本码取自定义属性 VersionCode
 *   SummaryInformation   Template（「x64;1033」）里的架构
 * 只读用到的几个流，FAT 按需取扇区；链表长度由读取上限约束，成环的坏文件不会死循环。
 */

import { applyDesktopVersion, looseInt, setArchs } from "./common";
import type { PackageInfo } from "./inspect";
import { readRange, viewOf } from "./stream";

const END_OF_CHAIN = 0xfffffffe;
const MAX_REGULAR = END_OF_CHAIN - 2;
const MAX_DIFAT = 4096;
const MAX_DIR = 4 * 1024 * 1024;
const MAX_MINI = 32 * 1024 * 1024;

type Entry = { start: number; size: number };

function broken() {
  return new Error("OLE 复合文档结构损坏");
}

class CompoundFile {
  private readonly file: Blob;
  private readonly sectorSize: number;
  private readonly miniCutoff: number;
  private readonly fat: number[] = [];
  private readonly fatCache = new Map<number, DataView>();
  private readonly streams = new Map<string, Entry>();
  private mini: Uint8Array = new Uint8Array();
  private miniFat: DataView = new DataView(new ArrayBuffer(0));

  private constructor(file: Blob, header: DataView) {
    this.file = file;
    this.sectorSize = 1 << header.getUint16(30, true);
    this.miniCutoff = header.getUint32(56, true);
  }

  static async open(file: Blob): Promise<CompoundFile> {
    const header = file.size >= 512 ? viewOf(await readRange(file, 0, 512, 512)) : null;
    if (header?.getUint32(0) !== 0xd0cf11e0 || header.getUint32(4) !== 0xa1b11ae1) throw new Error("不是有效的 MSI 安装包");
    if (![9, 12].includes(header.getUint16(30, true)) || header.getUint16(32, true) !== 6) throw broken();
    const doc = new CompoundFile(file, header);
    await doc.load(header);
    return doc;
  }

  private async load(header: DataView) {
    for (let i = 76; i < 512; i += 4) this.fat.push(header.getUint32(i, true));
    let next = header.getUint32(68, true);
    for (let i = 0; next < MAX_REGULAR && i < MAX_DIFAT; i++) {
      const sector = viewOf(await this.sector(next));
      const last = sector.byteLength - 4;
      for (let p = 0; p < last; p += 4) this.fat.push(sector.getUint32(p, true));
      next = sector.getUint32(last, true);
    }
    const dir = await this.chain(header.getUint32(48, true), undefined, MAX_DIR);
    const view = viewOf(dir);
    if (dir.length < 128 || dir[66] !== 5) throw broken();
    const entryAt = (p: number): Entry => ({ start: view.getUint32(p + 116, true), size: view.getUint32(p + 120, true) });
    const root = entryAt(0);
    // 只取根存储下的流：内嵌的语言转换是子存储，里面有同名的 Property、_StringPool
    const seen = new Set<number>();
    const queue = [view.getUint32(76, true)];
    for (let id = queue.pop(); id !== undefined; id = queue.pop()) {
      const p = id * 128;
      if (p + 128 > dir.length || seen.has(id)) continue;
      seen.add(id);
      queue.push(view.getUint32(p + 68, true), view.getUint32(p + 72, true));
      if (dir[p + 66] !== 2) continue;
      const units: number[] = [];
      for (let i = 0; i + 2 < Math.min(view.getUint16(p + 64, true), 64); i += 2) units.push(view.getUint16(p + i, true));
      this.streams.set(decodeStreamName(units), entryAt(p));
    }
    if (root.size) {
      this.mini = await this.chain(root.start, root.size, MAX_MINI);
      this.miniFat = viewOf(await this.chain(header.getUint32(60, true), undefined, MAX_MINI));
    }
  }

  private async sector(n: number): Promise<Uint8Array> {
    const offset = (n + 1) * this.sectorSize;
    if (offset >= this.file.size) throw broken();
    const bytes = new Uint8Array(await this.file.slice(offset, offset + this.sectorSize).arrayBuffer());
    if (bytes.length === this.sectorSize) return bytes;
    const padded = new Uint8Array(this.sectorSize); // 最后一个扇区可能不满
    padded.set(bytes);
    return padded;
  }

  private async next(n: number): Promise<number> {
    const perSector = this.sectorSize / 4;
    const index = Math.floor(n / perSector);
    if (index >= this.fat.length) throw broken();
    let table = this.fatCache.get(index);
    if (!table) {
      table = viewOf(await this.sector(this.fat[index]));
      this.fatCache.set(index, table);
    }
    return table.getUint32((n % perSector) * 4, true);
  }

  /** 沿 FAT 读一条扇区链；want 为空时读到链尾。相邻的扇区合并成一次读取。 */
  private async chain(start: number, want: number | undefined, limit: number): Promise<Uint8Array> {
    if (want !== undefined && want > limit) throw new Error("MSI 数据流过大");
    const sectors: number[] = [];
    for (let n = start; n < MAX_REGULAR && (want === undefined || sectors.length * this.sectorSize < want); n = await this.next(n)) {
      if (sectors.length * this.sectorSize >= limit) throw new Error("MSI 数据流过大");
      sectors.push(n);
    }
    const total = sectors.length * this.sectorSize;
    if (want !== undefined && total < want) throw broken();
    const out = new Uint8Array(total);
    for (let i = 0; i < sectors.length; ) {
      let j = i + 1;
      while (j < sectors.length && sectors[j] === sectors[j - 1] + 1) j++;
      const offset = (sectors[i] + 1) * this.sectorSize;
      if (offset >= this.file.size) throw broken();
      out.set(new Uint8Array(await this.file.slice(offset, offset + (j - i) * this.sectorSize).arrayBuffer()), i * this.sectorSize);
      i = j;
    }
    return out.subarray(0, want ?? total);
  }

  /** 读一个数据流；小于阈值的流放在迷你流里，按 64 字节的小扇区串起来。不存在时返回 null。 */
  async stream(name: string, limit: number): Promise<Uint8Array | null> {
    const entry = this.streams.get(name);
    if (!entry) return null;
    if (entry.size >= this.miniCutoff) return this.chain(entry.start, entry.size, limit);
    if (entry.size > limit) throw new Error("MSI 数据流过大");
    const out = new Uint8Array(Math.ceil(entry.size / 64) * 64);
    let n = entry.start;
    for (let filled = 0; filled < entry.size; filled += 64) {
      if ((n + 1) * 64 > this.mini.length || (n + 1) * 4 > this.miniFat.byteLength) throw broken();
      out.set(this.mini.subarray(n * 64, (n + 1) * 64), filled);
      n = this.miniFat.getUint32(n * 4, true);
    }
    return out.subarray(0, entry.size);
  }
}

const NAME_ALPHABET = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._";

/** 还原 MSI 的流名：两个字符压成一个 0x3800 起的码位，表名以 0x4840 开头（这里换成「!」）。 */
function decodeStreamName(units: number[]) {
  return units
    .map((u) => {
      if (u >= 0x3800 && u < 0x4800) return NAME_ALPHABET[(u - 0x3800) & 0x3f] + NAME_ALPHABET[((u - 0x3800) >> 6) & 0x3f];
      if (u >= 0x4800 && u < 0x4840) return NAME_ALPHABET[u - 0x4800];
      return u === 0x4840 ? "!" : String.fromCharCode(u);
    })
    .join("");
}

const CODEPAGES: Record<number, string> = { 874: "windows-874", 932: "shift_jis", 936: "gbk", 949: "euc-kr", 950: "big5" };

function codepageDecoder(codepage: number) {
  const label = CODEPAGES[codepage] ?? (codepage >= 1250 && codepage <= 1258 ? `windows-${codepage}` : "utf-8");
  return new TextDecoder(label); // 0（中性）与 65001 按 UTF-8
}

const WANTED = ["ProductName", "ProductVersion", "Manufacturer", "ProductCode", "VersionCode"];

/** 读 Property 表。表按列存放：先是全部键的字符串编号，再是全部值的字符串编号。 */
async function readProperties(doc: CompoundFile): Promise<Record<string, string>> {
  const pool = await doc.stream("!_StringPool", 4 * 1024 * 1024);
  const data = (await doc.stream("!_StringData", 32 * 1024 * 1024)) ?? new Uint8Array();
  const table = await doc.stream("!Property", 4 * 1024 * 1024);
  if (!pool || pool.length < 4 || !table) throw new Error("没有找到 Property 表");
  const poolView = viewOf(pool);
  const refSize = poolView.getUint16(2, true) & 0x8000 ? 3 : 2;
  // 字符串编号从 1 开始；长度超过 64 KB 的字符串占两项，第一项长度为 0、引用计数非 0
  const ranges: Array<[number, number]> = [[0, 0]];
  let offset = 0;
  for (let p = 4; p + 4 <= pool.length; p += 4) {
    let length = poolView.getUint16(p, true);
    if (length === 0 && poolView.getUint16(p + 2, true) !== 0 && p + 8 <= pool.length) {
      p += 4;
      length = poolView.getUint16(p + 2, true) * 0x10000 + poolView.getUint16(p, true);
    }
    if (offset + length > data.length) break;
    ranges.push([offset, offset + length]);
    offset += length;
  }
  const decoder = codepageDecoder(poolView.getUint16(0, true));
  const text = (p: number) => {
    const range = ranges[table[p] + table[p + 1] * 0x100 + (refSize === 3 ? table[p + 2] * 0x10000 : 0)];
    return range ? decoder.decode(data.subarray(...range)).trim() : "";
  };
  const rows = Math.floor(table.length / (2 * refSize));
  const out: Record<string, string> = {};
  for (let i = 0; i < rows; i++) {
    const key = text(i * refSize);
    if (WANTED.includes(key)) out[key] = text((rows + i) * refSize);
  }
  return out;
}

/** 摘要信息流（属性集）里的第 7 项 Template。 */
function readTemplate(data: Uint8Array | null): string {
  if (!data || data.length < 48) return "";
  const view = viewOf(data);
  const section = view.getUint32(44, true);
  if (section + 8 > data.length) return "";
  const count = view.getUint32(section + 4, true);
  for (let i = 0; i < count && section + 16 + i * 8 <= data.length; i++) {
    if (view.getUint32(section + 8 + i * 8, true) !== 7) continue;
    const p = section + view.getUint32(section + 12 + i * 8, true);
    if (p + 8 > data.length || view.getUint32(p, true) !== 0x1e) return ""; // VT_LPSTR
    return new TextDecoder("latin1").decode(data.subarray(p + 8, p + 8 + view.getUint32(p + 4, true))).split("\0")[0];
  }
  return "";
}

export async function inspectMsi(file: Blob, info: PackageInfo) {
  const doc = await CompoundFile.open(file);
  const summary = await doc.stream("\x05SummaryInformation", 1024 * 1024).catch(() => null);
  const platform = readTemplate(summary).split(";")[0].split(",")[0];
  if (platform) setArchs(info, [platform]);
  const props = await readProperties(doc);
  info.appName = props.ProductName || undefined;
  info.publisher = props.Manufacturer || undefined;
  info.productCode = props.ProductCode || undefined;
  info.versionCode = looseInt(props.VersionCode);
  applyDesktopVersion(info, props.ProductVersion ?? "");
}
