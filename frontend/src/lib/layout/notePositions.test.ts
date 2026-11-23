import { describe, it, expect } from 'vitest';
// Task 139: where a Speech bubble's tail and a Thought bubble's bubbles sit, where a Pinned note's pin goes and its
// droop, and which corner of a Sticky note is folded. The defaults are today's drawing exactly (the snapshot below was
// taken from these defaults after checking them equal, byte for byte, to the drawing before Task 139).
import { NOTE_FOLDS, NOTE_PIN_ATS, NOTE_PINS, NOTE_SHAPES, NOTE_TAILS, noteFoldOf, notePinAtOf, noteTailOf } from './geometry';
import { NOTE_DROOP_DEG, NOTE_DROOP_MIN_SCALE, NOTE_DROOP_OVERHANG_PX, NOTE_PAPER_RADIUS_PX, mirrorPath, noteDroop, noteShapeParts, type Pt } from './noteShapePaths';
import { pinReach } from './notePins';
import { cornerHandleFit, tickBadgeEnd } from '$lib/editor/handleFit';

const BOXES = [
  ...[40, 64, 76, 100, 116, 154, 200, 309].map((s) => ({ widthPx: s, heightPx: s })),
  { widthPx: 600, heightPx: 76 },
  { widthPx: 1824, heightPx: 114 },
  { widthPx: 400, heightPx: 60 }
];

/** Every end point a path names (M, L, H, V and A absolute; a relative), in order. */
function points(d: string): Pt[] {
  const toks = d.match(/[MLHVAZmlhvaz]|-?\d*\.?\d+(?:e[-+]?\d+)?/g) ?? [];
  const out: Pt[] = [];
  let x = 0, y = 0, cmd = '', i = 0;
  const n = () => Number(toks[i++]);
  while (i < toks.length) {
    if (/^[A-Za-z]$/.test(toks[i])) {
      cmd = toks[i++];
      continue;
    }
    if (cmd === 'M' || cmd === 'L') [x, y] = [n(), n()];
    else if (cmd === 'H') x = n();
    else if (cmd === 'V') y = n();
    else if (cmd === 'A') { i += 5; [x, y] = [n(), n()]; }
    else if (cmd === 'a') { i += 5; const dx = n(), dy = n(); x += dx; y += dy; }
    out.push([x, y]);
  }
  return out;
}
/** Whether `b` is `a` mirrored left to right in a box W wide: every point at W - x, each to a hundredth. */
function isMirror(a: string, b: string, W: number): boolean {
  const pa = points(a), pb = points(b);
  return pa.length === pb.length && pa.every(([x, y], k) => Math.abs(W - x - pb[k][0]) <= 0.011 && Math.abs(y - pb[k][1]) <= 0.011);
}
/** The centres of a Thought bubble's two trailing circles (each drawn as two half arcs from its leftmost or rightmost point). */
function circleCentres(d: string): Pt[] {
  return d.split('Z').filter(Boolean).map((c) => {
    const [start, half] = points(c);
    return [(start[0] + half[0]) / 2, start[1]];
  });
}

