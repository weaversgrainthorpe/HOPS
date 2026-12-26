import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { createComputerDots, dotFor, COMPUTER_POLL_MS, COMPUTER_ASK_TIMEOUT_MS } from './computerDots';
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

// Fix round 1 (review M-1, M-2, L-1): a hung ask, a tab back from hidden, a dashboard let go and watched again.
describe('asks that hang, a page back from hidden, an old answer after a re-watch', () => {
	beforeEach(() => vi.useFakeTimers());
	afterEach(() => vi.useRealTimers());
	const green = { t1: { state: 'online', computerName: 'pgdev' } } as Record<string, ComputerState>;

	it('an ask with no answer is abandoned after 10 s and said: a green dot goes grey, never stays green', async () => {
		const signals: AbortSignal[] = [];
		const ask = vi.fn(async (_d: string, signal: AbortSignal): Promise<Record<string, ComputerState>> => {
			signals.push(signal);
			if (signals.length === 1) return green;
			return new Promise(() => {}); // hangs
		});
		const d = createComputerDots({ computerStates: ask });
		d.watch('d1');
		await vi.advanceTimersByTimeAsync(0);
		expect(dotFor({ id: 't1' }, get(d.dots).d1, true).look).toBe('online');
		await vi.advanceTimersByTimeAsync(COMPUTER_POLL_MS); // the second ask starts and hangs
		expect(ask).toHaveBeenCalledTimes(2);
		expect(dotFor({ id: 't1' }, get(d.dots).d1, true).look).toBe('online');
		await vi.advanceTimersByTimeAsync(COMPUTER_ASK_TIMEOUT_MS);
		const dot = dotFor({ id: 't1' }, get(d.dots).d1, true);
		expect(dot.look).toBe('unsure');
		expect(dot.text).toContain("HOPS didn't answer within 10 seconds.");
		expect(signals[1].aborted).toBe(true); // the request itself is ended, not left holding a connection
	});

	it('the timer never starts a second ask while one is still under way', async () => {
		const ask = vi.fn((_d: string, _s: AbortSignal) => new Promise<Record<string, ComputerState>>(() => {}));
		const d = createComputerDots({ computerStates: ask, timeoutMs: 60_000 });
		d.watch('d1');
		await vi.advanceTimersByTimeAsync(COMPUTER_POLL_MS * 3);
		expect(ask).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(60_000); // timed out: the next tick asks again
		expect(ask.mock.calls.length).toBeGreaterThan(1);
	});

	it('back from hidden: asks at once, and an answer older than a poll period is not shown meanwhile', async () => {
		let visible = true;
		let back: () => void = () => {};
		let t = 0;
		const ask = vi.fn(async (_d: string, _s: AbortSignal) => green);
		const d = createComputerDots({
			computerStates: ask,
			visible: () => visible,
			onVisible: (cb) => ((back = cb), () => {}),
			now: () => t
		});
		d.watch('d1');
		await vi.advanceTimersByTimeAsync(0);
		expect(ask).toHaveBeenCalledTimes(1);
		visible = false;
		t += 3_600_000;
		await vi.advanceTimersByTimeAsync(COMPUTER_POLL_MS * 4);
		expect(ask).toHaveBeenCalledTimes(1);
		visible = true;
		let release!: (v: Record<string, ComputerState>) => void;
		ask.mockImplementationOnce(() => new Promise((r) => (release = r)));
		back();
		expect(ask).toHaveBeenCalledTimes(2); // at once, not at the next tick
		expect(get(d.dots).d1).toBeUndefined(); // the hour-old green is gone: grey "checking"
		release({ t1: { state: 'offline', computerName: 'pgdev' } });
		await vi.advanceTimersByTimeAsync(0);
		expect(dotFor({ id: 't1' }, get(d.dots).d1, true).look).toBe('offline');
	});

	it('let go and watched again: an answer from the first watch never lands over the newer one', async () => {
		const releases: ((v: Record<string, ComputerState>) => void)[] = [];
		const ask = vi.fn((_d: string, _s: AbortSignal) => new Promise<Record<string, ComputerState>>((r) => releases.push(r)));
		const d = createComputerDots({ computerStates: ask });
		d.watch('d1')();
		d.watch('d1');
		releases[1]({ t1: { state: 'offline', computerName: 'pgdev' } });
		await vi.advanceTimersByTimeAsync(0);
		releases[0](green);
		await vi.advanceTimersByTimeAsync(0);
		expect(dotFor({ id: 't1' }, get(d.dots).d1, true).look).toBe('offline');
	});
});

