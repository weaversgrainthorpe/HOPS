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

import { TreeOpError } from '#lib/editor/treeOps.ts';
import { addNode, contentSizeProblem, shapeProblem, sizeTarget } from '#lib/editor/editorActions.ts';
import { resizeTarget } from '#lib/editor/resize.ts';
import { runSelectionAction, selectAllIn, selectionActions } from '#lib/editor/selectionActions.ts';
import { toast } from '#lib/stores/toast.ts';
import { apply } from '#lib/stores/editSession.ts';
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

describe('why a size, look or contents size is refused', () => {
  const asked: [string, string, () => string | null, string][] = [
    ['a tile\'s Size', 'updateNode', () => { const t = sizeTarget(draft(), 'a', 'large'); return t.kind === 'invalid' ? t.reason : null; }, "That size isn't possible here."],
    ['a resize, and Fit to contents', 'resolveContainer', () => { const t = resizeTarget(draft(), 'f1', 4, 4); return t.kind === 'invalid' ? t.reason : null; }, "That size isn't possible here."],
    ["a folder's look", 'updateNode', () => shapeProblem(draft(), 'f1', 'simple-tab'), "That look isn't possible here."],
    ["a folder's contents size", 'updateNode', () => contentSizeProblem(draft(), 'f1', 'large'), "That contents size isn't possible here."]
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
