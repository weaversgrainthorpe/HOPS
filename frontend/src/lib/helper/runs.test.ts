import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { createRuns, endText, formatDuration, limitText, tileInfo, type RunsDeps } from './runs';
import { HelperError, type EndInfo, type RunEvent, type RunInfo } from './client';
import type { Entry } from '$lib/types';

// The per-page state of SSH script runs (keyed by tileKey = <dashboardId>/<tileId>): one run per
// tile, the pop-up or the toasts, the end line for every status, the no-helper message per state,
// and reattaching after a reload with ONE activeRuns call.

function fakeDeps() {
	const streams = new Map<string, (e: RunEvent) => void>();
	const stopFns = new Map<string, ReturnType<typeof vi.fn>>();
	const toasts: { kind: string; text: string }[] = [];
	const store = new Map<string, string>();
	const deps = {
		startRun: vi.fn(async (_action: string, tileKey: string) => ({ runId: `run-${tileKey}`, existing: false })),
		streamRun: vi.fn((runId: string, on: (e: RunEvent) => void) => {
			streams.set(runId, on);
			const stop = vi.fn();
			stopFns.set(runId, stop);
			return stop;
		}),
		stopRun: vi.fn(async () => {}),
		activeRuns: vi.fn(async (): Promise<RunInfo[]> => []),
		findHelper: vi.fn(async () => ({ state: 'not-found' as const })),
		confirm: vi.fn(async () => true),
		toast: {
			info: (t: string) => toasts.push({ kind: 'info', text: t }),
			success: (t: string) => toasts.push({ kind: 'success', text: t }),
			error: (t: string) => toasts.push({ kind: 'error', text: t }),
			warning: (t: string) => toasts.push({ kind: 'warning', text: t })
		},
		now: () => 1_000_000,
		flushMs: 0,
		storage: () => ({
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => void store.set(k, v),
			removeItem: (k: string) => void store.delete(k)
		})
	} satisfies RunsDeps;
	return { deps, streams, stopFns, toasts, store };
}

const tile = (over: Partial<Entry> = {}): Entry =>
	({
		id: 't1',
		type: 'sshScript',
		name: 'Restart Plex',
		action: 'restart-plex',
		url: '',
		icon: '',
		openMode: 'newtab',
		size: 'medium',
		...over
	}) as Entry;

const KEY = 'd1/t1';
const end = (over: Partial<EndInfo> & Pick<EndInfo, 'status'>): RunEvent => ({ type: 'end', seq: 99, durationMs: 2300, ...over }) as RunEvent;
const settle = () => new Promise((r) => setTimeout(r, 5));

describe('endText: each end status has its own words', () => {
	const ctx = { action: 'restart-plex', stopAfterMinutes: 5 };
	it.each<[EndInfo, string]>([
		[{ status: 'finished', exitCode: 0, durationMs: 2300 }, 'Finished in 2.3 s'],
		[{ status: 'failed', exitCode: 3, durationMs: 2300 }, 'Failed (exit 3) after 2.3 s'],
		[{ status: 'stopped', durationMs: 2300 }, 'Stopped by you'],
		[{ status: 'timed-out', durationMs: 300000 }, 'Stopped after its time limit (5 minutes)'],
		[{ status: 'could-not-start', durationMs: 0, reason: 'permission denied' }, "Couldn't start: permission denied"],
		[{ status: 'missing-action', durationMs: 0 }, "This computer's HOPS actions folder has no script called 'restart-plex'"]
	])('%o → %s', (e, want) => {
		expect(endText(e, ctx)).toBe(want);
	});

	it('a time limit of whole hours reads in hours; an unknown one is left out', () => {
		expect(endText({ status: 'timed-out', durationMs: 1 }, { action: 'x', stopAfterMinutes: 120 })).toBe(
			'Stopped after its time limit (2 hours)'
		);
		expect(endText({ status: 'timed-out', durationMs: 1 }, { action: 'x' })).toBe('Stopped after its time limit');
	});

	it('could-not-start with no reason still says so', () => {
		expect(endText({ status: 'could-not-start', durationMs: 0 }, { action: 'x' })).toBe("Couldn't start: no reason was given");
	});

	it('durations and limits read naturally', () => {
		expect(formatDuration(2300)).toBe('2.3 s');
		expect(formatDuration(65_000)).toBe('1 min 5 s');
		expect(formatDuration(3_725_000)).toBe('1 h 2 min');
		expect(limitText(1)).toBe('1 minute');
		expect(limitText(60)).toBe('1 hour');
		expect(limitText(90)).toBe('90 minutes');
	});
});

