// The packaged dashboard icons (/api/icons/dashboard/…) are served from the HOPS binary with a
// one-year cache. Their stored URLs never change, so every place that shows one adds
// ?v=<hash of the packaged icon set, from this build>: when a release changes an icon's bytes (as
// 3.2 does the HOPS icon), its URL changes too and no browser keeps the old picture.
import { DASHBOARD_ICON_PREFIX } from './iconSuggest';

/** This build's packaged-icon version (vite.config.ts: a hash of backend/…/dashboard-icons). */
export const PACKAGED_ICONS_VERSION: string = __PACKAGED_ICONS_VERSION__;

/** The URL to show an icon image from: a packaged icon gets this build's version; anything else
 *  (an uploaded icon, an outside URL) is returned unchanged. */
export function iconSrc<T extends string | null | undefined>(url: T): T {
	if (typeof url !== 'string' || !url.startsWith(DASHBOARD_ICON_PREFIX) || url.includes('?')) return url;
	return `${url}?v=${PACKAGED_ICONS_VERSION}` as T;
}
