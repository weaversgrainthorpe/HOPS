import { test, expect, type Page } from './fixtures';
import * as fs from 'node:fs';
import { setSetting, putSettingBack, type SettingWas } from '../helpers';

// Settings › Logs, in a REAL browser and server: the recent log lines, honest about what's missing
// (the start of the buffer, dropped lines, levels never recorded, the filter), a failed fetch is a
// visible error, and Download gives a file. The dropped notice uses a mocked answer: the buffer's
// capacity is a constant (2000), not a setting, and the Go tests cover the real wrap.

const side = (page: Page) => page.getByRole('navigation', { name: 'Settings sections' });
const logList = (page: Page) => page.getByRole('log');

async function openLogs(page: Page) {
	await page.goto('/settings/logs');
	await expect(page.getByRole('heading', { name: 'Logs', level: 2, exact: true })).toBeVisible();
}

test.describe('Settings › Logs', () => {
	let levelBefore: SettingWas | null = null;
	test.afterEach(async ({ page }) => {
		if (levelBefore) await putSettingBack(page, levelBefore);
		levelBefore = null;
	});

	test('the sidebar has Logs after Database (which follows Backups), and it opens the page', async ({ page }) => {
		await page.goto('/settings/dashboards');
		await expect(side(page).getByRole('link', { name: 'Logs', exact: true })).toBeVisible();
		const links = side(page).locator('a.side-item');
		const labels = (await links.allTextContents()).map((t) => t.trim());
		// Backups, then Database (Task 169), then Logs.
		expect(labels.indexOf('Database')).toBe(labels.indexOf('Backups') + 1);
		expect(labels.indexOf('Logs')).toBe(labels.indexOf('Database') + 1);
		await side(page).getByRole('link', { name: 'Logs', exact: true }).click();
		await expect(page).toHaveURL(/\/settings\/logs$/);
		await expect(side(page).getByRole('link', { name: 'Logs', exact: true })).toHaveAttribute('aria-current', 'page');
		await expect(page.getByRole('heading', { name: 'Logs', level: 2, exact: true })).toBeVisible();
	});

	test('lists real lines after an action, newest last, with the since line', async ({ page }) => {
		// An action that logs: changing a setting logs "setting saved" with its key.
		const before = await setSetting(page, 'discovery.max_parallel_probes', '63');
		await putSettingBack(page, before);
		await openLogs(page);
		await expect(page.getByText(/^Showing lines since HOPS started at \d{1,2} [A-Z][a-z]{2} \d{4}, \d{2}:\d{2}:\d{2}\.$/)).toBeVisible();
		const line = logList(page).locator('li', { hasText: 'setting saved' }).filter({ hasText: 'key=discovery.max_parallel_probes' });
		await expect(line.first()).toBeVisible();
		await expect(line.first()).toHaveClass(/lvl-info/);
		// On screen a line from today shows its time with seconds ("14:02:33"); another day's adds its date.
		await expect(line.first().locator('.t')).toHaveText(/^(\d{1,2} [A-Z][a-z]{2} \d{4}, )?\d{2}:\d{2}:\d{2}$/);
		// The newest line is at the bottom: the request for this page is logged after the setting change.
		const texts = await logList(page).locator('li').allTextContents();
		const lastSetting = texts.map((t) => t.includes('setting saved')).lastIndexOf(true);
		expect(lastSetting).toBeGreaterThanOrEqual(0);
		expect(texts.slice(lastSetting + 1).some((t) => t.includes('path=/api/settings'))).toBe(true);
	});

	test('the level filter hides lower levels and says so; the configured level is explained with a link', async ({ page }) => {
		await openLogs(page);
		await expect(logList(page).locator('li.lvl-info').first()).toBeVisible();
		await page.getByLabel('Level').selectOption('warn');
		await expect(logList(page).locator('li.lvl-info')).toHaveCount(0);
		// The count is in the one number style: "1,130" once a thousand or more are hidden (a long run's buffer).
		await expect(page.getByText(/the level filter( \(Warnings and errors\))? hides \d{1,3}(,\d{3})* (lower-level )?lines?/i)).toBeVisible();
		await page.getByLabel('Level').selectOption('debug');
		await expect(logList(page).locator('li.lvl-info').first()).toBeVisible();

		// Log level Warn: info/debug aren't recorded, and the page says where to change it.
		levelBefore = await setSetting(page, 'log.level', 'warn');
		await page.getByRole('button', { name: 'Refresh' }).click();
		const notice = page.locator('.notice', { hasText: 'is set to "Warnings and errors", so lines marked INFO and DEBUG aren\'t recorded.' });
		await expect(notice).toBeVisible();
		await notice.getByRole('link', { name: 'Settings › Global settings › Server' }).click();
		await expect(page).toHaveURL(/\/settings\/global#server$/);
	});

	test('dropped lines are announced', async ({ page }) => {
		await page.route((u) => u.pathname === '/api/logs', async (route) => {
			const resp = await route.fetch();
			const body = await resp.json();
			await route.fulfill({ response: resp, json: { ...body, dropped: 150 } });
		});
		await openLogs(page);
		await expect(page.getByText('150 older lines were dropped to stay within the last 2,000.')).toBeVisible();
	});

	test('a failed fetch is a visible error, not an empty list', async ({ page }) => {
		await page.route((u) => u.pathname === '/api/logs', (route) => route.fulfill({ status: 500, json: { error: 'logs exploded' } }));
		await openLogs(page);
		await expect(page.getByRole('alert').filter({ hasText: "Couldn't load the log lines: logs exploded" })).toBeVisible();
		await expect(logList(page)).toHaveCount(0);
		await expect(page.getByText(/No log lines recorded yet/)).toHaveCount(0);
	});

	test('Download gives a .txt file with the header and the lines', async ({ page }) => {
		await openLogs(page);
		await expect(logList(page).locator('li').first()).toBeVisible();
		const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Download text' }).click()]);
		expect(dl.suggestedFilename()).toMatch(/^hops-log-\d{4}-\d{2}-\d{2}-\d{6}\.txt$/); // the time in a name: the HOPS time zone, as on screen (owner 2026-12-05)
		const file = await dl.path();
		const text = fs.readFileSync(file!, 'utf8');
		expect(text).toMatch(/^# HOPS log — Showing lines since HOPS started at /);
		// Each line's full instant (milliseconds and the zone's offset), whatever the Date and time style.
		expect(text).toMatch(/\n\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}[+-]\d{2}:\d{2} (INFO |WARN |ERROR|DEBUG) /);
	});
	test('a level change while a slow fetch is in flight is not dropped: the list ends up at the new level', async ({ page }) => {
		let delayNext = false;
		const asked: string[] = [];
		await page.route((u) => u.pathname === '/api/logs', async (route) => {
			asked.push(new URL(route.request().url()).searchParams.get('level') ?? '');
			if (delayNext) {
				delayNext = false;
				await new Promise((r) => setTimeout(r, 1500));
			}
			await route.continue();
		});
		await openLogs(page);
		await expect(logList(page).locator('li.lvl-info').first()).toBeVisible();
		delayNext = true;
		await page.getByRole('button', { name: 'Refresh' }).click(); // the slow fetch (level debug)
		await page.getByLabel('Level').selectOption('warn');
		await expect(page.getByRole('status').filter({ hasText: 'Updating to match the filter' })).toBeVisible();
		await expect(page.getByText('Updating to match the filter')).toHaveCount(0, { timeout: 10_000 });
		await expect(logList(page).locator('li.lvl-info')).toHaveCount(0);
		await expect(page.getByLabel('Level')).toHaveValue('warn');
		expect(asked[asked.length - 1]).toBe('warn');
	});
	// Task 127: warnings and errors stand out (colour + icon + faint tint); info and debug keep an empty
	// place of the icon's width so the time column stays aligned. Mocked lines: never written to the real log.
	for (const theme of ['dark', 'light'] as const) {
		test(`warnings and errors stand out, ${theme} theme`, async ({ page }) => {
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.setViewportSize({ width: 1280, height: 720 });
			const lines = [
				['debug', 'cache warmed'],
				['info', 'HOPS started'],
				['warn', 'status check slow'],
				['error', 'could not reach the server'],
				['info', 'setting updated']
			].map(([level, message], i) => ({ time: `2026-11-22T09:00:0${i}Z`, level, message, attrs: i === 3 ? [{ key: 'error', value: 'connection refused' }] : [] }));
			await page.route((u) => u.pathname === '/api/logs', async (route) => {
				const resp = await route.fetch();
				const body = await resp.json();
				await route.fulfill({ response: resp, json: { ...body, records: lines, matching: lines.length, buffered: lines.length, dropped: 0, level: 'debug' } });
			});
			await openLogs(page);
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const li = (c: string) => logList(page).locator(`li.${c}`).first();
			await expect(li('lvl-warn').locator('.mark svg')).toBeVisible();
			await expect(li('lvl-error').locator('.mark svg')).toBeVisible();
			await expect(li('lvl-info').locator('.mark svg')).toHaveCount(0);
			await expect(li('lvl-debug').locator('.mark svg')).toHaveCount(0);
			// The time column lines up on every line.
			const lefts = await logList(page).locator('li .t').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().left)));
			expect(new Set(lefts).size).toBe(1);
			// The amber and red are not the plain text colour, and the lines carry a tint.
			const css = (l: ReturnType<typeof li>, sel: string, prop: string) => l.locator(sel).evaluate((e, p) => getComputedStyle(e).getPropertyValue(p), prop);
			const plain = await css(li('lvl-info'), '.msg', 'color');
			for (const c of ['lvl-warn', 'lvl-error']) {
				expect(await css(li(c), '.msg', 'color')).not.toBe(plain);
				expect(await css(li(c), '.mark', 'color')).toBe(await css(li(c), '.msg', 'color'));
				expect(await li(c).evaluate((e) => getComputedStyle(e).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
			}
			expect(await li('lvl-info').evaluate((e) => getComputedStyle(e).backgroundColor)).toBe('rgba(0, 0, 0, 0)');
			if (process.env.TASK127_SHOTS) {
				await page.locator('.log-box').screenshot({ path: `${process.env.TASK127_SHOTS}/logs-${theme}.png` });
				await page.screenshot({ path: `${process.env.TASK127_SHOTS}/logs-${theme}-page.png` });
			}
		});
	}
});
