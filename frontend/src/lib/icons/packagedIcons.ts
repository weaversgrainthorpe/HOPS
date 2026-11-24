/**
 * Settings › Icons › Packaged icons: everything that ships with HOPS, searched as one list.
 *
 * The sources are the same data the icon picker and the icon editor use, never a copy:
 *  - Dashboard Icons: the SVGs embedded in the server (GET /api/icons/packaged lists them),
 *    with names and categories from their icon-library rows where there is one;
 *  - the preset library: the built-in icon-library rows that name an Iconify icon;
 *  - Material Design and Simple Icons: every name in the full lists ($lib/icons/iconNames),
 *    plus the offline bundle (listIcons) so the offline ones are there before that list loads;
 *  - Font Awesome Free (fa6-solid, fa6-regular, fa6-brands): every name in the same full lists. All
 *    of them draw with no internet: the HOPS server sends them ($lib/icons/fontAwesome).
 *
 * Each item says which set it is from and whether it draws with no internet. Pure functions, so
 * the page's search, filter and pagination are unit-tested. Every name is plain text.
 */
import type { Icon } from '$lib/utils/api';
import { DASHBOARD_ICON_PREFIX } from '$lib/utils/iconSuggest';
import { BRANDS_CATEGORY, BUILT_IN_GROUPS, NO_CATEGORY, SYMBOLS_CATEGORY, inCategory, isBuiltInGroup } from '$lib/utils/categoryOrder';
import type { IconUsage, IconUse } from './iconManage';
import { FA_PREFIXES, isFontAwesome } from './fontAwesome';

export type PackagedSource = 'dashboard' | 'preset' | 'mdi' | 'simple-icons' | 'font-awesome';

export const SOURCE_ORDER: readonly PackagedSource[] = ['dashboard', 'preset', 'mdi', 'simple-icons', 'font-awesome'];

export const SOURCE_LABEL: Record<PackagedSource, string> = {
	dashboard: 'Dashboard Icons',
	preset: 'Icon library',
	mdi: 'Material Design',
	'simple-icons': 'Simple Icons',
	'font-awesome': 'Font Awesome'
};

/**
 * THE mark on a picture that is fetched from the internet, not kept in HOPS (a built-in icon outside
 * the offline bundle, a background that points at another site), and what it means: one wording for
 * Settings › Icons, the icon picker and the background picker.
 */
export const ONLINE_ONLY = 'Online only';
export const ONLINE_ONLY_TIP = "shown from the internet the first time; it won't show on a network with no internet.";

// At most one page of results is drawn at once (the Pi Zero tenet: never thousands of nodes): the
// shared pager, rows per page 25 / 50 / 100 / 200 ($lib/utils/pager).
export { paginate, type Page } from '$lib/utils/pager';

export interface PackagedIcon {
	/** Unique: "dashboard:<file>", "preset:<row id>", or the Iconify name. */
	key: string;
	/** What the card shows as its name. */
	label: string;
	/** What "Copy name" copies: the Iconify name, or the Dashboard Icons file name. */
	name: string;
	source: PackagedSource;
	/** An Iconify name (preset, mdi, simple-icons). */
	icon?: string;
	/** A Dashboard Icons image, served by HOPS. */
	imageUrl?: string;
	/** Draws with no internet (served by HOPS, or in the offline bundle). */
	offline: boolean;
	/** The built-in category, for icons that have a library row. */
	categoryId?: string;
}

export interface PackagedInputs {
	/** The shipped Dashboard Icons file names from the server; null when they couldn't be loaded. */
	dashboardNames: readonly string[] | null;
	/** The icon library's rows (the picker's data). */
	libraryIcons: readonly Icon[];
	/** The offline Iconify names (listIcons('')). */
	bundled: readonly string[];
	/** The full mdi / simple-icons names (loadIconNames().suggest); null until loaded or if it failed. */
	allNames: readonly string[] | null;
	/**
	 * Dashboard Icons file name → HOPS category id, from the Dashboard Icons project's own categories
	 * ($lib/icons/dashboardHopsCategories, Task 153). It fills only a picture with no category of its
	 * own (no library row, or a row with none): a library row's category always wins. Leave it out
	 * where categories don't matter (the icon editor's name box).
	 */
	dashboardCategories?: ReadonlyMap<string, string> | null;
}