describe('dotFor: what a tile shows', () => {
	const dash = {
		tiles: {
			on: { state: 'online', computerName: 'pgdev' },
			off: { state: 'offline', computerName: 'pgdev' },
			ghost: { state: 'unknown' },
			old: { state: 'outdated', computerName: 'nas' },
			gone: { state: 'uninstalled', computerName: 'nas' }
		} as Record<string, ComputerState>
	};

	it('green, red, red for a computer not set up here, red for a helper too old', () => {
		expect(dotFor({ id: 'on', script: { signedInOnly: false } }, dash, false)).toEqual({ look: 'online', text: "\"pgdev\" is connected." });
		expect(dotFor({ id: 'off', script: { signedInOnly: false } }, dash, false)).toEqual({
			look: 'offline',
			text: "\"pgdev\" is offline: this tile can't run until it connects."
		});
		expect(dotFor({ id: 'ghost', script: { signedInOnly: false } }, dash, true)).toEqual({ look: 'offline', text: "This tile's computer isn't set up on this HOPS." });
		expect(dotFor({ id: 'old', script: { signedInOnly: false } }, dash, false).look).toBe('offline');
		expect(dotFor({ id: 'old', script: { signedInOnly: false } }, dash, true).text).toContain("\"nas\" is too old");
		expect(dotFor({ id: 'gone', script: { signedInOnly: false } }, dash, true).text).toContain('was uninstalled from "nas"');
	});

	// Task 6.1, R5-8: a visitor can't set a computer up, so the dot says who can.
	it.each(['ghost', 'old', 'gone'])('not signed in, a computer that has to be set up (%s): red, and who to tell', (id) => {
		expect(dotFor({ id, script: { signedInOnly: false } }, dash, false)).toEqual({
			look: 'offline',
			text: "This tile can't run: the computer it runs on isn't set up for it now. Tell whoever runs this HOPS."
		});
	});

	it('signed out, a tile without signedInOnly is signed-in only (safe by default): no dot', () => {
		expect(dotFor({ id: 'on' }, dash, false)).toEqual({ look: 'none', text: '' });
		expect(dotFor({ id: 'on', script: { signedInOnly: true } }, dash, false)).toEqual({ look: 'none', text: '' });
		expect(dotFor({ id: 'on' }, dash, true).look).toBe('online');
	});

	it('grey while not known yet, or when HOPS left the tile out; never green', () => {
		expect(dotFor({ id: 'on' }, undefined, true).look).toBe('checking');
		expect(dotFor({ id: 'missing' }, dash, true).look).toBe('unsure');
	});

	// Fix round 2 (R1-M1): HOPS answers for the saved tile; in the editor the tile may not be that yet.
	describe('a tile being edited', () => {
		const saved = { tiles: { t1: { state: 'online', computer: 'h1', computerName: 'pgdev' } } as Record<string, ComputerState> };

		it('another computer chosen, unsaved: grey, "Save the dashboard…" naming the new one, never the old green or name', () => {
			const dot = dotFor({ id: 't1', script: { computer: 'h2' } }, saved, true, { inEditor: true, computerName: 'nas' });
			expect(dot).toEqual({ look: 'unsure', text: "Save the dashboard to see whether \"nas\" is connected." });
			expect(dot.text).not.toContain('pgdev');
			// The page doesn't know the name: the id, still never the old computer.
			expect(dotFor({ id: 't1', script: { computer: 'h2' } }, saved, true, { inEditor: true }).text).toBe(
				"Save the dashboard to see whether \"h2\" is connected."
			);
		});

		it('a new tile HOPS has no answer for: grey, "Save the dashboard…", never "Reload the page"', () => {
			const dot = dotFor({ id: 'new', script: { computer: 'h2' } }, saved, true, { inEditor: true, computerName: 'nas' });
			expect(dot).toEqual({ look: 'unsure', text: "Save the dashboard to see whether \"nas\" is connected." });
			expect(dotFor({ id: 'new' }, saved, true, { inEditor: true }).text).toBe(
				"Choose this tile's computer, then save the dashboard to see whether it is connected."
			);
		});

		it('a saved tile with no computer, one chosen and not saved yet: grey "Save…", not the saved red (R2-L1)', () => {
			const none = { tiles: { t1: { state: 'unknown', computer: '' } } as Record<string, ComputerState> };
			expect(dotFor({ id: 't1', script: { computer: 'h2' } }, none, true, { inEditor: true, computerName: 'nas' })).toEqual({
				look: 'unsure',
				text: "Save the dashboard to see whether \"nas\" is connected."
			});
			// An older answer without the field counts as "no computer" too.
			const old = { tiles: { t1: { state: 'unknown' } } as Record<string, ComputerState> };
			expect(dotFor({ id: 't1', script: { computer: 'h2' } }, old, true, { inEditor: true }).look).toBe('unsure');
			expect(dotFor({ id: 't1' }, none, true, { inEditor: true }).look).toBe('offline');
		});

		it('the saved computer: its state as usual; outside the editor a changed tile says reload, never the other state', () => {
			expect(dotFor({ id: 't1', script: { computer: 'h1' } }, saved, true, { inEditor: true }).look).toBe('online');
			const view = dotFor({ id: 't1', script: { computer: 'h2' } }, saved, true);
			expect(view.look).toBe('unsure');
			expect(view.text).not.toContain('pgdev');
		});
	});

	it('a signed-in-only tile shows nothing at all while not signed in, whatever is known', () => {
		expect(dotFor({ id: 'on', script: { signedInOnly: true } }, dash, false)).toEqual({ look: 'none', text: '' });
		expect(dotFor({ id: 'on', script: { signedInOnly: true } }, undefined, false).look).toBe('none');
		expect(dotFor({ id: 'on', script: { signedInOnly: true } }, { error: 'x' }, false).look).toBe('none');
		expect(dotFor({ id: 'on', script: { signedInOnly: true } }, dash, true).look).toBe('online');
	});
});
