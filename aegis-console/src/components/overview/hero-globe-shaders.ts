/*
 * 地球的着色器：地表、云层、大气各一层，共用同一套大气散射。
 *
 * 用 three 的 TSL 编写，同一份代码在 WebGPU 下编译成 WGSL，在 WebGL2 下编译成 GLSL。
 *
 * 坐标一律以地球半径为 1，位置相对球心（uniforms.center）。大气厚度按真实比例放大约 2.5 倍：
 * 真实大气只有半径的 1.5%，在概览页那颗小地球上不到两个像素；垂直光学厚度保持真实值，
 * 所以正午偏蓝、晨昏线转橙红都是散射算出来的，没有单独的染色项。
 *
 * 三层都输出显示空间的预乘颜色，画布透明处直接透出页面底色，深浅两种主题通用。
 */

import * as THREE from "three/webgpu";
import type { Node } from "three/webgpu";
import {
  Fn,
  If,
  Loop,
  acesFilmicToneMapping,
  cameraPosition,
  cameraProjectionMatrix,
  cameraViewMatrix,
  float,
  modelWorldMatrix,
  mix,
  output,
  positionGeometry,
  sRGBTransferOETF,
  smoothstep,
  texture,
  uniform,
  uv,
  varying,
  varyingProperty,
  vec2,
  vec3,
  vec4
} from "three/tsl";
import type { GlobeLevel } from "./globe-quality";

type Float = Node<"float">;
type Vec2 = Node<"vec2">;
type Vec3 = Node<"vec3">;

/** 大气外缘半径，外壳网格按它建 */
export const ATMOSPHERE_RADIUS = 1.036;
/** 云层所在的半径 */
export const CLOUD_RADIUS = 1.005;
/** 与 scripts/build-earth-textures.py 的 SLOPE_LIMIT 相同 */
const SLOPE_LIMIT = 0.12;
const EXPOSURE = 1.05;

const RAYLEIGH_HEIGHT = 0.0045;
const MIE_HEIGHT = 0.0018;
const MIE_DEPTH = 0.022;
const MIE_G = 0.78;
const rayleighDepth = () => vec3(0.046, 0.108, 0.265);
/** 瑞利散射加臭氧吸收 */
const extinction = () => vec3(0.058, 0.136, 0.267);

// ── 参数 ──

export type TextureKind = "color" | "data" | "single";

/** 贴图到位前的 1×1 占位。格式、色彩空间与过滤方式须与正式贴图一致，换上贴图时着色器才不必重新编译 */
function placeholder(kind: TextureKind) {
  const single = kind === "single";
  const blank = new THREE.DataTexture(new Uint8Array(single ? 1 : 4), 1, 1, single ? THREE.RedFormat : THREE.RGBAFormat);
  blank.colorSpace = kind === "color" ? THREE.SRGBColorSpace : THREE.NoColorSpace;
  blank.minFilter = THREE.LinearMipmapLinearFilter;
  blank.magFilter = THREE.LinearFilter;
  blank.wrapS = THREE.RepeatWrapping;
  blank.needsUpdate = true;
  return blank as THREE.Texture;
}

/** 三层共用的参数，每帧只写一次 */
export function createGlobeUniforms(sunPower: number) {
  return {
    sun: uniform(new THREE.Vector3(0, 0, 1)),
    center: uniform(new THREE.Vector3()),
    sunPower: uniform(sunPower),
    reveal: uniform(0),
    cloudShift: uniform(0),
    /** 贴图被放大时补上细部噪声的强度 */
    detail: uniform(0),
    day: texture(placeholder("color")),
    night: texture(placeholder("single")),
    clouds: texture(placeholder("single")),
    relief: texture(placeholder("data"))
  };
}

export type GlobeUniforms = ReturnType<typeof createGlobeUniforms>;

// ── 大气散射 ──

