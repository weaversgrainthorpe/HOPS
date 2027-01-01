import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';

// "Couldn't load" is said one way on "/" and on a dashboard's own address (tenet 12): the same card. The signed-in
// admin is told why; anyone else only that it can't be shown (R2, "Who is told why").
import { setPage } from '../../test/mocks/app/page.svelte';
setPage({ url: new URL('http://localhost/a'), params: { dashboard: 'a' }, route: { id: '/[dashboard]' } });
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
const { getBackendVersion, getConfigFor } = vi.hoisted(() => ({
	getBackendVersion: vi.fn(async () => ({ version: 't' }) as unknown),
	getConfigFor: vi.fn(() => new Promise<never>(() => {}))
}));
vi.mock('#lib/utils/api.ts', async (orig) => ({ ...(await orig<object>()), getBackendVersion, getConfigFor }));

import { backendStatus } from '#lib/stores/backendStatus.ts';
import { config, configError, configLoading } from '#lib/stores/config.ts';
import { isAuthenticated } from '#lib/stores/auth.ts';
import { HOPS_UNREACHABLE } from '#lib/utils/errors.ts';
import Home from '../../routes/+page.svelte';
import DashboardPage from '../../routes/[dashboard]/+page.svelte';

const pages = [['/', Home, 'your dashboards'], ["a dashboard's own address", DashboardPage, 'this dashboard']] as const;
const words = (el: HTMLElement) => (el.textContent ?? '').replace(/\s+/g, ' ').trim();

beforeEach(() => {
	config.set(null);
	configLoading.set(false);
	configError.set('The database is locked');
	isAuthenticated.set(false);
});
afterEach(() => { backendStatus.reset(); getConfigFor.mockClear(); });

/** The admin was signed in already when the read failed: signing in after that reads again (stores/auth). */
function signedInBeforeItFailed() {
	configError.set(null);
	isAuthenticated.set(true);
	configError.set('The database is locked');
}

describe.each(pages)("couldn't load, on %s", (_where, Page, what) => {
	it('to the admin: what failed, why, and Retry; never a bare "Error"', async () => {
		signedInBeforeItFailed();
		render(Page as typeof Home);
		const card = screen.getByRole('alert');
		expect(screen.getByRole('heading', { name: `Couldn't load ${what}` })).toBeTruthy();
		expect(screen.queryByRole('heading', { name: 'Error' })).toBeNull();
		expect(words(card)).toContain('The database is locked.');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(getConfigFor).toHaveBeenCalledTimes(1);
	});

	it('to a visitor: only that it can\'t be shown, and Retry', () => {
		render(Page as typeof Home);
		const card = screen.getByRole('alert');
		expect(words(card)).toBe(`Couldn't load ${what} HOPS can't show this right now. Click Retry in a minute. Retry`);
	});

	it('HOPS out of reach, to the admin: what to do, said once', async () => {
		signedInBeforeItFailed();
		getBackendVersion.mockRejectedValueOnce(new TypeError('Failed to fetch'));
		await backendStatus.check();
		configError.set(HOPS_UNREACHABLE);
		render(Page as typeof Home);
		await tick();
		expect(words(screen.getByRole('alert')).split("couldn't be reached").length - 1).toBe(1);
	});
});
