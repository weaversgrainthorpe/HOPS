import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { BUILT_IN_COUNTS } from './builtInCounts';
import { aboutCount, ICON_TOTAL_ABOUT } from './iconCountWords';
import { formatCount } from '#lib/utils/formatCount.ts';

// Task 171 fix round (review M1, Ruling R20 "counts add up"): every count of the built-in icons comes
// from the one count the generator makes of the sets, and the docs say the same numbers.
const ROOT = resolve(__dirname, '../../../..');
const doc = (f: string) => readFileSync(resolve(ROOT, f), 'utf8').replace(/\s+/g, ' ');

describe('the built-in icon counts', () => {
	it('add up: the total is the sum of its parts', () => {
		const c = BUILT_IN_COUNTS;
		expect(c.total).toBe(c.dashboard + c.mdi + c.simpleIcons + c.fontAwesome + c.iconoir);
		expect(c.dashboard).toBeGreaterThan(2000);
		expect(c.mdi).toBeGreaterThan(7000);
		expect(c.simpleIcons).toBeGreaterThan(3000);
		expect(c.fontAwesome).toBeGreaterThan(2000);
		expect(c.iconoir).toBe(1671); // Task R3.6c-IC: Iconoir's visible icons
	});

	it('round to the nearest ten for "about"', () => {
		expect(aboutCount(15271)).toBe('15,270');
		expect(aboutCount(7447)).toBe('7,450');
		expect(ICON_TOTAL_ABOUT).toBe(`About ${aboutCount(BUILT_IN_COUNTS.total)}`);
	});

	it('the docs give the same total and parts', () => {
		const total = aboutCount(BUILT_IN_COUNTS.total);
		const parts = [formatCount(BUILT_IN_COUNTS.dashboard), `about ${aboutCount(BUILT_IN_COUNTS.mdi)} Material Design`, `about ${aboutCount(BUILT_IN_COUNTS.simpleIcons)} Simple Icons`, formatCount(BUILT_IN_COUNTS.fontAwesome), `${formatCount(BUILT_IN_COUNTS.iconoir)} Iconoir`];
		// One home for each number (owner, 2026-12-28): the User Guide's Icons chapter has the counts. The README
		// gives no parts (only a picture's caption says the total), and ICON_MANAGEMENT.md is deleted.
		for (const f of ['USER_GUIDE.md']) {
			const text = doc(f);
			const said = [...text.matchAll(/[Aa]bout ([\d,]+) (?:built-in )?icons/g)].map((m) => m[1]);
			expect(said.length, `${f} counts the icons`).toBeGreaterThan(0);
			for (const n of said) expect(n, `${f}: "about ${n}"`).toBe(total);
			for (const p of parts) expect(text, `${f} names ${p}`).toContain(p);
		}
	});
});
