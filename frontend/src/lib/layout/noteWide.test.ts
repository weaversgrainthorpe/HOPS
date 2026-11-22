import { describe, it, expect } from 'vitest';
import { NOTE_SHAPES, isNoteShape, isWideNote, noteShapeOf, tabSpan } from './geometry';
import { NOTE_BASE_PX, NOTE_FIT_SCREEN_CELL_PX, NOTE_MIN_ROWS, NOTE_TEXT, noteFitRows, noteTextHeightPx, wrappedLines } from './noteFit';
import { noteRules, noteShapeParts, notePaperColour } from './noteShapePaths';
import type { LayoutNode } from '$lib/types/layout';

// Task 108: wide notes (a note on a tab wider than its Size, its height following its text) and note shapes.

const note = (w: number, h: number, extra: Record<string, unknown> = {}): LayoutNode =>
  ({ kind: 'tile', id: 'n', type: 'note', name: 'About', description: 'Some text', size: 'medium', placement: { x: 0, y: 0, w, h }, ...extra }) as unknown as LayoutNode;

describe('a wide note (geometry)', () => {
  it('is a note on a tab wider than its Size; a square note, a note in a folder and other tiles are not', () => {
    expect(isWideNote(note(20, 3))).toBe(true);
    expect(isWideNote(note(4, 4))).toBe(false);
    expect(isWideNote(note(4, 9))).toBe(false); // taller, not wider
    expect(isWideNote({ ...note(20, 3), placement: undefined })).toBe(false); // in a folder
    expect(isWideNote({ ...note(20, 3), type: 'link' })).toBe(false);
    expect(isWideNote({ ...note(20, 3), type: 'sshScript' })).toBe(false);
    expect(isWideNote({ ...note(20, 3), type: undefined })).toBe(false);
  });
  it('keeps its own box on a tab (tabSpan); every other tile is its Size\'s square', () => {
    expect(tabSpan(note(30, 5) as never)).toEqual({ w: 30, h: 5 });
    expect(tabSpan({ ...note(30, 5), type: 'link' } as never)).toEqual({ w: 4, h: 4 });
    expect(tabSpan({ ...note(30, 5), placement: undefined } as never)).toEqual({ w: 4, h: 4 });
  });
});

describe('note shapes: the fixed list', () => {
  it('Plain first, then the six shapes; anything else draws Plain', () => {
    expect(NOTE_SHAPES).toEqual(['plain', 'speech', 'thought', 'sticky', 'pinned', 'taped', 'index-card']);
    expect(isNoteShape('sticky')).toBe(true);
    expect(isNoteShape('cloud')).toBe(false);
    expect(noteShapeOf(undefined)).toBe('plain');
    expect(noteShapeOf('<svg/>')).toBe('plain');
  });
  it('a sticky note is yellow and an index card white when the note has no colour; its own colour wins', () => {
    expect(notePaperColour('sticky', undefined)).toBe('#fde68a');
    expect(notePaperColour('index-card', undefined)).toBe('#ffffff');
    expect(notePaperColour('speech', undefined)).toBeUndefined();
    expect(notePaperColour('sticky', '#123456')).toBe('#123456');
  });
});

/** Every number in a path, as [x, y] pairs where the path's commands give absolute points. */
function coords(d: string): number[] {
  return (d.match(/-?\d+(\.\d+)?/g) ?? []).map(Number);
}

