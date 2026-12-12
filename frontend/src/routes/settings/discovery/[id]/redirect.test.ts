import { describe, it, expect } from 'vitest';
import { isRedirect } from '@sveltejs/kit';
import { load } from './+page';

// Settings › Discovery shows the latest scan itself (phase 3.7c): an old scan's address (a bookmark, a link, the
// /latest address) goes there, as the old Tab order page's does.
describe('/settings/discovery/<id> redirects', () => {
	it.each(['42', 'latest', 'abc123'])('%s → /settings/discovery', (id) => {
		let thrown: unknown;
		try {
			(load as unknown as (e: unknown) => unknown)({ params: { id }, url: new URL(`http://h/settings/discovery/${id}`) });
		} catch (e) {
			thrown = e;
		}
		expect(isRedirect(thrown)).toBe(true);
		const r = thrown as { status: number; location: string };
		expect(r.location).toBe('/settings/discovery');
		expect([301, 302, 303, 307, 308]).toContain(r.status);
	});
});
