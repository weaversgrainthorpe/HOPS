import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import ScriptRunPopup from './ScriptRunPopup.svelte';
import { createRuns, tileInfo, type RunsDeps } from '#lib/helper/runs.ts';
import { RunError, type EndInfo, type RunEvent } from '#lib/helper/runApi.ts';
import type { TileItem } from '#lib/types/index.ts';
import type { Script } from '#lib/generated/wire.ts';

// The remote script pop-up: live lines (errors marked), a running timer and Stop, the end line for each
// status (HOPS's lost and offline too), and a refused start in its own words (an admin's link to
// Settings › HOPS helpers for a computer HOPS doesn't know).

let t = 1_000_000;
function setup(over: Partial<RunsDeps> = {}) {
	const streams = new Map<string, (e: RunEvent) => void>();
	const deps: RunsDeps = {
		checkTile: vi.fn(async () => ({ computer: 'h1', computerName: 'pgdev' })),
		startRun: vi.fn(async () => ({ runId: 'r1', existing: false })),
		streamRun: vi.fn((id: string, on: (e: RunEvent) => void) => {
			streams.set(id, on);
			return () => {};
		}),
		stopRun: vi.fn(async () => {}),
		activeRuns: vi.fn(async () => []),
		confirm: vi.fn(async () => true),
		toast: { info: vi.fn(), success: vi.fn(), error: vi.fn(), warning: vi.fn() },
		now: () => t,
		signedIn: () => true,
		flushMs: 0,
		storage: () => undefined,
		...over
	};
	const runs = createRuns(deps);
	render(ScriptRunPopup, { runs, now: () => t });
	return { runs, deps, streams };
}

// A remote script tile; `over.script` changes some of its script part.
const tile = (over: Omit<Partial<TileItem>, 'script'> & { script?: Partial<Script> } = {}): TileItem =>
	({ id: 't1', kind: 'script', name: 'Restart Plex', icon: '', size: 'medium', ...over,
		script: { computer: 'h1', action: 'restart-plex', showOutput: true, whenClicked: 'run', signedInOnly: true, ...over.script } }) as TileItem;
const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');

beforeEach(() => {
	t = 1_000_000;
	document.body.innerHTML = '';
});

/** What the helper sends when a stop couldn't end everything the script started (helper/internal/runner). */
const STILL_THERE =
	"Some of the script's processes couldn't be stopped, so they may still be running on that computer. Check that computer and stop them there; the HOPS helper's log, /var/lib/hops-helper/helper.log on that computer, says why.";

