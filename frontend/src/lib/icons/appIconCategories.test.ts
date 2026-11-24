import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Task 153: "Symbols" in the main Category list (like Brands). Task 154: the app icons' HOPS categories
// are the server's (backend/internal/database/dashboard_categories.go puts every Dashboard Icons logo's
// library row in one); the page lists a light or dark copy, which has no row, with its logo. These
// tests (adapted from Task 153's mapping tests) check the server's table and data against the page's
// copy of the Dashboard Icons categories, and the page's side: copies, Symbols and the sums.

import { SET_CATEGORIES as DASHBOARD } from './set-categories-dashboard';
import { ICON_NAME_LISTS } from './icon-names';
import { listIcons } from '@iconify/svelte';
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
import { familyBase } from './iconVariant';
import { BRANDS_CATEGORY, NO_CATEGORY, SYMBOLS_CATEGORY } from '$lib/utils/categoryOrder';
import type { Icon } from '$lib/utils/api';

const BACKEND = resolve(__dirname, '../../../../backend/internal/database');
const dashboardData = (DASHBOARD as { dashboard: Record<string, string> }).dashboard;
const SHIPPED = readdirSync(resolve(__dirname, '../../../../backend/internal/assets/dashboard-icons'))
	.filter((f) => /\.svg(\.gz)?$/.test(f))
	.map((f) => f.replace(/\.svg(\.gz)?$/, ''));
