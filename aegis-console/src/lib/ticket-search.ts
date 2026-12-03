import type { TicketSearchKey } from "./api/tickets";

// 服务台搜索框的纯逻辑：分词、光标所在位置的补全上下文、写入补全、删去某个条件、高亮切分。
//
// 语法由后端定义（internal/domain/ticket/search.go，元数据接口的 search 目录），这里只做输入侧的事：
// 切词规则与后端一致（空白分词、引号成段、`键:值` 的值可带引号与逗号），
// 认没认出条件、值合不合法以列表接口回传的 search 为准，前端不另判一遍。
// 本文件不依赖打包器别名，scripts/ticket-search.test.mjs 直接用 node --test 跑。

export type SearchToken = {
  start: number;
  end: number;
  raw: string;
  negate: boolean;
  /** `键:值` 写法的键名原文（未必在目录里） */
  key?: string;
  /** 值的起点（冒号之后） */
  valueStart?: number;
  /** 普通词的文字（不含引号与开头的 -） */
  text: string;
  phrase: boolean;
};

const QUOTES: Record<string, string> = { '"': '"', "“": "”", "「": "」", "『": "』", "'": "'" };
const isSpace = (ch: string) => /\s/.test(ch) || ch === "　";
const isKeyChar = (ch: string) => /[\p{L}\p{N}_]/u.test(ch);
const isColon = (ch: string) => ch === ":" || ch === "：";
const isComma = (ch: string) => ch === "," || ch === "，" || ch === "、";

/** 切词，与后端 tokenizeSearch 同一套规则。位置按 UTF-16 下标，可直接用于 input 的选区。 */
export function tokenizeSearch(input: string): SearchToken[] {
  const tokens: SearchToken[] = [];
  let i = 0;
  while (i < input.length) {
    if (isSpace(input[i])) {
      i++;
      continue;
    }
    const start = i;
    let negate = false;
    if (input[i] === "-" && i + 1 < input.length && !isSpace(input[i + 1])) {
      negate = true;
      i++;
    }
    const closing = QUOTES[input[i]];
    if (closing) {
      let j = i + 1;
      while (j < input.length && input[j] !== closing) j++;
      const text = input.slice(i + 1, j);
      if (j < input.length) j++;
      tokens.push({ start, end: j, raw: input.slice(start, j), negate, text, phrase: true });
      i = j;
      continue;
    }
    let k = i;
    while (k < input.length && isKeyChar(input[k])) k++;
    if (k > i && k < input.length && isColon(input[k])) {
      let j = k + 1;
      while (j < input.length && !isSpace(input[j])) {
        const close = QUOTES[input[j]];
        if (close) {
          let m = j + 1;
          while (m < input.length && input[m] !== close) m++;
          j = m < input.length ? m + 1 : m;
        } else {
          while (j < input.length && !isSpace(input[j]) && !isComma(input[j])) j++;
        }
        if (j < input.length && isComma(input[j])) j++;
      }
      tokens.push({ start, end: j, raw: input.slice(start, j), negate, key: input.slice(i, k), valueStart: k + 1, text: "", phrase: false });
      i = j;
      continue;
    }
    let j = i;
    while (j < input.length && !isSpace(input[j])) j++;
    tokens.push({ start, end: j, raw: input.slice(start, j), negate, text: input.slice(i, j), phrase: false });
    i = j;
  }
  return tokens;
}

/** 按规范名或别名找键（不区分大小写）。 */
export function findSearchKey(catalog: TicketSearchKey[], name: string) {
  const lower = name.trim().toLowerCase();
  if (!lower) return undefined;
  return catalog.find((key) => key.key === lower || key.aliases.some((alias) => alias.toLowerCase() === lower));
}

export type SearchContext =
  /** 光标不在任何词上：可以开始写新的词或条件 */
  | { mode: "blank"; from: number; to: number }
  /** 光标在一个普通词上（可能是正在写的键名） */
  | { mode: "word"; from: number; to: number; text: string; negate: boolean }
  /** 光标在某个条件的值上：from..to 是当前这一个值（逗号分开的那一段） */
  | { mode: "value"; from: number; to: number; key: TicketSearchKey; partial: string; negate: boolean; token: SearchToken };

/** 光标所在位置的补全上下文。 */
export function searchContextAt(input: string, cursor: number, catalog: TicketSearchKey[]): SearchContext {
  const token = tokenizeSearch(input).find((item) => cursor >= item.start && cursor <= item.end);
  if (!token) return { mode: "blank", from: cursor, to: cursor };
  const key = token.key ? findSearchKey(catalog, token.key) : undefined;
  if (key && token.valueStart !== undefined && cursor >= token.valueStart) {
    // 当前这一个值：从光标往前找到上一个逗号，往后找到下一个逗号或词尾
    let from = token.valueStart;
    for (let i = cursor - 1; i >= token.valueStart; i--) {
      if (isComma(input[i])) {
        from = i + 1;
        break;
      }
    }
    let to = token.end;
    for (let i = cursor; i < token.end; i++) {
      if (isComma(input[i])) {
        to = i;
        break;
      }
    }
    let partial = input.slice(from, cursor);
    const quote = QUOTES[partial[0]];
    if (quote) partial = partial.slice(1).replace(quote, "");
    return { mode: "value", from, to, key, partial: partial.trim(), negate: token.negate, token };
  }
  const from = token.start + (token.negate ? 1 : 0);
  return { mode: "word", from, to: token.end, text: input.slice(from, cursor), negate: token.negate };
}

