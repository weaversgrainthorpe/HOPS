// The static SVG geometry of each folder shape.
// FolderShape.svelte draws exactly these parts; the content inset (shapeInset) must sit on the body.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { FOLDER_CHROME, FOLDER_SHAPES, TAB_EDGE_PX, TAB_MAX_SHARE, TAB_POSITIONS, folderTabRect, shapeInset } from './geometry';
import { shapeParts, miniTabPx, miniTabLabel, tabIconPx, tabStartPadPx, tabWantPx, MINI_TAB_NAME_MIN_PX, TAB_FONT_PX, TAB_ICON_ROOM_PX, TAB_PAD_PX, type ShapeState } from './folderShapePaths';
import type { TextMeasure } from './textMeasure';
import { TICK_ROOM_PX } from '#lib/editor/handleFit.ts';
import type { FolderShape } from '#lib/types/layout.ts';

const TAB_SHAPES = FOLDER_SHAPES.filter((s) => s !== 'rounded') as FolderShape[];
const STATES: ShapeState[] = ['minimised', 'open', 'nested'];
const BOXES = { minimised: { widthPx: 120, heightPx: 120 }, open: { widthPx: 640, heightPx: 360 }, nested: { widthPx: 500, heightPx: 220 } };
const NUM_PATH = /^[MLQZHV0-9.\-\s,]+$/;

describe('shapeParts: every shape, every state, every tab position', () => {
  it('Rounded draws no SVG parts (it is the plain box) and has no tab', () => {
    for (const st of STATES) {
      const p = shapeParts('rounded', 'left', st, BOXES[st]);
      expect(p.shape).toBe('rounded');
      expect(p.tab).toBeNull();
      expect(p.silhouette).toBe('');
    }
  });
  it('an unknown shape draws as Rounded (never a guess at another look)', () => {
    expect(shapeParts('folder-tab', 'left', 'open', BOXES.open).shape).toBe('rounded');
    expect(shapeParts('<svg onload=x>', 'left', 'open', BOXES.open).shape).toBe('rounded');
  });
  for (const shape of TAB_SHAPES) {
    for (const st of STATES) {
      for (const pos of TAB_POSITIONS) {
        it(`${shape} ${st} ${pos}: a numeric silhouette, a tab on top inside the box, a body below it`, () => {
          const box = BOXES[st];
          const p = shapeParts(shape, pos, st, box);
          expect(p.shape).toBe(shape);
          expect(p.silhouette).toMatch(NUM_PATH);
          expect(p.silhouette).not.toMatch(/NaN|Infinity/);
          for (const d of [p.back, p.front]) if (d) expect(d).toMatch(NUM_PATH);
          const t = p.tab!;
          expect(t.topPx).toBe(0);
          expect(t.leftPx).toBeGreaterThanOrEqual(0);
          expect(t.leftPx + t.widthPx).toBeLessThanOrEqual(box.widthPx + 0.001);
          expect(p.frontRect.topPx).toBeGreaterThanOrEqual(t.heightPx);
          expect(p.frontRect.topPx + p.frontRect.heightPx).toBeLessThanOrEqual(box.heightPx + 0.001);
          // The tab is on its side.
          const mid = t.leftPx + t.widthPx / 2;
          if (pos === 'left') expect(mid).toBeLessThan(box.widthPx / 2);
          if (pos === 'right') expect(mid).toBeGreaterThan(box.widthPx / 2);
          if (pos === 'centre') expect(Math.abs(mid - box.widthPx / 2)).toBeLessThan(1);
        });
      }
    }
  }
  it('open and nested tabs are folderTabRect (the label and the drawn tab line up), the tab allowance high', () => {
    for (const shape of TAB_SHAPES) {
      for (const pos of TAB_POSITIONS) {
        const p = shapeParts(shape, pos, 'open', BOXES.open, 120);
        expect(p.tab).toEqual(folderTabRect(shape, pos, BOXES.open, 120));
        expect(p.tab!.heightPx).toBe(FOLDER_CHROME.tabPx);
      }
    }
  });
  it('a minimised tab scales with the tile (a compact version of the shape)', () => {
    expect(miniTabPx(120)).toBeGreaterThan(miniTabPx(60));
    expect(miniTabPx(60)).toBeGreaterThanOrEqual(6);
    expect(miniTabPx(400)).toBeLessThanOrEqual(FOLDER_CHROME.tabPx);
    expect(shapeParts('folder-flat', 'left', 'minimised', { widthPx: 120, heightPx: 120 }).tab!.heightPx).toBe(miniTabPx(120));
  });
  it('the paper peeks out on the tab side', () => {
    const left = shapeParts('folder-paper', 'left', 'open', BOXES.open).paper!;
    const right = shapeParts('folder-paper', 'right', 'open', BOXES.open).paper!;
    expect(left.leftPx + left.widthPx / 2).toBeLessThan(BOXES.open.widthPx / 2);
    expect(right.leftPx + right.widthPx / 2).toBeGreaterThan(BOXES.open.widthPx / 2);
    expect(shapeParts('folder-open', 'left', 'open', BOXES.open).paper).toBeTruthy();
    expect(shapeParts('folder-flat', 'left', 'open', BOXES.open).paper).toBeFalsy();
  });
  it('only Paper uses the one gradient; Outlined is see-through; Cartoon has a dark outline', () => {
    for (const s of TAB_SHAPES) expect(shapeParts(s, 'left', 'open', BOXES.open).gradient).toBe(s === 'folder-paper');
    expect(shapeParts('folder-outline', 'left', 'open', BOXES.open).fill).toBe(false);
    expect(shapeParts('folder-cartoon', 'left', 'open', BOXES.open).stroke).toBe('dark');
  });
});

