import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get, writable } from 'svelte/store';
import { createRawSnippet } from 'svelte';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';

// The Settings shell: every settings page shares this layout. Logged out it
// asks for the password in place (the same LoginDialog as the pencil) on ANY settings address;
// signed in it shows the sidebar (Dashboards, Icons, Backgrounds, Global settings, Discovery, HOPS helpers, Backups, Logs, Password,
// Factory reset, Sign out) beside the page, with MigrationFailed / notices on top.
const nav = vi.hoisted(() => ({ after: [] as Array<(n: unknown) => void> }));
vi.mock('$app/navigation', () => ({
	goto: vi.fn(async () => {}),
	beforeNavigate: vi.fn(),
	afterNavigate: vi.fn((cb: (n: unknown) => void) => nav.after.push(cb))
}));
import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/settings/dashboards'), params: {}, route: { id: '/settings/dashboards' } });
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	login: vi.fn(),
	logout: vi.fn(async () => {}),
	getConfig: vi.fn(() => new Promise(() => {})),
	listBackups: vi.fn(async () => ({ backups: [] })),
	getBackendVersion: vi.fn(async () => ({ version: 'test' }))
}));

import * as api from '#lib/utils/api.ts';
import { goto } from '$app/navigation';
import { toast } from '#lib/stores/toast.ts';
import { backendStatus } from '#lib/stores/backendStatus.ts';
import { isAuthenticated, authChecked, authUnknown, authFailure, mustChangePassword, clearMustChangePassword } from '#lib/stores/auth.ts';
import { config, migrationFailure, migrationFailureKind, migrationFailureHint, migrationFailureReport, otherDashboards, resetPartialLoadingForTests } from '#lib/stores/config.ts';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { begin, apply, resetEditSessionForTests, dirty } from '#lib/stores/editSession.ts';
import { updateNode } from '#lib/editor/treeOps.ts';
import { globalNav, resetGlobalNavForTests } from '#lib/settings/globalNav.ts';
import Layout from './+layout.svelte';
import type { Config } from '#lib/types/index.ts';
import type { TreeItem } from '#lib/types/layout.ts';

const gotoMock = goto as unknown as ReturnType<typeof vi.fn>;
const apiLogin = api.login as unknown as ReturnType<typeof vi.fn>;
const flush = () => new Promise((r) => setTimeout(r, 0));

function at(path: string) {
	setPage({ url: new URL(`http://localhost${path}`), params: {}, route: { id: path } });
}

// The page under the layout: a marker, so the tests can see when the layout shows it.
const child = createRawSnippet(() => ({ render: () => '<p data-testid="settings-child">the page</p>' }));
const renderShell = () => render(Layout, { props: { children: child } });
const childShown = () => screen.queryByTestId('settings-child') !== null;

function doc(extra: Partial<Config> = {}): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [{
			id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1,
			tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
				{ kind: 'link', id: 'a', name: 'a', link: { url: 'http://x', statusCheck: false }, placement: { x: 0, y: 0 } } as unknown as TreeItem
			] }]
		}],
		...extra
	} as Config;
}

async function signIn() {
	const dlg = screen.getByRole('dialog', { name: 'Sign in' });
	await fireEvent.input(within(dlg).getByLabelText('Password'), { target: { value: 'pw' } });
	await fireEvent.click(within(dlg).getByRole('button', { name: 'Sign in' }));
}

const sidebar = () => screen.getByRole('navigation', { name: 'Settings sections' });

beforeEach(() => {
	vi.clearAllMocks();
	nav.after.length = 0;
	resetEditSessionForTests();
	at('/settings/dashboards');
	config.set(doc());
	migrationFailure.set(null);
	mustChangePassword.set(false);
	authChecked.set(true);
	isAuthenticated.set(true);
	resetGlobalNavForTests();
});

