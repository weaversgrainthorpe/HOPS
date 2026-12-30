/**
 * Many built-in icons (the packaged Dashboard Icons) come in a light and a dark version (github /
 * github-light). Wherever one is drawn, HOPS draws the member that shows up against what is behind it
 * (Task 115). The measuring is done at build time (scripts/generate-icon-variants.mjs → ICON_VARIANTS);
 * here is only a lookup. The stored icon name never changes: only what is drawn.
 *
 * Unchanged: uploaded icons, pictures from other sites, Iconify names (mdi:…), built-in icons with no
 * light/dark family, and families whose versions are too alike to tell apart (left out of the index).
 */
import { DASHBOARD_ICON_PREFIX } from '#lib/utils/iconSuggest.ts';
import { alphaOf, autoTextFor, parseHex } from '#lib/utils/colorContrast.ts';
import { ICON_VARIANTS } from './icon-variants';

/** What is behind an icon: a dark or a light background. */
export type Backdrop = 'dark' | 'light';

/**
 * Below this share of cover (the colour's alpha × the item's opacity) an item's own colour is mostly
 * see-through, so what shows behind its icon is the page (a background picture, the theme): the theme's
 * light or dark is used instead.
 */
export const SEE_THROUGH_BELOW = 0.5;

/**
 * THE dark-or-light decision for a background colour (#rgb / #rrggbb, with or without alpha): dark when
 * white text reads better on it than black, by the same rule as the text on coloured tiles, tabs and
 * folders (colorContrast.autoTextFor), so an icon and the text beside it always agree. null when the
 * colour can't be read.
 */
export function backdropOf(color: string | null | undefined): Backdrop | null {
	const rgb = parseHex(color);
	if (!rgb) return null;
	return autoTextFor(rgb) === 'light' ? 'dark' : 'light';
}

/** What a tile, folder or tab draws behind its icon. */
export interface IconSurface {
	/** The item's colour as drawn (or as stored); none = the theme's surface. */
	color?: string | null;
	/** The item's background opacity, 0–1 (missing = solid). */
	opacity?: number | null;
	/** The icon's own backing colour ("Icon background"), drawn right behind the icon. */
	iconBgColor?: string | null;
	/** The opacity the backing is drawn at (the item's icon opacity, 0–1; missing = solid). */
	iconBgOpacity?: number | null;
}

const solidEnough = (color: string, opacity: number | null | undefined) => {
	const o = typeof opacity === 'number' && Number.isFinite(opacity) ? Math.min(1, Math.max(0, opacity)) : 1;
	return alphaOf(color) * o >= SEE_THROUGH_BELOW;
};

/**
 * The colour behind an item's icon: its icon backing if it has one, else its own colour, else null (no
 * colour, one that can't be read, or a see-through one, as over a background picture): the theme's surface.
 * A faint backing or colour (below SEE_THROUGH_BELOW, counting its alpha and opacity) is see-through: what
 * is under it decides.
 */
export function colourBehind(surface: IconSurface): string | null {
	const { iconBgColor: backing, color } = surface;
	if (backing && solidEnough(backing, surface.iconBgOpacity) && parseHex(backing)) return backing;
	if (color && solidEnough(color, surface.opacity) && parseHex(color)) return color;
	return null;
}

/** Whether what is behind an item's icon (colourBehind) is dark or light. */
export function iconBackdrop(surface: IconSurface, theme: Backdrop): Backdrop {
	return backdropOf(colourBehind(surface)) ?? theme;
}

const SUFFIX: Record<string, string> = { b: '', l: '-light', d: '-dark' };

/**
 * THE family rule for the built-in (Dashboard Icons) pictures: a family is a logo with its -light and
 * -dark copies. The logo's name for a copy ("plex" for "plex-dark"), or null when `name` doesn't end in
 * -light or -dark. Whether that logo is shipped is the caller's to check (one with no logo is its own).
 */
export function familyBase(name: string): string | null {
	const base = name.replace(/-(light|dark)$/, '');
	return base && base !== name ? base : null;
}

/** The built-in icon name to draw for `name` on `on` (the name itself when it has no family). */
export function variantName(name: string, on: Backdrop): string {
	// A family is a base name with its -light and -dark files; the name is the base, or one of those.
	const key = Object.hasOwn(ICON_VARIANTS, name) ? name : (familyBase(name) ?? name);
	const code = Object.hasOwn(ICON_VARIANTS, key) ? ICON_VARIANTS[key] : undefined;
	if (!code) return name;
	return key + SUFFIX[code[on === 'dark' ? 0 : 1]];
}

/**
 * The URL of a built-in icon drawn on `on`: /api/icons/dashboard/<name>.svg switched to the family
 * member that suits it. Anything else (an uploaded icon, an outside picture, no backdrop given) is
 * returned unchanged.
 */
export function variantUrl<T extends string | null | undefined>(url: T, on?: Backdrop | null): T {
	if (!on || typeof url !== 'string' || !url.startsWith(DASHBOARD_ICON_PREFIX)) return url;
	const m = /^([^?#]+)\.svg([?#].*)?$/.exec(url.slice(DASHBOARD_ICON_PREFIX.length));
	if (!m || m[1].includes('/')) return url;
	const next = variantName(m[1], on);
	return (next === m[1] ? url : `${DASHBOARD_ICON_PREFIX}${next}.svg${m[2] ?? ''}`) as T;
}

/**
 * The other built-in icon URLs `url` may be drawn as (its family's members for a dark and a light
 * background, besides itself), with the same ?query. Empty for anything that never switches. The
 * service worker keeps these beside an icon it keeps, so the switch works offline too.
 */
export function familyUrlsOf(url: string): string[] {
	if (!url.startsWith(DASHBOARD_ICON_PREFIX)) return [];
	const m = /^([^?#/]+)\.svg([?#].*)?$/.exec(url.slice(DASHBOARD_ICON_PREFIX.length));
	if (!m) return [];
	const names = new Set([variantName(m[1], 'dark'), variantName(m[1], 'light')]);
	names.delete(m[1]);
	return [...names].map((n) => `${DASHBOARD_ICON_PREFIX}${n}.svg${m[2] ?? ''}`);
}
