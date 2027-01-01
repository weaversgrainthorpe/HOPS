import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { boxOf } from '#lib/layout/geometry.ts';
import { get } from 'svelte/store';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));

/** No way to place the drop is left (none is tried). */
const plans = vi.hoisted(() => ({ none: false }));
vi.mock('./stacked', async () => {
  const real = await vi.importActual<typeof import('./stacked')>('./stacked');
  return { ...real, stackPlans: (...a: Parameters<typeof real.stackPlans>) => (plans.none ? [] : real.stackPlans(...a)) };
});

import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { containerMetrics, readingOrder, type ContainerMetrics } from '#lib/layout/geometry.ts';
import type { TreeDashboard, TreeItem } from '#lib/types/layout.ts';
import type { ContainerRef } from '../treeOps';
import { hitTest, registerContainer, unregisterContainer, type HitResult } from './hitTest';
import {
  drag, dragSource, setDragEnv, resetDragForTests, setActiveTab, setTabSwitcher, crumbAction, MERGE_DWELL_MS
} from './dragController';
import TabCanvas from '#lib/components/layout/TabCanvas.svelte';
import EditToolbar from '#lib/components/editor/EditToolbar.svelte';
import { session } from '#lib/stores/editSession.ts';
import { selectedNodes, toggleNode } from '#lib/stores/nodeSelection.ts';
import { toast } from '#lib/stores/toast.ts';
import { setLayout, resetEditor, startSession, draft, nodeIn, folder, tile, p, at } from '#lib/components/editor/editorTestKit.ts';

// A phone: 3 stacked columns of 120 px. Stacked metrics are not used for positions.
const STACK = containerMetrics(24, 0);
type Box = { left: number; top: number; width: number; height: number };
type Where = { ref: ContainerRef; metrics: ContainerMetrics; layout: 'grid' | 'flow' | 'stacked' };

/**
 * t1 (grid, Medium tiles): a b c d on row 0, then the collapsed folder fc (y inside) and the expanded
 * folder fe (e1 inside) below them. t2 (grid): z.
 */
function phoneDash(): TreeDashboard {
  return { adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [],
    id: 'd1', name: 'Home', path: '/home', position: 0, revision: 5,
    tabs: [
      { id: 't1', name: 'Main', stopsStatusChecks: false, items: [
        tile('a', at(0, 0)), tile('b', at(2, 0)), tile('c', at(4, 0)), tile('d', at(6, 0)),
        folder('fc', p(0, 2, 2, 2), [tile('y')], { folder: { open: false } }),
        folder('fe', p(2, 2, 6, 4), [tile('e1')])
      ] },
      { id: 't2', name: 'Other', stopsStatusChecks: false, items: [tile('z', at(0, 0))] }
    ]
  };
}

// Rendered (stacked) boxes in t1's root, container-relative px: three per row; fe spans the row.
const T1: { id: string; box: Box }[] = [
  { id: 'a', box: { left: 0, top: 0, width: 120, height: 120 } },
  { id: 'b', box: { left: 120, top: 0, width: 120, height: 120 } },
  { id: 'c', box: { left: 240, top: 0, width: 120, height: 120 } },
  { id: 'd', box: { left: 0, top: 120, width: 120, height: 120 } },
  { id: 'fc', box: { left: 120, top: 120, width: 120, height: 120 } },
  { id: 'fe', box: { left: 0, top: 240, width: 360, height: 160 } }
];

let where: Where | null;
let boxes: { id: string; box: Box }[] = [];
let tabUnder: string | null = null;
let frames: FrameRequestCallback[] = [];

function flush() {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
}
const inBox = (b: Box, x: number, y: number) => x >= b.left && x < b.left + b.width && y >= b.top && y < b.top + b.height;

