import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

/** A store call to break while a drag shows or remembers a folder (R25-3). */
const { broken, breakable } = vi.hoisted(() => {
  const fault = { fn: '', error: null as Error | null };
  const mocked = async (path: string, names: string[]) => {
    const real = await vi.importActual<Record<string, (...a: unknown[]) => unknown>>(path);
    return { ...real, ...Object.fromEntries(names.map((n) => [n, (...a: unknown[]) => {
      if (fault.fn === n) throw fault.error;
      return real[n](...a);
    }])) };
  };
  return { broken: fault, breakable: mocked };
});
vi.mock('#lib/stores/folderView.ts', () => breakable('#lib/stores/folderView.ts', ['setFolderPage']));
vi.mock('#lib/stores/openInPlace.ts', () => breakable('#lib/stores/openInPlace.ts', ['setDragOpens', 'openInPlace']));

import { containerMetrics, type ContainerMetrics } from '#lib/layout/geometry.ts';
import { toast } from '#lib/stores/toast.ts';
import { apply, session } from '#lib/stores/editSession.ts';
import { afterPageFault } from '#lib/utils/reportWhere.ts';
import { TreeOpError } from '#lib/editor/treeOps.ts';
import { toggleNode, selectedNodes, ticking } from '#lib/stores/nodeSelection.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';
import type { ContainerRef } from '../treeOps';
import type { HitResult } from './hitTest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import TabCanvas from '#lib/components/layout/TabCanvas.svelte';
import DragLayer from './DragLayer.svelte';
import {
  drag, dragSource, resizeSource, tabSource, resolveDrop, setDragEnv, resetDragForTests, setActiveTab, setTabSwitcher, crumbAction, railEdgeStep, OPEN_DWELL_MS,
  type DragState
} from './dragController';
import * as api from '#lib/utils/api.ts';
import { save } from '#lib/stores/editSession.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, home, folder, tile, p, FakeRO, at } from '#lib/components/editor/editorTestKit.ts';
import { dragOpenLayer, openChildOf, openInPlaceFor, resetOpenInPlaceForTests, setDragPage } from '#lib/stores/openInPlace.ts';
import { applyDragOut, folderNavFor, setFolderPage } from '#lib/stores/folderView.ts';
import { flowIndex } from './targets';
import { revealNote } from '#lib/utils/revealNote.ts';
import type { FolderItem, TreeTab } from '#lib/types/layout.ts';
import { FOLDER_OPEN_DWELL_MS, MERGE_DWELL_MS, REST_MS } from './dragController';
import { everyLine } from '../../../test/everyLine';
import { undo as undoEdit, redo as redoEdit } from '#lib/stores/editSession.ts';

// t1's root: 48 columns of 25 px (square rows; a Medium tile is 4 cells, 100 px). A folder's content
// flows: Medium items (4 cells of 25 px), 3 to a row.
const GRID = containerMetrics(48, 1200);
const FLOW: ContainerMetrics = { columns: 12, unitPx: 25, rowPx: 25, innerWidthPx: 300, flow: { span: 4, perRow: 3 } };

/** Where the stub says the pointer is: the t1 root unless a test redirects it. */
let where: { ref: ContainerRef; metrics: ContainerMetrics; layout: 'grid' | 'flow' | 'stacked' } | null;
let lastHit: HitResult | null = null;
/** A folder's page under the pointer (hitTest's flowPage), when the stub is on one. */
let flowPage: HitResult['flowPage'];
let frames: FrameRequestCallback[] = [];
let sourceRect = { left: 0, top: 0, width: 100, height: 100 };

function flush() {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
}

function env() {
  setDragEnv({
    hitTest: (x, y) => {
      lastHit = where
        ? { container: { ...where, left: 0, top: 0 }, dx: x, dy: y, ...(flowPage ? { flowPage } : {}) }
        : { container: null, dx: 0, dy: 0 };
      return lastHit;
    },
    raf: (cb) => {
      frames.push(cb);
      return frames.length;
    },
    cancelRaf: () => {
      frames = [];
    },
    measure: () => sourceRect,
    viewport: () => ({ width: 2000, height: 2000 }),
    scrollBy: () => {}
  });
}

const pe = (type: string, x: number, y: number, extra: PointerEventInit = {}) =>
  new PointerEvent(type, {
    clientX: x, clientY: y, bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, pointerId: 1, isPrimary: true,
    ...extra
  });

let sources: { el: HTMLElement; destroy: () => void }[] = [];
function source(id: string, onMenu = vi.fn()) {
  const el = document.createElement('div');
  el.setAttribute('data-node-id', id);
  document.body.appendChild(el);
  const a = dragSource(el, { id, enabled: true, onMenu });
  sources.push({ el, destroy: () => a.destroy?.() });
  return { el, onMenu };
}

/** Press on `el` at (x, y), then cross the mouse threshold with a 6 px move. */
function startMouseDrag(el: HTMLElement, x: number, y: number, extra: PointerEventInit = {}) {
  el.dispatchEvent(pe('pointerdown', x, y, extra));
  document.body.dispatchEvent(pe('pointermove', x + 6, y, extra));
}
function moveTo(x: number, y: number, extra: PointerEventInit = {}) {
  document.body.dispatchEvent(pe('pointermove', x, y, extra));
}
function drop(x: number, y: number, extra: PointerEventInit = {}) {
  document.body.dispatchEvent(pe('pointerup', x, y, extra));
}

