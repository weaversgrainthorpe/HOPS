// Tasks 91 and 92: on a phone (480 px and narrower) the bar keeps the logo, status dot, title (the dashboard
// switcher, for everyone), Home/Away, Search and ☰: no gear, no sign in or out, no Edit and no Export, whatever
// the settings say. ☰ ("Menu") opens a menu with Text size, Theme, Help and About HOPS (signed in or not, as in
// the wider bar: Task 193). It copies the dashboard switcher's keys: Escape closes it and focus returns
// to ☰. Wider: no ☰, the bar is unchanged.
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
	format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
	signedOutView: true,
	dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
}));

import * as api from '$lib/utils/api';
import { config } from '$lib/stores/config';
import { isAuthenticated, mustChangePassword, authUnknown, authChecked } from '$lib/stores/auth';
import { editMode } from '$lib/stores/editMode';
import { resetEditSessionForTests } from '$lib/stores/editSession';
import { textSize } from '$lib/stores/textSize';
import { ABOUT_LABEL, ABOUT_LABEL_NEWER } from '$lib/stores/latestVersion';
import Navbar from './Navbar.svelte';
import type { Config } from '$lib/types';

function doc(): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }] }]
	} as unknown as Config;
}

const realMatchMedia = window.matchMedia;
/** What the fake screen answers: a narrow (480 px) screen, a finger pointer, an installed app. */
const screenIs = { phone: false, coarse: false, standalone: false };
const mediaListeners = new Set<() => void>();
function answers(query: string): boolean {
	if (query === '(max-width: 480px)') return screenIs.phone;
	if (query === '(max-width: 480px) and (pointer: coarse)') return screenIs.phone && screenIs.coarse;
	if (query === '(display-mode: standalone)') return screenIs.standalone;
	return false;
}
function installMedia() {
	window.matchMedia = ((query: string) => {
		const mql = {
			media: query,
			get matches() {
				return answers(query);
			},
			onchange: null,
			addEventListener: (_: string, fn: () => void) => mediaListeners.add(fn),
			removeEventListener: (_: string, fn: () => void) => mediaListeners.delete(fn),
			addListener: (fn: () => void) => mediaListeners.add(fn),
			removeListener: (fn: () => void) => mediaListeners.delete(fn),
			dispatchEvent: () => true
		};
		return mql as unknown as MediaQueryList;
	}) as typeof window.matchMedia;
}
/** The phone width query answers `phone` (and keeps answering it, live). */
function phoneWidth(phone: boolean) {
	screenIs.phone = phone;
	installMedia();
	for (const fn of [...mediaListeners]) fn();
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
	authChecked.set(true); // the page's first sign-in check has answered
	mustChangePassword.set(false);
	editMode.set(false);
	textSize.set('medium');
	latest.state = 'current';
	config.set(doc());
});
afterEach(() => {
	cleanup();
	window.matchMedia = realMatchMedia;
	Object.assign(screenIs, { phone: false, coarse: false, standalone: false });
	mediaListeners.clear();
	textSize.set('medium');
});

