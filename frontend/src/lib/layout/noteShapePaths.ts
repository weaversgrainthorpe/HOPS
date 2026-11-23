/**
 * Note shapes (Task 108): the drawing of each note look, as static SVG path data sized to the note's real
 * box (measured by the canvas's one ResizeObserver, as folder shapes are), so nothing ever stretches: every
 * decoration — a bubble's tail, a thought's trailing circles, a sticky note's fold, the pin, the tape — is
 * sized from the box's SHORTER side, so it keeps its proportions on a square note and on a wide one.
 *
 * Pure: NoteShape.svelte draws these parts; noteFit.noteFitRows uses the same `inset` to work out how tall a
 * wide note must be for its text, so the drawing and the height never disagree. No images, no filters, no
 * animation (works offline and on a Pi Zero). Rounded (`plain`) draws nothing here: it is the tile's own surface.
 */
import { cornerHandleFit, tickBadgeEnd } from '$lib/editor/handleFit';
import type { NoteShape } from '$lib/types/layout';
import { noteFoldOf, noteShapeOf, notePinAtOf, notePinOf, noteTailOf, noteTapeOf } from './geometry';
import { PIN_LENGTH, PIN_TILT_DEG, pinReach } from './notePins';

/**
 * The most a pin or tape reaches above its note's top edge (Task 132), px. (It was the tick box's overhang; since
 * Task 134 the tick box sits inside the note's corner, and this stays the 8 px it was.)
 */
export const NOTE_OVERHANG_PX = 8;
/** The gap between the lowest point of a pin or tape and the note's text (Task 132: the one top room rule), px. */
export const NOTE_TOP_GAP_PX = 2;

/** Whether a note in `shape` carries something across its top edge (a pin or tape) that reaches above the note. */
export function noteReachesAbove(shape: unknown): boolean {
  const s = noteShapeOf(shape);
  return s === 'pinned' || s === 'taped';
}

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
  /** The paper (or bubble) outline, filled with the note's colour at its opacity and edged. Empty for Rounded (`plain`). */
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
  /** How far the pin or tape reaches above the box's top edge, px (0 for every other shape). */
  above: number;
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
 * THE paper corner (Task 137, owner 2026-11-23: "tiles, folders all have rounded corners"): every paper note (Sticky,
 * Pinned, Taped with its tape anywhere, Index card) draws its paper with the Rounded look's corner, the same as a
 * Rounded folder or note. Twin of app.css --rounded-radius (a fixed 8px, at every text size), pinned by notePaperCorner.test.ts.
 * Speech and Thought bubbles are not paper and keep their own. The outer edge of the 1 px edge line has this radius
 * (as a CSS border-radius does), so the line itself, E in, is drawn at PAPER_LINE_R.
 */
export const NOTE_PAPER_RADIUS_PX = 8;
const PAPER_LINE_R = NOTE_PAPER_RADIUS_PX - E;

/** Whether a note in `shape` is paper, drawn with the Rounded corner (NOTE_PAPER_RADIUS_PX). */
export function notePaperRounded(shape: unknown): boolean {
  const s = noteShapeOf(shape);
  return s === 'sticky' || s === 'pinned' || s === 'taped' || s === 'index-card';
}

/**
 * A note's look beyond its shape: where a Taped note's tape goes and a Pinned note's pin (Task 111), and the room
 * free above the note (Task 132, px; missing: NOTE_OVERHANG_PX). The pin or tape reaches above the note by up to
 * that room; where a container or the tab's edge leaves less (a folder open in place's body), it sits lower on the
 * note, never cut off. The text's room never depends on it: it is worked out for a pin or tape with no room above.
 */
export interface NoteLookOptions {
  tape?: unknown;
  pin?: unknown;
  room?: number;
  /** Task 139: where a Speech bubble's tail or a Thought bubble's bubbles sit (missing: left). */
  tail?: unknown;
  /** Task 139: where a Pinned note's pin goes (missing: centre). */
  pinAt?: unknown;
  /** Task 139: which bottom corner of a Sticky note is folded (missing: right). */
  fold?: unknown;
  /**
   * Task 139: false where the note never has a tick box or a pencil (the dialog's small previews): a Left or Right pin
   * then sits near its corner, so the three positions differ even at a preview's size. Missing: true (every real note).
   */
  clearOfHandles?: boolean;
}

