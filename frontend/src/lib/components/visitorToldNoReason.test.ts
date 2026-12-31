import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';
import { get, writable } from 'svelte/store';

// Who is told why (R2): on a dashboard, a visitor reads what isn't shown and what to do, never HOPS's reason for it. The
// signed-in admin reads the reason; one who must first choose a new password doesn't yet. Every place a dashboard can
// show such a reason is here (a dashboard that couldn't load at all: DashboardLoadFailed.test.ts).
const nav = vi.hoisted(() => ({ goto: vi.fn(async () => {}) }));
vi.mock('$app/navigation', () => ({ goto: nav.goto, beforeNavigate: vi.fn(), afterNavigate: vi.fn(), snapshot: vi.fn() }));
import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/home'), params: { dashboard: 'home' }, route: { id: '/[dashboard]' } });
const { getBackendVersion } = vi.hoisted(() => ({ getBackendVersion: vi.fn(async () => ({ version: '3.2.0' }) as unknown) }));
vi.mock('#lib/utils/api.ts', async (orig) => ({ ...(await orig<object>()), getBackendVersion }));

import OtherDashboardsStatus from './OtherDashboardsStatus.svelte';
import SearchModal from './SearchModal.svelte';
import OfflineBanner from './OfflineBanner.svelte';
import BackendStatus from './BackendStatus.svelte';
import AboutModal from './AboutModal.svelte';
import Dashboard from './Dashboard.svelte';
import { isAuthenticated, mustChangePassword } from '#lib/stores/auth.ts';
import { config, configError, dashboardFetches, keptFailure, otherDashboards, showingKept } from '#lib/stores/config.ts';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import { staleReason } from '#lib/stores/status.ts';
import { toast } from '#lib/stores/toast.ts';
import { showOnDashboard } from '#lib/utils/showIt.ts';
import { HttpStatusError } from '#lib/utils/api.ts';
import { shownFor } from '#lib/helper/runs.ts';
import { dotFor } from '#lib/helper/computerDots.ts';
import { RunError } from '#lib/helper/runApi.ts';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const WHY = 'the database is locked';
const home = { id: 'd1', name: 'Home', path: '/home', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] } as unknown as TreeDashboard;
const lab = { id: 'd2', name: 'Lab', path: '/lab', position: 1, adminOnly: false, revision: 1, partial: true } as unknown as TreeDashboard;
const words = (el: Element | null) => (el?.textContent ?? '').replace(/\s+/g, ' ').trim();
const settle = () => new Promise((r) => setTimeout(r, 0));

const readers = {
	visitor: () => { isAuthenticated.set(false); mustChangePassword.set(false); },
	admin: () => { mustChangePassword.set(false); isAuthenticated.set(true); },
	'an admin who must first choose a new password': () => { mustChangePassword.set(true); isAuthenticated.set(true); }
};

beforeEach(() => {
	readers.visitor();
	localStorage.clear();
	toast.clear();
	backendStatus.reset();
	getBackendVersion.mockReset().mockResolvedValue({ version: '3.2.0' });
	config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [home, lab] } as unknown as Config);
	otherDashboards.set('ready');
	dashboardFetches.set({});
	configError.set(null);
	showingKept.set(false);
	keptFailure.set(null);
});
afterEach(() => {
	cleanup();
	config.set(null);
	readers.visitor();
	otherDashboards.set('loading');
	dashboardFetches.set({});
	configError.set(null);
	showingKept.set(false);
	keptFailure.set(null);
	toast.clear();
});

