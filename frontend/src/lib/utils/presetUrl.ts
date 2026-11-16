// The background presets (/presets/…) are served from the HOPS binary with a one-year cache. Their stored
// URLs never change, so every place that draws one adds ?v=<hash of the presets, from this build>: when a
// release changes a preset's picture (3.2: Orange glow and Raspberry Pi), its URL changes too and no
// browser keeps the old picture. A bare URL (an old page, a link) is answered with no-cache and an ETag.

/** This build's presets version (vite.config.ts: a hash of backend/…/presets). */
export const PRESETS_VERSION: string = __PRESETS_VERSION__;

/** The URL to draw a background picture from: a preset gets this build's version; anything else (an
 *  upload, an outside URL, a preset URL that already has a query) is returned unchanged. */
export function presetUrl<T extends string | null | undefined>(url: T): T {
	if (typeof url !== 'string' || !url.startsWith('/presets/') || url.includes('?')) return url;
	return `${url}?v=${PRESETS_VERSION}` as T;
}
