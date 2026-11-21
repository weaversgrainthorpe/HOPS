// Form controls (consistency audit F1, F2; Task 55), in a real browser. Every text field and select
// in the tile, folder, tab and dashboard dialogs has the one global look: the same background, and
// text at least 16px (iOS never zooms in) that grows with the text size. A Colour background is
// picked with the shared swatch picker, and a stored colour that isn't a swatch keeps a swatch of its
// own. Synthetic data only. HOPS_SHOTS_DIR (test tooling only) saves screenshots for review.
import { test, expect, type Page, type BrowserContext, type Locator } from './fixtures';
import { getCsrfToken } from '../helpers';
import * as path from 'node:path';

const made: string[] = [];
const SHOTS = process.env.HOPS_SHOTS_DIR;

async function importDash(page: Page, context: BrowserContext) {
  const p = `fc${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const dash = {
    id: id('dash'), name: `fields ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: {
      statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null,
      editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null
    },
    background: { type: 'color', value: '#123457' },
    tabs: [{
      id: id('tab'), name: 'Main', order: 0,
      root: {
        columns: 24,
        children: [
          { id: id('a'), kind: 'tile', type: 'link', name: 'Router', url: 'https://router.example.lan/', icon: 'mdi:router', color: '#123457', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 2, h: 2 } },
          {
            id: id('f'), kind: 'folder', name: 'Lab', display: 'expanded', shape: 'rounded', size: 'medium', contentSize: 'medium',
            placement: { x: 4, y: 0, w: 6, h: 4 },
            content: { children: [{ id: id('k'), kind: 'tile', type: 'link', name: 'Inside', url: 'https://inside.example.lan/', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0 }] }
          }
        ]
      }
    }]
  };
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: 2, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'fc.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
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
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(context) }
    });
    expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
});