beforeEach(() => {
  resetEditor();
  resetDragForTests();
  setLayout();
  startSession();
  where = { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid' };
  flowPage = undefined;
  lastHit = null;
  frames = [];
  sourceRect = { left: 0, top: 0, width: 100, height: 100 };
  env();
});

afterEach(() => {
  sources.forEach((s) => s.destroy());
  sources = [];
  resetDragForTests();
  vi.useRealTimers();
  document.body.innerHTML = '';
});

describe('drag engine — starting', () => {
  it("a drag starting closes a warning's press-to-show popup (never left floating where its folder was)", () => {
    const { el } = source('a');
    const warn = document.createElement('span');
    el.appendChild(warn);
    const r = revealNote(warn, { text: "Background couldn't be loaded", danger: true });
    warn.click();
    expect(document.querySelectorAll('[data-reveal-note]')).toHaveLength(1);
    // A press on the warning itself (ignored by the popup's press-elsewhere close), then a drag.
    startMouseDrag(warn, 50, 50);
    expect(get(drag)?.ids).toEqual(['a']);
    expect(document.querySelectorAll('[data-reveal-note]')).toHaveLength(0);
    expect(warn.getAttribute('aria-expanded')).toBe('false');
    r.destroy();
  });

  it('a 3 px mouse move does not start a drag; 5 px does', () => {
    const { el } = source('a');
    el.dispatchEvent(pe('pointerdown', 50, 50));
    moveTo(53, 50);
    expect(get(drag)).toBeNull();
    moveTo(55, 50);
    expect(get(drag)?.ids).toEqual(['a']);
  });

  it('a touch long-press (400 ms, still) starts a drag on the next move; a quick swipe does not', () => {
    vi.useFakeTimers();
    const { el, onMenu } = source('a');
    // swipe: moves 20 px within 50 ms — that is a scroll, never a drag or a menu
    el.dispatchEvent(pe('pointerdown', 50, 50, { pointerType: 'touch' }));
    vi.advanceTimersByTime(50);
    moveTo(70, 50, { pointerType: 'touch' });
    vi.advanceTimersByTime(500);
    moveTo(90, 50, { pointerType: 'touch' });
    expect(get(drag)).toBeNull();
    drop(90, 50, { pointerType: 'touch' });
    expect(onMenu).not.toHaveBeenCalled();
    // long-press: still for 400 ms, then a move starts the drag
    el.dispatchEvent(pe('pointerdown', 50, 50, { pointerType: 'touch' }));
    vi.advanceTimersByTime(399);
    moveTo(70, 50, { pointerType: 'touch' }); // too early: this cancels, as a scroll would
    expect(get(drag)).toBeNull();
    drop(70, 50, { pointerType: 'touch' });
    el.dispatchEvent(pe('pointerdown', 50, 50, { pointerType: 'touch' }));
    vi.advanceTimersByTime(400);
    expect(get(drag)).toBeNull(); // drag-ready, not dragging yet
    moveTo(70, 50, { pointerType: 'touch' });
    expect(get(drag)?.ids).toEqual(['a']);
    expect(onMenu).not.toHaveBeenCalled();
  });

  it('a touch long-press released without moving opens the item menu', () => {
    vi.useFakeTimers();
    const { el, onMenu } = source('a');
    el.dispatchEvent(pe('pointerdown', 50, 50, { pointerType: 'touch' }));
    vi.advanceTimersByTime(400);
    drop(51, 50, { pointerType: 'touch' });
    expect(onMenu).toHaveBeenCalledWith(50, 50);
    expect(get(drag)).toBeNull();
  });

  it('a touch long-press on a TAB released without moving opens the tab menu (audit #15); moved, it drags the tab', () => {
    vi.useFakeTimers();
    const el = document.createElement('button');
    document.body.appendChild(el);
    const onMenu = vi.fn();
    const t = tabSource(el, { tabId: 't1', enabled: true, onMenu });
    el.dispatchEvent(pe('pointerdown', 50, 20, { pointerType: 'touch' }));
    vi.advanceTimersByTime(400);
    drop(51, 20, { pointerType: 'touch' });
    expect(onMenu).toHaveBeenCalledWith(50, 20);
    expect(get(drag)).toBeNull();
    onMenu.mockClear();
    el.dispatchEvent(pe('pointerdown', 50, 20, { pointerType: 'touch' }));
    vi.advanceTimersByTime(400);
    moveTo(80, 20, { pointerType: 'touch' });
    expect(get(drag)?.tab).toBe('t1');
    expect(onMenu).not.toHaveBeenCalled();
    t.destroy();
  });
});

describe('drag engine — dropping', () => {
  it('commit uses the last highlighted target (Review Focus 2)', () => {
    const { el } = source('a');
    const before = draft();
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush(); // target A: (6, 0)
    expect(get(drag)?.target).toMatchObject({ kind: 'place', at: [p(6, 0)] });
    moveTo(650, 250);
    flush(); // target B: (12, 4)
    const shown = get(drag)!;
    expect(shown.target).toMatchObject({ kind: 'place', to: { tabId: 't1' }, at: [p(12, 4)] });
    // highlight and commit come from the one pure resolver: the same inputs give the same target
    expect(resolveDrop(shown, lastHit!, before)).toEqual(shown.target);
    // the pointer moves on but no frame has highlighted it yet: the drop is where the highlight was
    moveTo(950, 50);
    drop(950, 50);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(12, 4));
    expect(get(drag)).toBeNull();
  });

  it('Escape, pointercancel and leaving the window cancel; the draft is unchanged', () => {
    const { el } = source('a');
    const before = draft();
    for (const cancel of [
      () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })),
      () => document.body.dispatchEvent(pe('pointercancel', 350, 50)),
      () => document.documentElement.dispatchEvent(pe('pointerout', -5, 50, { relatedTarget: null }))
    ]) {
      startMouseDrag(el, 50, 50);
      moveTo(350, 50);
      flush();
      expect(get(drag)?.target?.kind).toBe('place');
      cancel();
      expect(get(drag)).toBeNull();
      drop(350, 50); // a late pointerup after the cancel does nothing
      expect(draft()).toBe(before);
    }
    expect(get(toast).some((t) => /nothing changed/i.test(t.message))).toBe(true);
  });

  it('Ctrl held at drop copies (new ids); without Ctrl it moves', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(350, 50, { ctrlKey: true });
    flush();
    expect(get(drag)?.copy).toBe(true);
    drop(350, 50, { ctrlKey: true });
    const d = draft();
    expect(boxOf(nodeIn(d, 'a') as never)).toEqual(p(0, 0)); // original stays
    // A copying drag names the copy as a paste does: "A" is taken on this tab, so "A (Copy)" (Task 31).
    const copies = d.tabs[0].items.filter((n) => n.kind !== 'folder' && n.name === 'A (Copy)' && n.id !== 'a');
    expect(copies).toHaveLength(1);
    expect(boxOf(copies[0] as never)).toEqual(p(6, 0));
    expect(get(selectedNodes).has(copies[0].id)).toBe(true);
    expect(get(ticking)).toBe(false); // one copy is a single selection, not multi-select (decision 1)

    startMouseDrag(el, 50, 50);
    moveTo(450, 150);
    flush();
    expect(get(drag)?.copy).toBe(false);
    drop(450, 150);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(8, 2));
    // A move never renames: the original "A" and its copy "A (Copy)".
    expect(draft().tabs[0].items.map((n) => n.name).filter((n) => n.startsWith('A')).sort()).toEqual(['A', 'A (Copy)']);
  });

  it('multi-select moves all, keeping their relative offsets', () => {
    toggleNode('a', false);
    toggleNode('b', true);
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(850, 550);
    flush();
    expect(get(drag)?.ids).toEqual(['a', 'b']);
    drop(850, 550);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(16, 10));
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual(p(18, 10));
    expect(get(toast).at(-1)?.message).toBe('Moved 2 tiles to "Main"');
  });

  it('grid push preview equals the committed placements', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(150, 50); // onto b at (2, 0)
    flush();
    const t = get(drag)!.target!;
    expect(t.kind).toBe('place');
    if (t.kind !== 'place') return;
    expect(t.at).toEqual([p(2, 0)]);
    expect(t.push.has('b')).toBe(true);
    const pushedTo = t.push.get('b');
    drop(150, 50);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(2, 0));
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual(pushedTo);
  });

  it('a collapsed folder\'s stored footprint is occupied: a drop there pushes it rather than overlapping', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(650, 250); // (12, 4): inside c1's stored 4 x 4 at (10, 2), though c1 renders as one Medium tile
    flush();
    const t = get(drag)!.target!;
    expect(t.kind).toBe('place');
    if (t.kind === 'place') expect(t.push.has('c1')).toBe(true);
  });

  it('the toast Undo restores the draft from before the drop', () => {
    const { el } = source('a');
    const before = draft();
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush();
    drop(350, 50);
    expect(draft()).not.toBe(before);
    const t = get(toast).at(-1)!;
    expect(t.message).toBe('Moved "A" to "Main"');
    expect(t.action?.label).toBe('Undo');
    t.action!.onClick();
    expect(draft()).toBe(before);
  });

  it('across containers on the same tab: a tile dragged into a folder joins its order (at the pointer), unplaced', () => {
    where = { ref: { tabId: 't1', folderId: 'f1' }, metrics: FLOW, layout: 'flow' };
    // The folder's page as hitTest reports it: x drawn at its top-left.
    flowPage = { folderId: 'f1', page: 0, perPage: 4, count: 1, boxes: [{ id: 'x', left: 0, top: 0, width: 100, height: 100 }] };
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(250, 150);
    flush();
    expect(get(drag)!.target).toMatchObject({ kind: 'place', to: { tabId: 't1', folderId: 'f1' }, index: 1 }); // past x: after it
    drop(250, 150);
    const f1 = nodeIn(draft(), 'f1');
    const kids = f1?.kind === 'folder' ? f1.folder.items : [];
    expect(kids.map((n) => n.id)).toEqual(['x', 'a']);
    expect('placement' in kids[1]).toBe(false);
    expect(draft().tabs[0].items.some((n) => n.id === 'a')).toBe(false);
    expect(get(toast).at(-1)?.message).toBe('Moved "A" to "F1"');
  });

  it('out of a folder onto the tab: placed at the pointer cell at its Size\'s span', () => {
    sourceRect = { left: 0, top: 0, width: 100, height: 100 };
    const { el } = source('x');
    startMouseDrag(el, 50, 50);
    moveTo(950, 50);
    flush();
    drop(950, 50);
    expect(boxOf(nodeIn(draft(), 'x') as never)).toEqual(p(18, 0));
    expect((nodeIn(draft(), 'f1') as { folder: { items: unknown[] } }).folder.items).toHaveLength(0);
  });

  it('dropped back where it was: no change and no undo step', () => {
    const { el } = source('a');
    const before = draft();
    startMouseDrag(el, 50, 50);
    moveTo(52, 50);
    flush();
    drop(52, 50);
    expect(draft()).toBe(before);
    expect(get(session)!.undo).toHaveLength(0);
  });

  it('an invalid drop changes nothing and says why', () => {
    const { el } = source('a');
    const before = draft();
    startMouseDrag(el, 50, 50);
    where = null;
    moveTo(350, 50);
    flush();
    const t = get(drag)!.target!;
    expect(t.kind).toBe('invalid');
    drop(350, 50);
    expect(draft()).toBe(before);
    const last = get(toast).at(-1)!;
    expect(last.type).toBe('error');
    expect(t.kind === 'invalid' && last.message).toBe(t.kind === 'invalid' ? t.reason : '');
  });

  // Owner 2026-12-07 (R4): a group too wide for where it is dropped is said in plain words, never a count of columns.
  it('a group too wide to go side by side is refused in plain words', () => {
    const d = { ...groupDash(), tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [tile('a', at(0, 0)), tile('b', at(23, 0))] }] } as TreeDashboard;
    const state: DragState = { ids: ['a', 'b'], copy: false, pointer: { x: 0, y: 0 }, target: null, grab: { fx: 0, fy: 0 } };
    const hit: HitResult = { container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: 0, dy: 0 };
    const r = resolveDrop(state, hit, d);
    everyLine('drag refusal, a group too wide to go side by side', r.kind === 'invalid' ? r.reason : '');
    expect(r).toEqual({ kind: 'invalid', reason: "Those tiles and folders are too wide to go side by side here. Move them one at a time." });
  });

  it('a folder dropped into its own content is refused', () => {
    const state: DragState = { ids: ['f1'], copy: false, pointer: { x: 0, y: 0 }, target: null, grab: { fx: 0, fy: 0 } };
    const hit: HitResult = { container: { ref: { tabId: 't1', folderId: 'f1' }, metrics: FLOW, layout: 'flow', left: 0, top: 0 }, dx: 0, dy: 0 };
    expect(resolveDrop(state, hit, draft())).toEqual({ kind: 'invalid', reason: "A folder can't go inside itself." });
  });

  it('a change to the draft during a drag cancels it (the highlight would be stale)', async () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush();
    const { apply } = await import('#lib/stores/editSession.ts');
    apply('Other', (d: TreeDashboard) => ({ ...d, name: 'Renamed' }));
    expect(get(drag)).toBeNull();
    drop(350, 50);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0));
    expect(get(session)?.draft.name).toBe('Renamed');
  });
});

