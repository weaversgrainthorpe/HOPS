import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Task 153: "Symbols" in the main Category list (like Brands), and Dashboard Icons pictures with no
// HOPS category mapped from the Dashboard Icons project's own categories, only where the match is clear.

import { SET_CATEGORIES as DASHBOARD } from './set-categories-dashboard';
import { ICON_NAME_LISTS } from './icon-names';
import { listIcons } from '@iconify/svelte';
import {
	DASHBOARD_TO_HOPS,
	UNMAPPED_DASHBOARD_CATEGORIES,
	dashboardHopsCategories,
	dashboardHopsCategoryMap
} from './dashboardHopsCategories';
import {
	buildPackagedPool,
	builtInGroupCounts,
	builtInGroupOf,
	brandsCount,
	isBrandIcon,
	isSymbolIcon,
	packagedCategoryCounts,
	searchPackaged,
	symbolsCount,
	type PackagedIcon
} from './packagedIcons';
import { noCategoryCount } from './iconSearch';
import { parseSetCategories, type RawSetCategories } from './setCategories';
import { BRANDS_CATEGORY, NO_CATEGORY, SYMBOLS_CATEGORY } from '$lib/utils/categoryOrder';
import type { Icon } from '$lib/utils/api';

const dashboardData = (DASHBOARD as { dashboard: Record<string, string> }).dashboard;
const PARSED = parseSetCategories(DASHBOARD as RawSetCategories);
const SHIPPED = readdirSync(resolve(__dirname, '../../../../backend/internal/assets/dashboard-icons'))
	.filter((f) => /\.svg(\.gz)?$/.test(f))
	.map((f) => f.replace(/\.svg(\.gz)?$/, ''));
const ALL_NAMES = Object.entries(ICON_NAME_LISTS as Record<string, { suggest: string }>).flatMap(([p, l]) =>
	l.suggest.split('\n').filter(Boolean).map((n) => `${p}:${n}`)
);
const SEED_IDS = [...readFileSync(resolve(__dirname, '../../../../backend/internal/database/icon_seeds.go'), 'utf8').matchAll(/^\s*\{"([a-z]+)", "[^"]+", "mdi:[^"]+", \d+\},/gm)].map((m) => m[1]);

const row = (id: string, imageUrl: string, categoryId: string): Icon =>
	({ id, name: id, icon: '', categoryId, imageUrl, isPreset: true }) as Icon;

/**
 * The library rows a fresh install has for Dashboard Icons: one per shipped picture except the light
 * and dark copies (backend ImportDashboardIcons), each in a category. The category itself doesn't
 * matter here, only that the row has one.
 */
const freshRows = (): Icon[] =>
	SHIPPED.filter((n) => !/-(dark|light)$/.test(n)).map((n) => row(n, `/api/icons/dashboard/${n}.svg`, 'development'));

