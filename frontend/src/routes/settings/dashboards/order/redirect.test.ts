import { describe, it, expect } from 'vitest';
import { isRedirect } from '@sveltejs/kit';
import { load } from './+page';

// The Dashboard order page moved into the Settings › Dashboards list: its old address goes there.
describe('/settings/dashboards/order redirects', () => {
	it('to Settings › Dashboards', () => {
		let thrown: unknown;
		try {
			(load as unknown as (e: unknown) => unknown)({ params: {}, url: new URL('http://h/settings/dashboards/order') });
		} catch (e) {
			thrown = e;
		}
		expect(isRedirect(thrown)).toBe(true);
		const r = thrown as { status: number; location: string };
		expect(r.location).toBe('/settings/dashboards');
		expect([301, 302, 303, 307, 308]).toContain(r.status);
	});
});
