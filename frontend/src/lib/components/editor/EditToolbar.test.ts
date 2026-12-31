import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, within } from '@testing-library/svelte';
import { get } from 'svelte/store';
import { tick } from 'svelte';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  transferNodes: vi.fn(),
  undoTransfer: vi.fn(),
  getConfig: vi.fn(() => new Promise(() => {})) // a background reload never lands in these tests
}));

import * as api from '#lib/utils/api.ts';
import EditToolbar from './EditToolbar.svelte';
import NodeContextMenu from './NodeContextMenu.svelte';
import { apply, dirty, recordCrossMove } from '#lib/stores/editSession.ts';
import { moveBetween, updateNode } from '#lib/editor/treeOps.ts';
import { editorDialog } from '#lib/editor/editorUi.ts';
import { selectedNodes, toggleNode } from '#lib/stores/nodeSelection.ts';
import { nodeClipboard } from '#lib/stores/nodeClipboard.ts';
import { confirmModalState } from '#lib/stores/confirmModal.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, answerConfirm } from './editorTestKit';
import * as kit from './editorTestKit';
import type { FolderItem, TreeItem } from '#lib/types/layout.ts';
import type { Background } from '#lib/types/index.ts';
import { reportBackgroundError, failedBackgroundPictures } from '#lib/stores/backgroundErrors.ts';

const rename = (id: string, name: string) =>
  apply('Rename', (d) => updateNode(d, id, { name } as Partial<TreeItem>));
const key = (k: string, mods: Partial<KeyboardEventInit> = {}) =>
  fireEvent.keyDown(window, { key: k, ...mods });

beforeEach(() => {
  vi.clearAllMocks();
  resetEditor();
  setLayout();
  startSession();
});

