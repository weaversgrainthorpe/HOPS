/**
 * "Keep the tabs and Recently used at the top while scrolling" (Settings › Global settings › Look &
 * motion, display.sticky_bars, On by default): which of a dashboard's two bars stay in view under the
 * navbar while it scrolls. THE one rule; Dashboard.svelte draws by it, the drag auto-scroll and the
 * reveal scroll read the band it makes ([data-sticky-bar], --stuck-bars).
 *
 * On a short screen (under SHORT_SCREEN_PX tall: a phone, a small window) only the tabs stay, so the
 * tiles keep most of the screen; Recently used scrolls away. Off: neither sticks, as before.
 */
export const SHORT_SCREEN_PX = 700;

export interface StickyBars {
  tabs: boolean;
  recent: boolean;
}

export function stickyBars(on: boolean, viewportHeight: number): StickyBars {
  if (!on) return { tabs: false, recent: false };
  return { tabs: true, recent: viewportHeight >= SHORT_SCREEN_PX };
}

/** How tall the stuck band is: the bars that stick, stacked. */
export function stuckHeight(s: StickyBars, recentPx: number, tabsPx: number): number {
  return (s.recent ? recentPx : 0) + (s.tabs ? tabsPx : 0);
}
