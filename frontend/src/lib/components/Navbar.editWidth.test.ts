// Task 109 (owner ruling 2026-11-21): editing and Settings need a window at least 720 px wide.
//  - 480 px and narrower: unchanged from Task 92 (☰, no pencil, no gear).
//  - 481–719 px, signed in: no pencil and no gear; in the pencil's place a quiet disabled control whose name
//    (hover and screen reader) is "To edit or open Settings, make this window at least 720 px wide."; Help,
//    About and Sign out stay. A click or tap on it shows the same words as a short message (fix round 1). Signed out, the pencil stays as the way to sign in.
//  - 720 px and wider: as before.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, within, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/d'), params: { dashboard: 'd' }, route: { id: '/[dashboard]' } });
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn() }));
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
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

import { config } from '#lib/stores/config.ts';
import { isAuthenticated, mustChangePassword, authUnknown, authChecked } from '#lib/stores/auth.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { textSize } from '#lib/stores/textSize.ts';
import { toast } from '#lib/stores/toast.ts';
import Navbar from './Navbar.svelte';
import type { Config } from '#lib/types/index.ts';

function doc(): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
	} as unknown as Config;
}

const realMatchMedia = window.matchMedia;
const TEXT = 'To edit or open Settings, make this window at least 720 px wide.';
let widthPx = 1000;
const mediaListeners = new Set<() => void>();
function answers(query: string): boolean {
	const m = /^\(max-width: (\d+)px\)$/.exec(query);
	return m ? widthPx <= Number(m[1]) : false;
}
function setWidth(px: number) {
	widthPx = px;
	window.matchMedia = ((query: string) =>
		({
			media: query,
			get matches() {
				return answers(query);
			},
			addEventListener: (_: string, fn: () => void) => mediaListeners.add(fn),
			removeEventListener: (_: string, fn: () => void) => mediaListeners.delete(fn)
		}) as unknown as MediaQueryList) as typeof window.matchMedia;
	for (const fn of [...mediaListeners]) fn();
}

beforeEach(() => {
	toast.clear();
	config.set(null);
	resetEditSessionForTests();
	isAuthenticated.set(false);
	authUnknown.set(false);
	authChecked.set(true); // the page's first sign-in check has answered
	mustChangePassword.set(false);
	editMode.set(false);
	textSize.set('medium');
	latest.state = 'current';
	config.set(doc());
});
afterEach(() => {
	cleanup();
	toast.clear();
	window.matchMedia = realMatchMedia;
	mediaListeners.clear();
});

const bar = () => document.querySelector('.nav-right') as HTMLElement;
const note = () => screen.queryByTestId('edit-too-narrow');

describe('600 px, signed in', () => {
	beforeEach(() => setWidth(600));

	it('no pencil and no Settings link; the note in their place, with the words for hover and screen readers', () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(within(bar()).queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		expect(within(bar()).queryByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toBeNull();
		const n = within(bar()).getByRole('button', { name: TEXT });
		expect(n).toBe(note());
		expect(n.getAttribute('title')).toBe(TEXT);
		expect(n.getAttribute('aria-disabled')).toBe('true');
		// Reachable by keyboard (aria-disabled, never disabled).
		expect((n as HTMLButtonElement).disabled).toBe(false);
		for (const name of ['Help', 'About HOPS', 'Sign out', 'Theme settings', 'Decrease text size']) {
			expect(within(bar()).getByRole('button', { name }), name).toBeTruthy();
		}
		expect(within(bar()).queryByRole('button', { name: 'Menu' })).toBeNull();
	});

	it('a click on the note shows its words as a short message, once at a time; no edit mode, no dialog', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await fireEvent.click(note()!);
		await tick();
		expect(get(toast).map((t) => `${t.type}: ${t.message}`)).toEqual([`info: ${TEXT}`]);
		// A second press while it shows adds no second copy.
		await fireEvent.click(note()!);
		await tick();
		expect(get(toast)).toHaveLength(1);
		expect(get(editMode)).toBe(false);
		expect(screen.queryByRole('dialog')).toBeNull();
	});

	it('edit mode kept on (Keep editing as the window narrowed): no Stop editing or Export, the note shows', () => {
		isAuthenticated.set(true);
		editMode.set(true);
		render(Navbar, {});
		expect(within(bar()).queryByRole('button', { name: 'Exit edit mode' })).toBeNull();
		expect(within(bar()).queryByRole('button', { name: 'Export dashboards' })).toBeNull();
		expect(note()).toBeTruthy();
	});

	it('Admin only dashboards are listed in the switcher', async () => {
		isAuthenticated.set(true);
		const d = doc();
		config.set({ ...d, dashboards: [d.dashboards[0], { id: 'e', name: 'E', path: '/e', position: 0, revision: 1, adminOnly: true, tabs: [] }] } as unknown as Config);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: /switch dashboard/ }));
		await tick();
		const items = within(screen.getByRole('menu', { name: 'Dashboards' })).getAllByRole('menuitem');
		expect(items.map((el) => el.querySelector('.switcher-name')?.textContent?.trim())).toEqual(['D', 'E']);
	});
});

