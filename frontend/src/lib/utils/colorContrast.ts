/**
 * The ONE text-colour rule for every tab, tile and folder (item 16; 3.2 option A). A coloured item's
 * text is white or black. "Auto" picks whichever of the two has the larger APCA contrast (|Lc|) on the
 * item's colour, and the colour is then DRAWN (never stored) moved toward black (white text) or white
 * (black text) in 1% steps, only as far as that text needs to reach MIN_TEXT_CONTRAST (WCAG 2) on the
 * opaque rgb. So Auto text reaches it on a solid fill; a see-through colour (#rgba / #rrggbbaa) or an
 * item opacity below 1 mixes the fill with what is behind it, which this rule does not measure and can
 * lower the contrast actually seen. An explicit Light or Dark that matches Auto's pick looks exactly like Auto; one
 * that differs draws the colour unchanged and is warned about when it falls below MIN_TEXT_CONTRAST.
 * Every Auto text decision in the app goes through `autoTextFor` / `drawnColourFor` (tiles and coloured
 * dashboard tabs via `textColourOn`, folders of every look via deriveFolderColours), so the same colour
 * always gives the same text and the same drawn colour.
 */

/** A tile's or a folder's text colour choice (generated from the server's list). Missing = 'auto'. */
export type { TextColorMode } from '#lib/generated/lists.ts';

/** WCAG AA for normal text. */
export const MIN_TEXT_CONTRAST = 4.5;

export const TEXT_WHITE = '#ffffff';
export const TEXT_BLACK = '#000000';

export type Rgb = [number, number, number];

/**
 * The rgb part of a #rgb / #rgba / #rrggbb / #rrggbbaa colour (as CSS draws it), or null when it can't be
 * read. An alpha part is ignored: the item draws its colour exactly as stored, and the text is chosen on
 * its rgb (a Heimdall import can bring #rrggbbaa).
 */
