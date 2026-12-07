import { describe, it, expect } from 'vitest';
import { named, UNTITLED } from './untitled';

// Review 3.6c list r13, R13-5: the one helper for a name as shown; "Untitled" when it is missing or blank.
describe('named', () => {
	it('is the name, or "Untitled"', () => {
		expect(UNTITLED).toBe('Untitled');
		expect(named('Home')).toBe('Home');
		expect(named('')).toBe('Untitled');
		expect(named('   ')).toBe('Untitled');
		expect(named(undefined)).toBe('Untitled');
		expect(named(null)).toBe('Untitled');
	});
});
