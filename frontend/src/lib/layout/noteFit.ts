/**
 * How tall a wide note is (Task 108): its height follows its text. A note wider than its Size is given the
 * fewest whole rows that hold its heading and body text at its width, inside its shape (noteShapeParts'
 * inset) and padding (NOTE_WIDE_PAD), at the cell size of the screen it is set on — and never fewer than
 * Small's two rows. HOPS works it out whenever the note's width, text, icon or shape changes in the editor
 * (resize.resizeTarget, editorActions.withNodeEdit); the height is stored, so the note is the same size on
 * every screen. It is counted at the smaller of this screen's cell and a 1280 px screen's
 * (NOTE_FIT_SCREEN_CELL_PX), so the text fits on the screen it is set on and on every screen down to 1280 px
 * wide. On a narrower one (a tablet), where the same text takes more lines, what does not fit is cut at the
 * note's edge and the hover popup shows all of it (as on a square note). A phone counts at its own cells.
 *
 * The text is measured as Entry.svelte draws it (a canvas measures each word in the page's font; without a
 * canvas — tests, a locked-down browser — an average letter width is used instead).
 */
import { noteShapeParts } from './noteShapePaths';
import { sizeSpan } from './geometry';

/** A wide note's padding inside its shape's room, px (Entry.svelte .entry.wide-note). */
export const NOTE_WIDE_PAD = { top: 12, right: 16, bottom: 12, left: 16 } as const;
/** A 1280 px screen's tab cell (its canvas is 1216 px, the page's 32 px gutters each side, over 48 columns). */
export const NOTE_FIT_SCREEN_CELL_PX = (1280 - 64) / 48;
/** The fewest rows a wide note has: Small's square side, so it is always big enough to tap and read. */
export const NOTE_MIN_ROWS = sizeSpan('small');
/** The most rows a wide note is given (a guard, far beyond the longest body text allowed). */
const NOTE_MAX_ROWS = 400;

/** The note's text as Entry.svelte draws it, in rem (its `.note-title`, `.note-body` and wide icon). */
export const NOTE_TEXT = {
  titleRem: 1.05,
  titleLine: 1.3,
  bodyRem: 0.875,
  bodyLine: 1.45,
  /** The tile's 0.5rem gap and the body's own 0.4rem margin. */
  bodyGapRem: 0.9,
  iconRem: 1.75,
  iconGapRem: 0.5
} as const;

function remPx(): number {
  try {
    if (typeof document !== 'undefined') {
      const v = parseFloat(getComputedStyle(document.documentElement).fontSize);
      if (Number.isFinite(v) && v > 0) return v;
    }
  } catch {
    // no document: the default below
  }
  return 16;
}

let ctx: CanvasRenderingContext2D | null | undefined;
let family = '';
function measurer(): CanvasRenderingContext2D | null {
  if (ctx !== undefined) return ctx;
  ctx = null;
  try {
    if (typeof document === 'undefined') return ctx;
    const c = document.createElement('canvas').getContext('2d');
    if (c && typeof c.measureText === 'function') {
      family = getComputedStyle(document.body).fontFamily || 'system-ui, sans-serif';
      ctx = c;
    }
  } catch {
    ctx = null;
  }
  return ctx;
}

/** Average letter widths in em, when there is no canvas to measure with (generous, so text never spills). */
const EST_EM = { bold: 0.62, normal: 0.56 };

/** One piece of text's width in px at `px` size and `weight`. */
function textPx(text: string, px: number, weight: 'bold' | 'normal'): number {
  const m = measurer();
  if (m) {
    m.font = `${weight === 'bold' ? 700 : 400} ${px}px ${family}`;
    const w = m.measureText(text).width;
    if (Number.isFinite(w) && w >= 0) return w;
  }
  return [...text].length * px * EST_EM[weight];
}

/**
 * How many lines `text` takes at `px` size in a column `widthPx` wide: wrapped at spaces, a word wider than
 * the column broken across lines (CSS overflow-wrap / word-break: break-word), and its own line breaks kept
 * (white-space: pre-wrap). An empty text takes none.
 */
export function wrappedLines(text: string, px: number, widthPx: number, weight: 'bold' | 'normal' = 'normal'): number {
  const t = String(text ?? '');
  if (t.trim() === '') return 0;
  const w = Math.max(1, widthPx);
  const space = textPx(' ', px, weight);
  let lines = 0;
  for (const para of t.split('\n')) {
    let line = 0;
    let count = 1;
    for (const word of para.split(/ +/)) {
      if (word === '') continue;
      const ww = textPx(word, px, weight);
      if (ww > w) {
        // A word wider than the column: it starts a line of its own and breaks across as many as it needs.
        if (line > 0) count++;
        const parts = Math.ceil(ww / w);
        count += parts - 1;
        line = ww - (parts - 1) * w;
        continue;
      }
      const next = line === 0 ? ww : line + space + ww;
      if (next > w + 0.5) {
        count++;
        line = ww;
      } else {
        line = next;
      }
    }
    lines += count;
  }
  return lines;
}

export interface NoteText {
  name?: string;
  description?: string;
  icon?: string;
  iconUrl?: string;
  shape?: unknown;
}

/** The px height a wide note's heading and body take in a column `widthPx` wide (no padding). */
export function noteTextHeightPx(n: NoteText, widthPx: number): number {
  const rem = remPx();
  const t = NOTE_TEXT;
  const titlePx = t.titleRem * rem;
  const hasIcon = !!(n.icon || n.iconUrl);
  const iconPx = hasIcon ? t.iconRem * rem : 0;
  const titleW = widthPx - (hasIcon ? iconPx + t.iconGapRem * rem : 0);
  const titleLines = Math.max(1, wrappedLines(n.name ?? '', titlePx, titleW, 'bold'));
  const head = Math.max(titleLines * titlePx * t.titleLine, iconPx);
  const bodyLines = wrappedLines(n.description ?? '', t.bodyRem * rem, widthPx);
  return head + (bodyLines > 0 ? t.bodyGapRem * rem + bodyLines * t.bodyRem * rem * t.bodyLine : 0);
}

/**
 * THE height rule of a wide note: the fewest whole rows (at least NOTE_MIN_ROWS) that hold its text at
 * `wCells` cells wide, inside its shape and padding, counted at the smaller of `cellPx` and
 * NOTE_FIT_SCREEN_CELL_PX (`exact`: at `cellPx` itself, as a phone draws it). An unmeasurable cell (0, NaN)
 * counts at the reference cell (geometry.REFERENCE_CELL_PX's 38 px).
 */
export function noteFitRows(n: NoteText, wCells: number, cellPx: number, exact = false): number {
  const given = Number.isFinite(cellPx) && cellPx > 0 ? cellPx : 38;
  const cell = exact ? given : Math.min(given, NOTE_FIT_SCREEN_CELL_PX);
  const W = Math.max(1, Math.floor(Number.isFinite(wCells) ? wCells : 1)) * cell;
  const pad = NOTE_WIDE_PAD;
  for (let rows = NOTE_MIN_ROWS; rows < NOTE_MAX_ROWS; rows++) {
    const H = rows * cell;
    const inset = noteShapeParts(n.shape, { widthPx: W, heightPx: H }).inset;
    const colW = W - inset.left - inset.right - pad.left - pad.right;
    const roomH = H - inset.top - inset.bottom - pad.top - pad.bottom;
    // A 1 px allowance, so a rounding hair never adds a row.
    if (noteTextHeightPx(n, colW) <= roomH + 1) return rows;
  }
  return NOTE_MAX_ROWS;
}

export function resetNoteFitForTests(): void {
  ctx = undefined;
  family = '';
}
