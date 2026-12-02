// Text outside the dialogs on EVERY theme preset × light/dark — the settings
// section titles (large text, >= 3:1) and the navbar's active Edit toggle (white on the warning
// fill, >= 4.5:1), and the editing bar's ticked-row buttons (T4: text >= 4.5:1 on the button, the
// button >= 3:1 against the bar; an off button's text >= 3:1).
import { test, expect, type Locator, type Page } from './fixtures';
import { getCsrfToken, closeContext, releaseEditLeases, seedDashboard } from '../helpers';
import type { Item as WireItem, Folder } from '../../../frontend/src/lib/generated/wire';

const PRESETS = ['default', 'metallic', 'modern', 'subtle', 'cyberpunk', 'sunset', 'ocean', 'forest'];

/** The element's text colour against the opaque colour behind it. */
async function contrast(l: Locator) {
  return l.evaluate((el) => {
    const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
    const px = (css: string) => {
      probe.clearRect(0, 0, 1, 1);
      probe.fillStyle = '#000';
      probe.fillStyle = css;
      probe.fillRect(0, 0, 1, 1);
      return Array.from(probe.getImageData(0, 0, 1, 1).data);
    };
    const lum = (c: number[]) => {
      const [r, g, b] = c.slice(0, 3).map((x) => {
        const s = x / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      });
      return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    };
    let bg = [255, 255, 255, 255];
    for (let e: Element | null = el; e; e = e.parentElement) {
      const c = px(getComputedStyle(e).backgroundColor);
      if (c[3] === 255) { bg = c; break; }
    }
    const fg = px(getComputedStyle(el).color);
    const x = lum(fg), y = lum(bg);
    return { ratio: (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05), fg: getComputedStyle(el).color, bg: `rgb(${bg.slice(0, 3)})` };
  });
}

async function usePreset(page: Page, mode: string, preset: string) {
  await page.addInitScript(([t, p]) => {
    localStorage.setItem('hops_theme', t);
    localStorage.setItem('hops_theme_preset', p);
  }, [mode, preset]);
}

let dashId = '';
let dashPath = '';
let prefix = ''; // the seeded items' id prefix
test.beforeAll(async ({ browser }) => {
  const context = await browser.newContext({ storageState: 'auth.json' });
  const page = await context.newPage();
  const p = `pc${Date.now().toString(36)}`;
  prefix = p;
  // The wire form, seeded through seedDashboard: 3.1's 24-column cells doubled; a tile placed by its corner.
  const link = (id: string, name: string, url: string, look: Partial<WireItem> = {}): WireItem => ({
    id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', link: { url, openMode: 'newtab', statusCheck: false }, ...look
  });
  const shut = (id: string, name: string, shape: Folder['shape'], items: WireItem[], look: Partial<WireItem> = {}): WireItem => ({
    id, kind: 'folder', name, size: 'medium', ...look, folder: { open: false, shape, showTitle: true, stopsStatusChecks: false, contentSize: 'medium', items }
  });
  const d = await seedDashboard(page, context, `Preset contrast ${p}`, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false, items: [
    { ...link(`${p}-t`, 'Router', 'https://router.example.lan/'), placement: { x: 0, y: 0 } },
    // Task 34: closed folders, one in the theme's colour and one coloured, whose previews are mini tiles.
    // Fix round 1 (I-2): mini folders too — a nested folder in the parent's own colour (empty: the plain
    // glyph) and one with no colour on a coloured parent (its shape).
    shut(`${p}-fn`, 'Folder nested', 'rounded', [
      shut(`${p}-fn-same`, 'Same', 'folder-flat', [], { color: '#8b5cf6' }),
      shut(`${p}-fn-none`, 'None', 'folder-flat', [link(`${p}-fn-none-a`, 'A', 'https://a.example.lan/')]),
      // Fix round 2 (I-A): Rounded, the default look, in the parent's own colour (its shape, not the glyph).
      shut(`${p}-fn-round`, 'Round', 'rounded', [link(`${p}-fn-round-a`, 'B', 'https://b.example.lan/')], { color: '#8b5cf6' })
    ], { color: '#8b5cf6', placement: { x: 8, y: 12, w: 14, h: 10 } }),
    ...([['themed', undefined], ['purple', '#8b5cf6']] as const).map(([n, color], i) =>
      shut(`${p}-f${n}`, `Folder ${n}`, 'rounded', [
        link(`${p}-f${n}-a`, 'Plain', 'https://a.example.lan/'),
        link(`${p}-f${n}-b`, 'Red', 'https://b.example.lan/', { color: '#dc2626' })
      ], { ...(color ? { color } : {}), placement: { x: 8 + 16 * i, y: 0, w: 14, h: 10 } }))
  ] }]);
  dashId = d.id;
  dashPath = d.path;
  await closeContext(context);
});

