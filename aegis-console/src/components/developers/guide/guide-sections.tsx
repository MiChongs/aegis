"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { ArrowRight, Check, Search, X } from "lucide-react";
import { CopyIconButton, GuideCode, PlainCode } from "@/components/developers/guide/guide-code";
import {
  CANONICAL,
  CLIENT_KINDS,
  CONSOLE_SETUP,
  ENDPOINT_GROUPS,
  ERROR_GROUPS,
  EXTRA_FLOWS,
  LAUNCH_CHECKLIST,
  LEVELS,
  LOGIN_RESULTS,
  PARAMETERS,
  SCENARIO_NOTES,
  SEALED_AAD,
  SELFTEST_STEPS,
  SESSION_RULES
} from "@/components/developers/guide/guide-content";
import { useGuide } from "@/components/developers/guide/guide-context";
import { methodNames } from "@/components/developers/guide/guide-hero";
import { Code, DefinitionRows, GuideStep, Note, SubSection } from "@/components/developers/guide/guide-layout";
import { MethodText } from "@/components/developers/method-badge";
import { ArchitectureLayers, CapabilityCatalog, FaqList } from "@/components/developers/platform-reference";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  businessSnippets,
  captchaSnippets,
  configResponse,
  configSnippets,
  errorSnippets,
  functionSnippets,
  loginResultSnippets,
  tokenSnippets,
  vipVerifySnippets
} from "@/lib/integration-guide-snippets";
import { buildEnvSnippet, buildScenarios } from "@/lib/integration-snippets";
import { cn } from "@/lib/utils";

const textLink = "text-foreground underline underline-offset-4";

/* ───────────── 准备 ───────────── */

export function PrepareStep() {
  const { snippet } = useGuide();
  return (
    <GuideStep
      id="prepare"
      title="准备参数"
      lead="接入只需要两个值：服务地址和 App Key。用签名档或加密档时，再加一个 App Secret。"
      aside={
        <>
          <PlainCode title=".env" lang="bash" code={buildEnvSnippet(snippet)} />
          <p className="text-sm leading-6 text-muted-foreground">
            内容随页首选择的等级变化。有 App Secret 时，这个文件只能放在服务端，也不要提交到代码仓库。
          </p>
        </>
      }
    >
      <DefinitionRows
        rows={PARAMETERS.map((item) => ({
          term: item.name,
          detail: (
            <>
              {item.what}
              <br />
              {item.where}
            </>
          )
        }))}
      />
      <SubSection title="请管理员先设置好">
        <ul className="space-y-2.5">
          {CONSOLE_SETUP.map((item) => (
            <li key={item.title}>
              <span className="font-medium text-foreground">{item.title}。</span>
              {item.detail}
            </li>
          ))}
        </ul>
      </SubSection>
      <SubSection title="地址怎么拼">
        <p>用户端接口都在同一个前缀下，后文只写后半段路径：</p>
        <div className="flex items-center rounded-lg border bg-card pr-1 pl-3">
          <code className="min-w-0 flex-1 py-2 font-mono text-[13px] break-all text-foreground">
            {snippet.baseUrl}/api/v1/apps/{snippet.appKey}
          </code>
          <CopyIconButton value={`${snippet.baseUrl}/api/v1/apps/${snippet.appKey}`} label="复制地址" />
        </div>
      </SubSection>
    </GuideStep>
  );
}

