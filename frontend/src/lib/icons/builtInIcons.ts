/**
 * What ships with HOPS for the built-in icons, read once per screen and shared by the icon list
 * (Settings › Icons and the icon picker) and Settings › Icons' Offline note:
 *  - the server's packaged list (GET /api/icons/packaged: the Dashboard Icons files and counts);
 *  - the full Material Design and Simple Icons name lists ($lib/icons/iconNames, a lazily loaded chunk).
 * Each part says whether it loaded or why not (never an empty list standing in for a failure).
 */
import { writable } from 'svelte/store';
import { getPackagedIcons } from '$lib/utils/api';
import { errorReason } from '$lib/utils/errors';
import { loadIconNames } from './iconNames';
import type { PackagedInfo } from './packagedIcons';

export interface BuiltInIcons {
	info: PackagedInfo | null;
	infoError: string | null;
	names: string[] | null;
	namesState: 'loading' | 'ok' | 'failed';
	namesError: string;
}

const initial: BuiltInIcons = { info: null, infoError: null, names: null, namesState: 'loading', namesError: '' };
export const builtInIcons = writable<BuiltInIcons>({ ...initial });

/** Back to nothing read (tests). */
export function resetBuiltInIcons(): void {
	builtInIcons.set({ ...initial });
}

/**
 * Reads the packaged list again (each screen that shows it, on opening). The list read before is
 * dropped first, so a failed read never leaves an old one standing in for a fresh one.
 */
export async function loadBuiltInInfo(): Promise<void> {
	builtInIcons.update((s) => ({ ...s, info: null, infoError: null }));
	try {
		const info = await getPackagedIcons();
		builtInIcons.update((s) => ({ ...s, info, infoError: null }));
	} catch (e) {
		builtInIcons.update((s) => ({ ...s, infoError: errorReason(e) }));
	}
}

/** Loads the full name lists (once: a failure is said, and Retry asks again). */
export function loadBuiltInNames(): void {
	builtInIcons.update((s) => (s.namesState === 'ok' ? s : { ...s, namesState: 'loading' }));
	loadIconNames().then(
		(n) => builtInIcons.update((s) => ({ ...s, names: n.suggest, namesState: 'ok', namesError: '' })),
		(err) =>
			builtInIcons.update((s) =>
				s.namesState === 'ok' ? s : { ...s, namesState: 'failed', namesError: err instanceof Error && err.message ? err.message : String(err) }
			)
	);
}

/** Reads what isn't read yet (the icon editor's name box: once per page, not on every open). */
export function ensureBuiltInIcons(): void {
	let s: BuiltInIcons | undefined;
	builtInIcons.subscribe((v) => (s = v))();
	if (!s?.info && !s?.infoError) void loadBuiltInInfo();
	if (s?.namesState !== 'ok') loadBuiltInNames();
}
