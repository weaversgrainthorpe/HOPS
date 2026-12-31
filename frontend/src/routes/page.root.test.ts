import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// "/" shows a dashboard: it redirects to the first one; with none it says so and
// offers Settings; a failed load or migration is shown as such, never as "no dashboards".
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	getConfig: vi.fn(() => new Promise(() => {})),
	getBackendVersion: vi.fn(async () => ({ version: 'test' }))
}));

import { goto } from '$app/navigation';
import { config, configLoading, configError, migrationFailure, migrationFailureKind, migrationFailureHint, migrationFailureReport } from '#lib/stores/config.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import { getBackendVersion } from '#lib/utils/api.ts';
import { REPORT_WITH_LOG_FILE } from '#lib/utils/reportWhere.ts';
import Page from './+page.svelte';
import type { Config } from '#lib/types/index.ts';

const gotoMock = goto as unknown as ReturnType<typeof vi.fn>;

function doc(dashboards: Array<{ id: string; name: string; path: string; position?: number; adminOnly?: boolean }>): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: dashboards.map((d) => ({ position: 0, adminOnly: false, ...d, revision: 1, tabs: [] }))
	} as unknown as Config;
}

beforeEach(() => {
	gotoMock.mockClear();
	config.set(null);
	configLoading.set(true);
	configError.set(null);
	migrationFailure.set(null);
	isAuthenticated.set(false);
});