describe('drag engine — through the real renderer', () => {
  const realEFP = document.elementFromPoint;
  afterEach(() => {
    document.elementFromPoint = realEFP;
    vi.unstubAllGlobals();
  });

  it('a tile in the editing canvas drags with the DOM hit test; the layer shows the target and the push', async () => {
    vi.stubGlobal('ResizeObserver', FakeRO); // 1440 px wide: 48 columns of 30 px (a Medium is 4 cells, 120 px)
    setDragEnv({ raf: (cb) => { frames.push(cb); return frames.length; }, cancelRaf: () => { frames = []; },
      measure: () => ({ left: 0, top: 0, width: 120, height: 120 }) });
    const d = draft();
    const { container } = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
    render(DragLayer);
    await tick();
    const cell = container.querySelector('[data-node-id="a"]') as HTMLElement;
    const root = container.querySelector('[data-container-id="t1"]') as HTMLElement;
    expect(cell && root).toBeTruthy();
    document.elementFromPoint = () => root;
    cell.dispatchEvent(pe('pointerdown', 60, 60));
    moveTo(66, 60);
    moveTo(180, 60); // onto b at (2, 0)
    flush();
    await tick();
    expect(get(drag)?.target).toMatchObject({ kind: 'place', at: [p(2, 0)] });
    expect(document.querySelectorAll('.drag-layer .target')).toHaveLength(1);
    // b goes directly below A, and f1 (below b's new place) is pushed down after it (cascade)
    expect([...(get(drag)?.target as { push: Map<string, unknown> }).push.keys()]).toEqual(['b', 'f1']);
    expect(document.querySelectorAll('.drag-layer .push')).toHaveLength(2);
    expect(document.querySelector('.drag-layer .ghost')?.textContent).toContain('A');
    drop(180, 60);
    await tick();
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(2, 0));
    expect(document.querySelector('.drag-layer')).toBeNull();
  });

  it('pressing a tile inside an expanded folder drags the tile, not the folder', async () => {
    vi.stubGlobal('ResizeObserver', FakeRO);
    setDragEnv({ raf: (cb) => { frames.push(cb); return frames.length; }, cancelRaf: () => { frames = []; },
      measure: () => ({ left: 0, top: 0, width: 100, height: 100 }) });
    const d = draft();
    const { container } = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
    await tick();
    const x = container.querySelector('[data-node-id="x"]') as HTMLElement;
    x.dispatchEvent(pe('pointerdown', 10, 10));
    moveTo(20, 10);
    expect(get(drag)?.ids).toEqual(['x']);
  });
});

describe('touch handling', () => {
  it('each enabled item has a non-passive touchmove listener that blocks scrolling only when drag-ready or dragging', () => {
    vi.useFakeTimers();
    const el = document.createElement('div');
    el.setAttribute('data-node-id', 'a');
    document.body.appendChild(el);
    const spy = vi.spyOn(el, 'addEventListener');
    const a = dragSource(el, { id: 'a', enabled: true });
    sources.push({ el, destroy: () => a.destroy?.() });
    const call = spy.mock.calls.find((c) => c[0] === 'touchmove');
    expect(call).toBeTruthy();
    expect((call![2] as AddEventListenerOptions).passive).toBe(false);
    const tm = () => {
      const ev = new Event('touchmove', { bubbles: true, cancelable: true });
      el.dispatchEvent(ev);
      return ev.defaultPrevented;
    };
    expect(tm()).toBe(false); // no press: ordinary scrolling over a tile
    el.dispatchEvent(pe('pointerdown', 50, 50, { pointerType: 'touch' }));
    vi.advanceTimersByTime(200);
    expect(tm()).toBe(false); // held, not yet ready: the page may still scroll
    vi.advanceTimersByTime(200);
    expect(tm()).toBe(true); // drag-ready
    moveTo(70, 50, { pointerType: 'touch' });
    expect(get(drag)).not.toBeNull();
    expect(tm()).toBe(true); // dragging
    drop(70, 50, { pointerType: 'touch' });
    expect(tm()).toBe(false);
  });

  it('a change of the active tab during a drag cancels it, visibly; a switch the drag asks for does not', () => {
    setActiveTab('t1');
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    flush();
    setActiveTab('t2');
    expect(get(drag)).toBeNull();
    expect(get(toast).at(-1)?.message).toMatch(/tab changed/i);
    setActiveTab('t1');
    startMouseDrag(el, 50, 50);
    flush();
    setTabSwitcher((id) => { setActiveTab(id); return true; });
    crumbAction('tab:t2')!(); // the drag's own switch, as its tab dwell or a crumb makes it
    expect(get(drag)).not.toBeNull();
  });

  it('Escape during a bare press (no drag yet) is left alone; during a drag it is consumed', () => {
    const { el } = source('a');
    el.dispatchEvent(pe('pointerdown', 50, 50));
    const esc1 = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    window.dispatchEvent(esc1);
    expect(esc1.defaultPrevented).toBe(false);
    moveTo(60, 50);
    expect(get(drag)).not.toBeNull();
    const esc2 = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true });
    window.dispatchEvent(esc2);
    expect(esc2.defaultPrevented).toBe(true);
    expect(get(drag)).toBeNull();
  });

  it('the toast Undo still undoes the drop after a save replaced the draft', async () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush();
    drop(350, 50);
    const undoToast = get(toast).find((t) => t.action?.label === 'Undo')!;
    const savedDraft = draft();
    // The server's stored copy differs (normalised), so the draft is replaced.
    vi.mocked(api.saveDashboard).mockResolvedValue({
      revision: 6,
      layout: { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...JSON.parse(JSON.stringify(savedDraft)), revision: 6, name: 'Normalised by the server' }] }
    } as never);
    expect(await save()).toBe('saved');
    expect(draft()).not.toBe(savedDraft); // the save swapped the draft reference
    undoToast.action!.onClick();
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0));
  });

  it('a save landing mid-drag (nothing edited meanwhile) does not cancel the drag', async () => {
    const { apply } = await import('#lib/stores/editSession.ts');
    apply('Rename', (d: TreeDashboard) => ({ ...d, name: 'Renamed' }));
    const sent = draft();
    let land!: (v: unknown) => void;
    vi.mocked(api.saveDashboard).mockReturnValue(new Promise((r) => { land = r; }) as never);
    const saving = save();
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush();
    expect(get(drag)).not.toBeNull();
    land({ revision: 6, layout: { format: 0, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [{ ...JSON.parse(JSON.stringify(sent)), revision: 6 }] } });
    expect(await saving).toBe('saved');
    expect(draft()).toBe(sent);
    expect(get(drag)).not.toBeNull(); // still dragging
    drop(350, 50);
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(6, 0));
    expect(get(toast).map((t) => t.message).join('|')).not.toMatch(/changed during the drag/);
  });

  it('the toast Undo refuses (visibly) when another change came after the drop', async () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    moveTo(350, 50);
    flush();
    drop(350, 50);
    const undoToast = get(toast).find((t) => t.action?.label === 'Undo')!;
    const { apply } = await import('#lib/stores/editSession.ts');
    apply('Other', (d: TreeDashboard) => ({ ...d, name: 'Renamed' }));
    undoToast.action!.onClick();
    expect(draft().name).toBe('Renamed');
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(6, 0));
    expect(get(toast).at(-1)?.message).toMatch(/Ctrl\+Z/);
  });
});

describe('the non-passive touchmove guard exists only while editing', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  /** Live non-passive touchmove listeners per element, tracked through add/remove. */
  function trackTouchmove() {
    const live = new Map<EventTarget, number>();
    const add = HTMLElement.prototype.addEventListener;
    const rem = HTMLElement.prototype.removeEventListener;
    vi.spyOn(HTMLElement.prototype, 'addEventListener').mockImplementation(function (
      this: HTMLElement, type: string, fn: EventListenerOrEventListenerObject, opts?: boolean | AddEventListenerOptions
    ) {
      if (type === 'touchmove' && typeof opts === 'object' && opts.passive === false) live.set(this, (live.get(this) ?? 0) + 1);
      return add.call(this, type, fn, opts);
    });
    vi.spyOn(HTMLElement.prototype, 'removeEventListener').mockImplementation(function (
      this: HTMLElement, type: string, fn: EventListenerOrEventListenerObject, opts?: boolean | EventListenerOptions
    ) {
      if (type === 'touchmove' && live.has(this)) live.set(this, live.get(this)! - 1);
      return rem.call(this, type, fn, opts);
    });
    return () => [...live.values()].reduce((n, v) => n + v, 0);
  }

  it('dragSource, resizeSource and tabSource add it on enable and remove it on disable/destroy', () => {
    const count = trackTouchmove();
    const el = () => document.body.appendChild(document.createElement('div'));
    const d = dragSource(el(), { id: 'a', enabled: false });
    const r = resizeSource(el(), { id: 'a', edge: 'corner', metrics: GRID, enabled: false });
    const t = tabSource(el(), { tabId: 't1', enabled: false });
    expect(count()).toBe(0); // view mode: none at all
    d.update!({ id: 'a', enabled: true });
    r.update!({ id: 'a', edge: 'corner', metrics: GRID, enabled: true });
    t.update!({ tabId: 't1', enabled: true });
    expect(count()).toBe(3);
    d.update!({ id: 'a', enabled: true }); // re-enabling adds no duplicate
    expect(count()).toBe(3);
    d.update!({ id: 'a', enabled: false });
    expect(count()).toBe(2);
    r.destroy!();
    t.destroy!();
    d.destroy!();
    expect(count()).toBe(0);
  });

  it('a view-mode canvas registers no non-passive touchmove listener; entering edit mode adds them', async () => {
    vi.stubGlobal('ResizeObserver', FakeRO);
    const count = trackTouchmove();
    const d = draft();
    const view = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: false });
    await tick();
    expect(view.container.querySelector('[data-node-id="a"]')).toBeTruthy();
    expect(count()).toBe(0);
    await view.rerender({ dashboard: d, tab: d.tabs[0], editing: true });
    await tick();
    expect(count()).toBeGreaterThan(0);
  });
});

