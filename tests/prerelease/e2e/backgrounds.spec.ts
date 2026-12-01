import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, choosePicture, readDashboard, seedDashboard } from '../helpers';
import type { Background, Folder, Item as WireItem, Placement } from '../../../frontend/src/lib/generated/wire';

// In a REAL browser: jsdom has no layout, so
// "the failure badge never covers content" is checked here. (The maximised panel
// and its backdrop are gone; folders open in place.)

let seq = 0;
let made: { id: string } | null = null;

// The wire form (data rework §4.1), seeded through seedDashboard: a tab's 48-column grid (a Medium tile is 4 x 4
// cells, placed by its corner); folder contents ordered, unplaced. A background points at its picture by key.
/** A tile inside a folder: no placement. */
const kid = (id: string, name: string): WireItem => ({
  id, kind: 'link', name, icon: 'mdi:lan', size: 'medium', link: { url: `https://${name.toLowerCase()}.example.lan/`, openMode: 'newtab' }
});
/** A Medium tile at the tab's top-left. */
const tile = (id: string, name: string): WireItem => ({ ...kid(id, name), placement: { x: 0, y: 0 } });
/** A folder on the tab: `item` its own fields (placement...), `part` its folder settings. */
const folderAt = (id: string, name: string, box: Required<Placement>, items: WireItem[], part: Partial<Folder> = {}): WireItem => ({
  id, kind: 'folder', name, size: 'medium', placement: box,
  folder: { open: true, shape: 'rounded', showTitle: true, contentSize: 'medium', items, ...part }
});
// A background whose picture can't be loaded: a built-in whose file this test blocks in the browser (a save refuses a picture
// HOPS doesn't have, so a missing one can't be seeded).
const BROKEN_PICTURE = 'preset:dark-gradient.jpg';
const breakPicture = (page: Page) => page.route(/\/presets\/dark-gradient\.jpg/, (r) => r.abort());

