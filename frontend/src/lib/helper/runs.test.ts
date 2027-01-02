import { readFileSync } from 'node:fs';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { formatDuration, formatMinutes } from '#lib/utils/dateTime.ts';
import { createRuns, endText, runOutcome, runStatus, tileInfo, vanishedShown, type OtherEnd, type RunsDeps, type TileRun } from './runs';
import { RunError, type EndInfo, type RunEvent, type RunInfo } from './runApi';
import type { TileItem } from '#lib/types/index.ts';
import type { Script } from '#lib/generated/wire.ts';

// The per-page state of remote script runs (keyed by tileKey = <dashboardId>/<tileId>): runs go through
// HOPS by tile id, one run per tile, the pop-up or the toasts, the end line for every status, each
// refusal in its own words, and what runs on a dashboard (at once, then polled).

function fakeDeps() {
	const streams = new Map<string, (e: RunEvent) => void>();
	const stopFns = new Map<string, ReturnType<typeof vi.fn>>();
	const toasts: { kind: string; text: string }[] = [];
	const store = new Map<string, string>();
	let signedIn = true;
	const clock = { t: 1_000_000 };
	const deps = {
		checkTile: vi.fn(async (_tileId: string, _dashboardId: string) => ({ computer: 'h1', computerName: 'pgdev' })),
		startRun: vi.fn(async (tileId: string, dashboardId: string) => ({ runId: `run-${dashboardId}/${tileId}`, existing: false })),
		streamRun: vi.fn((runId: string, on: (e: RunEvent) => void) => {
			streams.set(runId, on);
			const stop = vi.fn();
			stopFns.set(runId, stop);
			return stop;
		}),
		stopRun: vi.fn(async (_runId: string) => {}),
		activeRuns: vi.fn(async (_dashboardId: string): Promise<RunInfo[]> => []),
		confirm: vi.fn(async (_o: { title: string; message: string; confirmText: string; cancelText: string }) => true),
		toast: {
			info: (t: string) => toasts.push({ kind: 'info', text: t }),
			success: (t: string) => toasts.push({ kind: 'success', text: t }),
			error: (t: string) => toasts.push({ kind: 'error', text: t }),
			warning: (t: string) => toasts.push({ kind: 'warning', text: t })
		},
		now: () => clock.t,
		signedIn: () => signedIn,
		sessionExpired: vi.fn(),
		bootId: vi.fn((): string | undefined => 'boot-1'),
		flushMs: 0,
		storage: () => ({
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => void store.set(k, v),
			removeItem: (k: string) => void store.delete(k)
		})
	} satisfies RunsDeps;
	return { deps, streams, stopFns, toasts, store, clock, signOut: () => (signedIn = false) };
}

// A remote script tile; `over.script` changes some of its script part.
const tile = (over: Omit<Partial<TileItem>, 'script'> & { script?: Partial<Script> } = {}): TileItem =>
	({
		id: 't1',
		kind: 'script',
		name: 'Restart Plex',
		icon: '',
		size: 'medium',
		...over,
		// open to all (a script part is always sent with signedInOnly)
		script: { computer: 'h1', action: 'restart-plex', signedInOnly: false, showOutput: true, whenClicked: 'run', ...over.script }
	}) as TileItem;

const KEY = 'd1/t1';
const end = (over: Partial<EndInfo> & Pick<EndInfo, 'status'>): RunEvent => ({ type: 'end', seq: 99, durationMs: 2300, ...over }) as RunEvent;
const settle = () => new Promise((r) => setTimeout(r, 5));
const info = (over: Partial<RunInfo> & Pick<RunInfo, 'runId' | 'tileId'>): RunInfo => ({
	action: 'restart-plex',
	computer: 'h1',
	computerName: 'pgdev',
	startedAt: '1970-01-01T00:16:00Z',
	state: 'running',
	...over
});

/** HOPS lists a run as ended: how this page hears the end of a run whose pop-up isn't open. */
const listEnd = (f: ReturnType<typeof fakeDeps>, runId: string, tileId: string, e: Partial<EndInfo> & Pick<EndInfo, 'status'>) =>
	f.deps.activeRuns.mockResolvedValue([info({ runId, tileId, state: e.status, end: { durationMs: 2300, ...e } })]);

describe('endText: each end but finished and failed has its own words', () => {
	const ctx: { action: string; stopAfterMinutes?: number } = { action: 'restart-plex', stopAfterMinutes: 5 };
	type Other = EndInfo & { status: OtherEnd };
	const words = (end: Other, c = ctx) => endText(end.status, end, c);
	it.each<[Other, string]>([
		[{ status: 'stopped', durationMs: 2300 }, 'Stopped before it finished'],
		[{ status: 'timed-out', durationMs: 300000 }, 'Stopped after its time limit (5 minutes)'],
		[{ status: 'could-not-start', durationMs: 0, reason: 'permission denied' }, "Couldn't start: permission denied"],
		[{ status: 'missing-action', durationMs: 0 }, "That computer's HOPS actions folder has no script called \"restart-plex\""],
		[
			{ status: 'lost', durationMs: 0, reason: "The helper on \"pgdev\" restarted, which stops a running script, so this run ended early." },
			"The helper on \"pgdev\" restarted, which stops a running script, so this run ended early."
		],
		[
			{ status: 'offline', durationMs: 0, reason: "\"pgdev\" stopped answering while \"restart-plex\" ran; its end wasn't seen." },
			"\"pgdev\" stopped answering while \"restart-plex\" ran; its end wasn't seen."
		]
	])('%o → %s', (e, want) => {
		expect(words(e)).toBe(want);
	});

	it('Task 8.40: a viewer reads HOPS\'s sentence after a stop that left something running, in the toast and the run bar', () => {
		const left = 'Some of what the script started may still be running. The admin of this HOPS sees why on this tile when signed in.';
		const stopped: Other = { status: 'stopped', durationMs: 65_000, reason: left };
		const timedOut: Other = { status: 'timed-out', durationMs: 300_000, reason: left };
		expect(words(stopped)).toBe(`Stopped before it finished. ${left}`);
		expect(words(timedOut)).toBe(`Stopped after its time limit (5 minutes). ${left}`);
		const bar = (end: EndInfo) => runStatus({ phase: 'ended', lines: [], ...ctx, end });
		expect(bar(stopped)).toEqual({ tone: 'warn', word: 'Stopped', rest: `after 1 minute 5 seconds. ${left}` });
		expect(bar(timedOut)).toEqual({ tone: 'warn', word: 'Stopped', rest: `after its time limit (5 minutes). ${left}` });
	});

	it('lost and offline without HOPS\'s words still say what happened', () => {
		expect(words({ status: 'lost', durationMs: 0 })).toBe("The HOPS helper on this tile's computer restarted, which stops a running script, so this run ended early.");
		expect(words({ status: 'offline', durationMs: 0 })).toBe(
			"This tile's computer stopped answering while \"restart-plex\" ran; its end wasn't seen."
		);
		expect(words({ status: 'no-answer', durationMs: 0 })).toBe(
			"This tile's computer didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer."
		);
	});

	it('a time limit of whole hours reads in hours; an unknown one is left out', () => {
		expect(words({ status: 'timed-out', durationMs: 1 }, { action: 'x', stopAfterMinutes: 120 })).toBe(
			'Stopped after its time limit (2 hours)'
		);
		expect(words({ status: 'timed-out', durationMs: 1 }, { action: 'x' })).toBe('Stopped after its time limit');
	});

	it('could-not-start with no reason still says so', () => {
		expect(words({ status: 'could-not-start', durationMs: 0 }, { action: 'x' })).toBe("Couldn't start: no reason was given");
	});

	it('durations and limits read naturally', () => {
		expect(formatDuration(2300)).toBe('2 seconds');
		expect(formatDuration(65_000)).toBe('1 minute 5 seconds');
		expect(formatDuration(3_725_000)).toBe('1 hour 2 minutes');
		expect(formatMinutes(1)).toBe('1 minute');
		expect(formatMinutes(60)).toBe('1 hour');
		expect(formatMinutes(90)).toBe('1 hour 30 minutes');
	});
});

