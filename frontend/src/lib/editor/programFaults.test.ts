// Task 9.36: a fault in the program while something is sized, fitted, selected or added is said in HOPS's words, never
// in the program's own text (that goes to the browser's console). A refusal of HOPS's own keeps its reason.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/** The tree op to break, and at which of its calls (from 1). */
const fault = vi.hoisted(() => ({ op: '', at: 1, calls: 0, error: null as Error | null }));
vi.mock('#lib/editor/treeOps.ts', async () => {
  const real = await vi.importActual<Record<string, unknown>>('#lib/editor/treeOps.ts');
  const out = { ...real };
  for (const name of ['updateNode', 'resolveContainer', 'placeNode', 'newNodeId']) {
    out[name] = (...a: unknown[]) => {
      if (fault.op === name && ++fault.calls === fault.at) throw fault.error;
      return (real[name] as (...a: unknown[]) => unknown)(...a);
    };
  }
  return out;
});

import { get } from 'svelte/store';
import { TreeOpError } from '#lib/editor/treeOps.ts';
import { sayFailed } from '#lib/editor/sayFailed.ts';
import { addNode, sizeTarget } from '#lib/editor/editorActions.ts';
import { resizeTarget } from '#lib/editor/resize.ts';
import { runSelectionAction, selectAllIn, selectionActions } from '#lib/editor/selectionActions.ts';
import { toast } from '#lib/stores/toast.ts';
import { apply } from '#lib/stores/editSession.ts';
import { crumbAction, resetDragForTests, resolveDrop, setTabSwitcher, type DragState } from '#lib/editor/drag/dragController.ts';
import { addHandedTile } from '#lib/utils/editPresence.ts';
import type { TileItem } from '#lib/types/layout.ts';
import { draft, resetEditor, setLayout, startSession, tile } from '#lib/components/editor/editorTestKit.ts';

// A fault in the page never reaches HOPS's log, so the message doesn't send anyone to Settings › Logs (R35-5).
const RELOAD = 'Reload the page and try again. If it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, saying what you clicked.';
const PROGRAM = "Cannot read properties of undefined (reading 'x')";
let said: ReturnType<typeof vi.spyOn>;
let log: ReturnType<typeof vi.spyOn>;
function breaks(op: string, at = 1, error: Error = new TypeError(PROGRAM)) {
  Object.assign(fault, { op, at, calls: 0, error });
}

