import { alphaOf, parseHex, ratio, type Rgb } from '#lib/utils/colorContrast.ts';

/**
 * The edge line of a taped note's tape (Task 133). The tape's fill is a see-through pale strip, which vanishes on
 * pale paper; its thin edge line is drawn in black or white, only as strong as it must be so the line reaches
 * TAPE_EDGE_CONTRAST (3:1, WCAG 1.4.11 for graphical objects) against what is behind it: the note's paper as the
 * page shows it (the paper's own colour over the theme's surface, by its opacity). A dark note keeps its soft
 * light edge.
 */
const TAPE_EDGE_CONTRAST = 3;

const over = (ink: Rgb, alpha: number, under: Rgb): Rgb => [0, 1, 2].map((i) => ink[i] * alpha + under[i] * (1 - alpha)) as Rgb;

/**
 * The line's colour, rgba().
 * @param paper the note's colour, or missing for the theme's tile colour
 * @param surface the theme's own tile surface, as the page shows it (themeBackdrop.ts themeSurface)
 * @param opacity the paper's opacity, 0 to 1
 */
export function tapeEdge(paper: string | undefined | null, surface: string, opacity = 1): string {
  const under = parseHex(surface)!;
  const own = parseHex(paper);
  const o = Math.min(1, Math.max(0, Number.isFinite(opacity) ? opacity : 1));
  const bg = own ? over(own, o * alphaOf(paper), under) : under;
  const black: Rgb = [0, 0, 0];
  const white: Rgb = [255, 255, 255];
  const ink = ratio(black, bg) >= ratio(white, bg) ? black : white;
  // The softest line that still clears the floor (a little over it, for rounding), at least 0.4 so it is a line.
  let alpha = 0.4;
  while (alpha < 1 && ratio(over(ink, alpha, bg), bg) < TAPE_EDGE_CONTRAST + 0.15) alpha += 0.02;
  alpha = Math.min(1, Math.round(alpha * 100) / 100);
  return `rgba(${ink.join(',')},${alpha})`;
}