describe('tileInfo', () => {
	it('reads the SSH script fields with their defaults (show output on, run at once, no limit)', () => {
		expect(tileInfo(tile(), 'd1')).toEqual({
			key: KEY,
			name: 'Restart Plex',
			action: 'restart-plex',
			showOutput: true,
			whenClicked: 'run',
			stopAfterMinutes: undefined
		});
		expect(tileInfo(tile({ showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 5 }), 'd1')).toMatchObject({
			showOutput: false,
			whenClicked: 'confirm',
			stopAfterMinutes: 5
		});
	});
});

describe('running a tile', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('Run: starts at once with the tile key and the limit in seconds, opens the pop-up and shows lines as they come', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ stopAfterMinutes: 5 }), 'd1'));
		expect(f.deps.confirm).not.toHaveBeenCalled();
		expect(f.deps.startRun).toHaveBeenCalledWith('restart-plex', KEY, 300);
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'out', seq: 1, line: 'hello' });
		on({ type: 'err', seq: 2, line: 'warning: x' });
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.phase).toBe('running');
		expect(run.lines.map(({ kind, text }) => ({ kind, text }))).toEqual([
			{ kind: 'out', text: 'hello' },
			{ kind: 'err', text: 'warning: x' }
		]);
		expect(new Set(run.lines.map((l) => l.id)).size).toBe(2);
		on(end({ status: 'finished', exitCode: 0 }));
		await settle();
		expect(get(r.runs)[KEY].phase).toBe('ended');
		expect(get(r.runs)[KEY].end?.status).toBe('finished');
		// The pop-up is open: it shows the end, so no toast as well.
		expect(f.toasts).toEqual([]);
	});

	it('Confirm, then run: asks "Run \'<name>\' on this computer?" with Run and Cancel; Cancel runs nothing', async () => {
		f.deps.confirm.mockResolvedValueOnce(false);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ whenClicked: 'confirm' }), 'd1'));
		expect(f.deps.confirm).toHaveBeenCalledWith(
			expect.objectContaining({ message: "Run 'Restart Plex' on this computer?", confirmText: 'Run', cancelText: 'Cancel' })
		);
		expect(f.deps.startRun).not.toHaveBeenCalled();
		expect(get(r.popup)).toBeNull();
		expect(get(r.runs)[KEY]).toBeUndefined();

		await r.run(tileInfo(tile({ whenClicked: 'confirm' }), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
	});

	it('two clicks give one run; clicking a running tile reopens its pop-up', async () => {
		let release!: (v: { runId: string; existing: boolean }) => void;
		f.deps.startRun.mockImplementationOnce(() => new Promise((res) => (release = res)));
		const r = createRuns(f.deps);
		const first = r.run(tileInfo(tile(), 'd1'));
		const second = r.run(tileInfo(tile(), 'd1'));
		release({ runId: 'r1', existing: false });
		await Promise.all([first, second]);
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
		r.closePopup();
		expect(get(r.popup)).toBeNull();
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
	});

	it('a tile whose run has ended runs again on the next click', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get(`run-${KEY}`)!(end({ status: 'finished', exitCode: 0 }));
		await settle();
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(2);
		expect(get(r.runs)[KEY].lines).toEqual([]);
	});

	it('the pop-up closed while running: the end still comes as a toast', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		r.closePopup();
		f.streams.get(`run-${KEY}`)!(end({ status: 'failed', exitCode: 3 }));
		await settle();
		expect(f.toasts).toEqual([{ kind: 'error', text: "'Restart Plex' failed (exit 3)" }]);
	});

	describe('Show the output off: toasts only', () => {
		it.each<[Partial<EndInfo> & Pick<EndInfo, 'status'>, { kind: string; text: string }]>([
			[{ status: 'finished', exitCode: 0 }, { kind: 'success', text: "'Restart Plex' finished" }],
			[{ status: 'failed', exitCode: 3 }, { kind: 'error', text: "'Restart Plex' failed (exit 3)" }],
			[{ status: 'timed-out' }, { kind: 'error', text: "'Restart Plex': Stopped after its time limit" }],
			[{ status: 'missing-action' }, { kind: 'error', text: "'Restart Plex': This computer's HOPS actions folder has no script called 'restart-plex'" }],
			[{ status: 'could-not-start', reason: 'exec format error' }, { kind: 'error', text: "'Restart Plex': Couldn't start: exec format error" }]
		])('%o', async (e, want) => {
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
			expect(get(r.popup)).toBeNull();
			expect(f.toasts).toEqual([
				{ kind: 'info', text: "'Restart Plex' is starting…" },
				{ kind: 'info', text: "'Restart Plex' is running…" }
			]);
			f.streams.get(`run-${KEY}`)!(end(e));
			await settle();
			expect(f.toasts[2]).toEqual(want);
		});

		it('clicking the running tile shows its pop-up (timer and Stop), without the output', async () => {
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
			await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
			expect(f.deps.startRun).toHaveBeenCalledTimes(1);
			expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		});

		it('a start that fails is always shown, as an error toast with the reason', async () => {
			f.deps.startRun.mockRejectedValueOnce(new HelperError('no-answer', "The script may have started; clicking again won't start a second copy for this tile."));
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
			expect(f.toasts.at(-1)?.kind).toBe('error');
			expect(f.toasts.at(-1)?.text).toContain("'Restart Plex' didn't start: The HOPS helper didn't answer in time.");
			expect(f.toasts.at(-1)?.text).toContain('The script may have started');
		});
	});

	it('a start that fails with output on: the pop-up says so with the message and the reason', async () => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError('internal', 'disk full'));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		const run = get(r.runs)[KEY];
		expect(run.phase).toBe('failed-to-start');
		expect(run.error).toEqual({ message: 'Something went wrong inside the HOPS helper.', reason: 'disk full' });
	});

	it('a lost stream is shown (never a silent stop): the pop-up keeps the lines and says the script may still run', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'out', seq: 1, line: 'a' });
		on({ type: 'error', error: new HelperError('stream-lost', 'connection reset') });
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.phase).toBe('lost');
		expect(run.lines).toHaveLength(1);
		expect(run.error?.message).toContain('The script may still be running.');
	});

	it('Stop asks the helper to stop the run; a refused stop is shown', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		await r.stop(KEY);
		expect(f.deps.stopRun).toHaveBeenCalledWith(`run-${KEY}`);
		f.deps.stopRun.mockRejectedValueOnce(new HelperError('no-such-run'));
		await r.stop(KEY);
		expect(get(r.runs)[KEY].stopError?.message).toBe(
			'The HOPS helper no longer has this run. Finished runs are kept for 10 minutes.'
		);
	});

	it('a run that existed already (another browser tab) is followed, not started twice', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r9', existing: true });
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.streamRun).toHaveBeenCalledWith('r9', expect.any(Function));
		expect(get(r.runs)[KEY].runId).toBe('r9');
	});

	it("keeps the helper's trimmed note apart and shows only the newest lines when there are very many", async () => {
		const r = createRuns({ ...f.deps, maxLines: 3 });
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'out', seq: 4, line: '… earlier output trimmed (2048 KB)' });
		for (let i = 5; i < 10; i++) on({ type: 'out', seq: i, line: `l${i}` });
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.trimNote).toBe('… earlier output trimmed (2048 KB)');
		expect(run.lines.map((l) => l.text)).toEqual(['l7', 'l8', 'l9']);
		expect(run.hiddenLines).toBe(2);
	});
});