describe('the drag refusal reason is announced', () => {
  it('a polite live region outside the aria-hidden layer carries "not allowed: <reason>" while it applies', async () => {
    render(DragLayer);
    await tick();
    const live = () => document.querySelector('[data-testid="drag-announce"]') as HTMLElement | null;
    expect(live()).toBeTruthy(); // mounted before any drag, so changes are announced
    expect(live()!.getAttribute('aria-live')).toBe('polite');
    expect(live()!.closest('[aria-hidden="true"]')).toBeNull();
    expect(live()!.textContent!.trim()).toBe('');
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    where = null;
    moveTo(350, 50);
    flush();
    await tick();
    const t = get(drag)!.target!;
    expect(t.kind).toBe('invalid');
    expect(live()!.textContent).toContain(`Not allowed: ${t.kind === 'invalid' ? t.reason : ''}`);
    where = { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid' };
    moveTo(350, 60);
    flush();
    await tick();
    expect(live()!.textContent!.trim()).toBe('');
    drop(350, 60);
  });
});

describe('the tab rail scrolls sideways during a drag', () => {
  const RAIL = { left: 0, top: 0, width: 500, height: 40 };
  /**
   * A rail whose strip shows 500 of 3000 px, and a stub that puts the pointer over a tab in it (by
   * default 80 px wide, 20 px left of the pointer; `tabAt` places it otherwise).
   */
  function railEnv(scrollLeft: number, tabAt: (x: number) => { left: number; width: number } = (x) => ({ left: x - 20, width: 80 }), tabUnder: () => string = () => 't2') {
    const strip = document.createElement('div');
    strip.setAttribute('data-drag-tabbar', '');
    const rail = document.createElement('div');
    rail.setAttribute('data-drag-tabrail', '');
    rail.appendChild(strip);
    document.body.appendChild(rail);
    const scrollElByX = vi.fn();
    setDragEnv({
      hitTest: (x) => ({
        container: null, dx: 0, dy: 0, tabId: tabUnder(), tabRect: { ...tabAt(x), top: 0, height: 40 }, tabRail: rail
      }),
      raf: (cb) => {
        frames.push(cb);
        return frames.length;
      },
      cancelRaf: () => {
        frames = [];
      },
      measure: (e) => (e === rail || e === strip ? RAIL : sourceRect),
      viewport: () => ({ width: 2000, height: 2000 }),
      scrollBy: () => {},
      scrollElByX,
      scrollMetrics: () => ({ scrollLeft, clientWidth: 500, scrollWidth: 3000 })
    });
    return { strip, scrollElByX };
  }

  it('railEdgeStep', () => {
    const m = (scrollLeft: number) => ({ scrollLeft, clientWidth: 500, scrollWidth: 3000 });
    const left = railEdgeStep(10, RAIL, m(500));
    expect(left).toBeLessThan(0);
    expect(left).toBeGreaterThanOrEqual(-20);
    expect(railEdgeStep(10, RAIL, m(0))).toBe(0); // already at the start
    expect(railEdgeStep(250, RAIL, m(500))).toBe(0); // mid-rail
    expect(railEdgeStep(495, RAIL, m(500))).toBeGreaterThan(0);
    expect(railEdgeStep(495, RAIL, m(2500))).toBe(0); // already at the end
    expect(railEdgeStep(495, RAIL, { scrollLeft: 0, clientWidth: 500, scrollWidth: 500 })).toBe(0); // no overflow
  });

  it('the rail edge-scrolls during a drag', () => {
    const { strip, scrollElByX } = railEnv(500);
    setActiveTab('t1');
    const el = document.createElement('button');
    document.body.appendChild(el);
    const t = tabSource(el, { tabId: 't1', enabled: true });
    startMouseDrag(el, 100, 20);
    moveTo(490, 20);
    flush();
    expect(get(drag)?.tab).toBe('t1');
    expect(scrollElByX).toHaveBeenCalled();
    const [onEl, dx] = scrollElByX.mock.calls.at(-1)!;
    expect(onEl).toBe(strip);
    expect(dx).toBeGreaterThan(0);
    // Held still, it keeps scrolling (the next frame is already asked for).
    const n = scrollElByX.mock.calls.length;
    flush();
    expect(scrollElByX.mock.calls.length).toBeGreaterThan(n);
    t.destroy();
  });

  it('no tab dwell while the rail edge-scrolls; the dwell works there once it is at its end', () => {
    setActiveTab('t1');
    const { scrollElByX } = railEnv(500);
    const { el } = source('a');
    startMouseDrag(el, 100, 20);
    moveTo(490, 20);
    flush();
    expect(scrollElByX).toHaveBeenCalled();
    expect(get(drag)?.dwell).toBeUndefined();
    drop(490, 20);
    // At the end the strip can't scroll right: holding over the tab there opens it.
    resetDragForTests();
    env();
    setActiveTab('t1');
    const { scrollElByX: still } = railEnv(2500);
    const { el: el2 } = source('b');
    startMouseDrag(el2, 100, 20);
    moveTo(490, 20);
    flush();
    expect(still).not.toHaveBeenCalled();
    expect(get(drag)?.dwell?.key).toBe('tab:t2');
  });

  it('a tab near the strip\'s edge can be held open: its reveal never walks the open tab under a still pointer', () => {
    vi.useFakeTimers();
    try {
      const switched: string[] = [];
      setActiveTab('t1');
      setTabSwitcher((id) => {
        switched.push(id);
        setActiveTab(id);
        return true;
      });
      // Mid-rail (no edge-scroll), and the tab's right end is 4 px from the strip's: opening it scrolls the row.
      let tabId = 't2';
      railEnv(1000, () => ({ left: 380, width: 100 }), () => tabId);
      const { el } = source('a');
      startMouseDrag(el, 100, 20);
      moveTo(400, 20);
      flush();
      expect(get(drag)?.dwell?.key).toBe('tab:t2');
      vi.advanceTimersByTime(OPEN_DWELL_MS);
      expect(switched).toEqual(['t2']);

      // The row scrolled: another tab is now under the still pointer. Held there, nothing happens.
      tabId = 't3';
      moveTo(402, 21); // a shaking hand is not a move
      flush();
      expect(get(drag)?.dwell).toBeUndefined();
      vi.advanceTimersByTime(OPEN_DWELL_MS * 3);
      expect(switched).toEqual(['t2']);

      // A real move is a new choice: that tab can be held open too.
      moveTo(430, 20);
      flush();
      expect(get(drag)?.dwell?.key).toBe('tab:t3');
      vi.advanceTimersByTime(OPEN_DWELL_MS);
      expect(switched).toEqual(['t2', 't3']);
      drop(430, 20);
    } finally {
      vi.useRealTimers();
    }
  });

  it('a new drag starts free to hold over the same spot', () => {
    vi.useFakeTimers();
    try {
      const switched: string[] = [];
      setActiveTab('t1');
      setTabSwitcher((id) => {
        switched.push(id);
        setActiveTab(id);
        return true;
      });
      let tabId = 't2';
      railEnv(1000, () => ({ left: 380, width: 100 }), () => tabId);
      const first = source('a').el;
      startMouseDrag(first, 100, 20);
      moveTo(400, 20);
      flush();
      vi.advanceTimersByTime(OPEN_DWELL_MS);
      drop(400, 20);
      tabId = 't3';
      startMouseDrag(source('b').el, 100, 20);
      moveTo(400, 20);
      flush();
      expect(get(drag)?.dwell?.key).toBe('tab:t3');
    } finally {
      vi.useRealTimers();
    }
  });
});

// ---------------------------------------------------------------- Task 6: hold over a closed folder to open it

/** t1: tile a; open folder F [k1, k2, S (closed) [z, T (closed) [x1]], k3, k4]; closed box B [b1]. */
function holdDash(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
      tile('a', at(0, 0)),
      folder('F', p(0, 4, 8, 8), [
        tile('k1'), tile('k2'),
        folder('S', undefined, [tile('z'), folder('T', undefined, [tile('x1')], { folder: { open: false } })], { folder: { open: false } }),
        tile('k3'), tile('k4')
      ]),
      folder('B', p(10, 0, 6, 6), [tile('b1')], { folder: { open: false } }),
      folder('C', p(10, 8, 6, 6), [tile('c1')], { folder: { open: false } })
    ] }]
  };
}

