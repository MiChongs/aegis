import type { SecurityLevel } from "@/lib/api/app-auth-protocol";
import type { Snippet, SnippetContext } from "@/lib/integration-snippets";

/**
 * 接入指南（/developers）各步骤的示例代码。
 *
 * 登录、注册、短信、第三方与 SDK 的示例在 `integration-snippets.ts`，与控制台「接入」页共用；
 * 这里只放指南独有的步骤：读配置、验证码、登录结果分支、令牌刷新、业务调用、错误处理与服务端接口。
 * TypeScript 的几段是连着写的，后一段会用到前一段定义的 `BASE`、`APP_KEY`、`tokens` 与 `call`。
 */

const appUrl = ({ baseUrl, appKey }: SnippetContext) => `${baseUrl}/api/v1/apps/${appKey}`;

export function configSnippets(context: SnippetContext): Snippet[] {
  const { baseUrl, appKey } = context;
  return [
    {
      lang: "curl",
      code: `curl "${appUrl(context)}/config"`
    },
    {
      lang: "typescript",
      code: `const BASE = "${baseUrl}";
const APP_KEY = "${appKey}";

// 服务端时间减本地时间，单位秒。签名档和加密档的时间戳要加上它
export let clockOffset = 0;

export async function loadConfig() {
  const res = await fetch(\`\${BASE}/api/v1/apps/\${APP_KEY}/config\`);
  const { code, message, data } = await res.json();
  if (code !== 200) throw new Error(message);

  clockOffset = data.serverTime.unix - Math.floor(Date.now() / 1000);
  return data;
}

const config = await loadConfig();
config.auth.loginMethods;        // 登录页显示哪些入口
config.auth.registrationSchema;  // 注册表单有哪些字段
config.auth.oauthProviders;      // 显示哪些第三方登录按钮
config.security.level;           // 请求要不要签名、加密`
    },
    {
      lang: "python",
      code: `import time
import requests

BASE = "${baseUrl}"
APP_KEY = "${appKey}"

def load_config() -> tuple[dict, int]:
    envelope = requests.get(f"{BASE}/api/v1/apps/{APP_KEY}/config", timeout=10).json()
    if envelope["code"] != 200:
        raise RuntimeError(envelope["message"])

    config = envelope["data"]
    # 服务端时间减本地时间，签名档和加密档的时间戳要加上它
    clock_offset = config["serverTime"]["unix"] - int(time.time())
    return config, clock_offset`
    },
    {
      lang: "kotlin",
      code: `val client = AegisClient.builder("${baseUrl}", "${appKey}").build()

// SDK 会缓存配置，并自动校准时钟
val config = client.config()

config.auth.registrationSchema   // 注册表单有哪些字段
config.auth.oauthProviders       // 显示哪些第三方登录按钮`
    }
  ];
}

export function configResponse(appKey: string): string {
  return `{
  "code": 200,
  "message": "获取成功",
  "data": {
    "protocolVersion": "aegis-app-v1",
    "app": { "key": "${appKey}", "name": "示例应用", "status": true },
    "auth": {
      "identifiers": ["username", "email", "phone"],
      "loginMethods": ["password", "sms", "oauth"],
      "registerMethods": ["password", "sms"],
      "registrationSchema": [
        { "name": "account",  "type": "text",     "required": true,  "mutable": false, "label": "账号" },
        { "name": "password", "type": "password", "required": true,  "mutable": true,  "label": "密码" },
        { "name": "nickname", "type": "text",     "required": false, "mutable": true,  "label": "昵称" }
      ],
      "captcha": { "login": true, "register": false, "sms": true, "recovery": true },
      "autoLoginAfterRegister": true,
      "registerEnabled": true,
      "loginEnabled": true,
      "oauthProviders": [
        { "provider": "wechat", "displayName": "微信", "allowLogin": true, "allowBind": true, "sortOrder": 1 }
      ]
    },
    "security": { "level": "standard", "appKeyHeader": "X-Aegis-App-Key" },
    "serverTime": { "unix": 1767225600, "iso": "2026-01-01T00:00:00Z" },
    "limits": { "maxRequestBytes": 8388608, "maxUploadBytes": 33554432, "clockSkewSeconds": 300 },
    "endpoints": { "login": "/api/v1/apps/${appKey}/auth/login" }
  }
}`;
}