describe('Task 139: the lists, the defaults and the server twins', () => {
  it('each list has its default first, the same strings as configdoc (note_pin_tape_test.go)', () => {
    expect(NOTE_TAILS.join(' ')).toBe('left centre right');
    expect(NOTE_PIN_ATS.join(' ')).toBe('centre left right');
    expect(NOTE_FOLDS.join(' ')).toBe('right left');
  });
  it('a missing or unknown value is the default', () => {
    for (const v of [undefined, '', 'center', 'Right', 3, null]) {
      expect(noteTailOf(v)).toBe('left');
      expect(notePinAtOf(v)).toBe('centre');
      expect(noteFoldOf(v)).toBe('right');
    }
  });
  it('the defaults draw exactly what no choice draws', () => {
    for (const shape of NOTE_SHAPES) {
      for (const box of BOXES) {
        expect(noteShapeParts(shape, box, { tail: 'left', pinAt: 'centre', fold: 'right' })).toEqual(noteShapeParts(shape, box));
      }
    }
  });
  it("today's drawing, unchanged", () => {
    const box = { widthPx: 154, heightPx: 154 };
    const wide = { widthPx: 600, heightPx: 76 };
    for (const shape of ['speech', 'thought', 'sticky', 'pinned'] as const) {
      expect(noteShapeParts(shape, box)).toMatchSnapshot(`${shape} square`);
      expect(noteShapeParts(shape, wide)).toMatchSnapshot(`${shape} wide`);
    }
  });
  it('a choice for one shape changes no other shape', () => {
    for (const shape of NOTE_SHAPES) {
      for (const box of BOXES) {
        const base = noteShapeParts(shape, box);
        if (shape !== 'speech' && shape !== 'thought') expect(noteShapeParts(shape, box, { tail: 'right' })).toEqual(base);
        if (shape !== 'pinned') expect(noteShapeParts(shape, box, { pinAt: 'left' })).toEqual(base);
        if (shape !== 'sticky') expect(noteShapeParts(shape, box, { fold: 'left' })).toEqual(base);
      }
    }
  });
  it('mirrorPath twice is the path itself', () => {
    for (const shape of ['speech', 'thought', 'sticky'] as const) {
      const p = noteShapeParts(shape, { widthPx: 154, heightPx: 120 });
      expect(mirrorPath(mirrorPath(p.paper, 154), 154)).toBe(p.paper);
    }
  });
});

describe('Task 139: a Speech bubble\'s tail', () => {
  /** The tail's tip: the paper's lowest point. */
  const tip = (d: string) => points(d).reduce((a, b) => (b[1] > a[1] ? b : a));
  it('Right mirrors Left exactly; the text room is the same', () => {
    for (const box of BOXES) {
      const l = noteShapeParts('speech', box), r = noteShapeParts('speech', box, { tail: 'right' });
      expect(isMirror(l.paper, r.paper, box.widthPx), `${box.widthPx}x${box.heightPx}`).toBe(true);
      expect(r.inset).toEqual(l.inset);
      expect(tip(l.paper)[0]).toBeLessThan(box.widthPx / 4);
      expect(tip(r.paper)[0]).toBeGreaterThan((3 * box.widthPx) / 4);
    }
  });
  it('Centre puts the tail under the middle, pointing down', () => {
    for (const box of BOXES) {
      const c = noteShapeParts('speech', box, { tail: 'centre' });
      const t = tip(c.paper);
      expect(Math.abs(t[0] - box.widthPx / 2)).toBeLessThan(0.12 * Math.min(box.widthPx, box.heightPx));
      expect(t[1]).toBeCloseTo(box.heightPx - 0.5, 2);
      expect(c.inset).toEqual(noteShapeParts('speech', box).inset);
    }
  });
});

describe('Task 139: a Thought bubble\'s bubbles', () => {
  it('Right mirrors Left exactly; Centre puts them under the middle', () => {
    for (const box of BOXES) {
      const W = box.widthPx;
      const l = noteShapeParts('thought', box), r = noteShapeParts('thought', box, { tail: 'right' });
      const c = noteShapeParts('thought', box, { tail: 'centre' });
      expect(r.paper).toBe(l.paper);
      expect(isMirror(l.trail!, r.trail!, W)).toBe(true);
      const [lb, ls] = circleCentres(l.trail!), [rb, rs] = circleCentres(r.trail!), [cb, cs] = circleCentres(c.trail!);
      expect(lb[0]).toBeLessThan(W / 2);
      expect(rb[0]).toBeCloseTo(W - lb[0], 1);
      expect(rs[0]).toBeCloseTo(W - ls[0], 1);
      expect(cb[0]).toBeCloseTo(W / 2, 1);
      // The small one trails off from the big one as it does from the corner; both below the cloud.
      expect(cb[0] - cs[0]).toBeCloseTo(lb[0] - ls[0], 1);
      expect(cb[1]).toBeCloseTo(lb[1], 2);
      expect(c.inset).toEqual(l.inset);
    }
  });
});