describe('the mapping table', () => {
	it('every key is a real tidied Dashboard Icons category, every value a real HOPS built-in category id', () => {
		expect(SEED_IDS).toEqual(expect.arrayContaining(['media', 'automation', 'monitoring', 'networking', 'sensors']));
		for (const [k, v] of DASHBOARD_TO_HOPS) {
			expect(Object.keys(dashboardData), k).toContain(k);
			expect(SEED_IDS, `${k} → ${v}`).toContain(v);
			// Uploads and Discovered have no app meaning: never a target.
			expect(['uploads', 'found']).not.toContain(v);
		}
		expect(new Set(DASHBOARD_TO_HOPS.map(([k]) => k)).size).toBe(DASHBOARD_TO_HOPS.length);
	});

	it('every Dashboard Icons category is ruled on: mapped or unmapped, never both', () => {
		const mapped = DASHBOARD_TO_HOPS.map(([k]) => k);
		expect(mapped.filter((k) => UNMAPPED_DASHBOARD_CATEGORIES.includes(k))).toEqual([]);
		expect([...mapped, ...UNMAPPED_DASHBOARD_CATEGORIES].sort()).toEqual(Object.keys(dashboardData).sort());
	});

	it('the obvious fits', () => {
		const t = new Map(DASHBOARD_TO_HOPS.map(([k, v]) => [k, v]));
		expect(t.get('Media servers')).toBe('media');
		expect(t.get('Home automation')).toBe('automation');
		expect(t.get('Smart home')).toBe('automation');
		expect(t.get('Monitoring tools')).toBe('monitoring');
		expect(t.get('Networking tools')).toBe('networking');
		expect(t.get('Network')).toBe('networking');
		expect(t.has('Cloud')).toBe(false);
		expect(t.has('Web browsers')).toBe(false);
	});

	it('a picture in more than one mapped category takes the first table entry that holds it', () => {
		const data = parseSetCategories({ dashboard: { Media: 'plex\nboth', 'Media servers': 'both', Monitoring: 'gauge\nboth', Wiki: 'wiki' } }).members;
		const table = [['Media servers', 'media'], ['Monitoring', 'monitoring'], ['Media', 'media']] as const;
		const m = dashboardHopsCategoryMap(data, table);
		expect(m.get('both')).toBe('media');
		expect(dashboardHopsCategoryMap(data, [['Monitoring', 'monitoring'], ['Media', 'media']]).get('both')).toBe('monitoring');
		expect(m.get('plex')).toBe('media');
		expect(m.get('gauge')).toBe('monitoring');
		expect(m.has('wiki')).toBe(false);
		// A HOPS category the library doesn't have is skipped: the next entry holding the picture applies.
		const noMedia = dashboardHopsCategories(PARSED, SEED_IDS.filter((id) => id !== 'media'));
		expect([...noMedia.values()]).not.toContain('media');
		expect(noMedia.size).toBeLessThan(dashboardHopsCategories(PARSED, SEED_IDS).size);
		expect(dashboardHopsCategories(PARSED, []).size).toBe(0);
		// Real data: the shipped mapping gives each picture exactly one category, from the table's order.
		const real = dashboardHopsCategories(PARSED, SEED_IDS);
		for (const [file, id] of real) {
			const first = DASHBOARD_TO_HOPS.find(([k]) => dashboardData[k]?.split('\n').includes(file));
			expect(first?.[1], file).toBe(id);
		}
	});
});

describe('Dashboard Icons in HOPS categories', () => {
	it("a library row's category wins; only a picture with none takes its mapped one", () => {
		const map = new Map([['plex', 'media'], ['plex-dark', 'media'], ['grafana-light', 'monitoring'], ['spare', 'media']]);
		const pool = buildPackagedPool({
			dashboardNames: ['plex', 'plex-dark', 'grafana-light', 'browser', 'spare'],
			libraryIcons: [row('plex', '/api/icons/dashboard/plex.svg', 'development'), row('spare', '/api/icons/dashboard/spare.svg', '')],
			bundled: [],
			allNames: [],
			dashboardCategories: map
		});
		const cat = (k: string) => pool.find((i) => i.key === `dashboard:${k}`)?.categoryId;
		expect(cat('plex')).toBe('development');
		expect(cat('plex-dark')).toBe('media');
		expect(cat('grafana-light')).toBe('monitoring');
		expect(cat('browser')).toBeUndefined();
		expect(cat('spare')).toBe('media'); // a row with no category is filled too
		const counts = packagedCategoryCounts({ dashboardNames: ['plex', 'plex-dark', 'grafana-light', 'browser', 'spare'], libraryIcons: [row('plex', '/api/icons/dashboard/plex.svg', 'development')], dashboardCategories: map });
		expect(Object.fromEntries(counts)).toEqual({ development: 1, media: 2, monitoring: 1 });
		expect(searchPackaged(pool, '', '', 'media').map((i) => i.key)).toEqual(['dashboard:plex-dark', 'dashboard:spare']);
		expect(searchPackaged(pool, '', '', NO_CATEGORY).map((i) => i.key)).toEqual(['dashboard:browser']);
		// Without the map (the icon editor's name box), nothing is filled.
		const plain = buildPackagedPool({ dashboardNames: ['plex-dark'], libraryIcons: [], bundled: [], allNames: [] });
		expect(plain[0].categoryId).toBeUndefined();
	});
});