function env() {
  setDragEnv({
    hitTest: (x, y, dragged): HitResult => {
      if (tabUnder) return { container: null, dx: 0, dy: 0, tabId: tabUnder, tabRect: { left: 0, top: -40, width: 100, height: 40 } };
      if (!where) return { container: null, dx: 0, dy: 0 };
      const live = boxes.filter((b) => !dragged.has(b.id));
      const out: HitResult = {
        container: { ...where, left: 0, top: 0 }, dx: x, dy: y,
        stackBoxes: live.map((b) => ({ id: b.id, ...b.box }))
      };
      const own = boxes.find((b) => dragged.has(b.id) && inBox(b.box, x, y));
      if (own) out.stackOwn = { id: own.id, ...own.box };
      const n = live.find((b) => inBox(b.box, x, y));
      if (n) {
        out.nodeId = n.id;
        out.node = { id: n.id, ...n.box };
      }
      return out;
    },
    raf: (cb) => {
      frames.push(cb);
      return frames.length;
    },
    cancelRaf: () => {
      frames = [];
    },
    measure: () => ({ left: 0, top: 0, width: 120, height: 120 }),
    viewport: () => ({ width: 2000, height: 2000 }),
    scrollBy: () => {}
  });
}

const pe = (type: string, x: number, y: number, extra: PointerEventInit = {}) =>
  new PointerEvent(type, {
    clientX: x, clientY: y, bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, pointerId: 1, ...extra
  });
let sources: { destroy: () => void }[] = [];
function source(id: string) {
  const el = document.createElement('div');
  el.setAttribute('data-node-id', id);
  document.body.appendChild(el);
  const a = dragSource(el, { id, enabled: true });
  sources.push({ destroy: () => a.destroy?.() });
  return el;
}
function dragTo(id: string, from: [number, number], to: [number, number]) {
  source(id).dispatchEvent(pe('pointerdown', from[0], from[1]));
  document.body.dispatchEvent(pe('pointermove', from[0] + 6, from[1]));
  document.body.dispatchEvent(pe('pointermove', to[0], to[1]));
  flush();
}
const drop = (x: number, y: number) => document.body.dispatchEvent(pe('pointerup', x, y));
const drop2 = (x: number, y: number) => document.body.dispatchEvent(pe('pointerup', x, y, { ctrlKey: true }));

/** Ids in a container's order as the stacked layout shows it: a tab's reading order, a folder's own order. */
function orderOf(d: TreeDashboard, tabId: string, folderId?: string): string[] {
  const tab = d.tabs.find((t) => t.id === tabId)!;
  if (folderId) return (nodeIn(d, folderId) as { folder: { items: TreeItem[] } }).folder.items.map((n) => n.id);
  return readingOrder(tab.items).map((n) => n.id);
}

beforeEach(() => {
  vi.useFakeTimers();
  resetEditor();
  resetDragForTests();
  setLayout([phoneDash()]);
  startSession('d1');
  where = { ref: { tabId: 't1' }, metrics: STACK, layout: 'stacked' };
  boxes = T1;
  tabUnder = null;
  frames = [];
  setActiveTab('t1');
  env();
});

afterEach(() => {
  sources.forEach((s) => s.destroy());
  sources = [];
  resetDragForTests();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.body.innerHTML = '';
});