describe('no HOPS helper: a pop-up with the state\'s own wording and the link to /helper', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('not connected (nothing kept): looks once to say why — not on this device', async () => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError('not-connected'));
		f.deps.findHelper.mockResolvedValueOnce({ state: 'not-found' });
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
		const p = get(r.popup);
		expect(p).toMatchObject({
			kind: 'no-helper',
			name: 'Restart Plex',
			lead: "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."
		});
		expect(f.deps.findHelper).toHaveBeenCalledTimes(1);
		expect(get(r.runs)[KEY]).toBeUndefined();
		// Only the "starting" toast: no "is running…" for a run that never started.
		expect(f.toasts).toEqual([{ kind: 'info', text: "'Restart Plex' is starting…" }]);
	});

	it('found but this browser is not connected', async () => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError('not-connected'));
		f.deps.findHelper.mockResolvedValueOnce({ state: 'found-not-connected' } as never);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toMatchObject({
			kind: 'no-helper',
			lead: "This tile runs 'restart-plex' through the HOPS helper. It's on this computer, but this browser isn't connected to it yet."
		});
	});

	it.each([
		['not-found', "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."],
		['unsupported-device', "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."],
		['unsupported-os', "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."],
		['blocked', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."],
		['wrong-app', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."],
		['helper-outdated', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."],
		['unverified-helper', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."],
		['storage-unavailable', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."]
	] as const)('%s: its lead, then the client\'s own message and detail', async (code, lead) => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError(code, 'the detail'));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const p = get(r.popup);
		expect(p).toMatchObject({ kind: 'no-helper', lead, message: new HelperError(code).message, detail: 'the detail' });
		// Only a lost connection needs a look; these already say the state.
		expect(f.deps.findHelper).not.toHaveBeenCalled();
	});

	it('a connected browser (the error keeps the prompt flag): the hint shows without any extra look (I-3)', async () => {
		const e = new HelperError('not-found', "Something on ports 47821, 47822, 47823 didn't answer.");
		e.promptPossible = true;
		e.wasConnected = true;
		f.deps.startRun.mockRejectedValueOnce(e);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toMatchObject({ kind: 'no-helper', promptHint: true });
		expect(f.deps.findHelper).not.toHaveBeenCalled();
	});

	it('a browser that was connected, whose helper is not running: "isn\'t running on this computer"', async () => {
		const e = new HelperError('not-found', 'The HOPS helper stopped answering (Failed to fetch).');
		e.wasConnected = true;
		f.deps.startRun.mockRejectedValueOnce(e);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toMatchObject({
			kind: 'no-helper',
			lead: "This tile runs 'restart-plex' through the HOPS helper, which isn't running on this computer."
		});
	});

	it('the browser-prompt hint shows when the client says the browser may have been asking', async () => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError('not-connected'));
		f.deps.findHelper.mockResolvedValueOnce({ state: 'not-found', promptPossible: true } as never);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toMatchObject({ kind: 'no-helper', promptHint: true });
	});
});

