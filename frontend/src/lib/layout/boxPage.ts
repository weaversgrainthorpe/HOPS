import type { FolderItem, TreeItem } from '#lib/types/layout.ts';
import { boxNotes, notesHeightPx, type BoxNote } from './folderNotes';
import { pagedFolder, type OpenOf, type PageOf, type Slot } from './inPlace';

type Page = { start: number; slots: Slot[] };
/** Whether page `p` draws the items it draws without the strip (`bare`), each as big. */
function keepsPage(p: Page, bare: Page, cell: number): boolean {
  if (p.start !== bare.start) return false;
  const now = new Map(p.slots.map((s) => [s.node, s]));
  return bare.slots.every((b) => {
    const s = now.get(b.node);
    return !!s && (s.fitPx ?? s.w * cell) >= (b.fitPx ?? b.w * cell) && (s.fitPx ?? s.h * cell) >= (b.fitPx ?? b.h * cell);
  });
}

/**
 * THE page model of an open folder on a tab, with its notes (Folder.svelte draws it). The box is drawn at
 * its saved size in view and edit mode alike (batch D, Ruling D; Task 38: the same pages and the same items
 * in both modes). Its notes' strip comes off its page, worked out again until the strip it reserves holds
 * its notes (each note says what is drawn on that page).
 *
 * The room it reserves is the SAME in both modes (Task 38 review 2, I2): the larger of view mode's notes and
 * edit mode's (whose text is longer, with the below-minimum note and its Make this folder big enough fix), so a
 * mode's own notes always fit in it and never change the page. A box always shows its page (R5: an item
 * bigger than a box stored below its minimum is drawn smaller and named). A strip is drawn only when it costs
 * the page nothing (`keepsPage`); otherwise, in both modes, its notes move into the title bar (`barNotes`),
 * where they always show. So every page holds the items it holds with no strip, and each item is on a page. Pure.
 */
export function boxPage(o: {
  folder: FolderItem;
  /** Its open content box (px). */
  content: { widthPx: number; heightPx: number };
  cellPx: number;
  openOf: OpenOf;
  page: number;
  pageOf?: PageOf;
  /** Stored below its minimum (its page bar may go, pagedFolder). */
  storedBelowMin: boolean;
  /** Its minimum when stored below it (edit mode's note), else null — the same in both modes. */
  belowMin: { w: number; h: number } | null;
  editing: boolean;
  /** The reader is signed out: the notes' words are shorter (folderNotes); the room they take is the same. */
  signedOut?: boolean;
  phone: boolean;
}) {
  const { folder, content, cellPx: cell } = o;
  const w = content.widthPx;
  const notesOf = (fp: { scaled: TreeItem[]; hidden: TreeItem[] }, mode: boolean, signedOut = false): BoxNote[] =>
    boxNotes({ editing: mode, signedOut, scaled: fp.scaled, hidden: fp.hidden, belowMin: mode ? o.belowMin : null });
  // Both modes' notes, so the reserve never depends on the mode drawing it.
  const need = (fp: { scaled: TreeItem[]; hidden: TreeItem[] }) =>
    Math.max(notesHeightPx(notesOf(fp, false), w), notesHeightPx(notesOf(fp, true), w));
  const at = (reserve: number) => {
    const pc = { widthPx: w, heightPx: Math.max(0, content.heightPx - reserve) };
    const fp = pagedFolder(folder, pc, cell, o.openOf, o.page, o.pageOf, { belowMin: o.storedBelowMin, edit: o.editing, phone: o.phone });
    return { pc, fp, notes: notesOf(fp, o.editing, o.signedOut), barNotes: [] as BoxNote[], barWarn: false, barFix: false, reserve };
  };
  const bare = at(0);
  let m = bare;
  let reserve = 0;
  for (let i = 0; i < 8; i++) {
    const strip = need(m.fp);
    if (strip <= reserve + 0.5) return m;
    reserve = strip;
    // The strip must leave its page at least a row of cells, and everything it drew without the strip, as
    // big (fix round 1, I2; A38-1): otherwise the notes go into the title bar, where they always show.
    if (content.heightPx - reserve < cell) break;
    m = at(reserve);
    if (!keepsPage(m.fp, bare.fp, cell)) break;
  }
  // Never silent (fix round 1): they move into its title bar, compact, with the fix.
  // barWarn: the bar holds the box's notes in either mode (view mode's or edit mode's), so the bar is laid
  // out for that warning in both modes (Task 40 fix round 1, I1).
  const both = [...notesOf(bare.fp, false), ...notesOf(bare.fp, true)];
  const barWarn = both.length > 0;
  // barFix: either mode's bar notes carry the one-click fix (edit mode's below-minimum note does, view mode's
  // never), so the bar keeps room for it in both modes and nothing in it moves (Task 41, N1).
  const barFix = both.some((n) => n.fix === 'make-big-enough');
  return { ...bare, notes: [] as BoxNote[], barNotes: bare.notes, barWarn, barFix };
}