const ICONIFY_SETS = new Set<PackagedSource>(['mdi', 'simple-icons']);

/** Which Source an Iconify name is in (Font Awesome's three styles are one Source), or null. */
function iconifySource(name: string): PackagedSource | null {
	if (isFontAwesome(name)) return 'font-awesome';
	const prefix = name.slice(0, name.indexOf(':'));
	return ICONIFY_SETS.has(prefix as PackagedSource) ? (prefix as PackagedSource) : null;
}

const byLabel = (a: PackagedIcon, b: PackagedIcon) => a.label.localeCompare(b.label, undefined, { sensitivity: 'base' });

/** The packaged icons that can have a built-in category: Dashboard Icons, then the preset library. */
function categorisedPackaged(inp: Pick<PackagedInputs, 'dashboardNames' | 'libraryIcons' | 'bundled' | 'dashboardCategories'>): PackagedIcon[] {
	const bundled = new Set(inp.bundled);
	const rowsByImage = new Map<string, Icon>();
	for (const r of inp.libraryIcons) if (r.isPreset && r.imageUrl?.startsWith(DASHBOARD_ICON_PREFIX)) rowsByImage.set(r.imageUrl, r);

	const dashboard: PackagedIcon[] = [];
	if (inp.dashboardNames) {
		for (const n of inp.dashboardNames) {
			const imageUrl = `${DASHBOARD_ICON_PREFIX}${n}.svg`;
			const r = rowsByImage.get(imageUrl);
			// The library row's category first; only a picture with none takes its mapped one (Task 153).
			const categoryId = r?.categoryId || inp.dashboardCategories?.get(n) || undefined;
			dashboard.push({ key: `dashboard:${n}`, label: r?.name || n, name: n, source: 'dashboard', imageUrl, offline: true, categoryId });
		}
	} else {
		for (const [imageUrl, r] of rowsByImage) {
			const n = imageUrl.slice(DASHBOARD_ICON_PREFIX.length).replace(/\.svg$/, '');
			dashboard.push({ key: `dashboard:${n}`, label: r.name || n, name: n, source: 'dashboard', imageUrl, offline: true, categoryId: r.categoryId });
		}
		dashboard.sort((a, b) => a.name.localeCompare(b.name));
	}

	const preset: PackagedIcon[] = inp.libraryIcons
		.filter((r) => r.isPreset && !r.imageUrl && r.icon)
		.map((r) => ({ key: `preset:${r.id}`, label: r.name || r.icon, name: r.icon, source: 'preset' as const, icon: r.icon, offline: bundled.has(r.icon), categoryId: r.categoryId }))
		.sort(byLabel);
	return [...dashboard, ...preset];
}

/** Every packaged icon, in source order (Dashboard Icons, preset library, mdi, simple-icons, Font Awesome). */
export function buildPackagedPool(inp: PackagedInputs): PackagedIcon[] {
	const bundled = new Set(inp.bundled);
	const sets: Record<string, PackagedIcon[]> = { mdi: [], 'simple-icons': [], 'font-awesome': [] };
	const seen = new Set<string>();
	for (const n of [...inp.bundled, ...(inp.allNames ?? [])]) {
		if (seen.has(n)) continue;
		const source = iconifySource(n);
		if (!source) continue;
		seen.add(n);
		sets[source].push({ key: n, label: n, name: n, source, icon: n, offline: source === 'font-awesome' || bundled.has(n) });
	}
	for (const list of Object.values(sets)) list.sort((a, b) => a.name.localeCompare(b.name));

	return [...categorisedPackaged(inp), ...sets.mdi, ...sets['simple-icons'], ...sets['font-awesome']];
}

/**
 * How many packaged icons each built-in category holds (the page's Category list adds your icons'
 * counts). The same rows the Packaged icons list shows (only Dashboard Icons and preset rows have a
 * category), so the two always agree.
 */