describe('reattaching after a reload', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('asks the helper once, puts the markers back and follows each running run', async () => {
		f.deps.activeRuns.mockResolvedValue([
			{ runId: 'r1', tileKey: KEY, action: 'restart-plex', startedAt: '1970-01-01T00:16:00Z', state: 'running' },
			{ runId: 'r2', tileKey: 'd2/x', action: 'other', startedAt: '1970-01-01T00:16:00Z', state: 'running' }
		]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await Promise.all([r.reattach(), r.reattach()]);
		await r.reattach();
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(1);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1', name: 'Restart Plex', startedAt: 960_000 });
		// A run of a tile not on this page is followed under its action's name.
		expect(get(r.runs)['d2/x']).toMatchObject({ phase: 'running', name: 'other' });
		expect(get(r.popup)).toBeNull();
		f.streams.get('r1')!(end({ status: 'finished', exitCode: 0 }));
		await settle();
		expect(f.toasts).toEqual([{ kind: 'success', text: "'Restart Plex' finished" }]);
		// Clicking it now runs it again.
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
	});

	it('a run this tab was following that ended during the reload: its end still shows, once', async () => {
		const r1 = createRuns(f.deps);
		await r1.run(tileInfo(tile(), 'd1'));
		// The page reloads before the end arrives.
		f.deps.activeRuns.mockResolvedValue([
			{
				runId: `run-${KEY}`,
				tileKey: KEY,
				action: 'restart-plex',
				startedAt: '1970-01-01T00:16:00Z',
				state: 'failed',
				end: { status: 'failed', exitCode: 3, durationMs: 1000 }
			},
			{ runId: 'old', tileKey: 'd1/t9', action: 'x', startedAt: '1970-01-01T00:16:00Z', state: 'finished', end: { status: 'finished', durationMs: 1 } }
		]);
		const r2 = createRuns(f.deps);
		r2.register(tileInfo(tile(), 'd1'));
		await r2.reattach();
		expect(f.toasts).toEqual([{ kind: 'error', text: "'Restart Plex' failed (exit 3)" }]);
		const r3 = createRuns(f.deps);
		await r3.reattach();
		expect(f.toasts).toHaveLength(1);
	});

	it('not connected: nothing to reattach, and nothing said', async () => {
		f.deps.activeRuns.mockRejectedValue(new HelperError('not-connected'));
		const r = createRuns(f.deps);
		await r.reattach();
		expect(f.toasts).toEqual([]);
	});

	it('any other failure is said (never a silent "nothing is running")', async () => {
		f.deps.activeRuns.mockRejectedValue(new HelperError('not-found', 'connection refused'));
		const r = createRuns(f.deps);
		await r.reattach();
		expect(f.toasts).toHaveLength(1);
		expect(f.toasts[0].kind).toBe('warning');
		expect(f.toasts[0].text).toContain("HOPS couldn't check whether SSH scripts started from this browser are still running");
		expect(f.toasts[0].text).toContain("HOPS can't find the HOPS helper on this computer.");
	});

	it('never looks for the helper itself: one activeRuns call is all', async () => {
		const r = createRuns(f.deps);
		await r.reattach();
		expect(f.deps.findHelper).not.toHaveBeenCalled();
	});
});

