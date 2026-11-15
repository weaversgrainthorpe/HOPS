// A folder is drawn at its STORED size, in view and edit mode alike, on every screen (Task 38: 3.1's
// render-only growth is gone), and nothing open inside it draws it bigger (batch D, Ruling D): what does
// not fit pages, and the stored layout is never changed by drawing it.
import { describe, it, expect } from 'vitest';
import { nodeBox, openFolderContentBox, PAGE_BAR_PX, type ContainerMetrics } from './geometry';
import { pagedFolder, type OpenOf } from './inPlace';
import type { FolderNode, Placement } from '../types/layout';

const m = (cell: number): ContainerMetrics => ({ columns: 48, unitPx: cell, rowPx: cell, innerWidthPx: 48 * cell });
const p = (x: number, y: number, w: number, h: number): Placement => ({ x, y, w, h });
const tile = (id: string, pl: Placement) => ({ kind: 'tile', id, name: id, size: 'medium', placement: pl });

describe('a box with a folder open in place inside it is drawn at its saved size (batch D, Ruling D)', () => {
  const t = (id: string, size = 'medium') => ({ kind: 'tile', id, name: id, size });
  const inner = (id: string, n: number) => ({
    kind: 'folder', id, name: id, size: 'medium', itemSizing: 'own', content: { children: Array.from({ length: n }, (_, i) => t(`${id}-${i}`)) }
  });
  /** An own-size box: two tiles, the sub-folder 's' (n items), then `after` tiles. */
  const box = (id: string, pl: Placement, n = 9, after = 2, extra: Record<string, unknown> = {}) => ({
    kind: 'folder', id, name: id, size: 'medium', display: 'expanded', itemSizing: 'own', placement: pl,
    content: { children: [t(`${id}a`), t(`${id}b`), inner(`${id}s`, n), ...Array.from({ length: after }, (_, i) => t(`${id}z${i}`))] },
    ...extra
  }) as unknown as FolderNode;
  const openAll: OpenOf = (f) => (f.content.children.some((c) => c?.kind === 'folder' && c.id === `${f.id}s`) ? `${f.id}s` : null);
  const content = (f: FolderNode, pl: Placement, cell: number) => openFolderContentBox(nodeBox(pl, m(cell)), f.shape, f.tabPosition);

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
    pagedFolder(list[0] as FolderNode, content(list[0] as FolderNode, (list[0] as FolderNode).placement!, 30), 30, openAll, 0);
    expect(JSON.stringify(list)).toBe(before);
  });
});
