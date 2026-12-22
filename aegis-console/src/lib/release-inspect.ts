import { ApiError, joinApiUrl } from "@/lib/api/client";
import type { ReleaseAssetInspection, RemotePackageInfo } from "@/lib/api/types";
import type { PackageInfo } from "@/lib/package-inspector/inspect";

/**
 * 读取外部下载地址：服务端下载文件，算大小与 SHA-256 并解析安装包。
 *
 * 响应是一行一个 JSON 的事件流（application/x-ndjson）：progress 若干行，最后一行 result 或 error。
 * 参数错误、权限不足在开始下载前按普通 JSON 信封返回。中止 signal 即断开连接，服务端随之停止下载。
 */

type Options = {
  token: string;
  appKey: string;
  /** 本地已解析的同一个文件的大小与 SHA-256，填了服务端就核对远端是否一致 */
  fileSize?: number;
  sha256?: string;
  onProgress?: (received: number, total: number) => void;
  signal?: AbortSignal;
};

type StreamEvent =
  | { type: "progress"; received: number; total: number }
  | { type: "result"; data: ReleaseAssetInspection }
  | { type: "error"; code?: number; message?: string };

export async function inspectReleaseAssetUrl(url: string, options: Options): Promise<ReleaseAssetInspection> {
  const response = await fetch(joinApiUrl(`/api/admin/apps/${encodeURIComponent(options.appKey)}/releases/assets/inspect`), {
    method: "POST",
    headers: {
      Authorization: `Bearer ${options.token}`,
      "X-Admin-Token": options.token,
      "Content-Type": "application/json",
      Accept: "application/x-ndjson, application/json"
    },
    body: JSON.stringify({ url, fileSize: options.fileSize || undefined, sha256: options.sha256 || undefined }),
    signal: options.signal
  });
  const contentType = response.headers.get("Content-Type") ?? "";
  if (!contentType.includes("ndjson") || !response.body) {
    let payload: { code?: number; message?: string } = {};
    try {
      payload = await response.json();
    } catch {
      // 代理错误页等非 JSON 响应
    }
    throw new ApiError(payload.message || `读取失败（HTTP ${response.status}）`, { code: payload.code, status: response.status });
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  const handle = (line: string): ReleaseAssetInspection | undefined => {
    if (!line.trim()) return undefined;
    const event = JSON.parse(line) as StreamEvent;
    if (event.type === "progress") options.onProgress?.(event.received, event.total);
    else if (event.type === "error") throw new ApiError(event.message || "读取失败", { code: event.code, status: response.status });
    else if (event.type === "result") return event.data;
    return undefined;
  };
  for (;;) {
    const { value, done } = await reader.read();
    buffer += decoder.decode(value, { stream: !done });
    let newline = buffer.indexOf("\n");
    while (newline >= 0) {
      const result = handle(buffer.slice(0, newline));
      if (result) return result;
      buffer = buffer.slice(newline + 1);
      newline = buffer.indexOf("\n");
    }
    if (done) break;
  }
  const result = handle(buffer);
  if (result) return result;
  throw new ApiError("连接中断，没有收到读取结果");
}

/** 服务端解析结果转成卡片使用的 PackageInfo（图标用 data URL，不需要释放）。 */
export function toPackageInfo(remote: RemotePackageInfo): PackageInfo {
  return {
    kind: remote.kind,
    platform: remote.platform,
    fileName: remote.fileName,
    fileSize: remote.fileSize,
    appName: remote.appName,
    packageName: remote.packageName,
    versionName: remote.versionName,
    versionCode: remote.versionCode,
    minSdk: remote.minSdk,
    targetSdk: remote.targetSdk,
    compileSdk: remote.compileSdk,
    minOsLabel: remote.minOsLabel,
    buildNumber: remote.buildNumber,
    publisher: remote.publisher,
    productCode: remote.productCode,
    installedSize: remote.installedSize,
    nativeAbis: remote.nativeAbis ?? [],
    abi: remote.abi,
    icon: remote.iconDataUrl ? { src: remote.iconDataUrl } : undefined,
    permissions: remote.permissions ?? [],
    features: remote.features ?? [],
    signer: remote.signer ?? null,
    warnings: remote.warnings ?? []
  };
}
