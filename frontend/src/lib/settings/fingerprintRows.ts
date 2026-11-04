import { categoryLabel, type Fingerprint } from '$lib/utils/api';

export type FingerprintSourceFilter = 'all' | 'builtin' | 'added' | 'imported';

export const PAGE_SIZE = 100;

/** Rows matching the query (name, hash, category slug or label) and the source filter. */
export function filterFingerprints(rows: Fingerprint[], q: string, source: FingerprintSourceFilter): Fingerprint[] {
	const needle = q.trim().toLowerCase();
	return rows.filter((r) => {
		if (source !== 'all' && r.source !== source) return false;
		if (!needle) return true;
		return (
			r.name.toLowerCase().includes(needle) ||
			String(r.hash).includes(needle) ||
			String(r.category).toLowerCase().includes(needle) ||
			categoryLabel(String(r.category)).toLowerCase().includes(needle)
		);
	});
}

/** One zero-based page of rows. */
export function pageOf<T>(rows: T[], page: number, size = PAGE_SIZE): T[] {
	const p = Math.max(0, page);
	return rows.slice(p * size, p * size + size);
}

export function pageCount(total: number, size = PAGE_SIZE): number {
	return Math.max(1, Math.ceil(total / size));
}
