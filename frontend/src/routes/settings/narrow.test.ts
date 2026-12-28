import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createRawSnippet, tick } from 'svelte';
import { render, screen, fireEvent, cleanup } from '@testing-library/svelte';

// Task 92: on a narrow screen (480 px and narrower) every Settings page shows one plain panel instead, with no
// sidebar, no page behind it and no sign-in. Wider, the shell is unchanged.
vi.mock('$app/navigation', () => ({
	goto: vi.fn(async () => {}),
	replaceState: vi.fn(),
	beforeNavigate: vi.fn(),
	afterNavigate: vi.fn()
}));
vi.mock('$app/stores', async () => {
	const { writable: w } = await import('svelte/store');
	const page = w({ url: new URL('http://localhost/settings/global'), params: {}, route: { id: '/settings/global' } });
	return { page, navigating: w(null), updated: w(false) };
});
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	getConfig: vi.fn(() => new Promise(() => {})),
	getBackendVersion: vi.fn(async () => ({ version: 'test' })),
	login: vi.fn(async () => ({ mustChangePassword: false }))
}));

vi.mock('$lib/stores/config', async () => ({
	...(await vi.importActual<object>('$lib/stores/config')),
	refreshServerNotices: vi.fn(async () => {}),
	ensureFullConfig: vi.fn(async () => {})
}));

import { afterNavigate, goto } from '$app/navigation';
import { refreshServerNotices, ensureFullConfig } from '$lib/stores/config';
import { isAuthenticated, authChecked, mustChangePassword } from '$lib/stores/auth';
import { config, migrationFailure } from '$lib/stores/config';
import Layout from './+layout.svelte';
import type { Config } from '$lib/types';

const PANEL = 'Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.';
const child = createRawSnippet(() => ({ render: () => '<p data-testid="settings-child">the page</p>' }));
const renderShell = () => render(Layout, { props: { children: child } });

const realMatchMedia = window.matchMedia;
const screenIs = { narrow: false, tooNarrowToEdit: false };
const listeners = new Set<() => void>();
function narrow(on: boolean, tooNarrowToEdit = on) {
	screenIs.narrow = on;
	screenIs.tooNarrowToEdit = tooNarrowToEdit;
	window.matchMedia = ((query: string) => ({
		media: query,
		get matches() {
			if (query === '(max-width: 719px)') return screenIs.tooNarrowToEdit;
			return query === '(max-width: 480px)' ? screenIs.narrow : false;
		},
		addEventListener: (_: string, fn: () => void) => listeners.add(fn),
		removeEventListener: (_: string, fn: () => void) => listeners.delete(fn)
	})) as unknown as typeof window.matchMedia;
	for (const fn of [...listeners]) fn();
}

beforeEach(() => {
	vi.clearAllMocks();
	config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [] }] } as unknown as Config);
	migrationFailure.set(null);
	mustChangePassword.set(false);
	authChecked.set(true);
});
afterEach(() => {
	cleanup();
	window.matchMedia = realMatchMedia;
	listeners.clear();
});

