import { describe, it, expect } from 'vitest';
import { proxyCountLines, progressText, fileAccounting, fileFoundText, behindNote, rowPaths, isPathWordRow, deleteScanQuestion, uploadLines, uploadNeedsCare, fileWarningLines, FILE_CADDY_UNREADABLE, FILE_JSON_UNREADABLE, FILE_NPM_UNREADABLE, FILE_CADDY_NO_SITES, NMAP_UNREADABLE, groupListedText, warningsNotKeptText } from './fileSites';
import type { FileCheckNotes, FileCheckSummary, FileCheckAnswer, LatestScan } from '$lib/utils/api';
import type { FileFacts } from '$lib/generated/wire';

// POST /api/discovery/scan/file's answer (phase 3.7b): what the file held, and the check it started (absent when none
// started, or one started that HOPS couldn't show), with the server's sentences.
const facts = (over: Partial<FileFacts> = {}): FileFacts => ({
	found: 0, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, caddyUnreadable: false, jsonUnreadable: false,
	proxyLocal: 0, proxyNotPaired: 0, proxyNoAddress: 0, proxyTooDeep: 0, ...over
});
const STARTED = { state: 'running' } as LatestScan;
const answer = (over: Partial<FileFacts>, rest: { started?: boolean; messages?: string[] } = {}): FileCheckAnswer => ({
	upload: facts(over), messages: rest.messages ?? [], ...(rest.started ? { scan: STARTED } : {})
});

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
		const q = deleteScanQuestion({ intensity: 'file' }, '20 Nov 2026', 'from-file');
		expect(q.message).not.toMatch(/remember/i);
		expect(q.message).toContain("where each address of your file went");
	});
	it('the latest scan asks the same question, a check or a scan by its source', () => {
		expect(deleteScanQuestion({ source: 'file' }, '20 Nov 2026', '').title).toBe('Delete the check from 20 Nov 2026?');
		expect(deleteScanQuestion({ source: 'network' }, '20 Nov 2026', '192.0.2.0/24').title).toBe('Delete the scan of 192.0.2.0/24?');
	});
	it('an upload whose check HOPS could not show says what it found, then why', () => {
		const why = "HOPS is checking the addresses in your file, but couldn't load the check to show it here.";
		expect(uploadLines(answer({ found: 2 }, { messages: [why] }))).toEqual(['Found 2 addresses in the file.', why]);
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
		expect(fileWarningLines({ upload: { ...up, proxyLocal: 1, proxyNotPaired: 1, proxyTooDeep: 1 } })).toEqual([
			"1 of the addresses your proxy forwards to is a container name or the proxy's own machine (like localhost or 127.0.0.1), which HOPS can't check from here.",
			'1 name or address in your proxy settings was past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"1 part of your proxy settings is nested more than 32 deep, so HOPS didn't read it."
		]);
		expect(fileWarningLines({ upload: { ...up, proxyLocal: 3, proxyNotPaired: 1200, proxyTooDeep: 2 } })).toEqual([
			"3 of the addresses your proxy forwards to are container names or the proxy's own machine (like localhost or 127.0.0.1), which HOPS can't check from here.",
			'1,200 names or addresses in your proxy settings were past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"2 parts of your proxy settings are nested more than 32 deep, so HOPS didn't read them."
		]);
	});
});

describe("Task 164: a recognised proxy file that matched fewer names than it has says so; an upload that starts no check says the counts", () => {
	const up = { found: 0, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false };
	it('names not matched to an address are counted, in one wording', () => {
		expect(proxyCountLines({ proxyNoAddress: 1 })).toEqual([
			"HOPS couldn't match 1 name in your proxy settings to an address it forwards to (a container name, the proxy's own machine, or something HOPS can't read), so HOPS uses its name only."
		]);
		expect(proxyCountLines({ proxyNoAddress: 3 })[0]).toBe(
			"HOPS couldn't match 3 names in your proxy settings to an address they forward to (a container name, the proxy's own machine, or something HOPS can't read), so HOPS uses their names only."
		);
		expect(fileWarningLines({ upload: { ...up, found: 2, proxyNoAddress: 3 } })).toEqual(proxyCountLines({ proxyNoAddress: 3 }));
		expect(proxyCountLines({})).toEqual([]);
	});
	it("an upload that starts no check shows each count beside \"No addresses found\", in the results page's words", () => {
		const u = answer({ proxyLocal: 2 }, { messages: ['No addresses found in this file.'] });
		expect(uploadLines(u)).toEqual(['No addresses found in this file.', ...proxyCountLines({ proxyLocal: 2 })]);
		expect(uploadLines(u)[1]).toBe(fileWarningLines({ upload: { ...up, proxyLocal: 2 } })[0]);
		// A started check says them on its results page instead.
		expect(uploadLines(answer({ found: 1, proxyLocal: 2 }, { started: true }))).toEqual(['Found 1 address in the file.']);
		// Another check running is a refusal now (the page's alert, in the server's words), never this list.
	});
});

