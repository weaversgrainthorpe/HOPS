import { test, expect, type Page, type BrowserContext, type Request } from './fixtures';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { getCsrfToken, closeContext, readDashboard, saveDashboard, seedDashboard, pairComputer, removeComputer } from '../helpers';
import type { Dashboard as WireDashboard, Item as WireItem, Script } from '../../../frontend/src/lib/generated/wire';

// Remote script tiles against the REAL dev HOPS helper, paired with the test HOPS by start-test-server.sh
// (run --test-hops/--test-code/--test-folder --test-time-scale 60: a 1-minute limit lasts 1 s). The
// browser only ever talks to HOPS; HOPS asks the helper. Synthetic scripts only, written here into the
// helper's temporary actions folder. Covers: the editor's Computer and Script lists, its In short line and
// a new tile starting on Only people signed in to HOPS; Run and
// Confirm-then-run; the pop-up (where it runs, lines, red errors, timer, Stop, each end in its status bar, Run again); toasts with the output
// off; one run per tile; a reload reattaching; a second browser seeing the same run;
// a signed-out viewer (an open tile runs, a signed-in-only one shows nothing); 5 MiB of output; the
// tiles' computer dots (green; red for a second computer, paired through HOPS's routes, that never connects; none
// signed out); and the helper gone (dots red, "isn't connected").

const PORT = process.env.HOPS_TEST_PORT || '18080';
const INFO_FILE = path.join(process.env.TMPDIR || os.tmpdir(), `hops-prerelease-helper-${PORT}.json`);
const COMPUTER = 'e2e-box.example.lan';
// Paired through POST /api/helpers/codes + /api/helpers/pair (no helper runs for it): it never connects.
const AWAY = 'e2e-off.example.lan';

const SCRIPTS: Record<string, string> = {
	'say-hello.sh': '#!/bin/sh\necho one\necho two\necho three\n',
	'fail.sh': '#!/bin/sh\necho "about to fail" >&2\nexit 3\n',
	'slow.sh': '#!/bin/sh\necho started\nsleep 30\necho done\n',
	'wait.sh': '#!/bin/sh\necho waiting\nsleep 8\necho done\n',
	// More lines than the window shows at any size.
	'long.sh': '#!/bin/sh\ni=1\nwhile [ $i -le 200 ]; do echo "line $i"; i=$((i+1)); done\n',
	// 5 MiB with no newline at all (the helper splits it into 64 KiB pieces), over about 4 s.
	'blob.sh': "#!/bin/sh\ni=0\nwhile [ $i -lt 80 ]; do head -c 65536 /dev/zero | tr '\\000' 'x'; sleep 0.05; i=$((i+1)); done\necho\necho blob done\n",
};

type Tile = WireItem;
// The wire form (data rework §4.1), seeded through seedDashboard: a remote script tile's settings are its `script`
// part, every yes/no and its When clicked stated (a save refuses one left out). Open to all (signedInOnly false) unless
// `script` says otherwise.
function scriptTile(id: string, name: string, computer: string, action: string, x: number, script: Partial<Script> = {}): Tile {
	return {
		id, kind: 'script', name, icon: 'mdi:script-text-play-outline', size: 'medium',
		placement: { x: (x % 12) * 4, y: Math.floor(x / 12) * 4 },
		script: { computer, action, showOutput: true, whenClicked: 'run', signedInOnly: false, ...script },
	};
}

async function importDash(page: Page, context: BrowserContext, children: Tile[]) {
	const p = `script${Date.now().toString(36)}`;
	const d = await seedDashboard(page, context, `Scripts ${p}`, `/${p}`, [{ stopsStatusChecks: false, id: `${p}-tab`, name: 'Main', items: children }]);
	return { id: d.id, path: d.path };
}

async function deleteDash(page: Page, context: BrowserContext, id: string) {
	const cfg = await (await page.request.get('/api/config')).json();
	const rev = cfg.dashboards.find((d: { id: string }) => d.id === id)?.revision;
	if (rev === undefined) return;
	await page.request.delete(`/api/dashboards/${encodeURIComponent(id)}?revision=${rev}`, {
		headers: { 'X-CSRF-Token': await getCsrfToken(context) },
	});
}

