// 接口登记表：按「方法 + 路径」匹配示意数据
const ok = (data) => ({ code: 200, message: "ok", data });

const routes = [];

export function route(method, pattern, handler) {
  routes.push({ method, pattern, handler });
}

export function resolve(req) {
  for (const r of routes) {
    if (r.method !== "*" && r.method !== req.method) continue;
    const match = typeof r.pattern === "string" ? req.path === r.pattern : r.pattern.exec(req.path);
    if (!match) continue;
    const out = typeof r.handler === "function" ? r.handler(req, match) : r.handler;
    return out && typeof out === "object" && !Array.isArray(out) && "code" in out ? out : ok(out);
  }
  return undefined;
}
