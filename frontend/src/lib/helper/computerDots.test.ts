import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { createComputerDots, dotFor, COMPUTER_POLL_MS } from './computerDots';
import { RunError, type ComputerState } from './runApi';

// SSH script tiles' dots: one ask per dashboard (never per tile), again every 15 s while the page is
// visible; a failed ask is said (grey), never green, and drops the last answer; signed-in-only tiles
// show nothing while the page isn't signed in.

const flush = () => new Promise<void>((r) => setTimeout(r, 0));

describe('the page asks about its dashboards', () => {
	beforeEach(() => vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] }));
	afterEach(() => vi.useRealTimers());

	it('one ask per dashboard however many tiles watch it, at once and every 15 s while visible; let go, it stops', async () => {
		const ask = vi.fn(async (_d: string): Promise<Record<string, ComputerState>> => ({ t1: { state: 'online', computerName: 'pgdev' } }));
		let visible = true;
		const d = createComputerDots({ computerStates: ask, visible: () => visible });
		const a = d.watch('d1');
		const b = d.watch('d1');
		await flush();
		expect(ask).toHaveBeenCalledTimes(1);
		expect(get(d.dots).d1.tiles?.t1.state).toBe('online');
		expect(COMPUTER_POLL_MS).toBe(15_000);
		vi.advanceTimersByTime(COMPUTER_POLL_MS);
		await flush();
		expect(ask).toHaveBeenCalledTimes(2);
		visible = false;
		vi.advanceTimersByTime(COMPUTER_POLL_MS);
		expect(ask).toHaveBeenCalledTimes(2);
		visible = true;
		a();
		a(); // given back twice: counted once
		vi.advanceTimersByTime(COMPUTER_POLL_MS);
		await flush();
		expect(ask).toHaveBeenCalledTimes(3);
		b();
		expect(get(d.dots).d1).toBeUndefined();
		vi.advanceTimersByTime(COMPUTER_POLL_MS * 3);
		expect(ask).toHaveBeenCalledTimes(3);
	});

	it('a failed ask is said and drops the last answer (no old "connected" left standing)', async () => {
		const ask = vi.fn(async (_d: string): Promise<Record<string, ComputerState>> => ({ t1: { state: 'online', computerName: 'pgdev' } }));
		const d = createComputerDots({ computerStates: ask });
		d.watch('d1');
		await flush();
		expect(dotFor({ id: 't1' }, get(d.dots).d1, true).look).toBe('online');
		ask.mockRejectedValueOnce(new RunError('unreachable', { reason: 'Failed to fetch' }));
		vi.advanceTimersByTime(COMPUTER_POLL_MS);
		await flush();
		const dash = get(d.dots).d1;
		expect(dash.tiles).toBeUndefined();
		expect(dash.error).toContain("HOPS couldn't be reached");
		expect(dash.error).toContain('Failed to fetch');
		const dot = dotFor({ id: 't1' }, dash, true);
		expect(dot.look).toBe('unsure');
		expect(dot.text).toContain("HOPS couldn't say whether this tile's computer is connected");
	});

	it('signing in or out drops every answer at once and asks again; a slower old answer never lands', async () => {
		let release!: (v: Record<string, ComputerState>) => void;
		const ask = vi.fn(
			(_d: string) => new Promise<Record<string, ComputerState>>((r) => (release = r))
		);
		const d = createComputerDots({ computerStates: ask });
		d.watch('d1');
		const first = release;
		const again = d.refreshAll();
		expect(get(d.dots)).toEqual({});
		first({ gated: { state: 'online', computerName: 'pgdev' } }); // the signed-in answer, now out of date
		await flush();
		expect(get(d.dots).d1).toBeUndefined();
		release({});
		await again;
		expect(get(d.dots).d1).toEqual({ tiles: {} });
	});
});

describe('dotFor: what a tile shows', () => {
	const dash = {
		tiles: {
			on: { state: 'online', computerName: 'pgdev' },
			off: { state: 'offline', computerName: 'pgdev' },
			ghost: { state: 'unknown' },
			old: { state: 'outdated', computerName: 'nas' }
		} as Record<string, ComputerState>
	};

	it('green, red, red for a computer not set up here, red for a helper too old', () => {
		expect(dotFor({ id: 'on' }, dash, false)).toEqual({ look: 'online', text: "'pgdev' is connected." });
		expect(dotFor({ id: 'off' }, dash, false)).toEqual({
			look: 'offline',
			text: "'pgdev' is offline: this tile can't run until it connects."
		});
		expect(dotFor({ id: 'ghost' }, dash, false)).toEqual({ look: 'offline', text: "This tile's computer isn't set up on this HOPS." });
		expect(dotFor({ id: 'old' }, dash, false).look).toBe('offline');
		expect(dotFor({ id: 'old' }, dash, false).text).toContain("'nas' is too old");
	});

	it('grey while not known yet, or when HOPS left the tile out; never green', () => {
		expect(dotFor({ id: 'on' }, undefined, true).look).toBe('checking');
		expect(dotFor({ id: 'missing' }, dash, true).look).toBe('unsure');
	});

	it('a signed-in-only tile shows nothing at all while not signed in, whatever is known', () => {
		expect(dotFor({ id: 'on', signedInOnly: true }, dash, false)).toEqual({ look: 'none', text: '' });
		expect(dotFor({ id: 'on', signedInOnly: true }, undefined, false).look).toBe('none');
		expect(dotFor({ id: 'on', signedInOnly: true }, { error: 'x' }, false).look).toBe('none');
		expect(dotFor({ id: 'on', signedInOnly: true }, dash, true).look).toBe('online');
	});
});
