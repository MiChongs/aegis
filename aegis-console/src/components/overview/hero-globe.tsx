"use client";

import { memo, useEffect, useRef, type RefObject } from "react";
import * as THREE from "three";
import { cn } from "@/lib/utils";

/*
 * 概览首屏的写实地球。
 *
 * 与 background/dither 相同，不走 @react-three/fiber：在一个 effect 里手动建
 * WebGLRenderer，用原生 requestAnimationFrame 驱动，帧循环完全由这里掌控。
 *
 * 贴图全部来自 NASA Visible Earth（公有领域），由 scripts/build-earth-textures.py 生成：
 *   day    Blue Marble Next Generation 2004 年 10 月（地形与海底地形）
 *   night  Black Marble 2016 城市灯光
 *   clouds Blue Marble 合成云图
 *   water  由 Blue Marble 海洋色抠出的水体遮罩（海面高光）
 *   height GEBCO 2008 陆地高程（地形凹凸）
 * 地球在页面上只有几百像素宽，4K 已经比屏幕像素更密；8K 的解码与约 500MB 显存
 * 换不来可见的差别，所以只用 4K，并在后台线程解码（ImageBitmap），不卡主线程。
 *
 * 光照对应真实时间：太阳直射点按当前 UTC 时刻与日期计算，
 * 晨昏线、夜半球灯光都随时间推进；浏览器所在时区的中央经线画成一条细线，
 * 地球默认把它转到正面。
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

const earthVertex = /* glsl */ `
varying vec2 vUv;
varying vec3 vWorldNormal;
varying vec3 vWorldPosition;
void main() {
  vUv = uv;
  vec4 world = modelMatrix * vec4(position, 1.0);
  vWorldPosition = world.xyz;
  vWorldNormal = normalize(mat3(modelMatrix) * normal);
  gl_Position = projectionMatrix * viewMatrix * world;
}
`;

const earthFragment = /* glsl */ `
uniform sampler2D uDay;
uniform sampler2D uNight;
uniform sampler2D uClouds;
uniform sampler2D uWater;
uniform sampler2D uHeight;
uniform vec3 uSun;
uniform float uCloudShift;
uniform float uBump;
uniform float uReveal;
uniform vec3 uAtmosphere;
varying vec2 vUv;
varying vec3 vWorldNormal;
varying vec3 vWorldPosition;

// 与 three.js bumpmap 相同的屏幕空间法线扰动
vec3 perturbNormal(vec3 position, vec3 normal, float scale) {
  vec2 dSTdx = dFdx(vUv);
  vec2 dSTdy = dFdy(vUv);
  float h = texture2D(uHeight, vUv).r;
  float dBx = scale * (texture2D(uHeight, vUv + dSTdx).r - h);
  float dBy = scale * (texture2D(uHeight, vUv + dSTdy).r - h);
  vec3 sigmaX = dFdx(position);
  vec3 sigmaY = dFdy(position);
  vec3 r1 = cross(sigmaY, normal);
  vec3 r2 = cross(normal, sigmaX);
  float det = dot(sigmaX, r1);
  vec3 grad = sign(det) * (dBx * r1 + dBy * r2);
  return normalize(abs(det) * normal - grad);
}

void main() {
  vec3 n = normalize(vWorldNormal);
  vec3 view = normalize(cameraPosition - vWorldPosition);
  float water = texture2D(uWater, vUv).r;
  vec3 bumped = perturbNormal(vWorldPosition, n, uBump * (1.0 - water));

  float sunGeo = dot(n, uSun);
  float daylight = smoothstep(-0.16, 0.2, sunGeo);
  float diffuse = clamp(dot(bumped, uSun) * 1.05, 0.0, 1.0);

  vec3 day = texture2D(uDay, vUv).rgb;
  vec2 cloudUv = vec2(vUv.x + uCloudShift, vUv.y);
  float cloud = smoothstep(0.16, 0.86, texture2D(uClouds, cloudUv).r);
  // 云影：沿太阳方向略微错开采样
  float cloudShadow = smoothstep(0.16, 0.86, texture2D(uClouds, cloudUv + vec2(0.0018, -0.0012)).r);

  vec3 surface = day * diffuse * (1.0 - 0.38 * cloudShadow);

  // 海面高光
  vec3 halfway = normalize(uSun + view);
  float spec = pow(max(dot(n, halfway), 0.0), 160.0) * water * (1.0 - cloud) * daylight;
  surface += vec3(1.0, 0.95, 0.86) * spec * 0.28;

  // 云层：受光面偏白，晨昏线附近染一点暖色
  float twilight = exp(-pow(sunGeo / 0.16, 2.0));
  vec3 cloudLit = mix(vec3(0.96), vec3(1.0, 0.72, 0.5), twilight * 0.55) * clamp(sunGeo * 1.2 + 0.02, 0.0, 1.0);
  surface = mix(surface, cloudLit, cloud * 0.92);

  // 夜半球的城市灯光，云层会挡掉一部分
  // 夜景图的陆地底色是灰蓝，只取明显亮于底色的城市像素，否则整个夜半球会发浑
  vec3 nightTex = texture2D(uNight, vUv).rgb;
  float glow = smoothstep(0.16, 0.6, dot(nightTex, vec3(0.299, 0.587, 0.114)));
  vec3 lights = vec3(1.0, 0.78, 0.48) * glow * 1.4;
  float night = 1.0 - smoothstep(-0.22, 0.04, sunGeo);
  surface += lights * night * (1.0 - cloud * 0.8);

  // 晨昏线散射与边缘大气
  surface += vec3(1.0, 0.5, 0.25) * twilight * daylight * 0.035;
  float rim = pow(1.0 - max(dot(n, view), 0.0), 4.0);
  surface += uAtmosphere * rim * smoothstep(-0.25, 0.5, sunGeo) * 0.35;

  gl_FragColor = vec4(surface, uReveal);
  #include <tonemapping_fragment>
  #include <colorspace_fragment>
}
`;

