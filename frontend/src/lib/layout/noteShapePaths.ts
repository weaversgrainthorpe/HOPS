/**
 * Note shapes (Task 108): the drawing of each note look, as static SVG path data sized to the note's real
 * box (measured by the canvas's one ResizeObserver, as folder shapes are), so nothing ever stretches: every
 * decoration — a bubble's tail, a thought's trailing circles, a sticky note's fold, the pin, the tape — is
 * sized from the box's SHORTER side, so it keeps its proportions on a square note and on a wide one.
 *
 * Pure: NoteShape.svelte draws these parts; noteFit.noteFitRows uses the same `inset` to work out how tall a
 * wide note must be for its text, so the drawing and the height never disagree. No images, no filters, no
 * animation (works offline and on a Pi Zero). Plain draws nothing here: it is the tile's own surface.
 */
import { TICK_BADGE_END_PX } from '$lib/editor/handleFit';
import type { NoteShape } from '$lib/types/layout';
import { noteShapeOf, noteTapeOf } from './geometry';
import { PIN_LENGTH, PIN_TILT_DEG } from './notePins';

export interface NoteBox {
  widthPx: number;
  heightPx: number;
}

/** Room a shape's decoration takes from each side of the box: the text keeps inside what is left. */
export interface NoteInset {
  top: number;
  right: number;
  bottom: number;
  left: number;
}

export interface NoteParts {
  shape: NoteShape;
  /** The paper (or bubble) outline, filled with the note's colour at its opacity and edged. Empty for Plain. */
  paper: string;
  /** A soft shadow under the paper (Sticky note), drawn first. */
  shadow?: string;
  /** A Thought bubble's two small trailing circles, in the paper's colour and edge. */
  trail?: string;
  /** A Sticky note's folded-over corner (a darker shade over the paper). */
  fold?: string;
  /**
   * A Pinned note's pin (Task 111): where its needle goes into the note (x, y px), how big it is (`scale` px
   * per unit of its own frame, notePins.pinPieces), how far it leans (`angle`, degrees) and its soft shadow
   * on the note (an ellipse: centre, radii and turn, px and degrees). NotePin draws it.
   */
  pin?: { x: number; y: number; scale: number; angle: number; shadow: { cx: number; cy: number; rx: number; ry: number; angle: number } };
  /** A Taped note's see-through tape: one strip across the top, or a short strip across each corner (Task 111). */
  tape?: string[];
  /** Each strip's rectangle (before its torn ends), px: for checking it stays clear of the text. */
  tapeQuads?: Pt[][];
  /** An Index card's red margin line and faint ruled lines (each a path of horizontal lines). */
  margin?: string;
  rules?: string;
  /** Where the text may go: the room the decoration takes from each side. */
  inset: NoteInset;
}

/** The paper colour a shape has when the note has no colour of its own (null: the theme's tile colour). */
export const NOTE_DEFAULT_PAPER: Partial<Record<NoteShape, string>> = {
  sticky: '#fde68a',
  'index-card': '#ffffff'
};

/** The paper colour a note in `shape` is drawn on: its own colour, else the shape's default (or none: the theme's). */
export function notePaperColour(shape: unknown, color: string | undefined): string | undefined {
  if (color) return color;
  return NOTE_DEFAULT_PAPER[noteShapeOf(shape)];
}

const clamp = (lo: number, v: number, hi: number) => Math.min(hi, Math.max(lo, v));
const r2 = (v: number) => Math.round(v * 100) / 100;
const fin = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) && v > 0 ? v : 0);
const NONE: NoteInset = { top: 0, right: 0, bottom: 0, left: 0 };

/** A rounded rectangle path from (x0, y0) to (x1, y1), corner radius r. */
function roundRect(x0: number, y0: number, x1: number, y1: number, r: number): string {
  const rr = Math.max(0, Math.min(r, (x1 - x0) / 2, (y1 - y0) / 2));
  return (
    `M${r2(x0 + rr)},${r2(y0)}H${r2(x1 - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(x1)},${r2(y0 + rr)}` +
    `V${r2(y1 - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(x1 - rr)},${r2(y1)}` +
    `H${r2(x0 + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(x0)},${r2(y1 - rr)}` +
    `V${r2(y0 + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(x0 + rr)},${r2(y0)}Z`
  );
}