describe('note shapes: drawn inside the box, in proportion at every size', () => {
  const boxes = [
    { widthPx: 76, heightPx: 76 }, // Small at the reference cell
    { widthPx: 304, heightPx: 304 }, // Large
    { widthPx: 1824, heightPx: 114 }, // a wide note, the whole row, three rows high
    { widthPx: 400, heightPx: 60 }
  ];
  for (const s of NOTE_SHAPES.filter((x) => x !== 'plain')) {
    it(`${s}: a paper outline, decorations inside the box (a pin or tape across its top edge), the text's room inside it`, () => {
      for (const box of boxes) {
        const p = noteShapeParts(s, box);
        expect(p.paper.length).toBeGreaterThan(0);
        for (const d of [p.paper, p.trail, p.fold, ...(p.tape ?? []), p.shadow].filter(Boolean) as string[]) {
          // Absolute paths only (relative arcs in circles are offsets): the M/L/H/V points stay in the box, but for a
          // pin or tape lying across its top edge (Task 132), which reaches no further above it than `above`.
          for (const m of d.matchAll(/[MLHV]([-\d.,]+)/g)) {
            for (const v of coords(m[1])) expect(v).toBeGreaterThanOrEqual(-p.above - 0.01), expect(v).toBeLessThanOrEqual(Math.max(box.widthPx, box.heightPx) + 0.01);
          }
        }
        const i = p.inset;
        expect(i.top + i.bottom).toBeLessThan(box.heightPx / 2);
        expect(i.left + i.right).toBeLessThan(box.widthPx / 2);
      }
    });
  }
  it('a wide note\'s tail, trailing circles, fold, pin and tape are as big as on a square note of its height', () => {
    const square = { widthPx: 114, heightPx: 114 };
    const wide = { widthPx: 1824, heightPx: 114 };
    for (const s of ['speech', 'thought', 'sticky', 'pinned', 'taped'] as const) {
      expect(noteShapeParts(s, wide).inset).toEqual(noteShapeParts(s, square).inset);
    }
  });
  it('a speech bubble keeps room for its tail at the bottom; a pinned or taped note for its pin or tape at the top', () => {
    expect(noteShapeParts('speech', { widthPx: 300, heightPx: 300 }).inset.bottom).toBeGreaterThan(0);
    expect(noteShapeParts('pinned', { widthPx: 300, heightPx: 300 }).inset.top).toBeGreaterThan(0);
    expect(noteShapeParts('taped', { widthPx: 300, heightPx: 300 }).inset.top).toBeGreaterThan(0);
    expect(noteShapeParts('thought', { widthPx: 300, heightPx: 300 }).trail).toBeTruthy();
    expect(noteShapeParts('sticky', { widthPx: 300, heightPx: 300 }).fold).toBeTruthy();
    expect(noteShapeParts('plain', { widthPx: 300, heightPx: 300 })).toMatchObject({ paper: '', inset: { top: 0, right: 0, bottom: 0, left: 0 } });
  });
  it('an index card: a red line under the heading and ruled lines below it, inside the card', () => {
    const r = noteRules({ widthPx: 300, heightPx: 200 }, 40, 20);
    expect(r.margin).toBe('M0,40.5H300');
    const ys = [...r.rules.matchAll(/M0,([\d.]+)/g)].map((m) => Number(m[1]));
    expect(ys[0]).toBe(60.5);
    expect(ys.every((y) => y < 200)).toBe(true);
    expect(ys.length).toBe(7);
  });
});

