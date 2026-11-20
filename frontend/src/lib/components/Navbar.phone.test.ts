// Task 91: on a phone (480 px and narrower) the bar keeps the logo, status dot, title, Search, ☰ and the gear;
// ☰ ("Menu") opens a menu with Text size, Theme, Edit dashboard / Stop editing, Help, About HOPS and Sign out
// (Edit, Help, About and Sign out only when signed in, as in the wider bar). It copies the dashboard
// switcher's keys: Escape closes it and focus returns to ☰. Wider: no ☰, the bar is unchanged.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within, cleanup } from '@testing-library/svelte';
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
	schemaVersion: 3,
	signedOutView: true,
	dashboards: [{ id: 'd', name: 'D', path: '/d', revision: 3, tabs: [{ id: 't1', name: 'One', root: { columns: 24, children: [] } }] }]
}));

import * as api from '$lib/utils/api';
import { config } from '$lib/stores/config';
import { isAuthenticated, mustChangePassword, authUnknown } from '$lib/stores/auth';
import { editMode } from '$lib/stores/editMode';
import { resetEditSessionForTests } from '$lib/stores/editSession';
import { textSize } from '$lib/stores/textSize';
import { ABOUT_LABEL, ABOUT_LABEL_NEWER } from '$lib/stores/latestVersion';
import Navbar from './Navbar.svelte';
import type { Config } from '$lib/types';

function doc(): Config {
	return {
		schemaVersion: 3,
		dashboards: [{ id: 'd', name: 'D', path: '/d', revision: 3, tabs: [{ id: 't1', name: 'One', root: { columns: 24, children: [] } }] }]
	} as unknown as Config;
}

const realMatchMedia = window.matchMedia;
/** The phone width query answers `phone`. */
function phoneWidth(phone: boolean) {
	window.matchMedia = ((query: string) => ({
		...realMatchMedia(query),
		matches: query === '(max-width: 480px)' ? phone : false
	})) as typeof window.matchMedia;
}

const menuBtn = () => screen.queryByRole('button', { name: 'Menu' });
const menu = () => screen.queryByRole('menu', { name: 'Menu' });
async function openMenu() {
	await fireEvent.click(menuBtn()!);
	await tick();
	return menu()!;
}
/** The menu's rows in order: the Text size group, then each item's name. */
function rows(m: HTMLElement) {
	return [...m.children].map((el) =>
		el.getAttribute('role') === 'group' ? 'Text size' : (el.querySelector('.switcher-name')?.textContent ?? '').trim()
	);
}

beforeEach(() => {
	config.set(null);
	resetEditSessionForTests();
	isAuthenticated.set(false);
	authUnknown.set(false);
	mustChangePassword.set(false);
	editMode.set(false);
	textSize.set('medium');
	latest.state = 'current';
	config.set(doc());
});
afterEach(() => {
	cleanup();
	window.matchMedia = realMatchMedia;
	textSize.set('medium');
});

