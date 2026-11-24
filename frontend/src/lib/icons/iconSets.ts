/**
 * The icon sets HOPS includes, chosen by name (owner ruling, 2026-11-24, Task 166): Material Design
 * Icons and Simple Icons (some of them bundled, the rest fetched from Iconify the first time they
 * show, with the "Online only" mark) and Font Awesome (sent by HOPS itself). A name from any other
 * Iconify set is never fetched: the dialog refuses it, the server refuses a save that adds one, and one
 * already stored shows HOPS's generic icon. Kept in step with the server (iconnames.Prefixes).
 */
import { _api } from '@iconify/svelte';

/** The sets an icon name may come from, in the order the words below name them. */
export const ICON_NAME_SETS = ['mdi', 'simple-icons', 'fa6-solid', 'fa6-regular', 'fa6-brands'] as const;

/** The only sets ever fetched from the Iconify service (Font Awesome comes from HOPS). */
const ONLINE_SETS = new Set(['mdi', 'simple-icons']);

const SETS = new Set<string>(ICON_NAME_SETS);

/** Which sets can be used, in plain words (for a refusal: says what to type, and where to pick one). */
export const ICON_SETS_WORDS =
	'Only icons from the sets that come with HOPS can be used: names starting mdi: (Material Design Icons), simple-icons: (Simple Icons), or fa6-solid:, fa6-regular: or fa6-brands: (Font Awesome).';

/** Whether an Iconify name ("mdi:server") is from a set HOPS includes. "" (no name) counts as fine. */
export function iconSetIncluded(name: string | null | undefined): boolean {
	const s = (name ?? '').trim();
	if (s === '') return true;
	const colon = s.indexOf(':');
	return colon > 0 && SETS.has(s.slice(0, colon)) && s.length > colon + 1;
}

/**
 * The Iconify service URL's set, or null when it isn't one: "https://api.iconify.design/mdi.json?icons=a"
 * → "mdi".
 */
export function iconifyRequestSet(url: string): string | null {
	try {
		const m = /^\/([a-z0-9-]+)\.json$/.exec(new URL(url).pathname);
		return m ? m[1] : null;
	} catch {
		return null;
	}
}

/**
 * Every request the icon component makes to the Iconify service goes through this: only Material
 * Design Icons and Simple Icons are fetched; anything else (another set, a search) is answered "not
 * found" here without leaving the browser, so the icon simply isn't drawn (and HOPS's own places show
 * the generic icon instead, ColoredIcon). Installed once, by the root layout.
 */
export function guardIconifyFetch(base: typeof fetch = (...a) => fetch(...a)): typeof fetch {
	return (input, init) => {
		const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
		const set = iconifyRequestSet(url);
		if (set === null || !ONLINE_SETS.has(set)) {
			return Promise.resolve(new Response('404', { status: 404, statusText: 'Not an icon set HOPS includes' }));
		}
		return base(input, init);
	};
}

/** Install the guard (the root layout calls this before anything draws). */
export function installIconifyGuard(): void {
	_api.setFetch(guardIconifyFetch());
}

/** The name to draw: the name itself, or HOPS's generic icon for one from a set HOPS doesn't include. */
export function drawnIconName(name: string | null | undefined): string {
	return iconSetIncluded(name) ? (name ?? '') : 'mdi:application';
}
