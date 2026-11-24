import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, signInDialog, closeContext } from '../helpers';

// THE Tab order dialog (Task 147): big reorders of one dashboard's tabs (move one tab a long way, a
// batch together, drag a row). From a Settings › Dashboards row it is one revision-checked save,
// refused while the dashboard is being edited; from a tab's right-click menu in edit mode it changes
// the draft as one Undo step, never leaving edit mode. Synthetic data only. Needs Chromium (real drag
// and drop).

let seq = 0;
const made: string[] = [];

async function seed(page: Page, context: BrowserContext, tabCount = 60) {
  const p = `tord${Date.now().toString(36)}${(seq++).toString(36)}`;
  const tabs = Array.from({ length: tabCount }, (_, i) => ({
    id: `${p}-t${i + 1}`, name: `Tab ${i + 1}`, order: i, root: { columns: 24, children: i === 0
      ? [{ id: `${p}-a`, kind: 'tile', type: 'link', name: 'Alpha', url: 'https://alpha.example.lan/', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 2, h: 2 } }]
      : [] }
  }));
  const dash = {
    id: `${p}-dash`, name: `Order ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion: 2, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 's.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { id: dash.id, name: dash.name, path: `/${p}`, tile: `${p}-a` };
}

async function serverOrder(page: Page, id: string): Promise<string[]> {
  const cfg = await (await page.request.get('/api/config')).json();
  return cfg.dashboards.find((d: { id: string }) => d.id === id).tabs.map((t: { name: string }) => t.name);
}

/** From the Dashboards list, click the dashboard's Tab order button: the dialog, over the list. */
async function openTabOrder(page: Page, name: string) {
  await page.goto('/settings/dashboards');
  await page.getByRole('button', { name: `Tab order for ${name}` }).click();
  const dlg = page.getByRole('dialog', { name: `Tab order: ${name}` });
  await expect(dlg).toBeVisible();
  // Its opening slide-in scales it a little: measure once it has settled.
  await dlg.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));
  await expect(page).toHaveURL(/\/settings\/dashboards$/);
  return dlg;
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

test.use({ viewport: { width: 1280, height: 900 } });

test.describe('tab order dialog (Settings › Dashboards)', () => {
  test('the reorder buttons are the Settings › Dashboards list ones (the same list): four, 44 px targets', async ({ page, context }) => {
    const d = await seed(page, context, 6);
    const dlg = await openTabOrder(page, d.name);
    for (const label of ['Move Tab 2 to the top', 'Move Tab 2 up', 'Move Tab 2 down', 'Move Tab 2 to the bottom']) {
      const box = (await dlg.getByRole('button', { name: label }).boundingBox())!;
      expect(box.width, label).toBeGreaterThanOrEqual(44);
      expect(box.height, label).toBeGreaterThanOrEqual(44);
    }
    // The Settings › Dashboards list (the same list) has the same four on its own rows. Its old
    // Dashboard order page goes there.
    await page.goto('/settings/dashboards/order');
    await expect(page).toHaveURL(/\/settings\/dashboards$/);
    for (const move of ['to the top', 'up', 'down', 'to the bottom']) {
      const box = (await page.getByRole('button', { name: `Move ${d.name} ${move}` }).boundingBox())!;
      expect(box.width, move).toBeGreaterThanOrEqual(44);
      expect(box.height, move).toBeGreaterThanOrEqual(44);
    }
  });

  test('move one tab a long way', async ({ page, context }) => {
    const d = await seed(page, context);
    const dlg = await openTabOrder(page, d.name);
    await expect(dlg.getByText('60 tabs.')).toBeVisible();
    const row = dlg.locator('[data-tab-row]', { has: page.getByRole('checkbox', { name: 'Tab 55', exact: true }) });
    await row.scrollIntoViewIfNeeded();
    await dlg.getByRole('button', { name: 'Move Tab 55 to the top' }).click();
    await expect(dlg.getByText('Unsaved changes')).toBeVisible();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Saved the tab order')).toBeVisible();
    // A save that went through closes the dialog.
    await expect(dlg).toBeHidden();
    expect((await serverOrder(page, d.id)).slice(0, 3)).toEqual(['Tab 55', 'Tab 1', 'Tab 2']);
  });

  test('move a batch to a typed position', async ({ page, context }) => {
    const d = await seed(page, context);
    const dlg = await openTabOrder(page, d.name);
    for (const n of [10, 20, 30]) await dlg.getByRole('checkbox', { name: `Tab ${n}`, exact: true }).check();
    await expect(dlg.getByText('3 ticked')).toBeVisible();
    await dlg.getByLabel('Move ticked to position').fill('2'); // AmountField (Task 74 D16)
    await dlg.getByRole('button', { name: 'Move', exact: true }).click();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Saved the tab order')).toBeVisible();
    expect((await serverOrder(page, d.id)).slice(0, 5)).toEqual(['Tab 1', 'Tab 10', 'Tab 20', 'Tab 30', 'Tab 2']);
  });

  test('drag a row by its handle', async ({ page, context }) => {
    const d = await seed(page, context);
    const dlg = await openTabOrder(page, d.name);
    const target = dlg.locator('[data-tab-row]', { has: page.getByRole('checkbox', { name: 'Tab 1', exact: true }) });
    const row3 = dlg.locator('[data-tab-row]', { has: page.getByRole('checkbox', { name: 'Tab 3', exact: true }) });
    await row3.locator('.grip').dragTo(target);
    await expect(dlg.getByText('Unsaved changes')).toBeVisible();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Saved the tab order')).toBeVisible();
    expect((await serverOrder(page, d.id)).slice(0, 3)).toEqual(['Tab 3', 'Tab 1', 'Tab 2']);
  });

  test('refused while the dashboard has an unsaved draft, and nothing is saved', async ({ browser, page, context }) => {
    const d = await seed(page, context, 6);
    // The edit session lives in one page's memory, and leaving the dashboard drops a clean or dirty
    // session (with a warning). What survives a client-side move to Settings is a parked draft: the
    // unsaved changes kept when the sign-in ends. So: make a draft, end the server session, Save
    // (which finds out and parks it), then open the Tab order dialog by links in that same page.
    // Own signed-out context, because logging out ends the server session of the shared one.
    const ctx = await browser.newContext({
      baseURL: test.info().project.use.baseURL, serviceWorkers: 'block', storageState: { cookies: [], origins: [] }
    });
    try {
      const anon = await ctx.newPage();
      await anon.goto(d.path);
      await anon.getByRole('button', { name: 'Enter edit mode' }).click();
      await signInDialog(anon);
      await expect(anon.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
      await anon.locator(`[data-node-id="${d.tile}"]`).click({ button: 'right' });
      await anon.getByRole('menuitem', { name: 'Edit' }).click();
      await anon.getByRole('dialog').locator('input#name').fill('Alpha draft');
      await anon.getByRole('dialog').getByRole('button', { name: /^Save$/ }).click();
      const csrf = (await ctx.cookies()).find((c) => c.name === 'hops_csrf')!.value;
      expect((await anon.request.post('/api/auth/logout', { headers: { 'X-CSRF-Token': csrf } })).ok()).toBeTruthy();
      await anon.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
      await expect(anon.locator('.parked-banner')).toContainText('sign in to save your changes');

      await anon.getByRole('link', { name: 'Settings', exact: true }).click();
      await signInDialog(anon);
      await expect(anon.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
      await anon.getByRole('button', { name: `Tab order for ${d.name}` }).click();
      const dlg = anon.getByRole('dialog', { name: `Tab order: ${d.name}` });
      await dlg.getByRole('button', { name: 'Move Tab 6 to the top' }).click();
      await dlg.getByRole('button', { name: 'Save', exact: true }).click();
      await expect(dlg.locator('[data-tab-order-problem]')).toHaveText(
        `Not saved: "${d.name}" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then save the tab order.`
      );
      // A refusal keeps the dialog open, with the user's order.
      await expect(dlg.locator('[data-tab-row]').first()).toContainText('Tab 6');
      expect(await serverOrder(page, d.id)).toEqual(['Tab 1', 'Tab 2', 'Tab 3', 'Tab 4', 'Tab 5', 'Tab 6']);
    } finally {
      await closeContext(ctx);
    }
  });

  test('announces a move to a screen reader', async ({ page, context }) => {
    const d = await seed(page, context, 12);
    const dlg = await openTabOrder(page, d.name);
    const live = dlg.locator('[aria-live="polite"][data-testid="tab-order-announce"]');
    await dlg.getByRole('button', { name: 'Move Tab 2 down' }).click();
    await expect(live).toHaveText('Tab 2 moved to position 3 of 12.');
    const row3 = dlg.locator('[data-tab-row]', { has: page.getByRole('checkbox', { name: 'Tab 4', exact: true }) });
    await row3.locator('.grip').dragTo(dlg.locator('[data-tab-row]', { has: page.getByRole('checkbox', { name: 'Tab 1', exact: true }) }));
    await expect(live).toHaveText('Tab 4 moved to position 1 of 12.');
  });

  test('the dashboard shows the new order', async ({ page, context }) => {
    const d = await seed(page, context, 6);
    const dlg = await openTabOrder(page, d.name);
    await dlg.getByRole('button', { name: 'Move Tab 6 to the top' }).click();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page.getByText('Saved the tab order')).toBeVisible();
    await page.goto(d.path);
    await expect(page.getByRole('tab').first()).toHaveAccessibleName(/Tab 6/);
  });

  test('the × closes it and saves nothing; Escape too', async ({ page, context }) => {
    const d = await seed(page, context, 6);
    let dlg = await openTabOrder(page, d.name);
    await dlg.getByRole('button', { name: 'Move Tab 6 to the top' }).click();
    await dlg.getByRole('button', { name: 'Close' }).click();
    await expect(dlg).toBeHidden();
    dlg = await openTabOrder(page, d.name);
    await dlg.getByRole('button', { name: 'Move Tab 6 to the top' }).click();
    await page.keyboard.press('Escape');
    await expect(dlg).toBeHidden();
    expect(await serverOrder(page, d.id)).toEqual(['Tab 1', 'Tab 2', 'Tab 3', 'Tab 4', 'Tab 5', 'Tab 6']);
  });

  // The narrowest screens it can open on: Settings (and edit mode) need 720 px, so on a 360 px phone
  // there is no Tab order button to press at all, only "needs a bigger screen". At 720 × 640, the
  // smallest window it is drawn in, it fits: no sideways scroll, one scroll area, Save reachable.
  test('a 360 × 640 phone has no Settings, so no Tab order; at 720 × 640 the dialog fits with one scroll area and Save reachable', async ({ page, context }) => {
    const d = await seed(page, context, 12);
    await page.setViewportSize({ width: 360, height: 640 });
    await page.goto('/settings/dashboards');
    await expect(page.getByText('Settings needs a bigger screen.', { exact: false })).toBeVisible();
    await expect(page.getByRole('button', { name: `Tab order for ${d.name}` })).toHaveCount(0);

    const W = 720;
    const H = 640;
    await page.setViewportSize({ width: W, height: H });
    const dlg = await openTabOrder(page, d.name);
    const body = dlg.locator('.modal-body');
    // Nothing wider than the screen, in the page or inside the dialog.
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    expect(await body.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
    const dlgBox = (await dlg.boundingBox())!;
    expect(dlgBox.x).toBeGreaterThanOrEqual(0);
    expect(dlgBox.x + dlgBox.width).toBeLessThanOrEqual(W);
    for (const r of await dlg.locator('[data-tab-row]').all()) {
      const b = (await r.boundingBox())!;
      expect(b.x + b.width).toBeLessThanOrEqual(dlgBox.x + dlgBox.width + 0.5);
    }
    for (const label of ['Move Tab 12 to the top', 'Move Tab 12 up', 'Move Tab 1 down', 'Move Tab 1 to the bottom']) {
      const btn = dlg.getByRole('button', { name: label });
      await btn.scrollIntoViewIfNeeded();
      const b = (await btn.boundingBox())!;
      expect(b.width, label).toBeGreaterThanOrEqual(44);
      expect(b.height, label).toBeGreaterThanOrEqual(44);
      expect(b.x + b.width, label).toBeLessThanOrEqual(dlgBox.x + dlgBox.width);
    }
    // One scroll area: the list does not scroll on its own; the dialog's body does.
    expect(await dlg.locator('ul.list').evaluate((el) => getComputedStyle(el).overflowY)).toBe('visible');
    expect(await body.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
    // Save is reached by scrolling the dialog, and works.
    await dlg.getByRole('button', { name: 'Move Tab 12 to the top' }).click();
    const save = dlg.getByRole('button', { name: 'Save', exact: true });
    await save.scrollIntoViewIfNeeded();
    const sb = (await save.boundingBox())!;
    expect(sb.y + sb.height).toBeLessThanOrEqual(H);
    expect(sb.x + sb.width).toBeLessThanOrEqual(W);
    await save.click();
    await expect(page.getByText('Saved the tab order')).toBeVisible();
    expect((await serverOrder(page, d.id))[0]).toBe('Tab 12');
  });

  test("an old bookmark to the Tab order page goes to Settings › Dashboards", async ({ page, context }) => {
    const d = await seed(page, context, 3);
    await page.goto(`/settings/dashboards/tab-order/${encodeURIComponent(d.id)}`);
    await expect(page).toHaveURL(/\/settings\/dashboards$/);
    await expect(page.getByRole('heading', { level: 2, name: 'Dashboards', exact: true })).toBeVisible();
  });
});

test.describe('tab order dialog (edit mode)', () => {
  test('right-click a tab › Tab order… changes the draft as one Undo step, never leaving edit mode; the editor Save keeps it', async ({ page, context }) => {
    const d = await seed(page, context, 4);
    await page.goto(d.path);
    await page.locator('[aria-label="Enter edit mode"]').click();
    const bar = page.getByRole('toolbar', { name: 'Editing' });
    await expect(bar).toBeVisible();
    const url = page.url();
    const tabNames = async () => (await page.getByRole('tab').allTextContents()).map((t) => t.trim()).filter((t) => /^Tab \d+$/.test(t));
    expect(await tabNames()).toEqual(['Tab 1', 'Tab 2', 'Tab 3', 'Tab 4']);

    // Tab 2 is the one shown; after the reorder it is still the one shown, at its new place.
    await page.getByRole('tab', { name: 'Switch to Tab 2 tab' }).click();
    await expect(page.getByRole('tab', { name: 'Switch to Tab 2 tab' })).toHaveAttribute('aria-selected', 'true');
    await page.getByRole('tab', { name: 'Switch to Tab 2 tab' }).click({ button: 'right' });
    await page.getByRole('menu', { name: 'Tab actions: Tab 2' }).getByRole('menuitem', { name: 'Tab order…' }).click();
    const dlg = page.getByRole('dialog', { name: `Tab order: ${d.name}` });
    await expect(dlg).toBeVisible();
    // No leave question, no Settings: the same page, still editing.
    expect(page.url()).toBe(url);
    await expect(page.getByRole('dialog', { name: 'Unsaved changes' })).toHaveCount(0);
    await dlg.getByRole('button', { name: 'Move Tab 4 to the top' }).click();
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toBeHidden();
    expect(page.url()).toBe(url);
    await expect(bar).toBeVisible();
    await expect.poll(tabNames).toEqual(['Tab 4', 'Tab 1', 'Tab 2', 'Tab 3']);
    await expect(page.getByRole('tab', { name: 'Switch to Tab 2 tab' })).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('tab').filter({ hasText: /^\s*Tab \d+\s*$/ }).nth(2)).toHaveAttribute('aria-selected', 'true');
    // Nothing sent yet.
    expect(await serverOrder(page, d.id)).toEqual(['Tab 1', 'Tab 2', 'Tab 3', 'Tab 4']);

    // One step: Undo puts the order back, Redo brings it again.
    await bar.getByRole('button', { name: 'Undo', exact: true }).click();
    await expect.poll(tabNames).toEqual(['Tab 1', 'Tab 2', 'Tab 3', 'Tab 4']);
    await bar.getByRole('button', { name: 'Redo', exact: true }).click();
    await expect.poll(tabNames).toEqual(['Tab 4', 'Tab 1', 'Tab 2', 'Tab 3']);

    // The editor's Save stores it; a reload keeps it.
    await bar.getByRole('button', { name: 'Save', exact: true }).click();
    await expect.poll(() => serverOrder(page, d.id)).toEqual(['Tab 4', 'Tab 1', 'Tab 2', 'Tab 3']);
    await page.reload();
    await expect.poll(tabNames).toEqual(['Tab 4', 'Tab 1', 'Tab 2', 'Tab 3']);
  });
});
