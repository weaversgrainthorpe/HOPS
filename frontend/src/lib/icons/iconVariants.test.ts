// Task 115: built-in icons drawn in their light or dark version to suit what is behind them.
import { describe, it, expect } from 'vitest';
import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';
import { readIcons, buildIndex } from '../../../scripts/generate-icon-variants.mjs';
import { measureInk, chooseVariants, MIN_SPREAD } from '../../../scripts/icon-ink.mjs';
import { backdropOf, familyUrlsOf, iconBackdrop, variantName, variantUrl, SEE_THROUGH_BELOW } from './iconVariant';
import { ICON_VARIANTS } from './icon-variants';

const D = '/api/icons/dashboard/';

describe('the generator (build time), on the real icons', () => {
	const icons: Map<string, string> = readIcons();
	const ink = (n: string) => measureInk(icons.get(n)).l as number;
	const pick = (...names: string[]) => chooseVariants(Object.fromEntries(names.map((n) => [n, ink(n)])));

	it('github: dark ink is github, light ink github-light', () => {
		expect(ink('github')).toBeLessThan(30);
		expect(ink('github-light')).toBeGreaterThan(90);
		expect(pick('github', 'github-light')).toEqual({ onDark: 'github-light', onLight: 'github' });
	});
	it('pigallery2: the -dark file is the WHITE one (the suffix is not trusted)', () => {
		expect(ink('pigallery2')).toBeLessThan(10); // no fill: black
		expect(ink('pigallery2-dark')).toBeGreaterThan(90);
		expect(pick('pigallery2', 'pigallery2-dark')).toEqual({ onDark: 'pigallery2-dark', onLight: 'pigallery2' });
	});
	it('proxmox: the -light file adds white', () => {
		expect(pick('proxmox', 'proxmox-light')).toEqual({ onDark: 'proxmox-light', onLight: 'proxmox' });
	});
	it('synology: both versions are light, so it is left out', () => {
		expect(pick('synology', 'synology-light')).toBeNull();
	});
	it('the committed index says the same', () => {
		expect(ICON_VARIANTS.github).toBe('lb');
		expect(ICON_VARIANTS.pigallery2).toBe('db');
		expect(ICON_VARIANTS.proxmox).toBe('lb');
		expect(ICON_VARIANTS.synology).toBeUndefined();
		const built = buildIndex(icons);
		expect(Object.keys(built.index).length).toBeGreaterThan(200);
		expect(built.index).toEqual(ICON_VARIANTS);
	});
	it('npm run icons:variants --check passes (regenerate and commit it if not)', () => {
		const out = execFileSync(process.execPath, ['scripts/generate-icon-variants.mjs', '--check'], { cwd: resolve(process.cwd()), encoding: 'utf8' });
		expect(out).toContain('up to date');
	}, 60_000);
});

describe('measureInk', () => {
	it('unset fill is black; fill, style="" and <style> classes are read', () => {
		expect(measureInk('<svg viewBox="0 0 10 10"><path d="M0 0h1v1z"/></svg>').l).toBeCloseTo(0, 5);
		expect(measureInk('<svg viewBox="0 0 10 10"><path fill="#fff" d="M0 0h1v1z"/></svg>').l).toBeCloseTo(100, 1);
		expect(measureInk('<svg viewBox="0 0 10 10"><path style="fill:#ffffff" d="M0 0h1v1z"/></svg>').l).toBeCloseTo(100, 1);
		expect(measureInk('<svg viewBox="0 0 10 10"><style>.a{fill:#fff}</style><path class="a" d="M0 0h1v1z"/></svg>').l).toBeCloseTo(100, 1);
		expect(measureInk('<svg viewBox="0 0 10 10"><g fill="#fff"><path d="M0 0h1v1z"/></g></svg>').l).toBeCloseTo(100, 1);
	});
	it('weights colours by how often they are used, ignoring clip paths and fill="none"', () => {
		const svg = '<svg viewBox="0 0 10 10"><defs><clipPath id="c"><path d="M0 0"/></clipPath></defs><path fill="#fff" d="M0 0"/><path fill="#fff" d="M0 0"/><path d="M0 0"/><path fill="none" d="M0 0"/></svg>';
		expect(measureInk(svg).l).toBeCloseTo(200 / 3, 0);
	});
	it('a shape filling the whole icon (a backdrop) decides it', () => {
		expect(measureInk('<svg viewBox="0 0 10 10"><circle cx="5" cy="5" r="5" fill="#fff"/><path d="M0 0"/><path d="M0 0"/></svg>').l).toBeCloseTo(100, 1);
	});
	it('what it cannot follow gives no answer (the family is left out): <use>, <image>, descendant CSS', () => {
		expect(measureInk('<svg viewBox="0 0 10 10"><defs><path id="p" d="M0 0"/></defs><use href="#p" fill="#fff"/></svg>').l).toBeNull();
		expect(measureInk('<svg viewBox="0 0 10 10"><image href="x.png"/><path d="M0 0"/></svg>').l).toBeNull();
		expect(measureInk('<svg viewBox="0 0 10 10"><style>g path{fill:#fff}</style><g><path d="M0 0"/></g></svg>').l).toBeNull();
		expect(chooseVariants({ a: null, 'a-light': 100 })).toBeNull();
	});
	it('a > inside an attribute value does not end the tag', () => {
		expect(measureInk('<svg viewBox="0 0 10 10"><path data-x="a>b" fill="#fff" d="M0 0"/></svg>').l).toBeCloseTo(100, 1);
	});
	it('too close to tell is left out', () => {
		expect(chooseVariants({ a: 50, 'a-light': 50 + MIN_SPREAD - 1 })).toBeNull();
		expect(chooseVariants({ a: 50, 'a-light': 50 + MIN_SPREAD })).toEqual({ onDark: 'a-light', onLight: 'a' });
	});
});

