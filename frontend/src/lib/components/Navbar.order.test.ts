// Task 125: the top bar's right side reads Search, Text down, Text up, Theme, Export, Help, About, Edit, Settings, Sign out
// (each only where it shows); Edit sits with Settings, and keyboard Tab order follows the same order.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within, cleanup, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

vi.mock('$app/stores', async () => {
	const { readable, writable } = await import('svelte/store');
	return {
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
	logout: vi.fn(async () => {}),
	// What HOPS last heard from GitHub (the About dot): 'current' unless a test says 'newer'.
	getLatestVersion: vi.fn(async () => ({ state: latest.state, latest: '9.9.9', url: 'https://example.invalid/release' })),
	getConfig: vi.fn(async () => signedOutDoc()),
	getConfigFor: vi.fn(async () => ({ config: signedOutDoc(), configRevision: '' }))
}));
const latest = vi.hoisted(() => ({ state: 'current' as 'current' | 'newer' }));
const signedOutDoc = vi.hoisted(() => () => ({
	format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
	signedOutView: true,
	dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
}));

import { config } from '$lib/stores/config';
import { isAuthenticated, mustChangePassword, authUnknown } from '$lib/stores/auth';
import { editMode } from '$lib/stores/editMode';
import { resetEditSessionForTests } from '$lib/stores/editSession';
import { textSize } from '$lib/stores/textSize';
import { toast } from '$lib/stores/toast';
import { page } from '$app/stores';
import Navbar from './Navbar.svelte';
import type { Config } from '$lib/types';

function doc(): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
	} as unknown as Config;
}


const realMatchMedia = window.matchMedia;
let widthPx = 1000;
function setWidth(px: number) {
	widthPx = px;
	window.matchMedia = ((query: string) => {
		const m = /^\(max-width: (\d+)px\)$/.exec(query);
		return { media: query, matches: m ? widthPx <= Number(m[1]) : false, addEventListener() {}, removeEventListener() {} };
	}) as unknown as typeof window.matchMedia;
}
const dashPage = { url: new URL('http://localhost/d'), params: { dashboard: 'd' }, route: { id: '/[dashboard]' }, status: 200, error: null, data: {}, form: undefined };

beforeEach(() => {
	config.set(null);
	resetEditSessionForTests();
	isAuthenticated.set(true);
	authUnknown.set(false);
	mustChangePassword.set(false);
	editMode.set(false);
	textSize.set('medium');
	latest.state = 'current';
	config.set(doc());
	(page as any).set(dashPage);
	setWidth(1000);
});
afterEach(() => {
	cleanup();
	window.matchMedia = realMatchMedia;
});

// The bar's controls in document (= Tab) order, as their names.
function names(): string[] {
	const bar = document.querySelector('.nav-right') as HTMLElement;
	return [...bar.querySelectorAll('button, a')]
		.map((e) => e.getAttribute('aria-label') ?? '');
}
const after = (list: string[], from: string) => list.slice(list.indexOf(from));

describe('top bar order (Task 125)', () => {
	it('signed in on a dashboard, editing: Export, Help, About, Edit, Settings, Sign out', () => {
		editMode.set(true);
		render(Navbar, {});
		const n = names();
		expect(after(n, 'Decrease text size')).toEqual([
			'Decrease text size', 'Increase text size', 'Theme settings', 'Export dashboards', 'Help', 'About HOPS', 'Exit edit mode', "Settings (you're signed in)", 'Sign out'
		]);
	});

	it('signed in on a dashboard, not editing: the pencil sits between About and Settings', () => {
		render(Navbar, {});
		expect(after(names(), 'Theme settings')).toEqual(['Theme settings', 'Help', 'About HOPS', 'Enter edit mode', "Settings (you're signed in)", 'Sign out']);
	});

	it('on a Settings page: no pencil; Help, About, Settings, Sign out in order', () => {
		(page as any).set({ ...dashPage, url: new URL('http://localhost/settings'), params: {}, route: { id: '/settings' } });
		render(Navbar, {});
		expect(after(names(), 'Theme settings')).toEqual(['Theme settings', 'Help', 'About HOPS', "Settings (you're signed in)", 'Sign out']);
	});

	it('view-only width (600 px): the dimmed pencil also follows About, before Sign out', () => {
		setWidth(600);
		render(Navbar, {});
		const n = names();
		const tooNarrow = 'To edit or open Settings, make this window at least 720 px wide.';
		expect(after(n, 'Theme settings')).toEqual(['Theme settings', 'Help', 'About HOPS', tooNarrow, 'Sign out']);
	});

	// Task 193 (owner 2026-11-27): "help and about should always be visible", signed in or not, in the same
	// places as signed in: …Theme, Help, About, then the pencil (here the way to sign in).
	it('signed out on a dashboard: Help and About follow Theme, before the pencil', async () => {
		isAuthenticated.set(false);
		render(Navbar, {});
		// Signing out drops the admin's config; the buttons come back with the signed-out view's answer.
		await waitFor(() => expect(get(config)?.signedOutView).toBe(true));
		await tick();
		const n = after(names(), 'Theme settings');
		expect(n.slice(0, 4)).toEqual(['Theme settings', 'Help', 'About HOPS', 'Enter edit mode']);
	});

	it('signed out at a view-only width (600 px): Help and About are in the bar, before Sign in', async () => {
		isAuthenticated.set(false);
		setWidth(600);
		render(Navbar, {});
		await waitFor(() => expect(get(config)?.signedOutView).toBe(true));
		await tick();
		const n = after(names(), 'Theme settings');
		expect(n.slice(0, 4)).toEqual(['Theme settings', 'Help', 'About HOPS', 'Sign in']);
	});

	it('signed out on a Settings page (its sign-in): Help and About are there too', () => {
		isAuthenticated.set(false);
		(page as any).set({ ...dashPage, url: new URL('http://localhost/settings'), params: {}, route: { id: '/settings' } });
		render(Navbar, {});
		expect(after(names(), 'Theme settings').slice(0, 3)).toEqual(['Theme settings', 'Help', 'About HOPS']);
	});

	it('signed out with the edit and Settings buttons hidden for visitors: Help and About still show', () => {
		isAuthenticated.set(false);
		config.set({ ...doc(), signedOutButtons: false } as unknown as Config);
		render(Navbar, {});
		const n = names();
		expect(n).toContain('Help');
		expect(n).toContain('About HOPS');
	});
});
