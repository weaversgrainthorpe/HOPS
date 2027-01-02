/**
 * The static SVG geometry of each folder shape. One pure
 * function, `shapeParts`, gives FolderShape.svelte everything it draws for a box of a given size:
 *  - the silhouette (back panel + tab as ONE path: the outline, the focus ring and Simple tab);
 *  - the back panel, the front panel (the body), and the paper that peeks out on the tab side;
 *  - the front panel's rectangle, which a background picture fills, clipped to the shape.
 * Only path data built from numbers here — never user markup. No filters; Paper is the one look
 * that uses the one gradient (Tenet 4).
 *
 * Shapes are decoration on a rectangle: content lays out in shapeInset (geometry.ts), which sits
 * below the tab and inside the front panel (for the open flap, inside its upright part).
 */
import type { FolderShape } from '#lib/types/layout.ts';
import { FLAP_TILT_PX, FOLDER_CHROME, TAB_EDGE_PX, folderTabRect, shapeOf, tabPositionOf, type InsetRect } from './geometry';
import { measureTextPx, type TextMeasure } from './textMeasure';
import { TICK_ROOM_PX } from '#lib/editor/handleFit.ts';

export type ShapeState = 'minimised' | 'open' | 'nested';

/** The smallest tile whose Small name can take two lines of 12 px and leave room for an icon (TileContent's container query). */
export const SMALL_TWO_LINES_MIN_PX = 50;

export interface ShapeParts {
  /** The shape drawn: the folder's own, or Rounded for a missing / unknown one. */
  shape: FolderShape;
  /** Where the tab sits (px from the box's top-left), or null for Rounded. */
  tab: InsetRect | null;
  /** Back panel + tab as one outline ('' for Rounded). */
  silhouette: string;
  /** The back panel and tab (filled darker), when the look has separate panels. */
  back: string;
  /** The front panel / body path ('' for Rounded). */
  front: string;
  /** The front panel's bounding rectangle: the area a background picture fills. */
  frontRect: InsetRect;
  /** The front panel's corner radius (for the picture's clip). */
  radiusPx: number;
  /** How far the front panel's bottom corners are in from the sides (the open flap's tilt). */
  frontInsetPx: number;
  /** The open flap's outline as a CSS polygon relative to frontRect (the picture's clip), else ''. */
  frontPolygon: string;
  /** The sheet of paper peeking out on the tab side (Paper and Open flap). */
  paper: InsetRect | null;
  /** The look uses the one gradient (Paper only). */
  gradient: boolean;
  /** Filled panels (Outlined is line only, see-through). */
  fill: boolean;
  /** The edge: none, the folder's own colour (Outlined), or a dark cartoon line. */
  stroke: 'none' | 'colour' | 'dark';
  strokePx: number;
}

const r1 = (n: number) => Math.round(n * 10) / 10;
const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n));

/**
 * The shortest minimised tile whose tab carries its name (a 16 px tab, a 10 px name, under a fifth of the
 * tile). Below it the name stays in the body, as on a Rounded tile.
 */
export const MINI_TAB_NAME_MIN_PX = 80;
/**
 * A minimised tab shape's tab when it carries the folder's name, as the open folder's does: the tab
 * (16 px .. the tab allowance, 24) and the name's font (the open tab's 14 px in 24 px: the tab less 6 px,
 * 10 .. 14 px). Null when the tile is too short for a readable one (MINI_TAB_NAME_MIN_PX).
 */
export function miniTabLabel(tileHeightPx: number): { tabPx: number; fontPx: number } | null {
  const h = Number.isFinite(tileHeightPx) ? tileHeightPx : 0;
  if (h < MINI_TAB_NAME_MIN_PX) return null;
  const tabPx = Math.round(clamp(h * 0.14, 16, FOLDER_CHROME.tabPx));
  return { tabPx, fontPx: Math.min(14, tabPx - 6) };
}

/** A minimised tile's tab height: a compact version of the open tab (6 px .. the tab allowance). */
export function miniTabPx(tileHeightPx: number): number {
  return Math.round(clamp((Number.isFinite(tileHeightPx) ? tileHeightPx : 0) * 0.14, 6, FOLDER_CHROME.tabPx));
}

/**
 * The open tab's label box (Folder.svelte .shape-tab): its name at --font-small (14 px) semibold, 0.6rem
 * (9.6 px) padding each side, and an icon's room: its slot, 24 px in both modes (.icon-slot; edit mode draws
 * the tick box there: Folder iconSlot), and the 0.3rem (4.8 px) gap after it, so the name keeps its room.
 * A unit test keeps these equal to the CSS.
 */
