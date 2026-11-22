import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken } from '../helpers';

// Search closes: Esc closes it from the text field, after a click on a blank part of the panel,
// with focus on a result, and with focus on the page behind; the Esc hint is a button that closes
// it too. Needs Chromium (real layout, real focus).

let seq = 0;
const made: string[] = [];
type Child = Record<string, unknown>;

const kid = (id: string, name: string, extra: Child = {}): Child => ({
  id, kind: 'tile', type: 'link', name, url: `https://${name.toLowerCase().replace(/\W+/g, '')}.example.lan/`, icon: 'mdi:lan',
  openMode: 'newtab', size: 'medium', order: 0, ...extra
});
const folder = (id: string, name: string, box: Child | null, children: Child[], extra: Child = {}): Child => ({
  id, kind: 'folder', name, display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
  ...(box ? { placement: box } : {}), content: { children }, ...extra
});

// Tab "Main": a plain tile. Tab "Media": Downloads (minimised) > Archive > Sonarr.
async function setup(page: Page, context: BrowserContext) {
  const p = `srchc${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `Search ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [
      { id: id('t1'), name: 'Main', order: 0, root: { columns: 24, children: [kid(id('plain'), 'Plainone', { placement: { x: 0, y: 0, w: 2, h: 2 } })] } },
      {
        id: id('t2'), name: 'Media', order: 1,
        root: { columns: 24, children: [
          folder(id('dl'), 'Downloads', { x: 0, y: 0, w: 12, h: 9 }, [
            folder(id('arch'), 'Archive', null, [kid(id('sonarr'), 'Sonarr')])
          ], { display: 'collapsed' })
        ] }
      }
    ]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 's.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
    expect(typeof rev).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

async function search(page: Page, q: string) {
  await expect(page.locator('.tab-canvas')).toBeVisible(); // the page is up before '/' is pressed
  await page.keyboard.press('/');
  const input = page.getByRole('textbox', { name: /search tiles/i });
  await expect(input).toBeVisible();
  await input.fill(q);
  return input;
}


const panel = (page: Page) => page.getByRole('dialog', { name: /^search (this|all|the loaded) dashboard/i });

test.describe('search closes', () => {
  test('Esc closes from the text field', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.goto(f.path);
    const input = await search(page, 'sonarr');
    await input.press('Escape');
    await expect(panel(page)).toHaveCount(0);
  });

  test('Esc closes after clicking a blank part of the panel', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.goto(f.path);
    const input = await search(page, 'sonarr');
    await expect(page.getByRole('button', { name: /Sonarr/ })).toHaveCount(1);
    await expect(input).toBeFocused();
    await panel(page).locator('.search-input-row').click({ position: { x: 150, y: 5 } });
    await expect(input).not.toBeFocused(); // the click really left the field, so Esc is tested from elsewhere
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
  });

  test('Esc closes with focus on a result button', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.goto(f.path);
    const input = await search(page, 'sonarr');
    await expect(page.getByRole('button', { name: /Sonarr/ })).toHaveCount(1);
    await input.press('Tab'); // the result (the close button is in the head, before the box)
    await expect(page.getByRole('button', { name: /Sonarr/ })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
  });

  test('Esc closes with focus on the page behind (body)', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.goto(f.path);
    await search(page, 'sonarr');
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
  });

  test('the standard × close button (as every dialog has) closes search', async ({ page, context }) => {
    const f = await setup(page, context);
    await page.goto(f.path);
    await search(page, 'sonarr');
    const close = page.getByRole('button', { name: 'Close search' });
    await expect(close).toHaveClass(/\bclose-btn\b/);
    await expect(close.locator('kbd')).toHaveCount(0);
    // At the top right of the pop-up, as in every dialog.
    const pb = (await panel(page).boundingBox())!;
    const cb = (await close.boundingBox())!;
    expect(pb.x + pb.width - (cb.x + cb.width), 'near the right edge').toBeLessThan(24);
    expect(cb.y - pb.y, 'in the head, at the top').toBeLessThan(24);
    // One line on a desktop: the title, the scope toggle and the × (it never wraps under the title).
    const tb = (await panel(page).locator('.search-title').boundingBox())!;
    const sb = (await panel(page).locator('.scope-switch').boundingBox())!;
    for (const [what, b] of [['title', tb], ['scope toggle', sb]] as const) {
      expect(Math.abs((b.y + b.height / 2) - (cb.y + cb.height / 2)), `the ${what} is on the ×'s line`).toBeLessThan(cb.height / 2);
    }
    await close.click();
    await expect(panel(page)).toHaveCount(0);
  });

  // 375: a phone. 560: a narrow window wider than the phone width, where the pop-up is narrower than its
  // full width; the × must not wrap there either.
  for (const width of [375, 560]) test(`at ${width} px the title and the × keep the first line, the × at the top right`, async ({ page, context }) => {
    const f = await setup(page, context);
    await page.setViewportSize({ width, height: 700 });
    await page.goto(f.path);
    await search(page, 'sonarr');
    const close = page.getByRole('button', { name: 'Close search' });
    const pb = (await panel(page).boundingBox())!;
    const cb = (await close.boundingBox())!;
    const tb = (await panel(page).locator('.search-title').boundingBox())!;
    expect(pb.x + pb.width - (cb.x + cb.width), 'near the right edge').toBeLessThan(24);
    expect(cb.y - pb.y, 'in the head, at the top').toBeLessThan(24);
    expect(Math.abs((tb.y + tb.height / 2) - (cb.y + cb.height / 2)), 'the title is on the ×\'s line').toBeLessThan(cb.height / 2);
    const sb = await panel(page).locator('.scope-switch').boundingBox();
    expect(sb, 'on a dashboard search has its scope toggle').not.toBeNull();
    expect(sb!.y, 'the scope toggle is under them').toBeGreaterThanOrEqual(cb.y + cb.height - 1);
    expect(sb!.x + sb!.width, 'inside the pop-up').toBeLessThanOrEqual(pb.x + pb.width + 0.5);
    await close.click();
    await expect(panel(page)).toHaveCount(0);
  });
});