describe('600 px, signed out', () => {
	it('Sign in is still offered (the pencil, named Sign in); no gear, no note', async () => {
		setWidth(600);
		render(Navbar, {});
		expect(within(bar()).queryByRole('link', { name: 'Settings' })).toBeNull();
		expect(note()).toBeNull();
		await fireEvent.click(within(bar()).getByRole('button', { name: 'Sign in' }));
		await tick();
		expect(screen.getByRole('dialog', { name: 'Sign in' })).toBeTruthy();
	});
});

describe('800 px: as before', () => {
	it('signed in: the pencil and the Settings link, no note', () => {
		setWidth(800);
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(within(bar()).getByRole('button', { name: 'Enter edit mode' })).toBeTruthy();
		expect(within(bar()).getByRole('link', { name: "Settings (you're signed in)" })).toBeTruthy();
		expect(note()).toBeNull();
	});

	it('turning from 800 to 600 px swaps the pencil for the note; widening again brings it back', async () => {
		setWidth(800);
		isAuthenticated.set(true);
		render(Navbar, {});
		setWidth(600);
		await tick();
		expect(note()).toBeTruthy();
		expect(within(bar()).queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		setWidth(800);
		await tick();
		expect(note()).toBeNull();
		expect(within(bar()).getByRole('button', { name: 'Enter edit mode' })).toBeTruthy();
	});
});

describe('400 px: unchanged from Task 92', () => {
	it('☰, no pencil, no gear, no note', () => {
		setWidth(400);
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(within(bar()).getByRole('button', { name: 'Menu' })).toBeTruthy();
		expect(within(bar()).queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		expect(within(bar()).queryByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toBeNull();
		expect(note()).toBeNull();
	});
});

describe('Add to HOPS has no dashboard to edit (A28-3)', () => {
	const at = (path: string, dashboard?: string) =>
		setPage({ url: new URL(`http://localhost${path}`), params: dashboard ? { dashboard } : {}, route: { id: dashboard ? '/[dashboard]' : path } });
	beforeEach(() => at('/add'));
	afterEach(() => at('/d', 'd'));

	it('no pencil there, signed in or not; the dashboards and Settings stay', () => {
		setWidth(1000);
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(within(bar()).queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		expect(screen.getByRole('button', { name: /switch dashboard/ })).toBeTruthy();
		expect(within(bar()).getByRole('link', { name: "Settings (you're signed in)" })).toBeTruthy();
		cleanup();
		isAuthenticated.set(false);
		render(Navbar, {});
		expect(within(bar()).queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
	});

	it('an edit left open behind that page keeps the pencil, the way out of edit mode', () => {
		setWidth(1000);
		isAuthenticated.set(true);
		editMode.set(true);
		render(Navbar, {});
		expect(within(bar()).getByRole('button', { name: 'Exit edit mode' })).toBeTruthy();
	});

	it('too narrow to edit: the page says so itself, so the bar has no note', () => {
		setWidth(600);
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(note()).toBeNull();
	});
});
