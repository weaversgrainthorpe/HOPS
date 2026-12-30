import { timeLeftText } from '#lib/utils/dateTime.ts';
import { describe, it, expect } from 'vitest';
import {
	LINK_VERSION,
	ago,
	cleanAddress,
	computerState,
	detectPlatform,
	expired,
	installLine,
	lineOrder,
	updateLead,
	needsUpdate,
	parseComputers,
	parseInstallInfo,
	lastSeenTitle,
	pillText,
	platformOf,
	psQuote,
	shQuote,
	stateText,
	systemText,
	uninstallLine,
	updateLine,
	updateNote,
	whereToRun,
	neverConnectedNote,
	FIRST_CONNECT_MS,
	takeOffText,
	type Computer
} from './computers';

const base: Computer = {
	id: 'a1',
	name: 'pgdev',
	account: 'jo',
	os: 'linux',
	arch: 'amd64',
	version: '3.2.0',
	link: LINK_VERSION,
	lastSeen: '2026-11-09T10:00:00Z',
	factsAt: '2026-11-09T09:00:00Z',
	nameShortened: false,
	factsShortened: { os: false, arch: false, version: false, account: false },
	createdAt: '2026-11-09T09:00:00Z',
	pairedAt: '2026-11-09T09:00:00Z',
	online: true
};
const now = Date.parse('2026-11-09T10:05:00Z');

// Reads a sh word made of '…' and \' pieces back to its value (what sh does with shQuote's output).
function shUnquote(word: string): string {
	let out = '';
	let i = 0;
	while (i < word.length) {
		if (word[i] === "'") {
			const end = word.indexOf("'", i + 1);
			expect(end).toBeGreaterThan(i);
			out += word.slice(i + 1, end);
			i = end + 1;
		} else if (word[i] === '\\') {
			out += word[i + 1];
			i += 2;
		} else {
			throw new Error(`unquoted ${word[i]} at ${i} in ${word}`);
		}
	}
	return out;
}

