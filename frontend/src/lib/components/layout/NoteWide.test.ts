// Task 108 in the renderer: a wide note draws at its width with its whole text; in edit mode a note on a tab
// has the folder's width handle (only the right edge), and no other tile has one; on a phone a wide note is
// the full width. Every note shape draws, Plain draws the tile's own surface.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { READ_FORMAT } from '#lib/generated/wire.ts';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import TabCanvas from './TabCanvas.svelte';
import { config } from '#lib/stores/config.ts';
import { editMode } from '#lib/stores/editMode.ts';
import { begin, session, resetEditSessionForTests } from '#lib/stores/editSession.ts';
import { clearSelection, selectedNodes } from '#lib/stores/nodeSelection.ts';
import { NOTE_SHAPES } from '#lib/layout/geometry.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

let width = 1920;
class FakeRO {
  cb: ResizeObserverCallback;
  constructor(cb: ResizeObserverCallback) { this.cb = cb; }
  observe(el: Element) {
    this.cb([{ target: el, contentRect: { width } } as unknown as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
  unobserve() {}
  disconnect() {}
}

/** A note: placed by its corner, or with w and h when it is wider than its size (a wide note). */
const note = (id: string, p: { x: number; y: number; w?: number; h?: number }, extra: Record<string, unknown> = {}): any => ({
  kind: 'note', id, name: `Note ${id}`, description: 'All of this text shows on a wide note.', icon: '',
  size: 'medium', placement: p, ...extra
});
const link = (id: string, p: any): any => ({
  kind: 'link', id, name: id, link: { url: 'http://x.test', statusCheck: false }, icon: 'mdi:home', size: 'medium', placement: p
});
const folder = (id: string, p: any, children: any[]): any => ({
  kind: 'folder', id, name: id, folder: { open: true, contentSize: 'medium', itemSizing: 'own', items: children, showTitle: true, stopsStatusChecks: false }, size: 'medium', placement: p
});

function dashOf(children: any[]): TreeDashboard {
  return { id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: children }] };
}
async function view(children: any[]) {
  const d = dashOf(children);
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [d] } as any);
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0] });
  await tick();
  return r;
}
async function editing(children: any[]) {
  config.set({ format: READ_FORMAT, configRevision: '', signedOutButtons: true, dateStyle: 'named', timeZone: 'UTC', dashboards: [dashOf(children)] } as any);
  begin('d1');
  editMode.set(true);
  const d = get(session)!.draft;
  const r = render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
  await tick();
  return r;
}
const cell = (c: ParentNode, id: string) => c.querySelector(`[data-node-id="${id}"]`) as HTMLElement;

beforeEach(() => {
  width = 1920;
  localStorage.clear();
  editMode.set(false);
  resetEditSessionForTests();
  clearSelection();
  vi.stubGlobal('ResizeObserver', FakeRO);
});
afterEach(() => { vi.unstubAllGlobals(); config.set(null); editMode.set(false); });

describe('a wide note on a tab', () => {
  it('is drawn across its width and height, with its heading and all its text', async () => {
    const { container } = await view([note('w', { x: 0, y: 0, w: 30, h: 3 })]);
    const c = cell(container, 'w');
    expect(c.getAttribute('style')).toContain('grid-column: 1 / span 30');
    expect(c.getAttribute('style')).toContain('grid-row: 1 / span 3');
    const face = c.querySelector('.entry')!;
    expect(face.classList.contains('wide-note')).toBe(true);
    expect(face.querySelector('.note-title')!.textContent).toBe('Note w');
    // A short wide note is "compact" by its height, but its text is never dropped.
    expect(face.querySelector('.note-body')!.textContent).toBe('All of this text shows on a wide note.');
  });
  it('with an icon: the icon sits before its heading', async () => {
    const { container } = await view([note('w', { x: 0, y: 0, w: 30, h: 3 }, { icon: 'mdi:information-outline' })]);
    const face = cell(container, 'w').querySelector('.entry')!;
    expect(face.querySelector('.note-head .note-icon')).not.toBeNull();
    expect(face.classList.contains('note-with-icon')).toBe(false);
  });
  it('a square note is not wide; neither is a note inside a folder', async () => {
    const { container } = await view([
      note('sq', { x: 0, y: 0 }),
      folder('f', { x: 0, y: 6, w: 20, h: 12 }, [{ ...note('in', { x: 0, y: 0 }), placement: undefined }])
    ]);
    expect(cell(container, 'sq').querySelector('.entry')!.classList.contains('wide-note')).toBe(false);
    expect(cell(container, 'in').querySelector('.entry')!.classList.contains('wide-note')).toBe(false);
  });
});

