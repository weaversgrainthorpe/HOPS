import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';

vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  saveDashboardV3: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import TabCanvas from '$lib/components/layout/TabCanvas.svelte';
import EditToolbar from './EditToolbar.svelte';
import DragLayer from '$lib/editor/drag/DragLayer.svelte';
import { drag, setDragEnv, resetDragForTests, setActiveTab } from '$lib/editor/drag/dragController';
import { session, undo } from '$lib/stores/editSession';
import { toast } from '$lib/stores/toast';
import { toggleNode, clearSelection } from '$lib/stores/nodeSelection';
import { zOrder } from '$lib/editor/editorActions';
import { setLayout, resetEditor, startSession, draft, nodeIn } from './editorTestKit';
import type { LayoutDashboard } from '$lib/types/layout';

let width = 1440;
class RO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

let frames: FrameRequestCallback[] = [];
let scrollPos = { x: 0, y: 0 };
let rects: Record<string, { left: number; top: number; width: number; height: number }> = {};
function flush() {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
}
function env() {
  setDragEnv({
    hitTest: () => ({ container: null, dx: 0, dy: 0 }),
    raf: (cb) => {
      frames.push(cb);
      return frames.length;
    },
    cancelRaf: () => {
      frames = [];
    },
    measure: (el) => rects[el.closest('[data-node-id]')?.getAttribute('data-node-id') ?? ''] ?? { left: 0, top: 0, width: 0, height: 0 },
    viewport: () => ({ width: 3000, height: 3000 }),
    scrollBy: () => {},
    scroll: () => scrollPos
  });
}
const pe = (type: string, x: number, y: number) =>
  new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, pointerId: 1 });

function canvas(tabId = 't1') {
  const props = () => {
    const d = draft();
    return { dashboard: d, tab: d.tabs.find((t) => t.id === tabId)!, editing: true };
  };
  const r = render(TabCanvas, props());
  /** Re-render from the current draft (Dashboard passes the session draft the same way). */
  return { ...r, refresh: () => r.rerender(props()) };
}
const handle = (root: HTMLElement, id: string, edge: 'corner' | 'right' | 'bottom') =>
  root.querySelector(`[data-node-id="${id}"] > [data-resize="${edge}"]`) as HTMLElement | null;

/** Press a handle at (x, y), move by (dx, dy) and run the frame. */
function resizeDrag(h: HTMLElement, x: number, y: number, dx: number, dy: number) {
  h.dispatchEvent(pe('pointerdown', x, y));
  document.body.dispatchEvent(pe('pointermove', x + dx, y + dy));
  flush();
}

beforeEach(() => {
  width = 1440;
  vi.stubGlobal('ResizeObserver', RO);
  resetEditor();
  resetDragForTests();
  setLayout();
  startSession();
  setActiveTab('t1');
  frames = [];
  scrollPos = { x: 0, y: 0 };
  // t1 at 1440 px: 30 px cells (48 columns). f1 sits at (0, 4) 16 × 12 = the same 480 × 360 px box.
  rects = { f1: { left: 0, top: 120, width: 480, height: 360 }, fa: { left: 0, top: 0, width: 128, height: 128 } };
  env();
});

afterEach(() => {
  resetDragForTests();
  vi.unstubAllGlobals();
  document.body.innerHTML = '';
});

