import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import type { Item as WireItem, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Folders are sized at a 1920 desktop cell. On a narrower grid (1024 here) a folder is still drawn at its
// SAVED size, in view and edit mode alike (Task 38, the owner's ruling: the same size, the same pages,
// whether editing or not; 3.1's render-only growth is gone). What does not fit at its size there is on its
// page bar or drawn smaller and named, never clipped silently. Synthetic data only.

const made: string[] = [];
// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid; a folder's items are an
// ordered list with no placements.
const kid = (id: string, name: string): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }
});

async function importDash(page: Page, context: BrowserContext) {
  const p = `rc${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const kids = (n: number, tag: string) => Array.from({ length: n }, (_, i) => kid(id(`${tag}${i}`), `${tag}${i}`));
  const tabs: WireTab[] = [{ stopsStatusChecks: false,
    id: id('tab'), name: 'Main', items: [
      // A tab shape at 3.1's Medium minimum (48 x 8) with a full row: too short for one row at 1024. A save refuses
      // a folder below its minimum, so this seeding succeeding says 48 x 8 is at or above it.
      { id: id('infra'), kind: 'folder', name: 'Infra', placement: { x: 0, y: 0, w: 48, h: 8 },
        folder: { stopsStatusChecks: false, open: true, shape: 'folder-flat', showTitle: true, contentSize: 'medium', items: kids(11, 'I') } },
      { ...kid(id('next'), 'Next'), placement: { x: 0, y: 8 } }
    ]
  }];
  const d = await seedDashboard(page, context, `Reference ${p}`, `/${p}`, tabs);
  made.push(d.id);
  return { path: d.path, id, dash: d.id };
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

test('1024: the folder is drawn at its saved size in view and edit mode alike, its page drawn, nothing silent', async ({ page, context }) => {
  await page.setViewportSize({ width: 1024, height: 900 });
  const { path, id, dash } = await importDash(page, context);
  await page.goto(path);
  const infra = page.locator(`.tab-canvas [data-node-id="${id('infra')}"]`).first();
  const next = page.locator(`.tab-canvas [data-node-id="${id('next')}"]`).first();
  await expect(infra).toBeVisible();

  const look = async (mode: string) => {
    // Its page drawn (batch D2, R5: never a "too small" note in place of its contents); what does not show at
    // its size is reachable (its page bar) or named (its note), visibly.
    await expect(infra.locator('[data-folder-too-small]'), mode).toHaveCount(0);
    await expect(infra.locator('[data-folder-page-content]'), mode).toHaveCount(1);
    await expect(infra, mode).not.toContainText(/too small/i);
    await expect(infra.locator(':scope > .folder-body > .page-bar, [data-folder-item-too-big], [data-folder-notes-in-bar]').first(), mode).toBeVisible();
    const i = (await infra.boundingBox())!, n = (await next.boundingBox())!;
    expect(n.y, `${mode}: the tile below never overlaps`).toBeGreaterThanOrEqual(i.y + i.height - 1);
    // The items it shows and how many pages it has (its page bar's "Page n of m").
    const shown = await infra.locator(':scope > .folder-body [data-folder-page-content] [data-container-id] > [data-node-id]').evaluateAll((els) => els.map((e) => e.getAttribute('data-node-id')));
    const pages = (await infra.locator(':scope > .folder-body nav.page-bar [aria-live]').evaluateAll((els) => els.map((e) => e.textContent?.trim()))).join(' ') || 'one page';
    return { i, n, shown, pages };
  };
  const v = await look('view mode');
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  const e = await look('edit mode');
  expect(Math.abs(e.i.height - v.i.height), 'the same height in both modes').toBeLessThanOrEqual(1);
  expect(Math.abs(e.n.y - v.n.y), 'the tile below at the same row in both modes').toBeLessThanOrEqual(1);
  expect(e.shown, 'the same items on its page in both modes').toEqual(v.shown);
  expect(v.shown.length, 'it shows items').toBeGreaterThan(0);
  expect(e.pages, 'the same page count in both modes').toBe(v.pages);

  // The stored box is still 48 x 8.
  const stored = (await readDashboard(page, dash)).tabs[0].items.find((n) => n.id === id('infra'))!;
  expect([stored.placement?.w, stored.placement?.h]).toEqual([48, 8]);
});

test('1920 (the reference): the same folder is drawn at its saved size, with no note in either mode', async ({ page, context }) => {
  await page.setViewportSize({ width: 1920, height: 1000 });
  const { path, id } = await importDash(page, context);
  await page.goto(path);
  const infra = page.locator(`.tab-canvas [data-node-id="${id('infra')}"]`).first();
  await expect(infra.locator('[data-folder-page-content] .cell')).toHaveCount(11);
  await expect(infra.locator('[data-folder-item-too-big], [data-folder-notes-in-bar]')).toHaveCount(0);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(infra.locator('[data-folder-page-content] .cell')).toHaveCount(11);
});
