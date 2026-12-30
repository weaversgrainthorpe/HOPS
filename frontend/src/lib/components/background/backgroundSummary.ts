import type { Background } from '#lib/types/index.ts';
import { countWords } from '#lib/utils/formatCount.ts';

/**
 * One line, in words, for a dialog's background status (tab and folder dialogs).
 * `none` is what the level shows without a picture of its own, e.g. "Using the
 * dashboard background" (no background of its own: absent).
 */
export function backgroundSummary(bg: Background | undefined, none: string): string {
  if (!bg || !bg.kind) return none;
  const what =
    bg.kind === 'colour' ? `Colour ${bg.color ?? ''}`.trim()
    : bg.kind === 'picture' ? 'Image'
    : `Slideshow (${countWords(Array.isArray(bg.images) ? bg.images.length : 0, 'background')})`;
  const op = typeof bg.opacity === 'number' && Number.isFinite(bg.opacity) ? Math.min(1, Math.max(0, bg.opacity)) : 1;
  return op < 1 ? `${what}, ${Math.round(op * 100)}% opacity` : what;
}