describe('ScriptRunPopup: a run', () => {
	it('shows lines as they come, marks error lines, runs a timer and offers Stop', async () => {
		const { runs, deps, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		const dlg = await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(dlg).toBeTruthy();
		const on = streams.get('r1')!;
		on({ type: 'out', seq: 1, line: 'Stopping Plex' });
		on({ type: 'err', seq: 2, line: 'warning: slow' });
		const log = await screen.findByRole('log', { name: 'Output' });
		await waitFor(() => expect(log.textContent).toContain('warning: slow'));
		const lines = log.querySelectorAll('.line');
		expect(lines).toHaveLength(2);
		expect(lines[0].classList.contains('err')).toBe(false);
		expect(lines[1].classList.contains('err')).toBe(true);
		expect(lines[1].textContent).toContain('Error output:');
		// The timer moves on while it runs.
		expect(screen.getByTestId('run-timer').textContent).toContain('0:00');
		t += 7_000;
		await waitFor(() => expect(screen.getByTestId('run-timer').textContent).toContain('0:07'), { timeout: 1500 });
		await fireEvent.click(screen.getByRole('button', { name: 'Stop' }));
		expect(deps.stopRun).toHaveBeenCalledWith('r1');
	});

	it.each<[Partial<EndInfo> & Pick<EndInfo, 'status'>, string, string]>([
		[{ status: 'finished', exitCode: 0, durationMs: 65300 }, 'Finished in 1 minute 5 seconds. It worked.', 'ok'],
		[{ status: 'failed', exitCode: 3, durationMs: 2300 }, 'Failed after 2 seconds: the script ended with error code 3.', 'bad'],
		[{ status: 'failed', durationMs: 2300 }, 'Failed after 2 seconds.', 'bad'],
		[{ status: 'stopped', durationMs: 28300 }, 'Stopped after 28 seconds.', 'warn'],
		[{ status: 'timed-out', durationMs: 300000 }, 'Stopped after its time limit (5 minutes).', 'warn'],
		[{ status: 'could-not-start', durationMs: 0, reason: 'permission denied' }, "Couldn't start. Permission denied.", 'bad'],
		[{ status: 'missing-action', durationMs: 0 }, "Couldn't start. That computer's HOPS actions folder has no script called \"restart-plex\".", 'bad'],
		// Task 7.25: every end shows the reason HOPS sent with it (a stop that didn't end everything, above all).
		[{ status: 'stopped', durationMs: 28300, reason: STILL_THERE }, `Stopped after 28 seconds. ${STILL_THERE}`, 'warn'],
		[{ status: 'timed-out', durationMs: 300000, reason: STILL_THERE }, `Stopped after its time limit (5 minutes). ${STILL_THERE}`, 'warn'],
		[{ status: 'failed', durationMs: 2300, reason: "the HOPS helper couldn't tell how the script ended" }, "Failed after 2 seconds. The HOPS helper couldn't tell how the script ended.", 'bad'],
		[{ status: 'failed', exitCode: 3, durationMs: 2300, reason: 'A note.' }, 'Failed after 2 seconds: the script ended with error code 3. A note.', 'bad'],
		[{ status: 'finished', exitCode: 0, durationMs: 2300, reason: 'A note.' }, 'Finished in 2 seconds. It worked. A note.', 'ok'],
		[{ status: 'missing-action', durationMs: 0, reason: "The HOPS actions folder /srv/scripts doesn't exist. Create it on that computer." }, "Couldn't start. The HOPS actions folder /srv/scripts doesn't exist. Create it on that computer.", 'bad'],
		[{ status: 'lost', durationMs: 0, reason: "The helper on \"pgdev\" restarted, which stops a running script, so this run ended early." }, "Ended early. The helper on \"pgdev\" restarted, which stops a running script.", 'warn'],
		[{ status: 'offline', durationMs: 0, reason: "\"pgdev\" stopped answering while \"restart-plex\" ran; its end wasn't seen." }, "Ended early. \"pgdev\" stopped answering while \"restart-plex\" ran; its end wasn't seen.", 'warn'],
		[{ status: 'no-answer', durationMs: 0, reason: "\"pgdev\" didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer." }, "Lost contact. \"pgdev\" didn't answer Stop, so HOPS can't tell whether the script stopped. Look on that computer.", 'warn']
	])('end %o reads "%s" in a %s bar; Stop goes, Run again and Close come', async (e, want, tone) => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile({ script: { stopAfterMinutes: 5 } }), 'd1'));
		streams.get('r1')!({ type: 'end', seq: 9, durationMs: 0, ...e } as RunEvent);
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe(want));
		// The first word is bold.
		expect(screen.getByTestId('run-state').querySelector('b')?.textContent).toBe(want.match(/^(Finished|Failed|Stopped|Couldn't start\.|Ended early\.|Lost contact\.)/)![1]);
		expect(screen.getByTestId('run-status').classList.contains(`tone-${tone}`)).toBe(true);
		expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull();
		expect(screen.queryByTestId('run-timer')).toBeNull();
		expect(screen.getByRole('button', { name: 'Run again' })).toBeTruthy();
		expect(screen.queryByTestId('run-keeps-running')).toBeNull();
	});

	it('a failed run with error lines says they are marked in red', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		const on = streams.get('r1')!;
		on({ type: 'err', seq: 1, line: 'ERROR: not enough space' });
		on({ type: 'end', seq: 2, status: 'failed', exitCode: 3, durationMs: 2300 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Failed after 2 seconds: the script ended with error code 3. Its error messages are marked in red below.'));
	});

	it('a failed run with error lines and a reason says both', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		const on = streams.get('r1')!;
		on({ type: 'err', seq: 1, line: 'ERROR: not enough space' });
		on({ type: 'end', seq: 2, status: 'failed', durationMs: 2300, reason: 'The script was ended before it finished.' });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Failed after 2 seconds. Its error messages are marked in red below. The script was ended before it finished.'));
	});

	it('says where it runs, once HOPS has named the computer', async () => {
		const { runs } = setup();
		await runs.run(tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		expect((await screen.findByTestId('run-where')).textContent).toBe('on pgdev');
	});

	it('while it runs: Stop sits in the bar and a note says closing leaves it running (the × closes it)', async () => {
		const { runs } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Running'));
		const bar = screen.getByTestId('run-status');
		expect(bar.contains(screen.getByRole('button', { name: 'Stop' }))).toBe(true);
		expect(screen.getByTestId('run-keeps-running').textContent).toBe('Closing this leaves the script running.');
		expect(screen.getAllByRole('button', { name: 'Close' })).toHaveLength(1);
		expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull();
	});

	it('Run again runs the same tile again, as a click would', async () => {
		const { runs, deps, streams } = setup();
		await runs.run(tileInfo(tile({ script: { whenClicked: 'confirm' } }), 'd1'));
		streams.get('r1')!({ type: 'end', seq: 9, status: 'finished', exitCode: 0, durationMs: 1000 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Finished/));
		(deps.startRun as ReturnType<typeof vi.fn>).mockResolvedValueOnce({ runId: 'r2', existing: false });
		await fireEvent.click(screen.getByRole('button', { name: 'Run again' }));
		await waitFor(() => expect(deps.startRun).toHaveBeenCalledTimes(2));
		// The same confirm rule as a click.
		expect(deps.confirm).toHaveBeenCalledTimes(2);
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Running'));
		expect(streams.has('r2')).toBe(true);
	});

	it('the helper\'s trimmed note and the lines not kept here are said', async () => {
		const { runs, streams } = setup({ maxLines: 2 });
		await runs.run(tileInfo(tile(), 'd1'));
		const on = streams.get('r1')!;
		on({ type: 'trimmed', seq: 3, line: '… earlier output trimmed (2048 KB)' });
		for (let i = 4; i < 9; i++) on({ type: 'out', seq: i, line: `line ${i}` });
		await waitFor(() => expect(text()).toContain('… earlier output trimmed (2048 KB)'));
		expect(screen.getByTestId('run-window-trimmed').textContent).toContain('… earlier output trimmed here: 3 lines');
	});

	it('output off: the pop-up (reopened from the tile) has the timer and Stop, and says the output is off', async () => {
		const { runs } = setup();
		await runs.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
		expect(screen.queryByRole('dialog')).toBeNull();
		await runs.run(tileInfo(tile({ script: { showOutput: false } }), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(text()).toContain('This tile is set not to show what the script prints.');
		expect(screen.queryByRole('log')).toBeNull();
		expect(screen.getByRole('button', { name: 'Stop' })).toBeTruthy();
	});

	it('a start HOPS never answered: what is wrong and what to do, with nothing raw under it', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('unreachable'))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(screen.getByTestId('run-state').textContent).toBe("Couldn't run. HOPS couldn't be reached. Check that it's running and your network is up, then try again.");
		expect(screen.getByTestId('run-status').classList.contains('tone-bad')).toBe(true);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByRole('log')).toBeNull();
	});

	it('a start HOPS refused with a reason: its own words and the reason', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('server-error', { reason: 'The disk is full.' }))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(screen.getByRole('alert').textContent).toContain('The disk is full.');
	});

	it('an offline computer: "\'<computer>\' isn\'t connected to HOPS right now, so \'<name>\' can\'t run."', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('computer-offline', { computer: 'pgdev' }))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(screen.getByTestId('run-state').textContent).toBe("Couldn't run. \"pgdev\" isn't connected to HOPS right now, so \"Restart Plex\" can't run. Check it is switched on and the HOPS helper is running.");
		expect(screen.getByTestId('run-where').textContent).toBe('on pgdev');
	});

	it('a computer HOPS doesn\'t know: the words, and for the admin the way to Settings › HOPS helpers', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('computer-unknown', { said: "This tile's computer isn't set up on this HOPS." }))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByTestId('run-refused');
		expect(screen.getByTestId('run-state').textContent).toContain("This tile's computer isn't set up on this HOPS.");
		expect(screen.getByRole('link', { name: 'Set it up in Settings › HOPS helpers' }).getAttribute('href')).toBe('/settings/helpers');
	});

	it('a lost stream says the script may still be running', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'error', error: new RunError('stream-lost', { reason: 'reset' }) });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Lost contact\. .*The script may still be running\./));
		// It may still be going: no Run again.
		expect(screen.queryByRole('button', { name: 'Run again' })).toBeNull();
	});

	// A29-2: what this page never got is never told as "It printed nothing."
	const NOT_GOT = "This page didn't get what it printed.";
	const refusedOrLost = async (code: 'too-many-viewers' | 'too-many-streams' | 'stream-lost', over: Partial<RunsDeps> = {}) => {
		const s = setup(over);
		await s.runs.run(tileInfo(tile(), 'd1'));
		s.streams.get('r1')!({ type: 'error', error: new RunError(code) });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Lost contact\./));
		return s;
	};
	it.each(['too-many-viewers', 'too-many-streams', 'stream-lost'] as const)('no output reached this page (%s): it says so, never that nothing was printed', async (code) => {
		await refusedOrLost(code);
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe(NOT_GOT);
	});
	it("the end comes later, from HOPS's list: still said as not got", async () => {
		const end: EndInfo = { status: 'finished', exitCode: 0, durationMs: 2300 };
		const { runs } = await refusedOrLost('too-many-viewers', {
			activeRuns: vi.fn(async () => [{ runId: 'r1', tileId: 't1', action: 'restart-plex', computer: 'h1', computerName: 'pgdev', startedAt: '2026-12-30T10:00:00Z', state: 'finished' as const, end }])
		});
		await runs.refresh('d1');
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Finished in 2 seconds. It worked.'));
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe(NOT_GOT);
	});
	// R29-1: HOPS itself lost the computer (or its Stop got no answer), so nobody knows what it printed.
	it.each(['offline', 'lost', 'no-answer'] as const)('HOPS ended the run without seeing its end (%s), with no lines: said as not got', async (status) => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'end', seq: 1, status, durationMs: 2300 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^(Ended early|Lost contact)\./));
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe(NOT_GOT);
	});
	// R29-2: some lines came, then the connection dropped: "It worked." above them never passes them off as all of it.
	it("lines arrived, the connection dropped and the end comes from HOPS's list: the rest is said to be missing", async () => {
		const end: EndInfo = { status: 'finished', exitCode: 0, durationMs: 2300 };
		const { runs, streams } = setup({
			activeRuns: vi.fn(async () => [{ runId: 'r1', tileId: 't1', action: 'restart-plex', computer: 'h1', computerName: 'pgdev', startedAt: '2026-12-30T10:00:00Z', state: 'finished' as const, end }])
		});
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'out', seq: 1, line: 'Stopping Plex' });
		streams.get('r1')!({ type: 'error', error: new RunError('stream-lost') });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Lost contact\./));
		await runs.refresh('d1');
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Finished in 2 seconds. It worked.'));
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe('Stopping Plex');
		expect(screen.getByTestId('run-output-missed').textContent).toBe("This page lost contact before the end, so it didn't get anything printed after the last line above.");
	});
	it('lines arrived and this page followed the run to its end: nothing is said to be missing', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'out', seq: 1, line: 'Stopping Plex' });
		streams.get('r1')!({ type: 'end', seq: 2, status: 'finished', exitCode: 0, durationMs: 2300 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Finished/));
		expect(screen.queryByTestId('run-output-missed')).toBeNull();
	});
	// R29b-3: a script that never started printed nothing to get or to miss: the bar says why, and no output is spoken of.
	it.each(['could-not-start', 'missing-action'] as const)('the script never started (%s): nothing is said of its output, whether its end came here or from HOPS\'s list', async (status) => {
		const end: EndInfo = { status, durationMs: 0, reason: 'Permission denied.' };
		const { runs } = await refusedOrLost('stream-lost', {
			activeRuns: vi.fn(async () => [{ runId: 'r1', tileId: 't1', action: 'restart-plex', computer: 'h1', computerName: 'pgdev', startedAt: '2026-12-30T10:00:00Z', state: 'finished' as const, end }])
		});
		await runs.refresh('d1');
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe("Couldn't start. Permission denied."));
		expect(screen.queryByRole('log')).toBeNull();
		expect(text()).not.toMatch(/what it printed|printed nothing/);
		document.body.innerHTML = '';
		const direct = setup();
		await direct.runs.run(tileInfo(tile(), 'd1'));
		direct.streams.get('r1')!({ type: 'end', seq: 1, ...end });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe("Couldn't start. Permission denied."));
		expect(screen.queryByRole('log')).toBeNull();
	});
	// R29c-1: the helper can stop a script it had started and end the run as not started: what it printed stays.
	it.each(['could-not-start', 'missing-action'] as const)('a line came before the run ended as not started (%s): it stays on screen', async (status) => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'out', seq: 1, line: 'Stopping Plex' });
		await waitFor(() => expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe('Stopping Plex'));
		streams.get('r1')!({ type: 'end', seq: 2, status, durationMs: 0, reason: 'Permission denied.' });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe("Couldn't start. Permission denied."));
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe('Stopping Plex');
	});
	it('a run this page followed to its end, with no lines: it printed nothing', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'end', seq: 1, status: 'finished', exitCode: 0, durationMs: 2300 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toMatch(/^Finished/));
		expect(screen.getByRole('log', { name: 'Output' }).textContent).toBe('It printed nothing.');
	});

	it('Close leaves the script running', async () => {
		const { runs, deps } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		await fireEvent.click(screen.getAllByRole('button', { name: 'Close' }).at(-1)!);
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(deps.stopRun).not.toHaveBeenCalled();
	});
});

