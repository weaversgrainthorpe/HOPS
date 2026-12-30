import { describe, it, expect, vi } from 'vitest';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { scriptRuns } from './runs';

// The page's runs follow the page's sign-in: signing out takes every signed-in-only run off at once (I2).
describe('scriptRuns and signing out', () => {
	it('true → false calls signedOut once; false → true and staying signed out do not', () => {
		isAuthenticated.set(true);
		const r = scriptRuns();
		const spy = vi.spyOn(r, 'signedOut');
		isAuthenticated.set(false);
		expect(spy).toHaveBeenCalledTimes(1);
		isAuthenticated.set(false);
		isAuthenticated.set(true);
		expect(spy).toHaveBeenCalledTimes(1);
		isAuthenticated.set(false);
		expect(spy).toHaveBeenCalledTimes(2);
	});
});
