import { describe, it, expect } from 'vitest';
import { inPlaceTab } from './inPlaceTab';
import { innerBarMetrics, innerNavMetrics, navParts, navWidthPx, NAV_ARROWS_ONLY, innerNavBudgetPx } from './pageNav';
import { TAB_EDGE_PX, TAB_MIN_PX } from './geometry';

const base = { shape: 'folder-flat', tabPosition: 'left', widthPx: 16 * 30, cellPx: 30, wantPx: 100, notes: 0, nav: null };

describe('inPlaceTab: a tab-shape folder open in place keeps its tab, in the row its bar had', () => {
  it('a shape with no tab (Rounded, unknown) draws its bar: null', () => {
    expect(inPlaceTab({ ...base, shape: 'rounded' })).toBeNull();
    expect(inPlaceTab({ ...base, shape: 'nope' })).toBeNull();
    expect(inPlaceTab({ ...base, shape: undefined })).toBeNull();
  });
  it('the tab is exactly as high as the bar (no geometry change), at the top', () => {
    for (const c of [16, 20, 30, 40]) {
      const r = inPlaceTab({ ...base, cellPx: c, widthPx: 16 * c })!;
      expect(r.tab.topPx).toBe(0);
      expect(r.tab.heightPx).toBe(innerBarMetrics(c).barPx);
      expect(r.fontPx).toBe(innerBarMetrics(c).fontPx);
    }
  });
  it('left: TAB_EDGE_PX in; its name\'s width at the bar\'s text size; the controls after it', () => {
    const r = inPlaceTab(base)!;
    const scale = innerBarMetrics(30).fontPx / 14;
    expect(r.tab.leftPx).toBe(TAB_EDGE_PX);
    expect(r.tab.widthPx).toBeCloseTo(100 * scale);
    expect(r.padLeftPx).toBeGreaterThan(r.tab.leftPx + r.tab.widthPx);
    expect(r.padRightPx).toBeCloseTo(30 * 0.25);
  });
  it('right: TAB_EDGE_PX in from the right; the controls end before it', () => {
    const r = inPlaceTab({ ...base, tabPosition: 'right' })!;
    const inner = 16 * 30 - 2;
    expect(r.tab.leftPx + r.tab.widthPx).toBeCloseTo(inner - TAB_EDGE_PX);
    expect(inner - r.padRightPx).toBeLessThan(r.tab.leftPx);
  });
  it('centre: centred when there is room; the controls after it', () => {
    const r = inPlaceTab({ ...base, tabPosition: 'centre' })!;
    const inner = 16 * 30 - 2;
    expect(r.tab.leftPx + r.tab.widthPx / 2).toBeCloseTo(inner / 2);
    expect(r.padLeftPx).toBeGreaterThan(r.tab.leftPx + r.tab.widthPx);
  });
  it('an untitled folder has the smallest tab', () => {
    const r = inPlaceTab({ ...base, wantPx: 0 })!;
    expect(r.tab.widthPx).toBeCloseTo((TAB_MIN_PX * innerBarMetrics(30).fontPx) / 14);
  });
  it('a long name on a wide folder takes the room it asks for (no fixed cap)', () => {
    const scale = innerBarMetrics(30).fontPx / 14;
    const r = inPlaceTab({ ...base, widthPx: 30 * 30, wantPx: 300 })!;
    expect(r.tab.widthPx).toBeCloseTo(300 * scale);
  });
  it('a long name: at most TAB_MAX_SHARE of the row', () => {
    const r = inPlaceTab({ ...base, wantPx: 5000 })!;
    expect(r.tab.widthPx).toBeLessThanOrEqual(0.6 * (16 * 30 - 2) + 0.01);
  });
  it('the page arrows keep the room the bar gave them; the tab gives way (every position, down to 11 cells)', () => {
    for (const c of [16, 20, 30]) {
      for (const pos of ['left', 'centre', 'right']) {
        for (const notes of [0, 1]) {
          const widthPx = 11 * c;
          const budget = innerNavBudgetPx({ widthPx, cellPx: c, icon: true, iconBacked: true, name: 'A long folder name', notes });
          const r = inPlaceTab({ ...base, tabPosition: pos, widthPx, cellPx: c, wantPx: 400, notes, nav: { page: 2, pages: 9, budgetPx: budget } });
          expect(r, `${c} ${pos} ${notes}`).not.toBeNull();
          const arrows = navWidthPx(navParts(0, 9, NAV_ARROWS_ONLY), innerNavMetrics(c), 9);
          expect(r!.navBudgetPx!, `${c} ${pos} ${notes}`).toBeGreaterThanOrEqual(arrows - 0.5);
          // Never overlapping: the tab inside the row, the controls' room clear of it.
          expect(r!.tab.leftPx).toBeGreaterThanOrEqual(0);
          expect(r!.tab.leftPx + r!.tab.widthPx).toBeLessThanOrEqual(widthPx - 2 + 0.01);
          if (pos === 'right') expect(widthPx - 2 - r!.padRightPx).toBeLessThanOrEqual(r!.tab.leftPx + 0.01);
          else expect(r!.padLeftPx).toBeGreaterThanOrEqual(r!.tab.leftPx + r!.tab.widthPx);
        }
      }
    }
  });
  it('a row too narrow for ‹ › beside the smallest tab: null (the bar and its more-pages note)', () => {
    const r = inPlaceTab({ ...base, widthPx: 90, cellPx: 16, nav: { page: 0, pages: 9, budgetPx: 10 } });
    expect(r).toBeNull();
  });
});

describe('inPlaceTab (fix round 1)', () => {
  it('the arrows have the room the close button leaves, its 1 px clear gap counted (A38-7: as the bar counts it)', () => {
    for (const c of [16, 25, 38]) {
      const widthPx = 20 * c, m = innerBarMetrics(c);
      const r = inPlaceTab({ ...base, widthPx, cellPx: c, nav: { page: 0, pages: 3, budgetPx: 400 } })!;
      // The close as Folder.svelte draws it (.inplace-header .folder-controls): its button and its two margins.
      const close = m.ctlMarginPx + 1 + m.ctlPx + Math.max(0, m.ctlMarginPx - c * 0.25);
      expect(r.navBudgetPx!, `${c} px cells`).toBeCloseTo(widthPx - 2 - r.padLeftPx - r.padRightPx - close);
    }
  });
  it('bodyTopPx: the bar and the body\'s top padding (Folder.svelte .cells)', () => {
    for (const c of [16, 30]) expect(inPlaceTab({ ...base, cellPx: c, widthPx: 16 * c })!.bodyTopPx).toBeCloseTo(c * 0.75 - 1 + c * 0.125 - 0.5);
  });
  it('centre with wide controls: moved left (at most to TAB_EDGE_PX), never over them', () => {
    const c = 20, widthPx = 11 * c;
    const budget = innerNavBudgetPx({ widthPx, cellPx: c, icon: false, iconBacked: false, name: 'Name', notes: 1 });
    const r = inPlaceTab({ ...base, tabPosition: 'centre', widthPx, cellPx: c, wantPx: 120, notes: 1, nav: { page: 4, pages: 9, budgetPx: budget } })!;
    expect(r).not.toBeNull();
    expect(r.tab.leftPx + r.tab.widthPx / 2).toBeLessThan((widthPx - 2) / 2);
    expect(r.tab.leftPx).toBeGreaterThanOrEqual(Math.min(TAB_EDGE_PX, c * 0.5) - 0.01);
    expect(r.padLeftPx).toBeGreaterThanOrEqual(r.tab.leftPx + r.tab.widthPx);
  });
});