describe('the width handle in edit mode', () => {
  it('a note on a tab has the folder\'s right-edge handle only; a link tile and a note in a folder have none', async () => {
    const { container } = await editing([
      note('n', { x: 0, y: 0 }),
      note('w', { x: 0, y: 4, w: 20, h: 3 }),
      link('l', { x: 8, y: 0 }),
      folder('f', { x: 0, y: 8, w: 20, h: 12 }, [{ ...note('in', { x: 0, y: 0 }), placement: undefined }])
    ]);
    for (const id of ['n', 'w']) {
      const handles = [...cell(container, id).querySelectorAll(':scope > [data-resize]')].map((h) => h.getAttribute('data-resize'));
      expect(handles, id).toEqual(['right']);
      expect(cell(container, id).querySelector('[data-resize]')!.getAttribute('aria-label')).toBe(`Drag to change width of Note ${id}`);
    }
    expect(cell(container, 'l').querySelector('[data-resize]')).toBeNull();
    expect(cell(container, 'in').querySelector('[data-resize]')).toBeNull();
  });
  it('none in view mode', async () => {
    const { container } = await view([note('n', { x: 0, y: 0, w: 20, h: 3 })]);
    expect(container.querySelector('[data-resize]')).toBeNull();
  });
});

describe('on a phone (stacked)', () => {
  it('a wide note is the full width, on its own row; a square note keeps its square', async () => {
    width = 400;
    const { container } = await view([note('w', { x: 0, y: 0, w: 30, h: 3 }), note('sq', { x: 30, y: 0 })]);
    expect(container.querySelector('.container-stacked')).not.toBeNull();
    expect(cell(container, 'w').getAttribute('style')).toContain('grid-column: 1 / span 12');
    expect(cell(container, 'sq').getAttribute('style')).toContain('span 4');
    // No edit handle on a phone.
    expect(container.querySelector('[data-resize]')).toBeNull();
  });
});

