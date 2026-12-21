"use client";

import { memo, useEffect, useRef, type RefObject } from "react";
import * as THREE from "three";
import { browserZoneLocation } from "@/lib/geo/browser-zone-location";
import { cn } from "@/lib/utils";
import { currentGlobeLevel, resolveGlobeLevel, setGlobeLevel } from "./globe-level-store";
import { FrameGovernor, GLOBE_PROFILES, pixelRatioFor, textureTierFor, type GlobeLevel, type TextureTier } from "./globe-quality";
import {
  ATMOSPHERE_RADIUS,
  CLOUD_RADIUS,
  atmosphereFragment,
  cloudFragment,
  globeVertex,
  surfaceFragment
} from "./hero-globe-shaders";

/*
 * 写实地球，概览首屏与登录页共用。
 *
 * 在一个 effect 里手动建 WebGLRenderer，用原生 requestAnimationFrame 驱动，帧循环完全由这里掌控。
 * 画面分三层（着色器见 hero-globe-shaders.ts）：
 *   地表  Blue Marble 影像 + 真实海拔算出的地形明暗、海面倒影、Black Marble 城市灯光
 *   云层  独立的一层球壳，有自身明暗，并在地表投影
 *   大气  瑞利与米氏单次散射，蓝色边缘、晨昏线的橙红都由它算出
 *
 * 贴图由 scripts/build-earth-textures.py 生成，有 2K、4K、8K 三档，按地球在画面上的像素密度与画质档位选取：
 * 先用小的显示，入场后在后台逐张换大。云图与夜景只传单通道。
 *
 * 画质分四档（globe-quality.ts）：起始档按显卡、内存与核心数估计，之后按实际帧间隔自动下调。
 * 动画走自己的时钟，单帧最多推进 66 毫秒：掉帧时动作变慢，不会跳过去。
 *
 * 光照有两种：`solar` 按当前 UTC 时刻的太阳直射点，晨昏线随时间推进；
 * `cinematic` 固定从画面右上方低角度打光，任何时刻打开都同时看到白昼、晨昏线与城市灯光。
 */

const DEG = Math.PI / 180;
const TEXTURE_BASE = "/textures/earth";

/** 经纬度 → 单位球坐标。经度 0 朝 +z（相机方向），北极朝 +y。 */
function toVector(latRad: number, lngRad: number, radius = 1, target = new THREE.Vector3()) {
  const cos = Math.cos(latRad);
  return target.set(cos * Math.sin(lngRad) * radius, Math.sin(latRad) * radius, cos * Math.cos(lngRad) * radius);
}

/** 太阳直射点（弧度）。赤纬与时差用常见近似式，误差在一度以内。 */
function subsolarPoint(date: Date) {
  const startOfYear = Date.UTC(date.getUTCFullYear(), 0, 0);
  const dayOfYear = (date.getTime() - startOfYear) / 86_400_000;
  const declination = -23.44 * Math.cos(((2 * Math.PI) / 365) * (dayOfYear + 10));
  const b = ((2 * Math.PI) / 364) * (dayOfYear - 81);
  const equationOfTime = 9.87 * Math.sin(2 * b) - 7.53 * Math.cos(b) - 1.5 * Math.sin(b);
  const utcHours = date.getUTCHours() + date.getUTCMinutes() / 60 + date.getUTCSeconds() / 3600;
  let lng = (12 - utcHours - equationOfTime / 60) * 15;
  lng = ((((lng + 180) % 360) + 360) % 360) - 180;
  return { lat: declination * DEG, lng: lng * DEG };
}

/** 浏览器时区的中央经线（弧度）。 */
function localZoneLongitude(date: Date) {
  return (-date.getTimezoneOffset() / 60) * 15 * DEG;
}

/** 电影光照的太阳方向（世界坐标，镜头在 +z）：右上方略靠后，晨昏线斜穿画面 */
const CINEMATIC_SUN = new THREE.Vector3(0.8, 0.46, -0.24).normalize();
const SUN_POWER = 9.5;

/** 后台线程解码贴图；不支持 createImageBitmap 的浏览器退回 TextureLoader。 */
function createTextureLoader() {
  if (typeof createImageBitmap === "function") {
    const loader = new THREE.ImageBitmapLoader();
    loader.setOptions({ imageOrientation: "flipY", premultiplyAlpha: "none" });
    return async (url: string) => {
      const bitmap = await loader.loadAsync(url);
      const texture = new THREE.Texture(bitmap);
      texture.flipY = false;
      texture.needsUpdate = true;
      return texture;
    };
  }
  const loader = new THREE.TextureLoader();
  return (url: string) => loader.loadAsync(url);
}

type TextureKind = "color" | "data" | "single";

/** `single` 只上传红色通道（R8），显存是 RGBA 的四分之一 */
async function loadTexture(load: (url: string) => Promise<THREE.Texture>, file: string, kind: TextureKind, anisotropy: number) {
  const texture = await load(`${TEXTURE_BASE}/${file}`);
  texture.colorSpace = kind === "color" ? THREE.SRGBColorSpace : THREE.NoColorSpace;
  if (kind === "single") texture.format = THREE.RedFormat;
  texture.anisotropy = anisotropy;
  texture.wrapS = THREE.RepeatWrapping;
  return texture;
}

