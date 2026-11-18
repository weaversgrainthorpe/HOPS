/**
 * The no-match sentence and its button for a list (Task 67, consistency audit 2 L1), shown by
 * shared/EmptyState.svelte: "Nothing matches …" with Clear search when only a search was typed, or
 * Clear filters when something was chosen too (that button resets both).
 */

/**
 * `search` is what was typed; `chosen` names each filter that is on ('' for one that is off).
 * "Nothing matches "router" in Network." / "Nothing matches this filter." / "Nothing matches these filters."
 */
export function nothingMatches(search: string, chosen: readonly string[] = []): string {
	const q = search.trim();
	const on = chosen.filter(Boolean);
	if (q) return `Nothing matches "${q}"${on.map((c) => ` in ${c}`).join('')}.`;
	return on.length > 1 ? 'Nothing matches these filters.' : 'Nothing matches this filter.';
}

/** The button's word: Clear filters when a filter other than the search is on, else Clear search. */
export function clearLabel(chosen: readonly string[] = []): 'Clear search' | 'Clear filters' {
	return chosen.some(Boolean) ? 'Clear filters' : 'Clear search';
}
