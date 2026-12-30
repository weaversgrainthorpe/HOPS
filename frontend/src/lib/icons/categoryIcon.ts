/**
 * Every category, of every kind, can have its own icon, but does not have to (owner rulings Task 82 and
 * Task 87, 2026-11-19): the icon is optional, with No icon as everywhere else. The three kinds are
 * separate lists: an icon category, a background category and a detector (Discovery) category, each
 * added and edited with the same form and dialog, only the data differs. A new category starts with no
 * icon. These are the per-kind words those share.
 */

/** Which list a category is in (the Manage categories dialog's title and Edit category's icon editor name it). */
export type CategoryKind = 'icon' | 'background' | 'detector';

/** The icon editor's title for a category's icon: what the icon is for (Edit category always has a name). */
export function categoryIconTitle(kind: CategoryKind, name: string): string {
	return `Icon for ${kind} category "${name.trim()}"`;
}

/**
 * THE Manage categories dialog (owner ruling Task 96, 2026-11-20): one button at the top of each of the
 * three Settings pages opens one dialog (CategoryManagerDialog) for that page's categories. These are
 * the per-kind words and where each one lives. `?manage=categories` on the page opens the dialog on
 * load (the pickers' ManageLink and an in-use question's Locate go there); `&category=<id>` also marks
 * that category's row.
 */
export const CATEGORY_PAGES: Record<CategoryKind, { path: string; place: string; title: string }> = {
	icon: { path: '/settings/icons', place: 'Settings › Icons', title: 'Icon categories' },
	background: { path: '/settings/backgrounds', place: 'Settings › Backgrounds', title: 'Background categories' },
	detector: { path: '/settings/discovery/detectors', place: 'Settings › Discovery › Detectors', title: 'Discovery categories' }
};

/** The button's words and icon, the same on all three pages. */
export const MANAGE_CATEGORIES = { label: 'Manage categories', icon: 'mdi:shape-outline' } as const;

/** The address that opens `kind`'s Settings page with the Manage categories dialog open (and `categoryId` marked). */
export function manageCategoriesHref(kind: CategoryKind, categoryId?: string): string {
	const base = `${CATEGORY_PAGES[kind].path}?manage=categories`;
	return categoryId ? `${base}&category=${encodeURIComponent(categoryId)}` : base;
}

/** What an address asks for: open the dialog, and which category to mark ('' = none). */
export function manageCategoriesRequest(url: { searchParams: Pick<URLSearchParams, 'get'> } | undefined | null): { open: boolean; reveal: string } {
	if (!url || url.searchParams.get('manage') !== 'categories') return { open: false, reveal: '' };
	return { open: true, reveal: url.searchParams.get('category') ?? '' };
}
