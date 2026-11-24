import { describe, it, expect } from 'vitest';
import { isRedirect } from '@sveltejs/kit';
import { load } from './+page';

// The Tab order page became a dialog on Settings › Dashboards (Task 147): its old address goes there.
describe('/settings/dashboards/tab-order/<id> redirects', () => {
	it('to Settings › Dashboards', () => {
		let thrown: unknown;
		try {
			(load as unknown as (e: unknown) => unknown)({ params: { id: 'd1' }, url: new URL('http://h/settings/dashboards/tab-order/d1') });
		} catch (e) {
			thrown = e;
		}
		expect(isRedirect(thrown)).toBe(true);
		const r = thrown as { status: number; location: string };
		expect(r.location).toBe('/settings/dashboards');
		expect([301, 302, 303, 307, 308]).toContain(r.status);
	});
});
