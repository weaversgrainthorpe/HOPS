import type { Page, APIRequestContext, BrowserContext, Locator } from '@playwright/test';
import { expect } from '@playwright/test';
import { ADMIN_TEST_PASSWORD } from './constants';
// The editing width's media query, the product's own (Task 109: 719 px and narrower can't edit), so a change to
// the 720 px rule is followed here too.
import { EDIT_QUERY } from '../../frontend/src/lib/stores/phoneScreen';
// The wire form the server reads and saves (data rework §4.1), generated from the Go lists.
import { READ_FORMAT, WIRE_DASHBOARD_ANSWER_ONLY, type Dashboard as WireDashboard, type Item as WireItem, type Tab as WireTab } from '../../frontend/src/lib/generated/wire';
import readCases from '../../backend/internal/api/testdata/read_cases.generated.json' with { type: 'json' };
import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import * as zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';

// Helpers shared across e2e specs. Keep these tight — generic helpers that
// every spec needs (unique names, simple CRUD via UI, CSRF-aware fetch).
// Anything that's only used by one spec belongs inside that spec.

/**
 * Generate a unique-enough name for test fixtures so parallel tests (or
 * re-runs against a non-fresh server) don't collide.
 */
export function uniqueName(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
}

/**
 * A 1×1 PNG of its own each time it is called. HOPS keeps one copy of a picture uploaded twice (an upload of a
 * picture already there is the entry already there, rework 3.4), so a test that uploads several pictures, or that
 * must not meet another test's leftover, gives each a different picture.
 */
let uniquePngs = 0;
export function uniquePng(): Buffer {
  const n = ++uniquePngs;
  const pixel = Buffer.from([0, (n * 37) & 255, (n * 101 + Date.now()) & 255, (Math.random() * 256) | 0, 255]);
  const chunk = (type: string, data: Buffer) => {
    const len = Buffer.alloc(4);
    len.writeUInt32BE(data.length);
    const crc = Buffer.alloc(4);
    crc.writeUInt32BE(zlib.crc32(Buffer.concat([Buffer.from(type), data])) >>> 0);
    return Buffer.concat([len, Buffer.from(type), data, crc]);
  };
  const ihdr = Buffer.from([0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0]); // 1×1, 8-bit RGBA
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', zlib.deflateSync(pixel)),
    chunk('IEND', Buffer.alloc(0))
  ]);
}

/**
 * Read the CSRF token from cookies on the given context (set on login).
 * Mutation requests must echo it in X-CSRF-Token.
 */
export async function getCsrfToken(context: BrowserContext): Promise<string> {
  const cookies = await context.cookies();
  const csrf = cookies.find(c => c.name === 'hops_csrf');
  if (!csrf) throw new Error('hops_csrf cookie not present — was the setup auth project run?');
  return csrf.value;
}

/**
 * Wrapper for authenticated API requests through Playwright's APIRequestContext.
 * Adds CSRF header for non-GET. Uses the browser context's cookies so the
 * session is shared with the page tests.
 */
export async function apiRequest(
  context: BrowserContext,
  request: APIRequestContext,
  method: 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH',
  path: string,
  body?: unknown,
): Promise<Response> {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (method !== 'GET') {
    headers['X-CSRF-Token'] = await getCsrfToken(context);
  }
  const resp = await request.fetch(path, {
    method,
    headers,
    data: body ? JSON.stringify(body) : undefined,
  });
  return resp as unknown as Response;
}

/**
 * Sign in through the in-place sign-in dialog (the same one the dashboard pencil and Settings
 * open), which must already be showing. Resolves once the dialog has closed. HOPS has one admin,
 * so the dialog asks only for the password: every spec that signs in here checks there is no user
 * name to type.
 */
export async function signInDialog(page: Page, password = ADMIN_TEST_PASSWORD) {
  const dlg = page.getByRole('dialog', { name: 'Sign in' });
  await expect(dlg).toBeVisible();
  await expect(dlg.getByLabel(/user ?name/i)).toHaveCount(0);
  await dlg.getByLabel('Password', { exact: true }).fill(password);
  await dlg.getByLabel('Password', { exact: true }).press('Enter');
  await expect(dlg).toHaveCount(0);
}