function circle(cx: number, cy: number, r: number): string {
  return `M${r2(cx - r)},${r2(cy)}a${r2(r)},${r2(r)} 0 1 0 ${r2(2 * r)},0a${r2(r)},${r2(r)} 0 1 0 ${r2(-2 * r)},0Z`;
}

/** The edge line sits half a pixel in, so a 1 px edge is never cut at the box's side. */
const E = 0.5;

/** A note's look beyond its shape (Task 111): where a Taped note's tape goes (the pin never changes the room). */
export interface NoteLookOptions {
  tape?: unknown;
}

/** A corner of a strip of tape (its outline before the torn ends), px. */
export type Pt = [number, number];

/**
 * A strip of tape `len` × `th` px centred at (cx, cy), turned `deg` degrees, its two short ends lightly torn
 * (a small zig-zag, cut only inwards, so the strip never reaches past its rectangle `quad`).
 */
function strip(cx: number, cy: number, len: number, th: number, deg: number): { d: string; quad: Pt[]; minY: number; maxY: number } {
  const a = (deg * Math.PI) / 180;
  const ux = Math.cos(a), uy = Math.sin(a), nx = -uy, ny = ux;
  const at = (s: number, t: number): Pt => [cx + ux * s + nx * t, cy + uy * s + ny * t];
  const quad = [at(-len / 2, -th / 2), at(len / 2, -th / 2), at(len / 2, th / 2), at(-len / 2, th / 2)];
  // The torn ends: TEETH points across each short end, every other one cut in by `cut`.
  const TEETH = 5, cut = Math.min(0.09 * th, 0.06 * len);
  const end = (sign: 1 | -1, from: number, to: number): Pt[] => {
    const out: Pt[] = [];
    for (let i = 1; i < TEETH; i++) {
      const t = from + ((to - from) * i) / TEETH;
      out.push(at(sign * (len / 2 - (i % 2 ? cut : 0)), t));
    }
    return out;
  };
  const pts = [quad[0], quad[1], ...end(1, -th / 2, th / 2), quad[2], quad[3], ...end(-1, th / 2, -th / 2)];
  return {
    d: `M${pts.map(([x, y]) => `${r2(x)},${r2(y)}`).join('L')}Z`,
    quad,
    minY: Math.min(...quad.map((p) => p[1])),
    maxY: Math.max(...quad.map((p) => p[1]))
  };
}

/**
 * THE drawing of a note in `shape` in a box of `box` px. Every size comes from the shorter side `m`, clamped
 * to a readable range, so a decoration keeps its proportions at every note size, wide ones included.
 */