describe("settings shell, can't reach the server", () => {
	beforeEach(() => {
		isAuthenticated.set(false);
		authUnknown.set(true);
	});
	afterEach(() => authUnknown.set(false));

	it('says so, and asks nobody to sign in', async () => {
		renderShell();
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain("Can't reach the HOPS server");
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		expect(childShown()).toBe(false);
	});

	it('one notice, one Retry, whatever else knows the backend is down', async () => {
		backendStatus.reset();
		vi.mocked(api.getBackendVersion).mockRejectedValueOnce(new TypeError('Failed to fetch'));
		await backendStatus.check();
		renderShell();
		await screen.findByRole('alert');
		expect(screen.getAllByRole('alert')).toHaveLength(1);
		expect(screen.getAllByRole('button', { name: 'Retry' })).toHaveLength(1);
		backendStatus.reset();
	});

	// Greyed out means off for the keyboard and a screen reader too, not only for the mouse (R10).
	it('a page open when HOPS goes is greyed out and inert, and comes back with HOPS', async () => {
		authUnknown.set(false);
		isAuthenticated.set(true);
		backendStatus.reset();
		renderShell();
		const body = await waitFor(() => document.querySelector<HTMLElement>('.page-body')!);
		expect(body.inert ?? body.hasAttribute('inert')).toBeFalsy();
		vi.mocked(api.getBackendVersion).mockRejectedValueOnce(new TypeError('Failed to fetch'));
		await backendStatus.check();
		await waitFor(() => expect(body.inert || body.hasAttribute('inert')).toBe(true));
		expect(body.classList.contains('greyed-out')).toBe(true);
		backendStatus.reset();
		await waitFor(() => expect(body.inert || body.hasAttribute('inert')).toBe(false));
	});

	it('a way to sign in is always there', async () => {
		renderShell();
		await fireEvent.click(await screen.findByRole('button', { name: 'Sign in' }));
		expect(await screen.findByRole('dialog', { name: 'Sign in' })).toBeTruthy();
	});

	it('an answer ends it: a session shows Settings, none shows the sign-in', async () => {
		renderShell();
		await screen.findByRole('alert');
		authUnknown.set(false);
		await screen.findByRole('dialog', { name: 'Sign in' });

		authUnknown.set(true);
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		isAuthenticated.set(true);
		authUnknown.set(false);
		await waitFor(() => expect(childShown()).toBe(true));
	});

	it('Retry checks again', async () => {
		const fetchMock = vi.fn(async (_url: string) => new Response(JSON.stringify({ authenticated: true }), { status: 200 }));
		vi.stubGlobal('fetch', fetchMock);
		try {
			renderShell();
			await fireEvent.click(await screen.findByRole('button', { name: 'Retry' }));
			await waitFor(() => expect(childShown()).toBe(true));
			expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith('/auth/check'))).toBe(true);
		} finally {
			vi.unstubAllGlobals();
		}
	});
});

describe('settings shell, the check failed with the server reached', () => {
	beforeEach(() => {
		isAuthenticated.set(false);
		authFailure.set('The server could not issue a CSRF token.');
	});
	afterEach(() => authFailure.set(null));

	it("shows the server's words, never \"can't reach\"", async () => {
		renderShell();
		const alert = await screen.findByRole('alert');
		expect(alert.textContent).toContain('The server could not issue a CSRF token.');
		expect(alert.textContent).not.toMatch(/reach/i);
		expect(childShown()).toBe(false);
	});

	it('Sign in opens the dialog, Cancel comes back to the notice, signing in opens Settings', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: false });
		renderShell();
		await fireEvent.click(await screen.findByRole('button', { name: 'Sign in' }));
		const dlg = await screen.findByRole('dialog', { name: 'Sign in' });
		await fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		expect(gotoMock).not.toHaveBeenCalled();
		expect((await screen.findByRole('alert')).textContent).toContain('CSRF');

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
		const again = await screen.findByRole('dialog', { name: 'Sign in' });
		expect(again).toBeTruthy();
		await signIn();
		await waitFor(() => expect(childShown()).toBe(true));
	});
});