describe('stacked (phone) drag: reorder in reading order', () => {
  it('dropping a on the right half of c puts it after c, with a marker at c\'s right edge', () => {
    dragTo('a', [60, 60], [330, 60]);
    const s = get(drag)!;
    expect(s.target?.kind).toBe('place');
    expect(s.marker).toMatchObject({ left: 360, top: 0, height: 120 });
    drop(330, 60);
    expect(orderOf(draft(), 't1')).toEqual(['b', 'c', 'a', 'd', 'fc', 'fe']);
    expect(get(session)!.undo.length).toBe(1);
  });

  it('the first phone reorder in a session says it also moves items in the wide layout; once per session', async () => {
    const { toast } = await import('#lib/stores/toast.ts');
    const { resetEditSessionForTests } = await import('#lib/stores/editSession.ts');
    const NOTICE = 'Reordering on a narrow screen also changes the order on wide screens';
    const spy = vi.spyOn(toast, 'info');
    dragTo('a', [60, 60], [330, 60]);
    drop(330, 60);
    expect(spy.mock.calls.filter((c) => c[0] === NOTICE).length).toBe(1);
    dragTo('b', [180, 60], [20, 60]);
    drop(20, 60);
    expect(spy.mock.calls.filter((c) => c[0] === NOTICE).length).toBe(1);
    resetEditSessionForTests();
    setLayout([phoneDash()]);
    startSession('d1');
    dragTo('a', [60, 60], [330, 60]);
    drop(330, 60);
    expect(spy.mock.calls.filter((c) => c[0] === NOTICE).length).toBe(2);
  });

  it('dropping d on the left half of a puts it first', () => {
    dragTo('d', [60, 180], [20, 60]);
    drop(20, 60);
    expect(orderOf(draft(), 't1')).toEqual(['d', 'a', 'b', 'c', 'fc', 'fe']);
  });

  it('a pointer in the gap between items goes to the nearest one', () => {
    dragTo('a', [60, 60], [365, 30]); // just right of c
    drop(365, 30);
    expect(orderOf(draft(), 't1')).toEqual(['b', 'c', 'a', 'd', 'fc', 'fe']);
  });

  it('a wide item (an expanded folder) splits by its top / bottom half', () => {
    dragTo('a', [60, 60], [300, 380]); // bottom half of fe → after it
    drop(300, 380);
    expect(orderOf(draft(), 't1')).toEqual(['b', 'c', 'd', 'fc', 'fe', 'a']);
  });

  it('a big item moved before small ones pushes them aside and still lands in reading order', () => {
    dragTo('fe', [100, 260], [20, 60]); // before a
    drop(20, 60);
    expect(orderOf(draft(), 't1')).toEqual(['fe', 'a', 'b', 'c', 'd', 'fc']);
  });

  it('Ctrl held: a copy goes after c and the original stays', () => {
    source('a').dispatchEvent(pe('pointerdown', 60, 60, { ctrlKey: true }));
    document.body.dispatchEvent(pe('pointermove', 66, 60, { ctrlKey: true }));
    document.body.dispatchEvent(pe('pointermove', 330, 60, { ctrlKey: true }));
    flush();
    expect(get(drag)!.copy).toBe(true);
    drop2(330, 60);
    const ids = orderOf(draft(), 't1');
    expect(ids.length).toBe(7);
    expect(ids.slice(0, 3)).toEqual(['a', 'b', 'c']);
    expect(ids[3]).not.toBe('a');
    expect(ids.slice(4)).toEqual(['d', 'fc', 'fe']);
  });

  it('a press with no movement over its own slot changes nothing', () => {
    dragTo('b', [180, 60], [130, 60]);
    drop(130, 60);
    expect(orderOf(draft(), 't1')).toEqual(['a', 'b', 'c', 'd', 'fc', 'fe']);
  });
});