export function packagedCategoryCounts(inp: Pick<PackagedInputs, 'dashboardNames' | 'libraryIcons' | 'dashboardCategories'>): Map<string, number> {
	const m = new Map<string, number>();
	for (const i of categorisedPackaged({ ...inp, bundled: [] })) if (i.categoryId) m.set(i.categoryId, (m.get(i.categoryId) ?? 0) + 1);
	return m;
}

/** Is it in the Category list's built-in Brands (Task 150): a Simple Icons or Font Awesome Brands icon. */
export function isBrandIcon(item: Pick<PackagedIcon, 'source' | 'icon'>): boolean {
	return item.source === 'simple-icons' || (item.source === 'font-awesome' && !!item.icon?.startsWith('fa6-brands:'));
}

/** Is it in the Category list's built-in Symbols (Task 153): a Material Design or Font Awesome Solid / Regular icon. */
export function isSymbolIcon(item: Pick<PackagedIcon, 'source' | 'icon'>): boolean {
	return item.source === 'mdi' || (item.source === 'font-awesome' && !item.icon?.startsWith('fa6-brands:'));
}

/** Which built-in group (Brands, Symbols) a built-in icon is in, or null: never both. */
export function builtInGroupOf(item: Pick<PackagedIcon, 'source' | 'icon'>): string | null {
	if (isBrandIcon(item)) return BRANDS_CATEGORY;
	if (isSymbolIcon(item)) return SYMBOLS_CATEGORY;
	return null;
}

/** How many built-in icons each built-in group holds (every group listed, 0 if empty). */
export function builtInGroupCounts(pool: readonly Pick<PackagedIcon, 'source' | 'icon'>[]): Map<string, number> {
	const m = new Map<string, number>(BUILT_IN_GROUPS.map((g) => [g.id, 0]));
	for (const i of pool) {
		const g = builtInGroupOf(i);
		if (g) m.set(g, m.get(g)! + 1);
	}
	return m;
}

/** How many built-in icons Brands holds. */
export function brandsCount(pool: readonly Pick<PackagedIcon, 'source' | 'icon'>[]): number {
	return pool.filter(isBrandIcon).length;
}

/** How many built-in icons Symbols holds. */
export function symbolsCount(pool: readonly Pick<PackagedIcon, 'source' | 'icon'>[]): number {
	return pool.filter(isSymbolIcon).length;
}

/**
 * Does a built-in icon pass the Category list's `selected` ('' = any)? Brands and Symbols hold their
 * icons, and those are not in No category (so the list adds up to All categories).
 */
export function inPackagedCategory(selected: string, item: PackagedIcon): boolean {
	if (isBuiltInGroup(selected)) return builtInGroupOf(item) === selected;
	if (selected === NO_CATEGORY) return !item.categoryId && !builtInGroupOf(item);
	return inCategory(selected, item.categoryId);
}

/** How well an item matches q (lower case): 0 exact, 1 prefix, 2 word start, 3 contains, -1 no. */
function score(item: PackagedIcon, q: string): number {
	const label = item.label.toLowerCase();
	const name = item.name.toLowerCase();
	const colon = name.indexOf(':');
	const tail = colon >= 0 ? name.slice(colon + 1) : name;
	const texts = [label, name, tail];
	if (texts.some((t) => t === q)) return 0;
	if (texts.some((t) => t.startsWith(q))) return 1;
	if (texts.some((t) => t.includes(`-${q}`) || t.includes(` ${q}`))) return 2;
	if (texts.some((t) => t.includes(q))) return 3;
	return -1;
}

/**
 * The packaged icons matching `query` across every source (or only `source`, '' = all, and only
 * `categoryId`, '' = any). Exact matches first, then prefix, word-start and contains matches;
 * within a group by source (Dashboard Icons first), then shorter names, then A–Z. An empty query
 * lists everything in source order. `keep` (the chosen set category, $lib/icons/setCategories)
 * narrows it further.
 */
