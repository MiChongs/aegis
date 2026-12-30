import { ApiError, joinApiUrl } from "@/lib/api/client";
import {
  cancelReleaseUpload,
  completeAdminReleaseAsset,
  completeReleaseUpload,
  getReleaseUpload,
  openReleaseUpload,
  presignAdminReleaseAsset,
  releaseUploadPartPath,
  type ReleaseUploadSession
} from "@/lib/api/releases";
import type { ReleaseAssetUploadResult } from "@/lib/api/types";
import { PartRejected, uploadChunks, type PartResponse } from "@/lib/chunk-upload";

/**
 * 安装包上传：优先浏览器直传对象存储，不行再分片经服务器。
 *
 *   1. presign：服务器做治理与配置校验，签一个短时 PUT 地址（不碰文件内容）
 *   2. 浏览器 PUT 到存储，进度来自 XHR（fetch 拿不到上传进度）
 *   3. complete：服务器 HEAD 一次确认大小，写文件索引，返回 storage:// 引用
 *
 * 存储不支持直传（本地磁盘、网盘类）时 presign 返回 mode=server；
 * 存储桶没放行控制台域名的跨域 PUT 时浏览器会拦下请求（状态码 0）。
 * 两种情况都改走分片：每个请求只有几 MB，不受沿途网关的请求体上限影响，
 * 中断后再传同一个文件（包括刷新页面之后）只补缺的部分。
 */

/** 与后端 releaseAssetMaxSize 一致 */
export const UPLOAD_MAX_BYTES = 2 * 1024 * 1024 * 1024;

const PART_SIZE = 8 * 1024 * 1024;
/** 单片超时：8 MB 约合 45 KB/s，再慢会按断线处理并切小 */
const PART_TIMEOUT = 180_000;
const POLL_INTERVAL = 1500;
/**
 * 剩余的请求额度低于这个数就等到下个窗口：被限流的请求会计入 IP 自动封禁，
 * 同一地址上打开的其他页面也要用这份额度。
 */
const RATE_RESERVE = 60;
/** 入库中断后自动重新提交的次数 */
const STORE_RETRIES = 2;
/** 拼出的文件与本地校验值不符，服务端已丢弃分片，重新提交没有用 */
const CODE_CHECKSUM_MISMATCH = 40046;

/** 网关能接受的片大小，本页内的后续文件直接沿用 */
let learnedPartSize = PART_SIZE;

export type UploadOutcome = {
  result: ReleaseAssetUploadResult;
  mode: "direct" | "server";
  /** 改走服务器上传的原因（直传时为空） */
  fallbackReason?: string;
};

type Options = {
  token: string;
  appKey: string;
  sha256: string;
  contentType?: string;
  /** 写入的存储配置名或存储池名，留空用应用默认存储 */
  configName?: string;
  onProgress?: (fraction: number) => void;
  /** 内容已传完，服务器正在写入存储 */
  onStoring?: () => void;
  signal?: AbortSignal;
};

class UploadAborted extends Error {
  constructor() {
    super("已取消上传");
    this.name = "AbortError";
  }
}

type XhrResult = { status: number; text: string; retryAfter: string | null; rateLimitReset: string | null; rateLimitRemaining: string | null };

function xhrSend(
  method: string,
  url: string,
  body: Blob,
  headers: Record<string, string>,
  options: { onProgress?: (loaded: number, total: number) => void; signal?: AbortSignal; timeout?: number }
): Promise<XhrResult> {
  const { onProgress, signal, timeout } = options;
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new UploadAborted());
      return;
    }
    const xhr = new XMLHttpRequest();
    const abort = () => xhr.abort();
    const lost = () => resolve({ status: 0, text: "", retryAfter: null, rateLimitReset: null, rateLimitRemaining: null });
    xhr.open(method, url);
    if (timeout) xhr.timeout = timeout;
    for (const [key, value] of Object.entries(headers)) xhr.setRequestHeader(key, value);
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable) onProgress?.(event.loaded, event.total);
    };
    xhr.onload = () =>
      resolve({
        status: xhr.status,
        text: xhr.responseText,
        retryAfter: xhr.getResponseHeader("Retry-After"),
        rateLimitReset: xhr.getResponseHeader("X-RateLimit-Reset"),
        rateLimitRemaining: xhr.getResponseHeader("X-RateLimit-Remaining")
      });
    xhr.onerror = lost;
    xhr.ontimeout = lost;
    xhr.onabort = () => reject(new UploadAborted());
    xhr.onloadend = () => signal?.removeEventListener("abort", abort);
    signal?.addEventListener("abort", abort, { once: true });
    xhr.send(body);
  });
}

function wait(ms: number, signal?: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    if (signal?.aborted) {
      reject(new UploadAborted());
      return;
    }
    const abort = () => {
      clearTimeout(timer);
      reject(new UploadAborted());
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", abort);
      resolve();
    }, ms);
    signal?.addEventListener("abort", abort, { once: true });
  });
}