/** 单帧最多推进的动画时间 */
const MAX_STEP = 66;

/**
 * 地球在画布里的取景：球心落在画布的哪个比例位置（0–1），镜头离球心多远（地球半径为 1）。
 * 偏离中心用 `camera.setViewOffset` 平移投影，不移动地球本身，光照与自转都不受影响。
 * `tilt` 是绕水平轴的前倾（弧度，越大越俯视北半球），`lift` 是球心的上下偏移，默认为概览首屏的姿态。
 */
export type GlobeFraming = { centerX: number; centerY: number; distance: number; tilt?: number; lift?: number };

const REST_TILT = 0.3;
const REST_LIFT = -0.12;

/** 概览首屏的默认取景：居中，镜头距离 4.15 */
const DEFAULT_FRAMING: GlobeFraming = { centerX: 0.5, centerY: 0.5, distance: 4.15 };

/** 俯冲终点的镜头距离：离地面约 0.5 个地球半径。再低 4K 贴图就开始发糊，后半段交给页面过渡里的放大 */
const FLIGHT_END_DISTANCE = 1.5;

/** 地球在视口里的位置：球心（client 坐标，像素）与投影半径（像素） */
export type GlobeGeometry = { x: number; y: number; radius: number };

export type GlobeController = {
  /**
   * 转向目标经纬度并俯冲降落。前段把目标转到正面、球心移回画面中央、镜头拉近；后段加速下降。
   * 期间指针偏转与自转摆动暂停，落地后停在终点姿态。
   */
  flyTo: (target: { lat: number; lng: number }, durationMs: number) => Promise<void>;
  /**
   * 从当前姿态缩小并移到视口里的指定圆心与半径，姿态回到默认（本地时区经线朝前、北半球前倾）。
   * 用于进站：俯冲后的地球归位到概览地球所在处，两者光照相同（都按真实太阳位置），叠合后再交接。
   * 投影半径按对数插值，缩小的速度看起来是匀的；结束后停在终点。
   */
  settleTo: (target: GlobeGeometry, durationMs: number) => Promise<void>;
};

const lerp = (from: number, to: number, t: number) => from + (to - from) * t;
const easeInOutCubic = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
const easeInCubic = (t: number) => t * t * t;
/** 角度差归一到 (-π, π]，转向时走近路 */
const shortestAngle = (angle: number) => Math.atan2(Math.sin(angle), Math.cos(angle));

