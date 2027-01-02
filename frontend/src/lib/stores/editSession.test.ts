import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { get } from 'svelte/store';
import { render, screen, fireEvent } from '@testing-library/svelte';

const { route } = vi.hoisted(() => ({ route: { v: null as unknown } }));
vi.mock('./config', async () => {
	const actual = await vi.importActual<typeof import('./config')>('./config');
	const { writable } = await import('svelte/store');
	route.v = writable<unknown>(undefined);
	return { ...actual, currentRoute: route.v };
});
vi.mock('#lib/utils/api.ts', async () => ({
	...(await vi.importActual<object>('#lib/utils/api.ts')),
	saveDashboard: vi.fn(),
	undoTransfer: vi.fn(),
	getConfig: vi.fn(),
	listSettings: vi.fn(),
	getDashboardSettings: vi.fn(),
	logout: vi.fn()
}));

import * as api from '#lib/utils/api.ts';
import { SIGNED_OUT_TEXT } from '#lib/utils/errors.ts';
import { ConflictError, withHopsAnswer, withHttpStatus } from '#lib/utils/api.ts';
import { config, layoutStale, layoutDoc, saveConflict } from './config';
import { isAuthenticated, logout } from './auth';
import { editMode, enableEditMode, disableEditMode } from './editMode';
import { initEditModeIdleWatcher } from './editModeIdleWatcher';
import { confirmModalState, closeConfirmModal } from './confirmModal';
import type { FolderItem } from '#lib/types/layout.ts';
import { toast } from './toast';
import {
	session, dirty, begin, apply, undo, redo, save, discard, end, sessionConflict, addPictureEntry,
	keepEditingAfterConflict, reloadAfterConflict, guardNavigation, guardUnload, parkedDraft, discardParked,
	resetEditSessionForTests, pageUnsaved, setPageSave, undoToast, abandon,
	recordCrossMove, rebaseCleanSession, park, sessionBusy, UNDOING_MOVE, CROSS_UNDO_TIMEOUT_MS, crossMoveUndoable, undoCrossMove, type CrossMove
} from './editSession';
import { selectedNodes } from './nodeSelection';
import {
	TreeOpError, moveNodes, updateNode, resizeNode, addTab, reorderTabs, deleteNodes, insertNode,
	updateTab, mergeIntoNewFolder
} from '#lib/editor/treeOps.ts';
import ConflictBanner from '#lib/components/ConflictBanner.svelte';
import ParkedDraftBanner from '#lib/components/ParkedDraftBanner.svelte';
import type { Config } from '#lib/types/index.ts';
import type { TreeDashboard, TreeConfig, TreeItem, GridBox } from '#lib/types/layout.ts';

// p() is a box (a folder's); a tile on a tab is placed by its corner (its box is its Size's square); folder
// contents have no placements.
const p = (x: number, y: number, w = 2, h = 2): GridBox => ({ x, y, w, h });
const tile = (id: string, pl?: { x: number; y: number }): TreeItem =>
	({ kind: 'link', id, name: id, link: { url: 'http://x', statusCheck: false }, ...(pl ? { placement: { x: pl.x, y: pl.y } } : {}) }) as unknown as TreeItem;

function dash(): TreeDashboard {
	return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
		id: 'd', name: 'D', path: '/d', position: 0, revision: 7,
		tabs: [
			{ stopsStatusChecks: false,
				id: 't1', name: 'One',
				items: [
						tile('a', p(0, 0)), tile('b', p(6, 0)), tile('c', p(12, 4)),
						{ kind: 'folder', id: 'f1', name: 'F', folder: { open: true, contentSize: 'medium', items: [tile('x')], showTitle: true, stopsStatusChecks: false }, size: 'medium',
							placement: p(0, 8, 8, 6) }
					]
			},
			{ id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('z', p(10, 10))] }
		]
	};
}
function doc(): TreeConfig {
	return { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(), { id: 'other', name: 'O', path: '/o', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [] }] };
}
const draft = () => get(session)!.draft;
const setName = (n: string) => (d: TreeDashboard) => updateNode(d, 'a', { name: n } as Partial<TreeItem>);
const setRoute = (id: string | undefined) =>
	(route.v as import('svelte/store').Writable<unknown>).set(
		id ? { id } : undefined
	);
const flush = () => new Promise((r) => setTimeout(r, 0));

beforeEach(async () => {
	vi.clearAllMocks();
	if (get(confirmModalState).isOpen) closeConfirmModal(false);
	resetEditSessionForTests();
	saveConflict.set(null);
	layoutStale.set(false);
	toast.clear();
	config.set(doc());
	isAuthenticated.set(true);
	editMode.set(false);
	setRoute('d');
});
afterEach(() => {
	vi.useRealTimers();
});

describe('begin', () => {
	it('starts a session from the stored layout', () => {
		begin('d');
		const s = get(session)!;
		expect(s.dashboardId).toBe('d');
		expect(s.baseRevision).toBe(7);
		expect(s.saved).toEqual(dash());
		expect(s.draft).toEqual(dash());
		expect(s.undo).toEqual([]);
		expect(get(dirty)).toBe(false);
		expect(s.draft).toBe(s.saved); // shared until the first op (ops are pure)
	});

	it('reads the stored layout, never the per-browser folder view', () => {
		localStorage.setItem('hops.folderView.d', JSON.stringify({ f1: 'collapsed' }));
		begin('d');
		const f1 = draft().tabs[0].items.find((n) => n.id === 'f1')!;
		expect((f1 as FolderItem).folder.open).toBe(true);
	});

	it('refuses with a visible error when the layout is stale', () => {
		const err = vi.spyOn(toast, 'error');
		layoutStale.set(true);
		begin('d');
		expect(get(session)).toBeNull();
		expect(err).toHaveBeenCalled();
	});

	it('refuses with a visible error when the layout or dashboard is missing', () => {
		const err = vi.spyOn(toast, 'error');
		begin('nope');
		expect(get(session)).toBeNull();
		config.set(null);
		begin('d');
		expect(get(session)).toBeNull();
		expect(err).toHaveBeenCalledTimes(2);
	});

	it('the session is independent of later store changes', () => {
		begin('d');
		const cfg = get(config)!;
		config.set({ ...cfg, dashboards: [{ ...dash(), name: 'changed' }] });
		expect(draft().name).toBe('D');
	});
});