/**
 * A path mirrored left to right in a box `W` px wide (Task 139: a tail, a thought's bubbles or a fold on the other
 * side): every x becomes W - x, and each arc turns the other way. Takes the paths this file makes (M, L, H, V, A, Z and
 * a circle's relative a).
 */
export function mirrorPath(d: string, W: number): string {
  const toks = d.match(/[MLHVAZmlhvaz]|-?\d*\.?\d+(?:e[-+]?\d+)?/g) ?? [];
  let out = '';
  let cmd = '';
  let i = 0;
  const num = () => Number(toks[i++]);
  while (i < toks.length) {
    const t = toks[i];
    if (/^[A-Za-z]$/.test(t)) {
      cmd = t;
      i++;
      if (cmd === 'Z' || cmd === 'z') out += cmd;
      continue;
    }
    switch (cmd) {
      case 'M':
      case 'L': {
        const x = num(), y = num();
        out += `${cmd}${r2(W - x)},${r2(y)}`;
        break;
      }
      case 'H':
        out += `H${r2(W - num())}`;
        break;
      case 'V':
        out += `V${r2(num())}`;
        break;
      case 'A':
      case 'a': {
        const rx = num(), ry = num(), rot = num(), large = num(), sweep = num(), x = num(), y = num();
        const mx = cmd === 'A' ? W - x : -x;
        out += `${cmd}${r2(rx)},${r2(ry)} ${r2(-rot) || 0} ${large} ${1 - sweep} ${r2(mx)},${r2(y)}`;
        break;
      }
      default:
        throw new Error(`mirrorPath: unexpected ${cmd || t}`);
    }
  }
  return out;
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
  if (s === 'plain' || W === 0 || H === 0) return { shape: s, paper: '', inset: NONE, above: 0 };
  // Task 132: every shape's paper starts at the box's top edge (where a plain note's does), so the tick box and the
  // edit handle sit on its corners. A pin or tape lies across that edge, reaching up to `room` px above it.
  const room = clamp(0, typeof look.room === 'number' && Number.isFinite(look.room) ? look.room : NOTE_OVERHANG_PX, NOTE_OVERHANG_PX);
  switch (s) {
    case 'speech': {
      // A rounded box with a tail at the bottom-left (Task 139: or under the middle, or mirrored to the bottom-right).
      const tail = noteTailOf(look.tail);
      const r = clamp(4, 0.1 * m, 14);
      const t = clamp(8, 0.16 * m, 30);
      const bb = H - t;
      const bw = clamp(10, 0.22 * m, 40);
      // Under the middle the tail points down, leaning a little to the left as the corner one does.
      const a = tail === 'centre' ? W / 2 - bw / 2 : r + clamp(4, 0.1 * m, 24);
      const b = a + bw;
      const tip = tail === 'centre' ? a + 0.3 * bw : Math.max(E + 1, a - 0.35 * bw);
      const rr = Math.min(r, (W - 2 * E) / 2, (bb - E) / 2);
      const paper =
        `M${r2(E + rr)},${E}H${r2(W - E - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(W - E)},${r2(E + rr)}` +
        `V${r2(bb - rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(W - E - rr)},${r2(bb)}` +
        `H${r2(b)}L${r2(tip)},${r2(H - E)}L${r2(a)},${r2(bb)}` +
        `H${r2(E + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${E},${r2(bb - rr)}V${r2(E + rr)}A${r2(rr)},${r2(rr)} 0 0 1 ${r2(E + rr)},${E}Z`;
      return { shape: s, paper: tail === 'right' ? mirrorPath(paper, W) : paper, inset: { top: 0, right: 0, bottom: t, left: 0 }, above: 0 };
    }
    case 'thought': {
      // A cloud edge (bumps along a rounded box) with two small trailing circles below its bottom-left.
      const tc = clamp(10, 0.2 * m, 34);
      const hb = H - tc;
      const b = clamp(4, 0.08 * m, 14);
      // Each bump bulges out from its corner line by `bulge` (an arc of radius 0.6 × its chord bulges 0.268 of the
      // chord): the corner lines are set in by that, so the top bumps reach the box's top edge and the side bumps
      // its sides (Task 132), whatever the note's size.
      const bulge = (len: number) => {
        const n = Math.max(1, Math.round(len / (2.2 * b)));
        const c = len / n;
        return 0.6 * c - Math.sqrt(0.36 * c * c - 0.25 * c * c);
      };
      let x0 = b, y0 = b, x1 = W - b, y1 = hb - b;
      for (let pass = 0; pass < 2; pass++) {
        y0 = E + bulge(x1 - x0);
        x0 = E + bulge(y1 - y0);
        x1 = W - x0;
      }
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
      // Task 139: below the bottom-left (the default), under the middle, or mirrored below the bottom-right. Under the
      // middle the big one sits at the middle and the small one trails off to its left, as they do from the corner.
      const tail = noteTailOf(look.tail);
      const cx1 = b + 0.18 * m, cx2 = Math.max(rS + E, b * 0.5 + 0.06 * m);
      const shift = tail === 'centre' ? W / 2 - cx1 : 0;
      const left = circle(cx1 + shift, hb + tc * 0.38, r1) + circle(cx2 + shift, hb + tc * 0.78, rS);
      const trail = tail === 'right' ? mirrorPath(left, W) : left;
      return { shape: s, paper, trail, inset: { top: b, right: b, bottom: b + tc, left: b }, above: 0 };
    }
    case 'sticky': {
      // Paper with a folded-over bottom-right corner and a slight shadow under it. Task 137: its three other corners
      // are the Rounded corner (NOTE_PAPER_RADIUS_PX), and its shadow follows the same outline.
      const sh = clamp(2, 0.025 * m, 6);
      const f = clamp(8, 0.16 * m, 40);
      const ph = H - sh;
      const rr = Math.max(0, Math.min(PAPER_LINE_R, (W - 2 * E) / 2, (ph - 2 * E) / 2, ph - E - f - E, W - f - 2 * E));
      const arc = (x: number, y: number) => `A${r2(rr)},${r2(rr)} 0 0 1 ${r2(x)},${r2(y)}`;
      const paper =
        `M${E},${r2(E + rr)}${arc(E + rr, E)}H${r2(W - E - rr)}${arc(W - E, E + rr)}` +
        `V${r2(ph - f)}L${r2(W - f)},${r2(ph - E)}H${r2(E + rr)}${arc(E, ph - E - rr)}Z`;
      const s0 = E + sh;
      const shadow =
        `M${r2(s0)},${r2(s0 + rr)}${arc(s0 + rr, s0)}H${r2(W - E - rr)}${arc(W - E, s0 + rr)}` +
        `V${r2(H - f)}L${r2(W - f + sh * 0.5)},${r2(H - E)}H${r2(s0 + rr)}${arc(s0, H - E - rr)}Z`;
      const fold = `M${r2(W - E)},${r2(ph - f)}L${r2(W - f)},${r2(ph - f)}L${r2(W - f)},${r2(ph - E)}Z`;
      // Task 139: the bottom-left corner folded instead: the paper, its shadow and the fold mirrored.
      if (noteFoldOf(look.fold) === 'left') {
        return {
          shape: s, paper: mirrorPath(paper, W), shadow: mirrorPath(shadow, W), fold: mirrorPath(fold, W),
          inset: { top: 0, right: 0, bottom: sh + f * 0.5, left: 0 }, above: 0
        };
      }
      return { shape: s, paper, shadow, fold, inset: { top: 0, right: 0, bottom: sh + f * 0.5, left: 0 }, above: 0 };
    }
    case 'pinned': {
      // Paper with a pin pushed into it near the top centre, leaning to the right (Task 111): the pin is
      // L px long, its needle's point at (px, py). Task 132: the paper starts at the box's top edge and the pin's
      // head lies across that edge, reaching `over` px above it (less where there is less room above).
      const L = clamp(20, 0.17 * m, 42);
      const a = (PIN_TILT_DEG * Math.PI) / 180;
      const k = L / PIN_LENGTH;
      const reach = pinReach(notePinOf(look.pin));
      // With no room above, the head's top is on the box's top edge: the needle's point is then at py0.
      const py0 = -reach.top * k;
      const over = Math.min(room, 0.35 * L);
      const py = py0 - over;
      // Clear of the tick box inside the note's top-left corner in edit mode (Task 120, Task 134): on a narrow note
      // (under about 75 px) the pin goes a little right of the centre, the same in view and edit mode. Task 132: and, where there
      // is room between the two (notes about 80 px wide and up since Task 134), left of the edit handle on its top-right corner,
      // as the pin's head now lies across the top edge beside both. On a narrower note the handle lies on it.
      // (No radius passed: the paper's corner, NOTE_PAPER_RADIUS_PX, is under the badge's 12 px, where it never moves it.)
      const fromBadge = tickBadgeEnd(W, H) + 2 + 0.4 * L;
      const h = cornerHandleFit(W, H);
      const beforeHandle = W - h.rightPx - h.sizePx - 2 - reach.right * k;
      // Task 139: Centre (the default) is the rule above; Left is just right of the tick box's room, Right just left of
      // the edit handle. On a note too narrow for that, each keeps clear of the tick box as the centre rule does.
      const at = notePinAtOf(look.pinAt);
      const free = look.clearOfHandles === false;
      const px = at === 'left' ? (free ? 0.15 * W : fromBadge)
        : at === 'right' ? (free ? W - 4 - reach.right * k : Math.max(beforeHandle, fromBadge))
          : Math.max(Math.min(W / 2 - L * Math.sin(a) * 0.5, beforeHandle), fromBadge);
      const paper = roundRect(E, E, W - E, H - E, PAPER_LINE_R);
      const pin = {
        x: r2(px), y: r2(py), scale: r2(L / PIN_LENGTH), angle: PIN_TILT_DEG,
        // The soft shadow falls down and to the right of the pin, on the note.
        shadow: { cx: r2(px + L * 0.52), cy: r2(py - L * 0.2), rx: r2(L * 0.46), ry: r2(L * 0.17), angle: -28 }
      };
      // The text starts just below the needle's point where it is lowest (no room above): the same wherever the
      // note is, so its text never moves.
      return { shape: s, paper, pin, inset: { top: py0 + NOTE_TOP_GAP_PX, right: 0, bottom: 0, left: 0 }, above: r2(over) };
    }
    case 'taped': {
      // Paper held by see-through tape: one strip across the top, a little tilted (Top, the default), or a
      // short strip angled across each top corner (Top corners) or each of the four corners (All corners).
      // Each strip has lightly torn ends; NoteShape draws it see-through with a faint sheen and shadow.
      const where = noteTapeOf(look.tape);
      if (where === 'top') {
        const th = clamp(8, 0.13 * m, 24);
        const tw = Math.min(W - 8, 3.4 * th);
        const sth = th * 0.9;
        const paper = roundRect(E, E, W - E, H - E, PAPER_LINE_R);
        // Tilted by about 2.5 degrees: the left end a little lower than the right. Task 132: it lies across the
        // paper's top edge, up to half its width above it; with no room above, its top is on that edge.
        const deg = 2.5, ar = (deg * Math.PI) / 180;
        const hy = (tw / 2) * Math.sin(ar) + (sth / 2) * Math.cos(ar);
        const over = Math.min(room, sth / 2);
        const t = strip(W / 2, hy - over, tw, sth, -deg);
        return {
          shape: s, paper, tape: [t.d], tapeQuads: [t.quad],
          inset: { top: 2 * hy + NOTE_TOP_GAP_PX, right: 0, bottom: 0, left: 0 }, above: r2(over)
        };
      }
      // Corner strips, about three times as long as they are wide, each crossing its corner at about 45
      // degrees a little in from it (the paper's corner shows beyond), the whole strip inside the box.
      const th = clamp(8, 0.11 * m, 20);
      const len = 2 * th, sth = len / 3;
      const p = r2(0.3 * th);
      const e = 0.67 * th; // the strip's middle, in from the corner along each side (p + e from the box's edge)
      const bottom = where === 'corners';
      // Task 132: the paper fills the box (its corners where the tick box and the edit handle sit); the top strips
      // lie across its top edge, reaching up to half their height above it (less where there is less room). With
      // no room above they sit where they always did, so the text's room is worked out there.
      const paper = roundRect(E, E, W - E, H - E, PAPER_LINE_R);
      const hy = ((len + sth) / 2) * Math.SQRT1_2;
      const top0 = p + e - hy; // a top strip's top with no room above (a hair inside the box)
      const over = Math.min(room, hy);
      const lift = Math.max(0, top0 + over);
      const strips = [strip(p + e, p + e - lift, len, sth, -45), strip(W - p - e, p + e - lift, len, sth, 45)];
      if (bottom) strips.push(strip(p + e, H - p - e, len, sth, 45), strip(W - p - e, H - p - e, len, sth, -45));
      // The text keeps clear of the top strips where it starts (its own padding takes it in from the side):
      // NotePinTape.test checks the text's box never meets a top strip, square and wide. The bottom strips are
      // small diagonal pieces in the two bottom corners, so the text may run between them: All corners keeps
      // only a small extra room at the bottom (never a band as deep as the top's), and the strips lie under the
      // text, which stays readable through the tape.
      const textTop = 1.45 * th;
      return {
        shape: s, paper, tape: strips.map((t) => t.d), tapeQuads: strips.map((t) => t.quad),
        inset: { top: textTop, right: p, bottom: bottom ? 0.25 * th : 0, left: p }, above: r2(Math.max(0, lift - top0))
      };
    }
    case 'index-card': {
      // A white card with a red margin line near the top and faint ruled lines below it (noteRules).
      const paper = roundRect(E, E, W - E, H - E, PAPER_LINE_R);
      return { shape: s, paper, inset: NONE, above: 0 };
    }
  }
  return { shape: s, paper: '', inset: NONE, above: 0 };
}