/** Settings → Dashboards (the dashboard list), signed in: wait for the list. */
export async function openSettings(page: Page) {
  await page.goto('/settings/dashboards');
  await expect(page.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible();
  await expect(page.getByRole('button', { name: 'New Dashboard' })).toBeVisible();
}

/**
 * Settings → Discovery (a normal Settings section at /settings/discovery), signed in:
 * wait for the sidebar with Discovery current, the section title and its New scan action.
 */
export async function openDiscovery(page: Page) {
  await page.goto('/settings/discovery');
  const side = page.getByRole('navigation', { name: 'Settings sections' });
  await expect(side).toBeVisible();
  await expect(side.locator('a.side-item').filter({ hasText: /^\s*Discovery\s*$/ })).toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('heading', { name: 'Discovery', level: 2, exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'New scan', exact: true })).toBeVisible();
}

/**
 * Create a dashboard via the UI from Settings (the admin home), open it and turn edit mode on.
 * Returns the URL path the dashboard ended up on. Its name is pushed onto `track` once it
 * exists; the caller deletes those afterwards (deleteDashboardsNamed) so later specs start from
 * the same set of dashboards.
 */
export async function createDashboardViaUI(page: Page, name: string, urlPath?: string, track?: string[]): Promise<string> {
  await openSettings(page);
  await page.getByRole('button', { name: 'New Dashboard' }).click();
  await page.fill('input#new-name', name);
  if (urlPath) {
    await page.fill('input#new-path', urlPath);
  }
  await page.click('.new-dashboard-form button.btn-primary:has-text("Create")');
  // The dashboard name is the `.row-title` inside its `button.dashboard-info` (not a heading: none may sit in a button).
  const rowName = page.locator('.dashboard-info .row-title').filter({ hasText: name });
  await expect(rowName).toBeVisible({ timeout: 5_000 });
  // Created: from here on the caller's cleanup owns it (not before — a failed create must not
  // add a second, misleading cleanup failure).
  track?.push(name);
  await rowName.click();
  await page.waitForLoadState('networkidle');
  // Opening a dashboard doesn't enter edit mode; the "Exit edit mode" label is the
  // unambiguous in-edit-mode signal.
  const enterEdit = page.locator('[aria-label="Enter edit mode"]');
  await expect(enterEdit.or(page.locator('[aria-label="Exit edit mode"]'))).toBeVisible();
  if (await enterEdit.isVisible()) {
    await enterEdit.click();
  }
  await expect(page.locator('[aria-label="Exit edit mode"]')).toBeVisible({ timeout: 5_000 });
  await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
  return new URL(page.url()).pathname;
}

/**
 * Leave edit mode on `page` if it is in it (Discard when asked), and wait for its edit lease to be
 * released: while a dashboard is open in edit mode, HOPS refuses writes to it from anywhere else
 * (the cleanup's API delete included).
 */
export async function leaveEditMode(page: Page) {
  if (page.isClosed()) return;
  const exit = page.locator('[aria-label="Exit edit mode"]');
  if (!(await exit.isVisible().catch(() => false))) {
    // A phone-width page keeps the button out of sight: widen it to reach it.
    if (!(await page.getByRole('toolbar', { name: 'Editing' }).count())) return;
    await page.setViewportSize({ width: 1280, height: 800 });
    if (!(await exit.isVisible().catch(() => false))) return;
  }
  const released = page
    .waitForResponse((r) => r.request().method() === 'DELETE' && /\/edit-lease$/.test(r.url()), { timeout: 5_000 })
    .catch(() => null);
  await exit.click();
  const enter = page.locator('[aria-label="Enter edit mode"]');
  const discard = page.getByRole('dialog').getByRole('button', { name: 'Discard', exact: true });
  await expect(enter.or(discard)).toBeVisible();
  if (await discard.isVisible()) await discard.click();
  await expect(enter).toBeVisible();
  await released;
}

/**
 * For a cleanup: release every edit lease `page` holds, without touching its UI (a dialog may still
 * be open, and a draft may be unsaved), so the cleanup's API writes aren't refused. The page's
 * tabs say their leases on the same-browser presence channel (hops.editPresence), which only this
 * browser hears; each is released through the API. A page not in edit mode costs nothing.
 * A window narrower than 720 px hides the editing bar while edit mode can still be on (the window turned
 * narrow with unsaved changes, Task 109), so there the page is always asked: no bar is no proof of no lease.
 */
