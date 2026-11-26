import { test, expect, type Page } from './fixtures';
import { setSetting } from '../helpers';

// The "Date and time style" setting (Settings › Global settings › Look & motion, Task 71): every date
// in HOPS follows it, in the HOPS time zone (Settings › Global settings › Time zone, tenet 13), never the
// viewer's own. Shown here on Settings › Backups, whose list dates each backup. In a REAL browser whose
// own zone (Auckland) is far from the HOPS zone (New York) and from UTC, so a time shown in the
// browser's zone, the server's or UTC would not match.

const KEY = 'display.date_style';
const TZ_KEY = 'time.zone';
const ZONE = 'America/New_York';
test.use({ timezoneId: 'Pacific/Auckland' });

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** The moment's parts in ZONE (the test computes them itself, not with HOPS's code). */
function partsIn(iso: string) {
	const p = Object.fromEntries(
		new Intl.DateTimeFormat('en-GB', { timeZone: ZONE, year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: '2-digit', hourCycle: 'h23' })
			.formatToParts(new Date(iso))
			.map((x) => [x.type, x.value])
	);
	return { y: p.year, m: Number(p.month), d: Number(p.day), h: Number(p.hour), min: p.minute };
}

const named = (iso: string) => {
	const t = partsIn(iso);
	return `${t.d} ${MONTHS[t.m - 1]} ${t.y}, ${String(t.h).padStart(2, '0')}:${t.min}`;
};
const us = (iso: string) => {
	const t = partsIn(iso);
	return `${MONTHS[t.m - 1]} ${t.d}, ${t.y}, ${t.h % 12 === 0 ? 12 : t.h % 12}:${t.min} ${t.h < 12 ? 'AM' : 'PM'}`;
};

async function newestBackup(page: Page): Promise<{ name: string; createdAt: string }> {
	const list = (await (await page.request.get('/api/backups')).json()) as { backups: { name: string; createdAt: string }[] };
	expect(list.backups.length, 'HOPS keeps at least the backup it took when it started').toBeGreaterThan(0);
	return list.backups[0];
}

/** This tab is hidden, then shown again (as when the owner comes back from another tab). */
async function leaveAndComeBack(page: Page) {
	await page.evaluate(() => {
		const set = (v: 'hidden' | 'visible') => {
			Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => v });
			document.dispatchEvent(new Event('visibilitychange'));
		};
		set('hidden');
		set('visible');
	});
}

