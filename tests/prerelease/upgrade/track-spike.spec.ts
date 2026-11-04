import { test, expect, type Page } from '@playwright/test';

// 3.2 doubles every span (24 -> 48 columns). This spike proves a 48-track formula that Chromium
// draws pixel-identically to 3.1's 24-track grid: 3.1 draws `repeat(24, floor(unit*100)/100 px)`
// columns and `round(unit*100)/100 px` rows; the 48-track candidate draws the same boxes at doubled
// coordinates. Element screenshots are compared as decoded RGBA buffers. Static pages only.

const OLD_COLS = 24;
const ROWS = 6; // old rows drawn
const WIDTHS = [1920, 1280, 1024];
const canvasFor = (vw: number) => vw - 64; // 32 px page padding each side (1856 at 1920)

const floor2 = (v: number) => Math.floor(v * 100) / 100;
const round2 = (v: number) => Math.round(v * 100) / 100;

// Boxes in OLD (24-column) cells: [x, y, w, h], spans 2 and 4, odd and even offsets.
const BOXES: [number, number, number, number][] = [
  [0, 0, 2, 2], [2, 0, 4, 4], [6, 0, 2, 2], [8, 0, 4, 2], [12, 0, 2, 2], [14, 0, 4, 4], [18, 0, 2, 2], [20, 0, 4, 2],
  [1, 2, 2, 2], [7, 2, 2, 2], [9, 2, 4, 4], [19, 2, 2, 2], [21, 2, 2, 2],
  [0, 4, 2, 2], [3, 4, 4, 2], [13, 4, 2, 2], [15, 4, 4, 2], [22, 4, 2, 2]
];

interface Grid { cols: string; rows: string; extra?: string }

/** 3.1's grid, verbatim from ContainerView (trackPx / px). */
function oldGrid(canvas: number): Grid {
  const unit = canvas / OLD_COLS;
  return { cols: `repeat(24, ${floor2(unit)}px)`, rows: `${round2(unit)}px` };
}

/** Split a CSS length into two halves that are each whole 1/64 px (Chromium's LayoutUnit) and sum exactly. */
function pair64(px: number): string {
  const q = Math.floor(px * 64 + 1e-6); // LayoutUnit truncates
  return `${Math.ceil(q / 2) / 64}px ${Math.floor(q / 2) / 64}px`;
}

const CANDIDATES: Record<string, (canvas: number) => Grid> = {
  // A: today's code with columns = 48
  'floor(unit*100)/100': (c) => ({ cols: `repeat(48, ${floor2(c / 48)}px)`, rows: `${round2(c / 48)}px` }),
  // B: each old track halved
  'repeat(24, T T), T=old/2': (c) => {
    const u = c / OLD_COLS;
    const t = floor2(u) / 2, r = round2(u) / 2;
    return { cols: `repeat(24, ${t}px ${t}px)`, rows: `${r}px ${r}px` };
  },
  // C: fr tracks in a box exactly as wide/tall as 3.1's tracks
  'repeat(48, minmax(0,1fr)) in 24*old': (c) => {
    const u = c / OLD_COLS;
    return {
      cols: 'repeat(48, minmax(0, 1fr))', rows: `repeat(${ROWS * 2}, minmax(0, 1fr))`,
      extra: `width:${OLD_COLS * floor2(u)}px;height:${ROWS * round2(u)}px;`
    };
  },
  // D: tracks quantised to 1/64 px independently
  '1/64 px track': (c) => {
    const u = c / 48;
    return { cols: `repeat(48, ${Math.floor(u * 64) / 64}px)`, rows: `${Math.floor(u * 64) / 64}px` };
  },
  // E: each old track split into two whole-1/64 halves that sum to it exactly
  'repeat(24, a b), a+b=old in 1/64 px': (c) => {
    const u = c / OLD_COLS;
    return { cols: `repeat(24, ${pair64(floor2(u))})`, rows: pair64(round2(u)) };
  }
};