beforeEach(() => {
  fault.op = '';
  resetEditor();
  setLayout();
  startSession();
  said = vi.spyOn(toast, 'error');
  log = vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => vi.restoreAllMocks());

const logged = () => log.mock.calls.flat().map(String).join(' ');

describe('why a size is refused', () => {
  const asked: [string, string, () => string | null, string][] = [
    ['a tile\'s Size', 'updateNode', () => { const t = sizeTarget(draft(), 'a', 'large'); return t.kind === 'invalid' ? t.reason : null; }, "That size isn't possible here."],
    ['a resize, and Fit to contents', 'resolveContainer', () => { const t = resizeTarget(draft(), 'f1', 4, 4); return t.kind === 'invalid' ? t.reason : null; }, "That size isn't possible here."]
  ];
  it.each(asked)('%s: a program fault is never shown', (_what, op, ask, words) => {
    breaks(op);
    expect(ask()).toBe(words);
    expect(logged()).toContain(PROGRAM);
  });
  it.each(asked)("%s: HOPS's own refusal keeps its reason", (_what, op, ask) => {
    breaks(op, 1, new TreeOpError('That folder no longer exists.'));
    expect(ask()).toBe('That folder no longer exists.');
    expect(log).not.toHaveBeenCalled();
  });
});

describe('a drag, and a tile handed over by Add to HOPS', () => {
  /** What the browser says when a copy breaks: an Error, not a TypeError. */
  const cloned = () => Object.assign(new Error('#<Object> could not be cloned.'), { name: 'DataCloneError' });
  afterEach(() => {
    setTabSwitcher(null);
    resetDragForTests();
  });
  it('why it can\'t be dropped there', () => {
    const state = { ids: ['a'], copy: false, pointer: { x: 10, y: 10 }, target: null } as DragState;
    const hit = { container: { ref: { tabId: 't1' }, metrics: { columns: 48, unitPx: 25, rowPx: 25, innerWidthPx: 1200 }, layout: 'grid', left: 0, top: 0 }, dx: 600, dy: 600 } as Parameters<typeof resolveDrop>[1];
    breaks('resolveContainer', 1, cloned());
    expect(resolveDrop(state, hit, draft())).toEqual({ kind: 'invalid', reason: "That can't go there." });
    expect(logged()).toContain('could not be cloned');
    breaks('resolveContainer', 1, new TreeOpError('That folder no longer exists.'));
    expect(resolveDrop(state, hit, draft())).toEqual({ kind: 'invalid', reason: 'That folder no longer exists.' });
  });
  it('a tab that can\'t be shown during it', () => {
    setTabSwitcher(() => { throw cloned(); });
    crumbAction('tab:t2')!();
    expect(said.mock.calls.map((c: unknown[]) => c[0])).toEqual([`Couldn't switch tab during the drag. ${RELOAD}`]);
    expect(logged()).toContain('could not be cloned');
  });
  it('the tile that was handed over: the words sent back to Add to HOPS', () => {
    breaks('resolveContainer', 1, cloned());
    expect(addHandedTile('d1', tile('new') as TileItem, { tabId: 't1' })).toBe("the tile couldn't be placed");
    expect(logged()).toContain('could not be cloned');
    breaks('resolveContainer', 1, new TreeOpError('That tab no longer exists.'));
    expect(addHandedTile('d1', tile('new') as TileItem, { tabId: 't1' })).toBe('That tab no longer exists.');
  });
});

describe('Size, Select everything and Add', () => {
  it('Size of ticked tiles: the action says it by its name', async () => {
    const size = selectionActions({ ids: ['a'], anchor: null, clipboard: null }).find((a) => a.id === 'size')!;
    const large = size.choices!.find((c) => c.label === 'Large')!;
    breaks('placeNode', 2); // past the trial run (sizeTarget), in the change itself
    expect(await runSelectionAction(size, large)).toBe(false);
    expect(said.mock.calls.map((c: unknown[]) => c[0])).toEqual([`Couldn't do "Size: Large". ${RELOAD}`]);
    expect(logged()).toContain(PROGRAM);
  });
  it('Select everything: it is left to the menu, which says it by its name', () => {
    breaks('resolveContainer');
    expect(() => selectAllIn({ tabId: 't1' })).toThrow(PROGRAM); // NodeContextMenu and runSelectionAction say it
    expect(said).not.toHaveBeenCalled();
  });
  it('Select everything in a folder that has gone says so', () => {
    expect(selectAllIn({ tabId: 't1', folderId: 'gone' })).toBe(0);
    expect(said).toHaveBeenCalledWith('That folder no longer exists.');
  });
  it('Add', () => {
    breaks('newNodeId');
    expect(addNode(tile('new'), { tabId: 't1' })).toBeNull();
    expect(said.mock.calls.map((c: unknown[]) => c[0])).toEqual(["Couldn't add that tile or folder. Try again."]);
    expect(logged()).toContain(PROGRAM);
  });
  it('a change to the dashboard that breaks', () => {
    expect(apply('Break', () => { throw new TypeError(PROGRAM); })).toBe(false);
    expect(said.mock.calls.map((c: unknown[]) => c[0])).toEqual([`Couldn't make that change. ${RELOAD}`]);
    expect(logged()).toContain(PROGRAM);
  });
  it('a fault\'s message has steps to follow, so it stays until closed; a refusal of HOPS\'s own goes by itself (R25-2)', async () => {
    vi.useFakeTimers();
    try {
      const stays = () => { vi.advanceTimersByTime(60_000); return get(toast).map((t) => t.message); };
      apply('Break', () => { throw new TypeError(PROGRAM); });
      sayFailed("Couldn't do it", new TypeError(PROGRAM));
      expect(stays()).toEqual([`Couldn't make that change. ${RELOAD}`, `Couldn't do it. ${RELOAD}`]);
      toast.clear();
      apply('Refuse', () => { throw new TreeOpError('That folder no longer exists.'); });
      sayFailed("Couldn't do it", new TreeOpError('That folder no longer exists.'));
      expect(get(toast)).toHaveLength(2);
      expect(stays()).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });
  it('with unsaved changes, both say to save first: a reload would lose them', async () => {
    apply('Rename', (d) => ({ ...d, name: 'Home 2' }));
    apply('Break', () => { throw new TypeError(PROGRAM); });
    const size = selectionActions({ ids: ['a'], anchor: null, clipboard: null }).find((a) => a.id === 'size')!;
    breaks('placeNode', 2);
    await runSelectionAction(size, size.choices!.find((c) => c.label === 'Large')!);
    const save = RELOAD.replace('Reload', 'Save your changes, then reload');
    expect(said.mock.calls.map((c: unknown[]) => c[0])).toEqual([`Couldn't make that change. ${save}`, `Couldn't do "Size: Large". ${save}`]);
  });
});