describe('Settings on a narrow screen', () => {
	beforeEach(() => narrow(true));

	for (const signedIn of [true, false]) {
		it(`${signedIn ? 'signed in' : 'signed out'}: the panel only, with no page, no sidebar and no sign-in`, () => {
			isAuthenticated.set(signedIn);
			renderShell();
			expect(screen.getByTestId('needs-bigger-screen').textContent).toContain(PANEL);
			expect(screen.queryByTestId('settings-child')).toBeNull();
			expect(screen.queryByRole('navigation', { name: 'Settings sections' })).toBeNull();
			expect(screen.queryByRole('dialog')).toBeNull();
			expect(screen.queryByRole('button', { name: 'Sign in' })).toBeNull();
		});
	}

	it('signed in: nothing behind the panel is loaded (no notices read, no whole-config read)', async () => {
		config.set({ format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', signedOutView: true, dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 1, tabs: [] }] } as unknown as Config);
		isAuthenticated.set(true);
		renderShell();
		await new Promise((r) => setTimeout(r, 0));
		expect(refreshServerNotices).not.toHaveBeenCalled();
		expect(ensureFullConfig).not.toHaveBeenCalled();
	});

	it('Back to your dashboard goes to /', async () => {
		isAuthenticated.set(false);
		renderShell();
		await fireEvent.click(screen.getByRole('button', { name: 'Back to your dashboard' }));
		expect(goto).toHaveBeenCalledWith('/');
	});
});

describe('a window that turns narrow with a Settings page open', () => {
	it('keeps the page mounted, hidden behind the panel; widening shows it again as it was', async () => {
		narrow(false);
		isAuthenticated.set(true);
		renderShell();
		const page = screen.getByTestId('settings-child');
		expect(refreshServerNotices).toHaveBeenCalled();
		narrow(true);
		await tick();
		expect(screen.getByTestId('needs-bigger-screen')).toBeTruthy();
		expect(screen.getByTestId('settings-child')).toBe(page);
		const shell = document.querySelector('.settings-shell') as HTMLElement;
		expect(shell.hidden).toBe(true);
		// (A browser reflects the inert property as the attribute; jsdom keeps only the property.)
		expect(shell.hasAttribute('inert') || (shell as HTMLElement & { inert?: boolean }).inert === true).toBe(true);
		narrow(false);
		await tick();
		expect(screen.queryByTestId('needs-bigger-screen')).toBeNull();
		expect(screen.getByTestId('settings-child')).toBe(page);
		expect((document.querySelector('.settings-shell') as HTMLElement).hidden).toBe(false);
	});
});

describe('Settings wider than a phone: unchanged', () => {
	beforeEach(() => narrow(false));

	it('signed in: the sidebar and the page, no panel', () => {
		isAuthenticated.set(true);
		renderShell();
		expect(screen.queryByTestId('needs-bigger-screen')).toBeNull();
		expect(screen.getByTestId('settings-child')).toBeTruthy();
		expect(screen.getByRole('navigation', { name: 'Settings sections' })).toBeTruthy();
	});

	it('signed out: the sign-in dialog, no panel', () => {
		isAuthenticated.set(false);
		renderShell();
		expect(screen.queryByTestId('needs-bigger-screen')).toBeNull();
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
	});
});

// Task 109: Settings needs a window at least 720 px wide. At 481–719 px every Settings page shows the same
// panel, with the top bar's words, and nothing behind it is loaded.
describe('Settings in a window narrower than 720 px (600 px)', () => {
	beforeEach(() => narrow(false, true));

	for (const signedIn of [true, false]) {
		it(`${signedIn ? 'signed in' : 'signed out'}: the panel with "make this window at least 720 px wide", no page, no sidebar, no sign-in dialog of its own`, () => {
			isAuthenticated.set(signedIn);
			renderShell();
			expect(screen.getByTestId('needs-bigger-screen').textContent).toContain('To edit or open Settings, make this window at least 720 px wide.');
			expect(screen.queryByTestId('settings-child')).toBeNull();
			expect(screen.queryByRole('navigation', { name: 'Settings sections' })).toBeNull();
			expect(screen.queryByRole('dialog')).toBeNull();
		});
	}

	// Task 7.27: with "Show the edit and Settings buttons to visitors" off, /settings is the only way to sign in, so
	// it offers Sign in at this width too (signing in needs more than 480 px, not 720).
	const signInButton = () => screen.queryByRole('button', { name: 'Sign in' });
	const signInDialog = () => screen.queryByRole('dialog', { name: 'Sign in' });
	async function signIn() {
		await fireEvent.click(signInButton()!);
		await fireEvent.input(screen.getByLabelText('Password'), { target: { value: 'a made-up password' } });
		await fireEvent.submit(signInDialog()!.querySelector('form')!);
		await new Promise((r) => setTimeout(r, 0));
	}

	it('signed out: Sign in beside the note opens the sign-in dialog, then goes to the dashboards', async () => {
		isAuthenticated.set(false);
		renderShell();
		expect(signInDialog()).toBeNull();
		await signIn();
		expect(signInDialog()).toBeNull();
		expect(goto).toHaveBeenCalledTimes(1);
		expect(goto).toHaveBeenCalledWith('/');
	});

	it('signed out, come from a dashboard: signing in goes back to that dashboard', async () => {
		isAuthenticated.set(false);
		renderShell();
		const arrived = vi.mocked(afterNavigate).mock.calls[0][0] as unknown as (nav: object) => void;
		arrived({ from: { url: new URL('http://localhost/media') } });
		await signIn();
		expect(goto).toHaveBeenCalledWith('/media');
	});

	it('signed out: Cancel closes the dialog and stays on the note', async () => {
		isAuthenticated.set(false);
		renderShell();
		await fireEvent.click(signInButton()!);
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(signInDialog()).toBeNull();
		expect(goto).not.toHaveBeenCalled();
		expect(screen.getByTestId('needs-bigger-screen')).toBeTruthy();
	});

	it('no Sign in button when signed in, nor before HOPS has said who is signed in', async () => {
		isAuthenticated.set(true);
		renderShell();
		expect(signInButton()).toBeNull();
		isAuthenticated.set(false);
		authChecked.set(false);
		await tick();
		expect(signInButton()).toBeNull();
	});

	it('the dialog open when the window changes: gone on a phone, only Settings\' own when wide enough', async () => {
		isAuthenticated.set(false);
		renderShell();
		await fireEvent.click(signInButton()!);
		narrow(true);
		await tick();
		expect(signInDialog()).toBeNull();
		narrow(false, true);
		await tick();
		expect(signInDialog()).toBeNull();
		await fireEvent.click(signInButton()!);
		narrow(false, false);
		await tick();
		expect(screen.getAllByRole('dialog', { name: 'Sign in' })).toHaveLength(1);
		expect(screen.getByText('Sign in to open Settings.')).toBeTruthy();
	});

	it('signed in: nothing behind the panel is loaded', async () => {
		isAuthenticated.set(true);
		renderShell();
		await new Promise((r) => setTimeout(r, 0));
		expect(refreshServerNotices).not.toHaveBeenCalled();
	});

	it('widening past 720 px shows Settings', async () => {
		isAuthenticated.set(true);
		renderShell();
		narrow(false, false);
		await tick();
		expect(screen.queryByTestId('needs-bigger-screen')).toBeNull();
		expect(screen.getByTestId('settings-child')).toBeTruthy();
	});
});