describe.each(['visitor', 'an admin who must first choose a new password'] as const)('%s: what to do, never why', (who) => {
	beforeEach(() => readers[who]());

	it('the bar about the other dashboards', () => {
		otherDashboards.set({ error: WHY });
		render(OtherDashboardsStatus);
		expect(words(screen.getByRole('alert').querySelector('p'))).toBe("Couldn't load the other dashboards. Click Retry in a minute.");
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
	});

	it('search: a dashboard that was not searched', async () => {
		localStorage.setItem('hops_search_scope', 'all');
		dashboardFetches.set({ d2: { error: WHY } });
		render(SearchModal, { onClose: () => {} });
		await settle();
		expect(words(screen.getByRole('button', { name: 'Retry loading Lab' }).closest('[role="status"]')!.querySelector('span'))).toBe('Not searched (couldn\'t load): "Lab". Click Retry in a minute.');
		expect(document.body.textContent).not.toContain(WHY);
	});

	it('search in this dashboard alone, which did not load', async () => {
		localStorage.setItem('hops_search_scope', 'this');
		config.set({ ...get(config), dashboards: [{ ...home, tabs: undefined, partial: true }, lab] } as unknown as Config);
		dashboardFetches.set({ d1: { error: WHY } });
		render(SearchModal, { onClose: () => {} });
		await settle();
		expect(words(document.querySelector('.search-failed p'))).toBe("Couldn't load this dashboard. Click Retry in a minute.");
		expect(document.body.textContent).not.toContain(WHY);
	});

	it('the banner over a saved copy', () => {
		showingKept.set(true);
		keptFailure.set(WHY);
		render(OfflineBanner);
		expect(words(screen.getByRole('status'))).toContain("Couldn't update it. Click Retry in a minute.");
		expect(words(screen.getByRole('status'))).not.toContain(WHY);
	});

	it('the dot: HOPS answers with an error, or its database cannot be read', async () => {
		getBackendVersion.mockRejectedValue(new Error('Server error (500)'));
		render(BackendStatus);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: 'HOPS is having problems' }));
		expect(words(screen.getByRole('tooltip').querySelector('span'))).toBe("HOPS isn't working properly right now. Click Retry in a minute.");
		getBackendVersion.mockResolvedValue({ version: '3.2.0', database: { connected: false } });
		await backendStatus.check();
		await backendStatus.check();
		await settle();
		expect(words(screen.getByRole('tooltip').querySelector('span'))).toBe("HOPS isn't working properly right now. Click Retry in a minute.");
	});

	it("the dot: HOPS can't be reached: nothing about checking the server", async () => {
		getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
		render(BackendStatus);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: "Can't reach HOPS" }));
		expect(words(screen.getByRole('tooltip').querySelector('span'))).toBe('Click Retry in a minute.');
	});

	it("About: the server's version", async () => {
		getBackendVersion.mockRejectedValue(new HttpStatusError(WHY, 500));
		render(AboutModal, { onClose: () => {} });
		await settle();
		const said = [...document.querySelectorAll('[data-load-error] p')].map(words);
		expect(said).toContain("Couldn't load the HOPS server's version. Click Retry in a minute.");
	});

	it('a tab HOPS sent without its layout', async () => {
		configError.set(WHY);
		render(Dashboard, { dashboard: { ...home, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false }] } as unknown as TreeDashboard });
		await settle();
		expect(words(document.querySelector('.layout-missing p'))).toBe("Couldn't load this tab. Click Retry in a minute.");
	});

	it("opening a dashboard from search that didn't open", async () => {
		nav.goto.mockRejectedValueOnce(new Error(WHY));
		showOnDashboard({ id: 'x', dashboardId: 'd2', dashboardName: 'Lab', dashboardPath: '/lab', tabId: 't1', folderIds: [], kind: 'tile' } as unknown as Parameters<typeof showOnDashboard>[0]);
		await settle();
		expect(get(toast).map((t) => t.message)).toEqual([`Couldn't open "Lab". Reload the page and try again.`]);
	});
});