// A26-1: in a window 720 to 831 px wide the tab is one column of tiles, so a gap left on purpose on a wide screen isn't
// seen there: a drag that ends where it began must never close it.
describe('stacked (phone) drag: put back in its own place, with gaps between the tiles', () => {
  /** a at the left edge, b and c each after a gap, e alone further down. */
  function gapped(): TreeDashboard {
    const d = phoneDash();
    d.tabs[0].items = [tile('a', at(0, 0)), tile('b', at(10, 0)), tile('c', at(20, 0)), tile('e', at(0, 15))];
    return d;
  }
  const places = () => draft().tabs[0].items.map((n) => [n.id, n.placement?.x, n.placement?.y]);

  beforeEach(() => {
    resetEditor();
    setLayout([gapped()]);
    startSession('d1');
    boxes = [
      { id: 'a', box: { left: 0, top: 0, width: 120, height: 120 } },
      { id: 'b', box: { left: 120, top: 0, width: 120, height: 120 } },
      { id: 'c', box: { left: 240, top: 0, width: 120, height: 120 } },
      { id: 'e', box: { left: 0, top: 120, width: 120, height: 120 } }
    ];
  });

  it.each([
    ['b, dropped just after a', 'b', [180, 60], [115, 60]],
    ['b, dropped just before c', 'b', [180, 60], [245, 60]],
    ['the last tile, a long way below the rest, dropped just after c', 'e', [60, 180], [350, 130]],
    ['the first tile, over itself (e below is the nearest other)', 'a', [60, 60], [20, 70]],
    ['b, over itself (e below is as near as a and c)', 'b', [180, 60], [180, 115]]
  ] as [string, string, [number, number], [number, number]][])('%s: nothing moves, no Undo step, no message', (_what, id, from, to) => {
    const before = places();
    dragTo(id, from, to);
    expect(get(drag)!.target?.kind).toBe('place'); // the marker shows as for any place
    drop(...to);
    expect(places()).toEqual(before);
    expect(get(session)!.undo.length).toBe(0);
    expect(get(toast)).toEqual([]);
  });

  it('over itself, the marker shows its own place, not the tile nearest to it', () => {
    dragTo('a', [60, 60], [20, 110]);
    expect(get(drag)!.marker).toMatchObject({ left: 0, top: 0, height: 120 });
  });

  it('a group put back where it is: nothing moves', () => {
    toggleNode('b', true);
    toggleNode('c', true);
    const before = places();
    dragTo('b', [180, 60], [130, 60]);
    drop(130, 60);
    expect(places()).toEqual(before);
    expect(get(session)!.undo.length).toBe(0);
  });

  // R26-2: over another ticked tile is not "back where it was" unless they stand side by side.
  it.each([
    ['a later one', 'b', [180, 60], 'e', [30, 180], ['a', 'c', 'b', 'e'], { left: 0, top: 120 }],
    ['an earlier one', 'e', [60, 180], 'b', [150, 60], ['a', 'b', 'e', 'c'], { left: 120, top: 0 }]
  ] as [string, string, [number, number], string, [number, number], string[], { left: number; top: number }][])(
    'ticked tiles that are not side by side, dropped on %s: gathered there, where the marker is, one Undo step', (_what, id, from, other, to, order, marker) => {
      toggleNode(id, true);
      toggleNode(other, true);
      dragTo(id, from, to);
      expect(get(drag)!.target?.kind).toBe('place');
      expect(get(drag)!.marker).toMatchObject(marker);
      drop(...to);
      expect(orderOf(draft(), 't1')).toEqual(order);
      expect(get(session)!.undo.length).toBe(1);
    });

  it('ticked tiles that are not side by side, over the one grabbed: nothing moves', () => {
    toggleNode('b', true);
    toggleNode('e', true);
    const before = places();
    dragTo('b', [180, 60], [130, 60]);
    drop(130, 60);
    expect(places()).toEqual(before);
    expect(get(session)!.undo.length).toBe(0);
  });

  it('ticked tiles side by side, dropped on each other: nothing moves', () => {
    toggleNode('b', true);
    toggleNode('c', true);
    const before = places();
    dragTo('b', [180, 60], [300, 60]);
    drop(300, 60);
    expect(places()).toEqual(before);
    expect(get(session)!.undo.length).toBe(0);
  });

  it('no room for that order: refused, saying to make the window wider (R27-4)', () => {
    plans.none = true;
    try {
      dragTo('b', [180, 60], [20, 60]);
      expect(get(drag)!.target).toEqual({
        kind: 'invalid', reason: "There's no room to put it there in this order — make this window wider, or Cut and Paste."
      });
    } finally {
      plans.none = false;
    }
  });

  it('put back with Ctrl held is still a copy, and a tile really moved still moves', () => {
    source('b').dispatchEvent(pe('pointerdown', 180, 60, { ctrlKey: true }));
    document.body.dispatchEvent(pe('pointermove', 186, 60, { ctrlKey: true }));
    document.body.dispatchEvent(pe('pointermove', 130, 60, { ctrlKey: true }));
    flush();
    drop2(130, 60);
    expect(draft().tabs[0].items).toHaveLength(5);
    dragTo('c', [300, 60], [20, 60]);
    drop(20, 60);
    expect(orderOf(draft(), 't1')[0]).toBe('c');
    expect(get(session)!.undo.length).toBe(2);
  });
});

