import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, screen, cleanup } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

// Task 92: a narrow screen (480 px and narrower) shows dashboards only.
//  - A touch phone (narrow and a finger pointer) with a session is signed out through the logout call, and
//    says so once; a failed sign-out says so plainly, and the admin controls hide anyway.
//  - A narrow window on a computer (not touch) is never signed out: edit mode ends, as Stop editing ends it.
//  - Editing can't start on a narrow screen, and the edit toolbar never shows there.
vi.mock('$app/stores', async () => {
	const { writable } = await import('svelte/store');
	const page = writable({ url: new URL('http://localhost/home'), params: { dashboard: 'home' }, route: { id: '/[dashboard]' }, status: 200, error: null, data: {}, form: undefined });
	return { page, navigating: writable(null), updated: writable(false) };
});
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	logout: vi.fn(async () => {})
}));

import * as api from '$lib/utils/api';
import { initNarrowScreenWatcher } from './narrowScreen';
import { isAuthenticated, PHONE_SIGNED_OUT_TEXT } from './auth';
import { editMode, enableEditMode } from './editMode';
import { begin, resetEditSessionForTests } from './editSession';
import { config } from './config';
import { toast } from './toast';
import Dashboard from '$lib/components/Dashboard.svelte';
import type { Config } from '$lib/types';
import type { LayoutDashboard } from '$lib/types/layout';

const logoutMock = api.logout as unknown as ReturnType<typeof vi.fn>;
const flush = async () => {
	for (let i = 0; i < 5; i++) {
		await tick();
		await new Promise((r) => setTimeout(r, 0));
	}
};

// A screen that can change while the page is open (a phone turned upright, a window dragged narrow).
const screenIs = { narrow: false, coarse: false };
const listeners = new Set<() => void>();
const realMatchMedia = window.matchMedia;
function installMedia() {
	window.matchMedia = ((query: string) =>
		({
			media: query,
			get matches() {
				if (query === '(max-width: 480px)') return screenIs.narrow;
				if (query === '(max-width: 480px) and (pointer: coarse)') return screenIs.narrow && screenIs.coarse;
				return false;
			},
			addEventListener: (_: string, fn: () => void) => listeners.add(fn),
			removeEventListener: (_: string, fn: () => void) => listeners.delete(fn)
		}) as unknown as MediaQueryList) as typeof window.matchMedia;
}
function setScreen(narrow: boolean, coarse: boolean) {
	Object.assign(screenIs, { narrow, coarse });
	for (const fn of [...listeners]) fn();
}

const dash: LayoutDashboard = {
	id: 'd1', name: 'Home', path: '/home', revision: 1,
	tabs: [{ id: 't1', name: 'Main', root: { columns: 48, children: [] } }]
};

let stop: () => void = () => {};
beforeEach(() => {
	vi.clearAllMocks();
	logoutMock.mockImplementation(async () => {});
	resetEditSessionForTests();
	toast.clear();
	Object.assign(screenIs, { narrow: false, coarse: false });
	listeners.clear();
	installMedia();
	editMode.set(false);
	isAuthenticated.set(false);
	config.set({ schemaVersion: 3, dashboards: [dash] } as Config);
});
afterEach(() => {
	stop();
	cleanup();
	window.matchMedia = realMatchMedia;
	editMode.set(false);
	isAuthenticated.set(false);
	toast.clear();
});

const messages = () => get(toast).map((t) => `${t.type}: ${t.message}`);

describe('a touch phone is signed out', () => {
	it('at load: logout is called and the message shows once', async () => {
		setScreen(true, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(logoutMock).toHaveBeenCalledTimes(1);
		expect(get(isAuthenticated)).toBe(false);
		// Other changes afterwards bring no second sign-out or message.
		editMode.set(false);
		setScreen(true, true);
		await flush();
		expect(logoutMock).toHaveBeenCalledTimes(1);
		expect(messages().filter((m) => m === `info: ${PHONE_SIGNED_OUT_TEXT}`)).toHaveLength(1);
		expect(PHONE_SIGNED_OUT_TEXT).toBe("You've been signed out. On a phone, HOPS shows your dashboards. To change things, use a tablet or computer.");
	});

	it('when it becomes one (turned upright): signed out then', async () => {
		setScreen(false, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(logoutMock).not.toHaveBeenCalled();
		setScreen(true, true);
		await flush();
		expect(logoutMock).toHaveBeenCalledTimes(1);
		expect(get(isAuthenticated)).toBe(false);
	});

	it('a failed sign-out says so plainly, and the admin controls hide anyway', async () => {
		logoutMock.mockRejectedValue(new Error('HOPS answered with an error'));
		setScreen(true, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(messages()).toContain("error: Couldn't sign this phone out: HOPS answered with an error.");
		expect(messages()).not.toContain(`info: ${PHONE_SIGNED_OUT_TEXT}`);
		expect(get(isAuthenticated)).toBe(false);
	});

	it('editing on a touch phone: signed out, edit mode ends, nothing is asked', async () => {
		setScreen(false, true);
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		stop = initNarrowScreenWatcher();
		setScreen(true, true);
		await flush();
		expect(logoutMock).toHaveBeenCalledTimes(1);
		expect(get(editMode)).toBe(false);
	});
});

describe('a narrow window on a computer (not touch)', () => {
	it('is never signed out', async () => {
		setScreen(true, false);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(logoutMock).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(true);
		expect(messages()).toEqual([]);
	});

	it('turning narrow leaves edit mode (as Stop editing does); widening again lets the admin edit', async () => {
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(get(editMode)).toBe(true);
		setScreen(true, false);
		await flush();
		expect(get(editMode)).toBe(false);
		expect(get(isAuthenticated)).toBe(true);
		// Narrow, editing can't start.
		expect(await enableEditMode()).toBe(false);
		expect(get(editMode)).toBe(false);
		setScreen(false, false);
		await flush();
		expect(await enableEditMode()).toBe(true);
		expect(get(editMode)).toBe(true);
	});
});

describe('the edit toolbar', () => {
	class FakeRO {
		observe() {}
		unobserve() {}
		disconnect() {}
	}
	beforeEach(() => vi.stubGlobal('ResizeObserver', FakeRO));
	afterEach(() => vi.unstubAllGlobals());

	it('shows while editing on a wider screen, and is absent on a narrow one', async () => {
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		render(Dashboard, { dashboard: dash });
		await tick();
		expect(screen.getByRole('toolbar', { name: 'Editing' })).toBeTruthy();
		setScreen(true, false);
		await tick();
		expect(screen.queryByRole('toolbar', { name: 'Editing' })).toBeNull();
	});
});
