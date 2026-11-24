import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// Material Design's and Font Awesome's own categories (Task 149): parsed from the data HOPS ships
// (generated from the packages' metadata.json), merged across Font Awesome's three styles, counted
// against the same pool the Source buttons count, and ANDed with Search and Category.

const data = vi.hoisted(() => ({ fail: null as Error | null, calls: [] as string[] }));
vi.mock('./setCategoryData', async () => {
	const real = await vi.importActual<typeof import('./setCategoryData')>('./setCategoryData');
	return {
		importSetCategories: (s: 'mdi' | 'font-awesome' | 'dashboard') => {
			data.calls.push(s);
			return data.fail ? Promise.reject(data.fail) : real.importSetCategories(s);
		}
	};
});

import { SET_CATEGORIES as MDI } from './set-categories-mdi';
import { SET_CATEGORIES as FA } from './set-categories-fa';
import {
	builtInFilterPhrases,
	isSetSource,
	loadSetCategories,
	parseSetCategories,
	resetSetCategories,
	setCategories,
	setCategoryCounts,
	setCategoryFilter,
	type RawSetCategories
} from './setCategories';
import { brandsCount, buildPackagedPool, packagedCategoryCounts, searchPackaged, symbolsCount, type PackagedIcon } from './packagedIcons';
import { SET_CATEGORIES as DASHBOARD } from './set-categories-dashboard';
import { noCategoryCount, searchIcons } from './iconSearch';
import { BRANDS_CATEGORY, NO_CATEGORY, SYMBOLS_CATEGORY } from '$lib/utils/categoryOrder';
import mdiMeta from '@iconify-json/mdi/metadata.json';
import mdiIcons from '@iconify-json/mdi/icons.json';
import faSolidMeta from '@iconify-json/fa6-solid/metadata.json';

const visible = (icons: { icons: Record<string, { hidden?: boolean }> }, prefix: string) =>
	Object.entries(icons.icons)
		.filter(([, d]) => !d.hidden)
		.map(([n]) => `${prefix}:${n}`);

