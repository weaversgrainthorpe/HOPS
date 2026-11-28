/**
 * A folder's colours. The folder's ONE stored colour drives its look: the back
 * panel and tab drawn darker, the front lighter, one gradient (front → the colour; Tenet 4: no filter
 * heavier than one gradient) and an outline. Text is contrast-safe: `auto` (or missing) takes THE one
 * rule (colorContrast: APCA picks white or black, and the colour is DRAWN moved toward black / white
 * only as far as that text needs to reach MIN_TEXT_CONTRAST); the panels are shaded from that drawn
 * colour, keeping the text readable on BOTH. An explicit light/dark that matches Auto's pick looks
 * exactly like Auto; one that differs draws the colour unchanged, and `contrastWarning` says when it
 * fails, so edit mode can show it (never silently). The stored colour is never changed.
 *
 * A folder with no colour uses the theme surface (CSS colours: no contrast is computed). Its Auto text
 * is the theme's own text token (var(--text-primary), the pair of --bg-secondary in every preset), set
 * explicitly, never inherited: inside a coloured folder an inherited text is the parent's, on the
 * theme surface (black on dark slate was ~1.3:1). An explicit Light or Dark is still used as chosen
 * (white / black). A stored colour
 * that can't be read draws as the theme too, but says so (`invalid`), so the renderer can show a
 * visible note.
 */

import { MIN_TEXT_CONTRAST, alphaOf, autoTextFor, contrastRatio, drawnFill, parseHex, ratio, textColourOn, type Rgb, type TextColorMode } from '../utils/colorContrast';

/** WCAG AA for normal text (the one shared value). */
export { MIN_TEXT_CONTRAST, contrastRatio };

const WHITE = '#ffffff';
const BLACK = '#000000';
const THEME = 'var(--bg-secondary)';
/** The theme's text on its surface (app.css; >= 4.5:1 on the theme panels in every preset, tested). */
const THEME_TEXT = 'var(--text-primary)';

/** How far the back panel darkens, the front lightens and the outline darkens (share of black / white). */
const BACK_DARKEN = 0.18;
const FRONT_LIGHTEN = 0.14;
const OUTLINE_DARKEN = 0.4;

export interface FolderColours {
  /** The colour the folder is drawn in (normalised #rrggbb: the stored one, or Auto's adjusted one), or the theme surface. */
  base: string;
  /**
   * The Rounded look's fill (CSS): the stored value itself when drawn unchanged, else the adjusted
   * #rrggbb with the stored alpha kept; the theme surface when themed.
   */
  fill: string;
  /** The drawn colour differs from the stored one (so Auto's text reaches MIN_TEXT_CONTRAST on the opaque rgb). */
  adjusted: boolean;
  /** The back panel and the tab. */
  back: string;
  /** The front panel (the body; a background picture fills it). */
  front: string;
  /** The one gradient a look may use, front → base. */
  gradient: { from: string; to: string };
  /** The shape's edge (and the Outlined look's line). */
  outline: string;
  /** The text colour on the panels: #ffffff / #000000, or 'var(--text-primary)' (themed and Auto: the theme's text). */
  text: string;
  /** The lowest contrast of `text` on the back and front panels (themed: NaN unless measured on themeSurface). */
  contrast: number;
  /** An explicit light/dark text choice fails MIN_TEXT_CONTRAST on a panel. */
  contrastWarning: boolean;
  /** No colour of its own (or an unreadable one): the theme's surface. */
  themed: boolean;
  /** A stored colour was given but could not be read. */
  invalid: boolean;
  /**
   * The colour's own alpha (#rgba / #rrggbbaa; 1 otherwise). The panels are drawn from the rgb part, so
   * the shape fades by this too, as a tile or tab in that colour does.
   */
  alpha: number;
}

function toHex(c: Rgb): string {
  return '#' + c.map((x) => Math.round(Math.min(255, Math.max(0, x))).toString(16).padStart(2, '0')).join('');
}

/** `c` mixed with `to` by share `t` (0 = c, 1 = to), per sRGB channel. */
function mix(c: Rgb, to: Rgb, t: number): Rgb {
  return [0, 1, 2].map((i) => c[i] + (to[i] - c[i]) * t) as Rgb;
}

/**
 * `base` moved toward `to` by up to `t`, but only as far as `text` keeps MIN_TEXT_CONTRAST on it (in
 * 1% steps, checked on the rounded colour that is drawn). `base` itself must already pass.
 */
function shadeKeeping(base: Rgb, to: Rgb, t: number, text: Rgb): string {
  for (let s = Math.round(t * 100); s > 0; s--) {
    const hex = toHex(mix(base, to, s / 100));
    if (ratio(parseHex(hex)!, text) >= MIN_TEXT_CONTRAST) return hex;
  }
  return toHex(base);
}

/**
 * `seeThrough`: the Outlined look, whose colour is only a line with no text on it: the colour is drawn
 * as stored (never adjusted for a text that is not on it).
 *
 * `themeSurface` (optional) is what the theme surface resolves to where the folder is drawn (the
 * --bg-secondary custom property, read in the browser): with no colour of its own, an explicit Light
 * or Dark is then measured on the back and front panels the theme draws (the same color-mix shading)
 * and warned about as on a coloured folder. Missing, unreadable or see-through: nothing is measured
 * and nothing is warned about (never a guess).
 */
/**
 * A folder with no colour of its own that draws a stored colour background (a legacy folder colour, kept as
 * it was: components/background/legacyFolderColour.ts) has that colour as its body, not the theme's: every
 * look draws it on its body (Rounded's whole surface, a tab shape's front panel). The text on the body takes
 * THE one rule on that colour (textColourOn, Auto or the folder's own Light / Dark), as it would were the
 * colour the folder's. A tab shape's tab keeps its panel's text (the background never fills the tab).
 * undefined: the folder has a colour of its own, no such background, one it inherits, or one that can't be
 * read (the theme's text then, as before).
 */
