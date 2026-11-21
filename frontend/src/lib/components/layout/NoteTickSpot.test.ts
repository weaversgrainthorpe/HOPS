// Task 110: a note's tick box (and edit handle) sit in the same place for every note shape, with or without
// an icon, square or wide: a plain note's (the bottom-left; the handle top-right). A link tile keeps its
// own rule (the middle of its left edge while it keeps a description line).
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { tileTickSpot } from '../editor/TickBox.svelte';
import { config } from '$lib/stores/config';
import { editMode } from '$lib/stores/editMode';
import { begin, session, resetEditSessionForTests } from '$lib/stores/editSession';
import { clearSelection } from '$lib/stores/nodeSelection';
import { NOTE_SHAPES } from '$lib/layout/geometry';
import type { LayoutDashboard } from '$lib/types/layout';

class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width: 1920 } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

const note = (id: string, shape: string, p: { x: number; y: number; w: number; h: number }, extra: Record<string, unknown> = {}): any => ({
  kind: 'tile', id, type: 'note', name: `Note ${id}`, description: 'Body text.', url: '', icon: '',
  openMode: 'newtab', size: p.w === 8 ? 'large' : p.w === 2 ? 'small' : 'medium', order: 0, placement: p, ...(shape === 'plain' ? {} : { shape }), ...extra
});
const link = (id: string, p: any): any => ({
  kind: 'tile', id, name: id, url: 'http://x.test', description: 'A line', icon: 'mdi:home', openMode: 'newtab', size: 'large', order: 0, placement: p
});

async function editing(children: any[]) {
  const d0: LayoutDashboard = { id: 'd1', name: 'Home', path: '/home', revision: 1, tabs: [{ id: 't1', name: 'Main', root: { columns: 48, children } }] };
  config.set({ schemaVersion: 3, layoutVersion: 3, dashboards: [d0] } as any);
  begin('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  await tick();
  return r;
}
const tickOf = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"] > [data-tick-box]`) as HTMLElement;
const handleOf = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"] > [data-edit-handle]`) as HTMLElement;

let sheet: HTMLStyleElement;
beforeEach(() => {
  localStorage.clear();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
  // TileContent's rule, for jsdom: a tile tall enough keeps its description line (--desc-room 1).
  sheet = document.createElement('style');
  sheet.textContent = '.tc { --desc-room: 1; }';
  document.head.appendChild(sheet);
});
afterEach(() => { sheet.remove(); vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

describe('the tile tick spot rule', () => {
  it('a note is always the bottom-left; a link tile with a description line the middle of its left edge', () => {
    expect(tileTickSpot(true, true)).toBe('bottom');
    expect(tileTickSpot(true, false)).toBe('bottom');
    expect(tileTickSpot(false, true)).toBe('mid');
    expect(tileTickSpot(false, false)).toBe('bottom');
  });
});

describe("a note's tick box and edit handle, by shape", () => {
  const kids: any[] = [];
  NOTE_SHAPES.forEach((s, i) => {
    kids.push(note(`L-${s}`, s, { x: 0, y: i * 9, w: 8, h: 8 }));
    kids.push(note(`I-${s}`, s, { x: 9, y: i * 9, w: 8, h: 8 }, { icon: 'mdi:lan' }));
    kids.push(note(`W-${s}`, s, { x: 18, y: i * 9, w: 24, h: 4 }));
    // Fix round 1: Small and Medium, with and without an icon.
    kids.push(note(`S-${s}`, s, { x: 18, y: i * 9 + 5, w: 2, h: 2 }));
    kids.push(note(`SI-${s}`, s, { x: 21, y: i * 9 + 5, w: 2, h: 2 }, { icon: 'mdi:lan' }));
    kids.push(note(`M-${s}`, s, { x: 24, y: i * 9 + 5, w: 4, h: 4 }));
    kids.push(note(`MI-${s}`, s, { x: 29, y: i * 9 + 5, w: 4, h: 4 }, { icon: 'mdi:lan' }));
  });
  kids.push(link('link', { x: 0, y: 70, w: 8, h: 8 }));

  it('every shape, Small, Medium, Large or wide, with or without an icon, is placed by the plain note\'s rule', async () => {
    const { container } = await editing(kids);
    const plain = tickOf(container, 'L-plain');
    expect(plain.classList.contains('tile')).toBe(true);
    expect(plain.classList.contains('mid')).toBe(false);
    for (const s of NOTE_SHAPES) {
      for (const kind of ['L', 'I', 'W', 'S', 'SI', 'M', 'MI']) {
        const t = tickOf(container, `${kind}-${s}`);
        expect(t, `${kind}-${s}`).not.toBeNull();
        expect(t.className.replace(/svelte-\S+/g, '').trim(), `${kind}-${s} tick`).toBe(plain.className.replace(/svelte-\S+/g, '').trim());
        // The tick and handle are the cell's own children, so the shape's drawing and padding can't move them.
        expect(t.parentElement!.hasAttribute('data-node-id')).toBe(true);
        const h = handleOf(container, `${kind}-${s}`);
        expect(h.className.replace(/svelte-\S+/g, '').trim(), `${kind}-${s} handle`).toBe(handleOf(container, 'L-plain').className.replace(/svelte-\S+/g, '').trim());
      }
    }
    // The link tile keeps its own place: the middle of its left edge.
    expect(tickOf(container, 'link').classList.contains('mid')).toBe(true);
  });
});
