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
import type { NoteShape } from '$lib/types/layout';
import { noteShapeOf } from './geometry';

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
  /** A Pinned note's push-pin: its shadow, its head and the shine on it. */
  pin?: { shadow: string; head: string; shine: string };
  /** A Taped note's strip of see-through tape. */
  tape?: string;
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

/**
 * THE drawing of a note in `shape` in a box of `box` px. Every size comes from the shorter side `m`, clamped
 * to a readable range, so a decoration keeps its proportions at every note size, wide ones included.
 */
export function noteShapeParts(shape: unknown, box: NoteBox): NoteParts {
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
      // Paper with a round push-pin at the top centre.
      const ph = clamp(5, 0.075 * m, 14);
      const cx = W / 2, cy = ph + 1;
      const paper = roundRect(E, ph, W - E, H - E, 3);
      const pin = {
        shadow: circle(cx + ph * 0.3, cy + ph * 0.45, ph * 0.85),
        head: circle(cx, cy, ph),
        shine: circle(cx - ph * 0.35, cy - ph * 0.35, ph * 0.3)
      };
      return { shape: s, paper, pin, inset: { top: 2 * ph + 2, right: 0, bottom: 0, left: 0 } };
    }
    case 'taped': {
      // Paper with a strip of see-through tape across the top, a little tilted.
      const th = clamp(8, 0.13 * m, 24);
      const tw = Math.min(W - 8, 3.4 * th);
      const paper = roundRect(E, th * 0.45, W - E, H - E, 2);
      const tx = (W - tw) / 2, ty = th * 0.1;
      // Tilted by about 2.5 degrees: the left end a little lower than the right.
      const dy = tw * 0.044;
      const tape =
        `M${r2(tx)},${r2(ty + dy)}L${r2(tx + tw)},${r2(ty)}L${r2(tx + tw)},${r2(ty + th * 0.9)}L${r2(tx)},${r2(ty + th * 0.9 + dy)}Z`;
      return { shape: s, paper, tape, inset: { top: th + dy, right: 0, bottom: 0, left: 0 } };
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
