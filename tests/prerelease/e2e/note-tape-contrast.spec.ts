import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, flourishesDone, seedDashboard } from '../helpers';
import type { Item as WireItem, Note } from '../../../frontend/src/lib/generated/wire';

// Task 133: the tape on a taped note keeps its edge visible on pale paper. Taped notes (top, top corners, all
// corners) on white, yellow, grey, dark and the theme's own paper, in both themes: each tape's edge line, laid over
// the paper, reaches 3:1 with it. Screenshots go to design/feedback/task-133/.

const OUT_DIR = '../../design/feedback/task-133';
const PAPERS: [string, string | undefined][] = [['white', '#ffffff'], ['yellow', '#fff3a3'], ['grey', '#808080'], ['dark', '#1a1a1a'], ['theme', undefined]];
const TAPES: Note['tape'][] = ['top', 'top-corners', 'corners'];
const made: string[] = [];

/** Seed one dashboard through seedDashboard, the wire form (48 columns; a note placed by its corner). */
async function importAll(page: Page, context: BrowserContext) {
  const p = `ntc${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const items: WireItem[] = [];
  TAPES.forEach((tape, r) => PAPERS.forEach(([name, color], c) => items.push({
    id: id(`${tape}-${name}`), kind: 'note', name: `${tape} ${name}`, description: 'Some body text.', size: 'medium',
    placement: { x: c * 5, y: 2 + r * 6 }, note: { shape: 'taped', tape, noteDroop: false }, ...(color ? { color } : {})
  })));
  const d = await seedDashboard(page, context, `tape ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items }]);
  made.push(d.id);
  return { path: d.path, id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

for (const theme of ['light', 'dark'] as const) {
  test(`${theme}: tape's edge line stays visible on white, yellow, grey, dark and theme paper`, async ({ page, context }) => {
    await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
    await page.setViewportSize({ width: 1280, height: 1000 });
    const f = await importAll(page, context);
    await page.goto(f.path);
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
    await expect(page.locator(`.tab-canvas [data-node-id="${f.id('corners-theme')}"]`).first()).toBeVisible();
    await flourishesDone(page);
    // Every tape's edge colour, as drawn, against the paper it lies on: at least 3:1.
    const low = await page.evaluate(() => {
      const lum = (c: number[]) => { const l = c.map((v) => { const s = v / 255; return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4; }); return 0.2126 * l[0] + 0.7152 * l[1] + 0.0722 * l[2]; };
      const rgba = (s: string) => (s.match(/[\d.]+/g) ?? []).map(Number);
      const out: string[] = [];
      let n = 0;
      for (const sh of document.querySelectorAll('.note-shape[data-note-tape]')) {
        const paper = getComputedStyle(sh.querySelector('path.paper')!).fill;
        const bg = rgba(paper).slice(0, 3);
        for (const t of sh.querySelectorAll('path.tape')) {
          const e = rgba(getComputedStyle(t).stroke);
          const a = e[3] ?? 1;
          const mixed = [0, 1, 2].map((i) => e[i] * a + bg[i] * (1 - a));
          const [l1, l2] = [lum(mixed), lum(bg)];
          const cr = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
          n++;
          if (cr < 3) out.push(`${(sh as HTMLElement).dataset.noteTape} on ${paper}: ${cr.toFixed(2)}`);
        }
      }
      return { n, out };
    });
    expect(low.n).toBeGreaterThan(10);
    expect(low.out).toEqual([]);
    await page.screenshot({ path: `${OUT_DIR}/tape-${theme}.png`, clip: { x: 0, y: 40, width: 1280, height: 640 } });
  });
}
