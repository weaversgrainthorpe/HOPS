import { test, expect, type Page, type Locator } from './fixtures';
import * as net from 'node:net';
import { setSetting } from '../helpers';

// Task 128, in a REAL browser and server: turn on Send logs to a syslog server (by saving its server), pointed at a TCP
// listener this test starts on this computer (127.0.0.1 only, never the LAN); Send a test line and see it
// arrive (RFC 5424, octet-counted); then see Settings › Logs say where lines are going.

/** A local syslog-over-TCP listener collecting RFC 6587 octet-counted frames. */
function startListener(): Promise<{ port: number; lines: string[]; close: () => Promise<void> }> {
	const lines: string[] = [];
	const sockets = new Set<net.Socket>();
	const server = net.createServer((sock) => {
		sockets.add(sock);
		let buf = Buffer.alloc(0);
		sock.on('data', (d) => {
			buf = Buffer.concat([buf, d]);
			for (;;) {
				const sp = buf.indexOf(0x20);
				if (sp < 0) return;
				const len = Number(buf.subarray(0, sp).toString());
				if (!Number.isInteger(len) || buf.length < sp + 1 + len) return;
				lines.push(buf.subarray(sp + 1, sp + 1 + len).toString('utf8'));
				buf = buf.subarray(sp + 1 + len);
			}
		});
		sock.on('close', () => sockets.delete(sock));
	});
	return new Promise((resolve) => {
		server.listen(0, '127.0.0.1', () => {
			const port = (server.address() as net.AddressInfo).port;
			resolve({
				port,
				lines,
				close: () =>
					new Promise<void>((done) => {
						for (const s of sockets) s.destroy();
						server.close(() => done());
					})
			});
		});
	});
}

/** Types a value into a Global settings row and presses its Save. */
async function saveRow(page: Page, key: string, fill: (row: ReturnType<Page['locator']>) => Promise<void>) {
	const row = page.locator(`[data-setting="${key}"]`);
	await fill(row);
	await row.getByRole('button', { name: 'Save', exact: true }).click();
	await expect(row.getByRole('button', { name: 'Save', exact: true })).toBeDisabled();
}

