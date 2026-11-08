import { test, expect, type Page, type BrowserContext, type Locator } from '@playwright/test';
import { getCsrfToken, flourishesDone } from '../helpers';

// Jonathan's rule (2026-11-07): an item displaced on a tab by a resize or a move goes into the gap
// directly below what displaced it, and whatever was below in those columns is pushed down to make
// room — never off to the bottom of the tab. The repro: Services widened with its right handle over
// "New folder" beside it; New folder must show between Services and Development Tools, and one Undo
// puts everything back. REAL mouse drags in Chromium.

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const kid = (id: string, name: string): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0
});

/** Import the repro (3.1's stored form, 24 columns; the import doubles every placement onto 48). */
async function importRepro(page: Page, context: BrowserContext) {
  const p = `pb${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const svc = {
    id: id('svc'), kind: 'folder', name: 'Services', color: '#8b5cf6', display: 'expanded', shape: 'rounded',
    showTitle: true, size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 12, h: 6 },
    content: { children: [kid(id('s1'), 'Alpha'), kid(id('s2'), 'Beta')] }
  };
  const nf = {
    id: id('new'), kind: 'folder', name: 'New folder', display: 'collapsed', shape: 'folder-flat', showTitle: true,
    size: 'medium', contentSize: 'medium', placement: { x: 14, y: 0, w: 2, h: 2 },
    content: { children: [kid(id('n1'), 'Gamma')] }
  };
  const dev = {
    id: id('dev'), kind: 'folder', name: 'Development Tools', color: '#10b981', display: 'expanded', shape: 'rounded',
    showTitle: true, size: 'medium', contentSize: 'medium', placement: { x: 0, y: 6, w: 24, h: 4 },
    content: { children: [kid(id('d1'), 'Delta'), kid(id('d2'), 'Epsilon')] }
  };
  const dash = {
    id: id('dash'), name: `push ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: [svc, nf, dev] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'pb.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const box = async (l: Locator) => {
  await flourishesDone(l.page());
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
};

async function dragTo(page: Page, x0: number, y0: number, x1: number, y1: number) {
  await page.mouse.move(x0, y0);
  await page.mouse.down();
  for (let i = 1; i <= 20; i++) {
    await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
    await page.waitForTimeout(16);
  }
}

for (const width of [1920, 1280]) {
  test(`at ${width}: widening Services over New folder puts New folder directly below Services, above Development Tools; Undo restores`, async ({ page, context }) => {
    await page.setViewportSize({ width, height: 1000 });
    const d = await importRepro(page, context);
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const puts: string[] = [];
    page.on('request', (r) => { if (r.method() === 'PUT') puts.push(r.url()); });
    await page.goto(d.path);
    await expect(node(page, d.id('svc'))).toBeVisible();
    await page.locator('[aria-label="Enter edit mode"]').click();
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await expect(bar).toBeVisible();

    const svc = node(page, d.id('svc')), nf = node(page, d.id('new')), dev = node(page, d.id('dev'));
    const s0 = await box(svc), n0 = await box(nf), v0 = await box(dev);
    expect(Math.abs(n0.y - s0.y)).toBeLessThanOrEqual(2); // side by side at the top
    const cell = s0.width / 24; // Services is 24 of the 48 columns

    // Widen Services with its right handle by 8 columns: it now covers New folder's columns.
    const rh = await box(svc.locator(':scope > [data-resize="right"]'));
    await dragTo(page, rh.x + rh.width / 2, rh.y + rh.height / 2, rh.x + rh.width / 2 + 8 * cell, rh.y + rh.height / 2);
    await page.waitForTimeout(120);
    await expect(page.locator('.drag-layer .reason')).toHaveCount(0);
    await page.mouse.up();
    await expect(bar.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();

    const s1 = await box(svc), n1 = await box(nf), v1 = await box(dev);
    expect(Math.abs(s1.width - 32 * cell)).toBeLessThanOrEqual(2);
    // New folder: directly below Services (top = Services' bottom), in its own columns.
    expect(Math.abs(n1.y - (s1.y + s1.height))).toBeLessThanOrEqual(cell / 2);
    expect(Math.abs(n1.x - n0.x)).toBeLessThanOrEqual(2);
    // Development Tools pushed down below it: reading order Services, New folder, Development Tools.
    // (A minimised folder reserves its stored cells, which may be taller than the tile drawn: the
    // exact cells are checked in the saved layout below.)
    expect(v1.y).toBeGreaterThanOrEqual(n1.y + n1.height - 2);
    expect(v1.y).toBeGreaterThan(v0.y);
    // New folder is on screen, not sent off the bottom of the tab.
    await expect(nf).toBeInViewport();

    // One Undo restores everything; nothing was saved.
    await bar.getByRole('button', { name: /Undo/ }).click();
    const s2 = await box(svc), n2 = await box(nf), v2 = await box(dev);
    for (const [a, b] of [[s2, s0], [n2, n0], [v2, v0]] as const) {
      expect(Math.abs(a.x - b.x)).toBeLessThanOrEqual(2);
      expect(Math.abs(a.y - b.y)).toBeLessThanOrEqual(2);
      expect(Math.abs(a.width - b.width)).toBeLessThanOrEqual(2);
      expect(Math.abs(a.height - b.height)).toBeLessThanOrEqual(2);
    }
    expect(puts).toEqual([]);

    // Redo and save: the stored cells are exactly the rule's.
    await bar.getByRole('button', { name: /Redo/ }).click();
    const save = bar.getByRole('button', { name: /Save/ });
    await expect(save).toBeEnabled();
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await save.click();
    expect((await saved).status()).toBe(200);
    const cfg = await (await page.request.get('/api/config')).json();
    const kids: { id: string; placement: { x: number; y: number; w: number; h: number } }[] =
      cfg.dashboards.find((x: { id: string }) => x.id === d.id('dash')).tabs[0].root.children;
    const at = (id: string) => kids.find((k) => k.id === d.id(id))!.placement;
    expect(at('svc')).toMatchObject({ x: 0, y: 0, w: 32, h: 12 });
    expect(at('new')).toMatchObject({ x: 28, y: 12 }); // own x, top = Services' bottom
    expect(at('dev')).toMatchObject({ x: 0, y: 12 + at('new').h, w: 48 }); // directly below New folder
    expect(errors).toEqual([]);
  });
}