export const TAB_FONT_PX = 14;
export const TAB_PAD_PX = 9.6;
const TAB_ICON_GAP_PX = 4.8;
export const TAB_ICON_ROOM_PX = 24 + TAB_ICON_GAP_PX;
/**
 * A minimised tab's label (.shape-tab.mini-tab), in em of its font: 0.6em padding each side, and its icon
 * (tabIconPx) with 0.25em after it.
 */
const MINI_PAD_EM = 0.6;
const MINI_GAP_EM = 0.25;
/** A scaled tab's icon (a minimised tab's, or one open in place): 16 px at the open tab's 14 px, in step with its font. */
export function tabIconPx(fontPx: number): number {
  return Math.round((fontPx * 16) / TAB_FONT_PX);
}
/** Without a canvas to measure with: about 8 px a letter at 14 px semibold. */
const EST_EM_PER_CHAR = 8 / 14;

/**
 * Where an open tab's icon and name start: 0.6rem in, or clear of the tick box when the tab starts near the
 * folder's left edge (Folder.svelte .shape-tab padding-left: max(0.6rem, --tick-room − the tab's left)).
 */
export function tabStartPadPx(tabLeftPx: number): number {
  return Math.max(TAB_PAD_PX, TICK_ROOM_PX - (Number.isFinite(tabLeftPx) ? tabLeftPx : 0));
}

export interface TabWantOptions {
  /**
   * An open folder's tab (at the top of the folder): its position. A left tab starts TAB_EDGE_PX in, so its
   * start padding clears the tick box (tabStartPadPx); a centre or right tab starts well past it (it is at
   * most TAB_MAX_SHARE of the box, so it is at least a fifth of the box in). Left out: no tick room (a
   * folder open in place, whose tab inPlaceTab scales from this, has its own padding).
   */
  tabPosition?: unknown;
  /** A minimised tab's name size (miniTabLabel.fontPx): its padding and gap are in em of it. */
  fontPx?: number;
  /** An open folder's tab: the text size's scale (textSizeConfigs). Its name, padding and gap are in rem, so they grow with it. */
  textScale?: number;
  /** How text is measured (the shared canvas; a test injects its own). */
  measure?: TextMeasure;
}

/**
 * The width a tab's label asks for (folderTabRect clamps it): the name as drawn, measured in its font, plus
 * the label's padding and an icon's room. An untitled tab asks for nothing (the minimum tab). The tab, and so
 * its drawn shape, the body below it and the name's room, all follow from the one rect folderTabRect gives.
 */
export function tabWantPx(name: string, withIcon: boolean, opts: TabWantOptions = {}): number {
  const n = (name ?? '').trim();
  if (!n) return 0;
  const mini = opts.fontPx !== undefined && Number.isFinite(opts.fontPx) && opts.fontPx > 0;
  // Never less than at Medium text: at Small the tab keeps Medium's width.
  const scale = mini ? 1 : Math.max(1, opts.textScale ?? 1);
  const px = mini ? (opts.fontPx as number) : TAB_FONT_PX * scale;
  const measured = (opts.measure ?? measureTextPx)(n, px, 600);
  const text = measured !== null && measured >= 0 ? measured : [...n].length * px * EST_EM_PER_CHAR;
  if (mini) return Math.ceil(text + 2 * MINI_PAD_EM * px + (withIcon ? tabIconPx(px) + MINI_GAP_EM * px : 0));
  // An open folder's tab (the option given, its value stored or not): a folder with no position stored is a left
  // tab, as tabPositionOf draws it, so it asks for the tick box's room too (Task 5.A8b, W6: "Ser…").
  const left = 'tabPosition' in opts && tabPositionOf(opts.tabPosition) === 'left';
  const pad = TAB_PAD_PX * scale;
  const start = left ? Math.max(pad, tabStartPadPx(TAB_EDGE_PX)) : pad;
  return Math.ceil(text + start + pad + (withIcon ? TAB_ICON_ROOM_PX + TAB_ICON_GAP_PX * (scale - 1) : 0));
}

/** Rounded rectangle path in [x0, x0+w] × [y0, y0+h] with radius r. */
function roundRect(x0: number, y0: number, w: number, h: number, r: number): string {
  const x1 = x0 + w, y1 = y0 + h;
  return [
    `M${r1(x0)} ${r1(y0 + r)}`, `Q${r1(x0)} ${r1(y0)} ${r1(x0 + r)} ${r1(y0)}`, `L${r1(x1 - r)} ${r1(y0)}`,
    `Q${r1(x1)} ${r1(y0)} ${r1(x1)} ${r1(y0 + r)}`, `L${r1(x1)} ${r1(y1 - r)}`, `Q${r1(x1)} ${r1(y1)} ${r1(x1 - r)} ${r1(y1)}`,
    `L${r1(x0 + r)} ${r1(y1)}`, `Q${r1(x0)} ${r1(y1)} ${r1(x0)} ${r1(y1 - r)}`, 'Z'
  ].join(' ');
}

