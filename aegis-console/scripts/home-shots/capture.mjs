// 首页截图：无头 Chrome 打开本地控制台，拦截 /api/* 返回示意数据（mocks.mjs），
// 按 shots.json 截取各页浅色、深色两张，写入 public/home/。
//
// 用法（先在本目录外 `bun run dev` 起控制台）：
//   node scripts/home-shots/capture.mjs [--log]
// --log 打印每页请求过的接口，补示意数据时用。
// Chrome 路径默认 Windows 安装位置，可用环境变量 CHROME_PATH 指定。
// 工具脚本出错即终止，不做回退。
import { spawn } from "node:child_process";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";
import resolveMock from "./mocks.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const consoleRoot = resolve(here, "../..");
const LOG = process.argv.includes("--log");
const config = JSON.parse(readFileSync(join(here, "shots.json"), "utf8"));
const outDir = join(consoleRoot, "public/home");
const profile = join(consoleRoot, "node_modules/.cache/home-shots-profile");
const CHROME = process.env.CHROME_PATH || "C:/Program Files/Google/Chrome/Application/chrome.exe";
const PORT = 9333;

rmSync(profile, { recursive: true, force: true });
mkdirSync(outDir, { recursive: true });

const chrome = spawn(
  CHROME,
  [
    "--headless=new",
    `--remote-debugging-port=${PORT}`,
    `--user-data-dir=${profile}`,
    "--no-first-run",
    "--hide-scrollbars",
    "--font-render-hinting=none",
    // 概览页的地球是 WebGL，无头模式下用软件渲染
    "--enable-unsafe-swiftshader",
    "--use-angle=swiftshader",
    "--ignore-gpu-blocklist",
    "about:blank",
  ],
  { stdio: "ignore" }
);
chrome.on("error", (error) => {
  throw error;
});

async function devtoolsJson(path) {
  for (let i = 0; i < 50; i++) {
    try {
      const res = await fetch(`http://127.0.0.1:${PORT}${path}`);
      if (res.ok) return res.json();
    } catch {
      // Chrome 还没起来，继续等
    }
    await sleep(200);
  }
  throw new Error("chrome devtools not reachable");
}

const page = (await devtoolsJson("/json/list")).find((t) => t.type === "page");
const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((ok, fail) => {
  ws.onopen = ok;
  ws.onerror = fail;
});

let seq = 0;
const pending = new Map();
const listeners = [];
ws.onmessage = (event) => {
  const msg = JSON.parse(event.data);
  if (msg.id && pending.has(msg.id)) {
    const { ok, fail } = pending.get(msg.id);
    pending.delete(msg.id);
    msg.error ? fail(new Error(JSON.stringify(msg.error))) : ok(msg.result);
  } else if (msg.method) {
    for (const fn of listeners) fn(msg);
  }
};
const send = (method, params = {}) =>
  new Promise((ok, fail) => {
    const id = ++seq;
    pending.set(id, { ok, fail });
    ws.send(JSON.stringify({ id, method, params }));
  });

const errors = [];
const requested = new Map();
listeners.push(async (msg) => {
  if (msg.method === "Fetch.requestPaused") {
    const { requestId, request } = msg.params;
    const url = new URL(request.url);
    const key = `${request.method} ${url.pathname}`;
    requested.set(key, (requested.get(key) ?? 0) + 1);
    const body = request.postData ? JSON.parse(request.postData) : null;
    // 未登记的接口返回空数据，页面按空状态渲染
    const payload = resolveMock({ method: request.method, path: url.pathname, query: url.searchParams, body }) ?? {
      code: 200,
      message: "ok",
      data: null,
    };
    await send("Fetch.fulfillRequest", {
      requestId,
      responseCode: 200,
      responseHeaders: [{ name: "Content-Type", value: "application/json; charset=utf-8" }],
      body: Buffer.from(JSON.stringify(payload)).toString("base64"),
    });
  } else if (msg.method === "Runtime.exceptionThrown") {
    errors.push(msg.params.exceptionDetails?.exception?.description ?? msg.params.exceptionDetails?.text);
  }
});

await send("Page.enable");
await send("Runtime.enable");
await send("Fetch.enable", { patterns: [{ urlPattern: `${config.origin}/api/*`, requestStage: "Request" }] });

for (const shot of config.shots) {
  for (const theme of ["light", "dark"]) {
    errors.length = 0;
    requested.clear();
    await send("Emulation.setDeviceMetricsOverride", {
      width: config.width,
      height: config.height,
      deviceScaleFactor: config.scale,
      mobile: false,
    });
    await send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: theme }] });
    // 登录态、主题与首启引导标记在页面脚本运行前写入
    const boot = await send("Page.addScriptToEvaluateOnNewDocument", {
      source: `
        localStorage.setItem("aegis-console-auth", ${JSON.stringify(JSON.stringify(config.auth))});
        localStorage.setItem("theme", ${JSON.stringify(theme)});
        localStorage.setItem("aegis.intro.shown", "1");
      `,
    });
    await send("Page.navigate", { url: `${config.origin}${shot.path}` });
    await sleep(shot.wait ?? 8000);
    if (shot.script) {
      await send("Runtime.evaluate", { expression: shot.script, awaitPromise: true });
      await sleep(shot.afterScript ?? 1500);
    }
    const result = await send("Page.captureScreenshot", { format: config.format, quality: config.quality });
    const file = join(outDir, `${shot.name}-${theme}.${config.format}`);
    writeFileSync(file, Buffer.from(result.data, "base64"));
    await send("Page.removeScriptToEvaluateOnNewDocument", { identifier: boot.identifier });
    console.log(`${file}`);
    if (LOG) for (const [k, n] of requested) console.log(`  ${k}${n > 1 ? ` x${n}` : ""}`);
    if (errors.length) {
      ws.close();
      chrome.kill();
      throw new Error(`${shot.name}-${theme}: ${String(errors[0]).split("\n")[0]}`);
    }
  }
}

ws.close();
chrome.kill();