describe('hold over a closed folder to open it (Task 6)', () => {
  let at: (x: number, y: number) => HitResult;
  type B4 = { id: string; left: number; top: number; width: number; height: number };
  const squares = (ids: string[]): B4[] =>
    ids.map((id, i) => ({ id, left: (i % 2) * 100, top: Math.floor(i / 2) * 100, width: 100, height: 100 }));
  /**
   * A hit on folder `fid`'s page (content origin 0, 300): its items 100 px squares, 2 a row. `around`: the
   * folders it is drawn open inside (innermost first), for `within`.
   */
  function page(fid: string, ids: string[], around: string[] = []) {
    const boxes = squares(ids);
    return (x: number, y: number): HitResult => {
      const dx = x, dy = y - 300;
      const under = boxes.find((b) => dx >= b.left && dx < b.left + b.width && dy >= b.top && dy < b.top + b.height);
      return {
        container: { ref: { tabId: 't1', folderId: fid }, metrics: FLOW, layout: 'flow', left: 0, top: 300 },
        dx, dy,
        ...(under ? { nodeId: under.id, node: { ...under } } : {}),
        flowPage: { folderId: fid, page: 0, perPage: 8, count: ids.length, boxes },
        within: [...(under ? [under.id] : []), fid, ...around],
        withinOpen: [fid, ...around]
      };
    };
  }
  const F_PAGE = ['k1', 'k2', 'S', 'k3', 'k4'];
  /** S's tile on F's page: (0, 400) to (100, 500); its middle 60 % is 20..80 × 420..480. */
  const S_MID = { x: 50, y: 450 };
  const order = (id: string) => (nodeIn(draft(), id) as FolderItem).folder.items.map((n) => n.id);
  const step = (ms: number) => {
    vi.advanceTimersByTime(ms);
    flush();
  };
  const go = (x: number, y: number) => {
    moveTo(x, y);
    flush();
  };

  beforeEach(() => {
    vi.useFakeTimers();
    resetEditor();
    resetOpenInPlaceForTests();
    setLayout([holdDash()]);
    startSession();
    at = () => ({ container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: 0, dy: 0 });
    setDragEnv({
      hitTest: (x, y) => at(x, y),
      raf: (cb) => { frames.push(cb); return frames.length; },
      cancelRaf: () => { frames = []; },
      measure: () => sourceRect,
      viewport: () => ({ width: 2000, height: 2000 }),
      scrollBy: () => {}
    });
  });
  afterEach(() => resetOpenInPlaceForTests());

  it('holding 650 ms over a closed folder\'s middle opens it', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    expect(get(drag)!.target).toMatchObject({ kind: 'into-folder', folderId: 'S' });
    expect(get(drag)!.dwell?.key).toBe('fopen:S');
    step(FOLDER_OPEN_DWELL_MS - 1);
    expect(get(openInPlaceFor('d1'))).toEqual({});
    step(1);
    // Open in place for the drag: drawn open (openInPlace's merged view), the real state untouched.
    expect(get(openInPlaceFor('d1'))).toEqual({ F: 'S' });
    expect(openChildOf('d1', 'F')).toBeNull();
    expect(get(drag)!.hoverOpen).toEqual([{ id: 'S', parent: 'F', entered: false }]);
    expect(FOLDER_OPEN_DWELL_MS).toBe(650);
  });

  it('the zone is the folder\'s middle 60 %: 20 % margins place beside it, no hold', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(21, 450); // 29 px from the middle of a 100 px tile: inside the 60 %
    expect(get(drag)!.target).toMatchObject({ kind: 'into-folder', folderId: 'S' });
    go(15, 450); // in the left 20 % margin: before S in F's order
    expect(get(drag)!.target).toMatchObject({ kind: 'place', index: 2 });
    expect(get(drag)!.dwell).toBeUndefined();
  });

  it('works at every depth, and for a closed folder on the tab', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    // S is now drawn open: its own page (z, T) under the pointer, inside F.
    at = page('S', ['z', 'T'], ['F']);
    go(150, 350); // T's middle
    expect(get(drag)!.dwell?.key).toBe('fopen:T');
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(openInPlaceFor('d1'))).toEqual({ F: 'S', S: 'T' });
    expect(get(drag)!.hoverOpen!.map((e) => e.id)).toEqual(['S', 'T']);

    // A closed box on the tab: drawn open for the drag (the layer's boxes), its saved state untouched.
    at = (x, y) => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    go(550, 50);
    expect(get(drag)!.target).toMatchObject({ kind: 'into-folder', folderId: 'B' });
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(dragOpenLayer)?.boxes).toEqual(['B']);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(false);
  });

  it('drop before ripening appends', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS - 200);
    drop(S_MID.x, S_MID.y);
    expect(order('S')).toEqual(['z', 'T', 'a']);
    expect(get(openInPlaceFor('d1'))).toEqual({}); // it never opened
    expect(get(dragOpenLayer)).toBeNull();
  });

  it('a drop inside the folder it opened lands there and keeps it open; nothing else is kept', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    at = page('S', ['z', 'T'], ['F']);
    go(110, 320); // T's left quarter: before T
    step(REST_MS);
    drop(110, 320);
    expect(order('S')).toEqual(['z', 'a', 'T']);
    expect(openChildOf('d1', 'F')).toBe('S'); // as a click would open it: openInPlace, never saved
    expect(get(dragOpenLayer)).toBeNull();
    expect((nodeIn(draft(), 'S') as FolderItem).folder.open).toBe(false); // the saved state is untouched
  });

  it('a drop inside keeps the page the drag showed on its way (the dropped item stays in view), also in a closed tab folder it opened, which stays open', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    setDragPage('d1', 'F', 1); // S opened on F's next page: the box followed it there for the drag
    at = page('S', ['z', 'T'], ['F']);
    go(110, 320);
    step(REST_MS);
    drop(110, 320);
    expect(order('S')).toEqual(['z', 'a', 'T']);
    expect(get(folderNavFor('d1')).page, 'F stays open: the page holding the drop is kept').toEqual({ F: 1 });

    // A closed folder on the tab, opened by the hold (change round 2, Jonathan): the drop stores it open and
    // its page is kept, as for any open folder.
    resetOpenInPlaceForTests();
    const { el: k } = source('k1');
    startMouseDrag(k, 50, 50);
    at = (x, y) => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(dragOpenLayer)?.boxes).toEqual(['B']);
    setDragPage('d1', 'B', 1);
    at = (x, y) => ({
      ...page('B', ['b1'], [])(x, y),
      within: ['B'], withinOpen: ['B']
    });
    go(150, 320);
    step(REST_MS);
    drop(150, 320);
    expect(order('B')).toEqual(['b1', 'k1']);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(true);
    expect(get(folderNavFor('d1')).page, 'it stays open: its page is remembered like any open folder').toEqual({ F: 1, B: 1 });
    // Fix round 3, M1: undoing that drop closes it and forgets the page it remembered.
    undoEdit();
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(false);
    expect(get(folderNavFor('d1')).page, 'nothing of it left in this browser').toEqual({ F: 1 });
    // Fix round 4, m4a: redoing the drop shows the box at that page again (the item is not a page-turn away).
    redoEdit();
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(true);
    expect(get(folderNavFor('d1')).page, 'redo remembers the page again').toEqual({ F: 1, B: 1 });
  });

  it('a page turned by hand after the drop stays when the session updates again with the same draft (Save) (m-b)', async () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = (x, y) => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    setDragPage('d1', 'B', 1);
    at = (x, y) => ({ ...page('B', ['b1'], [])(x, y), within: ['B'], withinOpen: ['B'] });
    go(150, 320);
    step(REST_MS);
    drop(150, 320);
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1 });
    setFolderPage('d1', 'B', 0); // the person turns it back by hand
    const droppedDraft = draft();
    vi.mocked(api.saveDashboard).mockResolvedValue({ revision: 6 } as never);
    expect(await save()).toBe('saved'); // a real Save: the session emits again, the draft object is the same
    expect(draft(), 'the very same draft').toBe(droppedDraft);
    expect(get(folderNavFor('d1')).page.B ?? 0, 'the hand-turned page stays').toBe(0);
    undoEdit();
    redoEdit(); // a change of draft still applies the drop's own memory
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1 });
  });

  it('two drops into hold-opened tab folders each keep their own undo: the second does not clobber the first (m4b)', () => {
    const boxHit = (id: string, left: number, top: number) => (x: number, y: number): HitResult => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: id, node: { id, left, top, width: 100, height: 100 }, within: [id], withinOpen: []
    });
    const dropInto = (src: string, id: string, left: number, top: number, child: string) => {
      const { el } = source(src);
      startMouseDrag(el, 50, 50);
      at = boxHit(id, left, top);
      go(left + 50, top + 50);
      step(FOLDER_OPEN_DWELL_MS);
      setDragPage('d1', id, 1);
      at = (x, y) => ({ ...page(id, [child], [])(x, y), within: [id], withinOpen: [id] });
      go(150, 320);
      step(REST_MS);
      drop(150, 320);
    };
    dropInto('a', 'B', 500, 0, 'b1');
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1 });
    dropInto('k1', 'C', 500, 400, 'c1');
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1, C: 1 });
    undoEdit(); // the second
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1 });
    undoEdit(); // the first: its page is forgotten too
    expect(get(folderNavFor('d1')).page, 'nothing of either left in this browser').toEqual({});
    redoEdit();
    redoEdit();
    expect(get(folderNavFor('d1')).page).toEqual({ B: 1, C: 1 });
  });

  it('a drop that changes nothing leaves no inner folder the drag opened remembered open (m4c)', () => {
    const { el } = source('z');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(dragOpenLayer)).not.toBeNull();
    at = page('S', ['z', 'T'], ['F']);
    go(10, 320); // z's own left quarter: back before z, where it already is
    step(REST_MS);
    const undoBefore = get(session)!.undo.length;
    drop(10, 320);
    expect(get(session)!.undo.length, 'nothing was applied').toBe(undoBefore);
    expect(openChildOf('d1', 'F'), 'the folder the hold opened is not remembered open').toBeNull();
    expect(get(dragOpenLayer)).toBeNull();
  });

  it('a drop into a closed tab folder the hold opened stores it open in the same undo step; drop elsewhere or cancel stores nothing (change round 2)', () => {
    const bHit = (x: number, y: number): HitResult => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    const inB = (x: number, y: number): HitResult => ({ ...page('B', ['b1'], [])(x, y), within: ['B'], withinOpen: ['B'] });
    const undoBefore = get(session)!.undo.length;
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = bHit;
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    at = inB;
    go(150, 320);
    step(REST_MS);
    drop(150, 320);
    expect(order('B')).toEqual(['b1', 'a']);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open, 'stored open, as opening it by hand').toBe(true);
    expect(get(session)!.undo.length, 'one undo step for the drop and the open').toBe(undoBefore + 1);
    undoEdit();
    expect(order('B'), 'one undo puts the item back').toEqual(['b1']);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open, 'and closes the folder').toBe(false);
    expect(nodeIn(draft(), 'a')!.placement).toBeTruthy();
    redoEdit(); // fix round 3, M2: redo does both
    expect(order('B')).toEqual(['b1', 'a']);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(true);
    undoEdit();

    // Opened by the hold, then the drop lands elsewhere: it closes, nothing stored about it.
    const { el: e2 } = source('a');
    startMouseDrag(e2, 50, 50);
    at = bHit;
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    at = page('F', F_PAGE);
    go(110, 320);
    step(REST_MS);
    drop(110, 320);
    expect(order('F')[1]).toBe('a');
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(false);
    expect(get(dragOpenLayer)).toBeNull();

    // Cancelled while it is open: nothing changes.
    const before = draft();
    const { el: e3 } = source('k1');
    startMouseDrag(e3, 50, 50);
    at = bHit;
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    expect(draft()).toBe(before);
    expect((nodeIn(draft(), 'B') as FolderItem).folder.open).toBe(false);
  });

  it('a closed tab folder the drag opened closes when the drag leaves it, even before it was entered (M1)', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = (x, y) => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    go(550, 50);
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(dragOpenLayer)?.boxes).toEqual(['B']);
    go(560, 60); // on it (its own node, its edge: no body or bar under the pointer): it stays
    expect(get(dragOpenLayer)?.boxes).toEqual(['B']);
    at = (x, y) => ({ container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y, within: [], withinOpen: [] });
    go(900, 900);
    expect(get(dragOpenLayer)?.boxes).toEqual([]);
  });

  it('dragging away closes the hover-opened folder; nothing stored', () => {
    const keys = () => Object.keys(localStorage).sort().join();
    const storedBefore = keys();
    const undoBefore = get(session)!.undo.length;
    const draftBefore = draft();
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    // Not yet inside it as drawn open (it may have opened on F's next page): it stays while in F.
    at = page('F', ['k1', 'k2', 'S', 'k3', 'k4']);
    go(150, 320);
    expect(get(openInPlaceFor('d1'))).toEqual({ F: 'S' });
    // Inside it, then out of it again (still in F): it closes.
    at = page('S', ['z', 'T'], ['F']);
    go(10, 310);
    expect(get(drag)!.hoverOpen).toEqual([{ id: 'S', parent: 'F', entered: true }]);
    at = page('F', ['k1', 'k2', 'S', 'k3', 'k4']);
    go(150, 320);
    expect(get(drag)!.hoverOpen).toBeUndefined();
    expect(get(openInPlaceFor('d1'))).toEqual({});
    // Opened again and never entered: leaving F closes it too.
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    expect(get(openInPlaceFor('d1'))).toEqual({ F: 'S' });
    at = () => ({ container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: 900, dy: 900, within: [], withinOpen: [] });
    go(900, 900);
    expect(get(openInPlaceFor('d1'))).toEqual({});
    // Escape: nothing changed anywhere — not the draft, not undo, not this browser's memory.
    at = page('F', F_PAGE);
    go(S_MID.x, S_MID.y);
    step(FOLDER_OPEN_DWELL_MS);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    expect(get(drag)).toBeNull();
    expect(get(dragOpenLayer)).toBeNull();
    expect(get(openInPlaceFor('d1'))).toEqual({});
    expect(draft()).toBe(draftBefore);
    expect(get(session)!.undo.length).toBe(undoBefore);
    expect(keys()).toBe(storedBefore);
    expect(get(folderNavFor('d1')).page).toEqual({});
    void undoEdit;
  });

  it('passing over items does not reorder them until the pointer rests', async () => {
    render(DragLayer, { tabId: 't1' });
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(110, 320); // k2's left quarter: before k2
    expect(get(drag)!.target).toMatchObject({ kind: 'place', index: 1 });
    expect(get(drag)!.shown).toEqual({ target: null, marker: undefined, view: undefined });
    await tick();
    expect(document.querySelector('.drag-layer .marker')).toBeNull();
    step(REST_MS);
    expect(get(drag)!.shown).toBeUndefined();
    await tick();
    const marker = () => (document.querySelector('.drag-layer .marker') as HTMLElement | null)?.style.left;
    expect(marker()).toBe('98px'); // at k2's left edge (100 − 2)
    // Drawn above the dragged tile, which lies over it (F1).
    const [ghost, mark] = ['.ghost', '.marker'].map((c) => document.querySelector(`.drag-layer ${c}`) as HTMLElement);
    expect(ghost.compareDocumentPosition(mark) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    go(110, 420); // k3's left quarter
    go(10, 520); // k4's left quarter, passing
    expect(get(drag)!.target).toMatchObject({ kind: 'place', index: 4 });
    expect(get(drag)!.shown?.target).toMatchObject({ kind: 'place', index: 1 });
    await tick();
    expect(marker()).toBe('98px'); // still where it rested
    step(REST_MS - 1);
    await tick();
    expect(marker()).toBe('98px');
    step(1);
    await tick();
    expect(get(drag)!.shown).toBeUndefined();
    expect((document.querySelector('.drag-layer .marker') as HTMLElement).style.top).toBe('500px'); // k4's row
  });

  it('a quick drop lands at the last pending place', () => {
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', ['k1', 'k2', 'S', 'k3']);
    go(110, 320);
    step(REST_MS); // rested before k2
    go(110, 420); // before k3, not rested
    expect(get(drag)!.shown?.target).toMatchObject({ index: 1 });
    drop(110, 420);
    expect(order('F')).toEqual(['k1', 'k2', 'S', 'a', 'k3', 'k4']);
  });

  it('holding over a tile still merges, with its own cue; a closed folder\'s cue says Into and Hold to open', async () => {
    render(DragLayer, { tabId: 't1' });
    const { el } = source('a');
    startMouseDrag(el, 50, 50);
    at = page('F', F_PAGE);
    go(50, 350); // k1's middle
    expect(get(drag)!.dwell?.key).toBe('merge:k1');
    await tick();
    const cue = () => document.querySelector('.drag-layer .cue') as HTMLElement | null;
    expect(cue()?.getAttribute('data-drag-cue')).toBe('merge');
    expect(cue()?.textContent).toContain('Hold to make a folder');
    step(MERGE_DWELL_MS);
    await tick();
    expect(get(drag)!.target).toMatchObject({ kind: 'merge', targetTileId: 'k1' });
    expect(cue()?.textContent).toContain('Make a folder');
    expect(get(openInPlaceFor('d1'))).toEqual({});
    go(S_MID.x, S_MID.y);
    await tick();
    expect(cue()?.getAttribute('data-drag-cue')).toBe('open');
    expect(cue()?.textContent).toContain('Into "S"');
    expect(cue()?.textContent).toContain('Hold to open');
  });

  it('the dragged item leaves the flow after a folder the drag opened (so the opening can\'t displace it)', () => {
    const tab: TreeTab = { id: 't1', name: 'Main', stopsStatusChecks: false, items: [
      folder('F', p(0, 0, 8, 8), [tile('k1'), tile('a'), folder('S', undefined, []), tile('k2'), tile('b'), tile('k3')])
    ] };
    const out = applyDragOut(tab, { F: 'S' }, ['a', 'b']);
    const f = out.items[0] as FolderItem & { dragOut?: string[] };
    // Before S it stays (S can't move it, and S stays where it was held); after S it leaves the flow.
    expect(f.folder.items.map((n) => n.id)).toEqual(['k1', 'a', 'S', 'k2', 'k3']);
    expect(f.dragOut).toEqual(['b']);
    expect((tab.items[0] as FolderItem).folder.items).toHaveLength(6); // never modified
    expect(applyDragOut(tab, {}, ['a'])).toBe(tab);
    expect(applyDragOut(tab, { F: 'S' }, [])).toBe(tab);
    // A drop's place still counts in the real order: the end of a page drawn without b.
    const order = ['k1', 'a', 'S', 'k2', 'b', 'k3', 'k4'];
    const fp = { folderId: 'F', page: 0, perPage: 5, count: 5, out: ['b'],
      boxes: [{ id: 'k1', left: 0, top: 0, width: 100, height: 100 }, { id: 'k3', left: 0, top: 100, width: 100, height: 100 }] };
    // Below the items: the end of that page = after k3 (the drawn page is k1 a S k2 k3).
    expect(flowIndex(order, new Set(['a', 'b']), fp, 50, 500).index).toBe(4);
  });

  // R25-3: the program's own fault mid-drag. With unsaved changes a reload loses them, so the message says to save first.
  describe('a fault while a folder is shown or remembered for the drag', () => {
    const PROGRAM = "Cannot read properties of undefined (reading 'x')";
    let said: ReturnType<typeof vi.spyOn>;
    let log: ReturnType<typeof vi.spyOn>;
    const breaks = (fn: string, error: Error = new TypeError(PROGRAM)) => Object.assign(broken, { fn, error });
    const messages = () => said.mock.calls.map((c: unknown[]) => c[0]);
    const change = () => apply('Rename', (d) => ({ ...d, name: 'Home 2' }));
    const cancel = () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    const bHit = (x: number, y: number): HitResult => ({
      container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y,
      nodeId: 'B', node: { id: 'B', left: 500, top: 0, width: 100, height: 100 }, within: ['B'], withinOpen: []
    });
    const holdOverS = () => {
      startMouseDrag(source('a').el, 50, 50);
      at = page('F', F_PAGE);
      go(S_MID.x, S_MID.y);
      step(FOLDER_OPEN_DWELL_MS);
    };
    const holdOverNext = () => {
      startMouseDrag(source('a').el, 50, 50);
      at = (x, y) => ({ ...page('F', F_PAGE)(x, y), pageBar: { folderId: 'F', dir: 'next', page: 0 } });
      go(150, 530);
      step(OPEN_DWELL_MS);
    };
    beforeEach(() => {
      said = vi.spyOn(toast, 'error');
      log = vi.spyOn(console, 'error').mockImplementation(() => {});
    });
    afterEach(() => {
      broken.fn = '';
      setTabSwitcher(null);
      said.mockRestore();
      log.mockRestore();
    });

    it.each([
      ['opening a folder', "Couldn't open the folder during the drag", 'setDragOpens', holdOverS],
      ["turning a folder's page", "Couldn't turn the folder's page during the drag", 'setFolderPage', holdOverNext],
      ['switching tab', "Couldn't switch tab during the drag", '', () => {
        setTabSwitcher(() => { throw broken.error; });
        crumbAction('tab:t2')!();
      }]
    ])('%s: with unsaved changes it says to save first; with none, to reload; a refusal of HOPS\'s keeps its reason', (_what, words, fn, act) => {
      breaks(fn);
      act();
      expect(messages()).toEqual([`${words}. ${afterPageFault(false)}`]);
      expect(log.mock.calls.flat().map(String).join(' ')).toContain(PROGRAM);
      cancel();
      said.mockClear();
      change();
      act();
      expect(messages()).toEqual([`${words}. ${afterPageFault(true)}`]);
      cancel();
      said.mockClear();
      breaks(fn, new TreeOpError('That folder no longer exists.'));
      act();
      expect(messages()).toEqual([`${words}: That folder no longer exists.`]);
    });

    it('keeping the folder open after the drop: the drop is an unsaved change, so it says to save first', () => {
      holdOverS();
      at = page('S', ['z', 'T'], ['F']);
      go(110, 320);
      step(REST_MS);
      breaks('openInPlace');
      drop(110, 320);
      expect(order('S')).toEqual(['z', 'a', 'T']);
      expect(messages()).toEqual([`Couldn't keep the folder open after the drop. ${afterPageFault(true)}`]);
    });

    it("the page holding the drop: after the drop, on Undo (nothing unsaved any more) and on Redo", () => {
      startMouseDrag(source('a').el, 50, 50);
      at = bHit;
      go(550, 50);
      step(FOLDER_OPEN_DWELL_MS);
      setDragPage('d1', 'B', 1);
      at = (x, y) => ({ ...page('B', ['b1'], [])(x, y), within: ['B'], withinOpen: ['B'] });
      go(150, 320);
      step(REST_MS);
      breaks('setFolderPage');
      drop(150, 320);
      expect(order('B')).toEqual(['b1', 'a']);
      undoEdit();
      redoEdit();
      expect(messages()).toEqual([
        `Couldn't show the page holding the drop. ${afterPageFault(true)}`,
        `Couldn't forget the folder's page. ${afterPageFault(false)}`,
        `Couldn't show the folder's page. ${afterPageFault(true)}`
      ]);
    });
  });
});


