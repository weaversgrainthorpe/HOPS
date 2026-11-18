import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { DEFAULT_PAGE_SIZE, PAGE_SIZES, pageKeepingFirstRow, pagerShows, paginate, readPageSize, writePageSize } from './pager';

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('rows per page', () => {
	it('offers 25, 50, 100 and 200, 50 by default', () => {
		expect(PAGE_SIZES).toEqual([25, 50, 100, 200]);
		expect(DEFAULT_PAGE_SIZE).toBe(50);
		expect(readPageSize('a')).toBe(50);
	});

	it('remembers each list’s choice in this browser, separately', () => {
		writePageSize('a', 200);
		writePageSize('b', 25);
		expect(readPageSize('a')).toBe(200);
		expect(readPageSize('b')).toBe(25);
		expect(readPageSize('c')).toBe(50);
	});

	it('a stored value that is not one of the sizes is read as 50', () => {
		localStorage.setItem('hops-rows-per-page:a', '7');
		expect(readPageSize('a')).toBe(50);
		localStorage.setItem('hops-rows-per-page:a', 'junk');
		expect(readPageSize('a')).toBe(50);
	});

	it('storage that throws: reads 50 and the write does not throw', () => {
		vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
			throw new Error('denied');
		});
		vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
			throw new Error('denied');
		});
		expect(readPageSize('a')).toBe(50);
		expect(() => writePageSize('a', 100)).not.toThrow();
	});
});

describe('paginate', () => {
	const list = Array.from({ length: 101 }, (_, i) => i);
	it('slices a page, clamps it, and defaults to 50 rows', () => {
		expect(paginate(list, 1)).toMatchObject({ page: 1, pages: 3, start: 1, end: 50, total: 101 });
		expect(paginate(list, 3)).toMatchObject({ page: 3, start: 101, end: 101, items: [100] });
		expect(paginate(list, 9, 25).page).toBe(5);
		expect(paginate([], 2)).toMatchObject({ page: 1, pages: 1, start: 0, end: 0, items: [] });
	});
});

describe('pageKeepingFirstRow', () => {
	it('shows the page that holds the row that was first on screen', () => {
		// Page 3 of 25 starts at row 51: at 50 rows it is on page 2, at 100 on page 1, at 200 on page 1.
		expect(pageKeepingFirstRow(3, 25, 50, 300)).toBe(2);
		expect(pageKeepingFirstRow(3, 25, 100, 300)).toBe(1);
		// Page 2 of 100 starts at row 101: at 25 rows it is page 5.
		expect(pageKeepingFirstRow(2, 100, 25, 300)).toBe(5);
		expect(pageKeepingFirstRow(1, 50, 200, 0)).toBe(1);
	});
});

describe('pagerShows (Task 67, audit 2 L2)', () => {
	it('one rule: a list pages only when it is longer than the smallest page size (25)', () => {
		expect(pagerShows(0)).toBe(false);
		expect(pagerShows(25)).toBe(false);
		expect(pagerShows(26)).toBe(true);
	});
});
