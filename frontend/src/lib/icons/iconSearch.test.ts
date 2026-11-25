import { describe, it, expect } from 'vitest';
import { noCategoryCount, searchIcons, topIcons } from './iconSearch';
import { NO_CATEGORY } from '$lib/utils/categoryOrder';
import { categoryCounts, isUploadedIcon } from './iconManage';
import { brandsCount, packagedCategoryCounts, symbolsCount } from './packagedIcons';
import { buildPackagedPool } from './packagedIcons';
import type { Icon } from '$lib/utils/api';
import type { IconUsage } from './iconManage';

// THE icon search (Task 68b): Settings › Icons and the icon picker both draw IconList, which calls
// searchIcons, so a query gives the same icons, in the same order, from the same sources in both.

const row = (id: string, name: string, extra: Partial<Icon> = {}): Icon => ({
	id,
	name,
	icon: '',
	categoryId: 'uploads',
	isPreset: false,
	createdAt: '',
	...extra
});

const library: Icon[] = [
	row('plex', 'Plex', { imageUrl: '/api/icons/dashboard/plex.svg', categoryId: 'media', isPreset: true }),
	row('lab', 'Lab test bench', { imageUrl: '/icons/lab.png' }),
	row('tube', 'Test tube photo', { imageUrl: '/icons/tube.png', categoryId: 'media' }),
	row('garden', 'Garden', { imageUrl: '/icons/garden.png' })
];

const pool = buildPackagedPool({
	dashboardNames: ['plex', 'speedtest-tracker'],
	libraryIcons: library,
	bundled: ['mdi:server', 'mdi:test-tube'],
	allNames: ['mdi:server', 'mdi:test-tube', 'mdi:test-tube-off', 'mdi:test-tube-empty', 'simple-icons:vitest']
});

const usage: IconUsage = {
	icons: { garden: [{ kind: 'tile', dashboard: 'Home', dashboardPath: 'home', tab: 'Lab', name: 'Sprinklers' } as never] },
	packaged: { images: {}, names: {} }
} as unknown as IconUsage;

const base = { library, pool, query: '', category: '', source: '' as const, sort: 'name' as const, usage: null };

describe('searchIcons: one search for Settings › Icons and the icon picker', () => {
	it('"test-tube" finds the Material Design icons, in the page or not, as Settings › Icons does', () => {
		const r = searchIcons({ ...base, query: 'test-tube' });
		expect(r.builtIn.map((i) => i.key)).toEqual(['mdi:test-tube', 'mdi:test-tube-off', 'mdi:test-tube-empty']);
		expect(r.builtIn.find((i) => i.key === 'mdi:test-tube')).toMatchObject({ source: 'mdi' });
		expect(r.builtIn.find((i) => i.key === 'mdi:test-tube-off')).toMatchObject({ source: 'mdi' });
	});

	it('searches every source at once: Your icons, Dashboard Icons, Material Design and Simple Icons', () => {
		const r = searchIcons({ ...base, query: 'test' });
		expect(r.yours.map((i) => i.id)).toEqual(['lab', 'tube']);
		expect(new Set(r.builtIn.map((i) => i.source))).toEqual(new Set(['dashboard', 'mdi', 'simple-icons']));
	});

	it('is a pure function of its inputs: the same query gives the same icons in the same order', () => {
		const q = { ...base, query: 'te', usage };
		expect(searchIcons(q)).toEqual(searchIcons({ ...q }));
	});

	it('Category narrows both sections; Source narrows the built-in icons only', () => {
		const r = searchIcons({ ...base, query: '', category: 'media' });
		expect(r.yours.map((i) => i.id)).toEqual(['tube']);
		expect(r.builtIn.map((i) => i.key)).toEqual(['dashboard:plex']);
		const s = searchIcons({ ...base, query: 'test', source: 'simple-icons' });
		expect(s.yours.map((i) => i.id)).toEqual(['lab', 'tube']);
		expect(s.builtIn.map((i) => i.key)).toEqual(['simple-icons:vitest']);
	});

	it('finds one of Your icons by a place that uses it, when where icons are used is known', () => {
		expect(searchIcons({ ...base, query: 'sprinklers', usage }).yours.map((i) => i.id)).toEqual(['garden']);
		expect(searchIcons({ ...base, query: 'sprinklers' }).yours).toEqual([]);
	});
});

describe('topIcons: the icon editor\'s name box is the same search', () => {
	it('offers the first results of searchIcons, in its order (Your icons, then built-in), with the set (Task 171: no online state, every icon works with no internet)', () => {
		const q = { ...base, query: 'test' };
		const r = searchIcons(q);
		const listOrder = [...r.yours.map((i) => `yours:${i.id}`), ...r.builtIn.map((i) => i.key)].slice(0, 5);
		const hits = topIcons(q);
		expect(hits.map((h) => h.key)).toEqual(listOrder);
		expect(hits[0]).toMatchObject({ source: 'Your icons', imageUrl: '/icons/lab.png' });
		expect(hits.some((h) => 'offline' in h)).toBe(false);
		const tube = topIcons({ ...base, query: 'test-tube' });
		expect(tube.find((h) => h.key === 'mdi:test-tube-off')).toMatchObject({ icon: 'mdi:test-tube-off', source: 'Material Design' });
		expect(topIcons({ ...base, query: '  ' })).toEqual([]);
	});
});

describe('No category (Task 148)', () => {
	const uploads = library.filter(isUploadedIcon);
	const withNone = [...library, row('loose', 'Loose', { imageUrl: '/icons/loose.png', categoryId: '' })];

	it('filters to exactly the icons with no category, in both sections', () => {
		const r = searchIcons({ ...base, library: withNone, category: NO_CATEGORY });
		expect(r.yours.map((i) => i.id)).toEqual(['loose']);
		expect(r.builtIn.length).toBeGreaterThan(0);
		expect(r.builtIn.every((i) => !i.categoryId)).toBe(true);
		// A real category still filters as before, and no icon is in both.
		const media = searchIcons({ ...base, category: 'media' });
		expect(media.yours.map((i) => i.id)).toEqual(['tube']);
		expect(media.builtIn.every((i) => i.categoryId === 'media')).toBe(true);
	});

	it('the options add up to All categories: every icon is in exactly one option', () => {
		const ups = withNone.filter(isUploadedIcon);
		const per = packagedCategoryCounts({ dashboardNames: ['plex', 'speedtest-tracker'], libraryIcons: withNone });
		for (const [id, n] of categoryCounts(ups)) per.set(id, (per.get(id) ?? 0) + n);
		// Brands (Task 150) holds the brand icons and Symbols (Task 153) the symbols, which left No category.
		let sum = noCategoryCount(ups, pool) + brandsCount(pool) + symbolsCount(pool);
		expect(symbolsCount(pool)).toBeGreaterThan(0);
		for (const [id, n] of per) if (id) sum += n;
		expect(sum).toBe(ups.length + pool.length);
		// And the count is what the filter lists.
		const r = searchIcons({ ...base, library: withNone, category: NO_CATEGORY });
		expect(r.yours.length + r.builtIn.length).toBe(noCategoryCount(ups, pool));
		expect(uploads.length).toBeGreaterThan(0);
	});
});
