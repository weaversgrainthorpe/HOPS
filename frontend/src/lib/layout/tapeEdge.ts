/**
 * The edge line of a taped note's tape (Task 133). The tape's fill is a see-through pale strip, which vanishes on
 * pale paper; its thin edge line is drawn in black or white, only as strong as it must be so the line reaches
 * TAPE_EDGE_CONTRAST (3:1, WCAG 1.4.11 for graphical objects) against what is behind it: the note's paper as the
 * page shows it (the paper's own colour over the theme's surface, by its opacity). A dark note keeps its soft
 * light edge.
 */
export const TAPE_EDGE_CONTRAST = 3;
/** The theme's own tile surface per theme (--bg-secondary), for a note with no colour of its own. */
export const THEME_PAPER = { light: '#f1f5f9', dark: '#1e293b' } as const;

type Rgb = [number, number, number];

function parseHex(c: string | undefined | null): Rgb | null {
  if (!c) return null;
  let v = c.trim().toLowerCase();
  if (v.startsWith('#')) v = v.slice(1);
  if (/^[0-9a-f]{3}$/.test(v)) v = v.split('').map((ch) => ch + ch).join('');
  if (!/^[0-9a-f]{6}$/.test(v)) return null;
  return [parseInt(v.slice(0, 2), 16), parseInt(v.slice(2, 4), 16), parseInt(v.slice(4, 6), 16)];
}
export function luminanceOf([r, g, b]: Rgb): number {
  const lin = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
}
export function contrastOf(a: Rgb, b: Rgb): number {
  const la = luminanceOf(a);
  const lb = luminanceOf(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}
const over = (ink: Rgb, alpha: number, under: Rgb): Rgb => [0, 1, 2].map((i) => ink[i] * alpha + under[i] * (1 - alpha)) as Rgb;

export interface TapeEdge {
  /** The line's colour, rgba(). */
  stroke: string;
  /** What the line looks like laid over the paper: its contrast with the paper (>= 3). */
  contrast: number;
}

/**
 * @param paper the note's colour (#rgb / #rrggbb), or missing for the theme's tile colour
 * @param theme the page's theme (what is behind a see-through or themed paper)
 * @param opacity the paper's opacity, 0 to 1
 */
export function tapeEdge(paper: string | undefined | null, theme: 'light' | 'dark', opacity = 1): TapeEdge {
  const surface = parseHex(THEME_PAPER[theme])!;
  const own = parseHex(paper) ?? surface;
  const o = Math.min(1, Math.max(0, Number.isFinite(opacity) ? opacity : 1));
  const bg = over(own, o, surface);
  const black: Rgb = [0, 0, 0];
  const white: Rgb = [255, 255, 255];
  const ink = contrastOf(black, bg) >= contrastOf(white, bg) ? black : white;
  // The softest line that still clears the floor (a little over it, for rounding), at least 0.4 so it is a line.
  let alpha = 0.4;
  while (alpha < 1 && contrastOf(over(ink, alpha, bg), bg) < TAPE_EDGE_CONTRAST + 0.15) alpha += 0.02;
  alpha = Math.min(1, Math.round(alpha * 100) / 100);
  return { stroke: `rgba(${ink.join(',')},${alpha})`, contrast: contrastOf(over(ink, alpha, bg), bg) };
}