// Reads a PowerShell single-quoted literal back (every kind of single quote ends it unless doubled).
function psUnquote(lit: string): string {
	const q = /['\u2018\u2019\u201A\u201B]/;
	expect(q.test(lit[0])).toBe(true);
	let out = '';
	for (let i = 1; i < lit.length; i++) {
		if (q.test(lit[i])) {
			if (i + 1 < lit.length && q.test(lit[i + 1])) {
				out += lit[i + 1];
				i++;
				continue;
			}
			expect(i).toBe(lit.length - 1);
			return out;
		}
		out += lit[i];
	}
	throw new Error('unterminated');
}

describe('quoting', () => {
	const hard = ["/home/jo/my scripts/it's here", '$(reboot) `id` "x"; & | \\ *', "‘curly’ ‚low‛", "''", ''];
	it('shQuote reads back exactly, whatever is in it', () => {
		for (const s of hard) expect(shUnquote(shQuote(s))).toBe(s);
		expect(shQuote("a'b")).toBe(`'a'\\''b'`);
	});
	it('psQuote doubles every single quote PowerShell knows', () => {
		for (const s of hard) expect(psUnquote(psQuote(s))).toBe(s);
		expect(psQuote("it's ‘x’")).toBe(`'it''s ‘‘x’’'`);
	});
});

describe('lines', () => {
	const addr = 'http://hops.example.lan:8080/';
	it('Linux: fetch the script with curl (or wget where there is no curl) and pipe it to sh; the folder goes after sh -s --, quoted', () => {
		expect(installLine('linux', addr, 'K7Q1-ABCD-EFGH-JKMN')).toBe(
			"if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1-ABCD-EFGH-JKMN'; fi | sh"
		);
		const folder = "/home/jo/my scripts/it's";
		const line = installLine('linux', addr, 'K7Q1', folder);
		expect(line).toBe(`if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1'; fi | sh -s -- --folder '/home/jo/my scripts/it'\\''s'`);
		expect(shUnquote(line.slice(line.indexOf('--folder ') + 9))).toBe(folder);
	});
	it('Windows: run the served script with -Folder, quoted for PowerShell', () => {
		expect(installLine('windows', addr, 'K7Q1')).toBe(
			"& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?code=K7Q1')))"
		);
		const folder = "D:\\Scripts\\Jo's ‘HOPS’";
		const line = installLine('windows', addr, 'K7Q1', folder);
		expect(psUnquote(line.slice(line.indexOf('-Folder ') + 8))).toBe(folder);
	});
	it('the Update panel says a helper is up to date only when HOPS knows it is (Task 5.B1b, U6)', () => {
		const c = (over: Partial<Computer>) => ({ id: 'a', name: 'nas', version: '3.2.0', link: LINK_VERSION, online: true, ...over }) as Computer;
		expect(updateLead(c({}), '3.2.0')).toMatch(/^The HOPS helper on nas is up to date: it is 3\.2\.0, the same as this HOPS, so there is nothing to do\./);
		for (const [over, v] of [[{ version: '3.1.0' }, '3.2.0'], [{ version: '' }, '3.2.0'], [{}, ''], [{ version: '' }, ''], [{ link: LINK_VERSION + 1 }, '3.2.0']] as const) {
			expect(updateLead(c(over), v)).toMatch(/^Update the HOPS helper on nas to this HOPS's version\./);
		}
	});
	it('where to run: on Windows, signed in to the account scripts run as, which must be an administrator', () => {
		expect(whereToRun('windows')).toBe(
			'On that computer, signed in to the account the scripts should run as, open PowerShell as administrator (click Start, type powershell, click Run as administrator on the right, then click Yes), paste this command and press Enter. If Windows asks for a name and password instead of Yes, that account isn\'t an administrator: click No, and sign in to one that is.'
		);
		expect(whereToRun('windows', true)).toBe(
			"On that computer, open PowerShell as administrator (click Start, type powershell, click Run as administrator on the right, then click Yes, or enter an administrator's name and password if it asks), paste this command and press Enter. It fetches the uninstall from HOPS, runs it and says what happened."
		);
		expect(whereToRun('linux')).toBe('In a terminal on that computer, signed in as the account the scripts should run as, paste this command and press Enter (it asks for your password).');
		expect(whereToRun('macos')).toBe('In Terminal on that Mac, signed in as the account the scripts should run as, paste this command and press Enter (it asks for your password).');
		expect(whereToRun('macos', true)).toBe('In Terminal on that Mac, paste this command and press Enter (it asks for your password).');
	});
	it('a computer that was added but never connected is said, after its first minutes (Task 5.A8g)', () => {
		const at = Date.parse('2026-12-23T08:28:44Z');
		const c = (over: Partial<Computer>) =>
			({ id: 'a', name: 'winbox', link: 0, lastSeen: null, uninstalledAt: null, online: false, pairedAt: '2026-12-23T08:28:44Z', ...over }) as Computer;
		expect(neverConnectedNote(c({}), at + FIRST_CONNECT_MS - 1)).toBe('');
		expect(neverConnectedNote(c({}), at + FIRST_CONNECT_MS)).toBe(
			'"winbox" was added, but its HOPS helper has never connected, so no script can run on it. The install probably didn\'t finish there. On that computer, look at what the install said, and at its security software\'s notifications, which can stop an install. Then use Add a computer to get a new command and run it there.'
		);
		// A time HOPS can't read doesn't hide it.
		expect(neverConnectedNote(c({ pairedAt: '' }), at)).toContain('has never connected');
		// It has connected (also when HOPS couldn't save when), or its helper is gone.
		for (const over of [{ online: true }, { lastSeen: '2026-12-23T08:29:00Z' }, { link: LINK_VERSION }, { uninstalledAt: '2026-12-23T08:40:00Z' }])
			expect(neverConnectedNote(c(over), at + 10 * FIRST_CONNECT_MS)).toBe('');
	});
	it('taking the helper off a computer HOPS no longer lists: one sentence for every system, no doubled lead-in', () => {
		const lead = 'To take the HOPS helper off that computer (its HOPS actions folder is kept)';
		expect(takeOffText('linux', lead)).toBe(`${lead}, paste this in a terminal on that computer (it asks for your password):`);
		expect(takeOffText('macos', lead)).toBe(`${lead}, paste this in Terminal on that Mac (it asks for your password):`);
		expect(takeOffText('windows', lead)).toBe(
			`${lead}, open PowerShell as administrator on it (click Start, type powershell, click Run as administrator on the right, then click Yes, or enter an administrator's name and password if it asks), paste this command and press Enter. It fetches the uninstall from HOPS, runs it and says what happened.`
		);
		for (const p of ['linux', 'macos', 'windows'] as const) expect(takeOffText(p, lead)).not.toMatch(/: [A-Z]/);
	});
	it('macOS: curl (every Mac has it) piped to sh; the folder goes after sh -s --, quoted', () => {
		expect(installLine('macos', addr, 'K7Q1')).toBe("curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1' | sh");
		const folder = "/Users/jo/my scripts/it's";
		const line = installLine('macos', addr, 'K7Q1', folder);
		expect(line).toBe(`curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?code=K7Q1' | sh -s -- --folder '/Users/jo/my scripts/it'\\''s'`);
		expect(shUnquote(line.slice(line.indexOf('--folder ') + 9))).toBe(folder);
		expect(updateLine('macos', addr, '123.abc')).toBe("curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?update=123.abc' | sh");
		const odd = "http://hops.example.lan/it's/$(x)";
		const l = installLine('macos', odd, 'C');
		expect(shUnquote(l.slice('curl -gsSL '.length, l.lastIndexOf(' | sh')))).toBe(`${odd}/api/helpers/install.sh?code=C`);
	});
	it('an address with quotes stays inside its quotes', () => {
		const odd = "http://hops.example.lan/it's/$(x)";
		const l = installLine('linux', odd, 'C');
		const head = 'if command -v curl >/dev/null; then curl -gsSL ';
		const mid = '; else wget -nv --content-on-error -O- ';
		expect(l.startsWith(head)).toBe(true);
		// Both copies of the address (for curl and for wget) stay inside their quotes.
		expect(shUnquote(l.slice(head.length, l.indexOf(mid)))).toBe(`${odd}/api/helpers/install.sh?code=C`);
		expect(shUnquote(l.slice(l.indexOf(mid) + mid.length, l.lastIndexOf('; fi | sh')))).toBe(`${odd}/api/helpers/install.sh?code=C`);
		const w = installLine('windows', odd, 'C');
		expect(psUnquote(w.slice('& ([scriptblock]::Create((irm '.length, w.length - 3))).toBe(`${odd}/api/helpers/install.ps1?code=C`);
	});
	it('the code is URL-encoded', () => {
		expect(installLine('linux', addr, 'a b&c')).toContain('?code=a%20b%26c');
	});
	it('update lines carry the update key, not a code, and no folder', () => {
		expect(updateLine('linux', addr, '123.abc')).toBe("if command -v curl >/dev/null; then curl -gsSL 'http://hops.example.lan:8080/api/helpers/install.sh?update=123.abc'; else wget -nv --content-on-error -O- 'http://hops.example.lan:8080/api/helpers/install.sh?update=123.abc'; fi | sh");
		expect(updateLine('windows', addr, '123.abc')).toBe(
			"& ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/install.ps1?update=123.abc')))"
		);
	});
	it('uninstall lines', () => {
		expect(uninstallLine('linux')).toBe('sudo /usr/local/bin/hops-helper uninstall');
		expect(uninstallLine('macos')).toBe("sudo '/Library/Application Support/HOPS helper/hops-helper' uninstall");
		expect(uninstallLine('windows', addr)).toBe(`try { & ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/uninstall.ps1'))) } catch { "Couldn't get the uninstall from HOPS, so nothing was changed: $($_.Exception.Message)" }`);
	});
	it('the Windows uninstall line is short, built from the saved address, and never broken', () => {
		const l = uninstallLine('windows', ' http://hops.example.lan:8080/ ');
		expect(l).toBe(`try { & ([scriptblock]::Create((irm 'http://hops.example.lan:8080/api/helpers/uninstall.ps1'))) } catch { "Couldn't get the uninstall from HOPS, so nothing was changed: $($_.Exception.Message)" }`);
		expect(l.length).toBeLessThan(200);
		expect(l).not.toContain('\n');
		// A quote in the address cannot end the quoted address early.
		const odd = "http://h.example.lan/it's";
		const w = uninstallLine('windows', odd);
		expect(psUnquote(w.slice('try { & ([scriptblock]::Create((irm '.length, w.indexOf(')) } catch {') - 1))).toBe(`${odd}/api/helpers/uninstall.ps1`);
		// No saved address: no line at all (the page asks for the address instead).
		expect(uninstallLine('windows')).toBe('');
		expect(uninstallLine('windows', '   ')).toBe('');
		// Linux and macOS lines do not use the address.
		expect(uninstallLine('linux', addr)).toBe('sudo /usr/local/bin/hops-helper uninstall');
	});
	it('cleanAddress trims spaces and trailing slashes', () => {
		expect(cleanAddress('  http://h.example.lan:8080// ')).toBe('http://h.example.lan:8080');
	});
});

describe('this browser first', () => {
	it.each([
		[{ userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64)', platform: 'Win32' }, 'windows'],
		[{ userAgentData: { platform: 'Windows' } }, 'windows'],
		[{ userAgent: 'Mozilla/5.0 (X11; Linux x86_64)', platform: 'Linux x86_64' }, 'linux'],
		[{ userAgent: 'Mozilla/5.0 (Linux; Android 14)', platform: 'Linux armv8l' }, 'other'],
		[{ userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)', platform: 'MacIntel' }, 'macos'],
		[{ userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)', platform: 'MacIntel', maxTouchPoints: 0 }, 'macos'],
		[{ userAgentData: { platform: 'macOS' } }, 'macos'],
		// An iPad says it is a Mac, but has a touch screen.
		[{ userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', platform: 'MacIntel', maxTouchPoints: 5 }, 'other'],
		[{ userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)', platform: 'iPhone' }, 'other'],
		[{ userAgent: 'Mozilla/5.0 (iPad; CPU OS 12_0 like Mac OS X)', platform: 'iPad' }, 'other'],
		[{ userAgent: 'Mozilla/5.0 (iPhone)' }, 'other'],
		[undefined, 'other']
	])('%o is %s', (nav, want) => {
		expect(detectPlatform(nav)).toBe(want);
	});
	it('orders the lines', () => {
		expect(lineOrder('windows')).toEqual(['windows', 'linux', 'macos']);
		expect(lineOrder('linux')).toEqual(['linux', 'windows', 'macos']);
		expect(lineOrder('macos')).toEqual(['macos', 'linux', 'windows']);
		expect(lineOrder('other')).toEqual(['linux', 'windows', 'macos']);
	});
});

describe('a computer', () => {
	it('its lines are for its system: a Mac (darwin) gets the macOS ones', () => {
		expect(platformOf({ ...base, os: 'darwin' })).toBe('macos');
		expect(platformOf(base)).toBe('linux');
		expect(platformOf({ ...base, os: 'windows' })).toBe('windows');
		expect(platformOf({ ...base, os: 'freebsd' })).toBe('');
		expect(platformOf({ ...base, os: '' })).toBe('');
		expect(systemText({ ...base, os: 'darwin', arch: 'arm64' })).toBe('macOS · arm64');
	});
	it('online, offline, outdated, removed', () => {
		expect(computerState(base, '3.2.0')).toBe('online');
		expect(computerState({ ...base, online: false }, '3.2.0')).toBe('offline');
		expect(computerState({ ...base, version: '3.1.9' }, '3.2.0')).toBe('outdated');
		expect(computerState({ ...base, link: 2 }, '3.2.0')).toBe('outdated');
		expect(computerState(base, '3.2.0', true)).toBe('removed');
		// Offline and outdated: offline, with the Update marker.
		expect(computerState({ ...base, online: false, version: '3.1.9' }, '3.2.0')).toBe('offline');
		expect(needsUpdate({ ...base, online: false, version: '3.1.9' }, '3.2.0')).toBe(true);
		// No hello yet (link 0) isn't a mismatch.
		expect(needsUpdate({ ...base, link: 0, version: '' }, '3.2.0')).toBe(false);
	});
	it('words each state', () => {
		expect(stateText(base, 'online', '3.2.0', now)).toBe('Online');
		expect(stateText({ ...base, online: false }, 'offline', '3.2.0', now)).toBe('Offline · last seen 5 minutes ago');
		expect(stateText({ ...base, online: false, lastSeen: null }, 'offline', '3.2.0', now)).toBe('Offline · not seen yet');
		expect(stateText({ ...base, version: '3.1.9' }, 'outdated', '3.2.0', now)).toBe('Online · its helper is 3.1.9, HOPS is 3.2.0: update it.');
		expect(stateText({ ...base, link: 2 }, 'outdated', '3.2.0', now)).toContain('too old (or too new) for this HOPS');
		expect(stateText(base, 'removed', '3.2.0', now)).toContain('Removed from HOPS');
	});
	it('the short pill words, and the update banner only when one is needed', () => {
		expect(pillText(base, 'online', now)).toBe('Online');
		expect(pillText({ ...base, online: false }, 'offline', now)).toBe('Offline · last seen 5 minutes ago');
		expect(pillText({ ...base, online: false, lastSeen: null }, 'offline', now)).toBe('Offline · not seen yet');
		expect(pillText({ ...base, version: '3.1.9' }, 'outdated', now)).toBe('Online · update needed');
		expect(pillText(base, 'removed', now)).toBe('Removed');
		expect(updateNote(base, '3.2.0')).toBe('');
		expect(updateNote({ ...base, version: '3.1.9' }, '3.2.0')).toBe('Its helper is 3.1.9 and HOPS is 3.2.0. Update it.');
		expect(updateNote({ ...base, version: '3.1.9', online: false }, '3.2.0')).toBe("Its helper is 3.1.9 and HOPS is 3.2.0. Update it when it's back online.");
		expect(updateNote({ ...base, link: 2 }, '3.2.0')).toBe('Its helper is too old (or too new) for this HOPS, so it gets no runs. Update it.');
	});
	it('a row in a shape this page does not know is never online', () => {
		const list = parseComputers([
			{ id: 'x1', name: 'odd', online: 'true' },
			{ id: 'x2', name: 'no online field' },
			{ id: 'x3', name: 'ok', online: true, link: 1, version: '3.2.0' },
			'junk'
		]);
		expect(list.map((c) => [c.id, c.online, computerState(c, '3.2.0')])).toEqual([
			['x1', false, 'offline'],
			['x2', false, 'offline'],
			['x3', true, 'online']
		]);
	});
	// Phase 3.8 a5: the list sends when the facts were said and what HOPS shortened; no folder, no actions time.
	it('reads factsAt and the shortened flags, and no folder or actions time', () => {
		const [a, b] = parseComputers([
			{ id: 'f1', factsAt: '2026-12-13T09:00:00Z', nameShortened: true, factsShortened: { os: false, arch: true, version: false, account: true }, folder: '/x', actionsAt: '2026-12-13T09:00:00Z' },
			{ id: 'f2' }
		]);
		expect(a.factsAt).toBe('2026-12-13T09:00:00Z');
		expect(a.nameShortened).toBe(true);
		expect(a.factsShortened).toEqual({ os: false, arch: true, version: false, account: true });
		expect('folder' in a).toBe(false);
		expect('actionsAt' in a).toBe(false);
		expect(b.factsAt).toBeNull();
		expect(b.nameShortened).toBe(false);
		expect(b.factsShortened).toEqual({ os: false, arch: false, version: false, account: false });
	});
	it('pairedAt is read, and is createdAt when HOPS sent none', () => {
		const [a, b] = parseComputers([
			{ id: 'p1', createdAt: '2026-11-01T10:00:00Z', pairedAt: '2026-11-13T09:00:00Z' },
			{ id: 'p2', createdAt: '2026-11-01T10:00:00Z' }
		]);
		expect([a.pairedAt, b.pairedAt]).toEqual(['2026-11-13T09:00:00Z', '2026-11-01T10:00:00Z']);
	});
	it('Task 162 L9: a last-seen time HOPS could not save is said in the pill\'s hover words', () => {
		const [saved, unsaved] = parseComputers([
			{ id: 's1', lastSeen: '2026-11-25T08:00:00Z' },
			{ id: 's2', lastSeen: '2026-11-25T10:00:00Z', lastSeenUnsaved: true }
		]);
		const when = (iso: string) => iso;
		expect(lastSeenTitle(saved, when)).toBe('Last seen 2026-11-25T08:00:00Z');
		expect(lastSeenTitle(unsaved, when)).toBe(
			"Last seen 2026-11-25T10:00:00Z (HOPS couldn't save this time, so it is forgotten if HOPS restarts)"
		);
		expect(lastSeenTitle({ lastSeen: null }, when)).toBeUndefined();
	});
	it('a list that is not a list is an error, never empty', () => {
		expect(() => parseComputers({ error: 'x' })).toThrow();
		expect(() => parseComputers(null)).toThrow();
		expect(parseComputers([])).toEqual([]);
	});
	it('install info must be readable', () => {
		expect(() => parseInstallInfo({})).toThrow();
		const i = parseInstallInfo({ hopsVersion: '3.2.0', helperAddress: '', downloads: { available: false, problem: 'none', files: [] }, updateKey: 'k', updateKeyExpiresAt: 'x' });
		expect(i.downloads).toEqual({ available: false, problem: 'none', version: undefined, files: [] });
	});
});

describe('time', () => {
	it('ago', () => {
		expect(ago('2026-11-09T10:04:30Z', now)).toBe('just now');
		expect(ago('2026-11-09T10:04:00Z', now)).toBe('1 minute ago');
		expect(ago('2026-11-09T07:00:00Z', now)).toBe('3 hours ago');
		expect(ago('2026-11-07T10:00:00Z', now)).toBe('2 days ago');
		expect(ago('nonsense', now)).toBe('at an unknown time');
	});
	it('expired and minutes left', () => {
		expect(expired('2026-11-09T10:05:00Z', now)).toBe(true);
		expect(expired('2026-11-09T10:06:00Z', now)).toBe(false);
		expect(expired('', now)).toBe(true);
		expect(timeLeftText('2026-11-09T11:04:59Z', now)).toBe('about 59 minutes left');
		expect(timeLeftText('2026-11-09T10:05:30Z', now)).toBe('less than a minute left');
	});
});