describe('apply / undo / redo', () => {
	it('discard after many operations restores the saved dashboard and sends nothing', async () => {
		begin('d');
		const saved = structuredClone(get(session)!.saved);
		const allIds = new Set(['a', 'b', 'c', 'f1', 'x', 'z', 'd']);
		apply('move', (d) => moveNodes(d, ['b'], { tabId: 't1' }, [p(18, 0)]));
		apply('rename', setName('renamed'));
		apply('resize', (d) => resizeNode(d, 'f1', 10, 6));
		apply('add tab', (d) => addTab(d, 'Three').dashboard);
		apply('reorder', (d) => reorderTabs(d, [d.tabs[2].id, 't1', 't2']));
		apply('into folder', (d) => moveNodes(d, ['a'], { tabId: 't1', folderId: 'f1' }, []));
		apply('merge', (d) => mergeIntoNewFolder(d, ['z'], 'c', allIds).dashboard);
		apply('paste', (d) => insertNode(d, tile('new', p(0, 0)), { tabId: 't2' }, p(0, 0)));
		apply('tab name', (d) => updateTab(d, 't2', { name: 'Renamed' }));
		apply('delete', (d) => deleteNodes(d, ['x']));
		expect(get(dirty)).toBe(true);

		const confirmed = discard();
		expect(get(confirmModalState).isOpen).toBe(true);
		closeConfirmModal(true);
		expect(await confirmed).toBe(true);

		expect(draft()).toEqual(saved);
		expect(draft()).toEqual(dash());
		expect(get(dirty)).toBe(false);
		expect(get(session)!.undo).toEqual([]);
		expect(get(session)!.redo).toEqual([]);
		for (const fn of [api.saveDashboard, api.getConfig]) {
			expect(fn).not.toHaveBeenCalled();
		}
	});

	it('discard without confirming when asked, and a cancelled confirm keeps the draft', async () => {
		begin('d');
		apply('rename', setName('one'));
		const p1 = discard();
		closeConfirmModal(false);
		expect(await p1).toBe(false);
		expect(draft().tabs[0].items[0].name).toBe('one');
		expect(await discard({ confirm: false })).toBe(true);
		expect(get(dirty)).toBe(false);
	});

	it('undo and redo walk the history in order', () => {
		begin('d');
		apply('1', setName('one'));
		apply('2', setName('two'));
		apply('3', setName('three'));
		const nameA = () => draft().tabs[0].items.find((n) => n.id === 'a')!.name;
		expect(get(session)!.lastLabel).toBe('3');
		undo();
		expect(nameA()).toBe('two');
		undo();
		expect(nameA()).toBe('one');
		redo();
		expect(nameA()).toBe('two');
		redo();
		expect(nameA()).toBe('three');
		redo(); // nothing left: no-op
		expect(nameA()).toBe('three');
	});

	// R3.4 review B9: a picked picture's entry goes into the draft's icons or backgrounds list to draw by: never a
	// change (not dirty), never an undo step, one entry per ref; Undo and Redo around a change keep it.
	it('addPictureEntry: not a change, no undo step, one entry per ref, kept across Undo and Redo', () => {
		begin('d');
		const before = get(session)!;
		addPictureEntry('icons', { ref: 'yours:7', name: 'Router', address: '/pictures/7.png' });
		addPictureEntry('icons', { ref: 'yours:7', name: 'Router 2', address: '/pictures/7.png' });
		addPictureEntry('backgrounds', { ref: 'yours:8', address: '/pictures/8.jpg' });
		const s = get(session)!;
		expect(get(dirty)).toBe(false);
		expect(s.undo).toEqual(before.undo);
		expect(s.undo.length).toBe(0);
		expect((s.draft.icons ?? []).filter((e) => e.ref === 'yours:7')).toEqual([{ ref: 'yours:7', name: 'Router 2', address: '/pictures/7.png' }]);
		expect((s.draft.backgrounds ?? []).map((e) => e.ref)).toContain('yours:8');
		apply('1', setName('one'));
		undo();
		expect((draft().icons ?? []).some((e) => e.ref === 'yours:7')).toBe(true);
		redo();
		expect((draft().icons ?? []).some((e) => e.ref === 'yours:7')).toBe(true);
		resetEditSessionForTests();
		addPictureEntry('icons', { ref: 'yours:9' }); // no dashboard being edited: nothing happens
		expect(get(session)).toBeNull();
	});

	it('a new operation clears redo', () => {
		begin('d');
		apply('1', setName('one'));
		apply('2', setName('two'));
		undo();
		expect(get(session)!.redo.length).toBe(1);
		apply('3', setName('three'));
		expect(get(session)!.redo).toEqual([]);
	});

	it('keeps at most 100 undo steps', () => {
		begin('d');
		for (let i = 0; i < 120; i++) apply(`op${i}`, setName(`n${i}`));
		expect(get(session)!.undo.length).toBe(100);
		for (let i = 0; i < 150; i++) undo();
		// The oldest reachable state is the one after op19.
		expect(draft().tabs[0].items[0].name).toBe('n19');
	});

	it('says once, when the 101st change drops the oldest undo step', () => {
		begin('d');
		const info = vi.spyOn(toast, 'info');
		for (let i = 0; i < 100; i++) apply(`op${i}`, setName(`n${i}`));
		expect(info).not.toHaveBeenCalled();
		expect(get(session)!.undoDropped).toBeFalsy();
		apply('op100', setName('n100'));
		expect(info).toHaveBeenCalledTimes(1);
		expect(info.mock.calls[0][0]).toMatch(/Undo keeps your last 100 changes/);
		expect(get(session)!.undoDropped).toBe(true);
		for (let i = 101; i < 130; i++) apply(`op${i}`, setName(`n${i}`));
		expect(info).toHaveBeenCalledTimes(1);
	});

	it('dirty is false after undoing back to saved', () => {
		begin('d');
		apply('1', setName('one'));
		apply('2', (d) => resizeNode(d, 'f1', 10, 6));
		expect(get(dirty)).toBe(true);
		undo();
		undo();
		expect(get(dirty)).toBe(false);
	});

	it('a TreeOpError leaves the draft unchanged and toasts', () => {
		const err = vi.spyOn(toast, 'error');
		begin('d');
		apply('1', setName('one'));
		const before = draft();
		apply('bad', () => { throw new TreeOpError('That space is taken'); });
		expect(draft()).toBe(before);
		expect(get(session)!.undo.length).toBe(1);
		expect(err).toHaveBeenCalledWith('That space is taken');
	});

	it('an unexpected error is also visible and leaves the draft unchanged', () => {
		const err = vi.spyOn(toast, 'error');
		vi.spyOn(console, 'error').mockImplementation(() => {});
		begin('d');
		const before = draft();
		apply('bad', () => { throw new Error('boom'); });
		expect(draft()).toBe(before);
		expect(err).toHaveBeenCalled();
	});

	it('apply without a session is refused visibly', () => {
		const err = vi.spyOn(toast, 'error');
		apply('x', setName('n'));
		expect(get(session)).toBeNull();
		expect(err).toHaveBeenCalled();
	});
});

