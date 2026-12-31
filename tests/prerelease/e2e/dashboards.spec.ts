import { test, expect, type Page } from './fixtures';
import { uniqueName, createDashboardViaUI, deleteDashboardsNamed, openSettings, leaveEditMode, recordEditLeases, dropEditLease, getCsrfToken, closeContext, login } from '../helpers';

// The bug class the user described: changes elsewhere in the app
// silently broke group (v3: folder) background colours even though the
// folder code hadn't changed. These tests exercise the full create → save →
// reload path and assert the rendered DOM picks up colours, so any regression
// in the colour-cascade pipeline is caught before release.

const made: string[] = [];

test.afterEach(async ({ page }) => {
  await deleteDashboardsNamed(page, made.splice(0));
});

test('Settings (the admin home) loads with the core admin controls', async ({ page }) => {
  await openSettings(page);
  await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
  await expect(page.getByRole('button', { name: /new dashboard/i })).toBeVisible();
  // Each other admin control is one sidebar click away, on its own page.
  const side = page.getByRole('navigation', { name: 'Settings sections' });
  await expect(side.getByRole('link', { name: 'Discovery', exact: true })).toHaveAttribute('href', '/settings/discovery');
  await expect(side.getByRole('button', { name: 'Sign out' })).toBeVisible();
  for (const [item, path, control] of [
    ['Icons', '/settings/icons', /upload icons/i],
    ['Backups', '/settings/backups', /create backup/i],
    ['Logs', '/settings/logs', /refresh/i],
    ['Password', '/settings/password', /change password/i],
    ['Factory reset', '/settings/reset', /factory reset/i],
  ] as const) {
    await side.getByRole('link', { name: item, exact: true }).click();
    await expect(page).toHaveURL(new RegExp(`${path}$`));
    await expect(page.getByRole('button', { name: control })).toBeVisible();
  }
});

test('dashboard CRUD round-trip via UI: create → rename → delete', async ({ page }) => {
  const original = uniqueName('Dash');
  const renamed = `${original}-renamed`;

  await openSettings(page);
  await page.click('button:has-text("New dashboard")');
  await page.fill('input#new-name', original);
  await page.click('.new-dashboard-form button.btn-primary:has-text("Create")');
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: original })).toBeVisible();
  made.push(original); // cleaned up if the test fails before its own delete

  // Rename via the row's pencil: it opens the one Edit dashboard dialog at its Name section, whose
  // Save (no edit session here) saves straight away and closes.
  await page.locator('.dashboard-item', { hasText: original }).getByRole('button', { name: `Edit dashboard ${original}` }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await expect(dlg.getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
  await dlg.getByLabel('Dashboard name').fill(renamed);
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: renamed })).toBeVisible();
  made.splice(made.indexOf(original), 1, renamed);

  // Delete via the row's bin button. HOPS uses a custom confirm modal, not
  // the browser's native dialog — click the modal's danger-styled Delete.
  await page.locator('.dashboard-item', { hasText: renamed }).getByRole('button', { name: /delete/i }).click();
  await page.locator('.confirm-modal-actions button.danger, .modal-content button.btn-danger:has-text("Delete")').first().click();
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: renamed })).not.toBeVisible();
  const cfg = await (await page.request.get('/api/config')).json();
  expect(cfg.dashboards.map((d: { name: string }) => d.name)).not.toContain(renamed);
  made.splice(made.indexOf(renamed), 1); // deleted by the test itself
});

test('a new dashboard\'s URL path follows its name until the path is edited', async ({ page }) => {
  const name = uniqueName('Media Room');
  const slug = `/${name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')}`;
  await openSettings(page);
  await page.click('button:has-text("New dashboard")');
  await page.fill('input#new-name', name);
  await expect(page.locator('input#new-path')).toHaveValue(slug);
  // Once the path is typed in by hand, renaming no longer overwrites it.
  await page.fill('input#new-path', `${slug}-mine`);
  await page.fill('input#new-name', `${name} x`);
  await expect(page.locator('input#new-path')).toHaveValue(`${slug}-mine`);
  await page.click('.new-dashboard-form button.btn-primary:has-text("Create")');
  made.push(`${name} x`);
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: `${name} x` })).toBeVisible();
  const cfg = await (await page.request.get('/api/config')).json();
  expect(cfg.dashboards.find((d: { name: string }) => d.name === `${name} x`)?.path).toBe(`${slug}-mine`);
});

