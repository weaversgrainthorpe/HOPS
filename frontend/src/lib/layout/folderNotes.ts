import type { TreeItem } from '../types/layout';
import { NOTE_TEXT } from './barNoteTexts';
import { named } from '#lib/utils/untitled.ts';

/**
 * A box's notes (never silent: what it can't draw as asked, and why) are drawn in a strip at the bottom
 * of its body, below its items and its page bar, never over them. The box is drawn at its saved size in
 * view and edit mode alike (batch D, Ruling D: never taller), so its page is that much shorter. Several
 * notes are stacked, all visible. There is never a "no room to open" note: a folder that does not fit
 * pages (inPlace.pagedFolder).
 * This module says which notes a box has, their words, and how tall the strip is (one source for the
 * box drawing them and for its page).
 */
export interface BoxNote {
  /** too-big: an item drawn smaller than its size; below-min: the box is stored below its minimum. */
  kind: 'too-big' | 'below-min';
  text: string;
  /** A one-click fix shown after the text (edit mode). */
  fix?: 'make-big-enough';
}

/** The strip's metrics (Folder.svelte's .box-note CSS): 12 px text on 18 px lines, 4 px x 8 px padding, 2 px between notes. */
export const NOTE_STRIP = { linePx: 18, padYPx: 8, padXPx: 16, gapPx: 2, topPx: 4 } as const;
/**
 * A generous width per character of the 12 px bold note text (real text averages under 7 px). The
 * strip is estimated before it is laid out: word by word, as the browser wraps it (a word too long for a
 * line is broken, overflow-wrap: anywhere). The page reserves the larger of view mode's and edit mode's
 * estimate, the same room in both modes (Task 38 review 2, I2); a strip whose text wraps past it scrolls
 * inside that room (Folder.svelte .box-notes), never cut off and never moving the page.
 */
const CHAR_PX = 7.5;
const SPACE_PX = 3.75;
/** The fix button, on its own line under the note's text: 12 px text on 16 px lines, 12 px of padding and border across, 2 px above. */
const FIX = { text: NOTE_TEXT.makeBigEnough, linePx: 16, padXPx: 12, topPx: 2 } as const;

/** Lines `text` wraps to on lines `linePx` wide, word by word. */
function wrappedLines(text: string, linePx: number): number {
  const w = Math.max(1, linePx);
  let lines = 1, at = 0;
  for (const word of text.split(/\s+/).filter(Boolean)) {
    const ww = word.length * CHAR_PX;
    if (at > 0 && at + SPACE_PX + ww <= w) { at += SPACE_PX + ww; continue; }
    if (at > 0) lines += 1;
    // A word longer than a line breaks across lines.
    lines += Math.max(0, Math.ceil(ww / w) - 1);
    at = ww - Math.max(0, Math.ceil(ww / w) - 1) * w;
  }
  return lines;
}

/** `"Plex"`, or `"Plex" and 2 more`: the items a folder draws smaller. */
export function scaledNames(scaled: TreeItem[]): string | null {
  if (scaled.length === 0) return null;
  const name = (scaled[0] as { name?: unknown }).name;
  const first = `"${named(typeof name === 'string' ? name : undefined)}"`;
  return scaled.length === 1 ? first : `${first} and ${scaled.length - 1} more`;
}

/**
 * A box's notes, in the order drawn. `scaled`: items on its page (at any open depth) drawn smaller — in a
 * box stored below its minimum, or one drawn at its saved size on a screen narrower than the one its
 * minimum is counted at (view and edit mode alike, Task 38), or a page's one fitted item (pagedFolder
 * fitPx). Never silent, but never a "too small" message either (R5: it says what is drawn and the fix);
 * `hidden`: items not drawn at all; `belowMin`: edit mode, the stored box is below its minimum; `signedOut`: the
 * reader of view mode can't edit, so the note says only what is shown smaller or not shown (A38-3).
 */
export function boxNotes(o: {
  editing: boolean;
  signedOut?: boolean;
  scaled: TreeItem[];
  /** Items it can't draw at all (a box stored below one item, or with no room for its page bar). */
  hidden?: TreeItem[];
  belowMin: { w: number; h: number } | null;
}): BoxNote[] {
  const out: BoxNote[] = [];
  const hidden = o.hidden ?? [];
  const big = scaledNames(o.scaled);
  const gone = scaledNames(hidden);
  if (big || gone) {
    // Plain words, no grid sizes (owner K2): what is shown smaller or not at all, why, and the fix.
    const parts: string[] = [];
    if (big) parts.push(NOTE_TEXT.shownSmaller(big, o.scaled.length > 1));
    if (gone) parts.push(NOTE_TEXT.notShown(gone, hidden.length > 1));
    const what = parts.join(', and ');
    // View mode: what, then how to fix it. Edit mode: what, then the fix itself (its button says it: "Make this
    // folder big enough"), so the note is no longer than the sized one it replaces.
    if (!o.editing) out.push({ kind: 'too-big', text: o.signedOut ? `${what}.` : `${what} — ${NOTE_TEXT.fixInEditMode}.` });
    else if (o.belowMin) out.push({ kind: 'too-big', text: `${what}.`, fix: 'make-big-enough' });
    else out.push({ kind: 'too-big', text: `${what} ${NOTE_TEXT.narrowScreen}.` });
  } else if (o.belowMin && o.editing) {
    out.push({ kind: 'below-min', text: `${NOTE_TEXT.belowMin}.`, fix: 'make-big-enough' });
  }
  return out;
}

/** The strip's height (px) for `notes` in a body `widthPx` wide; 0 with no notes. */
export function notesHeightPx(notes: BoxNote[], widthPx: number): number {
  if (notes.length === 0) return 0;
  const line = Math.max(1, (Number.isFinite(widthPx) ? widthPx : 0) - NOTE_STRIP.padXPx);
  let h = NOTE_STRIP.topPx + NOTE_STRIP.gapPx * (notes.length - 1);
  for (const n of notes) {
    h += wrappedLines(n.text, line) * NOTE_STRIP.linePx + NOTE_STRIP.padYPx;
    if (n.fix) h += FIX.topPx + wrappedLines(FIX.text, line - FIX.padXPx) * FIX.linePx + 2;
  }
  return h;
}
