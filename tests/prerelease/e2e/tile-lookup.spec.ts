import { test, expect, type Page } from './fixtures';
import * as http from 'node:http';
import * as net from 'node:net';
import type { AddressInfo } from 'node:net';
import { uniqueName, createDashboardViaUI, deleteDashboardsNamed } from '../helpers';

// Batch T parts 1 and 2 in a REAL browser: the tile dialog's field order (Tab follows it) and
// "fill in Name and Icon from the Address". The addresses are a fixture server this spec starts on
// loopback only (netguard allows loopback), never a real internet site. The look-only preview (every dev
// build on this branch) refuses the lookup, as it contacts none of the sites in its copy of the owner's data,
// so that refusal is checked once and the lookup's answers are then mocked here, as in inside-hops.spec.ts
// and dead-links.spec.ts, each exactly as the real lookup gives it for this fixture server; the server's side
// is proved by internal/api/lookup_handlers_test.go. The real lookup runs again here when phase 3.12 lifts the
// look-only preview. Nothing leaves this machine.

let server: http.Server;
let base: string;
let closedPort: number;
test.beforeAll(async () => {
  server = http.createServer((req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html' });
    if (req.url?.startsWith('/app')) res.end('<html><head><title>Pi-hole - fixture</title></head><body>Pi-hole</body></html>');
    else if (req.url?.startsWith('/titled')) res.end('<html><head><title>Fixture NAS - Login</title></head></html>');
    else res.end('');
  });
  await new Promise<void>((ok) => server.listen(0, '127.0.0.1', ok));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  // A port with nothing listening (taken, then let go).
  const l = net.createServer();
  await new Promise<void>((ok) => l.listen(0, '127.0.0.1', ok));
  closedPort = (l.address() as AddressInfo).port;
  await new Promise((ok) => l.close(ok));
});
test.afterAll(async () => {
  await new Promise((ok) => server.close(ok));
});

const made: string[] = [];
test.afterEach(async ({ page }) => {
  await deleteDashboardsNamed(page, made.splice(0));
});

const toolbar = (page: Page) => page.getByRole('toolbar', { name: 'Editing' });

/** The lookup's answer for each fixture address, as the real server gives it (discovery.LookupResult). */
async function mockLookup(page: Page) {
  await page.route('**/api/lookup', (r) => {
    const u = new URL((r.request().postDataJSON() as { url: string }).url);
    const host = u.hostname;
    const body =
      u.port === String(closedPort)
        ? { host, reached: false, error: 'nothing is listening at that address' }
        : u.pathname.startsWith('/app')
          ? { host, reached: true, name: 'Pi-hole', nameSource: 'app', app: 'Pi-hole', iconUrl: '/api/icons/dashboard/pi-hole.svg', iconSource: 'app', iconRef: 'app:pi-hole' }
          : u.pathname.startsWith('/titled')
            ? { host, reached: true, name: 'Fixture NAS', nameSource: 'title' }
            : { host, reached: true, name: `${host} (port ${u.port})`, nameSource: 'address' };
    return r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });
}

test('a new link tile: Tab follows the field order, and leaving the Address fills in Name and Icon', async ({ page }) => {
  await createDashboardViaUI(page, uniqueName('Lookup'), undefined, made);
  await toolbar(page).getByRole('button', { name: 'Add tile' }).click();
  const dlg = page.getByRole('dialog', { name: 'New tile' });

  // Field order: Tile type, Address, Away address, Name, Description, Icon.
  await dlg.locator('#entry-type').focus();
  const order: string[] = [];
  for (let i = 0; i < 5; i++) {
    await page.keyboard.press('Tab');
    order.push(await page.evaluate(() => (document.activeElement as HTMLElement | null)?.id || document.activeElement?.className || ''));
  }
  expect(order.slice(0, 4)).toEqual(['url', 'away-url', 'name', 'description']);
  expect(order[4]).toContain('icon-summary');

  // The look-only preview refuses the lookup: said under the Address, and nothing is filled in.
  const status = dlg.getByTestId('url-lookup');
  await dlg.locator('#url').fill(`${base}/preview`);
  await dlg.locator('#url').press('Tab');
  await expect(status).toHaveText("Couldn't look up 127.0.0.1: This preview is look-only: nothing was changed.");
  await expect(dlg.locator('#name')).toHaveValue('');
  await mockLookup(page);

  // A recognised app: name and icon, said under the Address.
  await dlg.locator('#url').fill(`${base}/app`);
  await dlg.locator('#url').press('Tab');
  await expect(status).toHaveText(/Name and icon filled in from 127\.0\.0\.1/);
  await expect(dlg.locator('#name')).toHaveValue('Pi-hole');
  await expect(dlg.getByTestId('icon-summary-text')).toHaveText(/^Dashboard icon: Pi.?hole$/i);

  // The address changes: HOPS's own suggestion is replaced by the page title (the icon is left).
  await dlg.locator('#url').fill(`${base}/titled`);
  await dlg.locator('#url').press('Enter');
  await expect(status).toHaveText('Name filled in from the page title');
  await expect(dlg.locator('#name')).toHaveValue('Fixture NAS');

  // The admin types a name: a later lookup keeps it, and says so.
  await dlg.locator('#name').fill('My storage');
  await dlg.locator('#url').fill(`${base}/app?again`);
  await dlg.locator('#url').press('Tab');
  await expect(status).toHaveText(/your name was kept/);
  await expect(dlg.locator('#name')).toHaveValue('My storage');

  // Reached, nothing recognised.
  await dlg.locator('#url').fill(`${base}/empty`);
  await dlg.locator('#url').press('Tab');
  await expect(status).toHaveText("Reached 127.0.0.1 but didn't recognise it");

  // Couldn't reach: said, nothing filled.
  await dlg.locator('#url').fill(`http://127.0.0.1:${closedPort}/`);
  await dlg.locator('#url').press('Tab');
  await expect(status).toHaveText(/^Couldn't reach 127\.0\.0\.1 — fill in the name and icon yourself\./);
  await expect(dlg.locator('#name')).toHaveValue('My storage');
});
