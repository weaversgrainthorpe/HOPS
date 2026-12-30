/**
 * The theme's light or dark, as the page shows it now (<html data-theme>, which the theme store, Auto's
 * system setting and Theme settings' preview all set): what is behind a built-in icon drawn on the
 * theme's own surfaces (Task 115). Every preset's dark mode has dark surfaces and its light mode light
 * ones, so the mode is the surface's light or dark.
 */
import { readable } from 'svelte/store';
import { browser } from '$app/env';
import type { Backdrop } from '#lib/icons/iconVariant.ts';
import { themeTokens } from './themeColours';

const read = (): Backdrop => (document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark');

export const themeBackdrop = readable<Backdrop>('dark', (set) => {
	if (!browser) return;
	set(read());
	const mo = new MutationObserver(() => set(read()));
	mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
	return () => mo.disconnect();
});

/** The colours an icon on the theme's own surface has: the surface's, and the ordinary icon colour on it. */
export interface ThemeIconColours {
	surface: string;
	ordinary: string;
}

const readColours = (): ThemeIconColours => {
	const { style } = document.documentElement;
	const shared = themeTokens('default', read())!; // until the theme store has set the preset's own
	return {
		surface: style.getPropertyValue('--bg-secondary').trim() || shared['--bg-secondary'],
		ordinary: style.getPropertyValue('--accent-text').trim() || shared['--accent-text']
	};
};

/** The same watch for the colours themselves, which a preset changes too (theme.ts sets them on <html>). */
export const themeIconColours = readable<ThemeIconColours>({ surface: '#1e293b', ordinary: '#bfdbfe' }, (set) => {
	if (!browser) return;
	let last = readColours();
	set(last);
	const mo = new MutationObserver(() => {
		const next = readColours();
		// Anything else set on <html> redraws no icon.
		if (next.surface !== last.surface || next.ordinary !== last.ordinary) set((last = next));
	});
	mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'style'] });
	return () => mo.disconnect();
});
