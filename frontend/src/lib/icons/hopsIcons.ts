/**
 * Every built-in icon set, sent by HOPS itself (Task 144 for Font Awesome Free, Task 171 for the
 * rest, Task R3.6c-IC for Iconoir): Material Design Icons, Simple Icons, Font Awesome's three styles
 * and Iconoir. HOPS never fetches an
 * icon from the internet. The page carries only the icons HOPS's own screens use (the offline
 * bundle); every other built-in icon is asked of HOPS when it is first shown
 * (GET /api/icons/iconify/<prefix>.json?icons=a,b), so the first load is no bigger. Registered once,
 * by the root layout, as the icon component's loader for each of these sets; any other set is never
 * asked for at all ($lib/icons/iconSets: the icon component's own fetch answers "not found" in the
 * page).
 */
import { setCustomIconsLoader } from '@iconify/svelte';
import { writable } from 'svelte/store';

/**
 * The built-in icons HOPS couldn't send (the request failed, or HOPS has no such icon). A tile shows
 * the plain icon for each, as a picture that fails to load shows the plain one, never a blank
 * space (ColoredIcon).
 */
export const failedIcons = writable<ReadonlySet<string>>(new Set());

function markFailed(prefix: string, names: string[]) {
	if (!names.length) return;
	failedIcons.update((s) => new Set([...s, ...names.map((n) => `${prefix}:${n}`)]));
}

export const FA_PREFIXES = ['fa6-solid', 'fa6-regular', 'fa6-brands'] as const;

/** Every set HOPS sends, in the order the icon lists show them. */
export const HOPS_ICON_PREFIXES = ['mdi', 'simple-icons', ...FA_PREFIXES, 'iconoir'] as const;

const FA = new Set<string>(FA_PREFIXES);

/** Whether an Iconify name ("fa6-brands:github") is a built-in Font Awesome icon's. */
export function isFontAwesome(name: string): boolean {
	const colon = name.indexOf(':');
	return colon > 0 && FA.has(name.slice(0, colon));
}

/** The address HOPS answers for these icons of one set. */
export function hopsIconsUrl(prefix: string, names: readonly string[]): string {
	return `/api/icons/iconify/${encodeURIComponent(prefix)}.json?icons=${names.map(encodeURIComponent).join(',')}`;
}

/** How many names one request asks for (the server's limit is 200). */
const BATCH = 100;

type Fetcher = (url: string) => Promise<Response>;

/**
 * Asks HOPS for the icons, in batches. A failed answer throws (the icon component then leaves those
 * icons undrawn until the page is loaded again), never an empty set standing in for one.
 */
export async function loadHopsIcons(names: string[], prefix: string, fetcher: Fetcher = (u) => fetch(u, { credentials: 'same-origin' })) {
	const merged: { prefix: string; icons: Record<string, unknown>; aliases: Record<string, unknown>; width?: number; height?: number } = {
		prefix,
		icons: {},
		aliases: {}
	};
	for (let i = 0; i < names.length; i += BATCH) {
		const res = await fetcher(hopsIconsUrl(prefix, names.slice(i, i + BATCH)));
		if (!res.ok) throw new Error(`HOPS couldn't send the icons (${res.status}).`);
		const part = await res.json();
		Object.assign(merged.icons, part.icons ?? {});
		Object.assign(merged.aliases, part.aliases ?? {});
		if (part.width) merged.width = part.width;
		if (part.height) merged.height = part.height;
	}
	return merged;
}

/**
 * The icon component's loader: the icons HOPS sends, and every one it couldn't (a failed request,
 * or a name HOPS doesn't have) marked in failedIcons.
 */
export async function hopsIconsLoader(names: string[], prefix: string, fetcher?: Fetcher) {
	try {
		const set = await loadHopsIcons(names, prefix, fetcher);
		markFailed(prefix, names.filter((n) => !(n in set.icons) && !(n in set.aliases)));
		return set;
	} catch {
		markFailed(prefix, names);
		return null;
	}
}

let registered = false;

/** Makes the icon component load every built-in set from HOPS (once). */
export function registerHopsIcons(): void {
	if (registered) return;
	registered = true;
	for (const prefix of HOPS_ICON_PREFIXES) {
		// eslint-disable-next-line @typescript-eslint/no-explicit-any
		setCustomIconsLoader((names, p) => hopsIconsLoader(names, p) as any, prefix);
	}
}