describe('a wide note\'s height follows its text (noteFitRows)', () => {
  const n = (description: string, extra: Record<string, unknown> = {}) => ({ name: 'About these tiles', description, ...extra });
  it('wraps at spaces, keeps its own line breaks, and breaks a word too wide for the column', () => {
    expect(wrappedLines('', 14, 100)).toBe(0);
    expect(wrappedLines('one', 14, 1000)).toBe(1);
    expect(wrappedLines('a\nb\nc', 14, 1000)).toBe(3);
    expect(wrappedLines('word '.repeat(100), 14, 200)).toBeGreaterThan(10);
    expect(wrappedLines('x'.repeat(200), 14, 100)).toBeGreaterThan(5);
  });
  it('never fewer than Small\'s two rows', () => {
    expect(NOTE_MIN_ROWS).toBe(2);
    expect(noteFitRows({ name: 'Hi' }, 48, 60, true)).toBe(2);
    expect(noteFitRows({ name: 'Hi' }, 48, 10, true)).toBeGreaterThanOrEqual(2);
  });
  it('more text, or a narrower note, needs more rows; a wider one fewer', () => {
    const short = noteFitRows(n('A line.'), 30, 25);
    const long = noteFitRows(n('A long line of words. '.repeat(30)), 30, 25);
    expect(long).toBeGreaterThan(short);
    expect(noteFitRows(n('A long line of words. '.repeat(30)), 12, 25)).toBeGreaterThan(long);
    expect(noteFitRows(n('A long line of words. '.repeat(30)), 48, 25)).toBeLessThan(long);
  });
  const SPARE = NOTE_TEXT.bodyRem * NOTE_BASE_PX * NOTE_TEXT.bodyLine; // the one spare body line
  it('the rows hold the text and a spare line inside the shape and padding at the counted cell', () => {
    const text = n('A long line of words. '.repeat(12));
    for (const shape of NOTE_SHAPES) {
      const rows = noteFitRows({ ...text, shape }, 24, 25);
      const W = 24 * 25, H = rows * 25;
      const inset = noteShapeParts(shape, { widthPx: W, heightPx: H }).inset;
      const need = noteTextHeightPx(text, W - inset.left - inset.right - 32);
      expect(need + SPARE).toBeLessThanOrEqual(H - inset.top - inset.bottom - 24 + 1);
      // and one row fewer would not (unless it is already at the fewest)
      if (rows > NOTE_MIN_ROWS) {
        const H2 = (rows - 1) * 25;
        const i2 = noteShapeParts(shape, { widthPx: W, heightPx: H2 }).inset;
        expect(noteTextHeightPx(text, W - i2.left - i2.right - 32) + SPARE).toBeGreaterThan(H2 - i2.top - i2.bottom - 24 + 1);
      }
    }
  });
  it('the same rows whatever this browser\'s text size (the grid draws a wide note\'s text at a fixed size)', () => {
    const text = n('A long line of words. '.repeat(15));
    const at = (px: string) => {
      document.documentElement.style.fontSize = px;
      return noteFitRows(text, 30, 38);
    };
    try {
      expect(at('14px')).toBe(at('16px'));
      expect(at('20px')).toBe(at('16px'));
    } finally {
      document.documentElement.style.fontSize = '';
    }
  });
  it('a font 8% wider than the one measured still fits (the spare line)', () => {
    for (const reps of [3, 8, 15, 30]) {
      const text = n('A long line of words. '.repeat(reps));
      const rows = noteFitRows(text, 30, NOTE_FIT_SCREEN_CELL_PX);
      const W = 30 * NOTE_FIT_SCREEN_CELL_PX, H = rows * NOTE_FIT_SCREEN_CELL_PX;
      expect(noteTextHeightPx(text, (W - 32) * 0.92)).toBeLessThanOrEqual(H - 24 + 1);
    }
  });
  it('a run of spaces counts every space (the body keeps them)', () => {
    const w = wrappedLines('ab' + ' '.repeat(40) + 'cd', 14, 200);
    expect(w).toBeGreaterThan(wrappedLines('ab cd', 14, 200));
  });
  it('a shape with a tail or trailing circles needs at least as many rows as Plain', () => {
    const text = n('A long line of words. '.repeat(8));
    const plain = noteFitRows(text, 20, 25);
    expect(noteFitRows({ ...text, shape: 'speech' }, 20, 25)).toBeGreaterThanOrEqual(plain);
    expect(noteFitRows({ ...text, shape: 'thought' }, 20, 25)).toBeGreaterThanOrEqual(plain);
  });
  it('is counted at a 1280 px screen\'s cell at most (a scrollbar allowed for); a phone counts at its own cells and text size', () => {
    const text = n('A long line of words. '.repeat(20));
    expect(noteFitRows(text, 30, 38)).toBe(noteFitRows(text, 30, NOTE_FIT_SCREEN_CELL_PX));
    expect(noteFitRows(text, 30, 38, true)).toBeLessThanOrEqual(noteFitRows(text, 30, 38));
    expect(noteFitRows(text, 30, 20)).toBeGreaterThan(noteFitRows(text, 30, NOTE_FIT_SCREEN_CELL_PX));
    expect(NOTE_FIT_SCREEN_CELL_PX).toBeCloseTo((1280 - 64 - 17) / 48);
    expect(noteFitRows(text, 12, 30, true, 1.25)).toBeGreaterThan(noteFitRows(text, 12, 30, true, 1));
  });
});