describe('/ (the home page)', () => {
	it('redirects to the first dashboard in display order, replacing the history entry', async () => {
		config.set(doc([
			{ id: 'b', name: 'Second', path: '/second', position: 1 },
			{ id: 'a', name: 'First', path: '/first', position: 0 }
		]));
		configLoading.set(false);
		render(Page);
		await waitFor(() => expect(gotoMock).toHaveBeenCalledTimes(1));
		expect(gotoMock).toHaveBeenCalledWith('/first', { replace: true });
		expect(screen.getByRole('status').textContent).toBe('Opening "First"…');
	});

	it('a redirect that fails says so, with a plain link to the dashboard (never "Opening…" forever, never the raw reason)', async () => {
		gotoMock.mockImplementationOnce(async () => { throw new Error('route failed to load'); });
		config.set(doc([{ id: 'a', name: 'First', path: '/first', position: 0 }]));
		configLoading.set(false);
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain('Couldn\'t open "First"');
		expect(alert.textContent).not.toContain('route failed to load');
		expect(screen.getByRole('link', { name: /Open First/ }).getAttribute('href')).toBe('/first');
		expect(screen.queryByText(/Opening "First"/)).toBeNull();
	});

	it('waits for the config before redirecting (no redirect, no empty state while loading)', async () => {
		render(Page);
		await new Promise((r) => setTimeout(r, 0));
		expect(gotoMock).not.toHaveBeenCalled();
		expect(screen.queryByText('No dashboards yet')).toBeNull();
		expect(screen.getByRole('status').textContent).toMatch(/Loading/);
	});

	it('with no dashboards: "No dashboards yet" and a button that opens Settings', async () => {
		config.set(doc([]));
		configLoading.set(false);
		render(Page);
		expect(screen.getByRole('main').contains(screen.getByRole('heading', { name: 'No dashboards yet' }))).toBe(true);
		expect(gotoMock).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: /Open settings/ }));
		expect(gotoMock).toHaveBeenCalledWith('/settings');
	});

	it('with no dashboards on a narrow screen: no Open settings button (Settings needs a bigger screen there)', async () => {
		const real = window.matchMedia;
		window.matchMedia = ((query: string) => ({
			...real(query),
			matches: query === '(max-width: 480px)',
			addEventListener: () => {},
			removeEventListener: () => {}
		})) as typeof window.matchMedia;
		try {
			config.set(doc([]));
			configLoading.set(false);
			render(Page);
			expect(screen.getByRole('heading', { name: 'No dashboards yet' })).toBeTruthy();
			expect(screen.getByText('Create your first dashboard in Settings, on a tablet or computer.')).toBeTruthy();
			expect(screen.queryByRole('button', { name: /Open settings/ })).toBeNull();
		} finally {
			window.matchMedia = real;
		}
	});

	// Task 93: HOPS never sends an Admin only dashboard to someone not signed in, so "/" takes them to the
	// first one they may open; with none, it says the dashboards here are for the admin only.
	it('signed out: forwards to the first dashboard HOPS sent (the Admin only ones never come)', async () => {
		config.set({ ...doc([{ id: 'k', name: 'Kitchen', path: '/kitchen', position: 2 }]), signedOutView: true });
		configLoading.set(false);
		render(Page);
		await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/kitchen', { replace: true }));
	});

	it('signed out with every dashboard Admin only: says so, Sign in on a wider screen, no Settings', async () => {
		config.set({ ...doc([]), signedOutView: true, allAdminOnly: true });
		configLoading.set(false);
		render(Page);
		expect(screen.getByText('Every dashboard here is for the admin only. Click Sign in to open them.')).toBeTruthy();
		expect(screen.queryByText('No dashboards yet')).toBeNull();
		expect(screen.queryByRole('button', { name: /Open settings/ })).toBeNull();
		expect(screen.queryByRole('button', { name: 'See the dashboards you can open' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		expect(await screen.findByRole('dialog', { name: /Sign in/ })).toBeTruthy();
		expect(gotoMock).not.toHaveBeenCalled();
	});

	it('every dashboard Admin only, on a narrow screen: "nothing to show" with no Sign in', async () => {
		const real = window.matchMedia;
		window.matchMedia = ((query: string) => ({
			...real(query),
			matches: query === '(max-width: 480px)',
			addEventListener: () => {},
			removeEventListener: () => {}
		})) as typeof window.matchMedia;
		try {
			config.set({ ...doc([]), signedOutView: true, allAdminOnly: true });
			configLoading.set(false);
			render(Page);
			// Never a dead end (PW3-08): it says where they can be opened.
			expect(screen.getByText('Every dashboard here is for the admin only. To open them, sign in on a tablet or computer.')).toBeTruthy();
			expect(screen.queryByRole('button', { name: 'Sign in' })).toBeNull();
		} finally {
			window.matchMedia = real;
		}
	});

	it('not signed in with the admin view still held (a failed phone sign-out): forwards to the first visible one', async () => {
		config.set(doc([
			{ id: 'lab', name: 'Lab', path: '/lab', position: 0, adminOnly: true },
			{ id: 'home', name: 'Home', path: '/home', position: 1 }
		]));
		configLoading.set(false);
		render(Page);
		await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/home', { replace: true }));
		expect(gotoMock).toHaveBeenCalledTimes(1);
	});

	it('a failed load is shown as a failure with Retry, never as "No dashboards yet"', async () => {
		isAuthenticated.set(true);
		configLoading.set(false);
		configError.set("Couldn't reach the HOPS server");
		render(Page);
		expect(screen.queryByText('No dashboards yet')).toBeNull();
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain("Couldn't load your dashboards");
		expect(alert.textContent).toContain("Couldn't reach the HOPS server");
		expect(screen.getByRole('button', { name: /Retry/ })).toBeTruthy();
		expect(gotoMock).not.toHaveBeenCalled();
	});

	it('a failed load with an old document held does not redirect to it', async () => {
		config.set(doc([{ id: 'a', name: 'First', path: '/first' }]));
		isAuthenticated.set(true);
		configLoading.set(false);
		configError.set('boom');
		render(Page);
		await new Promise((r) => setTimeout(r, 0));
		expect(gotoMock).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toContain('boom');
	});

	// R2 "Who is told why" (owner, 2026-11-30): only the signed-in admin is told why HOPS is unavailable.
	it('a failed migration, to a visitor: only that HOPS isn\'t available, and Sign in; no reason, no redirect', async () => {
		configLoading.set(false);
		configError.set('migration failed');
		migrationFailure.set('could not migrate: bad tile');
		render(Page);
		const notice = screen.getByTestId('hops-unavailable');
		expect(screen.getByRole('heading', { name: "HOPS isn't available right now." })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Sign in' })).toBeTruthy();
		expect(notice.textContent).not.toContain('could not migrate');
		expect(screen.queryByText(/HOPS 2\.2\.1/)).toBeNull();
		expect(screen.queryByRole('link', { name: /Settings › Backups/ })).toBeNull();
		expect(screen.queryByText('No dashboards yet')).toBeNull();
		expect(gotoMock).not.toHaveBeenCalled();
	});

	// The server's one kind for the signed-in admin, 'upgrade', with the upgrade's own words (Task 3.12 b12a).
	it('a failed upgrade, to the signed-in admin: MigrationFailed (the upgrade\'s words and Settings › Backups), no redirect', async () => {
		isAuthenticated.set(true);
		configLoading.set(false);
		configError.set('migration failed');
		migrationFailure.set('could not migrate: bad tile');
		migrationFailureKind.set('upgrade');
		migrationFailureHint.set('The upgrade stopped and changed nothing, so HOPS keeps your data as it was. Please report the problem.');
		migrationFailureReport.set(true);
		render(Page);
		expect(screen.getByRole('heading', { name: /couldn't update your saved dashboards to this version/ })).toBeTruthy();
		// No technical words on the page (fix round 25): they are in HOPS's log.
		expect(screen.queryByText(/could not migrate/)).toBeNull();
		expect(screen.getByText('The upgrade stopped and changed nothing, so HOPS keeps your data as it was. Please report the problem.')).toBeTruthy();
		expect(screen.queryByText(/2\.2\.1/)).toBeNull();
		const link = screen.getByRole('link', { name: /Settings › Backups/ });
		expect(link.getAttribute('href')).toBe('/settings/backups'); // review R26-6: the link goes to the page it names
		expect(screen.queryByText('No dashboards yet')).toBeNull();
		expect(gotoMock).not.toHaveBeenCalled();
		migrationFailureKind.set('');
		migrationFailureHint.set('');
		migrationFailureReport.set(false);
	});

	// Review R27-3: the server answered with an error, so Settings may not open: a real step, then the one report request
	// that says where HOPS's log is (as the can't-start page does), never a command or "open Settings › Logs".
	it('the server answered with an error: Retry, then the report request with where the log is', async () => {
		isAuthenticated.set(true);
		vi.mocked(getBackendVersion).mockResolvedValueOnce({} as never);
		await backendStatus.check();
		configError.set("HOPS couldn't load your dashboards.");
		configLoading.set(false);
		render(Page);
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain(
			`The HOPS server was reached but answered with an error. Click Retry. If it keeps happening, please report it at github.com/weaversgrainthorpe/HOPS/issues, ${REPORT_WITH_LOG_FILE}.`
		);
		expect(alert.textContent).not.toMatch(/journalctl|docker logs|open Settings › Logs/);
		expect(screen.getByRole('link', { name: 'github.com/weaversgrainthorpe/HOPS/issues' }).getAttribute('href')).toBe(
			'https://github.com/weaversgrainthorpe/HOPS/issues'
		);
		backendStatus.reset();
	});

	it('a failed upgrade: one main on the page (the notice\'s own), never one inside another', () => {
		migrationFailure.set('could not migrate');
		configLoading.set(false);
		const { container } = render(Page);
		expect(container.querySelectorAll('main')).toHaveLength(1);
		expect(container.querySelector('main main')).toBeNull();
	});
});