/** Chapman 函数的 Schüler 近似：从高度 h（以标高计）沿天顶角余弦 c 望出去的空气柱，以垂直空气柱为 1 */
const airColumn = (x: number, h: Float, c: Float) => {
  const k = h.add(x).sqrt().toVar();
  const falloff = h.negate().exp().toVar();
  const result = float(0).toVar();
  If(c.greaterThanEqual(0), () => {
    result.assign(k.div(k.mul(c).add(1)).mul(falloff));
  }).Else(() => {
    const x0 = c.mul(c).oneMinus().max(0).sqrt().mul(h.add(x)).toVar();
    const grazing = x0.sqrt().mul(2).mul(float(x).sub(x0).min(40).exp());
    result.assign(grazing.sub(k.div(k.mul(c).oneMinus()).mul(falloff)).max(0));
  });
  return result;
};

/** 阳光穿过大气到达某点后剩下的比例 */
const sunTransmittance = (height: Float, mu: Float) => {
  const rayleigh = airColumn(1 / RAYLEIGH_HEIGHT, height.div(RAYLEIGH_HEIGHT), mu);
  const mie = airColumn(1 / MIE_HEIGHT, height.div(MIE_HEIGHT), mu);
  return extinction().mul(rayleigh).add(mie.mul(MIE_DEPTH)).negate().exp();
};

/** 视线 [t0, t1] 段的单次散射，以及这一段对背后画面的衰减 */
function inscatter(uniforms: GlobeUniforms, steps: number, origin: Vec3, ray: Vec3, t0: Float, t1: Float) {
  const { sun, sunPower } = uniforms;
  const dt = t1.sub(t0).max(0).div(steps).toVar();
  const rayleigh = vec3(0).toVar();
  const mie = vec3(0).toVar();
  const columnR = float(0).toVar();
  const columnM = float(0).toVar();
  Loop(steps, ({ i }) => {
    const p = origin.add(ray.mul(t0.add(float(i).add(0.5).mul(dt)))).toVar();
    const r = p.length().toVar();
    const h = r.sub(1).max(0).toVar();
    const dR = h.div(-RAYLEIGH_HEIGHT).exp().mul(dt).div(RAYLEIGH_HEIGHT).toVar();
    const dM = h.div(-MIE_HEIGHT).exp().mul(dt).div(MIE_HEIGHT).toVar();
    const toEye = extinction()
      .mul(columnR.add(dR.mul(0.5)))
      .add(columnM.add(dM.mul(0.5)).mul(MIE_DEPTH))
      .negate()
      .exp();
    const light = sunTransmittance(h, p.div(r).dot(sun)).mul(toEye).toVar();
    rayleigh.addAssign(light.mul(dR));
    mie.addAssign(light.mul(dM));
    columnR.addAssign(dR);
    columnM.addAssign(dM);
  });
  const transmittance = extinction().mul(columnR).add(columnM.mul(MIE_DEPTH)).negate().exp().toVar();
  const c = ray.dot(sun).toVar();
  const g2 = MIE_G * MIE_G;
  const lobe = c.mul(c).add(1).toVar();
  const phaseR = lobe.mul(0.0597);
  const phaseM = lobe.mul((0.1194 * (1 - g2)) / (2 + g2)).div(float(1 + g2).sub(c.mul(2 * MIE_G)).pow(1.5));
  // 夜侧的气辉：极淡的一圈蓝，夜半球的边缘仍与天空分得开
  const airglow = vec3(0.1, 0.22, 0.46).mul(transmittance.z.oneMinus()).mul(0.035);
  const air = rayleigh
    .mul(rayleighDepth())
    .mul(phaseR)
    .add(mie.mul(MIE_DEPTH).mul(phaseM))
    .mul(sunPower)
    .mul(0.72)
    .add(airglow)
    .toVar();
  return { air, transmittance };
}

/** 射线与大气外缘的两个交点：到最近点的距离与半弦长 */
function atmosphereChord(origin: Vec3, ray: Vec3) {
  const closest = origin.dot(ray).negate().toVar();
  const d = closest.mul(closest).sub(origin.dot(origin)).add(ATMOSPHERE_RADIUS * ATMOSPHERE_RADIUS);
  return { closest, half: d.max(0).sqrt().toVar() };
}

