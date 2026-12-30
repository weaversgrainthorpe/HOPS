// Task 9.34, A34-7: a browser that blocks site data for HOPS throws on any touch of localStorage. The theme and
// text-size stores load with every page, so one unguarded read there and nothing at all is drawn.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { get } from 'svelte/store';

const real = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')!;

describe('the theme and the text size with site data blocked', () => {
	beforeEach(() => {
		vi.resetModules();
		localStorage.clear();
		Object.defineProperty(globalThis, 'localStorage', {
			configurable: true,
			get() {
				throw new DOMException('The operation is insecure.', 'SecurityError');
			}
		});
	});
	afterEach(() => {
		Object.defineProperty(globalThis, 'localStorage', real);
	});

	it('the page loads with the defaults: dark, the default preset', async () => {
		const m = await import('#lib/stores/theme.ts');
		expect(get(m.theme)).toBe('dark');
		expect(m.storedThemePreset()).toBe('default');
		expect(document.documentElement.getAttribute('data-theme')).toBe('dark');
	});

	it('a theme picked still applies, and lasts for this page load', async () => {
		const m = await import('#lib/stores/theme.ts');
		m.applyThemePreset('ocean', 'dark');
		m.setTheme('light'); // paints the kept preset again, in the new mode
		expect(m.storedThemePreset()).toBe('ocean');
		expect(document.documentElement.getAttribute('data-theme')).toBe('light');
		expect(document.documentElement.style.getPropertyValue('--bg-primary')).toBe(m.themeTokens('ocean', 'light')!['--bg-primary']);
	});

	it('the text size: Medium at first, and a change applies', async () => {
		const m = await import('#lib/stores/textSize.ts');
		expect(get(m.textSize)).toBe('medium');
		m.increaseTextSize();
		expect(get(m.textSize)).toBe('large');
		expect(document.documentElement.style.fontSize).toBe('18px');
	});
});