/**
 * The back panel with its tab, as one path, in [i, W-i] × [i, H-i] (i: half the stroke, so a line is
 * never clipped). A left tab runs from the box's left edge to the label's end and slopes down on the
 * right; a right tab mirrors it; a centre tab slopes both ways.
 */
function silhouettePath(W: number, H: number, T: number, tab: InsetRect, pos: string, r: number, i: number): string {
  const s = clamp(T * 0.75, 3, 14);
  const rt = Math.min(r, T / 2);
  const x0 = i, y0 = i, x1 = W - i, y1 = H - i;
  const bt = T; // the body's top edge
  const tl = Math.max(x0, tab.leftPx), tr = Math.min(x1, tab.leftPx + tab.widthPx);
  const p: string[] = [];
  if (pos === 'left') {
    p.push(`M${r1(x0)} ${r1(y0 + rt)}`, `Q${r1(x0)} ${r1(y0)} ${r1(x0 + rt)} ${r1(y0)}`, `L${r1(tr)} ${r1(y0)}`, `L${r1(Math.min(x1 - r, tr + s))} ${r1(bt)}`);
  } else {
    p.push(`M${r1(x0)} ${r1(bt + r)}`, `Q${r1(x0)} ${r1(bt)} ${r1(x0 + r)} ${r1(bt)}`, `L${r1(Math.max(x0 + r, tl - s))} ${r1(bt)}`);
    if (pos === 'right') {
      p.push(`L${r1(tl)} ${r1(y0)}`, `L${r1(x1 - rt)} ${r1(y0)}`, `Q${r1(x1)} ${r1(y0)} ${r1(x1)} ${r1(y0 + rt)}`);
    } else {
      p.push(`L${r1(tl)} ${r1(y0)}`, `L${r1(tr)} ${r1(y0)}`, `L${r1(Math.min(x1 - r, tr + s))} ${r1(bt)}`);
    }
  }
  if (pos !== 'right') p.push(`L${r1(x1 - r)} ${r1(bt)}`, `Q${r1(x1)} ${r1(bt)} ${r1(x1)} ${r1(bt + r)}`);
  p.push(`L${r1(x1)} ${r1(y1 - r)}`, `Q${r1(x1)} ${r1(y1)} ${r1(x1 - r)} ${r1(y1)}`, `L${r1(x0 + r)} ${r1(y1)}`, `Q${r1(x0)} ${r1(y1)} ${r1(x0)} ${r1(y1 - r)}`, 'Z');
  return p.join(' ');
}

/** The open flap: full width at its top edge, FLAP_TILT in at the bottom (it tilts forward). */
function flapPath(W: number, H: number, top: number, tilt: number, r: number, i: number): string {
  const x0 = i, x1 = W - i, y1 = H - i;
  return [
    `M${r1(x0 + r)} ${r1(top)}`, `L${r1(x1 - r)} ${r1(top)}`, `Q${r1(x1)} ${r1(top)} ${r1(x1 - 0.2)} ${r1(top + r)}`,
    `L${r1(x1 - tilt)} ${r1(y1 - r)}`, `Q${r1(x1 - tilt)} ${r1(y1)} ${r1(x1 - tilt - r)} ${r1(y1)}`,
    `L${r1(x0 + tilt + r)} ${r1(y1)}`, `Q${r1(x0 + tilt)} ${r1(y1)} ${r1(x0 + tilt)} ${r1(y1 - r)}`,
    `L${r1(x0 + 0.2)} ${r1(top + r)}`, `Q${r1(x0)} ${r1(top)} ${r1(x0 + r)} ${r1(top)}`, 'Z'
  ].join(' ');
}

/**
 * Everything FolderShape draws for `shape` in a box of `box` px, at `state`. Open and nested tabs are
 * exactly folderTabRect (so the real label on the tab lines up with the drawn tab); a minimised tab is
 * a compact one (miniTabPx high, ~40% wide; one carrying its name: miniTabHeightPx high and at least
 * wantPx wide). A nested tab (a tab-shape folder open in place, inPlaceTab) is `nestedTab` exactly: the
 * height of the bar it replaces, its front panel's drop scaled to it — and never below `nestedFrontMaxPx`
 * (where its body, and so its first row of items, starts), so its items always sit on the front panel.
 * An unknown shape is Rounded.
 */