const enterAtmosphere = (origin: Vec3, ray: Vec3) => {
  const { closest, half } = atmosphereChord(origin, ray);
  return closest.sub(half).max(0);
};

/** 到达球面某点的阳光（已除以 π） */
const sunlightAt = ({ sunPower }: GlobeUniforms, radius: Float, mu: Float) =>
  sunTransmittance(radius.sub(1).max(0), mu).mul(sunPower).mul(0.3183);

// ── 细部噪声 ──

const hash13 = (point: Vec3) => {
  const p = point.mul(0.1031).fract().toVar();
  p.addAssign(p.dot(p.zyx.add(31.32)));
  return p.x.add(p.y).mul(p.z).fract();
};
const valueNoise = Fn(([point]: [Vec3]) => {
  const i = point.floor().toVar();
  const f = point.fract().toVar();
  f.assign(f.mul(f).mul(f.mul(-2).add(3)));
  const corner = (x: number, y: number, z: number) => hash13(i.add(vec3(x, y, z)));
  const edge = (y: number, z: number) => mix(corner(0, y, z), corner(1, y, z), f.x);
  return mix(mix(edge(0, 0), edge(1, 0), f.y), mix(edge(0, 1), edge(1, 1), f.y), f.z);
});
/** 贴图被放大时补上的细部，范围约 -1 到 1 */
const detailNoise = (p: Vec3) =>
  valueNoise(p.mul(420)).mul(0.5).add(valueNoise(p.mul(1040)).mul(0.32)).add(valueNoise(p.mul(2300)).mul(0.18)).mul(2).sub(1);

// ── 三层共用 ──

/** 线性颜色 → 显示空间。渲染器输出设为线性，省掉一次全屏的中间缓冲 */
const toDisplay = (color: Vec3) => sRGBTransferOETF(acesFilmicToneMapping(color, float(EXPOSURE))) as unknown as Vec3;

/** 轨道、标记等普通材质的显示空间转换 */
export const displayOutput = () => vec4(toDisplay(output.rgb), output.a);

/** 相对球心的位置，按地球半径计 */
const relativePosition = ({ center }: GlobeUniforms) => modelWorldMatrix.mul(vec4(positionGeometry, 1)).xyz.sub(center);

/**
 * 视线到球面这一段的大气与到达该处的阳光。
 * `vertexScatter` 时在顶点上算好再插值，低端显卡的像素着色器里就没有循环了。
 */
function createAerial(uniforms: GlobeUniforms, steps: number, vertexScatter: boolean) {
  const { sun, center } = uniforms;
  if (!vertexScatter) {
    return {
      vertexNode: null,
      sample: (eye: Vec3, ray: Vec3, position: Vec3, mu: Float) => {
        const reach = position.sub(eye).length().toVar();
        const { air, transmittance } = inscatter(uniforms, steps, eye, ray, enterAtmosphere(eye, ray).min(reach), reach);
        return { air, transmittance, sunlight: sunlightAt(uniforms, position.length(), mu) };
      }
    };
  }
  const air = varyingProperty("vec3", "vAir");
  const transmittance = varyingProperty("vec3", "vTransmittance");
  const sunlight = varyingProperty("vec3", "vSunlight");
  const vertexNode = Fn(() => {
    const world = modelWorldMatrix.mul(vec4(positionGeometry, 1)).toVar();
    const position = world.xyz.sub(center).toVar();
    const eye = cameraPosition.sub(center).toVar();
    const ray = position.sub(eye).normalize().toVar();
    // 背面的顶点只算到地平线为止，跨过轮廓的三角形插值才连续
    const horizon = eye.dot(eye).sub(1).max(0).sqrt();
    const reach = position.sub(eye).length().min(horizon).toVar();
    const scattered = inscatter(uniforms, steps, eye, ray, enterAtmosphere(eye, ray).min(reach), reach);
    air.assign(scattered.air);
    transmittance.assign(scattered.transmittance);
    const radius = position.length().toVar();
    sunlight.assign(sunlightAt(uniforms, radius, position.div(radius).dot(sun)));
    return cameraProjectionMatrix.mul(cameraViewMatrix).mul(world);
  })();
  return { vertexNode, sample: () => ({ air, transmittance, sunlight }) };
}

