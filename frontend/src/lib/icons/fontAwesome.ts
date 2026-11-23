/**
 * Font Awesome Free (icons CC BY 4.0, by Fonticons, Inc.), built into HOPS as three Iconify sets
 * (Task 144). Every one of their icons draws with no internet: the HOPS server keeps the sets whole
 * and sends the icons a page shows (GET /api/icons/iconify/<prefix>.json?icons=a,b), so the page
 * itself carries none of them and the first load is no bigger. Registered once, by the root layout,
 * as the icon component's loader for these three prefixes; every other set is unchanged (bundled, or
 * fetched from Iconify).
 */
import { setCustomIconsLoader } from '@iconify/svelte';
import { writable } from 'svelte/store';

/**
 * The Font Awesome icons HOPS couldn't send (the request failed, or HOPS has no such icon). A tile
 * shows the generic icon for each, as a picture that fails to load shows the generic one, never a
 * blank space (ColoredIcon).
 */
export const failedFontAwesome = writable<ReadonlySet<string>>(new Set());

function markFailed(prefix: string, names: string[]) {
	if (!names.length) return;
	failedFontAwesome.update((s) => new Set([...s, ...names.map((n) => `${prefix}:${n}`)]));
}

export const FA_PREFIXES = ['fa6-solid', 'fa6-regular', 'fa6-brands'] as const;

const FA = new Set<string>(FA_PREFIXES);

/** Whether an Iconify name ("fa6-brands:github") is a built-in Font Awesome icon's. */
export function isFontAwesome(name: string): boolean {
	const colon = name.indexOf(':');
	return colon > 0 && FA.has(name.slice(0, colon));
}

/** The address HOPS answers for these icons of one set. */
export function fontAwesomeUrl(prefix: string, names: readonly string[]): string {
	return `/api/icons/iconify/${encodeURIComponent(prefix)}.json?icons=${names.map(encodeURIComponent).join(',')}`;
}

/** How many names one request asks for (the server's limit is 200). */
const BATCH = 100;

type Fetcher = (url: string) => Promise<Response>;

/**
 * Asks HOPS for the icons, in batches. A failed answer throws (the icon component then leaves those
 * icons undrawn until the page is loaded again), never an empty set standing in for one.
 */
export async function loadFontAwesome(names: string[], prefix: string, fetcher: Fetcher = (u) => fetch(u, { credentials: 'same-origin' })) {
	const merged: { prefix: string; icons: Record<string, unknown>; aliases: Record<string, unknown>; width?: number; height?: number } = {
		prefix,
		icons: {},
		aliases: {}
	};
	for (let i = 0; i < names.length; i += BATCH) {
		const res = await fetcher(fontAwesomeUrl(prefix, names.slice(i, i + BATCH)));
		if (!res.ok) throw new Error(`HOPS couldn't send the Font Awesome icons (${res.status}).`);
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
 * or a name HOPS doesn't have) marked in failedFontAwesome.
 */
export async function fontAwesomeLoader(names: string[], prefix: string, fetcher?: Fetcher) {
	try {
		const set = await loadFontAwesome(names, prefix, fetcher);
		markFailed(prefix, names.filter((n) => !(n in set.icons) && !(n in set.aliases)));
		return set;
	} catch {
		markFailed(prefix, names);
		return null;
	}
}

let registered = false;

/** Makes the icon component load these sets from HOPS (once). */
export function registerFontAwesome(): void {
	if (registered) return;
	registered = true;
	for (const prefix of FA_PREFIXES) {
		// eslint-disable-next-line @typescript-eslint/no-explicit-any
		setCustomIconsLoader((names, p) => fontAwesomeLoader(names, p) as any, prefix);
	}
}