describe('Task 139: a Sticky note\'s fold', () => {
  it('Left mirrors the fold, its shadow and the paper exactly, keeping the Rounded corner on the other three', () => {
    for (const box of BOXES) {
      const W = box.widthPx;
      const r = noteShapeParts('sticky', box), l = noteShapeParts('sticky', box, { fold: 'left' });
      expect(isMirror(r.paper, l.paper, W)).toBe(true);
      expect(isMirror(r.shadow!, l.shadow!, W)).toBe(true);
      expect(isMirror(r.fold!, l.fold!, W)).toBe(true);
      expect(l.inset).toEqual(r.inset);
      expect(Math.max(...points(l.fold!).map(([x]) => x))).toBeLessThan(W / 2);
      // Three corner arcs, each the paper's Rounded corner (the 1 px line's middle, half a px in).
      const arcs = [...l.paper.matchAll(/A([\d.]+),/g)].map((m) => Number(m[1]));
      expect(arcs).toHaveLength(3);
      if (Math.min(W, box.heightPx) >= 100) for (const a of arcs) expect(a).toBe(NOTE_PAPER_RADIUS_PX - 0.5);
    }
  });
});

describe('Task 139: a Pinned note\'s pin position', () => {
  it('Left is just right of the tick box; Right just left of the edit handle; Centre between; all clear of both', () => {
    for (const box of BOXES) {
      const W = box.widthPx, H = box.heightPx;
      const h = cornerHandleFit(W, H);
      for (const kind of NOTE_PINS) {
        const at = (pinAt: string) => noteShapeParts('pinned', box, { pin: kind, pinAt }).pin!;
        const l = at('left'), c = at('centre'), r = at('right');
        const reach = pinReach(kind);
        for (const p of [l, c, r]) {
          expect(p.x + reach.left * p.scale, `${kind} ${W}`).toBeGreaterThan(tickBadgeEnd(W, H));
          expect(p.angle).toBe(c.angle);
          expect(p.y).toBe(c.y);
          expect(p.scale).toBe(c.scale);
          // The shadow goes with the pin, as before.
          expect(p.shadow.cx - p.x).toBeCloseTo(c.shadow.cx - c.x, 1);
        }
        if (Math.min(W, H) >= 80) {
          for (const p of [l, c, r]) expect(p.x + reach.right * p.scale, `${kind} ${W}`).toBeLessThan(W - h.rightPx - h.sizePx);
          expect(l.x).toBeLessThanOrEqual(c.x);
          expect(r.x).toBeGreaterThanOrEqual(c.x);
          // Near the corners: Left within a pin's length of the tick box, Right of the handle.
          expect(l.x - tickBadgeEnd(W, H)).toBeLessThan(0.5 * c.scale * 18 + 3);
          expect(W - h.rightPx - h.sizePx - (r.x + reach.right * r.scale)).toBeLessThan(3);
        }
        if (W >= 200) {
          expect(l.x).toBeLessThan(W / 3);
          expect(r.x).toBeGreaterThan(W / 2);
        }
      }
    }
  });
  it("the dialog's small previews (no tick box or pencil there): Left, Centre and Right differ; Centre is as before", () => {
    const box = { widthPx: 72, heightPx: 56 };
    const at = (pinAt: string) => noteShapeParts('pinned', box, { pinAt, clearOfHandles: false, room: 6 }).pin!.x;
    expect(at('centre')).toBe(noteShapeParts('pinned', box, { room: 6 }).pin!.x);
    expect(at('left')).toBeLessThan(at('centre') - 10);
    expect(at('right')).toBeGreaterThan(at('centre') + 10);
    // Inside the note.
    const p = noteShapeParts('pinned', box, { pinAt: 'right', clearOfHandles: false }).pin!;
    expect(p.x + pinReach('push').right * p.scale).toBeLessThanOrEqual(72);
  });
  it('the text room is the same wherever the pin goes', () => {
    for (const box of BOXES) {
      for (const pinAt of NOTE_PIN_ATS) expect(noteShapeParts('pinned', box, { pinAt }).inset).toEqual(noteShapeParts('pinned', box).inset);
    }
  });
});