/** Seed one dashboard whose Main tab holds `children(id)`; returns its path and id maker. */
async function importDash(page: Page, context: BrowserContext, children: (id: (s: string) => string) => WireItem[]) {
  const p = `bg${Date.now().toString(36)}${(seq++).toString(36)}`;
  const id = (s: string) => `${p}-${s}`;
  const d = await seedDashboard(page, context, `backgrounds ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', items: children(id) }]);
  made = { id: d.id };
  return { path: d.path, id, dash: d.id };
}

async function importFixture(page: Page, context: BrowserContext) {
  await breakPicture(page);
  const broken: Background = { kind: 'picture', picture: BROKEN_PICTURE };
  return importDash(page, context, (id) => {
    const folder = (key: string, name: string, x: number, part: Partial<Folder> = {}, box?: Required<Placement>) =>
      folderAt(id(key), name, box ?? { x, y: 4, w: 16, h: 12 }, [kid(id(`${key}-t`), `${name}Tile`)], { background: broken, ...part });
    return [
      tile(id('anchor'), 'Anchor'),
      folder('ft', 'Titled', 0),
      folder('fu', 'Untitled', 16, { showTitle: false }),
      folder('fc', 'Collapsed', 32, { open: false }, { x: 32, y: 4, w: 8, h: 12 })
    ];
  });
}

test.afterEach(async ({ page, context }) => {
  if (!made) return;
  const id = made.id;
  made = null;
  const cfg = await (await page.request.get('/api/config')).json();
  const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
  expect(typeof rev, `cleanup: dashboard ${id} has a revision`).toBe('number');
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }
  });
  expect(r.ok(), `cleanup: delete dashboard ${id}: ${r.status()} ${await r.text()}`).toBeTruthy();
});

type Box = { x: number; y: number; width: number; height: number };
const intersects = (a: Box, b: Box) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

async function boxOf(page: Page, selector: string): Promise<Box> {
  const b = await page.locator(selector).first().boundingBox();
  if (!b) throw new Error(`no box for ${selector}`);
  return b;
}

test.describe('backgrounds in a real browser', () => {
  test('the failed-image badge never covers a folder\'s content (edit mode)', async ({ page, context }) => {
    const f = await importFixture(page, context);
    await page.goto(f.path);
    await expect(page.locator(`[data-node-id="${f.id('anchor')}"]`)).toBeVisible();
    // View mode: no badge.
    await expect(page.locator('[data-bg-failed]')).toHaveCount(0);
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();

    const node = (k: string) => `[data-node-id="${f.id(k)}"]`;
    const cases: [string, string][] = [
      ['ft', `${node('ft')} > .folder-body`],
      ['fu', `${node('fu')} > .folder-body`],
      ['fc', `${node('fc')} .folder-collapsed-tile`]
    ];
    for (const [k, content] of cases) {
      const badge = page.locator(`${node(k)} [data-bg-failed="folder"]`);
      await expect(badge, `badge on ${k}`).toBeVisible();
      await expect(badge).toContainText("Background image couldn't be loaded");
      const bb = await badge.boundingBox();
      expect(bb, `badge box for ${k}`).toBeTruthy();
      expect(intersects(bb!, await boxOf(page, content)), `badge on ${k} overlaps its content`).toBe(false);
    }
  });

  test('no maximise and no backdrop: an open folder is drawn in place over the live dashboard', async ({ page, context }) => {
    const f = await importFixture(page, context);
    await page.goto(f.path);
    const titled = page.locator(`[data-node-id="${f.id('ft')}"]`);
    await expect(titled).toBeVisible();
    await expect(titled.getByRole('button', { name: 'Maximise folder' })).toHaveCount(0);
    await expect(titled.getByRole('button', { name: 'Minimise Titled' })).toBeVisible();
    await expect(page.locator('.max-host, .overlay-backdrop')).toHaveCount(0);
    // Its surface is its own (translucent) look, inside its box.
    await expect(titled.locator(':scope > .folder-shape .folder-surface')).toHaveCount(1);
  });

  // ---- the picker at folder level and the corner controls

  const PRESET = 'preset:network-grid.jpg';
  const untitledAt = (id: (s: string) => string, key: string, x: number, y: number, part: Partial<Folder> = {}) =>
    folderAt(id(key), `Folder ${key}`, { x, y, w: 16, h: 12 }, [kid(id(`${key}-t`), `${key}Tile`)], { showTitle: false, ...part });

  async function enterEdit(page: Page) {
    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  }
  async function saveDraft(page: Page) {
    const save = page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ });
    await expect(save).toBeEnabled();
    const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
    await save.click();
    const r = await saved;
    expect(r.status(), await r.text()).toBe(200);
  }
  /** The folder's part as stored (the wire form). */
  async function storedFolder(page: Page, dashId: string, folderId: string) {
    return (await readDashboard(page, dashId)).tabs[0].items.find((n) => n.id === folderId)!.folder!;
  }
  /** Edit mode → double-click the folder → Background… → the folder-level picker. */
  async function openFolderPicker(page: Page, folderSel: string) {
    // On the name, right of the folder's tick box (which sits in its top-left corner, where a
    // double-click would tick and untick it instead).
    await page.locator(folderSel).dblclick({ position: { x: 60, y: 20 } });
    const dlg = page.getByRole('dialog', { name: 'Edit folder' });
    await expect(dlg).toBeVisible();
    // A double-click on the folder's name area edits it: it stays open (fix round 1 of batch F).
    await page.waitForTimeout(400);
    await expect(page.locator(folderSel)).toHaveClass(/\bopen\b/);
    await dlg.getByRole('button', { name: /^Background/ }).click();
    const picker = page.getByRole('dialog', { name: 'Folder background' });
    await expect(picker).toBeVisible();
    return { dlg, picker };
  }

  test('folder picker: a preset background at 50% opacity is saved, survives a reload and is drawn', async ({ page, context }) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const f = await importDash(page, context, (id) => [tile(id('anchor'), 'Anchor'), untitledAt(id, 'fp', 0, 4, { showTitle: true })]);
    const sel = `[data-node-id="${f.id('fp')}"]`;
    await page.goto(f.path);
    await expect(page.locator(sel)).toBeVisible();
    await enterEdit(page);
    // Cancel discards a picked background (nothing reaches the draft.
    {
      const { dlg, picker } = await openFolderPicker(page, sel);
      await picker.getByRole('radio', { name: 'Its own background' }).check();
      await choosePicture(picker, 'Dark server racks');
      await picker.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(picker).toBeHidden();
      await expect(dlg.locator('.background-status')).toContainText(/applies when you save/);
      await dlg.getByRole('button', { name: /^Cancel$/ }).click();
      await expect(dlg).toBeHidden();
      await expect(page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ })).toBeDisabled();
      await expect(page.locator(`${sel} .folder-surface .background-root`)).toHaveCount(0);
    }
    const { dlg, picker } = await openFolderPicker(page, sel);
    await expect(dlg.locator('.background-status')).toContainText(/No background of its own/);
    // Folder level: no overlay or blur of its own ; backgrounds only.
    await picker.getByRole('radio', { name: 'Its own background' }).check();
    await picker.getByRole('button', { name: /^Image$/ }).click();
    await expect(picker.getByText(/Overlay darkness/i)).toHaveCount(0);
    await expect(picker.getByText(/Overlay blur/i)).toHaveCount(0);
    await choosePicture(picker, 'Dark server racks');
    await picker.getByLabel(/^Background opacity/).fill('50'); // the shared OpacitySlider is in % (Task 74 D2)
    await picker.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(picker).toBeHidden();
    await expect(dlg.locator('.background-status')).toContainText(/Image, 50% opacity/);
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await expect(dlg).toBeHidden();
    await saveDraft(page);

    const stored = await storedFolder(page, f.dash, f.id('fp'));
    expect(stored.background).toMatchObject({ kind: 'picture', picture: PRESET, opacity: 0.5 });
    expect(stored.background).not.toHaveProperty('overlayOpacity');

    await page.reload();
    await expect(page.locator(sel)).toBeVisible();
    const root = page.locator(`${sel} .folder-surface .background-root`);
    await expect(root).toHaveCount(1);
    await expect.poll(() => root.evaluate((el) => getComputedStyle(el).opacity)).toBe('0.5');
    await expect
      .poll(() => root.evaluate((el) => [...el.querySelectorAll('.background-layer')].map((l) => getComputedStyle(l).backgroundImage).join(' ')))
      .toContain('network-grid.jpg');
    // Once the background is shown, the colour stand-in is gone (the image really loaded).
    await expect(page.locator(`${sel} .folder-surface-color`)).toHaveCount(0);
    expect(errors).toEqual([]);
  });

  test('Inherit keeps the folder background: switched off, stored, and restored on un-inherit', async ({ page, context }) => {
    const f = await importDash(page, context, (id) => [
      tile(id('anchor'), 'Anchor'),
      untitledAt(id, 'fi', 0, 4, { showTitle: true, background: { kind: 'picture', picture: PRESET, opacity: 0.8 } })
    ]);
    const sel = `[data-node-id="${f.id('fi')}"]`;
    await page.goto(f.path);
    await expect(page.locator(`${sel} .folder-surface .background-root`)).toHaveCount(1);
    await enterEdit(page);

    let { dlg, picker } = await openFolderPicker(page, sel);
    const same = picker.getByRole('radio', { name: "No background of its own — show what's behind" });
    await expect(same).not.toBeChecked();
    await same.check();
    await expect(same).toBeChecked();
    // The folder-level hint that its own background is kept.
    await expect(picker.getByText("This folder's own background is kept for when you switch back.")).toBeVisible();
    await picker.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg.locator('.background-status')).toContainText(/kept/);
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await saveDraft(page);
    let stored = await storedFolder(page, f.dash, f.id('fi'));
    expect(stored.background).toMatchObject({ inherit: true, type: 'image', value: PRESET, opacity: 0.8 });
    // Switched off: no background drawn in the folder.
    await expect(page.locator(`${sel} .folder-surface .background-root`)).toHaveCount(0);

    ({ dlg, picker } = await openFolderPicker(page, sel));
    await expect(picker.getByRole('radio', { name: "No background of its own — show what's behind" })).toBeChecked();
    await picker.getByRole('radio', { name: 'Its own background' }).check();
    await picker.getByRole('button', { name: 'Save', exact: true }).click();
    await dlg.getByRole('button', { name: /^Save/ }).click();
    await saveDraft(page);
    stored = await storedFolder(page, f.dash, f.id('fi'));
    expect(stored.background).toMatchObject({ type: 'image', value: PRESET, opacity: 0.8 });
    expect(stored.background.inherit).toBeFalsy();
    await expect(page.locator(`${sel} .folder-surface .background-root`)).toHaveCount(1);
  });

  test('a row-0 untitled folder: its bar (every open folder has one) holds the controls, unclipped, clear of content and the badge', async ({ page, context }) => {
    await breakPicture(page);
    const f = await importDash(page, context, (id) => [
      // Row 0, right-hand side; a broken background so edit mode shows the failure badge too.
      untitledAt(id, 'f0', 32, 0, { background: { kind: 'picture', picture: BROKEN_PICTURE } }),
      tile(id('anchor'), 'Anchor')
    ]);
    const sel = `[data-node-id="${f.id('f0')}"]`;
    await page.goto(f.path);
    await expect(page.locator(sel)).toBeVisible();
    const bar = page.locator(`${sel} > .folder-header`);
    await expect(bar).toBeVisible();
    await expect(bar).not.toContainText('Folder f0'); // untitled: controls only
    const min = bar.getByRole('button', { name: 'Minimise Untitled folder' });
    await expect(min).toBeVisible();
    const cb = (await min.boundingBox())!;
    const body = await boxOf(page, `${sel} > .folder-body`);
    const folderBox = await boxOf(page, sel);
    expect(intersects(cb, body), 'the controls overlap the folder content').toBe(false);
    // Inside the folder's box, at its top-right, never clipped.
    expect(cb.y).toBeGreaterThanOrEqual(folderBox.y - 1);
    expect(cb.x + cb.width).toBeLessThanOrEqual(folderBox.x + folderBox.width + 1);
    expect(cb.x).toBeGreaterThan(folderBox.x + folderBox.width / 2);
    expect(cb.y).toBeGreaterThanOrEqual(0);
    const hit = await page.evaluate(
      ([x, y]) => (document.elementFromPoint(x, y)?.closest('button')?.getAttribute('aria-label') ?? null),
      [cb.x + cb.width / 2, cb.y + cb.height / 2]
    );
    expect(hit).toBe('Minimise Untitled folder');
    // And it works (then Restore brings it back).
    await min.click();
    await expect(page.locator(sel)).toHaveClass(/collapsed/);
    await page.locator(sel).getByRole('button', { name: 'Restore Untitled folder' }).click();
    await expect(page.locator(`${sel} > .folder-header`)).toBeVisible();

    // Edit mode: the failure badge sits in the bar too — clear of the controls and the content.
    await enterEdit(page);
    const badge = page.locator(`${sel} [data-bg-failed="folder"]`);
    await expect(badge).toBeVisible();
    const bb = (await badge.boundingBox())!;
    const cb2 = (await page.locator(`${sel} > .folder-header`).getByRole('button', { name: 'Minimise Untitled folder' }).boundingBox())!;
    expect(intersects(bb, cb2), 'failure badge and controls would collide').toBe(false);
    expect(intersects(bb, await boxOf(page, `${sel} > .folder-body`))).toBe(false);
    expect(bb.y).toBeGreaterThanOrEqual(0);
  });
});