describe('resize handles', () => {
  it('an expanded folder has corner, right and bottom handles with labels; a grid tile has none', async () => {
    const { container } = canvas();
    await tick();
    const what = { corner: 'width and height', right: 'width', bottom: 'height' } as const;
    for (const edge of ['corner', 'right', 'bottom'] as const) {
      const h = handle(container, 'f1', edge);
      expect(h).not.toBeNull();
      expect(h!.getAttribute('aria-label')).toBe(`Drag to change ${what[edge]} of F1`);
      expect(h!.getAttribute('title')).toMatch(new RegExp(`^Drag to change ${what[edge]} `));
    }
    expect(container.querySelector('[data-node-id="a"] [data-resize]')).toBeNull();
  });

  it('a collapsed folder has no handles, and says how to resize it (to screen readers; the hover popup too)', async () => {
    const { container } = canvas();
    await tick();
    const c1 = container.querySelector('[data-node-id="c1"]') as HTMLElement;
    expect(c1.querySelector('[data-resize]')).toBeNull();
    const tileFace = c1.querySelector('.folder-collapsed-tile') as HTMLElement;
    const hint = tileFace.getAttribute('aria-describedby')!.split(' ').map((id) => document.getElementById(id)?.textContent).join(' ');
    expect(hint).toMatch(/minimised.*Open/);
  });

  it('a corner drag of +8 cells (240 px of 30 px cells) on a grid folder → w+8, h+8, pushing the neighbour as previewed; one undo step', async () => {
    const { container } = canvas();
    render(DragLayer, { tabId: 't1' });
    await tick();
    const undoBefore = get(session)!.undo.length;
    resizeDrag(handle(container, 'f1', 'corner')!, 478, 478, 240, 240);
    const t = get(drag)?.target;
    expect(t?.kind).toBe('resize');
    if (t?.kind !== 'resize') throw new Error('not a resize');
    expect(t.at).toMatchObject({ x: 0, y: 4, w: 24, h: 20 });
    expect([...t.push.keys()]).toEqual(['c1']); // the collapsed folder's reserved cells are pushed aside
    await tick();
    expect(document.querySelectorAll('.drag-layer .push').length).toBe(1);
    expect(document.querySelectorAll('.drag-layer .target').length).toBe(1);
    document.body.dispatchEvent(pe('pointerup', 718, 718));
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ x: 0, y: 4, w: 24, h: 20 });
    expect(nodeIn(draft(), 'c1')!.placement).toEqual(t.push.get('c1'));
    expect(get(session)!.undo.length).toBe(undoBefore + 1);
    undo();
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 16, h: 12 });
    expect(nodeIn(draft(), 'c1')!.placement).toMatchObject({ x: 20, y: 4 });
  });

  it("a folder can't shrink below its bar, padding, one item at its contents size and the page bar", async () => {
    const { container } = canvas();
    await tick();
    resizeDrag(handle(container, 'f1', 'bottom')!, 240, 478, 0, -600);
    const t = get(drag)?.target;
    expect(t?.kind).toBe('resize');
    if (t?.kind !== 'resize') throw new Error('not a resize');
    expect(t.at.h).toBe(8); // geometry.minOpenFolderCells('medium').h (with the tab allowance, at the reference cell)
    document.body.dispatchEvent(pe('pointerup', 240, -122));
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 16, h: 8 });
  });

  it('Escape cancels a resize and leaves the draft unchanged', async () => {
    const { container } = canvas();
    await tick();
    const before = draft();
    resizeDrag(handle(container, 'f1', 'right')!, 478, 300, 240, 0);
    expect(get(drag)?.target?.kind).toBe('resize');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    expect(get(drag)).toBeNull();
    document.body.dispatchEvent(pe('pointerup', 718, 300));
    expect(draft()).toBe(before);
  });

  it('items inside a folder and tiles have no handles (only open folders on a tab resize)', async () => {
    const { container } = canvas();
    await tick();
    expect(handle(container, 'x', 'right')).toBeNull();
    expect(handle(container, 'a', 'right')).toBeNull();
    expect(handle(container, 'f1', 'right')).not.toBeNull();
  });
});