export function LevelStep() {
  const { level, setLevel, snippet, config } = useGuide();
  const [kindKey, setKindKey] = useState<string | null>(null);
  const kind = CLIENT_KINDS.find((item) => item.key === kindKey);
  const login = useMemo(() => buildScenarios(snippet)[0], [snippet]);

  return (
    <GuideStep
      id="levels"
      title="选择安全等级"
      lead="等级由管理员为应用设置，客户端照着做。三档的路径、参数和返回内容都一样，换档只改发请求的那一层代码。"
      aside={
        <GuideCode
          title={`登录，${LEVELS.find((item) => item.level === level)?.title}档`}
          snippets={login.snippets}
        />
      }
    >
      <SubSection title="请求从哪里发出">
        <div className="flex flex-wrap gap-2">
          {CLIENT_KINDS.map((item) => (
            <button
              key={item.key}
              type="button"
              aria-pressed={item.key === kindKey}
              onClick={() => {
                setKindKey(item.key);
                setLevel(item.level);
              }}
              className={cn(
                "inline-flex items-center gap-2 rounded-lg border px-3 py-2 text-sm text-foreground transition-colors",
                item.key === kindKey ? "border-(--home-accent) bg-(--home-accent)/10" : "hover:bg-foreground/[0.05]"
              )}
            >
              <item.icon className="size-4" />
              {item.label}
            </button>
          ))}
        </div>
        <p aria-live="polite">{kind ? kind.reason : "选一项，看看该用哪一档。"}</p>
      </SubSection>

      <div role="group" aria-label="安全等级" className="divide-y overflow-hidden rounded-xl border">
        {LEVELS.map((item) => {
          const active = item.level === level;
          return (
            <button
              key={item.level}
              type="button"
              aria-pressed={active}
              onClick={() => setLevel(item.level)}
              className={cn(
                "flex w-full gap-3 px-4 py-3.5 text-left transition-colors",
                active ? "bg-foreground/[0.06]" : "hover:bg-foreground/[0.03]"
              )}
            >
              <item.icon
                aria-hidden
                className={cn("mt-0.5 size-4 shrink-0", active ? "text-(--home-accent)" : "text-muted-foreground")}
              />
              <span className="min-w-0 flex-1">
                <span className="flex flex-wrap items-baseline gap-x-2 text-sm font-medium">
                  {item.title}
                  <span className="font-mono text-xs font-normal text-muted-foreground">{item.level}</span>
                  {config?.security.level === item.level ? (
                    <span className="text-xs font-normal text-(--home-accent)">当前应用</span>
                  ) : null}
                </span>
                <span className="mt-1 block text-sm leading-6 text-muted-foreground">{item.work}</span>
                <span className="block text-sm leading-6 text-muted-foreground">适合：{item.fit}</span>
              </span>
              {active ? <Check aria-hidden className="mt-0.5 size-4 shrink-0" /> : null}
            </button>
          );
        })}
      </div>

      {level === "standard" ? (
        <Note>
          标准档不需要密钥。请求头里可以带 <Code>X-Aegis-App-Key</Code>，带了就要和路径里的一致。
        </Note>
      ) : (
        <>
          <SubSection title="签名怎么算">
            <ol className="list-decimal space-y-1.5 pl-5">
              <li>按下面的顺序拼出待签名字符串，用换行符分隔，末尾不加换行。</li>
              <li>用 App Secret 对它做 HMAC-SHA256，结果转成十六进制小写。</li>
              <li>
                前面加上 <Code>v2=</Code>，放进请求头 <Code>X-Aegis-Signature</Code>。
              </li>
            </ol>
            <PlainCode title="待签名字符串" code={CANONICAL} />
            <p>没有 query 时，那一行也要留着。请求体为空时，填空内容的 SHA-256。</p>
          </SubSection>
          {level === "sealed" ? (
            <SubSection title="加密怎么做">
              <ol className="list-decimal space-y-1.5 pl-5">
                <li>
                  每个请求生成一对新的 X25519 密钥，和配置里 <Code>activeKeyId</Code> 对应的公钥算出共享密钥。
                </li>
                <li>
                  用 HKDF-SHA256 派生 32 字节密钥。盐是 <Code>{"SHA-256(\"{appKey}:{keyId}\")"}</Code>，info 是下面的 AAD。
                </li>
                <li>用 XChaCha20-Poly1305 加密请求体，再转成不带 padding 的 base64url。</li>
                <li>对密文签名。请求头和 AAD 里的时间戳、nonce 必须是同一个值。</li>
              </ol>
              <PlainCode title="请求 AAD" code={SEALED_AAD} />
              <p>
                GET 和 DELETE 没有请求体，把 query 加密后放进 <Code>?_payload=</Code>，没有参数时也要带。上传文件时加密整个
                multipart 内容，原来的类型写进 <Code>X-Aegis-Plain-Content-Type</Code>。
              </p>
            </SubSection>
          ) : null}
          <Note tone="warning">
            App Secret 只能放在你自己的服务端。写进网页或安装包，就等于公开了。
          </Note>
        </>
      )}
    </GuideStep>
  );
}

function captchaSummary(captcha: { login: boolean; register: boolean; sms: boolean }): string {
  const names = [captcha.login && "登录", captcha.register && "注册", captcha.sms && "发短信"].filter(Boolean);
  return names.length ? `${names.join("、")}时需要` : "都不需要";
}