export function noteShapeParts(shape: unknown, box: NoteBox, look: NoteLookOptions = {}): NoteParts {
  const s = noteShapeOf(shape);
  const W = fin(box.widthPx);
  const H = fin(box.heightPx);
  const m = Math.min(W, H);
  if (s === 'plain' || W === 0 || H === 0) return { shape: s, paper: '', inset: NONE };
  switch (s) {
    case 'speech': {
      // A rounded box with a tail at the bottom-left.
      const r = clamp(4, 0.1 * m, 14);
      const t = clamp(8, 0.16 * m, 30);
      const bb = H - t;
      const a = r + clamp(4, 0.1 * m, 24);
      const bw = clamp(10, 0.22 * m, 40);
      const b = a + bw;
      const tip = Math.max(E + 1, a - 0.35 * bw);
      const rr = Math.min(r, (W - 2 * E) / 2, (bb - E) / 2);
      const paper =
        `M${r2(E + rr)},${E}H${r2(W - E - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(W - E)},${r2(E + rr)}` +
        `V${r2(bb - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(W - E - rr)},${r2(bb)}` +
        `H${r2(b)}L${r2(tip)},${r2(H - E)}L${r2(a)},${r2(bb)}` +
        `H${r2(E + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${E},${r2(bb - rr)}V${r2(E + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(E + rr)},${E}Z`;
      return { shape: s, paper, inset: { top: 0, right: 0, bottom: t, left: 0 } };
    }
    case 'thought': {
      // A cloud edge (bumps along a rounded box) with two small trailing circles below its bottom-left.
      const tc = clamp(10, 0.2 * m, 34);
      const hb = H - tc;
      const b = clamp(4, 0.08 * m, 14);
      const x0 = b, y0 = b, x1 = W - b, y1 = hb - b;
      const pts: [number, number][] = [];
      const edge = (ax: number, ay: number, bx: number, by: number) => {
        const len = Math.hypot(bx - ax, by - ay);
        const n = Math.max(1, Math.round(len / (2.2 * b)));
        for (let i = 0; i < n; i++) pts.push([ax + ((bx - ax) * i) / n, ay + ((by - ay) * i) / n]);
      };
      // Clockwise (y down): along the top, down the right, back along the bottom, up the left.
      edge(x0, y0, x1, y0);
      edge(x1, y0, x1, y1);
      edge(x1, y1, x0, y1);
      edge(x0, y1, x0, y0);
      let paper = `M${r2(pts[0][0])},${r2(pts[0][1])}`;
      for (let i = 0; i < pts.length; i++) {
        const [ax, ay] = pts[i];
        const [bx, by] = pts[(i + 1) % pts.length];
        const rr = 0.6 * Math.hypot(bx - ax, by - ay);
        paper += `A${r2(rr)},${r2(rr)} 0 0 1 ${r2(bx)},${r2(by)}`;
      }
      paper += 'Z';
      const r1 = tc * 0.3, rS = tc * 0.17;
      const trail = circle(b + 0.18 * m, hb + tc * 0.38, r1) + circle(Math.max(rS + E, b * 0.5 + 0.06 * m), hb + tc * 0.78, rS);
      return { shape: s, paper, trail, inset: { top: b, right: b, bottom: b + tc, left: b } };
    }
    case 'sticky': {
      // Square paper with a folded-over bottom-right corner and a slight shadow under it.
      const sh = clamp(2, 0.025 * m, 6);
      const f = clamp(8, 0.16 * m, 40);
      const ph = H - sh;
      const paper = `M${E},${E}H${r2(W - E)}V${r2(ph - f)}L${r2(W - f)},${r2(ph - E)}H${E}Z`;
      const shadow = `M${r2(E + sh)},${r2(E + sh)}H${r2(W - E)}V${r2(H - f)}L${r2(W - f + sh * 0.5)},${r2(H - E)}H${r2(E + sh)}Z`;
      const fold = `M${r2(W - E)},${r2(ph - f)}L${r2(W - f)},${r2(ph - f)}L${r2(W - f)},${r2(ph - E)}Z`;
      return { shape: s, paper, shadow, fold, inset: { top: 0, right: 0, bottom: sh + f * 0.5, left: 0 } };
    }
    case 'pinned': {
      // Paper with a pin pushed into it near the top centre, leaning to the right (Task 111): the pin is
      // L px long, its needle's point at (px, py); its head reaches about L above that.
      const L = clamp(20, 0.17 * m, 42);
      const a = (PIN_TILT_DEG * Math.PI) / 180;
      const py = Math.round(L * 0.98) + 1;
      // Clear of the tick box on the note's top-left corner in edit mode (Task 120): on a narrow note (under about
      // 70 px) the pin goes a little right of the centre, the same in view and edit mode.
      const px = Math.max(W / 2 - L * Math.sin(a) * 0.5, TICK_BADGE_END_PX + 2 + 0.4 * L);
      const top = Math.round(L * 0.42);
      const paper = roundRect(E, top, W - E, H - E, 3);
      const pin = {
        x: r2(px), y: r2(py), scale: r2(L / PIN_LENGTH), angle: PIN_TILT_DEG,
        // The soft shadow falls down and to the right of the pin, on the note.
        shadow: { cx: r2(px + L * 0.52), cy: r2(py - L * 0.2), rx: r2(L * 0.46), ry: r2(L * 0.17), angle: -28 }
      };
      return { shape: s, paper, pin, inset: { top: py + 2, right: 0, bottom: 0, left: 0 } };
    }
    case 'taped': {
      // Paper held by see-through tape: one strip across the top, a little tilted (Top, the default), or a
      // short strip angled across each top corner (Top corners) or each of the four corners (All corners).
      // Each strip has lightly torn ends; NoteShape draws it see-through with a faint sheen and shadow.
      const where = noteTapeOf(look.tape);
      if (where === 'top') {
        const th = clamp(8, 0.13 * m, 24);
        const tw = Math.min(W - 8, 3.4 * th);
        const paper = roundRect(E, th * 0.45, W - E, H - E, 2);
        // Tilted by about 2.5 degrees: the left end a little lower than the right.
        const dy = tw * 0.044;
        const t = strip(W / 2, th * 0.55 + dy / 2, tw, th * 0.9, -2.5);
        return { shape: s, paper, tape: [t.d], tapeQuads: [t.quad], inset: { top: th + dy, right: 0, bottom: 0, left: 0 } };
      }
      // Corner strips, about three times as long as they are wide, each crossing its corner at about 45
      // degrees a little in from it (the paper's corner shows beyond), the whole strip inside the box.
      const th = clamp(8, 0.11 * m, 20);
      const len = 2 * th, sth = len / 3;
      const p = r2(0.3 * th);
      const e = 0.67 * th; // the strip's middle, in from the paper's corner along each side
      const bottom = where === 'corners';
      const paper = roundRect(p, p, W - p, bottom ? H - p : H - E, 2);
      const strips = [strip(p + e, p + e, len, sth, -45), strip(W - p - e, p + e, len, sth, 45)];
      if (bottom) strips.push(strip(p + e, H - p - e, len, sth, 45), strip(W - p - e, H - p - e, len, sth, -45));
      // The text keeps clear of the top strips where it starts (its own padding takes it in from the side):
      // NotePinTape.test checks the text's box never meets a top strip, square and wide. The bottom strips are
      // small diagonal pieces in the two bottom corners, so the text may run between them: All corners keeps
      // only a small extra room at the bottom (never a band as deep as the top's), and the strips lie under the
      // text, which stays readable through the tape.
      const room = 1.45 * th;
      return {
        shape: s, paper, tape: strips.map((t) => t.d), tapeQuads: strips.map((t) => t.quad),
        inset: { top: room, right: p, bottom: bottom ? 0.25 * th : 0, left: p }
      };
    }
    case 'index-card': {
      // A white card with a red margin line near the top and faint ruled lines below it (noteRules).
      const paper = roundRect(E, E, W - E, H - E, 2);
      return { shape: s, paper, inset: NONE };
    }
  }
  return { shape: s, paper: '', inset: NONE };
}

/**
 * An Index card's lines in a box `box` px: the red margin line `headPx` from the top (just under the
 * heading) and faint ruled lines every `linePx`, the first `firstPx` from the top (under the body's first
 * line), to the bottom. Each is one path of horizontal lines.
 */
export function noteRules(box: NoteBox, headPx: number, linePx: number, firstPx?: number): { margin: string; rules: string } {
  const W = fin(box.widthPx), H = fin(box.heightPx);
  const y0 = Math.round(clamp(2, headPx, Math.max(2, H - 2))) + 0.5;
  const margin = W > 0 && H > 0 ? `M0,${y0}H${r2(W)}` : '';
  let rules = '';
  const step = Math.max(6, fin(linePx));
  const first = Number.isFinite(firstPx) && (firstPx as number) > y0 ? (firstPx as number) : y0 - 0.5 + step;
  for (let k = 0; first + k * step < H - 2; k++) rules += `M0,${Math.round(first + k * step) + 0.5}H${r2(W)}`;
  return { margin, rules };
}
