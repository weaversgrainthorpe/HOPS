// Task 14 review I-1: a dashboard changed or deleted somewhere else while it is being edited.
// - Its Save gets "not found": a banner that never goes away by itself, in words, with Save as a new
//   dashboard and Leave edit mode; the draft is kept meanwhile.
// - A background reload that no longer has it: the same banner, and the session is not dropped.
// - The 409 banner offers Save my version as a new dashboard (the draft is kept).
// - Other tabs of this browser count for the "being edited" rule.
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { get } from 'svelte/store';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

const { route, goto } = vi.hoisted(() => ({ route: { v: null as unknown }, goto: vi.fn(async () => {}) }));
vi.mock('$app/navigation', () => ({ goto, beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('./config', async () => {
	const actual = await vi.importActual<typeof import('./config')>('./config');
	const { writable } = await import('svelte/store');
	route.v = writable<unknown>(undefined);
	return { ...actual, currentRoute: route.v };
});
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	saveDashboard: vi.fn(),
	getConfig: vi.fn(),
	saveDashboardAsNew: vi.fn(),
	listSettings: vi.fn(),
	getDashboardSettings: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { ConflictError, withHttpStatus, withHopsAnswer } from '#lib/utils/api.ts';
import { config, layoutStale, saveConflict } from './config';
import { isAuthenticated } from './auth';
import { editMode, followRoute } from './editMode';
import { toast } from './toast';
import {
	session, dirty, begin, apply, save, sessionGone, sessionConflict, resetEditSessionForTests,
	dashboardsBeingEdited, beingEditedRefusal, anyBeingEditedRefusal, setOtherTabsEditing, sessionBusy, park, parkedDraft
} from './editSession';
import ConflictBanner from '#lib/components/ConflictBanner.svelte';
import type { TreeDashboard, TreeConfig } from '#lib/types/layout.ts';

const dash = (over: Partial<TreeDashboard> = {}): TreeDashboard =>
	({ id: 'd', name: 'Lab', path: '/lab', position: 0, adminOnly: false, revision: 7, tabs: [{ id: 't1', name: 'One', stopsStatusChecks: false, items: [] }], ...over }) as TreeDashboard;
const other = (): TreeDashboard => ({ id: 'o', name: 'Other', path: '/o', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }) as TreeDashboard;
const docOf = (...ds: TreeDashboard[]): TreeConfig => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: ds });
const rename = (n: string) => (d: TreeDashboard) => ({ ...d, name: n });
const setRoute = (id: string | undefined) => (route.v as import('svelte/store').Writable<unknown>).set(id ? { id } : undefined);
const flush = () => new Promise((r) => setTimeout(r, 0));
const notFound = () => withHttpStatus(withHopsAnswer(new Error('That dashboard is no longer on HOPS. Reload the page.')), 404);

beforeEach(() => {
	vi.clearAllMocks();
	resetEditSessionForTests();
	setOtherTabsEditing(null);
	saveConflict.set(null);
	layoutStale.set(false);
	toast.clear();
	config.set(docOf(dash(), other()));
	isAuthenticated.set(true);
	editMode.set(false);
	setRoute('d');
});

describe('a Save whose dashboard was deleted somewhere else', () => {
	it('says so in a banner that stays, keeps the draft, and gives no raw "not found" toast', async () => {
		begin('d');
		apply('Rename', rename('Mine'));
		const mine = get(session)!.draft;
		const err = vi.spyOn(toast, 'error');
		vi.mocked(api.saveDashboard).mockRejectedValue(notFound());
		expect(await save()).toBe('error');
		expect(get(sessionGone)).toEqual({ dashboardId: 'd', name: 'Lab', when: 'save' });
		expect(get(session)!.draft).toBe(mine);
		expect(err).not.toHaveBeenCalled();
		render(ConflictBanner);
		const banner = screen.getByTestId('session-gone');
		expect(banner.textContent?.replace(/\s+/g, ' ')).toContain('Not saved: "Lab" was deleted somewhere else, so these changes have nowhere to go.');
		expect(screen.getByRole('button', { name: 'Save as a new dashboard' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Leave edit mode (lose my changes)' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: /Dismiss|Close/ })).toBeNull();
	});

	it('Save as a new dashboard sends the draft (its name and address when free), ends the session and opens it', async () => {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(notFound());
		await save();
		render(ConflictBanner);
		const made = dash({ id: 'n1', name: 'Mine', path: '/lab', position: 1, revision: 1 });
		vi.mocked(api.saveDashboardAsNew).mockResolvedValue({ id: 'n1', name: 'Mine', path: '/lab', revision: 1, layout: docOf(other(), made) });
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(api.saveDashboardAsNew).toHaveBeenCalledTimes(1);
		expect(vi.mocked(api.saveDashboardAsNew).mock.calls[0][0]).toMatchObject({ id: 'd', name: 'Mine', path: '/lab' });
		// The answer's dashboards are taken as they are.
		expect(get(config)?.dashboards.map((x) => x.id)).toEqual(['o', 'n1']);
		expect(get(session)).toBeNull();
		expect(get(sessionGone)).toBeNull();
	});

	it('Leave edit mode ends the session and edit mode', async () => {
		editMode.set(true);
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(notFound());
		await save();
		render(ConflictBanner);
		await fireEvent.click(screen.getByRole('button', { name: 'Leave edit mode (lose my changes)' }));
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
		expect(screen.queryByTestId('session-gone')).toBeNull();
	});
});

describe('a background reload that no longer has the dashboard', () => {
	it('says so (dirty: changes have nowhere to go) and keeps the session, even though the route no longer resolves', async () => {
		editMode.set(true);
		begin('d');
		apply('Rename', rename('Mine'));
		config.set(docOf(other()));
		setRoute(undefined);
		followRoute();
		await flush();
		expect(get(sessionGone)).toEqual({ dashboardId: 'd', name: 'Lab', when: 'reload' });
		expect(get(session)?.dashboardId).toBe('d');
		expect(get(dirty)).toBe(true);
		render(ConflictBanner);
		expect(screen.getByTestId('session-gone').textContent?.replace(/\s+/g, ' ')).toContain(
			'"Lab" was deleted somewhere else, so your unsaved changes have nowhere to go.'
		);
	});

	it('clean: says there is nothing left to edit, with Leave edit mode only', async () => {
		begin('d');
		config.set(docOf(other()));
		await flush();
		render(ConflictBanner);
		expect(screen.getByTestId('session-gone').textContent).toContain('"Lab" was deleted somewhere else, so there is nothing left to edit here.');
		expect(screen.queryByRole('button', { name: 'Save as a new dashboard' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Leave edit mode' })).toBeTruthy();
	});
});

describe('the 409 banner can keep the draft', () => {
	it('Save my version as a new dashboard: the server names it (a numbered name), the stored one left alone', async () => {
		begin('d');
		apply('Rename', rename('Lab'));
		apply('Tab', (d) => ({ ...d, tabs: [...d.tabs, { id: 't2', name: 'Two', stopsStatusChecks: false, items: [] }] }));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		expect(await save()).toBe('conflict');
		render(ConflictBanner);
		const made = dash({ id: 'n2', name: 'Lab (2)', path: '/lab-2', revision: 1 });
		vi.mocked(api.saveDashboardAsNew).mockResolvedValue({ id: 'n2', name: 'Lab (2)', path: '/lab-2', revision: 1, layout: docOf(dash({ revision: 9 }), other(), made) });
		await fireEvent.click(screen.getByRole('button', { name: 'Save my version as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab-2'));
		expect(vi.mocked(api.saveDashboardAsNew).mock.calls[0][0].tabs.map((t) => t.name)).toEqual(['One', 'Two']);
		expect(get(sessionConflict)).toBeNull();
		expect(get(session)).toBeNull();
	});

	it('a failure says why and keeps the draft and the banner', async () => {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		await save();
		render(ConflictBanner);
		vi.mocked(api.saveDashboardAsNew).mockRejectedValue(withHttpStatus(new Error('Not saved: disk full.'), 400));
		await fireEvent.click(screen.getByRole('button', { name: 'Save my version as a new dashboard' }));
		expect(await screen.findByText(/Not saved as a new dashboard: Not saved: disk full\. Your changes are still here\./)).toBeTruthy();
		expect(get(session)!.draft.name).toBe('Mine');
		expect(get(sessionConflict)).not.toBeNull();
	});
});

describe('other tabs of this browser count for the "being edited" rule', () => {
	it('a dashboard with unsaved changes in another tab is refused here, named from the layout', () => {
		expect(dashboardsBeingEdited().has('o')).toBe(false);
		setOtherTabsEditing(() => new Set(['o']));
		expect(dashboardsBeingEdited().has('o')).toBe(true);
		// True of an edit session with nothing changed too (Task 9.34, A34-3): Save and Discard are greyed out
		// there, so what works, leaving edit mode, is said.
		expect(beingEditedRefusal('o', 'Other', 'Not deleted', 'delete the dashboard')).toBe(
			'Not deleted: "Other" is being edited in another tab or window of this browser. Save or discard any changes there and leave edit mode there (click the pencil in the top bar), then delete the dashboard.'
		);
		expect(anyBeingEditedRefusal('Not reset', 'reset')).toMatch(/^Not reset: "Other" is being edited in another tab or window of this browser\./);
		setOtherTabsEditing(null);
		expect(anyBeingEditedRefusal('Not reset', 'reset')).toBe('');
	});
});

// Task 9.23, R34-1: "Open it … leave edit mode" can't be followed for changes kept from before a sign-out.
describe('changes kept from before a sign-out: the refusal says so, with the 2 ways out', () => {
	it('names the dashboard, save or Discard, then what was asked for; a kept draft here is said before another tab', () => {
		begin('d');
		apply('Rename', rename('Mine'));
		expect(park()).toBe(true);
		const name = get(parkedDraft)!.saved.name;
		const ways = `kept from before you were signed out. Open "${name}" and click the pencil in the top bar to save them, or click Discard at the top of this page (close any open dialog first), then`;
		expect(beingEditedRefusal('d', name, 'Not deleted', 'delete the dashboard')).toBe(
			`Not deleted: you still have unsaved changes to "${name}", ${ways} delete the dashboard.`
		);
		expect(anyBeingEditedRefusal('Not reset', 'reset')).toBe(`Not reset: you still have unsaved changes to "${name}", ${ways} reset.`);
		// Another dashboard, open in another tab at the same time, keeps its own words.
		setOtherTabsEditing(() => new Set(['o']));
		expect(beingEditedRefusal('o', 'Other', 'Not deleted', 'delete the dashboard')).toMatch(/^Not deleted: "Other" is being edited in another tab or window of this browser\./);
		setOtherTabsEditing(null);
	});
});

// Task 14 round 2: Save as a new dashboard is never silent.
describe('Save as a new dashboard: every outcome is said', () => {
	async function gone() {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(notFound());
		await save();
	}
	const made = () => dash({ id: 'n1', name: 'Mine', path: '/lab', position: 1, revision: 1 });

	it('N-1: saved, but the reload then fails: a message that stays says what it was saved as, and edit mode ends', async () => {
		editMode.set(true);
		await gone();
		render(ConflictBanner);
		// An answer without the dashboards: HOPS reads them, and that read fails.
		vi.mocked(api.saveDashboardAsNew).mockResolvedValue({ id: 'n1', name: 'Mine', path: '/lab', revision: 1 });
		vi.mocked(api.getConfig).mockRejectedValue(new Error('HOPS is restarting'));
		const err = vi.spyOn(toast, 'error');
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(err).toHaveBeenCalled());
		const [msg, duration] = err.mock.calls.at(-1)!;
		expect(msg).toMatch(/^Your changes were saved as a new dashboard, "Mine", but HOPS couldn't open it .*HOPS is restarting.*\. Find it in Settings › Dashboards\.$/);
		expect(duration).toBe(0);
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
		expect(goto).not.toHaveBeenCalled();
	});

	it('N-2: the answer is lost: "may have been saved, check first"; a retry finds that copy instead of making a second one', async () => {
		await gone();
		render(ConflictBanner);
		vi.mocked(api.saveDashboardAsNew).mockRejectedValueOnce(new Error('HOPS could not be reached (Failed to fetch).'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		const note = await screen.findByText(/HOPS couldn't tell whether your changes were saved as a new dashboard/);
		expect(note.textContent).toMatch(/Check Settings › Dashboards for it before trying again/);
		expect(note.textContent).not.toMatch(/Not saved as a new dashboard/);
		expect(get(session)!.draft.name).toBe('Mine');
		// It had been saved: the retry finds it and makes nothing.
		vi.mocked(api.getConfig).mockResolvedValue(docOf(other(), made()) as never);
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(api.saveDashboardAsNew).toHaveBeenCalledTimes(1);
		expect(get(session)).toBeNull();
	});

	it('N-2: a refusal HOPS answered is a plain "Not saved" (certain), and a retry sends again', async () => {
		await gone();
		render(ConflictBanner);
		vi.mocked(api.saveDashboardAsNew).mockRejectedValueOnce(withHttpStatus(new Error('Couldn\'t save the dashboard, nothing was changed: the tile "A" on the "Main" tab: its icon is no longer in Your icons; choose another (click the tile\'s pencil, then Edit icon).'), 400));
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		expect(await screen.findByText(/Not saved as a new dashboard: Couldn't save the dashboard, nothing was changed: the tile "A" on the "Main" tab: its icon is no longer in Your icons; choose another \(click the tile's pencil, then Edit icon\)\. Your changes are still here\./)).toBeTruthy();
		vi.mocked(api.saveDashboardAsNew).mockResolvedValueOnce({ id: 'n1', name: 'Mine', path: '/lab', revision: 1, layout: docOf(other(), made()) });
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(api.saveDashboardAsNew).toHaveBeenCalledTimes(2);
	});

	it('N-7: while it runs, editing waits (the toolbar says why), so nothing is dropped', async () => {
		await gone();
		let answer!: (v: unknown) => void;
		vi.mocked(api.saveDashboardAsNew).mockReturnValueOnce(new Promise((r) => (answer = r)) as never);
		render(ConflictBanner);
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(get(sessionBusy)).toBe('Saving your changes as a new dashboard…'));
		const before = get(session)!.draft;
		expect(apply('Late', rename('Later'))).toBe(false);
		expect(get(session)!.draft).toBe(before);
		answer({ id: 'n1', name: 'Mine', path: '/lab', revision: 1, layout: docOf(other(), made()) });
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(get(sessionBusy)).toBeNull();
	});
});
