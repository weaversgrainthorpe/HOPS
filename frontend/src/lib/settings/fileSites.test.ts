import { describe, it, expect } from 'vitest';
import { proxyCountLines, progressText, fileGroupLines, behindNote, rowPaths, nameNoSiteNote, certNote, clearScanQuestion, clearWhyNot, uploadLines, uploadNeedsCare, fileWarningLines, FILE_CADDY_UNREADABLE, FILE_JSON_UNREADABLE, FILE_NPM_UNREADABLE, FILE_CADDY_NO_SITES, NMAP_UNREADABLE, groupListedText, pathsFoundText, FILE_GROUPS } from './fileSites';
import type { FileCheckAnswer, LatestScan } from '#lib/utils/api.ts';
import { latestScan, shownResult } from '../../test/latestScanFixture';
import type { FileFacts } from '#lib/generated/wire.ts';

// POST /api/discovery/scan/file's answer (phase 3.7b): what the file held, and the check it started (absent when none
// started, or one started that HOPS couldn't show), with the server's sentences.
const facts = (over: Partial<FileFacts> = {}): FileFacts => ({
	found: 0, notRead: 0, nmapOther: 0, nmapSkipped: 0, nmapUnreadable: false, caddyUnreadable: false, jsonUnreadable: false,
	proxyNotPaired: 0, proxyNoAddress: 0, proxyTooDeep: 0, ...over
});
const STARTED = { state: 'running' } as LatestScan;
const answer = (over: Partial<FileFacts>, rest: { started?: boolean; messages?: string[] } = {}): FileCheckAnswer => ({
	upload: facts(over), messages: rest.messages ?? [], ...(rest.started ? { scan: STARTED } : {})
});

const check = (done: number, total: number) => ({ source: 'file', progressDone: done, progressTotal: total });
const scan = (done: number, total: number) => ({ source: 'network', ranges: '10.0.0.0/24', progressDone: done, progressTotal: total });

// Phase 3.7c c3: each group's heading fits every reason in it (c1/c2 added names HOPS never connects to, the site
// limit and the test build), in the page's order.
describe('FILE_GROUPS: one heading for each group', () => {
  it('names each group for every reason it holds', () => {
    expect(FILE_GROUPS.map((g) => g.title)).toEqual([
      'Same page as another address in your file', 'Behind your proxy', "Names HOPS couldn't open", "Didn't answer",
      'Answered, but not with a page you can open', 'Not checked', 'Not read'
    ]);
  });
});

