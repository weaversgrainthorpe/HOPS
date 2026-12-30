// Task 120 (owner, 2026-11-22: "tick boxes are still in different places"), revised by Task 134 (owner, 2026-11-22:
// "they need to be inside the corner of the selected item"): every tick box sits in ONE spot, by one rule
// (handleFit's tickBadgeSpot): inside its item's top-left corner, a few px in from both edges.
// Link tiles of every size, with and without a description, notes of every shape (with and without an icon, square
// and wide), a minimised folder and a folder open on the tab all use it, as the item's own child (so nothing
// inside the item moves it), never inside its title bar.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { tickBadgeSpot } from '#lib/editor/handleFit.ts';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { begin, session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { clearSelection } from '#lib/stores/nodeSelection.ts';
import { NOTE_SHAPES } from '#lib/layout/geometry.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1920 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

type P = { x: number; y: number; w: number; h: number };
/** A note drawn in box `p`: its size is the square it fits; a square note is placed by its corner, a wider one keeps
 *  its box (a wide note). */
const note = (id: string, shape: string, p: P, extra: Record<string, unknown> = {}): any => ({
  kind: 'note', id, name: `Note ${id}`, description: 'Body text.', icon: '',
  size: p.w >= 8 ? 'large' : p.w === 2 ? 'small' : 'medium',
  placement: p.w === p.h && [2, 4, 8].includes(p.w) ? { x: p.x, y: p.y } : p, ...extra,
  note: { noteDroop: false, ...(shape === 'plain' ? {} : { shape }), ...(extra.note as object | undefined) }
});
const SIZES: [string, number][] = [['small', 2], ['smallplus', 3], ['medium', 4], ['mediumplus', 6], ['large', 8]];
/** A link tile of `size` at the corner of `p` (its box is its size's square). */
const link = (id: string, size: string, p: P, description?: string): any => ({
  kind: 'link', id, name: `A long tile name ${id}`, link: { url: 'http://x.test', statusCheck: false }, description, icon: 'mdi:home', size, placement: { x: p.x, y: p.y }
});
const folder = (id: string, open: boolean, p: P): any => ({
  kind: 'folder', id, name: `Folder ${id}`, folder: { open, shape: 'rounded', contentSize: 'medium', items: [{ kind: 'link', id: `${id}-k`, name: 'Inner', link: { url: 'http://y.test', statusCheck: false }, icon: 'mdi:lan', size: 'medium' }], showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: p
});

async function editing(children: any[]) {
  const d0: TreeDashboard = { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: children }] };
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d0] } as any);
  begin('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  await tick();
  return r;
}
const host = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"]`) as HTMLElement;

beforeEach(() => {
  localStorage.clear();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

describe('one tick spot for everything you can tick', () => {
  const kids: any[] = [];
  const ids: string[] = [];
  let x = 0;
  for (const [s, n] of SIZES) {
    kids.push(link(`d-${s}`, s, { x, y: 0, w: n, h: n }, 'A description'));
    kids.push(link(`n-${s}`, s, { x, y: 9, w: n, h: n }));
    ids.push(`d-${s}`, `n-${s}`);
    x += n;
  }
  NOTE_SHAPES.forEach((s, i) => {
    kids.push(note(`L-${s}`, s, { x: i * 8, y: 18, w: 8, h: 8 }));
    kids.push(note(`I-${s}`, s, { x: i * 4, y: 26, w: 4, h: 4 }, { icon: 'mdi:lan' }));
    kids.push(note(`S-${s}`, s, { x: 28 + i * 2, y: 26, w: 2, h: 2 }));
    kids.push(note(`W-${s}`, s, { x: 0, y: 30 + i * 4, w: 20, h: 4 }, s === 'pinned' ? { note: { pin: 'tack', noteDroop: false } } : s === 'taped' ? { note: { tape: 'corners', noteDroop: false } } : {}));
    ids.push(`L-${s}`, `I-${s}`, `S-${s}`, `W-${s}`);
  });
  kids.push(folder('fo', true, { x: 24, y: 30, w: 12, h: 8 }));
  kids.push(folder('fm', false, { x: 38, y: 30, w: 4, h: 4 }));
  ids.push('fo', 'fm');

  it('every kind: the same badge, the item\'s own child, at the same place from its top-left corner', async () => {
    const { container } = await editing(kids);
    for (const id of ids) {
      const h = host(container, id);
      expect(h, id).not.toBeNull();
      // Inside the corner, from the item's own size (unmeasured here: the default inset).
      const want = tickBadgeSpot(h.offsetWidth, h.offsetHeight);
      expect(want.leftPx, id).toBeGreaterThan(0);
      expect(want.topPx, id).toBeGreaterThan(0);
      const boxes = h.querySelectorAll(':scope > [data-tick-box]');
      expect(boxes.length, `${id}: one tick box, the item's own child`).toBe(1);
      const t = boxes[0] as HTMLElement;
      expect(t.className.replace(/svelte-\S+/g, '').replace(/\s+/g, ' ').trim(), id).toMatch(/^tick-box corner( shown)?$/);
      expect([t.style.left, t.style.top], id).toEqual([`${want.leftPx}px`, `${want.topPx}px`]);
      // Never in a title bar or an icon's slot (3.2's open-folder spot).
      expect(t.closest('.folder-header, .inplace-header, .icon-slot'), id).toBeNull();
    }
    // The open folder's bar has no tick box of its own any more.
    expect(host(container, 'fo').querySelectorAll('.folder-header [data-tick-box]')).toHaveLength(0);
  });
});

// Task 194 (owner, 2026-11-27: "Droop in both modes (Recommended)" — "The note hangs the same way while editing, so
// nothing moves and R9 holds with no exception. Its tick box and handles stay where edit mode puts them today (on the
// tile, not the turned note)."): a drooping note is turned in edit mode exactly as in view mode, and its tick box,
// pencil and width handle stay the tile's own children, never inside the turned part.
describe('a drooping note in edit mode', () => {
  const kids = [
    note('dl', 'pinned', { x: 0, y: 0, w: 8, h: 8 }, { note: { notePinAt: 'left', noteDroop: true } }),
    note('dr', 'pinned', { x: 10, y: 0, w: 8, h: 8 }, { note: { notePinAt: 'right', noteDroop: true } })
  ];
  it('is turned as in view mode; its marks are on the tile, not turned', async () => {
    const { container } = await editing(kids);
    for (const [id, deg] of [['dl', '3deg'], ['dr', '-3deg']] as const) {
      const h = host(container, id);
      const turned = h.querySelector(':scope > .entry-container') as HTMLElement;
      expect(turned.classList.contains('drooping'), id).toBe(true);
      expect(turned.style.transform, id).toContain(`rotate(${deg})`);
      for (const sel of ['[data-tick-box]', '[data-edit-handle]', '[data-resize]']) {
        const marks = h.querySelectorAll(sel);
        expect(marks.length, `${id} ${sel}`).toBeGreaterThan(0);
        for (const m of marks) expect(m.closest('.entry-container'), `${id} ${sel} is not turned`).toBeNull();
      }
    }
  });
});