/** 值里有空白或逗号时加引号；值本身带英文引号时改用直角引号。 */
export function formatSearchValue(value: string) {
  if (!/[\s,，、"“」]/.test(value) && !QUOTES[value[0]]) return value;
  return value.includes('"') ? `「${value}」` : `"${value}"`;
}

/** 写键名时用哪个名字：正在用英文写就补英文名，否则补第一个中文别名。 */
export function keyCompletionText(key: TicketSearchKey, typed: string) {
  const ascii = (text: string) => [...text].every((ch) => ch.charCodeAt(0) < 128);
  if (typed && ascii(typed)) return key.key;
  return key.aliases.find((alias) => !ascii(alias)) ?? key.key;
}

/** 键名匹配：规范名、别名以输入开头，或名称含输入。空输入返回全部。 */
export function matchSearchKeys(catalog: TicketSearchKey[], typed: string) {
  const lower = typed.trim().toLowerCase();
  if (!lower) return catalog;
  return catalog.filter(
    (key) =>
      key.key.startsWith(lower) ||
      key.aliases.some((alias) => alias.toLowerCase().startsWith(lower)) ||
      key.label.toLowerCase().includes(lower)
  );
}

/** 枚举选项匹配：值、名称或别名含输入。 */
export function matchSearchOptions(key: TicketSearchKey, partial: string) {
  const lower = partial.trim().toLowerCase();
  const options = key.options ?? [];
  if (!lower) return options;
  return options.filter(
    (option) =>
      option.value.includes(lower) ||
      option.label.toLowerCase().includes(lower) ||
      (option.aliases ?? []).some((alias) => alias.toLowerCase().includes(lower))
  );
}

/** 用 insert 替换 input 的 from..to，返回新文本与光标位置。closeToken 为真时在后面补一个空格（这个词写完了）。 */
export function replaceRange(input: string, from: number, to: number, insert: string, closeToken: boolean) {
  const before = input.slice(0, from);
  let after = input.slice(to);
  let text = insert;
  if (closeToken) {
    after = after.replace(/^\s+/, "");
    text += " ";
  }
  return { value: before + text + after, cursor: before.length + text.length };
}

/** 在末尾追加一个词或条件（与前文之间留一个空格），已有完全相同的就不重复加。 */
export function appendSearchToken(input: string, token: string) {
  if (tokenizeSearch(input).some((item) => item.raw === token)) return input;
  const base = input.replace(/\s+$/, "");
  return base ? `${base} ${token}` : token;
}

/** 去掉某个词或条件（按原文匹配整词），合并多余空白。 */
export function removeSearchToken(input: string, raw: string) {
  const token = tokenizeSearch(input).find((item) => item.raw === raw);
  if (!token) return input;
  return (input.slice(0, token.start) + " " + input.slice(token.end)).replace(/\s+/g, " ").trim();
}

/** 整句里有没有普通关键词（不算认得出的条件）：有关键词时默认按相关度排。 */
export function hasSearchText(input: string, catalog: TicketSearchKey[]) {
  return tokenizeSearch(input).some((token) => !token.key || !findSearchKey(catalog, token.key));
}

/** 把一段文字按要高亮的词切开；不区分大小写，长词优先。 */
export function splitHighlight(text: string, terms: string[]): { text: string; match: boolean }[] {
  const words = terms.filter((term) => term.trim()).sort((a, b) => b.length - a.length);
  if (!text || words.length === 0) return [{ text, match: false }];
  const pattern = new RegExp(`(${words.map((word) => word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|")})`, "gi");
  const parts: { text: string; match: boolean }[] = [];
  let last = 0;
  for (const found of text.matchAll(pattern)) {
    const at = found.index ?? 0;
    if (at > last) parts.push({ text: text.slice(last, at), match: false });
    parts.push({ text: found[0], match: true });
    last = at + found[0].length;
  }
  if (last < text.length) parts.push({ text: text.slice(last), match: false });
  return parts;
}

/** 文字里是否含任一高亮词。 */
export function containsTerm(text: string, terms: string[]) {
  const lower = text.toLowerCase();
  return terms.some((term) => term && lower.includes(term.toLowerCase()));
}

/** 时间类条件的常用取值 */
export const DATE_PRESETS = [
  { value: "今天", label: "今天" },
  { value: "昨天", label: "昨天" },
  { value: "本周", label: "本周" },
  { value: "本月", label: "本月" },
  { value: "7d", label: "近 7 天" },
  { value: "30d", label: "近 30 天" },
  { value: ">30d", label: "30 天以前" }
];

/** 数字类条件的常用取值（按键） */
export const NUMBER_PRESETS: Record<string, { value: string; label: string }[]> = {
  rating: [
    { value: "5", label: "5 星" },
    { value: "4..5", label: "4 到 5 星" },
    { value: "<3", label: "低于 3 星" }
  ],
  messages: [
    { value: "1", label: "只有 1 条" },
    { value: ">5", label: "多于 5 条" },
    { value: ">10", label: "多于 10 条" }
  ]
};
