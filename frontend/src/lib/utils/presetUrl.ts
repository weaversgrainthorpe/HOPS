// The background presets (/presets/…) are served from the HOPS binary with a one-year cache. Their stored
// URLs never change, so every place that draws one adds ?v=<hash of the presets, from this build>: when a
// release changes a preset's picture (3.2: Orange glow and Raspberry Pi), its URL changes too and no
// browser keeps the old picture. A bare URL (an old page, a link) is answered with no-cache and an ETag.
import { isHopsPicture } from './hopsPicture';

/** This build's presets version (vite.config.ts: a hash of backend/…/presets). */
export const PRESETS_VERSION: string = __PRESETS_VERSION__;

/** The URL to draw a background picture from: a preset gets this build's version; an upload or a preset
 *  URL that already has a query is returned unchanged. One that isn't HOPS's own picture (a web address
 *  HOPS couldn't copy, Task 166) is "" (nothing to load): it is never fetched from the other site. */
export function presetUrl<T extends string | null | undefined>(url: T): T {
	if (typeof url === 'string' && url.trim() !== '' && !isHopsPicture(url)) return '' as T;
	if (typeof url !== 'string' || !url.startsWith('/presets/') || url.includes('?')) return url;
	return `${url}?v=${PRESETS_VERSION}` as T;
}