describe('tileInfo', () => {
	it('a tile without signedInOnly is signed-in only (safe by default); only false opens it', () => {
		expect(tileInfo(tile({ script: { signedInOnly: undefined } }), 'd1').signedInOnly).toBe(true);
		expect(tileInfo(tile({ script: { signedInOnly: true } }), 'd1').signedInOnly).toBe(true);
		expect(tileInfo(tile({ script: { signedInOnly: false } }), 'd1').signedInOnly).toBe(false);
	});

	it('reads the remote script fields with their defaults (show output on, run at once, no limit)', () => {
		expect(tileInfo(tile(), 'd1')).toEqual({
			key: KEY,
			dashboardId: 'd1',
			tileId: 't1',
			name: 'Restart Plex',
			action: 'restart-plex',
			showOutput: true,
			whenClicked: 'run',
			stopAfterMinutes: undefined,
			signedInOnly: false,
			computer: 'h1'
		});
		expect(tileInfo(tile({ script: { showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 5, signedInOnly: true } }), 'd1')).toMatchObject({
			showOutput: false,
			whenClicked: 'confirm',
			stopAfterMinutes: 5,
			signedInOnly: true
		});
	});
});

describe('running a tile', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('Run: starts by tile id at once (HOPS reads the action and limit), opens the pop-up and shows lines as they come', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ script: { stopAfterMinutes: 5 } }), 'd1'));
		expect(f.deps.confirm).not.toHaveBeenCalled();
		expect(f.deps.checkTile).not.toHaveBeenCalled();
		expect(f.deps.startRun).toHaveBeenCalledWith('t1', 'd1');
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

	it('Confirm, then run: asks "Run \'<name>\' on <computer>?" with Run and Cancel; Cancel runs nothing', async () => {
		f.deps.confirm.mockResolvedValueOnce(false);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		expect(f.deps.checkTile).toHaveBeenCalledWith('t1', 'd1');
		expect(f.deps.confirm).toHaveBeenCalledWith(
			expect.objectContaining({ message: "Run \"Restart Plex\" on pgdev?", confirmText: 'Run', cancelText: 'Cancel' })
		);
		expect(f.deps.startRun).not.toHaveBeenCalled();
		expect(get(r.popup)).toBeNull();
		expect(get(r.runs)[KEY]).toBeUndefined();

		await r.run(tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
	});

	it('Confirm on a tile that can\'t run now: says why at once, never asks', async () => {
		f.deps.checkTile.mockRejectedValueOnce(new RunError('computer-offline', { computer: 'pgdev' }));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		expect(f.deps.confirm).not.toHaveBeenCalled();
		expect(f.deps.startRun).not.toHaveBeenCalled();
		expect(get(r.runs)[KEY]).toMatchObject({
			phase: 'failed-to-start',
			error: { message: "\"pgdev\" isn't connected to HOPS right now, so \"Restart Plex\" can't run. Check it is switched on and the HOPS helper is running." }
		});
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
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
		listEnd(f, `run-${KEY}`, 't1', { status: 'failed', exitCode: 3 });
		await r.refresh('d1');
		expect(f.toasts).toEqual([{ kind: 'error', text: "\"Restart Plex\" failed (the script ended with error code 3)" }]);
	});

	describe('Show the output off: toasts only', () => {
		it.each<[Partial<EndInfo> & Pick<EndInfo, 'status'>, { kind: string; text: string }]>([
			[{ status: 'finished', exitCode: 0 }, { kind: 'success', text: "\"Restart Plex\" finished" }],
			[{ status: 'failed', exitCode: 3 }, { kind: 'error', text: "\"Restart Plex\" failed (the script ended with error code 3)" }],
			[{ status: 'timed-out' }, { kind: 'error', text: "\"Restart Plex\": Stopped after its time limit" }],
			[{ status: 'missing-action' }, { kind: 'error', text: "\"Restart Plex\": That computer's HOPS actions folder has no script called \"restart-plex\"" }],
			// Task 7.25: the reason sent with an end is in its toast too; a stop that left something running is a warning.
			[{ status: 'stopped' }, { kind: 'info', text: '"Restart Plex": Stopped before it finished' }],
			[{ status: 'stopped', reason: 'Some of it may still be running.' }, { kind: 'warning', text: '"Restart Plex": Stopped before it finished. Some of it may still be running.' }],
			[{ status: 'timed-out', reason: 'Some of it may still be running.' }, { kind: 'error', text: '"Restart Plex": Stopped after its time limit. Some of it may still be running.' }],
			[{ status: 'failed', reason: "The HOPS helper couldn't tell how the script ended." }, { kind: 'error', text: '"Restart Plex" failed. The HOPS helper couldn\'t tell how the script ended.' }],
			[{ status: 'finished', exitCode: 0, reason: 'A note.' }, { kind: 'success', text: '"Restart Plex" finished. A note.' }],
			[{ status: 'missing-action', reason: "The HOPS actions folder /x doesn't exist." }, { kind: 'error', text: '"Restart Plex": The HOPS actions folder /x doesn\'t exist.' }],
			[{ status: 'could-not-start', reason: 'exec format error' }, { kind: 'error', text: '"Restart Plex": Couldn\'t start: exec format error' }],
			[
				{ status: 'offline', reason: "\"pgdev\" stopped answering while \"restart-plex\" ran; its end wasn't seen." },
				{ kind: 'error', text: `"Restart Plex": "pgdev" stopped answering while "restart-plex" ran; its end wasn't seen.` }
			]
		])('%o', async (e, want) => {
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
			expect(get(r.popup)).toBeNull();
			expect(f.toasts).toEqual([{ kind: 'info', text: '"Restart Plex" is running…' }]);
			listEnd(f, `run-${KEY}`, 't1', e);
			await r.refresh('d1');
			expect(f.toasts[1]).toEqual(want);
		});

		it('clicking the running tile shows its pop-up (timer and Stop), without the output', async () => {
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
			await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
			expect(f.deps.startRun).toHaveBeenCalledTimes(1);
			expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		});
	});

	describe('refusals: each its own words, in the pop-up (output on) or a toast (output off)', () => {
		const VISITOR = "\"Restart Plex\" can't run: the computer it runs on isn't set up for it now. Tell whoever runs this HOPS.";
		const cases: [string, RunError, string][] = [
			[
				'offline',
				new RunError('computer-offline', { computer: 'pgdev' }),
				"\"pgdev\" isn't connected to HOPS right now, so \"Restart Plex\" can't run. Check it is switched on and the HOPS helper is running."
			],
			[
				'uninstalled',
				new RunError('helper-uninstalled', { computer: 'pgdev' }),
				"The HOPS helper was uninstalled from \"pgdev\", so \"Restart Plex\" can't run. To use this tile again, add the computer again (Settings › HOPS helpers › Add a computer), then choose it in the tile (in edit mode: the tile's Edit… › Computer)."
			],
			['unknown', new RunError('computer-unknown', { said: "This tile's computer isn't set up on this HOPS." }), "This tile's computer isn't set up on this HOPS."],
			['sign-in-needed', new RunError('sign-in-needed'), "\"Restart Plex\" runs only for people signed in to HOPS. Sign in to run it."],
			['busy', new RunError('busy-output', { said: 'HOPS is holding as much script output as it can (8 MB). Try again when a run ends.' }), 'HOPS is holding as much script output as it can (8 MB). Try again when a run ends.'],
			['rate-limited', new RunError('rate-limited', { said: 'Too many runs started from here in the last minute. Wait a moment.' }), 'Too many runs started from here in the last minute. Wait a moment.'],
			[
				'outdated',
				new RunError('helper-outdated', { computer: 'pgdev' }),
				"The HOPS helper on \"pgdev\" is too old for this HOPS, so \"Restart Plex\" can't run. Update it (Settings › HOPS helpers)."
			],
			['unreachable', new RunError('unreachable'), "HOPS couldn't be reached. Check that it's running and your network is up, then try again."]
		];
		it.each(cases)('%s: in the pop-up', async (n, err, want) => {
			if (n === 'sign-in-needed') f.signOut(); // signed in, it is the session ending (below)
			f.deps.startRun.mockRejectedValueOnce(err);
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile(), 'd1'));
			expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
			expect(get(r.runs)[KEY].phase).toBe('failed-to-start');
			expect(get(r.runs)[KEY].error?.message).toBe(want);
		});
		it.each(cases)('%s: as a toast, naming the tile', async (n, err, want) => {
			if (n === 'sign-in-needed') f.signOut();
			f.deps.startRun.mockRejectedValueOnce(err);
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
			expect(get(r.popup)).toBeNull();
			const t = f.toasts.at(-1)!;
			expect(t.kind).toBe('error');
			expect(t.text).toContain(want);
			expect(t.text).toContain("\"Restart Plex\"");
		});
		it('every message differs from every other', () => {
			expect(new Set(cases.map((c) => c[2])).size).toBe(cases.length);
		});

		it('unknown computer: a signed-in admin also gets "Set it up in Settings › HOPS helpers"; a viewer does not', async () => {
			f.deps.startRun.mockRejectedValue(new RunError('computer-unknown', { said: "This tile's computer isn't set up on this HOPS." }));
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile(), 'd1'));
			expect(get(r.runs)[KEY].error).toEqual({
				message: "This tile's computer isn't set up on this HOPS.",
				link: { href: '/settings/helpers', text: 'Set it up in Settings › HOPS helpers' }
			});
			f.signOut();
			await r.run(tileInfo(tile(), 'd1'));
			expect(get(r.runs)[KEY].error).toEqual({ message: VISITOR });
		});

		// Task 6.1, R5-8: never sent to Settings, or to edit the tile.
		it.each(['helper-uninstalled', 'helper-outdated', 'computer-unknown'] as const)('%s, not signed in: who to tell, no Settings and no link', async (code) => {
			f.signOut();
			f.deps.startRun.mockRejectedValue(new RunError(code, { computer: 'pgdev' }));
			const r = createRuns(f.deps);
			await r.run(tileInfo(tile(), 'd1'));
			expect(get(r.runs)[KEY].error).toEqual({ message: VISITOR });
		});
	});

	it('a lost stream is shown (never a silent stop): the pop-up keeps the lines and says the script may still run', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'out', seq: 1, line: 'a' });
		on({ type: 'error', error: new RunError('stream-lost', { reason: 'The output stream dropped (connection reset).' }) });
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.phase).toBe('lost');
		expect(run.lines).toHaveLength(1);
		expect(run.error?.message).toContain('The script may still be running.');
		expect(run.error?.reason).toBe('The output stream dropped (connection reset).');
	});

	it('a run HOPS no longer has while it was followed (HOPS restarted): "HOPS restarted while \'<name>\' ran; its end wasn\'t seen."', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get(`run-${KEY}`)!({ type: 'error', error: new RunError('run-unknown') });
		await settle();
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', error: { message: "HOPS restarted while \"Restart Plex\" ran; its end wasn't seen." } });
		expect(f.toasts).toEqual([]); // the open pop-up says it
	});

	it('Stop asks HOPS to stop the run; a refused stop is shown', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		await r.stop(KEY);
		expect(f.deps.stopRun).toHaveBeenCalledWith(`run-${KEY}`);
		f.deps.stopRun.mockRejectedValueOnce(new RunError('run-unknown', { said: "HOPS doesn't have this run any more: it ended over 10 minutes ago, or HOPS restarted." }));
		await r.stop(KEY);
		expect(get(r.runs)[KEY].stopError?.message).toBe(
			"HOPS doesn't have this run any more: it ended over 10 minutes ago, or HOPS restarted."
		);
	});

	it('a run that existed already (another browser) is followed, not started twice, and timed from its real start', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r9', existing: true });
		f.deps.activeRuns.mockResolvedValueOnce([info({ runId: 'r9', tileId: 't1', startedAt: '1970-01-01T00:10:00Z' })]);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.activeRuns).toHaveBeenCalledWith('d1');
		expect(f.deps.streamRun).toHaveBeenCalledWith('r9', expect.any(Function));
		expect(get(r.runs)[KEY]).toMatchObject({ runId: 'r9', startedAt: 600_000 });
	});

	it("keeps HOPS's trimmed note apart and shows only the newest lines when there are very many", async () => {
		const r = createRuns({ ...f.deps, maxLines: 3 });
		await r.run(tileInfo(tile(), 'd1'));
		const on = f.streams.get(`run-${KEY}`)!;
		on({ type: 'trimmed', seq: 4, line: '… earlier output trimmed (2048 KB)' });
		for (let i = 5; i < 10; i++) on({ type: 'out', seq: i, line: `l${i}` });
		await settle();
		const run = get(r.runs)[KEY];
		expect(run.trimNote).toBe('… earlier output trimmed (2048 KB)');
		expect(run.lines.map((l) => l.text)).toEqual(['l7', 'l8', 'l9']);
		expect(run.hiddenLines).toBe(2);
	});
});

