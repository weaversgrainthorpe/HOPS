import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { boxOf } from '$lib/layout/geometry';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

import EditorDialogs from './EditorDialogs.svelte';
import FolderEditModal from './FolderEditModal.svelte';
import { editorDialog, editorMenu } from '$lib/editor/editorUi';
import { editMode } from '$lib/stores/editMode';
import { dirty, session, undo } from '$lib/stores/editSession';
import { setLayout, resetEditor, startSession, draft, nodeIn, home, answerConfirm, p, noRequestsButSettingsRead, folder, tile, at } from './editorTestKit';
import type { FolderItem, TileItem } from '$lib/types/layout';
import { folderMinCells } from '$lib/layout/geometry';
import { resetStatusBaseCache } from '$lib/stores/statusCheckBase';
import { pictureList, pictureRow, pictureUsage } from '../../../test/pictureListFixture';

let fetchSpy: ReturnType<typeof vi.fn>;
beforeEach(() => {
  resetEditor();
  setLayout();
  startSession();
  editMode.set(true);
  resetStatusBaseCache();
  fetchSpy = vi.fn(() => Promise.reject(new Error('no network in tests')));
  vi.stubGlobal('fetch', fetchSpy);
});
afterEach(() => {
  vi.unstubAllGlobals();
  editorDialog.set(null);
  editMode.set(false);
});

async function show(d: Parameters<typeof editorDialog.set>[0]) {
  render(EditorDialogs, { tabId: 't1' });
  editorDialog.set(d);
  await tick();
}



