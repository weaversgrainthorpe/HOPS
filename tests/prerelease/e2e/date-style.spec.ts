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
		const input = page.locator(`[id="setting-${TZ_KEY}"]`);
		await expect(input).toHaveValue('Asia/Tokyo');
		await expect(page.getByTestId('time-zone-from-computer')).toHaveCount(0);
	});
});