export function ConfigStep() {
  const { snippet, config } = useGuide();
  const rows = [
    {
      field: "auth.loginMethods",
      use: "登录页显示哪些入口。",
      live: config ? methodNames(config.auth.loginMethods) : null
    },
    {
      field: "auth.registrationSchema",
      use: "注册表单有哪些字段，哪些必填。",
      live: config
        ? config.auth.registrationSchema.map((field) => field.label || field.name).join("、") || "无"
        : null
    },
    {
      field: "auth.captcha",
      use: "登录、注册、发短信、找回密码前要不要图形验证码。",
      live: config ? captchaSummary(config.auth.captcha) : null
    },
    {
      field: "auth.oauthProviders",
      use: "显示哪些第三方登录按钮。没启用时是空数组。",
      live: config ? config.auth.oauthProviders.map((item) => item.displayName).join("、") || "无" : null
    },
    {
      field: "security",
      use: "当前安全等级，以及签名和加密要用的参数。",
      live: config ? LEVELS.find((item) => item.level === config.security.level)?.title : null
    },
    { field: "serverTime", use: "服务端时间，用来校准本地时钟。", live: null },
    { field: "endpoints", use: "各接口的完整路径，可以直接使用。", live: null }
  ];
  return (
    <GuideStep
      id="config"
      title="读取应用配置"
      lead={
        <>
          应用启动时先调 <Code>GET /config</Code>。它不用登录，任何等级下都不用签名或加密，结果可以缓存 60 秒。
        </>
      }
      aside={
        <>
          <GuideCode title="读取配置" snippets={configSnippets(snippet)} />
          <PlainCode title="响应节选" lang="json" code={configResponse(snippet.appKey)} />
        </>
      }
    >
      <DefinitionRows
        rows={rows.map((row) => ({
          term: <span className="font-mono text-[13px]">{row.field}</span>,
          detail: (
            <>
              {row.use}
              {row.live ? <span className="block text-foreground">当前应用：{row.live}</span> : null}
            </>
          )
        }))}
      />
      <SubSection title="登录页按配置显示">
        <p>登录方式、注册字段和第三方按钮都从这里读，不要写死。管理员改了设置，客户端不用重新发版。</p>
      </SubSection>
      <SubSection title="校准时间">
        <p>
          签名档和加密档只接受 5 分钟以内的时间偏差，用户手动改过手机时间就会一直登录失败。读到配置后，用服务端时间减去本地时间，之后的时间戳都加上这个差值。
        </p>
      </SubSection>
    </GuideStep>
  );
}

/* ───────────── 跑通登录 ───────────── */

export function SignInStep() {
  const { snippet, level } = useGuide();
  const [scenarioId, setScenarioId] = useState("login");
  const scenarios = useMemo(
    () => buildScenarios({ ...snippet, level: "standard" }).filter((item) => SCENARIO_NOTES[item.id]),
    [snippet]
  );
  const captcha = scenarioId === "captcha";
  const scenario = scenarios.find((item) => item.id === scenarioId) ?? scenarios[0];
  const options = [
    ...scenarios.map((item) => ({ id: item.id, title: SCENARIO_NOTES[item.id].title, points: SCENARIO_NOTES[item.id].points })),
    {
      id: "captcha",
      title: "图形验证码",
      points: [
        "配置里要求时，先调 /captcha 取图，再把答案和登录请求一起提交。",
        "登录时返回 40015，也按同样的方法处理。",
        "短信登录可能要两张图：发短信用一张，登录再用一张。"
      ]
    }
  ];

  return (
    <GuideStep
      id="samples"
      title="注册与登录"
      lead="先跑通密码登录，再按应用开启的方式加其他入口。几种方式登录成功后返回的内容一样。"
      aside={
        <GuideCode
          title={captcha ? "图形验证码" : SCENARIO_NOTES[scenario.id].title}
          snippets={captcha ? captchaSnippets(snippet) : scenario.snippets}
        />
      }
    >
      <div role="group" aria-label="登录方式" className="divide-y border-y">
        {options.map((item) => {
          const active = item.id === scenarioId;
          return (
            <div key={item.id}>
              <button
                type="button"
                aria-expanded={active}
                onClick={() => setScenarioId(item.id)}
                className={cn(
                  "flex w-full items-center gap-2 py-3 text-left text-sm font-medium transition-colors",
                  active ? "text-foreground" : "text-muted-foreground hover:text-foreground"
                )}
              >
                {item.title}
                <ArrowRight
                  aria-hidden
                  className={cn("ml-auto size-4", active ? "text-(--home-accent)" : "text-muted-foreground/60")}
                />
              </button>
              {active ? (
                <ul className="list-disc space-y-1.5 pb-4 pl-5 text-sm leading-6 text-muted-foreground">
                  {item.points.map((point) => (
                    <li key={point}>{point}</li>
                  ))}
                </ul>
              ) : null}
            </div>
          );
        })}
      </div>
      <SubSection title="返回格式">
        <p>
          所有接口都返回 <Code>{"{ code, message, data }"}</Code>。<Code>code</Code> 为 200 表示成功，内容在{" "}
          <Code>data</Code> 里。
        </p>
      </SubSection>
      {level !== "standard" ? (
        <Note>
          这里的示例按标准档写。你选的是{LEVELS.find((item) => item.level === level)?.title}档，发送前要套上
          <a href="#levels" className={cn(textLink, "mx-1")}>
            第 2 步
          </a>
          的签名{level === "sealed" ? "和加密" : ""}代码。
        </Note>
      ) : null}
    </GuideStep>
  );
}