export async function releaseEditLeases(page: Page) {
  if (page.isClosed()) return;
  const bar = await page.getByRole('toolbar', { name: 'Editing' }).count().catch(() => 0);
  const narrow = await page.evaluate((q) => window.matchMedia(q).matches, EDIT_QUERY).catch(() => false);
  if (!bar && !narrow) return;
  const tokens = await page
    .evaluate(
      () =>
        new Promise<{ dashboardId: string; lease?: string }[]>((resolve) => {
          const ch = new BroadcastChannel('hops.editPresence');
          const reqId = `cleanup-${Math.random().toString(36).slice(2)}`;
          const done = (edits: { dashboardId: string; lease?: string }[]) => {
            ch.close();
            resolve(edits);
          };
          ch.onmessage = (e: MessageEvent) => {
            if (e.data?.type === 'here' && e.data.reqId === reqId) done(e.data.edits ?? []);
          };
          ch.postMessage({ type: 'who', reqId });
          setTimeout(() => done([]), 1_000);
        })
    )
    .catch(() => []);
  for (const e of tokens) {
    if (!e.lease) continue;
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(e.dashboardId)}/edit-lease`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
      data: JSON.stringify({ token: e.lease })
    });
    // 401: that page was signed out, and a signed-out editor's lease has already ended.
    expect(r.ok() || r.status() === 401, `cleanup: release the edit lease on ${e.dashboardId}: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
}

/**
 * Close a browser context after releasing the edit leases its pages hold. Playwright closes a
 * context without the page's own "pagehide" release, so a lease would otherwise block the
 * dashboard (and the cleanup's delete) for two minutes.
 */
export async function closeContext(ctx: BrowserContext) {
  for (const p of ctx.pages()) await releaseEditLeases(p);
  await ctx.close();
}

/**
 * Record the edit-lease tokens `page` takes (dashboard id → token). Call it before the page enters
 * edit mode. With dropEditLease, a test can play "another device" writing to that dashboard.
 */
export function recordEditLeases(page: Page): Map<string, string> {
  const leases = new Map<string, string>();
  page.on('response', async (r) => {
    const m = /\/api\/dashboards\/([^/]+)\/edit-lease$/.exec(new URL(r.url()).pathname);
    if (!m || r.request().method() !== 'POST' || !r.ok()) return;
    const body = await r.json().catch(() => null);
    if (body?.token) leases.set(decodeURIComponent(m[1]), body.token);
  });
  return leases;
}

/**
 * Drop `page`'s edit lease on `dashboardId` as if it had run out (a sleeping laptop), so a write
 * from "another device" goes through and the page meets it at Save, as before leases.
 */
