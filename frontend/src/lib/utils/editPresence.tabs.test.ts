// Task 14 review I-1 (2): what the other tabs of this browser are editing counts for the "being
// edited" rule (dashboardsBeingEdited), over BroadcastChannel.
import { describe, it, expect, afterEach, vi } from 'vitest';
vi.mock('#lib/stores/config.ts', async () => ({
	...(await vi.importActual<object>('#lib/stores/config.ts')),
	loadConfig: vi.fn(async () => {})
}));
import { loadConfig } from '#lib/stores/config.ts';
import { initEditPresence, protectedIds, PRESENCE_REFRESH_MS, type Msg } from './editPresence';
import { dashboardsBeingEdited } from '#lib/stores/editSession.ts';

class FakeChannel {
	static all: FakeChannel[] = [];
	sent: Msg[] = [];
	onmessage: ((e: MessageEvent<Msg>) => void) | null = null;
	constructor(public name: string) {
		FakeChannel.all.push(this);
	}
	postMessage(m: Msg) {
		this.sent.push(m);
	}
	close() {}
	/** A message from another tab. */
	hear(m: Msg) {
		this.onmessage?.({ data: m } as MessageEvent<Msg>);
	}
}

let stop: (() => void) | null = null;
afterEach(() => {
	stop?.();
	stop = null;
	FakeChannel.all = [];
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

describe('other tabs over BroadcastChannel', () => {
	it('asks at once; an answer or announcement with unsaved changes counts, a clean edit does not, and an empty one clears it', () => {
		vi.stubGlobal('BroadcastChannel', FakeChannel);
		stop = initEditPresence();
		const ch = FakeChannel.all[0];
		const who = ch.sent.find((m) => m.type === 'who') as Extract<Msg, { type: 'who' }>;
		expect(who).toBeTruthy();
		ch.hear({ type: 'here', reqId: who.reqId, tabKey: 'x', edits: [{ dashboardId: 'd1', dirty: true }] });
		expect(dashboardsBeingEdited().has('d1')).toBe(true);
		ch.hear({ type: 'state', tabKey: 'y', edits: [{ dashboardId: 'd2', dirty: false }] });
		expect(dashboardsBeingEdited().has('d2')).toBe(false);
		ch.hear({ type: 'state', tabKey: 'y', edits: [{ dashboardId: 'd2', dirty: true, parked: true }] });
		expect(dashboardsBeingEdited().has('d2')).toBe(true);
		ch.hear({ type: 'state', tabKey: 'x', edits: [] });
		expect(dashboardsBeingEdited().has('d1')).toBe(false);
	});

	it('asks again every so often, so a tab that closed without saying so drops out', async () => {
		vi.useFakeTimers();
		vi.stubGlobal('BroadcastChannel', FakeChannel);
		stop = initEditPresence();
		const ch = FakeChannel.all[0];
		ch.hear({ type: 'state', tabKey: 'gone', edits: [{ dashboardId: 'd1', dirty: true }] });
		expect(dashboardsBeingEdited().has('d1')).toBe(true);
		await vi.advanceTimersByTimeAsync(PRESENCE_REFRESH_MS + 1500); // nobody answers the new question
		expect(dashboardsBeingEdited().has('d1')).toBe(false);
	});

	it('when another tab\'s unsaved changes end (saved or discarded), this tab reads the layout again (no stale "changed somewhere else")', () => {
		vi.stubGlobal('BroadcastChannel', FakeChannel);
		stop = initEditPresence();
		const ch = FakeChannel.all[0];
		vi.mocked(loadConfig).mockClear();
		ch.hear({ type: 'state', tabKey: 'x', edits: [{ dashboardId: 'd1', dirty: true }] });
		expect(loadConfig).not.toHaveBeenCalled();
		ch.hear({ type: 'state', tabKey: 'x', edits: [{ dashboardId: 'd1', dirty: false }] });
		expect(loadConfig).toHaveBeenCalledWith({ background: true });
	});

	it('protectedIds: unsaved or parked only', () => {
		const p = new Map([
			['a', [{ dashboardId: 'a', dirty: false, tabKey: 't' }]],
			['b', [{ dashboardId: 'b', dirty: true, tabKey: 't' }]]
		]);
		expect([...protectedIds(p)]).toEqual(['b']);
	});
});