describe('save', () => {
	it('save success updates the base revision and layout', async () => {
		begin('d');
		apply('1', setName('one'));
		const sent = draft();
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...sent, revision: 8 }] };
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		// A follow-up GET refreshes only the notices; its document is never taken.
		vi.mocked(api.getConfig).mockResolvedValue({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...sent, name: 'from GET', revision: 99 }] });
		expect(await save()).toBe('saved');
		expect(api.saveDashboard).toHaveBeenCalledWith('d', sent, 7);
		await new Promise((r) => setTimeout(r, 0));
		const s = get(session)!;
		expect(s.baseRevision).toBe(8);
		expect(get(dirty)).toBe(false);
		expect(s.saved.tabs).toEqual(sent.tabs);
		expect(get(layoutDoc)).toEqual(fresh);
	});

	it('Undo still takes a change back after Save, until edit mode ends (Task 5.A8c, S10: the delete question says so)', async () => {
		begin('d');
		const before = draft();
		apply('1', setName('one'));
		const sent = draft();
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...sent, revision: 8 }] };
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
		expect(await save()).toBe('saved');
		expect(get(dirty)).toBe(false);
		undo();
		expect(draft().name).toBe(before.name);
		expect(get(dirty)).toBe(true);
	});

	it('a clean draft saves nothing', async () => {
		begin('d');
		expect(await save()).toBe('saved');
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('a missing layout in the response marks the layout stale rather than trusting the old one', async () => {
		begin('d');
		apply('1', setName('one'));
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8 });
		vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
		expect(await save()).toBe('saved');
		expect(get(layoutStale)).toBe(true);
	});

	it('conflict keeps the draft and offers reload', async () => {
		begin('d');
		apply('1', setName('mine'));
		const mine = draft();
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		expect(await save()).toBe('conflict');
		expect(draft()).toBe(mine);
		expect(get(session)!.baseRevision).toBe(7);
		expect(get(dirty)).toBe(true);
		expect(get(sessionConflict)).toEqual({ dashboardId: 'd', currentRevision: 9 });

		render(ConflictBanner);
		expect(screen.getByRole('alert').textContent).toMatch(/changed somewhere else, so your changes were\s*not\s*saved/);
		await fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
		expect(get(sessionConflict)).toBeNull();
		expect(draft()).toBe(mine);
		expect(get(session)!.undo.length).toBe(1);
		expect(screen.queryByRole('alert')).toBeNull();

		// Saving again still refuses (never overwrites the other change).
		expect(await save()).toBe('conflict');
		expect(draft()).toBe(mine);
		await flush();
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(), revision: 9, name: 'theirs' }] };
		vi.mocked(api.getConfig).mockResolvedValue(fresh);
		await fireEvent.click(screen.getByRole('button', { name: 'Reload (lose my changes)' }));
		await vi.waitFor(() => expect(get(session)?.baseRevision).toBe(9));
		expect(api.getConfig).toHaveBeenCalled();
		expect(draft().name).toBe('theirs');
		expect(get(dirty)).toBe(false);
		expect(get(sessionConflict)).toBeNull();
	});

	it('reload ends the session and edit mode when the reload fails', async () => {
		vi.spyOn(console, 'error').mockImplementation(() => {});
		const err = vi.spyOn(toast, 'error');
		await enableEditMode();
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		await save();
		vi.mocked(api.getConfig).mockRejectedValue(new Error('down'));
		await reloadAfterConflict();
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
		expect(err).toHaveBeenCalledWith(expect.stringContaining("Couldn't reload"));
	});

	it('reload turns edit mode off when the session cannot restart', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		await save();
		// The dashboard is gone from the reloaded layout.
		vi.mocked(api.getConfig).mockResolvedValue({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [] });
		await reloadAfterConflict();
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
	});

	it('takes the saved dashboard from the server response when present', async () => {
		begin('d');
		apply('1', setName('one'));
		const normalised = { ...draft(), revision: 8, name: 'Normalised by the server' };
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [normalised] };
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		vi.mocked(api.getConfig).mockResolvedValue(fresh);
		expect(await save()).toBe('saved');
		expect(get(session)!.saved).toEqual(normalised);
		expect(draft()).toEqual(normalised);
		expect(get(dirty)).toBe(false);
	});

	it('keepEditingAfterConflict only hides the message', async () => {
		begin('d');
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		await save();
		const s = get(session);
		keepEditingAfterConflict();
		expect(get(session)).toBe(s);
	});

	it('other failures are visible and keep the draft', async () => {
		const err = vi.spyOn(toast, 'error');
		vi.spyOn(console, 'error').mockImplementation(() => {});
		begin('d');
		apply('1', setName('mine'));
		const mine = draft();
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('Invalid layout: too deep'));
		expect(await save()).toBe('error');
		expect(draft()).toBe(mine);
		expect(err).toHaveBeenCalledWith(expect.stringContaining('too deep'));
	});

	it('HOPS said yes but its answer was cut off: never "Not saved"; the edits stay, and it says how to find out', async () => {
		const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
		vi.stubGlobal('fetch', vi.fn(async () => new Response(new ReadableStream({ start(c) { c.error(new TypeError('network error')); } }), { status: 200 })));
		vi.mocked(api.saveDashboard).mockImplementation((await vi.importActual<typeof api>('#lib/utils/api.ts')).saveDashboard);
		begin('d');
		apply('1', setName('mine'));
		const mine = draft();
		expect(await save()).toBe('error');
		expect(draft()).toBe(mine);
		expect(get(dirty)).toBe(true);
		expect(get(toast).filter((t) => t.type === 'error').map((t) => t.message)).toEqual([
			"HOPS may have saved your changes, but this page couldn't read its answer, so it can't tell. They are still here. Click Save again: if HOPS then says this dashboard was changed somewhere else, the first save was probably kept, so click Reload there to check."
		]);
		warn.mockRestore();
		vi.unstubAllGlobals();
	});

	it('HOPS out of reach: the edits stay in place, unsaved, and the message says what is wrong and what to do, once', async () => {
		const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
		vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch'); }));
		vi.mocked(api.saveDashboard).mockImplementation((await vi.importActual<typeof api>('#lib/utils/api.ts')).saveDashboard);
		begin('d');
		apply('1', setName('mine'));
		const mine = draft();
		expect(await save()).toBe('error');
		expect(draft()).toBe(mine);
		expect(get(dirty)).toBe(true);
		expect(get(toast).filter((t) => t.type === 'error').map((t) => t.message)).toEqual(["Not saved: HOPS couldn't be reached. Check that it's running and your network is up, then try again."]);
		warn.mockRestore();
		vi.unstubAllGlobals();
	});
});