describe('EditToolbar', () => {
  it('Task 130: one bar; the ticked row shows inside it, above the usual row, only while something is ticked; Tab reaches it first', async () => {
    const { tickNode, clearSelection, toggleTab } = await import('#lib/stores/nodeSelection.ts');
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    const bar = screen.getByRole('toolbar', { name: 'Editing' });
    const row = () => within(bar).queryByRole('toolbar', { name: 'Ticked items' });
    expect(row()).toBeNull();
    toggleNode('a', false); // a plain click's single selection is not ticking
    await tick();
    expect(row()).toBeNull();
    tickNode('b');
    await tick();
    expect(row()).not.toBeNull();
    // Above the usual row: before it in the bar (and so first in the Tab order).
    const controls = bar.querySelector('.controls')!;
    expect(row()!.compareDocumentPosition(controls) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const stops = [...bar.querySelectorAll<HTMLButtonElement>('button')].filter((b) => b.tabIndex >= 0 && !b.disabled);
    expect(stops[0].closest('[aria-label="Ticked items"]')).toBe(row());
    expect(stops.filter((b) => b.closest('[aria-label="Ticked items"]'))).toHaveLength(1); // one roving stop
    expect(stops[1].closest('.controls')).toBe(controls);
    expect(within(row()!).getByRole('button', { name: 'Untick all (Esc)' })).toBeInTheDocument();
    clearSelection();
    await tick();
    expect(row()).toBeNull();
    // Ticked tabs show in the same row.
    toggleTab('t1', true);
    await tick();
    expect(row()).not.toBeNull();
    expect(within(row()!).getByRole('button', { name: /^Delete/ })).toBeInTheDocument();
  });

  it('Task 130: at the narrowest editing width nothing spills: the bar keeps its max width and centring, the ticked row shrinks to it and scrolls its buttons (the count never scrolls)', async () => {
    const { readFileSync } = await import('node:fs');
    const { join, resolve } = await import('node:path');
    const dir = resolve(process.cwd(), 'src/lib/components/editor');
    const tb = readFileSync(join(dir, 'EditToolbar.svelte'), 'utf8');
    const sb = readFileSync(join(dir, 'SelectionBar.svelte'), 'utf8');
    const rule = (css: string, sel: string) => {
      const i = css.indexOf(`\n  ${sel} {`);
      expect(i, sel).toBeGreaterThan(-1);
      return css.slice(i, css.indexOf('}', i));
    };
    const bar = rule(tb, '.edit-toolbar');
    expect(bar).toMatch(/left: 50%;/);
    expect(bar).toMatch(/transform: translateX\(-50%\);/);
    expect(bar).toMatch(/max-width: calc\(100vw - 1rem\);/);
    expect(bar).toMatch(/align-items: stretch;/);
    expect(rule(sb, '.selection-bar')).toMatch(/min-width: 0;/);
    expect(rule(sb, '.strip')).toMatch(/min-width: 0;/);
    expect(rule(sb, '.strip')).toMatch(/overflow: hidden;/);
    expect(rule(sb, '.row')).toMatch(/overflow-x: auto;/);
    expect(rule(sb, '.count')).toMatch(/flex: none;/);
  });

  it('has Save, Discard, Undo, Redo, Add tile, Add folder, Add tab; "Unsaved changes" only when dirty', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    for (const n of ['Save', 'Discard', 'Undo', 'Redo', 'Add tile', 'Add folder', 'Add tab']) {
      expect(screen.getByRole('button', { name: new RegExp(`^${n}`) })).toBeInTheDocument();
    }
    expect(screen.queryByText('Unsaved changes')).toBeNull();
    expect((screen.getByRole('button', { name: /^Undo/ }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement).disabled).toBe(true);
    rename('a', 'Changed');
    await tick();
    expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    expect((screen.getByRole('button', { name: /^Undo/ }) as HTMLButtonElement).disabled).toBe(false);
  });

  it('Undo is on for a move to another dashboard while that is safe, and Ctrl+Z sends its undo once', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    const undoBtn = () => screen.getByRole('button', { name: /^Undo/ }) as HTMLButtonElement;
    expect(undoBtn().disabled).toBe(true);
    recordCrossMove({
      label: 'the tile', where: '"Other \u203a OT"', nodeIds: ['a'],
      source: { id: 'd1', revisionAfter: 5, before: kit.home() },
      target: { id: 'o', revisionAfter: 2, before: kit.other() }
    });
    await tick();
    expect(undoBtn().disabled).toBe(false);
    expect(undoBtn().title).toMatch(/^Undo the move to another dashboard/);
    // An edit after it: Undo takes back the edit, not the move.
    rename('a', 'Changed');
    await tick();
    expect(undoBtn().title).toBe('Undo (Ctrl+Z)');
    await key('z', { ctrlKey: true });
    expect(api.undoTransfer).not.toHaveBeenCalled();
    vi.mocked(api.undoTransfer).mockReturnValue(new Promise(() => {}));
    await key('z', { ctrlKey: true });
    await key('z', { ctrlKey: true });
    expect(api.undoTransfer).toHaveBeenCalledTimes(1);
  });

  it('Save is the last button, at the right-hand end, as in every dialog', () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn(), onEditDashboard: vi.fn() });
    const buttons = within(screen.getByRole('toolbar', { name: 'Editing' })).getAllByRole('button');
    expect(buttons.at(-1)).toBe(screen.getByRole('button', { name: /^Save/ }));
    expect(buttons.at(-2)).toBe(screen.getByRole('button', { name: /^Discard/ }));
  });

  it('tells the page how far up it reaches, so toasts sit above it, and forgets it when gone', () => {
    const root = document.documentElement;
    const { unmount } = render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    expect(root.style.getPropertyValue('--edit-toolbar-reach')).toMatch(/^\d+px$/);
    unmount();
    expect(root.style.getPropertyValue('--edit-toolbar-reach')).toBe('');
  });

  it('Undo / Redo buttons step the draft', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Undo/ }));
    expect(nodeIn(draft(), 'a')!.name).toBe('A');
    await fireEvent.click(screen.getByRole('button', { name: /^Redo/ }));
    expect(nodeIn(draft(), 'a')!.name).toBe('Changed');
  });

  it('a ticked folder with its own ticked item counts once for the keys too (Shift+Arrow, Ctrl+C), as in the bar', async () => {
    const { toast } = await import('#lib/stores/toast.ts');
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    toggleNode('f1', true);
    toggleNode('x', true);
    const info = vi.spyOn(toast, 'info');
    await key('ArrowRight', { shiftKey: true });
    expect(info).not.toHaveBeenCalledWith('Select one folder to resize it with Shift+Arrow keys.');
    await key('c', { ctrlKey: true });
    expect(get(nodeClipboard)?.nodes.map((n) => n.id)).toEqual(['f1']);
    info.mockRestore();
  });

  it('Ctrl+Z undoes; Ctrl+Shift+Z and Ctrl+Y redo; Cmd works too', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'One');
    rename('a', 'Two');
    await key('z', { ctrlKey: true });
    expect(nodeIn(draft(), 'a')!.name).toBe('One');
    await key('z', { metaKey: true });
    expect(nodeIn(draft(), 'a')!.name).toBe('A');
    await key('Z', { ctrlKey: true, shiftKey: true });
    expect(nodeIn(draft(), 'a')!.name).toBe('One');
    await key('y', { ctrlKey: true });
    expect(nodeIn(draft(), 'a')!.name).toBe('Two');
  });

  it('Ctrl+S saves the draft (one v3 save), and the browser save dialog is suppressed', async () => {
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 });
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    const ev = new KeyboardEvent('keydown', { key: 's', ctrlKey: true, bubbles: true, cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    await new Promise((r) => setTimeout(r, 0));
    expect(api.saveDashboard).toHaveBeenCalledTimes(1);
    expect(vi.mocked(api.saveDashboard).mock.calls[0][0]).toBe('d1');
    expect(get(dirty)).toBe(false);
  });

  it('says "Saving…" (busy) while a save is in flight, then "Save" again', async () => {
    let finish!: (v: { revision: number }) => void;
    vi.mocked(api.saveDashboard).mockReturnValue(new Promise((r) => (finish = r)) as never);
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    const btn = screen.getByRole('button', { name: 'Save' });
    await fireEvent.click(btn);
    await tick();
    expect(btn).toHaveAttribute('aria-busy', 'true');
    expect(btn).toHaveAccessibleName('Saving…');
    finish({ revision: 6 });
    await vi.waitFor(() => expect(btn).toHaveAttribute('aria-busy', 'false'));
    expect(btn).toHaveAccessibleName('Save');
  });

  it('shortcuts are ignored while typing in a field', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    const input = document.createElement('input');
    document.body.appendChild(input);
    await fireEvent.keyDown(input, { key: 'z', ctrlKey: true });
    expect(nodeIn(draft(), 'a')!.name).toBe('Changed');
    input.remove();
  });

  it('Discard asks, then restores the saved dashboard', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Discard/ }));
    expect(get(confirmModalState).isOpen).toBe(true);
    await answerConfirm(true);
    expect(get(dirty)).toBe(false);
    expect(nodeIn(draft(), 'a')!.name).toBe('A');
  });

  it('Add tile / Add folder open the new-item dialog for the tab root (folders open in place: a folder\'s menu adds into it)', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: /^Add tile/ }));
    expect(get(editorDialog)).toEqual({ kind: 'tile', to: { tabId: 't1' } });
    await fireEvent.click(screen.getByRole('button', { name: /^Add folder/ }));
    expect(get(editorDialog)).toEqual({ kind: 'folder', to: { tabId: 't1' } });
  });

  it('holds the Dashboard pencil: labelled "Dashboard", always shown, and it calls its handler', async () => {
    const onEditDashboard = vi.fn();
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn(), onEditDashboard });
    const bar = screen.getByRole('toolbar', { name: 'Editing' });
    const handle = within(bar).getByRole('button', { name: 'Edit dashboard' });
    expect(handle).toHaveTextContent('Dashboard');
    // The same button as its neighbours (Add tile…), not an edit handle.
    expect(handle).toHaveClass('btn-secondary', 'btn-sm');
    expect(handle).not.toHaveAttribute('data-edit-handle');
    await fireEvent.click(handle);
    expect(onEditDashboard).toHaveBeenCalledTimes(1);
  });

  it('shows a failed dashboard / tab background as a compact warning inside the toolbar (never silent)', async () => {
    failedBackgroundPictures.set([]);
    // Phase 3.2b step 13: a picture is a pointer, and a failure is reported by it.
    const bg = (picture: string) => ({ kind: 'picture', picture }) as Background;
    const r = render(EditToolbar, {
      tabId: 't1', onAddTab: vi.fn(), onEditDashboard: vi.fn(),
      dashboardBackground: bg('yours:1'), tabBackground: bg('yours:2')
    });
    const bar = screen.getByRole('toolbar', { name: 'Editing' });
    expect(bar.querySelector('[data-bg-failed]')).toBeNull();
    reportBackgroundError('yours:1');
    await tick();
    expect(bar.querySelector('[data-bg-failed="dashboard"]')?.textContent).toContain("couldn't be loaded");
    expect(bar.querySelector('[data-bg-failed="tab"]')).toBeNull();
    reportBackgroundError('yours:2');
    await tick();
    expect(bar.querySelector('[data-bg-failed="tab"]')?.textContent).toContain("couldn't be loaded");
    r.unmount();
    failedBackgroundPictures.set([]);
  });

  it('Add tab calls its handler', async () => {
    const onAddTab = vi.fn();
    render(EditToolbar, { tabId: 't1', onAddTab });
    await fireEvent.click(screen.getByRole('button', { name: /^Add tab/ }));
    expect(onAddTab).toHaveBeenCalled();
  });

  it('Escape clears the selection', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    toggleNode('a', false);
    toggleNode('b', true);
    await key('Escape');
    expect(get(selectedNodes).size).toBe(0);
  });

  it('T2: Escape with items ticked clears the ticks only; with nothing ticked it cancels a pending cut', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    toggleNode('a', false);
    await key('x', { ctrlKey: true });
    expect(get(nodeClipboard)!.mode).toBe('cut');
    expect(get(selectedNodes).size).toBe(0); // Cut clears the ticks
    toggleNode('b', false);
    await key('Escape');
    expect(get(selectedNodes).size).toBe(0);
    expect(get(nodeClipboard)!.mode).toBe('cut'); // the ticks went first; the cut is still waiting
    await key('Escape');
    expect(get(nodeClipboard)).toBeNull();
  });

  it('Ctrl+C / Ctrl+X / Ctrl+V copy, cut and paste the selection into the tab root', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    toggleNode('a', false);
    await key('c', { ctrlKey: true });
    expect(get(nodeClipboard)!.mode).toBe('copy');
    const before = draft().tabs[0].items.length;
    await key('v', { ctrlKey: true });
    await tick();
    expect(draft().tabs[0].items).toHaveLength(before + 1);
    expect((nodeIn(draft(), 'f1') as FolderItem).folder.items).toHaveLength(1);
    toggleNode('b', false);
    await key('x', { ctrlKey: true });
    expect(get(nodeClipboard)!.mode).toBe('cut');
    toggleNode('x', false);
    await key('v', { ctrlKey: true });
    await tick();
    // Into the tab root. b was already there, so it moves to a free cell.
    expect(nodeIn(draft(), 'b')).toBeDefined();
    expect(get(nodeClipboard)).toBeNull();
  });

  it('Delete on a folder and its own child asks about the folder once and deletes it', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    // A folder and its own child both selected: ticking can't make it (Task 130), but an edit can. Tick b and f1, then
    // move b into f1 (as an Undo of a paste out of it would put it back): both ids stay selected.
    toggleNode('b', true);
    toggleNode('f1', true);
    expect(apply('Move', (dd) => moveBetween(dd, ['b'], { tabId: 't1', folderId: 'f1' }, 0))).toBe(true);
    expect([...get(selectedNodes)].sort()).toEqual(['b', 'f1']);
    await key('Delete');
    expect(get(confirmModalState).options?.title).toBe('Delete "F1"?');
    // b shows no tick of its own inside the ticked F1, so the question doesn't count it as ticked (review R3).
    expect(get(confirmModalState).options?.message).not.toMatch(/ticked/);
    await answerConfirm(true);
    expect(nodeIn(draft(), 'f1')).toBeUndefined();
    expect(nodeIn(draft(), 'b')).toBeUndefined();
    expect(nodeIn(draft(), 'a')).toBeDefined();
  });

  it('Delete deletes the selection after asking', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    toggleNode('a', false);
    await key('Delete');
    await answerConfirm(true);
    expect(nodeIn(draft(), 'a')).toBeUndefined();
  });

  it('shortcuts are ignored while a modal dialog is open', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    toggleNode('b', false);
    const dlg = document.createElement('div');
    dlg.setAttribute('role', 'dialog');
    dlg.setAttribute('aria-modal', 'true');
    document.body.appendChild(dlg);
    await key('z', { ctrlKey: true });
    await key('Delete');
    expect(nodeIn(draft(), 'a')!.name).toBe('Changed');
    expect(get(confirmModalState).isOpen).toBe(false);
    dlg.remove();
  });

  it('keys pressed in an open item menu never reach the shortcuts (Delete, Ctrl+Z, Ctrl+C/X/V)', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    render(NodeContextMenu, { request: { x: 1, y: 1, target: { kind: 'node', id: 'b' } }, onClose: vi.fn() });
    await tick();
    rename('a', 'Changed');
    const focused = document.activeElement as HTMLElement;
    expect(focused.getAttribute('role')).toBe('menuitem');
    await fireEvent.keyDown(focused, { key: 'Delete' });
    await fireEvent.keyDown(focused, { key: 'Backspace' });
    await fireEvent.keyDown(focused, { key: 'z', ctrlKey: true });
    await fireEvent.keyDown(focused, { key: 'c', ctrlKey: true });
    await fireEvent.keyDown(focused, { key: 'x', ctrlKey: true });
    await fireEvent.keyDown(focused, { key: 'v', ctrlKey: true });
    expect(get(confirmModalState).isOpen).toBe(false);
    expect(nodeIn(draft(), 'a')!.name).toBe('Changed');
    expect(get(nodeClipboard)).toBeNull();
  });
});

