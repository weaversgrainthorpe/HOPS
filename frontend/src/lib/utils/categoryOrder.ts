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
	/** Everything else, A–Z ignoring case (ties by id, so the order never wobbles). */
	rest: C[];
}

const byName = <C extends { id: string; name: string }>(a: C, b: C) =>
	a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }) || a.id.localeCompare(b.id);

/** Splits `categories` into the head (Uploads, Discovered) and the rest A–Z; a separator goes between. */
export function orderCategories<C extends { id: string; name: string }>(
	categories: readonly C[],
	firstIds: readonly string[] = FIRST_CATEGORY_IDS
): OrderedCategories<C> {
	const head: C[] = [];
	for (const id of firstIds) {
		const c = categories.find((x) => x.id === id);
		if (c) head.push(c);
	}
	const rest = categories.filter((c) => !firstIds.includes(c.id)).sort(byName);
	return { head, rest };
}

/** The same order as one flat list (where no separator can be drawn). */
export function sortedCategories<C extends { id: string; name: string }>(categories: readonly C[], firstIds = FIRST_CATEGORY_IDS): C[] {
	const { head, rest } = orderCategories(categories, firstIds);
	return [...head, ...rest];
}

/**
 * The Category list's last option, "No category" (Settings › Icons and the icon picker): the icons
 * that are in no category (Material Design, Simple Icons, Font Awesome and any Dashboard Icons picture
 * without a row). A reserved value that no real category id can be (ids are plain words and numbers),
 * so the counts add up to "All categories".
 */
export const NO_CATEGORY = '__none__';
/** What the option says (the count is added by the list). */
export const NO_CATEGORY_LABEL = 'No category';

/** Does an icon or picture in category `own` (undefined or '' = none) pass the Category list's `selected` ('' = any)? */
export function inCategory(selected: string, own: string | undefined): boolean {
	if (!selected) return true;
	if (selected === NO_CATEGORY) return !own;
	return own === selected;
}
