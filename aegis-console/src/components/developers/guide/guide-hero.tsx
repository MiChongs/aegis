"use client";

import Link from "next/link";
import { ArrowRight, CircleAlert, CircleCheck } from "lucide-react";
import { CodeBody, CodePanel, CopyIconButton } from "@/components/developers/guide/guide-code";
import { GUIDE_PHASES, LEVELS, STEP_NUMBERS } from "@/components/developers/guide/guide-content";
import { PLACEHOLDER_APP_KEY, useGuide } from "@/components/developers/guide/guide-context";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import type { SecurityLevel } from "@/lib/api/app-auth-protocol";
import { loginExchange } from "@/lib/integration-guide-snippets";
import { cn } from "@/lib/utils";

const METHOD_LABELS: Record<string, string> = {
  password: "密码",
  sms: "短信",
  oauth: "第三方",
  cardkey: "卡密"
};

export function methodNames(methods: string[]): string {
  return methods.map((method) => METHOD_LABELS[method] ?? method).join("、") || "无";
}

/** 安全等级分段控件，首屏与「选择安全等级」共用同一份状态 */
export function LevelSwitch({ className }: { className?: string }) {
  const { level, setLevel } = useGuide();
  return (
    <div role="group" aria-label="安全等级" className={cn("flex rounded-lg bg-foreground/[0.06] p-1", className)}>
      {LEVELS.map((item) => (
        <button
          key={item.level}
          type="button"
          aria-pressed={item.level === level}
          onClick={() => setLevel(item.level)}
          className={cn(
            "flex-1 rounded-md px-3 py-1.5 text-sm transition-colors",
            item.level === level
              ? "bg-card font-medium text-foreground shadow-sm"
              : "text-muted-foreground hover:text-foreground"
          )}
        >
          {item.title}
        </button>
      ))}
    </div>
  );
}

function ParameterForm() {
  const guide = useGuide();
  const { config } = guide;
  return (
    <div className="mt-8 max-w-lg space-y-4">
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void guide.probe();
        }}
      >
        <label htmlFor="guide-app-key" className="text-sm font-medium">
          App Key
        </label>
        <div className="mt-1.5 flex gap-2">
          <Input
            id="guide-app-key"
            value={guide.appKeyInput}
            placeholder={PLACEHOLDER_APP_KEY}
            autoComplete="off"
            spellCheck={false}
            aria-describedby="guide-app-key-hint"
            className="h-10 font-mono"
            onChange={(event) => guide.setAppKeyInput(event.target.value)}
          />
          <Button type="submit" className="h-10" disabled={guide.probing || !guide.appKeyInput.trim()}>
            {guide.probing ? <Spinner /> : null}
            读取配置
          </Button>
        </div>
        <div id="guide-app-key-hint" aria-live="polite" className="mt-2 text-[13px] leading-5 text-muted-foreground">
          {guide.probeError ? (
            <p className="flex items-start gap-1.5 text-destructive">
              <CircleAlert className="mt-0.5 size-4 shrink-0" />
              没有读到配置：{guide.probeError}
            </p>
          ) : config ? (
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <CircleCheck className="size-4 shrink-0 text-(--home-accent-ok)" />
              <span className="font-medium text-foreground">{config.app.name}</span>
              <Badge variant={config.app.status ? "success" : "danger"} size="sm">
                {config.app.status ? "运行中" : "已停用"}
              </Badge>
              <span>可用登录方式：{methodNames(config.auth.loginMethods)}</span>
            </div>
          ) : (
            "填写后，本页的示例会换成你的应用，安全等级也会按应用的设置切换。"
          )}
        </div>
      </form>
      <div>
        <p className="mb-1.5 text-sm font-medium">安全等级</p>
        <LevelSwitch />
      </div>
    </div>
  );
}

const LEVEL_CAPTION: Record<SecurityLevel, string> = {
  standard: "JSON 请求",
  signed: "多四个请求头",
  sealed: "请求体换成密文"
};

/** 登录请求与响应。随左侧的 App Key 与等级变化 */
function LoginExchange() {
  const { snippet, level } = useGuide();
  const exchange = loginExchange(snippet);
  return (
    <CodePanel>
      <div className="flex items-center justify-between gap-3 border-b py-1 pr-1.5 pl-4 text-[13px]">
        <span className="font-medium">登录请求</span>
        <span className="flex items-center gap-1 text-muted-foreground">
          {LEVEL_CAPTION[level]}
          <CopyIconButton value={`${exchange.request}\n\n${exchange.body}`} label="复制请求" />
        </span>
      </div>
      <CodeBody code={exchange.request} lang="http" className="pb-0 break-all whitespace-pre-wrap" />
      <CodeBody code={exchange.body} lang={level === "sealed" ? "text" : "json"} />
      <div className="flex items-center gap-2 border-y px-4 py-2.5 text-[13px]">
        <span className="font-medium">响应</span>
        <span className="font-mono text-xs text-(--home-accent-ok)">200</span>
        {level === "sealed" ? <span className="ml-auto text-muted-foreground">解密后</span> : null}
      </div>
      <CodeBody code={exchange.response} lang="json" />
    </CodePanel>
  );
}

export function GuideHero() {
  return (
    <header className="border-b">
      <div className="mx-auto grid w-full max-w-[1400px] items-center gap-x-14 gap-y-10 px-4 py-12 md:px-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)] lg:py-16">
        <div className="min-w-0">
          <h1 className="text-4xl font-semibold tracking-tight md:text-[2.75rem]">应用接入指南</h1>
          <p className="mt-4 max-w-[36em] text-base leading-7 text-muted-foreground">
            按顺序做完九步，你的应用就能注册、登录、保持登录状态，并调用会员、积分、支付等接口。先用标准档跑通第一次登录，需要签名或加密时再换档。
          </p>
          <ParameterForm />
        </div>
        <LoginExchange />
      </div>
    </header>
  );
}

/** 三个阶段和各自做完后的结果 */
export function GuideRoadmap() {
  return (
    <div className="mx-auto w-full max-w-[1400px] px-4 py-10 md:px-6">
      <div className="grid gap-x-10 gap-y-8 md:grid-cols-3">
        {GUIDE_PHASES.filter((phase) => phase.numbered).map((phase) => (
          <div key={phase.key} className="flex flex-col border-t-2 border-foreground pt-4">
            <h2 className="text-lg font-semibold">{phase.label}</h2>
            <p className="mt-1 text-sm leading-6 text-muted-foreground">{phase.outcome}</p>
            <ol className="mt-4 divide-y border-y">
              {phase.sections.map((section) => (
                <li key={section.id}>
                  <a
                    href={`#${section.id}`}
                    className="group flex items-center gap-3 py-2.5 text-sm transition-colors hover:text-(--home-accent)"
                  >
                    <span className="w-3 text-(--home-accent) tabular-nums">{STEP_NUMBERS[section.id]}</span>
                    {section.label}
                    <ArrowRight
                      aria-hidden
                      className="ml-auto size-3.5 text-muted-foreground transition-transform group-hover:translate-x-0.5"
                    />
                  </a>
                </li>
              ))}
            </ol>
          </div>
        ))}
      </div>
      <p className="mt-6 text-sm text-muted-foreground">
        Android、Java 和 Kotlin 项目可以直接用
        <a href="#sdk" className="mx-1 text-foreground underline underline-offset-4">
          官方 SDK
        </a>
        ，签名、加密和刷新令牌都已经写好。要查某个接口的参数，去
        <Link href="/developers/api" className="mx-1 text-foreground underline underline-offset-4">
          接口文档
        </Link>
        。
      </p>
    </div>
  );
}
