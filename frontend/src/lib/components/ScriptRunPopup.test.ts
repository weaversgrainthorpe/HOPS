import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import ScriptRunPopup from './ScriptRunPopup.svelte';
import { createRuns, tileInfo, type RunsDeps } from '$lib/helper/runs';
import { RunError, type EndInfo, type RunEvent } from '$lib/helper/runApi';
import type { Entry } from '$lib/types';

// The SSH script pop-up: live lines (errors marked), a running timer and Stop, the end line for each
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

const tile = (over: Partial<Entry> = {}): Entry =>
	({ id: 't1', type: 'sshScript', name: 'Restart Plex', computer: 'h1', action: 'restart-plex', url: '', icon: '', openMode: 'newtab', size: 'medium', ...over }) as Entry;
const text = () => (document.body.textContent ?? '').replace(/\s+/g, ' ');

beforeEach(() => {
	t = 1_000_000;
	document.body.innerHTML = '';
});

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

	it.each<[Partial<EndInfo> & Pick<EndInfo, 'status'>, string]>([
		[{ status: 'finished', exitCode: 0, durationMs: 2300 }, 'Finished in 2.3 s'],
		[{ status: 'failed', exitCode: 3, durationMs: 2300 }, 'Failed (exit 3) after 2.3 s'],
		[{ status: 'stopped', durationMs: 2300 }, 'Stopped by you'],
		[{ status: 'timed-out', durationMs: 300000 }, 'Stopped after its time limit (5 minutes)'],
		[{ status: 'could-not-start', durationMs: 0, reason: 'permission denied' }, "Couldn't start: permission denied"],
		[{ status: 'missing-action', durationMs: 0 }, "This computer's HOPS actions folder has no script called 'restart-plex'"],
		[{ status: 'lost', durationMs: 0, reason: "The helper on 'pgdev' restarted, which stops a running script, so this run ended early." }, "The helper on 'pgdev' restarted, which stops a running script, so this run ended early."],
		[{ status: 'offline', durationMs: 0, reason: "'pgdev' stopped answering while 'restart-plex' ran; its end wasn't seen." }, "'pgdev' stopped answering while 'restart-plex' ran; its end wasn't seen."]
	])('end %o reads "%s", and Stop goes', async (e, want) => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile({ stopAfterMinutes: 5 }), 'd1'));
		streams.get('r1')!({ type: 'end', seq: 9, durationMs: 0, ...e } as RunEvent);
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe(want));
		expect(screen.queryByRole('button', { name: 'Stop' })).toBeNull();
		expect(screen.queryByTestId('run-timer')).toBeNull();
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
		await runs.run(tileInfo(tile({ showOutput: false }), 'd1'));
		expect(screen.queryByRole('dialog')).toBeNull();
		await runs.run(tileInfo(tile({ showOutput: false }), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(text()).toContain('Show the output is off for this tile.');
		expect(screen.queryByRole('log')).toBeNull();
		expect(screen.getByRole('button', { name: 'Stop' })).toBeTruthy();
	});

	it('a start HOPS refused: its own words and the reason', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('unreachable', { reason: 'Failed to fetch' }))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain("HOPS couldn't be reached. Check the connection to HOPS, then try again.");
		expect(alert.textContent).toContain('Failed to fetch');
		expect(screen.queryByRole('log')).toBeNull();
	});

	it('an offline computer: "\'<computer>\' isn\'t connected to HOPS right now, so \'<name>\' can\'t run."', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('computer-offline', { computer: 'pgdev' }))) });
		await runs.run(tileInfo(tile(), 'd1'));
		const alert = await screen.findByTestId('run-refused');
		expect(alert.textContent?.trim()).toBe("'pgdev' isn't connected to HOPS right now, so 'Restart Plex' can't run.");
	});

	it('a computer HOPS doesn\'t know: the words, and for the admin the way to Settings › HOPS helpers', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new RunError('computer-unknown'))) });
		await runs.run(tileInfo(tile(), 'd1'));
		const alert = await screen.findByTestId('run-refused');
		expect(alert.textContent).toContain("This tile's computer isn't set up on this HOPS.");
		expect(screen.getByRole('link', { name: 'Set it up in Settings › HOPS helpers' }).getAttribute('href')).toBe('/settings/helpers');
	});

	it('a lost stream says the script may still be running', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'error', error: new RunError('stream-lost', { reason: 'reset' }) });
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain('The script may still be running.');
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
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Finished in 2.3 s'));
		expect(screen.getByTestId('run-state')).toBe(status);
		expect(screen.queryByTestId('run-timer')).toBeNull();
	});
});

describe('ScriptRunPopup: trimming', () => {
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
