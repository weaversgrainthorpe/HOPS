import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken, flourishesDone } from '../helpers';

// Batch D (Jonathan, checkpoint B, 2026-11-06): "if there is not enough space for a folder to open or
// have a new tile/folder added then it paginates. there should never be a 'not enough space' type
// message". A box is always drawn at its saved size, in view and edit mode alike; a folder open in it
// is drawn whole where it fits, else on the box's next page, else it takes a whole page and pages its
// own items. Jonathan's case: Services (28 x 12) holding New folder, Google duplicated inside it.

const made: string[] = [];
type Child = Record<string, unknown>;
type AnyNode = { id: string; content?: { children: AnyNode[] } };
let seq = 0;

const tile = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase()}.example.lan/`, icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0, ...extra
});

async function importDash(page: Page, context: BrowserContext, kids: (id: (s: string) => string) => { svc: Child[]; nf: Child[] }) {
  const p = `fpg${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const k = kids(id);
  const nf = { id: id('new'), kind: 'folder', name: 'New folder', display: 'collapsed', shape: 'folder-flat', showTitle: true, size: 'medium', contentSize: 'medium', content: { children: k.nf } };
  const svc = { id: id('svc'), kind: 'folder', name: 'Services', color: '#8b5cf6', opacity: 0.95, display: 'expanded', shape: 'rounded', showTitle: true, size: 'medium', contentSize: 'medium', placement: { x: 0, y: 0, w: 14, h: 6 }, content: { children: [...k.svc, nf] } };
  const dev = { id: id('dev'), kind: 'folder', name: 'Development Tools', color: '#10b981', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium', placement: { x: 0, y: 6, w: 14, h: 4 }, content: { children: [tile(id('a'), 'A'), tile(id('b'), 'B')] } };
  const dash = { id: id('dash'), name: p, order: 0, path: `/${p}`, revision: 1, settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null }, tabs: [{ id: id('tab'), name: 'Main', order: 0, root: { columns: 24, children: [svc, dev] } }] };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, multipart: { file: { name: 'p.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } } });
  expect(r.status(), await r.text()).toBe(200);
  made.push(id('dash'));
  return { path: `/${p}`, id };
}
test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok(), `cleanup ${id}`).toBeTruthy();
  }
});

