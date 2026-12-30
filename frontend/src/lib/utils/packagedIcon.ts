// The packaged dashboard icons (/api/icons/dashboard/…) are served from the HOPS binary with a
// one-year cache. Their stored URLs never change, so every place that shows one adds
// ?v=<hash of the packaged icon set, from this build>: when a release changes an icon's bytes (as
// 3.2 does the HOPS icon), its URL changes too and no browser keeps the old picture.
import { DASHBOARD_ICON_PREFIX } from './iconSuggest';
import { variantUrl, type Backdrop } from '#lib/icons/iconVariant.ts';
import { GENERIC_ICON_PICTURE, isHopsPicture } from './hopsPicture';

/** This build's packaged-icon version (vite.config.ts: a hash of backend/…/dashboard-icons). */
export const PACKAGED_ICONS_VERSION: string = __PACKAGED_ICONS_VERSION__;

/** The URL to show an icon image from: a packaged icon gets this build's version and, given what is
 *  behind it (`on`), the light or dark version of it that shows up there (#lib/icons/iconVariant);
 *  an uploaded icon or a data: picture is returned unchanged. Anything that isn't HOPS's own picture
 *  (a web address HOPS couldn't copy, Task 166) is HOPS's plain icon instead: never loaded from the
 *  other site. "" and nothing stay as they are (no icon). */
export function iconSrc<T extends string | null | undefined>(raw: T, on: Backdrop | null): T {
	if (typeof raw === 'string' && raw.trim() !== '' && !isHopsPicture(raw)) return GENERIC_ICON_PICTURE as T;
	const url = variantUrl(raw, on);
	if (typeof url !== 'string' || !url.startsWith(DASHBOARD_ICON_PREFIX) || url.includes('?')) return url;
	return `${url}?v=${PACKAGED_ICONS_VERSION}` as T;
}

/**
 * When the light or dark version drawn instead of the chosen icon can't be loaded (offline, and not
 * kept by the service worker yet), show the chosen icon itself: never a broken picture because of
 * the switch (Task 115). Returns true when it switched back; false when the chosen icon is what
 * failed (the caller's own "can't be shown" handling then applies).
 */
export function showChosenIcon(img: HTMLImageElement, raw: string | null | undefined): boolean {
	const chosen = iconSrc(raw, null);
	if (typeof chosen !== 'string' || !chosen || img.getAttribute('src') === chosen) return false;
	img.setAttribute('src', chosen);
	return true;
}

/** `use:chosenIconOnError={raw}` on an <img> drawn with iconSrc(raw, …) and no onerror of its own. */
export function chosenIconOnError(img: HTMLImageElement, raw: string | null | undefined) {
	let current = raw;
	const onError = () => void showChosenIcon(img, current);
	img.addEventListener('error', onError);
	return {
		update(next: string | null | undefined) {
			current = next;
		},
		destroy() {
			img.removeEventListener('error', onError);
		}
	};
}
