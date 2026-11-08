import { test, expect, type Page, type BrowserContext } from '@playwright/test';
import { getCsrfToken } from '../helpers';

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

async function importDash(page: Page, context: BrowserContext) {
  const p = `nis${Date.now().toString(36)}`;
  const cfg = await (await page.request.get('/api/config')).json();
  const dash = {
    id: `${p}-dash`, name: `size ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [
      { id: `${p}-old`, kind: 'tile', type: 'link', name: 'Old tile', url: 'https://old.example.lan/', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 } }
    ] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'd.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, dashId: dash.id };
}

async function stored(page: Page, dashId: string) {
  const r = await page.request.get('/api/config');
  expect(r.ok()).toBeTruthy();
  const d = (await r.json()).dashboards.find((x: { id: string }) => x.id === dashId);
  const kids = d.tabs[0].root.children as { name: string; size: string }[];
  return { dash: d, size: (n: string) => kids.find((k) => k.name === n)?.size };
}

async function setSize(page: Page, label: string) {
  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByRole('tab', { name: 'Settings' }).click();
  await expect(dlg.getByText('The size of tiles and folders you add from now on. Items you already have keep their size.')).toBeVisible();
  await dlg.getByLabel('New item size').selectOption({ label });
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
  await expect(dlg.getByLabel('New item size')).toHaveValue('large');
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