describe('the content inset sits on the body (decoration on a rectangle)', () => {
  for (const shape of TAB_SHAPES) {
    for (const st of ['open', 'nested'] as const) {
      it(`${shape} ${st}: every tile row is below the tab and on the front panel`, () => {
        const box = BOXES[st];
        const p = shapeParts(shape, 'left', st, box);
        const inset = shapeInset(shape, 'left', box);
        expect(inset.topPx).toBeGreaterThanOrEqual(p.tab!.heightPx);
        expect(inset.topPx).toBeGreaterThanOrEqual(p.frontRect.topPx);
        expect(inset.topPx + inset.heightPx).toBeLessThanOrEqual(p.frontRect.topPx + p.frontRect.heightPx);
        // Open flap: tiles sit in the upright part — inside the flap at its narrowest (the bottom).
        expect(inset.leftPx).toBeGreaterThanOrEqual(p.frontInsetPx);
        expect(inset.leftPx + inset.widthPx).toBeLessThanOrEqual(box.widthPx - p.frontInsetPx);
      });
    }
  }
});

describe('tab label width', () => {
  it('grows with the name, and an untitled tab asks for nothing (TAB_MIN_PX)', () => {
    expect(tabWantPx('Media', false)).toBeLessThan(tabWantPx('Media servers and friends', false));
    expect(tabWantPx('Media', true)).toBeGreaterThan(tabWantPx('Media', false));
    expect(tabWantPx('', false)).toBe(0);
    expect(tabWantPx('   ', true, { tabPosition: 'left' })).toBe(0);
  });
  // Task 145: the name is measured (an injected measurer here), not estimated per letter.
  const calls: [string, number, number][] = [];
  const measure: TextMeasure = (text, px, weight) => {
    calls.push([text, px, weight]);
    return text === 'Music' ? 40 : text === 'Evening' ? 54 : text.length * 10;
  };
  it('an open tab is its measured name (14 px semibold), its 0.6rem padding each side and its icon\'s room', () => {
    calls.length = 0;
    expect(tabWantPx('Music', false, { measure })).toBe(Math.ceil(40 + 2 * TAB_PAD_PX));
    expect(calls).toEqual([['Music', 14, 600]]);
    expect(tabWantPx('Evening', true, { measure })).toBe(Math.ceil(54 + 2 * TAB_PAD_PX + TAB_ICON_ROOM_PX));
    // A long name asks for all of its width: folderTabRect caps it.
    const long = 'A very long folder name indeed';
    expect(tabWantPx(long, false, { measure })).toBe(Math.ceil(long.length * 10 + 2 * TAB_PAD_PX));
  });
  it('a left tab\'s name starts clear of the tick box, so it asks for that room too; centre and right tabs don\'t', () => {
    expect(tabStartPadPx(TAB_EDGE_PX)).toBe(TICK_ROOM_PX - TAB_EDGE_PX);
    expect(tabStartPadPx(100)).toBe(TAB_PAD_PX);
    const plain = tabWantPx('Music', false, { measure });
    expect(tabWantPx('Music', false, { measure, tabPosition: 'left' })).toBe(Math.ceil(40 + TICK_ROOM_PX - TAB_EDGE_PX + TAB_PAD_PX));
    expect(tabWantPx('Music', false, { measure, tabPosition: 'centre' })).toBe(plain);
    expect(tabWantPx('Music', false, { measure, tabPosition: 'right' })).toBe(plain);
    // An unknown position is a left tab (tabPositionOf).
    expect(tabWantPx('Music', false, { measure, tabPosition: 'nonsense' })).toBe(tabWantPx('Music', false, { measure, tabPosition: 'left' }));
    // A folder with no position stored (one made with Add folder, or by Discovery) is a left tab too, as it is drawn:
    // its name gets the tick box's room, never "Ser…" (Task 5.A8b, W6).
    expect(tabWantPx('Music', false, { measure, tabPosition: undefined })).toBe(tabWantPx('Music', false, { measure, tabPosition: 'left' }));
  });
  it('the census cases: "Music" and "Evening" get their whole measured width inside the tab folderTabRect gives', () => {
    for (const [name, px] of [['Music', 40], ['Evening', 54]] as const) {
      for (const w of [300, 360, 800, 1200]) {
        const r = folderTabRect('folder-flat', 'left', { widthPx: w, heightPx: 200 }, tabWantPx(name, false, { measure, tabPosition: 'left' }))!;
        // The text's room: the tab less its start padding (tick room, at the tab's left) and its end padding.
        expect(r.widthPx - tabStartPadPx(r.leftPx) - TAB_PAD_PX, `${name} in ${w}`).toBeGreaterThanOrEqual(px);
      }
    }
  });
  it('the cap: a long name never takes more than TAB_MAX_SHARE of the folder (then it is ellipsised)', () => {
    const want = tabWantPx('x'.repeat(200), true, { measure, tabPosition: 'left' });
    for (const w of [200, 360, 1200]) {
      expect(folderTabRect('folder-flat', 'left', { widthPx: w, heightPx: 200 }, want)!.widthPx).toBeCloseTo(TAB_MAX_SHARE * w, 6);
    }
  });
  // Task 9.97 (F3): the name is drawn in rem, so it grows with Large and Extra large text; its tab didn't.
  it('at a larger text size an open tab grows with its name and padding; the tick room and icon slot are px', () => {
    const at: TextMeasure = (_t, px) => px * 3;
    for (const s of [1.125, 1.25]) {
      expect(tabWantPx('Other', true, { measure: at, tabPosition: 'left', textScale: s }))
        .toBe(Math.ceil(14 * s * 3 + (TICK_ROOM_PX - TAB_EDGE_PX) + 9.6 * s + 24 + 4.8 * s));
      expect(tabWantPx('Other', false, { measure: at, tabPosition: 'right', textScale: s })).toBe(Math.ceil(14 * s * 3 + 2 * 9.6 * s));
    }
  });
  it('at Medium text, and Small, an open tab asks for exactly what it always did', () => {
    for (const pos of ['left', 'centre', 'right'])
      for (const icon of [true, false])
        for (const s of [1, 0.875])
          expect(tabWantPx('Evening', icon, { measure, tabPosition: pos, textScale: s })).toBe(tabWantPx('Evening', icon, { measure, tabPosition: pos }));
  });
  it('a minimised tab measures its name at its own font, with its em padding and its scaled icon', () => {
    calls.length = 0;
    expect(tabWantPx('Music', false, { measure, fontPx: 10 })).toBe(Math.ceil(40 + 2 * 0.6 * 10));
    expect(calls).toEqual([['Music', 10, 600]]);
    expect(tabWantPx('Music', true, { measure, fontPx: 10 })).toBe(Math.ceil(40 + 2 * 0.6 * 10 + tabIconPx(10) + 0.25 * 10));
    expect(tabIconPx(14)).toBe(16);
  });
  it('without a canvas (null), an estimate of about 8 px a letter at 14 px', () => {
    const none: TextMeasure = () => null;
    expect(tabWantPx('Music', false, { measure: none })).toBe(Math.ceil(5 * 8 + 2 * TAB_PAD_PX));
  });
});


