// Task 14 review I-1: a dashboard changed or deleted somewhere else while it is being edited.
// - Its Save gets "not found": a banner that never goes away by itself, in words, with Save as a new
//   dashboard and Leave edit mode; the draft is kept meanwhile.
// - A background reload that no longer has it: the same banner, and the session is not dropped.
// - The 409 banner offers Save my version as a new dashboard (the draft is kept).
// - Other tabs of this browser count for the "being edited" rule.
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { READ_FORMAT } from '$lib/generated/wire';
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
vi.mock('$lib/utils/api', async () => ({
	...(await vi.importActual<object>('$lib/utils/api')),
	saveDashboardV3: vi.fn(),
	getConfig: vi.fn(),
	previewImport: vi.fn(),
	importConfig: vi.fn(),
	listSettings: vi.fn(),
	getDashboardSettings: vi.fn()
}));

import * as api from '$lib/utils/api';
import { ConflictError, withHttpStatus, withHopsAnswer } from '$lib/utils/api';
import { config, layoutStale, saveConflict } from './config';
import { isAuthenticated } from './auth';
import { editMode, followRoute } from './editMode';
import { toast } from './toast';
import {
	session, dirty, begin, apply, save, sessionGone, sessionConflict, resetEditSessionForTests,
	dashboardsBeingEdited, beingEditedRefusal, anyBeingEditedRefusal, setOtherTabsEditing, sessionBusy
} from './editSession';
import ConflictBanner from '$lib/components/ConflictBanner.svelte';
import type { TreeDashboard, TreeConfig } from '$lib/types/layout';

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
		vi.mocked(api.saveDashboardV3).mockRejectedValue(notFound());
		expect(await save()).toBe('error');
		expect(get(sessionGone)).toEqual({ dashboardId: 'd', name: 'Lab', when: 'save' });
		expect(get(session)!.draft).toBe(mine);
		expect(err).not.toHaveBeenCalled();
		render(ConflictBanner);
		const banner = screen.getByTestId('session-gone');
		expect(banner.textContent?.replace(/\s+/g, ' ')).toContain("Not saved: 'Lab' was deleted somewhere else, so these changes have nowhere to go.");
		expect(screen.getByRole('button', { name: 'Save as a new dashboard' })).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Leave edit mode (lose my changes)' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: /Dismiss|Close/ })).toBeNull();
	});

	it('Save as a new dashboard imports the draft as a dashboard (Add when the name is free), ends the session and opens it', async () => {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(notFound());
		await save();
		render(ConflictBanner);
		vi.mocked(api.previewImport).mockResolvedValue({ preview: true, kind: 'A HOPS 3 export', dashboards: [{ index: 0, name: 'Mine', path: '/lab', tabs: 1, clash: null }] });
		vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'ok', assetsFailed: [], summary: { added: ['Mine'], replaced: [], renamed: [], skipped: [] } });
		vi.mocked(api.getConfig).mockResolvedValue(docOf(other(), dash({ id: 'n1', name: 'Mine', path: '/lab', position: 0, adminOnly: false, revision: 1 })) as never);
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		const file = vi.mocked(api.importConfig).mock.calls[0][0] as File;
		const sent = JSON.parse(await file.text());
		expect(sent).toMatchObject({ format: 'hops-export', exportType: 'single-dashboard' });
		expect(sent.config.dashboards[0].name).toBe('Mine');
		expect(sent.config.dashboards[0]).not.toHaveProperty('revision');
		expect(vi.mocked(api.importConfig).mock.calls[0][1]).toEqual({ choices: ['add'], targets: [''], revisions: [0] });
		expect(get(session)).toBeNull();
		expect(get(sessionGone)).toBeNull();
	});

	it('Leave edit mode ends the session and edit mode', async () => {
		editMode.set(true);
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(notFound());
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
			"'Lab' was deleted somewhere else, so your unsaved changes have nowhere to go."
		);
	});

	it('clean: says there is nothing left to edit, with Leave edit mode only', async () => {
		begin('d');
		config.set(docOf(other()));
		await flush();
		render(ConflictBanner);
		expect(screen.getByTestId('session-gone').textContent).toContain("'Lab' was deleted somewhere else, so there is nothing left to edit here.");
		expect(screen.queryByRole('button', { name: 'Save as a new dashboard' })).toBeNull();
		expect(screen.getByRole('button', { name: 'Leave edit mode' })).toBeTruthy();
	});
});