describe("what runs on a dashboard (a reload, other browsers)", () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('the first look puts the markers back, and a later one says a run ended; two looks at once are one', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' }), info({ runId: 'r2', tileId: 'x', action: 'other' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await Promise.all([r.refresh('d1'), r.refresh('d1')]);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(1);
		expect(f.deps.activeRuns).toHaveBeenCalledWith('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1', name: 'Restart Plex', startedAt: 960_000 });
		// A run of a tile not drawn (yet) shows under its action's name.
		expect(get(r.runs)['d1/x']).toMatchObject({ phase: 'running', name: 'other' });
		expect(get(r.popup)).toBeNull();
		await r.refresh('d1');
		expect(f.deps.streamRun).not.toHaveBeenCalled();
		f.deps.activeRuns.mockResolvedValue([
			info({ runId: 'r1', tileId: 't1', state: 'finished', end: { status: 'finished', exitCode: 0, durationMs: 2300 } }),
			info({ runId: 'r2', tileId: 'x', action: 'other' })
		]);
		await r.refresh('d1');
		expect(f.toasts).toEqual([{ kind: 'success', text: "\"Restart Plex\" finished" }]);
		// Clicking it now runs it again.
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.startRun).toHaveBeenCalledTimes(1);
	});

	it('a run this tab was following that ended during the reload: its end still shows, once', async () => {
		const r1 = createRuns(f.deps);
		await r1.run(tileInfo(tile(), 'd1'));
		// The page reloads before the end arrives.
		f.deps.activeRuns.mockResolvedValue([
			info({ runId: `run-${KEY}`, tileId: 't1', state: 'failed', end: { status: 'failed', exitCode: 3, durationMs: 1000 } }),
			info({ runId: 'old', tileId: 't9', action: 'x', state: 'finished', end: { status: 'finished', durationMs: 1 } })
		]);
		const r2 = createRuns(f.deps);
		r2.register(tileInfo(tile(), 'd1'));
		await r2.refresh('d1');
		expect(f.toasts).toEqual([{ kind: 'error', text: "\"Restart Plex\" failed (the script ended with error code 3)" }]);
		const r3 = createRuns(f.deps);
		await r3.refresh('d1');
		expect(f.toasts).toHaveLength(1);
	});

	it('watching a dashboard asks at once and every pollMs; a run from another browser gets its marker, and its end toast', async () => {
		vi.useFakeTimers();
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		const again = r.watchDashboard('d1'); // a second tile of the same dashboard: no second poll
		await vi.advanceTimersByTimeAsync(0);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(1);
		// Another browser starts the tile.
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'other', tileId: 't1' })]);
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(2);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'other' });
		listEnd(f, 'other', 't1', { status: 'finished', exitCode: 0 });
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.toasts).toEqual([{ kind: 'success', text: "\"Restart Plex\" finished" }]);
		// A run that started and ended between two looks: its end shows here too, once.
		f.deps.activeRuns.mockResolvedValue([
			info({ runId: 'quick', tileId: 't1', state: 'stopped', end: { status: 'stopped', durationMs: 5 } })
		]);
		await vi.advanceTimersByTimeAsync(1000);
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.toasts.slice(1)).toEqual([{ kind: 'info', text: "\"Restart Plex\": Stopped before it finished" }]);
		unwatch();
		again();
		const calls = f.deps.activeRuns.mock.calls.length;
		await vi.advanceTimersByTimeAsync(5000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(calls);
	});

	it('a tile let go and taken again at once (redrawn) keeps the same looks: no extra ask', async () => {
		vi.useFakeTimers();
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		const u1 = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		u1();
		const u2 = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(1);
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(2);
		u2();
		await vi.advanceTimersByTimeAsync(3000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(2);
	});

	it('a hidden page doesn\'t ask', async () => {
		vi.useFakeTimers();
		let visible = false;
		const r = createRuns({ ...f.deps, pollMs: 1000, visible: () => visible });
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(3000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(1); // the first look only
		visible = true;
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(2);
		unwatch();
	});

	it('a signed-out page never shows a signed-in-only tile\'s run (HOPS doesn\'t list it either)', async () => {
		f.signOut();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(f.deps.streamRun).not.toHaveBeenCalled();
	});

	it('a failed look is said (never a silent "nothing is running"): one toast per tab session, a quiet marker until an answer', async () => {
		f.deps.activeRuns.mockRejectedValue(new RunError('unreachable'));
		const r1 = createRuns(f.deps);
		await r1.refresh('d1');
		expect(get(r1.reattachProblem)).toMatchObject({ message: "HOPS couldn't be reached. Check that it's running and your network is up, then try again." });
		expect(f.toasts).toHaveLength(1);
		expect(f.toasts[0].kind).toBe('warning');
		expect(f.toasts[0].text).toContain("HOPS couldn't say which remote scripts are running on this dashboard.");
		const r2 = createRuns(f.deps); // the next page load in the same tab
		await r2.refresh('d1');
		expect(get(r2.reattachProblem)).not.toBeNull();
		expect(f.toasts.filter((t) => t.kind === 'warning')).toHaveLength(1);
		f.deps.activeRuns.mockResolvedValue([]);
		await r2.refresh('d1');
		expect(get(r2.reattachProblem)).toBeNull();
	});

	it('a run found from the list takes its tile\'s settings when the tile is drawn, even with the same name as its action', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		await r.refresh('d1');
		r.register(tileInfo(tile({ name: 'restart-plex', script: { showOutput: false, stopAfterMinutes: 5 } }), 'd1'));
		expect(get(r.runs)[KEY]).toMatchObject({ name: 'restart-plex', showOutput: false, stopAfterMinutes: 5 });
	});
});