describe('miniTabLabel: a minimised tab shape carries its name in its tab when it is readable', () => {
  it('Large and Medium tiles: a 16-24 px tab, the name 10-14 px (the open tab: 14 px in 24 px)', () => {
    expect(miniTabLabel(262)).toEqual({ tabPx: 24, fontPx: 14 });
    expect(miniTabLabel(131)).toEqual({ tabPx: 18, fontPx: 12 });
    expect(miniTabLabel(101)).toEqual({ tabPx: 16, fontPx: 10 });
  });
  it('a tile too short for a readable tab (under MINI_TAB_NAME_MIN_PX): null, the name stays in the body', () => {
    expect(MINI_TAB_NAME_MIN_PX).toBe(80);
    expect(miniTabLabel(79)).toBeNull();
    expect(miniTabLabel(65)).toBeNull();
    expect(miniTabLabel(0)).toBeNull();
    expect(miniTabLabel(NaN)).toBeNull();
    expect(miniTabLabel(80)).toEqual({ tabPx: 16, fontPx: 10 });
  });
  it('shapeParts draws a minimised tab at the asked height and at least the asked width', () => {
    const plain = shapeParts('folder-paper', 'left', 'minimised', { widthPx: 262, heightPx: 262 });
    const named = shapeParts('folder-paper', 'left', 'minimised', { widthPx: 262, heightPx: 262 }, 150, 24);
    expect(named.tab!.heightPx).toBe(24);
    expect(named.tab!.widthPx).toBeCloseTo(150, 5);
    expect(named.frontRect.topPx).toBeGreaterThanOrEqual(24);
    // A short want keeps the default ~42% width.
    expect(shapeParts('folder-paper', 'left', 'minimised', { widthPx: 262, heightPx: 262 }, 20, 24).tab!.widthPx).toBeCloseTo(plain.tab!.widthPx, 5);
  });
});

