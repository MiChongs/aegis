/**
 * 地球的画质分级：起始档位的判定与按实际帧间隔降档（纯逻辑，由 scripts/globe-quality.test.mjs 覆盖）。
 *
 *   0 高    逐像素散射、细部噪声、可换 8K 贴图
 *   1 中    散射步数减少，贴图最高 4K
 *   2 低    散射改在顶点上算，贴图 2K，不开多重采样，常态 20 帧
 *   3 静态  没有可用的显卡加速：只画静止画面，登录后直接跳转
 */
export type GlobeLevel = 0 | 1 | 2 | 3;

export type GlobeProfile = {
  /** 设备像素比上限 */
  maxPixelRatio: number;
  /** 画布像素总数上限，大屏幕按它收分辨率 */
  maxPixels: number;
  /** 常态（没有入场、俯冲等动画时）两帧的间隔 */
  idleInterval: number;
  /** 散射放在顶点上算 */
  vertexScatter: boolean;
};

export const GLOBE_PROFILES: Record<GlobeLevel, GlobeProfile> = {
  0: { maxPixelRatio: 1.5, maxPixels: 3_700_000, idleInterval: 1000 / 30, vertexScatter: false },
  1: { maxPixelRatio: 1.25, maxPixels: 1_800_000, idleInterval: 1000 / 30, vertexScatter: false },
  2: { maxPixelRatio: 1, maxPixels: 800_000, idleInterval: 1000 / 20, vertexScatter: true },
  3: { maxPixelRatio: 1, maxPixels: 800_000, idleInterval: Infinity, vertexScatter: true }
};

export type DeviceTraits = {
  /** WebGPU 或 WebGL 报告的显卡名称，取不到时为空串 */
  gpu: string;
  /** navigator.deviceMemory（GB），浏览器不提供时为 undefined */
  memory?: number;
  cores?: number;
  mobile: boolean;
  saveData: boolean;
};

const SOFTWARE_GPU = /swiftshader|llvmpipe|softpipe|software|basic render/i;
const WEAK_GPU = /mali-(4|t)|adreno[^0-9]*[1-5]\d\d\b|powervr|videocore|intel[^,]*(gma|hd graphics( [2-6]\d{2,3})?\b(?! 7))/i;
const INTEGRATED_GPU = /intel|mali|\barm\b|adreno|radeon(\(tm\))? (vega \d+ )?graphics|xclipse/i;

/** 没有显卡加速，由处理器模拟 */
export const isSoftwareGpu = (gpu: string) => SOFTWARE_GPU.test(gpu);

/** 首次访问的起始档位：宁可起低一点，画面稳定比清晰重要 */
export function initialLevel({ gpu, memory, cores, mobile, saveData }: DeviceTraits): GlobeLevel {
  if (SOFTWARE_GPU.test(gpu)) return 3;
  if (saveData || WEAK_GPU.test(gpu) || (memory ?? 8) <= 2 || (cores ?? 8) <= 2) return 2;
  if (mobile || INTEGRATED_GPU.test(gpu) || (memory ?? 8) <= 4 || (cores ?? 8) <= 4) return 1;
  return 0;
}

export function pixelRatioFor(level: GlobeLevel, width: number, height: number, devicePixelRatio: number) {
  const { maxPixelRatio, maxPixels } = GLOBE_PROFILES[level];
  return Math.min(devicePixelRatio || 1, maxPixelRatio, Math.sqrt(maxPixels / Math.max(width * height, 1)));
}

export type TextureTier = "2k" | "4k" | "8k";

/** 画面上地表每弧度占多少物理像素，决定需要哪一档贴图（2K 贴图每弧度 326 个纹素，以此类推） */
export function textureTierFor(level: GlobeLevel, pixelsPerRadian: number, maxTextureSize: number): TextureTier {
  if (level >= 2 || pixelsPerRadian <= 420) return "2k";
  if (level === 1 || pixelsPerRadian <= 900 || maxTextureSize < 8192) return "4k";
  return "8k";
}

/** 帧间隔中位数高于它就算跟不上（约 42 帧以下） */
const SLOW_MS = 24;
/** 慢到这个程度一次降两档 */
const VERY_SLOW_MS = 60;
/** 降档后帧间隔至少要缩短到原来的多少，否则瓶颈不在画质 */
const IMPROVED_RATIO = 0.85;
/** 帧间隔不超过它、降档又没有改善，按被系统限帧处理；更慢的是整机性能不足，继续降档 */
const CAPPED_MS = 40;
const WINDOW_MS = 700;
const MIN_SAMPLES = 10;
/** 换档后先丢掉这么久的样本，避开重新编译与上传 */
const SETTLE_MS = 500;
/** 比这更长的间隔是标签页切换或整页卡顿，不计入 */
const OUTLIER_MS = 400;

/**
 * 帧率调节器：每次浏览器回调喂一个帧间隔，返回应当切换到的档位（不变时返回 null）。
 *
 * 只降不升，来回切换本身就是卡顿。唯一的例外：稳定在 30 帧左右、降档后没有改善，
 * 说明是省电模式把页面限到了 30 帧，退回降档前的档位并停止调节。
 */
export class FrameGovernor {
  private samples: number[] = [];
  private elapsed = 0;
  private skip = 0;
  private locked = false;
  private previous: { level: GlobeLevel; median: number } | null = null;

  level: GlobeLevel;

  constructor(level: GlobeLevel) {
    this.level = level;
  }

  /** 循环暂停过，之前攒的样本作废 */
  reset() {
    this.samples = [];
    this.elapsed = 0;
  }

  sample(delta: number): GlobeLevel | null {
    if (this.locked || this.level === 3 || delta <= 0 || delta > OUTLIER_MS) return null;
    if (this.skip > 0) {
      this.skip -= delta;
      return null;
    }
    this.samples.push(delta);
    this.elapsed += delta;
    if (this.elapsed < WINDOW_MS || this.samples.length < MIN_SAMPLES) return null;

    const median = this.samples.sort((a, b) => a - b)[this.samples.length >> 1]!;
    this.reset();
    if (median <= SLOW_MS) {
      this.previous = null;
      return null;
    }
    if (this.previous && median > this.previous.median * IMPROVED_RATIO && median <= CAPPED_MS) {
      this.locked = true;
      return this.move(this.previous.level);
    }
    if (this.level === 2) {
      // 低档仍然很慢才停掉动画；勉强能动就保留
      if (median <= VERY_SLOW_MS) return null;
      this.previous = null;
      return this.move(3);
    }
    this.previous = { level: this.level, median };
    return this.move(Math.min(2, this.level + (median > VERY_SLOW_MS ? 2 : 1)) as GlobeLevel);
  }

  private move(level: GlobeLevel) {
    this.level = level;
    this.skip = SETTLE_MS;
    return level;
  }
}