// ---------------------------------------------------------------- Task 6 (multi-select): a group drag
function groupDash(inF: string[] = ['k1', 'k2']): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [
      { id: 't1', name: 'Main', stopsStatusChecks: false, items: [
        tile('a', at(0, 0)), tile('b', at(2, 0)), tile('g', at(6, 0)),
        folder('F', p(0, 4, 8, 6), inF.map((k) => tile(k)), { folder: { open: false } })
      ] },
      { id: 't2', name: 'Two', stopsStatusChecks: false, items: [tile('fa', at(0, 0))] }
    ]
  };
}

describe('a group drag (multi-select, Task 6)', () => {
  type B4 = { left: number; top: number; width: number; height: number };
  /** t1's drawn boxes (25 px cells: a Medium tile is 100 px); k1 is listed first: it is drawn on top of F. */
  let boxes: { id: string; box: B4 }[];
  let tabUnder: string | null;
  let onPage: HitResult['flowPage'] | null;
  const F_PAGE: HitResult['flowPage'] = {
    folderId: 'F', page: 0, perPage: 4, count: 2,
    boxes: [{ id: 'k1', left: 0, top: 0, width: 100, height: 100 }, { id: 'k2', left: 100, top: 0, width: 100, height: 100 }]
  };
  const kids = (id: string) => (nodeIn(draft(), id) as FolderItem).folder.items;
  const ids = (list: { id: string }[]) => list.map((n) => n.id);
  const names = (list: { id: string }[]) => list.map((n) => (n as { name?: string }).name);
  const undos = () => get(session)!.undo.length;
  const go = (x: number, y: number, extra: PointerEventInit = {}) => {
    moveTo(x, y, extra);
    flush();
  };
  /** Tick these items (the selection order is the order given). */
  const tickAll = (...list: string[]) => list.forEach((id) => toggleNode(id, true));
  /** Press `id` at its box's centre (it is grabbed in the middle) and cross the threshold. */
  function grab(id: string, extra: PointerEventInit = {}) {
    const b = boxes.find((x) => x.id === id)!.box;
    sourceRect = { ...b };
    const { el } = source(id);
    startMouseDrag(el, b.left + b.width / 2, b.top + b.height / 2, extra);
  }

  beforeEach(() => {
    vi.useFakeTimers();
    resetEditor();
    resetOpenInPlaceForTests();
    setLayout([groupDash()]);
    startSession();
    setActiveTab('t1');
    boxes = [
      { id: 'a', box: { left: 0, top: 0, width: 100, height: 100 } },
      { id: 'b', box: { left: 100, top: 0, width: 100, height: 100 } },
      { id: 'g', box: { left: 300, top: 0, width: 100, height: 100 } },
      { id: 'k1', box: { left: 0, top: 200, width: 100, height: 100 } },
      { id: 'F', box: { left: 0, top: 200, width: 400, height: 300 } }
    ];
    tabUnder = null;
    onPage = null;
    setDragEnv({
      hitTest: (x, y): HitResult => {
        if (tabUnder) return { container: null, dx: 0, dy: 0, tabId: tabUnder, tabRect: { left: 0, top: 0, width: 100, height: 40 } };
        if (onPage) {
          return { container: { ref: { tabId: 't1', folderId: 'F' }, metrics: FLOW, layout: 'flow', left: 0, top: 0 }, dx: x, dy: y, flowPage: onPage };
        }
        const out: HitResult = { container: { ref: { tabId: 't1' }, metrics: GRID, layout: 'grid', left: 0, top: 0 }, dx: x, dy: y };
        const n = boxes.find((b) => x >= b.box.left && x < b.box.left + b.box.width && y >= b.box.top && y < b.box.top + b.box.height);
        if (n) {
          out.nodeId = n.id;
          out.node = { id: n.id, ...n.box };
        }
        out.within = n ? [n.id] : [];
        return out;
      },
      raf: (cb) => { frames.push(cb); return frames.length; },
      cancelRaf: () => { frames = []; },
      measure: () => sourceRect,
      viewport: () => ({ width: 2000, height: 2000 }),
      scrollBy: () => {}
    });
  });
  afterEach(() => resetOpenInPlaceForTests());

  it('group place on tab keeps relative offsets, one undo step', () => {
    tickAll('b', 'a');
    grab('b');
    expect(get(drag)!.ids).toEqual(['b', 'a']); // the grabbed item first: it anchors the geometry
    expect(get(drag)!.order).toEqual(['a', 'b']); // reading order
    go(850, 550);
    drop(850, 550);
    // b (grabbed in its middle) at the cell under the ghost's top-left; a keeps its 4 cells to b's left.
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual({ x: 32, y: 20, w: 4, h: 4 });
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual({ x: 28, y: 20, w: 4, h: 4 });
    expect(undos()).toBe(1);
    expect(get(toast).at(-1)?.message).toBe('Moved 2 tiles to "Main"');
    undoEdit();
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0));
    expect(boxOf(nodeIn(draft(), 'b') as never)).toEqual(p(2, 0));
  });

  it('group into a gap in a folder inserts in reading order', () => {
    tickAll('g', 'b', 'a');
    grab('g');
    onPage = F_PAGE;
    go(120, 50); // k2's left half: before k2
    expect(get(drag)!.target).toMatchObject({ kind: 'place', to: { tabId: 't1', folderId: 'F' }, index: 1 });
    drop(120, 50);
    expect(ids(kids('F'))).toEqual(['k1', 'a', 'b', 'g', 'k2']);
    expect(undos()).toBe(1);
  });

  it('group merge onto a tile: tile first then the group in reading order', () => {
    tickAll('b', 'F', 'a');
    grab('b');
    go(350, 50); // the ghost's centre on g's centre
    vi.advanceTimersByTime(MERGE_DWELL_MS);
    flush();
    expect(get(drag)!.target).toEqual({ kind: 'merge', targetTileId: 'g' });
    drop(350, 50);
    const made = draft().tabs[0].items.find((n) => n.kind === 'folder' && n.id !== 'F' && kids(n.id).some((k) => k.id === 'g'))!;
    expect(ids(kids(made.id))).toEqual(['g', 'a', 'b', 'F']);
    expect(undos()).toBe(1);
  });

  it('group into folder appends in reading order', () => {
    tickAll('g', 'a', 'b');
    grab('g');
    go(200, 400); // F's middle (k1 is not under the ghost's centre)
    expect(get(drag)!.target).toMatchObject({ kind: 'into-folder', folderId: 'F' });
    drop(200, 400);
    expect(ids(kids('F'))).toEqual(['k1', 'k2', 'a', 'b', 'g']);
    expect(undos()).toBe(1);
  });

  it('group onto a tab name moves to that tab', () => {
    tickAll('g', 'a');
    grab('g');
    tabUnder = 't2';
    go(50, 20);
    expect(get(drag)!.target).toMatchObject({ kind: 'tab-append', tabId: 't2' });
    drop(50, 20);
    const t2 = draft().tabs[1].items;
    expect(ids(t2)).toEqual(['fa', 'a', 'g']);
    expect(draft().tabs[0].items.some((n) => n.id === 'a' || n.id === 'g')).toBe(false);
    expect(get(toast).at(-1)?.message).toBe('Moved 2 tiles to "Two"');
    expect(undos()).toBe(1);
  });

  it.each([
    ['place', () => go(850, 550, { ctrlKey: true }), () => draft().tabs[0].items],
    ['into-folder', () => go(200, 400, { ctrlKey: true }), () => kids('F')],
    ['tab-append', () => { tabUnder = 't2'; go(50, 20, { ctrlKey: true }); }, () => draft().tabs[1].items]
  ])('Ctrl at drop copies the group (%s)', (kind, aim, where) => {
    tickAll('g', 'a');
    grab('g');
    aim();
    expect(get(drag)!.copy).toBe(true);
    expect(get(drag)!.target?.kind).toBe(kind);
    const before = draft();
    drop(0, 0, { ctrlKey: true });
    // The originals stay; two copies land; one undo step.
    expect(boxOf(nodeIn(draft(), 'a') as never)).toEqual(p(0, 0));
    expect(boxOf(nodeIn(draft(), 'g') as never)).toEqual(p(6, 0));
    const fresh = where().filter((n) => !nodeIn(before, n.id));
    expect(fresh).toHaveLength(2);
    if (kind !== 'place') expect(names(fresh)).toEqual(['A', 'G']); // inserted in reading order
    expect(undos()).toBe(1);
    expect(get(toast).at(-1)?.message).toMatch(/^Copied 2 tiles to /);
    expect([...get(selectedNodes)].sort()).toEqual(ids(fresh).sort()); // the copies are the selection
  });

  it('Ctrl at merge is refused with the reason', () => {
    tickAll('a', 'b');
    grab('b', { ctrlKey: true });
    go(350, 50, { ctrlKey: true });
    vi.advanceTimersByTime(MERGE_DWELL_MS);
    flush();
    const reason = "Release Ctrl/Cmd to make a folder — copying onto a tile isn't available.";
    expect(get(drag)!.target).toEqual({ kind: 'invalid', reason });
    const before = draft();
    drop(350, 50, { ctrlKey: true });
    expect(draft()).toBe(before);
    expect(get(toast).at(-1)).toMatchObject({ type: 'error', message: reason });
  });

  it('a selected tile is never a merge target', () => {
    // a is in the group; k1 is inside the ticked folder F, so it travels with it.
    tickAll('a', 'b', 'F');
    grab('b');
    for (const [x, y] of [[50, 50], [50, 250]]) {
      go(x, y);
      vi.advanceTimersByTime(MERGE_DWELL_MS * 2);
      flush();
      expect(get(drag)!.target?.kind).not.toBe('merge');
      expect(get(drag)!.dwell?.key ?? '').not.toMatch(/^merge:/);
    }
  });

  it('drop into a ticked folder refused: can\'t go inside itself', () => {
    tickAll('a', 'F');
    grab('a');
    onPage = F_PAGE;
    go(250, 50);
    expect(get(drag)!.target).toEqual({ kind: 'invalid', reason: "A folder can't go inside itself." });
    const before = draft();
    drop(250, 50);
    expect(draft()).toBe(before);
    expect(get(toast).at(-1)).toMatchObject({ type: 'error', message: "A folder can't go inside itself." });
  });

  it('drop back where it was: no undo step', () => {
    // On the tab: the group put back on its own cells.
    tickAll('a', 'b');
    grab('a');
    go(52, 50);
    const before = draft();
    drop(52, 50);
    expect(draft()).toBe(before);
    // In a folder's order: both of its items dropped back at their own place.
    resetEditor();
    setLayout([groupDash()]);
    startSession();
    tickAll('k1', 'k2');
    boxes = [{ id: 'k1', box: { left: 0, top: 0, width: 100, height: 100 } }, ...boxes];
    grab('k1');
    onPage = F_PAGE;
    go(20, 50);
    expect(get(drag)!.target).toMatchObject({ kind: 'place', index: 0 });
    const inFolder = draft();
    drop(20, 50);
    expect(draft()).toBe(inFolder);
    expect(undos()).toBe(0);
    expect(get(toast).some((t) => /^Moved/.test(t.message))).toBe(false);
  });

  it('a folder\'s own items dropped into it again (at its end, where they are): no undo step, no toast', () => {
    tickAll('k1', 'k2');
    grab('k1');
    go(200, 400); // F's middle: into F, at the end
    expect(get(drag)!.target).toMatchObject({ kind: 'into-folder', folderId: 'F' });
    const before = draft();
    drop(200, 400);
    expect(draft()).toBe(before);
    expect(undos()).toBe(0);
    expect(get(toast).some((t) => /^Moved/.test(t.message))).toBe(false);
  });

  it('a group reordered inside its own folder really moves: one undo step', () => {
    resetEditor();
    setLayout([groupDash(['k1', 'x', 'k2'])]);
    startSession();
    tickAll('k2', 'k1');
    boxes = [{ id: 'k2', box: { left: 200, top: 0, width: 100, height: 100 } }, ...boxes];
    grab('k2');
    onPage = { folderId: 'F', page: 0, perPage: 4, count: 3, boxes: [
      { id: 'k1', left: 0, top: 0, width: 100, height: 100 }, { id: 'x', left: 100, top: 0, width: 100, height: 100 },
      { id: 'k2', left: 200, top: 0, width: 100, height: 100 }
    ] };
    go(120, 50); // x's left half: before x, the first place among the others
    expect(get(drag)!.target).toMatchObject({ kind: 'place', index: 0, ids: ['k1', 'k2'] });
    drop(120, 50);
    expect(ids(kids('F'))).toEqual(['k1', 'k2', 'x']);
    expect(undos()).toBe(1);
  });

  it('pressing an unticked tile drags only it and replaces the selection', () => {
    tickAll('a', 'b');
    expect(get(ticking)).toBe(true);
    grab('g');
    expect(get(drag)!.ids).toEqual(['g']);
    expect(get(drag)!.order).toBeUndefined();
    expect([...get(selectedNodes)]).toEqual(['g']);
    expect(get(ticking)).toBe(false);
  });

  it('a ticked folder with only its own ticked contents drags alone, the selection kept', () => {
    // k1 ticked first, then its folder: k1's own tick is dropped (it goes with F: Task 130 part B).
    tickAll('k1', 'F');
    expect([...get(selectedNodes)]).toEqual(['F']);
    grab('F');
    expect(get(drag)!.ids).toEqual(['F']);
    expect([...get(selectedNodes)]).toEqual(['F']);
  });
});

// The fixture sweep (Task R3.2b, 2026-12-01): a tile comes from the server placed by its corner (no w or h). Dropped
// back where it was it is in the same place, so nothing changes: no undo step, no "Unsaved changes". (The check
// compared the stored corner with the drop's whole box, so every such drop counted as a move.)
describe('a tile placed by its corner (as the server sends it), dropped back where it was', () => {
  it('changes nothing and makes no undo step', () => {
    const d = home();
    d.tabs[0].items[0] = { ...d.tabs[0].items[0], placement: { x: 0, y: 0 } } as never;
    resetEditor();
    setLayout([d]);
    startSession();
    const { el } = source('a');
    const before = draft();
    startMouseDrag(el, 50, 50);
    moveTo(52, 50);
    flush();
    drop(52, 50);
    expect(draft()).toBe(before);
    expect(get(session)!.undo).toHaveLength(0);
  });
});
