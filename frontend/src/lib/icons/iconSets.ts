/**
 * The icon sets HOPS includes, chosen by name (owner ruling, 2026-11-24, Task 166; Iconoir added
 * 2026-12-09, Task R3.6c-IC): Material Design Icons, Simple Icons, Font Awesome and Iconoir, every one of their icons built into HOPS and sent by HOPS
 * itself (Task 171, $lib/icons/hopsIcons). A name from any other Iconify set is never fetched: the
 * dialog refuses it, the server refuses a save that adds one, and one already stored shows HOPS's
 * plain icon. The list is the server's (iconsets.Prefixes), generated into $lib/generated/lists.ts.
 */
import { _api } from '@iconify/svelte';
import { ICON_NAME_SETS } from '$lib/generated/lists';

/** The sets an icon name may come from, in the order the words below name them. */
export { ICON_NAME_SETS };

const SETS = new Set<string>(ICON_NAME_SETS);

/** Which sets can be used, in plain words (for a refusal: says what to type, and where to pick one). */
export const ICON_SETS_WORDS =
	'Only icons from the sets that come with HOPS can be used: names starting mdi: (Material Design Icons), simple-icons: (Simple Icons), fa6-solid:, fa6-regular: or fa6-brands: (Font Awesome), or iconoir: (Iconoir).';

/** Whether an Iconify name ("mdi:server") is from a set HOPS includes. A blank name (no icon chosen) counts as fine. */
export function iconSetIncluded(name: string | null | undefined): boolean {
	const s = (name ?? '').trim();
	if (s === '') return true;
	const colon = s.indexOf(':');
	return colon > 0 && SETS.has(s.slice(0, colon)) && s.length > colon + 1;
}

/**
 * The icon component's own fetch (Task 171): it never fetches anything. Every built-in set has HOPS's
 * own loader ($lib/icons/hopsIcons), so the component only reaches for its fetch for a set HOPS
 * doesn't include, or a search; each is answered "not found" here, without leaving the page, so the
 * icon simply isn't drawn (and HOPS's own places show the plain icon instead, ColoredIcon).
 * Installed once, by the root layout.
 */
export function guardIconifyFetch(): typeof fetch {
	return () => Promise.resolve(new Response('404', { status: 404, statusText: 'Not an icon HOPS sends' }));
}

/** Install the guard (the root layout calls this before anything draws). */
export function installIconifyGuard(): void {
	_api.setFetch(guardIconifyFetch());
}

/** The name to draw: the name itself, or HOPS's plain icon for one from a set HOPS doesn't include. */
export function drawnIconName(name: string | null | undefined): string {
	return iconSetIncluded(name) ? (name ?? '') : 'mdi:application';
}