describe('Navbar on a phone: one ☰ menu', () => {
	beforeEach(() => phoneWidth(true));

	it('the bar holds Search and ☰; no gear, sign out, Edit, Export, Text size, Theme, Help or About', () => {
		isAuthenticated.set(true);
		editMode.set(false);
		render(Navbar, {});
		const bar = document.querySelector('.nav-right') as HTMLElement;
		expect(within(bar).getByRole('button', { name: 'Search' })).toBeTruthy();
		expect(within(bar).getByRole('button', { name: 'Menu' })).toBeTruthy();
		expect(within(bar).queryByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toBeNull();
		for (const name of ['Decrease text size', 'Increase text size', 'Theme settings', 'Enter edit mode', 'Exit edit mode', 'Help', 'About HOPS', 'Sign out', 'Export dashboards']) {
			expect(within(bar).queryByRole('button', { name }), name).toBeNull();
		}
		expect(menuBtn()!.getAttribute('aria-expanded')).toBe('false');
		expect(menuBtn()!.getAttribute('aria-haspopup')).toBe('menu');
		expect(menuBtn()!.getAttribute('title')).toBe('Menu');
	});

	it('signed out: no gear and no pencil, though the setting shows them to visitors', () => {
		config.set({ ...doc(), signedOutButtons: true } as Config);
		render(Navbar, {});
		expect(screen.queryByRole('link', { name: 'Settings' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		expect(screen.queryByRole('button', { name: /sign in/i })).toBeNull();
	});

	it('an installed app keeps no gear on a phone', () => {
		screenIs.standalone = true;
		installMedia();
		render(Navbar, {});
		expect(screen.queryByRole('link', { name: 'Settings' })).toBeNull();
	});

	it('edit mode on (before the screen turned narrow): still no Edit, Stop editing or Export in the bar', () => {
		isAuthenticated.set(true);
		editMode.set(true);
		render(Navbar, {});
		for (const name of ['Enter edit mode', 'Exit edit mode', 'Export dashboards']) expect(screen.queryByRole('button', { name }), name).toBeNull();
	});

	it('signed in: the menu holds exactly Text size, Theme, Help and About HOPS, in that order', async () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		const m = await openMenu();
		expect(menuBtn()!.getAttribute('aria-expanded')).toBe('true');
		expect(menuBtn()!.getAttribute('aria-controls')).toBe(m.id);
		expect(rows(m)).toEqual(['Text size', 'Theme', 'Help', 'About HOPS']);
		// Each row has its icon.
		for (const r of m.children) expect(r.querySelector('.switcher-mark'), r.textContent ?? '').not.toBeNull();
		// Focus goes to the first item (A-).
		expect(document.activeElement).toBe(within(m).getByRole('menuitem', { name: 'Decrease text size' }));
	});

	// Task 193 (owner 2026-11-27): "help and about should always be visible", signed in or not.
	it('signed out: the same Text size, Theme, Help and About HOPS as signed in', async () => {
		render(Navbar, {});
		const m = await openMenu();
		expect(rows(m)).toEqual(['Text size', 'Theme', 'Help', 'About HOPS']);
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
		expect(document.activeElement?.textContent).toContain('About HOPS');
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

	for (const [item, dialogName, signedIn] of [
		['Help', /Help|Keyboard/i, true],
		['About HOPS', /HOPS/, true],
		['Help', /Help|Keyboard/i, false],
		['About HOPS', /HOPS/, false]
	] as const) {
		it(`${item} from ☰ (${signedIn ? 'signed in' : 'signed out'}): closing its dialog returns focus to ☰`, async () => {
			isAuthenticated.set(signedIn);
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

	it('a newer HOPS while signed out: no dot on ☰, and the About row has its plain name and no dot', async () => {
		latest.state = 'newer';
		vi.mocked(api.getLatestVersion).mockClear();
		render(Navbar, {});
		await tick();
		await tick();
		expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).toBeNull();
		const m = await openMenu();
		const about = within(m).getByRole('menuitem', { name: ABOUT_LABEL });
		expect(about.querySelector('.menu-dot')).toBeNull();
		expect(within(m).queryByRole('menuitem', { name: ABOUT_LABEL_NEWER })).toBeNull();
		expect(api.getLatestVersion).not.toHaveBeenCalled();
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
});

// Task 193 (owner 2026-11-27): "When the bar runs out of room, a ☰ button appears and Help and About move into
// it, exactly as on phones." The bar measures as if it were short of room until Help and About have left it
// (the squeeze level that used to hide them): then ☰ is there, holding Help and About only; text size and
// theme stay in the bar.
describe('Navbar wider than a phone, short of room: Help and About move into ☰', () => {
	let restore: (() => void) | null = null;
	beforeEach(() => {
		phoneWidth(false);
		const sw = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollWidth');
		const cw = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientWidth');
		Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get() { return 600; } });
		Object.defineProperty(HTMLElement.prototype, 'scrollWidth', {
			configurable: true,
			get(this: HTMLElement) {
				// Short of room while Help or About is still a button in the bar.
				if (this.classList.contains('nav-content')) return this.querySelector('.help-btn, .about-btn') ? 700 : 600;
				return 0;
			}
		});
		restore = () => {
			if (sw) Object.defineProperty(HTMLElement.prototype, 'scrollWidth', sw);
			else delete (HTMLElement.prototype as unknown as Record<string, unknown>).scrollWidth;
			if (cw) Object.defineProperty(HTMLElement.prototype, 'clientWidth', cw);
			else delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientWidth;
		};
	});
	afterEach(() => restore?.());

	for (const signedIn of [false, true]) {
		it(`${signedIn ? 'signed in' : 'signed out'}: ☰ holds Help then About HOPS; text size and theme stay in the bar`, async () => {
			isAuthenticated.set(signedIn);
			render(Navbar, {});
			await waitFor(() => expect(menuBtn()).not.toBeNull());
			expect(document.querySelector('.help-btn')).toBeNull();
			expect(document.querySelector('.about-btn')).toBeNull();
			for (const name of ['Decrease text size', 'Increase text size', 'Theme settings']) {
				expect(screen.getByRole('button', { name }), name).toBeTruthy();
			}
			const m = await openMenu();
			expect(rows(m)).toEqual(['Help', 'About HOPS']);
			await fireEvent.click(within(m).getByRole('menuitem', { name: 'Help' }));
			await tick();
			expect(screen.getByRole('dialog', { name: /Help|Keyboard/i })).toBeTruthy();
		});
	}

	// Review F3: a refit steps through the levels where Help and About are buttons, so an open wide ☰ would be
	// drawn again with focus lost to the page. A refit closes it, and focus is on ☰.
	it('a refit with the wide ☰ open closes it, and focus is on ☰', async () => {
		render(Navbar, {});
		await waitFor(() => expect(menuBtn()).not.toBeNull());
		const m = await openMenu();
		within(m).getByRole('menuitem', { name: 'Help' }).focus();
		textSize.set('large'); // what the bar holds changed: fitBar runs again
		await waitFor(() => expect(menu()).toBeNull());
		await waitFor(() => expect(document.activeElement).toBe(menuBtn()));
	});

	it('a newer HOPS, signed in: the dot on ☰ and in the About row, as on a phone', async () => {
		latest.state = 'newer';
		isAuthenticated.set(true);
		render(Navbar, {});
		await waitFor(() => expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).not.toBeNull());
		const m = await openMenu();
		expect(within(m).getByRole('menuitem', { name: ABOUT_LABEL_NEWER }).querySelector('.menu-dot')).not.toBeNull();
	});

	it('a newer HOPS, signed out: no dot on ☰ or in the About row', async () => {
		latest.state = 'newer';
		render(Navbar, {});
		await waitFor(() => expect(menuBtn()).not.toBeNull());
		expect(menuBtn()!.querySelector('[data-testid="menu-newer-dot"]')).toBeNull();
		const m = await openMenu();
		expect(within(m).getByRole('menuitem', { name: ABOUT_LABEL }).querySelector('.menu-dot')).toBeNull();
	});
});

describe('Navbar wider than a phone: unchanged', () => {
	beforeEach(() => phoneWidth(false));

	it('signed out: no ☰; the text-size, theme, Help and About buttons are in the bar', () => {
		render(Navbar, {});
		expect(menuBtn()).toBeNull();
		for (const name of ['Decrease text size', 'Increase text size', 'Theme settings', 'Help', 'About HOPS']) {
			expect(screen.getByRole('button', { name }), name).toBeTruthy();
		}
	});

	it('no ☰; the text-size, theme, pencil, Help, About and Sign out buttons are in the bar', () => {
		isAuthenticated.set(true);
		render(Navbar, {});
		expect(menuBtn()).toBeNull();
		for (const name of ['Decrease text size', 'Increase text size', 'Theme settings', 'Enter edit mode', 'Help', 'About HOPS', 'Sign out']) {
			expect(screen.getByRole('button', { name }), name).toBeTruthy();
		}
	});
});

// The owner (Task 92): "the top bar is also sensitive to settings". On a phone the bar honours the dashboard's
// header (logo or left text, title or none) and Home/Away exactly as wider screens do.
function withDash(extra: Record<string, unknown>, children: unknown[] = []): Config {
	return {
		format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC',
		dashboards: [
			{ id: 'd', name: 'D', path: '/d', position: 0, adminOnly: false, revision: 3, ...extra, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: children }] },
			{ id: 'e', name: 'E', path: '/e', position: 0, adminOnly: false, revision: 1, tabs: [{ id: 't2', name: 'Two', stopsStatusChecks: false, items: [] }] }
		]
	} as unknown as Config;
}
const awayTile = { kind: 'link', id: 'a', name: 'A', placement: { x: 0, y: 0 }, link: { url: 'http://a.example.lan', awayUrl: 'https://a.example.invalid', statusCheck: false } };

describe('Navbar on a phone: the header settings and Home/Away', () => {
	beforeEach(() => phoneWidth(true));

	it('the logo shows by default; with the left part hidden it is not forced back', () => {
		render(Navbar, {});
		expect(document.querySelector('.navbar .logo')).not.toBeNull();
		cleanup();
		config.set(withDash({ header: { left: 'none' } }));
		render(Navbar, {});
		expect(document.querySelector('.navbar .logo')).toBeNull();
		expect(document.querySelector('.navbar .custom-text')).toBeNull();
	});

	it('the left text shows in the logo\'s place', () => {
		config.set(withDash({ header: { left: 'own', leftText: 'Our flat' } }));
		render(Navbar, {});
		expect(document.querySelector('.navbar .custom-text')?.textContent).toBe('Our flat');
		expect(document.querySelector('.navbar .logo')).toBeNull();
	});

	it('the custom title shows; with the title hidden nothing appears in its place, signed in or not', () => {
		config.set(withDash({ header: { title: 'own', titleText: 'Home lab' } }));
		render(Navbar, {});
		expect(document.querySelector('.navbar .center-title')?.textContent).toContain('Home lab');
		cleanup();
		config.set(withDash({ header: { title: 'none' } }));
		render(Navbar, {});
		expect((document.querySelector('.navbar .nav-center') as HTMLElement).children.length).toBe(0);
		cleanup();
		isAuthenticated.set(true);
		render(Navbar, {});
		expect((document.querySelector('.navbar .nav-center') as HTMLElement).children.length).toBe(0);
		expect(screen.queryByRole('button', { name: /switch dashboard/ })).toBeNull();
	});

	it('Home/Away shows exactly when the dashboard has a tile with an away address', () => {
		render(Navbar, {});
		expect(document.querySelector('.away-toggle')).toBeNull();
		cleanup();
		config.set(withDash({}, [awayTile]));
		render(Navbar, {});
		expect(document.querySelector('.away-toggle')).not.toBeNull();
	});
});

// The owner (Task 92): on a phone the title is the dashboard switcher for everyone; wider, for an admin only.
describe('the dashboard switcher by width', () => {
	it('a phone, signed out: the title is the switcher, listing every dashboard', async () => {
		phoneWidth(true);
		config.set(withDash({}));
		render(Navbar, {});
		const btn = screen.getByRole('button', { name: /D — switch dashboard/ });
		await fireEvent.click(btn);
		await tick();
		const list = screen.getByRole('menu', { name: 'Dashboards' });
		expect(within(list).getAllByRole('menuitem').map((el) => el.textContent?.trim())).toEqual(['D', 'E']);
	});

	it('wider, signed out: the title is the switcher too, as on a phone (owner 2026-11-23)', () => {
		phoneWidth(false);
		config.set(withDash({}));
		render(Navbar, {});
		expect(screen.getByRole('button', { name: /switch dashboard/ })).toBeInTheDocument();
		expect(document.querySelector('.navbar .center-title')?.textContent).toContain('D');
	});

	it('wider, signed out, title hidden: no switcher (only an admin gets the compact one)', () => {
		phoneWidth(false);
		config.set(withDash({ header: { title: 'none' } }));
		render(Navbar, {});
		expect(screen.queryByRole('button', { name: /switch dashboard/ })).toBeNull();
		expect(document.querySelector('.switcher-compact')).toBeNull();
	});

	it('a phone with the title hidden: no switcher, not even the compact one', () => {
		phoneWidth(true);
		config.set(withDash({ header: { title: 'none' } }));
		render(Navbar, {});
		expect(screen.queryByRole('button', { name: /switch dashboard/ })).toBeNull();
		expect(document.querySelector('.switcher-compact')).toBeNull();
	});
});

describe('the sign-in dialog never opens on a phone', () => {
	it('the pencil\'s sign-in, open on a wider window, closes when the window turns narrow, and stays closed after widening', async () => {
		phoneWidth(false);
		config.set({ ...doc(), signedOutButtons: true } as Config);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: 'Enter edit mode' }));
		await tick();
		expect(screen.getByRole('dialog')).toBeTruthy();
		phoneWidth(true);
		await tick();
		await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
		// And no way to open it there.
		expect(screen.queryByRole('button', { name: 'Enter edit mode' })).toBeNull();
		expect(screen.queryByRole('link', { name: /^Settings( \(you're signed in\))?$/ })).toBeNull();
		// Widening again doesn't bring it back.
		phoneWidth(false);
		await tick();
		await tick();
		expect(screen.queryByRole('dialog')).toBeNull();
		expect(screen.getByRole('button', { name: 'Enter edit mode' })).toBeTruthy();
	});
});

// Task 93: HOPS sends Admin only dashboards to a signed-in admin only. The switcher lists what it was sent; a
// copy held from before a sign-out is never listed to a viewer either. An admin sees the "Admin only" mark.
describe('the switcher and Admin only dashboards', () => {
	it('a phone, signed out: an Admin only dashboard is never listed', async () => {
		phoneWidth(true);
		config.set(withDash({}));
		// As if a copy from before signing out were still held: E is Admin only.
		const held = get(config)!;
		config.set({ ...held, dashboards: [held.dashboards[0], { ...held.dashboards[1], adminOnly: true }] } as Config);
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: /D — switch dashboard/ }));
		await tick();
		const list = screen.getByRole('menu', { name: 'Dashboards' });
		expect(within(list).getAllByRole('menuitem').map((el) => el.textContent?.trim())).toEqual(['D']);
		expect(list.querySelector('[data-admin-only]')).toBeNull();
	});

	it('signed in: every dashboard is listed, and the Admin only one carries the mark', async () => {
		phoneWidth(false);
		isAuthenticated.set(true);
		config.set(withDash({ adminOnly: true }));
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: /D — switch dashboard/ }));
		await tick();
		const items = within(screen.getByRole('menu', { name: 'Dashboards' })).getAllByRole('menuitem');
		expect(items.map((el) => el.querySelector('.switcher-name')?.textContent?.trim())).toEqual(['D', 'E']);
		expect(items[0].querySelector('.badge')?.textContent).toBe('Admin only');
		expect(items[1].querySelector('.badge')).toBeNull();
	});
});

