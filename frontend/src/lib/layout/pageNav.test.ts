import { describe, it, expect } from 'vitest';
import { navParts, fitNav, navWidthPx, pageWindow, innerNavBudgetPx, innerNavMetrics, innerArrowsFit, innerBarLayout, NAV_ARROWS_ONLY, TICK_BOX_ROOM_PX, INNER_NOTE_PX, NAME_MIN_PX, NAME_ELLIPSIS_PX, type NavPart, type NavMetrics } from './pageNav';

/** A part as it reads in the bar: « ‹ … 4 [5] 6 … › » (1-based numbers, the current one bracketed). */
function show(parts: NavPart[]): string {
  return parts
    .filter((p) => !p.hidden)
    .map((p) => {
      switch (p.kind) {
        case 'first': return '«';
        case 'prev': return '‹';
        case 'next': return '›';
        case 'last': return '»';
        case 'gap': return '…';
        case 'page': return p.current ? `[${p.to + 1}]` : String(p.to + 1);
      }
    })
    .join(' ');
}
const at = (page: number, pages: number, level = 0) => show(navParts(page, pages, level));

describe('pageWindow: at most 3 page numbers around the current page', () => {
  it('fewer than 3 pages: only the pages that exist', () => {
    expect(pageWindow(0, 1)).toEqual([0, 0]);
    expect(pageWindow(1, 2)).toEqual([0, 1]);
  });
  it('the current page in the middle when possible; 1 2 3 at the start, n-2 n-1 n at the end', () => {
    expect(pageWindow(0, 10)).toEqual([0, 2]);
    expect(pageWindow(4, 10)).toEqual([3, 5]);
    expect(pageWindow(9, 10)).toEqual([7, 9]);
    expect(pageWindow(2, 3)).toEqual([0, 2]);
  });
  it('a page out of range is held to the first or last', () => {
    expect(pageWindow(-3, 5)).toEqual([0, 2]);
    expect(pageWindow(42, 5)).toEqual([2, 4]);
  });
});

describe('navParts: « ‹ … x y z … › », each part only when there is something on that side', () => {
  it('1 page: just that page', () => {
    expect(at(0, 1)).toBe('[1]');
  });
  it('2 pages', () => {
    expect(at(0, 2)).toBe('[1] 2 › »');
    expect(at(1, 2)).toBe('« ‹ 1 [2]');
  });
  it('3 pages', () => {
    expect(at(0, 3)).toBe('[1] 2 3 › »');
    expect(at(1, 3)).toBe('« ‹ 1 [2] 3 › »');
    expect(at(2, 3)).toBe('« ‹ 1 2 [3]');
  });
  it('4 pages', () => {
    expect(at(0, 4)).toBe('[1] 2 3 … › »');
    expect(at(1, 4)).toBe('« ‹ 1 [2] 3 … › »');
    expect(at(2, 4)).toBe('« ‹ … 2 [3] 4 › »');
    expect(at(3, 4)).toBe('« ‹ … 2 3 [4]');
  });
  it('5 pages', () => {
    expect(at(0, 5)).toBe('[1] 2 3 … › »');
    expect(at(2, 5)).toBe('« ‹ … 2 [3] 4 … › »');
    expect(at(4, 5)).toBe('« ‹ … 3 4 [5]');
  });
  it('10 pages', () => {
    expect(at(0, 10)).toBe('[1] 2 3 … › »');
    expect(at(1, 10)).toBe('« ‹ 1 [2] 3 … › »');
    expect(at(4, 10)).toBe('« ‹ … 4 [5] 6 … › »');
    expect(at(8, 10)).toBe('« ‹ … 8 [9] 10 › »');
    expect(at(9, 10)).toBe('« ‹ … 8 9 [10]');
  });
  it('the buttons go where they say: « the first, ‹ the one before, › the one after, » the last', () => {
    const parts = navParts(4, 10);
    const to = (k: NavPart['kind']) => (parts.find((p) => p.kind === k) as { to: number }).to;
    expect([to('first'), to('prev'), to('next'), to('last')]).toEqual([0, 3, 5, 9]);
  });
  it('narrower levels drop the …s, then « », then the non-current numbers; ‹ current › always stays', () => {
    expect(at(4, 10, 1)).toBe('« ‹ 4 [5] 6 › »');
    expect(at(4, 10, 2)).toBe('‹ 4 [5] 6 ›');
    expect(at(4, 10, 3)).toBe('‹ [5] ›');
    expect(at(0, 10, 3)).toBe('[1] ›');
    expect(at(9, 10, 3)).toBe('‹ [10]');
  });
  it('nothing moves between pages: an absent arrow or … keeps its slot (hidden), the same slots on every page', () => {
    for (const pages of [2, 3, 4, 5, 10, 120])
      for (let level = 0; level < 4; level++) {
        const kinds = (pg: number) => navParts(pg, pages, level).map((p) => (p.kind === 'page' ? 'n' : p.kind)).join(',');
        const widths = new Set<number>();
        for (let pg = 0; pg < pages; pg++) {
          expect(kinds(pg), `${pages} pages, level ${level}, page ${pg + 1}`).toBe(kinds(0));
          widths.add(navWidthPx(navParts(pg, pages, level), { slotPx: 24, fontPx: 11, gapPx: 11 }, pages));
        }
        expect(widths.size, `${pages} pages, level ${level}: one width`).toBe(1);
      }
    const first = navParts(0, 10);
    expect(first.filter((p) => p.hidden).map((p) => p.kind)).toEqual(['first', 'prev', 'gap']);
  });
  it('no pages: nothing', () => {
    expect(navParts(0, 0)).toEqual([]);
  });
});