describe('the signed-in admin is still told why', () => {
	beforeEach(() => readers.admin());

	it('in the bar, in search, over a saved copy, at the dot and when a dashboard does not open', async () => {
		otherDashboards.set({ error: WHY });
		render(OtherDashboardsStatus);
		expect(words(screen.getByRole('alert'))).toContain(`Couldn't load the other dashboards: ${WHY}.`);
		cleanup();

		otherDashboards.set('ready');
		localStorage.setItem('hops_search_scope', 'all');
		dashboardFetches.set({ d2: { error: WHY } });
		render(SearchModal, { onClose: () => {} });
		await settle();
		expect(document.body.textContent).toContain(`Not searched (couldn't load): "Lab". ${WHY}`);
		cleanup();

		localStorage.setItem('hops_search_scope', 'this');
		config.set({ ...get(config), dashboards: [{ ...home, tabs: undefined, partial: true }, lab] } as unknown as Config);
		dashboardFetches.set({ d1: { error: WHY } });
		render(SearchModal, { onClose: () => {} });
		await settle();
		expect(words(document.querySelector('.search-failed'))).toContain(WHY);
		cleanup();

		showingKept.set(true);
		keptFailure.set(WHY);
		render(OfflineBanner);
		expect(words(screen.getByRole('status'))).toContain(`Couldn't update it: ${WHY}.`);
		cleanup();

		getBackendVersion.mockRejectedValue(new TypeError('Failed to fetch'));
		render(BackendStatus);
		await settle();
		await fireEvent.click(screen.getByRole('button', { name: "Can't reach HOPS" }));
		expect(words(screen.getByRole('tooltip'))).toContain("Check that it's running");

		nav.goto.mockRejectedValueOnce(new Error(WHY));
		showOnDashboard({ id: 'x', dashboardId: 'd2', dashboardName: 'Lab', dashboardPath: '/lab', tabId: 't1', folderIds: [], kind: 'tile' } as unknown as Parameters<typeof showOnDashboard>[0]);
		await settle();
		expect(get(toast)[0].message).toContain(WHY);
	});
});

describe('the words that are given the reader', () => {
	it("a tile's status dot", () => {
		const info = { status: 'up', fetchError: WHY } as Parameters<typeof staleReason>[0];
		expect(staleReason(info, true)).toBe(`Status unavailable (${WHY}) — showing the last known value.`);
		expect(staleReason(info, false)).toBe('Status unavailable — showing the last known value.');
	});

	it("a remote script tile's computer dot", () => {
		const tile = { id: 't', script: { signedInOnly: false, computer: 'c' } };
		const dash = { error: WHY } as Parameters<typeof dotFor>[1];
		expect(dotFor(tile, dash, false).text).toBe("HOPS couldn't say whether this tile's computer is connected.");
		expect(dotFor(tile, dash, true).text).toBe(`HOPS couldn't say whether this tile's computer is connected: ${WHY}`);
	});

	it('a remote script tile: a fault of HOPS itself is only said as such; what the visitor did or can do stays', () => {
		for (const e of [
			new RunError('sign-in-unreadable', { reason: "HOPS couldn't check your sign-in because it couldn't read its database, so nothing was run." }),
			new RunError('config-unreadable'),
			new RunError('server-error'),
			new RunError('http', { reason: WHY })
		]) {
			expect(shownFor(e, { name: 'Backup' }, false), e.code).toEqual({ message: `HOPS can't run "Backup" right now. Try again in a minute.` });
			expect(shownFor(e, { name: 'Backup' }, false, 'stop'), e.code).toEqual({ message: "HOPS can't do that right now. Try again in a minute." });
			expect(shownFor(e, { name: 'Backup' }, true).message, e.code).toBe(e.message);
		}
		const gone = new RunError('stream-lost', { reason: WHY });
		expect(shownFor(gone, { name: 'Backup' }, false, 'follow')).toEqual({ message: gone.message });
		expect(shownFor(gone, { name: 'Backup' }, true, 'follow').reason).toBe(WHY);
		expect(shownFor(new RunError('rate-limited', { said: 'Too many runs started from here in the last minute. Wait a moment.' }), { name: 'Backup' }, false).message).toContain('Too many runs');
	});
});
