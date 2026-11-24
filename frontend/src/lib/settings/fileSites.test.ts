import { describe, it, expect } from 'vitest';
import { progressText, fileAccounting, fileFoundText, behindNote, rowPaths, isPathWordRow, deleteScanQuestion, uploadLines, sameSiteNote, maybeSameNote, maybeSameIsTile, fileWarningLines, FILE_CADDY_UNREADABLE, FILE_JSON_UNREADABLE } from './fileSites';
import type { FileCheckNotes, FileCheckSummary } from '$lib/utils/api';

const check = (done: number, total: number) => ({ intensity: 'file', cidr: 'from-file', progressDone: done, progressTotal: total });
const scan = (done: number, total: number) => ({ intensity: 'light', cidr: '10.0.0.0/24', progressDone: done, progressTotal: total });

describe('progressText: every count is true (Task 106 fix round 1, I3)', () => {
  it('a file check says what it counts, one thing at a time', () => {
    expect(progressText(check(8, 20), 'Looking up 20 names…', 'names')).toBe('Looking up names to see which are yours: 8 of 20.');
    expect(progressText(check(3, 12), 'Checking 12 addresses from your file…', 'addresses')).toBe('Checked 3 of 12 addresses.');
    expect(progressText(check(1, 1), '', 'addresses')).toBe('Checked 1 of 1 address.');
  });
  it('before it counts anything, the phase or "Starting the check…"', () => {
    expect(progressText(check(0, 0), 'Looking up 3 names…')).toBe('Looking up 3 names…');
    expect(progressText(check(0, 0))).toBe('Starting the check…');
  });
  it('a network scan: the addresses scanned, then the phase', () => {
    expect(progressText(scan(12, 254), 'Probing')).toBe('Scanned 12 of 254 addresses in 10.0.0.0/24. Probing');
  });
});


const SUMMARY: FileCheckSummary = {
	scanId: 'c1', found: 13, rows: 2, otherPaths: 2, behindProxy: 1, public: 3, lookupFailed: 1,
	noAnswer: 1, notPage: 1, notChecked: 0, notRead: 2, pathsFound: 1
};

describe('a file check: every address of the file is in one place (Task 142)', () => {
	const notes: FileCheckNotes = {
		summary: SUMMARY,
		groups: { public: { total: 2, items: [{ address: 'public.example.com' }, { address: '203.0.113.9' }] } }
	};
	it('the rows (those already on your dashboards among them: Task 146), then each group: they add up to what was found', () => {
		const acc = fileAccounting(notes, 2)!;
		expect(acc.found).toBe(13);
		expect(acc.addsUp).toBe(true);
		expect(acc.lines.map((l) => [l.key, l.n])).toEqual([
			['rows', 2], ['other-path', 2], ['behind', 1], ['public', 3], ['lookup', 1],
			['no-answer', 1], ['not-page', 1], ['not-read', 2]
		]);
		expect(acc.lines.reduce((t, l) => t + l.n, 0)).toBe(13);
		// A group carries its list (public sites by host name only).
		expect(acc.lines.find((l) => l.key === 'public')?.group?.items.map((e) => e.address)).toEqual(['public.example.com', '203.0.113.9']);
		expect(acc.lines.find((l) => l.key === 'rows')?.label).toBe('are sites in the list below');
		expect(fileAccounting(notes, 1)!.lines[0].label).toBe('is a site in the list below');
	});
	it("counts that don't add up are said, never hidden", () => {
		expect(fileAccounting(notes, 1)!.addsUp).toBe(false);
	});
	it('no counts yet (the check is running or never ended): nothing to show', () => {
		expect(fileAccounting({}, 0)).toBeNull();
		expect(fileAccounting(null, 0)).toBeNull();
	});
	it('the lead says how many the file had', () => {
		expect(fileFoundText(13)).toBe('Your file had 13 addresses. Each one is in one place below.');
		expect(fileFoundText(1)).toBe('Your file had 1 address. Each one is in one place below.');
	});
});

describe("a file check's rows", () => {
	const row = (fp: Record<string, unknown>) => ({ rawFingerprint: fp });
	it('a name behind a reverse proxy says the address it forwards to', () => {
		expect(behindNote(row({ behind: ['192.0.2.10:8003'] }))).toBe('behind your proxy: 192.0.2.10:8003');
		expect(behindNote(row({}))).toBe('');
	});
	it("a site's other paths are offered; a path-word find is marked", () => {
		expect(rowPaths(row({ paths: ['https://grafana.lan/d/a', 3] }))).toEqual(['https://grafana.lan/d/a']);
		expect(rowPaths(row({}))).toEqual([]);
		expect(isPathWordRow(row({ pathWord: true }))).toBe(true);
		expect(isPathWordRow(row({}))).toBe(false);
	});
	it('deleting a check says what goes with it, and nothing about remembered addresses', () => {
		const q = deleteScanQuestion({ intensity: 'file', cidr: 'from-file' }, '20 Nov 2026');
		expect(q.message).not.toMatch(/remember/i);
		expect(q.message).toContain("where each address of your file went");
	});
	it('an upload that started no check says what it found, then why', () => {
		expect(uploadLines({ found: 2, nmapOther: 0, notRead: 0, nmapSkipped: 0, nmapUnreadable: false, scanId: null, scanBusy: true, messages: ['A network scan is running.'] }))
			.toEqual(['Found 2 addresses in the file.', 'A network scan is running.']);
	});
});

