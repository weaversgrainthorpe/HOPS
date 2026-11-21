import { describe, it, expect } from 'vitest';
import { iconSrc, PACKAGED_ICONS_VERSION, showChosenIcon, chosenIconOnError } from './packagedIcon';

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

// Task 115: the switched version can't be loaded (offline, not kept): the chosen icon is shown, never a broken picture.
describe('showChosenIcon / chosenIconOnError', () => {
	const img = (src: string) => {
		const el = document.createElement('img');
		el.setAttribute('src', src);
		return el;
	};
	it('switches back to the chosen icon once; the chosen icon failing is the caller\'s', () => {
		const el = img(iconSrc('/api/icons/dashboard/github.svg', 'dark'));
		expect(showChosenIcon(el, '/api/icons/dashboard/github.svg')).toBe(true);
		expect(el.getAttribute('src')).toBe(`/api/icons/dashboard/github.svg?v=${PACKAGED_ICONS_VERSION}`);
		expect(showChosenIcon(el, '/api/icons/dashboard/github.svg')).toBe(false);
		expect(showChosenIcon(img('/icons/x.png'), '/icons/x.png')).toBe(false);
		expect(showChosenIcon(img('x'), null)).toBe(false);
	});
	it('the action does it on the picture\'s error event, with the latest chosen icon', () => {
		const el = img(iconSrc('/api/icons/dashboard/pigallery2.svg', 'dark'));
		const a = chosenIconOnError(el, '/api/icons/dashboard/github.svg');
		a.update('/api/icons/dashboard/pigallery2.svg');
		el.dispatchEvent(new Event('error'));
		expect(el.getAttribute('src')).toBe(`/api/icons/dashboard/pigallery2.svg?v=${PACKAGED_ICONS_VERSION}`);
		a.destroy();
	});
});
