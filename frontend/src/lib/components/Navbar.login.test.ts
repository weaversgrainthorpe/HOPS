import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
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
	logout: vi.fn(async () => {}),
	// Signing out drops the admin's config and reads the signed-out view in its place.
	getConfig: vi.fn(async () => signedOutDoc()),
	getConfigFor: vi.fn(async () => ({ config: signedOutDoc(), configRevision: '' }))
}));
const signedOutDoc = vi.hoisted(() => () => ({
	format: 0, configRevision: '', dateStyle: 'named', timeZone: 'UTC',
	signedOutView: true,
	signedOutButtons: false,
	dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
}));

import * as api from '$lib/utils/api';
import { LoginError } from '$lib/utils/api';
import { config, configError, configLoading, showingKept } from '$lib/stores/config';
import { isAuthenticated, mustChangePassword, clearMustChangePassword, authUnknown, authChecked } from '$lib/stores/auth';
import { goto } from '$app/navigation';
import { page } from '$app/stores';
import type { Writable } from 'svelte/store';
import { editMode, editEntry } from '$lib/stores/editMode';
import { session, resetEditSessionForTests } from '$lib/stores/editSession';
import { textSize } from '$lib/stores/textSize';
import { toast } from '$lib/stores/toast';
import Navbar from './Navbar.svelte';
import type { Config } from '$lib/types';

const apiLogin = api.login as unknown as ReturnType<typeof vi.fn>;

function doc(): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [
			{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }
		]
	} as unknown as Config;
}

// The page's first sign-in check has answered, unless a test says it hasn't.
beforeEach(() => authChecked.set(true));

