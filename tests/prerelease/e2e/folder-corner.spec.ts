import { test, expect, type Page } from './fixtures';
import { deleteDashboardsNamed, seedDashboard } from '../helpers';
import type { Folder, Item as WireItem } from '../../../frontend/src/lib/generated/wire';

// Task 9.60: outside a flat folder's rounded corners and beside its tab is the dashboard, in its one colour. In edit mode,
// with a picture that can't be loaded, Chromium drew the dashboard's dark layer there a second time: a dark rectangle.

let made = '';
test.afterEach(async ({ page }) => {
  if (made) await deleteDashboardsNamed(page, [made]);
  made = '';
});

/** The colour just inside the top-right of the folder's box, above its body, and the colour just outside the box there. */
async function besideItsTab(page: Page, folderId: string) {
  const r = (await page.locator(`.tab-canvas [data-node-id="${folderId}"]`).first().boundingBox())!;
  const clip = { x: Math.round(r.x + r.width) - 40, y: Math.round(r.y), width: 60, height: 20 };
  const png = (await page.screenshot({ clip })).toString('base64');
  return page.evaluate(async ({ png, edge }) => {
    const img = new Image();
    img.src = `data:image/png;base64,${png}`;
    await img.decode();
    const c = document.createElement('canvas');
    c.width = img.width;
    c.height = img.height;
    const ctx = c.getContext('2d')!;
    ctx.drawImage(img, 0, 0);
    const at = (x: number) => [...ctx.getImageData(x, 6, 1, 1).data].slice(0, 3).join(',');
    return { inside: at(edge - 12), outside: at(edge + 8) };
  }, { png, edge: 40 });
}

test("a flat folder whose picture can't be loaded has no dark rectangle behind its top corner", async ({ page, context }) => {
  const p = `fc${Date.now().toString(36)}`;
  const tile = (n: string): WireItem => ({ id: `${p}-${n}`, kind: 'link', name: n, icon: 'mdi:server', size: 'medium', link: { url: `https://${n}.example.lan/`, openMode: 'newtab', statusCheck: false } });
  const background: Folder['background'] = { kind: 'slideshow', images: ['preset:smooth-blue.jpg', 'preset:purple-nebula.jpg'], interval: 5, transition: 'crossfade', transitionDuration: 1.5, opacity: 1, fit: 'cover' };
  const inner = (s: string): WireItem => ({ id: `${p}-${s}-in`, kind: 'folder', name: 'Inner', size: 'medium', folder: { open: false, shape: 'folder-outline', showTitle: true, stopsStatusChecks: false, items: [tile(`${s}-deep`)] } });
  const shapes = ['folder-outline', 'folder-flat', 'rounded'] as const;
  const items = shapes.flatMap((shape, i): WireItem[] => [
    { id: `${p}-${shape}`, kind: 'folder', name: 'A rather long name', size: 'medium', placement: { x: i * 16, y: 0, w: 15, h: 12 },
      folder: { open: true, shape, showTitle: true, stopsStatusChecks: false, contentSize: 'medium', background, items: [tile(`${shape}-a`), tile(`${shape}-b`), inner(shape), ...[1, 2, 3, 4, 5, 6].map((n) => tile(`${shape}-${n}`))] } },
    { id: `${p}-${shape}-e`, kind: 'folder', name: 'Empty', size: 'medium', placement: { x: i * 16 + 8, y: 14, w: 8, h: 8 },
      folder: { open: true, shape, showTitle: true, stopsStatusChecks: false, background, items: [] } }
  ]);
  const d = await seedDashboard(page, context, `Corner ${p}`, `/${p}`, [{ id: `${p}-tab`, name: 'Main', stopsStatusChecks: false, items }]);
  made = `Corner ${p}`;
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.addInitScript(() => localStorage.setItem('hops_theme', 'light'));
  await page.route('**/presets/**', (r) => r.abort());
  await page.goto(d.path);
  const flat = `${p}-folder-flat`;
  await expect(page.locator(`.tab-canvas [data-node-id="${flat}"]`).first()).toBeVisible();
  const view = await besideItsTab(page, flat);
  expect(view.inside, 'view mode').toBe(view.outside);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  await expect(page.locator(`[data-node-id="${flat}"] .bg-failed-badge`)).toBeVisible();
  const edit = await besideItsTab(page, flat);
  expect(edit.outside, 'the dashboard beside it').toBe(view.outside);
  expect(edit.inside, 'edit mode').toBe(edit.outside);
});
