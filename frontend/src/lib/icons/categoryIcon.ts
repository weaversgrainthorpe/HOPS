/**
 * Every category, of every kind, can have its own icon, but does not have to (owner rulings Task 82 and
 * Task 87, 2026-11-19): the icon is optional, with No icon as everywhere else. The three kinds are
 * separate lists: an icon category, a background category and a detector (Discovery) category, each
 * added and edited with the same form and dialog, only the data differs. A new category starts with no
 * icon. These are the per-kind words those share.
 */

/** Which list a category is in; the word the "Your … categories" heading uses. */
export type CategoryKind = 'icon' | 'background' | 'detector';

/** The icon editor's title for a category's icon: what the icon is for (Edit category always has a name). */
export function categoryIconTitle(kind: CategoryKind, name: string): string {
	return `Icon for ${kind} category "${name.trim()}"`;
}
