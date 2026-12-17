import { test, expect, type Page } from './fixtures';
import { setSetting, settingNow, putSettingBack, visibleWidth, type SettingWas } from '../helpers';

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

/** The Time zone row's value (Task 191): the hour, then HOPS's time now there, "UTC+1 · 14:02 now". */
const rowValue = (hour: string) => new RegExp(`^${hour.replace(/[+]/g, '\\+')} · \\d{1,2}:\\d{2}( [AP]M)? now$`);
const ANY_HOUR = /^UTC\S* · \d{1,2}:\d{2}( [AP]M)? now$/;
/** hh:mm at an offset from UTC (minutes), at a moment: the test's own sum, not HOPS's code. */
const hhmm = (ms: number, offset: number) => new Date(ms + offset * 60_000).toISOString().slice(11, 16);
/** A zone's offset from UTC at a moment, as this test's own Intl knows it. */
function offsetOf(zone: string, ms: number): number {
	const p = Object.fromEntries(
		new Intl.DateTimeFormat('en-GB', { timeZone: zone, year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', hourCycle: 'h23' })
			.formatToParts(new Date(ms))
			.map((x) => [x.type, Number(x.value)])
	);
	const t = Math.floor(ms / 60_000) * 60_000;
	return Math.round((Date.UTC(p.year, p.month - 1, p.day, p.hour % 24, p.minute) - t) / 60_000);
}
/** The words shown are what `words` gives for now, or for a minute ago (the minute may have turned since they were drawn). */
async function expectNow(text: () => Promise<string | null>, words: (ms: number) => string) {
	const got = ((await text()) ?? '').replace(/\s+/g, ' ').trim();
	const now = Date.now();
	expect([words(now), words(now - 60_000)]).toContain(got);
}
const esc = (x: string) => x.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
/** A row's date (Task 187: `.backup-when`), which adds its seconds when another backup shares that minute. */
const namedRe = (iso: string) => new RegExp(`^\\s*${esc(named(iso))}(:\\d{2})?\\s*$`);
const usRe = (iso: string) => new RegExp(`^\\s*${esc(us(iso).replace(/ [AP]M$/, ''))}(:\\d{2})? ${us(iso).slice(-2)}\\s*$`);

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
	// Later specs share this server: the style and the zone are put back exactly as they were (nothing saved stays
	// nothing saved; the zone is the one the harness set, start-test-server.sh).
	let styleBefore: SettingWas | null = null;
	let zoneBefore: SettingWas | null = null;
	test.beforeEach(async ({ page }) => {
		styleBefore = await settingNow(page, KEY);
		zoneBefore = await setSetting(page, TZ_KEY, ZONE);
	});
	test.afterEach(async ({ page }) => {
		if (styleBefore) await putSettingBack(page, styleBefore);
		if (zoneBefore) await putSettingBack(page, zoneBefore);
		styleBefore = zoneBefore = null;
	});

	test('the choice changes the dates on Settings › Backups, in the HOPS time zone', async ({ page }) => {
		await setSetting(page, KEY, 'named');
		const b = await newestBackup(page);
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-when`);

		// The default: 18 Nov 2026, 14:02, in the HOPS zone (not this browser's).
		await page.goto('/settings/backups');
		await expect(meta).toHaveText(namedRe(b.createdAt));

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
		await expect(meta).toHaveText(usRe(b.createdAt));
		await expect(meta).not.toHaveText(namedRe(b.createdAt));

		// A fresh page load reads the style from HOPS (not only from the page that saved it).
		await page.reload();
		await expect(meta).toHaveText(usRe(b.createdAt));
	});

	// AU7 (Task 80): a change made in another tab shows here when this tab is back, with no reload.
	test('a style changed in another tab shows when this tab is back, on Backups and on Global settings', async ({ page }) => {
		await setSetting(page, KEY, 'named');
		const b = await newestBackup(page);
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-when`);
		await page.goto('/settings/backups');
		await expect(meta).toHaveText(namedRe(b.createdAt));
		await setSetting(page, KEY, 'us'); // "another tab"
		await leaveAndComeBack(page);
		await expect(meta).toHaveText(usRe(b.createdAt));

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
		const meta = page.locator(`[data-backup-name="${b.name}"] .backup-when`);
		await page.goto('/settings/backups');
		await expect(meta).toHaveText(namedRe(b.createdAt));
		await setSetting(page, TZ_KEY, 'Asia/Tokyo'); // "another tab"
		await leaveAndComeBack(page);
		const tokyo = new Intl.DateTimeFormat('en-GB', { timeZone: 'Asia/Tokyo', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(new Date(b.createdAt));
		await expect(meta).toContainText(tokyo);
		await expect(meta).not.toHaveText(namedRe(b.createdAt));

		await page.goto('/settings/global#time-zone');
		// Task 185: the row says the zone's hours, never its name.
		await expect(page.getByTestId('time-zone-label')).toHaveText(rowValue('UTC+9'));
		await expect(page.getByTestId('time-zone-from-computer')).toHaveCount(0);
	});
});

// Tasks 175, 176, 182 and 185: Settings › Global settings › Time zone. The map under the row is always shown and is
// the one way to choose (owner, 2026-11-26: clean and simple, like the old computers' picture and timeanddate's map):
// Mercator's map from 80°N to 58°S, the land one colour, a line at each hour's edge, the hours along the bottom; the
// chosen hour shaded as a band, the pointed one in grey. A click on land picks that place's own zone; on the sea or an
// hour, that hour's most common rules; the tick box under the map says summer time; the row's label is just the hour,
// never a city or a zone's name; Save, Discard and Reset to default work as on every row. At the 720 px editing
// minimum it fits the settings column.
test.describe('Time zone map', () => {
	let styleBefore: SettingWas | null = null;
	let zoneBefore: SettingWas | null = null;
	test.beforeEach(async ({ page }) => {
		styleBefore = await settingNow(page, KEY);
		zoneBefore = await setSetting(page, TZ_KEY, ZONE);
	});
	test.afterEach(async ({ page }) => {
		if (styleBefore) await putSettingBack(page, styleBefore);
		if (zoneBefore) await putSettingBack(page, zoneBefore);
		styleBefore = zoneBefore = null;
	});

	/** The page point of a place (longitude, latitude) on the map: Mercator's, 80°N to 58°S, as the generator draws it. */
	async function at(page: Page, lon: number, lat: number) {
		const svg = page.getByTestId('zone-map-frame').locator('svg');
		const box = (await svg.boundingBox())!;
		const [, , w, h] = (await svg.getAttribute('viewBox'))!.split(' ').map(Number);
		const merc = (d: number) => (1800 / Math.PI) * Math.log(Math.tan(Math.PI / 4 + (d * Math.PI) / 360));
		const x = (lon + 180) * 10;
		const y = merc(80) - merc(lat);
		return { x: box.x + (x / w) * box.width, y: box.y + (y / h) * box.height };
	}
	const summer = (page: Page) => page.getByRole('checkbox', { name: 'Change the clock for summer time' });

	test('a clean map; point at France, Nigeria; click France; summer time; the sea; the keyboard; Save, Discard, Reset to default', async ({ page }) => {
		await page.goto('/settings/global#time-zone');
		const label = page.getByTestId('time-zone-label');
		await expect(label).toHaveText(rowValue('UTC-5'));
		const row = page.locator('.row', { has: label });
		await expect(row.locator('input, datalist')).toHaveCount(0);
		await expect(page.getByRole('button', { name: /Pick on the map|Hide the map|Close the map/ })).toHaveCount(0);
		await expect(summer(page)).toBeChecked();
		const map = page.getByTestId('zone-map');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		// The chosen hour is one band: New York's land with all of UTC-5's, and its column.
		await expect(map.locator(`[data-chosen-area="${ZONE}"]`)).toHaveCount(1);
		await expect(map.locator('[data-chosen-area="America/Lima"]')).toHaveCount(1);
		await expect(map.getByTestId('zone-map-chosen-strip')).toHaveCount(1);
		await expect(map.locator('.hour[data-std="-300"]')).toHaveClass(/\bchosen\b/);
		// Nothing else: the land one path, the hour lines, the hours along the bottom; no words under the map, no dots.
		await expect(map.getByTestId('zone-map-land')).toHaveCount(1);
		await expect(map.locator('[data-testid="zone-map-hours"] > .hour')).toHaveCount(24);
		await expect(map.getByTestId('zone-map-status')).toHaveCount(0);
		await expect(map.locator('circle')).toHaveCount(0);
		await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();

		// Pointing at France shades all of UTC+1 grey (Nigeria's land too) and marks its hour.
		const france = await at(page, 2.5, 46.5);
		await page.mouse.move(france.x, france.y);
		await expect(map.locator('[data-pointed-area="Europe/Paris"]')).toHaveCount(1);
		await expect(map.locator('[data-pointed-area="Africa/Lagos"]')).toHaveCount(1);
		await expect(map.locator('.hour[data-std="60"]')).toHaveClass(/\bon\b/);
		const nigeria = await at(page, 8, 9);
		await page.mouse.move(nigeria.x, nigeria.y);
		await expect(map.locator('[data-pointed-area="Europe/Paris"]')).toHaveCount(1);

		await page.mouse.move(france.x, france.y);
		await page.mouse.click(france.x, france.y);
		await expect(label).toHaveText(rowValue('UTC+1'));
		await expect(summer(page)).toBeChecked();
		await expect(row).toHaveClass(/\bdirty\b/);
		await row.getByRole('button', { name: 'Save' }).click();
		await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();
		const tzRow = async () => (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === TZ_KEY);
		// The place's own zone is kept behind the hour, so its summer time is right (tenet 13).
		expect((await tzRow()).value).toBe('Europe/Paris');
		// Unticked: UTC+1 with no summer time; ticked again: back to France's own.
		await summer(page).uncheck();
		await expect(row).toHaveClass(/\bdirty\b/);
		await summer(page).check();
		await expect(row.getByRole('button', { name: 'Save' })).toBeDisabled();

		// The sea in UTC-1's column (the South Atlantic, 20°W 30°S) chooses UTC-1.
		await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
		const sea = await at(page, -20, -30);
		await page.mouse.click(sea.x, sea.y);
		await expect(label).toHaveText(rowValue('UTC-1'));
		await expect(summer(page)).not.toBeChecked();
		// An hour along the bottom chooses it.
		await map.locator('.hour[data-std="120"]').click();
		await expect(label).toHaveText(rowValue('UTC+2'));

		// The keyboard: Right chooses the next hour east; then Discard goes back to the saved zone.
		await page.getByTestId('zone-map-frame').focus();
		await page.keyboard.press('ArrowRight');
		await expect(label).toHaveText(rowValue('UTC+3'));
		await row.getByRole('button', { name: 'Discard' }).click();
		await expect(label).toHaveText(rowValue('UTC+1'));

		// Reset to default: the computer HOPS runs on's own zone's hours on the label; Save stores nothing chosen, and the
		// row's note then says where it came from.
		await row.getByRole('button', { name: 'Reset to default' }).click();
		await expect(label).toHaveText(ANY_HOUR);
		await row.getByRole('button', { name: 'Save' }).click();
		// Saved as nothing chosen: HOPS reports the computer's zone in use, taken from the computer.
		await expect.poll(async () => (await tzRow()).fromComputer).toBe(true);
		await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
	});

	// Task 176: every zone is drawn as its area for the click. A click anywhere inside Ireland picks Europe/Dublin; Fiji
	// is picked on both sides of the 180° line. Looked at in the light and the dark theme, wide.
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
			await expect(page.getByTestId('zone-map-credit')).toHaveText('Map: © OpenStreetMap contributors (ODbL)');

			// 8.5°W 52.7°N, County Limerick.
			const limerick = await at(page, -8.5, 52.7);
			await page.mouse.move(limerick.x, limerick.y);
			await expect(map.locator('[data-pointed-area="Europe/Dublin"]')).toHaveCount(1);
			await page.screenshot({ path: testInfo.outputPath(`zone-map-ireland-${theme}.png`) });
			await page.mouse.click(limerick.x, limerick.y);
			await expect(label).toHaveText(rowValue('UTC'));
			await expect(map.locator('[data-chosen-area="Europe/Dublin"]')).toHaveCount(1);
			const tzValue = async () => (await (await page.request.get('/api/settings')).json()).settings.find((s: { key: string }) => s.key === TZ_KEY).value;

			// Fiji: Vanua Levu's east end at 179.9°E 16.6°S (west of 180°), and Lakeba at 178.8°W 18.2°S (east of it).
			for (const [lon, lat] of [
				[179.9, -16.6],
				[-178.8, -18.2]
			]) {
				const p = await at(page, lon, lat);
				await page.mouse.move(p.x, p.y);
				await expect(map.locator('[data-pointed-area="Pacific/Fiji"]')).toHaveCount(1);
				await page.mouse.click(p.x, p.y);
				await expect(label).toHaveText(rowValue('UTC+12'));
				await expect(map.locator('[data-chosen-area="Pacific/Fiji"]')).toHaveCount(1);
				await row.getByRole('button', { name: 'Discard' }).click();
				await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			}
			await page.mouse.click(limerick.x, limerick.y);
			expect(await tzValue(), 'nothing is saved before Save').toBe(ZONE);
			await page.mouse.move(1, 1);
			await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-chosen-${theme}.png`) });
			await row.scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-row-${theme}.png`) });
			await row.getByRole('button', { name: 'Discard' }).click();
		});
	}

	// Task 191 (owner, 2026-11-27): "a display off what hops server thinks is the current ime in the cucrrent timezone - and
	// when hovering over zone in map what time it is in that zone". The row's value gives HOPS's time now in the chosen
	// zone; pointing at an hour shows HOPS's usual hover label by the pointer with the time there (both times where only
	// some of its places are on summer time); it goes when the pointer leaves the map. Light and dark, looked at.
	for (const theme of ['light', 'dark'] as const) {
		test(`${theme}: the row says HOPS's time now; pointing at UTC+1, UTC+2, UTC+10 and UTC+12 says the time there`, async ({ page }, testInfo) => {
			await setSetting(page, KEY, 'named');
			await page.setViewportSize({ width: 1280, height: 900 });
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.goto('/settings/global#time-zone');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const label = page.getByTestId('time-zone-label');
			await expect(label).toHaveText(rowValue('UTC-5'));
			// New York's own clock (summer time included), never the browser's (Auckland).
			await expectNow(() => label.textContent(), (ms) => `UTC-5 · ${hhmm(ms, offsetOf(ZONE, ms))} now`);
			const row = page.locator('.row', { has: label });
			await row.scrollIntoViewIfNeeded();
			await row.screenshot({ path: testInfo.outputPath(`zone-time-row-${theme}.png`) });

			const card = page.getByTestId('hover-card');
			await page.getByTestId('zone-map-frame').scrollIntoViewIfNeeded();
			await expect(card).toHaveCount(0);
			// France: UTC+1; Paris on summer time or not, Lagos never.
			const france = await at(page, 2.5, 46.5);
			await page.mouse.move(france.x, france.y);
			await expect(card).toBeVisible();
			const plusOne = (ms: number) =>
				`UTC+1 · ${hhmm(ms, 60)}${offsetOf('Europe/Paris', ms) === 120 ? ` (${hhmm(ms, 120)} where summer time is on)` : ''}`;
			await expectNow(() => card.textContent(), plusOne);
			// The label is by the pointer: just under it (or just over it), never covering it.
			const box = (await card.boundingBox())!;
			expect(Math.abs(box.y - france.y), 'the label beside the pointer').toBeLessThan(box.height + 40);
			expect(france.y < box.y || france.y > box.y + box.height, 'never over the pointer').toBe(true);
			await page.screenshot({ path: testInfo.outputPath(`zone-time-hover-utc+1-${theme}.png`) });
			// South Africa: UTC+2, at once (moving straight on), its time.
			const africa = await at(page, 25, -29);
			await page.mouse.move(africa.x, africa.y);
			await expect(card).toContainText(/^UTC\+2 · /);
			const got = ((await card.textContent()) ?? '').trim();
			const now = Date.now();
			expect([hhmm(now, 120), hhmm(now - 60_000, 120)]).toContain(got.slice('UTC+2 · '.length, 'UTC+2 · '.length + 5));
			await page.screenshot({ path: testInfo.outputPath(`zone-time-hover-utc+2-${theme}.png`) });
			const oneLine = (await card.boundingBox())!.height;
			// Eastern Australia: UTC+10; Sydney on summer time from October to April, Brisbane never.
			const australia = await at(page, 147, -30);
			await page.mouse.move(australia.x, australia.y);
			await expect(card).toContainText(/^UTC\+10 · /);
			await expectNow(
				() => card.textContent(),
				(ms) => `UTC+10 · ${hhmm(ms, 600)}${offsetOf('Australia/Sydney', ms) === 660 ? ` (${hhmm(ms, 660)} where summer time is on)` : ''}`
			);
			// Near the window's right edge: inside the window, and never squeezed by where it was before: one line, or as
			// wide as every hover label may be (22rem, rulebook 33) when its words need more.
			const tenBox = (await card.boundingBox())!;
			const cap = await page.evaluate(() => 22 * parseFloat(getComputedStyle(document.documentElement).fontSize));
			expect(tenBox.height <= oneLine + 1 || tenBox.width >= cap - 1, `one line, or ${cap} px wide (got ${tenBox.width} x ${tenBox.height})`).toBe(true);
			// Inside the part of the window the page is drawn in (the window less the scrollbar's room, which the page always
			// keeps: review 1, finding 1), 8 px to spare, so nothing of it is cut off under that room.
			const visible = await visibleWidth(page);
			expect(visible, 'this browser keeps room for the scrollbar (else the check proves nothing)').toBeLessThan(1280);
			expect(tenBox.x + tenBox.width, `inside the page (${visible} px wide)`).toBeLessThanOrEqual(visible - 8 + 0.5);
			await page.screenshot({ path: testInfo.outputPath(`zone-time-hover-utc+10-${theme}.png`) });
			// New Zealand: UTC+12, the hour at the map's right edge; its label held whole inside the page there too.
			const nz = await at(page, 174, -41);
			await page.mouse.move(nz.x, nz.y);
			await expect(card).toContainText(/^UTC\+12 · /);
			const twelveBox = (await card.boundingBox())!;
			expect(nz.x + twelveBox.width / 2, 'centred on the pointer it would run past the right edge').toBeGreaterThan(visible - 8);
			expect(twelveBox.height <= oneLine + 1 || twelveBox.width >= cap - 1, `one line, or ${cap} px wide (got ${twelveBox.width} x ${twelveBox.height})`).toBe(true);
			expect(twelveBox.x + twelveBox.width, `inside the page (${visible} px wide)`).toBeLessThanOrEqual(visible - 8 + 0.5);
			await page.screenshot({ path: testInfo.outputPath(`zone-time-hover-utc+12-${theme}.png`) });
			// Off the map: gone.
			await page.mouse.move(1, 1);
			await expect(card).toHaveCount(0);
		});
	}

	// Task 182 review: the row as an admin who never chose a zone sees it (following the computer HOPS runs on), at a
	// wide window, in the light and the dark theme: the label (one short line) beside the buttons.
	for (const theme of ['light', 'dark'] as const) {
		test(`${theme}: the row following the computer HOPS runs on, at a wide window`, async ({ page }, testInfo) => {
			await setSetting(page, TZ_KEY, '');
			await page.setViewportSize({ width: 1280, height: 800 });
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.goto('/settings/global#time-zone');
			await expect(page.locator('html')).toHaveAttribute('data-theme', theme);
			const label = page.getByTestId('time-zone-label');
			await expect(label).toHaveText(ANY_HOUR);
			await expect(page.getByTestId('time-zone-from-computer')).toBeVisible();
			await expect(page.getByTestId('zone-map-frame')).toBeVisible();
			const row = page.locator('.row', { has: label });
			expect((await label.boundingBox())!.height).toBeLessThan(40);
			await row.scrollIntoViewIfNeeded();
			await page.screenshot({ path: testInfo.outputPath(`zone-map-default-${theme}.png`) });
		});
	}

	// Owner, 2026-11-27 (review 2): "on narrow screens display a drop down picker of timezones rather than the image".
	for (const theme of ['light', 'dark'] as const) {
		test(`${theme}: at the 720 px editing minimum, the row's value is a drop-down of the hours, in place of the map`, async ({ page }) => {
			await page.setViewportSize({ width: 720, height: 900 });
			await page.addInitScript((t) => localStorage.setItem('hops_theme', t), theme);
			await page.goto('/settings/global#time-zone');
			const select = page.getByTestId('zone-map-select');
			await expect(select).toBeVisible();
			// The drop-down is the row's value (review 3, finding 1): no separate label saying the hour again.
			await expect(page.getByTestId('time-zone-label')).toHaveCount(0);
			const row = page.locator('.row', { has: select });
			// No map, no hour row (so no hour words to overlap), no credit; nothing to scroll sideways.
			await expect(page.getByTestId('zone-map-frame')).toHaveCount(0);
			await expect(page.getByTestId('zone-map-hours')).toHaveCount(0);
			await expect(page.getByTestId('zone-map-credit')).toHaveCount(0);
			expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
			await expect(select.locator('option:checked')).toHaveText('UTC-5');
			// Task 191: HOPS's time now in the chosen zone, right beside the drop-down, on its line.
			const now = page.getByTestId('time-zone-now');
			await expect(now).toHaveText(/^· \d{1,2}:\d{2}( [AP]M)? now$/);
			const sb = (await select.boundingBox())!;
			const nb = (await now.boundingBox())!;
			expect(nb.x, 'after the drop-down').toBeGreaterThan(sb.x + sb.width);
			expect(Math.abs(nb.y + nb.height / 2 - (sb.y + sb.height / 2)), 'on its line').toBeLessThan(4);
			await select.selectOption({ label: 'UTC+1' });
			await expect(select.locator('option:checked')).toHaveText('UTC+1');
			await expect(page.getByTestId('time-zone-said')).toHaveText('Time zone: UTC+1, with summer time');
			await expect(page.getByRole('checkbox', { name: 'Change the clock for summer time' })).toBeChecked();
			await row.scrollIntoViewIfNeeded();
			await page.screenshot({ path: test.info().outputPath(`zone-picker-720-${theme}.png`) });
			await row.getByRole('button', { name: 'Discard' }).click();
			await expect(select.locator('option:checked')).toHaveText('UTC-5');
		});
	}

	/** The hour words along the bottom and their cells' boxes. */
	async function hourBoxes(page: Page) {
		return page.getByTestId('zone-map-hours').evaluate((row) => {
			const out: { std: string; left: number; right: number; width: number; height: number; whole: boolean }[] = [];
			for (const cell of row.querySelectorAll(':scope > .hour')) {
				const c = cell.getBoundingClientRect();
				const text = [...cell.childNodes].find((n) => n.nodeType === Node.TEXT_NODE && n.textContent?.trim());
				if (!text) continue;
				const range = document.createRange();
				range.selectNodeContents(text);
				const r = range.getBoundingClientRect();
				out.push({ std: cell.getAttribute('data-std')!, left: r.left, right: r.right, width: c.width, height: c.height, whole: Number(cell.getAttribute('data-std')) !== 720 });
			}
			return out;
		});
	}
	/** Every hour word readable on its own (none overlaps the next), every whole cell at least 24 px wide and tall, and
	 *  +12, +13 and +14 (written above the row) at least 24 px each way, +12's inside the row. */
	async function expectReadableRow(page: Page) {
		const boxes = await hourBoxes(page);
		expect(boxes.length).toBeGreaterThanOrEqual(23);
		for (let i = 1; i < boxes.length; i++) expect(boxes[i].left, `${boxes[i - 1].std} and ${boxes[i].std} overlap`).toBeGreaterThanOrEqual(boxes[i - 1].right);
		for (const b of boxes.filter((x) => x.whole)) {
			expect(b.width, `${b.std} wide`).toBeGreaterThanOrEqual(24);
			expect(b.height, `${b.std} tall`).toBeGreaterThanOrEqual(24);
		}
		const row = (await page.getByTestId('zone-map-hours').boundingBox())!;
		for (const std of ['780', '840', '720']) {
			const b = (await page.getByTestId('zone-map-hours').locator(`.above[data-std="${std}"]`).boundingBox())!;
			expect(b.width, `${std} wide`).toBeGreaterThanOrEqual(24);
			expect(b.height, `${std} tall`).toBeGreaterThanOrEqual(24);
			expect(b.x + b.width, `${std} inside the row`).toBeLessThanOrEqual(row.x + row.width + 0.5);
			expect(b.x).toBeGreaterThanOrEqual(row.x - 0.5);
		}
	}

	test('wide (1280 px): the map, its hour words readable, every cell and +12, +13, +14 at least 24 px', async ({ page }) => {
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/settings/global#time-zone');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		await expect(page.getByTestId('zone-map-select')).toHaveCount(0);
		await expectReadableRow(page);
	});

	// Owner, 2026-11-27 (review 3, finding 7): "Map from about 1000 px … 1024 px laptops see the map. Labels still never overlap."
	test('a 1024 px window at the usual text size shows the map, its hour words readable', async ({ page }) => {
		await page.addInitScript(() => localStorage.setItem('hops_theme', 'light'));
		await page.setViewportSize({ width: 1024, height: 900 });
		await page.goto('/settings/global#time-zone');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		await expect(page.getByTestId('zone-map-select')).toHaveCount(0);
		await expectReadableRow(page);
		await page.getByTestId('time-zone-label').scrollIntoViewIfNeeded();
		await page.screenshot({ path: test.info().outputPath('zone-map-1024-light.png') });
	});

	// Branch review W7: the switch point measures the hour words in the font they are drawn in (the hour cells'), not a
	// copy of its size: with the hour words' size token made bigger, the width each cell needs follows the words drawn.
	test('the switch point measures the hour words in their own font: a bigger --font-tiny, a bigger need', async ({ page }) => {
		await page.setViewportSize({ width: 1920, height: 900 });
		await page.goto('/settings/global#time-zone');
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		await page.evaluate(() => document.documentElement.style.setProperty('--font-tiny', '1.25rem'));
		// A new width makes the map measure again (it measures when its box changes size).
		await page.setViewportSize({ width: 1900, height: 900 });
		await expect(page.getByTestId('zone-map-frame')).toBeVisible();
		const boxes = await hourBoxes(page);
		const widest = Math.max(...boxes.map((b) => b.right - b.left));
		// The words drawn are the bigger size (so the test changed what it means to change).
		expect(widest, 'the widest hour word drawn, px').toBeGreaterThan(35);
		const need = Number(await page.getByTestId('zone-map').getAttribute('data-cell-need'));
		// The need is the widest word plus 1 px, rounded up (measured by canvas there, by the page here: within 1 px).
		expect(Math.abs(need - Math.ceil(widest + 1)), `need ${need} px for words up to ${widest} px wide`).toBeLessThanOrEqual(1);
		await expectReadableRow(page);
	});

	// Review 3, finding 6: at the switch point, just wide enough shows the map (readable), just too narrow the drop-down.
	test('the switch: a window just wide enough for the hour words shows the map; just narrower, the drop-down', async ({ page }) => {
		// Measured at 1000 px: under 1024 px the settings page lays out narrower margins, so the map's share of the
		// window differs above and below that width.
		await page.setViewportSize({ width: 1000, height: 900 });
		await page.goto('/settings/global#time-zone');
		const frame = page.getByTestId('zone-map-frame');
		await expect(frame).toBeVisible();
		const need = Number(await page.getByTestId('zone-map').getAttribute('data-cell-need'));
		expect(need).toBeGreaterThanOrEqual(24);
		const offset = 1000 - (await frame.boundingBox())!.width;
		const at = Math.ceil(need * 24 + offset) + 2;
		await page.setViewportSize({ width: at, height: 900 });
		await expect(frame).toBeVisible();
		await expectReadableRow(page);
		await page.setViewportSize({ width: at - 6, height: 900 });
		await expect(page.getByTestId('zone-map-select')).toBeVisible();
		await expect(page.getByTestId('zone-map-frame')).toHaveCount(0);
	});
});