describe('Navbar on a phone: one ☰ menu', () => {
	beforeEach(() => phoneWidth(true));

	it('the bar holds Search, ☰ and the gear; Text size, Theme, Edit, Help, About and Sign out are not in it', () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		const bar = document.querySelector('.nav-right') as HTMLElement;
		expect(within(bar).getByRole('button', { name: 'Search' })).toBeTruthy();
		expect(within(bar).getByRole('button', { name: 'Menu' })).toBeTruthy();
		expect(within(bar).getByRole('link', { name: 'Settings' })).toBeTruthy();
		for (const name of ['Decrease text size', 'Increase text size', 'Theme settings', 'Enter edit mode', 'Help', 'About HOPS', 'Sign out', 'Export dashboards']) {
			expect(within(bar).queryByRole('button', { name }), name).toBeNull();
		}
		expect(menuBtn()!.getAttribute('aria-expanded')).toBe('false');
		expect(menuBtn()!.getAttribute('aria-haspopup')).toBe('menu');
		expect(menuBtn()!.getAttribute('title')).toBe('Menu');
	});

	it('signed in: the menu holds Text size, Theme, Edit dashboard, Help, About HOPS and Sign out, in that order', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		const m = await openMenu();
		expect(menuBtn()!.getAttribute('aria-expanded')).toBe('true');
		expect(menuBtn()!.getAttribute('aria-controls')).toBe(m.id);
		expect(rows(m)).toEqual(['Text size', 'Theme', 'Edit dashboard', 'Help', 'About HOPS', 'Sign out']);
		// Each row has its icon.
		for (const r of m.children) expect(r.querySelector('.switcher-mark'), r.textContent ?? '').not.toBeNull();
		// Focus goes to the first item (A-).
		expect(document.activeElement).toBe(within(m).getByRole('menuitem', { name: 'Decrease text size' }));
	});

	it('signed out: only Text size and Theme (no Edit, Help, About or Sign out)', async () => {
		render(Navbar, {});
		const m = await openMenu();
		expect(rows(m)).toEqual(['Text size', 'Theme']);
		expect(within(m).queryByRole('menuitem', { name: 'Sign out' })).toBeNull();
		expect(within(m).queryByRole('menuitem', { name: /Edit dashboard/ })).toBeNull();
	});

	it('Escape closes it and focus returns to ☰; a press outside closes it too', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		const m = await openMenu();
		await fireEvent.keyDown(within(m).getByRole('menuitem', { name: 'Decrease text size' }), { key: 'Escape' });
		await tick();
		expect(menu()).toBeNull();
		expect(document.activeElement).toBe(menuBtn());
		expect(menuBtn()!.getAttribute('aria-expanded')).toBe('false');
		await openMenu();
		await fireEvent.pointerDown(document.body);
		await tick();
		expect(menu()).toBeNull();
	});

	it('the arrow keys move through the items (wrapping); ArrowUp on ☰ opens it on the last', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await fireEvent.keyDown(menuBtn()!, { key: 'ArrowUp' });
		await tick();
		const m = menu()!;
		expect(document.activeElement?.textContent).toContain('Sign out');
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(document.activeElement).toBe(within(m).getByRole('menuitem', { name: 'Decrease text size' }));
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(document.activeElement).toBe(within(m).getByRole('menuitem', { name: 'Increase text size' }));
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toContain('Theme');
	});

	it('Text size works from it, and the menu stays open between presses', async () => {
		render(Navbar, {});
		const m = await openMenu();
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Increase text size' }));
		await tick();
		expect(get(textSize)).toBe('large');
		expect(menu()).not.toBeNull();
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Decrease text size' }));
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Decrease text size' }));
		await tick();
		expect(get(textSize)).toBe('small');
		expect(menu()).not.toBeNull();
		expect(within(m).getByRole('group').getAttribute('aria-label')).toBe('Text size: Small');
	});

	it('Theme opens Theme settings and closes the menu; closing the dialog returns focus to ☰', async () => {
		render(Navbar, {});
		const m = await openMenu();
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Theme' }));
		await tick();
		expect(menu()).toBeNull();
		const dlg = screen.getByRole('dialog');
		await fireEvent.keyDown(dlg, { key: 'Escape' });
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		expect(document.activeElement).toBe(menuBtn());
	});

	for (const [item, dialogName] of [['Help', /Help|Keyboard/i], ['About HOPS', /HOPS/]] as const) {
		it(`${item} from ☰: closing its dialog returns focus to ☰`, async () => {
			isAuthenticated.set(true);
			render(Navbar, {});
			const m = await openMenu();
			await fireEvent.click(within(m).getByRole('menuitem', { name: item }));
			await tick();
			const dlg = screen.getByRole('dialog', { name: dialogName });
			await fireEvent.keyDown(dlg, { key: 'Escape' });
			await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
			expect(document.activeElement).toBe(menuBtn());
		});
	}

	it('at the end of the text-size range, focus moves from the button that turns off to the other one', async () => {
		textSize.set('large'); // one step below the largest
		render(Navbar, {});
		const m = await openMenu();
		const upBtn = within(m).getByRole('menuitem', { name: 'Increase text size' }) as HTMLButtonElement;
		const downBtn = within(m).getByRole('menuitem', { name: 'Decrease text size' }) as HTMLButtonElement;
		upBtn.focus();
		await fireEvent.click(upBtn);
		await tick();
		await tick();
		expect(upBtn.disabled).toBe(true);
		expect(document.activeElement).toBe(downBtn);
		// And at the bottom: from one step above the smallest.
		textSize.set('small');
		await tick();
		downBtn.focus();
		await fireEvent.click(downBtn);
		await tick();
		await tick();
		expect(downBtn.disabled).toBe(true);
		expect(document.activeElement).toBe(upBtn);
		expect(menu()).not.toBeNull();
	});

	it('a newer HOPS: a dot on ☰, and the About row has its dot and the newer label', async () => {
		latest.state = 'newer';
		isAuthenticated.set(true);
		render(Navbar, {});
		await waitFor(() => expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).not.toBeNull());
		const m = await openMenu();
		const about = within(m).getByRole('menuitem', { name: ABOUT_LABEL_NEWER });
		expect(about.querySelector('.menu-dot')).not.toBeNull();
		expect(about.textContent).toContain(ABOUT_LABEL);
	});

	it('a newer HOPS while signed out: no dot on ☰ (and no About row)', async () => {
		latest.state = 'newer';
		render(Navbar, {});
		await tick();
		await tick();
		expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).toBeNull();
		const m = await openMenu();
		expect(within(m).queryByRole('menuitem', { name: /About HOPS/ })).toBeNull();
	});

	it('no newer HOPS: no dot on ☰ or in the About row', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		await waitFor(() => expect(api.getLatestVersion).toHaveBeenCalled());
		await tick();
		await tick();
		expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).toBeNull();
		const m = await openMenu();
		const about = within(m).getByRole('menuitem', { name: ABOUT_LABEL });
		expect(about.querySelector('.menu-dot')).toBeNull();
	});

	it('Edit dashboard starts editing; then it reads Stop editing', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		let m = await openMenu();
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Edit dashboard' }));
		await waitFor(() => expect(get(editMode)).toBe(true));
		expect(menu()).toBeNull();
		m = await openMenu();
		expect(within(m).getByRole('menuitem', { name: 'Stop editing' })).toBeTruthy();
	});

	it('Sign out signs out from the menu', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		const m = await openMenu();
		await fireEvent.click(within(m).getByRole('menuitem', { name: 'Sign out' }));
		await waitFor(() => expect(api.logout).toHaveBeenCalled());
		expect(menu()).toBeNull();
	});
});

describe('Navbar wider than a phone: unchanged', () => {
	beforeEach(() => phoneWidth(false));

	it('no ☰; the text-size, theme, pencil, Help, About and Sign out buttons are in the bar', () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(menuBtn()).toBeNull();
		for (const name of ['Decrease text size', 'Increase text size', 'Theme settings', 'Enter edit mode', 'Help', 'About HOPS', 'Sign out']) {
			expect(screen.getByRole('button', { name }), name).toBeTruthy();
		}
	});
});