describe('stacked (phone) drag: folders, merge and other tabs', () => {
  it('into a collapsed folder (its centre) and out of a folder to the root', () => {
    dragTo('a', [60, 60], [180, 180]); // centre of fc
    expect(get(drag)!.target?.kind).toBe('into-folder');
    drop(180, 180);
    expect(orderOf(draft(), 't1', 'fc')).toEqual(['y', 'a']);

    // out of the expanded folder fe (its stacked content) to the root, before b
    dragTo('e1', [10, 260], [125, 60]);
    drop(125, 60);
    expect(orderOf(draft(), 't1')).toEqual(['e1', 'b', 'c', 'd', 'fc', 'fe']);
    expect(orderOf(draft(), 't1', 'fe')).toEqual([]);
  });

  it('holding over a tile\'s centre merges into a new folder', () => {
    dragTo('a', [60, 60], [180, 60]);
    expect(get(drag)!.target?.kind).toBe('place');
    vi.advanceTimersByTime(MERGE_DWELL_MS);
    flush();
    expect(get(drag)!.target?.kind).toBe('merge');
    drop(180, 60);
    const merged = draft().tabs[0].items.find((n) => n.kind === 'folder' && n.id !== 'fc' && n.id !== 'fe');
    expect(merged && merged.kind === 'folder' ? merged.folder.items.map((n) => n.id).sort() : []).toEqual(['a', 'b']);
  });

  it('a drop on another tab\'s button appends it there; a drag that switches tab drops in reading order there', () => {
    dragTo('a', [60, 60], [50, -20]);
    tabUnder = 't2';
    document.body.dispatchEvent(pe('pointermove', 50, -20));
    flush();
    expect(get(drag)!.target?.kind).toBe('tab-append');
    drop(50, -20);
    expect(orderOf(draft(), 't2')).toEqual(['z', 'a']);

    // Now drag b, switch to t2 by the drag, and drop before z there.
    tabUnder = null;
    dragTo('b', [180, 60], [180, 60]);
    where = { ref: { tabId: 't2' }, metrics: STACK, layout: 'stacked' };
    boxes = [
      { id: 'z', box: { left: 0, top: 0, width: 120, height: 120 } },
      { id: 'a', box: { left: 120, top: 0, width: 120, height: 120 } }
    ];
    setTabSwitcher((id) => { setActiveTab(id); return true; });
    crumbAction('tab:t2')!(); // the drag's own switch, as its tab dwell or a crumb makes it
    expect(get(drag)).not.toBeNull();
    document.body.dispatchEvent(pe('pointermove', 5, 60));
    flush();
    drop(5, 60);
    expect(orderOf(draft(), 't2')).toEqual(['b', 'z', 'a']);
  });
});

describe('switching tab clears the selection (M1): actions only act on what you can see', () => {
  it('a tab switch clears it; a switch the drag itself makes keeps the dragged group', () => {
    toggleNode('a', true);
    toggleNode('b', true);
    expect(get(selectedNodes).size).toBe(2);
    setActiveTab('t2');
    expect(get(selectedNodes).size).toBe(0);
    setActiveTab('t1');

    toggleNode('a', true);
    toggleNode('b', true);
    dragTo('a', [60, 60], [60, 60]);
    setTabSwitcher((id) => { setActiveTab(id); return true; });
    crumbAction('tab:t2')!(); // the drag's own switch, as its tab dwell or a crumb makes it
    expect(get(drag)).not.toBeNull();
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
  });
});

describe('an Undo that re-ticks items on another tab shows their tab (R2)', () => {
  it('Delete on t1, switch to t2, Undo: the items come back ticked and t1 is shown, keeping them', async () => {
    const { deleteSelection } = await import('../selectionActions');
    const { undo } = await import('#lib/stores/editSession.ts');
    const { showTabRequest } = await import('../editorUi');
    const { confirmModalState, closeConfirmModal } = await import('#lib/stores/confirmModal.ts');
    toggleNode('a', true);
    toggleNode('b', true);
    const done = deleteSelection(['a', 'b']);
    await Promise.resolve();
    expect(get(confirmModalState).isOpen).toBe(true);
    closeConfirmModal(true);
    expect(await done).toBe(true);
    setActiveTab('t2');
    showTabRequest.set(null);
    undo();
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
    // Their tab is asked for; the real switch keeps them ticked.
    expect(get(showTabRequest)).toBe('t1');
    setActiveTab('t1');
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
  });

  it('when they are on the tab in view, no switch is asked for', async () => {
    const { makeFolderFromSelection } = await import('../selectionActions');
    const { undo } = await import('#lib/stores/editSession.ts');
    const { showTabRequest } = await import('../editorUi');
    toggleNode('a', true);
    toggleNode('b', true);
    expect(makeFolderFromSelection(['a', 'b'])).toBeTruthy();
    showTabRequest.set(null);
    undo();
    expect([...get(selectedNodes)]).toEqual(['a', 'b']);
    expect(get(showTabRequest)).toBeNull();
  });
});