describe('FolderEditModal', () => {
  it('shows the folder fields and returns them on Save', async () => {
    const onSave = vi.fn();
    const f = { ...(nodeIn(home(), 'f1') as FolderItem), color: '#112233', opacity: 0.5, textColor: 'dark' as const };
    render(FolderEditModal, { folder: f, onSave, onCancel: vi.fn() });
    const name = screen.getByLabelText(/^Name/) as HTMLInputElement;
    expect(name.value).toBe('F1');
    await fireEvent.input(name, { target: { value: 'Media' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Minimised' }));
    expect(screen.queryByLabelText('Layout')).toBeNull(); // folders always flow; no layout
    await fireEvent.click(screen.getByLabelText('Title bar'));
    await fireEvent.click(screen.getByRole('radio', { name: 'Folder with paper' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({
      name: 'Media', folder: expect.objectContaining({ open: false, showTitle: false, shape: 'folder-paper' }),
      color: '#112233', opacity: 0.5, textColor: 'dark'
    }));
    const patch = onSave.mock.calls[0][0];
    expect(patch).not.toHaveProperty('layout');
    expect(patch).not.toHaveProperty('placement');
    expect(patch).not.toHaveProperty('content');
  });

  it('a blank name is refused visibly', async () => {
    const onSave = vi.fn();
    render(FolderEditModal, { folder: nodeIn(home(), 'f1') as FolderItem, onSave, onCancel: vi.fn() });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: '  ' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toMatch(/needs a name/i);
  });
});

describe('EditorDialogs (the dialogs edit the draft only)', () => {
  it('a FolderEditModal save updates the draft only — no api call', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Renamed' } });
    await fireEvent.click(screen.getByRole('radio', { name: 'Minimised' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    const f = nodeIn(draft(), 'f1') as FolderItem;
    expect(f.name).toBe('Renamed');
    expect(f.folder.open).toBe(false);
    expect(boxOf(f as never)).toEqual(p(0, 2, 8, 6));
    expect(get(dirty)).toBe(true);
    noRequestsButSettingsRead(fetchSpy);
    expect(get(editorDialog)).toBeNull();
  });

  it('A folder icon survives the real save path into the draft; 2 × 2 removes the field', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.click(screen.getByRole('radio', { name: 'A folder icon' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.minimisedIcon).toBe('own');
    editorDialog.set({ kind: 'folder', id: 'f1'  });
    await tick();
    expect(screen.getByRole('radio', { name: 'A folder icon' })).toBeChecked();
    await fireEvent.click(screen.getByRole('radio', { name: "Icons of what's inside, 2 × 2" }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(nodeIn(draft(), 'f1') as FolderItem).not.toHaveProperty('minimisedIcon');
  });

  it('Each at its own size survives the real save path; All the same size removes the field', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.click(screen.getByRole('radio', { name: 'Each at its own size' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.itemSizing).toBe('own');
    editorDialog.set({ kind: 'folder', id: 'f1'  });
    await tick();
    await fireEvent.click(screen.getByRole('radio', { name: 'All the same size' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(nodeIn(draft(), 'f1') as FolderItem).not.toHaveProperty('itemSizing');
  });

  it('folder dialog "Contents size" and "Size when closed": staged until Save, then ONE undo step', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    const contents = screen.getByRole('slider', { name: 'Contents size' }) as HTMLInputElement;
    const minimised = screen.getByRole('slider', { name: 'Size when minimised' }) as HTMLInputElement;
    expect(contents.getAttribute('aria-valuetext')).toBe('Medium');
    expect(minimised.getAttribute('aria-valuetext')).toBe('Medium');
    const before = draft();
    await fireEvent.input(contents, { target: { value: '0' } });
    await fireEvent.input(minimised, { target: { value: '4' } });
    expect(draft()).toEqual(before); // staged
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    const f = nodeIn(draft(), 'f1') as FolderItem;
    expect(f).toMatchObject({ folder: { contentSize: 'small' }, size: 'large', placement: p(0, 2, 8, 6) });
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
  });

  // a larger contents size needs a larger smallest box. A box that can no longer fit
  // one item grows to the new minimum, pushing its neighbours, in the same undo step as the Save.
  it('raising Contents size grows a box too small for one item (neighbours pushed) — ONE undo step with the Save', async () => {
    const d = home();
    // f1 at its Medium minimum height (16 x 8); Large contents need 12.
    d.tabs[0].items.find((n) => n.id === 'f1')!.placement = p(0, 2, 8, 4);
    d.tabs[0].items.push(tile('under', at(0, 6)));
    resetEditor();
    setLayout([d]);
    startSession();
    await show({ kind: 'folder', id: 'f1'  });
    const before = draft();
    await fireEvent.input(screen.getByRole('slider', { name: 'Contents size' }), { target: { value: '4' } });
    expect(screen.queryByText(/isn't room/)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(get(editorDialog)).toBeNull();
    const f = nodeIn(draft(), 'f1') as FolderItem;
    expect(f).toMatchObject({ folder: { contentSize: 'large' }, placement: p(0, 2, 8, 6) }); // Large minimum is 10 x 12
    const u = boxOf(nodeIn(draft(), 'under') as never); // pushed aside, clear of the grown box
    expect(u).not.toEqual(p(0, 6));
    expect(u.x >= 16 || u.y >= 16 || u.y + u.h <= 4).toBe(true);
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(draft()).toEqual(before);
  });

  it('a narrow folder takes a larger contents size: no refusal in the dialog; Save grows the box to its new minimum', async () => {
    resetEditor();
    setLayout([{ id: 'd1', name: 'Narrow', path: '/n', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [
      { id: 't1', name: 'Main', stopsStatusChecks: false, items: [folder('nf', p(0, 0, 1, 1), [tile('q')])] }
    ] }]);
    startSession();
    await show({ kind: 'folder', id: 'nf'  });
    await fireEvent.input(screen.getByRole('slider', { name: 'Contents size' }), { target: { value: '4' } });
    expect(screen.queryByText(/room/)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(get(editorDialog)).toBeNull();
    const nf = nodeIn(draft(), 'nf') as FolderItem;
    expect(nf.folder.contentSize).toBe('large');
    expect(boxOf(nf as never)).toEqual({ x: 0, y: 0, ...folderMinCells(nf) });
  });

  it('folder dialog Cancel discards a staged size change', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    const before = draft();
    await fireEvent.input(screen.getByRole('slider', { name: 'Contents size' }), { target: { value: '4' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    expect(draft()).toEqual(before);
  });

  it('Add folder: Create inserts a folder at the first free cell of the target (draft only)', async () => {
    await show({ kind: 'folder', to: { tabId: 't1' } });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Tools' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    const root = draft().tabs[0].items;
    const f = root[root.length - 1] as FolderItem;
    expect(f.kind).toBe('folder');
    expect(f.name).toBe('Tools');
    expect(f.folder.items).toEqual([]);
    noRequestsButSettingsRead(fetchSpy);
  });

  it('folder dialog Delete asks, then deletes; Duplicate deep-copies', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.click(screen.getByRole('button', { name: /^Duplicate/ }));
    const root = draft().tabs[0].items;
    expect(root.filter((n) => n.kind === 'folder' && n.name === 'F1')).toHaveLength(1);
    expect(root.filter((n) => n.kind === 'folder' && n.name === 'F1 (Copy)')).toHaveLength(1); // Task 31
    editorDialog.set({ kind: 'folder', id: 'f1'  });
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Delete/ }));
    await answerConfirm(true);
    expect(nodeIn(draft(), 'f1')).toBeUndefined();
  });

  it('tile dialog Delete: the dialog closes, then focus goes to the item next to the deleted one (not back to where it was)', async () => {
    // A stand-in edit canvas: a, b and f1, each with its own tick box.
    const panel = document.createElement('div');
    panel.className = 'canvas-panel editing';
    panel.innerHTML = ['a', 'b', 'f1'].map((id) => `<div data-node-id="${id}"><button data-tick-box>t</button></div>`).join('');
    document.body.appendChild(panel);
    const boxOf = (id: string) => panel.querySelector<HTMLElement>(`[data-node-id="${id}"] [data-tick-box]`)!;
    boxOf('a').focus(); // the dialog's focus trap would restore focus here on close
    await show({ kind: 'tile', id: 'b' });
    await fireEvent.click(screen.getByRole('button', { name: /^Delete/ }));
    await answerConfirm(true);
    await new Promise((r) => setTimeout(r, 0));
    expect(nodeIn(draft(), 'b')).toBeUndefined();
    expect(get(editorDialog)).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    // b's place in reading order is taken by f1 (after it on the tab).
    expect(document.activeElement).toBe(boxOf('f1'));
    panel.remove();
  });

  it('tile dialog Duplicate copies the tile (a new id) and closes, as the folder dialog does', async () => {
    await show({ kind: 'tile', id: 'a' });
    const before = draft().tabs[0].items.length;
    await fireEvent.click(screen.getByRole('button', { name: /^Duplicate/ }));
    await tick();
    const root = draft().tabs[0].items;
    expect(root).toHaveLength(before + 1);
    const name = (nodeIn(draft(), 'a') as TileItem).name;
    const copies = root.filter((n) => n.kind !== 'folder' && (n.name === name || n.name === `${name} (Copy)`));
    expect(copies).toHaveLength(2);
    expect(copies.filter((n) => n.id !== 'a').map((n) => n.name)).toEqual([`${name} (Copy)`]); // Task 31
    expect(new Set(copies.map((n) => n.id)).size).toBe(2);
    expect(get(editorDialog)).toBeNull();
  });

  it('tile dialog: a v3 tile in, a v3 tile out — kind, id and placement kept, fields updated', async () => {
    await show({ kind: 'tile', id: 'a' });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Router' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    const t = nodeIn(draft(), 'a') as TileItem;
    expect(t).toMatchObject({ kind: 'link', id: 'a', name: 'Router', placement: at(0, 0) });
    noRequestsButSettingsRead(fetchSpy);
  });

  // An unchanged slider writes nothing: opening and saving a dialog must not rewrite one.
  it('a stored Small+ / Medium+ size survives opening and saving the tile and folder dialogs', async () => {
    const d = home();
    const kids = d.tabs[0].items;
    Object.assign(kids.find((n) => n.id === 'a')!, { size: 'smallplus', placement: { x: 0, y: 0 } });
    const f1 = kids.find((n) => n.id === 'f1') as FolderItem;
    Object.assign(f1, { size: 'mediumplus', folder: { ...f1.folder, contentSize: 'smallplus' } });
    resetEditor();
    setLayout([d]);
    startSession();
    await show({ kind: 'tile', id: 'a' });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Renamed' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(get(editorDialog)).toBeNull();
    expect(nodeIn(draft(), 'a')).toMatchObject({ name: 'Renamed', size: 'smallplus', placement: { x: 0, y: 0 } });
    editorDialog.set({ kind: 'folder', id: 'f1'  });
    await tick();
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Box' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(get(editorDialog)).toBeNull();
    expect(nodeIn(draft(), 'f1')).toMatchObject({ name: 'Box', size: 'mediumplus', folder: { contentSize: 'smallplus' } });
  });

  it('tile dialog Size: Large saves a 4 x 4 span with neighbours pushed, as ONE undo step', async () => {
    await show({ kind: 'tile', id: 'a' });
    const sel = screen.getByRole('slider', { name: /^Size/ }) as HTMLInputElement;
    expect(sel.getAttribute('aria-valuetext')).toBe('Medium');
    await fireEvent.input(sel, { target: { value: '4' } });
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0)); // staged until Save
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(nodeIn(draft(), 'a')).toMatchObject({ size: 'large' });
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0, 4, 4));
    expect(boxOf(nodeIn(draft(), 'b') as never)).not.toEqual(p(2, 0));
    expect(get(session)!.undo).toHaveLength(1);
    undo();
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0));
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual(p(2, 0));
  });

  it('tile dialog Size inside a folder: any size is accepted, nothing is placed, the folder is untouched', async () => {
    // The tile has no status-check setting, so its row reads the dashboard's setting; let it.
    fetchSpy.mockImplementation(() =>
      Promise.resolve(new Response(JSON.stringify({
        overrides: { statusChecksEnabled: null, statusCheckIntervalMinutes: null, statusCheckTimeoutSeconds: null, editIdleTimeoutMinutes: null, animatedFolderBackgrounds: null },
        effective: { statusChecksEnabled: false, statusCheckIntervalMinutes: 5, statusCheckTimeoutSeconds: 10, editIdleTimeoutMinutes: 15, animatedFolderBackgrounds: false },
        revision: 'r'
      }), { status: 200 })));
    await show({ kind: 'tile', id: 'x' });
    const folderBefore = (nodeIn(draft(), 'f1') as FolderItem).placement;
    await fireEvent.input(screen.getByRole('slider', { name: /^Size/ }), { target: { value: '4' } });
    expect(screen.queryByText(/room/)).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    const x = nodeIn(draft(), 'x') as TileItem;
    expect(x.size).toBe('large');
    expect('placement' in x).toBe(false);
    expect((nodeIn(draft(), 'f1') as FolderItem).placement).toEqual(folderBefore);
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('tile dialog Size is a five-stop slider (no Custom)', async () => {
    await show({ kind: 'tile', id: 'b' });
    const sel = screen.getByRole('slider', { name: /^Size/ }) as HTMLInputElement;
    expect(sel.getAttribute('aria-valuetext')).toBe('Medium');
    expect([sel.min, sel.max, sel.step]).toEqual(['0', '4', '1']);
  });

  it('folder dialog sets size and contents size independently (Small+ and Medium+)', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.input(screen.getByRole('slider', { name: 'Contents size' }), { target: { value: '1' } });
    await fireEvent.input(screen.getByRole('slider', { name: 'Size when minimised' }), { target: { value: '3' } });
    expect(screen.getByRole('slider', { name: 'Contents size' }).getAttribute('aria-valuetext')).toBe('Small+');
    expect(screen.getByRole('slider', { name: 'Size when minimised' }).getAttribute('aria-valuetext')).toBe('Medium+');
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    expect(nodeIn(draft(), 'f1')).toMatchObject({ folder: { contentSize: 'smallplus' }, size: 'mediumplus' });
  });

  it('tile dialog refuses a javascript: URL inline and leaves the draft alone', async () => {
    await show({ kind: 'tile', id: 'a' });
    const before = draft();
    await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: 'javascript:alert(1)' } });
    await fireEvent.submit(document.getElementById('entry-edit-form')!);
    expect(document.getElementById('url-error')?.textContent).toMatch(/valid address/);
    expect(draft()).toBe(before);
  });

  it('Add tile at a right-clicked free cell lands there', async () => {
    await show({ kind: 'tile', to: { tabId: 't1' }, cell: { x: 36, y: 0 } });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'New one' } });
    await fireEvent.input(screen.getByLabelText(/^Address/), { target: { value: 'https://new.test' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    const root = draft().tabs[0].items;
    expect(root[root.length - 1]).toMatchObject({ kind: 'link', name: 'New one' });
    expect(boxOf(root[root.length - 1] as never)).toEqual(p(18, 0));
  });

  it("the tile dialog's move/copy section opens the move/copy dialog", async () => {
    await show({ kind: 'tile', id: 'a' });
    await fireEvent.click(screen.getByRole('button', { name: /Move or copy/i }));
    expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: ['a'] });
  });

  it('Move/Copy dialog: move to another tab and copy into a folder (same dashboard, draft only)', async () => {
    await show({ kind: 'movecopy', ids: ['a'] });
    // The item's own container is listed but cannot be chosen for a move.
    await fireEvent.click(screen.getByRole('treeitem', { name: /^Two/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Move$/ }));
    expect(draft().tabs[1].items.map((n) => n.id)).toContain('a');
    noRequestsButSettingsRead(fetchSpy);
    editorDialog.set({ kind: 'movecopy', ids: ['a'] });
    await tick();
    await fireEvent.keyDown(screen.getByRole('treeitem', { name: /^Main/ }), { key: 'ArrowRight' });
    await fireEvent.click(screen.getByRole('treeitem', { name: /^F1/ }));
    await fireEvent.click(screen.getByRole('button', { name: /^Copy$/ }));
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.items).toHaveLength(2);
  });

  it('Move/Copy dialog disables a folder as a destination for itself and its descendants', async () => {
    await show({ kind: 'movecopy', ids: ['f1'] });
    await fireEvent.keyDown(screen.getByRole('treeitem', { name: /^Main/ }), { key: 'ArrowRight' });
    expect(screen.getByRole('treeitem', { name: /^F1/ })).toHaveAttribute('aria-disabled', 'true');
    expect(screen.getByRole('treeitem', { name: /^C1/ })).not.toHaveAttribute('aria-disabled');
  });

  it('the item menu is rendered from the menu request', async () => {
    render(EditorDialogs, { tabId: 't1' });
    editorMenu.set({ x: 10, y: 10, target: { kind: 'node', id: 'a' } });
    await tick();
    expect(screen.getByRole('menu')).toBeInTheDocument();
  });

  // Real-browser bug: the menu closes itself (the parent nulls `request`) before the
  // action runs, so actions that read the request-derived state threw and did nothing.
  describe('menu actions through the real store wiring (closing nulls the request)', () => {
    async function menuFor(id: string) {
      editorMenu.set({ x: 10, y: 10, target: { kind: 'node', id } });
      await tick();
    }
    const pick = (name: string) => fireEvent.click(screen.getByRole('menuitem', { name }));

    it('Edit on a tile opens the tile dialog', async () => {
      render(EditorDialogs, { tabId: 't1' });
      await menuFor('a');
      await pick('Edit…');
      await tick();
      expect(get(editorMenu)).toBeNull();
      expect(get(editorDialog)).toEqual({ kind: 'tile', id: 'a' });
    });

    it('Edit on a folder (expanded or collapsed) opens the folder dialog', async () => {
      render(EditorDialogs, { tabId: 't1' });
      await menuFor('f1');
      await pick('Edit…');
      await tick();
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'f1'  });
      editorDialog.set(null);
      await tick();
      await menuFor('c1');
      await pick('Edit…');
      await tick();
      expect(get(editorDialog)).toEqual({ kind: 'folder', id: 'c1'  });
    });

    it('Move or copy to… opens the move/copy dialog for the item', async () => {
      render(EditorDialogs, { tabId: 't1' });
      await menuFor('f1');
      await pick('Move or copy to…');
      await tick();
      expect(get(editorDialog)).toEqual({ kind: 'movecopy', ids: ['f1'] });
    });

    it('Delete asks, then deletes the item', async () => {
      render(EditorDialogs, { tabId: 't1' });
      await menuFor('b');
      await pick('Delete');
      await answerConfirm(true);
      expect(nodeIn(draft(), 'b')).toBeUndefined();
    });
  });
});

describe('FolderEditModal background', () => {
  beforeEach(() => {
    // The server's one list of backgrounds (rework 3.4: GET /api/backgrounds answers a PictureList, the page asked;
    // GET /api/backgrounds/usage where each is used): Dark server racks is a built-in, and nothing is used.
    const racks = pictureRow('preset:network-grid.jpg', 'Dark server racks', {
      source: 'preset', category: 'network', categoryName: 'Network', entry: { ref: 'preset:network-grid.jpg', address: '/presets/network-grid.jpg' }
    });
    fetchSpy.mockImplementation((url: unknown) => {
      const body = /\/api\/backgrounds\/usage$/.test(String(url)) ? pictureUsage() : pictureList([racks]);
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    });
  });
  /** Open the folder picker from the dialog, pick its own background (an image) at 50%, Save the picker. */
  async function pickPicture() {
    await fireEvent.click(screen.getByRole('button', { name: /Background/ }));
    expect(screen.getByRole('heading', { name: /Folder background/i })).toBeInTheDocument();
    await fireEvent.click(screen.getByRole('radio', { name: 'Its own background' }));
    // Choose it in the background list (Settings › Backgrounds' own list, in choose mode).
    const bgDialog = screen.getByRole('dialog', { name: /background$/i });
    await fireEvent.input(within(bgDialog).getByRole('searchbox', { name: 'Search' }), { target: { value: 'Dark server racks' } });
    await fireEvent.click(await within(bgDialog).findByRole('button', { name: 'Choose Dark server racks' }));
    expect(screen.queryByText(/Overlay darkness/i)).toBeNull();
    await fireEvent.input(document.getElementById('bg-opacity')!, { target: { value: '50' } }); // the picker's own slider
    await fireEvent.click(within(screen.getByRole('dialog', { name: /background$/i })).getByRole('button', { name: 'Save' }));
    await tick();
    expect(screen.queryByRole('heading', { name: /Folder background/i })).toBeNull();
  }
  const noWrites = () => {
    for (const [url, init] of fetchSpy.mock.calls) {
      // Reads only: the backgrounds list and where backgrounds are used (the background list's), and the
      // status-check row's reads of the gates above.
      expect(String(url)).toMatch(/\/api\/(backgrounds(\?[^/]*)?|backgrounds\/usage|settings|dashboards\/[^/]+\/settings)$/);
      expect((init as RequestInit | undefined)?.method ?? 'GET').toBe('GET');
    }
  };

  it('a picked background is staged: the status shows it, but the draft is untouched until the dialog saves', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    expect(screen.getByText(/No background of its own/i)).toBeInTheDocument();
    await pickPicture();
    expect(screen.getByText(/Image, 50% opacity/i, { selector: '.background-status' }).textContent).toMatch(/applies when you save/i);
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.background).toBeUndefined();
    expect(get(session)!.undo).toHaveLength(0);
  });

  it('Cancel discards a picked background: draft unchanged, no undo entry', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    const before = draft();
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Renamed' } });
    await pickPicture();
    await fireEvent.click(screen.getByRole('button', { name: /^Cancel$/ }));
    expect(get(editorDialog)).toBeNull();
    expect(draft()).toBe(before);
    expect(get(session)!.undo).toHaveLength(0);
    expect(get(dirty)).toBe(false);
    noWrites();
  });

  it('Save applies the fields and the background as ONE undo step; undo reverts both', async () => {
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Renamed' } });
    await pickPicture();
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    const f = nodeIn(draft(), 'f1') as FolderItem;
    expect(f.name).toBe('Renamed');
    expect(f.folder.background).toMatchObject({ kind: 'picture', picture: 'preset:network-grid.jpg', opacity: 0.5 });
    // The picked picture's entry went into the draft with it (so the dashboard draws it), and only now.
    expect(draft().backgrounds).toContainEqual({ ref: 'preset:network-grid.jpg', address: '/presets/network-grid.jpg' });
    expect(get(session)!.undo).toHaveLength(1);
    noWrites();
    undo();
    const back = nodeIn(draft(), 'f1') as FolderItem;
    expect(back.name).toBe('F1');
    expect(back).not.toHaveProperty('background');
    expect(get(dirty)).toBe(false);
  });

  it('"No background of its own" removes an existing background on Save (key gone), said before Save', async () => {
    const d = home();
    (d.tabs[0].items.find((n) => n.id === 'f1') as FolderItem).folder.background = { kind: 'picture', picture: 'preset:network-grid.jpg' };
    resetEditor();
    setLayout([d]);
    startSession();
    await show({ kind: 'folder', id: 'f1'  });
    await fireEvent.click(screen.getByRole('button', { name: /Background/ }));
    await fireEvent.click(screen.getByRole('radio', { name: "No background of its own — show what's behind" }));
    expect(screen.getByText("This folder's own background is removed when you save.")).toBeInTheDocument();
    await fireEvent.click(within(screen.getByRole('dialog', { name: /background$/i })).getByRole('button', { name: 'Save' }));
    await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
    expect(nodeIn(draft(), 'f1')).not.toHaveProperty('background');
    expect(get(session)!.undo).toHaveLength(1);
  });

  it('a new folder can get a background, set on Create', async () => {
    await show({ kind: 'folder', to: { tabId: 't1' } });
    await fireEvent.input(screen.getByLabelText(/^Name/), { target: { value: 'Tools' } });
    await pickPicture();
    await fireEvent.click(screen.getByRole('button', { name: /^Create/ }));
    const root = draft().tabs[0].items;
    const f = root[root.length - 1] as FolderItem;
    expect(f.name).toBe('Tools');
    expect(f.folder.background).toMatchObject({ kind: 'picture', opacity: 0.5 });
  });

  // A colour background stored before folders took their colour from this dialog is never dropped silently; one click moves it
  // to the folder colour, saved with the dialog as ONE undo step.
  describe('a stored colour background', () => {
    async function withColourBackground(bg: FolderItem['folder']['background']) {
      const d = home();
      (d.tabs[0].items.find((n) => n.id === 'f1') as FolderItem).folder.background = bg;
      resetEditor();
      setLayout([d]);
      startSession();
      await show({ kind: 'folder', id: 'f1'  });
    }

    it('is shown in the dialog, and an untouched Save keeps it exactly', async () => {
      await withColourBackground({ kind: 'colour', color: '#123456', opacity: 0.6 });
      expect(screen.getByText(/Colour background \(set the folder colour instead\)/)).toBeInTheDocument();
      await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
      expect((nodeIn(draft(), 'f1') as FolderItem).folder.background).toEqual({ kind: 'colour', color: '#123456', opacity: 0.6 });
    });

    it('"Use as folder colour" sets the colour and opacity and removes the background, as one undo step', async () => {
      await withColourBackground({ kind: 'colour', color: '#123456', opacity: 0.6 });
      await fireEvent.click(screen.getByRole('button', { name: 'Use as folder colour' }));
      expect(screen.getByText(/Folder colour set from its colour background, at 60% opacity/)).toBeInTheDocument();
      await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
      const f = nodeIn(draft(), 'f1') as FolderItem;
      expect(f.color).toBe('#123456');
      expect(f.opacity).toBe(0.6);
      expect(f).not.toHaveProperty('background');
      expect(get(session)!.undo).toHaveLength(1);
      undo();
      expect((nodeIn(draft(), 'f1') as FolderItem).folder.background).toEqual({ kind: 'colour', color: '#123456', opacity: 0.6 });
    });

    it('"Use as folder colour" works from the background picker too', async () => {
      await withColourBackground({ kind: 'colour', color: '#abcdef' });
      await fireEvent.click(screen.getByRole('button', { name: /Background…/ }));
      const picker = screen.getByRole('dialog', { name: /Folder background/i });
      await fireEvent.click(within(picker).getByRole('button', { name: 'Use as folder colour' }));
      expect(screen.queryByRole('dialog', { name: /Folder background/i })).toBeNull();
      await fireEvent.click(screen.getByRole('button', { name: /^Save$/ }));
      const f = nodeIn(draft(), 'f1') as FolderItem;
      expect(f.color).toBe('#abcdef');
      expect(f).not.toHaveProperty('background');
    });
  });
});