describe('Task 160: a name and an address that show the same app', () => {
	const row = (fp: Record<string, unknown>) => ({ rawFingerprint: fp });
	it("a name's row says the address folded into it", () => {
		expect(sameSiteNote(row({ sameSite: ['192.0.2.10:8006'] }))).toBe('same site as 192.0.2.10:8006 in your file');
		expect(sameSiteNote(row({}))).toBe('');
	});
	it('an address that may be the same site says each name, capped with how many more', () => {
		expect(maybeSameNote(row({ maybeSame: ['https://pve.example.com:8006/'] }))).toBe('may be the same site as pve.example.com:8006');
		expect(maybeSameNote(row({ maybeSame: ['https://a.example.com/', 'https://b.example.com/', 'https://c.example.com/'] })))
			.toBe('may be the same site as a.example.com, b.example.com or c.example.com');
		expect(maybeSameNote(row({ maybeSame: ['https://a.example.com/', 'https://b.example.com/'], maybeSameMore: 3 })))
			.toBe('may be the same site as a.example.com, b.example.com or 3 more');
		expect(maybeSameNote(row({}))).toBe('');
	});
	it("isn't ticked for you when a name it may be is already a tile (as Already a tile rows)", () => {
		const name = { suggestedUrl: 'https://pve.example.com/', rawFingerprint: {} };
		const addr = { suggestedUrl: 'https://192.0.2.10:8006/', rawFingerprint: { maybeSame: ['https://pve.example.com/'] } };
		const plain = { suggestedUrl: 'https://192.0.2.11/', rawFingerprint: {} };
		const rows = [name, addr, plain];
		expect(maybeSameIsTile(addr, rows, (r) => r === name)).toBe(true);
		expect(maybeSameIsTile(addr, rows, () => false)).toBe(false);
		expect(maybeSameIsTile(plain, rows, () => true)).toBe(false);
	});
	it('a check that linked no name to its address says a site may be listed twice; otherwise nothing', () => {
		const line = "HOPS couldn't tell which name goes to which address in this file, so a site may be listed twice: once by name and once by address.";
		expect(fileWarningLines({ summary: { ...SUMMARY, noLink: true } })).toEqual([line]);
		expect(fileWarningLines({ summary: SUMMARY })).toEqual([]);
	});
	it('a check that linked some but left others says how many, never silent', () => {
		expect(fileWarningLines({ summary: { ...SUMMARY, unlinked: 7 } })).toEqual([
			"HOPS couldn't tell which name goes to which address for 7 of the sites in this file, so some may be listed twice: once by name and once by address."
		]);
	});
	it('the same-site group is counted, and the groups still add up', () => {
		const acc = fileAccounting({ summary: { ...SUMMARY, found: 14, sameSite: 1 } }, 2)!;
		expect(acc.addsUp).toBe(true);
		expect(acc.lines.find((l) => l.key === 'same-site')?.label).toBe('Same site as a name in your file');
	});
});

describe('fileWarningLines: what a proxy file held that HOPS could not use is said (Task 159 follow-up)', () => {
	const up = { found: 4, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false };
	it('a broken JSON file: Caddy only when it is shaped like Caddy, in the upload answer\'s words', () => {
		expect(fileWarningLines({ upload: { ...up, caddyUnreadable: true } })).toEqual([FILE_CADDY_UNREADABLE]);
		expect(fileWarningLines({ upload: { ...up, jsonUnreadable: true } })).toEqual([FILE_JSON_UNREADABLE]);
		expect(FILE_JSON_UNREADABLE).not.toContain('Caddy');
	});
	it('container names, localhost, names past the limit and routes nested too deep are counted', () => {
		expect(fileWarningLines({ upload: { ...up, proxyLocal: 1, proxyNotPaired: 1, caddyTooDeep: 1 } })).toEqual([
			"1 of the addresses your proxy forwards to is a container name or this machine (localhost), which HOPS can't check from here.",
			'1 name or address in your proxy settings was past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"1 route in your Caddy config is nested more than 32 deep, so HOPS didn't read it."
		]);
		expect(fileWarningLines({ upload: { ...up, proxyLocal: 3, proxyNotPaired: 1200, caddyTooDeep: 2 } })).toEqual([
			"3 of the addresses your proxy forwards to are container names or this machine (localhost), which HOPS can't check from here.",
			'1,200 names or addresses in your proxy settings were past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"2 routes in your Caddy config are nested more than 32 deep, so HOPS didn't read them."
		]);
	});
});