// A37-3: a browser allows 6 connections to one HOPS on plain http, for all its tabs together. One held open for each
// running script would leave none for Stop, Save or anything else.
describe('only the run whose pop-up is open is streamed; every other end comes from the list', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});
	afterEach(() => {
		vi.useRealTimers();
	});
	/** The streams open now (asked for and not stopped). */
	const open = () => [...f.stopFns].filter(([, stop]) => stop.mock.calls.length === 0).map(([id]) => id);

	it('6 scripts running: each tile shows it, no stream; opening a pop-up opens one, another moves it, closing ends it', async () => {
		const six = [1, 2, 3, 4, 5, 6];
		f.deps.activeRuns.mockResolvedValue(six.map((n) => info({ runId: `r${n}`, tileId: `t${n}` })));
		const r = createRuns(f.deps);
		for (const n of six) r.register(tileInfo(tile({ id: `t${n}` }), 'd1'));
		await r.refresh('d1');
		expect(six.map((n) => get(r.runs)[`d1/t${n}`]?.phase)).toEqual(six.map(() => 'running'));
		expect(open()).toEqual([]);
		await r.run(tileInfo(tile({ id: 't1' }), 'd1'));
		expect(open()).toEqual(['r1']);
		await r.run(tileInfo(tile({ id: 't2' }), 'd1'));
		expect(open()).toEqual(['r2']);
		r.closePopup();
		expect(open()).toEqual([]);
		expect(get(r.runs)[KEY].phase).toBe('running');
	});

	it('6 tiles clicked one after another, their windows closed: no stream is left open', async () => {
		const r = createRuns(f.deps);
		for (const n of [1, 2, 3, 4, 5, 6]) {
			await r.run(tileInfo(tile({ id: `t${n}`, script: { showOutput: n % 2 === 0 } }), 'd1'));
			r.closePopup();
		}
		expect(open()).toEqual([]);
	});

	it('a window closed while HOPS was starting the run: no stream', async () => {
		let release!: (v: { runId: string; existing: boolean }) => void;
		f.deps.startRun.mockImplementationOnce(() => new Promise((res) => (release = res)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile(), 'd1'));
		r.closePopup();
		release({ runId: 'r1', existing: false });
		await p;
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1' });
		expect(f.deps.streamRun).not.toHaveBeenCalled();
	});

	it("reopening a window shows the run's output once, never doubled", async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		const id = `run-${KEY}`;
		f.streams.get(id)!({ type: 'out', seq: 1, line: 'a' });
		await settle();
		f.streams.get(id)!({ type: 'out', seq: 2, line: 'b' });
		r.closePopup(); // b had come, and wasn't drawn yet
		await settle();
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.streamRun).toHaveBeenCalledTimes(2);
		for (const [i, line] of ['a', 'b', 'c'].entries()) f.streams.get(id)!({ type: 'out', seq: i + 1, line });
		await settle();
		expect(get(r.runs)[KEY].lines.map((l) => l.text)).toEqual(['a', 'b', 'c']);
	});

	it.each<[Partial<EndInfo> & Pick<EndInfo, 'status'>, { kind: string; text: string }]>([
		[{ status: 'finished', exitCode: 0 }, { kind: 'success', text: '"Restart Plex" finished' }],
		[{ status: 'failed', exitCode: 3 }, { kind: 'error', text: '"Restart Plex" failed (the script ended with error code 3)' }],
		[{ status: 'timed-out', reason: 'Some of it may still be running.' }, { kind: 'error', text: '"Restart Plex": Stopped after its time limit (5 minutes). Some of it may still be running.' }],
		[{ status: 'lost', reason: 'The helper on "pgdev" restarted.' }, { kind: 'error', text: '"Restart Plex": The helper on "pgdev" restarted.' }]
	])('the list says the end, with its reason, once: %o', async (e, want) => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ script: { stopAfterMinutes: 5 } }), 'd1'));
		r.closePopup();
		f.deps.activeRuns.mockResolvedValue([info({ runId: `run-${KEY}`, tileId: 't1', state: e.status, end: { durationMs: 2300, ...e } })]);
		await r.refresh('d1');
		await r.refresh('d1');
		expect(f.toasts).toEqual([want]);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended', lines: [], end: { durationMs: 2300, ...e } });
	});

	it('the open window hears the end from its stream: the list leaves it alone, so its last lines still come', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		f.deps.activeRuns.mockResolvedValue([info({ runId: `run-${KEY}`, tileId: 't1', state: 'finished', end: { status: 'finished', durationMs: 5 } })]);
		await r.refresh('d1');
		expect(get(r.runs)[KEY].phase).toBe('running');
		f.streams.get(`run-${KEY}`)!({ type: 'out', seq: 1, line: 'last' });
		f.streams.get(`run-${KEY}`)!(end({ status: 'finished', exitCode: 0 }));
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended', lines: [{ text: 'last' }] });
		expect(f.toasts).toEqual([]);
	});

	it('A37-7: a list HOPS made just before the run ended never shows it running again', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		let answer!: (v: RunInfo[]) => void;
		f.deps.activeRuns.mockImplementationOnce(() => new Promise((res) => (answer = res)));
		const look = r.refresh('d1');
		f.streams.get(`run-${KEY}`)!(end({ status: 'finished', exitCode: 0 })); // the end overtakes the list
		answer([info({ runId: `run-${KEY}`, tileId: 't1' })]);
		await look;
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended', end: { status: 'finished' } });
		expect(f.deps.streamRun).toHaveBeenCalledTimes(1);
	});

	it("a hidden page keeps asking while a run goes on, so its end isn't missed", async () => {
		vi.useFakeTimers();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns({ ...f.deps, pollMs: 1000, visible: () => false });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1', state: 'finished', end: { status: 'finished', durationMs: 5 } })]);
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.toasts).toEqual([{ kind: 'success', text: '"Restart Plex" finished' }]);
		const asked = f.deps.activeRuns.mock.calls.length;
		await vi.advanceTimersByTimeAsync(5000);
		expect(f.deps.activeRuns).toHaveBeenCalledTimes(asked); // nothing runs now: a hidden page doesn't ask
		unwatch();
	});

	it('HOPS restarted: a run it no longer lists says so, naming the tile', async () => {
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		r.closePopup();
		f.deps.bootId.mockReturnValue('boot-2');
		await r.refresh('d1');
		await r.refresh('d1');
		expect(f.toasts).toEqual([{ kind: 'error', text: 'HOPS restarted while "Restart Plex" ran; its end wasn\'t seen.' }]);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost' });
	});

	it('a list HOPS made before the run started never says the run is gone', async () => {
		let answer!: (v: RunInfo[]) => void;
		f.deps.activeRuns.mockImplementationOnce(() => new Promise((res) => (answer = res)));
		const r = createRuns(f.deps);
		const look = r.refresh('d1');
		await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
		answer([]);
		await look;
		expect(get(r.runs)[KEY].phase).toBe('running');
		expect(f.toasts).toEqual([{ kind: 'info', text: '"Restart Plex" is running…' }]);
	});

	it("HOPS doesn't answer for 30 seconds, refusing or silent: the page says it lost the run; once it answers, the run is back", async () => {
		vi.useFakeTimers();
		for (const silent of [false, true]) {
			f = fakeDeps();
			f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
			const r = createRuns({ ...f.deps, pollMs: 5000 });
			r.register(tileInfo(tile(), 'd1'));
			const unwatch = r.watchDashboard('d1');
			await vi.advanceTimersByTimeAsync(0);
			let wake!: (v: RunInfo[]) => void;
			if (silent) f.deps.activeRuns.mockImplementation(() => new Promise((res) => (wake = res)));
			else f.deps.activeRuns.mockRejectedValue(new RunError('unreachable'));
			await vi.advanceTimersByTimeAsync(30_000);
			expect(get(r.runs)[KEY].phase).toBe('running');
			await vi.advanceTimersByTimeAsync(5000);
			expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', error: { message: "HOPS stopped sending this run's output and couldn't be asked again. The script may still be running." } });
			expect(f.toasts.filter((t) => t.kind === 'error')).toHaveLength(1);
			expect(f.toasts.at(-1)!.text).toMatch(/^"Restart Plex": HOPS stopped sending/);
			f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
			if (silent) wake([info({ runId: 'r1', tileId: 't1' })]);
			await vi.advanceTimersByTimeAsync(5000);
			expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1' });
			unwatch();
			await vi.advanceTimersByTimeAsync(0);
		}
	});
});

