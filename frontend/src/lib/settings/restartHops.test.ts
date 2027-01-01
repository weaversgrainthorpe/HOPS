import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect, vi } from 'vitest';
import { waitForRestart, waitForAddress, addressAfterRestart, originAt, LOAD_TIMEOUT_MS, restartAndWait, otherRestartWays, requestRestart, currentBootId, NOT_ANSWERED_TEXT, updatingText, UPDATING_LONG_SECONDS, UPDATING_LONG_TEXT, UPDATING_PROBE_WIDTH, CANT_START_PROBE_WIDTH } from './restartHops';
import updatingWords from '../../../../backend/internal/safemode/testdata/updating_words.json';

function clock() {
	let t = 0;
	return { now: () => t, sleep: async (ms: number) => void (t += ms) };
}
const health = (bootId: string) => ({ ok: true, json: async () => ({ bootId }) }) as Response;

describe('waitForRestart', () => {
	it('is done only when HOPS answers as a new start (another boot id)', async () => {
		const c = clock();
		const fetchImpl = vi
			.fn()
			.mockResolvedValueOnce(health('old')) // still the old HOPS
			.mockRejectedValueOnce(new TypeError('Failed to fetch')) // down while it restarts
			.mockResolvedValueOnce({ ok: false } as Response) // starting
			.mockResolvedValueOnce(health('new'));
		expect(await waitForRestart('old', { ...c, fetchImpl })).toEqual({ ok: true });
		expect(fetchImpl).toHaveBeenCalledTimes(4);
	});

	it('a start that refused to run (its "can\'t start safely" page answers 503) ends the wait with its own outcome', async () => {
		const c = clock();
		const unsafe = { ok: false, status: 503, json: async () => ({ status: 'unavailable' }) } as Response;
		const fetchImpl = vi.fn().mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValue(unsafe);
		expect(await waitForRestart('old', { ...c, fetchImpl })).toEqual({ ok: false, reason: 'unsafe' });
		expect(fetchImpl).toHaveBeenCalledTimes(2);
		// The signed-in admin's answer carries the reason; the same outcome.
		const admin = { ok: false, status: 503, json: async () => ({ status: 'unsafe-to-start' }) } as Response;
		expect(await waitForRestart('old', { ...clock(), fetchImpl: vi.fn().mockResolvedValue(admin) })).toEqual({ ok: false, reason: 'unsafe' });
	});

	it('a 503 that isn\'t HOPS (a reverse proxy while HOPS is down) is waited through', async () => {
		const c = clock();
		const proxy = { ok: false, status: 503, json: async () => { throw new SyntaxError('not JSON'); } } as unknown as Response;
		const fetchImpl = vi.fn().mockResolvedValueOnce(proxy).mockResolvedValueOnce(health('new'));
		expect(await waitForRestart('old', { ...c, fetchImpl })).toEqual({ ok: true });
	});

	it('HOPS saying it is updating (an upgrade or a restore of an older backup before it serves) is waited through, past the timeout', async () => {
		const c = clock();
		const updating = { ok: false, status: 503, json: async () => ({ status: 'updating' }) } as Response;
		// 10 updating answers over 10 s, with a 3 s timeout: the wait never ends while HOPS says it is updating.
		const fetchImpl = vi.fn().mockRejectedValueOnce(new TypeError('Failed to fetch'));
		for (let i = 0; i < 10; i++) fetchImpl.mockResolvedValueOnce(updating);
		fetchImpl.mockResolvedValueOnce(health('new'));
		expect(await waitForRestart('old', { ...c, fetchImpl, timeoutMs: 3000, intervalMs: 1000 })).toEqual({ ok: true });
		expect(fetchImpl).toHaveBeenCalledTimes(12);
	});

	it('after updating, a start that fails ends the wait as "can\'t start safely"; silence after it times out from the last answer', async () => {
		const updating = { ok: false, status: 503, json: async () => ({ status: 'updating' }) } as Response;
		const unsafe = { ok: false, status: 503, json: async () => ({ status: 'unavailable' }) } as Response;
		const failed = vi.fn().mockResolvedValueOnce(updating).mockResolvedValueOnce(updating).mockResolvedValue(unsafe);
		expect(await waitForRestart('old', { ...clock(), fetchImpl: failed, timeoutMs: 3000 })).toEqual({ ok: false, reason: 'unsafe' });
		// Updating for 5 s, then nothing answers: the timeout (3 s) counts from the last "updating".
		const c = clock();
		const silent = vi.fn();
		for (let i = 0; i < 5; i++) silent.mockResolvedValueOnce(updating);
		silent.mockRejectedValue(new TypeError('Failed to fetch'));
		expect(await waitForRestart('old', { ...c, fetchImpl: silent, timeoutMs: 3000, intervalMs: 1000 })).toEqual({ ok: false, reason: 'timeout' });
		expect(silent).toHaveBeenCalledTimes(8);
	});

	it('says for how long HOPS has been updating, as HOPS answers it, at each answer', async () => {
		const updating = (seconds: unknown) => ({ ok: false, status: 503, json: async () => ({ status: 'updating', seconds }) }) as Response;
		const fetchImpl = vi.fn().mockResolvedValueOnce(updating(180)).mockResolvedValueOnce(updating(181)).mockResolvedValueOnce(updating('x')).mockResolvedValueOnce(health('new'));
		const seen: (number | null)[] = [];
		expect(await waitForRestart('old', { ...clock(), fetchImpl, onUpdating: (s) => seen.push(s) })).toEqual({ ok: true });
		// An answer without a readable time still says HOPS is updating, never a made-up time.
		expect(seen).toEqual([180, 181, null]);
	});

	it('gives up after the timeout and says so (never "restarted" without seeing it)', async () => {
		const c = clock();
		const fetchImpl = vi.fn().mockRejectedValue(new TypeError('Failed to fetch'));
		expect(await waitForRestart('old', { ...c, fetchImpl, timeoutMs: 5000, intervalMs: 1000 })).toEqual({ ok: false, reason: 'timeout' });
		expect(fetchImpl).toHaveBeenCalledTimes(5);
	});
});

