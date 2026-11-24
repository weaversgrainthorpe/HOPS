import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';

// Material Design's and Font Awesome's own categories (Task 149): parsed from the data HOPS ships
// (generated from the packages' metadata.json), merged across Font Awesome's three styles, counted
// against the same pool the Source buttons count, and ANDed with Search and Category.

const data = vi.hoisted(() => ({ fail: null as Error | null }));
vi.mock('./setCategoryData', async () => {
	const real = await vi.importActual<typeof import('./setCategoryData')>('./setCategoryData');
	return {
		importSetCategories: (s: 'mdi' | 'font-awesome') => (data.fail ? Promise.reject(data.fail) : real.importSetCategories(s))
	};
});

import { SET_CATEGORIES as MDI } from './set-categories-mdi';
import { SET_CATEGORIES as FA } from './set-categories-fa';
import {
	isSetSource,
	loadSetCategories,
	parseSetCategories,
	resetSetCategories,
	setCategories,
	setCategoryCounts,
	setCategoryFilter,
	type RawSetCategories
} from './setCategories';
import { buildPackagedPool, searchPackaged, type PackagedIcon } from './packagedIcons';
import { noCategoryCount, searchIcons } from './iconSearch';
import { NO_CATEGORY } from '$lib/utils/categoryOrder';
import mdiMeta from '@iconify-json/mdi/metadata.json';
import mdiIcons from '@iconify-json/mdi/icons.json';
import faSolidMeta from '@iconify-json/fa6-solid/metadata.json';

const visible = (icons: { icons: Record<string, { hidden?: boolean }> }, prefix: string) =>
	Object.entries(icons.icons)
		.filter(([, d]) => !d.hidden)
		.map(([n]) => `${prefix}:${n}`);

beforeEach(() => {
	data.fail = null;
	resetSetCategories();
});

describe('the shipped data', () => {
	it('Material Design: every category of the package, the same icons in each', () => {
		const c = parseSetCategories(MDI as RawSetCategories);
		const meta = (mdiMeta as { categories: Record<string, string[]> }).categories;
		expect(c.names).toHaveLength(Object.keys(meta).length);
		expect(c.names.length).toBeGreaterThan(50);
		for (const [name, list] of Object.entries(meta)) expect(c.members.get(name)?.size).toBe(new Set(list).size);
		// A–Z ignoring case.
		expect(c.names).toEqual([...c.names].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: 'base' })));
	});

	it('Font Awesome: the three styles merged, one "Animals" holding every style\'s Animals', () => {
		const c = parseSetCategories(FA as RawSetCategories);
		const solid = (faSolidMeta as { categories: Record<string, string[]> }).categories;
		const animals = c.members.get('Animals')!;
		expect([...animals].filter((n) => n.startsWith('fa6-solid:'))).toHaveLength(solid.Animals.length);
		// Arrows is in solid and regular: both styles' icons, each its own icon.
		const arrows = [...c.members.get('Arrows')!];
		expect(arrows.some((n) => n.startsWith('fa6-solid:'))).toBe(true);
		expect(arrows.some((n) => n.startsWith('fa6-regular:'))).toBe(true);
		// Brands' categories are there too.
		expect([...c.members.get('Payments & Shopping')!].some((n) => n.startsWith('fa6-brands:'))).toBe(true);
		expect(new Set(c.names).size).toBe(c.names.length);
	});
});

describe('counts', () => {
	const raw: RawSetCategories = { mdi: { Animal: 'cat\ndog', Nature: 'tree\ndog', Weather: 'sun' } };
	const pool = buildPackagedPool({
		dashboardNames: [],
		libraryIcons: [],
		bundled: [],
		allNames: ['mdi:cat', 'mdi:dog', 'mdi:tree', 'mdi:sun', 'mdi:home', 'mdi:server', 'simple-icons:plex']
	});
	const cats = parseSetCategories(raw);

	it('each category, All and Not in a category; an icon in two categories is counted in both', () => {
		const n = setCategoryCounts(cats, pool, 'mdi');
		expect(n.all).toBe(6);
		expect(Object.fromEntries(n.per)).toEqual({ Animal: 2, Nature: 2, Weather: 1 });
		expect(n.none).toBe(2); // home, server
		// The categories add up to more than All (dog is in two), so the note says so.
		expect([...n.per.values()].reduce((a, b) => a + b, 0) + n.none).toBeGreaterThan(n.all);
	});

	it('Font Awesome: All is the Source button\'s count, each style\'s icon its own icon', () => {
		const fa = parseSetCategories({ 'fa6-solid': { Arrows: 'up\ndown' }, 'fa6-regular': { Arrows: 'up' } });
		const faPool = buildPackagedPool({ dashboardNames: [], libraryIcons: [], bundled: [], allNames: ['fa6-solid:up', 'fa6-solid:down', 'fa6-regular:up', 'fa6-brands:x'] });
		const n = setCategoryCounts(fa, faPool, 'font-awesome');
		expect(n.all).toBe(faPool.filter((i) => i.source === 'font-awesome').length);
		expect(n.per.get('Arrows')).toBe(3);
		expect(n.none).toBe(1);
	});

	it('the real Material Design data against its full name list: Not in a category plus those in one is All', () => {
		const realPool = buildPackagedPool({ dashboardNames: [], libraryIcons: [], bundled: [], allNames: visible(mdiIcons as never, 'mdi') });
		const c = parseSetCategories(MDI as RawSetCategories);
		const n = setCategoryCounts(c, realPool, 'mdi');
		expect(n.all - n.none).toBe(c.any.size);
		expect(n.none).toBeGreaterThan(0);
	});
});

