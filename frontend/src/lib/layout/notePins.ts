/**
 * A Pinned note's pin (Task 111): Push pin, Round pin, Flat pin or Thumbtack, each drawn by HOPS as static SVG
 * paths (no images, no filters, no animation: offline and Pi Zero friendly), seen a little from the side and
 * tilted, as if pushed into the note at an angle, with a short bit of silver needle and a soft shadow.
 *
 * Pure. Each pin is drawn in its own frame: the needle's point at (0, 0), the pin standing up along −y, about
 * PIN_LENGTH units long. noteShapePaths places that frame on the note (where, how big, how tilted) and
 * NotePin.svelte draws it. Its shading (the highlight and the darker edge) is worked out from the chosen
 * colour by pinShades, so any colour still looks like a solid, shiny pin, and a very light or very dark one
 * still shows on a note of the same colour.
 */
import type { NotePin, PinMetal } from '$lib/types/layout';

/** The pin's length in its own frame (needle point to the top of its head), units. */
export const PIN_LENGTH = 18;
/** How far the pin leans from upright, degrees, its head to the right. */
export const PIN_TILT_DEG = 34;

/**
 * One piece of a pin, in its own frame. `role` says how it is filled:
 *  - needle: the silver needle;
 *  - side: the side of a disc or of the grip (lit from the left, darker to the right);
 *  - face: the top face of a disc (lighter, flat);
 *  - ball: a round head (a sphere's shading);
 *  - shine: a small glossy highlight (white, see-through);
 *  - rim: a thin dark line on a face's front edge, for depth.
 */
export interface PinPiece {
  d: string;
  role: 'needle' | 'side' | 'face' | 'ball' | 'shine' | 'rim';
}

const r2 = (v: number) => Math.round(v * 100) / 100;

/** An ellipse centred at (cx, cy). */
function ellipse(cx: number, cy: number, rx: number, ry: number): string {
  return `M${r2(cx - rx)},${r2(cy)}A${r2(rx)},${r2(ry)} 0 1 0 ${r2(cx + rx)},${r2(cy)}A${r2(rx)},${r2(ry)} 0 1 0 ${r2(cx - rx)},${r2(cy)}Z`;
}

/**
 * The visible side of an upright disc (or short cylinder) seen a little from above: from its top face's
 * middle line down to its bottom face's front edge. `yb` is the bottom face's centre, `yt` the top's.
 */
function discSide(yb: number, yt: number, rx: number, ry: number): string {
  return `M${r2(-rx)},${r2(yt)}V${r2(yb)}A${r2(rx)},${r2(ry)} 0 0 0 ${r2(rx)},${r2(yb)}V${r2(yt)}Z`;
}

/** The front half of a face's edge (a thin line for depth). */
function frontEdge(cy: number, rx: number, ry: number): string {
  return `M${r2(-rx)},${r2(cy)}A${r2(rx)},${r2(ry)} 0 0 0 ${r2(rx)},${r2(cy)}`;
}

/** The silver needle: its point at (0, 0), `len` long, a little thicker where it meets the head. */
function needle(len: number, w = 0.55): string {
  return `M0,0L${r2(-w * 0.35)},-1L${r2(-w)},${r2(-len)}H${r2(w)}L${r2(w * 0.35)},-1Z`;
}

/** The faces of a disc are seen at this flattening (a disc seen a little from above). */
const K = 0.36;

/**
 * Every piece of pin `kind`, in its own frame, back to front. The heads are sized so that each pin reads as
 * its type at a Small note's size too: a classic push pin's wide base, narrow grip and top disc; a round pin's
 * ball; a flat pin's single wide disc; a thumbtack's low dome on a thin rim.
 */
