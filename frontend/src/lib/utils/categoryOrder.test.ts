import { describe, it, expect } from 'vitest';
import { orderCategories, sortedCategories, BRANDS_CATEGORY, BRANDS_LABEL, BUILT_IN_GROUPS, builtInGroupOptions, categoryPhrase, filterCategoryName, isBuiltInGroup, NO_CATEGORY, SYMBOLS_CATEGORY } from './categoryOrder';

const c = (id: string, name: string) => ({ id, name });

describe('orderCategories', () => {
	it('Uploads, then Discovered, then the rest A–Z ignoring case, built-in and yours together', () => {
		const cats = [c('media', 'Media & Streaming'), c('mine', 'zebra'), c('found', 'Discovered'), c('os', 'Operating Systems'), c('uploads', 'Uploads'), c('a', 'apps'), c('b', 'Backups')];
		const { head, rest } = orderCategories(cats);
		expect(head.map((x) => x.name)).toEqual(['Uploads', 'Discovered']);
		expect(rest.map((x) => x.name)).toEqual(['apps', 'Backups', 'Media & Streaming', 'Operating Systems', 'zebra']);
		expect(sortedCategories(cats).map((x) => x.id)).toEqual(['uploads', 'found', 'a', 'b', 'media', 'os', 'mine']);
	});

	it('a missing Uploads or Discovered is skipped; nothing is lost or repeated', () => {
		const { head, rest } = orderCategories([c('x', 'b'), c('found', 'Discovered'), c('y', 'A')]);
		expect(head.map((x) => x.id)).toEqual(['found']);
		expect(rest.map((x) => x.id)).toEqual(['y', 'x']);
		expect(orderCategories([]).head).toEqual([]);
	});

	it('the head follows the built-in ids, never the names (a renamed one still leads)', () => {
		const { head } = orderCategories([c('found', 'Aaa'), c('uploads', 'Zzz')]);
		expect(head.map((x) => x.id)).toEqual(['uploads', 'found']);
	});
});

describe('Brands and the filter names (Task 150)', () => {
	it('"Brands (built-in)" only when one of yours is called Brands too (any case)', () => {
		expect(filterCategoryName(BRANDS_CATEGORY, [{ id: 'm', name: 'Media' }])).toBe(BRANDS_LABEL);
		expect(filterCategoryName(BRANDS_CATEGORY, [{ id: 'b', name: ' brands ' }])).toBe('Brands (built-in)');
	});
	it('names the reserved values in words', () => {
		const cats = [{ id: 'm', name: 'Media' }];
		expect(filterCategoryName(NO_CATEGORY, cats)).toBe('No category');
		expect(filterCategoryName(BRANDS_CATEGORY, cats)).toBe('Brands');
		expect(filterCategoryName('m', cats)).toBe('Media');
		expect(categoryPhrase(NO_CATEGORY, cats)).toBe('icons with no category');
		expect(categoryPhrase('', cats)).toBe('');
	});
});

describe('Symbols and the built-in groups table (Task 153)', () => {
	it('Brands and Symbols, each a reserved value, "(built-in)" on a name clash (any case, trimmed)', () => {
		expect(BUILT_IN_GROUPS.map((g) => g.id)).toEqual([BRANDS_CATEGORY, SYMBOLS_CATEGORY]);
		expect(isBuiltInGroup(SYMBOLS_CATEGORY)).toBe(true);
		expect(isBuiltInGroup(NO_CATEGORY)).toBe(false);
		expect(isBuiltInGroup('media')).toBe(false);
		expect(builtInGroupOptions([{ name: 'Media' }])).toEqual([
			{ id: BRANDS_CATEGORY, name: 'Brands' },
			{ id: SYMBOLS_CATEGORY, name: 'Symbols' }
		]);
		expect(builtInGroupOptions([{ name: ' SYMBOLS ' }])).toEqual([
			{ id: BRANDS_CATEGORY, name: 'Brands' },
			{ id: SYMBOLS_CATEGORY, name: 'Symbols (built-in)' }
		]);
	});
	it('names Symbols in words, never the reserved value', () => {
		const cats = [{ id: 'm', name: 'Media' }];
		expect(filterCategoryName(SYMBOLS_CATEGORY, cats)).toBe('Symbols');
		expect(categoryPhrase(SYMBOLS_CATEGORY, cats)).toBe('Symbols');
		expect(categoryPhrase(SYMBOLS_CATEGORY, [{ id: 's', name: 'symbols' }])).toBe('Symbols (built-in)');
	});
});