beforeEach(() => {
	data.fail = null;
	data.calls = [];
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

	it('with the main Category list: Symbols plus a set category is that set category; No category and a real category are none of them', () => {
		const f = setCategoryFilter(cats, 'Nature');
		// Material Design icons are in Symbols (Task 153), not No category.
		expect(keys(searchPackaged(pool, '', 'mdi', SYMBOLS_CATEGORY, f))).toEqual(['mdi:dog', 'mdi:tree']);
		expect(keys(searchPackaged(pool, '', 'mdi', NO_CATEGORY, f))).toEqual([]);
		expect(keys(searchPackaged(pool, '', 'mdi', 'animals', f))).toEqual([]);
	});

	it('searchIcons narrows Built-in icons only; Your icons are untouched', () => {
		const library = [{ id: 'u', name: 'cat photo', icon: '', categoryId: 'uploads', imageUrl: '/icons/c.png', isPreset: false, createdAt: '' }];
		const r = searchIcons({ library, pool, query: 'cat', category: '', source: 'mdi', setFilter: setCategoryFilter(cats, 'Animal'), sort: 'name', usage: null });
		expect(r.yours.map((i) => i.id)).toEqual(['u']);
		expect(keys(r.builtIn)).toEqual(['mdi:cat']);
	});

	it('each main Category option ANDed with a set category: literal lists (and the main list adds up)', () => {
		const f = setCategoryFilter(cats, 'Nature')!;
		expect(keys(searchPackaged(pool, '', 'mdi', '', f))).toEqual(['mdi:dog', 'mdi:tree']);
		expect(keys(searchPackaged(pool, '', 'mdi', SYMBOLS_CATEGORY, f))).toEqual(['mdi:dog', 'mdi:tree']);
		expect(keys(searchPackaged(pool, '', 'mdi', NO_CATEGORY, f))).toEqual([]);
		expect(keys(searchPackaged(pool, '', 'mdi', 'animals', f))).toEqual([]);
		// Font Awesome: Games holds a brand and a solid icon; Brands keeps the brand, Symbols the other (Task 153), No category neither.
		const fa = parseSetCategories({ 'fa6-brands': { Games: 'steam' }, 'fa6-solid': { Games: 'dice' } });
		const faPool = buildPackagedPool({ dashboardNames: [], libraryIcons: [], bundled: [], allNames: ['fa6-brands:steam', 'fa6-brands:github', 'fa6-solid:dice', 'fa6-solid:cat'] });
		const games = setCategoryFilter(fa, 'Games')!;
		expect(keys(searchPackaged(faPool, '', 'font-awesome', '', games))).toEqual(['fa6-brands:steam', 'fa6-solid:dice']);
		expect(keys(searchPackaged(faPool, '', 'font-awesome', BRANDS_CATEGORY, games))).toEqual(['fa6-brands:steam']);
		expect(keys(searchPackaged(faPool, '', 'font-awesome', SYMBOLS_CATEGORY, games))).toEqual(['fa6-solid:dice']);
		expect(keys(searchPackaged(faPool, '', 'font-awesome', NO_CATEGORY, games))).toEqual([]);
		// Dashboard Icons: plex has a library row (Media), docker none.
		const dash = parseSetCategories({ dashboard: { Media: 'plex\ndocker' } });
		const dPool = buildPackagedPool({
			dashboardNames: ['docker', 'plex'],
			libraryIcons: [{ id: 'px', name: 'Plex', icon: '', imageUrl: '/api/icons/dashboard/plex.svg', categoryId: 'media', isPreset: true, createdAt: '' }],
			bundled: [],
			allNames: []
		});
		const media = setCategoryFilter(dash, 'Media')!;
		expect(keys(searchPackaged(dPool, '', 'dashboard', NO_CATEGORY, media))).toEqual(['dashboard:docker']);
		expect(keys(searchPackaged(dPool, '', 'dashboard', 'media', media))).toEqual(['dashboard:plex']);
		// The main list's options add up to every built-in icon: categories, Brands, Symbols and No category.
		const per = packagedCategoryCounts({ dashboardNames: ['plex'], libraryIcons: [{ id: 'p', name: 'Paw', icon: 'mdi:paw', categoryId: 'animals', isPreset: true, createdAt: '' }] });
		const sum = [...per.values()].reduce((a, b) => a + b, 0) + brandsCount(pool) + symbolsCount(pool) + noCategoryCount([], pool);
		expect(sum).toBe(pool.length);
	});
});

describe('which Sources have a set drop-down', () => {
	it('Material Design, Font Awesome and (Task 150) Dashboard Icons', () => {
		expect(['', 'dashboard', 'preset', 'mdi', 'simple-icons', 'font-awesome'].filter((s) => isSetSource(s as never))).toEqual(['dashboard', 'mdi', 'font-awesome']);
	});
});

