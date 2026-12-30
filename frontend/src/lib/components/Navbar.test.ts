import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn() }));

import Navbar from './Navbar.svelte';
import Layout from '../../routes/+layout.svelte';

function setWidth(w: number) {
	Object.defineProperty(window, 'innerWidth', { configurable: true, value: w });
	window.dispatchEvent(new Event('resize'));
}

describe('Navbar search button', () => {
	afterEach(() => setWidth(1024));

	for (const w of [1440, 768, 480, 360]) {
		it(`renders a labelled Search button at ${w}px`, () => {
			setWidth(w);
			render(Navbar, { onSearch: () => {} });
			const b = screen.getByRole('button', { name: 'Search' });
			expect(b.getAttribute('title')).toBe('Search (/)');
			expect(b.querySelector('svg')).not.toBeNull();
		});
	}

	it('click calls onSearch', async () => {
		const onSearch = vi.fn();
		render(Navbar, { onSearch });
		await fireEvent.click(screen.getByRole('button', { name: 'Search' }));
		expect(onSearch).toHaveBeenCalledTimes(1);
	});

	it('in the app layout, clicking it opens the search modal', async () => {
		render(Layout, { children: (() => {}) as any });
		expect(screen.queryByRole('dialog')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Search' }));
		expect(screen.getByRole('dialog')).toBeTruthy();
	});
});

describe('Navbar: no helper link (remote script tiles run through HOPS)', () => {
	it("has no This computer's helper link, signed in or not", async () => {
		render(Navbar, { onSearch: () => {} });
		expect(screen.queryByRole('link', { name: "This computer's helper" })).toBeNull();
		expect(document.querySelector('a[href="/helper"]')).toBeNull();
	});
});

describe('Navbar version', () => {
	afterEach(async () => {
		const { serverVersion } = await import('#lib/stores/network.ts');
		serverVersion.set(null);
	});

	it("shows a dev build's number from the server, without the commit code", async () => {
		const { serverVersion } = await import('#lib/stores/network.ts');
		serverVersion.set('test-dev.473.debdfd0c');
		const { container } = render(Navbar, { onSearch: () => {} });
		expect(container.querySelector('.version')?.textContent).toBe('vtest-dev.473');
	});

	it("shows the page's own version when the server is another release", async () => {
		const { serverVersion } = await import('#lib/stores/network.ts');
		serverVersion.set('9.9.9');
		const { container } = render(Navbar, { onSearch: () => {} });
		expect(container.querySelector('.version')?.textContent).toBe('vtest');
	});
});

describe('Navbar: the dot on ⓘ for a newer HOPS', () => {
	afterEach(async () => {
		const { isAuthenticated } = await import('#lib/stores/auth.ts');
		isAuthenticated.set(false);
		vi.unstubAllGlobals();
	});

	function serve(state: string) {
		vi.stubGlobal(
			'fetch',
			vi.fn(async (url: string) => {
				if (String(url).endsWith('/api/version/latest')) {
					return new Response(JSON.stringify({ state, current: '3.2.0', latest: '3.2.1', url: 'https://github.com/weaversgrainthorpe/HOPS/releases/tag/v3.2.1', stale: false }), { status: 200 });
				}
				return new Response('{}', { status: 200 });
			})
		);
	}

	it('a signed-in admin sees it when a newer version exists, and the button says so', async () => {
		serve('newer');
		const { isAuthenticated } = await import('#lib/stores/auth.ts');
		isAuthenticated.set(true);
		const { container } = render(Navbar, { onSearch: () => {} });
		const btn = await screen.findByRole('button', { name: 'About HOPS — a newer version is available' });
		expect(btn.querySelector('[data-testid="newer-dot"]')).not.toBeNull();
		expect(container.querySelectorAll('[data-testid="newer-dot"]').length).toBe(1);
	});

	it('no dot when this is the latest', async () => {
		serve('current');
		const { isAuthenticated } = await import('#lib/stores/auth.ts');
		isAuthenticated.set(true);
		const { container } = render(Navbar, { onSearch: () => {} });
		await new Promise((r) => setTimeout(r, 20));
		expect(screen.getByRole('button', { name: 'About HOPS' })).toBeTruthy();
		expect(container.querySelector('[data-testid="newer-dot"]')).toBeNull();
	});

	it('a viewer never sees it, and the page never asks', async () => {
		serve('newer');
		const { container } = render(Navbar, { onSearch: () => {} });
		await new Promise((r) => setTimeout(r, 20));
		expect(container.querySelector('[data-testid="newer-dot"]')).toBeNull();
		// About is for everyone (Task 193), with its plain name: the dot and "a newer version" are the admin's.
		expect(screen.getByRole('button', { name: 'About HOPS' })).toBeTruthy();
		expect(screen.queryByRole('button', { name: /a newer version/ })).toBeNull();
		const calls = vi.mocked(fetch).mock.calls.map((c) => String(c[0]));
		expect(calls.some((u) => u.endsWith('/api/version/latest'))).toBe(false);
	});
});
