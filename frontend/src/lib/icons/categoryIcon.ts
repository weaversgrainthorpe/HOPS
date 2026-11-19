/**
 * Every category has an icon, of every kind (owner ruling, Task 82, 2026-11-19). The three kinds are
 * separate lists: an icon category, a background category and a detector (Discovery) category, each
 * added and edited with the same form and dialog, only the data differs. These are the per-kind words
 * and defaults those share.
 */

/** Which list a category is in; the word the "Your … categories" heading uses. */
export type CategoryKind = 'icon' | 'background' | 'detector';

/**
 * A new category's icon when none is chosen: the kind's folder, as the server gives one sent none
 * (IconCategoryIcon, BackgroundCategoryIcon and discovery.UserCategoryIcon in the Go code).
 */
export const CATEGORY_DEFAULT_ICON: Record<CategoryKind, string> = {
	icon: 'mdi:folder',
	background: 'mdi:folder-image',
	detector: 'mdi:folder'
};

/** The icon editor's title for a category's icon: what the icon is for. */
export function categoryIconTitle(kind: CategoryKind, name?: string): string {
	const n = (name ?? '').trim();
	return n ? `Icon for ${kind} category "${n}"` : `Icon for the new ${kind} category`;
}

/** Where a kind's categories are managed (Edit… changes the icon there). */
export const CATEGORY_SETTINGS_PLACE: Record<CategoryKind, string> = {
	icon: 'Settings › Icons',
	background: 'Settings › Backgrounds',
	detector: 'Settings › Discovery › Detectors'
};

/** The one line under a picker's name-only add form (no icon editor inside a picker inside an icon editor). */
export function pickerCategoryNote(kind: CategoryKind): string {
	return `It gets the folder icon. Change it with Edit… in ${CATEGORY_SETTINGS_PLACE[kind]}.`;
}
