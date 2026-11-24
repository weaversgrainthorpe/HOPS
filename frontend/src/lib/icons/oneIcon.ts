/**
 * Detectors and Discovery categories keep their icon in ONE string; the icon
 * editor (TileIconField › IconEditModal) works with a tile's two fields: an Iconify name (`icon`)
 * or a picture HOPS serves (`iconUrl`). These turn one into the other, so every place that sets an
 * icon uses the same editor and the string stays what the server accepts:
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

/**
 * The editor's two fields as one stored icon string ("" = no icon); the picture wins, as on a tile.
 * Unchanged from `stored` (e.g. a built-in detector's slug), the stored string is kept as it was.
 */
export function joinOneIcon(icon: string | null | undefined, iconUrl: string | null | undefined, stored?: string | null): string {
	const joined = (iconUrl ?? '').trim() || (icon ?? '').trim();
	if (stored != null && joinOneIcon(...fieldsOf(splitOneIcon(stored))) === joined) return stored.trim();
	return joined;
}

const fieldsOf = (f: IconFields): [string, string] => [f.icon, f.iconUrl];