describe('resize scrolling', () => {
  it('scrolling during a resize counts as travel, and the preview origin follows the content', async () => {
    const { container } = canvas();
    await tick();
    resizeDrag(handle(container, 'f1', 'bottom')!, 240, 478, 0, 6);
    const v0 = get(drag)!.view!;
    expect(v0.top).toBe(0);
    scrollPos = { x: 0, y: 240 }; // the page scrolls eight 30 px cells down, the pointer stays put
    window.dispatchEvent(new Event('scroll'));
    flush();
    const s = get(drag)!;
    expect(s.view!.top).toBe(-240); // the container moved up the screen with the page
    const t = s.target;
    if (t?.kind !== 'resize') throw new Error('not a resize');
    expect(t.at.h).toBe(20);
    document.body.dispatchEvent(pe('pointerup', 240, 478));
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 16, h: 20 });
  });

  it('the cursor follows the edge while resizing, never "grabbing"; it is cleared afterwards', async () => {
    const { container } = canvas();
    await tick();
    for (const [edge, cls] of [['corner', 'hops-resize-corner'], ['right', 'hops-resize-right'], ['bottom', 'hops-resize-bottom']] as const) {
      resizeDrag(handle(container, 'f1', edge)!, 400, 400, 10, 10);
      expect(document.body.classList.contains(cls)).toBe(true);
      expect(document.body.classList.contains('hops-dragging')).toBe(false);
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
      expect(document.body.classList.contains(cls)).toBe(false);
      document.body.dispatchEvent(pe('pointerup', 410, 410));
    }
  });

  it('Shift+Arrow is ignored while a pointer drag is live', async () => {
    const { container } = canvas();
    render(EditToolbar, { tabId: 't1', onAddTab: () => {} });
    await tick();
    toggleNode('f1', false);
    resizeDrag(handle(container, 'f1', 'right')!, 478, 300, 130, 0);
    const before = draft();
    await fireEvent.keyDown(window, { key: 'ArrowRight', shiftKey: true });
    expect(draft()).toBe(before);
  });

  it('a collapsed folder in edit mode describes the resize hint to screen readers', async () => {
    const { container } = canvas();
    await tick();
    const tileEl = container.querySelector('[data-node-id="c1"] [role="button"]') as HTMLElement;
    const ref = tileEl.getAttribute('aria-describedby');
    expect(ref).toBeTruthy();
    // Among its descriptions (its preview's items come before it).
    const texts = ref!.split(' ').map((id) => document.getElementById(id)?.textContent ?? '');
    expect(texts.some((t) => /minimised.*Open/.test(t))).toBe(true);
  });
});

describe('keyboard resize and z-order', () => {
  it('Shift+Arrow grows / shrinks the selected folder by one cell (one undo step each)', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: () => {} });
    toggleNode('f1', false);
    await fireEvent.keyDown(window, { key: 'ArrowRight', shiftKey: true });
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 17, h: 12 });
    await fireEvent.keyDown(window, { key: 'ArrowDown', shiftKey: true });
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 17, h: 13 });
    await fireEvent.keyDown(window, { key: 'ArrowLeft', shiftKey: true });
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 16, h: 13 });
    undo();
    expect(nodeIn(draft(), 'f1')!.placement).toMatchObject({ w: 17, h: 13 });
  });

  it('Shift+Arrow on a grid tile or a collapsed folder changes nothing and says why', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: () => {} });
    const before = draft();
    const spy = vi.spyOn(toast, 'info');
    toggleNode('a', false);
    await fireEvent.keyDown(window, { key: 'ArrowRight', shiftKey: true });
    expect(spy).toHaveBeenLastCalledWith(expect.stringMatching(/its Size.*tile dialog/i));
    clearSelection();
    toggleNode('c1', false);
    await fireEvent.keyDown(window, { key: 'ArrowRight', shiftKey: true });
    expect(spy).toHaveBeenLastCalledWith(expect.stringMatching(/minimised/i));
    expect(draft()).toBe(before);
  });

  it('a stored z still renders (setZ on a tab item)', async () => {
    width = 1280;
    const { container, refresh } = canvas('t2');
    await tick();
    const z = (id: string) => Number((container.querySelector(`[data-node-id="${id}"]`) as HTMLElement).style.zIndex);
    expect(zOrder('fa', 'forward')).toBe(true);
    await refresh();
    expect(nodeIn(draft(), 'fa')!.placement!.z).toBe(1);
    expect(z('fa')).toBeGreaterThan(z('fb'));
  });

  it('Ctrl with a key that is not ] / [ (another layout\'s BracketRight key, e.g. "+") is left alone', async () => {
    render(EditToolbar, { tabId: 't2', onAddTab: () => {} });
    toggleNode('fa', false);
    const before = draft();
    const ev = new KeyboardEvent('keydown', { key: '+', code: 'BracketRight', ctrlKey: true, bubbles: true, cancelable: true });
    window.dispatchEvent(ev);
    expect(draft()).toBe(before);
    expect(ev.defaultPrevented).toBe(false);
  });

  it('Ctrl+] / Ctrl+[ change nothing and say why (items never overlap; there is no free layout); ignored while typing', async () => {
    render(EditToolbar, { tabId: 't1', onAddTab: () => {} });
    const spy = vi.spyOn(toast, 'info');
    toggleNode('a', false);
    const before: LayoutDashboard = draft();
    await fireEvent.keyDown(window, { key: ']', ctrlKey: true });
    await fireEvent.keyDown(window, { key: '[', ctrlKey: true });
    expect(draft()).toBe(before);
    expect(spy).toHaveBeenLastCalledWith(expect.stringMatching(/never overlap/i));
    spy.mockClear();
    const input = document.createElement('input');
    document.body.appendChild(input);
    await fireEvent.keyDown(input, { key: ']', ctrlKey: true });
    expect(spy).not.toHaveBeenCalled();
  });
});


