import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';
import { render, screen } from '@testing-library/svelte';

const { route } = vi.hoisted(() => ({ route: { v: null as unknown } }));
vi.mock('./config', async () => {
	const actual = await vi.importActual<typeof import('./config')>('./config');
	const { writable } = await import('svelte/store');
	route.v = writable<unknown>(undefined);
	return { ...actual, currentRoute: route.v };
});
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	saveDashboardV3: vi.fn(),
	deleteDashboard: vi.fn(),
	takeEditLease: vi.fn(),
	releaseEditLease: vi.fn(),
	getConfig: vi.fn(),
	listSettings: vi.fn(),
	getDashboardSettings: vi.fn(),
	logout: vi.fn()
}));

import * as api from '$lib/utils/api';
import { EditLeaseError } from '$lib/utils/api';
import { config, layoutStale, deleteDashboard, saveDashboardDetails } from './config';
import { isAuthenticated } from './auth';
import { editMode, enableEditMode, disableEditMode, followRoute } from './editMode';
import { session, apply, save, leaseLost, resetEditSessionForTests } from './editSession';
import { initEditLease, resetEditLeaseForTests, LEASE_RENEW_MS, ACTIVE_RENEW_MIN_MS } from './editLease';
import { toast } from './toast';
import { updateNode } from '$lib/editor/treeOps';
import ConflictBanner from '$lib/components/ConflictBanner.svelte';
import type { LayoutDashboard, LayoutDoc, LayoutNode } from '$lib/types/layout';
import type { Config } from '$lib/types';

const WORDS = "'D' is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.";

function dash(id = 'd', name = 'D'): LayoutDashboard {
	return {
		id, name, path: '/' + id, revision: 7,
		tabs: [{ id: id + 't', name: 'One', root: { columns: 24, children: [
			{ kind: 'tile', id: id + 'a', name: 'a', url: 'http://x', placement: { x: 0, y: 0, w: 2, h: 2 } } as unknown as LayoutNode
		] } }]
	};
}
const doc = (): LayoutDoc => ({ schemaVersion: 3, layoutVersion: 3, dashboards: [dash(), dash('e', 'E')] });
const setRoute = (id: string | undefined) => (route.v as import('svelte/store').Writable<unknown>).set(id ? { id } : undefined);
const flush = async () => {
	for (let i = 0; i < 5; i++) await Promise.resolve();
};
const take = vi.mocked(api.takeEditLease);
const release = vi.mocked(api.releaseEditLease);
const edit = () => apply('Rename', (d) => updateNode(d, 'da', { name: 'changed' } as Partial<LayoutNode>));

let stop: () => void;
beforeEach(() => {
	vi.clearAllMocks();
	vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
	vi.setSystemTime(new Date('2026-11-13T10:42:00'));
	resetEditSessionForTests();
	resetEditLeaseForTests();
	toast.clear();
	layoutStale.set(false);
	config.set(doc() as unknown as Config);
	isAuthenticated.set(true);
	editMode.set(false);
	setRoute('d');
	take.mockResolvedValue({ token: 'tok-1', since: '2026-11-13T10:42:00Z', holderLabel: 'Firefox on Linux', retaken: false });
	release.mockResolvedValue(true);
	stop = initEditLease();
});
afterEach(() => {
	stop();
	vi.useRealTimers();
});