export function captchaSnippets(context: SnippetContext): Snippet[] {
  const url = appUrl(context);
  return [
    {
      lang: "curl",
      code: `# 1. 取图。purpose 可填 login、register、reset_password
curl -X POST "${url}/captcha" \\
  -H "Content-Type: application/json" \\
  -d '{"purpose":"login"}'

# 返回 captchaId 和 imageData，imageData 可以直接放进 <img src>

# 2. 登录时带上 captchaId 和用户填写的答案
curl -X POST "${url}/auth/login" \\
  -H "Content-Type: application/json" \\
  -d '{
    "account": "alice",
    "password": "secret",
    "captchaId": "<captchaId>",
    "captchaAnswer": "<用户填写的答案>"
  }'`
    },
    {
      lang: "typescript",
      code: `export async function fetchCaptcha(purpose: "login" | "register" | "reset_password") {
  const res = await fetch(\`\${BASE}/api/v1/apps/\${APP_KEY}/captcha\`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ purpose })
  });
  const { code, message, data } = await res.json();
  if (code !== 200) throw new Error(message);
  return data; // { captchaId, type, imageData, expiresAt, ... }
}

// 只在需要时显示验证码
if (config.auth.captcha.login) {
  const captcha = await fetchCaptcha("login");
  image.src = captcha.imageData;
}

// 登录请求体里加上 captchaId 和 captchaAnswer。
// 每张图只能用一次，答错后重新取一张`
    }
  ];
}

export function loginResultSnippets(): Snippet[] {
  return [
    {
      lang: "typescript",
      code: `// result 是登录接口返回的 data
export function handleLogin(result: LoginResult) {
  // 要动态码或恢复码。提交到 /auth/2fa/verify，返回结构与登录相同
  if (result.requiresSecondFactor) {
    return show("second-factor", result.challenge);
  }
  // 设备数已满，让用户选下线哪台。提交到 /auth/device-limit/resolve
  if (result.deviceLimit) {
    return show("pick-device", result.deviceLimit);
  }
  // 第三方账号还没关联用户，让用户选「快速注册」或「绑定已有账号」
  if (result.oauthLink) {
    return show("link-account", result.oauthLink);
  }

  // 走到这里才有令牌
  tokens.save(result.accessToken, result.refreshToken);

  if (result.passwordChangeRequired) return show("change-password");
  return show("home");
}`
    },
    {
      lang: "kotlin",
      code: `fun handleLogin(session: AegisSession) {
    val link = session.oauthLink
    val limit = session.deviceLimit
    when {
        // 要动态码或恢复码：auth.verifySecondFactor(challengeId, code)
        session.requiresSecondFactor -> showSecondFactor(session.challenge!!)
        // 设备数已满：auth.resolveDeviceLimit(ticket, deviceKeys)
        limit != null -> showDevicePicker(limit)
        // 第三方账号还没关联用户：快速注册或绑定已有账号
        link != null -> showLinkChoice(link)
        // 令牌由 SDK 存进 tokenStore，这里只管跳转
        session.passwordChangeRequired -> goToChangePassword()
        session.isAuthenticated -> goHome()
    }
}`
    },
    {
      lang: "json",
      code: `// 正常登录
{
  "accessToken": "…",
  "refreshToken": "…",
  "expiresAt": "2026-01-02T00:00:00Z",
  "refreshExpiresAt": "2026-01-31T00:00:00Z",
  "tokenType": "Bearer",
  "userId": 4820175936204817,
  "account": "alice"
}

// 需要二次认证，此时没有令牌
{
  "requiresSecondFactor": true,
  "authenticationState": "second_factor_required",
  "challenge": {
    "challengeId": "…",
    "methods": ["totp", "recovery_code"],
    "expiresAt": "2026-01-01T00:05:00Z"
  }
}`
    }
  ];
}

