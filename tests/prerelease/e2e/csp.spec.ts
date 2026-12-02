import { test, expect, type Page, type BrowserContext } from './fixtures';
import { getCsrfToken, seedDashboard } from '../helpers';
import type { Item as WireItem, Link } from '../../../frontend/src/lib/generated/wire';

// Browser security headers: the app runs under its restrictive
// Content-Security-Policy with NO violations — the SPA boot script (allowed by hash),
// the editor, an iframe tile, a built-in icon HOPS sends itself (connect-src 'self' only, Task 171)
// and Settings. Any `securitypolicyviolation` event or CSP console error fails the test.

const FRAME_URL = 'http://csp-frame-target.test/';

let made = '';

/** Collect CSP violations across navigations: as the page sees them (event, reported
 *  through a binding) and as the console reports them. */
async function watchCSP(page: Page): Promise<() => string[]> {
	const seen: string[] = [];
	await page.exposeFunction('__reportCSP', (v: string) => { seen.push(v); });
	await page.addInitScript(() => {
		document.addEventListener('securitypolicyviolation', (e) => {
			(window as unknown as { __reportCSP: (v: string) => void }).__reportCSP(
				`${e.violatedDirective} blocked ${e.blockedURI || '(inline)'} at ${e.sourceFile}:${e.lineNumber}`);
		});
	});
	page.on('console', (m) => {
		if (/Content.Security.Policy/i.test(m.text())) seen.push(m.text());
	});
	return () => [...seen];
}

/** Seed one dashboard through seedDashboard, the wire form (48 columns; a tile placed by its corner). */
async function seed(page: Page, context: BrowserContext) {
	const p = `m6csp${Date.now().toString(36)}`;
	const id = (s: string) => `${p}-${s}`;
	const tile = (n: string, x: number, item: Partial<WireItem> = {}, link: Partial<Link> = {}): WireItem => ({
		id: id(n), kind: 'link', name: n, icon: 'mdi:lan', size: 'medium', placement: { x: x * 4, y: 0 },
		link: { url: 'https://anchor.example.lan/', openMode: 'newtab', statusCheck: false, ...link }, ...item
	});
	const d = await seedDashboard(page, context, `CSP ${p}`, `/${p}`, [{ id: id('tab'), name: 'Main', stopsStatusChecks: false, items: [
		tile('Framed', 0, {}, { url: FRAME_URL, openMode: 'iframe' }),
		// A built-in icon not in the page's own bundle: HOPS sends it (Task 171).
		tile('Sent', 1, { icon: 'mdi:test-tube' })
	] }]);
	made = d.id;
	return { path: d.path, id };
}

test.afterEach(async ({ page, context }) => {
	if (!made) return;
	const id = made;
	made = '';
	const cfg = await (await page.request.get('/api/config')).json();
	const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
	const r = await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) }
	});
	expect(r.ok(), await r.text()).toBe(true);
});

test('the app, editor, iframe tile, a built-in icon HOPS sends and Settings run with no CSP violations', async ({ page, context }) => {
	const violations = await watchCSP(page);

	// A built-in icon not in the page: asked of HOPS's own icon address, allowed by connect-src 'self'.
	const sent: string[] = [];
	await page.route('**/api/icons/iconify/**', (route) => {
		sent.push(route.request().url());
		return route.continue();
	});
	// The iframe tile's target: any http(s) host must be frameable.
	await page.route(FRAME_URL, (route) => route.fulfill({ status: 200, contentType: 'text/html', body: '<!doctype html><title>t</title><p id="framed">framed ok</p>' }));

	const { path, id } = await seed(page, context);

	// The document is served under the app CSP, its boot script allowed by hash only.
	const resp = await page.goto(path);
	const csp = resp?.headers()['content-security-policy'] ?? '';
	expect(csp).toMatch(/script-src 'self' 'sha256-[A-Za-z0-9+/=]+'/);
	expect(csp).not.toContain('unsafe-eval');
	expect(csp).not.toMatch(/script-src[^;]*unsafe-inline/);
	expect(resp?.headers()['referrer-policy']).toBe('same-origin');
	await expect(page.locator(`[data-node-id="${id('Framed')}"]`)).toBeVisible();

	// The built-in icon was sent by HOPS and drawn; connect-src names nothing outside HOPS (Task 171).
	await expect.poll(() => sent.length, { message: "HOPS's own icon address was asked" }).toBeGreaterThan(0);
	await expect(page.locator(`[data-node-id="${id('Sent')}"] svg`).first()).toBeVisible();
	expect(csp).toMatch(/connect-src 'self';/);

	// Iframe tile opens and the framed page loads.
	await page.locator(`[data-node-id="${id('Framed')}"]`).click();
	const frame = page.frameLocator('iframe');
	await expect(frame.locator('#framed')).toHaveText('framed ok');
	await page.keyboard.press('Escape');

	// Editor, and the icon picker inside it.
	await page.locator('[aria-label="Enter edit mode"]').click();
	await expect(page.getByRole('toolbar', { name: 'Editing' })).toBeVisible();
	await page.locator(`[data-node-id="${id('Sent')}"]`).dblclick();
	const dlg = page.getByRole('dialog', { name: 'Edit tile' });
	await expect(dlg).toBeVisible();
	await dlg.getByRole('button', { name: 'Edit icon' }).click();
	const field = page.getByRole('combobox', { name: /Iconify icon name/ });
	await expect(field).toBeVisible();
	await field.fill('mdi:test-tu');
	await page.waitForTimeout(500);
	await page.keyboard.press('Escape');

	// Settings sections.
	for (const s of ['/settings/dashboards', '/settings/global', '/settings/icons', '/settings/backups', '/settings/logs', '/settings/discovery']) {
		await page.goto(s);
		await expect(page.getByRole('navigation', { name: 'Settings sections' })).toBeVisible();
	}

	expect(violations(), 'CSP violations').toEqual([]);
});

test('an injected inline script is blocked and reported (the watcher above can see violations)', async ({ page }) => {
	const violations = await watchCSP(page);
	await page.goto('/');
	const ran = await page.evaluate(() => {
		const w = window as unknown as { __injected?: boolean };
		const s = document.createElement('script');
		s.textContent = 'window.__injected = true';
		document.body.appendChild(s);
		return w.__injected === true;
	});
	expect(ran, 'inline script must not run').toBe(false);
	await expect.poll(() => violations().some((v) => /script-src/.test(v))).toBe(true);
});
