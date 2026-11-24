/**
 * Task 153: the Dashboard Icons project's own categories (set-categories-dashboard.ts, names tidied by
 * Task 150) mapped to HOPS's built-in icon categories, only where the match is clear. It fills the main
 * Category list (Settings › Icons and the icon picker) for Dashboard Icons pictures that HOPS puts in
 * no category: an icon library row's category always wins ($lib/icons/packagedIcons). The per-set
 * Dashboard Icons list beside Source is unchanged.
 *
 * THE rule for a picture in more than one mapped category: the first entry of DASHBOARD_TO_HOPS that
 * holds it wins (the table is in that order: the most specific kinds of app first, broad ones last), so
 * each picture has exactly one HOPS category and the list still adds up to All.
 *
 * Every tidied Dashboard Icons category is either in DASHBOARD_TO_HOPS or in UNMAPPED_DASHBOARD_CATEGORIES
 * (a test checks this), so a re-run of the generator that brings a new category fails until it is ruled on.
 * The values are HOPS's built-in category ids (backend/internal/database/icon_seeds.go; built-in
 * categories can't be deleted). The Dashboard Icons data itself is not imported here: IconList loads it
 * through the setCategories store (its own chunk, so nothing is added to the dashboard's code) and
 * passes it in; until it has loaded the Category list shows no counts.
 */
import type { SetCategories } from './setCategories';

/** Tidied Dashboard Icons category → HOPS category id, in priority order (first holding entry wins). */
export const DASHBOARD_TO_HOPS: readonly (readonly [string, string])[] = [
	['Media servers', 'media'],
	['Home automation', 'automation'],
	['Smart home', 'automation'],
	['Monitoring tools', 'monitoring'],
	['Monitoring', 'monitoring'],
	['Networking tools', 'networking'],
	['Network', 'networking'],
	['VPN', 'networking'],
	['Containerization & orchestration', 'containers'],
	['Databases', 'databases'],
	['Database', 'databases'],
	['Download managers', 'downloads'],
	['Password managers', 'security'],
	['Security', 'security'],
	['Operating systems', 'os'],
	['Linux distributions', 'os'],
	['Email providers', 'communication'],
	['Communication', 'communication'],
	['File sharing & sync', 'storage'],
	['Storage', 'storage'],
	['Version control systems', 'development'],
	['Developer tools', 'development'],
	['Programming languages', 'development'],
	['DevOps', 'development'],
	['Development', 'development'],
	['Hardware', 'hardware'],
	['Video streaming', 'media'],
	['Music streaming', 'media'],
	['Streaming', 'media'],
	['Video', 'media'],
	['Music', 'media'],
	['Media', 'media']
];

/** The tidied Dashboard Icons categories left unmapped: no clear HOPS category (or a mixed upstream list). */
export const UNMAPPED_DASHBOARD_CATEGORIES: readonly string[] = [
	'AI & LLM platforms',
	'Animal',
	'Automation',
	'Cloud',
	'Cloud computing',
	'Design',
	'E-commerce',
	'E-commerce platforms',
	'Education',
	'Entertainment',
	'File',
	'Finance',
	'Finance & banking',
	'Gaming',
	'Gaming platforms',
	'Graphics editors',
	'Health',
	'Location',
	'Logistics',
	'News',
	'Note taking apps',
	'Office suites',
	'Organization',
	'Other',
	'Personal',
	'Search',
	'Search engines',
	'Server panels',
	'Social',
	'Social media',
	'Software',
	'Technology news',
	'Tools',
	'Travel',
	'Utility',
	'Web browsers',
	'Wiki'
];

const DASHBOARD_KEY = 'dashboard:';

/**
 * Dashboard Icons file name → HOPS category id, for every file in a mapped category (first entry of
 * `table` that holds it). `members` is the set's own categories: category → its items' keys
 * ("dashboard:<file>", as $lib/icons/setCategories parses them).
 */
export function dashboardHopsCategoryMap(
	members: ReadonlyMap<string, ReadonlySet<string>>,
	table: readonly (readonly [string, string])[] = DASHBOARD_TO_HOPS
): Map<string, string> {
	const m = new Map<string, string>();
	for (const [category, hopsId] of table) {
		for (const key of members.get(category) ?? []) {
			if (!key.startsWith(DASHBOARD_KEY)) continue;
			const n = key.slice(DASHBOARD_KEY.length);
			if (n && !m.has(n)) m.set(n, hopsId);
		}
	}
	return m;
}

let cached: { data: SetCategories; key: string; map: Map<string, string> } | null = null;

/**
 * The mapping for the loaded Dashboard Icons categories, using only the HOPS categories in
 * `categoryIds` (the icon library's categories as loaded): a table entry whose category isn't there is
 * skipped, so no picture is counted under a category the list doesn't show and the list still adds
 * up. Built-in categories can't be deleted, so normally every entry applies. Built once per data and
 * set of ids.
 */
export function dashboardHopsCategories(data: SetCategories, categoryIds: Iterable<string>): ReadonlyMap<string, string> {
	const ids = new Set(categoryIds);
	const table = DASHBOARD_TO_HOPS.filter(([, id]) => ids.has(id));
	const key = table.map(([k]) => k).join('\n');
	if (cached?.data !== data || cached.key !== key) cached = { data, key, map: dashboardHopsCategoryMap(data.members, table) };
	return cached.map;
}
