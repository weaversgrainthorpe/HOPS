import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard, storeFolderBox } from '../helpers';
import type { Item as WireItem, Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// A folder STORED below its smallest open box (an old save, or data from before the minimum — import
// and edits can no longer make one) is never drawn squashed silently: edit mode flags it with the
// reason and a one-click, undoable "Make this folder big enough"; view mode draws no clipped items and says so.
// Synthetic data. The folder is stored below its minimum straight in the tables (storeFolderBox), since every
// write path now refuses or enlarges an undersized box.

const made: string[] = [];

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid; a folder's items are an
// ordered list with no placements.
const kid = (id: string, name: string): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', link: { statusCheck: false, url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }
});

async function importDash(page: Page, context: BrowserContext) {
  const p = `bm${Date.now().toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const tabs: WireTab[] = [{ stopsStatusChecks: false,
    id: id('tab'), name: 'Main', items: [
      { id: id('media'), kind: 'folder', name: 'Media', placement: { x: 0, y: 0, w: 6, h: 12 },
        folder: { stopsStatusChecks: false, open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items: [kid(id('k1'), 'Plex'), kid(id('k2'), 'Jelly')] } },
      { ...kid(id('next'), 'Next'), placement: { x: 0, y: 12 } }
    ]
  }];
  const d = await seedDashboard(page, context, `Below min ${p}`, `/${p}`, tabs);
  made.push(d.id);
  return { path: d.path, id, dash: d.id };
}

/** Store the folder at 4×8 (3.1's 2×4: narrower than Medium's 6×8), as an older HOPS left it. */
function storedTooSmall(dash: string, folderId: string) {
  storeFolderBox(dash, folderId, 4, 8);
}

test.afterEach(async ({ page, context }) => {
  await page.unrouteAll({ behavior: 'ignoreErrors' });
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

test('view mode: a folder stored below its minimum draws its items smaller, inside it, and names them (never "too small")', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  storedTooSmall(dash, id('media'));
  await page.goto(path);
  const media = page.locator(`.tab-canvas [data-node-id="${id('media')}"]`).first();
  await expect(media).toBeVisible();
  await expect(media.locator('[data-folder-too-small]')).toHaveCount(0);
  await expect(media.locator('[data-folder-page-content]')).toHaveCount(1);
  // Named in its strip, or (no room in its body for the strip) in its title bar.
  await expect(media.locator('[data-folder-item-too-big], [data-folder-notes-in-bar]').first()).toContainText(/can't be shown at (?:its|their) full size|(?:isn't|aren't) shown/);
  await expect(media).not.toContainText(/too small/i);
  await expect(page.locator('[data-folder-below-min]')).toHaveCount(0); // the badge is edit mode's
});

test('edit mode: the warning says it in plain words, no grid sizes; "Make this folder big enough" fixes it, undoably', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  storedTooSmall(dash, id('media'));
  await page.goto(path);
  await expect(page.locator(`.tab-canvas [data-node-id="${id('media')}"]`).first()).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  const bar = page.getByRole('toolbar', { name: 'Editing' });
  await expect(bar).toBeVisible();

  // Its items drawn smaller are named in plain words with no grid sizes, and the fix is a normal control whose name
  // says only what a click does (owner K2; batch D2: no "too small" in place of its page).
  const note = page.locator(`[data-folder-below-min="${id('media')}"], [data-folder-item-too-big="${id('media')}"], [data-folder-notes-in-bar="${id('media')}"]`);
  await expect(note).toContainText(/can't be shown at (?:its|their) full size\.|(?:isn't|aren't) shown\.|This folder isn't big enough for what's in it\./);
  await expect(note).not.toContainText(/\d\s*×\s*\d/);
  // Inline where the bar has room; in the tightest bar a press on the red mark shows the note with the fix (M2).
  const inline = note.locator('button.bar-fix, button[data-folder-make-big-enough]').first();
  if (await inline.isVisible()) await inline.click();
  else {
    await note.locator('[data-folder-notes-mark]').click();
    await page.locator('[data-reveal-note]').getByRole('button', { name: 'Make this folder big enough' }).click();
  }
  await expect(note).toHaveCount(0);
  await expect(page.locator(`.tab-canvas [data-node-id="${id('media')}"] [data-folder-page-content]`)).toHaveCount(1);

  await bar.getByRole('button', { name: /Undo/ }).click();
  await expect(note).toBeVisible();
  await expect(note).toContainText(/can't be shown at|n't shown|isn't big enough/);
  await bar.getByRole('button', { name: /Redo/ }).click();
  await expect(note).toHaveCount(0);

  // Saved: the server takes the enlarged box (6×8: its minimum).
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await bar.getByRole('button', { name: /Save/ }).click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
  await page.unrouteAll({ behavior: 'wait' });
  const body = JSON.parse(r.request().postData() ?? '{}');
  const kids = body.dashboard.tabs[0].items as { id: string; placement: { w: number; h: number } }[];
  const m = kids.find((k) => k.id === id('media'))!;
  expect([m.placement.w, m.placement.h]).toEqual([6, 8]);
});

// Task 41 ruling 2: a Duplicate of a folder stored below its minimum is made big enough for what's in it as it is
// made, and says so; the original keeps its saved size; Save is not refused (a save refuses a NEW folder below
// its minimum). The folder is stored below its minimum straight in the database (storeFolderBox), as an older
// HOPS left it: every write path refuses or enlarges one.
test('edit mode: Duplicate of a folder below its minimum makes the copy big enough, says so, and saves', async ({ page, context }) => {
  const { path, id, dash } = await importDash(page, context);
  storeFolderBox(dash, id('media'), 4, 8);
  await page.goto(path);
  const media = page.locator(`.tab-canvas [data-node-id="${id('media')}"]`).first();
  await expect(media).toBeVisible();
  await page.locator('[aria-label="Enter edit mode"]').click();
  const bar = page.getByRole('toolbar', { name: 'Editing' });
  await expect(bar).toBeVisible();
  // Its frame (a folder this narrow gives its bar to the red mark and its fix, owner K2, so its name may be a sliver).
  const mb = (await media.boundingBox())!;
  await media.click({ button: 'right', position: { x: 3, y: mb.height - 3 } });
  await page.getByRole('menuitem', { name: 'Duplicate' }).click();
  await expect(page.getByText('The copy of "Media" was made big enough for what\'s in it (now 6×8).')).toBeVisible();
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await bar.getByRole('button', { name: /Save/ }).click();
  const r = await saved;
  expect(r.status(), await r.text()).toBe(200);
  const kids = (await readDashboard(page, dash)).tabs[0].items as { id: string; kind: string; name: string; placement: { w: number; h: number } }[];
  const folders = kids.filter((k) => k.kind === 'folder');
  expect(folders.find((k) => k.id === id('media'))!.placement, 'the original keeps its saved size').toMatchObject({ w: 4, h: 8 });
  const copy = folders.find((k) => k.id !== id('media'))!;
  expect([copy.placement.w, copy.placement.h], 'the copy is at its minimum').toEqual([6, 8]);
});