function toPartResponse(result: XhrResult): PartResponse {
  // 网关的错误页是 HTML，解析不出来就只按状态码处理
  let payload: { code?: number; message?: string } = {};
  try {
    payload = JSON.parse(result.text);
  } catch {}
  const untilReset = (seconds: number) => (seconds > 0 ? Math.min(60_000, seconds * 1000 + 500) : undefined);
  const reset = Number(result.rateLimitReset) - Date.now() / 1000;
  return {
    status: result.status,
    code: payload.code,
    message: payload.message,
    retryAfterMs: result.status === 429 ? untilReset(Number(result.retryAfter) || reset) : undefined,
    pauseMs: result.rateLimitRemaining !== null && Number(result.rateLimitRemaining) < RATE_RESERVE ? untilReset(reset) : undefined
  };
}

async function sendParts(file: File, session: ReleaseUploadSession, options: Options) {
  const { token, appKey, signal } = options;
  try {
    await uploadChunks({
      fileSize: file.size,
      received: session.received,
      partSize: Math.min(learnedPartSize, session.partMax),
      onPartSize: (size) => {
        learnedPartSize = Math.min(learnedPartSize, size);
      },
      onProgress: options.onProgress,
      sleep: (ms) => wait(ms, signal),
      signal,
      send: async (range, onProgress) =>
        toPartResponse(
          await xhrSend(
            "PUT",
            joinApiUrl(releaseUploadPartPath(appKey, session.id, range.offset, range.size)),
            file.slice(range.offset, range.offset + range.size),
            {
              Authorization: `Bearer ${token}`,
              "X-Admin-Token": token,
              Accept: "application/json",
              "Content-Type": "application/octet-stream"
            },
            { onProgress, signal, timeout: PART_TIMEOUT }
          )
        )
    });
  } catch (error) {
    if (signal?.aborted) throw new UploadAborted();
    if (!(error instanceof PartRejected)) throw error;
    const { status, code } = error.response;
    throw new ApiError(status === 413 ? "网关不接受 256 KB 以上的请求，请调大网关的请求体上限" : error.message, { code, status });
  }
}

/** 提交入库并等到结果。轮询时偶发的网络错误不算失败，连续多次才放弃。 */
async function store(session: ReleaseUploadSession, options: Options): Promise<ReleaseAssetUploadResult> {
  const { token, appKey, signal } = options;
  let submitted = 0;
  let failures = 0;
  let current: ReleaseUploadSession | undefined;
  for (;;) {
    if (signal?.aborted) throw new UploadAborted();
    try {
      if (!current || current.status === "uploading" || current.status === "failed") {
        if (current?.status === "failed" && (current.errorCode === CODE_CHECKSUM_MISMATCH || submitted > STORE_RETRIES)) {
          throw new ApiError(current.error || "写入存储失败", { code: current.errorCode, status: 422 });
        }
        current = await completeReleaseUpload(token, appKey, session.id);
        submitted += 1;
      } else {
        current = await getReleaseUpload(token, appKey, session.id);
      }
      failures = 0;
    } catch (error) {
      const status = error instanceof ApiError ? (error.status ?? 0) : 0;
      failures += 1;
      if ((status >= 400 && status < 500 && status !== 429) || failures > 8) throw error;
    }
    if (current?.status === "done" && current.result) return current.result;
    await wait(POLL_INTERVAL * Math.min(4, failures + 1), signal);
  }
}

async function uploadViaServer(file: File, options: Options): Promise<ReleaseAssetUploadResult> {
  const { token, appKey, signal } = options;
  const session = await openReleaseUpload(token, appKey, {
    fileName: file.name,
    fileSize: file.size,
    sha256: options.sha256,
    contentType: options.contentType || file.type || undefined,
    configName: options.configName || undefined
  });
  try {
    if (session.status !== "storing") await sendParts(file, session, options);
    options.onStoring?.();
    return await store(session, options);
  } catch (error) {
    // 主动取消就删掉已传的部分；其余失败留着，重试时接着传
    if (signal?.aborted) {
      void cancelReleaseUpload(token, appKey, session.id).catch(() => undefined);
      throw new UploadAborted();
    }
    throw error;
  }
}

export async function uploadReleaseAsset(file: File, options: Options): Promise<UploadOutcome> {
  const ticket = await presignAdminReleaseAsset(options.token, options.appKey, {
    fileName: file.name,
    fileSize: file.size,
    contentType: options.contentType || file.type || undefined,
    configName: options.configName || undefined
  });
  let fallbackReason = ticket.reason;
  if (ticket.mode === "direct" && ticket.uploadUrl && ticket.token) {
    const { status } = await xhrSend(ticket.method || "PUT", ticket.uploadUrl, file, ticket.headers ?? {}, {
      onProgress: (loaded, total) => options.onProgress?.(loaded / total),
      signal: options.signal
    });
    if (status >= 200 && status < 300) {
      const result = await completeAdminReleaseAsset(options.token, options.appKey, { token: ticket.token, sha256: options.sha256 });
      return { result, mode: "direct" };
    }
    fallbackReason =
      status === 0 ? "存储桶未允许控制台跨域上传，已改为经服务器上传" : `存储拒绝了直传请求（HTTP ${status}），已改为经服务器上传`;
  }
  options.onProgress?.(0);
  const result = await uploadViaServer(file, options);
  return { result, mode: "server", fallbackReason };
}

export function isUploadAborted(error: unknown) {
  return error instanceof Error && error.name === "AbortError";
}
