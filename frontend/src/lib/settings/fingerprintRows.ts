import type { Fingerprint } from '$lib/utils/api';

export type FingerprintSourceFilter = 'all' | 'builtin' | 'added' | 'imported';

/**
 * Rows matching the query (name, category slug or label) and the source filter. Never by the site
 * icon's number: it is internal (Task 89); only a "Known as" link filters by it (exactHash on the page). `categoryLabel`
 * names a category from the server's list ($lib/settings/discoveryCategories).
 */
export function filterFingerprints(
	rows: Fingerprint[],
	q: string,
	source: FingerprintSourceFilter,
	categoryLabel: (slug: string) => string = (s) => s
): Fingerprint[] {
	const needle = q.trim().toLowerCase();
	return rows.filter((r) => {
		if (source !== 'all' && r.source !== source) return false;
		if (!needle) return true;
		return (
			r.name.toLowerCase().includes(needle) ||
			String(r.category).toLowerCase().includes(needle) ||
			categoryLabel(String(r.category)).toLowerCase().includes(needle)
		);
	});
}