async function signInWith(pass: string) {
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
		config.set(null); // nothing held while signing out (that would drop it and read it again)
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
		apiLogin.mockRejectedValue(new LoginError('unauthorized', "That password is wrong, so you aren't signed in. Check it and try again."));
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
		await signInWith('wrong');
		expect((await screen.findByRole('alert')).textContent).toContain('That password is wrong');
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

// The page is up before HOPS has said who is signed in. A press then must not take a signed-in admin
// for a visitor: it waits for that answer (and shows that it waits), then does what it says.
describe('Navbar pencil pressed before the sign-in check has answered', () => {
	beforeEach(() => {
		config.set(null);
		navigateTo('/d');
		resetEditSessionForTests();
		isAuthenticated.set(false);
		mustChangePassword.set(false);
		editMode.set(false);
		config.set(doc());
		authChecked.set(false);
	});
	const pencil = () => screen.getByRole('button', { name: 'Enter edit mode' });
	const dialog = () => screen.queryByRole('dialog', { name: 'Sign in' });
	const answer = (signedIn: boolean, mustChange = false) => {
		isAuthenticated.set(signedIn);
		mustChangePassword.set(mustChange);
		authChecked.set(true);
	};

	it('a signed-in admin: no Sign in while it waits, the pencil says it is waiting, then editing starts', async () => {
		render(Navbar, {});
		expect(pencil().getAttribute('aria-busy')).toBe('false');
		await fireEvent.click(pencil());
		expect(dialog()).toBeNull();
		expect(pencil().getAttribute('aria-busy')).toBe('true');
		expect(pencil().getAttribute('aria-disabled')).toBe('true');
		expect(pencil().getAttribute('title')).toBe('Checking sign-in…');
		await fireEvent.click(pencil()); // a second press while it waits adds nothing
		answer(true);
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(get(session)?.dashboardId).toBe('d');
		expect(dialog()).toBeNull();
	});

	it('nobody signed in: Sign in opens once the answer is there, not before', async () => {
		render(Navbar, {});
		await fireEvent.click(pencil());
		expect(dialog()).toBeNull();
		answer(false);
		await waitFor(() => expect(dialog()).toBeTruthy());
		expect(pencil().getAttribute('aria-busy')).toBe('false');
		expect(get(editMode)).toBe(false);
	});

	it('signed in, but the dashboards have not arrived yet: it waits for them, never "no dashboard here"', async () => {
		config.set(null);
		configLoading.set(true);
		toast.clear();
		render(Navbar, {});
		answer(true);
		await fireEvent.click(pencil());
		expect(get(toast)).toEqual([]);
		expect(pencil().getAttribute('aria-busy')).toBe('true');
		expect(pencil().getAttribute('title')).toBe('Loading…');
		config.set(doc());
		configLoading.set(false);
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(get(toast)).toEqual([]);
	});

	it('the dashboards could not be loaded: it says so, never that there is no dashboard here', async () => {
		config.set(null);
		configLoading.set(true);
		toast.clear();
		render(Navbar, {});
		answer(true);
		await fireEvent.click(pencil());
		configLoading.set(false);
		await waitFor(() => expect(get(toast).map((t) => t.message)).toEqual(["Your dashboards couldn't be loaded, so editing can't start. This page says what to do."]));
		expect(pencil().getAttribute('aria-busy')).toBe('false');
		expect(get(editMode)).toBe(false);
		toast.clear();
	});

	it('gone to another page meanwhile: the press no longer counts', async () => {
		render(Navbar, {});
		await fireEvent.click(pencil());
		navigateTo('/e');
		answer(false);
		await waitFor(() => expect(pencil().getAttribute('aria-busy')).toBe('false'));
		expect(dialog()).toBeNull();
		expect(get(editMode)).toBe(false);
	});
});

describe('Navbar after a sign-in that must change the password', () => {
	afterEach(() => {
		vi.mocked(api.getConfig).mockImplementation(async () => signedOutDoc() as unknown as Config);
		vi.mocked(api.getConfigFor).mockImplementation(async () => ({ config: signedOutDoc() as unknown as Config, configRevision: '' }));
	});
	beforeEach(() => {
		// Reads after the password is changed are a full sign-in's: the whole config.
		vi.mocked(api.getConfig).mockImplementation(async () => doc());
		vi.mocked(api.getConfigFor).mockImplementation(async () => ({ config: doc(), configRevision: '' }));
		config.set(null); // nothing held while signing out (that would drop it and read it again)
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

	it('the pencil pressed before the sign-in check has answered: the same wait for the password, and no Sign in', async () => {
		authChecked.set(false);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		isAuthenticated.set(true);
		mustChangePassword.set(true);
		authChecked.set(true);
		await waitFor(() => expect(screen.getByRole('button', { name: 'Enter edit mode' }).getAttribute('aria-busy')).toBe('false'));
		expect(screen.queryByRole('dialog', { name: 'Sign in' })).toBeNull();
		expect(get(editMode)).toBe(false);
		clearMustChangePassword();
		await waitFor(() => expect(get(editMode)).toBe(true));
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

describe('Navbar gear and Sign out', () => {
	beforeEach(() => {
		config.set(null); // nothing held while signing out (that would drop it and read it again)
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
		expect(screen.getByRole('link', { name: "Settings (you're signed in)" }).getAttribute('href')).toBe('/settings');
	});

	// Task 181 (owner, 2026-11-26): the green dot on the gear says what it means, for hover and screen readers.
	const gearLink = () => document.querySelector('a.admin-link') as HTMLAnchorElement;
	const dot = () => gearLink().querySelector('.admin-badge');

	it('signed in: the gear is "Settings (you\'re signed in)" for hover and screen readers, with the dot', () => {
		isAuthenticated.set(true);
		authUnknown.set(false);
		render(Navbar, {});
		expect(screen.getByRole('link', { name: "Settings (you're signed in)" })).toBe(gearLink());
		expect(gearLink().getAttribute('title')).toBe("Settings (you're signed in)");
		expect(gearLink().getAttribute('aria-label')).toBe("Settings (you're signed in)");
		expect(dot()).not.toBeNull();
	});

	it('signed out: the gear is "Settings", with no dot', () => {
		isAuthenticated.set(false);
		authUnknown.set(false);
		// The signed-out view's answer, with the buttons on (signing out dropped the admin's config).
		config.set({ ...doc(), signedOutView: true } as Config);
		render(Navbar, {});
		expect(screen.getByRole('link', { name: 'Settings' })).toBe(gearLink());
		expect(gearLink().getAttribute('title')).toBe('Settings');
		expect(gearLink().getAttribute('aria-label')).toBe('Settings');
		expect(dot()).toBeNull();
		expect(screen.queryByRole('link', { name: "Settings (you're signed in)" })).toBeNull();
	});

	it('when HOPS couldn\'t check the sign-in: the gear is "Settings", with no claim of being signed in', () => {
		isAuthenticated.set(false);
		authUnknown.set(true);
		try {
			render(Navbar, {});
			expect(gearLink().getAttribute('title')).toBe('Settings');
			expect(gearLink().getAttribute('aria-label')).toBe('Settings');
			expect(dot()).toBeNull();
		} finally {
			authUnknown.set(false);
		}
	});

	it('Sign out shows only when logged in', () => {
		isAuthenticated.set(false);
		render(Navbar, {});
		expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull();
		isAuthenticated.set(true);
	});

	it('Sign out signs out and stays on this dashboard', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
		await waitFor(() => expect(api.logout).toHaveBeenCalledTimes(1));
		expect(get(isAuthenticated)).toBe(false);
		expect(goto).not.toHaveBeenCalled();
		expect(screen.queryByRole('button', { name: 'Sign out' })).toBeNull();
	});
});


// "Show the edit and Settings buttons when signed out" switched off.
describe('Navbar with the signed-out buttons off', () => {
	const pencil = () => screen.queryByRole('button', { name: 'Enter edit mode' });
	// Either name: signed in, the gear says so (Task 181).
	const gear = () => screen.queryByRole('link', { name: /^Settings( \(you're signed in\))?$/ });

	beforeEach(() => {
		config.set(null); // nothing held while signing out (that would drop it and read it again)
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

	// Task 193 (owner 2026-11-27): "help and about should always be visible", signed in or not, even with the
	// signed-out edit and Settings buttons off.
	it('Help (?) and About are there signed out too, and Help holds no helper link', async () => {
		render(Navbar, {});
		expect(screen.getByRole('button', { name: 'About HOPS' })).toBeTruthy();
		await fireEvent.click(screen.getByRole('button', { name: 'Help' }));
		const dlg = await screen.findByRole('dialog', { name: 'Help' });
		expect(within(dlg).queryByRole('link', { name: "This computer's helper" })).toBeNull();
	});

	it('signed in, both show, and signing out hides them again', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		isAuthenticated.set(false);
		// The admin's config is dropped; the signed-out view read in its place hides them.
		await waitFor(() => expect(pencil()).toBeNull());
		expect(gear()).toBeNull();
		expect(get(config)?.signedOutView).toBe(true);
	});

	it('on, both show; before HOPS has answered, both (owner 2026-12-15: "show"); a first read that failed, both', async () => {
		config.set({ ...doc(), signedOutButtons: true });
		render(Navbar, {});
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		config.set({ ...doc(), signedOutButtons: false });
		await tick();
		expect(gear()).toBeNull();
		// No answer yet: both show, so no visitor waits with no way in.
		config.set(null);
		await tick();
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		// The first read failed, nothing held: the can't-load card says so, and both buttons show.
		configError.set('The server did not answer');
		await tick();
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
		// A later read that failed over a held answer: that answer stands.
		config.set({ ...doc(), signedOutButtons: false });
		await tick();
		expect(gear()).toBeNull();
	});

	it('a kept copy carries the value; both show while the session could not be checked', async () => {
		showingKept.set(true);
		render(Navbar, {});
		expect(gear()).toBeNull(); // the kept copy says off
		config.set({ ...doc(), signedOutButtons: true });
		await tick();
		expect(gear()).toBeTruthy(); // ...or on
		config.set({ ...doc(), signedOutButtons: false });
		showingKept.set(false);
		await tick();
		expect(gear()).toBeNull();
		authUnknown.set(true);
		await tick();
		expect(pencil()).toBeTruthy();
		expect(gear()).toBeTruthy();
	});

	it('signed in, both show even before HOPS has answered', async () => {
		config.set(null);
		isAuthenticated.set(true);
		render(Navbar, {});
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

// Task 40: the text size and theme buttons are on every page the bar is on, Settings included, and they
// change the same choice (this browser's) that dashboards use.
describe('Navbar text size and theme on Settings', () => {
	beforeEach(() => {
		resetEditSessionForTests();
		authUnknown.set(false);
		isAuthenticated.set(true);
		mustChangePassword.set(false);
		editMode.set(false);
		configError.set(null);
		showingKept.set(false);
		config.set(doc());
	});
	afterEach(() => {
		navigateTo('/d');
		textSize.set('medium');
	});

	for (const path of ['/settings', '/settings/global', '/admin/discovery', '/d']) {
		it(`${path}: both text-size buttons and the theme button show`, () => {
			navigateTo(path);
			render(Navbar, {});
			expect(screen.getByRole('button', { name: 'Decrease text size' })).toBeTruthy();
			expect(screen.getByRole('button', { name: 'Increase text size' })).toBeTruthy();
			expect(screen.getByRole('button', { name: 'Theme settings' })).toBeTruthy();
		});
	}

	it('on /settings, A↑ raises the one text size (the page\'s root font size) and the theme button opens Theme settings', async () => {
		navigateTo('/settings');
		textSize.set('medium');
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Increase text size' }));
		expect(get(textSize)).toBe('large');
		expect(document.documentElement.style.fontSize).toBe('18px');
		await fireEvent.click(screen.getByRole('button', { name: 'Theme settings' }));
		expect(await screen.findByRole('dialog', { name: 'Theme settings' })).toBeTruthy();
	});
});