describe('a tab-shape folder open in place (nestedTab: inPlaceTab)', () => {
  it('draws its tab exactly where its name is, the height of the bar it replaces; the body starts below it', () => {
    const tab = { leftPx: 30, topPx: 0, widthPx: 90, heightPx: 21.5 };
    for (const shape of TAB_SHAPES) {
      for (const pos of TAB_POSITIONS) {
        const p = shapeParts(shape, pos, 'nested', BOXES.nested, undefined, undefined, tab);
        expect(p.tab, `${shape} ${pos}`).toEqual(tab);
        expect(p.frontRect.topPx).toBeGreaterThanOrEqual(tab.heightPx);
        // The front panel's drop scales with the shorter tab (never the open tab's full drop).
        expect(p.frontRect.topPx).toBeLessThanOrEqual(tab.heightPx + Math.round(tab.heightPx * 0.5));
        expect(p.silhouette).toMatch(NUM_PATH);
      }
    }
  });
  it('without one, a nested tab is folderTabRect as before; an open folder ignores it', () => {
    const tab = { leftPx: 30, topPx: 0, widthPx: 90, heightPx: 20 };
    expect(shapeParts('folder-flat', 'left', 'nested', BOXES.nested, 120).tab).toEqual(folderTabRect('folder-flat', 'left', BOXES.nested, 120));
    expect(shapeParts('folder-flat', 'left', 'open', BOXES.open, 120, undefined, tab).tab).toEqual(folderTabRect('folder-flat', 'left', BOXES.open, 120));
  });
});