export const HeroGlobe = memo(function HeroGlobe({
  theme,
  reducedMotion,
  onReady,
  onCosmos,
  framing = DEFAULT_FRAMING,
  skipIntro = false,
  orbit: showOrbit = true,
  lighting = "solar",
  onGeometry,
  controllerRef,
  className
}: {
  theme: "dark" | "light";
  reducedMotion: boolean;
  onReady?: () => void;
  /** 对着地球连续做缩小手势时触发（彩蛋） */
  onCosmos?: () => void;
  /** 取景，默认居中（概览首屏） */
  framing?: GlobeFraming;
  /** 贴图到位即完整显示，不播淡入与拉近（登录进站时概览地球用） */
  skipIntro?: boolean;
  /**
   * 是否画轨道环与卫星（默认画，概览首屏居中的小地球上它是一圈完整的斜椭圆）。
   * 地球放大并偏到画面一角时，固定倾角的轨道几乎侧对镜头，只剩一条横在旁边的扁线，登录页关掉
   */
  orbit?: boolean;
  /** 光照：`solar` 按真实太阳位置；`cinematic` 固定打光，归位（settleTo）时渐变到真实太阳位置 */
  lighting?: "solar" | "cinematic";
  /** 入场完成后的第一帧报告地球在视口里的球心与投影半径（进站时概览地球用，过渡地球据此归位） */
  onGeometry?: (geometry: GlobeGeometry) => void;
  /** 命令式控制：俯冲降落（登录页用） */
  controllerRef?: RefObject<GlobeController | null>;
  className?: string;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const themeRef = useRef(theme);
  const onReadyRef = useRef(onReady);
  const onCosmosRef = useRef(onCosmos);
  const applyThemeRef = useRef<((theme: "dark" | "light") => void) | null>(null);
  const framingRef = useRef(framing);
  const applyFramingRef = useRef<((framing: GlobeFraming) => void) | null>(null);
  const skipIntroRef = useRef(skipIntro);
  const orbitRef = useRef(showOrbit);
  const lightingRef = useRef(lighting);
  const onGeometryRef = useRef(onGeometry);
  const controllerRefRef = useRef(controllerRef);

  useEffect(() => {
    onReadyRef.current = onReady;
    onCosmosRef.current = onCosmos;
    onGeometryRef.current = onGeometry;
  }, [onReady, onCosmos, onGeometry]);

  useEffect(() => {
    themeRef.current = theme;
    applyThemeRef.current?.(theme);
  }, [theme]);

  useEffect(() => {
    framingRef.current = framing;
    applyFramingRef.current?.(framing);
  }, [framing]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;

    let renderer: THREE.WebGLRenderer;
    let level: GlobeLevel;
    try {
      // 多重采样只能在建上下文时决定，先建好上下文才知道显卡型号；已知是低档时不开
      const open = (antialias: boolean) => {
        const canvas = document.createElement("canvas");
        const context = canvas.getContext("webgl2", {
          alpha: true,
          depth: true,
          stencil: false,
          premultipliedAlpha: true,
          antialias,
          // 概览的小地球用不着独立显卡
          powerPreference: lightingRef.current === "cinematic" ? "high-performance" : "default"
        });
        return context && { canvas, context };
      };
      const known = currentGlobeLevel();
      let opened = open(known === null || known < 2);
      if (!opened) return;
      level = resolveGlobeLevel(opened.context);
      if (known === null && level >= 2) {
        opened.context.getExtension("WEBGL_lose_context")?.loseContext();
        opened = open(false);
        if (!opened) return;
      }
      const { canvas, context } = opened;
      renderer = new THREE.WebGLRenderer({ canvas, context, alpha: true });
    } catch {
      return; // 没有 WebGL：首屏照常显示文字与指标，只是没有地球
    }
    const motion = reducedMotion ? 0 : 1;
    renderer.setClearColor(0x000000, 0);
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.05;
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.domElement.style.width = "100%";
    renderer.domElement.style.height = "100%";
    renderer.domElement.style.display = "block";
    container.appendChild(renderer.domElement);

    // 帧循环状态放在最前：下面的主题初始化就会请求重画
    let frame = 0;
    let queued = 0;
    let visible = true;
    let pageVisible = !document.hidden;
    let disposed = false;
    /** 动画时钟（毫秒），由帧循环推进 */
    let clock = 0;
    let introRunning = true;

    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(26, 1, 0.1, 100);

    // 外层倾斜让北半球朝向观众，内层自转到本地时区
    const tilt = new THREE.Group();
    tilt.rotation.x = framingRef.current.tilt ?? REST_TILT;
    tilt.position.y = framingRef.current.lift ?? REST_LIFT;
    const globe = new THREE.Group();
    tilt.add(globe);
    scene.add(tilt);

    // 三层共用同一批 uniform 对象，每帧只写一次
    const shared = {
      uSun: { value: new THREE.Vector3(0, 0, 1) },
      uCenter: { value: new THREE.Vector3() },
      uSunPower: { value: SUN_POWER },
      uReveal: { value: 0 },
      uCloudShift: { value: 0 },
      uDetail: { value: 0 },
      uDay: { value: null as THREE.Texture | null },
      uNight: { value: null as THREE.Texture | null },
      uClouds: { value: null as THREE.Texture | null },
      uRelief: { value: null as THREE.Texture | null }
    };
    /** 某一档画质的三层球壳。地表先画并写深度，挡住大气外壳正对镜头的那片背面 */
    const buildLayers = (forLevel: GlobeLevel) => {
      const { vertexScatter } = GLOBE_PROFILES[forLevel];
      const [surfaceSteps, cloudSteps, shellSteps] = forLevel === 0 ? [8, 6, 16] : forLevel === 1 ? [5, 4, 10] : [6, 4, 7];
      const [columns, rows] = vertexScatter ? [160, 100] : [256, 160];
      const layer = (radius: number, order: number, steps: number, fragmentShader: string, options: THREE.ShaderMaterialParameters = {}) => {
        const material = new THREE.ShaderMaterial({
          uniforms: shared,
          vertexShader: globeVertex,
          fragmentShader,
          transparent: true,
          // 着色器直接输出预乘颜色
          blending: THREE.CustomBlending,
          blendSrc: THREE.OneFactor,
          blendDst: THREE.OneMinusSrcAlphaFactor,
          depthWrite: false,
          ...options,
          defines: {
            SCATTER_STEPS: steps,
            ...(forLevel === 0 ? { DETAIL_NOISE: "" } : {}),
            ...options.defines
          }
        });
        const mesh = new THREE.Mesh(new THREE.SphereGeometry(radius, columns, rows), material);
        // SphereGeometry 的经度 0 在 +x，转 -90° 对齐到 +z
        mesh.rotation.y = -Math.PI / 2;
        mesh.renderOrder = order;
        return mesh;
      };
      const scatter: Record<string, string> = vertexScatter ? { VERTEX_SCATTER: "" } : {};
      return [
        layer(1, 0, surfaceSteps, surfaceFragment, { depthWrite: true, defines: scatter }),
        layer(ATMOSPHERE_RADIUS + 0.001, 1, shellSteps, atmosphereFragment, { side: THREE.BackSide }),
        layer(CLOUD_RADIUS, 2, cloudSteps, cloudFragment, { defines: scatter })
      ];
    };
    const disposeLayers = (meshes: ReturnType<typeof buildLayers>) => {
      meshes.forEach((mesh) => {
        mesh.geometry.dispose();
        mesh.material.dispose();
      });
    };
    let layers = buildLayers(level);
    globe.add(...layers);
    // 贴图到位前不画，避免第一帧闪出没有贴图的球
    globe.visible = false;

    const zoneLng = localZoneLongitude(new Date());

    // 卫星与它身后渐隐的轨迹：轨迹是一整圈顶点透明度递减的线，跟着卫星一起转
    const orbit = new THREE.Group();
    orbit.rotation.set(1.2, 0.18, -0.42);
    const orbitSpin = new THREE.Group();
    orbit.add(orbitSpin);
    const trailPoints: THREE.Vector3[] = [];
    const trailColors: number[] = [];
    for (let i = 0; i <= 256; i++) {
      const a = (-i / 256) * Math.PI * 2;
      trailPoints.push(new THREE.Vector3(Math.cos(a) * 1.34, Math.sin(a) * 1.34, 0));
      trailColors.push(1, 1, 1, 0.08 + 0.92 * Math.pow(1 - i / 256, 4));
    }
    const trailGeometry = new THREE.BufferGeometry().setFromPoints(trailPoints);
    trailGeometry.setAttribute("color", new THREE.Float32BufferAttribute(trailColors, 4));
    const trailMaterial = new THREE.LineBasicMaterial({ vertexColors: true, transparent: true, opacity: 0, depthWrite: false });
    orbitSpin.add(new THREE.Line(trailGeometry, trailMaterial));
    const satelliteMaterial = new THREE.MeshBasicMaterial({ transparent: true, opacity: 0 });
    const satellite = new THREE.Mesh(new THREE.SphereGeometry(0.012, 16, 16), satelliteMaterial);
    satellite.position.x = 1.34;
    orbitSpin.add(satellite);
    orbit.visible = orbitRef.current;
    tilt.add(orbit);

    const applyTheme = (name: "dark" | "light") => {
      trailMaterial.color.set(name === "dark" ? "#c7d8f5" : "#334155");
      satelliteMaterial.color.set(name === "dark" ? "#f1f6ff" : "#0f172a");
      requestRender();
    };
    applyThemeRef.current = applyTheme;
    applyTheme(themeRef.current);

    // ── 贴图 ──
    let ready = false;
    let revealStart = 0;
    const owned = new Set<THREE.Texture>();
    const load = createTextureLoader();
    const anisotropy = Math.min(8, renderer.capabilities.getMaxAnisotropy());

    const nextFrame = () => new Promise<void>((resolve) => window.setTimeout(resolve, 16));

    /** 当前画面与画质需要哪一档贴图 */
    const wantedTier = () =>
      textureTierFor(level, pixelsPerUnitNow() / Math.max(view.distance - 1, 0.1), renderer.capabilities.maxTextureSize);

    const slots = [
      { name: "day", kind: "color", uniform: shared.uDay },
      { name: "night", kind: "single", uniform: shared.uNight },
      { name: "clouds", kind: "single", uniform: shared.uClouds },
      { name: "relief", kind: "data", uniform: shared.uRelief }
    ] as const;
    const fetchSlot = (slot: (typeof slots)[number], tier: TextureTier) =>
      loadTexture(load, slot.name === "relief" ? `relief-${tier}.avif` : `${slot.name}-${tier}.webp`, slot.kind, anisotropy);
    const showSlot = (slot: (typeof slots)[number], texture: THREE.Texture) => {
      renderer.initTexture(texture);
      const previous = slot.uniform.value;
      slot.uniform.value = texture;
      owned.add(texture);
      if (previous) {
        owned.delete(previous);
        previous.dispose();
      }
    };

    /** 等到镜头静止再动手：贴图上传会占用主线程，不能落在入场、俯冲与归位中间 */
    const whenIdle = () =>
      new Promise<void>((resolve) => {
        const check = () => {
          if (disposed || (!introRunning && !flight && !settle)) resolve();
          else window.setTimeout(check, 400);
        };
        check();
      });

    /** 逐张换成 `tier` 档；期间画质下调、不再需要这一档时停下 */
    const upgrade = async (tier: "4k" | "8k") => {
      for (const slot of slots) {
        if (slot.name === "relief" && tier === "8k") continue; // 坡度图最高 4K
        await whenIdle();
        if (disposed || wantedTier() < tier) return;
        const texture = await fetchSlot(slot, tier);
        await whenIdle();
        if (disposed || wantedTier() < tier) {
          texture.dispose();
          return;
        }
        showSlot(slot, texture);
        requestRender();
      }
    };

    const start = async () => {
      const target = wantedTier();
      // 高档直接从 4K 开始；其余先用 2K 尽快显示
      const first: TextureTier = target !== "2k" && level === 0 ? "4k" : "2k";
      try {
        const [textures] = await Promise.all([
          Promise.all(slots.map((slot) => fetchSlot(slot, first))),
          // 着色器在驱动的后台线程编译，揭幕时不卡第一帧
          renderer.compileAsync(scene, camera)
        ]);
        for (const [index, texture] of textures.entries()) {
          if (disposed) {
            texture.dispose();
            continue;
          }
          // 每张之间让出主线程，输入框不会跟着卡住
          showSlot(slots[index]!, texture);
          await nextFrame();
        }
      } catch {
        return; // 贴图加载失败时不显示地球，页面其他部分不受影响
      }
      if (disposed) return;
      globe.visible = true;
      ready = true;
      introRunning = true;
      revealStart = clock;
      onReadyRef.current?.();
      requestRender();
      if (target !== "2k" && target !== first) {
        upgrade(target).catch(() => {
          /* 更高一档没拿到就停在当前这一档 */
        });
      }
    };

    /** 切换画质：新着色器在后台编译好再替换，期间旧的照常显示 */
    const applyLevel = async (next: GlobeLevel) => {
      level = next;
      setGlobeLevel(next, true);
      resize();
      if (next === 3) return; // 画面停住，不必再换着色器
      const incoming = buildLayers(next);
      const staging = new THREE.Group();
      staging.add(...incoming);
      try {
        await renderer.compileAsync(staging, camera, scene);
      } catch {
        disposeLayers(incoming);
        return;
      }
      if (disposed || level !== next) {
        disposeLayers(incoming);
        return;
      }
      globe.remove(...layers);
      disposeLayers(layers);
      layers = incoming;
      globe.add(...layers);
      requestRender();
    };

    // ── 交互：在地球区域内移动指针时轻微偏转 ──
    const pointer = { x: 0, y: 0, tx: 0, ty: 0 };
    const hoverTarget = container.parentElement ?? container;
    // 登录页的地球是整屏背景，外层不接收指针，改听整个文档
    const pointerTarget: EventTarget = lightingRef.current === "cinematic" ? document.documentElement : hoverTarget;
    const onPointerMove = (event: PointerEvent) => {
      const rect = container.getBoundingClientRect();
      pointer.tx = Math.max(-1, Math.min(1, ((event.clientX - rect.left) / rect.width - 0.5) * 2));
      pointer.ty = Math.max(-1, Math.min(1, ((event.clientY - rect.top) / rect.height - 0.5) * 2));
    };
    const onPointerLeave = () => {
      pointer.tx = 0;
      pointer.ty = 0;
    };
    if (motion) {
      pointerTarget.addEventListener("pointermove", onPointerMove as EventListener);
      pointerTarget.addEventListener("pointerleave", onPointerLeave);
    }

    // ── 彩蛋：对着地球连续缩小（触控板捏合、Ctrl+滚轮、双指捏合）──
    // 每次缩小地球退远一点，停手后慢慢回弹；累计过阈值就飞向宇宙。普通滚轮不算，以免滚动页面时误触。
    let zoomOut = 0;
    let lastZoomAt = 0;
    const pushZoom = (amount: number) => {
      if (!ready) return;
      zoomOut = Math.max(0, zoomOut + amount);
      lastZoomAt = clock;
      if (zoomOut >= 1) {
        zoomOut = 0.6;
        onCosmosRef.current?.();
      }
      requestRender();
    };
    const onWheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return;
      event.preventDefault(); // 否则浏览器会缩放整页
      const delta = Math.max(-120, Math.min(120, event.deltaY));
      pushZoom((delta / 120) * 0.2);
    };
    let gestureScale = 1;
    const onGestureStart = (event: Event) => {
      event.preventDefault();
      gestureScale = 1;
    };
    const onGestureChange = (event: Event) => {
      event.preventDefault();
      const scale = (event as Event & { scale: number }).scale;
      pushZoom(Math.log(gestureScale / scale) * 0.55);
      gestureScale = scale;
    };
    let touchDistance = 0;
    const onTouchMove = (event: TouchEvent) => {
      if (event.touches.length !== 2) {
        touchDistance = 0;
        return;
      }
      const [a, b] = [event.touches[0]!, event.touches[1]!];
      const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
      if (touchDistance > 0) pushZoom(Math.log(touchDistance / distance) * 0.55);
      touchDistance = distance;
    };
    const onTouchEnd = () => {
      touchDistance = 0;
    };
    hoverTarget.addEventListener("wheel", onWheel, { passive: false });
    hoverTarget.addEventListener("gesturestart", onGestureStart);
    hoverTarget.addEventListener("gesturechange", onGestureChange);
    hoverTarget.addEventListener("touchmove", onTouchMove, { passive: true });
    hoverTarget.addEventListener("touchend", onTouchEnd);

    // ── 取景：球心在画布里的位置与镜头距离；俯冲时逐帧改写 ──
    const view = {
      width: 1,
      height: 1,
      centerX: framingRef.current.centerX,
      centerY: framingRef.current.centerY,
      distance: framingRef.current.distance,
      tilt: framingRef.current.tilt ?? REST_TILT,
      lift: framingRef.current.lift ?? REST_LIFT
    };
    const applyView = () => {
      camera.setViewOffset(
        view.width,
        view.height,
        (0.5 - view.centerX) * view.width,
        (0.5 - view.centerY) * view.height,
        view.width,
        view.height
      );
      camera.updateProjectionMatrix();
    };

    const resize = () => {
      const width = Math.max(1, container.clientWidth);
      const height = Math.max(1, container.clientHeight);
      renderer.setPixelRatio(pixelRatioFor(level, width, height, window.devicePixelRatio));
      renderer.setSize(width, height, false);
      camera.aspect = width / height;
      // 窄而高的容器里按宽度收住，地球不被左右裁掉
      camera.zoom = Math.min(1, camera.aspect / 0.95);
      view.width = width;
      view.height = height;
      applyView();
      requestRender();
    };
    const resizeObserver = new ResizeObserver(resize);
    resizeObserver.observe(container);

    const sunLocal = new THREE.Vector3();
    const globeQuaternion = new THREE.Quaternion();
    const baseYaw = -zoneLng;
    const skipIntroAtMount = skipIntroRef.current;

    // ── 俯冲降落 ──
    type Flight = {
      start: number;
      duration: number;
      from: { yaw: number; tilt: number; lift: number; centerX: number; centerY: number; distance: number };
      deltaYaw: number;
      targetTilt: number;
      done: boolean;
      resolve: () => void;
    };
    let flight: Flight | null = null;

    // ── 归位（进站时俯冲之后）──
    type Settle = {
      start: number;
      duration: number;
      from: { yaw: number; tilt: number; lift: number; centerX: number; centerY: number; radius: number };
      to: { yaw: number; centerX: number; centerY: number; radius: number };
      done: boolean;
      resolve: () => void;
    };
    let settle: Settle | null = null;
    const tanHalfFov = () => Math.tan((camera.fov / 2) * DEG);
    /** 镜头距离 ↔ 投影半径（以半个画布高为 1），见 GlobeFraming 的说明 */
    const radiusAt = (distance: number) => camera.zoom / (Math.sqrt(Math.max(distance * distance - 1, 1e-6)) * tanHalfFov());
    const distanceFor = (radius: number) => Math.sqrt(1 + Math.pow(camera.zoom / (radius * tanHalfFov()), 2));

    /** 距镜头 1 个单位处，一个地球半径占多少物理像素 */
    const pixelsPerUnitNow = () => (renderer.domElement.height * camera.zoom) / (2 * tanHalfFov());

    // 所在城市的标记：一个点与一圈向外扩散的环，贴在球面上随地球转；几何以像素为单位，每帧按距离换算，远近一样大
    const marker = new THREE.Group();
    const markerDotMaterial = new THREE.MeshBasicMaterial({ color: "#ffffff", transparent: true, opacity: 0, depthWrite: false });
    const markerRingMaterial = new THREE.MeshBasicMaterial({ color: "#9cc2ff", transparent: true, opacity: 0, depthWrite: false });
    const markerRing = new THREE.Mesh(new THREE.RingGeometry(4, 5, 64), markerRingMaterial);
    const markerDot = new THREE.Mesh(new THREE.CircleGeometry(2.2, 32), markerDotMaterial);
    markerDot.renderOrder = 3;
    markerRing.renderOrder = 3;
    marker.add(markerDot, markerRing);
    marker.visible = false;
    globe.add(marker);
    const placeMarker = (lat: number, lng: number) => {
      toVector(lat * DEG, lng * DEG, 1.007, marker.position);
      marker.quaternion.setFromUnitVectors(new THREE.Vector3(0, 0, 1), marker.position.clone().normalize());
      marker.visible = true;
    };
    void browserZoneLocation().then((location) => {
      if (disposed || flight || !location.exact) return;
      placeMarker(location.lat, location.lng);
      requestRender();
    });

    const applyFraming = (next: GlobeFraming) => {
      if (flight || settle) return; // 俯冲与归位期间取景由动画接管
      view.centerX = next.centerX;
      view.centerY = next.centerY;
      view.distance = next.distance;
      view.tilt = next.tilt ?? REST_TILT;
      view.lift = next.lift ?? REST_LIFT;
      applyView();
      requestRender();
    };
    applyFramingRef.current = applyFraming;

    const controller: GlobeController = {
      flyTo: (target, durationMs) =>
        new Promise<void>((resolve) => {
          if (disposed) {
            resolve();
            return;
          }
          placeMarker(target.lat, target.lng);
          flight = {
            start: clock,
            duration: Math.max(1, durationMs),
            from: {
              yaw: globe.rotation.y,
              tilt: tilt.rotation.x,
              lift: tilt.position.y,
              centerX: view.centerX,
              centerY: view.centerY,
              distance: camera.position.z || view.distance
            },
            deltaYaw: shortestAngle(-target.lng * DEG - globe.rotation.y),
            targetTilt: target.lat * DEG,
            done: false,
            resolve
          };
          requestRender();
        }),
      settleTo: (target, durationMs) =>
        new Promise<void>((resolve) => {
          if (disposed) {
            resolve();
            return;
          }
          const rect = container.getBoundingClientRect();
          settle = {
            start: clock,
            duration: Math.max(1, durationMs),
            from: {
              yaw: globe.rotation.y,
              tilt: tilt.rotation.x,
              lift: tilt.position.y,
              centerX: view.centerX,
              centerY: view.centerY,
              radius: radiusAt(camera.position.z || view.distance)
            },
            to: {
              yaw: globe.rotation.y + shortestAngle(baseYaw - globe.rotation.y),
              centerX: (target.x - rect.left) / Math.max(rect.width, 1),
              centerY: (target.y - rect.top) / Math.max(rect.height, 1),
              radius: (2 * target.radius) / Math.max(rect.height, 1)
            },
            done: false,
            resolve
          };
          requestRender();
        })
    };
    const exposedController = controllerRefRef.current;
    if (exposedController) exposedController.current = controller;

    /** 俯冲的一帧：前 55% 转向、居中、拉近到 2.4；后 55%（与前段重叠 10%）加速下降到终点 */
    const renderFlight = (time: number, current: Flight) => {
      const p = Math.min(1, (time - current.start) / current.duration);
      const turn = easeInOutCubic(Math.min(1, p / 0.55));
      const dive = p <= 0.45 ? 0 : easeInCubic((p - 0.45) / 0.55);
      globe.rotation.y = current.from.yaw + current.deltaYaw * turn;
      tilt.rotation.x = lerp(current.from.tilt, current.targetTilt, turn);
      tilt.position.y = lerp(current.from.lift, 0, turn);
      view.centerX = lerp(current.from.centerX, 0.5, turn);
      view.centerY = lerp(current.from.centerY, 0.5, turn);
      applyView();
      const approach = lerp(current.from.distance, 2.4, turn);
      camera.position.set(0, 0, lerp(approach, FLIGHT_END_DISTANCE, dive));
      camera.lookAt(0, 0, 0);
      trailMaterial.opacity = 0.5 * (1 - turn);
      satelliteMaterial.opacity = 1 - turn;
      if (p >= 1 && !current.done) {
        current.done = true;
        current.resolve();
      }
    };

    /**
     * 归位的一帧：姿态回到默认（球心不再下移，直接对准目标圆心）、球心移到目标、投影半径按对数插值缩到目标。
     */
    const renderSettle = (time: number, current: Settle) => {
      const p = Math.min(1, (time - current.start) / current.duration);
      const k = easeInOutCubic(p);
      globe.rotation.y = lerp(current.from.yaw, current.to.yaw, k);
      tilt.rotation.x = lerp(current.from.tilt, REST_TILT, k);
      tilt.position.y = lerp(current.from.lift, 0, k);
      view.centerX = lerp(current.from.centerX, current.to.centerX, k);
      view.centerY = lerp(current.from.centerY, current.to.centerY, k);
      applyView();
      const radius = Math.exp(lerp(Math.log(current.from.radius), Math.log(current.to.radius), k));
      camera.position.set(0, 0, distanceFor(radius));
      camera.lookAt(0, 0, 0);
      solarBlend = k;
      if (p >= 1 && !current.done) {
        current.done = true;
        current.resolve();
      }
    };

    // 概览地球报告自己在视口里的位置：入场完成后的第一帧算一次（球心按相机投影，半径按视角）
    let geometryAnnounced = false;
    const worldCenter = new THREE.Vector3();
    const announceGeometry = () => {
      const report = onGeometryRef.current;
      if (!report) return;
      const rect = container.getBoundingClientRect();
      tilt.getWorldPosition(worldCenter);
      const distance = camera.position.distanceTo(worldCenter);
      const ndc = worldCenter.clone().project(camera);
      report({
        x: rect.left + ((ndc.x + 1) / 2) * rect.width,
        y: rect.top + ((1 - ndc.y) / 2) * rect.height,
        radius: (radiusAt(distance) * rect.height) / 2
      });
    };

    // 电影光照到真实太阳位置的过渡进度，归位时从 0 推到 1
    let solarBlend = lightingRef.current === "solar" ? 1 : 0;
    const sunTurn = new THREE.Quaternion();
    const markerWorld = new THREE.Vector3();

    const renderOnce = (time: number, step: number) => {
      const t = time / 1000;
      const progress = !ready ? 0 : reducedMotion || skipIntroAtMount || level === 3 ? 1 : Math.min(1, (time - revealStart) / 2200);
      const eased = 1 - Math.pow(1 - progress, 4);
      const restDistance = view.distance;

      // 按经过的时间收敛，帧率不同时手感一致（30 帧时每帧约 5%）
      const follow = 1 - Math.exp(-step / 650);
      pointer.x += (pointer.tx - pointer.x) * follow;
      pointer.y += (pointer.ty - pointer.y) * follow;

      globe.rotation.y = baseYaw + motion * (Math.sin(t * 0.06) * 0.35 + pointer.x * 0.2) + (1 - eased) * 1.1;
      tilt.rotation.x = view.tilt + motion * pointer.y * 0.07;
      tilt.position.y = view.lift;
      // 停手 0.6 秒后开始回弹
      if (zoomOut > 0 && time - lastZoomAt > 600) zoomOut = Math.max(0, zoomOut - step * 0.00072);
      camera.position.set(0, 0, restDistance + (1 - eased) * 1.6 + zoomOut * 2.6);
      camera.lookAt(0, 0, 0);

      shared.uReveal.value = eased;
      shared.uCloudShift.value = -motion * t * 0.0004;
      const pulse = motion ? (t / 2.4) % 1 : 0.35;
      markerDotMaterial.opacity = eased;
      markerRingMaterial.opacity = eased * (1 - pulse) * 0.9;
      markerRing.scale.setScalar(1 + pulse * 2.4);
      trailMaterial.opacity = 0.5 * eased;
      satelliteMaterial.opacity = eased;

      // 俯冲覆盖上面算出的姿态与镜头；必须在下面换算太阳方向之前，晨昏线才跟着新姿态走
      if (flight) renderFlight(time, flight);
      // 归位接在俯冲之后，覆盖俯冲的终点姿态
      if (settle) renderSettle(time, settle);

      orbitSpin.rotation.z = t * 0.3;

      // 真实太阳方向：直射点换到地球当前姿态下的世界坐标
      const sun = subsolarPoint(new Date());
      toVector(sun.lat, sun.lng, 1, sunLocal);
      globe.updateWorldMatrix(true, false);
      globe.getWorldQuaternion(globeQuaternion);
      sunLocal.applyQuaternion(globeQuaternion);
      if (solarBlend < 1) {
        sunTurn.identity().slerp(globeQuaternion.setFromUnitVectors(CINEMATIC_SUN, sunLocal), solarBlend);
        sunLocal.copy(CINEMATIC_SUN).applyQuaternion(sunTurn);
      }
      shared.uSun.value.copy(sunLocal);
      globe.getWorldPosition(shared.uCenter.value);

      // 地表每弧度占多少物理像素：超过贴图密度后逐渐补上细部噪声
      const pixelsPerUnit = pixelsPerUnitNow();
      const nearest = Math.max(camera.position.distanceTo(shared.uCenter.value) - 1, 0.1);
      shared.uDetail.value = THREE.MathUtils.smoothstep(pixelsPerUnit / nearest, 900, 3200);

      if (marker.visible) {
        marker.getWorldPosition(markerWorld);
        marker.scale.setScalar((camera.position.distanceTo(markerWorld) * renderer.getPixelRatio()) / pixelsPerUnit);
      }

      renderer.render(scene, camera);
      if (!geometryAnnounced && ready && progress >= 1) {
        geometryAnnounced = true;
        announceGeometry();
      }
      return (
        (ready && progress < 1) ||
        zoomOut > 0 ||
        (flight !== null && !flight.done) ||
        (settle !== null && !settle.done)
      );
    };

    // ── 帧循环：离开视野或标签页隐藏时暂停 ──
    const active = () => visible && pageVisible && !disposed;

    const governor = new FrameGovernor(level);
    const governWarmup = lightingRef.current === "cinematic" ? 0 : 4000;
    let lastFrame = 0;
    let lastTick = 0;
    const loop = (now: number) => {
      frame = 0;
      // 进站镜头与概览刚打开时主线程忙着加载页面，此时的掉帧与画质无关，不参与调节
      if (lastTick && ready && motion && !flight && !settle && clock - revealStart >= governWarmup) {
        const next = governor.sample(now - lastTick);
        if (next !== null) void applyLevel(next);
      }
      lastTick = now;
      // 入场、俯冲与归位满帧，其余时间按档位限帧；跳过的帧不渲染，只续排下一帧
      if (introRunning || now - lastFrame >= GLOBE_PROFILES[level].idleInterval - 2 || level === 3) {
        const step = lastFrame ? Math.min(now - lastFrame, MAX_STEP) : 0;
        clock += step;
        lastFrame = now;
        introRunning = renderOnce(clock, step);
      }
      // 贴图到位前不空转；俯冲例外，贴图没到也要把时间走完，调用方在等它结束
      if (active() && (ready || flight || settle) && ((motion && level < 3) || introRunning)) {
        frame = requestAnimationFrame(loop);
      } else {
        lastFrame = 0;
        lastTick = 0;
      }
    };
    function requestRender() {
      if (frame || queued || disposed) return;
      queued = requestAnimationFrame((time) => {
        queued = 0;
        if (!frame) loop(time);
      });
    }
    const stopLoop = () => {
      // 暂停期间的时间不计入动画，也不计入帧率统计
      lastFrame = 0;
      lastTick = 0;
      governor.reset();
      cancelAnimationFrame(frame);
      cancelAnimationFrame(queued);
      frame = 0;
      queued = 0;
    };

    const intersection = new IntersectionObserver(([entry]) => {
      visible = Boolean(entry?.isIntersecting);
      if (visible) requestRender();
      else stopLoop();
    });
    intersection.observe(container);
    const onVisibility = () => {
      pageVisible = !document.hidden;
      if (pageVisible) requestRender();
      else stopLoop();
    };
    document.addEventListener("visibilitychange", onVisibility);

    // 静止画面每分钟重画一次，晨昏线仍随真实时间推进；动画在跑时这里不起作用
    const staticTimer = window.setInterval(requestRender, 60_000);

    resize();
    start();

    return () => {
      disposed = true;
      applyThemeRef.current = null;
      applyFramingRef.current = null;
      if (exposedController?.current === controller) exposedController.current = null;
      // 卸载时还在俯冲：放行等待者，不让调用方卡住
      if (flight && !flight.done) flight.resolve();
      if (settle && !settle.done) settle.resolve();
      stopLoop();
      window.clearInterval(staticTimer);
      intersection.disconnect();
      resizeObserver.disconnect();
      document.removeEventListener("visibilitychange", onVisibility);
      pointerTarget.removeEventListener("pointermove", onPointerMove as EventListener);
      pointerTarget.removeEventListener("pointerleave", onPointerLeave);
      hoverTarget.removeEventListener("wheel", onWheel);
      hoverTarget.removeEventListener("gesturestart", onGestureStart);
      hoverTarget.removeEventListener("gesturechange", onGestureChange);
      hoverTarget.removeEventListener("touchmove", onTouchMove);
      hoverTarget.removeEventListener("touchend", onTouchEnd);
      owned.forEach((texture) => texture.dispose());
      scene.traverse((object) => {
        const mesh = object as THREE.Mesh;
        mesh.geometry?.dispose();
        const material = mesh.material as THREE.Material | THREE.Material[] | undefined;
        if (Array.isArray(material)) material.forEach((m) => m.dispose());
        else material?.dispose();
      });
      renderer.dispose();
      renderer.forceContextLoss();
      renderer.domElement.remove();
    };
  }, [reducedMotion]);

  return <div ref={containerRef} aria-hidden className={cn("pointer-events-none", className)} />;
});