/** 地表与云层共用的局部坐标系 */
function surfaceFrame({ sun, center }: GlobeUniforms, vPosition: Vec3, vPole: Vec3) {
  const n = vPosition.normalize().toVar();
  const eye = cameraPosition.sub(center).toVar();
  const ray = vPosition.sub(eye).normalize().toVar();
  const mu = n.dot(sun).toVar();
  const side = vPole.cross(n).toVar();
  const cosLat = side.length().max(0.05).toVar();
  const east = side.div(cosLat).toVar();
  const north = n.cross(east).toVar();
  /** 沿阳光方向移动一个单位高度，贴图坐标改变多少 */
  const toSun = vec2(sun.dot(east).div(cosLat).mul(0.15915), sun.dot(north).mul(0.31831)).toVar();
  return { n, eye, ray, mu, east, north, toSun };
}

const poleDirection = () => varying(modelWorldMatrix.mul(vec4(0, 1, 0, 0)).xyz.normalize());

// ── 地表 ──

const decodeSlope = (encoded: Vec2) => {
  const unit = encoded.mul(255).sub(128).div(127).toVar();
  return unit.sign().mul(unit).mul(unit).mul(SLOPE_LIMIT);
};

function surfaceNodes(uniforms: GlobeUniforms, steps: number, vertexScatter: boolean, detailed: boolean) {
  const { sun, sunPower, reveal, cloudShift, detail } = uniforms;
  const aerial = createAerial(uniforms, steps, vertexScatter);
  const vPosition = varying(relativePosition(uniforms));
  const vPole = poleDirection();
  const vLocal = varying(positionGeometry);

  const fragmentNode = Fn(() => {
    const { n, eye, ray, mu, east, north, toSun } = surfaceFrame(uniforms, vPosition, vPole);
    const view = ray.negate();
    const at = uv();

    // 贴图全部在分支之外采样：WGSL 要求求导发生在一致的控制流里
    const day = uniforms.day.sample(at).rgb.toVar();
    const relief = uniforms.relief.sample(at).rgb.toVar();
    // 云影：从地表沿阳光方向回到云层高度再取云量
    const shadowUv = at.add(vec2(cloudShift, 0)).add(toSun.mul(0.005).div(mu.max(0.2)));
    const shade = smoothstep(0.3, 0.88, uniforms.clouds.sample(shadowUv).r);
    const cityCore = uniforms.night.sample(at).r;
    const cityNear = uniforms.night.sample(at).bias(float(2.5)).r;
    const cityFar = uniforms.night.sample(at).bias(float(4.5)).r;

    const water = smoothstep(0.35, 0.65, relief.z).toVar();
    const grain = float(0).toVar();
    if (detailed) {
      If(detail.greaterThan(0.001), () => {
        grain.assign(detailNoise(vLocal).mul(detail));
      });
    }

    // 地形：坡度夸张后折成法线，低角度的阳光在山脉上拉出明暗
    const slope = decodeSlope(relief.xy).mul(9).mul(water.oneMinus()).toVar();
    const bumped = n.sub(east.mul(slope.x)).sub(north.mul(slope.y)).normalize();
    const diffuse = bumped.dot(sun).max(0).mul(smoothstep(-0.06, 0.06, mu));

    // 陆地提一点饱和度与亮度，海水压深、偏青，海陆对比拉开
    const luma = day.dot(vec3(0.2126, 0.7152, 0.0722));
    const land = mix(vec3(luma), day, 1.18).mul(1.12).mul(grain.mul(0.22).add(1));
    const sea = day.mul(vec3(0.55, 0.92, 1));
    const albedo = mix(land, sea, water).max(0).toVar();

    const { air, transmittance, sunlight } = aerial.sample(eye, ray, vPosition, mu);
    const light = sunlight.toVar();
    const lit = shade.mul(-0.62).add(1).toVar();
    const color = albedo.mul(light).mul(diffuse).mul(lit).toVar();
    // 天光：太阳刚落到地平线下时地面仍有微光
    const skylight = smoothstep(-0.14, 0.35, mu).toVar();
    color.addAssign(albedo.mul(vec3(0.32, 0.52, 0.95)).mul(sunPower).mul(0.028).mul(skylight));

    // 海面：贴近太阳倒影的亮斑（窄波峰加一圈散开的光）与掠射角的天空反射
    const halfway = sun.add(view).normalize();
    const facing = n.add(east.add(north).mul(grain).mul(0.02)).normalize().dot(halfway).max(0).toVar();
    const glint = facing.pow(900).mul(1.5).add(facing.pow(110).mul(0.32));
    const fresnel = n.dot(view).max(0).oneMinus().max(0).pow(5).mul(0.98).add(0.02);
    color.addAssign(light.mul(water).mul(glint).mul(lit).mul(smoothstep(-0.02, 0.12, mu)));
    color.addAssign(vec3(0.18, 0.34, 0.62).mul(water).mul(fresnel).mul(sunPower).mul(0.05).mul(skylight));

    // 城市灯光：城区亮芯加从贴图低分辨率层取的光晕，看起来是灯照亮了空气
    const night = smoothstep(-0.13, 0.05, mu).oneMinus().toVar();
    const core = smoothstep(0.2, 0.9, cityCore).pow(1.5).toVar();
    const haze = smoothstep(0.17, 0.7, cityNear).mul(0.6).add(smoothstep(0.17, 0.6, cityFar).mul(0.4));
    const lights = mix(vec3(1, 0.56, 0.2), vec3(1, 0.84, 0.6), core)
      .mul(core)
      .mul(grain.mul(1.4).add(4.2))
      .add(vec3(1, 0.5, 0.18).mul(haze).mul(0.42));
    color.addAssign(lights.mul(night));
    // 月光：夜半球的海陆轮廓隐约可见
    color.addAssign(albedo.mul(vec3(0.5, 0.68, 1)).mul(0.05).add(vec3(0.0012, 0.0022, 0.0045)).mul(night));

    return vec4(toDisplay(color.mul(transmittance).add(air)), 1).mul(reveal);
  })();
  return { vertexNode: aerial.vertexNode, fragmentNode };
}

