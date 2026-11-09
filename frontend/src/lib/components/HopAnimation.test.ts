import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import HopAnimation from './HopAnimation.svelte';
import { hopAnimationActive } from '$lib/stores/easterEggs';

// The hopping-bunny easter egg: the HOPS rabbit (as in the HOPS icon) hops across and eats hop
// plants, each with exactly three cones, drawn like the icon's cones.

afterEach(() => hopAnimationActive.set(false));

describe('HopAnimation', () => {
	it('shows nothing until triggered', () => {
		const { container } = render(HopAnimation);
		expect(container.querySelector('[data-testid="hop-animation"]')).toBeNull();
	});

	it('draws the HOPS rabbit and five hop plants of exactly three cones each', async () => {
		const { container } = render(HopAnimation);
		hopAnimationActive.set(true);
		await tick();
		const root = container.querySelector('[data-testid="hop-animation"]')!;
		expect(root).not.toBeNull();
		expect(root.getAttribute('aria-hidden')).toBe('true');
		// No generic icon set: the old mdi rabbit and leaves are gone.
		expect(root.querySelector('[class*="iconify"]')).toBeNull();

		const plants = root.querySelectorAll('.hop-plant');
		expect(plants.length).toBe(5);
		for (const p of plants) expect(p.querySelector('use')!.getAttribute('href')).toBe('#hopanim-plant');
		const plant = root.querySelector('#hopanim-plant')!;
		expect(plant.querySelectorAll('use[href="#hopanim-hopcone"]').length).toBe(3);

		const hopper = root.querySelector('.hopper use')!;
		expect(hopper.getAttribute('href')).toBe('#hopanim-rabbit');
		const rabbit = root.querySelector('#hopanim-rabbit')!;
		expect(rabbit.querySelector('[fill="#f9a8c0"]'), 'pink inner ear').not.toBeNull();

		// Every internal reference resolves to one of the animation's own ids.
		const ids = new Set(Array.from(root.querySelectorAll('[id]')).map((e) => e.id));
		const refs = [...root.innerHTML.matchAll(/url\(#([^)]+)\)|href="#([^"]+)"/g)].map((m) => m[1] ?? m[2]);
		for (const r of refs) expect(ids.has(r), `#${r}`).toBe(true);
	});
});