const haloVertex = /* glsl */ `
varying vec3 vNormal;
varying vec3 vWorldNormal;
void main() {
  vNormal = normalize(normalMatrix * normal);
  vWorldNormal = normalize(mat3(modelMatrix) * normal);
  gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.0);
}
`;

const haloFragment = /* glsl */ `
uniform vec3 uColor;
uniform vec3 uSun;
uniform float uIntensity;
uniform float uReveal;
varying vec3 vNormal;
varying vec3 vWorldNormal;
void main() {
  float rim = pow(clamp(0.62 - dot(vNormal, vec3(0.0, 0.0, 1.0)), 0.0, 1.0), 4.5);
  float lit = 0.1 + 0.9 * smoothstep(-0.3, 0.6, dot(vWorldNormal, uSun));
  gl_FragColor = vec4(uColor, clamp(rim * lit * uIntensity * uReveal, 0.0, 1.0));
}
`;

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

async function loadTexture(load: (url: string) => Promise<THREE.Texture>, url: string, color: boolean, anisotropy: number) {
  const texture = await load(url);
  texture.colorSpace = color ? THREE.SRGBColorSpace : THREE.NoColorSpace;
  texture.anisotropy = anisotropy;
  texture.wrapS = THREE.RepeatWrapping;
  return texture;
}

/** 帧率上限：缓慢自转与云层漂移 30 帧已足够顺滑，入场动画期间放开到满帧。 */
const FRAME_INTERVAL = 1000 / 30;

/**
 * 地球在画布里的取景：球心落在画布的哪个比例位置（0–1），镜头离球心多远（地球半径为 1）。
 * 偏离中心用 `camera.setViewOffset` 平移投影，不移动地球本身，光照与自转都不受影响。
 */
export type GlobeFraming = { centerX: number; centerY: number; distance: number };

/** 概览首屏的默认取景：居中，镜头距离 4.15 */
const DEFAULT_FRAMING: GlobeFraming = { centerX: 0.5, centerY: 0.5, distance: 4.15 };