describe('Symbols', () => {
	const pool = buildPackagedPool({
		dashboardNames: ['plex'],
		libraryIcons: [{ id: 'p1', name: 'Server', icon: 'mdi:server', categoryId: 'hardware', isPreset: true } as Icon],
		bundled: ['mdi:server'],
		allNames: ['mdi:server', 'mdi:cat', 'simple-icons:plex', 'fa6-solid:dice', 'fa6-regular:file', 'fa6-brands:github']
	});
	const keys = (l: PackagedIcon[]) => l.map((i) => i.key);

	it('holds every Material Design icon and every Font Awesome Solid and Regular icon, nothing else', () => {
		expect(keys(searchPackaged(pool, '', '', SYMBOLS_CATEGORY))).toEqual(['mdi:cat', 'mdi:server', 'fa6-regular:file', 'fa6-solid:dice']);
		expect(symbolsCount(pool)).toBe(4);
		expect(Object.fromEntries(builtInGroupCounts(pool))).toEqual({ [BRANDS_CATEGORY]: 2, [SYMBOLS_CATEGORY]: 4 });
		// The icon library's own Material Design rows keep their category; they are not Symbols.
		expect(builtInGroupOf(pool.find((i) => i.key === 'preset:p1')!)).toBeNull();
		// Symbols with a source: only that source's.
		expect(keys(searchPackaged(pool, '', 'font-awesome', SYMBOLS_CATEGORY))).toEqual(['fa6-regular:file', 'fa6-solid:dice']);
		expect(keys(searchPackaged(pool, '', 'simple-icons', SYMBOLS_CATEGORY))).toEqual([]);
	});

	it('nothing is in both Brands and Symbols (real names)', () => {
		const real = buildPackagedPool({ dashboardNames: SHIPPED, libraryIcons: [], bundled: listIcons(''), allNames: ALL_NAMES });
		expect(real.filter((i) => isBrandIcon(i) && isSymbolIcon(i))).toEqual([]);
		const fa = real.filter((i) => i.source === 'font-awesome');
		expect(fa.every((i) => isBrandIcon(i) !== isSymbolIcon(i))).toBe(true);
		expect(real.filter((i) => i.source === 'mdi').every(isSymbolIcon)).toBe(true);
		expect(symbolsCount(real)).toBe(real.filter((i) => i.source === 'mdi').length + fa.filter((i) => !i.icon!.startsWith('fa6-brands:')).length);
		expect(symbolsCount(real)).toBeGreaterThan(9000);
	});

	it('No category leaves out Symbols and Brands; the main list adds up to All exactly', () => {
		expect(keys(searchPackaged(pool, '', '', NO_CATEGORY))).toEqual(['dashboard:plex']);
		const per = packagedCategoryCounts({ dashboardNames: ['plex'], libraryIcons: [{ id: 'p1', name: 'Server', icon: 'mdi:server', categoryId: 'hardware', isPreset: true } as Icon] });
		const sum = [...per.values()].reduce((a, b) => a + b, 0) + brandsCount(pool) + symbolsCount(pool) + noCategoryCount([], pool);
		expect(sum).toBe(pool.length);
	});
});

describe('the real counts (before and after Task 153)', () => {
	it('reads the shipped pictures', () => expect(SHIPPED.length).toBeGreaterThan(2000));

	it('No category falls from about 10,000 to under 1,000, and everything still adds up', () => {
		const libraryIcons = freshRows();
		const inputs = { dashboardNames: SHIPPED, libraryIcons, bundled: listIcons(''), allNames: ALL_NAMES };
		const before = buildPackagedPool(inputs);
		// Before: No category was everything with no category except Brands.
		const beforeN = before.filter((i) => !i.categoryId && !isBrandIcon(i)).length;
		const after = buildPackagedPool({ ...inputs, dashboardCategories: dashboardHopsCategories(PARSED, SEED_IDS) });
		const afterN = noCategoryCount([], after);
		expect(beforeN).toBeGreaterThan(9000);
		expect(afterN).toBeLessThan(1000);
		expect(afterN).toBeGreaterThan(0);
		// Some light and dark copies are now in a HOPS category.
		expect(after.filter((i) => i.source === 'dashboard' && i.categoryId).length).toBeGreaterThan(before.filter((i) => i.source === 'dashboard' && i.categoryId).length);
		const per = packagedCategoryCounts({ ...inputs, dashboardCategories: dashboardHopsCategories(PARSED, SEED_IDS) });
		const sum = [...per.values()].reduce((a, b) => a + b, 0) + brandsCount(after) + symbolsCount(after) + afterN;
		expect(sum).toBe(after.length);
	});
});