export function colourBackgroundText(
  color: string | null | undefined,
  textColor: string | null | undefined,
  background: { type?: string; value?: unknown; inherit?: boolean } | null | undefined
): string | undefined {
  if ((typeof color === 'string' && color.trim() !== '') || !background || background.type !== 'color' || background.inherit) return undefined;
  if (typeof background.value !== 'string') return undefined;
  const t = textColourOn(background.value, textColor);
  return t.themed ? undefined : t.text;
}

export function deriveFolderColours(
  color?: string | null, textColor?: TextColorMode | string, themeSurface?: string | null,
  seeThrough = false
): FolderColours {
  const given = typeof color === 'string' && color.trim() !== '';
  const rgb = given ? parseHex(color) : null;
  const explicit = textColor === 'light' || textColor === 'dark';
  if (!rgb) {
    const text = explicit ? (textColor === 'light' ? WHITE : BLACK) : THEME_TEXT;
    const surface = alphaOf(themeSurface) === 1 ? parseHex(themeSurface) : null;
    // The panels exactly as the CSS below mixes them (color-mix in srgb), then rounded as drawn.
    const contrast = explicit && surface
      ? Math.min(
          ratio(parseHex(text)!, parseHex(toHex(mix(surface, [0, 0, 0], BACK_DARKEN)))!),
          ratio(parseHex(text)!, parseHex(toHex(mix(surface, [255, 255, 255], FRONT_LIGHTEN)))!)
        )
      : NaN;
    return {
      base: THEME,
      fill: THEME,
      adjusted: false,
      back: `color-mix(in srgb, ${THEME} ${100 - BACK_DARKEN * 100}%, ${BLACK})`,
      front: `color-mix(in srgb, ${THEME} ${100 - FRONT_LIGHTEN * 100}%, ${WHITE})`,
      gradient: { from: `color-mix(in srgb, ${THEME} ${100 - FRONT_LIGHTEN * 100}%, ${WHITE})`, to: THEME },
      outline: `color-mix(in srgb, ${THEME} ${100 - OUTLINE_DARKEN * 100}%, ${BLACK})`,
      text,
      contrast,
      contrastWarning: contrast < MIN_TEXT_CONTRAST,
      themed: true,
      invalid: given,
      alpha: 1
    };
  }
  const white: Rgb = [255, 255, 255], black: Rgb = [0, 0, 0];
  // THE one rule (shared with tiles and tabs): APCA picks the Auto text, and Auto's pick (Auto, or a
  // Light / Dark that matches it) draws the colour moved only as far as that text needs to reach
  // MIN_TEXT_CONTRAST; any other choice (and the see-through Outlined look) draws it unchanged.
  const d = seeThrough ? null : drawnFill(color as string, rgb, textColor);
  const drawn = d ? d.drawn : rgb;
  // The panels shade keeping the text actually DRAWN readable. Auto's pick (Auto, a matching Light /
  // Dark, and the see-through look's Auto) shades away from it only as far as it stays readable, so on
  // Auto's drawn colour it passes on both (and on the gradient between front and base, since luminance
  // moves monotonically along it). An explicit choice that is not Auto's pick shades both panels only
  // as far as THAT text keeps MIN_TEXT_CONTRAST (as a tile in the colour has it), so the folder warns
  // exactly when the tile does; a colour that text already fails on isn't shaded toward it at all
  // (shadeKeeping returns it).
  const autoLight = autoTextFor(rgb) === 'light';
  const auto = autoLight ? white : black;
  const otherPick = !!d && !d.autoPick;
  const chosen: Rgb = d?.pick === 'light' ? white : black;
  const back = otherPick
    ? shadeKeeping(drawn, black, BACK_DARKEN, chosen)
    : autoLight ? toHex(mix(drawn, black, BACK_DARKEN)) : shadeKeeping(drawn, black, BACK_DARKEN, auto);
  const front = otherPick
    ? shadeKeeping(drawn, white, FRONT_LIGHTEN, chosen)
    : autoLight ? shadeKeeping(drawn, white, FRONT_LIGHTEN, auto) : toHex(mix(drawn, white, FRONT_LIGHTEN));
  const base = toHex(drawn);
  const text = explicit ? (textColor === 'light' ? WHITE : BLACK) : autoLight ? WHITE : BLACK;
  const t = parseHex(text)!;
  const contrast = Math.min(ratio(t, parseHex(back)!), ratio(t, parseHex(front)!));
  return {
    base, back, front,
    fill: d ? d.fill : (color as string),
    adjusted: d ? d.adjusted : false,
    gradient: { from: front, to: base },
    outline: toHex(mix(drawn, black, OUTLINE_DARKEN)),
    text,
    contrast,
    // Auto's pick never warns (it reaches MIN_TEXT_CONTRAST on both opaque panels by construction; a
    // see-through colour or the folder's opacity is not measured).
    contrastWarning: explicit && !(d?.autoPick ?? false) && contrast < MIN_TEXT_CONTRAST,
    themed: false,
    invalid: false,
    alpha: alphaOf(color)
  };
}

/**
 * The text on an outlined folder: it is see-through, so Light and Dark are used as chosen and Auto (or
 * missing) is the theme's text (undefined: what shows through; there is no fill to contrast with, so no
 * contrast is measured or warned about).
 */
export function outlineText(textColor?: string | null): string | undefined {
  return textColor === 'light' ? WHITE : textColor === 'dark' ? BLACK : undefined;
}
