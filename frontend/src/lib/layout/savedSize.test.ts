// A folder is drawn at its STORED size, in view and edit mode alike, on every screen (Task 38: 3.1's
// render-only growth is gone), and nothing open inside it draws it bigger (batch D, Ruling D): what does
// not fit pages, and the stored layout is never changed by drawing it.
import { wireFixture } from '../../test/wireShape';
import { describe, it, expect } from 'vitest';
import { nodeBox, openFolderContentBox, PAGE_BAR_PX, type ContainerMetrics } from './geometry';
import { pagedFolder, type OpenOf } from './inPlace';
import type { FolderItem, GridBox } from '../types/layout';

const m = (cell: number): ContainerMetrics => ({ columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 48 * cell });
const p = (x: number, y: number, w: number, h: number): GridBox => ({ x, y, w, h });
const tile = (id: string, pl: GridBox) => { const it = ({ kind: 'link', id, name: id, size: 'medium', placement: { x: pl.x, y: pl.y } }); return wireFixture(it, 'item', 'placement' in (it as object)); };

describe('a box with a folder open in place inside it is drawn at its saved size (batch D, Ruling D)', () => {
  const t = (id: string, size = 'medium') => ({ kind: 'link', id, name: id, size });
  const inner = (id: string, n: number) => ({
    kind: 'folder', id, name: id, size: 'medium', folder: { itemSizing: 'own', items: Array.from({ length: n }, (_, i) => t(`${id}-${i}`)), open: false, showTitle: true, stopsStatusChecks: false }
  });
  /** An own-size box: two tiles, the sub-folder 's' (n items), then `after` tiles. */
  const box = (id: string, pl: GridBox, n = 9, after = 2, extra: Record<string, unknown> = {}) => ({
    kind: 'folder', id, name: id, size: 'medium', folder: { open: true, itemSizing: 'own', items: [t(`${id}a`), t(`${id}b`), inner(`${id}s`, n), ...Array.from({ length: after }, (_, i) => t(`${id}z${i}`))], showTitle: true, stopsStatusChecks: false }, placement: pl,
    ...extra
  }) as unknown as FolderItem;
  const openAll: OpenOf = (f) => (f.folder.items.some((c) => c?.kind === 'folder' && c.id === `${f.id}s`) ? `${f.id}s` : null);
  const content = (f: FolderItem, pl: GridBox, cell: number) => openFolderContentBox(nodeBox(pl, m(cell)), f.folder.shape, f.folder.tabPosition);

  it('what opening does not fit, pages: every page of the box (open or not) fits its saved content box', () => {
    for (const [w, h] of [[24, 12], [24, 8], [12, 8], [48, 10], [16, 20]]) {
      const f = box('f', p(0, 0, w, h), 30, 6);
      const c = content(f, f.placement!, 30);
      const first = pagedFolder(f, c, 30, openAll, 0);
      for (let pg = 0; pg < first.pages; pg++) {
        const q = pagedFolder(f, c, 30, openAll, pg);
        const used = q.slots.reduce((r, x) => Math.max(r, x.y + x.h), 0);
        expect(used * 30 + (q.pageBar ? PAGE_BAR_PX : 0), `${w}x${h} page ${pg}`).toBeLessThanOrEqual(c.heightPx + 0.5);
      }
    }
  });

  it('opening never changes the stored layout (placements untouched)', () => {
    const list = [box('f', p(0, 0, 24, 12)), tile('below', p(0, 12, 4, 4))];
    const before = JSON.stringify(list);
    pagedFolder(list[0] as FolderItem, content(list[0] as FolderItem, (list[0] as FolderItem).placement!, 30), 30, openAll, 0);
    expect(JSON.stringify(list)).toBe(before);
  });
});

// Task 38 fix round 2 (the owner's ruling): a folder never draws no item. A box drawn at its stored size whose
// cells leave it not one whole cell for any item on this screen (a Small box at its exact minimum below about
// 1100 px) draws each page's first item scaled down to fit the box, named as drawn smaller; the rest of the
// page stay named as not shown, and its page bar reaches every page.
describe('a folder always draws at least one item on each page (fix round 2)', () => {
  const small = (n: number, shape: string) => ({
    kind: 'folder', id: 'f', name: 'f', folder: { open: true, contentSize: 'small', shape, items: Array.from({ length: n }, (_, i) => ({ kind: 'link', id: `s${i}`, name: `S${i}`, size: 'small' })), showTitle: true, stopsStatusChecks: false }, size: 'medium',
    placement: p(0, 0, 4, 6)
  }) as unknown as FolderItem;
  for (const cell of [16, 17.3, 20]) for (const shape of ['rounded', 'simple-tab', 'folder-flat']) {
    it(`a Small box at its minimum (4 x 6) at a ${cell} px cell, ${shape}: one item per page, inside the box, named; nothing lost`, () => {
      const f = small(30, shape);
      const c = openFolderContentBox(nodeBox(f.placement!, m(cell)), f.folder.shape, f.folder.tabPosition);
      const q0 = pagedFolder(f, c, cell, () => null, 0);
      expect(q0.pageBar).toBe(true);
      const accounted = new Set<string>();
      for (let pg = 0; pg < q0.pages; pg++) {
        const q = pagedFolder(f, c, cell, () => null, pg);
        expect(q.slots.length, `page ${pg}: at least one item drawn`).toBeGreaterThanOrEqual(1);
        for (const s of q.slots) {
          accounted.add(s.node.id);
          if (s.fitPx !== undefined) {
            // Scaled to fit the box: within its width and the height its page bar leaves, and named.
            // Never bigger than its room (review 2, M2), never nothing.
            expect(s.fitPx).toBeGreaterThanOrEqual(1);
            expect(s.fitPx).toBeLessThanOrEqual(Math.max(1, Math.min(c.widthPx, c.heightPx - PAGE_BAR_PX)) + 0.5);
            expect(q.scaled.map((n) => n.id)).toContain(s.node.id);
          }
        }
        for (const n of q.hidden) accounted.add(n.id);
      }
      expect(accounted.size, 'every item drawn or named').toBe(30);
    });
  }
  it('a box with room draws no scaled stand-in (only the zero-item case does)', () => {
    const f = small(30, 'rounded');
    const c = openFolderContentBox(nodeBox(f.placement!, m(38)), f.folder.shape, f.folder.tabPosition);
    expect(pagedFolder(f, c, 38, () => null, 0).slots.every((s) => s.fitPx === undefined)).toBe(true);
  });
});