/** How far a drooping note turns (Task 139), degrees: about 3, less on a wide note (NOTE_DROOP_MIN_SCALE). */
export const NOTE_DROOP_DEG = 3;
/**
 * How far below its own box a drooping note's lowest corner may reach, px. Never past its sides (a note at the tab's
 * edge stays inside the tab) nor above its top (the pin's room above is unchanged). Small, so neither a tab's nor a
 * folder's edge cuts the paper.
 */
export const NOTE_DROOP_OVERHANG_PX = 3;
/** The least a drooping note is scaled to keep within its box; a wider note turns less instead (a long note droops less). */
export const NOTE_DROOP_MIN_SCALE = 0.95;

export interface NoteDroop {
  /** Degrees, clockwise positive (a pin at the left), anticlockwise negative (a pin at the right). */
  angle: number;
  scale: number;
  /** The pin's point the note turns about, px in the note's box. */
  pivot: { x: number; y: number };
  /** The note's CSS transform (with transform-origin 0 0): the turn about the pin, kept within the overhang. */
  transform: string;
}

/**
 * A Pinned note's droop (Task 139): with its pin at the Left or Right and Droop on, in VIEW mode only, the whole note
 * turns about its pin's point by about NOTE_DROOP_DEG, falling away from the pin (a Left pin turns it clockwise, a
 * Right pin anticlockwise), scaled a little and moved so its corners stay within its box's sides and top and reach at
 * most NOTE_DROOP_OVERHANG_PX below it. A wide note turns less, so it never shrinks below
 * NOTE_DROOP_MIN_SCALE. In edit mode (`editing`), or with any other shape, pin position or no Droop: null (drawn straight).
 */