describe('backdropOf: THE dark-or-light decision for a colour', () => {
	it('dark and light colours', () => {
		expect(backdropOf('#000000')).toBe('dark');
		expect(backdropOf('#1e293b')).toBe('dark');
		expect(backdropOf('#ffffff')).toBe('light');
		expect(backdropOf('#fde68a')).toBe('light');
		expect(backdropOf('#fff')).toBe('light');
	});
	it('the threshold is where white and black text read equally well (the tiles\' Auto text rule)', () => {
		// The greys either side of the crossover (APCA: white text wins up to #a3a3a3).
		expect(backdropOf('#a3a3a3')).toBe('dark');
		expect(backdropOf('#a4a4a4')).toBe('light');
	});
	it('a colour that cannot be read is no decision', () => {
		expect(backdropOf('var(--bg-secondary)')).toBeNull();
		expect(backdropOf('')).toBeNull();
		expect(backdropOf(undefined)).toBeNull();
	});
});

describe('iconBackdrop: what is behind an item\'s icon', () => {
	it('its colour', () => {
		expect(iconBackdrop({ color: '#111827' }, 'light')).toBe('dark');
		expect(iconBackdrop({ color: '#f9fafb' }, 'dark')).toBe('light');
	});
	it('its icon background wins (Light backing → light)', () => {
		expect(iconBackdrop({ color: '#111827', iconBgColor: '#ffffff' }, 'dark')).toBe('light');
		expect(iconBackdrop({ iconBgColor: '#000000' }, 'light')).toBe('dark');
	});
	it('a faint icon background is see-through: the colour under it decides', () => {
		expect(iconBackdrop({ color: '#111827', iconBgColor: '#ffffff', iconBgOpacity: SEE_THROUGH_BELOW - 0.01 }, 'light')).toBe('dark');
		expect(iconBackdrop({ color: '#111827', iconBgColor: '#ffffff80', iconBgOpacity: 0.8 }, 'light')).toBe('dark');
		expect(iconBackdrop({ color: '#111827', iconBgColor: '#ffffff', iconBgOpacity: SEE_THROUGH_BELOW }, 'dark')).toBe('light');
	});
	it('no colour, an unreadable one or a see-through one: the theme', () => {
		expect(iconBackdrop({}, 'dark')).toBe('dark');
		expect(iconBackdrop({ color: 'var(--bg-secondary)' }, 'light')).toBe('light');
		expect(iconBackdrop({ color: '#ffffff', opacity: SEE_THROUGH_BELOW - 0.01 }, 'dark')).toBe('dark');
		expect(iconBackdrop({ color: '#ffffff20' }, 'dark')).toBe('dark');
		expect(iconBackdrop({ color: '#ffffff', opacity: SEE_THROUGH_BELOW }, 'dark')).toBe('light');
	});
});

describe('variantName / variantUrl', () => {
	it('switches within a family, whichever member was picked', () => {
		expect(variantName('github', 'dark')).toBe('github-light');
		expect(variantName('github-light', 'light')).toBe('github');
		expect(variantName('github-light', 'dark')).toBe('github-light');
		expect(variantName('pigallery2', 'dark')).toBe('pigallery2-dark');
		expect(variantName('pigallery2-dark', 'light')).toBe('pigallery2');
	});
	it('leaves a built-in icon with no family, or an unclear one, as chosen', () => {
		expect(variantName('hops', 'dark')).toBe('hops');
		expect(variantName('synology', 'dark')).toBe('synology');
		expect(variantName('synology-light', 'light')).toBe('synology-light');
	});
	it('familyUrlsOf: the other versions an icon may be drawn as (kept offline beside it)', () => {
		expect(familyUrlsOf(`${D}github.svg?v=1`)).toEqual([`${D}github-light.svg?v=1`]);
		expect(familyUrlsOf(`${D}pigallery2-dark.svg`)).toEqual([`${D}pigallery2.svg`]);
		expect(familyUrlsOf(`${D}hops.svg`)).toEqual([]);
		expect(familyUrlsOf(`${D}synology.svg`)).toEqual([]);
		expect(familyUrlsOf('/icons/github.svg')).toEqual([]);
	});
	it('only touches built-in icon URLs', () => {
		expect(variantUrl(`${D}github.svg`, 'dark')).toBe(`${D}github-light.svg`);
		expect(variantUrl(`${D}github.svg`, null)).toBe(`${D}github.svg`);
		for (const u of ['/api/icons/uploaded/github.svg', '/icons/github.svg', 'https://x.example.lan/github.svg', '']) {
			expect(variantUrl(u, 'dark')).toBe(u);
		}
		expect(variantUrl(undefined, 'dark')).toBeUndefined();
	});
});