test.afterAll(async ({ browser }) => {
  const context = await browser.newContext({ storageState: 'auth.json' });
  const page = await context.newPage();
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === dashId)?.revision;
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(dashId)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect(r.ok(), `cleanup: ${r.status()}`).toBeTruthy();
  await closeContext(context);
});

for (const mode of ['dark', 'light'] as const) {
  test(`${mode}: settings section titles are >= 3:1 (large text) on every preset`, async ({ page }) => {
    for (const preset of PRESETS) {
      await usePreset(page, mode, preset);
      await page.goto('/settings/discovery');
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      const title = page.locator('.section-title').first();
      await expect(title).toBeVisible();
      const c = await contrast(title);
      expect(c.ratio, `${preset}: section title ${c.fg} on ${c.bg}`).toBeGreaterThanOrEqual(3);
    }
  });

  test(`${mode}: the active Edit toggle's text is >= 4.5:1 on every preset`, async ({ page }) => {
    for (const preset of PRESETS) {
      await usePreset(page, mode, preset);
      await page.goto(dashPath);
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      await page.locator('[aria-label="Enter edit mode"]').click();
      const toggle = page.locator('.edit-toggle.active');
      await expect(toggle).toBeVisible();
      await page.mouse.move(5, 600); // not hovered: the resting active look
      const label = toggle.locator('.edit-label');
      const c = await contrast((await label.count()) ? label : toggle);
      expect(c.ratio, `${preset}: Edit toggle ${c.fg} on ${c.bg}`).toBeGreaterThanOrEqual(4.5);
    }
  });

  test(`${mode}: the ticked row's buttons read on every preset (T4): text >= 4.5:1 on the button, the button >= 3:1 on the bar`, async ({ page }) => {
    for (const preset of PRESETS) {
      await usePreset(page, mode, preset);
      await page.goto(dashPath);
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      await page.locator('[aria-label="Enter edit mode"]').click();
      const tile = page.locator(`.tab-canvas [data-node-id="${prefix}-t"]`).first();
      await tile.hover();
      await tile.locator(':scope > [data-tick-box]').click();
      const bar = page.getByRole('toolbar', { name: 'Ticked items' });
      await expect(bar).toBeVisible();
      await page.mouse.move(5, 600); // nothing hovered: the resting look
      const found = await bar.locator('button').evaluateAll((btns) => {
        const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
        const px = (css: string) => {
          probe.clearRect(0, 0, 1, 1);
          probe.fillStyle = '#000';
          probe.fillStyle = css;
          probe.fillRect(0, 0, 1, 1);
          return Array.from(probe.getImageData(0, 0, 1, 1).data);
        };
        const over = (t: number[], u: number[], a: number) => [0, 1, 2].map((i) => t[i] * a + u[i] * (1 - a));
        const lum = (c: number[]) => {
          const [r, g, b] = c.slice(0, 3).map((x) => {
            const s = x / 255;
            return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
          });
          return 0.2126 * r + 0.7152 * g + 0.0722 * b;
        };
        const ratio = (a: number[], b: number[]) => {
          const x = lum(a), y = lum(b);
          return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
        };
        const barEl = btns[0].closest('.selection-bar')!;
        const barBg = px(getComputedStyle(barEl).backgroundColor);
        return btns.map((b) => {
          const cs = getComputedStyle(b);
          const off = b.getAttribute('aria-disabled') === 'true' || (b as HTMLButtonElement).disabled;
          const o = Number(cs.opacity);
          const own = px(cs.backgroundColor);
          // The button's fill (its own alpha, then its opacity) over the bar, and its text over that.
          const fill = over(own, barBg, (own[3] / 255) * o);
          const fg = px(cs.color);
          const text = over(fg, fill, (fg[3] / 255) * o);
          // Its edge: its fill, or a solid border of its own (Delete's), against the bar.
          const bc = px(cs.borderTopColor);
          const border = parseFloat(cs.borderTopWidth) > 0 && cs.borderTopStyle !== 'none' ? ratio(over(bc, barBg, (bc[3] / 255) * o), barBg) : 0;
          return { name: (b.textContent ?? '').trim(), off, text: ratio(text, fill), edge: Math.max(ratio(fill, barBg), border) };
        });
      });
      expect(found.length, `${preset}: the bar has buttons`).toBeGreaterThan(3);
      for (const f of found) {
        expect(f.text, `${preset}: "${f.name}" text on its button${f.off ? ' (off)' : ''}`).toBeGreaterThanOrEqual(f.off ? 3 : 4.5);
        if (!f.off) expect(f.edge, `${preset}: "${f.name}" button against the bar`).toBeGreaterThanOrEqual(3);
      }
    }
  });
}

