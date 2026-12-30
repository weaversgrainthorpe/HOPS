import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import PreviewThumb from './PreviewThumb.svelte';
import { FOCUS_SCROLL_MS, HOVER_DELAY_MS } from '#lib/utils/hoverCard.ts';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const picture = createRawSnippet((size: () => number) => ({ render: () => `<span data-size="${size()}">pic</span>` }));
const pop = () => document.querySelector('[data-preview-pop]') as HTMLElement | null;
const btn = () => screen.getByRole('button', { name: 'Preview Plex' });
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
/** Points at it and waits the hover card's delay. */
async function point() {
	await fireEvent.mouseEnter(btn());
	await wait(HOVER_DELAY_MS + 20);
}

describe('PreviewThumb', () => {
	const props = { name: 'Plex', source: 'Dashboard Icons', picture };

	it('the thumbnail is a button; hovering shows a larger picture with the name and source, leaving hides it', async () => {
		render(PreviewThumb, { props });
		expect(btn().querySelector('[data-size]')!.getAttribute('data-size')).toBe('32');
		expect(pop()).toBeNull();
		await point();
		expect(pop()).not.toBeNull();
		expect(pop()!.querySelector('[data-size]')!.getAttribute('data-size')).toBe('160');
		expect(pop()!.textContent).toContain('Plex');
		expect(pop()!.textContent).toContain('Dashboard Icons');
		expect(btn().getAttribute('aria-expanded')).toBe('true');
		// Its hover name is the popover, marked as such; never a title too (rulebook 33).
		expect(btn().hasAttribute('data-hover-popup')).toBe(true);
		expect(btn().hasAttribute('title')).toBe(false);
		await fireEvent.mouseLeave(btn());
		expect(pop()).toBeNull();
	});

	it('focus shows it, Escape closes it, Enter (a keyboard click) toggles it', async () => {
		render(PreviewThumb, { props });
		await fireEvent.focus(btn());
		expect(pop()).not.toBeNull();
		await fireEvent.keyDown(btn(), { key: 'Escape' });
		expect(pop()).toBeNull();
		await fireEvent.click(btn(), { detail: 0 }); // Enter on a button
		expect(pop()).not.toBeNull();
		await fireEvent.click(btn(), { detail: 0 });
		expect(pop()).toBeNull();
		await fireEvent.blur(btn());
		expect(pop()).toBeNull();
		// Escape, then a new hover or focus: shown again.
		await point();
		await fireEvent.keyDown(btn(), { key: 'Escape' });
		expect(pop()).toBeNull();
		await fireEvent.focus(btn());
		expect(pop()).not.toBeNull();
	});

	it('Escape anywhere closes a preview opened by pointing (focus elsewhere); the button describes itself by it', async () => {
		render(PreviewThumb, { props });
		await point();
		expect(btn().getAttribute('aria-describedby')).toBe(pop()!.id);
		expect(btn().hasAttribute('aria-controls')).toBe(false);
		await fireEvent.keyDown(document, { key: 'Escape' });
		expect(pop()).toBeNull();
		expect(btn().hasAttribute('aria-describedby')).toBe(false);
		// Pointing again shows it again.
		await fireEvent.mouseLeave(btn());
		await point();
		expect(pop()).not.toBeNull();
	});

	it('a tap opens it (the focus and the click of one tap never cancel out) and a second tap closes it', async () => {
		render(PreviewThumb, { props });
		await fireEvent.focus(btn());
		await fireEvent.click(btn(), { detail: 1 });
		expect(pop()).not.toBeNull();
		await new Promise((r) => setTimeout(r, 520));
		await fireEvent.click(btn(), { detail: 1 });
		expect(pop()).toBeNull();
	});

	it('is an overlay, fixed above the page (never in its flow)', async () => {
		render(PreviewThumb, { props });
		await point();
		// Placed by left/top (position: fixed in its CSS; jsdom has no layout), outside the button.
		expect(pop()!.classList.contains('preview-pop')).toBe(true);
		expect(pop()!.style.left).toMatch(/px$/);
		expect(btn().contains(pop())).toBe(false);
		expect(pop()!.getAttribute('role')).toBe('tooltip');
		const css = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/PreviewThumb.svelte'), 'utf8');
		expect(css).toMatch(/\.preview-pop \{\s*position: fixed;/);
	});

	it('pointing shows it after the hover card delay, not at once; a scroll hides it (as the hover card)', async () => {
		render(PreviewThumb, { props });
		await fireEvent.mouseEnter(btn());
		expect(pop()).toBeNull();
		await wait(HOVER_DELAY_MS + 20);
		expect(pop()).not.toBeNull();
		// The scroll that opening causes keeps it (placed again); a later one hides it.
		await fireEvent.scroll(window);
		expect(pop()).not.toBeNull();
		await wait(FOCUS_SCROLL_MS + 20);
		await fireEvent.scroll(window);
		expect(pop()).toBeNull();
		// Passing over (leaving before the delay) shows nothing.
		await fireEvent.mouseLeave(btn());
		await fireEvent.mouseEnter(btn());
		await fireEvent.mouseLeave(btn());
		await wait(HOVER_DELAY_MS + 20);
		expect(pop()).toBeNull();
	});

	it('is placed and drawn as the hover card is (placeCard, its radius, text sizes and fade)', () => {
		const src = readFileSync(resolve(process.cwd(), 'src/lib/components/shared/PreviewThumb.svelte'), 'utf8');
		expect(src).toContain('placeCard(');
		expect(src).toMatch(/\.preview-pop \{[^}]*border-radius: 0\.5rem;/);
		expect(src).toMatch(/\.pop-name \{[^}]*font-size: 1rem;/);
		expect(src).toMatch(/\.pop-source \{[^}]*font-size: var\(--font-small\);/);
		expect(src).toContain('animation: preview-in');
	});
});