describe('addressAfterRestart', () => {
	it('is this address with the new port', () => {
		expect(addressAfterRestart({ protocol: 'http:', hostname: 'hops.example.lan' }, 9090)).toBe('http://hops.example.lan:9090/settings/global');
		expect(addressAfterRestart({ protocol: 'http:', hostname: '2001:db8::1' }, 9090)).toBe('http://[2001:db8::1]:9090/settings/global');
	});
});

describe('waitForAddress', () => {
	it('is true only when the new start\'s probe picture loads from the new address', async () => {
		const c = clock();
		const load = vi.fn().mockResolvedValueOnce(null).mockResolvedValueOnce({ width: 1, height: 1 });
		expect(await waitForAddress('http://hops.example.lan:9090', 'abc123', { ...c, load })).toBe(true);
		expect(load.mock.calls[0][0]).toMatch(/^http:\/\/hops\.example\.lan:9090\/api\/restart-probe\.png\?not=abc123&t=\d+$/);
	});
	it('false after the timeout, or when stopped', async () => {
		const c = clock();
		expect(await waitForAddress('http://x.example.lan:1', 'b', { ...c, load: async () => null, timeoutMs: 3000 })).toBe(false);
		const load = vi.fn(async () => null);
		expect(await waitForAddress('http://x.example.lan:1', 'b', { ...clock(), load, stopped: () => true })).toBe(false);
		expect(load).not.toHaveBeenCalled();
		expect(originAt({ protocol: 'https:', hostname: 'hops.example.lan' }, 8443)).toBe('https://hops.example.lan:8443');
	});
	// Phase 3.6e (3.6c dispatch item 8): a Restart HOPS that also moves the port while a restore waits. The new start
	// updates first; its probe says so (testdata/updating_words.json's probeWidth wide, 1 pixel taller than its seconds),
	// so the wait goes on past the timeout and says for how long, then ends when HOPS is ready.
	it('while the new start is updating there, the wait goes on past the timeout and says for how long', async () => {
		expect(UPDATING_PROBE_WIDTH).toBe(updatingWords.probeWidth);
		const load = vi.fn().mockResolvedValueOnce(null);
		for (let s = 3; s < 13; s++) load.mockResolvedValueOnce({ width: UPDATING_PROBE_WIDTH, height: s + 1 });
		load.mockResolvedValueOnce({ width: 1, height: 1 });
		const seen: number[] = [];
		expect(await waitForAddress('http://hops.example.lan:9090', 'b', { ...clock(), load, timeoutMs: 3000, intervalMs: 1000, onUpdating: (s) => seen.push(s) })).toBe(true);
		expect(seen).toEqual([3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
		// Updating, then nothing answers: the timeout counts from the last "updating".
		const silent = vi.fn().mockResolvedValueOnce({ width: UPDATING_PROBE_WIDTH, height: 61 }).mockResolvedValue(null);
		expect(await waitForAddress('http://hops.example.lan:9090', 'b', { ...clock(), load: silent, timeoutMs: 3000, intervalMs: 1000 })).toBe(false);
		expect(silent).toHaveBeenCalledTimes(4);
	});
	// Review 3.6e F4: the new start updated, then couldn't start safely; its can't-start page answers the probe
	// (testdata/updating_words.json's cantStartProbeWidth wide), so the wait ends with 'refused', never a timeout.
	it("the can't-start page's probe ends the wait as 'refused', after updating too", async () => {
		expect(CANT_START_PROBE_WIDTH).toBe(updatingWords.cantStartProbeWidth);
		expect(new Set([1, UPDATING_PROBE_WIDTH, CANT_START_PROBE_WIDTH]).size).toBe(3);
		const load = vi.fn()
			.mockResolvedValueOnce(null)
			.mockResolvedValueOnce({ width: UPDATING_PROBE_WIDTH, height: 90 })
			.mockResolvedValueOnce({ width: CANT_START_PROBE_WIDTH, height: 1 });
		const seen: number[] = [];
		expect(await waitForAddress('http://hops.example.lan:9090', 'b', { ...clock(), load, timeoutMs: 3000, intervalMs: 1000, onUpdating: (s) => seen.push(s) })).toBe('refused');
		expect(seen).toEqual([89]);
		expect(load).toHaveBeenCalledTimes(3);
	});
	it('a picture that never answers counts as no answer after 3 seconds (a firewall dropping packets)', async () => {
		vi.useFakeTimers();
		try {
			const imgs: { src: string; onload: unknown; onerror: unknown }[] = [];
			vi.stubGlobal('Image', class { src = ''; onload: unknown = null; onerror: unknown = null; constructor() { imgs.push(this); } });
			const p = waitForAddress('http://x.example.lan:1', 'b', { timeoutMs: 3, intervalMs: 0, now: (() => { let t = 0; return () => t++; })() });
			await vi.advanceTimersByTimeAsync(0);
			expect(imgs).toHaveLength(1);
			await vi.advanceTimersByTimeAsync(LOAD_TIMEOUT_MS);
			expect(await p).toBe(false);
			expect(imgs[0].src).toBe('');
		} finally {
			vi.unstubAllGlobals();
			vi.useRealTimers();
		}
	});
});

describe('restartAndWait (the shared Restart HOPS flow)', () => {
	it('restarts, then waits for a new boot id', async () => {
		const request = vi.fn(async () => ({ bootId: 'old' }));
		const fetchImpl = vi.fn(async () => new Response(JSON.stringify({ bootId: 'new' }))) as unknown as typeof fetch;
		expect(await restartAndWait(request, { fetchImpl, sleep: async () => {} })).toEqual({ ok: true });
		expect(request).toHaveBeenCalledOnce();
	});
	it('a refused request says nothing changed; no new start says so', async () => {
		const refused = await restartAndWait(async () => { throw new Error('Forbidden'); });
		expect(refused).toEqual({ ok: false, reason: 'refused', text: "HOPS didn't restart: Forbidden. Nothing changed." });
		let t = 0;
		const fetchImpl = vi.fn(async () => new Response(JSON.stringify({ bootId: 'old' }))) as unknown as typeof fetch;
		const late = await restartAndWait(async () => ({ bootId: 'old' }), { fetchImpl, sleep: async () => {}, now: () => (t += 10_000) });
		expect(late).toEqual({ ok: false, reason: 'timeout', text: NOT_ANSWERED_TEXT });
	});
});

/** What DEPLOY-DETAILS.md, Running as a system service, says for one system. */
const guideSection = (heading: string) =>
	readFileSync(resolve(process.cwd(), '../DEPLOY-DETAILS.md'), 'utf8').split('\n## Running as a system service\n')[1].split('\n## ')[0].split(`\n${heading}\n`)[1].split('\n### ')[0];

describe('otherRestartWays', () => {
	const text = (ws: { how: string; command: string; note?: string }[]) => ws.map((w) => `${w.how}: ${w.command} ${w.note ?? ''}`).join('\n');
	it('names the systemd service the server reports, and only that', () => {
		const ways = otherRestartWays({ os: 'linux', systemdUnit: 'hops-test' });
		expect(ways.map((w) => w.command)).toEqual(['sudo systemctl restart hops-test', 'systemctl restart hops-test']);
	});
	it('a per-user service: systemctl --user, never sudo', () => {
		const ways = otherRestartWays({ os: 'linux', systemdUnit: 'hops', systemdUser: true });
		expect(ways.map((w) => w.command)).toEqual(['systemctl --user restart hops']);
		expect(ways.some((w) => w.command.includes('sudo'))).toBe(false);
	});
	it('never guesses a name: a placeholder and, in its own sentence, how to find it', () => {
		const all = text(otherRestartWays({ os: 'linux' }));
		expect(all).toContain('sudo systemctl restart <service name>');
		expect(all).toContain('To find <service name>: type systemctl list-units --type=service | grep -i hops; the name is the first word on the line (hops.service → hops).');
		expect(all).not.toMatch(/restart hops\b/);
		expect(otherRestartWays({ os: 'linux', container: true }).every((w) => w.command.startsWith('docker'))).toBe(true);
	});
	it("shows only the server's own operating system", () => {
		const linux = text(otherRestartWays({ os: 'linux' }));
		expect(linux).not.toMatch(/nssm|launchctl|docker/i);
		const win = text(otherRestartWays({ os: 'windows' }));
		expect(win).not.toMatch(/systemctl|launchctl|docker/);
		const mac = text(otherRestartWays({ os: 'darwin' }));
		expect(mac).not.toMatch(/systemctl|nssm|Restart-Service|docker/i);
		// Not said: every kind, still without a guessed name.
		const any = text(otherRestartWays({}));
		expect(any).toMatch(/systemctl/);
		expect(any).toMatch(/nssm/);
		expect(any).not.toMatch(/restart hops\b|restart HOPS\b/);
		for (const os of ['windows', 'darwin']) {
			for (const w of otherRestartWays({ os }).slice(0, 2)) expect(otherRestartWays({})).toContainEqual(w);
		}
	});
	// The lines are DEPLOY-DETAILS.md's, under Running as a system service. HOPS can't tell on Windows or a Mac how it was started, so
	// each way says whose it is.
	it('Windows: the service the install command makes, then the older one with NSSM, then a window', () => {
		const admin = 'click Start, type powershell, click Run as administrator on the right, then click Yes';
		expect(otherRestartWays({ os: 'windows' })).toEqual([
			{ how: `Windows, installed with the install command (PowerShell opened as administrator on the HOPS computer: ${admin})`, command: 'Restart-Service HOPSServer' },
			{
				how: `Windows, a service you set up with NSSM, as in the HOPS 3.1.0 guide (PowerShell opened as administrator on the HOPS computer: ${admin})`,
				command: 'C:\\hops\\nssm.exe restart <service name>',
				note: "Use your nssm.exe's folder and the name you gave at nssm install (HOPS, if you followed that guide)."
			},
			{ how: 'Started by hand in PowerShell or Command Prompt', command: 'press Ctrl+C there, then start HOPS again the same way' }
		]);
		expect(guideSection('### Windows')).toContain('\nRestart-Service HOPSServer\n');
	});
	it('a Mac: the service the install command makes, then a launchd job of your own, then a window', () => {
		expect(otherRestartWays({ os: 'darwin' })).toEqual([
			{
				how: 'Mac, installed with the install command (Terminal on the Mac: press Cmd+Space, type terminal and press Return)',
				command: 'sudo launchctl kickstart -k system/lan.hops.server',
				note: "If it asks for a password, type your Mac's: nothing shows as you type it."
			},
			{
				how: 'Mac, a launchd job you set up yourself (Terminal on the Mac: press Cmd+Space, type terminal and press Return)',
				command: 'sudo launchctl kickstart -k system/<job label>',
				note: "For a job in ~/Library/LaunchAgents, type launchctl kickstart -k gui/$(id -u)/<job label> instead (no sudo). <job label> is the Label in the job's .plist file."
			},
			{ how: 'Started by hand in a terminal', command: 'press Ctrl+C there, then start HOPS again the same way' }
		]);
		expect(guideSection('### Mac')).toContain('\nsudo launchctl kickstart -k system/lan.hops.server\n');
	});
});

describe('requestRestart', () => {
	it('the boot id, or a refusal that says nothing changed', async () => {
		expect(await requestRestart(async () => ({ bootId: 'b1' }))).toEqual({ ok: true, bootId: 'b1' });
		expect(await requestRestart(async () => { throw new Error('Forbidden'); })).toEqual({ ok: false, reason: 'refused', text: "HOPS didn't restart: Forbidden. Nothing changed." });
		expect((await requestRestart(async () => ({ bootId: '' }))).ok).toBe(false);
	});
});

describe('currentBootId', () => {
	it("this start's boot id, or '' when there is none", async () => {
		const f = (body: unknown, ok = true) => (async () => ({ ok, json: async () => body })) as unknown as typeof fetch;
		expect(await currentBootId(f({ bootId: 'x' }))).toBe('x');
		expect(await currentBootId(f({}))).toBe('');
		expect(await currentBootId(f({ bootId: 'x' }, false))).toBe('');
		expect(await currentBootId((async () => { throw new Error('down'); }) as unknown as typeof fetch)).toBe('');
	});
});

// Task 166 fix round (owner): the page notes, once per document, which port was waiting when it loaded;
// only that one can be checked. A refused probe is noticed, so it is never said as "not seen".
import { notePortAtLoad, policyCoversPort, forgetPortAtLoad, watchProbeBlocked } from './restartHops';
describe('the port the page can check', () => {
	it('is the one waiting at the first read of this document, kept after later reads', () => {
		forgetPortAtLoad();
		expect(policyCoversPort(9090)).toBe(false);
		notePortAtLoad(null);
		notePortAtLoad(9090); // saved later, read again on coming back: not in this document's rule
		expect(policyCoversPort(9090)).toBe(false);
		forgetPortAtLoad();
		notePortAtLoad(9090);
		expect(policyCoversPort(9090)).toBe(true);
		expect(policyCoversPort(9091)).toBe(false);
		forgetPortAtLoad();
	});
	it('notices the browser refusing the probe picture', () => {
		const w = watchProbeBlocked('http://localhost:9090');
		document.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), { blockedURI: 'http://localhost:8081/x.png' }));
		expect(w.blocked()).toBe(false);
		document.dispatchEvent(Object.assign(new Event('securitypolicyviolation'), { blockedURI: 'http://localhost:9090/api/restart-probe.png?not=a' }));
		expect(w.blocked()).toBe(true);
		w.stop();
	});
});

describe('updatingText', () => {
	it('says HOPS is updating and for how long, in the shared duration words', () => {
		expect(updatingText(185)).toBe('HOPS is updating (3 minutes 5 seconds so far).');
		expect(updatingText(40)).toBe('HOPS is updating (40 seconds so far).');
		expect(updatingText(null)).toBe('HOPS is updating.');
	});
	it("past 10 minutes, the updating page's own \"taking longer\" line (testdata/updating_words.json, which the page passes too)", () => {
		expect(UPDATING_LONG_SECONDS).toBe(updatingWords.longAfterSeconds);
		expect(UPDATING_LONG_TEXT).toBe(updatingWords.longText);
		expect(updatingText(599)).toBe('HOPS is updating (9 minutes 59 seconds so far).');
		expect(updatingText(660)).toBe(`HOPS is updating (11 minutes so far). ${updatingWords.longText}`);
	});
});