// Task 34: a closed folder's preview draws its items as mini tiles; each one's edge stays >= 3:1 against
// the folder it sits on (a non-text edge), in a themed and a coloured folder, in two presets, light and dark.
for (const mode of ['dark', 'light'] as const) {
  test(`${mode}: a closed folder's mini tiles keep a 3:1 edge against the folder (two presets)`, async ({ page }) => {
    for (const preset of ['default', 'sunset']) {
      await usePreset(page, mode, preset);
      await page.goto(dashPath);
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      for (const n of ['themed', 'purple']) {
        const face = page.locator(`.tab-canvas [data-node-id="${prefix}-f${n}"] .folder-collapsed-tile`);
        await expect(face.locator('[data-mini="tile"]')).toHaveCount(2);
        const found = await face.evaluate((faceEl) => {
          const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
          const px = (css: string) => {
            probe.clearRect(0, 0, 1, 1);
            probe.fillStyle = '#000';
            probe.fillStyle = css;
            probe.fillRect(0, 0, 1, 1);
            return Array.from(probe.getImageData(0, 0, 1, 1).data);
          };
          const over = (t: number[], u: number[], a: number) => [0, 1, 2].map((i) => t[i] * a + u[i] * (1 - a));
          const lum = (c: number[]) => {
            const [r, g, b] = c.slice(0, 3).map((x) => {
              const s = x / 255;
              return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
            });
            return 0.2126 * r + 0.7152 * g + 0.0722 * b;
          };
          const ratio = (a: number[], b: number[]) => {
            const x = lum(a), y = lum(b);
            return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
          };
          // What is behind the folder: the first opaque background above it.
          let page = [255, 255, 255, 255];
          for (let e: Element | null = faceEl.closest('.tab-canvas'); e; e = e.parentElement) {
            const c = px(getComputedStyle(e).backgroundColor);
            if (c[3] === 255) { page = c; break; }
          }
          // The folder's drawn colour: its surface's colour at its opacity over that.
          const col = faceEl.querySelector('.folder-surface-color') as HTMLElement;
          const cs = getComputedStyle(col);
          const own = px(cs.backgroundColor);
          const folderBg = over(own, page, (own[3] / 255) * Number(cs.opacity));
          return Array.from(faceEl.querySelectorAll('[data-mini="tile"]')).map((m) => {
            const ms = getComputedStyle(m);
            const edge = px(ms.borderTopColor);
            return {
              name: m.getAttribute('aria-label'),
              width: parseFloat(ms.borderTopWidth),
              ratio: ratio(over(edge, folderBg, edge[3] / 255), folderBg),
              edge: ms.borderTopColor, bg: `rgb(${folderBg.map(Math.round)})`
            };
          });
        });
        for (const f of found) {
          expect(f.width, `${preset}/${n}: "${f.name}" has an edge`).toBeGreaterThanOrEqual(1);
          expect(f.ratio, `${preset}/${n}: "${f.name}" edge ${f.edge} on ${f.bg}`).toBeGreaterThanOrEqual(3);
        }
      }
    }
  });
}