const SHIPPED_SET = new Set(SHIPPED);
const ALL_NAMES = Object.entries(ICON_NAME_LISTS as Record<string, { suggest: string }>).flatMap(([p, l]) =>
	l.suggest.split('\n').filter(Boolean).map((n) => `${p}:${n}`)
);
const SEED_IDS = [...readFileSync(resolve(BACKEND, 'icon_seeds.go'), 'utf8').matchAll(/^\s*\{"([a-z]+)", "[^"]+", "mdi:[^"]+", \d+\},/gm)].map((m) => m[1]);
const GO_SRC = readFileSync(resolve(BACKEND, 'dashboard_categories.go'), 'utf8');
/** The server's table, read from its Go source: [Dashboard Icons category, HOPS id] in order. */
const GO_TABLE = [...GO_SRC.slice(GO_SRC.indexOf('var dashboardToHOPS'), GO_SRC.indexOf('var unmappedDashboardCategories')).matchAll(/\{"([^"]+)", "([a-z-]+)"\}/g)].map((m) => [m[1], m[2]] as const);

const row = (id: string, imageUrl: string, categoryId: string): Icon =>
	({ id, name: id, icon: '', categoryId, imageUrl, isPreset: true }) as Icon;
const isCopy = (n: string) => !!familyBase(n) && SHIPPED_SET.has(familyBase(n)!);

/**
 * The library rows a fresh install has for Dashboard Icons since Task 154: one per shipped picture
 * except a light or dark copy of a shipped logo, each in a category (which one doesn't matter here).
 */
const freshRows = (): Icon[] => SHIPPED.filter((n) => !isCopy(n)).map((n) => row(n, `/api/icons/dashboard/${n}.svg`, 'development'));

describe("the server's mapping table and data (one place: backend/internal/database)", () => {
	it('the server has the same Dashboard Icons categories as the page (regenerate both together)', () => {
		const backend = JSON.parse(readFileSync(resolve(BACKEND, 'dashboard_icon_categories.json'), 'utf8')) as { categories: Record<string, string[]> };
		expect(Object.keys(backend.categories)).toEqual(Object.keys(dashboardData));
		for (const [c, names] of Object.entries(backend.categories)) expect(names.join('\n'), c).toBe(dashboardData[c]);
	});

	it('every key is a real tidied Dashboard Icons category, every value a real HOPS built-in category id', () => {
		expect(GO_TABLE.length).toBeGreaterThan(20);
		expect(SEED_IDS).toEqual(expect.arrayContaining(['media', 'automation', 'monitoring', 'networking', 'virtualization']));
		for (const [k, v] of GO_TABLE) {
			expect(Object.keys(dashboardData), k).toContain(k);
			expect(SEED_IDS, `${k} → ${v}`).toContain(v);
			expect(['uploads', 'found']).not.toContain(v);
		}
		expect(new Set(GO_TABLE.map(([k]) => k)).size).toBe(GO_TABLE.length);
	});

	it('the Task 153 review: Database, bare Monitoring and Smart home (and Home automation) are not mapped', () => {
		// (proxmox → Virtualization, not Operating systems, is the server's: its own app names come first; Go tests.)
		const keys = GO_TABLE.map(([k]) => k);
		for (const k of ['Database', 'Monitoring', 'Smart home', 'Home automation']) expect(keys).not.toContain(k);
	});
});

describe('light and dark copies go with their logo', () => {
	it("a copy's own row first, then its logo's row; a copy of nothing is its own", () => {
		const pool = buildPackagedPool({
			dashboardNames: ['synology', 'synology-light', 'plex', 'plex-dark', 'plex-light', 'lonely-dark'],
			libraryIcons: [
				row('synology', '/api/icons/dashboard/synology.svg', 'hardware'),
				row('plex', '/api/icons/dashboard/plex.svg', 'media'),
				row('plex-light', '/api/icons/dashboard/plex-light.svg', 'mine')
			],
			bundled: [],
			allNames: []
		});
		const cat = (k: string) => pool.find((i) => i.key === `dashboard:${k}`)?.categoryId;
		expect(cat('synology-light')).toBe('hardware'); // the Task 153 review's example: no longer Media & Streaming
		expect(cat('plex-dark')).toBe('media');
		expect(cat('plex-light')).toBe('mine');
		expect(cat('lonely-dark')).toBeUndefined();
		expect(searchPackaged(pool, '', '', 'media').map((i) => i.key)).toEqual(['dashboard:plex', 'dashboard:plex-dark']);
		const counts = packagedCategoryCounts({ dashboardNames: ['synology', 'synology-light', 'plex', 'plex-dark', 'plex-light', 'lonely-dark'], libraryIcons: [row('synology', '/api/icons/dashboard/synology.svg', 'hardware'), row('plex', '/api/icons/dashboard/plex.svg', 'media')] });
		expect(Object.fromEntries(counts)).toEqual({ hardware: 2, media: 3 });
	});

	it('familyBase: the logo for a -light / -dark name, else null', () => {
		expect(familyBase('plex-dark')).toBe('plex');
		expect(familyBase('netbox-full-dark')).toBe('netbox-full');
		expect(familyBase('plex')).toBeNull();
		expect(familyBase('-dark')).toBeNull();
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

describe('the real counts (before and after Tasks 153 and 154)', () => {
	it('reads the shipped pictures', () => expect(SHIPPED.length).toBeGreaterThan(2000));

	it('No category: about 10,000 before Symbols; none of the app icons once every logo has a row; everything adds up', () => {
		const libraryIcons = freshRows();
		const inputs = { dashboardNames: SHIPPED, libraryIcons, bundled: listIcons(''), allNames: ALL_NAMES };
		const pool = buildPackagedPool(inputs);
		// Before Task 153: No category was everything with no category except Brands.
		expect(pool.filter((i) => !i.categoryId && !isBrandIcon(i)).length).toBeGreaterThan(9000);
		// Now: every Dashboard Icons picture is in a category (its row's, or its logo's).
		expect(pool.filter((i) => i.source === 'dashboard' && !i.categoryId)).toEqual([]);
		expect(noCategoryCount([], pool)).toBe(0);
		const per = packagedCategoryCounts(inputs);
		const sum = [...per.values()].reduce((a, b) => a + b, 0) + brandsCount(pool) + symbolsCount(pool) + noCategoryCount([], pool);
		expect(sum).toBe(pool.length);
	});
});