describe('hitTest in a stacked container', () => {
  afterEach(() => document.body.replaceChildren());
  it('reports the stacked boxes of the container\'s own items, minus dragged ones', () => {
    const mk = (id: string) => {
      const e = document.createElement('div');
      e.setAttribute('data-node-id', id);
      return e;
    };
    const root = document.createElement('div');
    root.setAttribute('data-container-id', 't1');
    const a = mk('a'), b = mk('b'), c = mk('c');
    root.append(a, b, c);
    document.body.appendChild(root);
    registerContainer(root, { ref: { tabId: 't1' }, metrics: STACK, layout: 'stacked' });
    const rects = new Map<Element, Box>([
      [root, { left: 10, top: 20, width: 360, height: 240 }],
      [a, { left: 10, top: 20, width: 120, height: 120 }],
      [b, { left: 130, top: 20, width: 120, height: 120 }],
      [c, { left: 250, top: 20, width: 120, height: 120 }]
    ]);
    const env = { rectOf: (e: Element) => rects.get(e)! };
    const h = hitTest(140, 30, new Set(['a']), { ...env, elementFromPoint: () => b });
    expect(h.stackBoxes).toEqual([
      { id: 'b', left: 120, top: 0, width: 120, height: 120 },
      { id: 'c', left: 240, top: 0, width: 120, height: 120 }
    ]);
    expect(h.stackOwn).toBeUndefined();
    // Over the dragged item itself (it stays drawn in its place): said, so a drop there puts it back (A26-1).
    expect(hitTest(20, 30, new Set(['a']), { ...env, elementFromPoint: () => a }).stackOwn).toEqual({ id: 'a', left: 0, top: 0, width: 120, height: 120 });
    unregisterContainer(root);
  });
});

describe('phone editing rules', () => {
  it('no resize handles in the stacked layout, and the toolbar says why', async () => {
    vi.useRealTimers();
    class RO {
      cb: ResizeObserverCallback;
      constructor(cb: ResizeObserverCallback) { this.cb = cb; }
      observe(el: Element) {
        this.cb([{ target: el, contentRect: { width: 600 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
      }
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', RO);
    const tb = render(EditToolbar, { tabId: 't1', onAddTab: () => {} });
    expect(tb.queryByText('This window is too narrow to resize folders and notes. Make it wider.')).toBeNull();
    const d = draft();
    const { container } = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
    await tick();
    expect(container.querySelector('.container-stacked')).not.toBeNull();
    expect(container.querySelector('[data-resize]')).toBeNull();
    expect(tb.getByText('This window is too narrow to resize folders and notes. Make it wider.')).toBeInTheDocument();
    // The tab alone is stacked: an open folder on it still draws its own page (A26-7).
    expect(Array.from(container.querySelectorAll('.container-stacked')).map((x) => x.getAttribute('data-container-id'))).toEqual(['t1']);
    expect(container.querySelector('[data-container-id="fe"]')).toHaveClass('container-flow');
  });
});

describe('stacked (phone) drag: a ticked group (multi-select, Task 6)', () => {
  const size = (id: string) => {
    const pl = boxOf(nodeIn(draft(), id) as never);
    return { w: pl.w, h: pl.h };
  };

  it('a group on a stacked tab lands at the marker, each item in its own slot in reading order', () => {
    const before = { a: size('a'), fe: size('fe') };
    toggleNode('fe', true);
    toggleNode('a', true); // ticked fe first; reading order is a, fe
    dragTo('fe', [100, 260], [20, 180]); // the left half of d: before d
    const t = get(drag)!.target!;
    expect(get(drag)!.ids).toEqual(['fe', 'a']);
    expect(t).toMatchObject({ kind: 'place', ids: ['a', 'fe'] }); // the order its places were tried for
    drop(20, 180);
    expect(orderOf(draft(), 't1')).toEqual(['b', 'c', 'a', 'fe', 'd', 'fc']);
    // Each kept its own size: no item took the other's slot.
    expect(size('a')).toEqual(before.a);
    expect(size('fe')).toEqual(before.fe);
    expect(size('fe')).not.toEqual(size('a'));
    expect(get(session)!.undo.length).toBe(1);
  });
});
