import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createRawSnippet } from 'svelte';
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
	getBackendVersion: vi.fn(async () => ({ version: 'test' }))
}));

import { goto } from '$app/navigation';
import { isAuthenticated, authChecked, mustChangePassword } from '$lib/stores/auth';
import { config, migrationFailure } from '$lib/stores/config';
import Layout from './+layout.svelte';
import type { Config } from '$lib/types';

const PANEL = 'Settings needs a bigger screen. Open HOPS on a tablet or computer to change things.';
const child = createRawSnippet(() => ({ render: () => '<p data-testid="settings-child">the page</p>' }));
const renderShell = () => render(Layout, { props: { children: child } });

const realMatchMedia = window.matchMedia;
function narrow(on: boolean) {
	window.matchMedia = ((query: string) => ({
		...realMatchMedia(query),
		matches: query === '(max-width: 480px)' ? on : false,
		addEventListener: () => {},
		removeEventListener: () => {}
	})) as typeof window.matchMedia;
}

beforeEach(() => {
	vi.clearAllMocks();
	config.set({ schemaVersion: 3, dashboards: [{ id: 'd', name: 'D', path: '/d', revision: 1, tabs: [] }] } as unknown as Config);
	migrationFailure.set(null);
	mustChangePassword.set(false);
	authChecked.set(true);
});
afterEach(() => {
	cleanup();
	window.matchMedia = realMatchMedia;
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
		});
	}

	it('Back to your dashboard goes to /', async () => {
		isAuthenticated.set(false);
		renderShell();
		await fireEvent.click(screen.getByRole('button', { name: 'Back to your dashboard' }));
		expect(goto).toHaveBeenCalledWith('/');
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