test.describe('Send logs to a syslog server', () => {
	test.afterEach(async ({ page }) => {
		// Back to Off, whatever happened: clearing the server turns syslog off and clears its other settings.
		await setSetting(page, 'syslog.server', '');
	});

	test('turn it on to a local TCP listener, send a test line, and see the state on Settings › Logs', async ({ page }) => {
		const listener = await startListener();
		try {
			await page.goto('/settings/global#syslog');
			const group = page.locator('section#syslog');
			await expect(group.getByRole('heading', { name: 'Send logs to a syslog server', level: 3 })).toBeVisible();

			// No switch of its own: Off until a server is saved, and the other rows wait for one.
			await expect(page.getByTestId('syslog-state')).toHaveText('Sending: Off');
			await expect(page.locator('[data-setting="syslog.port"]')).toContainText('Sending is Off.');
			// What saving a server and clearing it do is said in the group, before any Save.
			await expect(page.getByTestId('syslog-about')).toContainText('When you save a server, HOPS starts sending at once, to port 514 over UDP until you change them.');
			await saveRow(page, 'syslog.server', (row) => row.getByLabel('Server', { exact: true }).fill('127.0.0.1'));
			await expect(page.getByTestId('syslog-state')).toHaveText('Sending: On');
			// "On" isn't "lines arrive": the row says how to check.
			await expect(page.getByTestId('saved-note-syslog.server')).toContainText('To check that lines arrive, click Send a test line below');
			await saveRow(page, 'syslog.port', (row) => row.getByLabel('Port', { exact: true }).fill(String(listener.port)));
			await saveRow(page, 'syslog.protocol', (row) => row.getByLabel('Protocol', { exact: true }).selectOption('tcp'));

			// Send a test line: said in words, and it arrives as RFC 5424 from "hops".
			await group.getByRole('button', { name: 'Send a test line' }).click();
			await expect(page.getByTestId('syslog-test-result')).toHaveText(
				`Sent a test line to 127.0.0.1:${listener.port} (TCP). Look for "HOPS test line" on your syslog server.`
			);
			await expect.poll(() => listener.lines.find((l) => l.includes('HOPS test line')) ?? '').toMatch(
				/^<30>1 \d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z \S+ hops \d+ - - HOPS test line: /
			);
			// Ordinary log lines go there too (saving a setting logs "setting updated").
			await expect.poll(() => listener.lines.some((l) => / hops \d+ - - setting saved .*key=syslog\.protocol/.test(l))).toBe(true);

			// Settings › Logs says where the lines are going.
			await page.goto('/settings/logs');
			await expect(page.getByTestId('syslog-status')).toContainText(
				new RegExp(`^Sending to 127\\.0\\.0\\.1:${listener.port} \\(TCP\\)\\. Last sent (\\d{1,2} [A-Z][a-z]{2} \\d{4}, )?\\d{2}:\\d{2}:\\d{2}\\.`)
			);
			await expect(page.getByTestId('syslog-status').getByRole('link', { name: 'Settings › Global settings › Send logs to a syslog server' })).toHaveAttribute(
				'href',
				'/settings/global#syslog'
			);
		} finally {
			await listener.close();
		}
	});
	// While sending is Off, Port, Protocol, Lowest level and Server certificate can't be changed, and they look it
	// (owner, 2026-12-12, option a): only the control is disabled, dimmed as every disabled control in HOPS is; the
	// name, the reason said after it, the tags, the note and the explanation are at full strength and easy to read.
	// So does the Send a test line row, straight under Server. Looked at on the dark and the light theme.
	for (const theme of ['dark', 'light'] as const) {
		test(`${theme}: while sending is Off, the rows that can't be changed look unavailable, and the reason stays easy to read`, async ({ page }, testInfo) => {
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.setViewportSize({ width: 1280, height: 1100 });
			await page.goto('/settings/global#syslog');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const group = page.locator('section#syslog');
			await expect(page.getByTestId('syslog-state')).toHaveText('Sending: Off');

			/** How strongly an element is drawn: its own opacity times every ancestor's. */
			const strength = (l: Locator) =>
				l.evaluate((el) => {
					let o = 1;
					for (let e: Element | null = el; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity);
					return o;
				});
			/** The contrast of an element's text against what is behind it, as drawn (its strength included). */
			const contrast = (l: Locator) =>
				l.evaluate((el) => {
					const c = document.createElement('canvas');
					c.width = c.height = 1;
					const g = c.getContext('2d', { willReadFrequently: true })!;
					const rgba = (colour: string) => {
						g.clearRect(0, 0, 1, 1);
						g.fillStyle = colour;
						g.fillRect(0, 0, 1, 1);
						const d = g.getImageData(0, 0, 1, 1).data;
						return [d[0], d[1], d[2], d[3] / 255];
					};
					// What is behind: every ancestor's fill, from the page up, laid over one another.
					const chain: Element[] = [];
					for (let e: Element | null = el; e; e = e.parentElement) chain.unshift(e);
					let back = [255, 255, 255];
					let o = 1;
					for (const e of chain) {
						const cs = getComputedStyle(e);
						o *= Number(cs.opacity);
						const [r, gg, b, a] = rgba(cs.backgroundColor);
						const k = a * o;
						back = [back[0] * (1 - k) + r * k, back[1] * (1 - k) + gg * k, back[2] * (1 - k) + b * k];
					}
					const [r, gg, b, a] = rgba(getComputedStyle(el).color);
					const k = a * o;
					const fore = [back[0] * (1 - k) + r * k, back[1] * (1 - k) + gg * k, back[2] * (1 - k) + b * k];
					const lum = (v: number[]) => {
						const f = (x: number) => ((x /= 255) <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4);
						return 0.2126 * f(v[0]) + 0.7152 * f(v[1]) + 0.0722 * f(v[2]);
					};
					const [hi, lo] = [lum(fore), lum(back)].sort((x, y) => y - x);
					return (hi + 0.05) / (lo + 0.05);
				});
			const dim = Number(await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--disabled-opacity')));
			expect(dim, 'the theme says how much a disabled control is dimmed').toBeGreaterThan(0.3);
			expect(dim).toBeLessThan(0.7);

			const said: string[] = [];
			for (const key of ['syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate']) {
				const row = page.locator(`[data-setting="${key}"]`);
				const name = row.locator('.label-text label');
				const control = row.locator(`[id="setting-${key}"]`);
				// Only the control is dimmed, by the one amount; it is disabled (never only read-only) and refuses the
				// pointer. Dimmed, and still readable (a disabled thing keeps 3:1).
				expect(await strength(control), `${key}: the control is dimmed`).toBeCloseTo(dim, 2);
				expect(await control.evaluate((el) => getComputedStyle(el).cursor), `${key}: the pointer says no`).toBe('not-allowed');
				expect(await control.evaluate((el) => (el as HTMLInputElement).disabled)).toBe(true);
				expect(await contrast(control), `${key}: the dimmed control can still be read`).toBeGreaterThanOrEqual(3);
				// The name is at full strength and easy to read (4.5:1), and says why straight after it.
				expect(await strength(name), `${key}: the name is at full strength`).toBe(1);
				const nameContrast = await contrast(name);
				expect(nameContrast, `${key}: the name is easy to read`).toBeGreaterThanOrEqual(4.5);
				const because = row.locator('.label-text .unavailable-why');
				await expect(because).toHaveText('— only used while sending is On');
				expect(await strength(because), `${key}: why, beside the name, is at full strength`).toBe(1);
				expect(await contrast(because), `${key}: why, beside the name, is easy to read`).toBeGreaterThanOrEqual(4.5);
				// Its tags too ("Default (…)", "Changed (default …)").
				const tags = row.locator('.label-text .badge');
				expect(await tags.count(), `${key}: has its tag`).toBeGreaterThan(0);
				for (const tag of await tags.all()) {
					expect(await strength(tag), `${key}: a tag is at full strength`).toBe(1);
					expect(await contrast(tag), `${key}: a tag is easy to read`).toBeGreaterThanOrEqual(4.5);
				}
				// The reason is not dimmed, and is easy to read (4.5:1); so is the explanation.
				const why = page.getByTestId(`read-only-${key}`);
				await expect(why).toHaveText("Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can change this.");
				expect(await strength(why), `${key}: the reason is at full strength`).toBe(1);
				const whyContrast = await contrast(why);
				expect(whyContrast, `${key}: the reason is easy to read`).toBeGreaterThanOrEqual(4.5);
				expect(await strength(row.locator('.desc')), `${key}: the explanation is at full strength`).toBe(1);
				expect(await control.getAttribute('aria-describedby')).toContain(`setting-${key}-why`);
				await expect(row.getByRole('button', { name: 'Save', exact: true })).toHaveCount(0);
				said.push(`${key}: name ${nameContrast.toFixed(2)}:1, reason ${whyContrast.toFixed(2)}:1`);
			}
			// The Server row is how to turn sending on: at full strength.
			const server = page.locator('[data-setting="syslog.server"]');
			expect(await strength(server.locator('.label-text label'))).toBe(1);
			expect(await strength(server.getByLabel('Server', { exact: true }))).toBe(1);
			// Send a test line is a row of the group, straight under Server and above Port, drawn as they are: its
			// name where theirs is, its button where their controls are. No tag and no buttons of a setting.
			const test = page.getByTestId('syslog-test');
			const testName = test.locator('.label-text');
			await expect(testName.locator('#syslog-test-name')).toHaveText('Send a test line');
			await expect(test.locator('.desc')).toHaveText(
				'Sends one line to the saved server now. With UDP, HOPS can\'t tell whether it arrived: look for "HOPS test line" on your syslog server. Settings › Logs shows how sending is going.'
			);
			const send = test.locator('.row-control').getByRole('button', { name: 'Send a test line' });
			const box = async (l: Locator) => (await l.boundingBox())!;
			const [serverRow, testRow, portRow] = [await box(server), await box(test), await box(page.locator('[data-setting="syslog.port"]'))];
			expect(testRow.y, 'under Server').toBeGreaterThanOrEqual(serverRow.y + serverRow.height - 1);
			expect(testRow.y - (serverRow.y + serverRow.height), 'straight under Server').toBeLessThan(4);
			expect(portRow.y, 'above Port').toBeGreaterThanOrEqual(testRow.y + testRow.height - 1);
			expect(Math.abs(testRow.x - serverRow.x), 'in the same panel as the rows').toBeLessThan(1);
			expect(Math.abs(testRow.width - serverRow.width)).toBeLessThan(1);
			expect(Math.abs((await box(testName)).x - (await box(server.locator('.label-text'))).x), 'its name lines up with the names').toBeLessThan(1);
			expect(Math.abs((await box(send)).x - (await box(server.getByLabel('Server', { exact: true }))).x), 'its button lines up with the controls').toBeLessThan(1);
			await expect(test.locator('.badge')).toHaveCount(0);
			await expect(test.getByRole('button')).toHaveCount(1);
			await expect(group.locator('.setting-rows ~ *')).toHaveCount(0);
			// Unavailable in the same look: the button dimmed by the one amount (once, not twice); its name, why beside
			// it, the note and the explanation at full strength.
			await expect(send).toBeDisabled();
			expect(await strength(send), 'the button is dimmed once').toBeCloseTo(dim, 2);
			expect(await strength(testName.locator('#syslog-test-name')), 'the test row\'s name is at full strength').toBe(1);
			expect(await contrast(testName.locator('#syslog-test-name')), 'the test row\'s name is easy to read').toBeGreaterThanOrEqual(4.5);
			await expect(testName.locator('.unavailable-why')).toHaveText('— only while sending is On');
			expect(await contrast(testName.locator('.unavailable-why')), 'why, beside the name, is easy to read').toBeGreaterThanOrEqual(4.5);
			const hint = page.getByTestId('syslog-test-why');
			await expect(hint).toHaveText("Sending is Off. To turn it on, type your syslog server's name or address in Server above and click Save. Then you can send a test line.");
			expect(await strength(hint)).toBe(1);
			expect(await contrast(hint), 'the test line\'s reason is easy to read').toBeGreaterThanOrEqual(4.5);
			expect(await strength(test.locator('.desc'))).toBe(1);
			expect(await send.getAttribute('aria-describedby')).toContain('syslog-test-why');
			testInfo.annotations.push({ type: 'contrast', description: `${theme}, dimmed by ${dim}: ${said.join('; ')}` });
			console.log(`[syslog look] ${theme}, dimmed by ${dim}: ${said.join('; ')}; test line reason ${(await contrast(hint)).toFixed(2)}:1`);
			await group.scrollIntoViewIfNeeded();
			await group.screenshot({ path: testInfo.outputPath(`syslog-off-${theme}.png`) });

			// A server saved: sending is On, and nothing in the group is dimmed any more.
			await setSetting(page, 'syslog.server', '127.0.0.1');
			await page.reload();
			await expect(page.getByTestId('syslog-state')).toHaveText('Sending: On');
			for (const key of ['syslog.port', 'syslog.protocol', 'syslog.min_level', 'syslog.tls_certificate']) {
				const row = page.locator(`[data-setting="${key}"]`);
				expect(await strength(row.locator('.label-text label')), `${key}: On, the name is at full strength`).toBe(1);
				expect(await strength(row.locator(`[id="setting-${key}"]`)), `${key}: On, the control is at full strength`).toBe(1);
				await expect(page.getByTestId(`read-only-${key}`)).toHaveCount(0);
				await expect(row.locator('.unavailable-why')).toHaveCount(0);
			}
			await expect(send).toBeEnabled();
			expect(await strength(send), 'On: the button is at full strength').toBe(1);
			expect(await strength(testName.locator('#syslog-test-name')), 'On: the test row\'s name is at full strength').toBe(1);
			await expect(testName.locator('.unavailable-why')).toHaveCount(0);
			await expect(page.getByTestId('syslog-test-why')).toHaveCount(0);
			await group.screenshot({ path: testInfo.outputPath(`syslog-on-${theme}.png`) });
		});
	}
});
