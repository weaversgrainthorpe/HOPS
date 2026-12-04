import { test, expect, type Page } from './fixtures';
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
});
