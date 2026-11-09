import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

// On a dashboard page (/d).
vi.mock('$app/stores', async () => {
	const { readable, writable } = await import('svelte/store');
	return {
		// Writable so a test can navigate (change the URL) under the mounted Navbar.
		page: writable({
			url: new URL('http://localhost/d'),
			params: { dashboard: 'd' },
			route: { id: '/[dashboard]' },
			status: 200,
			error: null,
			data: {},
			form: undefined
		}),
		navigating: readable(null),
		updated: readable(false)
	};
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	login: vi.fn(),
	logout: vi.fn(async () => {})
}));

import * as api from '$lib/utils/api';
import { LoginError } from '$lib/utils/api';
import { config, configError, showingKept } from '$lib/stores/config';
import { isAuthenticated, mustChangePassword, clearMustChangePassword, authUnknown } from '$lib/stores/auth';
import { goto } from '$app/navigation';
import { page } from '$app/stores';
import type { Writable } from 'svelte/store';
import { editMode, editEntry } from '$lib/stores/editMode';
import { session, resetEditSessionForTests } from '$lib/stores/editSession';
import Navbar from './Navbar.svelte';
import type { Config } from '$lib/types';

const apiLogin = api.login as unknown as ReturnType<typeof vi.fn>;

function doc(): Config {
	return {
		schemaVersion: 3,
		dashboards: [
			{ id: 'd', name: 'D', path: '/d', revision: 3, tabs: [{ id: 't1', name: 'One', root: { columns: 24, children: [] } }] }
		]
	} as unknown as Config;
}

async function signInWith(pass: string) {
	await fireEvent.input(screen.getByLabelText('Username'), { target: { value: 'admin' } });
	await fireEvent.input(screen.getByLabelText('Password'), { target: { value: pass } });
	await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
}

function navigateTo(path: string) {
	(page as unknown as Writable<{ url: URL; params: Record<string, string> }>).update((p) => ({
		...p,
		url: new URL(`http://localhost${path}`),
		params: (path.startsWith('/settings') ? {} : { dashboard: path.slice(1) }) as Record<string, string>
	}));
}

describe('Navbar pencil when logged out', () => {
	beforeEach(() => {
		navigateTo('/d');
		apiLogin.mockReset();
		resetEditSessionForTests();
		isAuthenticated.set(false);
		mustChangePassword.set(false);
		editMode.set(false);
		config.set(doc());
	});

	it('is visible on a dashboard page', () => {
		render(Navbar, {});
		expect(screen.getByRole('button', { name: 'Enter edit mode' })).toBeTruthy();
	});

	it('opens the sign-in dialog in place; a wrong password shows the error and stays open', async () => {
		apiLogin.mockRejectedValue(new LoginError('unauthorized', 'Sign-in failed — check your username and password.'));
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		await signInWith('wrong');
		expect((await screen.findByRole('alert')).textContent).toContain('check your username and password');
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
	});

	it('a successful sign-in starts editing on this dashboard', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: false });
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		await signInWith('right');
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(get(session)?.dashboardId).toBe('d');
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Exit edit mode' })).toBeTruthy();
	});

	it('Cancel changes nothing', async () => {
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		expect(apiLogin).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(false);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		expect(screen.getByRole('button', { name: 'Enter edit mode' })).toBeTruthy();
	});

	it('navigating away (Back, or to /settings) closes the sign-in dialog', async () => {
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		navigateTo('/settings');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		// Coming back does not bring the old dialog back with it.
		navigateTo('/d');
		await tick();
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
	});

	it('navigating to another dashboard closes it too: a later sign-in never edits the wrong one', async () => {
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		navigateTo('/e');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		expect(apiLogin).not.toHaveBeenCalled();
		expect(get(editMode)).toBe(false);
	});

	it('while it waits for every dashboard the pencil keeps keyboard focus, and pressing it does nothing', async () => {
		isAuthenticated.set(true);
		editEntry.set({ dashboardId: 'd', busy: true });
		try {
			render(Navbar, {});
			const pencil = screen.getByRole('button', { name: 'Enter edit mode' }) as HTMLButtonElement;
			pencil.focus();
			expect(document.activeElement).toBe(pencil);
			expect(pencil.disabled).toBe(false);
			expect(pencil.getAttribute('aria-disabled')).toBe('true');
			expect(pencil.getAttribute('aria-busy')).toBe('true');
			await fireEvent.click(pencil);
			await tick();
			expect(get(editMode)).toBe(false);
			expect(get(session)).toBeNull();
			expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
			expect(document.activeElement).toBe(pencil);
		} finally {
			editEntry.set(null);
		}
	});

	it('logged in, the pencil enters edit mode directly (no dialog)', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(get(session)?.dashboardId).toBe('d');
	});
});

