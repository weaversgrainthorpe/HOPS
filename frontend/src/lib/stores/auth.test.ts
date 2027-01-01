import { describe, it, expect, beforeEach, vi } from 'vitest';
import { get } from 'svelte/store';

// Mock the API module BEFORE importing the auth store, so the store
// picks up our mocks rather than the real fetch implementations.
vi.mock('#lib/utils/api.ts', () => ({
	login: vi.fn(),
	logout: vi.fn(),
	checkAuth: vi.fn(),
	// Added to api.ts in v2.0; auth store registers a handler at module
	// load time, so this mock must accept the call or the import explodes.
	setSessionExpiredHandler: vi.fn(),
	// A session that ends reads the signed-out view (forgetSignedInView): left waiting, so it changes
	// nothing a test looks at.
	getConfig: vi.fn(() => new Promise(() => {})),
	getConfigFor: vi.fn(() => new Promise(() => {})),
	// auth store does `error instanceof LoginError`, so the mock must export
	// a real class — mirror the shape of the one in api.ts.
	LoginError: class LoginError extends Error {
		constructor(
			public reason: 'unauthorized' | 'network' | 'rate-limited' | 'unknown',
			message: string
		) {
			super(message);
			this.name = 'LoginError';
		}
	}
}));

import {
	isAuthenticated,
	authChecked,
	authUnknown,
	authFailure,
	sessionUnsettled,
	isLoggingIn,
	mustChangePassword,
	initAuth,
	login,
	logout,
	clearMustChangePassword
} from './auth';
import { toast } from './toast';
import * as api from '#lib/utils/api.ts';
import { SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';

/** What auth.ts registered for a 401 (kept before any test clears the mock's calls). */
const sessionExpired = vi.mocked(api.setSessionExpiredHandler).mock.calls[0][0] as () => void;

const mockApi = api as unknown as {
	login: ReturnType<typeof vi.fn>;
	logout: ReturnType<typeof vi.fn>;
	checkAuth: ReturnType<typeof vi.fn>;
};

describe('auth store', () => {
	beforeEach(() => {
		isAuthenticated.set(false);
		isLoggingIn.set(false);
		mustChangePassword.set(false);
		toast.clear();
		mockApi.login.mockReset();
		mockApi.logout.mockReset();
		mockApi.checkAuth.mockReset();
	});

	describe('initAuth', () => {
		const noAnswer = { authenticated: false, mustChangePassword: false, unknown: true };

		it('no answer: unknown, the check is done, and nobody is called signed out', async () => {
			authUnknown.set(false);
			isAuthenticated.set(true);
			mockApi.checkAuth.mockResolvedValue(noAnswer);
			await initAuth();
			expect(get(authUnknown)).toBe(true);
			expect(get(authChecked)).toBe(true);
			expect(get(isAuthenticated)).toBe(true);
		});

		it('a failed check keeps its reason, is unsettled, and is not called unreachable', async () => {
			authUnknown.set(false);
			authFailure.set(null);
			isAuthenticated.set(false);
			mockApi.checkAuth.mockResolvedValue({ authenticated: false, mustChangePassword: false, failure: 'broken' });
			await initAuth();
			expect(get(authFailure)).toBe('broken');
			expect(get(authUnknown)).toBe(false);
			expect(get(sessionUnsettled)).toBe(true);
			mockApi.checkAuth.mockResolvedValue({ authenticated: false, mustChangePassword: false });
			await initAuth();
			expect(get(authFailure)).toBeNull();
			expect(get(sessionUnsettled)).toBe(false);
		});

		it('checks at once join: one read, not two', async () => {
			mockApi.checkAuth.mockResolvedValue({ authenticated: false, mustChangePassword: false });
			await Promise.all([initAuth(), initAuth()]);
			expect(mockApi.checkAuth).toHaveBeenCalledTimes(1);
		});

		it('a real answer after no answer ends the unknown state, either way', async () => {
			for (const authenticated of [true, false]) {
				authUnknown.set(true);
				mockApi.checkAuth.mockResolvedValue({ authenticated, mustChangePassword: false });
				await initAuth();
				expect(get(authUnknown)).toBe(false);
				expect(get(isAuthenticated)).toBe(authenticated);
			}
		});

		it('signing in ends the unknown state', async () => {
			authUnknown.set(true);
			authFailure.set('broken');
			mockApi.login.mockResolvedValue({ mustChangePassword: false });
			await login('pw');
			expect(get(authUnknown)).toBe(false);
			expect(get(authFailure)).toBeNull();
		});

		it('sets isAuthenticated from checkAuth result', async () => {
			mockApi.checkAuth.mockResolvedValue({
				authenticated: true,
				mustChangePassword: false
			});

			await initAuth();

			expect(get(isAuthenticated)).toBe(true);
			expect(get(mustChangePassword)).toBe(false);
		});

		it('reflects mustChangePassword flag from server', async () => {
			mockApi.checkAuth.mockResolvedValue({
				authenticated: true,
				mustChangePassword: true
			});

			await initAuth();

			expect(get(mustChangePassword)).toBe(true);
		});

		it('leaves user unauthenticated when no session', async () => {
			mockApi.checkAuth.mockResolvedValue({
				authenticated: false,
				mustChangePassword: false
			});

			await initAuth();

			expect(get(isAuthenticated)).toBe(false);
		});
	});

	describe('login', () => {
		it('returns true and sets authenticated on success', async () => {
			mockApi.login.mockResolvedValue({ mustChangePassword: false });

			const result = await login('password');

			expect(result).toBe(true);
			expect(get(isAuthenticated)).toBe(true);
			expect(mockApi.login).toHaveBeenCalledWith('password');
		});

		it('returns false and stays unauthenticated on error', async () => {
			mockApi.login.mockRejectedValue(new Error('Invalid credentials'));

			const result = await login('wrong');

			expect(result).toBe(false);
			expect(get(isAuthenticated)).toBe(false);
		});

		it('shows error toast on failure', async () => {
			mockApi.login.mockRejectedValue(new Error('Invalid credentials'));

			await login('wrong');

			const toasts = get(toast);
			expect(toasts.some((t) => t.type === 'error')).toBe(true);
		});

		it('shows success toast on success', async () => {
			mockApi.login.mockResolvedValue({ mustChangePassword: false });

			await login('password');

			const toasts = get(toast);
			expect(toasts.some((t) => t.type === 'success')).toBe(true);
		});

		// Task 5.A8c (U10): the Set a new password dialog opens at once and is the place; no toast also sends the owner
		// to Settings › Password.
		it('says nothing in a toast when the password must be changed: the dialog says it', async () => {
			mockApi.login.mockResolvedValue({ mustChangePassword: true });

			await login('admin');

			expect(get(toast)).toEqual([]);
			expect(get(mustChangePassword)).toBe(true);
		});

		it('toggles isLoggingIn during the call', async () => {
			let inFlight: boolean | undefined;
			mockApi.login.mockImplementation(async () => {
				inFlight = get(isLoggingIn);
				return { mustChangePassword: false };
			});

			expect(get(isLoggingIn)).toBe(false);
			await login('password');

			expect(inFlight).toBe(true);
			expect(get(isLoggingIn)).toBe(false);
		});

		it('resets isLoggingIn even on failure', async () => {
			mockApi.login.mockRejectedValue(new Error('boom'));

			await login('wrong');

			expect(get(isLoggingIn)).toBe(false);
		});
	});

	describe('logout', () => {
		beforeEach(() => {
			isAuthenticated.set(true);
			mustChangePassword.set(true);
		});

		it('clears authentication state', async () => {
			mockApi.logout.mockResolvedValue(undefined);

			await logout();

			expect(get(isAuthenticated)).toBe(false);
			expect(get(mustChangePassword)).toBe(false);
		});

		it('clears state even when API call fails', async () => {
			mockApi.logout.mockRejectedValue(new Error('network error'));

			await logout();

			// Frontend must always clear local state — server might be unreachable
			// but the user expects to be logged out
			expect(get(isAuthenticated)).toBe(false);
			// ...and is told the server did not confirm it (no silent failure).
			expect(get(toast).some((t) => t.type === 'error' && t.message.includes('network error'))).toBe(true);
			expect(get(toast).some((t) => t.type === 'info')).toBe(false);
		});

		// Task 9.34, A34-5: HOPS answers a sign-out with 401 when the sign-in had already run out: it is over, as
		// asked. The session-ended message has said so; nothing alarming, and never a code, is added.
		it('a sign-in that had already run out is signed out: no alarm, no code, one message', async () => {
			mockApi.logout.mockImplementation(async () => {
				sessionExpired(); // what fetchAPI calls before it throws
				throw new Error(SIGNED_OUT_TEXT);
			});

			expect(await logout()).toBe(true);

			expect(get(isAuthenticated)).toBe(false);
			expect(get(toast).map((t) => t.type)).toEqual(['info']);
			expect(get(toast)[0].message).toMatch(/^You've been signed out/);
		});

		it('a sign-out HOPS could not finish says its own words once, with HOPS\'s reason inside', async () => {
			mockApi.logout.mockRejectedValue(new Error("HOPS couldn't end your sign-in in its database."));

			await logout();

			expect(get(toast).map((t) => t.message)).toEqual([
				"Signed out in this browser, but HOPS didn't confirm it (HOPS couldn't end your sign-in in its database), " +
					'so your sign-in may still work elsewhere until it runs out. To be sure, change the password (Settings › Password).'
			]);
		});

		it('shows info toast on successful logout', async () => {
			mockApi.logout.mockResolvedValue(undefined);

			await logout();

			expect(get(toast).some((t) => t.type === 'info')).toBe(true);
		});
	});

	describe('clearMustChangePassword', () => {
		it('clears the flag', () => {
			mustChangePassword.set(true);
			clearMustChangePassword();
			expect(get(mustChangePassword)).toBe(false);
		});

		it('is safe to call when already false', () => {
			mustChangePassword.set(false);
			clearMustChangePassword();
			expect(get(mustChangePassword)).toBe(false);
		});
	});
});

describe('sessionExpiredRedirect (where an expired session sends the page)', () => {
	it('Settings stays: it signs in again in place', async () => {
		const { sessionExpiredRedirect } = await import('./auth');
		expect(sessionExpiredRedirect('/settings')).toBeNull();
	});
	it('every settings page stays too (each section is its own page; never bounced to /settings)', async () => {
		const { sessionExpiredRedirect } = await import('./auth');
		for (const p of ['/settings/dashboards', '/settings/global', '/settings/backups', '/settings/password', '/settings/reset']) {
			expect(sessionExpiredRedirect(p)).toBeNull();
		}
	});
	it('the other admin pages go to Settings, to sign in there (not to /, which loses the place)', async () => {
		const { sessionExpiredRedirect } = await import('./auth');
		expect(sessionExpiredRedirect('/admin/discovery')).toBe('/settings');
		expect(sessionExpiredRedirect('/admin')).toBe('/settings');
	});
	it('a dashboard stays (read-only)', async () => {
		const { sessionExpiredRedirect } = await import('./auth');
		expect(sessionExpiredRedirect('/home')).toBeNull();
	});
});

describe('isAdminOnlyPath', () => {
	it('is true for Settings and /admin pages only', async () => {
		const { isAdminOnlyPath } = await import('./auth');
		expect(isAdminOnlyPath('/settings')).toBe(true);
		expect(isAdminOnlyPath('/admin/discovery/new')).toBe(true);
		expect(isAdminOnlyPath('/administrators')).toBe(false);
		expect(isAdminOnlyPath('/home')).toBe(false);
	});
});


describe('pageHasOutageNotice', () => {
	it('Settings says it itself when the backend is down or the session is unsettled', async () => {
		const { pageHasOutageNotice } = await import('./auth');
		expect(pageHasOutageNotice('/settings/global', true, false)).toBe(true);
		expect(pageHasOutageNotice('/settings', false, true)).toBe(true);
		expect(pageHasOutageNotice('/settings', false, false)).toBe(false);
	});

	it('/add has a notice only when the session is unsettled: a form on an offline page keeps the banner', async () => {
		const { pageHasOutageNotice } = await import('./auth');
		expect(pageHasOutageNotice('/add', false, true)).toBe(true);
		expect(pageHasOutageNotice('/add', true, false)).toBe(false);
	});

	it('no other page has one', async () => {
		const { pageHasOutageNotice } = await import('./auth');
		expect(pageHasOutageNotice('/home', true, true)).toBe(false);
		expect(pageHasOutageNotice('/address', true, true)).toBe(false);
	});
});

describe('the signed-out toast (a session that ended)', () => {
	it('names the gear while it shows, and /settings when it is hidden', async () => {
		const { signedOutMessage } = await import('./auth');
		expect(signedOutMessage(true)).toContain('Sign in again from the gear');
		expect(signedOutMessage(true)).not.toContain('Click Sign in');
		expect(signedOutMessage(false)).toContain('/settings on your HOPS address');
		expect(signedOutMessage(false)).not.toContain('gear');
	});

	it('the handler reads the setting: hidden buttons send the viewer to /settings', async () => {
		const { config } = await import('./config');
		const handler = (api.setSessionExpiredHandler as unknown as ReturnType<typeof vi.fn>).mock.calls[0][0] as () => void;
		const info = vi.spyOn(toast, 'info');
		config.set({ format: 0, configRevision: '', dateStyle: 'named', timeZone: 'UTC', dashboards: [], signedOutButtons: false } as never);
		handler();
		expect(info).toHaveBeenLastCalledWith(expect.stringContaining('/settings on your HOPS address'));
		config.set({ format: 0, configRevision: '', dateStyle: 'named', timeZone: 'UTC', dashboards: [], signedOutButtons: true } as never);
		handler();
		expect(info).toHaveBeenLastCalledWith(expect.stringContaining('from the gear'));
		info.mockRestore();
		config.set(null);
	});

	// Task 9.59 (3): a visitor is told only that the dashboards can't be read. Signing in reads them again, so that the admin is
	// told why and what to do, in place of the visitor's words.
	it('signing in where the dashboards could not be read reads them again, for the why', async () => {
		const { config, configError } = await import('./config');
		config.set(null);
		configError.set("HOPS couldn't read its dashboards.");
		vi.mocked(api.getConfig).mockClear().mockRejectedValueOnce(new Error("HOPS's database is damaged."));
		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(configError)).toBe("HOPS's database is damaged."));
		expect(api.getConfig).toHaveBeenCalledTimes(1);
		configError.set(null);
	});

	// The admin's config is dropped the moment the session ends (forgetSignedInView): the toast must
	// follow the answer as it was before that, not the empty store after it.
	it.each([
		[true, 'from the gear'],
		[false, '/settings on your HOPS address']
	])('a signed-in admin whose session ends: signedOutButtons %s names %s', async (shown, words) => {
		const { config } = await import('./config');
		const handler = (api.setSessionExpiredHandler as unknown as ReturnType<typeof vi.fn>).mock.calls[0][0] as () => void;
		const info = vi.spyOn(toast, 'info');
		config.set({ format: 0, configRevision: '', dateStyle: 'named', timeZone: 'UTC', dashboards: [], signedOutButtons: shown } as never);
		isAuthenticated.set(true);
		mustChangePassword.set(false);
		handler();
		expect(info).toHaveBeenLastCalledWith(expect.stringContaining(words));
		info.mockRestore();
		config.set(null);
	});
});
