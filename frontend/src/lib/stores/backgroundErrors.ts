// Background pictures that were refused or failed to load, by their pointer (a built-in's key or "yours:<id>",
// phase 3.2b step 13). View mode stays quiet (console only, once per picture); edit mode reads this store to show
// the user which background pictures are broken.
import { writable, get } from 'svelte/store';
import type { Background } from '#lib/types/index.ts';

export const failedBackgroundPictures = writable<string[]>([]);

export function reportBackgroundError(url: string): void {
  if (get(failedBackgroundPictures).includes(url)) return;
  failedBackgroundPictures.update((urls) => [...urls, url]);
  console.error('Background image could not be shown', url);
}

export function clearBackgroundErrors(): void {
  failedBackgroundPictures.set([]);
}

/**
 * A URL that failed earlier has now loaded: drop it, so the
 * edit-mode indicator never shows a stale failure.
 */
export function markBackgroundLoaded(url: string): void {
  if (!get(failedBackgroundPictures).includes(url)) return;
  failedBackgroundPictures.update((urls) => urls.filter((u) => u !== url));
}

/** The picture pointers a level's own background references (none for a colour, or none of its own). */
export function backgroundPicturesOf(bg: Background | undefined): string[] {
  if (!bg) return [];
  if (bg.kind === 'picture') return typeof bg.picture === 'string' && bg.picture ? [bg.picture] : [];
  if (bg.kind === 'slideshow') return Array.isArray(bg.images) ? bg.images.map((u) => String(u)) : [];
  return [];
}

/** The failed URLs that this level still references. */
export function failedFor(bg: Background | undefined, failed: readonly string[]): string[] {
  const mine = backgroundPicturesOf(bg);
  return failed.filter((u) => mine.includes(u));
}
