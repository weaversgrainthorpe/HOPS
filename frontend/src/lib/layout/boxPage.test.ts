// Task 38 review 2 (I2): a folder's notes strip takes the SAME room from its page in view and edit mode, so
// the same folder shows the same pages and the same items whether editing or not — at the body widths where
// the two modes' note texts wrap differently (150, 200, 400 and 700 px).
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { boxPage } from './boxPage';
import { boxNotes, notesHeightPx } from './folderNotes';
import type { FolderItem } from '../types/layout';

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