export function LoginResultStep() {
  return (
    <GuideStep
      id="result"
      title="处理登录结果"
      lead="登录接口返回 200，不代表用户已经登录。有几种情况还要用户再操作一步，这时返回里没有令牌。"
      aside={<GuideCode title="按返回内容决定下一步" snippets={loginResultSnippets()} />}
    >
      <DefinitionRows
        rows={LOGIN_RESULTS.map((item) => ({
          term: (
            <span className="flex flex-wrap items-baseline justify-between gap-x-3">
              <span className="font-mono text-[13px]">{item.field}</span>
              <span className={cn("text-xs font-normal", item.token ? "text-(--home-accent-ok)" : "text-(--home-accent)")}>
                {item.token ? "有令牌" : "没有令牌"}
              </span>
            </span>
          ),
          detail: (
            <>
              <span className="text-foreground">{item.when}。</span>
              {item.todo}
            </>
          )
        }))}
      />
    </GuideStep>
  );
}

export function SessionStep() {
  const { snippet, level } = useGuide();
  return (
    <GuideStep
      id="session"
      title="保存和刷新令牌"
      lead={
        <>
          访问令牌放进请求头 <Code>Authorization: Bearer</Code>。它过期后，用刷新令牌换一对新的，用户不用重新登录。
        </>
      }
      aside={<GuideCode title="自动刷新并重发" snippets={tokenSnippets(snippet)} />}
    >
      <DefinitionRows rows={SESSION_RULES.map((item) => ({ term: item.title, detail: item.detail }))} />
      <SubSection title="退出登录">
        <p>
          调 <Code>POST /auth/logout</Code>，然后清掉本地令牌。请求失败时也要清，不能让用户退不出去。
        </p>
      </SubSection>
      {level !== "standard" ? (
        <Note>
          示例里的 <Code>send</Code> 和刷新请求也要签名{level === "sealed" ? "、加密" : ""}，只需要改发请求的地方。
        </Note>
      ) : null}
    </GuideStep>
  );
}

/* ───────────── 接业务并上线 ───────────── */

export function ReferenceStep() {
  const { snippet } = useGuide();
  return (
    <GuideStep
      id="reference"
      title="调用业务接口"
      lead="登录后，其余接口的调法都一样：同一个前缀，带上访问令牌。下面是最常用的一部分。"
      aside={
        <>
          <GuideCode title="带令牌调用" snippets={businessSnippets(snippet)} />
          <Button asChild variant="outline">
            <Link href="/developers/api">
              查看全部接口
              <ArrowRight />
            </Link>
          </Button>
        </>
      }
    >
      {ENDPOINT_GROUPS.map((group) => (
        <div key={group.label}>
          <h3 className="text-[15px] font-semibold">{group.label}</h3>
          <ul className="mt-2 divide-y border-y">
            {group.items.map((item) => (
              <li key={`${item.method} ${item.path}`} className="flex items-baseline gap-2 py-2 text-sm">
                <MethodText method={item.method} />
                <code className="min-w-0 font-mono text-[13px] break-all">{item.path}</code>
                <span className="ml-auto shrink-0 text-muted-foreground">{item.note}</span>
              </li>
            ))}
          </ul>
        </div>
      ))}
      <Note>
        上传文件用 <Code>multipart/form-data</Code>，默认最大 32 MB。其他请求默认最大 8 MB。应用的实际上限在配置的{" "}
        <Code>limits</Code> 里。
      </Note>
    </GuideStep>
  );
}

