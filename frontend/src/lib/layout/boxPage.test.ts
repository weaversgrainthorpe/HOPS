// Task 38 review 2 (I2): a folder's notes strip takes the SAME room from its page in view and edit mode, so
// the same folder shows the same pages and the same items whether editing or not — at the body widths where
// the two modes' note texts wrap differently (150, 200, 400 and 700 px).
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { boxPage } from './boxPage';
import { boxNotes, notesHeightPx } from './folderNotes';
import { pagedFolder } from './inPlace';
import { folderMinCells, openFolderContentBox } from './geometry';
import { blankFolder } from '../editor/editorActions';
import type { ItemSizing } from './inPlace';
import type { FolderItem, FolderShape, ItemSize } from '../types/layout';

const tile = (id: string, name: string, size = 'large') => { const it = ({ kind: 'link', id, name, size }); return wireFixture(it, 'item', 'placement' in (it as object)); };
const box = (n: number, placement = { x: 0, y: 0, w: 8, h: 6 }) => { const it = ({
  kind: 'folder', id: 'f', name: 'F', folder: { open: true, shape: 'rounded', contentSize: 'large', items: Array.from({ length: n }, (_, i) => tile(`t${i}`, i === 0 ? 'Plex' : `Tile ${i}`)), showTitle: true, stopsStatusChecks: false }, size: 'medium',
  placement
}) as unknown as FolderItem; return wireFixture(it, 'item', 'placement' in (it as object)); };
const none = () => null;
function ids(f: FolderItem, page: number, editing: boolean, width = 0, height = 0, belowMin: { w: number; h: number } | null = null, cell = 20) {
  const m = boxPage({ folder: f, content: { widthPx: width, heightPx: height }, cellPx: cell, openOf: none, page, storedBelowMin: !!belowMin, belowMin, editing, phone: false });
  return { pages: m.fp.pages, start: m.fp.start, end: m.fp.end, pageBar: m.fp.pageBar, slots: m.fp.slots.map((s) => `${s.node.id}@${s.x},${s.y},${s.w}x${s.h}`), reserve: m.reserve, inBar: m.barNotes.length > 0, barWarn: m.barWarn, barFix: m.barFix, notes: m.notes.length, any: m.notes.length + m.barNotes.length };
}

describe('boxPage: the same pages and items in view and edit mode (Task 38 review 2, I2)', () => {
  for (const width of [150, 200, 400, 700]) for (const height of [140, 220, 320, 480]) for (const below of [null, { w: 16, h: 16 }]) {
    it(`a ${width} x ${height} px body${below ? ', stored below its minimum' : ''}: every page alike in both modes`, () => {
      const f = box(12);
      const v0 = ids(f, 0, false, width, height, below);
      for (let p = 0; p < v0.pages; p++) {
        const v = ids(f, p, false, width, height, below);
        const e = ids(f, p, true, width, height, below);
        expect({ ...e, notes: 0, inBar: false, any: 0 }, `page ${p}`).toEqual({ ...v, notes: 0, inBar: false, any: 0 });
        // Where both have notes, both draw them in the strip, or both in the title bar.
        if (v.any > 0 && e.any > 0) expect(e.inBar, `page ${p}: strip or title bar alike`).toBe(v.inBar);
        // The bar is laid out for a warning in both modes or in neither (Task 40 fix round 1, I1), and it has one
        // whenever either mode draws the notes in the bar.
        expect(e.barWarn, `page ${p}: the bar's warning is counted alike`).toBe(v.barWarn);
        expect(e.barFix, `page ${p}: the bar keeps room for the fix alike`).toBe(v.barFix);
        // Stored below its minimum with its notes in the bar: edit mode's fix has room in view mode too (N1).
        if (below && e.inBar && e.any > 0) expect(v.barFix, `page ${p}: the fix's room is kept`).toBe(true);
        if ((v.inBar && v.any > 0) || (e.inBar && e.any > 0)) expect(v.barWarn, `page ${p}: counted`).toBe(true);
      }
    });
  }
  it('the two modes really word their notes differently here (so the shared reserve matters)', () => {
    const f = box(12);
    const scaled = f.folder.items.slice(0, 3);
    const view = boxNotes({ editing: false, scaled, belowMin: null });
    const edit = boxNotes({ editing: true, scaled, belowMin: { w: 16, h: 16 } });
    expect(edit.map((n) => n.text)).not.toEqual(view.map((n) => n.text));
    // View mode says to use edit mode; edit mode has the fix: which is taller depends on the width, so the reserve
    // is the larger of the two (boxPage), never one mode's.
    const differ = [150, 200, 400, 700].filter((w) => notesHeightPx(edit, w) !== notesHeightPx(view, w));
    expect(differ.length, 'the heights differ at some width').toBeGreaterThan(0);
  });
});