const tileButton = (page: Page, id: string) => page.locator(`[data-node-id="${id}"] button.entry`);
const marker = (page: Page, id: string) => page.locator(`[data-node-id="${id}"] [data-testid="script-running"]`);
const ring = (page: Page, id: string) => page.locator(`[data-node-id="${id}"] [data-testid="script-ring"]`);
const dot = (page: Page, id: string) => page.locator(`[data-node-id="${id}"] [data-testid="script-dot"]`);
const isDotsAsk = (r: Request) => r.method() === 'GET' && new URL(r.url()).pathname === '/api/runs/computers';
const popup = (page: Page, name: string) => page.getByRole('dialog', { name });
const toastWith = (page: Page, text: string) => page.locator('.toast', { hasText: text });
const closePopup = (page: Page, name: string) => popup(page, name).getByRole('button', { name: 'Close' }).last().click();
const isStart = (r: Request) => r.method() === 'POST' && new URL(r.url()).pathname === '/api/runs';
const isStream = (r: Request) => r.method() === 'GET' && /^\/api\/runs\/[0-9a-f]+\/events$/.test(new URL(r.url()).pathname);

test.describe.serial('Remote script tiles run on their computer through HOPS', () => {
	let info: { pid?: number; folder?: string; log?: string; skipped?: string };
	let ctx: BrowserContext;
	let page: Page;
	let dash: { id: string; path: string };
	let computerId = '';
	let awayId = '';

	test.beforeAll(async ({ browser }) => {
		info = JSON.parse(fs.readFileSync(INFO_FILE, 'utf8'));
		if (info.skipped) return;
		for (const [name, content] of Object.entries(SCRIPTS)) {
			const p = path.join(info.folder!, name);
			fs.writeFileSync(p, content);
			fs.chmodSync(p, 0o755);
		}
		ctx = await browser.newContext({ storageState: 'auth.json', viewport: { width: 1280, height: 800 } });
		page = await ctx.newPage();
		// The helper start-test-server.sh paired: online, then given a synthetic name.
		await expect
			.poll(async () => {
				const list = (await (await page.request.get('/api/helpers')).json()) as { id: string; online: boolean }[];
				computerId = list.find((c) => c.online)?.id ?? '';
				return computerId;
			}, { timeout: 20_000, message: `the dev HOPS helper never linked; its log: ${info.log}` })
			.not.toBe('');
		const renamed = await page.request.patch(`/api/helpers/${computerId}`, {
			headers: { 'X-CSRF-Token': await getCsrfToken(ctx), 'Content-Type': 'application/json' },
			data: { name: COMPUTER },
		});
		expect(renamed.status(), await renamed.text()).toBe(200);
		awayId = await pairComputer(page, ctx, AWAY);
		dash = await importDash(page, ctx, [
			scriptTile('t-fail', 'Fail', computerId, 'fail', 0),
			scriptTile('t-slow', 'Slow', computerId, 'slow', 1),
			scriptTile('t-limit', 'Limited', computerId, 'slow', 2, { stopAfterMinutes: 1 }),
			scriptTile('t-confirm', 'Careful', computerId, 'say-hello', 3, { whenClicked: 'confirm' }),
			scriptTile('t-quiet', 'Quiet', computerId, 'say-hello', 4, { showOutput: false }),
			scriptTile('t-wait', 'Waiter', computerId, 'wait', 5),
			scriptTile('t-missing', 'Missing', computerId, 'no-such-script', 6),
			scriptTile('t-blob', 'Blob', computerId, 'blob', 7),
			scriptTile('t-open', 'Open', computerId, 'say-hello', 8),
			scriptTile('t-private', 'Private', computerId, 'wait', 9, { signedInOnly: true }),
			scriptTile('t-ghost', 'Ghost', awayId, 'say-hello', 10),
			scriptTile('t-long', 'Long', computerId, 'long', 11),
		]);
	});

	test.beforeEach(() => {
		test.skip(!!info?.skipped, info?.skipped);
	});

	test.afterAll(async () => {
		if (dash) await deleteDash(page, ctx, dash.id).catch(() => {});
		if (awayId) await removeComputer(page, ctx, awayId); // a failed clean-up shows, never quietly leaves it paired
		await ctx?.close();
	});

	test('the editor lists the computers and that computer\'s scripts; Save; a click shows the output and "Finished"', async () => {
		await page.goto(dash.path);
		await page.locator('[aria-label="Enter edit mode"]').click();
		const toolbar = page.getByRole('toolbar', { name: 'Editing' });
		await toolbar.getByRole('button', { name: 'Add tile' }).click();
		const dlg = page.getByRole('dialog', { name: 'New tile' });
		await dlg.locator('#entry-type').selectOption('script');
		await expect(dlg.locator('input#url')).toHaveCount(0);
		const computer = dlg.getByRole('combobox', { name: 'Computer *' });
		await expect(computer.locator('option')).toHaveText(['Choose a computer…', COMPUTER, `${AWAY} (offline)`]);
		await computer.selectOption(computerId);
		const action = dlg.getByRole('combobox', { name: 'Script *' });
		await expect(action.locator('option')).toHaveText(['Choose a script…', 'blob', 'fail', 'long', 'say-hello', 'slow', 'wait']);
		await action.selectOption('say-hello');
		await expect(dlg.locator('input#name')).toHaveValue('say-hello');
		await expect(dlg.getByTestId('script-in-short')).toContainText(`In short: clicking this tile runs say-hello on ${COMPUTER}`);
		// Safe by default: a new remote script tile starts on Only people signed in to HOPS.
		await expect(dlg.getByRole('radio', { name: 'Only people signed in to HOPS' })).toBeChecked();
		await expect(dlg.getByRole('radio', { name: 'Anyone who can see this dashboard' })).not.toBeChecked();
		await expect(dlg.locator('#script-anyone-hint')).toHaveText('Anyone who can see this dashboard can run this script, without signing in.');
		await expect(dlg.getByTestId('script-in-short')).toContainText('Only people signed in to HOPS can run it.');
		await dlg.getByRole('button', { name: 'Create' }).click();
		const saved = page.waitForResponse((r) => r.request().method() === 'PUT' && /\/api\/dashboards\//.test(r.url()));
		await toolbar.getByRole('button', { name: /Save/ }).click();
		expect((await saved).status()).toBe(200);
		const made = (await readDashboard(page, dash.id)).tabs[0].items.find((c) => c.name === 'say-hello')!;
		expect(made).toMatchObject({ kind: 'script', script: { computer: computerId, action: 'say-hello', signedInOnly: true } });
		// A remote script tile has no link part: no address, open mode or status check.
		expect(made).not.toHaveProperty('link');
		await page.locator('[aria-label="Exit edit mode"]').click();
		await expect(page.locator('[aria-label="Enter edit mode"]')).toBeVisible();

		// Every element.animate() call from here on is recorded (the tile's end flourish, in a real browser).
		await page.evaluate(() => {
			const recs: { tag: string; duration: number }[] = [];
			(window as unknown as { __runAnims: unknown[] }).__runAnims = recs;
			const orig = Element.prototype.animate;
			Element.prototype.animate = function (this: Element, f: Keyframe[] | PropertyIndexedKeyframes | null, o?: number | KeyframeAnimationOptions) {
				const a = orig.call(this, f, o);
				if (this.closest('[data-testid="script-ring"]')) recs.push({ tag: this.tagName.toLowerCase(), duration: Number(a.effect!.getComputedTiming().duration) });
				return a;
			};
		});
		await page.getByRole('button', { name: 'Run say-hello' }).click();
		const run = popup(page, 'say-hello');
		// The editor told the page the computer's name: the window names it from the start.
		await expect(run.getByTestId('run-where')).toHaveText(`on ${COMPUTER}`, { timeout: 1000 });
		await expect(run.getByRole('log', { name: 'Output' })).toHaveText(/one\s*two\s*three/);
		await expect(run.getByTestId('run-state')).toHaveText(/^Finished in (\d+ seconds?|\d+ minutes?( \d+ seconds?)?|under a second)\. It worked\.$/);
		// The tile's own end: the ring over its icon closes and a tick shows, 1.5 s.
		await expect.poll(() => page.evaluate(() => (window as unknown as { __runAnims: { tag: string; duration: number }[] }).__runAnims)).toEqual(
			expect.arrayContaining([{ tag: 'circle', duration: 1500 }, { tag: 'span', duration: 1500 }])
		);
		await closePopup(page, 'say-hello');
		await expect(run).toHaveCount(0);
		// The tile itself says how its last run went (the end flourish has played and gone).
		await expect(page.getByRole('button', { name: 'Run say-hello. Last run finished' })).toBeVisible();
		await expect(page.locator('[data-testid="script-ring"]')).toHaveCount(0);
	});

	test('each tile shows whether its computer is connected before a click: green, red when it isn\'t connected; one ask for the dashboard; signed out, a signed-in-only tile shows no dot', async ({ browser }) => {
		let asks = 0;
		const count = (r: Request) => { if (isDotsAsk(r)) asks++; };
		page.on('request', count);
		try {
			await page.goto(dash.path);
			await expect(dot(page, 't-open')).toHaveAttribute('data-look', 'online');
			await expect(dot(page, 't-open').getByRole('img')).toHaveAttribute('title', `"${COMPUTER}" is connected.`);
			await expect(dot(page, 't-private')).toHaveAttribute('data-look', 'online');
			await expect(dot(page, 't-ghost')).toHaveAttribute('data-look', 'offline');
			await expect(dot(page, 't-ghost').getByRole('img')).toHaveAttribute('title', `"${AWAY}" is offline: this tile can't run until it connects.`);
			// Same place and look as a link tile's status dot.
			await expect(page.locator('[data-node-id="t-open"] .status-badge')).toHaveCount(1);
			// Asks for the whole dashboard, never one per tile (twelve remote script tiles here): at load, and again
			// once sign-in is known (the poll is 15 s away).
			expect(asks).toBeGreaterThan(0);
			expect(asks).toBeLessThanOrEqual(2);
		} finally {
			page.off('request', count);
		}

		const anon = await browser.newContext({ storageState: { cookies: [], origins: [] } });
		try {
			const p = await anon.newPage();
			const bodies: string[] = [];
			p.on('response', async (r) => { if (isDotsAsk(r.request())) bodies.push(await r.text()); });
			await p.goto(dash.path);
			await expect(dot(p, 't-open')).toHaveAttribute('data-look', 'online');
			await expect(dot(p, 't-private')).toHaveCount(0);
			await expect.poll(() => bodies.length).toBeGreaterThan(0);
			expect(bodies.join('')).not.toContain('t-private'); // HOPS doesn't tell a signed-out page about it either
		} finally {
			await closeContext(anon);
		}
	});

	test('a script that exits 3: "Failed with exit code 3", its error line marked red; Run again runs it again', async () => {
		await page.goto(dash.path);
		await tileButton(page, 't-fail').click();
		const dlg = popup(page, 'Fail');
		await expect(dlg.getByTestId('run-state')).toHaveText(/^Failed (after (\d+ seconds?|\d+ minutes?( \d+ seconds?)?)|within a second): the script ended with error code 3\. Its error messages are marked in red below\.$/);
		const err = dlg.locator('.line.err');
		await expect(err).toContainText('about to fail');
		// Marked in the theme's error-text colour (a light red on the dark theme, readable there), redder than
		// the normal output lines.
		const { got, want, plain } = await err.evaluate((el) => {
			const probe = document.createElement('span');
			probe.style.color = 'var(--color-error-text)';
			el.parentElement!.appendChild(probe);
			const want = getComputedStyle(probe).color;
			probe.remove();
			const plain = getComputedStyle(el.parentElement!.querySelector('.line:not(.err)') ?? el.parentElement!).color;
			return { got: getComputedStyle(el).color, want, plain };
		});
		expect(got).toBe(want);
		const [r, g, b] = got.match(/\d+/g)!.map(Number);
		expect(r).toBeGreaterThan(Math.max(g, b));
		expect(got).not.toBe(plain);
		// Run again: the same tile runs again from the window, as a click would.
		let starts = 0;
		const onReq = (r: Request) => {
			if (isStart(r)) starts++;
		};
		page.on('request', onReq);
		await dlg.getByRole('button', { name: 'Run again' }).click();
		await expect(popup(page, 'Fail').getByTestId('run-state')).toHaveText(/^Failed (after|within) .*: the script ended with error code 3\./);
		page.off('request', onReq);
		expect(starts).toBe(1);
		await closePopup(page, 'Fail');
		await expect(page.getByRole('button', { name: 'Run Fail. Last run failed' })).toBeVisible();
		await expect(ring(page, 't-fail')).toHaveCount(0);
	});

	test('Stop: "Stopped after …"; a 1-minute limit (time-scaled): "Stopped after its time limit (1 minute)."', async () => {
		await page.goto(dash.path);
		await tileButton(page, 't-slow').click();
		const dlg = popup(page, 'Slow');
		await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('started');
		await expect(dlg.getByTestId('run-timer')).toBeVisible();
		// While it runs, a spinning ring sits over the tile's icon, a little larger than it (the Animations
		// setting is On by default).
		await expect(ring(page, 't-slow')).toHaveAttribute('data-look', 'running');
		const rb = (await ring(page, 't-slow').boundingBox())!;
		const ib = (await page.locator('[data-node-id="t-slow"] .icon').boundingBox())!;
		expect(Math.abs(rb.x + rb.width / 2 - (ib.x + ib.width / 2))).toBeLessThan(2);
		expect(Math.abs(rb.y + rb.height / 2 - (ib.y + ib.height / 2))).toBeLessThan(2);
		expect(rb.width).toBeGreaterThan(ib.width);
		expect(rb.width).toBeGreaterThan(40);
		expect(await page.evaluate(() => document.getAnimations().some((a) => a.playState === 'running' &&
			((a.effect as KeyframeEffect | null)?.target as Element | null)?.closest?.('[data-node-id="t-slow"] [data-testid="script-ring"]')))).toBe(true);
		await dlg.getByRole('button', { name: 'Stop' }).click();
		await expect(dlg.getByTestId('run-state')).toHaveText(/^Stopped (after (\d+ seconds?|\d+ minutes?( \d+ seconds?)?)|within a second)\.$/, { timeout: 10_000 });
		// Stopped by you: the ring just goes, with no failure look.
		await expect(ring(page, 't-slow')).toHaveCount(0);
		await closePopup(page, 'Slow');
		await expect(page.getByRole('button', { name: 'Run Slow', exact: true })).toBeVisible();

		await tileButton(page, 't-limit').click();
		const lim = popup(page, 'Limited');
		await expect(lim.getByTestId('run-state')).toHaveText('Stopped after its time limit (1 minute).', { timeout: 15_000 });
		await closePopup(page, 'Limited');
	});

	test('output off: toasts only; a script the folder lacks says so; a computer that isn\'t connected says so', async () => {
		await page.goto(dash.path);
		await tileButton(page, 't-quiet').click();
		await expect(toastWith(page, '"Quiet" is running…')).toBeVisible();
		await expect(toastWith(page, '"Quiet" finished')).toBeVisible({ timeout: 10_000 });
		await expect(popup(page, 'Quiet')).toHaveCount(0);

		await tileButton(page, 't-missing').click();
		await expect(popup(page, 'Missing').getByTestId('run-state')).toHaveText(
			'Couldn\'t start. That computer\'s HOPS actions folder has no script called "no-such-script".',
		);
		await closePopup(page, 'Missing');

		await tileButton(page, 't-ghost').click();
		const ghost = popup(page, 'Ghost');
		await expect(ghost.getByTestId('run-state')).toHaveText(`Couldn't run. "${AWAY}" isn't connected to HOPS right now, so "Ghost" can't run. Check it is switched on and the HOPS helper is running.`);
		await closePopup(page, 'Ghost');
	});

	test('Confirm, then run: "Run \'Careful\' on <computer>?"; Cancel runs nothing; Run runs it', async () => {
		await page.goto(dash.path);
		let starts = 0;
		page.on('request', (r) => {
			if (isStart(r)) starts++;
		});
		await tileButton(page, 't-confirm').click();
		const confirm = page.getByRole('dialog').filter({ hasText: `Run "Careful" on ${COMPUTER}?` });
		await expect(confirm).toBeVisible();
		await confirm.getByRole('button', { name: 'Cancel' }).click();
		await expect(confirm).toHaveCount(0);
		await page.waitForTimeout(500);
		expect(starts).toBe(0);
		await expect(popup(page, 'Careful')).toHaveCount(0);

		await tileButton(page, 't-confirm').click();
		await page.getByRole('dialog').filter({ hasText: `Run "Careful" on ${COMPUTER}?` }).getByRole('button', { name: 'Run' }).click();
		await expect(popup(page, 'Careful').getByTestId('run-state')).toHaveText(/^Finished in /);
		// The window says where it ran.
		await expect(popup(page, 'Careful').getByTestId('run-where')).toHaveText(`on ${COMPUTER}`);
		expect(starts).toBe(1);
		await closePopup(page, 'Careful');
	});

	test('two clicks give one run; a reload reattaches, with no output stream while its window is closed; a second browser sees the same run; the end toast', async ({ browser }) => {
		await page.goto(dash.path);
		let starts = 0;
		page.on('request', (r) => {
			if (isStart(r)) starts++;
		});
		const tile = tileButton(page, 't-wait');
		await tile.evaluate((b: HTMLElement) => {
			b.click();
			b.click();
		});
		const dlg = popup(page, 'Waiter');
		await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('waiting');
		await closePopup(page, 'Waiter');
		await expect(marker(page, 't-wait')).toBeVisible();
		await tile.click(); // reopens, no second run
		await expect(popup(page, 'Waiter').getByRole('log', { name: 'Output' })).toContainText('waiting');
		expect(starts).toBe(1);
		await closePopup(page, 'Waiter');

		// Another browser (another device): the same run, its marker and its output.
		const other = await browser.newContext({ storageState: 'auth.json' });
		try {
			const p2 = await other.newPage();
			await p2.goto(dash.path);
			await expect(marker(p2, 't-wait')).toBeVisible({ timeout: 10_000 });
			await tileButton(p2, 't-wait').click();
			await expect(popup(p2, 'Waiter').getByRole('log', { name: 'Output' })).toContainText('waiting');
			await closePopup(p2, 'Waiter');

			// A reload here: the marker is back and the end comes as a toast, both from HOPS's list. No output stream is
			// held open for a window that isn't (a browser allows 6 connections to one HOPS on plain http).
			const streams: string[] = [];
			const count = (r: Request) => {
				if (isStream(r)) streams.push(r.url());
			};
			page.on('request', count);
			await page.reload();
			await expect(marker(page, 't-wait')).toBeVisible({ timeout: 10_000 });
			await expect(toastWith(page, '"Waiter" finished')).toBeVisible({ timeout: 15_000 });
			await expect(marker(page, 't-wait')).toHaveCount(0);
			await page.waitForTimeout(1000);
			page.off('request', count);
			expect(streams).toHaveLength(0);
			// The other browser shows the end too.
			await expect(toastWith(p2, '"Waiter" finished')).toBeVisible({ timeout: 10_000 });
			expect(starts).toBe(1);
		} finally {
			await closeContext(other);
		}
	});

	test('signed out: an open tile runs; a signed-in-only tile shows nothing of its run, and asks to sign in', async ({ browser }) => {
		await page.goto(dash.path);
		await tileButton(page, 't-private').click(); // the admin starts it (8 s)
		await expect(popup(page, 'Private').getByRole('log', { name: 'Output' })).toContainText('waiting');
		await closePopup(page, 'Private');

		const anon = await browser.newContext({ storageState: { cookies: [], origins: [] } });
		try {
			const p = await anon.newPage();
			await p.goto(dash.path);
			await tileButton(p, 't-open').click();
			await expect(popup(p, 'Open').getByTestId('run-state')).toHaveText(/^Finished in /, { timeout: 10_000 });
			await closePopup(p, 'Open');
			// Nothing of the signed-in-only run: no marker, no toast, even after a look or two.
			await p.waitForTimeout(6000);
			await expect(marker(p, 't-private')).toHaveCount(0);
			await tileButton(p, 't-private').click();
			await expect(popup(p, 'Private').getByTestId('run-state')).toHaveText(
				'Couldn\'t run. "Private" runs only for people signed in to HOPS. Sign in to run it.',
			);
			await expect(popup(p, 'Private').getByRole('log')).toHaveCount(0);
			await closePopup(p, 'Private');
			await expect(toastWith(page, '"Private" finished')).toBeVisible({ timeout: 15_000 });
			await p.waitForTimeout(1500);
			await expect(toastWith(p, '"Private"')).toHaveCount(0);
		} finally {
			await closeContext(anon);
		}
	});

	// Task 9.99: the window said "Lost contact." and that the run had ended or HOPS had restarted. Neither was so.
	const LATER: [string, string, (d: WireDashboard) => Partial<WireDashboard>][] = [
		['limits the tile', 'Limited later', (d) => ({ tabs: d.tabs.map((t) => ({ ...t, items: t.items.map((i) => ({ ...i, script: { ...i.script!, signedInOnly: true } })) })) })],
		['deletes the tile', 'Deleted later', (d) => ({ tabs: d.tabs.map((t) => ({ ...t, items: [] })) })],
		['makes the dashboard Admin only', 'Admin only later', () => ({ adminOnly: true })],
	];
	for (const [what, name, change] of LATER) {
		test(`signed out, with a run's window open, the admin ${what}: "Not shown any more."`, async ({ browser }) => {
			const own = await importDash(page, ctx, [scriptTile(`t-${name.split(' ')[0].toLowerCase()}`, name, computerId, 'wait', 0)]);
			const anon = await browser.newContext({ storageState: { cookies: [], origins: [] } });
			try {
				const p = await anon.newPage();
				await p.goto(own.path);
				await p.getByRole('button', { name: `Run ${name}` }).click();
				const dlg = popup(p, name);
				await expect(dlg.getByRole('log', { name: 'Output' })).toContainText('waiting');
				await saveDashboard(page, ctx, own.id, change(await readDashboard(page, own.id)), name);
				const bar = 'Not shown any more. The admin has changed what visitors can see here. The script may still be running.';
				await expect(dlg.getByTestId('run-state')).toHaveText(bar);
				// The page's next looks at what runs (every 5 s) say nothing else.
				for (let i = 0; i < 2; i++) await p.waitForResponse((r) => r.request().method() === 'GET' && new URL(r.url()).pathname === '/api/runs');
				await expect(dlg.getByTestId('run-state')).toHaveText(bar);
				await p.screenshot({ path: test.info().outputPath(`${name}.png`) });
			} finally {
				await closeContext(anon);
				await deleteDash(page, ctx, own.id);
			}
		});
	}

	// Batch 5 A8i (owner, 2026-12-23): the output box had one height at every window size, so in a short window the
	// script window scrolled as well as the output: two scrollbars, both in the browser's white on a dark theme.
	test('a short window: only the output scrolls, in the theme\'s colours, and the last line shows, in a tall window too', async () => {
		try {
			for (const height of [560, 720, 1000]) {
				await page.setViewportSize({ width: 1280, height });
				await page.goto(dash.path);
				await tileButton(page, 't-long').click();
				const dlg = popup(page, 'Long');
				await expect(dlg.getByTestId('run-state')).toHaveText(/^Finished in /);
				await expect(dlg.getByRole('button', { name: 'Run again' })).toBeInViewport({ ratio: 1 });
				await expect(dlg.getByText('line 200', { exact: true }), `the last line at ${height} px`).toBeInViewport({ ratio: 1 });
				const m = await dlg.getByRole('log', { name: 'Output' }).evaluate((log) => {
					const body = log.closest('.modal-body')!;
					const box = log.getBoundingClientRect();
					return {
						bodyExtra: body.scrollHeight - body.clientHeight,
						logExtra: log.scrollHeight - log.clientHeight,
						logHeight: box.height,
						pastBody: box.bottom - body.getBoundingClientRect().bottom,
						toEnd: log.scrollHeight - log.scrollTop - log.clientHeight,
						colours: [body, log].map((e) => getComputedStyle(e).scrollbarColor),
						auto: getComputedStyle(document.documentElement).getPropertyValue('--scrollbar-thumb').trim(),
					};
				});
				expect(m.bodyExtra, `the window itself doesn't scroll at ${height} px`).toBeLessThanOrEqual(0);
				expect(m.logExtra, 'the output does').toBeGreaterThan(100);
				expect(m.logHeight, 'with room to read it').toBeGreaterThanOrEqual(120);
				expect(m.pastBody, 'inside the window').toBeLessThanOrEqual(0);
				expect(m.toEnd, 'still at its newest line once Run again shows').toBeLessThanOrEqual(1);
				const rgb = [1, 3, 5].map((i) => parseInt(m.auto.slice(i, i + 2), 16)).join(', ');
				for (const c of m.colours) expect(c, 'the theme colour, on the surface it scrolls').toBe(`rgb(${rgb}) rgba(0, 0, 0, 0)`);
				await closePopup(page, 'Long');
			}
		} finally {
			await page.setViewportSize({ width: 1280, height: 800 });
		}
	});

	test('a script that never ends a line (5 MiB): the page stays responsive while it prints, and keeps about 1 MB', async () => {
		await page.goto(dash.path);
		await tileButton(page, 't-blob').click();
		const dlg = popup(page, 'Blob');
		const log = dlg.getByRole('log', { name: 'Output' });
		await expect(log).toContainText('xxxx', { timeout: 10_000 });
		let samples = 0;
		while ((await dlg.getByTestId('run-state').textContent()) === 'Running') {
			const t0 = Date.now();
			await page.evaluate(() => 1);
			expect(Date.now() - t0).toBeLessThan(750);
			samples++;
			await page.waitForTimeout(200);
		}
		expect(samples).toBeGreaterThan(3);
		await expect(dlg.getByTestId('run-state')).toHaveText(/^Finished in /);
		await expect(log).toContainText('blob done');
		const kept = await log.evaluate((el) => (el.textContent ?? '').length);
		expect(kept).toBeLessThan(1.2 * 1024 * 1024);
		await expect(dlg.getByTestId('run-window-trimmed')).toContainText('… earlier output trimmed here');
		await closePopup(page, 'Blob');
	});

	test('the helper gone (killed): the dots turn red without a reload; a click says the computer isn\'t connected', async () => {
		await page.goto(dash.path);
		await expect(dot(page, 't-fail')).toHaveAttribute('data-look', 'online');
		process.kill(info.pid!, 'SIGKILL');
		// Within ~30 s of the computer going (the page asks every 15 s), no reload.
		await expect(dot(page, 't-fail')).toHaveAttribute('data-look', 'offline', { timeout: 35_000 });
		await expect(dot(page, 't-fail').getByRole('img')).toHaveAttribute(
			'title', `"${COMPUTER}" is offline: this tile can't run until it connects.`,
		);
		await expect
			.poll(async () => {
				const list = (await (await page.request.get('/api/helpers')).json()) as { id: string; online: boolean }[];
				return list.find((c) => c.id === computerId)?.online;
			}, { timeout: 20_000 })
			.toBe(false);
		await page.goto(dash.path);
		await tileButton(page, 't-fail').click();
		await expect(popup(page, 'Fail').getByTestId('run-state')).toHaveText(
			`Couldn't run. "${COMPUTER}" isn't connected to HOPS right now, so "Fail" can't run. Check it is switched on and the HOPS helper is running.`,
		);
		await closePopup(page, 'Fail');
		await tileButton(page, 't-quiet').click();
		await expect(toastWith(page, `"${COMPUTER}" isn't connected to HOPS right now, so "Quiet" can't run. Check it is switched on and the HOPS helper is running.`)).toBeVisible();
	});
});