describe('the 409 banner can keep the draft', () => {
	it('Save my version as a new dashboard: Keep both (a numbered name), the stored one left alone', async () => {
		begin('d');
		apply('Rename', rename('Lab'));
		apply('Tab', (d) => ({ ...d, tabs: [...d.tabs, { id: 't2', name: 'Two', stopsStatusChecks: false, items: [] }] }));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(new ConflictError('d', 9));
		expect(await save()).toBe('conflict');
		render(ConflictBanner);
		vi.mocked(api.previewImport).mockResolvedValue({ preview: true, kind: 'A HOPS 3 export', dashboards: [{ index: 0, name: 'Lab', path: '/lab', tabs: 2, clash: { id: 'd', name: 'Lab', path: '/lab', revision: 4 } }] });
		vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'ok', assetsFailed: [], summary: { added: [], replaced: [], renamed: [{ from: 'Lab', to: 'Lab (2)' }], skipped: [] } });
		vi.mocked(api.getConfig).mockResolvedValue(docOf(dash({ position: 0, adminOnly: false, revision: 9 }), other(), dash({ id: 'n2', name: 'Lab (2)', path: '/lab-2', revision: 1 })) as never);
		await fireEvent.click(screen.getByRole('button', { name: 'Save my version as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab-2'));
		expect(vi.mocked(api.importConfig).mock.calls[0][1]).toEqual({ choices: ['keep'], targets: ['d'], revisions: [4] });
		expect(get(sessionConflict)).toBeNull();
		expect(get(session)).toBeNull();
	});

	it('a failure says why and keeps the draft and the banner', async () => {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(new ConflictError('d', 9));
		await save();
		render(ConflictBanner);
		vi.mocked(api.previewImport).mockRejectedValue(new Error('Not imported: disk full.'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save my version as a new dashboard' }));
		expect(await screen.findByText(/Not saved as a new dashboard: Not imported: disk full\. Your changes are still here\./)).toBeTruthy();
		expect(get(session)!.draft.name).toBe('Mine');
		expect(get(sessionConflict)).not.toBeNull();
	});
});

describe('other tabs of this browser count for the "being edited" rule', () => {
	it('a dashboard with unsaved changes in another tab is refused here, named from the layout', () => {
		expect(dashboardsBeingEdited().has('o')).toBe(false);
		setOtherTabsEditing(() => new Set(['o']));
		expect(dashboardsBeingEdited().has('o')).toBe(true);
		expect(beingEditedRefusal('o', 'Other', 'Not deleted', 'delete the dashboard')).toBe(
			'Not deleted: "Other" has unsaved changes in this browser. Open it, click Save or Discard in the bottom toolbar, then delete the dashboard.'
		);
		expect(anyBeingEditedRefusal('Not reset', 'reset')).toMatch(/^Not reset: "Other" has unsaved changes in this browser/);
		setOtherTabsEditing(null);
		expect(anyBeingEditedRefusal('Not reset', 'reset')).toBe('');
	});
});

// Task 14 round 2: Save as a new dashboard is never silent.
describe('Save as a new dashboard: every outcome is said', () => {
	async function gone() {
		begin('d');
		apply('Rename', rename('Mine'));
		vi.mocked(api.saveDashboardV3).mockRejectedValue(notFound());
		await save();
		vi.mocked(api.previewImport).mockResolvedValue({ preview: true, kind: 'A HOPS 3 export', dashboards: [{ index: 0, name: 'Mine', path: '/lab', tabs: 1, clash: null }] });
	}

	it('N-1: saved, but the reload then fails: a message that stays says what it was saved as, and edit mode ends', async () => {
		editMode.set(true);
		await gone();
		render(ConflictBanner);
		vi.mocked(api.importConfig).mockResolvedValue({ success: true, message: 'ok', assetsFailed: [], summary: { added: ['Mine'], replaced: [], renamed: [], skipped: [] } });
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
		vi.mocked(api.importConfig).mockRejectedValueOnce(new Error('The upload was cut off before the server answered (Failed to fetch).'));
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		const note = await screen.findByText(/HOPS couldn't tell whether your changes were saved as a new dashboard/);
		expect(note.textContent).toMatch(/Check Settings › Dashboards for it before trying again/);
		expect(note.textContent).not.toMatch(/Not saved as a new dashboard/);
		expect(get(session)!.draft.name).toBe('Mine');
		// It had been saved: the retry finds it and makes nothing.
		vi.mocked(api.getConfig).mockResolvedValue(docOf(other(), dash({ id: 'n1', name: 'Mine', path: '/lab', position: 0, adminOnly: false, revision: 1 })) as never);
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(api.importConfig).toHaveBeenCalledTimes(1);
		expect(get(session)).toBeNull();
	});

	it('N-2: a refusal HOPS answered is a plain "Not saved" (certain), and a retry imports again', async () => {
		await gone();
		render(ConflictBanner);
		vi.mocked(api.importConfig).mockRejectedValueOnce(withHttpStatus(new Error('Not imported: disk full.'), 400));
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		expect(await screen.findByText(/Not saved as a new dashboard: Not imported: disk full\. Your changes are still here\./)).toBeTruthy();
	});

	it('N-7: while it runs, editing waits (the toolbar says why), so nothing is dropped', async () => {
		await gone();
		let answer!: (v: unknown) => void;
		vi.mocked(api.importConfig).mockReturnValueOnce(new Promise((r) => (answer = r)) as never);
		render(ConflictBanner);
		await fireEvent.click(screen.getByRole('button', { name: 'Save as a new dashboard' }));
		await waitFor(() => expect(get(sessionBusy)).toBe('Saving your changes as a new dashboard…'));
		const before = get(session)!.draft;
		expect(apply('Late', rename('Later'))).toBe(false);
		expect(get(session)!.draft).toBe(before);
		vi.mocked(api.getConfig).mockResolvedValue(docOf(other(), dash({ id: 'n1', name: 'Mine', path: '/lab', position: 0, adminOnly: false, revision: 1 })) as never);
		answer({ success: true, message: 'ok', assetsFailed: [], summary: { added: ['Mine'], replaced: [], renamed: [], skipped: [] } });
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/lab'));
		expect(get(sessionBusy)).toBeNull();
	});
});