describe('Task 139: a drooping Pinned note', () => {
  const box = { widthPx: 154, heightPx: 154 };
  it('droops only in view mode, only when Pinned with the pin at the Left or Right and Droop on', () => {
    for (const shape of NOTE_SHAPES) {
      for (const pinAt of NOTE_PIN_ATS) {
        for (const droop of [true, false, undefined, 'true', 1]) {
          for (const editing of [false, true]) {
            const d = noteDroop(shape, box, { pinAt, droop }, editing);
            const want = shape === 'pinned' && pinAt !== 'centre' && droop === true && !editing;
            expect(d !== null, `${shape} ${pinAt} ${String(droop)} ${editing}`).toBe(want);
          }
        }
      }
    }
  });
  it('a Left pin turns it clockwise about the pin, a Right pin anticlockwise, about 3 degrees', () => {
    const l = noteDroop('pinned', box, { pinAt: 'left', droop: true }, false)!;
    const r = noteDroop('pinned', box, { pinAt: 'right', droop: true }, false)!;
    expect(l.angle).toBe(NOTE_DROOP_DEG);
    expect(r.angle).toBe(-NOTE_DROOP_DEG);
    expect(l.transform).toMatch(/rotate\(3deg\)/);
    expect(r.transform).toMatch(/rotate\(-3deg\)/);
    expect(l.pivot.x).toBe(noteShapeParts('pinned', box, { pinAt: 'left', room: 0 }).pin!.x);
  });
  /** The note's corners under the droop's transform (transform-origin 0 0). */
  function cornersOf(t: string, W: number, H: number): Pt[] {
    const m = t.match(/translate\((-?[\d.]+)px, (-?[\d.]+)px\) rotate\((-?[\d.]+)deg\) scale\(([\d.]+)\)/)!;
    const [tx, ty, deg, s] = m.slice(1).map(Number);
    const a = (deg * Math.PI) / 180;
    return ([[0, 0], [W, 0], [0, H], [W, H]] as Pt[]).map(([x, y]) => [tx + s * (Math.cos(a) * x - Math.sin(a) * y), ty + s * (Math.sin(a) * x + Math.cos(a) * y)]);
  }
  it('its corners stay within its sides and top and reach at most a few px below it; a wide note turns less', () => {
    for (const b of BOXES) {
      for (const pinAt of ['left', 'right']) {
        const d = noteDroop('pinned', b, { pinAt, droop: true }, false)!;
        expect(d.scale).toBeGreaterThanOrEqual(NOTE_DROOP_MIN_SCALE - 0.001);
        expect(Math.abs(d.angle)).toBeGreaterThan(0);
        expect(Math.abs(d.angle)).toBeLessThanOrEqual(NOTE_DROOP_DEG);
        const o = NOTE_DROOP_OVERHANG_PX + 0.01;
        for (const [x, y] of cornersOf(d.transform, b.widthPx, b.heightPx)) {
          expect(x).toBeGreaterThanOrEqual(-0.01);
          expect(x).toBeLessThanOrEqual(b.widthPx + 0.01);
          expect(y).toBeGreaterThanOrEqual(-0.01);
          expect(y).toBeLessThanOrEqual(b.heightPx + o);
        }
        // The pin's side stays up; the far side falls.
        const [tl, tr] = cornersOf(d.transform, b.widthPx, b.heightPx);
        if (pinAt === 'left') expect(tr[1]).toBeGreaterThan(tl[1]);
        else expect(tl[1]).toBeGreaterThan(tr[1]);
      }
    }
    expect(Math.abs(noteDroop('pinned', { widthPx: 1824, heightPx: 114 }, { pinAt: 'left', droop: true }, false)!.angle)).toBeLessThan(NOTE_DROOP_DEG);
  });
});
