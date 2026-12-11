import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import OneIcon from './OneIcon.svelte';

// A Discovery category's chip (PromoteDialog, a Discovery row's category) draws the category's icon pointer from its
// entry (phase 3.7b b13): never a blank for a picture it can't draw, never another site.
describe('OneIcon', () => {
	it('one of your pictures is drawn from its entry; one with no picture is HOPS\'s plain icon', () => {
		const a = render(OneIcon, { props: { icon: { ref: 'yours:3', name: 'Lab pic', address: '/pictures/abc.png' }, size: 16 } });
		expect(a.container.querySelector('img')?.getAttribute('src')).toBe('/pictures/abc.png');
		const b = render(OneIcon, { props: { icon: { ref: 'yours:4' }, size: 16 } });
		expect(b.container.querySelector('[data-one-icon="name"]')?.getAttribute('data-drawn')).toBe('mdi:application');
		expect(b.container.querySelector('img')).toBeNull();
	});
	it('a built-in app icon is its packaged picture; a set icon is drawn by its name', () => {
		const a = render(OneIcon, { props: { icon: { ref: 'app:proxmox' }, size: 16 } });
		// (iconSrc picks the variant that shows on the theme's backdrop.)
		expect(a.container.querySelector('img')?.getAttribute('src')).toMatch(/^\/api\/icons\/dashboard\/proxmox(-light|-dark)?\.svg/);
		const b = render(OneIcon, { props: { icon: { ref: 'mdi:server' }, size: 16 } });
		expect(b.container.querySelector('[data-one-icon="name"]')?.getAttribute('data-drawn')).toBe('mdi:server');
	});
	it('a name from a set HOPS doesn\'t include draws the plain icon', () => {
		const { container } = render(OneIcon, { props: { icon: { ref: 'logos:docker' }, size: 16 } });
		expect(container.querySelector('[data-one-icon="name"]')?.getAttribute('data-drawn')).toBe('mdi:application');
	});
	it('none chosen, No icon, or no icon at all draws nothing', () => {
		for (const icon of [undefined, null, { ref: '' }, { ref: 'none' }]) {
			const { container } = render(OneIcon, { props: { icon, size: 16 } });
			expect(container.querySelector('[data-one-icon]'), JSON.stringify(icon)).toBeNull();
		}
	});
});