export function pinPieces(kind: NotePin): PinPiece[] {
  switch (kind) {
    case 'round': {
      const cy = -12.6;
      const r = 5.3;
      return [
        { d: needle(8.2), role: 'needle' },
        { d: ellipse(0, cy, r, r), role: 'ball' },
        { d: ellipse(-1.9, cy - 1.7, 1.6, 1.1), role: 'shine' }
      ];
    }
    case 'flat': {
      // A small hub under one wide, thick flat disc.
      const yb = -7.4, yt = -9.6, rx = 6.6, ry = rx * K;
      return [
        { d: needle(6.2), role: 'needle' },
        { d: discSide(-5.9, -7.6, 1.5, 1.5 * K), role: 'side' },
        { d: discSide(yb, yt, rx, ry), role: 'side' },
        { d: ellipse(0, yt, rx, ry), role: 'face' },
        { d: frontEdge(yt, rx, ry), role: 'rim' },
        { d: ellipse(-2.6, yt - 0.3, 1.9, 0.6), role: 'shine' }
      ];
    }
    case 'tack': {
      // A thin metal rim and a low dome on it.
      const yr = -5.6, rr = 6.6, ry = rr * K, yt = yr - 0.7;
      const dr = 4.9, dh = 3.4;
      const dome = `M${r2(-dr)},${r2(yt)}A${r2(dr)},${r2(dh)} 0 0 1 ${r2(dr)},${r2(yt)}A${r2(dr)},${r2(dr * K)} 0 0 1 ${r2(-dr)},${r2(yt)}Z`;
      return [
        { d: needle(5.8, 0.5), role: 'needle' },
        { d: discSide(yr, yt, rr, ry), role: 'side' },
        { d: ellipse(0, yt, rr, ry), role: 'face' },
        { d: frontEdge(yt, rr, ry), role: 'rim' },
        { d: dome, role: 'ball' },
        { d: ellipse(-1.9, yt - 2, 1.5, 0.75), role: 'shine' }
      ];
    }
    case 'push':
    default: {
      // A wide base disc, a narrow grip (a little waisted) and a top disc.
      const bb = -5.6, bt = -7.0, brx = 6.2;
      const gb = bt, gt = -14.4, g0 = 2.1, gw = 1.55, g1 = 2.4;
      const tb = -14.2, tt = -17.2, trx = 4.7;
      const grip =
        `M${-g0},${r2(gb)}C${-gw},${r2(gb - 2.5)} ${-gw},${r2(gt + 2.5)} ${-g1},${r2(gt)}` +
        `H${g1}C${gw},${r2(gt + 2.5)} ${gw},${r2(gb - 2.5)} ${g0},${r2(gb)}` +
        `A${g0},${r2(g0 * K)} 0 0 1 ${-g0},${r2(gb)}Z`;
      return [
        { d: needle(6), role: 'needle' },
        { d: discSide(bb, bt, brx, brx * K), role: 'side' },
        { d: ellipse(0, bt, brx, brx * K), role: 'face' },
        { d: frontEdge(bt, brx, brx * K), role: 'rim' },
        { d: grip, role: 'side' },
        { d: discSide(tb, tt, trx, trx * K), role: 'side' },
        { d: ellipse(0, tt, trx, trx * K), role: 'face' },
        { d: frontEdge(tt, trx, trx * K), role: 'rim' },
        { d: ellipse(-1.8, tt - 0.2, 1.5, 0.5), role: 'shine' }
      ];
    }
  }
}

/** The colours a pin is shaded with. */
export interface PinShades {
  /** The colour itself (the middle of a side or ball). */
  base: string;
  /** Its lit side and face. */
  light: string;
  /** Its shaded side. */
  dark: string;
  /** The thin outline: darker than the colour, or lighter for a very dark one, so it shows on any note. */
  edge: string;
  /** The front edge line of a face. */
  rim: string;
}

function parseHex(c: string): [number, number, number] | null {
  let v = c.trim().toLowerCase();
  if (v.startsWith('#')) v = v.slice(1);
  if (/^[0-9a-f]{3}$/.test(v)) v = v.split('').map((ch) => ch + ch).join('');
  if (!/^[0-9a-f]{6}$/.test(v)) return null;
  return [parseInt(v.slice(0, 2), 16), parseInt(v.slice(2, 4), 16), parseInt(v.slice(4, 6), 16)];
}
const hex = (rgb: number[]) => '#' + rgb.map((x) => Math.round(Math.min(255, Math.max(0, x))).toString(16).padStart(2, '0')).join('');
/** `a` moved `t` (0–1) of the way to `b`. */
const mix = (a: number[], b: number[], t: number) => a.map((x, i) => x + (b[i] - x) * t);
const WHITE = [255, 255, 255];
const BLACK = [0, 0, 0];
/** Relative luminance, 0 (black) to 1 (white). */
function luminance([r, g, b]: number[]): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}

/**
 * A pin's shading worked out from its colour (a #rgb or #rrggbb colour; anything else is drawn red). A very
 * light colour (white) gets grey shading and a grey outline, so it shows on a white note; a very dark one
 * (black) gets a grey highlight and a lighter outline, so it shows on a dark note.
 */
export function pinShades(colour: string): PinShades {
  const c = parseHex(colour) ?? [239, 68, 68];
  const L = luminance(c);
  const light = L > 0.8 ? mix(c, WHITE, 0.6) : mix(c, WHITE, L < 0.02 ? 0.42 : 0.5);
  const dark = L > 0.8 ? mix(c, BLACK, 0.38) : mix(c, BLACK, L < 0.02 ? 0 : 0.5);
  const edge = L < 0.03 ? mix(c, WHITE, 0.55) : mix(c, BLACK, L > 0.8 ? 0.55 : 0.6);
  const rim = L < 0.03 ? mix(c, WHITE, 0.3) : mix(c, BLACK, 0.3);
  return { base: hex(c), light: hex(light), dark: hex(dark), edge: hex(edge), rim: hex(rim) };
}

/** A Thumbtack's metal colours: Brass (gold) or Silver. */
export const METAL_COLOURS: Record<PinMetal, string> = { brass: '#c9a23a', silver: '#b8bec8' };

/** A Thumbtack's shading: its metal's colour, with a brighter shine than a coloured pin. */
export function metalShades(metal: PinMetal): PinShades {
  const c = parseHex(METAL_COLOURS[metal])!;
  return {
    base: hex(c),
    light: hex(mix(c, WHITE, 0.7)),
    dark: hex(mix(c, BLACK, 0.5)),
    edge: hex(mix(c, BLACK, 0.6)),
    rim: hex(mix(c, BLACK, 0.35))
  };
}
