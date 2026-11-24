/**
 * THE icon search (Task 68b): one function behind Settings › Icons and the icon picker (both draw
 * the shared IconList, which calls it), so the same query gives the same icons, in the same order,
 * with the same sources, in both:
 *  - Your icons: the icon library's uploaded and saved pictures (filterIcons: by name, or by the
 *    name or path of a place that uses one), then Sort by;
 *  - Built-in icons: everything that ships with HOPS (searchPackaged over the packaged pool:
 *    Dashboard Icons, the Icon library, Material Design and Simple Icons, offline or online only),
 *    narrowed by Source (and Material Design's or Font Awesome's own category), then Sort by.
 * Category narrows both. Pure, so it is unit-tested; nothing here draws.
 */
import type { Icon } from '$lib/utils/api';
import { filterIcons, sortByUse, sortIcons, type IconSort, type IconUsage, type IconUse } from './iconManage';
import { builtInGroupOf, packagedUses, searchPackaged, SOURCE_LABEL, type PackagedIcon, type PackagedSource } from './packagedIcons';
import { YOUR_ICONS } from './iconManage';

export interface IconQuery {
	/** The icon library's rows (Your icons are the uploaded and saved ones among them). */
	library: readonly Icon[];
	/** Every built-in icon (buildPackagedPool). */
	pool: readonly PackagedIcon[];
	query: string;
	/** '' = any category. */
	category: string;
	/** '' = every source of built-in icons. */
	source: PackagedSource | '';
	/** The chosen Material Design or Font Awesome category (setCategoryFilter); null = none. Built-in icons only. */
	setFilter?: ((item: PackagedIcon) => boolean) | null;
	sort: IconSort;
	/** Where icons are used; null = unknown (the search then matches names only). */
	usage: IconUsage | null;
}

export interface IconResults {
	yours: Icon[];
	builtIn: PackagedIcon[];
}

/**
 * How many icons are in no category, across both sections (the Category list's "No category (n)"):
 * Your icons with no category, and every built-in icon without one (Material Design, Simple Icons,
 * Font Awesome, and any Dashboard Icons picture without a category), except those in a built-in group:
 * Brands (Task 150) and Symbols (Task 153).
 */
export function noCategoryCount(
	uploads: readonly Pick<Icon, 'categoryId'>[],
	pool: readonly Pick<PackagedIcon, 'categoryId' | 'source' | 'icon'>[]
): number {
	// The brand and symbol icons are in Brands and Symbols instead (Tasks 150, 153).
	return uploads.filter((i) => !i.categoryId).length + pool.filter((i) => !i.categoryId && !builtInGroupOf(i)).length;
}

/** Where one of Your icons is used; null = unknown. */
export function yourIconUses(usage: IconUsage | null, id: string): IconUse[] | null {
	return usage && Object.hasOwn(usage.icons, id) ? usage.icons[id] : null;
}

/** The one icon search: Your icons and the built-in icons matching `q`, each in its shown order. */
export function searchIcons(q: IconQuery): IconResults {
	const usesOf = (id: string) => yourIconUses(q.usage, id);
	return {
		yours: sortIcons(filterIcons(q.library, q.query, q.category, usesOf), q.sort, usesOf),
		builtIn: sortByUse(searchPackaged(q.pool, q.query, q.source, q.category, q.setFilter ?? null), q.sort, (i) => packagedUses(q.usage, i))
	};
}

/** One icon found by the search, as the icon editor's name box offers it. */
export interface IconHit {
	key: string;
	/** What it is called: the icon's name, or its Iconify name. */
	label: string;
	/** An Iconify name (choosing it sets the tile's icon). */
	icon?: string;
	/** A picture HOPS serves (choosing it sets the tile's picture). */
	imageUrl?: string;
	/** Where it is from: "Your icons", "Dashboard Icons", "Material Design", … */
	source: string;
	/** Draws with no internet (otherwise it carries the "Online only" mark). */
	offline: boolean;
}

/** How many the icon editor's name box offers. */
export const SUGGESTION_LIMIT = 5;

/**
 * The first `limit` icons of the one search, in its order (Your icons, then the built-in ones): what
 * the icon editor's name box offers as you type, so it never ranks or sources icons its own way.
 * An empty query offers nothing.
 */
export function topIcons(q: IconQuery, limit = SUGGESTION_LIMIT): IconHit[] {
	if (!q.query.trim()) return [];
	const r = searchIcons(q);
	const hits: IconHit[] = r.yours.map((i) => ({ key: `yours:${i.id}`, label: i.name, imageUrl: i.imageUrl, source: YOUR_ICONS.name, offline: true }));
	for (const i of r.builtIn) {
		if (hits.length >= limit) break;
		hits.push({ key: i.key, label: i.label, icon: i.imageUrl ? undefined : i.icon, imageUrl: i.imageUrl, source: SOURCE_LABEL[i.source], offline: i.offline });
	}
	return hits.slice(0, limit);
}