const node = (page: Page, id: string) => page.locator(`.tab-canvas [data-node-id="${id}"]`).first();
const inPlace = (page: Page, id: string) => page.locator(`.tab-canvas [data-open-in-place="${id}"]`).first();
async function rect(l: Locator) {
  await flourishesDone(l.page());
  const b = await l.boundingBox();
  if (!b) throw new Error('no box');
  return b;
}
type Box = { x: number; y: number; width: number; height: number };
const inside = (a: Box, b: Box) => a.x >= b.x - 1 && a.y >= b.y - 1 && a.x + a.width <= b.x + b.width + 1 && a.y + a.height <= b.y + b.height + 1;
const same = (a: Box, b: Box) => Math.abs(a.x - b.x) < 1 && Math.abs(a.y - b.y) < 1 && Math.abs(a.width - b.width) < 1 && Math.abs(a.height - b.height) < 1;
/** Never a "not enough room" note, anywhere. */
async function noNote(page: Page) {
  await expect(page.locator('[data-folder-open-no-room]')).toHaveCount(0);
  await expect(page.locator('.tab-canvas')).not.toContainText(/not enough (room|space)/i);
}
/** The ids an open folder shows on each of its own pages (its page bar walked from the first). */
async function reachInside(page: Page, folderId: string, box: Box): Promise<string[]> {
  const block = inPlace(page, folderId);
  const body = block.locator(':scope > .inplace-body');
  // Its navigator is in its own bar (« ‹ … x y z … › »: no ‹ on the first page, no › on the last).
  const bar = block.locator(':scope > .inplace-header nav.inplace-pages');
  const seen: string[] = [];
  const shown = async () => {
    const ids = await body.locator(':scope > .page > [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!));
    for (const i of ids) expect(inside(await rect(block.locator(`[data-node-id="${i}"]`).first()), box), `${i} inside the box`).toBe(true);
    return ids;
  };
  if ((await bar.count()) === 0) return shown();
  const at = async () => Number(await body.getAttribute('data-folder-page'));
  const prev = bar.getByRole('button', { name: 'Previous page' });
  while ((await prev.count()) > 0) {
    const p = await at();
    await prev.click();
    await expect.poll(at).toBe(p - 1);
  }
  for (;;) {
    seen.push(...(await shown()));
    const next = bar.getByRole('button', { name: 'Next page' });
    if ((await next.count()) === 0) break;
    const p = await at();
    await next.click();
    await expect.poll(at).toBe(p + 1);
  }
  return seen;
}

for (const width of [900, 1280]) {
  test.describe(`a folder that does not fit pages; the box never grows, at ${width}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.setViewportSize({ width, height: 1000 });
    });

    test('edit mode: Google duplicated 8 times inside New folder: never a note, the box never changes size, every copy reachable, Save keeps them', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => ({ svc: [], nf: [tile(id('google'), 'Google'), tile(id('github'), 'GitHub'), tile(id('youtube'), 'YouTube')] }));
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      const devAt = await rect(node(page, d.id('dev')));
      const size = await rect(svc);
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      for (let i = 0; i < 8; i++) {
        await node(page, d.id('google')).click({ button: 'right' });
        await page.getByRole('menuitem', { name: 'Duplicate' }).click();
        await flourishesDone(page);
        await noNote(page);
        expect(same(await rect(svc), size), `copy ${i + 1}: Services keeps its size`).toBe(true);
        expect(same(await rect(node(page, d.id('dev'))), devAt), `copy ${i + 1}: the box below never moves`).toBe(true);
        await expect(inPlace(page, d.id('new'))).toBeVisible();
        expect(inside(await rect(inPlace(page, d.id('new'))), size), `copy ${i + 1}: New folder inside Services`).toBe(true);
      }
      // Past the box's page (at 900: Services is 488 x 209 px), it pages inside itself; every item is
      // reached through its page bar.
      if (width === 900) await expect(inPlace(page, d.id('new')).locator(':scope > .inplace-header nav.inplace-pages')).toBeVisible();
      const ids = await reachInside(page, d.id('new'), size);
      expect(ids).toHaveLength(11);
      expect(new Set(ids).size).toBe(11);
      // Save keeps them all.
      const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
      const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
      await save.click();
      expect((await saved).status()).toBe(200);
      const cfg = await (await page.request.get('/api/config')).json();
      const tab = cfg.dashboards.find((x: { id: string }) => x.id === d.id('dash')).tabs[0];
      const box = tab.root.children.find((c: AnyNode) => c.id === d.id('svc')) as AnyNode;
      const nf = box.content!.children.find((c) => c.id === d.id('new')) as AnyNode;
      expect(nf.content!.children.map((c) => c.id).sort()).toEqual([...ids].sort());
    });

    test('view mode: a New folder of 12 items opens in Services at its size, pages inside itself, never a note', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => ({ svc: [], nf: Array.from({ length: 12 }, (_, i) => tile(id(`n${i}`), `N${i}`)) }));
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      const size = await rect(svc);
      const devAt = await rect(node(page, d.id('dev')));
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await noNote(page);
      expect(same(await rect(svc), size), 'Services keeps its size').toBe(true);
      expect(same(await rect(node(page, d.id('dev'))), devAt), 'the box below never moves').toBe(true);
      const ids = await reachInside(page, d.id('new'), size);
      expect(ids).toEqual(Array.from({ length: 12 }, (_, i) => d.id(`n${i}`)));
      // Same in edit mode.
      await page.locator('[aria-label="Enter edit mode"]').click();
      await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible();
      // Entering edit mode closes folders opened inside folders (round 4d, one state): open it again.
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await noNote(page);
      expect(same(await rect(svc), size), 'edit mode: Services keeps its size').toBe(true);
    });

    test('a tile before New folder and no room for the opened block beside or below it: the block is on a later page, shown', async ({ page, context }) => {
      const d = await importDash(page, context, (id) => ({
        svc: Array.from({ length: 10 }, (_, i) => tile(id(`g${i}`), `G${i}`)),
        nf: Array.from({ length: 6 }, (_, i) => tile(id(`n${i}`), `N${i}`))
      }));
      await page.goto(d.path);
      const svc = node(page, d.id('svc'));
      await expect(svc).toBeVisible();
      const size = await rect(svc);
      await node(page, d.id('new')).locator('.folder-collapsed-tile').click();
      await expect(inPlace(page, d.id('new'))).toBeVisible();
      await noNote(page);
      const bar = svc.locator(':scope > .folder-body > nav.page-bar');
      await expect(bar).toBeVisible();
      // It is on the last page (the tiles before it fill the pages before), and that page is shown.
      // "Page x of n" describes the navigator.
      const of = (await bar.evaluate((n) => document.getElementById(n.getAttribute('aria-describedby')!)!.textContent))!;
      const last = Number(/of (\d+)/.exec(of)![1]);
      expect(last).toBeGreaterThan(1);
      await expect(bar.locator('[aria-current="page"]')).toHaveText(String(last));
      expect(inside(await rect(inPlace(page, d.id('new'))), size)).toBe(true);
      expect(same(await rect(svc), size)).toBe(true);
      // The pages before: the tiles before it, in order.
      const before: string[] = [];
      for (let p = 1; p < last; p++) {
        // Page p: its number when the navigator shows it, else « then › to it.
        const num = bar.getByRole('button', { name: `Page ${p}`, exact: true });
        if (await num.count()) await num.click();
        else {
          await bar.getByRole('button', { name: 'First page' }).click();
          for (let q = 1; q < p; q++) await bar.getByRole('button', { name: 'Next page' }).click();
        }
        before.push(...(await svc.locator(':scope > .folder-body > .page > [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')!))));
      }
      expect(before).toEqual(Array.from({ length: 10 }, (_, i) => d.id(`g${i}`)));
      await expect(inPlace(page, d.id('new'))).toHaveCount(0);
    });
  });
}