// Fix round 1 (I-2): a mini folder's edge (along its shape, or around its plain glyph) is drawn in the closed
// folder's text colour, so it keeps >= 3:1 against the folder even in the folder's own colour.
for (const mode of ['dark', 'light'] as const) {
  test(`${mode}: a closed folder's mini folders keep a 3:1 edge against the folder (two presets)`, async ({ page }) => {
    for (const preset of ['default', 'sunset']) {
      await usePreset(page, mode, preset);
      await page.goto(dashPath);
      await expect(page.locator('html')).toHaveAttribute('data-theme', mode);
      const face = page.locator(`.tab-canvas [data-node-id="${prefix}-fn"] .folder-collapsed-tile`);
      await expect(face.locator('[data-mini="folder"]')).toHaveCount(3);
      const found = await face.evaluate((faceEl) => {
        const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
        const px = (css: string) => {
          probe.clearRect(0, 0, 1, 1);
          probe.fillStyle = '#000';
          probe.fillStyle = css;
          probe.fillRect(0, 0, 1, 1);
          return Array.from(probe.getImageData(0, 0, 1, 1).data);
        };
        const over = (t: number[], u: number[], a: number) => [0, 1, 2].map((i) => t[i] * a + u[i] * (1 - a));
        const lum = (c: number[]) => {
          const [r, g, b] = c.slice(0, 3).map((x) => {
            const s = x / 255;
            return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
          });
          return 0.2126 * r + 0.7152 * g + 0.0722 * b;
        };
        const ratio = (a: number[], b: number[]) => {
          const x = lum(a), y = lum(b);
          return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
        };
        let pageBg = [255, 255, 255, 255];
        for (let e: Element | null = faceEl.closest('.tab-canvas'); e; e = e.parentElement) {
          const c = px(getComputedStyle(e).backgroundColor);
          if (c[3] === 255) { pageBg = c; break; }
        }
        const col = faceEl.querySelector('.folder-surface-color') as HTMLElement;
        const cs = getComputedStyle(col);
        const own = px(cs.backgroundColor);
        const folderBg = over(own, pageBg, (own[3] / 255) * Number(cs.opacity));
        return Array.from(faceEl.querySelectorAll('[data-mini="folder"]')).map((m) => {
          const plain = m.getAttribute('data-mini-inside') === 'glyph';
          // The edge as drawn: the glyph's stroke, or the shape's edge path stroke.
          const edgeEl = plain ? m.querySelector('[data-mini-glyph] path') : m.querySelector('path[data-mini-edge]') ?? m.querySelector('[data-mini-edge]');
          if (!edgeEl) return { name: m.getAttribute('aria-label'), plain, ratio: 0, edge: 'none', bg: '' };
          const cs2 = getComputedStyle(edgeEl);
          const st = edgeEl.tagName.toLowerCase() === 'path' ? cs2.stroke : cs2.boxShadow.match(/rgba?\([^)]*\)/)?.[0] ?? 'none';
          const edge = px(st);
          return { name: m.getAttribute('aria-label'), plain, ratio: ratio(over(edge, folderBg, edge[3] / 255), folderBg), edge: st, bg: `rgb(${folderBg.map(Math.round)})` };
        });
      });
      expect(found.map((x) => x.plain)).toEqual([true, false, false]);
      for (const x of found) expect(x.ratio, `${preset}: "${x.name}" edge ${x.edge} on ${x.bg}`).toBeGreaterThanOrEqual(3);
      // The painted pixels (fix round 2, I-A: an edge drawn under the surface had the right style and showed
      // nothing): the Rounded mini folder in the parent's own colour, at its left edge, against the parent.
      const round = face.locator('[data-mini="folder"]').nth(2);
      const rb = (await round.boundingBox())!;
      const shot = (await page.screenshot({ clip: { x: rb.x - 3, y: rb.y, width: rb.width + 6, height: rb.height } })).toString('base64');
      const painted = await page.evaluate(async ({ png, w, h }) => {
        const img = new Image();
        img.src = `data:image/png;base64,${png}`;
        await img.decode();
        const c = document.createElement('canvas');
        c.width = img.width;
        c.height = img.height;
        const g = c.getContext('2d')!;
        g.drawImage(img, 0, 0);
        const sx = img.width / (w + 6);
        const at = (x: number, y: number) => Array.from(g.getImageData(Math.round(x * sx), Math.round(y * sx), 1, 1).data);
        const lum = (c: number[]) => {
          const [r, gg, b] = c.slice(0, 3).map((x) => {
            const s = x / 255;
            return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
          });
          return 0.2126 * r + 0.7152 * gg + 0.0722 * b;
        };
        const ratio = (a: number[], b: number[]) => {
          const x = lum(a), y = lum(b);
          return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
        };
        const mid = h / 2;
        const outside = at(1, mid); // the parent folder, just left of the mini
        let best = 0;
        for (const dx of [3, 3.5, 4, 4.5]) best = Math.max(best, ratio(at(dx, mid), outside));
        return { best, outside: `rgb(${outside.slice(0, 3)})` };
      }, { png: shot, w: rb.width, h: rb.height });
      expect(painted.best, `${preset}: Rounded mini folder's painted edge on ${painted.outside}`).toBeGreaterThanOrEqual(3);
    }
  });
}