describe('the filter: AND with Search and Category', () => {
	const raw: RawSetCategories = { mdi: { Animal: 'cat\ndog', Nature: 'tree\ndog' } };
	const cats = parseSetCategories(raw);
	const pool = buildPackagedPool({
		dashboardNames: ['plex'],
		libraryIcons: [{ id: 'p', name: 'Paw', icon: 'mdi:paw', categoryId: 'animals', isPreset: true, createdAt: '' }],
		bundled: [],
		allNames: ['mdi:cat', 'mdi:dog', 'mdi:tree', 'mdi:cat-off', 'simple-icons:plex']
	});
	const keys = (l: PackagedIcon[]) => l.map((i) => i.key);

	it('a category keeps only its icons; Not in a category the rest of the set', () => {
		expect(keys(searchPackaged(pool, '', 'mdi', '', setCategoryFilter(cats, 'Animal')))).toEqual(['mdi:cat', 'mdi:dog']);
		expect(keys(searchPackaged(pool, '', 'mdi', '', setCategoryFilter(cats, NO_CATEGORY)))).toEqual(['mdi:cat-off']);
		expect(setCategoryFilter(cats, '')).toBeNull();
	});

	it('with Search', () => {
		expect(keys(searchPackaged(pool, 'dog', 'mdi', '', setCategoryFilter(cats, 'Animal')))).toEqual(['mdi:dog']);
		expect(keys(searchPackaged(pool, 'tree', 'mdi', '', setCategoryFilter(cats, 'Animal')))).toEqual([]);
	});

	it('with the main Category list: No category plus a set category is that set category; a real category is none of them', () => {
		const f = setCategoryFilter(cats, 'Nature');
		expect(keys(searchPackaged(pool, '', 'mdi', NO_CATEGORY, f))).toEqual(['mdi:dog', 'mdi:tree']);
		expect(keys(searchPackaged(pool, '', 'mdi', 'animals', f))).toEqual([]);
	});

	it('searchIcons narrows Built-in icons only; Your icons are untouched', () => {
		const library = [{ id: 'u', name: 'cat photo', icon: '', categoryId: 'uploads', imageUrl: '/icons/c.png', isPreset: false, createdAt: '' }];
		const r = searchIcons({ library, pool, query: 'cat', category: '', source: 'mdi', setFilter: setCategoryFilter(cats, 'Animal'), sort: 'name', usage: null });
		expect(r.yours.map((i) => i.id)).toEqual(['u']);
		expect(keys(r.builtIn)).toEqual(['mdi:cat']);
	});

	it('the main Category list is unchanged: its No category count still adds up with the other categories to All', () => {
		const counts = new Map<string, number>();
		for (const i of pool) if (i.categoryId) counts.set(i.categoryId, (counts.get(i.categoryId) ?? 0) + 1);
		const sum = [...counts.values()].reduce((a, b) => a + b, 0) + noCategoryCount([], pool);
		expect(sum).toBe(pool.length);
	});
});

describe('which Sources have a set drop-down', () => {
	it('only Material Design and Font Awesome', () => {
		expect(['', 'dashboard', 'preset', 'mdi', 'simple-icons', 'font-awesome'].filter((s) => isSetSource(s as never))).toEqual(['mdi', 'font-awesome']);
	});
});

describe('loading', () => {
	it('loads a Source\'s categories once', async () => {
		await loadSetCategories('font-awesome');
		const s = get(setCategories);
		expect(s['font-awesome'].state).toBe('ok');
		expect(s['font-awesome'].data?.members.has('Animals')).toBe(true);
		expect(s.mdi.state).toBe('idle');
	});

	it('a failed load is said with its reason (no data, never an empty list), and Retry reads again', async () => {
		data.fail = new Error('chunk missing');
		await loadSetCategories('mdi');
		expect(get(setCategories).mdi).toEqual({ state: 'failed', data: null, error: 'chunk missing' });
		data.fail = null;
		await loadSetCategories('mdi');
		expect(get(setCategories).mdi.state).toBe('ok');
	});

	it('an empty category list is a failure, not "no categories"', () => {
		expect(() => parseSetCategories({ mdi: {} })).toThrow('the category list is empty');
	});
});
