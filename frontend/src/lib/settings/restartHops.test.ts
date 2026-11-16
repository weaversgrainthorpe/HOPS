import { describe, it, expect, vi } from 'vitest';
import { waitForRestart, waitForAddress, addressAfterRestart, originAt } from './restartHops';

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
	it('is true only when HOPS\'s own icon loads from the new address', async () => {
		const c = clock();
		const load = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true);
		expect(await waitForAddress('http://hops.example.lan:9090', { ...c, load })).toBe(true);
		expect(load.mock.calls[0][0]).toMatch(/^http:\/\/hops\.example\.lan:9090\/favicon-16x16\.png\?restart=\d+$/);
	});
	it('false after the timeout, or when stopped', async () => {
		const c = clock();
		expect(await waitForAddress('http://x.example.lan:1', { ...c, load: async () => false, timeoutMs: 3000 })).toBe(false);
		const load = vi.fn(async () => false);
		expect(await waitForAddress('http://x.example.lan:1', { ...clock(), load, stopped: () => true })).toBe(false);
		expect(load).not.toHaveBeenCalled();
		expect(originAt({ protocol: 'https:', hostname: 'hops.example.lan' }, 8443)).toBe('https://hops.example.lan:8443');
	});
});
