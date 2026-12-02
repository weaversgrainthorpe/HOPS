import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import type { Item as WireItem, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Dashboard setting "New item size" in a REAL browser: set to Large, a new tile and a new folder are
// Large, an existing tile is untouched, Save + reload keeps it, and Medium again makes Medium items.

const made: string[] = [];
test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const cfg = await (await page.request.get('/api/config')).json();
    const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup ${id}: ${r.status()}`).toBeTruthy();
  }
});

/** Seed two Medium link tiles (the wire form, through seedDashboard). */
async function importDash(page: Page, context: BrowserContext) {
  const p = `nis${Date.now().toString(36)}`;
  const tile = (key: string, name: string, x: number): WireItem => ({
    id: `${p}-${key}`, kind: 'link', name, size: 'medium', placement: { x, y: 0 }, link: { statusCheck: false, url: `https://${key}.example.lan/`, openMode: 'newtab' }
  });
  const tabs: WireTab[] = [{ stopsStatusChecks: false, id: `${p}-tab`, name: 'Main', items: [tile('old', 'Old tile', 0), tile('two', 'Second tile', 8)] }];
  const d = await seedDashboard(page, context, `size ${p}`, `/${p}`, tabs);
  made.push(d.id);
  return { path: d.path, dashId: d.id };
}

async function stored(page: Page, dashId: string) {
  const d = await readDashboard(page, dashId);
  const kids = d.tabs[0].items;
  return { dash: d, size: (n: string) => kids.find((k) => k.name === n)?.size };
}

async function setSize(page: Page, label: string) {
  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByRole('tab', { name: 'Settings' }).click();
  await expect(dlg.getByText('The size of tiles and folders you add from now on. Tiles and folders you already have keep their size.')).toBeVisible();
  // The shared SizeSlider (Task 74 D3): Home to the smallest, then one step right per size.
  const slider = dlg.getByRole('slider', { name: 'Size for new tiles and folders' });
  const SIZES = ['Small', 'Small+', 'Medium', 'Medium+', 'Large'];
  await slider.focus();
  await slider.press('Home');
  for (let i = 0; i < SIZES.indexOf(label); i++) await slider.press('ArrowRight');
  await expect(slider).toHaveAttribute('aria-valuetext', label);
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
}

test('New item size: Large makes new tiles and folders Large; existing items keep theirs; saved; Medium again', async ({ page, context }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 900 });
  const f = await importDash(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  const bar = page.getByRole('toolbar', { name: 'Editing' });
  await setSize(page, 'Large');

  await bar.getByRole('button', { name: 'Add tile' }).click();
  let dlg = page.getByRole('dialog', { name: 'New tile' });
  await dlg.locator('input#name').fill('Big tile');
  await dlg.locator('input#url').fill('https://big.example.lan/');
  await dlg.getByRole('button', { name: 'Create' }).click();
  await expect(dlg).toHaveCount(0);

  await bar.getByRole('button', { name: 'Add folder' }).click();
  dlg = page.getByRole('dialog', { name: 'New folder' });
  await dlg.locator('#folder-name').fill('Big folder');
  await dlg.getByRole('button', { name: 'Create' }).click();
  await expect(dlg).toHaveCount(0);
  await page.waitForTimeout(2500); // animations are 1.5-2 s

  const oldBox = (await page.locator('[data-node-id$="-old"]').boundingBox())!;
  const bigBox = (await page.locator('[data-testid], [data-node-id]').filter({ hasText: 'Big tile' }).first().boundingBox())!;
  expect(oldBox && bigBox).toBeTruthy();
  expect(Math.abs(bigBox.width / oldBox.width - 2)).toBeLessThan(0.15);

  await bar.getByRole('button', { name: /Save/ }).click();
  await expect(bar).toHaveCount(0, { timeout: 15_000 }).catch(() => {});
  let s = await stored(page, f.dashId);
  expect(s.size('Big tile')).toBe('large');
  expect(s.size('Big folder')).toBe('large');
  expect(s.size('Old tile')).toBe('medium');
  expect(s.dash.newItemSize).toBe('large');

  // Reload: the setting is kept.
  await page.reload();
  await page.locator('[aria-label="Enter edit mode"]').click();
  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByRole('tab', { name: 'Settings' }).click();
  await expect(dlg.getByRole('slider', { name: 'Size for new tiles and folders' })).toHaveAttribute('aria-valuetext', 'Large');
  await dlg.getByRole('button', { name: 'Cancel' }).click();

  // Back to Medium: new items are Medium again, the Large ones stay Large.
  await setSize(page, 'Medium');
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tile' }).click();
  dlg = page.getByRole('dialog', { name: 'New tile' });
  await dlg.locator('input#name').fill('Plain tile');
  await dlg.locator('input#url').fill('https://plain.example.lan/');
  await dlg.getByRole('button', { name: 'Create' }).click();
  await expect(dlg).toHaveCount(0);
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
  await expect.poll(async () => (await stored(page, f.dashId)).size('Plain tile')).toBe('medium');
  s = await stored(page, f.dashId);
  expect(s.size('Big tile')).toBe('large');
  expect('newItemSize' in s.dash).toBe(false);
  expect(errors).toEqual([]);
});

test('New item size: a folder made by merging two tiles is closed at the New item size', async ({ page, context }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1280, height: 900 });
  const f = await importDash(page, context);
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await setSize(page, 'Large');
  const a = (await page.locator('[data-node-id$="-old"]').boundingBox())!;
  const b = (await page.locator('[data-node-id$="-two"]').boundingBox())!;
  const x0 = a.x + a.width / 2, y0 = a.y + a.height / 2;
  await page.mouse.move(x0, y0);
  await page.mouse.down();
  const x1 = b.x + b.width / 2, y1 = b.y + b.height / 2;
  for (let i = 1; i <= 20; i++) {
    await page.mouse.move(x0 + ((x1 - x0) * i) / 20, y0 + ((y1 - y0) * i) / 20);
    await page.waitForTimeout(16);
  }
  await page.waitForTimeout(700);
  await expect(page.locator('.drag-layer .cue')).toHaveText(/^\s*Make a folder\s*$/i);
  await page.mouse.up();
  const dlg = page.getByRole('dialog', { name: 'Edit folder' });
  await dlg.getByRole('button', { name: /^Save/ }).click();
  await page.waitForTimeout(2500); // animations are 1.5-2 s
  const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
  await expect(save).toBeEnabled();
  await save.click();
  await expect.poll(async () => (await readDashboard(page, f.dashId)).tabs[0].items.find((n) => n.kind === 'folder')?.size ?? null).toBe('large');
  const folder = (await readDashboard(page, f.dashId)).tabs[0].items.find((n) => n.kind === 'folder')!;
  expect(folder.folder?.contentSize, 'Medium contents: absent (empty = Medium, decision 5)').toBeUndefined();
  expect(folder.folder?.items?.map((c) => c.size)).toEqual(['medium', 'medium']);
});
