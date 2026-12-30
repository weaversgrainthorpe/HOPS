// Task 132: a note's drawn box starts at the top of its tile (so the tick box and the edit handle sit on its corners),
// and a pin or tape lies across that top edge, part on the box and part above it, never further above than the tick
// box reaches (NOTE_OVERHANG_PX), and only as far as the room above allows. The note's heading starts below the pin
// or tape wherever it sits, by one rule worked out with no room above, so the text never moves.
import { describe, it, expect } from 'vitest';
import { NOTE_SHAPES, NOTE_PINS, NOTE_TAPES } from './geometry';
import { NOTE_OVERHANG_PX, NOTE_TOP_GAP_PX, noteReachesAbove, noteShapeParts, type Pt } from './noteShapePaths';
import { pinReach, PIN_LENGTH } from './notePins';
import { cornerHandleFit, tickBadgeEnd } from '#lib/editor/handleFit.ts';

/** The box's top inset as a plain note has it: its own surface, at the tile's top edge (the edge line half a px in). */
const TOP = 0.5;

const pairs = (d: string): Pt[] => [...d.matchAll(/(-?[\d.]+),(-?[\d.]+)/g)].map((m) => [Number(m[1]), Number(m[2])]);

/** The top of a paper outline: its highest point, the bulge of a Thought bubble's top bumps counted. */
function paperTop(shape: string, d: string): number {
  const pts = pairs(d);
  const top = Math.min(...pts.map(([, y]) => y));
  if (shape !== 'thought') return top;
  // The cloud's top bumps: arcs of radius 0.6 × their chord between the points along its top line.
  const xs = [...new Set(pts.filter(([, y]) => Math.abs(y - top) < 0.02).map(([x]) => x))].sort((a, b) => a - b);
  const c = xs[1] - xs[0];
  return top - (0.6 * c - Math.sqrt(0.11) * c);
}

/** Square notes Tiny to Large (at 720 px to 1920 px windows) and wide ones. */
const BOXES = [
  ...[32, 40, 50, 64, 76, 100, 116, 154, 200, 232, 309].map((s) => ({ widthPx: s, heightPx: s })),
  { widthPx: 600, heightPx: 76 },
  { widthPx: 1824, heightPx: 114 },
  { widthPx: 400, heightPx: 60 }
];

describe('Task 132: the drawn box starts at the top of the tile', () => {
  for (const shape of NOTE_SHAPES.filter((s) => s !== 'plain')) {
    it(`${shape}: the paper's top is the tile's top inset, at every size, square and wide`, () => {
      for (const box of BOXES) {
        for (const look of [{}, ...NOTE_PINS.map((pin) => ({ pin })), ...NOTE_TAPES.map((tape) => ({ tape }))]) {
          const p = noteShapeParts(shape, box, look);
          expect(paperTop(shape, p.paper), `${shape} ${JSON.stringify(look)} at ${box.widthPx}×${box.heightPx}`).toBeCloseTo(TOP, 1);
          // (rounded to 0.01 px)
        }
      }
    });
  }
  it('a plain note draws nothing: it is the tile\'s own surface', () => {
    expect(noteShapeParts('plain', { widthPx: 100, heightPx: 100 })).toMatchObject({ paper: '', above: 0 });
  });
  it('only a Pinned or Taped note carries something across its top edge', () => {
    expect(NOTE_SHAPES.filter((s) => noteReachesAbove(s))).toEqual(['pinned', 'taped']);
    for (const s of NOTE_SHAPES.filter((x) => !noteReachesAbove(x))) expect(noteShapeParts(s, { widthPx: 100, heightPx: 100 }).above).toBe(0);
  });
  it('a note without a pin or tape keeps its text room (padding) of before', () => {
    const sq = { widthPx: 100, heightPx: 100 };
    expect(noteShapeParts('speech', sq).inset).toEqual({ top: 0, right: 0, bottom: 16, left: 0 });
    expect(noteShapeParts('thought', sq).inset).toEqual({ top: 8, right: 8, bottom: 28, left: 8 });
    expect(noteShapeParts('sticky', sq).inset).toEqual({ top: 0, right: 0, bottom: 10.5, left: 0 });
    expect(noteShapeParts('index-card', sq).inset).toEqual({ top: 0, right: 0, bottom: 0, left: 0 });
  });
});