export async function dropEditLease(page: Page, leases: Map<string, string>, dashboardId: string) {
  await expect.poll(() => leases.has(dashboardId), { message: `the page holds the edit lease on ${dashboardId}` }).toBe(true);
  const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(dashboardId)}/edit-lease`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
    data: JSON.stringify({ token: leases.get(dashboardId) })
  });
  expect(r.ok(), `drop the edit lease: ${r.status()} ${await r.text()}`).toBeTruthy();
  expect((await r.json()).released, 'the edit lease was held').toBe(true);
}

/**
 * Delete the named dashboards through the API (at their stored revisions). Each must exist and
 * each delete must succeed — a failed cleanup is a failure, never ignored, because a leftover
 * dashboard lengthens the navbar and changes later specs' layout. The page's edit leases are
 * released first (a dashboard open in edit mode refuses writes from elsewhere).
 */
export async function deleteDashboardsNamed(page: Page, names: string[]) {
  if (names.length) await releaseEditLeases(page);
  for (const name of names) {
    const cfg = await (await page.request.get('/api/config')).json();
    const d = cfg.dashboards.find((x: { name: string }) => x.name === name);
    expect(d, `cleanup: dashboard "${name}" exists`).toBeTruthy();
    const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(d.id)}?revision=${d.revision}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
    });
    expect(r.ok(), `cleanup: delete dashboard "${name}": ${r.status()} ${await r.text()}`).toBeTruthy();
  }
}

/**
 * Convenience login (used by specs that don't reuse the storageState — eg. auth boundary tests
 * that need to start unauthenticated). Settings is the admin home: logged out, it asks for the
 * password in place.
 */
export async function login(page: Page, password = ADMIN_TEST_PASSWORD) {
  await page.goto('/settings');
  await signInDialog(page, password);
  // /settings opens its first page, Dashboards, signed in.
  await expect(page).toHaveURL(/\/settings\/dashboards$/);
  await expect(page.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Dashboards', level: 2 })).toBeVisible();
}

/** A setting as Settings › Global settings has it: whether a value is saved for it (chosen) and the value in use. */
export interface SettingWas { key: string; chosen: boolean; value: string }

/** How a setting is now (to put it back afterwards with putSettingBack). */
export async function settingNow(page: Page, key: string): Promise<SettingWas> {
  const list = await (await page.request.get('/api/settings')).json();
  const item = (list.settings || []).find((s: { key: string }) => s.key === key);
  expect(item, `setting ${key} exists`).toBeDefined();
  return { key, chosen: Boolean(item.chosen), value: String(item.value) };
}

/**
 * Set a runtime setting through the API (shared session) and return how it was, so the caller can
 * put it back with putSettingBack. Fails loudly if the setting is missing or the write is refused.
 */
export async function setSetting(page: Page, key: string, value: string): Promise<SettingWas> {
  const was = await settingNow(page, key);
  // Already so: nothing to change, so nothing is sent.
  if (was.value === value) return was;
  const r = await page.request.put(`/api/settings/${key}`, {
    headers: { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' },
    data: JSON.stringify({ value }),
  });
  expect(r.ok(), `set ${key}=${value}: ${r.status()} ${await r.text()}`).toBeTruthy();
  return was;
}

/**
 * Put a setting back exactly as setSetting found it. One nothing was saved for goes back to nothing saved, as Reset
 * to default does (saving its value, even the default's, would leave it "Changed (default …)" for every later
 * spec); one that was saved is saved at its value. Then the list must say both as they were.
 */
export async function putSettingBack(page: Page, was: SettingWas): Promise<void> {
  if (was.chosen) {
    await setSetting(page, was.key, was.value);
  } else {
    const r = await page.request.delete(`/api/settings/${was.key}`, {
      headers: { 'X-CSRF-Token': await getCsrfToken(page.context()) },
    });
    expect(r.ok(), `reset ${was.key} to nothing saved: ${r.status()} ${await r.text()}`).toBeTruthy();
  }
  expect(await settingNow(page, was.key), `${was.key} is put back as it was`).toEqual(was);
}

/**
 * A REAL touch long-press on `target` (Chromium's touch input via CDP: touchstart, held `ms`, touchend,
 * no movement), at a fraction of its box (default 30 % across, 60 % down: clear of a corner edit
 * handle). On an editor item this is the touch path to its menu (dragController: drag-ready after
 * 400 ms, released without moving → the item menu). Needs a touch-enabled context (hasTouch).
 */
export async function longPress(page: Page, target: Locator, ms = 650, at: { fx: number; fy: number } = { fx: 0.3, fy: 0.6 }) {
  const b = await target.boundingBox();
  if (!b) throw new Error('longPress: the target has no box (not visible?)');
  const x = b.x + b.width * at.fx;
  const y = b.y + b.height * at.fy;
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [{ x, y }] });
    await page.waitForTimeout(ms);
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
  } finally {
    await cdp.detach();
  }
}

/**
 * Wait until no visual flourish is playing (a folder opening, a drill, a page slide, an edit's
 * glide / pop-in / delete copy). Geometry checks measure the boxes at rest, never mid-animation.
 */
export async function flourishesDone(page: Page): Promise<void> {
  // A flourish starts on the frame after its change is drawn: let two frames pass first.
  await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
  await expect(page.locator('[data-flourish], [data-testid="flourish-ghost"]')).toHaveCount(0);
}

/**
 * Start a light loopback discovery scan (phase 3.7b: on /api/discovery/scan, which replaces the latest scan, the only
 * one HOPS keeps) and return the word an old scan address uses ('latest': /settings/discovery/latest, which opens
 * Settings › Discovery, where the latest scan is shown since phase 3.7c). HOPS allows ONE scan at
 * a time (a second gets 409), so a scan an earlier spec left running is cancelled first, waiting until it has
 * actually stopped. With `leaveRunning: false` (the default) the new scan is cancelled too, so it never blocks a later
 * spec; pages that only need a scan to exist work the same.
 */
export async function startScan(page: Page, opts: { leaveRunning?: boolean } = {}): Promise<string> {
	const headers = { 'X-CSRF-Token': await getCsrfToken(page.context()), 'Content-Type': 'application/json' };
	const running = async (): Promise<boolean> => {
		const r = await page.request.get('/api/discovery/scan');
		expect(r.ok(), `the latest scan: ${r.status()}`).toBeTruthy();
		return (await r.json()).scan?.state === 'running';
	};
	const cancel = async () => {
		const c = await page.request.post('/api/discovery/scan/cancel', { headers });
		expect([200, 404, 409].includes(c.status()), `cancel the scan: ${c.status()} ${await c.text()}`).toBeTruthy();
	};
	if (await running()) await cancel();
	await expect.poll(running, { message: 'an earlier scan stopped', timeout: 15_000 }).toBe(false);
	// Loopback only, always: a scan of this computer only never checks the gateway (Task 116), which is
	// what keeps the suite (release mode too, which has no --no-lan-multicast) off the real router. A
	// spec that scans any other range, even TEST-NET, would check the real router's ports.
	const r = await page.request.post('/api/discovery/scan', { headers, data: JSON.stringify({ ranges: '127.0.0.1/32', intensity: 'light', domain: '' }) });
	expect(r.ok(), await r.text()).toBeTruthy();
	if (!opts.leaveRunning) {
		await cancel();
		await expect.poll(running, { message: 'the new scan stopped', timeout: 15_000 }).toBe(false);
	}
	return 'latest';
}

/**
 * Filter toggle groups (Discovery re-scan, Detectors) share one look in both themes: the chosen
 * button is filled (aria-pressed=true); the others are outline buttons (visible edge, pointer
 * cursor, a hover state) with aria-pressed=false.
 */
export async function expectFilterToggleLook(page: Page, group: Locator): Promise<void> {
	const buttons = group.getByRole('button');
	const n = await buttons.count();
	expect(n).toBeGreaterThan(1);
	const style = (b: Locator) => b.evaluate((el) => {
		const cs = getComputedStyle(el);
		return { bg: cs.backgroundColor, edge: cs.borderTopColor, width: cs.borderTopWidth, line: cs.borderTopStyle, cursor: cs.cursor };
	});
	const transparent = (c: string) => c === 'transparent' || /rgba\(.*,\s*0\)$/.test(c);
	for (const theme of ['dark', 'light']) {
		await page.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
		let pressed = 0;
		for (let i = 0; i < n; i++) {
			const b = buttons.nth(i);
			const p = await b.getAttribute('aria-pressed');
			expect(p === 'true' || p === 'false', `aria-pressed on button ${i}`).toBe(true);
			const s = await style(b);
			expect(s.cursor, `${theme}: cursor on button ${i}`).toBe('pointer');
			if (p === 'true') {
				pressed++;
				expect(transparent(s.bg), `${theme}: the chosen button is filled`).toBe(false);
			} else {
				expect(s.line, `${theme}: outline on button ${i}`).toBe('solid');
				expect(s.width, `${theme}: outline on button ${i}`).toBe('1px');
				expect(transparent(s.edge), `${theme}: visible edge on button ${i}`).toBe(false);
				expect(transparent(s.bg), `${theme}: unchosen button ${i} is not filled`).toBe(true);
				await b.hover();
				await expect.poll(async () => transparent((await style(b)).bg), `${theme}: hover state on button ${i}`).toBe(false);
				await page.mouse.move(0, 0);
				// Buttons fade their background (0.2 s): the hover has to have faded before the next read, or the
				// next theme's pass reads this button part-way back to transparent (the flake seen in Task 8).
				await expect.poll(async () => transparent((await style(b)).bg), `${theme}: hover ends on button ${i}`).toBe(true);
			}
		}
		expect(pressed, `${theme}: exactly one chosen`).toBe(1);
	}
}

/**
 * Answer the page's status reads (Task 34: one tile, GET /api/status/{id}, or many in one request,
 * GET /api/status?id=a&id=b, which the page polls with). `answer` gives one tile's body; 'abort' fails the
 * whole request, as an unreachable server does.
 */
export async function routeStatus(page: Page, answer: (id: string) => Record<string, unknown> | 'abort'): Promise<void> {
  await page.route(
    (u) => u.pathname === '/api/status' || u.pathname.startsWith('/api/status/'),
    (r) => {
      const u = new URL(r.request().url());
      const one = u.pathname.startsWith('/api/status/') ? decodeURIComponent(u.pathname.slice('/api/status/'.length)) : null;
      const ids = one !== null ? [one] : u.searchParams.getAll('id');
      const bodies = ids.map((id) => [id, answer(id)] as const);
      if (bodies.some(([, b]) => b === 'abort')) return r.abort('failed');
      const body = one !== null ? bodies[0][1] : { statuses: Object.fromEntries(bodies) };
      return r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    }
  );
}

/** The page's answer for tile `id`'s status, from either status read (Task 34), or undefined when it has none. */
export async function statusIn(resp: { url(): string; json(): Promise<any> }, id: string): Promise<any> {
  const u = new URL(resp.url());
  if (u.pathname === `/api/status/${id}`) return resp.json();
  if (u.pathname === '/api/status' && u.searchParams.getAll('id').includes(id)) return (await resp.json()).statuses?.[id];
  return undefined;
}

/** True when `resp` is a status read that answers tile `id` (one tile, or a batch holding it). */
export function readsStatusOf(resp: { url(): string }, id: string): boolean {
  const u = new URL(resp.url());
  return u.pathname === `/api/status/${id}` || (u.pathname === '/api/status' && u.searchParams.getAll('id').includes(id));
}

/**
 * Size the window so the PAGE is `width` px wide: a phone or tablet's screen, whose overlay scrollbar takes no
 * room. HOPS keeps a classic scrollbar's room (html { scrollbar-gutter: stable }), and headless Chromium
 * reserves that gutter even with its scrollbars hidden, which would leave the page 15 px narrower than the
 * screen it stands for. The window is widened by exactly the gutter, so the usable width — the layout's own
 * width, <html>'s drawn box — is `width`. (documentElement.clientWidth does not see a reserved gutter while
 * the scrollbar itself is hidden: it says the window's width, so it is not used here.)
 */
export async function setUsableWidth(page: Page, width: number, height: number): Promise<void> {
	const usable = () => page.evaluate(() => document.documentElement.getBoundingClientRect().width);
	await page.setViewportSize({ width, height });
	const gutter = await page.evaluate(() => window.innerWidth - document.documentElement.getBoundingClientRect().width);
	if (gutter > 0.5) await page.setViewportSize({ width: Math.round(width + gutter), height });
	await expect.poll(usable, { message: `the page is ${width} px wide` }).toBeCloseTo(width, 0);
}

/**
 * The one settings-first seed (seed-settings.py, which start-test-server.sh runs too): writes `settings` into the
 * hops.db at `dbPath` before HOPS's first start, as Settings › Global settings saves them (the fresh install keeps
 * each through the setting's own check, and refuses to start on one it can't keep). Into an older HOPS's database
 * (its app_settings table already made by that release), the rows are added to that table.
 */
export function seedSettings(dbPath: string, settings: Record<string, string>): void {
  const script = path.join(path.dirname(fileURLToPath(import.meta.url)), 'seed-settings.py');
  execFileSync('python3', ['-I', script, dbPath, ...Object.entries(settings).map(([k, v]) => `${k}=${v}`)]);
}

/**
 * Store the tab-level folder `folderId` of dashboard `dashId` at `w` x `h` cells straight in the shared test
 * server's tables (folders.open_w/open_h), as an older HOPS (or a minimum raised since) leaves a folder below its
 * minimum. No write path makes one (a save refuses a folder made too small; the upgrade enlarges it), so this is the
 * only way to seed one. The test server writes where its database is (start-test-server.sh DATA_INFO); the tables
 * are read on every request, so the next GET sees it. One locked SQLite transaction, refused unless it changes
 * exactly that one tab-level folder of that dashboard. Synthetic dashboards only.
 */
export function storeFolderBox(dashId: string, folderId: string, w: number, h: number): void {
  const port = process.env.HOPS_TEST_PORT || '18080';
  const info = path.join(process.env.TMPDIR || os.tmpdir(), `hops-prerelease-data-${port}.json`);
  if (!fs.existsSync(info)) throw new Error(`storeFolderBox: ${info} is missing: the test server was not started by start-test-server.sh`);
  const db = JSON.parse(fs.readFileSync(info, 'utf8')).db as string;
  execFileSync('python3', ['-I', '-c', `