describe('ScriptRunPopup: accessibility (I-4) and starting (I-2)', () => {
	it('one status region from the start: its words change, the timer is outside it and never live', async () => {
		let release!: (v: { runId: string; existing: boolean }) => void;
		const { runs, streams } = setup({ startRun: vi.fn(() => new Promise<{ runId: string; existing: boolean }>((res) => (release = res))) });
		void runs.run(tileInfo(tile(), 'd1'));
		const status = await screen.findByTestId('run-state');
		expect(status.getAttribute('role')).toBe('status');
		expect(status.getAttribute('aria-live')).toBe('polite');
		expect(status.textContent).toBe('Starting…');

		release({ runId: 'r1', existing: false });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Running'));
		expect(screen.getByTestId('run-state')).toBe(status); // the same element, not a new one
		const timer = screen.getByTestId('run-timer');
		expect(status.contains(timer)).toBe(false);
		expect(timer.getAttribute('role')).toBe('timer');
		expect(timer.getAttribute('aria-live')).toBe('off');
		// No live region holds the timer.
		expect(timer.closest('[aria-live="polite"],[aria-live="assertive"],[role="status"],[role="alert"]')).toBeNull();
		// The output log is not live either.
		expect(screen.getByRole('log', { name: 'Output' }).getAttribute('aria-live')).toBe('off');

		streams.get('r1')!({ type: 'end', seq: 2, status: 'finished', exitCode: 0, durationMs: 2300 });
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Finished in 2 seconds. It worked.'));
		expect(screen.getByTestId('run-state')).toBe(status);
		expect(screen.queryByTestId('run-timer')).toBeNull();
	});
});