/** 棚拍光的光源方向（世界坐标，镜头在 +z）：左上前方，正面受光，晨昏线落在右侧边缘 */
const STUDIO_SUN = new THREE.Vector3(-0.42, 0.38, 0.82).normalize();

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
   * 从当前姿态缩小并移到视口里的指定圆心与半径，姿态回到默认（本地时区经线朝前、北半球前倾），
   * 光照从棚拍光渐变为真实太阳位置。用于进站：俯冲后的地球归位到概览地球所在处，两者叠合后再交接。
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
  lighting = "real",
  orbit: showOrbit = true,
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
   * 光照：`real` 按当前 UTC 时刻的太阳直射点照明（概览首屏，晨昏线随真实时间推进）；
   * `studio` 光源固定在镜头左上前方，任何时刻正面都是白天（登录页，夜里打开也不是一颗黑球）
   */
  lighting?: "real" | "studio";
  /**
   * 是否画轨道环与卫星（默认画，概览首屏居中的小地球上它是一圈完整的斜椭圆）。
   * 地球放大并偏到画面一角时，固定倾角的轨道几乎侧对镜头，只剩一条横在旁边的扁线，登录页关掉
   */
  orbit?: boolean;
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
  const lightingRef = useRef(lighting);
  const orbitRef = useRef(showOrbit);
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
    try {
      // 高分屏本身足够细，多重采样只在 1 倍屏上开
      renderer = new THREE.WebGLRenderer({ antialias: (window.devicePixelRatio || 1) < 1.5, alpha: true, powerPreference: "high-performance" });
    } catch {
      return; // 没有 WebGL：首屏照常显示文字与指标，只是没有地球
    }
    const motion = reducedMotion ? 0 : 1;
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5));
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

    const scene = new THREE.Scene();
    const camera = new THREE.PerspectiveCamera(26, 1, 0.1, 100);

    // 外层倾斜让北半球朝向观众，内层自转到本地时区
    const tilt = new THREE.Group();
    tilt.rotation.x = 0.3;
    tilt.position.y = -0.12;
    const globe = new THREE.Group();
    tilt.add(globe);
    scene.add(tilt);

    const placeholder = new THREE.Texture();
    const earthUniforms = {
      uDay: { value: placeholder as THREE.Texture },
      uNight: { value: placeholder as THREE.Texture },
      uClouds: { value: placeholder as THREE.Texture },
      uWater: { value: placeholder as THREE.Texture },
      uHeight: { value: placeholder as THREE.Texture },
      uSun: { value: new THREE.Vector3(0, 0, 1) },
      uCloudShift: { value: 0 },
      uBump: { value: 0.9 },
      uReveal: { value: 0 },
      uAtmosphere: { value: new THREE.Color("#9cc3ff") }
    };
    const earthMaterial = new THREE.ShaderMaterial({
      uniforms: earthUniforms,
      vertexShader: earthVertex,
      fragmentShader: earthFragment,
      transparent: true
    });
    // SphereGeometry 的经度 0 在 +x，转 -90° 对齐到 +z
    const earth = new THREE.Mesh(new THREE.SphereGeometry(1, 128, 96), earthMaterial);
    earth.rotation.y = -Math.PI / 2;
    globe.add(earth);

    const haloUniforms = {
      uColor: { value: new THREE.Color("#8bb8ff") },
      uSun: { value: new THREE.Vector3(0, 0, 1) },
      uIntensity: { value: 0.9 },
      uReveal: { value: 0 }
    };
    const haloMaterial = new THREE.ShaderMaterial({
      uniforms: haloUniforms,
      vertexShader: haloVertex,
      fragmentShader: haloFragment,
      side: THREE.BackSide,
      transparent: true,
      depthWrite: false,
      blending: THREE.AdditiveBlending
    });
    const halo = new THREE.Mesh(new THREE.SphereGeometry(1.1, 64, 48), haloMaterial);
    // 地球先画并写深度，挡住辉光球正对镜头的那片背面
    earth.renderOrder = 0;
    halo.renderOrder = 1;
    tilt.add(halo);

    // 本地时区中央经线
    const now = new Date();
    const zoneLng = localZoneLongitude(now);
    const meridianPoints: THREE.Vector3[] = [];
    for (let i = 0; i <= 128; i++) meridianPoints.push(toVector(-Math.PI / 2 + (i / 128) * Math.PI, zoneLng, 1.004));
    const meridianMaterial = new THREE.LineBasicMaterial({ color: "#7dd3fc", transparent: true, opacity: 0, depthWrite: false });
    const meridian = new THREE.Line(new THREE.BufferGeometry().setFromPoints(meridianPoints), meridianMaterial);
    globe.add(meridian);

    // 轨道环与一颗绕行的卫星
    const orbit = new THREE.Group();
    orbit.rotation.set(1.2, 0.18, -0.42);
    const ringPoints: THREE.Vector3[] = [];
    for (let i = 0; i <= 192; i++) {
      const a = (i / 192) * Math.PI * 2;
      ringPoints.push(new THREE.Vector3(Math.cos(a) * 1.34, Math.sin(a) * 1.34, 0));
    }
    const ringMaterial = new THREE.LineBasicMaterial({ color: "#a1a1aa", transparent: true, opacity: 0, depthWrite: false });
    orbit.add(new THREE.Line(new THREE.BufferGeometry().setFromPoints(ringPoints), ringMaterial));
    const satelliteMaterial = new THREE.MeshBasicMaterial({ color: "#e0f2fe", transparent: true, opacity: 0 });
    const satellite = new THREE.Mesh(new THREE.SphereGeometry(0.016, 16, 16), satelliteMaterial);
    orbit.add(satellite);
    orbit.visible = orbitRef.current;
    tilt.add(orbit);

    const applyTheme = (name: "dark" | "light") => {
      // 浅色底上加法混合的辉光会被吃掉，改用普通混合的深一点的蓝
      haloUniforms.uColor.value.set(name === "dark" ? "#8bb8ff" : "#60a5fa");
      haloUniforms.uIntensity.value = name === "dark" ? 0.9 : 0.55;
      haloMaterial.blending = name === "dark" ? THREE.AdditiveBlending : THREE.NormalBlending;
      haloMaterial.needsUpdate = true;
      ringMaterial.color.set(name === "dark" ? "#a1a1aa" : "#52525b");
      meridianMaterial.color.set(name === "dark" ? "#7dd3fc" : "#0284c7");
      satelliteMaterial.color.set(name === "dark" ? "#e0f2fe" : "#0369a1");
      requestRender();
    };
    applyThemeRef.current = applyTheme;
    applyTheme(themeRef.current);

    // ── 贴图 ──
    let ready = false;
    let revealStart = 0;
    const owned: THREE.Texture[] = [];
    const load = createTextureLoader();
    const anisotropy = Math.min(4, renderer.capabilities.getMaxAnisotropy());

    Promise.all(
      [
        ["day-4k.webp", true],
        ["night-4k.webp", true],
        ["clouds-4k.webp", false],
        ["water-4k.png", false],
        ["height-4k.jpg", false]
      ].map(([file, color]) => loadTexture(load, `${TEXTURE_BASE}/${file}`, color as boolean, anisotropy))
    )
      .then((textures) => {
        if (disposed) {
          textures.forEach((texture) => texture.dispose());
          return;
        }
        const [day, night, clouds, water, height] = textures as [THREE.Texture, THREE.Texture, THREE.Texture, THREE.Texture, THREE.Texture];
        earthUniforms.uDay.value = day;
        earthUniforms.uNight.value = night;
        earthUniforms.uClouds.value = clouds;
        earthUniforms.uWater.value = water;
        earthUniforms.uHeight.value = height;
        owned.push(...textures);
        // 先上传到显卡，揭幕时不卡第一帧
        textures.forEach((texture) => renderer.initTexture(texture));
        ready = true;
        revealStart = performance.now();
        onReadyRef.current?.();
        requestRender();
      })
      .catch(() => {
        /* 贴图加载失败时不显示地球，首屏其他部分不受影响 */
      });

    // ── 交互：在地球区域内移动指针时轻微偏转 ──
    const pointer = { x: 0, y: 0, tx: 0, ty: 0 };
    const hoverTarget = container.parentElement ?? container;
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
      hoverTarget.addEventListener("pointermove", onPointerMove);
      hoverTarget.addEventListener("pointerleave", onPointerLeave);
    }

    // ── 彩蛋：对着地球连续缩小（触控板捏合、Ctrl+滚轮、双指捏合）──
    // 每次缩小地球退远一点，停手后慢慢回弹；累计过阈值就飞向宇宙。普通滚轮不算，以免滚动页面时误触。
    let zoomOut = 0;
    let lastZoomAt = 0;
    const pushZoom = (amount: number) => {
      if (!ready) return;
      zoomOut = Math.max(0, zoomOut + amount);
      lastZoomAt = performance.now();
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
      distance: framingRef.current.distance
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
    const startedAt = performance.now();
    const baseYaw = -zoneLng;
    const skipIntroAtMount = skipIntroRef.current;
    const studioLight = lightingRef.current === "studio";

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
    /** 0 = 棚拍光，1 = 真实太阳位置；归位过程中逐帧推进 */
    let sunBlend = 0;
    const realSun = new THREE.Vector3();
    const tanHalfFov = () => Math.tan((camera.fov / 2) * DEG);
    /** 镜头距离 ↔ 投影半径（以半个画布高为 1），见 GlobeFraming 的说明 */
    const radiusAt = (distance: number) => camera.zoom / (Math.sqrt(Math.max(distance * distance - 1, 1e-6)) * tanHalfFov());
    const distanceFor = (radius: number) => Math.sqrt(1 + Math.pow(camera.zoom / (radius * tanHalfFov()), 2));

    // 落点标记：贴在球面上的一个点与一圈脉冲环，随地球一起转
    const marker = new THREE.Group();
    const markerDotMaterial = new THREE.MeshBasicMaterial({ color: "#dbe7ff", transparent: true, opacity: 0, depthWrite: false });
    const markerRingMaterial = new THREE.MeshBasicMaterial({
      color: "#8ab4ff",
      transparent: true,
      opacity: 0,
      depthWrite: false,
      side: THREE.DoubleSide
    });
    const markerRing = new THREE.Mesh(new THREE.RingGeometry(0.012, 0.0145, 64), markerRingMaterial);
    marker.add(new THREE.Mesh(new THREE.CircleGeometry(0.0055, 32), markerDotMaterial));
    marker.add(markerRing);
    marker.visible = false;
    globe.add(marker);

    const applyFraming = (next: GlobeFraming) => {
      if (flight || settle) return; // 俯冲与归位期间取景由动画接管
      view.centerX = next.centerX;
      view.centerY = next.centerY;
      view.distance = next.distance;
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
          const surface = toVector(target.lat * DEG, target.lng * DEG, 1.003);
          marker.position.copy(surface);
          marker.quaternion.setFromUnitVectors(new THREE.Vector3(0, 0, 1), surface.clone().normalize());
          marker.visible = true;
          flight = {
            start: performance.now(),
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
            start: performance.now(),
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
      // 轨道环与卫星在转向时退场，落点标记在转向时出现并持续脉冲
      ringMaterial.opacity = 0.16 * (1 - turn);
      satelliteMaterial.opacity = 1 - turn;
      const pulse = ((time - current.start) / 900) % 1;
      markerDotMaterial.opacity = turn;
      markerRingMaterial.opacity = turn * (1 - pulse);
      markerRing.scale.setScalar(1 + pulse * 2.2);
      if (p >= 1 && !current.done) {
        current.done = true;
        current.resolve();
      }
    };

    /**
     * 归位的一帧：姿态回到默认（球心不再下移，直接对准目标圆心）、球心移到目标、投影半径按对数插值缩到目标，
     * 落点标记淡出，光照向真实太阳过渡。
     */
    const renderSettle = (time: number, current: Settle) => {
      const p = Math.min(1, (time - current.start) / current.duration);
      const k = easeInOutCubic(p);
      globe.rotation.y = lerp(current.from.yaw, current.to.yaw, k);
      tilt.rotation.x = lerp(current.from.tilt, 0.3, k);
      tilt.position.y = lerp(current.from.lift, 0, k);
      view.centerX = lerp(current.from.centerX, current.to.centerX, k);
      view.centerY = lerp(current.from.centerY, current.to.centerY, k);
      applyView();
      const radius = Math.exp(lerp(Math.log(current.from.radius), Math.log(current.to.radius), k));
      camera.position.set(0, 0, distanceFor(radius));
      camera.lookAt(0, 0, 0);
      markerDotMaterial.opacity = 1 - k;
      markerRingMaterial.opacity = 0;
      sunBlend = k;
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

    const renderOnce = (time: number) => {
      const t = (time - startedAt) / 1000;
      const progress = !ready ? 0 : reducedMotion || skipIntroAtMount ? 1 : Math.min(1, (time - revealStart) / 2200);
      const eased = 1 - Math.pow(1 - progress, 4);
      const restDistance = view.distance;

      pointer.x += (pointer.tx - pointer.x) * 0.05;
      pointer.y += (pointer.ty - pointer.y) * 0.05;

      globe.rotation.y = baseYaw + motion * (Math.sin(t * 0.06) * 0.35 + pointer.x * 0.2) + (1 - eased) * 1.1;
      tilt.rotation.x = 0.3 + motion * pointer.y * 0.07;
      // 停手 0.6 秒后开始回弹
      if (zoomOut > 0 && time - lastZoomAt > 600) zoomOut = Math.max(0, zoomOut - 0.012);
      camera.position.set(0, 0, restDistance + (1 - eased) * 1.6 + zoomOut * 2.6);
      camera.lookAt(0, 0, 0);

      earthUniforms.uReveal.value = eased;
      haloUniforms.uReveal.value = eased;
      earthUniforms.uCloudShift.value = motion * t * 0.0009;
      meridianMaterial.opacity = (0.14 + 0.12 * (0.5 + 0.5 * Math.sin(t * 2)) * motion) * eased;
      ringMaterial.opacity = 0.16 * eased;
      satelliteMaterial.opacity = eased;

      // 俯冲覆盖上面算出的姿态与镜头；必须在下面换算太阳方向之前，晨昏线才跟着新姿态走
      if (flight) renderFlight(time, flight);
      // 归位接在俯冲之后，覆盖俯冲的终点姿态
      if (settle) renderSettle(time, settle);

      const angle = t * 0.3;
      satellite.position.set(Math.cos(angle) * 1.34, Math.sin(angle) * 1.34, 0);

      // 真实太阳方向（世界坐标）：概览首屏直接用；棚拍光在归位时向它过渡
      if (!studioLight || sunBlend > 0) {
        const sun = subsolarPoint(new Date());
        toVector(sun.lat, sun.lng, 1, realSun);
        globe.updateWorldMatrix(true, false);
        globe.getWorldQuaternion(globeQuaternion);
        realSun.applyQuaternion(globeQuaternion);
      }
      if (studioLight) {
        // 棚拍光：光源固定在镜头左上前方，受光面始终朝向观众，右侧边缘留一道晨昏线与城市灯光
        sunLocal.copy(STUDIO_SUN);
        if (sunBlend > 0) sunLocal.lerp(realSun, sunBlend).normalize();
      } else {
        sunLocal.copy(realSun);
      }
      earthUniforms.uSun.value.copy(sunLocal);
      haloUniforms.uSun.value.copy(sunLocal);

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

    let lastFrame = 0;
    let introRunning = true;
    const loop = (time: number) => {
      frame = 0;
      // 入场动画满帧，之后限到 30 帧；跳过的帧不渲染，只续排下一帧
      if (introRunning || time - lastFrame >= FRAME_INTERVAL - 1) {
        lastFrame = time;
        introRunning = renderOnce(time);
      }
      // 贴图到位前不空转；俯冲例外，贴图没到也要把时间走完，调用方在等它结束
      if (active() && (ready || flight || settle) && (motion || introRunning)) frame = requestAnimationFrame(loop);
    };
    function requestRender() {
      if (frame || queued || disposed) return;
      queued = requestAnimationFrame((time) => {
        queued = 0;
        if (!frame) loop(time);
      });
    }
    const stopLoop = () => {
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

    // 静态模式下每分钟重画一次，晨昏线仍随真实时间推进
    const staticTimer = motion ? 0 : window.setInterval(requestRender, 60_000);

    resize();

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
      hoverTarget.removeEventListener("pointermove", onPointerMove);
      hoverTarget.removeEventListener("pointerleave", onPointerLeave);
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
