/**
 * Fitting a tile's name to its width (TileContent): the widest word, in em at the name's weight, so a
 * long word can shrink to fit before it breaks; and a word's camel-case parts, where a Small name may
 * break ("Home / Assistant") instead of mid-word.
 */

// ---- a name's longest word, in em: a single long word shrinks its font to fit the tile's width

import { measureTextPx } from './textMeasure';

/** An average semibold letter is about 0.6 em wide: the estimate when there is no canvas to measure with. */
const EST_EM_PER_CHAR = 0.6;

/**
 * One word's width in em at the name's weight, as TileContent draws it (600, the page's font): measured at
 * 100 px, so px / 100 is em (the shared measurer caches it).
 */
function wordEm(word: string): number {
  let em = word.length * EST_EM_PER_CHAR;
  const px = measureTextPx(word, 100, 600);
  if (px !== null && px > 0) em = px / 100;
  return Math.max(1, Math.round(em * 1000) / 1000);
}

const words = (name: string) => String(name ?? '').trim().split(/\s+/).filter(Boolean);

/**
 * A word's camel-case parts: it may break where a capital follows a lower-case letter
 * ("HomeAssistant" → "Home", "Assistant"), so a long name breaks between its words, never mid-word.
 */
export function camelParts(word: string): string[] {
  // Never a pattern that looks back ("?<="): Safari before 16.4 can't read one (scripts/check-old-browsers.mjs).
  const text = String(word ?? '');
  const parts: string[] = [];
  let from = 0;
  for (const lower of text.matchAll(/[a-z](?=[A-Z])/g)) {
    parts.push(text.slice(from, lower.index + 1));
    from = lower.index + 1;
  }
  return [...parts, text.slice(from)];
}

/** The width of `name`'s widest word, in em at the name's weight (1 for an empty name). */
export function longestWordEm(name: string): number {
  const ws = words(name);
  return ws.length === 0 ? 1 : Math.max(...ws.map(wordEm));
}

/** The width of `name`'s widest camel-case part (see camelParts), in em (1 for an empty name). */
export function widestSegmentEm(name: string): number {
  const ws = words(name).flatMap(camelParts).filter(Boolean);
  return ws.length === 0 ? 1 : Math.max(...ws.map(wordEm));
}