describe('the pop-up window: trimming and responsiveness', () => {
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
		await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
		await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1')); // its pop-up: a timer and Stop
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
		f.streams.get('run-d1/t2')!({ type: 'out', seq: 1, line: 'b' });
		await settle();
		r.closePopup();
		listEnd(f, 'run-d1/t2', 't2', { status: 'failed', exitCode: 1 });
		await r.refresh('d1');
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

describe('fix round 1', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});
	afterEach(() => {
		vi.useRealTimers();
	});

	it('I1: a stream HOPS keeps refusing: its open pop-up says so, and it is asked again only after a wait', async () => {
		vi.useFakeTimers();
		let code: 'too-many-streams' | 'too-many-viewers' = 'too-many-streams';
		const SAID = {
			'too-many-streams': 'Too many run outputs are open from here at once. Close some and try again.',
			'too-many-viewers': "Too many pages are following this run's output at once. Close some and try again."
		};
		f.deps.streamRun.mockImplementation((_runId: string, on: (e: RunEvent) => void) => {
			queueMicrotask(() => on({ type: 'error', error: new RunError(code, { said: SAID[code] }) }));
			return vi.fn();
		});
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns({ ...f.deps, pollMs: 5000, refusedRetryMs: { first: 15_000, max: 60_000 } });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		await r.run(tileInfo(tile(), 'd1')); // opens its pop-up
		await vi.advanceTimersByTimeAsync(0);
		expect(f.deps.streamRun).toHaveBeenCalledTimes(1);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', refused: true });
		expect(get(r.runs)[KEY].error?.message).toBe('Too many run outputs are open from here at once. Close some and try again.');
		// Two polls inside the wait: no new stream.
		for (let i = 0; i < 2; i++) {
			f.clock.t += 5000;
			await vi.advanceTimersByTimeAsync(5000);
		}
		expect(f.deps.streamRun).toHaveBeenCalledTimes(1);
		// After the wait: asked again, refused again.
		f.clock.t += 10_000;
		await vi.advanceTimersByTimeAsync(10_000);
		expect(f.deps.streamRun).toHaveBeenCalledTimes(2);
		expect(get(r.runs)[KEY].refused).toBe(true);
		// The wait doubles (30 s), then a new reason is said.
		f.clock.t += 25_000;
		await vi.advanceTimersByTimeAsync(25_000);
		expect(f.deps.streamRun).toHaveBeenCalledTimes(2);
		code = 'too-many-viewers';
		f.clock.t += 10_000;
		await vi.advanceTimersByTimeAsync(10_000);
		expect(f.deps.streamRun).toHaveBeenCalledTimes(3);
		expect(get(r.runs)[KEY].error?.message).toBe("Too many pages are following this run's output at once. Close some and try again.");
		expect(f.toasts).toEqual([]); // the open pop-up says it all
		// Its pop-up closed: no output is needed, so the tile just shows it running, and its end is said once.
		r.closePopup();
		await vi.advanceTimersByTimeAsync(5000);
		expect(get(r.runs)[KEY].phase).toBe('running');
		expect(f.deps.streamRun).toHaveBeenCalledTimes(3);
		listEnd(f, 'r1', 't1', { status: 'finished' });
		await vi.advanceTimersByTimeAsync(10_000);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'ended' });
		expect(f.toasts).toEqual([{ kind: 'success', text: "\"Restart Plex\" finished" }]);
		unwatch();
	});

	it('I2: signing out takes every signed-in-only run off the page at once, without a word', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' }), info({ runId: 'r2', tileId: 't2' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
		r.register(tileInfo(tile({ id: 't2', name: 'Open' }), 'd1'));
		await r.refresh('d1');
		await r.run(tileInfo(tile({ script: { signedInOnly: true } }), 'd1')); // reopens its pop-up
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		f.signOut();
		r.signedOut();
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(get(r.popup)).toBeNull();
		expect(f.stopFns.get('r1')).toHaveBeenCalled();
		expect(get(r.runs)['d1/t2']).toMatchObject({ phase: 'running' }); // an open tile's run stays
		f.streams.get('r1')!(end({ status: 'finished', exitCode: 0 })); // a late event: nothing
		f.streams.get('r1')!({ type: 'error', error: new RunError('sign-in-needed') });
		await settle();
		expect(f.toasts).toEqual([]);
		await r.refresh('d1'); // HOPS would no longer list it; this page wouldn't show it either way
		expect(get(r.runs)[KEY]).toBeUndefined();
	});

	// A37-2 (R17): only the open tab's tiles are drawn, so a run on another tab is of a tile this page hasn't seen.
	it('signing out also takes the run of a tile on a tab not opened yet, as it may be signed-in only', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		await r.refresh('d1'); // no tile registered
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running' });
		f.signOut();
		r.signedOut();
		expect(get(r.runs)[KEY]).toBeUndefined();
		// One open to visitors is listed again at the next look.
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1' });
	});

	it('a list asked for while signed in and answered after signing out is not used', async () => {
		let answer!: (v: RunInfo[]) => void;
		f.deps.activeRuns.mockImplementationOnce(() => new Promise((res) => (answer = res)));
		const r = createRuns(f.deps);
		const look = r.refresh('d1');
		f.signOut();
		r.signedOut();
		answer([info({ runId: 'r1', tileId: 't1' })]); // maybe a signed-in-only tile's, on a tab not opened yet
		await look;
		expect(get(r.runs)[KEY]).toBeUndefined();
	});

	it('m1: leaving a dashboard closes its streams and lets their output go; coming back finds them again', async () => {
		vi.useFakeTimers();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		await r.run(tileInfo(tile(), 'd1')); // opens its pop-up
		f.streams.get('r1')!({ type: 'out', seq: 1, line: 'x' });
		await vi.advanceTimersByTimeAsync(0);
		unwatch();
		await vi.advanceTimersByTimeAsync(0);
		expect(f.stopFns.get('r1')).toHaveBeenCalled();
		expect(get(r.runs)[KEY]).toBeUndefined();
		const again = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'running', runId: 'r1' });
		again();
	});

	// Only a run that ends while the page watches it is said: opening a dashboard never toasts a run that
	// had already ended (HOPS lists ended runs for about 10 minutes).
	it('opening a dashboard with a run that already ended: no toast, then or at later looks', async () => {
		vi.useFakeTimers();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'old', tileId: 't1', state: 'stopped', end: { status: 'stopped', durationMs: 5 } })]);
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(3000);
		expect(f.deps.activeRuns.mock.calls.length).toBeGreaterThan(1);
		expect(f.toasts).toEqual([]);
		unwatch();
	});

	it('a run ending while watched: one toast; leaving the dashboard and coming back never says it again', async () => {
		vi.useFakeTimers();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		// HOPS lists it, ended, for a while.
		listEnd(f, 'r1', 't1', { status: 'stopped' });
		await vi.advanceTimersByTimeAsync(1000);
		expect(f.toasts).toEqual([{ kind: 'info', text: "\"Restart Plex\": Stopped before it finished" }]);
		await vi.advanceTimersByTimeAsync(2000);
		unwatch();
		await vi.advanceTimersByTimeAsync(0);
		const again = r.watchDashboard('d1'); // another dashboard, then back
		await vi.advanceTimersByTimeAsync(3000);
		expect(f.toasts).toHaveLength(1);
		again();
	});

	it('a run that ends while the page is on another dashboard is not toasted on coming back (nor after a reload)', async () => {
		vi.useFakeTimers();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns({ ...f.deps, pollMs: 1000 });
		r.register(tileInfo(tile(), 'd1'));
		const unwatch = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(0);
		unwatch();
		await vi.advanceTimersByTimeAsync(0);
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1', state: 'failed', end: { status: 'failed', exitCode: 1, durationMs: 5 } })]);
		const again = r.watchDashboard('d1');
		await vi.advanceTimersByTimeAsync(2000);
		expect(f.toasts).toEqual([]);
		again();
		// A reload of this tab afterwards: still nothing (this tab no longer follows it).
		const r2 = createRuns(f.deps);
		r2.register(tileInfo(tile(), 'd1'));
		await r2.refresh('d1');
		expect(f.toasts).toEqual([]);
	});

	it('m2: a vanished run is worded by the boot id and its age', () => {
		const now = 10_000_000;
		expect(vanishedShown('X', { bootId: 'a', startedAt: now - 1000 }, 'b', now).message).toBe('HOPS restarted while "X" ran; its end wasn\'t seen.');
		expect(vanishedShown('X', { bootId: 'a', startedAt: now - 11 * 60_000 }, 'a', now).message).toBe(
			'"X" ended while this page wasn\'t following it; its result is no longer kept.'
		);
		expect(vanishedShown('X', { startedAt: now - 11 * 60_000 }, undefined, now).message).toBe(
			'"X" ended while this page wasn\'t following it; its result is no longer kept.'
		);
		expect(vanishedShown('X', { startedAt: now - 1000 }, undefined, now).message).toBe('HOPS restarted while "X" ran; its end wasn\'t seen.');
	});

	it('m2: a followed run HOPS no longer has (same start of HOPS, started over 10 minutes ago): "ended while this page wasn\'t following it"', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r1', existing: false, bootId: 'boot-1' } as never);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		f.clock.t += 15 * 60_000; // the laptop slept
		f.streams.get('r1')!({ type: 'error', error: new RunError('run-unknown', { bootId: 'boot-1' }) });
		await settle();
		expect(get(r.runs)[KEY].error?.message).toBe("\"Restart Plex\" ended while this page wasn't following it; its result is no longer kept.");
	});

	it('m2: … and from another start of HOPS: "HOPS restarted while …"', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r1', existing: false, bootId: 'boot-1' } as never);
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get('r1')!({ type: 'error', error: new RunError('run-unknown', { bootId: 'boot-2' }) });
		await settle();
		expect(get(r.runs)[KEY].error?.message).toBe("HOPS restarted while \"Restart Plex\" ran; its end wasn't seen.");
	});

	it('R37-2: ended and run again in another browser before this page looked: "ended while this page wasn\'t following it", and the new run is followed', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ runId: 'r1', phase: 'running' });
		// HOPS drops the ended run when its tile runs again: the next list holds the new one only.
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r2', tileId: 't1' })]);
		await r.refresh('d1');
		expect(f.toasts.map((t) => t.text)).toEqual(["\"Restart Plex\" ended while this page wasn't following it; its result is no longer kept."]);
		expect(get(r.runs)[KEY]).toMatchObject({ runId: 'r2', phase: 'running' });
	});

	it('R37-2: … but HOPS restarted in between: said as a restart', async () => {
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await r.refresh('d1');
		f.deps.bootId.mockReturnValue('boot-2');
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r2', tileId: 't1' })]);
		await r.refresh('d1');
		expect(f.toasts.map((t) => t.text)).toEqual(['HOPS restarted while "Restart Plex" ran; its end wasn\'t seen.']);
	});

	// Task 9.99 (F5): a visitor watching a run whose tile the admin limits or deletes, or whose dashboard is made Admin only,
	// was told "Lost contact." and that the run had ended or HOPS had restarted. Neither was so.
	const HIDDEN = 'The admin has changed what visitors can see here. The script may still be running.';
	const notShown = { tone: 'warn', word: 'Not shown any more.', rest: HIDDEN };
	const visitorFollows = async () => {
		f.signOut();
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await r.refresh('d1');
		await r.run(tileInfo(tile(), 'd1')); // opens its window
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
		return r;
	};
	it.each([
		['the tile is for people signed in now', new RunError('sign-in-needed')],
		['the tile is deleted, or its dashboard is Admin only now', new RunError('run-unknown', { bootId: 'boot-1' })]
	])('9.99: a visitor\'s open window, when %s, says it isn\'t shown any more, and goes on saying it', async (_n, error) => {
		const r = await visitorFollows();
		f.streams.get('r1')!({ type: 'error', error });
		await settle();
		expect(runStatus(get(r.runs)[KEY])).toEqual(notShown);
		f.deps.activeRuns.mockResolvedValue([]);
		await r.refresh('d1');
		expect(runStatus(get(r.runs)[KEY])).toEqual(notShown);
		expect(runOutcome(get(r.runs)[KEY])).toBe('quiet'); // nothing failed: the tile doesn't say so
		expect(f.toasts).toEqual([]);
	});

	it('9.99: with the window closed, a visitor is told once, in a message that names the tile', async () => {
		const r = await visitorFollows();
		r.closePopup();
		f.deps.activeRuns.mockResolvedValue([]);
		await r.refresh('d1');
		await r.refresh('d1');
		expect(f.toasts.map((t) => t.text)).toEqual([`"Restart Plex": ${HIDDEN}`]);
	});

	it('9.99: a run of over 10 minutes that was listed until just now has not ended unseen either', async () => {
		const r = await visitorFollows();
		f.clock.t += 20 * 60_000;
		await r.refresh('d1');
		f.clock.t += 5_000;
		f.streams.get('r1')!({ type: 'error', error: new RunError('run-unknown', { bootId: 'boot-1' }) });
		await settle();
		expect(runStatus(get(r.runs)[KEY])).toEqual(notShown);
	});

	it('9.99: a visitor still hears that HOPS restarted, that the run ended long ago, and that the tile ran again', async () => {
		let r = await visitorFollows();
		f.streams.get('r1')!({ type: 'error', error: new RunError('run-unknown', { bootId: 'boot-2' }) });
		await settle();
		expect(runStatus(get(r.runs)[KEY])).toMatchObject({ word: 'Lost contact.', rest: 'HOPS restarted while "Restart Plex" ran; its end wasn\'t seen.' });
		const ended = '"Restart Plex" ended while this page wasn\'t following it; its result is no longer kept.';
		r = await visitorFollows();
		f.clock.t += 15 * 60_000; // the laptop slept
		f.streams.get('r1')!({ type: 'error', error: new RunError('run-unknown', { bootId: 'boot-1' }) });
		await settle();
		expect(runStatus(get(r.runs)[KEY])).toMatchObject({ word: 'Lost contact.', rest: ended });
		r = await visitorFollows();
		r.closePopup();
		f.toasts.length = 0;
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r2', tileId: 't1' })]);
		await r.refresh('d1');
		expect(f.toasts.map((t) => t.text)).toEqual([ended]);
	});

	it('9.99: shown to visitors again, the run is followed again', async () => {
		const r = await visitorFollows();
		f.streams.get('r1')!({ type: 'error', error: new RunError('sign-in-needed') });
		await settle();
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ runId: 'r1', phase: 'running' });
	});

	it('m3: a restart longer than the stream\'s reconnects: the next answer from a new start of HOPS says it restarted', async () => {
		f.deps.startRun.mockResolvedValueOnce({ runId: 'r1', existing: false, bootId: 'boot-1' } as never);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await r.run(tileInfo(tile(), 'd1'));
		f.streams.get('r1')!({ type: 'error', error: new RunError('stream-lost', { reason: "HOPS couldn't be reached." }) });
		await settle();
		r.closePopup();
		expect(get(r.runs)[KEY].error?.message).toContain('The script may still be running.');
		f.deps.bootId.mockReturnValue('boot-2');
		f.deps.activeRuns.mockResolvedValue([]);
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', error: { message: "HOPS restarted while \"Restart Plex\" ran; its end wasn't seen." } });
		expect(f.toasts.at(-1)?.text).toBe("HOPS restarted while \"Restart Plex\" ran; its end wasn't seen.");
		await r.refresh('d1'); // said once
		expect(f.toasts.filter((t) => t.text.startsWith('HOPS restarted'))).toHaveLength(1);
	});

	it('m4: "sign in" while the page believes it is signed in = the session ended: the app\'s session-expired flow', async () => {
		f.deps.startRun.mockRejectedValue(new RunError('sign-in-needed'));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile(), 'd1'));
		expect(f.deps.sessionExpired).toHaveBeenCalledTimes(1);
		expect(get(r.runs)[KEY].error?.message).toBe("Your HOPS sign-in has ended. Sign in again to run \"Restart Plex\".");
		await r.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
		expect(f.deps.sessionExpired).toHaveBeenCalledTimes(2);
		expect(f.toasts).toEqual([]); // the session-expired flow gives the one message
	});
});