export function tokenSnippets(context: SnippetContext): Snippet[] {
  const url = appUrl(context);
  return [
    {
      lang: "typescript",
      code: `export class AegisError extends Error {
  constructor(readonly code: number, message: string) {
    super(message);
  }
}

async function send(path: string, init: RequestInit = {}) {
  const headers = new Headers(init.headers);
  const access = tokens.access();
  if (access) headers.set("Authorization", \`Bearer \${access}\`);
  const res = await fetch(\`\${BASE}/api/v1/apps/\${APP_KEY}\${path}\`, { ...init, headers });
  return res.json() as Promise<{ code: number; message: string; data: any }>;
}

// 多个请求同时过期时，只刷新一次，其余的等它的结果
let renewing: Promise<boolean> | null = null;

function renew() {
  renewing ??= doRenew().finally(() => { renewing = null; });
  return renewing;
}

async function doRenew(): Promise<boolean> {
  const refreshToken = tokens.refresh();
  if (!refreshToken) return false;

  const res = await fetch(\`\${BASE}/api/v1/apps/\${APP_KEY}/auth/refresh\`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ refreshToken })
  });
  const { code, message, data } = await res.json();
  if (code === 200) {
    // 刷新令牌每次都会换新，两个都要存
    tokens.save(data.accessToken, data.refreshToken);
    return true;
  }
  // 登录已经失效，清掉令牌回登录页
  if ([40102, 40103, 40104, 40105, 40130, 40131].includes(code)) {
    tokens.clear();
    goToLogin();
  }
  // 其他错误（如 50320）保留令牌，稍后再试
  throw new AegisError(code, message);
}

// 业务代码只用这一个函数
export async function call(path: string, init?: RequestInit) {
  let res = await send(path, init);
  if (res.code === 40100 && (await renew())) res = await send(path, init);
  if (res.code !== 200) throw new AegisError(res.code, res.message);
  return res.data;
}`
    },
    {
      lang: "kotlin",
      code: `// SDK 会自动刷新令牌并重发请求，只需要提供存储和两个回调
val client = AegisClient.builder("${context.baseUrl}", "${context.appKey}")
    .tokenStore(PrefsTokenStore(context))      // 默认存在内存里，重启就丢
    .onSessionExpired { goToLogin() }          // 登录过期或被吊销
    .onSignedOut { error ->                    // 被挤下线，或设备被移除
        showToast(error.message)
        goToLogin()
    }
    .build()

class PrefsTokenStore(context: Context) : AegisTokenStore {
    private val prefs = EncryptedSharedPreferences.create(/* ... */)
    override fun accessToken() = prefs.getString("access", null)
    override fun refreshToken() = prefs.getString("refresh", null)
    override fun save(accessToken: String, refreshToken: String) =
        prefs.edit().putString("access", accessToken).putString("refresh", refreshToken).apply()
    override fun clear() = prefs.edit().clear().apply()
}`
    },
    {
      lang: "curl",
      code: `# 换一对新令牌，旧的刷新令牌随即作废
curl -X POST "${url}/auth/refresh" \\
  -H "Content-Type: application/json" \\
  -d '{"refreshToken":"<refreshToken>"}'

# 退出登录
curl -X POST "${url}/auth/logout" \\
  -H "Authorization: Bearer <accessToken>"`
    }
  ];
}

export function businessSnippets(context: SnippetContext): Snippet[] {
  const url = appUrl(context);
  return [
    {
      lang: "curl",
      code: `# 当前用户
curl "${url}/me" \\
  -H "Authorization: Bearer <accessToken>"

# 签到
curl -X POST "${url}/signin" \\
  -H "Authorization: Bearer <accessToken>"

# 上传文件
curl -X POST "${url}/storage/upload" \\
  -H "Authorization: Bearer <accessToken>" \\
  -F "file=@./photo.jpg"`
    },
    {
      lang: "typescript",
      code: `const me = await call("/me");
const vip = await call("/vip/status");
await call("/signin", { method: "POST" });

// 上传用 FormData，不要自己设置 Content-Type
const form = new FormData();
form.append("file", file);
await call("/storage/upload", { method: "POST", body: form });`
    },
    {
      lang: "kotlin",
      code: `val profile = client.me.profile()
val points = client.engagement.pointsOverview()
client.engagement.signIn()

client.me.uploadAvatar(File(path))`
    }
  ];
}

export function errorSnippets(): Snippet[] {
  return [
    {
      lang: "typescript",
      code: `const WRAPPING_ERRORS = new Set([
  40071, 40072, 40074, 40077, 40078, 40084,
  40174, 40175, 40176, 40970, 42670
]);

try {
  await call("/signin", { method: "POST" });
} catch (error) {
  if (!(error instanceof AegisError)) {
    showRetry();                 // 没连上服务器
  } else if (WRAPPING_ERRORS.has(error.code)) {
    report(error);               // 请求格式不对，要改代码
  } else {
    showToast(error.message);    // 其余的直接把 message 显示给用户
  }
}`
    },
    {
      lang: "kotlin",
      code: `try {
    client.engagement.signIn()
} catch (error: AegisException) {
    when (error.kind) {
        AegisException.Kind.BUSINESS -> showToast(error.message)   // 直接显示给用户
        AegisException.Kind.AUTH -> goToLogin()
        AegisException.Kind.NETWORK -> showRetry()
        AegisException.Kind.TRANSPORT -> report(error.hint)        // 请求格式不对，要改代码
    }
}`
    },
    {
      lang: "json",
      code: `// message 可以直接显示给用户，程序判断只看 code
{
  "code": 40101,
  "message": "账号或密码错误"
}`
    }
  ];
}