// Task 8.79: such an address showed a bare "404 Not Found", in nobody's words and with no way on.
test('an address that is no page of HOPS says so, and Go home opens the home dashboard', async ({ page }) => {
  const cfg = await (await page.request.get('/api/config')).json();
  const home = cfg.dashboards[0] as { path: string };
  for (const address of ['/settings/nope', '/a/b']) {
    await page.goto(address);
    const main = page.getByRole('main');
    await expect(main.getByRole('heading', { name: 'Page not found', level: 1 })).toBeVisible();
    await expect(main).toHaveText(/^\s*Page not found\s*There's no HOPS page at this address\.\s*Go home\s*$/);
    await expect(page.locator('.navbar')).toBeVisible(); // HOPS's own bar is still above it
    await main.getByRole('link', { name: 'Go home' }).click();
    await expect(page).toHaveURL(new RegExp(`${home.path}$`));
    await expect(page.locator('.tab-canvas')).toBeVisible();
  }
});

async function saveDraft(page: Page) {
  const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
  expect((await saved).status()).toBe(200);
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toHaveCount(0);
}

test('edit mode: the Edit dashboard dialog renames and moves the dashboard; Save keeps it, and the browser follows the new address', async ({ page }) => {
  const name = uniqueName('Moving');
  const oldPath = await createDashboardViaUI(page, name, undefined, made);
  const newName = `${name} moved`;
  const newPath = `${oldPath}-moved`;

  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Edit dashboard', exact: true }).click();
  const dlg = page.getByRole('dialog', { name: 'Edit dashboard' });
  await expect(dlg.getByRole('tab', { name: 'Name' })).toHaveAttribute('aria-selected', 'true');
  await expect(dlg.getByLabel('Dashboard name')).toHaveValue(name);
  await expect(dlg.getByLabel('Address')).toHaveValue(oldPath);
  // A reserved address is refused in place, in the server's words.
  await dlg.getByLabel('Address').fill('/settings');
  await expect(dlg.getByText(/\/settings is one of HOPS's own pages/)).toBeVisible();
  await dlg.getByLabel('Dashboard name').fill(newName);
  await dlg.getByLabel('Address').fill(newPath);
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  // In the draft only: nothing is saved, and the address is still the old one.
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
  expect(new URL(page.url()).pathname).toBe(oldPath);

  await saveDraft(page);
  made.splice(made.indexOf(name), 1, newName);
  await expect(page).toHaveURL(new RegExp(`${newPath}$`));
  await expect(page.getByText('Dashboard not found')).toHaveCount(0);
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible(); // still editing it
  const cfg = await (await page.request.get('/api/config')).json();
  const stored = cfg.dashboards.find((d: { name: string }) => d.name === newName);
  expect(stored?.path).toBe(newPath);
});

// Task 14 review I-1: unsaved changes in another tab of this browser stop the Settings writes; a
// dashboard deleted elsewhere while edited says so at Save, and its changes can be kept as a new one.
test('another tab of this browser with unsaved changes: Delete and the Edit dashboard dialog refuse, then work once saved', async ({ page, context }) => {
  const name = uniqueName('Busy');
  await createDashboardViaUI(page, name, undefined, made);
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tab' }).click();
  const tabDlg = page.getByRole('dialog', { name: 'New tab' });
  await tabDlg.locator('input#name').fill('Unsaved');
  await tabDlg.getByRole('button', { name: 'Create' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();

  const y = await context.newPage();
  await y.goto('/settings');
  const row = y.locator('.dashboard-item', { hasText: name });
  await row.getByRole('button', { name: `Delete ${name}` }).click();
  await expect(y.getByText(`Not deleted: "${name}" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboard.`)).toBeVisible();
  // The message covers the row's buttons in this small window, and stays while the pointer is on it: its × closes it.
  await y.locator('.toast').getByRole('button', { name: 'Dismiss' }).click();
  await row.getByRole('button', { name: `Edit dashboard ${name}` }).click();
  const dlg = y.getByRole('dialog', { name: 'Edit dashboard' });
  await dlg.getByLabel('Dashboard name').fill(`${name} Y`);
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg.getByRole('alert')).toContainText(`Not saved: "${name}" is being edited in another tab or window of this browser`);
  await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();

  // Saved, and edit mode left, in the first tab: this tab hears it and reads the layout again, so
  // nothing stops the rename any more (and it is not refused as changed somewhere else by an old
  // copy). Edit mode still open there, even with nothing unsaved, would stop it (HOPS's edit lease).
  await saveDraft(page);
  const reread = y.waitForResponse((r) => r.request().method() === 'GET' && /\/api\/config(\?|$)/.test(r.url()));
  await leaveEditMode(page);
  await reread;
  await row.getByRole('button', { name: `Edit dashboard ${name}` }).click();
  await dlg.getByLabel('Dashboard name').fill(`${name} Y`);
  await dlg.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(dlg).toHaveCount(0);
  made.splice(made.indexOf(name), 1, `${name} Y`);
  await y.close();
});

test('deleted somewhere else while edited: Save says so in a banner, and Save as a new dashboard keeps the changes', async ({ page }) => {
  const name = uniqueName('Gone');
  const leases = recordEditLeases(page);
  await createDashboardViaUI(page, name, undefined, made);
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tab' }).click();
  const tabDlg = page.getByRole('dialog', { name: 'New tab' });
  await tabDlg.locator('input#name').fill('Kept tab');
  await tabDlg.getByRole('button', { name: 'Create' }).click();
  // Another device deletes it (straight to the API: no tab of this browser knows), once this
  // page's edit lease has run out (a sleeping laptop): while it holds it, HOPS refuses the delete.
  const cfg0 = await (await page.request.get('/api/config')).json();
  const gone = cfg0.dashboards.find((d: { name: string }) => d.name === name);
  await dropEditLease(page, leases, gone.id);
  const del = await page.request.delete(`/api/dashboards/${encodeURIComponent(gone.id)}?revision=${gone.revision}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) }
  });
  expect(del.ok(), await del.text()).toBeTruthy();
  made.splice(made.indexOf(name), 1);
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
  const banner = page.getByTestId('session-gone');
  await expect(banner).toContainText(`Not saved: "${name}" was deleted somewhere else, so these changes have nowhere to go.`);
  await banner.getByRole('button', { name: 'Save as a new dashboard' }).click();
  await expect(banner).toHaveCount(0);
  made.push(name);
  await expect(page.getByRole('tab', { name: 'Switch to Kept tab tab' })).toBeVisible();
  const cfg = await (await page.request.get('/api/config')).json();
  const kept = cfg.dashboards.find((d: { name: string }) => d.name === name);
  expect(kept?.tabs.map((t: { name: string }) => t.name)).toContain('Kept tab');
});

// Task 16: HOPS itself knows a dashboard is being edited. Another browser (device B) is refused up
// front, in the server's words, with Take over editing; taking over tells A, which keeps its draft.
test('two devices: while A edits a dashboard, B\'s Delete, rename and Edit are refused with who and since when; B takes over', async ({ page, browser }) => {
  test.setTimeout(60_000); // two browsers and a sign-in
  const name = uniqueName('Shared');
  await createDashboardViaUI(page, name, undefined, made); // device A: edit mode on it
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tab' }).click();
  const tabDlg = page.getByRole('dialog', { name: 'New tab' });
  await tabDlg.locator('input#name').fill('A draft');
  await tabDlg.getByRole('button', { name: 'Create' }).click();
  await expect(page.getByRole('status').filter({ hasText: 'Unsaved changes' })).toBeVisible();
  const words = new RegExp(
    `"${name}" is being edited in another browser \\(Chrome on Windows, since \\d\\d:\\d\\d\\)\\. Save or discard there first\\.`
  );

  // Device B: its own browser and its own sign-in (the tabs of one browser share a sign-in, and
  // this browser's own check speaks for them).
  const b = await browser.newContext({
    baseURL: test.info().project.use.baseURL,
    serviceWorkers: 'block',
    storageState: { cookies: [], origins: [] },
    userAgent: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0'
  });
  try {
    const y = await b.newPage();
    await login(y);
    await openSettings(y);
    const row = y.locator('.dashboard-item', { hasText: name });
    const refusal = y.locator('.toast', { hasText: words });

    // Delete: asked, then refused by HOPS, with Take over editing offered; the dashboard stays.
    await row.getByRole('button', { name: `Delete ${name}` }).click();
    await y.locator('.confirm-modal-actions button.danger, .modal-content button.btn-danger:has-text("Delete")').first().click();
    await expect(refusal.last()).toBeVisible();
    await expect(refusal.last().getByRole('button', { name: 'Take over editing' })).toBeVisible();
    await expect(row).toBeVisible();
    // It stays until it is dismissed, over the last row's buttons on a page too short to scroll them clear.
    while (await y.locator('.toast').count()) await y.locator('.toast').first().getByRole('button', { name: 'Dismiss' }).click();

    // Rename (the Edit dashboard dialog): refused, the dialog stays open and says why.
    await row.getByRole('button', { name: `Edit dashboard ${name}` }).click();
    const dlg = y.getByRole('dialog', { name: 'Edit dashboard' });
    await dlg.getByLabel('Dashboard name').fill(`${name} B`);
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg.getByRole('alert')).toContainText(words);
    // The messages that stay sit over the dialog's corner: dismiss them first.
    while (await y.locator('.toast').count()) await y.locator('.toast').first().getByRole('button', { name: 'Dismiss' }).click();
    await dlg.getByRole('button', { name: 'Cancel', exact: true }).click();

    // Edit on B: edit mode doesn't start; the refusal offers Take over editing.
    await row.locator('.dashboard-info .row-title').filter({ hasText: name }).click();
    await y.locator('[aria-label="Enter edit mode"]').click();
    await expect(refusal.last()).toBeVisible();
    await expect(y.locator('[aria-label="Exit edit mode"]')).toHaveCount(0);

    // Take over: asked first, in words; then B edits it.
    await refusal.last().getByRole('button', { name: 'Take over editing' }).click();
    const ask = y.getByRole('dialog').filter({ hasText: 'Take over?' });
    await expect(ask).toContainText(`"${name}" is being edited in another browser (Chrome on Windows, since`);
    await expect(ask).toContainText('when that browser saves, it is told the dashboard changed and can keep its changes as a new dashboard.');
    await ask.getByRole('button', { name: 'Take over editing' }).click();
    await expect(y.getByRole('toolbar', { name: 'Editing' })).toBeVisible();

    // A saves: refused, told it was taken over, its draft kept with Save as a new dashboard offered.
    await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
    const lost = page.getByTestId('lease-lost');
    await expect(lost).toContainText(`Editing "${name}" was taken over in another browser (Firefox on Linux, at`);
    await expect(lost.getByRole('button', { name: 'Save my version as a new dashboard' })).toBeVisible();
    await expect(page.getByRole('tab', { name: 'Switch to A draft tab' })).toBeVisible();
    await lost.getByRole('button', { name: 'Leave edit mode (lose my changes)' }).click();

    // B leaves edit mode: the rename works from anywhere now.
    await leaveEditMode(y);
    await openSettings(y);
    await row.getByRole('button', { name: `Edit dashboard ${name}` }).click();
    await dlg.getByLabel('Dashboard name').fill(`${name} B`);
    await dlg.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(dlg).toHaveCount(0);
    made.splice(made.indexOf(name), 1, `${name} B`);
  } finally {
    await closeContext(b);
  }
});

test('dashboard hierarchy + folder background colour renders after reload (the regression class)', async ({ page }) => {
  const dashName = uniqueName('Colours');
  const tabName = 'Test Tab';
  const folderName = 'Coloured Folder';

  await createDashboardViaUI(page, dashName, undefined, made);

  // Add a tab (the New tab dialog uses input#name); it becomes the shown tab.
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add tab' }).click();
  const tabDlg = page.getByRole('dialog', { name: 'New tab' });
  await tabDlg.locator('input#name').fill(tabName);
  await tabDlg.getByRole('button', { name: 'Create' }).click();
  await expect(page.getByRole('tab', { name: `Switch to ${tabName} tab` })).toHaveAttribute('aria-selected', 'true');

  // Add a folder with a colour from the preset palette.
  await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: 'Add folder' }).click();
  const folderDlg = page.getByRole('dialog', { name: 'New folder' });
  await folderDlg.locator('#folder-name').fill(folderName);
  await folderDlg.getByRole('button', { name: 'Pink', exact: true }).click();
  await folderDlg.getByRole('button', { name: /Create/ }).click();
  await expect(folderDlg).toHaveCount(0);
  await expect(page.getByRole('group', { name: `${folderName} folder` })).toBeVisible();
  await saveDraft(page);

  // Exit edit mode so we get the rendered (not-editing) appearance
  await page.locator('[aria-label="Exit edit mode"]').click();

  // Reload — this is the key step. The bug class is "save works, reload
  // surfaces the regression because the rendered tree is rebuilt fresh
  // from the persisted data."
  await page.reload();
  await page.waitForLoadState('networkidle');
  await page.getByRole('tab', { name: `Switch to ${tabName} tab` }).click();

  // The colour the folder is drawn in: its front. If the colour never got there, it is the theme's.
  const folder = page.getByRole('group', { name: `${folderName} folder` });
  await expect(folder).toBeVisible();
  // The picked Pink swatch (#ec4899), a little darker so its white name can be read (folderColours.ts).
  await expect(folder.locator('.panel').last()).toHaveCSS('fill', 'rgb(205, 63, 133)');
});

test('the Dashboards list orders the dashboards like Tab order: moves are unsaved until Save, Discard undoes them, leaving asks, Save keeps the order', async ({ page, context }) => {
  const a = uniqueName('Order A');
  const b = uniqueName('Order B');
  await createDashboardViaUI(page, a, undefined, made);
  await createDashboardViaUI(page, b, undefined, made);
  const ids = async () => ((await (await page.request.get('/api/config')).json()).dashboards as { id: string; name: string; position: number; adminOnly?: boolean }[])
    .sort((x, y) => x.position - y.position);
  const before = await ids();
  const put = async (order: string[]) => {
    const r = await page.request.put('/api/dashboards/order', { headers: { 'X-CSRF-Token': await getCsrfToken(context) }, data: { order } });
    expect(r.status(), await r.text()).toBe(200);
  };
  try {
    // The list orders the dashboards itself: there is no Dashboard order page.
    await page.goto('/settings/dashboards');
    await expect(page.getByRole('list', { name: 'Dashboards pages' }).getByRole('link', { name: 'Dashboard order' })).toHaveCount(0);
    // A row's title is the name, then the "Admin only" mark when the dashboard has it (Task 93): the order is
    // read from the names, and each Admin only dashboard's row carries the mark.
    const names = () =>
      page.locator('[data-dashboard-row] .row-title').evaluateAll((els) =>
        els.map((el) => Array.from(el.childNodes).filter((n) => n.nodeType === Node.TEXT_NODE).map((n) => n.textContent).join('').trim())
      );
    await expect.poll(names).toEqual(before.map((d) => d.name));
    for (const d of before.filter((x) => x.adminOnly === true)) {
      await expect(page.locator('[data-dashboard-row] .row-title').filter({ hasText: d.name }).locator('[data-admin-only]')).toHaveText('Admin only');
    }
    const status = page.locator('.order-list .status');
    await expect(status).toHaveText('No changes');

    // A move is unsaved (nothing on the server), and Discard puts the stored order back.
    await page.getByRole('button', { name: `Move ${b} to the top` }).click();
    await expect.poll(names).toEqual([b, ...before.map((d) => d.name).filter((n) => n !== b)]);
    await expect(status).toHaveText('Unsaved changes');
    expect((await ids()).map((d) => d.id)).toEqual(before.map((d) => d.id));
    await page.getByRole('button', { name: 'Discard' }).click();
    await expect.poll(names).toEqual(before.map((d) => d.name));
    await expect(status).toHaveText('No changes');

    // Leaving with an unsaved order asks first; Stay keeps it.
    await page.getByRole('button', { name: `Move ${b} to the top` }).click();
    await page.getByRole('navigation', { name: 'Settings sections' }).getByRole('link', { name: 'Icons', exact: true }).click();
    const ask = page.getByRole('dialog', { name: 'Unsaved changes' });
    await expect(ask).toBeVisible();
    await ask.getByRole('button', { name: 'Stay' }).click();
    await expect(page).toHaveURL(/\/settings\/dashboards$/);
    await expect(status).toHaveText('Unsaved changes');

    // A dashboard deleted while the order is unsaved drops out of it; the order stays unsaved.
    await page.getByRole('button', { name: `Delete ${a}` }).click();
    await page.locator('.confirm-modal-actions button.danger, .modal-content button.btn-danger:has-text("Delete")').first().click();
    await expect.poll(names).not.toContain(a);
    made.splice(made.indexOf(a), 1); // deleted by the test itself
    await expect(page.getByTestId('order-changes')).toContainText(`Deleted, so taken out of your unsaved order: ${a}.`);
    await expect(status).toHaveText('Unsaved changes');

    // Save writes the whole order once; Sort by name is there too.
    await expect(page.getByRole('button', { name: 'Sort by name' })).toBeVisible();
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(status).toHaveText('No changes');
    expect((await ids())[0].name).toBe(b);
  } finally {
    await put((await ids()).map((d) => d.id).sort((x, y) => before.findIndex((d) => d.id === x) - before.findIndex((d) => d.id === y)));
  }
});

test('tick two dashboards and Delete them together: one confirm naming both, both gone, the others intact (Task 129)', async ({ page }) => {
  const a = uniqueName('Bulk A');
  const b = uniqueName('Bulk B');
  const keep = uniqueName('Bulk keep');
  for (const n of [a, b, keep]) await createDashboardViaUI(page, n, undefined, made);
  const stored = async () => ((await (await page.request.get('/api/config')).json()).dashboards as { name: string }[]).map((d) => d.name);
  const others = (await stored()).filter((n) => n !== a && n !== b);
  await openSettings(page);

  await page.getByRole('checkbox', { name: a, exact: true }).check();
  await page.getByRole('checkbox', { name: b, exact: true }).check();
  const del = page.locator('[data-delete-ticked]');
  await expect(del).toHaveText('Delete 2 dashboards');
  const sent = page.waitForResponse((r) => r.request().method() === 'POST' && /\/api\/dashboards\/delete$/.test(r.url()));
  await del.click();
  const ask = page.getByRole('dialog', { name: 'Delete these 2 dashboards?' });
  await expect(ask).toContainText(`"${a}", "${b}". All their tabs, folders and tiles go with them. This can't be undone.`);
  await ask.getByRole('button', { name: 'Delete 2 dashboards' }).click();
  expect((await sent).status()).toBe(200);
  made.splice(made.indexOf(a), 1);
  made.splice(made.indexOf(b), 1); // deleted by the test itself

  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: a })).toHaveCount(0);
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: b })).toHaveCount(0);
  await expect(page.getByText('Deleted 2 dashboards')).toBeVisible();
  await expect(del).toHaveCount(0); // the ticks cleared
  expect(await stored()).toEqual(others);
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: keep })).toBeVisible();
});

