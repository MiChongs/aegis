/**
 * 最小 XZ 解码器，与服务端 pkg/pkginspect/xz.go 是同一份算法。
 *
 * dpkg-deb 默认用 xz 压缩 control.tar，浏览器的 DecompressionStream 不支持 xz，这里只为读这几 KB 的内容实现一份。
 * 支持单个 LZMA2 过滤器，不支持 BCJ / Delta 过滤器，不核对校验和。输出直接充当字典，占用只由 limit 决定。
 */

const MAGIC = [0xfd, 0x37, 0x7a, 0x58, 0x5a, 0];
const CHECK_SIZE: Record<number, number> = { 0: 0, 1: 4, 4: 8, 10: 32 };

function broken() {
  return new Error("xz 数据损坏");
}

export function decodeXz(data: Uint8Array, limit: number): Uint8Array {
  if (data.length < 12 || MAGIC.some((b, i) => data[i] !== b)) throw broken();
  const checkSize = CHECK_SIZE[data[7] & 0x0f];
  if (checkSize === undefined) throw broken();
  const decoder = new Lzma2Decoder(data, limit);
  let p = 12;
  for (;;) {
    if (p >= data.length) throw broken();
    if (data[p] === 0) return decoder.result(); // 索引，后面没有数据块了
    const headerSize = (data[p] + 1) * 4;
    if (p + headerSize > data.length) throw broken();
    checkBlockHeader(data.subarray(p, p + headerSize));
    const start = p + headerSize;
    const end = decoder.decode(start);
    p = end + ((4 - ((end - start) % 4)) % 4) + checkSize;
  }
}

/** 确认数据块只用了一个 LZMA2 过滤器。 */
function checkBlockHeader(h: Uint8Array) {
  const flags = h[1];
  let p = 2;
  for (const bit of [0x40, 0x80]) {
    if (!(flags & bit)) continue; // 可选的压缩后、压缩前大小
    while (p < h.length && h[p] & 0x80) p++;
    p++;
  }
  if (flags & 0x03 || h[p] !== 0x21) throw new Error("不支持的 xz 过滤器");
}

const STATES = 12;

function probs(size: number) {
  return new Uint16Array(size).fill(1024);
}

class LengthDecoder {
  readonly choice = probs(2);
  readonly low = probs(16 * 8);
  readonly mid = probs(16 * 8);
  readonly high = probs(256);
  reset() {
    for (const list of [this.choice, this.low, this.mid, this.high]) list.fill(1024);
  }
}

class Lzma2Decoder {
  private readonly input: Uint8Array;
  private readonly limit: number;
  private out = new Uint8Array(64 * 1024);
  private size = 0;
  private dictStart = 0;

  private readonly isMatch = probs(STATES * 16);
  private readonly isRep0Long = probs(STATES * 16);
  private readonly isRep = probs(STATES);
  private readonly isRepG0 = probs(STATES);
  private readonly isRepG1 = probs(STATES);
  private readonly isRepG2 = probs(STATES);
  private readonly posSlot = probs(4 * 64);
  private readonly special = probs(128);
  private readonly align = probs(16);
  private readonly literal = probs(0x300 << 4);
  private readonly matchLen = new LengthDecoder();
  private readonly repLen = new LengthDecoder();

  private lc = 0;
  private lp = 0;
  private pb = 0;
  private state = 0;
  private rep = [0, 0, 0, 0];
  private ready = false;

  private pos = 0;
  private end = 0;
  private range = 0;
  private code = 0;
  private overrun = false;

  constructor(input: Uint8Array, limit: number) {
    this.input = input;
    this.limit = limit;
  }

  result() {
    return this.out.subarray(0, this.size);
  }

  private reserve(extra: number) {
    const need = this.size + extra;
    if (need > this.limit) throw new Error("xz 解压后过大");
    if (need <= this.out.length) return;
    const grown = new Uint8Array(Math.max(need, Math.min(this.out.length * 2, this.limit)));
    grown.set(this.result());
    this.out = grown;
  }

  private resetState() {
    for (const list of [this.isMatch, this.isRep0Long, this.isRep, this.isRepG0, this.isRepG1, this.isRepG2, this.posSlot, this.special, this.align, this.literal]) list.fill(1024);
    this.matchLen.reset();
    this.repLen.reset();
    this.state = 0;
    this.rep = [0, 0, 0, 0];
  }

  /** 从 p 起解一段 LZMA2 数据，返回结束标记之后的位置。 */
  decode(p: number): number {
    const input = this.input;
    const u16 = (at: number) => (input[at] << 8) | input[at + 1];
    for (;;) {
      if (p >= input.length) throw broken();
      const control = input[p];
      if (control === 0) return p + 1;
      if (control < 0x80) {
        // 未压缩块
        if (control > 2 || p + 3 > input.length) throw broken();
        const size = u16(p + 1) + 1;
        p += 3;
        if (p + size > input.length) throw broken();
        this.reserve(size);
        if (control === 1) this.dictStart = this.size;
        this.out.set(input.subarray(p, p + size), this.size);
        this.size += size;
        p += size;
        continue;
      }
      if (p + 6 > input.length) throw broken();
      const unpacked = ((control & 0x1f) << 16) + u16(p + 1) + 1;
      const packed = u16(p + 3) + 1;
      p += 5;
      const reset = (control >> 5) & 3;
      if (reset === 3) this.dictStart = this.size;
      if (reset >= 2) {
        const props = input[p++];
        if (props >= 9 * 5 * 5) throw broken();
        this.lc = props % 9;
        this.lp = Math.floor(props / 9) % 5;
        this.pb = Math.floor(props / 45);
        if (this.lc + this.lp > 4) throw broken();
        this.ready = true;
      }
      if (!this.ready || p + packed > input.length) throw broken();
      if (reset >= 1) this.resetState();
      this.reserve(unpacked);
      this.pos = p;
      this.end = p + packed;
      this.decodeChunk(this.size + unpacked);
      p += packed;
    }
  }

