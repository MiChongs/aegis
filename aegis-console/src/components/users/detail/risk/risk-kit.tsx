"use client";

/**
 * 风控标签页共用的小工具：语气配色、地名、设备与 IP 的说法、查表、少量展示原语。
 * 界面只放标签、数值与短状态词（见 aegis-console/CLAUDE.md「文案极简」）。
 */
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, Globe, Monitor, Smartphone, Tablet } from "lucide-react";

import { NET_COLOR, NET_LABEL, type IpNet } from "@/components/risk/graph/graph-model";
import { scoreWord, when } from "@/components/risk/kit/humanize";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { EntityUse, GraphNode, RiskAction, SimilarDevice, UserRiskProfile } from "@/lib/api/risk";
import { getRiskMeta, listModels, listRules } from "@/lib/api/risk";
import { useAdminToken } from "@/lib/admin-hooks";
import { RISK_KEYS } from "@/lib/risk-hooks";
import { cn } from "@/lib/utils";

export type Tone = "danger" | "warning" | "success" | "info" | "muted";

export const TONE_TEXT: Record<Tone, string> = {
  danger: "text-rose-600 dark:text-rose-400",
  warning: "text-amber-600 dark:text-amber-400",
  success: "text-emerald-600 dark:text-emerald-400",
  info: "text-sky-600 dark:text-sky-400",
  muted: "text-muted-foreground",
};

export const TONE_SOFT: Record<Tone, string> = {
  danger: "bg-rose-500/10 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300",
  warning: "bg-amber-500/10 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300",
  success: "bg-emerald-500/10 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300",
  info: "bg-sky-500/10 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300",
  muted: "bg-muted text-muted-foreground",
};

export const TONE_DOT: Record<Tone, string> = {
  danger: "bg-rose-500", warning: "bg-amber-500", success: "bg-emerald-500", info: "bg-sky-500", muted: "bg-muted-foreground/40",
};

/** StatTile / Badge 的语气名 */
export const TILE_TONE: Record<Tone, "danger" | "warning" | "success" | "info" | "default"> = {
  danger: "danger", warning: "warning", success: "success", info: "info", muted: "default",
};

export const ACTION_TONE: Record<RiskAction, Tone> = { pass: "success", review: "info", captcha: "warning", block: "danger", ban: "danger" };
export const LIST_TONE: Record<string, Tone> = { block: "danger", watch: "warning", allow: "success" };

export function scoreTone(score: number): Tone {
  return scoreWord(score).tone;
}

export function str(v: unknown) {
  return typeof v === "string" ? v.trim() : "";
}

export function uniqText(parts: Array<string | undefined | null>) {
  const out: string[] = [];
  for (const p of parts) {
    const t = (p ?? "").trim();
    if (t && !out.includes(t)) out.push(t);
  }
  return out;
}

const REGION = new Intl.DisplayNames(["zh-CN"], { type: "region" });
const LANGUAGE = new Intl.DisplayNames(["zh-CN"], { type: "language" });

/** 「CN」→「中国」，「HK」→「中国香港」；已经是名称的原样返回 */
export function regionName(code?: string | null) {
  const c = (code ?? "").trim();
  if (!/^[A-Za-z]{2}$/.test(c)) return c;
  return (REGION.of(c.toUpperCase()) ?? c).replace("特别行政区", "");
}

export function languageName(tag?: string) {
  const t = (tag ?? "").trim().replace("_", "-");
  if (!/^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$/.test(t)) return t;
  return LANGUAGE.of(t) ?? t;
}

/** 「中国 广东 广州」 */
export function placeText(country?: string | null, province?: string | null, city?: string | null) {
  return uniqText([regionName(country), province, city]).join(" ");
}

export function shortId(id: string) {
  return id.length > 12 ? `${id.slice(0, 6)}…${id.slice(-4)}` : id;
}

// ── 设备 ──

const BRAND_LABEL: Record<string, string> = {
  xiaomi: "小米", huawei: "华为", honor: "荣耀", oppo: "OPPO", vivo: "vivo", oneplus: "一加", meizu: "魅族", samsung: "三星",
  apple: "Apple", google: "Google", realme: "真我", iqoo: "iQOO", nubia: "努比亚", zte: "中兴", lenovo: "联想", motorola: "摩托罗拉",
  sony: "索尼", asus: "华硕", redmi: "Redmi", poco: "POCO", hmd: "HMD", nokia: "诺基亚", tcl: "TCL", hisense: "海信",
};