import sqlite3, sys
db, dash, folder, w, h = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4]), int(sys.argv[5])
c = sqlite3.connect(db, timeout=10, isolation_level=None)
c.execute("BEGIN IMMEDIATE")
n = c.execute("""UPDATE folders SET open_w = ?, open_h = ? WHERE item_id = ? AND item_id IN
    (SELECT i.id FROM items i JOIN tabs t ON i.tab_id = t.id WHERE t.dashboard_id = ? AND i.kind = 'folder')""",
    (w, h, folder, dash)).rowcount
if n != 1:
    c.execute("ROLLBACK")
    sys.exit("storeFolderBox: folder %s is not a tab-level folder of dashboard %s" % (folder, dash))
c.execute("COMMIT")
`, db, dashId, folderId, String(w), String(h)]);
}

/**
 * A minimised folder's button name, as Folder.svelte says it: "<name>, folder with 2 tiles and 1 folder" — its
 * `n` children counted by kind (tiles and folders, never "items"), in any split that adds up to `n`.
 */
export function folderButtonName(name: string, n: number): RegExp {
	const esc = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
	const splits: string[] = [];
	for (let f = 0; f <= n; f++) {
		const t = n - f;
		const parts = [t ? `${t} tiles?` : '', f ? `${f} folders?` : ''].filter(Boolean);
		if (parts.length) splits.push(parts.join(' and '));
	}
	return new RegExp(`^${esc}, folder with (?:${splits.join('|')})\\b`);
}

/**
 * The background picker's picture list is Settings › Backgrounds' own list in choose mode (Task 68b; since rework
 * 3.4 the one list, PictureList): find a picture by its name with the list's Search, then click its Choose (or Add
 * to slideshow).
 */
export async function choosePicture(picker: Locator, name: string): Promise<void> {
  await picker.locator('[data-picture-list]').getByRole('searchbox', { name: 'Search', exact: true }).fill(name);
  await picker.getByRole('button', { name: new RegExp(`^(Choose ${name}|Add ${name} to the slideshow)$`) }).click();
}

/** The part of the window the page is drawn in: the window less the page scrollbar's room, which app.css always keeps
 *  (`scrollbar-gutter: stable`), so a popup reaching into that room is cut off there (Task 191 review 1, finding 1). */
export async function visibleWidth(page: Page): Promise<number> {
  return page.evaluate(() => {
    const probe = document.createElement('div');
    probe.style.cssText = 'position: fixed; left: 0; top: 0; width: 100%; height: 1px; visibility: hidden; pointer-events: none';
    document.body.appendChild(probe);
    const w = probe.getBoundingClientRect().width;
    probe.remove();
    return w;
  });
}

/**
 * A test dashboard made through HOPS's own routes: POST /api/dashboards
 * makes it, then PUT /api/dashboards/{id} saves `tabs` (and `extra`) into it, in the wire form as the server
 * holds it (generated types). No old-shape fixture and nothing converting one (the no-old-shape rule). Returns
 * the server's id for the dashboard and its address. Either request failing fails the test, saying why.
 */
export async function seedDashboard(
  page: Page, context: BrowserContext, name: string, urlPath: string, tabs: WireTab[], extra: Partial<WireDashboard> = {}
): Promise<{ id: string; path: string }> {
  const made = await page.request.post('/api/dashboards', {
    headers: { 'X-CSRF-Token': await getCsrfToken(context) }, data: { name, path: urlPath }
  });
  expect(made.status(), `create ${name}: ${await made.text()}`).toBe(200);
  const { id } = (await made.json()) as { id: string };
  const stored = await saveDashboard(page, context, id, { ...extra, tabs }, name);
  return { id, path: stored.path };
}

/**
 * Saves `change` into the dashboard `id` as the editor saves it: reads it whole (readDashboard), leaves out what
 * only the read sends, and PUTs it back in the current form at the revision it read. A refused save fails the test,
 * saying why; so does a save that drops part of it (decision 4: a fixture that loses part of itself is broken, never
 * quietly used). Returns the dashboard as it was read. `label` names it in a failure (its id when not given).
 */
export async function saveDashboard(
  page: Page, context: BrowserContext, id: string, change: Partial<WireDashboard>, label = id
): Promise<WireDashboard> {
  const headers = { 'X-CSRF-Token': await getCsrfToken(context) };
  const stored = { ...(await readDashboard(page, id)) } as WireDashboard & Record<string, unknown>;
  for (const k of WIRE_DASHBOARD_ANSWER_ONLY) delete stored[k]; // what the read alone sends (generated from Go)
  const saved = await page.request.put(`/api/dashboards/${encodeURIComponent(id)}`, {
    headers, data: { format: READ_FORMAT, dashboard: { ...stored, ...change }, revision: stored.revision }
  });
  expect(saved.status(), `save ${label}: ${await saved.text()}`).toBe(200);
  expect((await saved.json()).dropped, `save ${label}: dropped from the save`).toBeUndefined();
  return stored;
}

/** One dashboard as the server sends it (GET /api/config/dashboard/{id}): the wire form, whole. */
export async function readDashboard(page: Page, id: string): Promise<WireDashboard> {
  const r = await page.request.get(`/api/config/dashboard/${encodeURIComponent(id)}`);
  expect(r.status(), `read dashboard ${id}: ${await r.text()}`).toBe(200);
  return ((await r.json()) as { dashboard: WireDashboard }).dashboard;
}

/**
 * The v3 Showcase export as the server reads it (the wire form Go makes from configdoc's fixture: the read cases),
 * seeded through seedDashboard as `name` at `/<p>`, every item and tab id prefixed with `p` so this copy never
 * collides with another. Returns the dashboard's id (`dash`), its address and the id maker.
 */
export async function seedShowcase(page: Page, context: BrowserContext, name: string, p: string) {
  const wire = (readCases as unknown as { fixture: string; wire: WireDashboard[] }[]).find((c) => c.fixture === 'v3_showcase_export.json')!.wire[0];
  const id = (s: string) => `${p}-${s}`;
  const renamed = (items: WireItem[]): WireItem[] => items.map((n) => ({
    ...n, id: id(n.id), ...(n.folder ? { folder: { ...n.folder, items: renamed(n.folder.items ?? []) } } : {})
  }));
  const tabs: WireTab[] = wire.tabs.map((t) => ({ ...t, id: id(t.id), items: renamed(t.items) }));
  const d = await seedDashboard(page, context, name, `/${p}`, tabs, {
    header: wire.header, settings: wire.settings, background: wire.background, newItemSize: wire.newItemSize
  });
  return { dash: d.id, path: d.path, id };
}

/**
 * A computer paired with HOPS through its own routes, as a helper pairs (POST /api/helpers/codes as the admin, then
 * POST /api/helpers/pair with that code and the hello a helper sends), never by a database write. No helper runs for
 * it, so it never connects: HOPS lists it as not connected and its tiles' dots are red. Synthetic facts only.
 * Returns its id; removeComputer takes it away again. Either request failing fails the test, saying why.
 */
export async function pairComputer(page: Page, context: BrowserContext, name: string): Promise<string> {
  const minted = await page.request.post('/api/helpers/codes', { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
  expect(minted.status(), `make a pairing code for ${name}: ${await minted.text()}`).toBe(200);
  const { code } = (await minted.json()) as { code: string };
  const paired = await page.request.post('/api/helpers/pair', {
    data: { code, name, version: '0.0.0-e2e', os: 'linux', arch: 'amd64', account: 'e2e' }
  });
  expect(paired.status(), `pair ${name}: ${await paired.text()}`).toBe(200);
  return ((await paired.json()) as { helperId: string }).helperId;
}

/** Removes a computer pairComputer added (DELETE /api/helpers/{id}); its tiles must be gone first. */
export async function removeComputer(page: Page, context: BrowserContext, id: string): Promise<void> {
  const r = await page.request.delete(`/api/helpers/${encodeURIComponent(id)}`, { headers: { 'X-CSRF-Token': await getCsrfToken(context) } });
  expect(r.status(), `remove computer ${id}: ${await r.text()}`).toBe(204);
}
