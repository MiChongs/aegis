"use client";

import { useMemo, useState } from "react";
import { Check, Copy } from "lucide-react";
import { useGuide } from "@/components/developers/guide/guide-context";
import { codeLanguage } from "@/lib/code-languages";
import { highlightCode } from "@/lib/highlight";
import type { Snippet } from "@/lib/integration-snippets";
import { cn } from "@/lib/utils";

export function CopyIconButton({ value, label = "复制" }: { value: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      aria-label={copied ? "已复制" : label}
      title={copied ? "已复制" : label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1600);
        } catch {
          // 剪贴板不可用（非安全上下文）时仍可手动选中复制
        }
      }}
      className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
    >
      {copied ? <Check className="size-3.5 text-(--home-accent-ok)" /> : <Copy className="size-3.5" />}
    </button>
  );
}

/** 代码面板外框。深浅两种主题下都是深底，正文与代码一眼分得开；令牌由 `.dark` 提供 */
export function CodePanel({ className, children }: { className?: string; children: React.ReactNode }) {
  return (
    <div className={cn("dark min-w-0 overflow-hidden rounded-xl border bg-card text-foreground", className)}>
      {children}
    </div>
  );
}

export function CodeBody({ code, lang, className }: { code: string; lang: string; className?: string }) {
  const html = useMemo(() => highlightCode(code, lang), [code, lang]);
  return (
    <pre
      tabIndex={0}
      className={cn("overflow-auto px-4 py-3.5 font-mono text-[12.5px] leading-[1.7]", className)}
    >
      {/* highlight.js 会转义输入，失败时走 escapeHtml 分支 */}
      <code className="hljs bg-transparent" dangerouslySetInnerHTML={{ __html: html }} />
    </pre>
  );
}

/** 带语言切换的示例。语言在全页共用，切一次，其余步骤一起切 */
export function GuideCode({
  title,
  snippets,
  className
}: {
  title: string;
  snippets: Snippet[];
  className?: string;
}) {
  const { lang, setLang } = useGuide();
  const active = snippets.find((item) => item.lang === lang) ?? snippets[0];
  if (!active) return null;

  return (
    <CodePanel className={className}>
      <div className="flex items-center justify-between gap-3 py-1 pr-1.5 pl-4">
        <span className="truncate text-[13px] font-medium">{title}</span>
        <CopyIconButton value={active.code} label="复制代码" />
      </div>
      {snippets.length > 1 ? (
        <div role="group" aria-label="示例语言" className="flex overflow-x-auto border-b px-2">
          {snippets.map((snippet) => {
            const meta = codeLanguage(snippet.lang);
            const Icon = meta.icon;
            const selected = snippet.lang === active.lang;
            return (
              <button
                key={snippet.lang}
                type="button"
                aria-pressed={selected}
                onClick={() => setLang(snippet.lang)}
                className={cn(
                  "-mb-px inline-flex shrink-0 items-center gap-1.5 border-b-2 px-2.5 py-2 text-xs transition-colors",
                  selected
                    ? "border-(--home-accent) text-foreground"
                    : "border-transparent text-muted-foreground hover:text-foreground"
                )}
              >
                <Icon className="size-3.5" color="currentColor" />
                {meta.label}
              </button>
            );
          })}
        </div>
      ) : (
        <div className="border-b" />
      )}
      <CodeBody code={active.code} lang={active.lang} className="max-h-[min(38rem,calc(100vh-10rem))]" />
    </CodePanel>
  );
}

/** 单段代码，没有语言切换（待签名字符串、响应样例） */
export function PlainCode({ title, code, lang = "text", className }: { title: string; code: string; lang?: string; className?: string }) {
  return (
    <CodePanel className={className}>
      <div className="flex items-center justify-between gap-3 border-b py-1 pr-1.5 pl-4">
        <span className="truncate text-[13px] font-medium">{title}</span>
        <CopyIconButton value={code} label="复制代码" />
      </div>
      <CodeBody code={code} lang={lang} className="max-h-[min(34rem,calc(100vh-10rem))]" />
    </CodePanel>
  );
}