// Task 9.38 (A38-1): the note's own strip took the room the tiles needed: 3 Medium tiles in the folder HOPS makes
// itself were specks on a laptop. The strip is kept only when it costs the page nothing: every item it draws
// without the strip is still on it, as big; otherwise the note is in the title bar.
describe('boxPage: the note never makes a tile smaller, nor leaves one out (A38-1)', () => {
  /** New folder as HOPS makes it (its size and look), holding tiles of `sizes`. */
  function newFolder(sizes: ItemSize[], o: { sizing?: ItemSizing; shape?: FolderShape; w?: number; h?: number } = {}): FolderItem {
    const b = blankFolder();
    const it = {
      ...b, id: 'f', placement: { ...b.placement!, ...(o.w ? { w: o.w } : {}), ...(o.h ? { h: o.h } : {}) },
      folder: { ...b.folder, ...(o.sizing ? { itemSizing: o.sizing } : {}), ...(o.shape ? { shape: o.shape } : {}), items: sizes.map((s, i) => tile(`t${i}`, `Tile ${i + 1}`, s)) }
    } as unknown as FolderItem;
    return wireFixture(it, 'item', true);
  }
  /** Every page as it is drawn at a window `win` px wide (its gutters, and a scrollbar or none), against the same folder with no strip. */
  function check(f: FolderItem, win: number, scrollbar: number, openOf: (f: FolderItem) => string | null = none) {
    const cell = (win - 64 - scrollbar) / 48;
    const p = f.placement as { w: number; h: number };
    const content = openFolderContentBox({ widthPx: p.w * cell, heightPx: p.h * cell }, f.folder.shape, 'left');
    const min = folderMinCells(f);
    const belowMin = p.w < min.w || p.h < min.h ? min : null;
    const px = (s: { w: number; fitPx?: number }) => s.fitPx ?? s.w * cell;
    const without = new Map<string, number>();
    for (let i = 0, n = 1; i < n; i++) {
      const fp = pagedFolder(f, content, cell, openOf, i, undefined, { belowMin: !!belowMin });
      n = fp.pages;
      for (const s of fp.slots) without.set(s.node.id, px(s));
    }
    const smaller: string[] = [];
    const reached = new Set<string>();
    for (let i = 0, n = 1; i < n; i++) {
      const m = boxPage({ folder: f, content, cellPx: cell, openOf, page: i, storedBelowMin: !!belowMin, belowMin, editing: false, phone: false });
      n = m.fp.pages;
      for (const s of m.fp.slots) {
        reached.add(s.node.id);
        const full = without.get(s.node.id)!;
        if (px(s) < full - 0.01) smaller.push(`${s.node.id}: ${Math.round(px(s))} px, not ${Math.round(full)}`);
      }
      for (const h of m.fp.hidden) reached.add(h.id);
    }
    return { smaller, missing: f.folder.items.map((k) => k.id).filter((id) => !reached.has(id)) };
  }
  const three: ItemSize[] = ['medium', 'medium', 'medium'];
  for (const sizing of ['own', 'one'] as const) for (const win of [1200, 1280, 1366, 1440]) for (const scrollbar of [0, 15]) {
    it(`New folder with 3 Medium tiles (${sizing}) in a ${win} px window, ${scrollbar} px scrollbar`, () => {
      expect(check(newFolder(three, { sizing }), win, scrollbar)).toEqual({ smaller: [], missing: [] });
    });
    for (const w of [16, 24]) it(`${w} x 8 with 8 Medium tiles (${sizing}) in a ${win} px window, ${scrollbar} px scrollbar`, () => {
      expect(check(newFolder([...three, ...three, 'medium', 'medium'], { sizing, w }), win, scrollbar)).toEqual({ smaller: [], missing: [] });
    });
  }
  it('Rounded, 12 x 8, in a 1100 px window', () => {
    for (const sizing of ['own', 'one'] as const) for (const scrollbar of [0, 15])
      expect(check(newFolder(three, { sizing, shape: 'rounded' }), 1100, scrollbar)).toEqual({ smaller: [], missing: [] });
  });
  it('tiles of every size, in folders of many sizes: none smaller, none on no page', () => {
    const mixed: ItemSize[] = ['large', 'small', 'medium', 'small', 'mediumplus', 'small', 'medium', 'large', 'small'];
    const bad: string[] = [];
    for (const sizing of ['own', 'one'] as const) for (const shape of ['folder-flat', 'rounded'] as const)
      for (const win of [900, 1100, 1280, 1440]) for (let w = 6; w <= 24; w += 3) for (let h = 6; h <= 15; h += 3) {
        const r = check(newFolder(mixed, { sizing, shape, w, h }), win, 15);
        if (r.smaller.length || r.missing.length) bad.push(`${sizing} ${shape} ${w} x ${h} at ${win}: ${JSON.stringify(r)}`);
      }
    expect(bad).toEqual([]);
  });
  // R38-3: the old rule failed most often here.
  it('the same folders with a folder open inside: none smaller, none on no page', () => {
    const bad: string[] = [];
    for (const sizing of ['own', 'one'] as const) for (const shape of ['folder-flat', 'rounded'] as const)
      for (const win of [900, 1100, 1280, 1440]) for (let w = 6; w <= 24; w += 3) for (let h = 6; h <= 15; h += 3) {
        const f = newFolder(['medium', 'small', 'large', 'medium'], { sizing, shape, w, h });
        const { placement: _on, ...inner } = newFolder(three, { sizing });
        const items = inner.folder.items.map((k) => ({ ...k, id: `in-${k.id}` }));
        f.folder.items.splice(1, 0, wireFixture({ ...inner, id: 'in', folder: { ...inner.folder, items } }, 'item', false));
        const r = check(f, win, 15, (x) => (x.id === 'f' ? 'in' : null));
        if (r.smaller.length || r.missing.length) bad.push(`${sizing} ${shape} ${w} x ${h} at ${win}: ${JSON.stringify(r)}`);
      }
    expect(bad).toEqual([]);
  });
});