describe('a tab-shape folder open in place: its front panel fits the chrome it is given (fix round 1)', () => {
  it('never starts below nestedFrontMaxPx (its body\'s top), and never above the tab\'s bottom', () => {
    for (const c of [16, 20, 30, 40]) {
      const T = c * 0.75 - 1;
      const bodyTop = T + c * 0.125 - 0.5;
      const tab = { leftPx: 10, topPx: 0, widthPx: 80, heightPx: T };
      for (const shape of TAB_SHAPES) {
        const p = shapeParts(shape, 'left', 'nested', BOXES.nested, undefined, undefined, tab, bodyTop);
        expect(p.frontRect.topPx, `${shape} ${c}`).toBeLessThanOrEqual(bodyTop);
        expect(p.frontRect.topPx, `${shape} ${c}`).toBeGreaterThanOrEqual(T);
        if (p.paper) expect(p.paper.topPx + p.paper.heightPx).toBeGreaterThan(p.frontRect.topPx); // still peeks out under the front
      }
    }
  });
});

// Task 145: tabWantPx's label box is the CSS's (Folder.svelte .shape-tab, .shape-tab.mini-tab, .icon-slot; app.css
// --font-small); these keep the twins equal.
describe('the tab label box is the CSS\'s', () => {
  const folder = readFileSync(resolve(process.cwd(), 'src/lib/components/layout/Folder.svelte'), 'utf8');
  const app = readFileSync(resolve(process.cwd(), 'src/app.css'), 'utf8');
  const ruleOf = (selector: string) => {
    const at = folder.indexOf(`\n  ${selector} {\n`);
    expect(at, `${selector} rule`).toBeGreaterThan(-1);
    const start = folder.indexOf('{', at) + 1;
    return folder.slice(start, folder.indexOf('}', start));
  };
  it('an open tab: 14 px semibold, 0.6rem padding (the start clear of --tick-room), a 0.3rem gap, a 24 px icon slot', () => {
    const tab = ruleOf('.shape-tab');
    expect(tab).toMatch(/\n\s*padding: 0 0\.6rem;/);
    expect(tab).toMatch(/padding-left: max\(0\.6rem, calc\(var\(--tick-room\) - var\(--tab-left, 0px\)\)\);/);
    expect(tab).toMatch(/gap: 0\.3rem;/);
    expect(tab).toMatch(/font-size: var\(--font-small\);/);
    expect(tab).toMatch(/font-weight: 600;/);
    expect(app).toMatch(/--font-small: 0\.875rem;/);
    expect(TAB_FONT_PX).toBe(0.875 * 16);
    expect(TAB_PAD_PX).toBe(0.6 * 16);
    expect(TAB_ICON_ROOM_PX).toBe(24 + 0.3 * 16);
    expect(ruleOf('.icon-slot')).toMatch(/min-width: 24px;/);
  });
  it('a minimised tab: 0.6em padding each side, a 0.25em gap, its icon --tab-icon-px (tabIconPx)', () => {
    const mini = ruleOf('.shape-tab.mini-tab');
    expect(mini).toMatch(/gap: 0\.25em;/);
    expect(mini).toMatch(/padding: 0 0\.6em;/);
    expect(folder).toMatch(/style:--tab-icon-px="\{tabIconPx\(miniLabel\.fontPx\)\}px"/);
  });
});