function ErrorTable() {
  const [keyword, setKeyword] = useState("");
  const [groupKey, setGroupKey] = useState(ERROR_GROUPS[0].key);
  const query = keyword.trim();
  // 搜索时跨全部分组查；「40102 到 40105」这类区间要能用 40103 搜到
  const groups = query
    ? ERROR_GROUPS.map((group) => ({ ...group, rows: group.rows.filter((row) => matchesError(row, query)) })).filter(
        (group) => group.rows.length
      )
    : ERROR_GROUPS.filter((group) => group.key === groupKey);

  return (
    <div className="mt-10">
      <div className="flex flex-wrap items-center gap-3">
        <div role="group" aria-label="错误分类" className="flex max-w-full overflow-x-auto rounded-lg bg-foreground/[0.06] p-1">
          {ERROR_GROUPS.map((group) => {
            const active = !query && group.key === groupKey;
            return (
              <button
                key={group.key}
                type="button"
                aria-pressed={active}
                onClick={() => {
                  setGroupKey(group.key);
                  setKeyword("");
                }}
                className={cn(
                  "shrink-0 rounded-md px-3 py-1.5 text-sm transition-colors",
                  active ? "bg-card font-medium shadow-sm" : "text-muted-foreground hover:text-foreground"
                )}
              >
                {group.label}
              </button>
            );
          })}
        </div>
        <div className="relative w-full sm:ml-auto sm:w-60">
          <Search aria-hidden className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={keyword}
            onChange={(event) => setKeyword(event.target.value)}
            placeholder="搜索错误码或关键词"
            aria-label="搜索错误码或关键词"
            className="pr-9 pl-9"
          />
          {keyword ? (
            <button
              type="button"
              aria-label="清空搜索"
              onClick={() => setKeyword("")}
              className="absolute top-1/2 right-1.5 inline-flex size-7 -translate-y-1/2 items-center justify-center text-muted-foreground hover:text-foreground"
            >
              <X className="size-4" />
            </button>
          ) : null}
        </div>
      </div>

      {groups.length === 0 ? (
        <p className="mt-5 rounded-xl border border-dashed px-4 py-10 text-center text-sm text-muted-foreground">
          这里没有收录「{query}」。完整的错误码在配置接口返回的 errors 里。
        </p>
      ) : null}

      {groups.map((group) => (
        <div key={group.key} className="mt-5">
          <p className="text-sm text-muted-foreground">
            {query ? <span className="font-medium text-foreground">{group.label}：</span> : null}
            {group.summary}
          </p>
          <dl className="mt-3 divide-y border-y">
            {group.rows.map((row) => (
              <div
                key={row.code}
                className="grid gap-x-6 gap-y-1 py-3 text-sm leading-6 md:grid-cols-[9rem_minmax(0,1fr)_minmax(0,1.4fr)]"
              >
                <dt className="font-mono text-[13px] font-medium">{row.code}</dt>
                <dd>{row.meaning}</dd>
                <dd className="text-muted-foreground">{row.fix}</dd>
              </div>
            ))}
          </dl>
        </div>
      ))}
    </div>
  );
}

function matchesError(row: { code: string; meaning: string; fix: string }, query: string): boolean {
  if (`${row.code} ${row.meaning} ${row.fix}`.toLowerCase().includes(query.toLowerCase())) return true;
  const range = row.code.match(/^(\d+) 到 (\d+)$/);
  const code = Number(query);
  return Boolean(range && code >= Number(range[1]) && code <= Number(range[2]));
}

