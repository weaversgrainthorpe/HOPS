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
import type { NotePin, PinMetal } from '#lib/types/layout.ts';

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
      // One flat disc, seen at an angle: its top face an open ellipse (it reads as a round, flat head), a
      // thin edge band (its thickness) below it, and the needle from the middle of its underside.
      const KF = 0.62;
      const yb = -7.4, yt = -8.7, rx = 6.8, ry = rx * KF;
      return [
        { d: needle(7.4, 0.5), role: 'needle' },
        { d: discSide(yb, yt, rx, ry), role: 'side' },
        { d: ellipse(0, yt, rx, ry), role: 'face' },
        { d: frontEdge(yt, rx, ry), role: 'rim' },
        { d: ellipse(-2.4, yt - 1.6, 2.2, 1.0), role: 'shine' }
      ];
    }
    case 'tack': {
      // A thumbtack: a wide, low metal dome (a shallow cap) sitting on a thin flat rim only a little wider
      // than it (a narrow brim, never a ring), a short needle under it and a clear highlight on the dome.
      const yr = -5.2, yt = -6, rr = 7.2, rry = rr * K;
      const dr = 6.1, dry = dr * K, dh = 4.2; // the dome: much lower than it is wide
      const dome = `M${-dr},${r2(yt)}A${dr},${dh} 0 0 1 ${dr},${r2(yt)}A${dr},${r2(dry)} 0 0 1 ${-dr},${r2(yt)}Z`;
      return [
        { d: needle(5.2, 0.5), role: 'needle' },
        { d: discSide(yr, yt, rr, rry), role: 'side' },
        { d: ellipse(0, yt, rr, rry), role: 'face' },
        { d: dome, role: 'ball' },
        { d: frontEdge(yt, dr, dry), role: 'rim' },
        { d: ellipse(-2.3, yt - 2.6, 2.1, 0.85), role: 'shine' }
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

/**
 * The ovals that make up the outside of pin `kind`'s head (its discs, ball, dome and rim), in its own frame
 * (centre x, y and radii): pinReach works out from them how far the head reaches once the pin leans.
 */
function headOvals(kind: NotePin): [number, number, number, number][] {
  switch (kind) {
    case 'round':
      return [[0, -12.6, 5.3, 5.3]];
    case 'flat':
      return [[0, -7.4, 6.8, 6.8 * 0.62], [0, -8.7, 6.8, 6.8 * 0.62]];
    case 'tack':
      return [[0, -5.2, 7.2, 7.2 * K], [0, -6, 7.2, 7.2 * K], [0, -6, 6.1, 4.2]];
    case 'push':
    default:
      return [[0, -5.6, 6.2, 6.2 * K], [0, -7, 6.2, 6.2 * K], [0, -14.2, 4.7, 4.7 * K], [0, -17.2, 4.7, 4.7 * K]];
  }
}

/**
 * How far pin `kind` reaches from its needle's point once it leans `deg` degrees (its head to the right), in its
 * own units: `top` (negative: up), `left` and `right`. Task 132 places the pin by it, so its head sits across the
 * note's top edge whatever the pin.
 */
export function pinReach(kind: NotePin, deg = PIN_TILT_DEG): { top: number; left: number; right: number } {
  const a = (deg * Math.PI) / 180;
  const c = Math.cos(a), s = Math.sin(a);
  let top = 0, left = 0, right = 0;
  for (const [cx, cy, rx, ry] of headOvals(kind)) {
    const x = cx * c - cy * s, y = cx * s + cy * c;
    const hx = Math.hypot(rx * c, ry * s), hy = Math.hypot(rx * s, ry * c);
    top = Math.min(top, y - hy);
    left = Math.min(left, x - hx);
    right = Math.max(right, x + hx);
  }
  return { top, left, right };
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
/** Lightness as the eye sees it (CIE L*), 0 (black) to 1 (white). */
export function lightness(rgb: number[]): number {
  const Y = luminance(rgb);
  return (Y <= 216 / 24389 ? (Y * 24389) / 27 : 116 * Math.cbrt(Y) - 16) / 100;
}
/** 0 below `a`, 1 above `b`, smooth between. */
const smooth = (a: number, b: number, x: number) => {
  const t = Math.min(1, Math.max(0, (x - a) / (b - a)));
  return t * t * (3 - 2 * t);
};

/**
 * A pin's shading worked out from its colour (a #rgb or #rrggbb colour; anything else is drawn red), by one
 * smooth rule on its lightness, with no jumps:
 *  - the outline and rim are the colour taken darker, or lighter the darker the colour is (from dark-mid
 *    tones down to black), so a navy or black pin still shows its edge on a dark note, and a white one shows
 *    on a white note (its outline is grey);
 *  - its shaded side goes darker for a light colour, its lit side lighter for a dark one.
 */
export function pinShades(colour: string): PinShades {
  const c = parseHex(colour) ?? [239, 68, 68];
  const L = lightness(c);
  const lighten = smooth(0.5, 0.15, L); // 1 for black and very dark colours, 0 from mid tones up
  const light = mix(c, WHITE, 0.45 + 0.15 * smooth(0.6, 0.95, L) - 0.05 * lighten);
  const dark = mix(c, BLACK, 0.5 - 0.15 * smooth(0.6, 0.95, L));
  const edge = mix(mix(c, BLACK, 0.6), mix(c, WHITE, 0.55), lighten);
  const rim = mix(mix(c, BLACK, 0.3), mix(c, WHITE, 0.3), lighten);
  return { base: hex(c), light: hex(light), dark: hex(dark), edge: hex(edge), rim: hex(rim) };
}

/** A Thumbtack's metal: Brass, warm gold with a darker edge; Silver, cool grey with a white highlight. */
const METALS: Record<PinMetal, PinShades> = {
  brass: { base: '#c9a23a', light: '#f6e39a', dark: '#7d5c14', edge: '#5e440c', rim: '#8a6a1c' },
  silver: { base: '#b4bcc8', light: '#ffffff', dark: '#5f6876', edge: '#4b5361', rim: '#6f7886' }
};

/** A Thumbtack's shading: its metal's. */
export function metalShades(metal: PinMetal): PinShades {
  return METALS[metal];
}
