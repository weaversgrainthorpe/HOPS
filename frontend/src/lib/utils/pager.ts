/**
 * The shared pager's logic (shared/Pager.svelte): rows per page 25 / 50 / 100 / 200, 50 by default,
 * remembered per list in this browser. The choice is a viewer convenience: every storage read and
 * write is in try/catch, so a browser with no storage (or one that throws) still pages, at 50.
 */

export const PAGE_SIZES: readonly number[] = [25, 50, 100, 200];
export const DEFAULT_PAGE_SIZE = 50;

const KEY_PREFIX = 'hops-rows-per-page:';

/**
 * THE rule for when a list pages (Task 67, consistency audit 2 L2): the pager shows only when the
 * (filtered) list is longer than the smallest page size, so one short page never shows "Showing 1–12
 * of 12" and Rows per page. Every paged list asks this (shared/Pager.svelte does).
 */
export function pagerShows(total: number): boolean {
	return total > PAGE_SIZES[0];
}

/** The rows per page this browser chose for the list `listKey`, else 50. */
export function readPageSize(listKey: string): number {
	try {
		const v = Number(localStorage.getItem(KEY_PREFIX + listKey));
		return PAGE_SIZES.includes(v) ? v : DEFAULT_PAGE_SIZE;
	} catch {
		return DEFAULT_PAGE_SIZE;
	}
}

/** Remembers the choice for `listKey`; a browser that refuses only forgets it (the list still pages). */
export function writePageSize(listKey: string, size: number): void {
	try {
		localStorage.setItem(KEY_PREFIX + listKey, String(size));
	} catch {
		// nsf: allow With no storage here, the choice lasts until the page is left.
	}
}

export interface Page<T> {
	items: T[];
	/** 1-based, clamped to the pages there are. */
	page: number;
	pages: number;
	/** 1-based positions of the first and last row shown (0 when empty). */
	start: number;
	end: number;
	total: number;
}

/** One page of `list` (1-based `page`, clamped). */
export function paginate<T>(list: readonly T[], page: number, size = DEFAULT_PAGE_SIZE): Page<T> {
	const total = list.length;
	const per = Math.max(1, Math.floor(size) || DEFAULT_PAGE_SIZE);
	const pages = Math.max(1, Math.ceil(total / per));
	const p = Math.min(Math.max(1, Math.floor(page) || 1), pages);
	const from = (p - 1) * per;
	const items = list.slice(from, from + per);
	return { items, page: p, pages, start: items.length ? from + 1 : 0, end: from + items.length, total };
}

/**
 * The page to show after the rows per page change from `oldSize` to `newSize`: the one holding the
 * row that was first on screen, so it stays in view (page 1 when nothing was shown).
 */
export function pageKeepingFirstRow(page: number, oldSize: number, newSize: number, total: number): number {
	if (total <= 0 || newSize <= 0) return 1;
	const first = Math.min(Math.max(0, (Math.max(1, page) - 1) * oldSize), total - 1);
	return Math.floor(first / newSize) + 1;
}
