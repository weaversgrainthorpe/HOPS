import { describe, it, expect } from 'vitest';
import { iconSrc, PACKAGED_ICONS_VERSION, showChosenIcon, chosenIconOnError } from './packagedIcon';
import { GENERIC_ICON_PICTURE } from './hopsPicture';

describe('iconSrc', () => {
	it('versions a packaged dashboard icon', () => {
		expect(PACKAGED_ICONS_VERSION).toMatch(/\S/);
		expect(iconSrc('/api/icons/dashboard/hops.svg', null)).toBe(`/api/icons/dashboard/hops.svg?v=${PACKAGED_ICONS_VERSION}`);
	});
	// Task 166 (owner, NE17): an icon HOPS couldn't copy (still a web address) is never loaded from the
	// other site: HOPS's plain icon, a picture inside the page, is drawn instead.
	it('draws HOPS\'s plain icon for anything that isn\'t HOPS\'s own picture', () => {
		for (const u of ['https://g.example.com/f.png', 'http://192.0.2.1/x.png', 'HTTPS://A.EXAMPLE/B.PNG', '//example.com/a.png', '/\\example.com/a.png', 'ftp://example.com/a.png', 'icons/relative.png']) {
			expect(iconSrc(u, null)).toBe(GENERIC_ICON_PICTURE);
			expect(iconSrc(u, 'dark')).toBe(GENERIC_ICON_PICTURE);
		}
		expect(GENERIC_ICON_PICTURE.startsWith('data:image/svg+xml,')).toBe(true);
		expect(iconSrc('data:image/png;base64,AAAA', null)).toBe('data:image/png;base64,AAAA');
	});
	it('leaves HOPS\'s own pictures alone', () => {
		for (const u of ['/pictures/abc.png', '/api/icons/uploaded/x.png', '', '/api/icons/dashboard/a.svg?v=1']) {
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
		expect(showChosenIcon(img('/pictures/x.png'), '/pictures/x.png')).toBe(false);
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
