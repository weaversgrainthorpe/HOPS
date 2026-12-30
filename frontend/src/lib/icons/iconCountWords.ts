/**
 * The words that count the built-in icons (Help, About; the docs say the same, which
 * iconCountWords.test.ts checks), from the one count the icon generator makes of the sets
 * themselves (builtInCounts.ts), so a sentence's parts always add up to its total (Ruling R20).
 */
import { formatCount } from '#lib/utils/formatCount.ts';
import { BUILT_IN_COUNTS } from './builtInCounts';

/** A count rounded to the nearest ten, for "about n": 15,271 → "15,270". */
export function aboutCount(n: number): string {
	return formatCount(Math.round(n / 10) * 10);
}

/** "About 15,270" built-in icons in all. */
export const ICON_TOTAL_ABOUT = `About ${aboutCount(BUILT_IN_COUNTS.total)}`;