describe('Task 132: the pin lies across the top edge; the heading starts below it', () => {
  for (const kind of NOTE_PINS) {
    it(`${kind}: its head is part on the box and part above it, no further than the tick box; the text is below it`, () => {
      for (const box of BOXES) {
        const at = (room?: number) => noteShapeParts('pinned', box, { pin: kind, room });
        const p = at();
        const pin = p.pin!;
        const r = pinReach(kind);
        const headTop = pin.y + r.top * pin.scale;
        const what = `${kind} at ${box.widthPx}×${box.heightPx}`;
        // Across the top edge: its head's top above it, its needle's point on the box.
        expect(headTop, what).toBeLessThan(0);
        expect(pin.y, what).toBeGreaterThan(TOP);
        // (Its place and size are rounded to 0.01 px: allow a tenth of a px.)
        expect(-headTop, what).toBeLessThanOrEqual(NOTE_OVERHANG_PX + 0.1);
        expect(NOTE_OVERHANG_PX).toBe(8);
        expect(Math.abs(p.above + headTop), what).toBeLessThan(0.1);
        // The heading starts below the needle's point, whatever the room above.
        for (const room of [0, 2, 5, NOTE_OVERHANG_PX, 50]) {
          const q = at(room);
          expect(q.inset, `${what}, room ${room}`).toEqual(p.inset);
          expect(q.inset.top, `${what}, room ${room}`).toBeGreaterThanOrEqual(q.pin!.y + NOTE_TOP_GAP_PX - 0.01);
          // Never above the room there is: with none, the head's top is on the box's edge.
          expect(-(q.pin!.y + r.top * q.pin!.scale), `${what}, room ${room}`).toBeLessThanOrEqual(Math.min(room, NOTE_OVERHANG_PX) + 0.1);
        }
        expect(Math.abs(at(0).pin!.y + r.top * at(0).pin!.scale), what).toBeLessThan(0.1);
      }
    });
  }
  it('the pin stays clear of the tick box (inside the top-left corner)', () => {
    for (const box of BOXES) {
      for (const kind of NOTE_PINS) {
        const pin = noteShapeParts('pinned', box, { pin: kind }).pin!;
        expect(pin.x + pinReach(kind).left * pin.scale, `${kind} at ${box.widthPx}`).toBeGreaterThan(tickBadgeEnd(box.widthPx, box.heightPx));
      }
    }
  });
  it('the pin stays clear of the edit handle (top right) on every note 80 px and wider (narrower: no room, the handle lies on it)', () => {
    // 80 px since Task 134 (70 before): the tick box now lies inside the corner, so the pin's room between them starts later.
    for (const box of BOXES.filter((b) => Math.min(b.widthPx, b.heightPx) >= 80)) {
      const h = cornerHandleFit(box.widthPx, box.heightPx);
      for (const kind of NOTE_PINS) {
        const pin = noteShapeParts('pinned', box, { pin: kind }).pin!;
        expect(pin.x + pinReach(kind).right * pin.scale, `${kind} at ${box.widthPx}`).toBeLessThan(box.widthPx - h.rightPx - h.sizePx);
      }
    }
  });
  it('the pin is the size it was: its length follows the note\'s shorter side', () => {
    expect(noteShapeParts('pinned', { widthPx: 100, heightPx: 100 }).pin!.scale).toBeCloseTo(20 / PIN_LENGTH, 2);
    expect(noteShapeParts('pinned', { widthPx: 309, heightPx: 309 }).pin!.scale).toBeCloseTo(42 / PIN_LENGTH, 2);
  });
});

describe('Task 132: tape lies across the top edge; the heading starts below it', () => {
  for (const tape of NOTE_TAPES) {
    it(`${tape}: its top strips cross the box's top edge, no further above than the tick box; the text is below them`, () => {
      for (const box of BOXES) {
        const at = (room?: number) => noteShapeParts('taped', box, { tape, room });
        const p = at();
        const top = p.tapeQuads!.slice(0, tape === 'top' ? 1 : 2);
        const what = `${tape} at ${box.widthPx}×${box.heightPx}`;
        for (const q of top) {
          const ys = q.map(([, y]) => y);
          expect(Math.min(...ys), what).toBeLessThan(0);
          expect(Math.max(...ys), what).toBeGreaterThan(TOP);
          expect(-Math.min(...ys), what).toBeLessThanOrEqual(NOTE_OVERHANG_PX + 0.01);
        }
        for (const room of [0, 3, NOTE_OVERHANG_PX, 50]) {
          const q = at(room);
          expect(q.inset, `${what}, room ${room}`).toEqual(p.inset);
          const ys = q.tapeQuads!.slice(0, top.length).flatMap((qq) => qq.map(([, y]) => y));
          // Never above the room there is (a corner strip with none sits a hair inside the box, as before).
          expect(-Math.min(...ys), `${what}, room ${room}`).toBeLessThanOrEqual(Math.min(room, NOTE_OVERHANG_PX) + 0.01);
          // Top tape spans the text's width: the heading starts below its lowest point. (Corner strips keep clear of
          // the text's box: NotePinTape.test's separating-axis check.)
          if (tape === 'top') expect(q.inset.top, `${what}, room ${room}`).toBeGreaterThanOrEqual(Math.max(...ys) + NOTE_TOP_GAP_PX - 0.05);
        }
      }
    });
  }
});