describe('end and edit mode', () => {
	it('enableEditMode begins a session for the route dashboard; a clean end is silent', async () => {
		expect(await enableEditMode()).toBe(true);
		expect(get(session)?.dashboardId).toBe('d');
		expect(await disableEditMode()).toBe(true);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		expect(get(confirmModalState).isOpen).toBe(false);
	});

	it('enableEditMode refuses when the session cannot begin', async () => {
		layoutStale.set(true);
		expect(await enableEditMode()).toBe(false);
		expect(get(editMode)).toBe(false);
	});

	it('turning edit mode off while dirty offers Save / Discard / Keep editing', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		const off = disableEditMode();
		const st = get(confirmModalState);
		expect(st.isOpen).toBe(true);
		expect(st.options?.confirmText).toBe('Save');
		expect(st.options?.alternateText).toBe('Discard');
		expect(st.options?.cancelText).toBe('Keep editing');
		closeConfirmModal(false); // Keep editing
		expect(await off).toBe(false);
		expect(get(editMode)).toBe(true);
		expect(get(dirty)).toBe(true);

		const off2 = disableEditMode();
		closeConfirmModal('alternate'); // Discard
		expect(await off2).toBe(true);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('choosing Save ends only when the save succeeds', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new ConflictError('d', 9));
		const off = end();
		closeConfirmModal(true);
		expect(await off).toBe(false);
		expect(get(session)).not.toBeNull();
		expect(get(dirty)).toBe(true);
	});

	it('guardNavigation asks when dirty: Unsaved changes, Save / Discard / Stay; Discard drops the draft and goes', async () => {
		begin('d');
		const clean = { willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() };
		const go = vi.fn(async () => {});
		guardNavigation(clean, go);
		expect(clean.cancel).not.toHaveBeenCalled();

		apply('1', setName('mine'));
		const unload = { willUnload: true, to: null, cancel: vi.fn() };
		guardNavigation(unload, go);
		expect(unload.cancel).toHaveBeenCalled(); // native "leave site?" prompt
		expect(get(confirmModalState).isOpen).toBe(false);

		const nav = { willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() };
		guardNavigation(nav, go);
		expect(nav.cancel).toHaveBeenCalled();
		const st = get(confirmModalState);
		expect(st.isOpen).toBe(true);
		expect(st.options).toMatchObject({
			title: 'Unsaved changes', confirmText: 'Save', confirmStyle: 'primary', alternateText: 'Discard', cancelText: 'Stay'
		});
		expect(st.options!.message).toMatch(/unsaved changes/);
		closeConfirmModal('alternate'); // Discard
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o'));
		expect(get(session)).toBeNull();
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('guardNavigation: Save saves the draft as the toolbar Save does, then goes', async () => {
		begin('d');
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8 });
		const go = vi.fn(async () => {});
		const nav = { willUnload: false, to: { url: new URL('http://localhost/o?x=1#h') }, cancel: vi.fn() };
		guardNavigation(nav, go);
		closeConfirmModal(true); // Save
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o?x=1#h'));
		expect(api.saveDashboard).toHaveBeenCalledTimes(1);
		expect(vi.mocked(api.saveDashboard).mock.calls[0][0]).toBe('d');
		expect(vi.mocked(api.saveDashboard).mock.calls[0][2]).toBe(7);
		expect(get(dirty)).toBe(false);
		expect(get(session)?.saved.revision).toBe(8);
	});

	it.each([
		['a conflict (409)', () => new ConflictError('d', 9)],
		['a network failure', () => new Error('Network down')],
		['a refusal', () => new Error('placement out of bounds')]
	])('guardNavigation: Save that fails with %s stays here, keeps the draft and shows the error', async (_what, err) => {
		begin('d');
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(err());
		const go = vi.fn(async () => {});
		const hgo = vi.spyOn(window.history, 'go').mockImplementation(() => {});
		const nav = { willUnload: false, type: 'popstate', delta: -1, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() };
		guardNavigation(nav, go);
		closeConfirmModal(true); // Save
		await vi.waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		await flush();
		await flush();
		expect(go).not.toHaveBeenCalled();
		expect(hgo).not.toHaveBeenCalled();
		expect(get(session)).not.toBeNull();
		expect(get(dirty)).toBe(true);
		expect(draft().tabs[0].items.find((n) => n.id === 'a')?.name).toBe('mine');
		expect(get(toast).some((t) => t.type === 'error')).toBe(true);
		hgo.mockRestore();
	});

	it('guardNavigation lets the session through to /add and back to its own dashboard, without asking', () => {
		begin('d');
		apply('1', setName('mine'));
		const go = vi.fn(async () => {});
		const toAdd = { willUnload: false, to: { url: new URL('/add?url=x', location.origin) }, cancel: vi.fn() };
		expect(guardNavigation(toAdd, go)).toBe(false);
		const back = { willUnload: false, to: { url: new URL('/d', location.origin) }, cancel: vi.fn() };
		expect(guardNavigation(back, go, 'd')).toBe(false);
		expect(toAdd.cancel).not.toHaveBeenCalled();
		expect(back.cancel).not.toHaveBeenCalled();
		const other = { willUnload: false, to: { url: new URL('/e', location.origin) }, cancel: vi.fn() };
		expect(guardNavigation(other, go, 'e')).toBe(true); // another dashboard still asks
		closeConfirmModal(false);
		expect(get(dirty)).toBe(true);
	});

	it('guardNavigation: on back/forward, Discard and Save repeat the history step instead of pushing', async () => {
		const hgo = vi.spyOn(window.history, 'go').mockImplementation(() => {});
		for (const choice of ['alternate', true] as const) {
			begin('d');
			apply('1', setName('mine'));
			vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8 });
			const go = vi.fn(async () => {});
			const nav = { willUnload: false, type: 'popstate', delta: -1, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() };
			guardNavigation(nav, go);
			expect(nav.cancel).toHaveBeenCalled();
			closeConfirmModal(choice);
			await vi.waitFor(() => expect(hgo).toHaveBeenCalledWith(-1));
			expect(go).not.toHaveBeenCalled();
			hgo.mockClear();
			resetEditSessionForTests();
			config.set(doc());
		}
		hgo.mockRestore();
	});

	it('guardNavigation: Stay keeps the draft', async () => {
		begin('d');
		apply('1', setName('mine'));
		const go = vi.fn(async () => {});
		const nav = { willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() };
		guardNavigation(nav, go);
		closeConfirmModal(false);
		await flush();
		expect(go).not.toHaveBeenCalled();
		expect(get(dirty)).toBe(true);
		expect(api.saveDashboard).not.toHaveBeenCalled();
	});

	it('guardNavigation: a page with unsaved changes and no Save of its own is offered Discard / Stay only', async () => {
		pageUnsaved.set(true);
		const go = vi.fn(async () => {});
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		const st = get(confirmModalState);
		expect(st.options).toMatchObject({ title: 'Unsaved changes', confirmText: 'Discard', confirmStyle: 'danger', cancelText: 'Stay' });
		expect(st.options!.alternateText).toBeUndefined();
		closeConfirmModal(true); // Discard
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o'));
		expect(get(pageUnsaved)).toBe(false);
	});

	it("guardNavigation: a page's own Save is used (and a failed one stays); the draft is saved first", async () => {
		const pageSaveFn = vi.fn(async () => false);
		pageUnsaved.set(true);
		setPageSave(pageSaveFn);
		begin('d');
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8 });
		const go = vi.fn(async () => {});
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		expect(get(confirmModalState).options).toMatchObject({ confirmText: 'Save', alternateText: 'Discard', cancelText: 'Stay' });
		closeConfirmModal(true);
		await vi.waitFor(() => expect(pageSaveFn).toHaveBeenCalledTimes(1));
		await flush();
		expect(api.saveDashboard).toHaveBeenCalledTimes(1);
		expect(go).not.toHaveBeenCalled(); // the page's save failed (it shows why): stay
		expect(get(pageUnsaved)).toBe(true);

		pageSaveFn.mockResolvedValue(true);
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		closeConfirmModal(true);
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o'));
		expect(api.saveDashboard).toHaveBeenCalledTimes(1); // the draft was already clean
		setPageSave(null);
	});
});

describe('leave prompt: page hooks and a leave in progress (Batch A fix round 1)', () => {
	it("a page's Save hook survives the old page's destroy after the new page registered its own", async () => {
		const oldSave = vi.fn(async () => true);
		const newSave = vi.fn(async () => true);
		const disposeOld = setPageSave(oldSave);
		// Svelte creates the incoming page before destroying the outgoing one.
		const disposeNew = setPageSave(newSave);
		disposeOld();
		pageUnsaved.set(true);
		const go = vi.fn(async () => {});
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		expect(get(confirmModalState).options).toMatchObject({ confirmText: 'Save', alternateText: 'Discard' });
		closeConfirmModal(true);
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o'));
		expect(newSave).toHaveBeenCalledTimes(1);
		expect(oldSave).not.toHaveBeenCalled();
		// Its own disposer does clear it.
		disposeNew();
		pageUnsaved.set(true);
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		expect(get(confirmModalState).options).toMatchObject({ confirmText: 'Discard' });
		expect(get(confirmModalState).options!.alternateText).toBeUndefined();
	});

	it("a navigation while the prompt's Save is in flight is cancelled quietly: no second prompt, no Discard racing the save", async () => {
		begin('d');
		apply('1', setName('mine'));
		let land!: (v: { revision: number }) => void;
		vi.mocked(api.saveDashboard).mockReturnValue(new Promise((r) => (land = r)));
		const go = vi.fn(async () => {});
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		closeConfirmModal(true); // Save
		await vi.waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		const second = { willUnload: false, to: { url: new URL('http://localhost/e') }, cancel: vi.fn() };
		expect(guardNavigation(second, go)).toBe(true);
		expect(second.cancel).toHaveBeenCalled();
		expect(get(confirmModalState).isOpen).toBe(false);
		land({ revision: 8 });
		await vi.waitFor(() => expect(go).toHaveBeenCalledWith('/o'));
		expect(go).toHaveBeenCalledTimes(1);
		expect(get(dirty)).toBe(false);
		// The leave is over: a later navigation is guarded as usual again.
		apply('2', setName('again'));
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/e') }, cancel: vi.fn() }, go);
		expect(get(confirmModalState).isOpen).toBe(true);
	});

	it('a failed Save ends the leave too: the next navigation asks again', async () => {
		begin('d');
		apply('1', setName('mine'));
		vi.mocked(api.saveDashboard).mockRejectedValue(new Error('Network down'));
		const go = vi.fn(async () => {});
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		closeConfirmModal(true);
		await vi.waitFor(() => expect(api.saveDashboard).toHaveBeenCalledTimes(1));
		await flush();
		guardNavigation({ willUnload: false, to: { url: new URL('http://localhost/o') }, cancel: vi.fn() }, go);
		expect(get(confirmModalState).isOpen).toBe(true);
	});
});

