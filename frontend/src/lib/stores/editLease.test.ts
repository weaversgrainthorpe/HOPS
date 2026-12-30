import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { get } from 'svelte/store';
import { render, screen } from '@testing-library/svelte';

const { route } = vi.hoisted(() => ({ route: { v: null as unknown } }));
vi.mock('./config', async () => {
	const actual = await vi.importActual<typeof import('./config')>('./config');
	const { writable } = await import('svelte/store');
	route.v = writable<unknown>(undefined);
	return { ...actual, currentRoute: route.v };
});
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	saveDashboard: vi.fn(),
	deleteDashboard: vi.fn(),
	takeEditLease: vi.fn(),
	releaseEditLease: vi.fn(),
	getConfig: vi.fn(),
	listSettings: vi.fn(),
	getDashboardSettings: vi.fn(),
	logout: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { EditLeaseError } from '#lib/utils/api.ts';
import { config, layoutStale, deleteDashboard, saveDashboardDetails } from './config';
import { isAuthenticated } from './auth';
import { editMode, enableEditMode, disableEditMode, followRoute } from './editMode';
import { session, apply, save, leaseLost, resetEditSessionForTests } from './editSession';
import { initEditLease, resetEditLeaseForTests, LEASE_RENEW_MS, ACTIVE_RENEW_MIN_MS } from './editLease';
import { toast } from './toast';
import { confirmModalState, closeConfirmModal } from './confirmModal';
import { updateNode } from '#lib/editor/treeOps.ts';
import ConflictBanner from '#lib/components/ConflictBanner.svelte';
import type { TreeDashboard, TreeConfig, TreeItem } from '#lib/types/layout.ts';
import type { Config } from '#lib/types/index.ts';

const WORDS = "\"D\" is being edited in another browser (Chrome on Windows, since 10:42). Save or discard there first.";

function dash(id = 'd', name = 'D'): TreeDashboard {
	return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
		id, name, path: '/' + id, position: 0, revision: 7,
		tabs: [{ stopsStatusChecks: false, id: id + 't', name: 'One', items: [
			{ kind: 'link', id: id + 'a', name: 'a', link: { url: 'http://x', statusCheck: false }, placement: { x: 0, y: 0 } } as unknown as TreeItem
		] }]
	};
}
const doc = (): TreeConfig => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(), dash('e', 'E')] });
const setRoute = (id: string | undefined) => (route.v as import('svelte/store').Writable<unknown>).set(id ? { id } : undefined);
const flush = async () => {
	for (let i = 0; i < 5; i++) await Promise.resolve();
};
const take = vi.mocked(api.takeEditLease);
const release = vi.mocked(api.releaseEditLease);
const edit = () => apply('Rename', (d) => updateNode(d, 'da', { name: 'changed' } as Partial<TreeItem>));