export function ErrorStep() {
  return (
    <GuideStep
      id="errors"
      title="处理错误"
      lead={
        <>
          程序判断只看 <Code>code</Code>，不要看 HTTP 状态码。密码输错和签名算错可能都是 400，处理方法完全不同。
        </>
      }
      aside={<GuideCode title="按错误码处理" snippets={errorSnippets()} />}
      footer={<ErrorTable />}
    >
      <SubSection title="显示给用户的文字">
        <p>
          <Code>message</Code> 是写给用户看的，可以直接显示，不用自己再翻译一遍。
        </p>
      </SubSection>
      <SubSection title="能不能重试">
        <ul className="list-disc space-y-1.5 pl-5">
          <li>断网、超时和 50320 可以稍后重试。</li>
          <li>40071 先校准时间，40074 先重新读取配置，然后各重试一次。</li>
          <li>重试时要换新的 nonce，重新签名。</li>
          <li>其他错误不要自动重试。</li>
        </ul>
      </SubSection>
      <SubSection title="完整的错误码">
        <p>
          下面只列常见的。配置接口返回的 <Code>errors</Code> 里有完整列表，<Code>recovery</Code> 说明重试前要做什么，
          <Code>hint</Code> 是给开发者的排查提示。
        </p>
      </SubSection>
    </GuideStep>
  );
}

export function LaunchStep() {
  const { level } = useGuide();
  const checklist = LAUNCH_CHECKLIST.filter((item) => !item.levels || item.levels.includes(level));
  return (
    <GuideStep
      id="launch"
      title="自检与上线"
      lead="先让服务端自检，确认应用设置没有问题，再检查自己的客户端。"
      aside={
        <div className="rounded-xl border p-5">
          <h3 className="text-[15px] font-semibold">上线前逐项确认</h3>
          <ul className="mt-3 divide-y">
            {checklist.map((item) => (
              <li key={item.title}>
                <label className="flex cursor-pointer gap-3 py-3">
                  <input type="checkbox" className="peer mt-1 size-4 shrink-0 accent-(--home-accent)" />
                  <span className="min-w-0 text-sm leading-6 peer-checked:opacity-50">
                    <span className="font-medium">{item.title}</span>
                    <span className="block text-muted-foreground">{item.detail}</span>
                  </span>
                </label>
              </li>
            ))}
          </ul>
        </div>
      }
    >
      <SubSection title="运行接入自检">
        <p>
          请管理员打开控制台，进入应用的「接入」页，点「运行自检」。服务端会按应用当前的等级依次执行：
        </p>
        <ol className="grid gap-x-6 gap-y-2 text-foreground sm:grid-cols-2">
          {SELFTEST_STEPS.map((step, index) => (
            <li key={step} className="flex gap-2">
              <span className="w-3 text-(--home-accent) tabular-nums">{index + 1}</span>
              {step}
            </li>
          ))}
        </ol>
        <p>没通过的那一步会写明原因和修改方法。自检用随机账号，不会创建用户，也不会改数据。</p>
      </SubSection>
      <SubSection title="自检通过，客户端还是报错">
        <p>
          自检用的是服务端自己的实现，通过说明应用设置没有问题。这时把客户端拼出的待签名字符串打印出来，和
          <a href="#levels" className={cn(textLink, "mx-1")}>
            第 2 步
          </a>
          的格式逐行对比。最常见的是少了 query 那一行，或末尾多了换行。
        </p>
      </SubSection>
    </GuideStep>
  );
}

/* ───────────── 按需接入 ───────────── */

export function SdkSection() {
  const { snippet } = useGuide();
  const sdk = useMemo(() => buildScenarios(snippet).find((item) => item.id === "sdk"), [snippet]);
  return (
    <GuideStep
      id="sdk"
      title="官方 SDK"
      lead="支持 Kotlin 和 Java，Android 与服务端用同一个包。用了它，第 2、3、6 步不用自己写。"
      aside={<GuideCode title="安装与使用" snippets={sdk?.snippets ?? []} />}
    >
      <SubSection title="SDK 已经处理好的事">
        <ul className="list-disc space-y-1.5 pl-5">
          <li>三档安全等级的签名和加密。</li>
          <li>时间校准，以及加密公钥更换后的重试。</li>
          <li>令牌过期后自动刷新，并重发原来的请求。</li>
          <li>错误分成四类，每类对应一种处理方法。</li>
        </ul>
      </SubSection>
      <SubSection title="你还要写的">
        <ul className="list-disc space-y-1.5 pl-5">
          <li>令牌存储。默认存在内存里，重启应用就要重新登录。</li>
          <li>登录过期和被挤下线时，回到登录页。</li>
          <li>二次认证、选择设备等页面。</li>
        </ul>
      </SubSection>
      <Note>所有方法都是同步的。在 Android 上要放到后台线程或协程里调用。</Note>
    </GuideStep>
  );
}