describe('fix round 1', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('I-1: lines of 64 KiB with no newline: about 1 MiB is kept, never more, and what went is counted', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		const chunk = 'x'.repeat(64 * 1024);
		for (let i = 1; i <= 80; i++) on({ type: 'out', seq: i, line: chunk }); // 5 MiB
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.keptBytes).toBeLessThanOrEqual(1024 * 1024);
		expect(run.lines.reduce((n, l) => n + l.text.length + 1, 0)).toBe(run.keptBytes);
		expect(run.lines.length).toBe(15);
		expect(run.hiddenLines).toBe(65);
		expect(run.hiddenBytes).toBe(65 * (64 * 1024 + 1));
	});

	it('I-1: a line longer than 64 KiB is cut, so one line never exceeds the cap', async () => {
		const r = createRuns({ ...f.deps, maxBytes: 100_000 });
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get(`run-${KEY}`)!({ type: 'out', seq: 1, line: 'y'.repeat(500_000) });
		await settle();
		expect(get(r.runs)[KEY].lines[0].text.length).toBe(64 * 1024);
	});

	it('I-1: output off keeps no lines, only the end', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ showOutput: false }), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		for (let i = 1; i <= 50; i++) on({ type: 'out', seq: i, line: 'line' });
		await settle();
		expect(get(r.runs)[KEY].lines).toEqual([]);
		on(end({ status: 'finished', exitCode: 0 }));
		await settle();
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended', lines: [], keptBytes: 0 });
	});

	it('I-1: an ended run lets its output go once its pop-up is closed, or when its end came as a toast', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'out', seq: 1, line: 'a' });
		on(end({ status: 'finished', exitCode: 0 }));
		await settle();
		expect(get(r.runs)[KEY].lines).toHaveLength(1); // the pop-up shows it
		r.closePopup();
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended', lines: [], end: { status: 'finished' } });

		const t2 = tileInfo(tile({ id: 't2' }), 'd1');
		await r.run(t2);
		r.closePopup();
		const on2 = f.streams.get('run-d1/t2')!;
		on2({ type: 'out', seq: 1, line: 'b' });
		on2(end({ status: 'failed', exitCode: 1 }));
		await settle();
		expect(get(r.runs)['d1/t2']).toMatchObject({ phase: 'ended', lines: [] });
	});

	it('I-2: the pop-up opens at once, "starting", before the helper answers; another click reopens it, never silently ignored', async () => {
		let release!: (v: { runId: string; existing: boolean }) => void;
		f.deps.startRun.mockImplementationOnce(() => new Promise((res) => (release = res)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile(), 'd1'));
		await settle();
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		expect(get(r.runs)[KEY].phase).toBe('starting');
		r.closePopup();
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		release({ runId: 'r1', existing: false });
		await p;
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
	});

	it('I-2: still starting after a while: the browser-prompt hint (pop-up flag; output off: a toast)', async () => {
		f.deps.startRun.mockImplementation(() => new Promise(() => {}));
		const r = createRuns({ ...f.deps, slowStartMs: 5 });
		void r.run(tileInfo(tile(), 'd1'));
		void r.run(tileInfo(tile({ id: 't2', showOutput: false }), 'd1'));
		await new Promise((res) => setTimeout(res, 30));
		expect(get(r.runs)[KEY].slowStart).toBe(true);
		expect(f.toasts.map((t) => t.text)).toContain(
			"'Restart Plex' is still starting. Your browser may be asking whether HOPS can reach programs on this computer. Choose Allow."
		);
	});

	it('I-2: a start that fails with output on says which failure, in the pop-up already open', async () => {
		f.deps.startRun.mockRejectedValueOnce(new HelperError('rate-limited', 'slow down'));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'failed-to-start', error: { message: new HelperError('rate-limited').message, reason: 'slow down' } });
	});

	it('reattach failure: one toast per browser tab session, a quiet marker each time; cleared once a run starts', async () => {
		f.deps.activeRuns.mockRejectedValue(new HelperError('not-found', 'refused'));
		const r1 = createRuns(f.deps);
		await r1.reattach();
		expect(get(r1.reattachProblem)).toMatchObject({ message: new HelperError('not-found').message });
		const r2 = createRuns(f.deps); // the next page load in the same tab
		await r2.reattach();
		expect(get(r2.reattachProblem)).not.toBeNull();
		expect(f.toasts.filter((t) => t.kind === 'warning')).toHaveLength(1);
		f.deps.activeRuns.mockResolvedValue([]);
		await r2.run(tileInfo(tile(), 'd1'));
		await settle();
		expect(get(r2.reattachProblem)).toBeNull();
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(3); // r1, r2, and once more after the helper answered
	});

	it('M-1: a run the helper already had (another tab) is timed from its real start', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r9', existing: true });
		f.deps.activeRuns.mockResolvedValueOnce([
			{ runId: 'r9', tileKey: KEY, action: 'restart-plex', startedAt: '1970-01-01T00:10:00Z', state: 'running' }
		]);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(get(r.runs)[KEY].startedAt).toBe(600_000);
	});

	it('M-5: a reattached run takes its tile\'s settings when the tile is drawn, even with the same name as its action', async () => {
		f.deps.activeRuns.mockResolvedValue([
			{ runId: 'r1', tileKey: KEY, action: 'restart-plex', startedAt: '1970-01-01T00:16:00Z', state: 'running' }
		]);
		const r = createRuns(f.deps);
		await r.reattach();
		r.register(tileInfo(tile({ name: 'restart-plex', showOutput: false, stopAfterMinutes: 5 }), 'd1'));
		expect(get(r.runs)[KEY]).toMatchObject({ name: 'restart-plex', showOutput: false, stopAfterMinutes: 5 });
	});

	it('R1-I1: while the click looks for the helper, the pop-up stays ("Looking for…"), with the hint; clicks reopen it', async () => {
		let resolve!: (r: { state: 'not-found'; promptPossible?: boolean }) => void;
		let prompt: (() => void) | undefined;
		f.deps.startRun.mockRejectedValueOnce(new HelperError('not-connected'));
		f.deps.findHelper.mockImplementationOnce(((o?: { onPrompt?: () => void }) => {
			prompt = o?.onPrompt;
			return new Promise((res) => (resolve = res));
		}) as never);
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile(), 'd1'));
		await settle();
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'starting', looking: true });
		r.closePopup();
		await r.run(tileInfo(tile(), 'd1')); // a further click reopens it
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		expect(f.deps.findHelper).toHaveBeenCalledTimes(1);
		prompt?.(); // the browser may be asking
		expect(get(r.runs)[KEY].slowStart).toBe(true);
		resolve({ state: 'not-found' });
		await p;
		expect(get(r.popup)).toMatchObject({ kind: 'no-helper', promptHint: true });
		expect(get(r.runs)[KEY]).toBeUndefined();
	});

	it('R1-M1: the note says which limit trimmed: the line count or the size', async () => {
		const r = createRuns({ ...f.deps, maxLines: 3, maxBytes: 1000 });
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		for (let i = 1; i <= 5; i++) on({ type: 'out', seq: i, line: 'short' });
		await settle();
		expect(get(r.runs)[KEY].trimmedBy).toEqual({ lines: 3 });
		on({ type: 'out', seq: 6, line: 'z'.repeat(990) });
		await settle();
		expect(get(r.runs)[KEY].trimmedBy).toEqual({ lines: 3, bytes: 1000 });
	});

	it('R1-M2: a line over 64 KiB is cut, and the cut is counted', async () => {
		const r = createRuns({ ...f.deps, maxBytes: 10_000_000 });
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get(`run-${KEY}`)!({ type: 'out', seq: 1, line: 'y'.repeat(100_000) });
		await settle();
		expect(get(r.runs)[KEY]).toMatchObject({ cutLines: 1, cutChars: 100_000 - 64 * 1024 });
	});
});

