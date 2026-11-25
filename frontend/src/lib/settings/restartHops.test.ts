import { describe, it, expect, vi } from 'vitest';
import { waitForRestart, waitForAddress, addressAfterRestart, originAt, LOAD_TIMEOUT_MS, restartAndWait, otherRestartWays, requestRestart, currentBootId, NOT_ANSWERED_TEXT } from './restartHops';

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
		const load = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
		expect(await waitForAddress('http://hops.example.lan:9090', 'abc123', { ...c, load })).toBe(true);
		expect(load.mock.calls[0][0]).toMatch(/^http:\/\/hops\.example\.lan:9090\/api\/restart-probe\.png\?not=abc123&t=\d+$/);
	});
	it('false after the timeout, or when stopped', async () => {
		const c = clock();
		expect(await waitForAddress('http://x.example.lan:1', 'b', { ...c, load: async () => false, timeoutMs: 3000 })).toBe(false);
		const load = vi.fn(async () => false);
		expect(await waitForAddress('http://x.example.lan:1', 'b', { ...clock(), load, stopped: () => true })).toBe(false);
		expect(load).not.toHaveBeenCalled();
		expect(originAt({ protocol: 'https:', hostname: 'hops.example.lan' }, 8443)).toBe('https://hops.example.lan:8443');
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

describe('otherRestartWays', () => {
	const text = (ws: { how: string; command: string; note?: string }[]) => ws.map((w) => `${w.how}: ${w.command} ${w.note ?? ''}`).join('\n');
	it('names the systemd service the server reports, and only that', () => {
		const ways = otherRestartWays({ os: 'linux', systemdUnit: 'hops-staging' });
		expect(ways.map((w) => w.command)).toEqual(['sudo systemctl restart hops-staging', 'systemctl restart hops-staging']);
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
		expect(win).toContain('nssm.exe restart <service name>');
		expect(win).toContain('the name you gave at nssm install');
		expect(win).not.toMatch(/systemctl|launchctl|docker/);
		const mac = text(otherRestartWays({ os: 'darwin' }));
		expect(mac).toContain('launchctl kickstart -k');
		expect(mac).not.toMatch(/systemctl|nssm|docker/);
		// Not said: every kind, still without a guessed name.
		const any = text(otherRestartWays({}));
		expect(any).toMatch(/systemctl/);
		expect(any).toMatch(/nssm/);
		expect(any).not.toMatch(/restart hops\b|restart HOPS\b/);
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

// Task 166 fix round: the page's picture policy allows only a port that was waiting when it loaded, so a
// restart for a port saved since then loads the page again and carries on.
import { reloadThenRestart, takeCarriedRestart, RESTART_AFTER_RELOAD } from './restartHops';
describe('reloadThenRestart / takeCarriedRestart', () => {
	const memory = () => {
		const m = new Map<string, string>();
		return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
	};
	it('remembers the port, reloads, and the next load carries on once', () => {
		const store = memory();
		const reload = vi.fn();
		expect(reloadThenRestart(9090, store, reload)).toBe(true);
		expect(reload).toHaveBeenCalledTimes(1);
		expect(store.getItem(RESTART_AFTER_RELOAD)).toBe('9090');
		expect(takeCarriedRestart(9091, memory())).toBe(false);
		expect(takeCarriedRestart(9090, store)).toBe(true);
		expect(takeCarriedRestart(9090, store)).toBe(false);
	});
	it('no storage: no reload (the restart goes on here)', () => {
		const reload = vi.fn();
		expect(reloadThenRestart(9090, null, reload)).toBe(false);
		const broken = { getItem: () => null, setItem: () => { throw new Error('full'); }, removeItem: () => {} };
		expect(reloadThenRestart(9090, broken, reload)).toBe(false);
		expect(reload).not.toHaveBeenCalled();
		expect(takeCarriedRestart(9090, null)).toBe(false);
	});
});