// Task 6 (R3'): an inner folder's handles lie inside its own edge, where they can cover the edge of its own
// tiles. A plain click there passes through to the item under it; over its own padding it is the handle's.
describe("a folder inside a folder's handles: a plain click over an item passes through", () => {
  it('selects the item under the handle (as a click on it would); over the folder\'s own padding it stays the handle\'s', async () => {
    const ResizeHandles = (await import('./ResizeHandles.svelte')).default;
    // An earlier test's mouse drag may have left its "swallow the next click" (removed on a timer those
    // tests fake): spend it here, so the clicks below are real.
    document.body.click();
    const own = document.createElement('div');
    own.setAttribute('data-node-id', 'deep');
    own.getBoundingClientRect = () => ({ left: 100, top: 100, right: 300, bottom: 200, width: 200, height: 100, x: 100, y: 100, toJSON: () => ({}) }) as DOMRect;
    document.body.appendChild(own);
    const neighbour = document.createElement('div');
    neighbour.setAttribute('data-node-id', 'm1');
    document.body.appendChild(neighbour);
    const clicks: MouseEvent[] = [];
    neighbour.addEventListener('click', (e) => clicks.push(e));
    const inner = {
      unitCells: 4, cellPx: 20, min: { cols: 1, rows: 1 }, max: { cols: 6, rows: 4 }, stored: { cols: 4, rows: 3 },
      start: { cols: 4, rows: 3 }, outline: () => ({ w: 16, h: 12 })
    };
    render(ResizeHandles, { target: own, props: { id: 'deep', name: 'Deep', metrics: { columns: 48, unitPx: 20, rowPx: 20, innerWidthPx: 960 }, inner } });
    const right = own.querySelector('[data-resize="right"]') as HTMLElement;
    const had = (document as unknown as { elementsFromPoint?: unknown }).elementsFromPoint;
    let stack: Element[] = [right, neighbour, own, document.body];
    (document as unknown as { elementsFromPoint: (x: number, y: number) => Element[] }).elementsFromPoint = () => stack;
    try {
      // An item (here 'm1') drawn under the handle: the click passes through to it, with the modifier keys.
      right.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 305, clientY: 150, ctrlKey: true }));
      expect(clicks).toHaveLength(1);
      expect(clicks[0].ctrlKey).toBe(true);
      expect(clicks[0].clientX).toBe(305);
      // Over the folder's own padding (the folder itself under the handle): the handle's own.
      stack = [right, own, document.body];
      right.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 295, clientY: 150 }));
      expect(clicks).toHaveLength(1);
      stack = [right, neighbour, own, document.body];
      // A keyboard click (detail 0) is never passed on.
      right.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 0, clientX: 305, clientY: 150 }));
      expect(clicks).toHaveLength(1);
      // A double-click passes on as it is (M3): its second click keeps detail 2, and the dblclick reaches
      // the neighbour (its dialog), never a synthetic pair of single clicks.
      const dbl: MouseEvent[] = [];
      neighbour.addEventListener('dblclick', (e) => dbl.push(e));
      right.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 2, clientX: 305, clientY: 150 }));
      right.dispatchEvent(new MouseEvent('dblclick', { bubbles: true, detail: 2, clientX: 305, clientY: 150 }));
      expect(clicks.map((c) => c.detail)).toEqual([1, 2]);
      expect(dbl).toHaveLength(1);
      // Its own padding over its parent never passes the click to the parent: the folder is what is under it.
      const parent = document.createElement('div');
      parent.setAttribute('data-node-id', 'mid');
      document.body.appendChild(parent);
      const parentClicks: MouseEvent[] = [];
      parent.addEventListener('click', (e) => parentClicks.push(e));
      stack = [right, own, parent, document.body];
      right.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1, clientX: 295, clientY: 150 }));
      expect(parentClicks).toHaveLength(0);
      parent.remove();
    } finally {
      (document as unknown as { elementsFromPoint: unknown }).elementsFromPoint = had;
      own.remove();
      neighbour.remove();
    }
  });
});
