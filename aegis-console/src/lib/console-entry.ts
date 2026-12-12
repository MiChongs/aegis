/**
 * 登录进站动画的跨页协调（登录页 ↔ 根布局里的 SignInBackdrop ↔ 概览页）。
 *
 * 流程：登录成功 → 卡片退场 → SignInBackdrop 把星空与地球提到最上层，地球转向浏览器时区所在地俯冲；
 * 俯冲的同时在下面跳到控制台 → 概览地球就位后报告位置 → 过渡地球缩小并移到那里与它叠合 →
 * 星空以地球为圆心开出一个逐渐扩大的洞，露出控制台，过渡地球淡出，交接给真正的概览地球。
 *
 * 状态都是模块级变量（同一个标签页内的客户端导航共享同一份模块实例），对 React 暴露为外部 store：
 *   1. 进站进行中：SignInBackdrop 据此在跳转后继续挂载；登录页的跳转守卫据此不抢先跳转；
 *   2. 概览地球跳过入场：它必须一出现就完整，过渡地球才能与它叠合交接；
 *   3. 概览地球在视口里的圆心与半径：过渡地球归位的目标；
 *   4. 进站编排：由 SignInBackdrop 注册（它持有地球与路由），登录页触发。
 */

export type EntryGlobe = { x: number; y: number; radius: number };

let active = false;
let skipGlobeIntro = false;
let globe: EntryGlobe | null = null;
let waiters: Array<(value: EntryGlobe) => void> = [];
let runner: ((target: string) => Promise<void>) | null = null;
const listeners = new Set<() => void>();

const notify = () => listeners.forEach((listener) => listener());

export function subscribeConsoleEntry(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function isConsoleEntryActive() {
  return active;
}

export function beginConsoleEntry() {
  active = true;
  skipGlobeIntro = true;
  globe = null;
  notify();
}

export function endConsoleEntry() {
  active = false;
  skipGlobeIntro = false;
  globe = null;
  waiters = [];
  notify();
}

/**
 * 概览地球挂载时读：本次是否从登录进站而来。只读不清（严格模式下 useState 的初始化函数会调两次），
 * 进站结束时由 `endConsoleEntry` 清掉，之后的访问照常播入场。
 */
export function shouldSkipGlobeIntro() {
  return skipGlobeIntro;
}

/** 概览地球入场完成后报告自己在视口里的位置 */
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

/** SignInBackdrop 注册进站编排；卸载时注销 */
export function registerEntryRunner(run: (target: string) => Promise<void>) {
  runner = run;
  return () => {
    if (runner === run) runner = null;
  };
}

/** 登录页触发进站编排；没有注册者（不该发生）时返回 false，调用方直接跳转 */
export async function runConsoleEntry(target: string) {
  if (!runner) return false;
  await runner(target);
  return true;
}