describe('fitNav: the widest level that fits the room it has', () => {
  const m: NavMetrics = { slotPx: 24, fontPx: 11, gapPx: 11 };
  it('every part has its width: a 24 px target for each button, the …s their own', () => {
    expect(navWidthPx(navParts(4, 10, 3), m)).toBe(72);
    expect(navWidthPx(navParts(4, 10, 0), m)).toBe(7 * 24 + 2 * 11);
  });
  it('a long page number is wider than its slot (every number as wide as the widest)', () => {
    expect(navWidthPx(navParts(120, 200, 3), m, 200)).toBeGreaterThan(72);
    expect(navWidthPx(navParts(0, 200, 3), m, 200)).toBe(navWidthPx(navParts(120, 200, 3), m, 200));
  });
  it('room for all: all; less: the levels in order; never less than ‹ current ›', () => {
    const full = navWidthPx(navParts(4, 10, 0), m);
    expect(show(fitNav(4, 10, full, m))).toBe('« ‹ … 4 [5] 6 … › »');
    expect(show(fitNav(4, 10, full - 1, m))).toBe('« ‹ 4 [5] 6 › »');
    expect(show(fitNav(4, 10, 6 * 24, m))).toBe('‹ 4 [5] 6 ›');
    expect(show(fitNav(4, 10, 5 * 24 - 1, m))).toBe('‹ [5] ›');
    expect(show(fitNav(4, 10, 10, m))).toBe('‹ [5] ›');
  });
  it('no budget given: everything', () => {
    expect(show(fitNav(4, 10, null, m))).toBe('« ‹ … 4 [5] 6 … › »');
  });
});

describe('innerNavBudgetPx: the room an inner bar leaves its navigator', () => {
  it('the smallest box at 1024 (cells 20 px, a 120 px folder): ‹ current › (72 px) does not fit beside the name\'s 24 px minimum', () => {
    const b = innerNavBudgetPx({ widthPx: 120, cellPx: 20, icon: false, iconBacked: false, name: 'New folder with a name' });
    // 120 - 2 border - 14 padding - 20 close (its 1 px clear gap, CTL_GAP_PX) - 24 name = 60
    expect(b).toBeCloseTo(60, 0);
    expect(navWidthPx(navParts(1, 3, 3), innerNavMetrics(20))).toBe(72);
  });
  it('a wide folder has room for everything', () => {
    const b = innerNavBudgetPx({ widthPx: 500, cellPx: 37, icon: true, iconBacked: false, name: 'New folder' });
    expect(navWidthPx(navParts(4, 10, 0), innerNavMetrics(37))).toBeLessThanOrEqual(b);
  });
  it('a short name asks for only its own width', () => {
    const long = innerNavBudgetPx({ widthPx: 200, cellPx: 20, icon: false, iconBacked: false, name: 'A long folder name' });
    const short = innerNavBudgetPx({ widthPx: 200, cellPx: 20, icon: false, iconBacked: false, name: 'A' });
    expect(short).toBeGreaterThan(long);
  });
});

describe('innerNavBudgetPx: edit mode\'s notes in the bar are counted (each a 24 px icon)', () => {
  it('each note takes a 24 px target from the navigator\'s room; the name gives way first, down to "…"', () => {
    const o = { widthPx: 400, cellPx: 25, icon: false, iconBacked: false, name: 'A long folder name' };
    // The name's minimum drops from NAME_MIN_PX to the ellipsis's when a note needs the room.
    expect(innerNavBudgetPx({ ...o, notes: 1 })).toBeCloseTo(innerNavBudgetPx(o) - INNER_NOTE_PX + (NAME_MIN_PX - NAME_ELLIPSIS_PX), 5);
    expect(innerNavBudgetPx({ ...o, notes: 2 })).toBeCloseTo(innerNavBudgetPx({ ...o, notes: 1 }) - INNER_NOTE_PX, 5);
    expect(INNER_NOTE_PX).toBe(24);
  });
});

