/**
 * 登录进站动画的跨页协调（登录页 ↔ 概览页）。
 *
 * 流程见 `components/auth/auth-stage.tsx`：登录成功 → 地球转向浏览器时区所在地并俯冲降落 →
 * 在 View Transition 里跳到控制台 → 新页面从概览页地球的位置以圆形展开。
 *
 * 这里只放三件跨页共享的状态，都是模块级变量（同一个标签页内的客户端导航共享同一份模块实例）：
 *   1. 进站进行中：登录页的 `LoginRedirectGuard` 看到它就不抢先跳转；
 *   2. 概览地球跳过入场：新页面在扩散圆里是实时画面，地球必须一出现就完整，不能再从透明淡入；
 *   3. 概览地球在视口里的圆心与半径：扩散圆从这里、以这个半径起步。
 */

export type EntryGlobe = { x: number; y: number; radius: number };

let active = false;
let skipGlobeIntro = false;
let globe: EntryGlobe | null = null;
let waiters: Array<(value: EntryGlobe) => void> = [];

export function beginConsoleEntry() {
  active = true;
  skipGlobeIntro = true;
  globe = null;
}

export function endConsoleEntry() {
  active = false;
  skipGlobeIntro = false;
  globe = null;
  waiters = [];
}

export function isConsoleEntryActive() {
  return active;
}

/**
 * 概览地球挂载时读：本次是否从登录进站而来。只读不清（严格模式下 useState 的初始化函数会调两次），
 * 进站结束时由 `endConsoleEntry` 清掉，之后的访问照常播入场。
 */
export function shouldSkipGlobeIntro() {
  return skipGlobeIntro;
}

/** 概览地球贴图就位后报告自己在视口里的位置 */
export function announceEntryGlobe(value: EntryGlobe) {
  if (!active) return;
  globe = value;
  const pending = waiters;
  waiters = [];
  pending.forEach((resolve) => resolve(value));
}

/** 等概览地球报告位置；超时返回 null（跳转目标不是概览页、或贴图迟迟不到），调用方退回从视口中心展开 */
export function waitForEntryGlobe(timeoutMs: number): Promise<EntryGlobe | null> {
  if (globe) return Promise.resolve(globe);
  return new Promise((resolve) => {
    const timer = window.setTimeout(() => {
      waiters = waiters.filter((item) => item !== done);
      resolve(null);
    }, timeoutMs);
    const done = (value: EntryGlobe) => {
      window.clearTimeout(timer);
      resolve(value);
    };
    waiters.push(done);
  });
}