export function parseHex(v: unknown): Rgb | null {
  if (typeof v !== 'string') return null;
  const m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.exec(v.trim());
  if (!m) return null;
  const h = m[1].length <= 4 ? [...m[1].slice(0, 3)].map((c) => c + c).join('') : m[1].slice(0, 6);
  const n = parseInt(h, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

/**
 * The alpha part of a #rgba / #rrggbbaa colour, 0–1 (1 when it has none). Folders draw their panels
 * from the rgb part and fade them by this, so a colour with an alpha looks the same on a folder as on a
 * tile or a tab (which draw the stored value).
 */
export function alphaOf(v: unknown): number {
  if (typeof v !== 'string') return 1;
  const m = /^#(?:[0-9a-f]{3}([0-9a-f])|[0-9a-f]{6}([0-9a-f]{2}))$/i.exec(v.trim());
  if (!m) return 1;
  return parseInt(m[1] ? m[1] + m[1] : m[2], 16) / 255;
}

/** WCAG 2 relative luminance. */
export function luminance(c: Rgb): number {
  const [r, g, b] = c.map((x) => {
    const s = x / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The WCAG 2 contrast ratio of two colours. */
export function ratio(a: Rgb, b: Rgb): number {
  const la = luminance(a), lb = luminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}

/** The WCAG 2 contrast ratio of two #rgb / #rrggbb colours (1 when either can't be read). */
export function contrastRatio(a: string, b: string): number {
  const ca = parseHex(a), cb = parseHex(b);
  return ca && cb ? ratio(ca, cb) : 1;
}

const WHITE_RGB: Rgb = [255, 255, 255];
const BLACK_RGB: Rgb = [0, 0, 0];

/** APCA 0.0.98G-4g screen luminance (sRGB, simple 2.4 exponent). */
function apcaY(c: Rgb): number {
  const [r, g, b] = c.map((x) => (x / 255) ** 2.4);
  return 0.2126729 * r + 0.7151522 * g + 0.072175 * b;
}

/**
 * APCA 0.0.98G-4g lightness contrast (Lc) of `text` on `bg`: positive for dark text on a light
 * background, negative for light text on a dark one, 0 when too close to tell.
 */
export function apcaContrast(text: Rgb, bg: Rgb): number {
  const blkThrs = 0.022, blkClmp = 1.414, scale = 1.14, loClip = 0.1, offset = 0.027, deltaYmin = 0.0005;
  const clamp = (y: number) => (y > blkThrs ? y : y + (blkThrs - y) ** blkClmp);
  const yt = clamp(apcaY(text)), yb = clamp(apcaY(bg));
  if (Math.abs(yb - yt) < deltaYmin) return 0;
  if (yb > yt) {
    const sapc = (yb ** 0.56 - yt ** 0.57) * scale;
    return sapc < loClip ? 0 : (sapc - offset) * 100;
  }
  const sapc = (yb ** 0.65 - yt ** 0.62) * scale;
  return sapc > -loClip ? 0 : (sapc + offset) * 100;
}

/**
 * THE Auto pick: light (white) or dark (black) text, whichever has the larger APCA |Lc| on `c` (a tie
 * goes to white). The colour it is drawn in (drawnColourFor) then makes it reach MIN_TEXT_CONTRAST on
 * the opaque rgb (see-through colours and opacity are not measured).
 */
export function autoTextFor(c: Rgb): 'light' | 'dark' {
  return Math.abs(apcaContrast(WHITE_RGB, c)) >= Math.abs(apcaContrast(BLACK_RGB, c)) ? 'light' : 'dark';
}

/**
 * `c` moved toward `to` (black or white) in 1% steps (per-channel mix, rounded as drawn, which keeps its
 * hue), only as far as it needs to reach `min` against `against`, and how many steps that took. `c` itself
 * (0 steps) when it already does; null when even `to` doesn't.
 */
function movedToward(c: Rgb, to: Rgb, against: Rgb, min: number): { colour: Rgb; steps: number } | null {
  for (let steps = 0; steps <= 100; steps++) {
    const colour = c.map((x, i) => Math.round(x + (to[i] - x) * (steps / 100))) as Rgb;
    if (ratio(colour, against) >= min) return { colour, steps };
  }
  return null;
}

/**
 * The colour `c` is DRAWN in under Auto's pick `pick`: moved toward black (light text) or white (dark
 * text), only as far as that text needs to reach MIN_TEXT_CONTRAST. `c` itself when it already does.
 */
export function drawnColourFor(c: Rgb, pick: 'light' | 'dark'): Rgb {
  const text = pick === 'light' ? WHITE_RGB : BLACK_RGB;
  const to = pick === 'light' ? BLACK_RGB : WHITE_RGB;
  return movedToward(c, to, text, MIN_TEXT_CONTRAST)?.colour ?? to; // always reached: pure black / white is 21:1 with the other
}

/**
 * The colour `c` is drawn in on `behind` so that it stands out at least `min` (up to 4.5) from it: moved
 * toward white or toward black, whichever gets there in fewer steps. `c` itself when it already does.
 */
export function standOutOn(c: Rgb, behind: Rgb, min: number): Rgb {
  const lighter = movedToward(c, WHITE_RGB, behind, min);
  const darker = movedToward(c, BLACK_RGB, behind, min);
  if (lighter && darker) return (lighter.steps <= darker.steps ? lighter : darker).colour;
  return (lighter ?? darker)?.colour ?? c; // one always gets there: every colour is 4.5:1 or more from black or from white
}

/** #rrggbb of a colour. */
export function rgbHex(c: Rgb): string {
  return '#' + c.map((x) => x.toString(16).padStart(2, '0')).join('');
}

/** The stored alpha part of #rgba / #rrggbbaa as two hex digits ('' when it has none). */
function alphaSuffix(v: string): string {
  const m = /^#(?:[0-9a-f]{3}([0-9a-f])|[0-9a-f]{6}([0-9a-f]{2}))$/i.exec(v.trim());
  return !m ? '' : m[1] ? m[1] + m[1] : m[2];
}

/**
 * The Auto rule on a stored colour, as one decision for every caller: the text `pick` drawn (an
 * explicit Light / Dark, else Auto's), whether it is Auto's pick, and the colour to draw — Auto's pick
 * gets the adjusted colour (drawnColourFor), any other choice the colour unchanged. `fill` is the CSS
 * value: the stored string itself when unchanged, else the adjusted #rrggbb with the stored alpha kept.
 */
export function drawnFill(color: string, rgb: Rgb, mode?: string | null): { pick: 'light' | 'dark'; autoPick: boolean; drawn: Rgb; fill: string; adjusted: boolean } {
  const auto = autoTextFor(rgb);
  const pick = mode === 'light' || mode === 'dark' ? mode : auto;
  const drawn = pick === auto ? drawnColourFor(rgb, pick) : rgb;
  const adjusted = drawn.some((x, i) => x !== rgb[i]);
  return { pick, autoPick: pick === auto, drawn, adjusted, fill: adjusted ? rgbHex(drawn) + alphaSuffix(color) : color };
}

export interface TextOn {
  /** '#ffffff' / '#000000', or 'inherit' (no colour of its own, or one that can't be read: the theme's text). */
  text: string;
  /**
   * The colour to draw (CSS): the stored value, or (Auto's pick) the adjusted one with its alpha kept;
   * null when themed (the item draws the theme surface).
   */
  fill: string | null;
  /** The drawn colour differs from the stored one (moved so Auto's text reaches MIN_TEXT_CONTRAST on the opaque rgb). */
  adjusted: boolean;
  /** The contrast of `text` on the drawn colour (NaN when themed). */
  contrast: number;
  /** An explicit Light or Dark choice that is not Auto's pick falls below MIN_TEXT_CONTRAST on the colour. */
  contrastWarning: boolean;
  /** No colour of its own (or an unreadable one): the theme's surface and text. */
  themed: boolean;
  /** A colour was given but could not be read. */
  invalid: boolean;
}

/**
 * The text colour on a plain fill of `color` (a tile, a coloured dashboard tab) under choice `mode`, and
 * the colour to draw that fill in (`fill`). A tile with no colour, or
 * one that can't be read, has the theme's surface, so its text is the theme's (never a guess); an
 * unreadable colour says so (`invalid`) so edit mode can show it.
 */
export function textColourOn(color: string | null | undefined, mode?: string | null): TextOn {
  const given = typeof color === 'string' && color.trim() !== '';
  const rgb = given ? parseHex(color) : null;
  if (!rgb) return { text: 'inherit', fill: null, adjusted: false, contrast: NaN, contrastWarning: false, themed: true, invalid: given };
  const d = drawnFill(color as string, rgb, mode);
  const text = d.pick === 'light' ? TEXT_WHITE : TEXT_BLACK;
  const contrast = ratio(d.pick === 'light' ? WHITE_RGB : BLACK_RGB, d.drawn);
  return {
    text, fill: d.fill, adjusted: d.adjusted, contrast,
    contrastWarning: !d.autoPick && contrast < MIN_TEXT_CONTRAST,
    themed: false, invalid: false
  };
}
