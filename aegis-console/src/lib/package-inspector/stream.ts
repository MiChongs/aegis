/** 有上限的流读取与解压：文件里声明的大小不可信，读到上限就停。 */

/** 读完整个流。超过 maxBytes 时报错；truncate 为真则只取前 maxBytes 字节，其余不再解压。 */
export async function collect(stream: ReadableStream<Uint8Array>, maxBytes: number, truncate = false): Promise<Uint8Array> {
  const reader = stream.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    chunks.push(value);
    total += value.byteLength;
    if (total > maxBytes || (truncate && total === maxBytes)) {
      await reader.cancel().catch(() => undefined);
      if (!truncate) throw new Error("解压后的数据过大");
      break;
    }
  }
  const out = new Uint8Array(Math.min(total, maxBytes));
  let offset = 0;
  for (const chunk of chunks) {
    const part = chunk.subarray(0, out.byteLength - offset);
    out.set(part, offset);
    offset += part.byteLength;
  }
  return out;
}

export function decompressionStream(format: string) {
  return new DecompressionStream(format as CompressionFormat);
}

/** 解压一段内存里的数据。浏览器不支持这种格式时构造函数会抛错，由调用方转成提醒。 */
export async function decompress(data: Uint8Array, format: string, maxBytes: number, truncate = false): Promise<Uint8Array> {
  const stream = new Blob([data as Uint8Array<ArrayBuffer>]).stream().pipeThrough(decompressionStream(format));
  return collect(stream, maxBytes, truncate);
}

export async function compress(data: Uint8Array, format: CompressionFormat): Promise<Uint8Array> {
  const stream = new Blob([data as Uint8Array<ArrayBuffer>]).stream().pipeThrough(new CompressionStream(format));
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

/** 读 [offset, offset + length)，越界或超过 limit 时报错。 */
export async function readRange(blob: Blob, offset: number, length: number, limit: number): Promise<Uint8Array> {
  if (!(offset >= 0 && length >= 0 && offset + length <= blob.size)) throw new Error("数据超出文件范围");
  if (length > limit) throw new Error(`数据超过 ${limit} 字节`);
  return new Uint8Array(await blob.slice(offset, offset + length).arrayBuffer());
}

export function viewOf(bytes: Uint8Array) {
  return new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
}