describe('Task 161: nothing a file held is left unsaid', () => {
	const up = { found: 0, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false };
	it('an upload that starts no check says what its nmap file held, and that it could not be read as nmap (H3)', () => {
		const u = answer({ nmapOther: 40, nmapSkipped: 3 }, { messages: ['No addresses found in this file.'] });
		expect(uploadLines(u)).toEqual([
			'No addresses found in this file.',
			"40 other services in it aren't web pages, so they weren't checked.",
			"3 machines in the nmap file have no address HOPS can use, so they weren't checked."
		]);
		expect(uploadLines(answer({ nmapUnreadable: true }, { messages: ['No addresses found in this file.'] }))).toEqual(['No addresses found in this file.', NMAP_UNREADABLE]);
		// The same when a check started but couldn't be shown here.
		expect(uploadLines(answer({ found: 1, nmapOther: 1 }, { messages: ['not shown'] }))).toEqual([
			'Found 1 address in the file.', 'not shown', "1 other service in it isn't a web page, so it wasn't checked."
		]);
		// A started check says them on its results page instead.
		expect(uploadLines(answer({ found: 1, nmapOther: 40 }, { started: true }))).toEqual(['Found 1 address in the file.']);
	});
	it('an Nginx Proxy Manager export cut short, and Caddy JSON with no site, are said (M1, M2)', () => {
		expect(fileWarningLines({ upload: { ...up, found: 2, jsonUnreadable: true, npmUnreadable: true } })).toEqual([FILE_NPM_UNREADABLE]);
		expect(fileWarningLines({ upload: { ...up, found: 2, caddyNoSites: true } })).toEqual([FILE_CADDY_NO_SITES]);
		expect(FILE_NPM_UNREADABLE).toContain('Nginx Proxy Manager');
	});
	it('a proxy file keeps "Behind your proxy (0)"; any other file leaves the 0 out (H1)', () => {
		const summary = { scanId: 's', found: 2, rows: 2, otherPaths: 0, behindProxy: 0, public: 0, lookupFailed: 0, noAnswer: 0, notPage: 0, notChecked: 0, notRead: 0, pathsFound: 0 };
		const keys = (proxySites: number) => fileAccounting({ upload: { ...up, found: 2, proxySites }, summary }, 2)!.lines.map((l) => l.key);
		expect(keys(2)).toEqual(['rows', 'behind']);
		expect(keys(0)).toEqual(['rows']);
	});
	it('a group listed by name says both counts (L2)', () => {
		const items = (k: number) => Array.from({ length: k }, (_, i) => ({ address: `n${i}.example.com` }));
		expect(groupListedText(5000, { total: 1000, items: items(500) })).toBe('The first 500 of the 1,000 names are listed (5,000 addresses).');
		expect(groupListedText(3, { total: 2, items: items(2) })).toBe('All 2 names are listed (3 addresses).');
		expect(groupListedText(700, { total: 700, items: items(500) })).toBe('The first 500 of 700 are listed.');
		expect(groupListedText(4, { total: 4, items: items(4) })).toBe('');
	});
});

describe('Task 161 fix round: pattern site names are said (M-b)', () => {
	it('one wording, counted', () => {
		expect(proxyCountLines({ proxyPatterns: 1 })).toEqual([
			"1 site name in your proxy settings is a pattern (like sonarr.* or *.example.com), not one site's name, so HOPS lists that site by the address it forwards to instead."
		]);
		expect(proxyCountLines({ proxyPatterns: 3 })[0]).toContain('3 site names in your proxy settings are patterns');
	});
});

describe('Task 161 fix round: why warnings may not all be shown (I4, M-a)', () => {
	it('says where to click, for a scan and for a check; nothing when all are here', () => {
		expect(warningsNotKeptText('older', { intensity: 'light' })).toBe(
			"This scan is from an older HOPS, which didn't keep a scan's warnings after a restart, so any it had aren't shown here. If something looks missing, click Edit & re-scan above to run it again."
		);
		expect(warningsNotKeptText('some-lost', { intensity: 'full' })).toContain("HOPS couldn't save some of this scan's warnings");
		expect(warningsNotKeptText('some-lost', { intensity: 'file' })).toContain('click Check a file above and give HOPS the file again');
		expect(warningsNotKeptText('', { intensity: 'light' })).toBe('');
		expect(warningsNotKeptText(undefined, null)).toBe('');
	});
});

describe('uploadNeedsCare: the upload report is a warning when nothing was found or the check is not shown (phase 3.7b)', () => {
	it('nothing found, a check HOPS could not show, or a file it could not read whole', () => {
		expect(uploadNeedsCare(answer({}, { messages: ['No addresses found in this file.'] }))).toBe(true);
		expect(uploadNeedsCare(answer({ found: 3 }, { messages: ['not shown'] }))).toBe(true);
		expect(uploadNeedsCare(answer({ found: 3, caddyUnreadable: true }, { started: true }))).toBe(true);
		expect(uploadNeedsCare(answer({ found: 3 }, { started: true }))).toBe(false);
	});
});