describe('ScriptRunPopup: trimming', () => {
	// A29-7 (R30): the counts and sizes of the notes have commas, as every count in HOPS.
	it('the counts and sizes in the trim notes are written in the one number style', async () => {
		const { runs, streams } = setup({ maxLines: 2 });
		await runs.run(tileInfo(tile(), 'd1'));
		const on = streams.get('r1')!;
		for (let i = 1; i <= 1502; i++) on({ type: 'out', seq: i, line: 'x'.repeat(1023) });
		await waitFor(() => expect(screen.getByTestId('run-window-trimmed').textContent).toContain('trimmed here: 1,500 lines, about 1,500 KB (this window keeps the last 2 lines)'));
		on({ type: 'out', seq: 2000, line: 'q'.repeat(64 * 1024 + 1200 * 1024) });
		on({ type: 'out', seq: 2001, line: 'q'.repeat(64 * 1024 + 1024) });
		await waitFor(() => expect(screen.getByTestId('run-line-cut').textContent?.trim()).toBe("2 lines longer than 64 KB were cut here: about 1,201 KB of them isn't shown."));
	});
	it('the trim notes name what trimmed: lines, size, cut lines', async () => {
		const { runs, streams } = setup({ maxLines: 2, maxBytes: 65_000 });
		await runs.run(tileInfo(tile(), 'd1'));
		const on = streams.get('r1')!;
		for (let i = 1; i <= 4; i++) on({ type: 'out', seq: i, line: `l${i}` });
		await waitFor(() => expect(screen.getByTestId('run-window-trimmed').textContent).toContain('this window keeps the last 2 lines'));
		on({ type: 'out', seq: 5, line: 'q'.repeat(70_000) });
		await waitFor(() => expect(screen.getByTestId('run-window-trimmed').textContent).toContain('the last 2 lines and about 63 KB'));
		expect(screen.getByTestId('run-line-cut').textContent).toContain('1 line longer than 64 KB was cut');
	});
});
