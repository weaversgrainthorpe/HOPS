/**
 * THE text measurer: how wide a piece of text is drawn, in px, at a size and weight in the page's font. One
 * shared canvas (`measureText`), each answer cached by its text, size and weight, so a name is measured once.
 * Used wherever a layout rule needs a text's real width: a folder tab's name (folderShapePaths.tabWantPx), a
 * tile name's longest word (nameFit) and a wide note's lines (noteFit).
 *
 * Without a canvas (tests, a locked-down browser) it answers null, and each caller uses its own estimate.
 * The rules that use it take a measurer as a parameter (`TextMeasure`), so a test can inject one.
 */

/** A text's width in px at `px` size and `weight` (400, 600, 700), or null when it can't be measured. */
export type TextMeasure = (text: string, px: number, weight: number) => number | null;

let ctx: CanvasRenderingContext2D | null | undefined;
let family = '';
const cache = new Map<string, number>();
/** A guard on the cache's size: past it, it starts again (names and notes are far fewer). */
const CACHE_MAX = 5000;

function canvas(): CanvasRenderingContext2D | null {
  if (ctx !== undefined) return ctx;
  ctx = null;
  try {
    if (typeof document === 'undefined') return ctx;
    const c = document.createElement('canvas').getContext('2d');
    if (c && typeof c.measureText === 'function') {
      family = getComputedStyle(document.body).fontFamily || 'system-ui, sans-serif';
      ctx = c;
    }
  } catch {
    // No canvas: callers use their estimate, which only sizes text.
    ctx = null;
  }
  return ctx;
}

/** The page's measurer: the shared canvas, in the page's font (body's font family). */
export const measureTextPx: TextMeasure = (text, px, weight) => {
  const t = String(text ?? '');
  const key = `${weight} ${px} ${t}`;
  const hit = cache.get(key);
  if (hit !== undefined) return hit;
  const m = canvas();
  if (!m) return null;
  m.font = `${weight} ${px}px ${family}`;
  const w = m.measureText(t).width;
  if (!Number.isFinite(w) || w < 0) return null;
  if (cache.size >= CACHE_MAX) cache.clear();
  cache.set(key, w);
  return w;
};