  private readByte() {
    if (this.pos >= this.end) {
      this.overrun = true;
      return 0;
    }
    return this.input[this.pos++];
  }

  private normalize() {
    if (this.range < 0x1000000) {
      this.range = (this.range << 8) >>> 0;
      this.code = ((this.code << 8) | this.readByte()) >>> 0;
    }
  }

  private bit(list: Uint16Array, index: number): number {
    const prob = list[index];
    const bound = (this.range >>> 11) * prob;
    let bit = 0;
    if (this.code < bound) {
      this.range = bound;
      list[index] = prob + ((2048 - prob) >> 5);
    } else {
      this.range -= bound;
      this.code -= bound;
      list[index] = prob - (prob >> 5);
      bit = 1;
    }
    this.normalize();
    return bit;
  }

  private tree(list: Uint16Array, base: number, bits: number) {
    let m = 1;
    for (let i = 0; i < bits; i++) m = (m << 1) | this.bit(list, base + m);
    return m - (1 << bits);
  }

  /** 低位在前的比特树 */
  private reverseTree(list: Uint16Array, base: number, bits: number) {
    let m = 1;
    let value = 0;
    for (let i = 0; i < bits; i++) {
      const b = this.bit(list, base + m);
      m = (m << 1) | b;
      value |= b << i;
    }
    return value;
  }

  private length(d: LengthDecoder, posState: number) {
    if (!this.bit(d.choice, 0)) return 2 + this.tree(d.low, posState * 8, 3);
    if (!this.bit(d.choice, 1)) return 10 + this.tree(d.mid, posState * 8, 3);
    return 18 + this.tree(d.high, 0, 8);
  }

  /** 匹配距离减一 */
  private distance(length: number) {
    const slot = this.tree(this.posSlot, Math.min(length - 2, 3) * 64, 6);
    if (slot < 4) return slot;
    const direct = (slot >> 1) - 1;
    const dist = (2 | (slot & 1)) * 2 ** direct;
    if (slot < 14) return dist + this.reverseTree(this.special, dist - slot, direct);
    let high = 0;
    for (let i = 0; i < direct - 4; i++) {
      this.range >>>= 1;
      let b = 0;
      if (this.code >= this.range) {
        this.code -= this.range;
        b = 1;
      }
      high = high * 2 + b;
      this.normalize();
    }
    return dist + high * 16 + this.reverseTree(this.align, 0, 4);
  }

  private decodeChunk(target: number) {
    this.readByte();
    this.range = 0xffffffff;
    this.code = 0;
    for (let i = 0; i < 4; i++) this.code = ((this.code << 8) | this.readByte()) >>> 0;
    while (this.size < target) {
      if (this.overrun) throw broken();
      const pos = this.size - this.dictStart;
      const posState = pos & ((1 << this.pb) - 1);
      const state = this.state;
      if (!this.bit(this.isMatch, state * 16 + posState)) {
        this.literalByte(pos);
        continue;
      }
      let length: number;
      const [r0, r1, r2, r3] = this.rep;
      if (!this.bit(this.isRep, state)) {
        length = this.length(this.matchLen, posState);
        this.rep = [this.distance(length), r0, r1, r2];
        this.state = state < 7 ? 7 : 10;
      } else {
        if (!this.bit(this.isRepG0, state)) {
          if (!this.bit(this.isRep0Long, state * 16 + posState)) {
            if (r0 >= pos) throw broken();
            this.state = state < 7 ? 9 : 11;
            this.out[this.size] = this.out[this.size - r0 - 1];
            this.size++;
            continue;
          }
        } else if (!this.bit(this.isRepG1, state)) this.rep = [r1, r0, r2, r3];
        else if (!this.bit(this.isRepG2, state)) this.rep = [r2, r0, r1, r3];
        else this.rep = [r3, r0, r1, r2];
        length = this.length(this.repLen, posState);
        this.state = state < 7 ? 8 : 11;
      }
      const from = this.rep[0] + 1;
      if (from > pos || this.size + length > target) throw broken();
      for (let i = 0; i < length; i++, this.size++) this.out[this.size] = this.out[this.size - from];
    }
    if (this.overrun) throw broken();
  }

  private literalByte(pos: number) {
    const previous = pos > 0 ? this.out[this.size - 1] : 0;
    const context = ((pos & ((1 << this.lp) - 1)) << this.lc) + (previous >> (8 - this.lc));
    const base = 0x300 * context;
    let symbol = 1;
    if (this.state >= 7) {
      // 紧跟在匹配之后：用上一个距离处的字节作上下文
      if (this.rep[0] >= pos) throw broken();
      let match = this.out[this.size - this.rep[0] - 1];
      while (symbol < 0x100) {
        const matchBit = (match >> 7) & 1;
        match <<= 1;
        const b = this.bit(this.literal, base + ((1 + matchBit) << 8) + symbol);
        symbol = (symbol << 1) | b;
        if (matchBit !== b) break;
      }
    }
    while (symbol < 0x100) symbol = (symbol << 1) | this.bit(this.literal, base + symbol);
    this.out[this.size++] = symbol;
    this.state = this.state < 4 ? 0 : this.state < 10 ? this.state - 3 : this.state - 6;
  }
}
