import { describe, it, expect } from 'vitest';
import { clearLabel, nothingMatches } from './noMatch';

describe('no-match wording (Task 67, audit 2 L1)', () => {
	it('names the search, then each filter that is on', () => {
		expect(nothingMatches(' router ')).toBe('Nothing matches "router".');
		expect(nothingMatches('router', ['', 'Network'])).toBe('Nothing matches "router" in Network.');
		expect(nothingMatches('', ['Network'])).toBe('Nothing matches this filter.');
		expect(nothingMatches('', ['Network', 'Material Design'])).toBe('Nothing matches these filters.');
	});

	it('Clear search for a search alone, Clear filters once something is chosen', () => {
		expect(clearLabel()).toBe('Clear search');
		expect(clearLabel(['', ''])).toBe('Clear search');
		expect(clearLabel(['Network'])).toBe('Clear filters');
	});

});
