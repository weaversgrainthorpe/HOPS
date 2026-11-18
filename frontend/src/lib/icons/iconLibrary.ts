/**
 * The icon library (icons + categories from the server), shared by the icon picker and
 * Settings › Icons so "Your icons" and the Icons page always show the same thing. A change made
 * in one (upload, rename, delete) reloads it, and the other sees the change.
 *
 * A failed load is a state with its message, never an empty library: the last good lists are
 * kept but `state` says 'failed', so a caller can tell "couldn't load" from "nothing there".
 */
import { writable, get } from 'svelte/store';
import { nowStamp } from '$lib/utils/dateTime';
import { createIconCategory, getIconCategories, getIcons, type Icon, type IconCategory } from '$lib/utils/api';
import { newCategoryId } from './iconManage';
import { errorReason } from '$lib/utils/errors';

export interface IconLibrary {
	state: 'idle' | 'loading' | 'ok' | 'failed';
	error: string | null;
	icons: Icon[];
	categories: IconCategory[];
	/** When the lists were last loaded successfully (ISO), or null. */
	loadedAt: string | null;
}

const initial: IconLibrary = { state: 'idle', error: null, icons: [], categories: [], loadedAt: null };

export const iconLibrary = writable<IconLibrary>(initial);

let inFlight: Promise<void> | null = null;
// A reload asked for while one is out (e.g. right after a write): the request in flight may have
// been answered before the write, so it runs once more after it and the caller waits for that.
let again = false;

async function loadOnce(): Promise<void> {
	try {
		const [categories, icons] = await Promise.all([getIconCategories(), getIcons()]);
		if (!Array.isArray(categories) || !Array.isArray(icons)) throw new Error('the server sent an unreadable answer');
		iconLibrary.set({ state: 'ok', error: null, icons, categories, loadedAt: nowStamp() });
	} catch (e) {
		const error = errorReason(e);
		iconLibrary.update((s) => ({ ...s, state: 'failed', error }));
	}
}

/**
 * Loads (or reloads) both lists. A call while a load is out makes it run once more when that one
 * ends (several such calls share the one re-run); the promise resolves after the last run.
 * Never throws.
 */
export function loadIconLibrary(): Promise<void> {
	if (inFlight) {
		again = true;
		return inFlight;
	}
	iconLibrary.update((s) => ({ ...s, state: 'loading' }));
	inFlight = (async () => {
		try {
			do {
				again = false;
				await loadOnce();
			} while (again);
		} finally {
			inFlight = null;
		}
	})();
	return inFlight;
}

/** Loads once if never loaded (or the last load failed); otherwise keeps what is there. */
export function ensureIconLibrary(): Promise<void> {
	const s = get(iconLibrary);
	return s.state === 'ok' ? Promise.resolve() : loadIconLibrary();
}

/** For tests. */
export function resetIconLibrary() {
	inFlight = null;
	again = false;
	iconLibrary.set(initial);
}

/**
 * Adds one of your icon categories called `name` (checked first by the add form, CategoryAddForm)
 * and reloads the icon library, so every list shows it; resolves to its id. The one place an icon
 * category is made (Settings › Icons and the icon picker). Its icon is shown nowhere in HOPS, so none
 * is asked for: every icon category gets the same one.
 */
export async function addIconCategory(name: string, categories: readonly IconCategory[]): Promise<string> {
	const id = newCategoryId(name);
	const order = categories.reduce((m, c) => Math.max(m, c.order), 0) + 1;
	await createIconCategory({ id, name, icon: ICON_CATEGORY_ICON, order });
	await loadIconLibrary();
	return id;
}

/** The icon every icon category has (not shown in HOPS; the server needs one). */
export const ICON_CATEGORY_ICON = 'mdi:folder-outline';