// ── 云层 ──

function cloudNodes(uniforms: GlobeUniforms, steps: number, vertexScatter: boolean, detailed: boolean) {
  const { sunPower, reveal, cloudShift, detail } = uniforms;
  const aerial = createAerial(uniforms, steps, vertexScatter);
  const vPosition = varying(relativePosition(uniforms));
  const vPole = poleDirection();
  const vLocal = varying(positionGeometry);

  const fragmentNode = Fn(() => {
    const { n, eye, ray, mu, toSun } = surfaceFrame(uniforms, vPosition, vPole);
    const at = uv().add(vec2(cloudShift, 0)).toVar();
    const raw = uniforms.clouds.sample(at).r.toVar();
    const ahead = uniforms.clouds.sample(at.add(toSun.mul(0.004))).r.toVar();
    const farther = uniforms.clouds.sample(at.add(toSun.mul(0.012))).r.toVar();
    const city = uniforms.night.sample(uv()).bias(float(4)).r.toVar();

    // 薄云的边缘被细部噪声咬碎，放大时不是一团糊
    if (detailed) {
      If(detail.greaterThan(0.001), () => {
        raw.addAssign(detailNoise(vLocal.mul(0.8)).mul(detail).mul(0.16).mul(raw).mul(raw.oneMinus()).mul(4));
      });
    }
    const density = smoothstep(0.3, 0.9, raw);
    const edge = smoothstep(0.02, 0.22, n.dot(ray).negate());
    const alpha = density.mul(0.96).mul(edge).toVar();
    const result = vec4(0).toVar();

    // 没有云的像素不算散射
    If(alpha.greaterThanEqual(0.004), () => {
      // 朝太阳方向云更厚，说明这里被挡住；太阳越低影子越重
      const occlusion = ahead.sub(raw).max(0).mul(1.6).add(farther.sub(raw).max(0).mul(0.9));
      const relief = occlusion.mul(mix(float(2.6), float(0.9), mu.clamp(0, 1))).negate().exp();
      const { air, transmittance, sunlight } = aerial.sample(eye, ray, vPosition, mu);
      const direct = mu.max(0).mul(0.92).add(smoothstep(-0.1, 0.1, mu).mul(0.08));
      const color = sunlight.mul(0.86).mul(direct).mul(relief).toVar();
      color.addAssign(vec3(0.34, 0.52, 0.86).mul(sunPower).mul(0.02).mul(smoothstep(-0.16, 0.3, mu)));

      const night = smoothstep(-0.13, 0.05, mu).oneMinus().toVar();
      color.addAssign(vec3(0.0045, 0.0065, 0.011).mul(night));
      color.addAssign(vec3(1, 0.55, 0.24).mul(smoothstep(0.17, 0.6, city)).mul(0.2).mul(night));

      result.assign(vec4(toDisplay(color.mul(transmittance).add(air)), 1).mul(alpha).mul(reveal));
    });
    return result;
  })();
  return { vertexNode: aerial.vertexNode, fragmentNode };
}