const PLATFORM_LABEL: Record<string, string> = {
  android: "Android", ios: "iOS", ipados: "iPadOS", windows: "Windows", macos: "macOS", linux: "Linux", harmonyos: "鸿蒙", ohos: "鸿蒙", web: "网页",
};

function brandName(b: string) {
  return BRAND_LABEL[b.trim().toLowerCase()] ?? b.trim();
}

function platformName(p?: string) {
  const k = (p ?? "").trim().toLowerCase();
  return PLATFORM_LABEL[k] ?? (p ?? "").trim();
}

export type Fp = Record<string, string>;

function fpOf(d?: EntityUse, node?: GraphNode): Fp {
  const out: Fp = {};
  const props = node?.props ?? {};
  for (const k of ["platform", "brand", "model", "os_version", "app_version", "screen", "locale", "timezone"]) {
    const v = d?.fingerprint?.[k] || str(props[k]);
    if (v) out[k] = v;
  }
  if (d?.fingerprint?.emulator === "true" || props.emulator === true) out.emulator = "true";
  if (d?.fingerprint?.rooted === "true" || props.rooted === true) out.rooted = "true";
  return out;
}

/** 「小米 24031PN0DC」 */
export function deviceTitle(fp: Fp): string {
  const brand = fp.brand ?? "";
  const model = fp.model ?? "";
  if (model) {
    if (!brand) return model;
    const b = brandName(brand);
    if (model.toLowerCase().startsWith(brand.toLowerCase())) {
      const rest = model.slice(brand.length).trim();
      return rest ? `${b} ${rest}` : b;
    }
    return `${b} ${model}`;
  }
  if (brand) return `${brandName(brand)} 设备`;
  const plat = platformName(fp.platform);
  return plat ? `${plat} 设备` : "";
}

/** 「Android 15」 */
export function deviceSystem(fp: Fp): string {
  const plat = platformName(fp.platform);
  const os = fp.os_version ?? "";
  if (!plat) return os;
  if (!os) return plat;
  return os.toLowerCase().includes(plat.toLowerCase()) ? os : `${plat} ${os}`;
}

/** 按平台选设备图标 */
export function DeviceIcon({ fp, className }: { fp: Fp; className?: string }) {
  const p = (fp.platform ?? "").toLowerCase();
  if (p === "ipados") return <Tablet className={className} />;
  if (p === "windows" || p === "macos" || p === "linux") return <Monitor className={className} />;
  if (p === "web") return <Globe className={className} />;
  return <Smartphone className={className} />;
}

/** 相似设备：「张三的小米 14」，缺名字时「用户 #123 的设备」 */
export function twinName(n: SimilarDevice) {
  const model = (n.model ?? "").trim();
  const who = (n.userName ?? "").trim();
  if (who) return `${who}的${model || "设备"}`;
  if (n.userId) return `用户 #${n.userId} 的${model || "设备"}`;
  return model || `设备 ${shortId(n.deviceId)}`;
}

// ── IP ──

const OPERATOR_LABEL: Record<string, string> = {
  chinanet: "中国电信", cmcc: "中国移动", unicom: "中国联通", cernet: "教育网", cstnet: "科技网", drpeng: "鹏博士",
};

/** IP 的网络类型（后端按地址判定，见风控 graph.NetKind） */
export function ipNetOf(use: EntityUse): IpNet | undefined {
  return use.net?.kind;
}

/** 「中国移动」，其余用属地库的运营商名，再没有给 ASN */
export function ipOperator(use: EntityUse) {
  return OPERATOR_LABEL[use.net?.operator ?? ""] || (use.isp ?? "").trim() || (use.asn ? `AS${use.asn}` : "");
}

export function ipPlace(use: EntityUse) {
  return placeText(use.country, use.province, use.city);
}

/** 网络类型徽标 */
export function NetBadge({ net }: { net?: IpNet }) {
  if (!net) return null;
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-md border px-1.5 py-0.5 text-[11px] leading-4">
      <span className="size-2 rounded-sm" style={{ background: NET_COLOR[net] }} />
      {NET_LABEL[net]}
    </span>
  );
}

// ── 查表：设备型号（指纹缺项时用关系图里的设备点补） ──

export interface Lookup {
  fingerprint: (id: string) => Fp;
  deviceLabel: (id: string) => string;
  deviceNode: (id: string) => GraphNode | undefined;
}