describe('‹ › alone (fix round 2): only when even ‹ current › does not fit the room the bar really has', () => {
  const m = { slotPx: 24, fontPx: 14, gapPx: 12, padPx: 6 };
  it('a room under ‹ current › gives ‹ › (both arrows on a middle page, their spacers on the ends)', () => {
    expect(fitNav(3, 10, 10, m, 60).map((p) => p.kind)).toEqual(['prev', 'next']);
    expect(fitNav(0, 10, 10, m, 60).map((p) => [p.kind, !!p.hidden])).toEqual([['prev', true], ['next', false]]);
    expect(navWidthPx(fitNav(3, 10, 10, m, 60), m, 10)).toBe(48);
  });
  it('room for ‹ current ›: it stays (a budget alone never goes below it)', () => {
    expect(fitNav(3, 10, 10, m, 72).some((p) => p.kind === 'page')).toBe(true);
    expect(fitNav(3, 10, 10, m).some((p) => p.kind === 'page')).toBe(true);
  });
  it('one page: its number, never empty', () => {
    expect(fitNav(0, 1, 0, m, 10).map((p) => p.kind)).toEqual(['page']);
  });
});


describe('innerBarLayout: where an inner folder\'s tick box takes room (multi-select Task 1, fix round 1)', () => {
  const m = innerNavMetrics(30);
  const pages = 5;
  // A view-mode room in which ‹ › just fit; 24 px less and they don't.
  const arrowsPx = navWidthPx(navParts(0, pages, NAV_ARROWS_ONLY), m, pages);
  const justFits = arrowsPx - NAME_MIN_PX;
  it('the room is right at the edge', () => {
    expect(innerArrowsFit(justFits, pages, m)).toBe(true);
    expect(innerArrowsFit(justFits - TICK_BOX_ROOM_PX, pages, m)).toBe(false);
  });

  it('a tab shape keeps its tab in edit mode, from view mode\'s room (its tick box is in its tab)', () => {
    const asked: (number | null)[] = [];
    const tab = (b: number | null) => (asked.push(b), { tab: true });
    const view = innerBarLayout({ viewBudgetPx: justFits, pages, metrics: m, editing: false, tab });
    const edit = innerBarLayout({ viewBudgetPx: justFits, pages, metrics: m, editing: true, tab });
    expect(edit).toEqual(view);
    expect(edit.inTab).toEqual({ tab: true });
    expect(edit.arrowsCantFit).toBe(false);
    expect(edit.barBudgetPx).toBe(justFits);
    expect(asked).toEqual([justFits, justFits]);
  });

  it('a bar (no tab) gives its tick box 24 px in edit mode; ‹ › that no longer fit become the more-pages note', () => {
    const view = innerBarLayout({ viewBudgetPx: justFits, pages, metrics: m, editing: false, tab: () => null });
    expect(view).toEqual({ inTab: null, barBudgetPx: justFits, arrowsCantFit: false });
    const edit = innerBarLayout({ viewBudgetPx: justFits, pages, metrics: m, editing: true, tab: () => null });
    expect(edit).toEqual({ inTab: null, barBudgetPx: justFits - TICK_BOX_ROOM_PX, arrowsCantFit: true });
  });

  it('no room for ‹ › even in view mode: no tab (never asked), the note', () => {
    let called = false;
    const r = innerBarLayout({ viewBudgetPx: justFits - 30, pages, metrics: m, editing: false, tab: () => ((called = true), {}) });
    expect(called).toBe(false);
    expect(r.inTab).toBeNull();
    expect(r.arrowsCantFit).toBe(true);
  });

  it('one page: nothing to fit; the tick box still counted in a bar in edit mode', () => {
    expect(innerBarLayout({ viewBudgetPx: 10, pages: 1, metrics: m, editing: true, tab: () => null })).toEqual({ inTab: null, barBudgetPx: 10 - TICK_BOX_ROOM_PX, arrowsCantFit: false });
    expect(innerBarLayout({ viewBudgetPx: null, pages: null, metrics: m, editing: true, tab: () => null })).toEqual({ inTab: null, barBudgetPx: null, arrowsCantFit: false });
  });
});