/** Every visible text field and select in a dialog: its computed text size and background. */
async function fieldLooks(dlg: Locator): Promise<{ what: string; size: number; bg: string }[]> {
  return dlg.evaluate((root) =>
    Array.from(root.querySelectorAll<HTMLElement>('input, select, textarea'))
      .filter((el) => !/^(checkbox|radio|range|color|file|hidden)$/.test((el as HTMLInputElement).type || ''))
      .filter((el) => el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden')
      .map((el) => ({
        what: el.getAttribute('aria-label') || el.id || el.className || el.tagName,
        size: parseFloat(getComputedStyle(el).fontSize),
        bg: getComputedStyle(el).backgroundColor
      }))
  );
}

async function expectOneLook(dlg: Locator, where: string, minPx: number) {
  const looks = await fieldLooks(dlg);
  expect(looks.length, `${where}: has fields`).toBeGreaterThan(0);
  for (const l of looks) expect.soft(l.size, `${where}: ${l.what} text size`).toBeGreaterThanOrEqual(minPx);
  expect.soft(new Set(looks.map((l) => l.bg)).size, `${where}: one field background (${JSON.stringify(looks)})`).toBe(1);
  return looks;
}

async function enterEdit(page: Page, at: string) {
  await page.goto(at);
  await page.locator('[aria-label="Enter edit mode"]').click();
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
}

async function editNode(page: Page, nodeId: string, title: string) {
  await page.locator(`.tab-canvas [data-node-id="${nodeId}"]`).first().click({ button: 'right', position: { x: 12, y: 12 } });
  await page.getByRole('menuitem', { name: 'Edit' }).click();
  const dlg = page.getByRole('dialog', { name: title });
  await expect(dlg).toBeVisible();
  return dlg;
}

test('fields in the tile, folder, tab and dashboard dialogs: one look, 16px or more, following the text size', async ({ page, context }) => {
  test.setTimeout(90_000);
  const d = await importDash(page, context);
  await page.setViewportSize({ width: 1024, height: 900 });
  await enterEdit(page, d.path);

  const tile = await editNode(page, d.id('a'), 'Edit tile');
  const tileLook = await expectOneLook(tile, 'Edit tile', 16);
  if (SHOTS) await tile.screenshot({ path: path.join(SHOTS, 'task-55-tile-fields-1024.png') });
  await page.keyboard.press('Escape');

  const folder = await editNode(page, d.id('f'), 'Edit folder');
  const folderLook = await expectOneLook(folder, 'Edit folder', 16);
  await page.keyboard.press('Escape');

  await page.getByRole('tab', { name: 'Switch to Main tab' }).dblclick();
  const tab = page.getByRole('dialog', { name: 'Edit tab' });
  await expect(tab).toBeVisible();
  const tabLook = await expectOneLook(tab, 'Edit tab', 16);
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  const dash = page.getByRole('dialog', { name: 'Edit dashboard' });
  const dashLook = await expectOneLook(dash, 'Edit dashboard', 16);
  // The dialogs open from one another: their fields match each other too.
  expect(new Set([tileLook, folderLook, tabLook, dashLook].map((l) => `${l[0].size}|${l[0].bg}`)).size).toBe(1);
  await page.keyboard.press('Escape');

  // Extra large text (20px): the fields grow with it.
  await page.evaluate(() => localStorage.setItem('hops_text_size', 'xlarge'));
  await enterEdit(page, d.path);
  const big = await editNode(page, d.id('a'), 'Edit tile');
  await expectOneLook(big, 'Edit tile, Extra large text', 20);
  await page.keyboard.press('Escape');
  await page.evaluate(() => localStorage.removeItem('hops_text_size'));
});

test('at 720 px, the narrowest window that edits (narrower windows can\'t edit, Task 109), the fields stay 16px or more, and nothing scrolls sideways', async ({ page, context }) => {
  const d = await importDash(page, context);
  // Edit mode starts wide; the open dialog then goes to 720 px.
  await page.setViewportSize({ width: 1024, height: 800 });
  await enterEdit(page, d.path);
  const tile = await editNode(page, d.id('a'), 'Edit tile');
  await page.setViewportSize({ width: 720, height: 800 });
  await expect(tile).toBeVisible();
  await expectOneLook(tile, 'Edit tile at 720px', 16);
  const sideways = await tile.evaluate((el) => {
    const body = el.querySelector<HTMLElement>('.modal-body, [class*="body"]') ?? el;
    return body.scrollWidth - body.clientWidth;
  });
  expect(sideways, 'the dialog does not scroll sideways').toBeLessThanOrEqual(1);
  if (SHOTS) await tile.screenshot({ path: path.join(SHOTS, 'task-55-tile-fields-720.png') });
});

test('a Colour background uses the swatch picker; a stored non-swatch colour keeps its own swatch', async ({ page, context }) => {
  const d = await importDash(page, context);
  await page.setViewportSize({ width: 1024, height: 900 });
  await enterEdit(page, d.path);
  await page.getByRole('button', { name: 'Edit dashboard' }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByRole('tab', { name: 'Background' }).click();
  const panel = dlg.getByRole('tabpanel', { name: 'Background' });
  const kept = panel.getByRole('button', { name: 'Your colour' });
  await expect(kept).toHaveAttribute('aria-pressed', 'true');
  await expect(kept).toHaveCSS('background-color', 'rgb(18, 52, 87)');
  await expect(panel.getByRole('button', { name: 'None (use theme default)' })).toHaveCount(0);
  // The on/off is a checkbox with its On/Off word.
  const show = panel.getByRole('checkbox', { name: 'Show background picture' });
  await expect(show).toBeChecked();
  await expect(panel.locator('label.onoff')).toHaveText('On');
  if (SHOTS) await panel.screenshot({ path: path.join(SHOTS, 'task-55-background-colour-1024.png') });
  // Another swatch, then back to the stored one: it is still there.
  await panel.getByRole('button', { name: 'Red' }).click();
  await expect(kept).toHaveAttribute('aria-pressed', 'false');
  await kept.click();
  await expect(kept).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
});
