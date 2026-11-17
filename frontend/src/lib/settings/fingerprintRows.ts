import { categoryLabel, type Fingerprint } from '$lib/utils/api';

export type FingerprintSourceFilter = 'all' | 'builtin' | 'added' | 'imported';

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