describe('saved tick', () => {
  const animated: { el: Element; kind: string | null }[] = [];
  beforeEach(async () => {
    animated.length = 0;
    const { setAnimationEnv } = await import('#lib/editor/drag/dropAnimation.ts');
    setAnimationEnv({
      reducedMotion: () => false,
      animate: (el) => {
        animated.push({ el, kind: (el as HTMLElement).dataset.savedTick !== undefined ? 'tick' : null });
        return { onfinish: null, oncancel: null, cancel() {} } as unknown as Animation;
      }
    });
    setLayoutWithAnimations('on');
  });
  const setLayoutWithAnimations = (mode: 'on' | 'off') => {
    resetEditor();
    const { home, other } = kit;
    const h = home();
    h.display = { stickyBars: false, animatedFolderBackgrounds: false, animations: mode };
    setLayout([h, other()]);
    startSession();
  };

  it('a successful save shows the tick on the Save control', async () => {
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 });
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    await vi.waitFor(() => expect(animated.filter((a) => a.kind === 'tick')).toHaveLength(1));
  });

  it('a failed save never shows it (the failure keeps its visible error)', async () => {
    vi.mocked(api.saveDashboard).mockRejectedValue(new Error('disk full'));
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    await vi.waitFor(() => expect(api.saveDashboard).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 0));
    expect(animated.filter((a) => a.kind === 'tick')).toHaveLength(0);
    expect(get(dirty)).toBe(true);
  });

  it('animations Off: a successful save shows no tick', async () => {
    setLayoutWithAnimations('off');
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 });
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    rename('a', 'Changed');
    await tick();
    await fireEvent.click(screen.getByRole('button', { name: /^Save/ }));
    await vi.waitFor(() => expect(get(dirty)).toBe(false));
    expect(animated).toHaveLength(0);
  });
});

describe('EditToolbar keys with ticked tabs (Task 18)', () => {
  it('Delete deletes the ticked tabs (after the confirm); Ctrl+C says the clipboard is for tiles and folders; Escape clears them', async () => {
    const { selectTabsOnly, liveTabSelection } = await import('#lib/stores/nodeSelection.ts');
    const { toast } = await import('#lib/stores/toast.ts');
    render(EditToolbar, { tabId: 't1', onAddTab: vi.fn() });
    selectTabsOnly(['t2']);
    await key('c', { ctrlKey: true });
    expect(get(toast).map((t) => t.message)).toContain(
      'Cut and Copy are for tiles and folders. To move or copy tabs, use Move or copy to… in the ticked row of the editing bar at the bottom.'
    );
    expect(get(nodeClipboard)).toBeNull();
    await key('Escape');
    expect(get(liveTabSelection)).toEqual([]);
    selectTabsOnly(['t2']);
    await key('Delete');
    await answerConfirm(true);
    expect(draft().tabs.map((t) => t.id)).toEqual(['t1']);
  });
});