// ── 大气 ──

function atmosphereNodes(uniforms: GlobeUniforms, steps: number) {
  const vPosition = varying(relativePosition(uniforms));
  const fragmentNode = Fn(() => {
    const eye = cameraPosition.sub(uniforms.center).toVar();
    const ray = vPosition.sub(eye).normalize().toVar();
    // 不用 discard：保留提前深度测试，被地表挡住的大半个外壳不进着色器
    const { closest, half } = atmosphereChord(eye, ray);
    const { air } = inscatter(uniforms, steps, eye, ray, closest.sub(half).max(0), closest.add(half));
    const color = toDisplay(air).toVar();
    // 覆盖度取最亮的通道：浅色底上读作一圈蓝，深色底上读作发光，不需要按主题换混合方式
    const coverage = color.x.max(color.y).max(color.z).clamp(0, 1);
    return vec4(color, coverage).mul(uniforms.reveal);
  })();
  return { vertexNode: null, fragmentNode };
}

// ── 材质 ──

export type GlobeLayer = "surface" | "atmosphere" | "clouds";

/** 各档画质的散射步数：地表、云层、大气 */
const SCATTER_STEPS: Record<GlobeLevel, Record<GlobeLayer, number>> = {
  0: { surface: 8, clouds: 6, atmosphere: 16 },
  1: { surface: 5, clouds: 4, atmosphere: 10 },
  2: { surface: 6, clouds: 4, atmosphere: 7 },
  3: { surface: 6, clouds: 4, atmosphere: 7 }
};

export function createLayerMaterial(layer: GlobeLayer, uniforms: GlobeUniforms, level: GlobeLevel, vertexScatter: boolean) {
  const steps = SCATTER_STEPS[level][layer];
  const nodes =
    layer === "surface"
      ? surfaceNodes(uniforms, steps, vertexScatter, level === 0)
      : layer === "clouds"
        ? cloudNodes(uniforms, steps, vertexScatter, level === 0)
        : atmosphereNodes(uniforms, steps);
  const material = new THREE.NodeMaterial();
  material.vertexNode = nodes.vertexNode;
  material.fragmentNode = nodes.fragmentNode;
  material.fog = false;
  material.transparent = true;
  // 着色器直接输出预乘颜色
  material.blending = THREE.CustomBlending;
  material.blendSrc = THREE.OneFactor;
  material.blendDst = THREE.OneMinusSrcAlphaFactor;
  // 地表先画并写深度，挡住大气外壳正对镜头的那片背面
  material.depthWrite = layer === "surface";
  if (layer === "atmosphere") material.side = THREE.BackSide;
  return material;
}
