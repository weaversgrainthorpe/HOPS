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
		// Task 185: the row says the zone's hours, never its name.
		await expect(page.getByTestId('time-zone-label')).toHaveText(/^UTC\+9, no summer time \(\d{2}:\d{2} there now\)$/);
		await expect(page.getByTestId('time-zone-from-computer')).toHaveCount(0);
	});
});

// Tasks 175, 176, 182 and 185: Settings › Global settings › Time zone. The map under the row is always shown and is
// the one way to choose. It is coloured by hour, with the hours along the bottom; a click inside an area picks that
// area's own zone, the sea picks nothing; the row's label says the zone's hours and the time there now (in the zone
// picked, not this browser's Auckland nor HOPS's zone), never a city or a zone's name; and Save, Discard and Reset
// to default work as on every row. At the 720 px editing minimum it fits the settings column.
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
	/** The row's label for a zone's hours: "UTC+1, with summer time (14:02 there now)". */
	const hoursLabel = (hours: string) => new RegExp(`^${hours.replace('+', '\\+')} \\(\\d{2}:\\d{2} there now\\)$`);
	const NEW_YORK = 'UTC-5, with summer time';
	const FRANCE = 'UTC+1, with summer time';

	test("the map is there at once, coloured by hour; point at France, Nigeria, India; click France; Save; Discard; Reset to default", async ({ page }) => {
		await page.goto('/settings/global#time-zone');
		const label = page.getByTestId('time-zone-label');
		await expect(label).toHaveText(hoursLabel(NEW_YORK));
		const row = page.locator('.row', { has: label });
		// No box, no list, no Pick on the map, no ×: the map is the way in.
		await expect(row.locator('input, datalist')).toHaveCount(0);
		await expect(page.getByRole('button', { name: /Pick on the map|Hide the map|Close the map/ })).toHaveCount(0);
		const map = page.getByTestId('zone-map');
		const status = page.getByTestId('zone-map-status');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		// The chosen time zone is marked whole (Task 185): New York's and every area keeping its time all year.
		await expect(map.locator(`[data-chosen-area="${ZONE}"]`)).toHaveCount(1);
		await expect(map.locator('[data-chosen-area="America/Toronto"]')).toHaveCount(1);
		// Every zone in tzdata's zone1970.tab as its area, each with its hour's colour; no dots; 37 hours on the strip.
		await expect(map.locator('path[data-zone-area]')).toHaveCount(312);
		await expect(map.locator('path[data-zone-area]:not([data-hour])')).toHaveCount(0);
		await expect(map.locator('circle')).toHaveCount(0);
		await expect(map.locator('[data-testid="zone-map-strip"] .cell')).toHaveCount(37);
		await expect(status).toHaveText('Each colour is an hour from UTC, as the strip under the map shows. Click an area to choose its time zone.');
		await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();

		// France (2.5°E 46.5°N), Nigeria (8°E 9°N), India (78°E 22°N).
		const france = await at(page, 1825, 375);
		await page.mouse.move(france.x, france.y);
		// Pointing at France lights up its whole time zone (owner, 2026-11-26: "highlight a timezone"): Germany too,
		// never Nigeria (UTC+1 with no summer time).
		await expect(map.locator('[data-pointed-area="Europe/Paris"]')).toHaveCount(1);
		await expect(map.locator('[data-pointed-area="Europe/Berlin"]')).toHaveCount(1);
		await expect(map.locator('[data-pointed-area="Africa/Lagos"]')).toHaveCount(0);
		await expect(status).toHaveText('UTC+1 (UTC+2 in summer). Click to choose it.');
		const nigeria = await at(page, 1880, 750);
		await page.mouse.move(nigeria.x, nigeria.y);
		await expect(status).toHaveText('UTC+1, no summer time. Click to choose it.');
		await expect(map.locator('[data-pointed-area="Africa/Lagos"]')).toHaveCount(1);
		await expect(map.locator('[data-pointed-area="Europe/Paris"]')).toHaveCount(0);
		const india = await at(page, 2580, 620);
		await page.mouse.move(india.x, india.y);
		await expect(status).toHaveText('UTC+5:30, no summer time. Click to choose it.');
		// The "+1" hour on the strip lights up every UTC+1 area (France's and Nigeria's among them).
		await map.locator('.cell[data-std="60"]').hover();
		await expect(status).toHaveText('Areas on UTC+1 are lit up. Click one to choose it.');
		await expect(map.locator('[data-pointed-area="Europe/Paris"]')).toHaveCount(1);
		await expect(map.locator('[data-pointed-area="Africa/Lagos"]')).toHaveCount(1);

		await page.mouse.move(france.x, france.y);
		await page.mouse.click(france.x, france.y);
		await expect(label).toHaveText(hoursLabel(FRANCE));
		await expect(status).toHaveText('UTC+1 (UTC+2 in summer): the time zone chosen.');
		// Unsaved: the row's accent edge, as on every row.
		await expect(row).toHaveClass(/\bdirty\b/);
		await row.getByRole('button', { name: 'Save' }).click();
		await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();
		const tzRow = async () => (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === TZ_KEY);
		// The place's own zone is kept behind the hours, so its summer time is right (tenet 13).
		expect((await tzRow()).value).toBe('Europe/Paris');
		// The time there now is France's.
		const parisNow = new Intl.DateTimeFormat('en-GB', { timeZone: 'Europe/Paris', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
		const minutes = [0, 60_000].map((ms) => parisNow.format(new Date(Date.now() + ms)));
		await expect(label).toHaveText(new RegExp(`^UTC\\+1, with summer time \\((${minutes.join('|')}) there now\\)$`));

		// The sea: nothing chosen, and said.
		await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
		const sea = await at(page, 1600, 1140); // the South Atlantic, 20°W 30°S
		await page.mouse.click(sea.x, sea.y);
		await expect(label).toHaveText(hoursLabel(FRANCE));
		await expect(status).toHaveText("That's sea, so nothing was chosen. Click on land.");

		// The keyboard: Tab to the map (it starts on the chosen zone's group), Up to UTC+1 with no summer time, Enter;
		// then Discard goes back to the saved zone. The sea click above left the map focused: away and back, as a Tab in
		// would be.
		await page.getByTestId('zone-map-frame').blur();
		await page.getByTestId('zone-map-frame').focus();
		await expect(status).toHaveText('UTC+1, with summer time (late March to late October): the time zone chosen. Arrow keys move to another.');
		await page.keyboard.press('ArrowUp');
		await expect(status).toHaveText('UTC+1, no summer time. Press Enter to choose it.');
		await page.keyboard.press('Enter');
		await expect(label).toHaveText(hoursLabel('UTC+1, no summer time'));
		await row.getByRole('button', { name: 'Discard' }).click();
		await expect(label).toHaveText(hoursLabel(FRANCE));

		// Reset to default: the computer HOPS runs on's own zone's hours on the label; Save stores nothing chosen, and the
		// row's note then says where it came from.
		await row.getByRole('button', { name: 'Reset to default' }).click();
		await expect(label).toHaveText(/^UTC\S*, (with|no) summer time \(\d{2}:\d{2} there now\)$/);
		await row.getByRole('button', { name: 'Save' }).click();
		// Saved as nothing chosen: HOPS reports the computer's zone in use, taken from the computer.
		await expect.poll(async () => (await tzRow()).fromComputer).toBe(true);
		await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
	});

	// Task 176: every zone is drawn as its area. A click anywhere inside Ireland picks Europe/Dublin (not London);
	// Fiji is picked on both sides of the 180° line; and the area lights up under the pointer. Looked at in the light
	// and the dark theme, wide.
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
			await expect(map.locator('[data-pointed-area="Europe/Dublin"]')).toHaveCount(1);
			await expect(map.locator('[data-pointed-area="Europe/London"]')).toHaveCount(1);
			await expect(page.getByTestId('zone-map-status')).toHaveText('UTC (UTC+1 in summer). Click to choose it.');
			await page.screenshot({ path: testInfo.outputPath(`zone-map-ireland-${theme}.png`) });
			await page.mouse.click(limerick.x, limerick.y);
			await expect(label).toHaveText(hoursLabel('UTC, with summer time'));
			const tzValue = async () => (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === TZ_KEY).value;
			await expect(map.locator('[data-chosen-area="Europe/Dublin"]')).toHaveCount(1);

			// Fiji: Vanua Levu's east end at 179.9°E 16.6°S (west of 180°), and Lakeba at 178.8°W 18.2°S (east of it,
			// at the map's other edge).
			for (const [x, y] of [
				[3599, 1006],
				[12, 1022]
			]) {
				const p = await at(page, x, y);
				await page.mouse.move(p.x, p.y);
				// Inside Fiji's own area (not only near its dot: the east piece is the whole map away from it).
				await expect(map.locator('[data-pointed-area="Pacific/Fiji"]')).toHaveCount(1);
				await expect(page.getByTestId('zone-map-status')).toHaveText('UTC+12, no summer time. Click to choose it.');
				await page.mouse.click(p.x, p.y);
				await expect(label).toHaveText(hoursLabel('UTC+12, no summer time'));
				await expect(map.locator('[data-chosen-area="Pacific/Fiji"]')).toHaveCount(1);
				// Back to the saved zone, so Fiji is a new pick again.
				await row.getByRole('button', { name: 'Discard' }).click();
				await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			}
			await page.mouse.click(limerick.x, limerick.y);
			expect(await tzValue(), 'nothing is saved before Save').toBe(ZONE);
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
			await expect(label).toHaveText(/^UTC\S*, (with|no) summer time \(\d{2}:\d{2} there now\)$/);
			await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
			await expect(page.getByTestId('zone-map-frame')).toBeVisible();
			const row = page.locator('.row', { has: label });
			// The label beside the buttons. Task 185: its hours and its time there now are each on one line, and it breaks
			// only between them where the column is too narrow for both (two lines at most).
			const parts = label.locator('.zone-part');
			await expect(parts).toHaveCount(2);
			for (const part of await parts.all()) expect((await part.boundingBox())!.height).toBeLessThan(40);
			expect((await label.boundingBox())!.height).toBeLessThan(65);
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
		// The hour strip fits the map's width, with every third hour written (and UTC), none cut off.
		const strip = (await page.getByTestId('zone-map-strip').boundingBox())!;
		expect(strip.x + strip.width).toBeLessThanOrEqual(f.x + f.width + 0.5);
		await expect(page.getByTestId('zone-map-strip').locator('.word:not(:empty)')).toHaveText(['-9', '-6', '-3', 'UTC', '+3', '+6', '+9', '+12']);
		await page.getByTestId('time-zone-label').scrollIntoViewIfNeeded();
		await page.screenshot({ path: testInfo.outputPath('zone-map-720.png'), fullPage: false });
	});
});
