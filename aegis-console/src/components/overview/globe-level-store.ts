import { initialLevel, isSoftwareGpu, type GlobeLevel } from "./globe-quality";

/**
 * 当前设备的地球画质档位。登录页与概览的两颗地球共用，调低后存到本机，七天内再次访问直接从这一档开始；
 * 换了显卡或渲染接口（WebGPU、WebGL2）时重新判定。
 * 根节点同步 `data-globe-level`，globals.css 据此在低档关掉登录卡片的背景模糊。
 */
const STORAGE_KEY = "aegis_globe_level";
const MAX_AGE_MS = 7 * 86_400_000;

let current: GlobeLevel | null = null;
/** 判定时的渲染接口与显卡名称 */
let currentGpu = "";

export function currentGlobeLevel() {
  return current;
}

export function setGlobeLevel(level: GlobeLevel, persist = false) {
  current = level;
  document.documentElement.dataset.globeLevel = String(level);
  if (!persist) return;
  try {
    // 静态档只在本次访问内有效：没有显卡加速的设备每次都会重新判定出来，其余设备下次仍从低档试起
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ level: Math.min(level, 2), at: Date.now(), gpu: currentGpu }));
  } catch {
    // 存储不可用时只在本次访问内有效
  }
}

function storedLevel(renderer: string): GlobeLevel | null {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? "null") as { level?: unknown; at?: unknown; gpu?: unknown } | null;
    const { level, at, gpu } = raw ?? {};
    if (gpu !== renderer) return null;
    if (typeof at !== "number" || Date.now() - at > MAX_AGE_MS) return null;
    return level === 0 || level === 1 || level === 2 ? level : null;
  } catch {
    return null;
  }
}

/** 软件模拟一律静态；其余以本机记录优先，没有记录时按显卡名称、内存、核心数估计 */
export function resolveGlobeLevel(backend: "webgpu" | "webgl2", gpu: string): GlobeLevel {
  const renderer = `${backend}: ${gpu}`;
  if (current !== null && currentGpu === renderer) return current;
  currentGpu = renderer;
  document.documentElement.dataset.globeRenderer = renderer;
  const device = navigator as Navigator & { deviceMemory?: number; connection?: { saveData?: boolean } };
  const level =
    (isSoftwareGpu(gpu) ? null : storedLevel(renderer)) ??
    initialLevel({
      gpu,
      memory: device.deviceMemory,
      cores: device.hardwareConcurrency,
      mobile: window.matchMedia("(pointer: coarse)").matches,
      saveData: Boolean(device.connection?.saveData)
    });
  setGlobeLevel(level);
  return level;
}