describe('settings shell, logged out', () => {
	beforeEach(() => isAuthenticated.set(false));

	it('opens the sign-in dialog in place; no redirect, no page, no sidebar', async () => {
		renderShell();
		expect(await screen.findByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		expect(screen.getByRole('dialog', { name: 'Sign in' }).textContent).toContain('Sign in to open Settings.');
		await flush();
		expect(gotoMock).not.toHaveBeenCalled();
		expect(childShown()).toBe(false);
		expect(screen.queryByRole('navigation', { name: 'Settings sections' })).toBeNull();
	});

	it('a deep settings address asks in place too, and signing in shows that same page (no redirect)', async () => {
		at('/settings/backups');
		apiLogin.mockResolvedValue({ mustChangePassword: false });
		renderShell();
		await screen.findByRole('dialog', { name: 'Sign in' });
		await signIn();
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		await waitFor(() => expect(childShown()).toBe(true));
		expect(within(sidebar()).getByRole('link', { name: 'Backups' }).getAttribute('aria-current')).toBe('page');
		expect(gotoMock).not.toHaveBeenCalled();
	});

	it('Cancel with no previous page goes to /', async () => {
		renderShell();
		await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
		expect(gotoMock).toHaveBeenCalledWith('/');
		expect(childShown()).toBe(false);
	});

	it('Cancel goes back to the page you came from', async () => {
		renderShell();
		for (const cb of nav.after) cb({ from: { url: new URL('http://localhost/d?x=1') }, to: { url: new URL('http://localhost/settings/dashboards') } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
		expect(gotoMock).toHaveBeenCalledWith('/d?x=1');
	});

	it("Cancel to an address that isn't one of HOPS's pages opens it as a full page load (goto refuses such an address)", async () => {
		gotoMock.mockImplementationOnce(async () => { throw new Error('no such route'); });
		renderShell();
		// Only its # differs from this page's address: the one full load jsdom can do.
		const there = `${location.pathname}#came-from`;
		for (const cb of nav.after) cb({ from: { url: new URL(there, location.origin) }, to: { url: new URL('http://localhost/settings/dashboards') } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
		await waitFor(() => expect(location.hash).toBe('#came-from'));
		expect(gotoMock).toHaveBeenCalledWith(there);
		history.replaceState(null, '', location.pathname);
	});

	it('Cancel after moving between settings pages still goes back to where you came from, not to a settings page', async () => {
		renderShell();
		for (const cb of nav.after) cb({ from: { url: new URL('http://localhost/d') }, to: { url: new URL('http://localhost/settings/dashboards') } });
		for (const cb of nav.after) cb({ from: { url: new URL('http://localhost/settings/dashboards') }, to: { url: new URL('http://localhost/settings/global') } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
		expect(gotoMock).toHaveBeenCalledWith('/d');
	});

	it('Cancel after a redirect from an admin page goes to /, not back into the redirect (no loop)', async () => {
		renderShell();
		for (const cb of nav.after) cb({ from: { url: new URL('http://localhost/admin/discovery') }, to: { url: new URL('http://localhost/settings/dashboards') } });
		await fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }));
		expect(gotoMock).toHaveBeenCalledWith('/');
		expect(gotoMock).not.toHaveBeenCalledWith('/admin/discovery');
	});

	// R2 "Who is told why" (owner, 2026-11-30): signed out, only that HOPS isn't available; the page's own
	// sign-in is the way in, so the notice has no Sign in button and no link.
	it('a failed migration, logged out: only that HOPS isn\'t available, no reason and no link', async () => {
		migrationFailure.set('could not migrate');
		renderShell();
		const notice = screen.getByTestId('hops-unavailable');
		expect(within(notice).getByRole('heading', { name: "HOPS isn't available right now." })).toBeTruthy();
		expect(notice.textContent).not.toContain('could not migrate');
		expect(within(notice).queryAllByRole('link')).toEqual([]);
		expect(within(notice).queryByRole('button', { name: 'Sign in' })).toBeNull();
	});

	it('a sign-in that must change the password shows nothing until the password is changed', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: true });
		renderShell();
		await screen.findByRole('dialog', { name: 'Sign in' });
		await signIn();
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		await flush();
		expect(childShown()).toBe(false);
		clearMustChangePassword();
		await waitFor(() => expect(childShown()).toBe(true));
	});

	it('a failed migration is shown on top even before signing in, as "isn\'t available" only', async () => {
		migrationFailure.set('could not migrate');
		renderShell();
		expect(screen.getByRole('heading', { name: "HOPS isn't available right now." })).toBeTruthy();
		expect(screen.queryByRole('heading', { name: /couldn't update your saved dashboards/ })).toBeNull();
		expect(await screen.findByRole('dialog', { name: 'Sign in' })).toBeTruthy();
	});

	it('nothing is decided before the first auth check answers (no dialog, no page)', async () => {
		authChecked.set(false);
		renderShell();
		await flush();
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		expect(childShown()).toBe(false);
		expect(screen.getByRole('status').textContent).toContain('Checking sign-in');
	});
});

describe('settings shell, signed in', () => {
	it('the sidebar lists the sections in order, with their own addresses (Discovery at /settings/discovery)', () => {
		renderShell();
		const items = within(sidebar()).getAllByRole('link').filter((a) => a.classList.contains('side-item')).map((a) => [a.textContent?.trim(), a.getAttribute('href')]);
		expect(items).toEqual([
			['Dashboards', '/settings/dashboards'],
			['Icons', '/settings/icons'],
			['Backgrounds', '/settings/backgrounds'],
			['Global settings', '/settings/global'],
			['Discovery', '/settings/discovery'],
			['HOPS helpers', '/settings/helpers'],
			['Backups', '/settings/backups'],
			['Database', '/settings/database'],
			['Logs', '/settings/logs'],
			['Password', '/settings/password'],
			['Factory reset', '/settings/reset']
		]);
		// Sign out is the last item: an action, not a page.
		const buttons = within(sidebar()).getAllByRole('button');
		expect(buttons.map((b) => b.textContent?.trim())).toEqual(['Sign out']);
		expect(childShown()).toBe(true);
		expect(screen.getByRole('heading', { name: 'Settings', level: 1 })).toBeTruthy();
	});

	it.each([
		['/settings/dashboards', 'Dashboards'],
		['/settings/global', 'Global settings'],
		['/settings/discovery', 'Discovery'],
		['/settings/discovery/new', 'Discovery'],
		['/settings/discovery/diagnostics', 'Discovery'],
		['/settings/discovery/detectors', 'Discovery'],
		['/settings/discovery/0123abcd', 'Discovery'],
		['/settings/backups', 'Backups'],
		['/settings/database', 'Database'],
		['/settings/icons', 'Icons'],
		['/settings/backgrounds', 'Backgrounds'],
		['/settings/logs', 'Logs'],
		['/settings/helpers', 'HOPS helpers'],
		['/settings/password', 'Password'],
		['/settings/reset', 'Factory reset']
	])('on %s the current item is %s (aria-current), and only that one', (path, label) => {
		at(path);
		renderShell();
		const current = within(sidebar()).getAllByRole('link').filter((a) => a.getAttribute('aria-current') === 'page');
		expect(current.map((a) => a.textContent?.trim())).toEqual([label]);
	});

	it('the current item follows navigation (back/forward re-renders the highlight)', async () => {
		renderShell();
		at('/settings/password');
		await flush();
		const current = within(sidebar()).getAllByRole('link').filter((a) => a.getAttribute('aria-current') === 'page');
		expect(current.map((a) => a.textContent?.trim())).toEqual(['Password']);
	});

	it('the server notices sit at the top, above the page', async () => {
		config.set(doc({ notices: [{ id: 'n1', text: 'Status checks now follow the most specific setting' }] } as Partial<Config>));
		renderShell();
		const notice = await screen.findByText(/Status checks now follow/);
		const pageEl = screen.getByTestId('settings-child');
		expect(notice.compareDocumentPosition(pageEl) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
	});

	// The server's one kind for the signed-in admin, 'upgrade', with the upgrade's own words (Task 3.12 b12a).
	it('a failed upgrade: MigrationFailed on top, with the upgrade\'s words, a report and a link to /settings/backups, on any page', () => {
		at('/settings/password');
		migrationFailure.set('could not migrate');
		migrationFailureKind.set('upgrade');
		migrationFailureHint.set('The upgrade stopped and changed nothing, so HOPS keeps your data as it was. Please report the problem.');
		migrationFailureReport.set(true);
		config.set(null);
		renderShell();
		const notice = screen.getByRole('alert');
		expect(within(notice).getByRole('heading', { name: /couldn't update your saved dashboards to this version/ })).toBeTruthy();
		// The page's one main landmark holds the notice; the notice never brings a second one.
		expect(document.querySelectorAll('main')).toHaveLength(1);
		expect(screen.getByRole('main').contains(notice)).toBe(true);
		expect(within(notice).getByRole('link', { name: 'Settings › Backups' }).getAttribute('href')).toBe('/settings/backups');
		expect(within(notice).getByText('The upgrade stopped and changed nothing, so HOPS keeps your data as it was. Please report the problem.')).toBeTruthy();
		expect(within(notice).queryByText(/2\.2\.1/)).toBeNull();
		expect(within(notice).getByRole('link', { name: /HOPS\/issues/ })).toBeTruthy();
		expect(screen.queryByRole('dialog', { name: /Backup/ })).toBeNull();
		migrationFailureKind.set('');
		migrationFailureHint.set('');
		migrationFailureReport.set(false);
	});

	it('signed out: the migration notice has no Backups link; signing in is asked for', async () => {
		migrationFailure.set('could not migrate');
		renderShell();
		isAuthenticated.set(false);
		expect(await screen.findByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		expect(screen.queryByRole('link', { name: 'Settings › Backups' })).toBeNull();
		expect(childShown()).toBe(false);
	});


	it('Sign out signs out and goes to /', async () => {
		renderShell();
		await fireEvent.click(within(sidebar()).getByRole('button', { name: 'Sign out' }));
		await waitFor(() => expect(api.logout).toHaveBeenCalled());
		expect(get(isAuthenticated)).toBe(false);
		await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/'));
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
	});

	it('Sign out with unsaved edit-session changes: Keep editing cancels it and the page stays signed in', async () => {
		begin('d');
		apply('rename', (d) => updateNode(d, 'a', { name: 'mine' } as Partial<TreeItem>));
		renderShell();
		await fireEvent.click(within(sidebar()).getByRole('button', { name: 'Sign out' }));
		await flush();
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(false); // Keep editing
		await flush();
		expect(api.logout).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(true);
		expect(get(dirty)).toBe(true);
		expect(gotoMock).not.toHaveBeenCalled();
		expect(within(sidebar()).getByRole('button', { name: 'Sign out' })).toBeInTheDocument();
		expect(childShown()).toBe(true);
	});

	it('Sign out hides the page and sidebar at once, while leaving (no signed-out admin shell)', async () => {
		gotoMock.mockImplementationOnce(() => new Promise(() => {}));
		renderShell();
		await fireEvent.click(within(sidebar()).getByRole('button', { name: 'Sign out' }));
		await waitFor(() => expect(gotoMock).toHaveBeenCalledWith('/'));
		expect(get(isAuthenticated)).toBe(false);
		expect(childShown()).toBe(false);
		expect(screen.queryByRole('navigation', { name: 'Settings sections' })).toBeNull();
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
	});

	it('Sign out whose navigation fails: the reason is shown and the page asks to sign in (never stuck)', async () => {
		const toastError = vi.spyOn(toast, 'error');
		gotoMock.mockImplementationOnce(async () => { throw new Error('navigation aborted'); });
		renderShell();
		await fireEvent.click(within(sidebar()).getByRole('button', { name: 'Sign out' }));
		expect(await screen.findByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		expect(childShown()).toBe(false);
		expect(toastError).toHaveBeenCalledWith(expect.stringContaining('navigation aborted'));
		toastError.mockRestore();
	});
});

// Global settings' groups are a sub-list under "Global settings", only while on that page.
describe('settings shell, Global settings groups', () => {
	const groups = [
		{ id: 'server', label: 'Server' },
		{ id: 'look-motion', label: 'Look & motion' }
	];
	const subList = () => screen.queryByRole('list', { name: 'Global settings groups' });

	it('on Global settings the groups are listed under it, linking to their sections', async () => {
		at('/settings/global');
		globalNav.set({ groups, active: 'look-motion' });
		renderShell();
		const list = subList()!;
		expect(list).toBeTruthy();
		expect(list.closest('li')!.querySelector('a.side-item')!.textContent?.trim()).toBe('Global settings');
		const links = within(list).getAllByRole('link');
		expect(links.map((a) => [a.textContent?.trim(), a.getAttribute('href')])).toEqual([
			['Server', '/settings/global#server'],
			['Look & motion', '/settings/global#look-motion']
		]);
		expect(links.map((a) => a.getAttribute('aria-current'))).toEqual([null, 'location']);
		globalNav.update((s) => ({ ...s, active: 'server' }));
		await flush();
		expect(links.map((a) => a.getAttribute('aria-current'))).toEqual(['location', null]);
	});

	it('on any other settings page there is no sub-list', () => {
		at('/settings/dashboards');
		globalNav.set({ groups, active: 'look-motion' });
		renderShell();
		expect(subList()).toBeNull();
	});

	it('a group link moves to its section: highlighted, heading focused, address hash updated', async () => {
		at('/settings/global');
		globalNav.set({ groups, active: 'look-motion' });
		renderShell();
		const section = document.createElement('section');
		section.id = 'server';
		section.innerHTML = '<h3 tabindex="-1" data-group-heading>Server</h3>';
		document.body.appendChild(section);
		try {
			await fireEvent.click(within(subList()!).getByRole('link', { name: 'Server' }));
			expect(get(globalNav).active).toBe('server');
			expect(document.activeElement).toBe(section.querySelector('h3'));
			expect(goto).toHaveBeenCalledWith('#server', { shallow: true, replace: true });
		} finally {
			section.remove();
		}
	});
});

// Recognising apps by their icon was removed (3.2): its page is gone from the Discovery pages.
describe('discovery sub-pages', () => {
	it('DISCOVERY_PAGES has no "Icon fingerprints"', async () => {
		const { DISCOVERY_PAGES } = await import('#lib/settings/settingsPages.ts');
		expect(DISCOVERY_PAGES.map((p) => p.label)).not.toContain('Icon fingerprints');
		expect(DISCOVERY_PAGES.some((p) => p.href.includes('fingerprint'))).toBe(false);
	});
});

// Discovery's pages are a sub-list under "Discovery" (same look as Global settings' groups), shown
// on every Discovery page with the current one marked; phones get a chip row on the page instead.
describe('settings shell, Discovery pages', () => {
	const subList = () => screen.queryByRole('list', { name: 'Discovery pages' });
	const chipRow = () => screen.queryByRole('navigation', { name: 'Discovery pages' });
	const cases: Array<[string, string]> = [
		['/settings/discovery', 'Discovery'],
		['/settings/discovery/new', 'Discovery'],
		['/settings/discovery/abc123', 'Discovery'],
		['/settings/discovery/diagnostics', 'Diagnostics'],
		['/settings/discovery/detectors', 'Detectors'],
		['/settings/discovery/file', 'Sites from a file']
	];

	for (const [path, current] of cases) {
		it(`${path}: the four pages are listed under Discovery, ${current} marked`, () => {
			at(path);
			renderShell();
			const list = subList()!;
			expect(list).toBeTruthy();
			expect(list.className).toContain('sub-list');
			expect(list.closest('li')!.querySelector('a.side-item')!.textContent?.trim()).toBe('Discovery');
			const links = within(list).getAllByRole('link');
			expect(links.map((a) => [a.textContent?.trim(), a.getAttribute('href')])).toEqual([
				['Discovery', '/settings/discovery'],
				['Sites from a file', '/settings/discovery/file'],
				['Detectors', '/settings/discovery/detectors'],
				['Diagnostics', '/settings/discovery/diagnostics']
			]);
			expect(links.every((a) => a.className.includes('sub-item'))).toBe(true);
			expect(links.filter((a) => a.getAttribute('aria-current') === 'location').map((a) => a.textContent?.trim())).toEqual([current]);
			// The phone chip row carries the same links and mark.
			const chips = within(chipRow()!).getAllByRole('link');
			expect(chips.map((a) => a.textContent?.trim())).toEqual(['Discovery', 'Sites from a file', 'Detectors', 'Diagnostics']);
			expect(chips.filter((a) => a.getAttribute('aria-current') === 'location').map((a) => a.textContent?.trim())).toEqual([current]);
		});
	}

	it('on any other settings page there is neither list nor chip row', () => {
		for (const path of ['/settings/global', '/settings/backups']) {
			at(path);
			const { unmount } = renderShell();
			expect(subList()).toBeNull();
			expect(chipRow()).toBeNull();
			unmount();
		}
	});
});

// Dashboards' pages work the same way: a sub-list under "Dashboards", a chip row on phones.
describe('settings shell, Dashboards pages', () => {
	const subList = () => screen.queryByRole('list', { name: 'Dashboards pages' });
	const chipRow = () => screen.queryByRole('navigation', { name: 'Dashboards pages' });
	const cases: Array<[string, string]> = [
		['/settings/dashboards', 'Dashboards'],
		['/settings/dashboards/add-to-hops', 'Add to HOPS bookmark'],
		['/settings/dashboards/dead-links', 'Dead links'],
		['/settings/dashboards/duplicates', 'Duplicates'],
		['/settings/dashboards/blocked-status-checks', 'Blocked status checks']
	];
	const labels = ['Dashboards', 'Add to HOPS bookmark', 'Dead links', 'Duplicates', 'Blocked status checks'];

	for (const [path, current] of cases) {
		it(`${path}: the five pages are listed under Dashboards, ${current} marked`, () => {
			at(path);
			renderShell();
			const list = subList()!;
			expect(list).toBeTruthy();
			expect(list.closest('li')!.querySelector('a.side-item')!.textContent?.trim()).toBe('Dashboards');
			const links = within(list).getAllByRole('link');
			expect(links.map((a) => [a.textContent?.trim(), a.getAttribute('href')])).toEqual([
				['Dashboards', '/settings/dashboards'],
				['Add to HOPS bookmark', '/settings/dashboards/add-to-hops'],
				['Dead links', '/settings/dashboards/dead-links'],
				['Duplicates', '/settings/dashboards/duplicates'],
				['Blocked status checks', '/settings/dashboards/blocked-status-checks']
			]);
			expect(links.filter((a) => a.getAttribute('aria-current') === 'location').map((a) => a.textContent?.trim())).toEqual([current]);
			const chips = within(chipRow()!).getAllByRole('link');
			expect(chips.map((a) => a.textContent?.trim())).toEqual(labels);
			expect(chips.filter((a) => a.getAttribute('aria-current') === 'location').map((a) => a.textContent?.trim())).toEqual([current]);
		});
	}

	it('the Duplicates page marks the Dashboards section current', () => {
		at('/settings/dashboards/duplicates');
		renderShell();
		const item = within(sidebar()).getAllByRole('link').find((a) => a.classList.contains('side-item') && a.textContent?.trim() === 'Dashboards')!;
		expect(item.getAttribute('aria-current')).toBe('page');
	});
});

describe('settings shell, arriving with only the index of the other dashboards', () => {
	const partialDoc = () => {
		const d = doc();
		return { ...d, dashboards: [...d.dashboards, { id: 'e', name: 'E', path: '/e', position: 0, adminOnly: false, revision: 2, partial: true }] } as Config;
	};
	const fullDoc = () => {
		const d = doc();
		return { ...d, dashboards: [...d.dashboards, { id: 'e', name: 'E', path: '/e', position: 0, adminOnly: false, revision: 2, tabs: [] }] } as Config;
	};

	beforeEach(() => {
		resetPartialLoadingForTests();
		authChecked.set(true);
		isAuthenticated.set(true);
		config.set(partialDoc());
	});
	afterEach(() => {
		vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
		resetPartialLoadingForTests();
		config.set(null);
	});

	it('the page waits for them, and says so: no page made from part of the config', async () => {
		vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
		renderShell();
		await flush();
		expect(screen.getByRole('status')).toHaveTextContent('Loading the other dashboards…');
		expect(childShown()).toBe(false);
	});

	it('a failure shows with Retry instead of the page, and Retry opens the page', async () => {
		vi.mocked(api.getConfig).mockImplementation(async () => { throw new Error('HOPS hit an error'); });
		renderShell();
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent("Couldn't load the other dashboards");
		expect(childShown()).toBe(false);

		vi.mocked(api.getConfig).mockImplementation(async () => fullDoc());
		await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
		await waitFor(() => expect(childShown()).toBe(true));
		expect(get(otherDashboards)).toBe('ready');
	});
});

describe('settings shell, arriving with the signed-out view', () => {
	const signedOut = () => ({ ...doc(), signedOutView: true }) as Config;

	beforeEach(() => {
		resetPartialLoadingForTests();
		authChecked.set(true);
		isAuthenticated.set(true);
		config.set(signedOut());
	});
	afterEach(() => {
		vi.mocked(api.getConfig).mockImplementation(() => new Promise(() => {}));
		resetPartialLoadingForTests();
		config.set(null);
	});

	it('reads the whole config first; the page shows only once it has come', async () => {
		vi.mocked(api.getConfig).mockClear();
		vi.mocked(api.getConfig).mockImplementation(async () => doc());
		renderShell();
		await waitFor(() => expect(childShown()).toBe(true));
		expect(api.getConfig).toHaveBeenCalled();
		expect(get(config)?.signedOutView).toBeUndefined();
	});

	it('still the signed-out view: the refusal shows with Retry, never the page', async () => {
		vi.mocked(api.getConfig).mockImplementation(async () => signedOut());
		renderShell();
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent('signed-out view');
		expect(childShown()).toBe(false);
	});
});

// Every settings page names itself in the browser tab, from the sidebar's own list; leaving
// Settings puts the app's title back (Svelte doesn't).
describe('settings shell, browser-tab title', () => {
	it('is "<page> — HOPS", follows the page, and is put back on leaving', async () => {
		at('/settings/icons');
		const { unmount } = renderShell();
		await flush();
		expect(document.title).toBe('Icons — HOPS');
		at('/settings/discovery/detectors');
		await flush();
		expect(document.title).toBe('Detectors — HOPS');
		unmount();
		expect(document.title).toBe('HOPS - Home Operations Portal System');
	});
});
