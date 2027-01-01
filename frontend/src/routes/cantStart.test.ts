import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { ISSUES_ADDRESS } from '#lib/utils/reportWhere.ts';
import { ACTIONS } from '#lib/components/shared/actions.ts';

// The page shown when HOPS's own scripts can't draw one is plain HTML in 2 files: app.html (no script ran) and error.html
// (SvelteKit's own last resort, which replaces the whole page). e2e/page-cant-start.spec.ts shows both in a browser.
const src = (f: string) => readFileSync(resolve(import.meta.dirname, '..', f), 'utf-8');
const cardOf = (html: string) => html.match(/<!-- the card -->([\s\S]*?)<!-- \/the card -->/)?.[1] ?? '';
const flat = (s: string) => s.replace(/\s+/g, ' ').trim();

describe("the page shown when HOPS's scripts can't draw one", () => {
	const card = cardOf(src('app.html'));

	it('is the same in both files', () => {
		expect(flat(card)).not.toBe('');
		expect(flat(cardOf(src('error.html')))).toBe(flat(card));
	});

	it("has the fault page's title, buttons and address", () => {
		const fault = src('routes/+error.svelte');
		const doc = new DOMParser().parseFromString(card, 'text/html');
		const title = doc.querySelector('h1')!.textContent!;
		expect(fault).toContain(`title="${title}"`);
		expect([...doc.querySelectorAll('.ways a')].map((a) => flat(a.textContent!))).toEqual([ACTIONS.retry.label, 'Go home']);
		expect(doc.querySelector('p a')!.getAttribute('href')).toBe(`https://${ISSUES_ADDRESS}`);
		expect(doc.querySelector('p a')!.textContent).toBe(ISSUES_ADDRESS);
	});

	it('says what is wrong, that nothing has changed, and what to do', () => {
		const doc = new DOMParser().parseFromString(card, 'text/html');
		expect(flat(doc.querySelector('.not-loaded')!.textContent!)).toBe(
			"Part of HOPS couldn't be loaded. Nothing on your dashboards has changed. Click Retry. If it keeps happening, check that HOPS is running, that this browser is up to date, and that nothing in it, such as an ad blocker, is blocking HOPS. If it still happens, please report it at github.com/weaversgrainthorpe/HOPS/issues."
		);
	});

	it("doesn't show a status or a technical message", () => {
		expect(src('error.html')).not.toMatch(/%sveltekit\./);
	});

	it('is hidden in app.html until something fails', () => {
		expect(src('app.html')).toMatch(/<div id="hops-not-shown" hidden>/);
	});
});
