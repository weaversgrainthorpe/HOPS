import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { setPage } from '../test/mocks/app/page.svelte';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { ISSUES_ADDRESS } from '#lib/utils/reportWhere.ts';
import ErrorPage from './+error.svelte';

// HOPS's one error page (owner, 2026-12-30): an address that is no page of HOPS, or a fault while a page was drawn.
const words = (el: HTMLElement) => (el.textContent ?? '').replace(/\s+/g, ' ').trim();
const FAULT =
	"A fault inside HOPS stopped this page from being shown; it isn't anything you did. Click Retry. If it keeps happening, please report it at github.com/weaversgrainthorpe/HOPS/issues.";
const fault = (status = 500) => setPage({ status, error: { status, message: 'Internal Error' } });

beforeEach(() => isAuthenticated.set(false));
afterEach(() => {
	vi.unstubAllGlobals();
	isAuthenticated.set(false);
	setPage({ status: 200, error: null });
});

describe('an address that is no page of HOPS', () => {
	it('says so, with Go home and nothing else', () => {
		setPage({ status: 404, error: { status: 404, message: 'Not Found' } });
		render(ErrorPage);
		expect(words(screen.getByRole('main'))).toBe("Page not found There's no HOPS page at this address. Go home");
		expect(screen.getByRole('heading', { level: 1, name: 'Page not found' })).toBeTruthy();
		expect(screen.getByRole('link', { name: 'Go home' }).getAttribute('href')).toBe('/');
		expect(screen.queryByRole('button')).toBeNull();
	});
});

describe('a fault in HOPS', () => {
	it.each([500, 503])('says so, with where to report it, Retry and Go home (%s)', (status) => {
		fault(status);
		render(ErrorPage);
		const card = screen.getByRole('alert');
		expect(screen.getByRole('main').contains(card)).toBe(true);
		expect(screen.getByRole('heading', { level: 1, name: "HOPS couldn't show this page" })).toBeTruthy();
		expect(screen.getByRole('link', { name: ISSUES_ADDRESS }).getAttribute('href')).toBe(`https://${ISSUES_ADDRESS}`);
		expect(screen.getByRole('link', { name: 'Go home' }).getAttribute('href')).toBe('/');
		expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy();
	});

	// The owner's ruling of 2026-12-08: "failure technical details should go".
	it.each([false, true])('shows those words and nothing technical: no status, no words of SvelteKit, no Details (signed in: %s)', (signedIn) => {
		isAuthenticated.set(signedIn);
		fault();
		render(ErrorPage);
		expect(words(screen.getByRole('main'))).toBe(`HOPS couldn't show this page ${FAULT} Retry Go home`);
		expect(document.querySelector('details')).toBeNull();
	});

	it('Retry loads the page again', async () => {
		const reload = vi.fn();
		vi.stubGlobal('location', { reload });
		fault();
		render(ErrorPage);
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(reload).toHaveBeenCalledOnce();
	});
});