describe('sign-out', () => {
	it('a 401 during save parks the draft; signing in and editing restores it', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		apply('2', (d) => resizeNode(d, 'f1', 10, 6));
		const mine = draft();
		const err = vi.spyOn(toast, 'error');
		vi.mocked(api.saveDashboard).mockImplementation(async () => {
			isAuthenticated.set(false); // what the session-expired handler does before the throw
			throw withHttpStatus(new Error(SIGNED_OUT_TEXT), 401);
		});
		expect(await save()).toBe('error');
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
		expect(get(parkedDraft)?.draft).toBe(mine);
		// Its banner says it (Task 74: no second toast saying the same as the banner and the signed-out toast).
		expect(err).not.toHaveBeenCalled();

		render(ParkedDraftBanner);
		expect(screen.getByRole('alert').textContent).toMatch(/You were signed out — sign in to save your changes/);

		isAuthenticated.set(true);
		expect(get(parkedDraft)).not.toBeNull(); // kept until edit mode is entered
		expect(await enableEditMode()).toBe(true);
		const s = get(session)!;
		expect(s.draft).toBe(mine);
		expect(s.baseRevision).toBe(7);
		expect(s.undo.length).toBe(2);
		expect(get(dirty)).toBe(true);
		expect(get(parkedDraft)).toBeNull();
		await flush();
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('while changes to another dashboard are kept, editing a second one is refused in words, so a second expiry never replaces them (Task 9.34, A34-2)', async () => {
		vi.mocked(api.getConfig).mockImplementation(async () => doc()); // read again at each sign-out and sign-in
		await enableEditMode();
		apply('1', setName('mine'));
		const mine = draft();
		isAuthenticated.set(false); // the sign-in ran out
		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(layoutDoc)?.dashboards).toHaveLength(2));
		const err = vi.spyOn(toast, 'error');

		setRoute('other');
		expect(await enableEditMode()).toBe(false);
		expect(get(session)).toBeNull();
		expect(get(editMode)).toBe(false);
		expect(err).toHaveBeenCalledTimes(1);
		expect(err).toHaveBeenCalledWith(
			'You still have unsaved changes to "D", kept from before you were signed out. Open "D" and click the pencil in the top bar to save them, or click Discard at the top of this page. Then you can edit this dashboard.',
			0 // stays until closed: it says 2 things to do
		);
		isAuthenticated.set(false); // and again
		isAuthenticated.set(true);
		await vi.waitFor(() => expect(get(layoutDoc)?.dashboards).toHaveLength(2));
		expect(get(parkedDraft)?.draft).toBe(mine);

		// Discarded: the second dashboard can be edited.
		const gone = discardParked();
		await flush();
		closeConfirmModal(true);
		expect(await gone).toBe(true);
		expect(await enableEditMode()).toBe(true);
		expect(get(session)?.dashboardId).toBe('other');
	});

	it('the unload guard prompts while a draft is parked, and not when nothing is dirty or parked', async () => {
		const evt = () => {
			const e = new Event('beforeunload', { cancelable: true }) as BeforeUnloadEvent;
			const pd = vi.spyOn(e, 'preventDefault');
			return { e, pd };
		};
		// Nothing dirty or parked: no prompt.
		begin('d');
		const a = evt();
		guardUnload(a.e);
		expect(a.pd).not.toHaveBeenCalled();
		// Dirty live session: prompt.
		await enableEditMode();
		apply('1', setName('mine'));
		const b = evt();
		guardUnload(b.e);
		expect(b.pd).toHaveBeenCalled();
		// Signed out: the draft is parked, the live session is gone, still prompt.
		isAuthenticated.set(false);
		expect(get(session)).toBeNull();
		expect(get(parkedDraft)).not.toBeNull();
		const c = evt();
		guardUnload(c.e);
		expect(c.pd).toHaveBeenCalled();
	});

	it('a clean session ends silently on sign-out', async () => {
		await enableEditMode();
		isAuthenticated.set(false);
		expect(get(session)).toBeNull();
		expect(get(parkedDraft)).toBeNull();
	});

	it('logout with unsaved changes asks first; Keep editing stays signed in', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		const out = logout();
		await flush();
		const st = get(confirmModalState);
		expect(st.isOpen).toBe(true);
		expect(st.options?.alternateText).toBe('Discard');
		closeConfirmModal(false); // Keep editing
		expect(await out).toBe(false);
		expect(api.logout).not.toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(true);
		expect(get(editMode)).toBe(true);
		expect(get(dirty)).toBe(true);

		const out2 = logout();
		await flush();
		closeConfirmModal('alternate'); // Discard
		expect(await out2).toBe(true);
		expect(api.logout).toHaveBeenCalled();
		expect(get(isAuthenticated)).toBe(false);
		expect(get(parkedDraft)).toBeNull();
	});
});

describe('idle timeout', () => {
	it('an idle timeout with a dirty draft prompts and never discards', async () => {
		vi.useFakeTimers();
		vi.mocked(api.getDashboardSettings).mockResolvedValue({
			overrides: {}, revision: 1, effective: { editIdleTimeoutMinutes: 1 }
		} as never);
		initEditModeIdleWatcher();
		await enableEditMode();
		apply('1', setName('mine'));
		await vi.advanceTimersByTimeAsync(61_000);
		const st = get(confirmModalState);
		expect(st.isOpen).toBe(true);
		expect(st.options?.alternateText).toBe('Discard');
		// Left alone for hours: still asking, nothing discarded.
		await vi.advanceTimersByTimeAsync(5 * 60 * 60 * 1000);
		expect(get(editMode)).toBe(true);
		expect(get(dirty)).toBe(true);
		expect(api.saveDashboard).not.toHaveBeenCalled();
		closeConfirmModal(false); // Keep editing
		await vi.advanceTimersByTimeAsync(0);
		expect(get(editMode)).toBe(true);
		expect(get(dirty)).toBe(true);

		// A clean draft ends silently as before.
		await discard({ confirm: false });
		await vi.advanceTimersByTimeAsync(61_000);
		expect(get(confirmModalState).isOpen).toBe(false);
		expect(get(editMode)).toBe(false);
		expect(get(session)).toBeNull();
	});
});

describe('save races', () => {
	function deferred<T>() {
		let resolve!: (v: T) => void;
		let reject!: (e: unknown) => void;
		const promise = new Promise<T>((res, rej) => {
			resolve = res;
			reject = rej;
		});
		return { promise, resolve, reject };
	}

	it('a save of an unchanged-meanwhile draft keeps the SAME draft object', async () => {
		begin('d');
		apply('1', setName('one'));
		const sent = draft();
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [clone({ ...sent, revision: 8 })] };
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		expect(await save()).toBe('saved');
		const s = get(session)!;
		expect(s.draft).toBe(sent);
		expect(s.saved).toBe(sent);
		expect(s.baseRevision).toBe(8);
		expect(s.draft.revision).toBe(8);
		expect(get(dirty)).toBe(false);
	});

	it('a server copy that differs from what was sent still replaces the draft', async () => {
		begin('d');
		apply('1', setName('one'));
		const sent = draft();
		const fresh: TreeConfig = { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...clone(sent), revision: 8, name: 'normalised' }] };
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		await save();
		expect(draft()).not.toBe(sent);
		expect(draft().name).toBe('normalised');
	});

	it('leaving edit mode while a save is in flight waits for it; no Discard prompt after it saved', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		const sent = draft();
		const d = deferred<{ revision: number; layout: TreeConfig }>();
		vi.mocked(api.saveDashboard).mockReturnValue(d.promise);
		const saving = save();
		const off = disableEditMode();
		await flush();
		expect(get(confirmModalState).isOpen).toBe(false); // not asked while the save is unresolved
		d.resolve({ revision: 8, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [clone({ ...sent, revision: 8 })] } });
		await saving;
		expect(await off).toBe(true);
		expect(get(confirmModalState).isOpen).toBe(false);
		expect(get(session)).toBeNull();
		expect(get(toast).map((t) => t.message)).toContain(`Saved "${sent.name}"`);
	});

	it('Discard pressed while a save is in flight says the changes were already saved', async () => {
		begin('d');
		apply('1', setName('mine'));
		const sent = draft();
		const d = deferred<{ revision: number; layout: TreeConfig }>();
		vi.mocked(api.saveDashboard).mockReturnValue(d.promise);
		const saving = save();
		const dropping = discard();
		await flush();
		expect(get(confirmModalState).isOpen).toBe(false);
		d.resolve({ revision: 8, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [clone({ ...sent, revision: 8 })] } });
		await saving;
		expect(await dropping).toBe(true);
		expect(get(toast).at(-1)?.message).toMatch(/already saved, so there was nothing to discard/);
		expect(draft().name).toBe('D'); // the saved state, not the pre-save one
		expect(nodeName('a')).toBe('mine');
		expect(get(dirty)).toBe(false);
	});

	it('Discard chosen in the leave prompt while a save started meanwhile reports it truthfully', async () => {
		await enableEditMode();
		apply('1', setName('mine'));
		const sent = draft();
		const off = disableEditMode();
		await flush();
		expect(get(confirmModalState).isOpen).toBe(true);
		const d = deferred<{ revision: number; layout: TreeConfig }>();
		vi.mocked(api.saveDashboard).mockReturnValue(d.promise);
		const saving = save(); // e.g. a keyboard shortcut reached Save
		closeConfirmModal('alternate');
		await flush();
		expect(get(session)).not.toBeNull(); // waits for the save
		d.resolve({ revision: 8, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [clone({ ...sent, revision: 8 })] } });
		await saving;
		expect(await off).toBe(true);
		expect(get(toast).at(-1)?.message).toMatch(/already saved/);
	});

	it('a newer layout revision rebases a CLEAN session, visibly', async () => {
		begin('d');
		const theirs = { ...dash(), revision: 9, name: 'theirs' };
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [theirs] } as unknown as Config);
		await flush();
		const s = get(session)!;
		expect(s.baseRevision).toBe(9);
		expect(s.draft.name).toBe('theirs');
		expect(s.saved).toBe(s.draft);
		expect(get(dirty)).toBe(false);
		expect(get(toast).at(-1)?.message).toMatch(/changed somewhere else/);
	});

	it('a dirty session is left alone (its save will conflict)', async () => {
		begin('d');
		apply('1', setName('mine'));
		const mine = draft();
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(), revision: 9, name: 'theirs' }] } as unknown as Config);
		await flush();
		expect(draft()).toBe(mine);
		expect(get(session)!.baseRevision).toBe(7);
	});

	it('our own save does not trigger a rebase toast', async () => {
		begin('d');
		apply('1', setName('one'));
		const sent = draft();
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 8, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [clone({ ...sent, revision: 8 })] }
		});
		await save();
		await flush();
		expect(draft()).toBe(sent);
		expect(get(toast).map((t) => t.message).join('|')).not.toMatch(/changed somewhere else/);
	});
});

