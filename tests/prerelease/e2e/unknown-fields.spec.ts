import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, readDashboard, seedDashboard } from '../helpers';
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY, type Tab as WireTab } from '../../../frontend/src/lib/generated/wire';

// Stored fields HOPS doesn't recognise (kept from an older import): edit mode lists them once,
// an unrelated save still works, "Remove them" clears them in one save, and a newly typed
// unknown field in a save is refused by name.

const made: string[] = [];

async function seed(page: Page, context: BrowserContext) {
  const p = `unk${Date.now().toString(36)}`;
  const layoutVersion = (await (await page.request.get('/api/config')).json()).layoutVersion;
  const dash = {
    id: `${p}-dash`, name: `Unknown ${p}`, order: 0, path: `/${p}`, revision: 1,
    settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
    tabs: [{ id: `${p}-t1`, name: 'Main', order: 0, root: { columns: 48, children: [
      { id: `${p}-a`, kind: 'tile', type: 'link', name: 'Alpha', url: 'https://alpha.example.lan/', icon: 'mdi:lan', openMode: 'newtab', size: 'medium', order: 0, placement: { x: 0, y: 0, w: 4, h: 4 }, strayfield: 'old' }
    ] } }]
  };
  const doc = { format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard', config: { layoutVersion, dashboards: [dash] } };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'u.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
  made.push(dash.id);
  return { p, id: dash.id, layoutVersion };
}

async function stored(page: Page, id: string) {
  const cfg = await (await page.request.get('/api/config')).json();
  return cfg.dashboards.find((d: { id: string }) => d.id === id);
}

test.afterEach(async ({ page, context }) => {
  while (made.length) {
    const id = made.pop()!;
    const d = await stored(page, id);
    expect(typeof d?.revision).toBe('number');
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${d.revision}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
    expect(r.ok()).toBeTruthy();
  }
});

test('edit mode lists a stored stray field, saves still work, Remove them clears it', async ({ page, context }) => {
  const d = await seed(page, context);
  await page.goto(`/${d.p}`);
  await page.locator('[aria-label="Enter edit mode"]').click();
  const toolbar = page.getByRole('toolbar', { name: 'Editing' });
  await expect(toolbar).toBeVisible();

  const notice = page.getByRole('status').filter({ hasText: "HOPS doesn't recognise" });
  await expect(notice).toContainText('This dashboard has 1 setting');
  await expect(notice).toContainText('strayfield');
  await expect(notice).toContainText('Alpha');

  // An unrelated edit saves (the stored stray field is not refused).
  await toolbar.getByRole('button', { name: 'Add tab' }).click();
  const tabDlg = page.getByRole('dialog', { name: 'New tab' });
  await tabDlg.locator('input#name').fill('Second');
  await tabDlg.getByRole('button', { name: 'Create' }).click();
  await toolbar.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(toolbar.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
  await expect.poll(async () => ((await stored(page, d.id)).tabs as unknown[]).length).toBe(2);
  expect((await stored(page, d.id)).tabs[0].root.children[0].strayfield).toBe('old');

  // Remove them: the notice goes and the field is gone from the stored config.
  await expect(notice).toBeVisible();
  await notice.getByRole('button', { name: 'Remove them' }).click();
  await expect(notice).toHaveCount(0);
  await expect.poll(async () => (await stored(page, d.id)).tabs[0].root.children[0].strayfield).toBeUndefined();
  expect((await stored(page, d.id)).tabs[0].root.children[0].name).toBe('Alpha');
});

test('a save with a newly typed unknown field is refused, naming it', async ({ page, context }) => {
  const p = `unk${Date.now().toString(36)}n`;
  const tabs: WireTab[] = [{ id: `${p}-t1`, name: 'Main', items: [
    { id: `${p}-a`, kind: 'link', name: 'Alpha', icon: 'mdi:lan', placement: { x: 0, y: 0 }, link: { url: 'https://alpha.example.lan/', openMode: 'newtab' } }
  ] }];
  const d = await seedDashboard(page, context, `Unknown ${p}`, `/${p}`, tabs);
  made.push(d.id);
  const dash = { ...(await readDashboard(page, d.id)) } as Record<string, unknown> & { tabs: { items: Record<string, unknown>[] }[]; revision: number };
  for (const k of WIRE_DASHBOARD_ANSWER_ONLY) delete dash[k];
  dash.tabs[0].items[0].typoed = 1;
  const r = await page.request.put(`/api/dashboards/${encodeURIComponent(d.id)}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(context), 'Content-Type': 'application/json' },
    data: { format: READ_FORMAT, dashboard: dash, revision: dash.revision }
  });
  expect(r.status()).toBe(400);
  expect((await r.json()).error).toBe(`Not saved: this page sent a setting HOPS doesn't know ("typoed") on the tile "Alpha" on the "Main" tab; reload the page, then make your change again.`);
  expect((await readDashboard(page, d.id)).tabs[0].items[0]).not.toHaveProperty('typoed');
});
