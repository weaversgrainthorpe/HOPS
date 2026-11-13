import { test, expect, type Page } from '@playwright/test';
import { closeContext } from '../helpers';
import { createHash } from 'node:crypto';

// Settings › HOPS helpers › Add a computer, in a REAL browser and server: the line for this
// browser's system comes first, and what it fetches is real: the install script HOPS serves for
// that code, holding this HOPS's address and the code, and the helper download that script names,
// whose bytes match the checksum in the script. The dev test server serves a small FAKE bundle of
// synthetic bytes (start-test-server.sh --helper-bundle). Nothing is ever run: the script is only
// read.

const side = (page: Page) => page.getByRole('navigation', { name: 'Settings sections' });

// The value of a sh assignment `name='…'` (with '\'' for a quote) in the served script.
function shValue(script: string, name: string, after = 0): string {
	const re = new RegExp(`${name}=((?:'[^']*'|\\\\')+)`, 'g');
	re.lastIndex = after;
	const m = re.exec(script);
	expect(m, `${name}= in the script`).not.toBeNull();
	return [...m![1].matchAll(/'([^']*)'|\\(')/g)].map((p) => p[1] ?? p[2]).join('');
}

test.describe('Settings › HOPS helpers', () => {
	test('the sidebar opens it; Add a computer gives a line whose script and download HOPS really serves', async ({ page, browser }) => {
		await page.goto('/settings/dashboards');
		await side(page).getByRole('link', { name: 'HOPS helpers', exact: true }).click();
		await expect(page).toHaveURL(/\/settings\/helpers$/);
		await expect(page.getByRole('heading', { name: 'HOPS helpers', level: 2, exact: true })).toBeVisible();

		const origin = new URL(page.url()).origin;

		// Add a computer saves the address first (the served script is made with HOPS's saved one):
		// the address shown is this HOPS's own until one is saved.
		await page.getByRole('button', { name: 'Add a computer' }).click();
		await expect(page.getByText(/Works once, for 1 hour/)).toBeVisible();
		await page.getByText(/^Options: a different scripts folder/).click();
		await expect(page.getByText('Computers reach HOPS at')).toContainText(`Computers reach HOPS at ${origin}.`);
		// Plain http: the page says what that risks.
		await expect(page.getByRole('note').filter({ hasText: 'This address uses plain http.' }).first()).toBeVisible();
		// This browser's system first (Playwright's Desktop Chrome says Windows); the others one click away.
		const ua = await page.evaluate(() => navigator.userAgent);
		const [first, other] = /Windows/.test(ua) ? ['windows', 'linux'] : ['linux', 'windows'];
		await expect(page.locator(`code[data-platform="${first}"]`)).toBeVisible();
		await expect(page.locator(`code[data-platform="${other}"]`)).toHaveCount(0);
		await page.getByRole('button', { name: 'Windows', exact: true }).click();
		await expect(page.locator('code[data-platform="windows"]')).toContainText('install.ps1?code=');
		await page.getByRole('button', { name: 'Linux', exact: true }).click();
		const linux = page.locator('code[data-platform="linux"]');
		await expect(linux).toBeVisible();

		const line = (await linux.textContent())!.trim();
		// curl where it is, else wget; both fetch the same script URL.
		const m = /^if command -v curl >\/dev\/null; then curl -gsSL '([^']+)'; else wget -nv --content-on-error -O- '\1'; fi \| sh$/.exec(line);
		expect(m, line).not.toBeNull();
		const scriptURL = m![1];
		expect(scriptURL.startsWith(`${origin}/api/helpers/install.sh?code=`)).toBe(true);
		const code = new URL(scriptURL).searchParams.get('code')!;

		// Fetched as the target would: no session.
		const anon = await browser.newContext({ storageState: { cookies: [], origins: [] } });
		try {
			const res = await anon.request.get(scriptURL);
			expect(res.status()).toBe(200);
			const script = await res.text();
			expect(script.startsWith('#!/bin/sh\n')).toBe(true);
			expect(shValue(script, 'hops')).toBe(origin);
			expect(script).toContain(`--code '${code}' "$@"`);

			const at = script.indexOf('\tlinux-amd64)');
			expect(at).toBeGreaterThan(0);
			const url = shValue(script, 'url', at);
			const sum = shValue(script, 'sum', at);
			expect(url).toMatch(new RegExp(`^${origin.replace(/[.:/]/g, '\\$&')}/api/helpers/download/hops-helper-.+-linux-amd64\\?code=`));
			const dl = await anon.request.get(url);
			expect(dl.status()).toBe(200);
			const bytes = await dl.body();
			expect(createHash('sha256').update(bytes).digest('hex')).toBe(sum);

			// Without the code, the download is refused, in words (403, not 401: wget drops a 401's words).
			const bare = await anon.request.get(url.slice(0, url.indexOf('?')));
			expect(bare.status()).toBe(403);
			expect(await bare.text()).toContain('Settings › HOPS helpers › Add a computer');
		} finally {
			await closeContext(anon);
		}

		// Cancel and Add a computer again: a new code.
		await page.getByRole('button', { name: 'Cancel' }).click();
		await expect(linux).toHaveCount(0);
		await page.getByRole('button', { name: 'Add a computer' }).click();
		await page.getByRole('button', { name: 'Linux', exact: true }).click();
		await expect(linux).toBeVisible();
		await expect(linux).not.toHaveText(line);
	});
});