function clone<T>(v: T): T {
	return JSON.parse(JSON.stringify(v)) as T;
}
function nodeName(id: string): string | undefined {
	const n = draft().tabs[0].items.find((c) => c.id === id) as { name?: string } | undefined;
	return n?.name;
}

// The Undo toast acts only while its change is the latest one. Which session writes count as a
// change (the edit counter moves) and which do not (a save, an absorbed settings save): a later
// write that forgot to count would let a toast undo a different change.
describe('undoToast: what counts as a later change', () => {
	const cases: { name: string; after: () => Promise<unknown> | unknown; undoes: boolean }[] = [
		{ name: 'nothing', after: () => {}, undoes: true },
		{ name: 'apply', after: () => apply('Other', setName('other')), undoes: false },
		{ name: 'undo', after: () => undo(), undoes: false },
		{ name: 'undo then redo (back to the same draft)', after: () => { undo(); redo(); }, undoes: false },
		{ name: 'discard', after: () => discard({ confirm: false }), undoes: false },
	];
	for (const c of cases)
		it(`${c.name}: ${c.undoes ? 'the toast undoes its change' : 'the toast says so and changes nothing'}`, async () => {
			begin('d');
			const before = draft();
			expect(apply('Rename', setName('renamed'))).toBe(true);
			undoToast('Renamed', before);
			const action = get(toast).find((t) => t.action?.label === 'Undo')!.action!;
			await c.after();
			const was = get(session)!;
			const info = vi.spyOn(toast, 'info');
			action.onClick();
			if (c.undoes) {
				expect(get(session)!.undo.length).toBe(was.undo.length - 1);
				expect((draft().tabs[0].items[0] as { name: string }).name).toBe('a');
				expect(info).not.toHaveBeenCalled();
			} else {
				expect(get(session)).toBe(was);
				expect(info).toHaveBeenCalledWith(expect.stringMatching(/already undone, or other changes came after it/));
			}
			info.mockRestore();
		});
});

// Task 9.98 (F2): a message's Undo is there only while it can undo. Leaving edit mode, or editing another
// dashboard, takes the button away; the message itself stays its time out.
describe('undoToast: the Undo button goes when its editing ends', () => {
	const shown = () => get(toast).find((t) => t.message === 'Renamed');
	function renamed() {
		begin('d');
		const before = draft();
		expect(apply('Rename', setName('renamed'))).toBe(true);
		undoToast('Renamed', before);
		expect(shown()?.action?.label).toBe('Undo');
	}
	it('Save, then leaving edit mode: the message stays, without Undo', async () => {
		renamed();
		const fresh = JSON.parse(JSON.stringify({ ...doc(), dashboards: [{ ...draft(), revision: 8 }, doc().dashboards[1]] })) as TreeConfig;
		vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 8, layout: fresh });
		expect(await save()).toBe('saved');
		expect(shown()?.action?.label).toBe('Undo'); // still editing: as before
		expect(await end()).toBe(true);
		expect(shown()).toBeTruthy();
		expect(shown()?.action).toBeUndefined();
	});
	it('editing starts again on the same dashboard: the old message offers no Undo', () => {
		renamed();
		abandon();
		begin('d');
		expect(shown()?.action).toBeUndefined();
	});
	it('another message\'s button (not an Undo) is left alone', () => {
		renamed();
		toast.add({ type: 'success', message: 'Copied', action: { label: 'Open', onClick: () => {} } });
		abandon();
		expect(get(toast).find((t) => t.message === 'Copied')?.action?.label).toBe('Open');
	});
});

