import { describe, it, expect } from 'vitest';
import { iconSrc, PACKAGED_ICONS_VERSION } from './packagedIcon';

describe('iconSrc', () => {
	it('versions a packaged dashboard icon', () => {
		expect(PACKAGED_ICONS_VERSION).toMatch(/\S/);
		expect(iconSrc('/api/icons/dashboard/hops.svg', null)).toBe(`/api/icons/dashboard/hops.svg?v=${PACKAGED_ICONS_VERSION}`);
	});
	it('leaves everything else alone', () => {
		for (const u of ['/icons/abc.png', '/api/icons/uploaded/x.png', 'https://g.lan/f.png', '', '/api/icons/dashboard/a.svg?v=1']) {
			expect(iconSrc(u, null)).toBe(u);
			expect(iconSrc(u, 'dark')).toBe(u);
		}
		expect(iconSrc(undefined, 'dark')).toBeUndefined();
		expect(iconSrc(null, 'light')).toBeNull();
	});
	// Task 115: the light or dark version that suits what is behind it, then versioned.
	it('draws a built-in icon in the version that suits its background', () => {
		expect(iconSrc('/api/icons/dashboard/github.svg', 'dark')).toBe(`/api/icons/dashboard/github-light.svg?v=${PACKAGED_ICONS_VERSION}`);
		expect(iconSrc('/api/icons/dashboard/github-light.svg', 'light')).toBe(`/api/icons/dashboard/github.svg?v=${PACKAGED_ICONS_VERSION}`);
		expect(iconSrc('/api/icons/dashboard/github.svg', null)).toBe(`/api/icons/dashboard/github.svg?v=${PACKAGED_ICONS_VERSION}`);
	});
});
