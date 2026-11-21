/**
 * The theme's light or dark, as the page shows it now (<html data-theme>, which the theme store, Auto's
 * system setting and Theme settings' preview all set): what is behind a built-in icon drawn on the
 * theme's own surfaces (Task 115). Every preset's dark mode has dark surfaces and its light mode light
 * ones, so the mode is the surface's light or dark.
 */
import { readable } from 'svelte/store';
import { browser } from '$app/environment';
import type { Backdrop } from '$lib/icons/iconVariant';

const read = (): Backdrop => (document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark');

export const themeBackdrop = readable<Backdrop>('dark', (set) => {
	if (!browser) return;
	set(read());
	const mo = new MutationObserver(() => set(read()));
	mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
	return () => mo.disconnect();
});
