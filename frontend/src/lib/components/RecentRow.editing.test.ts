// A29-8 (R10): while editing, the Recently used row is faded, and the note that says why is not.
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/svelte';
import RecentRow from './RecentRow.svelte';
import { recordTileOpen, setRecentOn } from '#lib/utils/recentTiles.ts';
import type { TreeDashboard } from '#lib/types/layout.ts';

const dashboard = {
	id: 'd', name: 'D', path: '/d', position: 0, revision: 1, adminOnly: false,
	tabs: [{ id: 't', name: 'T', stopsStatusChecks: false, items: [
		{ kind: 'link', id: 'a', name: 'Plex', link: { url: 'http://plex.example.lan', statusCheck: false }, placement: { x: 0, y: 0 } }
	] }]
} as unknown as TreeDashboard;

/** How strongly `el` is drawn: its own opacity and that of everything it is inside. */
function drawnAt(el: Element | null): number {
	let o = 1;
	for (let e = el; e; e = e.parentElement) o *= Number(getComputedStyle(e).opacity || 1);
	return o;
}

// The tests don't load a component's styles: the row's own are put on the page here.
const STYLES = /<style>([\s\S]*)<\/style>/.exec(readFileSync(resolve(process.cwd(), 'src/lib/components/RecentRow.svelte'), 'utf8'))![1];
let sheet: HTMLStyleElement;
afterEach(() => sheet.remove());

beforeEach(() => {
	sheet = document.head.appendChild(document.createElement('style'));
	sheet.textContent = STYLES;
	localStorage.clear();
	setRecentOn(true);
	recordTileOpen('d', 'a');
});

describe('the Recently used row while editing', () => {
	it('its heading, tiles and menu button are faded; the note that says why is at full strength', () => {
		const { container } = render(RecentRow, { props: { dashboard, editing: true } });
		const row = container.querySelector<HTMLElement>('[data-recent-row]')!;
		expect(row.inert).toBe(true);
		for (const sel of ['.recent-title', '[data-recent-id]', '.recent-menu-btn']) expect(drawnAt(row.querySelector(sel)), sel).toBe(0.45);
		expect(row.querySelector('[data-recent-note]')!.textContent).toBe('Recently used — not part of the layout');
		expect(drawnAt(row.querySelector('[data-recent-note]'))).toBe(1);
		// The note says it: no hover name on a row no pointer reaches.
		expect(row.hasAttribute('title')).toBe(false);
	});
	it('not while viewing', () => {
		const { container } = render(RecentRow, { props: { dashboard } });
		for (const sel of ['.recent-title', '[data-recent-id]', '.recent-menu-btn']) expect(drawnAt(container.querySelector(sel)), sel).toBe(1);
		expect(container.querySelector('[data-recent-note]')).toBeNull();
	});
});