function html(vw: number, g: Grid, scale: 1 | 2): string {
  const boxes = BOXES.map(([x, y, w, h], i) =>
    `<div class="b" style="grid-column:${x * scale + 1} / span ${w * scale};grid-row:${y * scale + 1} / span ${h * scale}">` +
    `<span>Tile ${i} w${w}</span></div>`).join('');
  return `<!doctype html><html><head><style>
    html,body{margin:0;background:#fff}
    body{padding:32px;font:13px/1.2 sans-serif;color:#123}
    #canvas{width:${canvasFor(vw)}px;background:#eef}
    #grid{display:grid;grid-template-columns:${g.cols};grid-auto-rows:${g.rows};${g.extra ?? ''}}
    ${g.extra ? `#grid{grid-template-rows:${g.rows}}` : ''}
    .b{box-sizing:border-box;border:1px solid #345;border-radius:8px;background:#9cf;margin:3px;
       display:flex;align-items:center;justify-content:center;overflow:hidden;min-width:0;min-height:0}
  </style></head><body><div id="canvas"><div id="grid">${boxes}</div></div></body></html>`;
}

async function shot(page: Page, vw: number, g: Grid, scale: 1 | 2): Promise<Buffer> {
  await page.setViewportSize({ width: vw, height: 1080 });
  await page.setContent(html(vw, g, scale));
  return page.locator('#canvas').screenshot({ animations: 'disabled' });
}

/** Decode two PNGs in the page and count differing pixels (and their bounding box). */
async function diff(page: Page, a: Buffer, b: Buffer) {
  return page.evaluate(async ([a64, b64]) => {
    const load = async (s: string) => {
      const img = new Image();
      img.src = 'data:image/png;base64,' + s;
      await img.decode();
      const cv = document.createElement('canvas');
      cv.width = img.width; cv.height = img.height;
      const cx = cv.getContext('2d', { colorSpace: 'srgb' })!;
      cx.drawImage(img, 0, 0);
      return { w: img.width, h: img.height, d: cx.getImageData(0, 0, img.width, img.height).data };
    };
    const A = await load(a64), B = await load(b64);
    if (A.w !== B.w || A.h !== B.h) return { size: `${A.w}x${A.h} vs ${B.w}x${B.h}`, pixels: -1, box: '' };
    let n = 0, x0 = 1e9, y0 = 1e9, x1 = -1, y1 = -1;
    for (let i = 0; i < A.d.length; i += 4) {
      if (A.d[i] !== B.d[i] || A.d[i + 1] !== B.d[i + 1] || A.d[i + 2] !== B.d[i + 2] || A.d[i + 3] !== B.d[i + 3]) {
        n++;
        const p = i / 4, x = p % A.w, y = Math.floor(p / A.w);
        x0 = Math.min(x0, x); y0 = Math.min(y0, y); x1 = Math.max(x1, x); y1 = Math.max(y1, y);
      }
    }
    return { size: `${A.w}x${A.h}`, pixels: n, box: n ? `x ${x0}..${x1}, y ${y0}..${y1}` : '' };
  }, [a.toString('base64'), b.toString('base64')] as const);
}

// The chosen formula (Task 4 moves it into geometry.ts as gridTrackStyle).
const WINNER = 'repeat(24, a b), a+b=old in 1/64 px';

test.describe('48-column tracks draw exactly as 3.1 24-column tracks', () => {
  test('candidate survey (informational)', async ({ page }) => {
    for (const vw of WIDTHS) {
      const old = await shot(page, vw, oldGrid(canvasFor(vw)), 1);
      for (const [name, f] of Object.entries(CANDIDATES)) {
        const neu = await shot(page, vw, f(canvasFor(vw)), 2);
        const d = await diff(page, old, neu);
        const same = Buffer.compare(old, neu) === 0;
        console.log(`[spike] ${vw}px | ${name} | png-bytes-equal=${same} | diff-pixels=${d.pixels} ${d.box} (${d.size})`);
      }
    }
  });

  for (const vw of WIDTHS) {
    test(`winner is pixel-identical at ${vw}px`, async ({ page }) => {
      const old = await shot(page, vw, oldGrid(canvasFor(vw)), 1);
      const neu = await shot(page, vw, CANDIDATES[WINNER](canvasFor(vw)), 2);
      const d = await diff(page, old, neu);
      expect(d.pixels, `${WINNER} at ${vw}: ${d.box}`).toBe(0);
      expect(Buffer.compare(old, neu)).toBe(0);
    });
  }

  // Beyond the three named widths: a sweep of awkward widths (odd step, so the unit's fraction varies).
  test('winner is pixel-identical across a width sweep', async ({ page }) => {
    const bad: string[] = [];
    for (let vw = 833; vw <= 2560; vw += 47) {
      const old = await shot(page, vw, oldGrid(canvasFor(vw)), 1);
      const neu = await shot(page, vw, CANDIDATES[WINNER](canvasFor(vw)), 2);
      const d = await diff(page, old, neu);
      if (d.pixels !== 0) bad.push(`${vw}px: ${d.pixels} px ${d.box} ${d.size}`);
    }
    expect(bad).toEqual([]);
  });
});