export function useLookup(data?: UserRiskProfile): Lookup {
  return useMemo(() => {
    const devices = new Map((data?.devices ?? []).map((d) => [d.value, d]));
    const nodes = new Map((data?.graph?.nodes ?? []).map((n) => [n.id, n]));
    const deviceNode = (id: string) => nodes.get(`d:${id}`);
    const fingerprint = (id: string) => fpOf(devices.get(id), deviceNode(id));
    const deviceLabel = (id: string) => deviceTitle(fingerprint(id)) || `设备 ${shortId(id)}`;
    return { fingerprint, deviceLabel, deviceNode };
  }, [data]);
}

// ── 老版本画像没有 names / ruleMeta 时才去读配置（与 risk-hooks 共用缓存键） ──

export function useFallbackRules(enabled: boolean) {
  const t = useAdminToken();
  return useQuery({ queryKey: [...RISK_KEYS.rules, ""], queryFn: () => listRules(t as string), enabled: !!t && enabled });
}

export function useFallbackModels(enabled: boolean) {
  const t = useAdminToken();
  return useQuery({ queryKey: RISK_KEYS.models, queryFn: () => listModels(t as string), enabled: !!t && enabled });
}

export function useFallbackMeta(enabled: boolean) {
  const t = useAdminToken();
  return useQuery({ queryKey: RISK_KEYS.meta, queryFn: () => getRiskMeta(t as string), enabled: !!t && enabled, staleTime: 10 * 60_000 });
}

// ── 展示原语 ──

export function Pill({ tone, children, title }: { tone: Tone; children: React.ReactNode; title?: string }) {
  return (
    <span title={title} className={cn("inline-flex shrink-0 items-center rounded-md px-1.5 py-0.5 text-[11px] leading-4 font-medium", TONE_SOFT[tone])}>
      {children}
    </span>
  );
}

export function ScoreChip({ score }: { score: number }) {
  return (
    <span className={cn("inline-flex shrink-0 items-baseline rounded-md px-1.5 py-0.5 text-xs font-medium tabular-nums", TONE_SOFT[scoreTone(score)])}>
      {score}
    </span>
  );
}

/** 相对时间，悬停给完整时间 */
export function When({ iso, className }: { iso?: string | null; className?: string }) {
  const w = when(iso);
  if (!w.relative) return null;
  return <time dateTime={iso ?? undefined} title={w.absolute} className={className}>{w.relative}</time>;
}

/** 一行灰色的补充信息，用「·」隔开 */
export function Meta({ parts, className }: { parts: Array<React.ReactNode | null | undefined | false>; className?: string }) {
  const items = parts.filter((p) => p !== null && p !== undefined && p !== false && p !== "");
  if (!items.length) return null;
  return (
    <div className={cn("flex min-w-0 flex-wrap items-center gap-x-1.5 text-xs leading-5 text-muted-foreground", className)}>
      {items.map((p, i) => (
        <span key={i} className="flex min-w-0 items-center gap-x-1.5">
          {i ? <span aria-hidden>·</span> : null}
          <span className="min-w-0 truncate">{p}</span>
        </span>
      ))}
    </div>
  );
}

export function useExpand(limit: number) {
  const [open, setOpen] = useState(false);
  return { open, toggle: () => setOpen((v) => !v), take: <T,>(rows: T[]) => (open ? rows : rows.slice(0, limit)), limit };
}

export function MoreButton({ total, shown, open, onToggle }: { total: number; shown: number; open: boolean; onToggle: () => void }) {
  if (total <= shown && !open) return null;
  return (
    <Button size="sm" variant="ghost" className="mt-2 h-8 w-full text-xs text-muted-foreground" onClick={onToggle}>
      <ChevronDown className={cn("size-3.5 transition-transform", open && "rotate-180")} />
      {open ? "收起" : `全部 ${total}`}
    </Button>
  );
}

export function RowsSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-3">
      {Array.from({ length: rows }).map((_, i) => (
        <div key={i} className="flex items-center gap-3">
          <Skeleton className="size-8 shrink-0 rounded-lg" />
          <div className="min-w-0 flex-1 space-y-1.5">
            <Skeleton className="h-4 rounded" style={{ width: `${70 - (i % 3) * 12}%` }} />
            <Skeleton className="h-3 w-1/2 rounded" />
          </div>
        </div>
      ))}
    </div>
  );
}

/** 空状态：只写「暂无 X」 */
export function Empty({ text }: { text: string }) {
  return <p className="py-8 text-center text-sm text-muted-foreground">{text}</p>;
}
