/**
 * The one order for every category list on Settings › Icons (the Category filter, the Edit…
 * dialog, Delete category's "Move its icons to") and the icon picker's category drop-down:
 * Uploads, then Discovered, then a separator, then every other category, built-in and yours,
 * alphabetically, ignoring case. Settings › Backgrounds uses it next.
 */

/** The built-in categories that always come first, in this order (Uploads, then Discovered). */
export const FIRST_CATEGORY_IDS: readonly string[] = ['uploads', 'found'];

export interface OrderedCategories<C> {
	/** The ones listed first (those of `firstIds` that exist), in `firstIds` order. */
	head: C[];
	/** Everything else, A–Z ignoring case (ties by id, so the order never wobbles), then those of `lastIds`. */
	rest: C[];
}

const byName = <C extends { id: string; name: string }>(a: C, b: C) =>
	a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || a.id.localeCompare(b.id);

/** Splits `categories` into the head (Uploads, Discovered) and the rest A–Z; a separator goes between. */
export function orderCategories<C extends { id: string; name: string }>(
	categories: readonly C[],
	firstIds: readonly string[] = FIRST_CATEGORY_IDS,
	lastIds: readonly string[] = []
): OrderedCategories<C> {
	const pick = (ids: readonly string[]) => ids.flatMap((id) => categories.filter((x) => x.id === id).slice(0, 1));
	const head = pick(firstIds);
	const tail = pick(lastIds);
	const rest = categories.filter((c) => !firstIds.includes(c.id) && !lastIds.includes(c.id)).sort(byName);
	return { head, rest: [...rest, ...tail] };
}

/** The same order as one flat list (where no separator can be drawn). */
export function sortedCategories<C extends { id: string; name: string }>(categories: readonly C[], firstIds = FIRST_CATEGORY_IDS): C[] {
	const { head, rest } = orderCategories(categories, firstIds);
	return [...head, ...rest];
}
