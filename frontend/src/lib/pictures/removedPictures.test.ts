import { describe, it, expect } from 'vitest';
import { eventWords, summaryLine, placesOf, removedText, removedCsv, removedFileName } from './removedPictures';
import type { RemovedRecord } from '$lib/utils/api';

// Task 195: the list of pictures HOPS removed, its words and its downloads (UTC with a Z, tenet 13).
const rec: RemovedRecord = {
	id: 3,
	at: '2026-11-27T14:02:00Z',
	event: 'import',
	file: 'home.json',
	copiedIcons: 2,
	copiedBackgrounds: 0,
	removed: 2,
	rows: [
		{
			address: 'https://192.0.2.10/logo.png',
			why: "The site said this picture isn't there",
			reason: 'missing',
			picture: 'icon',
			iconUses: [{ kind: 'tile', id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tb', tab: 'Media' }]
		},
		{
			address: '=HYPERLINK("x")',
			why: 'Couldn\'t reach the site, "really"',
			reason: 'unreached',
			picture: 'background',
			backgroundUses: [{ kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' }]
		}
	]
};

describe('removed pictures', () => {
	it('names what brought each pass', () => {
		expect(eventWords(rec)).toBe('When "home.json" was imported');
		expect(eventWords({ event: 'upgrade' })).toBe('When HOPS was updated');
		expect(eventWords({ event: 'restore' })).toBe('When a backup was restored');
		expect(eventWords({ event: 'check' })).toBe('With Remove them in Check database');
	});

	it('says what was copied in and where it went, and what was removed; a capped list says so', () => {
		expect(summaryLine(rec)).toBe('Copied 2 pictures into HOPS, to Uploads in Settings › Icons. Removed 2 pictures.');
		expect(summaryLine({ ...rec, copiedIcons: 1, copiedBackgrounds: 1 })).toBe(
			'Copied 2 pictures into HOPS, to Uploads in Settings › Icons and Uploads in Settings › Backgrounds. Removed 2 pictures.'
		);
		expect(summaryLine(rec)).not.toContain('Your icons');
		expect(summaryLine({ ...rec, copiedIcons: 0, removed: 2500 })).toBe('Removed 2,500 pictures. The first 2 are listed here; HOPS lists at most that many for one pass.');
	});

	it('a Discovery result\'s saved icon: Locate opens its scan', () => {
		const p = placesOf({ address: 'x', picture: 'icon', iconUses: [{ kind: 'discovery-result' as never, id: 'r1', name: 'My PVE', dashboardId: 'scan-1', dashboard: '' }] });
		expect(p[0]).toMatchObject({ kind: 'discovery-result', name: 'My PVE', settingsHref: '/settings/discovery/scan-1' });
	});

	it('places: the shared ones, and a removed library picture plainly', () => {
		expect(placesOf(rec.rows[0]).map((p) => [p.name, p.path])).toEqual([['Plex', 'Home › Media']]);
		const lib = placesOf({ address: 'x', picture: 'icon', iconUses: [{ kind: 'icon-library' as never, id: '7', name: 'Old', dashboardId: '', dashboard: '' }] });
		expect(lib[0]).toMatchObject({ kind: 'icon-library', name: 'Old', path: 'One of Your icons (removed from Settings › Icons)' });
	});

	it("the new tables' lists: each place named as it was then, with no Locate", () => {
		const p = placesOf({ address: 'x', picture: 'icon', uses: [{ dashboard: 'Home', place: 'the tile "Router" on the "Main" tab' }, { place: 'Your icons › "Old"' }] });
		expect(p.map((x) => [x.name, x.path])).toEqual([
			['The tile "Router" on the "Main" tab', 'On the dashboard "Home", named as it was then'],
			['Your icons › "Old"', 'Named as it was then']
		]);
		expect(p.some((x) => x.locate || x.tile || x.settingsHref || x.dashboardPath !== undefined)).toBe(false);
	});

	it('the text file: when (UTC, Z), why and where for each', () => {
		const t = removedText([rec], '2026-11-27T15:00:00Z');
		expect(t).toContain('Fetched at 2026-11-27T15:00:00Z (UTC)');
		expect(t).toContain('When "home.json" was imported, 2026-11-27T14:02:00Z (UTC)');
		expect(t).toContain('1. Icon: https://192.0.2.10/logo.png');
		expect(t).toContain("   Why: The site said this picture isn't there");
		expect(t).toContain('   Where it was used: "Plex" (Home › Media)');
		expect(t).toContain("It shows HOPS's plain icon now.");
		expect(removedText([], 'X')).toContain('No removed pictures.');
	});

	it('the CSV: the same rows, quoted safely, a formula never run by a spreadsheet', () => {
		const lines = removedCsv([rec]).trimEnd().split('\r\n');
		expect(lines[0]).toBe('When (UTC),What happened,Picture,Address,Why,Where it was used');
		expect(lines).toHaveLength(3);
		expect(lines[1]).toBe(`2026-11-27T14:02:00Z,"When ""home.json"" was imported",Icon,https://192.0.2.10/logo.png,The site said this picture isn't there,"""Plex"" (Home › Media)"`);
		expect(lines[2]).toContain(`"'=HYPERLINK(""x"")"`);
		expect(lines[2]).toContain('"Couldn\'t reach the site, ""really"""');
	});

	it('file names follow the one download rule', () => {
		const now = new Date(Date.UTC(2026, 10, 27, 12));
		expect(removedFileName('txt', now)).toBe('hops-removed-pictures-2026-11-27.txt');
		expect(removedFileName('csv', now)).toBe('hops-removed-pictures-2026-11-27.csv');
	});
});