export function noteDroop(shape: unknown, box: NoteBox, look: NoteLookOptions & { droop?: unknown }, editing: boolean): NoteDroop | null {
  if (editing || look.droop !== true || noteShapeOf(shape) !== 'pinned') return null;
  const at = notePinAtOf(look.pinAt);
  if (at === 'centre') return null;
  const W = fin(box.widthPx), H = fin(box.heightPx);
  if (W === 0 || H === 0) return null;
  const pin = noteShapeParts('pinned', box, { pin: look.pin, pinAt: at, clearOfHandles: look.clearOfHandles, room: 0 }).pin;
  if (!pin) return null;
  const o = NOTE_DROOP_OVERHANG_PX;
  const fitScale = (deg: number) => {
    const r = (deg * Math.PI) / 180, c = Math.cos(r), sn = Math.sin(r);
    return Math.min(1, W / (W * c + H * sn), (H + o) / (W * sn + H * c));
  };
  // The most turn up to NOTE_DROOP_DEG that needs no more shrinking than NOTE_DROOP_MIN_SCALE.
  let deg = NOTE_DROOP_DEG;
  if (fitScale(deg) < NOTE_DROOP_MIN_SCALE) {
    let lo = 0, hi = NOTE_DROOP_DEG;
    for (let k = 0; k < 30; k++) {
      const mid = (lo + hi) / 2;
      if (fitScale(mid) >= NOTE_DROOP_MIN_SCALE) lo = mid;
      else hi = mid;
    }
    deg = lo;
  }
  // Rounded first (to a thousandth), and everything below worked out from the rounded values, so the transform written
  // is exactly the one checked.
  const f = (v: number) => Math.round(v * 1000) / 1000;
  const scale = Math.floor(fitScale(deg) * 1000) / 1000;
  const angle = f(at === 'left' ? deg : -deg);
  const rad = (angle * Math.PI) / 180, c = Math.cos(rad), sn = Math.sin(rad);
  // v -> P + scale * R (v - P): the turn and scale about the pin's point.
  const P = { x: pin.x, y: pin.y };
  const map = (x: number, y: number): Pt => {
    const dx = x - P.x, dy = y - P.y;
    return [P.x + scale * (c * dx - sn * dy), P.y + scale * (sn * dx + c * dy)];
  };
  const corners = [map(0, 0), map(W, 0), map(0, H), map(W, H)];
  const xs = corners.map((p) => p[0]), ys = corners.map((p) => p[1]);
  const minX = Math.min(...xs), maxX = Math.max(...xs), minY = Math.min(...ys), maxY = Math.max(...ys);
  // Moved only as much as it must be to keep within the box and its overhang.
  const shiftX = minX < 0 ? -minX : maxX > W ? W - maxX : 0;
  const shiftY = minY < 0 ? -minY : maxY > H + o ? H + o - maxY : 0;
  // With transform-origin 0 0: translate(t) rotate(angle) scale(scale) maps v to t + scale * R v.
  const tx = P.x - scale * (c * P.x - sn * P.y) + shiftX;
  const ty = P.y - scale * (sn * P.x + c * P.y) + shiftY;
  return {
    angle, scale, pivot: P,
    transform: `translate(${f(tx)}px, ${f(ty)}px) rotate(${f(angle)}deg) scale(${f(scale)})`
  };
}