// Fix round 2: a narrow screen is view only, as for a visitor: signed in there, no Admin only dashboard is listed.
describe('the switcher on a narrow screen, signed in', () => {
	it('leaves out the Admin only dashboard', async () => {
		phoneWidth(true);
		isAuthenticated.set(true);
		config.set(withDash({ adminOnly: true }));
		render(Navbar, {});
		await fireEvent.click(screen.getByRole('button', { name: /switch dashboard/ }));
		await tick();
		const list = screen.getByRole('menu', { name: 'Dashboards' });
		expect(within(list).getAllByRole('menuitem').map((el) => el.textContent?.trim())).toEqual(['E']);
	});
});

// Fix round 1: the Admin only mark on the current (accent) row is readable, WCAG AA 4.5:1, in every preset
// and mode: it is --on-accent text on the plain --accent-solid row (no tint under it).
describe('the Admin only mark on the current row', () => {
	it('uses the row text colour on the accent, with no tint, and that is >= 4.5:1 in every preset and mode', async () => {
		const { readFileSync } = await import('node:fs');
		const { THEME_PRESET_IDS, themeTokens, contrastRatio } = await import('$lib/stores/theme');
		const src = readFileSync(`${process.cwd()}/src/lib/components/Navbar.svelte`, 'utf8');
		const rule = src.match(/\.switcher-item\.active \.badge \{([^}]*)\}/)?.[1] ?? '';
		expect(rule).toMatch(/color:\s*var\(--on-accent\)/);
		expect(rule).toMatch(/background:\s*transparent/);
		for (const id of THEME_PRESET_IDS) {
			for (const mode of ['light', 'dark'] as const) {
				const t = themeTokens(id, mode)!;
				expect(contrastRatio(t['--on-accent'], t['--accent-solid']), `${id} ${mode}`).toBeGreaterThanOrEqual(4.5);
			}
		}
	});
});
