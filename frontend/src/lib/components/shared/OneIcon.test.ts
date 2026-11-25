import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import OneIcon from './OneIcon.svelte';
import { GENERIC_ICON_PICTURE } from '$lib/utils/hopsPicture';

// Task 166 review (M1): a category chip (PromoteDialog, a Discovery row's category) never draws a blank
// and never loads another site: a web address is HOPS's generic icon, another set's name the generic name.
describe('OneIcon', () => {
	it('a picture still at a web address is HOPS\'s generic icon, never the address', () => {
		const { container } = render(OneIcon, { props: { icon: 'https://cdn.example.com/c.png', size: 16 } });
		expect(container.querySelector('img')?.getAttribute('src')).toBe(GENERIC_ICON_PICTURE);
		expect(container.innerHTML).not.toContain('cdn.example.com');
	});
	it('a name from a set HOPS doesn\'t include draws the generic icon', () => {
		const { container } = render(OneIcon, { props: { icon: 'logos:docker', size: 16 } });
		expect(container.querySelector('[data-one-icon="name"]')?.getAttribute('data-drawn')).toBe('mdi:application');
	});
	it('HOPS\'s own picture and an included name are drawn; none draws nothing', () => {
		const a = render(OneIcon, { props: { icon: '/icons/c.png', size: 16 } });
		expect(a.container.querySelector('img')?.getAttribute('src')).toBe('/icons/c.png');
		const b = render(OneIcon, { props: { icon: 'mdi:server', size: 16 } });
		expect(b.container.querySelector('[data-one-icon="name"]')?.getAttribute('data-drawn')).toBe('mdi:server');
		const c = render(OneIcon, { props: { icon: '', size: 16 } });
		expect(c.container.querySelector('[data-one-icon]')).toBeNull();
	});
});
