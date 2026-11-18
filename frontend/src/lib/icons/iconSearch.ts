/**
 * THE icon search (Task 68b): one function behind Settings › Icons and the icon picker (both draw
 * the shared IconList, which calls it), so the same query gives the same icons, in the same order,
 * with the same sources, in both:
 *  - Your icons: the icon library's uploaded and saved pictures (filterIcons: by name, or by the
 *    name or path of a place that uses one), then Sort by;
 *  - Built-in icons: everything that ships with HOPS (searchPackaged over the packaged pool:
 *    Dashboard Icons, the Icon library, Material Design and Simple Icons, offline or online only),
 *    narrowed by Source, then Sort by.
 * Category narrows both. Pure, so it is unit-tested; nothing here draws.
 */
import type { Icon } from '$lib/utils/api';
import { filterIcons, sortByUse, sortIcons, type IconSort, type IconUsage, type IconUse } from './iconManage';
import { packagedUses, searchPackaged, type PackagedIcon, type PackagedSource } from './packagedIcons';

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
	sort: IconSort;
	/** Where icons are used; null = unknown (the search then matches names only). */
	usage: IconUsage | null;
}

export interface IconResults {
	yours: Icon[];
	builtIn: PackagedIcon[];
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
		builtIn: sortByUse(searchPackaged(q.pool, q.query, q.source, q.category), q.sort, (i) => packagedUses(q.usage, i))
	};
}
