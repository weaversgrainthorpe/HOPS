import { describe, it, expect } from 'vitest';
import { iconSrc, PACKAGED_ICONS_VERSION } from './packagedIcon';

describe('iconSrc', () => {
	it('versions a packaged dashboard icon', () => {
		expect(PACKAGED_ICONS_VERSION).toMatch(/\S/);
		expect(iconSrc('/api/icons/dashboard/hops.svg')).toBe(`/api/icons/dashboard/hops.svg?v=${PACKAGED_ICONS_VERSION}`);
	});
	it('leaves everything else alone', () => {
		for (const u of ['/icons/abc.png', '/api/icons/uploaded/x.png', 'https://g.lan/f.png', '', '/api/icons/dashboard/a.svg?v=1']) {
			expect(iconSrc(u)).toBe(u);
		}
		expect(iconSrc(undefined)).toBeUndefined();
		expect(iconSrc(null)).toBeNull();
	});
});
