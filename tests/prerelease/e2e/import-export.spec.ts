import { test, expect } from './fixtures';
import { getCsrfToken, uniqueName, openSettings, deleteDashboardsNamed } from '../helpers';
import { READ_FORMAT } from '../../../frontend/src/lib/generated/wire';

// Config round-trip. The bug class here is "export silently drops a
// field that the save pipeline requires, or the save silently rejects a
// shape that GET produces." v3 saves one dashboard at a time
// (PUT /api/dashboards/{id} with {format, dashboard, revision}, the wire form); we
// exercise GET → PUT → GET through that pipeline (the one the editor uses
// on every save), plus the admin-export endpoint to confirm it returns a
// usable bundle.

const made: string[] = [];

test.afterEach(async ({ page }) => {
  await deleteDashboardsNamed(page, made.splice(0));
});

test('GET /api/config → PUT /api/dashboards/{id} round-trip preserves the dashboard', async ({ page, context, request }) => {
  // Create a known dashboard (from Settings, the admin home) so there's something distinctive
  const dashName = uniqueName('Roundtrip');
  await openSettings(page);
  await page.click('button:has-text("New dashboard")');
  await page.fill('input#new-name', dashName);
  await page.click('.new-dashboard-form button.btn-primary:has-text("Create")');
  await expect(page.locator('.dashboard-info .row-title').filter({ hasText: dashName })).toBeVisible();
  made.push(dashName); // created: cleaned up afterwards

  const csrf = await getCsrfToken(context);

  // GET current config
  const getResp = await request.get('/api/config');
  expect(getResp.status()).toBe(200);
  const config = await getResp.json();
  const dash = config.dashboards.find((d: { name: string }) => d.name === dashName);
  expect(dash).toBeTruthy();

  // PUT the same dashboard back at its revision — the save pipeline the frontend uses: the wire form, as read
  // (what the read alone sends, display and the picture lists, comes back too and is dropped by the save).
  const putResp = await request.put(`/api/dashboards/${encodeURIComponent(dash.id)}`, {
    headers: { 'X-CSRF-Token': csrf, 'Content-Type': 'application/json' },
    data: JSON.stringify({ format: READ_FORMAT, dashboard: dash, revision: dash.revision }),
  });
  expect(putResp.ok(), `${putResp.status()} ${await putResp.text()}`).toBeTruthy();
  const put = await putResp.json();
  expect(put.revision).toBe(dash.revision + 1);

  // Re-fetch + verify the dashboard survived, unchanged apart from its revision
  const verify = await request.get('/api/config');
  const after = (await verify.json()).dashboards.find((d: { id: string }) => d.id === dash.id);
  expect(after).toBeTruthy();
  expect({ ...after, revision: 0 }).toEqual({ ...dash, revision: 0 });
});

test('admin export endpoint returns a self-contained file of every dashboard', async ({ request }) => {
  const r = await request.get('/api/config/export?scope=dashboards');
  expect(r.status()).toBe(200);
  expect(r.headers()['content-type']).toBe('application/json');
  expect(r.headers()['content-disposition']).toMatch(/^attachment; filename="hops-all-dashboards-.*\.json"$/);
  const body = await r.json();
  // The export file (made from the tables): its two markers and a UTC moment with a Z at the top, and the dashboards'
  // trees inside its content, so no top-level "dashboards" key (HOPS 2 would take the file as its own).
  expect(body.format).toBe('hops');
  expect(body.version).toBe(1);
  expect(body.exportedAt).toMatch(/Z$/);
  expect(Object.keys(body).sort()).toEqual(['content', 'exportedAt', 'format', 'version']);
  const content = body.content;
  expect(Array.isArray(content.dashboards)).toBe(true);
  const live = await (await request.get('/api/config')).json();
  expect(content.dashboards.map((d: { id: string }) => d.id).sort())
    .toEqual(live.dashboards.map((d: { id: string }) => d.id).sort());
  // Self-contained: nothing said missing, and every picture of yours an entry names has its bytes in the file.
  expect(r.headers()['x-hops-missing-assets']).toBeUndefined();
  for (const e of [...content.icons, ...content.backgrounds] as { ref: string; picture?: string }[]) {
    if (e.picture) expect(content.pictures[e.picture], e.ref).toBeTruthy();
  }
});
