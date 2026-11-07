import { test, expect, type Page, type BrowserContext } from '@playwright/test';
import { getCsrfToken } from '../helpers';

// Batch T part 3 in a REAL browser: a note tile may have an icon. Without one it is text only, as
// before; with one it is drawn like a link tile (name above, icon in the middle, as much body text as
// fits below) and the hover popup shows the full text. Clicking a note never does anything.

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

const body = 'A long note body that goes on and on, far more text than fits under the icon of a medium tile. '.repeat(3).trim();

async function importNotes(page: Page, context: BrowserContext) {
  const p = `ni${Date.now().toString(36)}`;
  const note = (id: string, name: string, x: number, extra: Record<string, unknown> = {}) => ({
    id: `${p}-${id}`, kind: 'tile', type: 'note', name, url: '', description: body, openMode: 'newtab',
    size: 'medium', order: 0, placement: { x, y: 0, w: 4, h: 4 }, ...extra
  });
  const cfg = await (await page.request.get('/api/config')).json();
  const dash = {
    id: `${p}-dash`, name: `notes ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-tab`, name: 'Main', order: 0, root: { columns: 48, children: [
      note('plain', 'Plain note', 0),
      note('iconed', 'Iconed note', 6, { icon: 'mdi:note-text' })
    ] } }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'notes.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { path: `/${p}`, id: (s: string) => `${p}-${s}` };
}

test('a note with an icon: name, icon, the text that fits; the full text on hover; a click does nothing', async ({ page, context }) => {
  const f = await importNotes(page, context);
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(f.path);

  const plain = page.locator(`[data-node-id="${f.id('plain')}"] button.entry`);
  await expect(plain.locator('.note-title')).toHaveText('Plain note');
  await expect(plain.locator('.icon')).toHaveCount(0);

  const iconed = page.locator(`[data-node-id="${f.id('iconed')}"] button.entry`);
  await expect(iconed).toHaveClass(/note-with-icon/);
  const name = await iconed.locator('.tc-name').boundingBox();
  const icon = await iconed.locator('.icon').boundingBox();
  const desc = iconed.locator('.tc-desc');
  const descBox = await desc.boundingBox();
  const tileBox = await iconed.boundingBox();
  expect(name && icon && descBox && tileBox).toBeTruthy();
  expect(name!.y + name!.height).toBeLessThanOrEqual(icon!.y + 1);
  expect(icon!.y + icon!.height).toBeLessThanOrEqual(descBox!.y + 1);
  expect(descBox!.y + descBox!.height).toBeLessThanOrEqual(tileBox!.y + tileBox!.height + 1); // nothing spills out
  // Only part of the long text fits: it is clipped, not overflowing.
  expect(await desc.evaluate((n) => n.scrollHeight > n.clientHeight)).toBe(true);

  // Hover: the full text.
  await iconed.hover();
  await expect(page.getByTestId('hover-card')).toContainText(body);

  // A click does nothing: no new page, no dialog.
  const pages = context.pages().length;
  await iconed.click();
  await page.waitForTimeout(300);
  expect(context.pages().length).toBe(pages);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  expect(errors).toEqual([]);
});

test('the tile dialog: a note keeps the icon it is given, and a note without one stays text only', async ({ page, context }) => {
  const f = await importNotes(page, context);
  await page.goto(f.path);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await page.locator(`[data-node-id="${f.id('iconed')}"]`).dblclick();
  const dlg = page.getByRole('dialog', { name: 'Edit tile' });
  await expect(dlg.getByLabel('Body text')).toBeVisible();
  await expect(dlg.getByRole('button', { name: /Edit icon/ })).toContainText('mdi:note-text');
  await dlg.getByLabel('Name *').fill('Iconed note 2');
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.locator(`[data-node-id="${f.id('iconed')}"] .tc-name`)).toHaveText('Iconed note 2');
  await expect(page.locator(`[data-node-id="${f.id('iconed')}"] .icon`)).toHaveCount(1);
  await expect(page.locator(`[data-node-id="${f.id('plain')}"] .note-title`)).toHaveText('Plain note');
});