let stop: () => void;
beforeEach(() => {
	vi.clearAllMocks();
	vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
	vi.setSystemTime(new Date('2026-11-13T10:42:00'));
	resetEditSessionForTests();
	resetEditLeaseForTests();
	sessionStorage.clear();
	if (get(confirmModalState).isOpen) closeConfirmModal(false);
	toast.clear();
	layoutStale.set(false);
	config.set(doc() as unknown as Config);
	isAuthenticated.set(true);
	editMode.set(false);
	setRoute('d');
	take.mockResolvedValue({ token: 'tok-1', since: '2026-11-13T10:42:00Z', holderLabel: 'Firefox on Linux', retaken: false, idle: false, takenOver: false });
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
		expect(take).toHaveBeenCalledWith('d', '', true, false);
		expect(get(session)?.dashboardId).toBe('d');

		// Every minute while the session is open, with its token (no change made: not active).
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenCalledTimes(2);
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', false, false);

		// A change renews it at once (at most every ACTIVE_RENEW_MIN_MS), as active.
		vi.advanceTimersByTime(ACTIVE_RENEW_MIN_MS);
		edit();
		await flush();
		expect(take).toHaveBeenCalledTimes(3);
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', true, false);
		edit(); // too soon: noted, sent with the next renewal
		await flush();
		expect(take).toHaveBeenCalledTimes(3);
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', true, false);

		// The session's own save carries the token.
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8 });
		expect(await save()).toBe('saved');
		expect(vi.mocked(api.saveDashboard).mock.calls[0][3]).toEqual({ leaseToken: 'tok-1' });

		expect(release).not.toHaveBeenCalled();
		expect(await disableEditMode()).toBe(true);
		expect(release).toHaveBeenCalledWith('d', 'tok-1');
		// Closed: no more renewals.
		take.mockClear();
		vi.advanceTimersByTime(LEASE_RENEW_MS * 2);
		await flush();
		expect(take).not.toHaveBeenCalled();
	});

	it('a refused take keeps edit mode off and shows the server\'s words, with Take over editing', async () => {
		take.mockRejectedValueOnce(new EditLeaseError(WORDS, 'd', 'D', 'Chrome on Windows', '10:42'));
		const add = vi.spyOn(toast, 'add');
		expect(await enableEditMode()).toBe(false);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		const shown = add.mock.calls.at(-1)![0];
		expect(shown).toMatchObject({ type: 'error', message: WORDS, duration: 0 });
		expect(shown.action?.label).toBe('Take over editing');

		// Take over: asks first, in words; then takes it over and edit mode starts here.
		shown.action!.onClick();
		await flush();
		const q = get(confirmModalState);
		expect(q.isOpen).toBe(true);
		expect(q.options?.message).toBe(
			"\"D\" is being edited in another browser (Chrome on Windows, since 10:42). Take over? Changes not saved there stay there: when that browser saves, it is told the dashboard changed and can keep its changes as a new dashboard."
		);
		take.mockResolvedValue({ token: 'tok-9', since: '', holderLabel: '', retaken: false, idle: false, takenOver: true });
		closeConfirmModal(true);
		for (let i = 0; i < 4; i++) await flush();
		expect(take).toHaveBeenCalledWith('d', '', true, true);
		expect(get(editMode)).toBe(true);
		expect(get(session)?.dashboardId).toBe('d');
	});

	it('a write refused from outside an edit session offers Take over; taking over frees the dashboard', async () => {
		// A real 409 from HOPS through api.ts, which calls the handler initEditLease registered.
		const add = vi.spyOn(toast, 'add');
		const fetchMock = vi.fn(async () => new Response(JSON.stringify({
			error: WORDS, detail: WORDS, editLease: true, dashboardId: 'd', dashboardName: 'D', holderLabel: 'Chrome on Windows'
		}), { status: 409 }));
		vi.stubGlobal('fetch', fetchMock);
		try {
			const real = await vi.importActual<typeof import('#lib/utils/api.ts')>('#lib/utils/api.ts');
			await expect(real.resetConfig()).rejects.toThrow(WORDS);
		} finally {
			vi.unstubAllGlobals();
		}
		const shown = add.mock.calls.at(-1)![0];
		expect(shown).toMatchObject({ type: 'error', message: WORDS, duration: 0 });
		expect(shown.action?.label).toBe('Take over editing');
		take.mockResolvedValue({ token: 'tok-7', since: '', holderLabel: '', retaken: false, idle: false, takenOver: true });
		shown.action!.onClick();
		await flush();
		closeConfirmModal(true);
		for (let i = 0; i < 4; i++) await flush();
		expect(take).toHaveBeenCalledWith('d', '', true, true);
		// Nothing is being edited here, so the lease taken is given back at once.
		expect(release).toHaveBeenCalledWith('d', 'tok-7');
	});

	it('an edit taken over by another browser: a draft is kept with the words; a clean one ends', async () => {
		await enableEditMode();
		edit();
		await flush();
		const over = "Editing \"D\" was taken over in another browser (Firefox on Linux, at 11:00). Your changes here were not saved there.";
		take.mockRejectedValue(new EditLeaseError(over, 'd', 'D', 'Firefox on Linux', '11:00', true));
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(get(leaseLost)?.message).toBe(over);
		expect(get(session)).not.toBeNull();
	});

	it('the token is kept in this tab\'s sessionStorage, so a reload renews its own lease', async () => {
		await enableEditMode();
		expect(JSON.parse(sessionStorage.getItem('hops.editLease')!)).toEqual({ dashboardId: 'd', token: 'tok-1' });
		// A reload: memory is gone, the stored token is sent.
		stop();
		resetEditLeaseForTests();
		resetEditSessionForTests();
		editMode.set(false);
		stop = initEditLease();
		sessionStorage.setItem('hops.editLease', JSON.stringify({ dashboardId: 'd', token: 'tok-1' }));
		take.mockClear();
		expect(await enableEditMode()).toBe(true);
		expect(take).toHaveBeenCalledWith('d', 'tok-1', true, false);
		await disableEditMode();
		expect(sessionStorage.getItem('hops.editLease')).toBeNull();
	});

	it('back from the back/forward cache, the lease is taken again at once', async () => {
		await enableEditMode();
		take.mockClear();
		window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
		await flush();
		expect(take).toHaveBeenCalledTimes(1);
		window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: false }));
		await flush();
		expect(take).toHaveBeenCalledTimes(1);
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
		expect(get(session)?.draft.tabs[0].items[0].name).toBe('changed');
		render(ConflictBanner);
		const banner = screen.getByTestId('lease-lost');
		expect(banner.textContent).toContain(WORDS);
		expect(banner.textContent).toContain('Your changes here are kept');
		expect(screen.getByRole('button', { name: 'Save my version as a new dashboard' })).toBeTruthy();
		// Back once this browser holds it again.
		take.mockResolvedValue({ token: 'tok-2', since: '', holderLabel: '', retaken: false, idle: false, takenOver: false });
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
		take.mockResolvedValue({ token: 'tok-1', since: '', holderLabel: '', retaken: true, idle: false, takenOver: false });
		const warn = vi.spyOn(toast, 'warning');
		vi.advanceTimersByTime(LEASE_RENEW_MS);
		await flush();
		expect(take).toHaveBeenLastCalledWith('d', 'tok-1', false, false);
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
		expect(warn.mock.calls[0][0]).toMatch(/^HOPS lost touch while you edit 'D' \(Failed to fetch\)/);
		expect(get(session)).not.toBeNull();
	});

	it('following the route to another dashboard releases the old lease and takes the new one', async () => {
		await enableEditMode();
		setRoute('e');
		followRoute();
		await flush();
		expect(release).toHaveBeenCalledWith('d', 'tok-1');
		expect(take).toHaveBeenLastCalledWith('e', '', true, false);
	});

	it('a session save refused by another browser\'s lease keeps the draft and shows its words', async () => {
		await enableEditMode();
		edit();
		vi.mocked(api.saveDashboard).mockRejectedValue(new EditLeaseError(WORDS));
		const err = vi.spyOn(toast, 'error');
		expect(await save()).toBe('error');
		expect(get(leaseLost)?.message).toBe(WORDS);
		expect(err).toHaveBeenCalledWith(`Not saved: ${WORDS}`);
		expect(get(session)?.draft.tabs[0].items[0].name).toBe('changed');
	});

	it('a refused save says "Not saved" once, whatever HOPS\'s own words lead with (3.2a review #3)', async () => {
		await enableEditMode();
		edit();
		const err = vi.spyOn(toast, 'error');
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('Not saved: HOPS can\'t read what this page sent. Reload the page.'));
		expect(await save()).toBe('error');
		expect(err).toHaveBeenLastCalledWith('Not saved: HOPS can\'t read what this page sent. Reload the page.');
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('Couldn\'t save the dashboard, nothing was changed: the tile "A" has no name.'));
		expect(await save()).toBe('error');
		expect(err).toHaveBeenLastCalledWith('Couldn\'t save the dashboard, nothing was changed: the tile "A" has no name.');
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('disk full'));
		expect(await save()).toBe('error');
		expect(err).toHaveBeenLastCalledWith('Not saved: disk full');
	});

	it('Delete and the Edit dashboard dialog\'s Save (Settings › Dashboards) don\'t add a second message', async () => {
		vi.mocked(api.deleteDashboard).mockRejectedValue(new EditLeaseError(WORDS));
		vi.mocked(api.saveDashboard).mockRejectedValue(new EditLeaseError(WORDS));
		const err = vi.spyOn(toast, 'error');
		await expect(deleteDashboard('d')).rejects.toThrow(WORDS);
		await expect(saveDashboardDetails('d', { name: 'New name' } as Parameters<typeof saveDashboardDetails>[1])).rejects.toThrow(WORDS);
		// Not a second message: api.ts already showed the words with Take over editing (tested above).
		expect(err).not.toHaveBeenCalled();
		expect(get(config)?.dashboards.find((x) => x.id === 'd')?.name).toBe('D');
	});
});

describe('Add to HOPS and a clean edit in another tab of this browser', () => {
	it('sends that edit\'s lease token with its direct save', async () => {
		const { chooseRoute } = await import('#lib/utils/editPresence.ts');
		const presence = new Map([['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k', lease: 'tok-x' }]]]);
		expect(chooseRoute('d', null, presence)).toEqual({ kind: 'save-notify', lease: 'tok-x' });
		const noLease = new Map([['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k' }]]]);
		expect(chooseRoute('d', null, noLease)).toEqual({ kind: 'save-notify' });
	});
});

describe('this browser\'s fast first check', () => {
	it('counts an open edit in another tab that holds the lease, even with nothing unsaved', async () => {
		const { protectedIds } = await import('#lib/utils/editPresence.ts');
		const p = new Map([
			['d', [{ dashboardId: 'd', dirty: false, tabKey: 'k', lease: 'tok' }]],
			['e', [{ dashboardId: 'e', dirty: false, tabKey: 'k2' }]]
		]);
		expect([...protectedIds(p)]).toEqual(['d']);
	});
});
