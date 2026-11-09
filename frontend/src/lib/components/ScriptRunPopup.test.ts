import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import ScriptRunPopup from './ScriptRunPopup.svelte';
import { createRuns, tileInfo, type RunsDeps } from '$lib/helper/runs';
import { BROWSER_PROMPT_HINT, HelperError, type EndInfo, type RunEvent } from '$lib/helper/client';
import type { Entry } from '$lib/types';

// The SSH script pop-up: live lines (errors marked), a running timer and Stop, the end line for each
// status, and the no-helper pop-up in each state's own words with the link to /helper.

let t = 1_000_000;
function setup(over: Partial<RunsDeps> = {}) {
	const streams = new Map<string, (e: RunEvent) => void>();
	const deps: RunsDeps = {
		startRun: vi.fn(async () => ({ runId: 'r1', existing: false })),
		streamRun: vi.fn((id: string, on: (e: RunEvent) => void) => {
			streams.set(id, on);
			return () => {};
		}),
		stopRun: vi.fn(async () => {}),
		activeRuns: vi.fn(async () => []),
		findHelper: vi.fn(async () => ({ state: 'not-found' as const })),
		confirm: vi.fn(async () => true),
		toast: { info: vi.fn(), success: vi.fn(), error: vi.fn(), warning: vi.fn() },
		now: () => t,
		flushMs: 0,
		storage: () => undefined,
		...over
	};
	const runs = createRuns(deps);
	render(ScriptRunPopup, { runs, now: () => t });
	return { runs, deps, streams };
}

const tile = (over: Partial<Entry> = {}): Entry =>
	({ id: 't1', type: 'sshScript', name: 'Restart Plex', action: 'restart-plex', url: '', icon: '', openMode: 'newtab', size: 'medium', ...over }) as Entry;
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
		[{ status: 'missing-action', durationMs: 0 }, "This computer's HOPS actions folder has no script called 'restart-plex'"]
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
		on({ type: 'out', seq: 3, line: '… earlier output trimmed (2048 KB)' });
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

	it('a start the helper refused: the message and its reason', async () => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new HelperError('internal', 'disk full'))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain("Couldn't run it: Something went wrong inside the HOPS helper.");
		expect(alert.textContent).toContain('disk full');
	});

	it('a lost stream says the script may still be running', async () => {
		const { runs, streams } = setup();
		await runs.run(tileInfo(tile(), 'd1'));
		streams.get('r1')!({ type: 'error', error: new HelperError('stream-lost', 'reset') });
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

	it('still starting after a while: the browser-prompt hint', async () => {
		const { runs } = setup({ startRun: vi.fn(() => new Promise<{ runId: string; existing: boolean }>(() => {})), slowStartMs: 5 });
		void runs.run(tileInfo(tile(), 'd1'));
		expect(await screen.findByTestId('run-prompt-hint')).toHaveProperty('textContent', BROWSER_PROMPT_HINT);
	});
});

describe('ScriptRunPopup: no HOPS helper', () => {
	it('while the click looks for the helper: "Looking for the HOPS helper on this computer…" in the same status region', async () => {
		let resolve!: (r: { state: 'not-found' }) => void;
		const { runs } = setup({
			startRun: vi.fn(async () => Promise.reject(new HelperError('not-connected'))),
			findHelper: vi.fn(() => new Promise<{ state: 'not-found' }>((res) => (resolve = res))) as never
		});
		const p = runs.run(tileInfo(tile(), 'd1'));
		await waitFor(() => expect(screen.getByTestId('run-state').textContent).toBe('Looking for the HOPS helper on this computer…'));
		resolve({ state: 'not-found' });
		await p;
		await waitFor(() => expect(text()).toContain("which isn't on this device."));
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

	it.each([
		['not-found', "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."],
		['unsupported-device', "This tile runs 'restart-plex' through the HOPS helper, which isn't on this device."],
		['blocked', "This tile runs 'restart-plex' through the HOPS helper, which HOPS can't use from here."]
	] as const)('%s: the lead, the state\'s message and detail, and the link to /helper', async (code, lead) => {
		const { runs } = setup({ startRun: vi.fn(async () => Promise.reject(new HelperError(code, 'the detail'))) });
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(text()).toContain(lead);
		expect(text()).toContain(new HelperError(code).message);
		expect(text()).toContain('the detail');
		expect(screen.getByRole('link', { name: "Open This computer's helper" }).getAttribute('href')).toBe('/helper');
	});

	it('the browser-prompt hint when the browser may have been asking', async () => {
		const { runs } = setup({
			startRun: vi.fn(async () => Promise.reject(new HelperError('not-connected'))),
			findHelper: vi.fn(async () => ({ state: 'not-found' as const, promptPossible: true }))
		});
		await runs.run(tileInfo(tile(), 'd1'));
		await screen.findByRole('dialog', { name: 'Restart Plex' });
		expect(text()).toContain(BROWSER_PROMPT_HINT);
	});
});
