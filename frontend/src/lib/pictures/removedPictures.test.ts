import { describe, it, expect, afterEach } from 'vitest';
import { eventWords, summaryLine, afterRemoval, placesOf, removedText, removedCsv, removedFileName } from './removedPictures';
import type { RemovedRecord } from '#lib/utils/api.ts';
import { setHopsTimeZone } from '#lib/utils/dateTime.ts';

// Task 195: the list of pictures HOPS removed, its words and its downloads (times in the HOPS time zone, written as
// the downloaded log writes them, tenet 13; Task 8.63, owner 2026-12-29).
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
			uses: [{ dashboard: 'Home', place: 'tab "Media" › tile "Plex"', now: { kind: 'tile', id: 't1', name: 'Plex', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 'tb', tab: 'Media' } }]
		},
		{
			address: '=HYPERLINK("x")',
			why: 'Couldn\'t reach the site, "really"',
			reason: 'unreached',
			picture: 'background',
			uses: [{ dashboard: 'Home', place: 'the dashboard', now: { kind: 'dashboard', id: 'd1', name: 'Home', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' } }]
		}
	]
};

describe('removed pictures', () => {
	afterEach(() => setHopsTimeZone('UTC'));

	it('names what brought each pass', () => {
		expect(eventWords(rec)).toBe('When "home.json" was imported');
		expect(eventWords({ event: 'upgrade' })).toBe('When HOPS was updated');
		expect(eventWords({ event: 'restore' })).toBe('When a backup was restored');
	});

	it("says it doesn't know why for an event it doesn't know, never a reason that may be wrong", () => {
		const odd = { event: 'something-new' } as unknown as Pick<RemovedRecord, 'event' | 'file'>;
		// Worded as its siblings are ("When HOPS was updated"), read before the list's time and before "HOPS removed these pictures" (w312b).
		expect(eventWords(odd)).toBe("When HOPS did something this list doesn't name");
		expect(eventWords(odd)).not.toContain('updated');
	});

	it('says what was copied in and where it went, and what was removed; a capped list says so', () => {
		expect(summaryLine(rec)).toBe('Copied 2 pictures into HOPS, to Uploads in Settings › Icons. Removed 2 pictures.');
		expect(summaryLine({ ...rec, copiedIcons: 1, copiedBackgrounds: 1 })).toBe(
			'Copied 2 pictures into HOPS, to Uploads in Settings › Icons and Uploads in Settings › Backgrounds. Removed 2 pictures.'
		);
		expect(summaryLine(rec)).not.toContain('Your icons');
		expect(summaryLine({ ...rec, copiedIcons: 0, removed: 2500 })).toBe('Removed 2,500 pictures. The first 2 are listed here; HOPS lists at most that many for one pass.');
	});

	// Task 6.1, R5-2: with no icon chosen a tile shows the plain icon, and a folder, tab or category none. Task 9.39
	// (A39-3): said as what the removal did; the list can't know what a place shows today (another may be chosen since).
	it('says what the removal left its places with, by what they are, never what they show today', () => {
		const at = (kind: string) => ({ place: 'x', now: { kind, id: 'x', name: 'X', dashboardId: 'd1', dashboard: 'Home' } });
		const both = "Tiles that used it got HOPS's plain icon, and anything else that did was left with no icon.";
		const icon = (uses: { place: string }[]) => afterRemoval({ address: 'x', picture: 'icon', uses });
		expect(icon([at('folder'), at('tab')])).toBe('What used it was left with no icon.');
		expect(icon([at('icon-category')])).toBe('What used it was left with no icon.');
		expect(icon([at('tile')])).toBe(both);
		expect(icon([at('folder'), { place: 'the tile "Router" on the "Main" tab' }])).toBe(both);
		expect(icon([])).toBe(both);
		expect(afterRemoval({ address: 'x', picture: 'background', uses: [at('tab')] })).toBe(
			"What's behind it showed instead; a slideshow went on with its other backgrounds."
		);
	});

	it('places: the shared ones, from where it was used', () => {
		expect(placesOf(rec.rows[0]).map((p) => [p.name, p.path])).toEqual([['Plex', 'Home › Media']]);
		expect(placesOf(rec.rows[1]).map((p) => [p.name, p.path])).toEqual([['Home', 'Dashboard']]);
	});

	// Owner, 2026-12-10: the list keeps Locate (and Edit… on a tile) for every place still there,
	// by today's names; a place since deleted is named as it was then. (This test asserted no Locate before the ruling.)
	it("the new tables' lists: a place still there has Locate by today's names; one since deleted is named as it was then", () => {
		const tile = { kind: 'tile', id: 'e1', name: 'Router', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 't1', tab: 'Main', folderIds: ['g1'], folders: ['Full'] };
		const p = placesOf({
			address: 'x',
			picture: 'icon',
			uses: [
				{ dashboard: 'Home', place: 'tab "Main" › folder "Full" › tile "Plex"', now: tile },
				{ dashboard: 'Home', place: 'tab "Main" › folder "Full" › tile "Plex"', now: tile },
				{ dashboard: 'Home', place: 'the tile "Router" on the "Main" tab' },
				{ place: 'Your icons › "Old"' },
				{ place: 'the icon category "Mine"', now: { kind: 'icon-category', id: 'yours:7', name: 'Mine', dashboardId: '', dashboard: '' } }
			]
		});
		expect(p.map((x) => [x.name, x.path])).toEqual([
			['Router', 'Home › Main › Full'],
			['The tile "Router" on the "Main" tab', 'On the dashboard "Home", named as it was then'],
			['Your icons › "Old"', 'Named as it was then'],
			['Mine', 'Icon category in Settings › Icons']
		]);
		expect(p[0].tile).toMatchObject({ id: 'e1', dashboardPath: '/home', tabId: 't1', folderIds: ['g1'] });
		expect(p[3].settingsHref).toContain('category=yours%3A7');
		for (const gone of [p[1], p[2]]) expect(gone.locate || gone.tile || gone.settingsHref || gone.dashboardPath !== undefined).toBeFalsy();

		const bg = placesOf({
			address: 'y',
			picture: 'background',
			uses: [{ dashboard: 'Home', place: 'tab "Main" › background', now: { kind: 'tab', id: 't1', name: 'Main', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home', tabId: 't1', tab: 'Main' } }]
		});
		expect(bg[0]).toMatchObject({ name: 'Home › Main', path: 'Tab', locate: { kind: 'tab', id: 't1' }, background: { kind: 'tab', id: 't1' } });
	});

	it('the text file: when, why and where for each', () => {
		const t = removedText([rec], '2026-11-27T15:00:00Z');
		expect(t).toContain('Fetched at 2026-11-27T15:00:00.000+00:00.');
		expect(t.split('\n')).toContain('When "home.json" was imported, 2026-11-27T14:02:00.000+00:00');
		expect(t).not.toContain('(UTC)');
		expect(t).toContain('1. Icon: https://192.0.2.10/logo.png');
		expect(t).toContain("   Why: The site said this picture isn't there");
		expect(t).toContain('   Where it was used: "Plex" (Home › Media)');
		expect(t).toContain("   Tiles that used it got HOPS's plain icon, and anything else that did was left with no icon.");
		expect(removedText([], 'X')).toContain('No removed pictures.');
	});

	// Task 9.39 (A39-2): a picture file of the admin's own that is gone or damaged is listed too; no other site was asked.
	it("the text file's heading never says HOPS couldn't copy them in: some were the admin's own", () => {
		expect(removedText([rec], 'X').split('\n')[0]).toBe("HOPS: pictures that couldn't be kept. Fetched at X.");
	});

	// Task 9.39 (A39-14): a deleted place's name holds its own quotes.
	it('a place deleted since is named without quotes round quotes, in both files', () => {
		const gone = { ...rec, rows: [{ ...rec.rows[0], uses: [{ dashboard: 'Home', place: 'tab "Main" › tile "Plex"' }] }] };
		expect(removedText([gone], 'X')).toContain('   Where it was used: Tab "Main" › tile "Plex" (On the dashboard "Home", named as it was then)\n');
		expect(removedCsv([gone])).toContain('"Tab ""Main"" › tile ""Plex"" (On the dashboard ""Home"", named as it was then)"');
	});

	it('the CSV: the same rows, quoted safely, a formula never run by a spreadsheet', () => {
		const lines = removedCsv([rec]).trimEnd().split('\r\n');
		expect(lines[0]).toBe('When,What happened,Picture,Address,Why,Where it was used');
		expect(lines).toHaveLength(3);
		expect(lines[1]).toBe(`2026-11-27T14:02:00.000+00:00,"When ""home.json"" was imported",Icon,https://192.0.2.10/logo.png,The site said this picture isn't there,"""Plex"" (Home › Media)"`);
		expect(lines[2]).toContain(`"'=HYPERLINK(""x"")"`);
		expect(lines[2]).toContain('"Couldn\'t reach the site, ""really"""');
	});

	// Task 8.63: near midnight the day is the HOPS time zone's, in both files; a damaged list's time too.
	it('both files give every time in the HOPS time zone, with its offset, and the day it is there', () => {
		const late = { ...rec, at: '2026-11-27T23:30:00Z' };
		const damaged = { ...rec, id: 4, at: '2026-07-01T03:15:00Z', damaged: true };
		setHopsTimeZone('Asia/Kolkata');
		const t = removedText([late, damaged], '2026-11-27T23:45:00Z').split('\n');
		expect(t[0]).toBe("HOPS: pictures that couldn't be kept. Fetched at 2026-11-28T05:15:00.000+05:30.");
		expect(t).toContain('When "home.json" was imported, 2026-11-28T05:00:00.000+05:30');
		setHopsTimeZone('America/New_York');
		const again = removedText([damaged], '2026-11-28T00:30:00Z').split('\n');
		expect(again[0]).toContain('Fetched at 2026-11-27T19:30:00.000-05:00.');
		expect(again).toContain('When "home.json" was imported, 2026-06-30T23:15:00.000-04:00');
		const csv = removedCsv([{ ...rec, at: '2026-11-28T00:30:00Z' }, damaged]).trimEnd().split('\r\n');
		expect(csv.map((l) => l.split(',')[0])).toEqual(['When', '2026-11-27T19:30:00.000-05:00', '2026-11-27T19:30:00.000-05:00', '2026-06-30T23:15:00.000-04:00']);
	});

	it("a time that can't be read is written as HOPS sent it, never as another time", () => {
		expect(removedText([{ ...rec, at: 'not a time' }], 'X')).toContain('Fetched at X.');
		expect(removedText([{ ...rec, at: 'not a time' }], 'X').split('\n')).toContain('When "home.json" was imported, not a time');
		expect(removedCsv([{ ...rec, at: 'not a time' }]).split('\r\n')[1]).toMatch(/^not a time,/);
	});

	it('file names follow the one download rule', () => {
		const now = new Date(Date.UTC(2026, 10, 27, 12));
		expect(removedFileName('txt', now)).toBe('hops-removed-pictures-2026-11-27.txt');
		expect(removedFileName('csv', now)).toBe('hops-removed-pictures-2026-11-27.csv');
	});
});
