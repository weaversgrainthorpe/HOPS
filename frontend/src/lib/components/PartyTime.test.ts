import { describe, it, expect, afterEach, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import PartyTime, { CONES, NEON, PARTY_IMAGES, PARTY_TEXT_KEYS, PARTY_TEXT_TOUCH } from './PartyTime.svelte';
import { partyActive, startParty, endParty } from '$lib/stores/easterEggs';
import { editMode } from '$lib/stores/editMode';

// The party (triple-click the HOPS logo while editing): the owner's dancing bunny in the middle,
// shimmering hop cones overhead, and "Party time - Escape to cancel" in neon. It runs until
// Escape, a click or tap, leaving edit mode or leaving the dashboard.

const realMatchMedia = window.matchMedia;
afterEach(() => {
	endParty();
	editMode.set(false);
	window.matchMedia = realMatchMedia;
});

async function open(props: { motion?: boolean } = {}) {
	const r = render(PartyTime, { props });
	editMode.set(true);
	startParty();
	await tick();
	const party = r.container.querySelector<HTMLElement>('[data-testid="party-time"]');
	return { ...r, party };
}

describe('PartyTime', () => {
	it('shows nothing, and loads no picture, until the party starts', () => {
		const { container } = render(PartyTime);
		expect(container.querySelector('[data-testid="party-time"]')).toBeNull();
		expect(container.querySelector('img')).toBeNull();
	});

	it('is a dialog with the bunny, at least five cones of varied sizes in the top third, and the text', async () => {
		const { party } = await open();
		expect(party).not.toBeNull();
		expect(party!.getAttribute('role')).toBe('dialog');
		expect(party!.getAttribute('aria-label')).toBe('Party time');
		expect(party!.getAttribute('aria-modal')).toBe('true');
		expect(party!.querySelector<HTMLImageElement>('[data-testid="party-bunny"]')!.getAttribute('src')).toBe(PARTY_IMAGES.bunny);
		const cones = party!.querySelectorAll<HTMLElement>('[data-testid="party-cone"]');
		expect(cones.length).toBeGreaterThanOrEqual(5);
		for (const c of cones) expect(c.querySelector('img')!.getAttribute('src')).toBe(PARTY_IMAGES.cone);
		const sizes = CONES.map((c) => c.s);
		expect(Math.min(...sizes)).toBeGreaterThanOrEqual(0.45);
		expect(Math.max(...sizes)).toBeLessThanOrEqual(1);
		expect(new Set(sizes).size).toBeGreaterThanOrEqual(5);
		for (const c of CONES) expect(c.y).toBeLessThan(33);
		expect(new Set(CONES.map((c) => c.phase)).size).toBe(CONES.length); // never in step
		expect(party!.querySelector('[data-testid="party-text"]')!.textContent).toContain(PARTY_TEXT_KEYS);
	});

	it('only ever names the pictures HOPS serves itself', async () => {
		const { party } = await open();
		for (const img of party!.querySelectorAll('img')) expect(img.getAttribute('src')).toMatch(/^\/party\/[a-z-]+\.webp$/);
	});

	it('takes focus while open and gives it back after', async () => {
		const logo = document.createElement('a');
		logo.href = '/';
		document.body.appendChild(logo);
		logo.focus();
		const { party } = await open();
		expect(document.activeElement).toBe(party);
		endParty();
		await tick();
		expect(document.activeElement).toBe(logo);
		logo.remove();
	});

	it('Escape ends it, and the key goes no further (the editor never sees it)', async () => {
		const { party } = await open();
		const outer = vi.fn();
		window.addEventListener('keydown', outer);
		try {
			await fireEvent.keyDown(party!, { key: 'Escape' });
			expect(get(partyActive)).toBe(false);
			expect(outer).not.toHaveBeenCalled();
		} finally {
			window.removeEventListener('keydown', outer);
		}
	});

	it('other keys keep it going', async () => {
		const { party } = await open();
		await fireEvent.keyDown(party!, { key: 'a' });
		await fireEvent.keyDown(party!, { key: 'Tab' });
		expect(get(partyActive)).toBe(true);
	});

	it('a click or tap anywhere ends it', async () => {
		const { party, container } = await open();
		await fireEvent.click(party!.querySelector('[data-testid="party-bunny"]')!);
		expect(get(partyActive)).toBe(false);
		await tick();
		expect(container.querySelector('[data-testid="party-time"]')).toBeNull();
		expect(container.querySelector('img')).toBeNull(); // pictures gone with it
	});

	it('leaving edit mode ends it', async () => {
		await open();
		editMode.set(false);
		expect(get(partyActive)).toBe(false);
	});

	it('the neon text cycles every letter through colours, staggered, word by word', async () => {
		const { party } = await open();
		const words = party!.querySelectorAll<HTMLElement>('.letters > .word');
		expect(Array.from(words, (w) => Array.from(w.querySelectorAll('.ch'), (c) => c.querySelector('.c')!.textContent).join(''))).toEqual(PARTY_TEXT_KEYS.split(' '));
		const letters = party!.querySelectorAll<HTMLElement>('.letters .ch');
		expect(letters.length).toBe(PARTY_TEXT_KEYS.replaceAll(' ', '').length);
		expect(letters[0].querySelectorAll('.c').length).toBe(NEON.length);
		// The stagger counts places in the whole phrase: "time" starts at 6 ("Party " is 0-5).
		expect(words[1].querySelector<HTMLElement>('.ch')!.style.getPropertyValue('--i')).toBe('6');
	});

	it('Escape ends it even when focus has wandered off the party', async () => {
		const other = document.createElement('button');
		document.body.appendChild(other);
		await open();
		other.focus();
		await fireEvent.keyDown(other, { key: 'Escape' });
		expect(get(partyActive)).toBe(false);
		other.remove();
	});

	it('once ended, keys reach the page again', async () => {
		await open();
		endParty();
		await tick();
		const outer = vi.fn();
		window.addEventListener('keydown', outer);
		try {
			await fireEvent.keyDown(document.body, { key: 'Escape' });
			expect(outer).toHaveBeenCalled();
		} finally {
			window.removeEventListener('keydown', outer);
		}
	});

	it('every neon colour has at least 4.5:1 contrast on the text backdrop', () => {
		const lum = (hex: string) => {
			const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
			return 0.2126 * r + 0.7152 * g + 0.0722 * b;
		};
		const back = lum('#0b0b18');
		for (const c of NEON) expect((lum(c) + 0.05) / (back + 0.05), c).toBeGreaterThanOrEqual(4.5);
	});

	it('without motion: the stills, and one fixed colour per letter', async () => {
		const { party } = await open({ motion: false });
		expect(party!.dataset.motion).toBe('still');
		expect(party!.querySelector('[data-testid="party-bunny"]')!.getAttribute('src')).toBe(PARTY_IMAGES.bunnyStill);
		for (const c of party!.querySelectorAll('[data-testid="party-cone"] img')) expect(c.getAttribute('src')).toBe(PARTY_IMAGES.coneStill);
		for (const ch of party!.querySelectorAll('.letters .ch')) expect(ch.querySelectorAll('.c').length).toBe(1);
	});

	it('on a touch-only device it says tap, not Escape', async () => {
		window.matchMedia = ((q: string) => ({ matches: q.includes('pointer: coarse'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
		const { party } = await open();
		// Right from the first drawing: no keyboard wording first.
		expect(party!.querySelector('[data-testid="party-text"]')!.textContent).toContain(PARTY_TEXT_TOUCH);
		expect(party!.querySelector('[data-testid="party-text"]')!.textContent).not.toContain('Escape');
	});

	it('a picture that fails to load says so', async () => {
		const { party } = await open();
		expect(party!.querySelector('[role="alert"]')).toBeNull();
		await fireEvent.error(party!.querySelector('[data-testid="party-bunny"]')!);
		expect(party!.querySelector('[role="alert"]')!.textContent).toMatch(/didn't load/);
	});
});