describe('the edit lease', () => {
	it('begin takes the lease, the timer renews it, close releases it', async () => {
		expect(await enableEditMode()).toBe(true);
		expect(take).toHaveBeenCalledTimes(1);
		expect(take).toHaveBeenCalledWith('d', '', true);
		expect(get(session)?.dashboardId).toBe('d');

		// Every minute while the session is open, with its token (no change made: not active).
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenCalledTimes(2);
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', false);

		// A change renews it at once (at most every ACTIVE_RENEW_MIN_MS), as active.
		vi.advanceTimersByTime(ACTIVE_RENEW_MIN_MS);
		edit();
		await flush();
		expect(take).toHaveBeenCalledTimes(3);
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', true);
		edit(); // too soon: noted, sent with the next renewal
		await flush();
		expect(take).toHaveBeenCalledTimes(3);
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', true);

		// The session's own save carries the token.
		vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 8 });
		expect(await save()).toBe('saved');
		expect(vi.mocked(api.saveDashboardV3).mock.calls[0][3]).toEqual({ leaseToken: 'tok-1' });

		expect(release).not.toHaveBeenCalled();
		expect(await disableEditMode()).toBe(true);
		expect(release).toHaveBeenCalledWith('d', 'tok-1');
		// Closed: no more renewals.
		take.mockClear();
		vi.advanceTimersByTime(LEASE_RENEW_MS * 2);
		await flush();
		expect(take).not.toHaveBeenCalled();
	});

	it('a refused take keeps edit mode off and shows the server\'s words', async () => {
		take.mockRejectedValue(new EditLeaseError(WORDS, 'd', 'D', 'Chrome on Windows'));
		const err = vi.spyOn(toast, 'error');
		expect(await enableEditMode()).toBe(false);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		expect(err).toHaveBeenCalledWith(WORDS, 0);
	});

	it('a take that fails for another reason keeps edit mode off, saying why', async () => {
		take.mockRejectedValue(new Error('Failed to fetch'));
		const err = vi.spyOn(toast, 'error');
		expect(await enableEditMode()).toBe(false);
		expect(get(session)).toBeNull();
		expect(err.mock.calls[0][0]).toMatch(/^Editing can't start: HOPS couldn't note that this dashboard is being edited here \(Failed to fetch\)/);
	});

	it('a lease lost to another browser: a draft with changes is kept, and the banner says so', async () => {
		await enableEditMode();
		edit();
		await flush();
		take.mockRejectedValue(new EditLeaseError(WORDS));
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(get(leaseLost)).toEqual({ dashboardId: 'd', message: WORDS });
		expect(get(session)?.draft.tabs[0].root.children[0].name).toBe('changed');
		render(ConflictBanner);
		const banner = screen.getByTestId('lease-lost');
		expect(banner.textContent).toContain(WORDS);
		expect(banner.textContent).toContain('Your changes here are kept');
		expect(screen.getByRole('button', { name: 'Save my version as a new dashboard' })).toBeTruthy();
		// Back once this browser holds it again.
		take.mockResolvedValue({ token: 'tok-2', since: '', holderLabel: '', retaken: false });
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(get(leaseLost)).toBeNull();
	});

	it('a lease lost by a CLEAN session ends editing, saying why', async () => {
		await enableEditMode();
		take.mockRejectedValue(new EditLeaseError(WORDS));
		const err = vi.spyOn(toast, 'error');
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
		expect(err).toHaveBeenCalledWith(`${WORDS} Editing here has stopped.`, 0);
	});

	it('a lease the server lost (a restart) is taken again with the same token, quietly', async () => {
		await enableEditMode();
		take.mockResolvedValue({ token: 'tok-1', since: '', holderLabel: '', retaken: true });
		const warn = vi.spyOn(toast, 'warning');
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', false);
		expect(get(session)).not.toBeNull();
		expect(get(leaseLost)).toBeNull();
		expect(warn).not.toHaveBeenCalled();
	});

	it('a renewal that gets no answer is said once, and the draft is kept', async () => {
		await enableEditMode();
		take.mockRejectedValue(new Error('Failed to fetch'));
		const warn = vi.spyOn(toast, 'warning');
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(warn).toHaveBeenCalledTimes(1);
		expect(warn.mock.calls[0][0]).toMatch(/^HOPS couldn't renew 'D' as being edited here \(Failed to fetch\)/);
		expect(get(session)).not.toBeNull();
	});

	it('following the route to another dashboard releases the old lease and takes the new one', async () => {
		await enableEditMode();
		setRoute('e');
		followRoute();
		await flush();
		expect(release).toHaveBeenCalledWith('d', 'tok-1');
		expect(take).toHaveBeenLastCalledWith('e', '', true);
	});

	it('a session save refused by another browser\'s lease keeps the draft and shows its words', async () => {
		await enableEditMode();
		edit();
		vi.mocked(api.saveDashboardV3).mockRejectedValue(new EditLeaseError(WORDS));
		const err = vi.spyOn(toast, 'error');
		expect(await save()).toBe('error');
		expect(get(leaseLost)?.message).toBe(WORDS);
		expect(err).toHaveBeenCalledWith(`Not saved: ${WORDS}`);
		expect(get(session)?.draft.tabs[0].root.children[0].name).toBe('changed');
	});

	it('Delete and the Edit dashboard dialog\'s Save (Settings › Dashboards) show the words in a toast that stays', async () => {
		vi.mocked(api.deleteDashboard).mockRejectedValue(new EditLeaseError(WORDS));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(new EditLeaseError(WORDS));
		const err = vi.spyOn(toast, 'error');
		await expect(deleteDashboard('d')).rejects.toThrow(WORDS);
		expect(err).toHaveBeenLastCalledWith(`Not deleted: ${WORDS}`, 0);
		await expect(saveDashboardDetails('d', { name: 'New name' } as Parameters<typeof saveDashboardDetails>[1])).rejects.toThrow(WORDS);
		expect(err).toHaveBeenLastCalledWith(`Not saved: ${WORDS}`, 0);
		expect(get(config)?.dashboards.find((x) => x.id === 'd')?.name).toBe('D');
	});
});

describe('Add to HOPS and a clean edit in another tab of this browser', () => {
	it('sends that edit\'s lease token with its direct save', async () => {
		const { chooseRoute } = await import('$lib/utils/editPresence');
		const presence = new Map([['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k', lease: 'tok-x' }]]]);
		expect(chooseRoute('d', null, presence)).toEqual({ kind: 'save-notify', lease: 'tok-x' });
		const noLease = new Map([['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k' }]]]);
		expect(chooseRoute('d', null, noLease)).toEqual({ kind: 'save-notify' });
	});
});

describe('this browser\'s fast first check', () => {
	it('counts an open edit in another tab that holds the lease, even with nothing unsaved', async () => {
		const { protectedIds } = await import('$lib/utils/editPresence');
		const p = new Map([
			['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k', lease: 'tok' }]],
			['e', [{ dashboardId: 'e', dirty: false, tabKey: 'k2' }]]
		]);
		expect([...protectedIds(p)]).toEqual(['d']);
	});
});