export function MembershipSection() {
  const { snippet } = useGuide();
  return (
    <GuideStep
      id="membership"
      title="服务端校验会员"
      lead="你的服务端要判断用户是不是会员时，用这个接口，不要相信客户端传来的结果。"
      aside={<GuideCode title="校验会员" snippets={vipVerifySnippets(snippet)} />}
    >
      <DefinitionRows
        rows={[
          {
            term: "函数密钥",
            detail: "在控制台「远程函数」的「调用密钥」里创建，以 afk_ 开头，只能放在服务端。"
          },
          { term: "accessToken", detail: "用户登录后的访问令牌。客户端请求你的接口时带上，你原样转发。" },
          {
            term: "feature",
            detail: "功能标识，例如 export。留空时只判断是不是会员。填了没登记的标识会返回 40486。"
          },
          { term: "granted", detail: "是否放行，只看返回里的这个字段。" }
        ]}
      />
      <Note tone="warning">
        返回 40100 是令牌过期，返回 40372 是令牌属于别的应用，都不等于「不是会员」。前一种让客户端刷新令牌再试。
      </Note>
    </GuideStep>
  );
}

export function FunctionSection() {
  const { snippet } = useGuide();
  return (
    <GuideStep
      id="functions"
      title="远程函数"
      lead="平台没有的接口，可以自己写一段 JavaScript 放到服务端运行。脚本能读写用户的积分、会员等数据，范围由管理员勾选的能力决定。"
      aside={<GuideCode title="调用函数" snippets={functionSnippets(snippet)} />}
    >
      <SubSection title="从编写到调用">
        <ol className="list-decimal space-y-1.5 pl-5">
          <li>在控制台「远程函数」里新建函数，勾选需要的能力。</li>
          <li>写好脚本后试跑。试跑会读真实数据，但不会真的写入。</li>
          <li>发布版本。发布前会检查语法和缺少的能力。</li>
          <li>客户端带用户的访问令牌调用，服务端带函数密钥调用。</li>
        </ol>
      </SubSection>
      <SubSection title="避免重复执行">
        <p>
          每次操作生成一个 <Code>eventId</Code>。网络超时后重试时沿用它，已经成功的操作会直接返回上次的结果。
        </p>
      </SubSection>
    </GuideStep>
  );
}

export function FlowSection() {
  return (
    <GuideStep id="flows" title="找回密码与扫码登录" lead="这两个流程要按顺序调用多个接口。">
      <div className="grid gap-x-10 gap-y-10 md:grid-cols-2">
        {EXTRA_FLOWS.map((flow) => (
          <div key={flow.title} className="min-w-0">
            <h3 className="text-lg font-semibold">{flow.title}</h3>
            <p className="mt-1.5 text-sm leading-6 text-muted-foreground">{flow.intro}</p>
            <ol className="mt-4">
              {flow.steps.map((step, index) => (
                <li key={step.path} className="relative flex gap-3 pb-5 last:pb-0">
                  {index < flow.steps.length - 1 ? (
                    <span aria-hidden className="absolute top-6 bottom-0 left-3 w-px bg-border" />
                  ) : null}
                  <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-full border bg-background text-xs tabular-nums">
                    {index + 1}
                  </span>
                  <div className="min-w-0">
                    <code className="font-mono text-[13px] break-all">{step.path}</code>
                    <p className="mt-0.5 text-sm leading-6 text-muted-foreground">{step.text}</p>
                  </div>
                </li>
              ))}
            </ol>
            <p className="mt-4 text-sm leading-6 text-muted-foreground">{flow.note}</p>
          </div>
        ))}
      </div>
    </GuideStep>
  );
}

/* ───────────── 平台说明 ───────────── */

export function AboutSections() {
  return (
    <>
      <GuideStep id="capabilities" title="能力清单" lead="平台提供的主要功能，按使用场景分为六组。">
        <CapabilityCatalog />
      </GuideStep>
      <GuideStep
        id="architecture"
        title="架构分层"
        lead="一个请求从上到下经过五层。权限统一在业务层检查，从控制台、SDK 还是远程函数进来都一样。"
      >
        <ArchitectureLayers />
      </GuideStep>
      <GuideStep id="faq" title="常见问题">
        <FaqList />
      </GuideStep>
    </>
  );
}