export function shapeParts(
  rawShape: unknown, tabPosition: unknown, state: ShapeState, box: { widthPx: number; heightPx: number }, wantPx?: number,
  miniTabHeightPx?: number, nestedTab?: InsetRect | null, nestedFrontMaxPx?: number
): ShapeParts {
  const shape = shapeOf(rawShape);
  const W = Math.max(0, box.widthPx || 0), H = Math.max(0, box.heightPx || 0);
  const empty: ShapeParts = {
    shape, tab: null, silhouette: '', back: '', front: '', frontRect: { leftPx: 0, topPx: 0, widthPx: W, heightPx: H },
    radiusPx: 8, frontInsetPx: 0, frontPolygon: '', paper: null, gradient: false, fill: true, stroke: 'none', strokePx: 0
  };
  if (shape === 'rounded') return empty;
  const mini = state === 'minimised';
  const fixed = state === 'nested' && nestedTab && nestedTab.heightPx > 0 ? nestedTab : null;
  // A minimised tab carrying its name (miniTabLabel) is taller, and at least as wide as the name asks.
  const T = fixed ? fixed.heightPx : mini ? (miniTabHeightPx && miniTabHeightPx > 0 ? miniTabHeightPx : miniTabPx(H)) : FOLDER_CHROME.tabPx;
  const rect0 = fixed ?? folderTabRect(shape, tabPosition, box, mini ? Math.max(W * 0.42, wantPx ?? 0) : wantPx)!;
  const tab: InsetRect = mini ? { ...rect0, heightPx: T } : rect0;
  const pos = tabPosition === 'centre' || tabPosition === 'right' ? tabPosition : 'left';
  const r = mini ? clamp(Math.min(W, H) * 0.08, 3, 10) : 10;
  const stroke: ShapeParts['stroke'] = shape === 'folder-outline' ? 'colour' : shape === 'folder-cartoon' ? 'dark' : 'none';
  const strokePx = stroke === 'none' ? 0 : mini ? 2 : shape === 'folder-cartoon' ? 3 : 2;
  const i = strokePx / 2;
  const silhouette = silhouettePath(W, H, T, tab, pos, r, i);
  // Where the front panel starts: a strip of the back panel shows above it (a real folder).
  const drop = (n: number) => (mini || fixed ? Math.round(T * n) : Math.round(FOLDER_CHROME.tabPx * n));
  const frontTop0 =
    shape === 'folder-paper' ? T + drop(0.45) : shape === 'folder-open' ? T + drop(0.5) : shape === 'simple-tab' ? T : T + drop(0.17);
  // Open in place: the chrome is the engine's (a short bar, little padding), so the back strip shrinks to fit it.
  const frontTop = fixed && nestedFrontMaxPx !== undefined && Number.isFinite(nestedFrontMaxPx) ? Math.max(T, Math.min(frontTop0, nestedFrontMaxPx)) : frontTop0;
  const tilt = shape === 'folder-open' ? (mini ? clamp(W * 0.05, 2, FLAP_TILT_PX) : FLAP_TILT_PX) : 0;
  const frontRect: InsetRect = { leftPx: 0, topPx: frontTop, widthPx: W, heightPx: Math.max(0, H - frontTop) };
  let front = '';
  if (shape === 'folder-open') front = flapPath(W, H, frontTop, tilt, r, i);
  else if (shape !== 'simple-tab') front = roundRect(i, frontTop, W - 2 * i, Math.max(0, H - frontTop - i), Math.min(r, (H - frontTop) / 2));
  // The paper: on the tab's side, from just under the tab to below the front's top edge.
  let paper: InsetRect | null = null;
  if (shape === 'folder-paper' || shape === 'folder-open') {
    const pw = W * (pos === 'centre' ? 0.6 : 0.55);
    const inset = Math.max(r, mini ? 3 : 12);
    const left = pos === 'left' ? inset : pos === 'right' ? W - inset - pw : (W - pw) / 2;
    const top = T + (mini ? 1 : 3);
    paper = { leftPx: r1(left), topPx: top, widthPx: r1(pw), heightPx: Math.max(0, frontTop - top + (mini ? 4 : 12)) };
  }
  const frontPolygon =
    shape === 'folder-open'
      ? `polygon(0px 0px, ${r1(W)}px 0px, ${r1(W - tilt)}px ${r1(H - frontTop)}px, ${r1(tilt)}px ${r1(H - frontTop)}px)`
      : '';
  return {
    shape, tab, silhouette, back: shape === 'simple-tab' ? '' : silhouette, front, frontRect, radiusPx: r,
    frontInsetPx: tilt, frontPolygon, paper, gradient: shape === 'folder-paper', fill: shape !== 'folder-outline', stroke, strokePx
  };
}
