import { describe, it, expect, vi } from 'vitest';
import { _api } from '@iconify/svelte';
import { drawnIconName, guardIconifyFetch, installIconifyGuard, iconSetIncluded } from './iconSets';

// Task 166 (owner, 2026-11-24): only the built-in sets can be used; any other set is refused and never
// fetched. Task 171 (owner, 2026-11-25): every built-in set comes from HOPS, so the icon component
// itself never fetches anything.
describe('iconSetIncluded', () => {
	it('is the sets HOPS includes', () => {
		for (const n of ['', 'mdi:server', 'simple-icons:github', 'fa6-solid:gauge-high', 'fa6-regular:file', 'fa6-brands:docker', 'iconoir:internet']) {
			expect(iconSetIncluded(n)).toBe(true);
		}
		for (const n of ['logos:docker', 'twemoji:rocket', 'mdi-server', 'server', 'mdi:', ':x', 'fa:home']) {
			expect(iconSetIncluded(n)).toBe(false);
		}
		expect(drawnIconName('logos:docker')).toBe('mdi:application');
		expect(drawnIconName('mdi:server')).toBe('mdi:server');
		// Iconoir is built in (Task R3.6c-IC, owner 2026-12-09: "i suggest we include it").
		expect(drawnIconName('iconoir:internet')).toBe('iconoir:internet');
	});

	it('an old tile that stored an icon service\'s address or name draws HOPS\'s plain icon (Task 171)', async () => {
		for (const n of ['https://icons.example.com/mdi/server.svg', '//icons.example.com/mdi:server', 'iconify:mdi:server', 'mdi/server']) {
			expect(iconSetIncluded(n)).toBe(false);
			expect(drawnIconName(n)).toBe('mdi:application');
		}
		const { render } = await import('@testing-library/svelte');
		const ColoredIcon = (await import('$lib/components/ColoredIcon.svelte')).default;
		await import('./offline-bundle');
		const spy = vi.spyOn(globalThis, 'fetch');
		try {
			const { container } = render(ColoredIcon, { props: { icon: 'https://icons.example.com/mdi/server.svg' } });
			// The plain icon is in the page's own bundle: drawn at once, nothing asked for.
			expect(container.querySelector('svg')).not.toBeNull();
			expect(spy).not.toHaveBeenCalled();
		} finally {
			spy.mockRestore();
		}
	});
});

describe('guardIconifyFetch (Task 171: the icon component never fetches anything)', () => {
	it('answers every request "not found" in the page, without a request, whatever the set or host', async () => {
		const base = vi.fn(async () => new Response('{}', { status: 200 }));
		const guarded = guardIconifyFetch();
		const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(base as unknown as typeof fetch);
		try {
			for (const u of [
				'https://icons.example.com/mdi.json?icons=server',
				'https://icons.example.com/simple-icons.json?icons=github',
				'https://icons.example.com/logos.json?icons=docker',
				'/api/icons/iconify/mdi.json?icons=server',
				'not a url'
			]) {
				const r = await guarded(u);
				expect(r.status).toBe(404);
			}
			expect(base).not.toHaveBeenCalled();
		} finally {
			spy.mockRestore();
		}
	});

	it('is what the icon component uses, once installed', async () => {
		installIconifyGuard();
		const spy = vi.spyOn(globalThis, 'fetch');
		try {
			const r = await _api.getFetch()!('https://icons.example.com/mdi.json?icons=server');
			expect(r.status).toBe(404);
			expect(spy).not.toHaveBeenCalled();
		} finally {
			spy.mockRestore();
		}
	});
});
