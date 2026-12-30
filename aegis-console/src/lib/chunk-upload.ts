/**
 * 分片调度：把文件里还缺的区间切成片并发上传。不认识接口，只管切片、重试与缩小。
 *
 * 沿途网关的请求体上限事先不知道，被 413 拒绝就把片大小减半，直到能通过；
 * 有的网关拒绝时直接断开连接，浏览器只看到网络错误，所以同一片连续两次断线也减半。
 */

export type ByteRange = { offset: number; size: number };

/** status 0 表示断线或超时；pauseMs 是成功之后、下一片之前要歇多久（频次额度快用完时） */
export type PartResponse = { status: number; message?: string; code?: number; retryAfterMs?: number; pauseMs?: number };

export type ChunkUploadOptions = {
  fileSize: number;
  received: ByteRange[];
  /** 首次尝试的片大小 */
  partSize: number;
  minPartSize?: number;
  concurrency?: number;
  maxAttempts?: number;
  send: (range: ByteRange, onProgress: (loaded: number) => void) => Promise<PartResponse>;
  onProgress?: (fraction: number) => void;
  /** 片大小被网关压小时通知，供下一个文件直接用 */
  onPartSize?: (size: number) => void;
  sleep?: (ms: number) => Promise<void>;
  signal?: AbortSignal;
};

export class PartRejected extends Error {
  readonly response: PartResponse;
  constructor(response: PartResponse) {
    super(response.message || (response.status === 0 ? "网络中断，上传失败" : `上传失败（HTTP ${response.status}）`));
    this.name = "PartRejected";
    this.response = response;
  }
}

/** received 之外的区间。received 可以无序、可以重叠。 */
export function missingRanges(fileSize: number, received: ByteRange[]): ByteRange[] {
  const gaps: ByteRange[] = [];
  let position = 0;
  for (const range of [...received].sort((a, b) => a.offset - b.offset)) {
    if (range.offset > position) gaps.push({ offset: position, size: range.offset - position });
    position = Math.max(position, range.offset + range.size);
  }
  if (position < fileSize) gaps.push({ offset: position, size: fileSize - position });
  return gaps;
}

/** 断线、超时、限流与网关暂时不可用值得重试，其余 4xx 重试也是同样结果 */
function isTransient(status: number) {
  return status === 0 || status === 408 || status === 425 || status === 429 || status >= 500;
}

export async function uploadChunks(options: ChunkUploadOptions): Promise<void> {
  const { fileSize, send, onProgress, onPartSize, signal } = options;
  const minPartSize = options.minPartSize ?? 256 * 1024;
  const maxAttempts = options.maxAttempts ?? 6;
  const sleep = options.sleep ?? ((ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms)));
  let partSize = Math.max(minPartSize, options.partSize);

  const gaps = missingRanges(fileSize, options.received);
  let finished = fileSize - gaps.reduce((sum, gap) => sum + gap.size, 0);
  const inFlight = new Map<number, number>();
  let best = 0;
  const report = () => {
    let loaded = finished;
    for (const value of inFlight.values()) loaded += value;
    // 重传的片会从头算起，进度条不倒退
    best = Math.max(best, Math.min(1, loaded / fileSize));
    onProgress?.(best);
  };
  report();

  const take = (): ByteRange | undefined => {
    const gap = gaps[0];
    if (!gap) return undefined;
    if (gap.size <= partSize) return gaps.shift();
    const range = { offset: gap.offset, size: partSize };
    gaps[0] = { offset: gap.offset + partSize, size: gap.size - partSize };
    return range;
  };

  let failure: unknown;
  /** 返回 true 表示已传完，false 表示这一段要切小、已放回队列 */
  const transfer = async (range: ByteRange) => {
    for (let attempt = 1; ; attempt += 1) {
      const response = await send(range, (loaded) => {
        inFlight.set(range.offset, Math.min(loaded, range.size));
        report();
      });
      inFlight.delete(range.offset);
      if (response.status >= 200 && response.status < 300) {
        finished += range.size;
        report();
        if (response.pauseMs && gaps.length) await sleep(response.pauseMs);
        return;
      }
      const tooLarge = response.status === 413 || (response.status === 0 && attempt >= 2);
      if (tooLarge && range.size > minPartSize) {
        const smaller = Math.max(minPartSize, Math.floor(range.size / 2));
        if (smaller < partSize) {
          partSize = smaller;
          // 断线未必是体积造成的，只有明确的 413 才记住
          if (response.status === 413) onPartSize?.(smaller);
        }
        gaps.unshift(range);
        return;
      }
      if (!isTransient(response.status) || attempt >= maxAttempts || failure) throw new PartRejected(response);
      await sleep(response.retryAfterMs ?? Math.min(15_000, 500 * 2 ** attempt));
      signal?.throwIfAborted();
    }
  };

  const worker = async () => {
    try {
      for (let range = take(); range && !failure; range = take()) {
        signal?.throwIfAborted();
        await transfer(range);
      }
    } catch (error) {
      failure ??= error;
    }
  };
  // 一个工人放回队列的片可能在其他工人都收工之后才出现，所以整轮重跑到队列空为止
  while (gaps.length && !failure) {
    await Promise.all(Array.from({ length: options.concurrency ?? 3 }, worker));
  }
  if (failure) throw failure;
}