/**
 * An Index card's lines in a box `box` px: the red margin line `headPx` from the top (just under the
 * heading) and faint ruled lines every `linePx`, the first `firstPx` from the top (under the body's first
 * line), to the bottom. Each is one path of horizontal lines.
 */
export function noteRules(box: NoteBox, headPx: number, linePx: number, firstPx?: number): { margin: string; rules: string } {
  const W = fin(box.widthPx), H = fin(box.heightPx);
  // Task 137: the card's corners are rounded (NOTE_PAPER_RADIUS_PX), so a line in a corner's height starts and ends
  // on the rounded edge, never past it.
  const rr = Math.max(0, Math.min(PAPER_LINE_R, (W - 2 * E) / 2, (H - 2 * E) / 2));
  const line = (y: number) => {
    const d = y < E + rr ? E + rr - y : y > H - E - rr ? y - (H - E - rr) : 0;
    const dx = d > 0 ? E + rr - Math.sqrt(Math.max(0, rr * rr - d * d)) : 0;
    return `M${r2(dx)},${y}H${r2(W - dx)}`;
  };
  const y0 = Math.round(clamp(2, headPx, Math.max(2, H - 2))) + 0.5;
  const margin = W > 0 && H > 0 ? line(y0) : '';
  let rules = '';
  const step = Math.max(6, fin(linePx));
  const first = Number.isFinite(firstPx) && (firstPx as number) > y0 ? (firstPx as number) : y0 - 0.5 + step;
  for (let k = 0; first + k * step < H - 2; k++) rules += line(Math.round(first + k * step) + 0.5);
  return { margin, rules };
}
