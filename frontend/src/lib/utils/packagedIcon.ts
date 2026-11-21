// The packaged dashboard icons (/api/icons/dashboard/…) are served from the HOPS binary with a
// one-year cache. Their stored URLs never change, so every place that shows one adds
// ?v=<hash of the packaged icon set, from this build>: when a release changes an icon's bytes (as
// 3.2 does the HOPS icon), its URL changes too and no browser keeps the old picture.
import { DASHBOARD_ICON_PREFIX } from './iconSuggest';
import { variantUrl, type Backdrop } from '$lib/icons/iconVariant';

/** This build's packaged-icon version (vite.config.ts: a hash of backend/…/dashboard-icons). */
export const PACKAGED_ICONS_VERSION: string = __PACKAGED_ICONS_VERSION__;

/** The URL to show an icon image from: a packaged icon gets this build's version and, given what is
 *  behind it (`on`), the light or dark version of it that shows up there ($lib/icons/iconVariant);
 *  anything else (an uploaded icon, an outside URL) is returned unchanged. */
export function iconSrc<T extends string | null | undefined>(raw: T, on: Backdrop | null): T {
	const url = variantUrl(raw, on);
	if (typeof url !== 'string' || !url.startsWith(DASHBOARD_ICON_PREFIX) || url.includes('?')) return url;
	return `${url}?v=${PACKAGED_ICONS_VERSION}` as T;
}
