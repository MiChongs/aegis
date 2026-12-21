import * as THREE from "three/webgpu";
import { resolveGlobeLevel } from "./globe-level-store";
import type { GlobeLevel } from "./globe-quality";
import { isSoftwareGpu } from "./globe-quality";

/**
 * 建立地球的渲染器，优先使用独立显卡：
 *   1. WebGPU，按高性能请求适配器；软件模拟的适配器不用
 *   2. WebGL2，同样按高性能请求
 * 两者共用同一份着色器（TSL）。都不可用时返回 null，页面照常显示，只是没有地球。
 *
 * 实际使用的接口与显卡写在根节点的 `data-globe-renderer`，便于排查。
 */

export type GlobeRenderer = {
  renderer: THREE.WebGPURenderer;
  backend: "webgpu" | "webgl2";
  level: GlobeLevel;
  maxTextureSize: number;
  dispose: () => void;
};

const POWER_PREFERENCE = "high-performance";

/** 建一个临时的 WebGL2 上下文读出显卡名称与贴图上限 */
function probeWebGL() {
  const gl = document.createElement("canvas").getContext("webgl2", { powerPreference: POWER_PREFERENCE });
  if (!gl) return null;
  const info = gl.getExtension("WEBGL_debug_renderer_info");
  const name = String(gl.getParameter(info ? info.UNMASKED_RENDERER_WEBGL : gl.RENDERER) ?? "");
  const maxTextureSize = Number(gl.getParameter(gl.MAX_TEXTURE_SIZE));
  gl.getExtension("WEBGL_lose_context")?.loseContext();
  return { name, maxTextureSize };
}

async function openWebGPU() {
  const gpu = navigator.gpu as GPU | undefined;
  const adapter = await gpu?.requestAdapter({ powerPreference: POWER_PREFERENCE });
  if (!adapter) return null;
  const { info } = adapter;
  let name = [info.vendor, info.architecture, info.description].filter(Boolean).join(" ");
  if (info.isFallbackAdapter || isSoftwareGpu(name)) return null;
  // 适配器只给出厂商与架构；这两家之外还要型号才分得清新旧与核显，从同一厂商的 WebGL 名称里补
  if (!/nvidia|apple/i.test(name)) {
    const probed = probeWebGL()?.name ?? "";
    if (info.vendor && probed.toLowerCase().includes(info.vendor.toLowerCase())) name = `${name} ${probed}`;
  }
  const core = "core-features-and-limits" as GPUFeatureName;
  const device = await adapter.requestDevice({ requiredFeatures: adapter.features.has(core) ? [core] : [] });
  return { device, name };
}

function configure(renderer: THREE.WebGPURenderer) {
  renderer.setClearColor(0x000000, 0);
  // 色调映射与色彩空间在着色器里完成，渲染器直接写画布
  renderer.toneMapping = THREE.NoToneMapping;
  renderer.outputColorSpace = THREE.LinearSRGBColorSpace;
}

/** 运行中丢失设备（驱动重置、显卡切换）时调用 `onLost`；主动释放不算 */
export async function createGlobeRenderer(onLost: () => void, allowWebGPU = true): Promise<GlobeRenderer | null> {
  let released = false;
  const watch = (renderer: THREE.WebGPURenderer) => {
    const report = renderer.onDeviceLost;
    renderer.onDeviceLost = (info) => {
      if (released) return;
      report.call(renderer, info);
      onLost();
    };
  };

  if (allowWebGPU) {
    let device: GPUDevice | null = null;
    try {
      const opened = await openWebGPU();
      if (opened) {
        const gpuDevice = (device = opened.device);
        const level = resolveGlobeLevel("webgpu", opened.name);
        const renderer = new THREE.WebGPURenderer({ device: gpuDevice, alpha: true, antialias: level < 2 });
        configure(renderer);
        watch(renderer);
        await renderer.init();
        return {
          renderer,
          backend: "webgpu",
          level,
          maxTextureSize: gpuDevice.limits.maxTextureDimension2D,
          dispose: () => {
            released = true;
            void renderer.dispose().finally(() => gpuDevice.destroy());
          }
        };
      }
    } catch {
      device?.destroy(); // 驱动不完整时会走到这里，改用 WebGL2
    }
  }

  try {
    const probed = probeWebGL();
    if (!probed) return null;
    const level = resolveGlobeLevel("webgl2", probed.name);
    const canvas = document.createElement("canvas");
    // three 自己建上下文时不传 powerPreference，这里建好再交给它
    const context = canvas.getContext("webgl2", {
      alpha: true,
      depth: true,
      stencil: false,
      premultipliedAlpha: true,
      antialias: level < 2,
      powerPreference: POWER_PREFERENCE
    });
    if (!context) return null;
    const renderer = new THREE.WebGPURenderer({ canvas, context, forceWebGL: true, alpha: true, antialias: level < 2 });
    configure(renderer);
    watch(renderer);
    await renderer.init();
    return {
      renderer,
      backend: "webgl2",
      level,
      maxTextureSize: probed.maxTextureSize,
      dispose: () => {
        released = true;
        void renderer.dispose().finally(() => context.getExtension("WEBGL_lose_context")?.loseContext());
      }
    };
  } catch {
    return null;
  }
}
