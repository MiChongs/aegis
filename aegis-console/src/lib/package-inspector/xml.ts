/**
 * 小型 XML 解析器：安装包里的清单（plist、AppxManifest、xar 目录）只需要元素、属性与文本。
 *
 * 不用 DOMParser：它只在页面主线程可用，测试环境与 Worker 里都没有。名称去掉命名空间前缀；
 * 不解析外部实体与 DTD；层级与元素数有上限。
 */

export type XmlNode = { name: string; attrs: Record<string, string>; children: XmlNode[]; text: string };

const MAX_DEPTH = 256;
const MAX_ELEMENTS = 500_000;
const MAX_TAG = 256 * 1024;

const ENTITIES: Record<string, string> = { lt: "<", gt: ">", amp: "&", quot: '"', apos: "'" };

function decodeEntities(text: string) {
  if (!text.includes("&")) return text;
  return text.replace(/&(#x[0-9a-fA-F]{1,6}|#\d{1,7}|[a-zA-Z]{1,8});/g, (whole, name: string) => {
    if (name[0] !== "#") return ENTITIES[name] ?? whole;
    const code = name[1] === "x" ? parseInt(name.slice(2), 16) : Number(name.slice(1));
    return code <= 0x10ffff ? String.fromCodePoint(code) : whole;
  });
}

function localName(name: string) {
  return name.slice(name.indexOf(":") + 1);
}

/** 标签的结束位置；属性值里允许出现 > */
function tagEnd(text: string, start: number) {
  let quote = "";
  const limit = Math.min(text.length, start + MAX_TAG);
  for (let i = start; i < limit; i++) {
    const c = text[i];
    if (quote) {
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") quote = c;
    else if (c === ">") return i;
  }
  return -1;
}

function parseAttributes(body: string) {
  const attrs: Record<string, string> = {};
  let p = 0;
  while (p < body.length) {
    const eq = body.indexOf("=", p);
    if (eq < 0) break;
    let q = eq + 1;
    while (q < body.length && /\s/.test(body[q])) q++;
    const quote = body[q];
    if (quote !== '"' && quote !== "'") break;
    const end = body.indexOf(quote, q + 1);
    if (end < 0) break;
    const name = localName(body.slice(p, eq).trim());
    if (name) attrs[name] = decodeEntities(body.slice(q + 1, end));
    p = end + 1;
  }
  return attrs;
}

/** 返回根元素；没有元素或结构损坏时返回 null。 */
export function parseXml(text: string): XmlNode | null {
  let root: XmlNode | null = null;
  const stack: XmlNode[] = [];
  let count = 0;
  let p = 0;
  while (p < text.length) {
    const open = text.indexOf("<", p);
    const top = stack[stack.length - 1];
    if (top && (open < 0 || open > p)) top.text += decodeEntities(text.slice(p, open < 0 ? undefined : open));
    if (open < 0) break;
    if (text.startsWith("<!--", open)) {
      const end = text.indexOf("-->", open + 4);
      if (end < 0) break;
      p = end + 3;
      continue;
    }
    if (text.startsWith("<![CDATA[", open)) {
      const end = text.indexOf("]]>", open + 9);
      if (end < 0) break;
      if (top) top.text += text.slice(open + 9, end);
      p = end + 3;
      continue;
    }
    const end = tagEnd(text, open + 1);
    if (end < 0) break;
    p = end + 1;
    const first = text[open + 1];
    if (first === "?" || first === "!") continue;
    if (first === "/") {
      stack.pop();
      if (!stack.length) return root;
      continue;
    }
    let body = text.slice(open + 1, end);
    const selfClosing = body.endsWith("/");
    if (selfClosing) body = body.slice(0, -1);
    const split = body.search(/\s/);
    const node: XmlNode = {
      name: localName(split < 0 ? body : body.slice(0, split)),
      attrs: split < 0 ? {} : parseAttributes(body.slice(split)),
      children: [],
      text: ""
    };
    if (++count > MAX_ELEMENTS || stack.length >= MAX_DEPTH) return null;
    if (top) top.children.push(node);
    else root = node;
    if (!selfClosing) stack.push(node);
    else if (!stack.length) return root;
  }
  return root;
}

export function parseXmlBytes(bytes: Uint8Array | null | undefined): XmlNode | null {
  return bytes ? parseXml(new TextDecoder().decode(bytes)) : null;
}

export function childrenOf(node: XmlNode | null | undefined, ...path: string[]): XmlNode[] {
  let nodes = node ? [node] : [];
  for (const name of path) nodes = nodes.flatMap((n) => n.children.filter((c) => c.name === name));
  return nodes;
}

export function childText(node: XmlNode | null | undefined, ...path: string[]) {
  return childrenOf(node, ...path)[0]?.text.trim() ?? "";
}