describe('progressText: every count is true (Task 106 fix round 1, I3)', () => {
  it('a file check says what it counts, one thing at a time', () => {
    expect(progressText(check(8, 20), 'Looking up 20 names…', 'names')).toBe('Looking up the names in your file: 8 of 20.');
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


describe('a file check: every address of the file is in one group (Task 142; counted by the server since 3.7b)', () => {
	const entry = (group: string, address: string, words = '') => ({ group, address, words }) as LatestScan['fileEntries'][number];
	it("each group in the page's order with its count and its addresses; groups with none are left out", () => {
		const s = latestScan({
			source: 'file', file: { ...facts({ found: 6 }) },
			fileGroupCounts: { 'same-page': 0, behind: 0, lookup: 1, 'no-answer': 3, 'not-page': 0, 'not-checked': 0, 'not-read': 2 },
			fileEntries: [entry('lookup', 'nas.lan', 'no such name'), entry('no-answer', 'http://192.0.2.9/', 'nothing answered'), entry('no-answer', 'http://192.0.2.10/', 'nothing answered'),
				entry('not-read', '198.51.100.1', 'past the most'), entry('not-read', '198.51.100.2', 'past the most')]
		});
		const lines = fileGroupLines(s);
		expect(lines.map((l) => [l.id, l.n, l.entries.length])).toEqual([['lookup', 1, 1], ['no-answer', 3, 2], ['not-read', 2, 2]]);
		expect(lines[0].entries[0].words).toBe('no such name');
	});
	it('a group whose count is not known is never 0: it is listed when it has addresses, its count left unsaid', () => {
		const s = latestScan({ source: 'file', file: { ...facts({ found: 2 }) }, fileGroupCounts: {},
			fileEntries: [entry('no-answer', '192.0.2.7', 'timed out')] });
		expect(fileGroupLines(s).map((l) => [l.id, l.n])).toEqual([['no-answer', undefined]]);
	});
	it('a proxy file keeps "Behind your proxy (0)"; any other file leaves the 0 out (Task 161, H1)', () => {
		const counts = { 'same-page': 0, behind: 0, lookup: 0, 'no-answer': 0, 'not-page': 0, 'not-checked': 0, 'not-read': 0 };
		expect(fileGroupLines(latestScan({ source: 'file', file: { ...facts({ found: 2, proxySites: 2 }) }, fileGroupCounts: counts })).map((l) => l.id)).toEqual(['behind']);
		expect(fileGroupLines(latestScan({ source: 'file', file: { ...facts({ found: 2 }) }, fileGroupCounts: counts }))).toEqual([]);
	});
	it('a group whose lines stand for more addresses than they are says both counts (Task 161, L2; Task 9.09, R09-4)', () => {
		expect(groupListedText(3, 2)).toBe('3 addresses, listed on 2 lines.');
		expect(groupListedText(5000, 1)).toBe('5,000 addresses, listed on 1 line.');
		expect(groupListedText(4, 4)).toBe('');
		expect(groupListedText(undefined, 4)).toBe('');
	});
	it('sites found by trying the paths a file names are said apart', () => {
		expect(pathsFoundText(0)).toBe('');
		expect(pathsFoundText(1)).toBe('HOPS also found 1 site by trying the paths your file names (like /grafana).');
		expect(pathsFoundText(1200)).toBe('HOPS also found 1,200 sites by trying the paths your file names (like /grafana).');
	});
});

describe("a file check's rows", () => {
	it('a name behind a reverse proxy says the address it forwards to', () => {
		expect(behindNote(shownResult(1, { behind: ['192.0.2.10:8003'] }))).toBe('behind your proxy: 192.0.2.10:8003');
		expect(behindNote(shownResult(1))).toBe('');
	});
	it("a row found by trying the file's path words offers the other pages found on its site", () => {
		const r = shownResult(1, { paths: [{ url: 'https://grafana.lan/d/a' }, { url: 'https://grafana.lan/x' }] });
		expect(rowPaths(r)).toEqual(['https://grafana.lan/d/a', 'https://grafana.lan/x']);
		expect(rowPaths(shownResult(1))).toEqual([]);
	});
	it('an address checked because its name gave no site says so', () => {
		expect(nameNoSiteNote(shownResult(1, { noSiteName: 'jellyfin.example.com' }))).toBe('its name jellyfin.example.com gave no site, so this address is used');
		expect(nameNoSiteNote(shownResult(1))).toBe('');
	});
	it("an internet site whose certificate isn't valid says HOPS used nothing of its page, and what to do (owner ruling N1)", () => {
		expect(certNote(shownResult(1, { certNotValid: true }))).toBe(
			"Its security certificate isn't valid, so HOPS didn't use its name or icon. Check the site before adding it."
		);
		expect(certNote(shownResult(1))).toBe('');
	});
	it("a certificate HOPS couldn't check is never said to be not valid (Task 9.11, R13-1)", () => {
		const told = [{ kind: 'names-missing' }, { kind: 'certs-not-checked' }];
		expect(certNote(shownResult(1, { certNotValid: true }), told)).toBe(
			"HOPS couldn't check its security certificate (the warnings above the results say why), so it didn't use its name or icon. Check the site before adding it."
		);
		expect(certNote(shownResult(1, { certNotValid: true }), [{ kind: 'names-missing' }])).toContain("isn't valid");
		expect(certNote(shownResult(1), told)).toBe('');
	});
	it('Clear asks about the latest scan or check, says its results go and your tiles stay, and answers Clear', () => {
		expect(clearScanQuestion({ source: 'network' })).toEqual({
			title: 'Clear the latest scan?',
			message: "Its results go, and nothing else changes: your tiles stay as they are. This can't be undone.",
			confirmText: 'Clear',
			confirmStyle: 'danger'
		});
		expect(clearScanQuestion({ source: 'file' }).title).toBe('Clear the latest check?');
		expect(clearScanQuestion({ source: 'file' }).message).not.toMatch(/remember/i);
	});
	it('Clear is off while the job runs (saying to cancel first, as HOPS refuses it), and with no scan (saying why)', () => {
		expect(clearWhyNot({ source: 'file', state: 'running' }, 'read')).toBe('Cancel the check first, then clear it.');
		expect(clearWhyNot({ source: 'network', state: 'running' }, 'read')).toBe('Cancel the scan first, then clear it.');
		expect(clearWhyNot({ source: 'network', state: 'failed' }, 'read')).toBe('');
		expect(clearWhyNot({ source: 'network', state: 'done' }, 'read')).toBe('');
		expect(clearWhyNot(null, 'read')).toBe('There is no scan or check to clear.');
		expect(clearWhyNot(null, 'failed')).toBe("HOPS couldn't load the latest scan. Click Retry, then clear it.");
		expect(clearWhyNot(null, 'loading')).toBe('Wait for the latest scan to load.');
	});
	it('an upload whose check HOPS could not show says what it found, then why', () => {
		const why = "HOPS is checking the addresses in your file, but couldn't load the check to show it here.";
		expect(uploadLines(answer({ found: 2 }, { messages: [why] }))).toEqual(['Found 2 addresses in the file.', why]);
	});
});

describe('fileWarningLines: what a proxy file held that HOPS could not use is said (Task 159 follow-up)', () => {
	it('a broken JSON file: Caddy only when it is shaped like Caddy, in the upload answer\'s words', () => {
		expect(fileWarningLines(facts({ caddyUnreadable: true }))).toEqual([FILE_CADDY_UNREADABLE]);
		expect(fileWarningLines(facts({ jsonUnreadable: true }))).toEqual([FILE_JSON_UNREADABLE]);
		expect(FILE_JSON_UNREADABLE).not.toContain('Caddy');
	});
	it('names past the limit and routes nested too deep are counted', () => {
		expect(fileWarningLines(facts({ proxyNotPaired: 1, proxyTooDeep: 1 }))).toEqual([
			'1 name or address in your proxy settings was past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"1 part of your proxy settings is nested more than 32 deep, so HOPS didn't read it."
		]);
		expect(fileWarningLines(facts({ proxyNotPaired: 1200, proxyTooDeep: 2 }))).toEqual([
			'1,200 names or addresses in your proxy settings were past the most HOPS matches (1,000 for one site, 10,000 in all), so a site may be listed twice: once by name and once by address.',
			"2 parts of your proxy settings are nested more than 32 deep, so HOPS didn't read them."
		]);
	});
});

describe("Task 164: a recognised proxy file that matched fewer names than it has says so; an upload that starts no check says the counts", () => {
	it('sites forwarded only somewhere HOPS can\'t open are counted in one line, checked by their names only', () => {
		expect(proxyCountLines({ proxyNoAddress: 1 })).toEqual([
			"1 site in your proxy settings forwards somewhere HOPS can't open from here (a container name, the proxy's own computer, or a setting HOPS can't read), so HOPS checked it by its name only. Nothing to do."
		]);
		expect(proxyCountLines({ proxyNoAddress: 1200 })).toEqual([
			"1,200 sites in your proxy settings forward somewhere HOPS can't open from here (a container name, the proxy's own computer, or a setting HOPS can't read), so HOPS checked them by their names only. Nothing to do."
		]);
		expect(fileWarningLines(facts({ found: 2, proxyNoAddress: 3 }))).toEqual(proxyCountLines({ proxyNoAddress: 3 }));
		expect(proxyCountLines({})).toEqual([]);
	});
	it("an upload that starts no check shows each count beside \"No addresses found\", in the results page's words", () => {
		const u = answer({ proxyNoAddress: 2 }, { messages: ['No addresses found in this file.'] });
		expect(uploadLines(u)).toEqual(['No addresses found in this file.', ...proxyCountLines({ proxyNoAddress: 2 })]);
		expect(uploadLines(u)[1]).toBe(fileWarningLines(facts({ proxyNoAddress: 2 }))[0]);
		// A started check says them on its results page instead.
		expect(uploadLines(answer({ found: 1, proxyNoAddress: 2 }, { started: true }))).toEqual(['Found 1 address in the file.']);
		// Another check running is a refusal now (the page's alert, in the server's words), never this list.
	});
});

describe('Task 161: nothing a file held is left unsaid', () => {
	it('an upload that starts no check says what its nmap file held, and that it could not be read as nmap (H3)', () => {
		const u = answer({ nmapOther: 40, nmapSkipped: 3 }, { messages: ['No addresses found in this file.'] });
		expect(uploadLines(u)).toEqual([
			'No addresses found in this file.',
			"40 addresses in your file are for something other than a web page (such as a database on port 3306), so HOPS didn't check them. If one is a web page, paste its address with http:// in front, such as \"http://nas.lan:3306\", into the box on Settings › Discovery › Sites from a file, and click Check file. That doesn't work for a port browsers refuse to open, such as 22 (SSH).",
			"3 machines in the nmap file have no address HOPS can use, so they weren't checked."
		]);
		expect(uploadLines(answer({ nmapUnreadable: true }, { messages: ['No addresses found in this file.'] }))).toEqual(['No addresses found in this file.', NMAP_UNREADABLE]);
		// The same when a check started but couldn't be shown here.
		expect(uploadLines(answer({ found: 1, nmapOther: 1 }, { messages: ['not shown'] }))).toEqual([
			'Found 1 address in the file.', 'not shown', "1 address in your file is for something other than a web page (such as a database on port 3306), so HOPS didn't check it. If it is a web page, paste its address with http:// in front, such as \"http://nas.lan:3306\", into the box on Settings › Discovery › Sites from a file, and click Check file. That doesn't work for a port browsers refuse to open, such as 22 (SSH)."
		]);
		// A started check says them on its results page instead.
		expect(uploadLines(answer({ found: 1, nmapOther: 40 }, { started: true }))).toEqual(['Found 1 address in the file.']);
	});
	it('an Nginx Proxy Manager export cut short, and Caddy JSON with no site, are said (M1, M2)', () => {
		expect(fileWarningLines(facts({ found: 2, jsonUnreadable: true, npmUnreadable: true }))).toEqual([FILE_NPM_UNREADABLE]);
		expect(fileWarningLines(facts({ found: 2, caddyNoSites: true }))).toEqual([FILE_CADDY_NO_SITES]);
		expect(FILE_NPM_UNREADABLE).toContain('Nginx Proxy Manager');
	});
});

describe('Task 161 fix round: pattern site names are said (M-b)', () => {
	it('one wording, counted', () => {
		expect(proxyCountLines({ proxyPatterns: 1 })).toEqual([
			"1 site name in your proxy settings (such as sonarr.* or *.example.com) stands for many names, so HOPS can't check it by name. Where it forwards to an address HOPS can open, that address is checked instead. For a tile for one of its sites, add it while editing a dashboard."
		]);
		expect(proxyCountLines({ proxyPatterns: 3 })[0]).toEqual("3 site names in your proxy settings (such as sonarr.* or *.example.com) stand for many names, so HOPS can't check them by name. Where one forwards to an address HOPS can open, that address is checked instead. For a tile for one of their sites, add it while editing a dashboard.");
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