test.describe('Date and time style', () => {
	let zoneBefore = '';
	test.beforeEach(async ({ page }) => {
		zoneBefore = await setSetting(page, TZ_KEY, ZONE);
	});
	test.afterEach(async ({ page }) => {
		await setSetting(page, KEY, 'named'); // later specs share this server
		await setSetting(page, TZ_KEY, zoneBefore); // the zone the harness set (start-test-server.sh)
	});

	test('the choice changes the dates on Settings › Backups, in the HOPS time zone', async ({ page }) => {
		await setSetting(page, KEY, 'named');
		const b = await newestBackup(page);
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-meta`);

		// The default: 18 Nov 2026, 14:02, in the HOPS zone (not this browser's).
		await page.goto('/settings/backups');
		await expect(meta).toContainText(named(b.createdAt));

		// Settings › Global settings › Look & motion: four choices, each the time now in its style.
		await page.goto('/settings/global#look-motion');
		const select = page.locator(`[id="setting-${KEY}"]`);
		const row = page.locator('.row', { has: select });
		await expect(row).toContainText('Date and time style');
		await expect(row).toContainText('How every date and time in HOPS looks, for everyone, in the HOPS time zone (Time zone, below).');
		const labels = await select.locator('option').allTextContents();
		expect(labels).toHaveLength(4);
		expect(labels[0]).toMatch(/^\d{1,2} [A-Z][a-z]{2} \d{4}, \d{2}:\d{2}$/);
		expect(labels[1]).toMatch(/^\d{2}\/\d{2}\/\d{4} \d{2}:\d{2}$/);
		expect(labels[2]).toMatch(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/);
		expect(labels[3]).toMatch(/^[A-Z][a-z]{2} \d{1,2}, \d{4}, \d{1,2}:\d{2} [AP]M$/);

		await select.selectOption('us');
		await row.getByRole('button', { name: 'Save' }).click();
		await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();
		const stored = (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === KEY).value;
		expect(stored).toBe('us');

		// Settings › Backups now shows the US style, still in the HOPS zone.
		await page.goto('/settings/backups');
		await expect(meta).toContainText(us(b.createdAt));
		await expect(meta).not.toContainText(named(b.createdAt));

		// A fresh page load reads the style from HOPS (not only from the page that saved it).
		await page.reload();
		await expect(meta).toContainText(us(b.createdAt));
	});

	// AU7 (Task 80): a change made in another tab shows here when this tab is back, with no reload.
	test('a style changed in another tab shows when this tab is back, on Backups and on Global settings', async ({ page }) => {
		await setSetting(page, KEY, 'named');
		const b = await newestBackup(page);
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-meta`);
		await page.goto('/settings/backups');
		await expect(meta).toContainText(named(b.createdAt));
		await setSetting(page, KEY, 'us'); // "another tab"
		await leaveAndComeBack(page);
		await expect(meta).toContainText(us(b.createdAt));

		// Global settings with nothing typed: the field follows.
		await page.goto('/settings/global#look-motion');
		const select = page.locator(`[id="setting-${KEY}"]`);
		await expect(select).toHaveValue('us');
		await setSetting(page, KEY, 'named');
		await leaveAndComeBack(page);
		await expect(select).toHaveValue('named');
		await expect(page.getByTestId('settings-changed-elsewhere')).toHaveCount(0);
	});

	// Tenet 13 (Task 170): the zone is HOPS's, set on Global settings; a page already open follows a
	// change when it next reads from HOPS, with no reload.
	test('a time zone changed elsewhere shows when this tab is back; the Time zone row says what is in use', async ({ page }) => {
		await setSetting(page, KEY, 'named');
		const b = await newestBackup(page);
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-meta`);
		await page.goto('/settings/backups');
		await expect(meta).toContainText(named(b.createdAt));
		await setSetting(page, TZ_KEY, 'Asia/Tokyo'); // "another tab"
		await leaveAndComeBack(page);
		const tokyo = new Intl.DateTimeFormat('en-GB', { timeZone: 'Asia/Tokyo', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(b.createdAt));
		await expect(meta).toContainText(tokyo);
		await expect(meta).not.toContainText(named(b.createdAt));

		await page.goto('/settings/global#time-zone');
		await expect(page.getByTestId('time-zone-label')).toHaveText(/^Asia\/Tokyo \(\d{2}:\d{2} there now\)$/);
		await expect(page.getByTestId('time-zone-from-computer')).toHaveCount(0);
	});
});

// Tasks 175, 176 and 182: Settings › Global settings › Time zone. The map under the row is always shown and is the
// one way to choose: a click on a city's dot picks that city, else inside a zone's area that zone, else (at sea)
// the nearest dot within reach, else nothing; the zone picked becomes the row's (its label says it, with the time
// there now, in the zone picked, not this browser's Auckland nor HOPS's zone), and Save, Discard and Reset to
// default work as on every row. At the 720 px editing minimum it fits the settings column.
test.describe('Time zone map', () => {
	let zoneBefore = '';
	test.beforeEach(async ({ page }) => {
		zoneBefore = await setSetting(page, TZ_KEY, ZONE);
	});
	test.afterEach(async ({ page }) => {
		await setSetting(page, TZ_KEY, zoneBefore);
	});

	/** The page point of a map place (tenths of a degree, as the built-in data has them). */
	async function at(page: Page, x: number, y: number) {
		const box = (await page.getByTestId('zone-map-frame').locator('svg').boundingBox())!;
		return { x: box.x + (x / 3600) * box.width, y: box.y + (y / 1640) * box.height };
	}
	/** The row's label for a zone the admin chose: "Europe/London (14:02 there now)". */
	const chosenLabel = (zone: string) => new RegExp(`^${zone.replace('/', '\\/')} \\(\\d{2}:\\d{2} there now\\)$`);

	test('the map is there at once; click near London: Europe/London is the row\'s, with its time; Save; Discard; Reset to default', async ({ page }, testInfo) => {
		await page.goto('/settings/global#time-zone');
		const label = page.getByTestId('time-zone-label');
		await expect(label).toHaveText(chosenLabel(ZONE));
		const row = page.locator('.row', { has: label });
		// No box, no list, no Pick on the map, no ×: the map is the way in.
		await expect(row.locator('input, datalist')).toHaveCount(0);
		await expect(page.getByRole('button', { name: /Pick on the map|Hide the map|Close the map/ })).toHaveCount(0);
		const map = page.getByTestId('zone-map');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		await expect(map.locator('[data-marked]')).toHaveAttribute('data-marked', ZONE);
		// 312 city dots: every zone in tzdata's zone1970.tab; and every one's area (Task 176).
		await expect(map.locator('circle.dot')).toHaveCount(312);
		await expect(map.locator('path[data-zone-area]')).toHaveCount(312);
		await expect(page.getByTestId('zone-map-status')).toHaveText("Click an area or a city's dot to choose that time zone.");

		// Europe/London's dot is at (1799, 325): a click a few pixels off its centre, still on the dot (or inside
		// London's area), picks it.
		const london = await at(page, 1799, 325);
		await page.mouse.move(london.x + 2, london.y + 2);
		await expect(map.locator('[data-near]')).toHaveAttribute('data-near', 'Europe/London');
		await page.mouse.click(london.x + 2, london.y + 2);
		const londonNow = new Intl.DateTimeFormat('en-GB', { timeZone: 'Europe/London', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
		const minutes = [0, 60_000].map((ms) => londonNow.format(new Date(Date.now() + ms)));
		await expect(label).toHaveText(new RegExp(`^Europe/London \\((${minutes.join('|')}) there now\\)$`));
		// Unsaved: the row's accent edge, as on every row.
		await expect(row).toHaveClass(/\bdirty\b/);
		await page.mouse.move(1, 1);
		await map.scrollIntoViewIfNeeded();
		await page.screenshot({ path: testInfo.outputPath('zone-map-wide.png') });
		await row.getByRole('button', { name: 'Save' }).click();
		await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();
		const tzRow = async () => (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === TZ_KEY);
		expect((await tzRow()).value).toBe('Europe/London');

		// Open sea, far from any city: nothing chosen, and said.
		await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
		const sea = await at(page, 1600, 1140); // the South Atlantic, 20°W 30°S
		await page.mouse.click(sea.x, sea.y);
		await expect(label).toHaveText(chosenLabel('Europe/London'));
		await expect(page.getByTestId('zone-map-status')).toHaveText("That's open sea, so nothing was chosen. Click on land or on a city's dot.");

		// The keyboard: Tab to the map (it starts on the marked city), arrows, Enter; then Discard goes back to the
		// saved zone. The sea click above left the map focused: away and back, as a Tab in would be.
		await page.getByTestId('zone-map-frame').blur();
		await page.getByTestId('zone-map-frame').focus();
		await expect(map.locator('[data-near]')).toHaveAttribute('data-near', 'Europe/London');
		await page.keyboard.press('ArrowRight');
		await expect(map.locator('[data-near]')).toHaveCount(1);
		const next = await map.locator('[data-near]').getAttribute('data-near');
		await page.keyboard.press('Enter');
		await expect(label).toHaveText(chosenLabel(next!));
		await row.getByRole('button', { name: 'Discard' }).click();
		await expect(label).toHaveText(chosenLabel('Europe/London'));

		// Reset to default: the computer HOPS runs on's own zone on the label (the one form); Save stores nothing chosen,
		// and the row's note then says where it came from.
		await row.getByRole('button', { name: 'Reset to default' }).click();
		await expect(label).toHaveText(/^\S+ \(\d{2}:\d{2} there now\)$/);
		await row.getByRole('button', { name: 'Save' }).click();
		// Saved as nothing chosen: HOPS reports the computer's zone in use, taken from the computer.
		await expect.poll(async () => (await tzRow()).fromComputer).toBe(true);
		await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
	});

	// Task 176: every zone is drawn as its area. A click anywhere inside Ireland picks Europe/Dublin (not
	// London, nor the nearest dot); Fiji is picked on both sides of the 180° line; and the area lights up
	// under the pointer. Looked at in the light and the dark theme.
	for (const theme of ['light', 'dark'] as const) {
		test(`${theme}: a click inside Ireland picks Europe/Dublin; Fiji either side of 180° picks Pacific/Fiji`, async ({ page }, testInfo) => {
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.goto('/settings/global#time-zone');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const label = page.getByTestId('time-zone-label');
			const row = page.locator('.row', { has: label });
			const map = page.getByTestId('zone-map');
			await expect(page.getByTestId('zone-map-frame')).toBeVisible();
			await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			await expect(page.getByTestId('zone-map-credit')).toHaveText('Time zone borders: © OpenStreetMap contributors, from timezone-boundary-builder (ODbL).');

			// 8.5°W 52.7°N, County Limerick: 2° west of Dublin's dot, well inside Ireland.
			const limerick = await at(page, 1715, 313);
			await page.mouse.move(limerick.x, limerick.y);
			await expect(map.locator('[data-pointed-area]')).toHaveAttribute('data-pointed-area', 'Europe/Dublin');
			await expect(page.getByTestId('zone-map-status')).toHaveText(/^Europe\/Dublin, \d{2}:\d{2} there now\. Click to choose it\.$/);
			await page.screenshot({ path: testInfo.outputPath(`zone-map-ireland-${theme}.png`) });
			await page.mouse.click(limerick.x, limerick.y);
			await expect(label).toHaveText(chosenLabel('Europe/Dublin'));
			await expect(map.locator('[data-chosen-area]')).toHaveAttribute('data-chosen-area', 'Europe/Dublin');

			// Fiji: Vanua Levu's east end at 179.9°E 16.6°S (west of 180°), and Lakeba at 178.8°W 18.2°S (east of it,
			// at the map's other edge).
			for (const [x, y] of [
				[3599, 1006],
				[12, 1022]
			]) {
				const p = await at(page, x, y);
				await page.mouse.move(p.x, p.y);
				// Inside Fiji's own area (not only near its dot: the east piece is the whole map away from it).
				await expect(map.locator('[data-pointed-area]')).toHaveAttribute('data-pointed-area', 'Pacific/Fiji');
				await page.mouse.click(p.x, p.y);
				await expect(label).toHaveText(chosenLabel('Pacific/Fiji'));
				// Back to the saved zone, so Fiji is a new pick again.
				await row.getByRole('button', { name: 'Discard' }).click();
				await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			}
			await page.mouse.click(limerick.x, limerick.y);
			await page.mouse.move(1, 1);
			await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-chosen-${theme}.png`) });
			// The row with its label, above the map, as the admin sees it.
			await row.scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-row-${theme}.png`) });
			await row.getByRole('button', { name: 'Discard' }).click();
		});
	}

	// Task 182 review: the row as an admin who never chose a zone sees it (following the computer HOPS runs on), at a
	// wide window, in the light and the dark theme: the label beside the three buttons, the note under the name.
	for (const theme of ['light', 'dark'] as const) {
		test(`${theme}: the row following the computer HOPS runs on, at a wide window`, async ({ page }, testInfo) => {
			await setSetting(page, TZ_KEY, '');
			await page.setViewportSize({ width: 1280, height: 800 });
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.goto('/settings/global#time-zone');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const label = page.getByTestId('time-zone-label');
			await expect(label).toHaveText(/^\S+ \(\d{2}:\d{2} there now\)$/);
			await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
			await expect(page.getByTestId('zone-map-frame')).toBeVisible();
			const row = page.locator('.row', { has: label });
			// The label on one line, beside the buttons (its line is no taller than one line of text).
			const box = (await label.boundingBox())!;
			expect(box.height).toBeLessThan(40);
			await row.scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-default-${theme}.png`) });
		});
	}

	test('at the 720 px editing minimum the map fits the settings column, with nothing to scroll sideways', async ({ page }, testInfo) => {
		await page.setViewportSize({ width: 720, height: 900 });
		await page.goto('/settings/global#time-zone');
		const frame = page.getByTestId('zone-map-frame');
		await expect(frame).toBeVisible();
		const rows = (await page.locator('.setting-rows', { has: frame }).boundingBox())!;
		const f = (await frame.boundingBox())!;
		expect(f.x).toBeGreaterThanOrEqual(rows.x);
		expect(f.x + f.width).toBeLessThanOrEqual(rows.x + rows.width + 0.5);
		expect(f.width, 'the map is wide enough to click').toBeGreaterThan(300);
		expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
		// A dot is at least 6 px across, on screen.
		const dot = (await page.getByTestId('zone-map').locator('circle.dot').first().boundingBox())!;
		expect(dot.width).toBeGreaterThanOrEqual(5.9);
		await page.getByTestId('time-zone-label').scrollIntoViewIfNeeded();
		await page.screenshot({ path: testInfo.outputPath('zone-map-720.png'), fullPage: false });
	});
});
