import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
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
	logout: vi.fn(async () => {}),
	saveDashboardV3: vi.fn()
}));

import * as api from '$lib/utils/api';
import { initNarrowScreenWatcher } from './narrowScreen';
import { isAuthenticated, PHONE_SIGNED_OUT_TEXT } from './auth';
import { editMode, enableEditMode } from './editMode';
import { begin, apply, dirty, parkedDraft, resetEditSessionForTests } from './editSession';
import { confirmModalState, closeConfirmModal } from './confirmModal';
import { updateNode } from '$lib/editor/treeOps';
import type { TreeItem } from '$lib/types/layout';
import { config, layoutStale } from './config';
import { showsAdminOnly } from './viewerVisible';
import { EDIT_QUERY } from './phoneScreen';
import { toast } from './toast';
import Dashboard from '$lib/components/Dashboard.svelte';
import type { Config } from '$lib/types';
import { LAYOUT_VERSION } from '$lib/layout/geometry';
import type { TreeDashboard } from '$lib/types/layout';

const logoutMock = api.logout as unknown as ReturnType<typeof vi.fn>;
const SIGNED_OUT = /signed out/i;
const signedOutToasts = () => get(toast).filter((t) => SIGNED_OUT.test(t.message));
/** Unsaved changes in the draft: the tile renamed. */
const makeDirty = () => apply('rename', (d) => updateNode(d, 'x', { name: 'mine' } as Partial<TreeItem>));
const flush = async () => {
	for (let i = 0; i < 5; i++) {
		await tick();
		await new Promise((r) => setTimeout(r, 0));
	}
};

// A screen that can change while the page is open (a phone turned upright, a window dragged narrow).
const screenIs = { narrow: false, coarse: false, tooNarrowToEdit: false };
const listeners = new Set<() => void>();
const realMatchMedia = window.matchMedia;
function installMedia() {
	window.matchMedia = ((query: string) =>
		({
			media: query,
			get matches() {
				if (query === '(max-width: 480px)') return screenIs.narrow;
				if (query === '(max-width: 480px) and (pointer: coarse)') return screenIs.narrow && screenIs.coarse;
				if (query === '(max-width: 719px)') return screenIs.tooNarrowToEdit;
				return false;
			},
			addEventListener: (_: string, fn: () => void) => listeners.add(fn),
			removeEventListener: (_: string, fn: () => void) => listeners.delete(fn)
		}) as unknown as MediaQueryList) as typeof window.matchMedia;
}
function setScreen(narrow: boolean, coarse: boolean) {
	Object.assign(screenIs, { narrow, coarse, tooNarrowToEdit: narrow });
	for (const fn of [...listeners]) fn();
}
/** A window `px` wide (Task 109): the phone query is 480 px and narrower, the editing one 719 px and narrower. */
function setWidth(px: number, coarse = false) {
	Object.assign(screenIs, { narrow: px <= 480, coarse, tooNarrowToEdit: px <= 719 });
	for (const fn of [...listeners]) fn();
}

const dash: TreeDashboard = { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
	id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1,
	tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
		{ kind: 'link', id: 'x', name: 'X', link: { url: 'http://x.example.lan', statusCheck: false }, placement: { x: 0, y: 0, w: 4, h: 4 } } as unknown as TreeItem
	] }]
};

let stop: () => void = () => {};
beforeEach(() => {
	vi.clearAllMocks();
	if (get(confirmModalState).isOpen) closeConfirmModal(false);
	logoutMock.mockImplementation(async () => {});
	resetEditSessionForTests();
	toast.clear();
	Object.assign(screenIs, { narrow: false, coarse: false, tooNarrowToEdit: false });
	listeners.clear();
	installMedia();
	editMode.set(false);
	isAuthenticated.set(false);
	layoutStale.set(false); // (a save in an earlier test marks it, and its reload can't run here)
	config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash] } as unknown as Config);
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