describe('loading', () => {
	it('loads a Source\'s categories once', async () => {
		await Promise.all([loadSetCategories('font-awesome'), loadSetCategories('font-awesome')]);
		await loadSetCategories('font-awesome');
		expect(data.calls).toEqual(['font-awesome']);
		const s = get(setCategories);
		expect(s['font-awesome'].state).toBe('ok');
		expect(s['font-awesome'].data?.members.has('Animals')).toBe(true);
		expect(s.mdi.state).toBe('idle');
		expect(s.dashboard.state).toBe('idle');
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

describe('Dashboard Icons (Task 150)', () => {
	const shipped = new Set(
		readdirSync(resolve(__dirname, '../../../../backend/internal/assets/dashboard-icons'))
			.filter((f) => /\.svg(\.gz)?$/.test(f))
			.map((f) => f.replace(/\.svg(\.gz)?$/, ''))
	);

	it('the shipped data names only icons HOPS ships, under tidied names, nothing else from the upstream file', () => {
		const c = parseSetCategories(DASHBOARD as RawSetCategories);
		expect(Object.keys(DASHBOARD)).toEqual(['dashboard']);
		expect(c.names.length).toBeGreaterThan(50);
		const missing = [...c.any].map((k) => k.slice('dashboard:'.length)).filter((n) => !shipped.has(n));
		expect(
			missing,
			'the Dashboard Icons categories are out of date (these icons are no longer shipped): re-run frontend/scripts/generate-dashboard-icon-categories.mjs with a fresh metadata.json'
		).toEqual([]);
		expect(c.names).toContain('Developer tools');
		expect(c.names).toContain('AI & LLM platforms');
		// Merged: one Media, one Home automation.
		expect(c.names.filter((n) => n.toLowerCase() === 'media')).toEqual(['Media']);
		expect(c.names.every((n) => !n.includes('-') || n.startsWith('E-commerce'))).toBe(true);
		const text = readFileSync(resolve(__dirname, 'set-categories-dashboard.ts'), 'utf8');
		// Never the contributors' names or emails, nor anything else of theirs.
		expect(text).not.toMatch(/author|timestamp|[\w.+-]+@[\w-]+\.[a-z]{2,}/i);
	});

	it('counts against the shipped list (light and dark files their own icons): All is the Source count, in one or none', () => {
		const pool = buildPackagedPool({ dashboardNames: [...shipped].filter((n) => n !== 'assetgrid'), libraryIcons: [], bundled: [], allNames: [] });
		const c = parseSetCategories(DASHBOARD as RawSetCategories);
		const n = setCategoryCounts(c, pool, 'dashboard');
		expect(n.all).toBe(pool.filter((i) => i.source === 'dashboard').length);
		expect(n.all - n.none).toBe(c.any.size);
		expect(n.none).toBeGreaterThan(0);
		const f = setCategoryFilter(c, 'Media')!;
		expect(searchPackaged(pool, '', 'dashboard', '', f).length).toBe(n.per.get('Media'));
	});

	it('loads, and a failure is said, then Retry reads again', async () => {
		data.fail = new Error('offline chunk');
		await loadSetCategories('dashboard');
		expect(get(setCategories).dashboard).toEqual({ state: 'failed', data: null, error: 'offline chunk' });
		data.fail = null;
		await loadSetCategories('dashboard');
		expect(get(setCategories).dashboard.data?.members.has('Media')).toBe(true);
	});
});

describe('builtInFilterPhrases: what "Nothing matches … in" names (Task 149 review)', () => {
	const cats = [{ id: 'containers', name: 'Containers' }];
	it('in words, never a reserved value', () => {
		expect(builtInFilterPhrases('font-awesome', '', NO_CATEGORY, cats)).toEqual(['Font Awesome icons not in a category', '']);
		expect(builtInFilterPhrases('font-awesome', '', 'Animals', cats)).toEqual(['Font Awesome › Animals', '']);
		// The main list's No category narrows too (it leaves out brands, and Dashboard Icons with a library row), so it is named.
		expect(builtInFilterPhrases('font-awesome', NO_CATEGORY, 'Games', cats)).toEqual(['Font Awesome › Games', 'icons with no category']);
		expect(builtInFilterPhrases('dashboard', NO_CATEGORY, 'Media', cats)).toEqual(['Dashboard Icons › Media', 'icons with no category']);
		expect(builtInFilterPhrases('font-awesome', BRANDS_CATEGORY, NO_CATEGORY, cats)).toEqual(['Font Awesome icons not in a category', 'Brands']);
		expect(builtInFilterPhrases('mdi', NO_CATEGORY, '', cats)).toEqual(['Material Design icons with no category']);
		expect(builtInFilterPhrases('', NO_CATEGORY, '', cats)).toEqual(['icons with no category']);
		expect(builtInFilterPhrases('', BRANDS_CATEGORY, '', cats)).toEqual(['', 'Brands']);
		expect(builtInFilterPhrases('simple-icons', 'containers', '', cats)).toEqual(['Simple Icons', 'Containers']);
	});
});
