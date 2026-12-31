/**
 * An open folder on a tab: why its smallest box is the size it is, and the box that fits its contents
 * (Task 34). ONE rule with the handles: both start from folderMinCells (geometry), so Fit to contents
 * never makes a box the handles would refuse, and a handle that stops says what it stops for.
 */
import type { FolderItem, TreeItem } from '#lib/types/layout.ts';
import {
  FOLDER_CHROME, MIN_GRID_CELL_PX, MIN_HEIGHT_CHROME_CELLS, NESTED_BAR_MIN_CELLS, NESTED_CHROME_CELLS, REFERENCE_CELL_PX,
  SIZE_LABELS, folderMinCells, itemsMinCells, levelItemSize, openFolderContentBox, sizeSpan
} from './geometry';
import { flowFolder, itemSizingOf } from './inPlace';
import { named } from '#lib/utils/untitled.ts';

/** The cells across an open folder's border and side padding (counted at the narrowest grid cell, as its minimum). */
export const FOLDER_PAD_CELLS = Math.ceil(FOLDER_CHROME.padXPx / MIN_GRID_CELL_PX);

const kidsOf = (f: FolderItem): TreeItem[] => (Array.isArray(f.folder?.items) ? f.folder.items : []);
const nameOf = (n: { name?: unknown }) => `"${named(typeof n.name === 'string' ? n.name : undefined)}"`;

/**
 * What sets an open folder's smallest box each way (itemsMinCells' rule, item by item): one of its largest
 * items, or a folder inside it, which must have room to open in place there with its title bar and a row
 * of its own items (and the same for any folder inside that one). Said in plain words for the handles'
 * and Shift+Arrow's "can't be any narrower / shorter" notes.
 */
export function folderMinReason(f: FolderItem): { w: string; h: string; min: { w: number; h: number } } {
  const min = folderMinCells(f);
  const kids = kidsOf(f);
  const plain = `room for one of its ${SIZE_LABELS[levelItemSize(f)]} tiles or folders`;
  if (kids.length === 0) return { w: plain, h: `${plain}, its title and the page bar`, min };
  let bw: { n: TreeItem; v: number; open: boolean } | null = null;
  let bh: { n: TreeItem; v: number; open: boolean } | null = null;
  for (const k of kids) {
    if (!k) continue;
    const s = sizeSpan(itemSizingOf(f) === 'own' ? (k as { size?: unknown }).size : f.folder.contentSize);
    let iw = s, ih = s;
    if (k.kind === 'folder' && k.folder) {
      const m = itemsMinCells(k);
      iw = Math.max(s, m.w + NESTED_CHROME_CELLS, NESTED_BAR_MIN_CELLS);
      ih = Math.max(s, m.h + NESTED_CHROME_CELLS);
    }
    if (!bw || iw > bw.v) bw = { n: k, v: iw, open: iw > s };
    if (!bh || ih > bh.v) bh = { n: k, v: ih, open: ih > s };
  }
  const why = (b: { n: TreeItem; open: boolean } | null) =>
    b?.open ? `room for ${nameOf(b.n)} to open inside it, with its title bar and a row of what's inside` : plain;
  return { w: why(bw), h: `${why(bh)}, its title and the page bar`, min };
}

/**
 * The open box (cells) that fits `f`'s items, `curW` x `curH` cells now (Task 34, Fit to contents): its items
 * laid out as they are at its current width (at the reference cell, a desktop's), with nothing open inside
 * (each at its size, in order), then the box cut to the columns and rows they take, plus its padding
 * (FOLDER_PAD_CELLS) and its bar, border and padding rows (MIN_HEIGHT_CHROME_CELLS, the minimum's own
 * chrome) — never below folderMinCells, so one rule with the handles. Never wider than it is, and taller only
 * when it doesn't show them all (A38-4). Pure.
 */
export function fitToContentsCells(f: FolderItem, curW: number, curH: number): { w: number; h: number } {
  const min = folderMinCells(f);
  const kids = kidsOf(f);
  if (kids.length === 0) return { ...min };
  const now = openFolderContentBox({ widthPx: curW * REFERENCE_CELL_PX, heightPx: curH * REFERENCE_CELL_PX }, f.folder.shape, f.folder.tabPosition);
  const room = Math.max(1, Math.floor(now.widthPx / REFERENCE_CELL_PX));
  // A one-size folder's rows hold whole items (as it is drawn); an own-size folder's the cells.
  const span = sizeSpan(f.folder.contentSize);
  const cols = itemSizingOf(f) === 'own' ? room : Math.max(1, Math.floor(room / span)) * span;
  const flow = flowFolder(f, cols, () => null, REFERENCE_CELL_PX);
  let usedW = 0, usedH = 0;
  for (const s of flow.slots) {
    usedW = Math.max(usedW, s.x + s.w);
    usedH = Math.max(usedH, s.y + s.h);
  }
  const h = usedH + MIN_HEIGHT_CHROME_CELLS;
  const showsAll = usedH * REFERENCE_CELL_PX <= now.heightPx;
  return {
    w: Math.max(min.w, Math.min(curW, usedW + FOLDER_PAD_CELLS)),
    h: Math.max(min.h, showsAll ? Math.min(curH, h) : h)
  };
}