describe('exactly one "signed out" message on a narrow screen', () => {
	it('HOPS answers the logout with "session ended" (401): one message, the phone one', async () => {
		logoutMock.mockImplementation(async () => {
			api.noteSessionExpired();
			throw new Error('SESSION_EXPIRED');
		});
		setScreen(true, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(signedOutToasts().map((t) => t.message)).toEqual([PHONE_SIGNED_OUT_TEXT]);
		expect(get(isAuthenticated)).toBe(false);
	});

	it('a session ending on a narrow computer window says the phone words, never the gear or /settings', async () => {
		await new Promise((r) => setTimeout(r, 1100)); // past the 401 handler's one-per-second guard
		setScreen(true, false);
		isAuthenticated.set(true);
		api.noteSessionExpired();
		expect(signedOutToasts().map((t) => t.message)).toEqual([PHONE_SIGNED_OUT_TEXT]);
		expect(messages().some((m) => /gear|\/settings/.test(m))).toBe(false);
	});

	it('a 401 that arrives after the sign-out adds nothing', async () => {
		await new Promise((r) => setTimeout(r, 1100));
		setScreen(true, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(signedOutToasts()).toHaveLength(1);
		api.noteSessionExpired();
		expect(signedOutToasts()).toHaveLength(1);
	});
});

describe('nothing is lost', () => {
	it('a touch phone with unsaved changes: signed out, and the changes are parked', async () => {
		setScreen(false, true);
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		makeDirty();
		expect(get(dirty)).toBe(true);
		stop = initNarrowScreenWatcher();
		setScreen(true, true);
		await flush();
		expect(get(isAuthenticated)).toBe(false);
		expect(get(editMode)).toBe(false);
		expect(get(parkedDraft)?.dashboardId).toBe('d1');
		expect(get(confirmModalState).isOpen, 'nothing asked on a phone').toBe(false);
	});

	it('a narrow computer window with unsaved changes: asked Save / Discard / Keep editing; Save saves and edit mode ends', async () => {
		vi.mocked(api.saveDashboardV3).mockResolvedValue({ revision: 2 } as Awaited<ReturnType<typeof api.saveDashboardV3>>);
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		makeDirty();
		stop = initNarrowScreenWatcher();
		setScreen(true, false);
		await flush();
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(true); // Save
		await flush();
		expect(api.saveDashboardV3).toHaveBeenCalledTimes(1);
		expect(get(editMode)).toBe(false);
		expect(get(isAuthenticated)).toBe(true);
	});

	it('Keep editing on a narrow window: the dashboard shows as viewers see it, with one note; widening brings the editor back', async () => {
		class FakeRO { observe() {} unobserve() {} disconnect() {} }
		vi.stubGlobal('ResizeObserver', FakeRO);
		try {
			isAuthenticated.set(true);
			begin('d1');
			editMode.set(true);
			makeDirty();
			render(Dashboard, { dashboard: dash });
			stop = initNarrowScreenWatcher();
			setScreen(true, false);
			await flush();
			closeConfirmModal(false); // Keep editing
			await flush();
			expect(get(editMode)).toBe(true);
			expect(get(dirty)).toBe(true);
			expect(screen.getByRole('status').textContent).toContain('Your changes are kept. Widen the window to keep editing.');
			expect(screen.queryByRole('toolbar', { name: 'Editing' })).toBeNull();
			expect(document.querySelector('.canvas-panel.editing')).toBeNull();
			setScreen(false, false);
			await flush();
			expect(screen.getByRole('toolbar', { name: 'Editing' })).toBeTruthy();
			expect(screen.queryByText('Your changes are kept. Widen the window to keep editing.')).toBeNull();
		} finally {
			vi.unstubAllGlobals();
		}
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

// Task 109 (owner ruling 2026-11-21): editing and Settings need a window at least 720 px wide. At 481–719 px you
// stay signed in (touch or not) and see everything, Admin only dashboards included, but can't edit.
describe('a window narrower than 720 px (600 px)', () => {
	it('EDIT_QUERY is 719 px and narrower', () => {
		expect(EDIT_QUERY).toBe('(max-width: 719px)');
	});

	for (const coarse of [false, true]) {
		it(`${coarse ? 'a touch screen' : 'a computer window'}: never signed out, and editing can't start`, async () => {
			setWidth(600, coarse);
			isAuthenticated.set(true);
			stop = initNarrowScreenWatcher();
			await flush();
			expect(logoutMock).not.toHaveBeenCalled();
			expect(get(isAuthenticated)).toBe(true);
			expect(messages()).toEqual([]);
			expect(await enableEditMode()).toBe(false);
			expect(get(editMode)).toBe(false);
		});
	}

	it('turning from 1000 to 600 px while editing asks the save question once; narrowing further asks nothing more', async () => {
		setWidth(1000);
		isAuthenticated.set(true);
		begin('d1');
		editMode.set(true);
		makeDirty();
		stop = initNarrowScreenWatcher();
		await flush();
		expect(get(confirmModalState).isOpen).toBe(false);
		setWidth(600);
		await flush();
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(false); // Keep editing
		await flush();
		expect(get(editMode)).toBe(true);
		setWidth(560);
		await flush();
		setWidth(400);
		await flush();
		expect(get(confirmModalState).isOpen, 'asked once').toBe(false);
		expect(get(editMode)).toBe(true);
		expect(get(isAuthenticated)).toBe(true);
	});

	it('the edit toolbar is absent at 600 px and back at 800 px', async () => {
		class FakeRO { observe() {} unobserve() {} disconnect() {} }
		vi.stubGlobal('ResizeObserver', FakeRO);
		try {
			setWidth(600);
			isAuthenticated.set(true);
			begin('d1');
			editMode.set(true);
			render(Dashboard, { dashboard: dash });
			await tick();
			expect(screen.queryByRole('toolbar', { name: 'Editing' })).toBeNull();
			setWidth(800);
			await tick();
			expect(screen.getByRole('toolbar', { name: 'Editing' })).toBeTruthy();
		} finally {
			vi.unstubAllGlobals();
		}
	});

	it('Admin only dashboards stay shown to a signed-in admin at 600 px; a phone (400 px) still leaves them out', () => {
		isAuthenticated.set(true);
		setWidth(600);
		expect(get(showsAdminOnly)).toBe(true);
		setWidth(400);
		expect(get(showsAdminOnly)).toBe(false);
	});
});

describe('a window 720 px wide or wider (800 px): as before', () => {
	it('editing starts, and nothing is asked or signed out', async () => {
		setWidth(800, true);
		isAuthenticated.set(true);
		stop = initNarrowScreenWatcher();
		await flush();
		expect(await enableEditMode()).toBe(true);
		expect(get(editMode)).toBe(true);
		expect(logoutMock).not.toHaveBeenCalled();
		expect(get(confirmModalState).isOpen).toBe(false);
	});
});