describe('cross-dashboard move: Undo only while safe (decision 5)', () => {
	// d moved tile a to "other" (its tab "OT"): d went 7 -> 8, other 1 -> 2.
	const otherBefore = (): TreeDashboard => ({ id: 'other', name: 'O', path: '/o', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 'ot', name: 'OT', stopsStatusChecks: false, items: [] }] });
	function afterMoveDoc(dRev = 8, oRev = 2): TreeConfig {
		const d = dash();
		const a = d.tabs[0].items.shift()!;
		const o = otherBefore();
		o.tabs[0].items.push(a);
		return { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...d, revision: dRev }, { ...o, revision: oRev }] };
	}
	function moved(): CrossMove {
		config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dash(), otherBefore()] } as Config);
		begin('d');
		const layout = afterMoveDoc();
		config.set(layout as Config);
		expect(rebaseCleanSession(layout)).toBe(true);
		const m: CrossMove = {
			label: 'the tile', where: '"O \u203a OT"', nodeIds: ['a'],
			source: { id: 'd', revisionAfter: 8, before: dash() },
			target: { id: 'other', revisionAfter: 2, before: otherBefore() }
		};
		recordCrossMove(m);
		return m;
	}
	const setB = (n: string) => (d: TreeDashboard) => updateNode(d, 'b', { name: n } as Partial<TreeItem>);
	const restored = (): TreeConfig => ({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...dash(), revision: 9 }, { ...otherBefore(), revision: 3 }] });

	it('crossMove undoable only while clean with empty stack', async () => {
		const m = moved();
		expect(get(session)!.crossMove).toBe(m);
		expect(get(crossMoveUndoable)).toBe(true);
		apply('1', setB('one'));
		expect(get(crossMoveUndoable)).toBe(false);
		// Pressing Undo now takes back the edit, never the move.
		undo();
		expect(api.undoTransfer).not.toHaveBeenCalled();
		// Undo the edit, then make the same change by hand: clean again but the stack is not empty.
		apply('2', setB('two'));
		apply('3', setB('b'));
		expect(get(dirty)).toBe(false);
		expect(get(crossMoveUndoable)).toBe(false);
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Can't undo the move yet: "D" has changes made after it\. .*The tile is still on "O \u203a OT"\.$/));
		expect(api.undoTransfer).not.toHaveBeenCalled();
	});

	it('an edit then undo back makes it undoable again', () => {
		moved();
		apply('1', setB('one'));
		expect(get(crossMoveUndoable)).toBe(false);
		undo();
		expect(get(dirty)).toBe(false);
		expect(get(session)!.undo.length).toBe(0);
		expect(get(crossMoveUndoable)).toBe(true);
		// Discard after edits: the same.
		apply('1', setB('one'));
		apply('2', setB('two'));
		return discard({ confirm: false }).then(() => expect(get(crossMoveUndoable)).toBe(true));
	});

	it('save drops it', async () => {
		const m = moved();
		apply('1', setB('one'));
		const sent = draft();
		vi.mocked(api.saveDashboard).mockResolvedValue({
			revision: 9, layout: { format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...sent, revision: 9 }, { ...otherBefore(), revision: 2 }] }
		});
		expect(await save()).toBe('saved');
		expect(get(session)!.crossMove).toBeUndefined();
		// Undoing back to the moved state does not bring it back: that would put back an older dashboard.
		undo();
		expect(get(crossMoveUndoable)).toBe(false);
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Can't undo the move any more: "D" has been saved, reloaded or closed since\./));
		expect(api.undoTransfer).not.toHaveBeenCalled();
	});

	it('background rebase to a newer revision drops it', async () => {
		moved();
		config.set(afterMoveDoc(10, 2) as Config);
		await flush();
		expect(get(session)!.baseRevision).toBe(10);
		expect(get(session)!.crossMove).toBeUndefined();
		expect(get(crossMoveUndoable)).toBe(false);
	});

	it('the other dashboard changed (seen in the layout held here): refused by name, nothing sent', async () => {
		const m = moved();
		config.set(afterMoveDoc(8, 5) as Config);
		await flush();
		const err = vi.spyOn(toast, 'error');
		undo();
		await flush();
		expect(err).toHaveBeenCalledWith("Can't undo the move: \"O\" was changed after it. The tile is still on \"O \u203a OT\".");
		expect(api.undoTransfer).not.toHaveBeenCalled();
		expect(get(session)!.crossMove).toBeUndefined();
		expect(m.source.id).toBe('d');
	});

	it('undo calls undoTransfer once even if pressed twice', async () => {
		const m = moved();
		let answer!: (v: Awaited<ReturnType<typeof api.undoTransfer>>) => void;
		vi.mocked(api.undoTransfer).mockReturnValue(new Promise((r) => { answer = r; }));
		undo();
		undo();
		const third = undoCrossMove(m);
		expect(api.undoTransfer).toHaveBeenCalledTimes(1);
		expect(api.undoTransfer).toHaveBeenCalledWith({
			source: { id: 'd', revision: 8, dashboard: dash() },
			target: { id: 'other', revision: 2, dashboard: otherBefore() }
		});
		const ok = vi.spyOn(toast, 'success');
		answer({ sourceRevision: 9, targetRevision: 3, layout: restored() });
		expect(await third).toBe(true);
		expect(ok).toHaveBeenCalledWith('Moved the tile back from "O \u203a OT"');
		expect(get(session)!.baseRevision).toBe(9);
		expect(draft().tabs[0].items.map((n) => n.id)).toContain('a');
		expect([...get(selectedNodes)]).toEqual(['a']);
		// Redo is never offered for it, and it can't be undone again.
		expect(get(session)!.redo).toEqual([]);
		expect(get(crossMoveUndoable)).toBe(false);
		undo();
		await flush();
		expect(api.undoTransfer).toHaveBeenCalledTimes(1);
	});

	it('409 says which dashboard and moves nothing', async () => {
		moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(new ConflictError('other', 4, "Can't undo the move: the dashboard \"O\" has changed since. Nothing was changed.", 'O'));
		vi.mocked(api.getConfig).mockRejectedValue(new Error('offline'));
		const err = vi.spyOn(toast, 'error');
		const before = get(session)!;
		undo();
		await flush();
		await flush();
		expect(err).toHaveBeenCalledWith("Can't undo the move: \"O\" was changed after it. The tile is still on \"O \u203a OT\".");
		expect(get(session)!.draft).toBe(before.draft);
		expect(get(session)!.baseRevision).toBe(8);
		expect(get(session)!.crossMove).toBeUndefined();
		expect(get(crossMoveUndoable)).toBe(false);
	});

	it('a refusal (400) is said as the server says it, and Undo is no longer offered (it would be refused again)', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(withHttpStatus(new Error('Can\'t undo the move: it would change the name of the dashboard "O", which a move never changes. Nothing was changed.'), 400));
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err.mock.calls.at(-1)![0]).toMatch(/^Can't undo the move: it would change the name of the dashboard "O".* The tile is still on "O \u203a OT"\.$/);
		expect(get(session)!.crossMove).toBeUndefined();
		expect(get(crossMoveUndoable)).toBe(false);
	});

	it('a server error HOPS wrote itself (5xx with its error body) is said, and Undo stays offered to try again', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(withHttpStatus(withHopsAnswer(new Error('HOPS hit a problem. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).')), 500));
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err.mock.calls.at(-1)![0]).toBe("Can't undo the move: HOPS hit a problem. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts). The tile is still on \"O \u203a OT\".");
		expect(get(session)!.crossMove).toBe(m);
		expect(get(crossMoveUndoable)).toBe(true);
	});

	it.each([
		['a proxy 502', 502, false],
		['a proxy 503', 503, false],
		['a gateway timeout 504', 504, false],
		['a bare 500 (no HOPS error body)', 500, false],
		['a 502 even with a JSON error body', 502, true]
	])('%s is an UNKNOWN result: its Undo goes, it says so and reloads (never "still on")', async (_name, status, body) => {
		const m = moved();
		const e = new Error('HOPS hit a problem. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).');
		vi.mocked(api.undoTransfer).mockRejectedValue(withHttpStatus(body ? withHopsAnswer(e) : e, status));
		vi.mocked(api.getConfig).mockClear();
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		const said = err.mock.calls.at(-1)![0] as string;
		expect(said).not.toContain(String(status)); // no web code in a message (A26-4)
		expect(said).toMatch(/^An error came from between this browser and HOPS, not from HOPS itself\. HOPS can't tell whether the move was undone.*where the tile is now\.$/);
		expect(said).not.toMatch(/still on/);
		expect(api.getConfig).toHaveBeenCalled();
		expect(get(session)!.crossMove).toBeUndefined();
		expect(get(crossMoveUndoable)).toBe(false);
	});

	it('HOPS\'s own 503 (with its body) is a refusal, not an unknown result', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(withHttpStatus(withHopsAnswer(new Error('HOPS is starting.')), 503));
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err.mock.calls.at(-1)![0]).toMatch(/^Can't undo the move: HOPS is starting\. The tile is still on "O \u203a OT"\.$/);
		expect(get(session)!.crossMove).toBe(m);
	});

	it('no HTTP answer (a network failure): the move may have been undone, so its Undo goes, it says so and reloads', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(new TypeError('Failed to fetch'));
		vi.mocked(api.getConfig).mockClear();
		vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err.mock.calls.at(-1)![0]).toBe("No clear answer came back from HOPS. HOPS can't tell whether the move was undone, so the dashboards are being reloaded to show where the tile is now.");
		expect(err.mock.calls.at(-1)![0]).not.toMatch(/still on/);
		expect(api.getConfig).toHaveBeenCalled();
		expect(get(session)!.crossMove).toBeUndefined();
		expect(get(crossMoveUndoable)).toBe(false);
		// The toast's Undo again: never resent, and says why.
		expect(await undoCrossMove(m)).toBe(false);
		expect(api.undoTransfer).toHaveBeenCalledTimes(1);
		expect(err.mock.calls.at(-1)![0]).toMatch(/^Can't undo the move again: its last Undo got no clear answer/);
	});

	it('the "reloaded after the Undo" notice is for that reload only: a later change elsewhere is called that', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(new TypeError('Failed to fetch'));
		// The server never ran the undo: the reload brings the dashboard back at the revision the move left.
		vi.mocked(api.getConfig).mockResolvedValue(afterMoveDoc(8, 2) as Config);
		expect(await undoCrossMove(m)).toBe(false);
		for (let i = 0; i < 5; i++) await flush();
		expect(api.getConfig).toHaveBeenCalled();
		expect(get(session)!.baseRevision).toBe(8);
		// Later, another browser saves this dashboard: the notice says so, not "reloaded after the Undo".
		const info = vi.spyOn(toast, 'info');
		config.set(afterMoveDoc(9, 2) as Config);
		await flush();
		expect(get(session)!.baseRevision).toBe(9);
		expect(info).toHaveBeenCalledWith('This dashboard was changed somewhere else; you are now editing the latest version.');
		expect(info).not.toHaveBeenCalledWith(expect.stringMatching(/reloaded after the Undo/));
	});

	it('when the reload does follow the undone dashboard, it says it was reloaded after the Undo', async () => {
		const m = moved();
		vi.mocked(api.undoTransfer).mockRejectedValue(new TypeError('Failed to fetch'));
		vi.mocked(api.getConfig).mockResolvedValue(restored() as Config);
		const info = vi.spyOn(toast, 'info');
		expect(await undoCrossMove(m)).toBe(false);
		for (let i = 0; i < 5; i++) await flush();
		expect(get(session)!.baseRevision).toBe(9);
		expect(info).toHaveBeenCalledWith('The dashboards were reloaded after the Undo: you are now editing this dashboard as it is stored now.');
	});

	it('the held layout showing the other dashboard changed turns Undo off before it is pressed', () => {
		moved();
		expect(get(crossMoveUndoable)).toBe(true);
		const doc = afterMoveDoc(8, 5);
		config.set(doc as Config);
		expect(get(crossMoveUndoable)).toBe(false);
	});

	it('an edit during the busy state is refused', async () => {
		moved();
		let answer!: (v: Awaited<ReturnType<typeof api.undoTransfer>>) => void;
		vi.mocked(api.undoTransfer).mockReturnValue(new Promise((r) => { answer = r; }));
		const pending = undoCrossMove();
		expect(get(sessionBusy)).toBe(UNDOING_MOVE);
		const info = vi.spyOn(toast, 'info');
		const was = get(session)!;
		expect(apply('edit', setB('busy'))).toBe(false);
		undo();
		redo();
		expect(get(session)).toBe(was);
		expect(info).toHaveBeenCalledWith('Undoing the move\u2026 Wait for it to finish, then try again.');
		expect(api.saveDashboard).not.toHaveBeenCalled();
		answer({ sourceRevision: 9, targetRevision: 3, layout: restored() });
		expect(await pending).toBe(true);
		expect(get(sessionBusy)).toBeNull();
		// Free again: the draft is the restored one and edits go on.
		expect(draft().tabs[0].items.map((n) => n.id)).toContain('a');
		expect(apply('edit', setB('after'))).toBe(true);
	});

	it('the busy state always ends: on an error, on a 409, and on a timeout', async () => {
		moved();
		vi.mocked(api.undoTransfer).mockRejectedValueOnce(withHttpStatus(withHopsAnswer(new Error('boom')), 500));
		expect(await undoCrossMove()).toBe(false);
		expect(get(sessionBusy)).toBeNull();
		expect(get(crossMoveUndoable)).toBe(true);
		vi.mocked(api.undoTransfer).mockRejectedValueOnce(new ConflictError('other', 4, 'x', 'O'));
		vi.mocked(api.getConfig).mockRejectedValue(new Error('offline'));
		expect(await undoCrossMove()).toBe(false);
		expect(get(sessionBusy)).toBeNull();

		// No answer at all: after the timeout the editor is freed, saying so, and the layout reloads.
		moved();
		vi.useFakeTimers();
		vi.mocked(api.undoTransfer).mockReturnValue(new Promise(() => {}));
		vi.mocked(api.getConfig).mockClear();
		const err = vi.spyOn(toast, 'error');
		const pending = undoCrossMove();
		expect(get(sessionBusy)).toBe(UNDOING_MOVE);
		expect(CROSS_UNDO_TIMEOUT_MS).toBeLessThanOrEqual(30_000);
		await vi.advanceTimersByTimeAsync(CROSS_UNDO_TIMEOUT_MS);
		expect(await pending).toBe(false);
		expect(get(sessionBusy)).toBeNull();
		expect(err).toHaveBeenCalledWith(expect.stringMatching(/^Undoing the move is taking too long.*HOPS can't tell whether the move was undone.*where the tile is now\.$/));
		expect(api.getConfig).toHaveBeenCalled();
		expect(get(session)!.crossMove).toBeUndefined();
		expect(apply('edit', setB('free'))).toBe(true);
		vi.useRealTimers();
	});

	it('a late success after the timeout is never applied over a newer layout: it is said and the layout reloaded', async () => {
		const m = moved();
		vi.useFakeTimers();
		let answer!: (v: Awaited<ReturnType<typeof api.undoTransfer>>) => void;
		vi.mocked(api.undoTransfer).mockReturnValue(new Promise((r) => { answer = r; }));
		vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
		const pending = undoCrossMove(m);
		await vi.advanceTimersByTimeAsync(CROSS_UNDO_TIMEOUT_MS);
		expect(await pending).toBe(false);
		// The toast's Undo now: never resent.
		const err = vi.spyOn(toast, 'error');
		expect(await undoCrossMove(m)).toBe(false);
		expect(err.mock.calls.at(-1)![0]).toMatch(/^Can't undo the move again: its last Undo got no clear answer/);
		// The user edits, and a newer layout arrives (another write) before the late answer.
		expect(apply('edit', setB('mine'))).toBe(true);
		const newer = afterMoveDoc(12, 6);
		config.set(newer as Config);
		vi.mocked(api.getConfig).mockClear();
		const info = vi.spyOn(toast, 'info');
		answer({ sourceRevision: 9, targetRevision: 3, layout: restored() });
		await vi.advanceTimersByTimeAsync(0);
		expect(info).toHaveBeenCalledWith('The move was undone after all; the dashboards have been reloaded.');
		expect(api.getConfig).toHaveBeenCalled();
		// The late document was not taken: the newer one is still held, and the edit is kept, unsaved.
		expect(get(layoutDoc)).toBe(get(config));
		expect(get(layoutDoc)!.dashboards[0].revision).toBe(12);
		expect(get(layoutDoc)!.dashboards[1].revision).toBe(6);
		expect(get(dirty)).toBe(true);
		expect(get(session)!.baseRevision).toBe(8);
		expect((draft().tabs[0].items.find((n) => n.id === 'b') as { name: string }).name).toBe('mine');
		vi.useRealTimers();
	});

	it('a late refusal after the timeout says the move was not undone', async () => {
		const m = moved();
		vi.useFakeTimers();
		let fail!: (e: unknown) => void;
		vi.mocked(api.undoTransfer).mockReturnValue(new Promise((_r, j) => { fail = j; }));
		vi.mocked(api.getConfig).mockReturnValue(new Promise(() => {}));
		const pending = undoCrossMove(m);
		await vi.advanceTimersByTimeAsync(CROSS_UNDO_TIMEOUT_MS);
		await pending;
		const info = vi.spyOn(toast, 'info');
		fail(new ConflictError('other', 4, 'x', 'O'));
		await vi.advanceTimersByTimeAsync(0);
		expect(info).toHaveBeenCalledWith('The move was not undone after all: the tile is still on "O \u203a OT".');
		vi.useRealTimers();
	});

	it('parking a draft drops it', () => {
		moved();
		apply('1', setB('one'));
		expect(park()).toBe(true);
		const parked = get(parkedDraft)!;
		expect(parked.undo.length).toBe(1);
		expect(parked.crossMove).toBeUndefined();
	});
});