describe('fix round 2', () => {
	let f: ReturnType<typeof fakeDeps>;
	beforeEach(() => {
		f = fakeDeps();
	});

	it('N1: signed out while the confirm question is open: Run does nothing on a signed-in-only tile (no pop-up, toast or start)', async () => {
		let answer!: (ok: boolean) => void;
		f.deps.confirm.mockImplementationOnce(() => new Promise<boolean>((res) => (answer = res)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile({ script: { whenClicked: 'confirm', signedInOnly: true } }), 'd1'));
		await settle();
		f.signOut();
		r.signedOut();
		answer(true);
		await p;
		expect(f.deps.startRun).not.toHaveBeenCalled();
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(get(r.popup)).toBeNull();
		expect(f.toasts).toEqual([]);
	});

	it('N1: signed out while HOPS was asked whether the tile can run: nothing is said, even a refusal', async () => {
		let refuse!: (e: unknown) => void;
		f.deps.checkTile.mockImplementationOnce(() => new Promise((_res, rej) => (refuse = rej)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile({ script: { whenClicked: 'confirm', signedInOnly: true, showOutput: false } }), 'd1'));
		await settle();
		f.signOut();
		refuse(new RunError('sign-in-needed'));
		await p;
		expect(f.deps.confirm).not.toHaveBeenCalled();
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(f.toasts).toEqual([]);
		expect(f.deps.sessionExpired).not.toHaveBeenCalled();
	});

	it('N1: startRun resolves after sign-out: the run is not followed, nothing is shown or said', async () => {
		let release!: (v: { runId: string; existing: boolean }) => void;
		f.deps.startRun.mockImplementationOnce(() => new Promise((res) => (release = res)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile({ script: { signedInOnly: true, showOutput: false } }), 'd1'));
		await settle();
		f.signOut();
		r.signedOut();
		release({ runId: 'r1', existing: false });
		await p;
		expect(f.deps.streamRun).not.toHaveBeenCalled();
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(get(r.popup)).toBeNull();
		expect(f.toasts).toEqual([]);
	});

	it('N1: a start refused after sign-out says nothing either', async () => {
		let refuse!: (e: unknown) => void;
		f.deps.startRun.mockImplementationOnce(() => new Promise((_res, rej) => (refuse = rej)));
		const r = createRuns(f.deps);
		const p = r.run(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
		await settle();
		f.signOut();
		r.signedOut();
		refuse(new RunError('sign-in-needed'));
		await p;
		expect(get(r.runs)[KEY]).toBeUndefined();
		expect(get(r.popup)).toBeNull();
		expect(f.toasts).toEqual([]);
	});

	it('N1: a viewer signed out from the start still hears why a signed-in-only tile won\'t run', async () => {
		f.signOut();
		f.deps.startRun.mockRejectedValueOnce(new RunError('sign-in-needed'));
		const r = createRuns(f.deps);
		await r.run(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
		expect(get(r.runs)[KEY].error?.message).toBe("\"Restart Plex\" runs only for people signed in to HOPS. Sign in to run it.");
		expect(get(r.popup)).toEqual({ kind: 'run', key: KEY });
	});

	it('N2: a refused run HOPS no longer lists gets the vanished words, and its refused marker goes', async () => {
		f.deps.streamRun.mockImplementation((runId: string, on: (e: RunEvent) => void) => {
			queueMicrotask(() => on({ type: 'error', error: new RunError('too-many-streams') }));
			return vi.fn();
		});
		f.deps.activeRuns.mockResolvedValue([info({ runId: 'r1', tileId: 't1' })]);
		const r = createRuns(f.deps);
		r.register(tileInfo(tile(), 'd1'));
		await r.refresh('d1');
		await r.run(tileInfo(tile(), 'd1')); // opens its pop-up
		await settle();
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', refused: true });
		f.deps.bootId.mockReturnValue('boot-2');
		f.deps.activeRuns.mockResolvedValue([]);
		await r.refresh('d1');
		expect(get(r.runs)[KEY]).toMatchObject({ phase: 'lost', refused: false, error: { message: "HOPS restarted while \"Restart Plex\" ran; its end wasn't seen." } });
	});

	describe('N3: a signed-in-only run missing from the list while the page believes it is signed in', () => {
		async function lostSignedInOnly(check: 'signed-in' | 'signed-out' | 'unknown') {
			const checkSession = vi.fn(async () => check);
			f.deps.startRun.mockResolvedValueOnce({ runId: 'r1', existing: false, bootId: 'boot-1' } as never);
			const r = createRuns({ ...f.deps, checkSession });
			r.register(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
			await r.run(tileInfo(tile({ script: { signedInOnly: true } }), 'd1'));
			f.streams.get('r1')!({ type: 'error', error: new RunError('stream-lost') });
			await settle();
			r.closePopup();
			f.deps.bootId.mockReturnValue('boot-2');
			f.deps.activeRuns.mockResolvedValue([]);
			await r.refresh('d1');
			return { r, checkSession };
		}

		it('the session ended: the session-expired flow, the run goes quietly (never "HOPS restarted")', async () => {
			const { r, checkSession } = await lostSignedInOnly('signed-out');
			expect(checkSession).toHaveBeenCalledTimes(1);
			expect(f.deps.sessionExpired).toHaveBeenCalled();
			expect(get(r.runs)[KEY]).toBeUndefined();
			expect(f.toasts).toEqual([]);
		});

		it('the session holds: then it vanished, worded by the boot id', async () => {
			const { r } = await lostSignedInOnly('signed-in');
			expect(get(r.runs)[KEY].error?.message).toBe("HOPS restarted while \"Restart Plex\" ran; its end wasn't seen.");
		});

		it('HOPS couldn\'t say: not judged yet (the next look asks again)', async () => {
			const { r, checkSession } = await lostSignedInOnly('unknown');
			expect(get(r.runs)[KEY].error?.message).toContain('The script may still be running.');
			expect(f.toasts).toEqual([]);
			await r.refresh('d1');
			expect(checkSession).toHaveBeenCalledTimes(2);
		});
	});
});

describe('clarity: the status bar, the computer\'s name, Run again', () => {
	// The page's remembered computer names live in the module: each test gets a fresh one.
	let m: typeof import('./runs');
	let RE: typeof import('./runApi').RunError;
	beforeEach(async () => {
		vi.resetModules();
		m = await import('./runs');
		RE = (await import('./runApi')).RunError;
	});
	const bar = (over: Partial<TileRun>) =>
		runStatus({ phase: 'ended', action: 'restart-plex', lines: [], ...over } as TileRun);

	it('under a second reads as such, never 0:00; reasons read as sentences; "ended early" is said once', () => {
		expect(bar({ end: { status: 'finished', exitCode: 0, durationMs: 400 } })).toEqual({ tone: 'ok', word: 'Finished', rest: 'in under a second. It worked.' });
		expect(bar({ end: { status: 'failed', exitCode: 3, durationMs: 400 } }).rest).toBe('within a second: the script ended with error code 3.');
		expect(bar({ end: { status: 'stopped', durationMs: 65_000 } }).rest).toBe('after 1 minute 5 seconds.');
		expect(bar({ end: { status: 'could-not-start', durationMs: 0, reason: 'permission denied' } }).rest).toBe('Permission denied.');
		// A reason that begins with a file's name or a path keeps its own first letter (Task 8.35).
		for (const [reason, rest] of [
			["backup.sh isn't executable and doesn't end in .sh", "backup.sh isn't executable and doesn't end in .sh."],
			["restart-plex isn't executable and doesn't end in .sh", "restart-plex isn't executable and doesn't end in .sh."],
			["scripts/go isn't a regular file", "scripts/go isn't a regular file."],
			['c:\\scripts\\go.bat is missing', 'c:\\scripts\\go.bat is missing.']
		])
			expect(bar({ end: { status: 'could-not-start', durationMs: 0, reason } }).rest).toBe(rest);
		expect(bar({ end: { status: 'lost', durationMs: 0, reason: "The helper on \"pgdev\" restarted, which stops a running script, so this run ended early." } }))
			.toEqual({ tone: 'warn', word: 'Ended early.', rest: "The helper on \"pgdev\" restarted, which stops a running script." });
		expect(bar({ phase: 'running', end: undefined }).word).toBe('Running');
		expect(bar({ phase: 'running', end: undefined, stopping: true }).word).toBe('Stopping…');
	});

	it('a name the page already knows (editor, Settings, an earlier answer) is there from the start of a run', async () => {
		const { deps } = fakeDeps();
		let release!: (v: { runId: string; existing: boolean }) => void;
		deps.startRun.mockImplementationOnce(() => new Promise((r) => (release = r)));
		const runs = m.createRuns(deps);
		m.rememberComputerNames([{ id: 'h1', name: 'pgdev' }]);
		const going = runs.run(m.tileInfo(tile(), 'd1'));
		expect(get(runs.runs)[KEY]).toMatchObject({ phase: 'starting', computer: 'pgdev' });
		release({ runId: 'r1', existing: false });
		await going;
	});

	it('a refusal names the computer only as HOPS does: one it doesn\'t know never shows a remembered name', async () => {
		const { deps } = fakeDeps();
		const runs = m.createRuns(deps);
		m.rememberComputerNames([{ id: 'h1', name: 'pgdev' }]);
		deps.startRun.mockRejectedValueOnce(new RE('computer-unknown'));
		await runs.run(m.tileInfo(tile(), 'd1'));
		expect(get(runs.runs)[KEY]).toMatchObject({ phase: 'failed-to-start' });
		expect(get(runs.runs)[KEY].computer).toBeUndefined();
		deps.startRun.mockRejectedValueOnce(new RE('computer-offline', { computer: 'pgdev-renamed' }));
		await runs.run(m.tileInfo(tile(), 'd1'));
		expect(get(runs.runs)[KEY].computer).toBe('pgdev-renamed');
		// And remembered under the tile's computer id.
		expect(m.knownComputerName('h1')).toBe('pgdev-renamed');
	});

	it('an unknown computer: no name at first; HOPS\'s answers (confirm check, its list, even of an ended run) name it and are remembered', async () => {
		const { deps } = fakeDeps();
		const runs = m.createRuns(deps);
		await runs.run(m.tileInfo(tile(), 'd1'));
		expect(get(runs.runs)[KEY].computer).toBeUndefined();
		// The run ended before the next look: HOPS lists it as ended, with its computer.
		deps.activeRuns.mockResolvedValue([info({ runId: `run-d1/t1`, tileId: 't1', state: 'finished', end: { status: 'finished', exitCode: 0, durationMs: 100 } })]);
		await runs.refresh('d1');
		expect(get(runs.runs)[KEY].computer).toBe('pgdev');
		// Remembered: another tile on that computer is named at once.
		await runs.run(m.tileInfo(tile({ id: 't2' }), 'd1'));
		expect(get(runs.runs)['d1/t2'].computer).toBe('pgdev');
		// The confirm check names (and remembers) another computer.
		deps.checkTile.mockResolvedValueOnce({ computer: 'h9', computerName: 'nas' });
		await runs.run(m.tileInfo(tile({ id: 't3', script: { computer: 'h9', whenClicked: 'confirm' } }), 'd1'));
		expect(get(runs.runs)['d1/t3'].computer).toBe('nas');
		await runs.run(m.tileInfo(tile({ id: 't4', script: { computer: 'h9' } }), 'd1'));
		expect(get(runs.runs)['d1/t4'].computer).toBe('nas');
	});

	it('Run again: only for a tile this page knows; it runs it as a click would, and twice at once gives one run', async () => {
		const { deps, streams } = fakeDeps();
		const runs = m.createRuns(deps);
		expect(runs.canRunAgain(KEY)).toBe(false);
		await runs.run(m.tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		expect(runs.canRunAgain(KEY)).toBe(true);
		streams.get('run-d1/t1')!(end({ status: 'finished', exitCode: 0 }));
		await settle();
		runs.runAgain(KEY);
		runs.runAgain(KEY);
		await settle();
		expect(deps.confirm).toHaveBeenCalledTimes(2);
		expect(deps.startRun).toHaveBeenCalledTimes(2);
		runs.runAgain('d1/nope');
		await settle();
		expect(deps.startRun).toHaveBeenCalledTimes(2);
	});
});

// Task 5.B1b, W6: the guide quoted a bar that never showed. Each row is the bar as drawn, "**word** *rest*".
describe('USER_GUIDE › Running a script quotes the bar as it is', () => {
	const guide = readFileSync('../USER_GUIDE.md', 'utf8');
	const bar = (end: Partial<EndInfo>, stopAfterMinutes?: number) => {
		const b = runStatus({ phase: 'ended', end: { durationMs: 5000, ...end } as EndInfo, action: '…', stopAfterMinutes, lines: [] } as unknown as TileRun);
		return `| **${b.word}** *${b.rest}* |`;
	};
	it.each([
		['finished', bar({ status: 'finished', exitCode: 0 })],
		['failed', bar({ status: 'failed', exitCode: 3 })],
		['stopped', bar({ status: 'stopped' })],
		['timed out', bar({ status: 'timed-out' }, 10)],
		['missing', bar({ status: 'missing-action' })],
		['the helper restarted', bar({ status: 'lost', reason: 'The helper on "…" restarted, which stops a running script, so this run ended early.' })],
		['the computer went', bar({ status: 'no-answer', reason: '"…" stopped answering while "…" ran, so HOPS can\'t tell whether the script finished. Look on that computer.' })],
		['removed', bar({ status: 'no-answer', reason: '"…" was removed from HOPS during this run, so HOPS can\'t tell whether the script finished. Look on that computer.' })],
		['the helper restarted on a Mac', bar({ status: 'no-answer', reason: 'The helper on "…" restarted during this run, so HOPS can\'t tell whether the script finished. It may still be running: look on that computer.' })],
		['nothing came back', bar({ status: 'no-answer', reason: '"…" sent nothing back during this run, so HOPS can\'t tell whether the script started. Look on that computer.' })],
		['HOPS restarted', `| **${runStatus({ phase: 'lost', error: vanishedShown('…', { startedAt: 0 }, undefined, 1), action: '', lines: [] } as unknown as TileRun).word}** *${vanishedShown('…', { startedAt: 0 }, undefined, 1).message}* |`]
	])('%s', (_n, row) => {
		expect(guide).toContain(row);
	});
	it('a run under a second, and the red marks, in their own words', () => {
		expect(guide).toContain('*in under a second*');
		expect(guide).toContain('*Its error messages are marked in red below.*');
	});
});