export function vipVerifySnippets({ baseUrl, appKey }: SnippetContext): Snippet[] {
  const url = `${baseUrl}/api/apps/${appKey}/vip/verify`;
  return [
    {
      lang: "curl",
      code: `curl -X POST "${url}" \\
  -H "Content-Type: application/json" \\
  -H "X-Aegis-Function-Key: $AEGIS_FUNCTION_KEY" \\
  -d '{"accessToken":"<用户的 accessToken>","feature":"export"}'`
    },
    {
      lang: "typescript",
      code: `// 运行在你的服务端
export async function canUse(accessToken: string, feature: string) {
  const res = await fetch("${url}", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "X-Aegis-Function-Key": process.env.AEGIS_FUNCTION_KEY!
    },
    body: JSON.stringify({ accessToken, feature })
  });
  const { code, message, data } = await res.json();
  // 40100 是令牌过期，让客户端刷新后重试，不要当成「不是会员」
  if (code !== 200) throw new Error(message);
  return data.granted as boolean;
}`
    },
    {
      lang: "python",
      code: `import os
import requests

def can_use(access_token: str, feature: str) -> bool:
    envelope = requests.post(
        "${url}",
        headers={"X-Aegis-Function-Key": os.environ["AEGIS_FUNCTION_KEY"]},
        json={"accessToken": access_token, "feature": feature},
        timeout=10,
    ).json()
    # 40100 是令牌过期，让客户端刷新后重试，不要当成「不是会员」
    if envelope["code"] != 200:
        raise RuntimeError(envelope["message"])
    return envelope["data"]["granted"]`
    }
  ];
}

export function functionSnippets({ baseUrl, appKey }: SnippetContext): Snippet[] {
  const url = `${baseUrl}/api/apps/${appKey}/functions`;
  return [
    {
      lang: "curl",
      code: `# 查看能调用的函数和它们的入参
curl "${url}" \\
  -H "Authorization: Bearer <accessToken>"

# 调用。eventId 相同的请求只执行一次，重试时沿用同一个
curl -X POST "${url}/<函数名>/invoke" \\
  -H "Content-Type: application/json" \\
  -H "Authorization: Bearer <accessToken>" \\
  -d '{
    "eventId": "4ed57288-55bd-4625-9c70-88989f95ec0b",
    "input": { "points": 1200 }
  }'

# 从你的服务端调用时，把 Authorization 换成函数密钥：
#   -H "X-Aegis-Function-Key: $AEGIS_FUNCTION_KEY"`
    },
    {
      lang: "typescript",
      code: `export async function invoke(name: string, input: unknown, eventId = crypto.randomUUID()) {
  const res = await fetch(\`${url}/\${name}/invoke\`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Authorization: \`Bearer \${tokens.access()}\`
    },
    // 网络超时后重试时传入同一个 eventId，不会重复执行
    body: JSON.stringify({ eventId, input })
  });
  const { code, message, data } = await res.json();
  if (code !== 200) throw new Error(message);
  return data;
}`
    }
  ];
}

/** 首屏右侧的登录请求：随 App Key 与安全等级变化，让人先看到要发出去的是什么 */
export function loginExchange({ baseUrl, appKey, level }: SnippetContext & { level: SecurityLevel }) {
  const host = baseUrl.replace(/^https?:\/\//, "") || "api.example.com";
  const signed = [
    `X-Aegis-App-Key: ${appKey}`,
    "X-Aegis-Timestamp: 1767225600",
    "X-Aegis-Nonce: 7Jm0cQ4x…",
    "X-Aegis-Signature: v2=9f2c41ab…"
  ];
  const headers =
    level === "standard"
      ? ["Content-Type: application/json"]
      : level === "signed"
        ? ["Content-Type: application/json", ...signed]
        : [
            "Content-Type: application/octet-stream",
            "X-Aegis-Protocol: aegis-transport-v2",
            "X-Aegis-Key-Id: atk_5f0c…",
            "X-Aegis-Client-Key: pR3v…",
            ...signed
          ];
  const body =
    level === "sealed" ? "hV8mZk2w1QxT…（加密后的请求体）" : '{ "account": "alice", "password": "secret" }';

  return {
    request: [`POST /api/v1/apps/${appKey}/auth/login HTTP/1.1`, `Host: ${host}`, ...headers].join("\n"),
    body,
    response: `{
  "code": 200,
  "message": "登录成功",
  "data": {
    "accessToken": "…",
    "refreshToken": "…",
    "expiresAt": "2026-01-02T00:00:00Z"
  }
}`
  };
}
