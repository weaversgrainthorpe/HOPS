import { describe, it, expect } from 'vitest';
import { orderCategories, sortedCategories } from './categoryOrder';

const c = (id: string, name: string) => ({ id, name });

describe('orderCategories', () => {
	it('Uploads, then Discovered, then the rest A–Z ignoring case, built-in and yours together', () => {
		const cats = [c('media', 'Media & streaming'), c('mine', 'zebra'), c('found', 'Discovered'), c('os', 'Operating systems'), c('uploads', 'Uploads'), c('a', 'apps'), c('b', 'Backups')];
		const { head, rest } = orderCategories(cats);
		expect(head.map((x) => x.name)).toEqual(['Uploads', 'Discovered']);
		expect(rest.map((x) => x.name)).toEqual(['apps', 'Backups', 'Media & streaming', 'Operating systems', 'zebra']);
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