describe('note shapes', () => {
  for (const shape of NOTE_SHAPES) {
    it(`${shape}: drawn${shape === 'plain' ? ' as the tile\'s own surface' : ' behind the text, with its paper'} (square and wide)`, async () => {
      const { container } = await view([
        note('sq', { x: 0, y: 0 }, { note: { shape: shape === 'plain' ? undefined : shape, noteDroop: false }, size: 'large' }),
        note('w', { x: 0, y: 8, w: 40, h: 3 }, { note: { shape: shape === 'plain' ? undefined : shape, noteDroop: false } })
      ]);
      for (const id of ['sq', 'w']) {
        const face = cell(container, id).querySelector('.entry')!;
        expect(face.getAttribute('data-note-shape')).toBe(shape);
        if (shape === 'plain') {
          expect(face.querySelector('.entry-bg')).not.toBeNull();
          expect(face.querySelector('[data-note-shape]:not(.entry)')).toBeNull();
        } else {
          const drawn = face.querySelector(`.note-shape[data-note-shape="${shape}"]`)!;
          expect(drawn, id).not.toBeNull();
          expect(drawn.getAttribute('aria-hidden')).toBe('true');
          expect(drawn.querySelector('path.paper')!.getAttribute('d')!.length).toBeGreaterThan(10);
          expect(face.querySelector('.entry-bg')).toBeNull();
          // The text keeps inside the shape: the padding counts the shape's room.
          expect((face as HTMLElement).style.padding).not.toBe('');
          // The text is still there and readable.
          expect(face.querySelector('.note-title')!.textContent).toBe(`Note ${id}`);
        }
      }
    });
  }
  it('a sticky note with no colour is yellow paper with dark text; with a colour, its colour', async () => {
    const { container } = await view([
      note('y', { x: 0, y: 0 }, { note: { shape: 'sticky', noteDroop: false }, size: 'large' }),
      note('c', { x: 8, y: 0 }, { note: { shape: 'sticky', noteDroop: false }, size: 'large', color: '#1e3a8a' })
    ]);
    const y = cell(container, 'y').querySelector('.entry') as HTMLElement;
    expect((y.querySelector('path.paper') as SVGElement).style.fill).toMatch(/fde68a|253, 230, 138/);
    expect(y.style.getPropertyValue('--tile-text')).toMatch(/#000|#0|rgb\(0, 0, 0\)|#111/);
    const c = cell(container, 'c').querySelector('.entry') as HTMLElement;
    expect((c.querySelector('path.paper') as SVGElement).style.fill).toMatch(/1e3a8a|30, 58, 138/);
  });
  it('the pin and the tape are drawn; an index card has its red line and ruled lines', async () => {
    const { container } = await view([
      note('p', { x: 0, y: 0 }, { note: { shape: 'pinned', noteDroop: false }, size: 'large' }),
      note('t', { x: 8, y: 0 }, { note: { shape: 'taped', noteDroop: false }, size: 'large' }),
      note('i', { x: 16, y: 0 }, { note: { shape: 'index-card', noteDroop: false }, size: 'large' })
    ]);
    expect(cell(container, 'p').querySelector('.note-pin[data-pin="push"] path.pin-needle')).not.toBeNull();
    expect(cell(container, 't').querySelector('path.tape')).not.toBeNull();
    expect(cell(container, 'i').querySelector('path.margin')!.getAttribute('d')).toMatch(/^M0,/);
    expect(cell(container, 'i').querySelector('path.rules')!.getAttribute('d')!.length).toBeGreaterThan(10);
  });
});

describe('the safety net: a note whose text overflows says so (fix round 1)', () => {
  let overflow = true;
  beforeEach(() => {
    overflow = true;
    Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
      configurable: true, get(this: HTMLElement) { return this.hasAttribute('data-note-text') && overflow ? 200 : 0; }
    });
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
      configurable: true, get(this: HTMLElement) { return this.hasAttribute('data-note-text') ? 100 : 0; }
    });
  });
  afterEach(() => {
    delete (HTMLElement.prototype as unknown as Record<string, unknown>).scrollHeight;
    delete (HTMLElement.prototype as unknown as Record<string, unknown>).clientHeight;
  });
  const settle = async () => { await tick(); await tick(); await tick(); };

  it('wide or square: its text fades out at the bottom, and More… shows all of it in a dialog', async () => {
    const { container, getByRole, findByTestId } = await view([
      note('w', { x: 0, y: 0, w: 30, h: 2 }, { description: 'Line one.\nLine two.\nLine three, the end.' }),
      note('sq', { x: 0, y: 4 })
    ]);
    await settle();
    for (const id of ['w', 'sq']) {
      expect(cell(container, id).querySelector('[data-note-text]')!.classList.contains('overflowing'), id).toBe(true);
      expect(cell(container, id).querySelector('[data-testid="note-more"]'), id).not.toBeNull();
    }
    getByRole('button', { name: 'More of "Note w": show all of its text' }).click();
    await settle();
    expect((await findByTestId('note-full-text')).textContent).toBe('Line one.\nLine two.\nLine three, the end.');
    expect(getByRole('dialog', { name: 'Note w' })).toBeTruthy();
  });
  // Owner, 2026-12-02 ("Compact '…' button (Recommended)"): on a Small note More… is just "…" (it must fit inside the
  // note's own box), with the same label, also as its title; Medium and Large keep "More…".
  it('a Small note\'s More… is a compact "…" with the same label and title; a Medium note keeps "More…"', async () => {
    const { container } = await view([
      note('s', { x: 0, y: 0 }, { size: 'small' }),
      note('m', { x: 4, y: 0 })
    ]);
    await settle();
    const small = cell(container, 's').querySelector('[data-testid="note-more"]') as HTMLElement;
    expect(small).not.toBeNull();
    expect(small.textContent!.trim()).toBe('…');
    expect(small.getAttribute('aria-label')).toBe('More of "Note s": show all of its text');
    expect(small.getAttribute('title')).toBe('More of "Note s": show all of its text');
    const medium = cell(container, 'm').querySelector('[data-testid="note-more"]') as HTMLElement;
    expect(medium.textContent!.trim()).toBe('More…');
    expect(medium.getAttribute('aria-label')).toBe('More of "Note m": show all of its text');
  });
  it('text that fits: no fade, no More…', async () => {
    overflow = false;
    const { container } = await view([note('w', { x: 0, y: 0, w: 30, h: 3 })]);
    await settle();
    expect(cell(container, 'w').querySelector('[data-note-text]')!.classList.contains('overflowing')).toBe(false);
    expect(container.querySelector('[data-testid="note-more"]')).toBeNull();
  });
  it('a square note too small to draw its body: no fade (nothing drawn), but More… says there is more', async () => {
    overflow = false;
    width = 1280; // a Medium note is under 110 px: compact, its body isn't drawn
    const { container } = await view([note('sq', { x: 0, y: 0 })]);
    await settle();
    expect(cell(container, 'sq').querySelector('.note-body')).toBeNull();
    expect(cell(container, 'sq').querySelector('[data-testid="note-more"]')).not.toBeNull();
  });
  // Task 194 fix round 1 (controller's ruling, R9): More… is drawn in both modes in the same place; in edit mode a
  // click on it opens the note's full text as in view mode, without ticking or selecting the tile.
  it('in edit mode it still fades, and More… is there and opens all of the text without ticking the note', async () => {
    const { container, getByRole, findByTestId } = await editing([
      note('w', { x: 0, y: 0, w: 30, h: 2 }, { description: 'Line one.\nLine two.\nLine three, the end.' })
    ]);
    await settle();
    expect(cell(container, 'w').querySelector('[data-note-text]')!.classList.contains('overflowing')).toBe(true);
    expect(cell(container, 'w').querySelector('[data-testid="note-more"]')).not.toBeNull();
    getByRole('button', { name: 'More of "Note w": show all of its text' }).click();
    await settle();
    expect((await findByTestId('note-full-text')).textContent).toBe('Line one.\nLine two.\nLine three, the end.');
    expect(get(selectedNodes).size).toBe(0);
    expect(cell(container, 'w').classList.contains('selected')).toBe(false);
  });
});
