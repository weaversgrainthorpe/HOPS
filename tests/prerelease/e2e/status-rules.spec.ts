import { test, expect, type Page, type BrowserContext } from './fixtures';
import * as http from 'node:http';
import type { AddressInfo } from 'node:net';
import { getCsrfToken, deleteDashboardsNamed, setSetting } from '../helpers';

// In a REAL browser: a tile's own status rules. "Page must contain" text that is absent makes the
// badge Offline with the reason in its tooltip; correcting it turns the tile up; a bad "counts as
// up" list blocks Save with the reason visible. The target is a fixture server this spec starts on
// loopback only (netguard allows loopback targets, so no special handling is needed). A check pass
// is triggered the way the server does it itself: toggling status.checks_enabled runs one at once,
// and changed rules are probed on that pass without waiting for the interval.

let server: http.Server;
let target: string;
test.beforeAll(async () => {
  server = http.createServer((_req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html' });
    res.end('<html><body>Hello from the fixture</body></html>');
  });
  await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
  target = `http://127.0.0.1:${(server.address() as AddressInfo).port}/`;
});
test.afterAll(async () => {
  await new Promise((ok) => server.close(ok));
});

const placement = { x: 0, y: 0, w: 4, h: 4 };

async function importDash(page: Page, context: BrowserContext, dash: Record<string, unknown>) {
  const cfg = await (await page.request.get('/api/config')).json();
  const doc = {
    format: 'hops-export', schemaVersion: 3, exportedAt: new Date().toISOString(), exportType: 'single-dashboard',
    config: { layoutVersion: cfg.layoutVersion, dashboards: [dash] }
  };
  const r = await page.request.post('/api/config/import', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) },
    multipart: { file: { name: 'rules.json', mimeType: 'application/json', buffer: Buffer.from(JSON.stringify(doc)) } }
  });
  expect(r.status(), await r.text()).toBe(200);
}

/** Runs a check pass: switching the global gate off and on makes the server probe straight away. */
async function checkPass(page: Page) {
  await setSetting(page, 'status.checks_enabled', 'false');
  await setSetting(page, 'status.checks_enabled', 'true');
}

test('page must contain: absent text is down with the reason; fixing it turns the tile up; a bad code list blocks Save', async ({ page, context }) => {
  const p = `sr${Date.now().toString(36)}`;
  const tileId = `${p}-tile`;
  const name = `Rules ${p}`;
  const before = await setSetting(page, 'status.checks_enabled', 'true');
  try {
    await importDash(page, context, {
      id: `${p}-dash`, name, order: 0, path: `/${p}`, revision: 1,
      settings: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
      tabs: [{
        id: `${p}-tab`, name: 'Main', order: 0,
        root: { columns: 48, children: [{
          id: tileId, kind: 'tile', type: 'link', name: 'Fixture', url: target, icon: 'mdi:lan', openMode: 'newtab',
          size: 'medium', order: 0, placement,
          statusCheck: { type: 'http', enabled: true, interval: 60, mustContain: 'no such words here' }
        }] }
      }]
    });
    await checkPass(page);
    await expect.poll(async () => (await (await page.request.get(`/api/status/${tileId}`)).json()).status).toBe('down');

    await page.goto(`/${p}`);
    const node = page.locator(`[data-node-id="${tileId}"]`);
    const badge = node.locator('.status-badge .status-indicator');
    await expect(badge).toHaveAttribute('title', "Offline: the page doesn't contain the text this tile looks for (edit the tile › Status check › Page must contain)");

    await page.locator('[aria-label="Enter edit mode"]').click();
    await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
    await node.click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Edit' }).click();
    const dlg = page.getByRole('dialog');
    const must = dlg.getByLabel('Page must contain');
    await expect(must).toHaveValue('no such words here');

    // A bad list blocks Save, with the reason in view.
    await dlg.getByRole('radio', { name: 'Only these answer codes' }).check();
    await dlg.getByPlaceholder('e.g. 200-299, 404').fill('200-');
    await expect(dlg.getByRole('alert')).toContainText("isn't a code or range");
    await expect(dlg.getByRole('button', { name: /^Save$/ })).toBeDisabled();
    await dlg.getByRole('radio', { name: /^Normal/ }).check();
    await expect(dlg.getByRole('alert')).toHaveCount(0);

    // Correct the text; save the dialog and the dashboard.
    await must.fill('hello from the fixture');
    await dlg.getByRole('button', { name: /^Save$/ }).click();
    await page.getByRole('toolbar', { name: 'Editing' }).getByRole('button', { name: /Save/ }).click();
    await expect.poll(async () => {
      const cfg = await (await page.request.get('/api/config')).json();
      const d = cfg.dashboards.find((x: { id: string }) => x.id === `${p}-dash`);
      return d.tabs[0].root.children[0].statusCheck;
    }).toEqual({ type: 'http', enabled: true, interval: 60, mustContain: 'hello from the fixture' });

    await checkPass(page);
    await expect.poll(async () => (await (await page.request.get(`/api/status/${tileId}`)).json()).status).toBe('up');
    await page.reload();
    await expect(page.locator(`[data-node-id="${tileId}"] .status-badge .status-indicator`)).toHaveAttribute('title', /Online/);
  } finally {
    await setSetting(page, 'status.checks_enabled', before);
    await deleteDashboardsNamed(page, [name]);
  }
});