export function searchPackaged(
	pool: readonly PackagedIcon[],
	query: string,
	source: PackagedSource | '',
	categoryId = '',
	keep: ((item: PackagedIcon) => boolean) | null = null
): PackagedIcon[] {
	const q = query.trim().toLowerCase();
	const base = pool.filter((i) => (!source || i.source === source) && inPackagedCategory(categoryId, i) && (!keep || keep(i)));
	if (!q) return base;
	const scored: { item: PackagedIcon; s: number; tail: number }[] = [];
	for (const item of base) {
		const s = score(item, q);
		if (s < 0) continue;
		const colon = item.name.indexOf(':');
		scored.push({ item, s, tail: item.name.length - (colon + 1) });
	}
	const rank = (x: PackagedIcon) => SOURCE_ORDER.indexOf(x.source);
	// A total order (key last), so the same pool always gives the same list, whatever order it was built in.
	scored.sort((a, b) => a.s - b.s || rank(a.item) - rank(b.item) || a.tail - b.tail || a.item.name.localeCompare(b.item.name) || (a.item.key < b.item.key ? -1 : a.item.key > b.item.key ? 1 : 0));
	return scored.map((x) => x.item);
}

/** Where a packaged icon is used; null = unknown (usage not loaded, or without the packaged part). */
export function packagedUses(usage: IconUsage | null, item: PackagedIcon): IconUse[] | null {
	if (!usage?.packaged) return null;
	if (item.imageUrl) return usage.packaged.images[item.imageUrl] ?? [];
	return item.icon ? (usage.packaged.names[item.icon] ?? []) : [];
}

export interface PackagedInfo {
	fetchedAt: string;
	dashboardNames: string[];
	/** Every Dashboard Icons SVG shipped (light/dark variants included). */
	dashboardCount: number;
	/** How many of them are icon-library rows. */
	dashboardRows: number;
	/** Icon library rows (built-in Iconify icons). */
	presetRows: number;
	/** Font Awesome Free's icons per set (fa6-solid, fa6-regular, fa6-brands), as the server serves them. */
	fontAwesome: Record<string, number>;
	/** All three sets together. */
	fontAwesomeCount: number;
}

const isCount = (n: unknown): n is number => typeof n === 'number' && Number.isInteger(n) && n >= 0;

/** Checks GET /api/icons/packaged; anything else throws (never read as zero). */
export function parsePackagedResponse(raw: unknown): PackagedInfo {
	const bad = () => new Error('the server sent an unreadable answer');
	if (!raw || typeof raw !== 'object') throw bad();
	const o = raw as Record<string, unknown>;
	const d = o.dashboardIcons as Record<string, unknown> | undefined;
	if (typeof o.fetchedAt !== 'string' || !d || typeof d !== 'object') throw bad();
	if (!isCount(d.count) || !Array.isArray(d.names) || !d.names.every((n) => typeof n === 'string') || d.names.length !== d.count) throw bad();
	if (!isCount(o.dashboardRows) || !isCount(o.presetRows)) throw bad();
	const fa = o.fontAwesome as Record<string, unknown> | undefined;
	if (!fa || typeof fa !== 'object' || !FA_PREFIXES.every((p) => isCount(fa[p]) && (fa[p] as number) > 0)) throw bad();
	const fontAwesome = Object.fromEntries(FA_PREFIXES.map((p) => [p, fa[p] as number]));
	const fontAwesomeCount = FA_PREFIXES.reduce((n, p) => n + (fa[p] as number), 0);
	return { fetchedAt: o.fetchedAt, dashboardNames: d.names as string[], dashboardCount: d.count, dashboardRows: o.dashboardRows, presetRows: o.presetRows, fontAwesome, fontAwesomeCount };
}

/**
 * The offline bundle's Iconify icons per set (from listIcons('')). Font Awesome icons a page has drawn
 * are listed there too, but they are counted from the server (PackagedInfo.fontAwesome), not here.
 */
export function packagedCounts(bundled: readonly string[]): { mdi: number; 'simple-icons': number; total: number } {
	let mdi = 0;
	let si = 0;
	for (const n of bundled) {
		if (n.startsWith('mdi:')) mdi++;
		else if (n.startsWith('simple-icons:')) si++;
	}
	return { mdi, 'simple-icons': si, total: mdi + si };
}