describe('Navbar after a sign-in that must change the password', () => {
	beforeEach(() => {
		navigateTo('/d');
		apiLogin.mockReset();
		resetEditSessionForTests();
		isAuthenticated.set(false);
		mustChangePassword.set(false);
		editMode.set(false);
		config.set(doc());
	});

	it('editing waits until the forced password change is done (the change dialog can\'t be dismissed)', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: true });
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		await signInWith('admin');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		await new Promise((r) => setTimeout(r, 0));
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		clearMustChangePassword();
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(get(session)?.dashboardId).toBe('d');
	});

	it('a session that ends before the password is changed never starts editing', async () => {
		apiLogin.mockResolvedValue({ mustChangePassword: true });
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		await signInWith('admin');
		await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull());
		isAuthenticated.set(false);
		mustChangePassword.set(false);
		await new Promise((r) => setTimeout(r, 0));
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
	});
});

describe('Navbar gear and Log out', () => {
	beforeEach(() => {
		navigateTo('/d');
		(goto as unknown as ReturnType<typeof vi.fn>).mockClear();
		(api.logout as unknown as ReturnType<typeof vi.fn>).mockClear();
		resetEditSessionForTests();
		mustChangePassword.set(false);
		editMode.set(false);
		config.set(doc());
	});

	it('the gear links to /settings, logged out and logged in', () => {
		isAuthenticated.set(false);
		const { unmount } = render(Navbar, {});
		expect(screen.getByRole('link', { name: 'Settings' }).getAttribute('href')).toBe('/settings');
		unmount();
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(screen.getByRole('link', { name: 'Settings' }).getAttribute('href')).toBe('/settings');
	});

	it('Log out shows only when logged in', () => {
		isAuthenticated.set(false);
		render(Navbar, {});
		expect(screen.queryByRole('button', { name: 'Log out' })).toBeNull();
		isAuthenticated.set(true);
	});

	it('Log out signs out and stays on this dashboard', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Log out' }));
		await waitFor(() => expect(api.logout).toHaveBeenCalledTimes(1));
		expect(get(isAuthenticated)).toBe(false);
		expect(goto).not.toHaveBeenCalled();
		expect(screen.queryByRole('button', { name: 'Log out' })).toBeNull();
	});
});


// "Show the edit and Settings buttons when signed out" switched off.
describe('Navbar with the signed-out buttons off', () => {
	const pencil = () => screen.queryByRole('button', { name: 'Enter edit mode' });
	const gear = () => screen.queryByRole('link', { name: 'Settings' });

	beforeEach(() => {
		navigateTo('/d');
		resetEditSessionForTests();
		isAuthenticated.set(false);
		authUnknown.set(false);
		mustChangePassword.set(false);
		editMode.set(false);
		configError.set(null);
		showingKept.set(false);
		config.set({ ...doc(), signedOutButtons: false });
	});

	it('signed out, neither the pencil nor the gear shows', () => {
		render(Navbar, {});
		expect(pencil()).toBeNull();
		expect(gear()).toBeNull();
		// The rest of the bar stays.
		expect(screen.getByRole('button', { name: 'Search' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Theme settings' })).toBeTruthy();
	});

	it("signed out, the This computer's helper link stays out of sight too; signed in it shows", async () => {
		render(Navbar, {});
		expect(screen.queryByRole('link', { name: "This computer's helper" })).toBeNull();
		isAuthenticated.set(true);
		await tick();
		expect(screen.getByRole('link', { name: "This computer's helper" }).getAttribute('href')).toBe('/helper');
	});

	it("signed out, Help (?) still shows, and its This computer's helper item is the way to /helper", async () => {
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Help' }));
		const dlg = await screen.findByRole('dialog', { name: 'Help' });
		expect(within(dlg).getByRole('link', { name: "This computer's helper" }).getAttribute('href')).toBe('/helper');
	});

	it('signed in, both show, and signing out hides them again', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		isAuthenticated.set(false);
		await tick();
		expect(pencil()).toBeNull();
		expect(gear()).toBeNull();
	});

	it('on, or when the setting could not be read, both show', async () => {
		config.set({ ...doc(), signedOutButtons: true });
		render(Navbar, {});
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		config.set({ ...doc(), signedOutButtons: false });
		await tick();
		expect(gear()).toBeNull();
		configError.set('The server did not answer');
		await tick();
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
	});

	it('both show on a kept copy, and while the session could not be checked', async () => {
		showingKept.set(true);
		render(Navbar, {});
		expect(gear()).toBeTruthy();
		showingKept.set(false);
		await tick();
		expect(gear()).toBeNull();
		authUnknown.set(true);
		await tick();
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
	});

	// An installed app has no address bar, so /settings can't be typed: the gear stays.
	it('in an installed app (display-mode standalone) the gear stays; the pencil may hide', () => {
		const real = window.matchMedia;
		window.matchMedia = ((query: string) => ({
			...real(query),
			matches: query === '(display-mode: standalone)'
		})) as typeof window.matchMedia;
		try {
			render(Navbar, {});
			expect(gear()).toBeTruthy();
			expect(pencil()).toBeNull();
		} finally {
			window.matchMedia = real;
		}
	});

	it('a session that ended mid-edit keeps the way out of edit mode', async () => {
		editMode.set(true);
		render(Navbar, {});
		expect(screen.getByRole('button', { name: 'Exit edit mode' })).toBeTruthy();
	});
});