test('the narrowest Settings (720 px): the Dashboards list moves dashboards without scrolling sideways', async ({ page }) => {
  const a = uniqueName('Phone A');
  const b = uniqueName('Phone B');
  await createDashboardViaUI(page, a, undefined, made);
  await createDashboardViaUI(page, b, undefined, made);
  await page.setViewportSize({ width: 720, height: 780 });
  await openSettings(page);
  for (const move of ['to the top', 'up', 'down', 'to the bottom']) {
    const box = (await page.getByRole('button', { name: `Move ${b} ${move}` }).boundingBox())!;
    expect(box.width, move).toBeGreaterThanOrEqual(44);
    expect(box.x + box.width, move).toBeLessThanOrEqual(720);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(720);
  await expect(page.getByRole('button', { name: 'Save', exact: true })).toBeVisible();
});

test('Duplicate makes a whole copy right after the original, names it, says its path, outlines it and offers Open', async ({ page }) => {
  const name = uniqueName('Dup src');
  await createDashboardViaUI(page, name, undefined, made);
  type D = { id: string; name: string; path: string; position: number; tabs: { id: string; name: string }[] };
  const all = async () => ((await (await page.request.get('/api/config')).json()).dashboards as D[]).sort((x, y) => x.position - y.position);
  const src = (await all()).find((d) => d.name === name)!;
  await openSettings(page);
  await page.getByRole('button', { name: `Duplicate ${name}` }).click();
  const copyName = `${name} (Copy)`;
  made.push(copyName);
  const toastMsg = page.getByText(`Duplicated "${name}" as "${copyName}", at `);
  await expect(toastMsg).toBeVisible();
  const ds = await all();
  const i = ds.findIndex((d) => d.id === src.id);
  const copy = ds[i + 1];
  expect(copy.name).toBe(copyName);
  expect(copy.id).not.toBe(src.id);
  expect(copy.tabs.map((t) => t.name)).toEqual(src.tabs.map((t) => t.name));
  expect(copy.tabs.map((t) => t.id).some((id) => src.tabs.some((s) => s.id === id))).toBe(false);
  await expect(toastMsg).toContainText(copy.path);
  // The new row is right after the original and outlined briefly.
  const rows = page.locator('[data-dashboard-row]');
  const ids = await rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-dashboard-row')));
  expect(ids[ids.indexOf(src.id) + 1]).toBe(copy.id);
  await expect(page.locator(`[data-dashboard-row="${copy.id}"]`)).toHaveAttribute('data-copy-hit', /pulse|still/);
  await expect(page.locator(`[data-dashboard-row="${copy.id}"]`)).not.toHaveAttribute('data-copy-hit', /.*/, { timeout: 4_000 });
  // Open goes to the copy.
  await page.getByRole('button', { name: 'Open', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`${copy.path.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`));
});
