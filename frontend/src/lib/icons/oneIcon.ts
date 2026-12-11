/**
 * Detectors and Discovery categories kept their icon in ONE string before phase 3.7b (b12, b13) moved them to the
 * tables, where an icon is a pointer. Only YourCategories' stored-string branch still reads it (no caller sends one;
 * the branch and this file go when the oneCategoriesWay guard stops requiring it). The string's shapes:
 *  - "mdi:server" (anything with a colon): an Iconify name;
 *  - "/icons/…", "/api/icons/dashboard/….svg": a picture (an icon library or Dashboard Icons one);
 *  - "https://…": a picture at another site (older data) HOPS couldn't copy: drawn as HOPS's generic
 *    icon, never loaded from there (iconSrc, Task 166);
 *  - a bare slug ("proxmox", a built-in detector's own): the packaged Dashboard Icons picture.
 */
import { DASHBOARD_ICON_PREFIX } from '$lib/utils/iconSuggest';

export interface IconFields {
	icon: string;
	iconUrl: string;
}

/** One stored icon string as the editor's two fields. */
export function splitOneIcon(stored: string | null | undefined): IconFields {
	const s = (stored ?? '').trim();
	if (!s) return { icon: '', iconUrl: '' };
	if (s.startsWith('/')) return { icon: '', iconUrl: s };
	// A picture at another site (stored before the icon editor was used for these): a picture, never
	// an Iconify name, so it shows as what it is (and the server asks for another when it is saved).
	if (/^https?:\/\//i.test(s)) return { icon: '', iconUrl: s };
	if (s.includes(':')) return { icon: s, iconUrl: '' };
	return { icon: '', iconUrl: `${DASHBOARD_ICON_PREFIX}${s}.svg` };
}
