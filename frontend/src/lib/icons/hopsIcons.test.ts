import { describe, it, expect, vi } from 'vitest';
import { get } from 'svelte/store';
import { render, waitFor } from '@testing-library/svelte';
import { FA_PREFIXES, HOPS_ICON_PREFIXES, isFontAwesome, hopsIconsUrl, loadHopsIcons, hopsIconsLoader, failedIcons } from './hopsIcons';
import ColoredIcon from '$lib/components/ColoredIcon.svelte';
import './offline-bundle';
import { ICON_NAME_SETS } from '$lib/generated/lists';
import { registerHopsIcons } from './hopsIcons';

describe('the built-in icon sets (built in, sent by HOPS)', () => {
	it('knows the sets: Material Design, Simple Icons, Font Awesome and Iconoir', () => {
		expect([...FA_PREFIXES]).toEqual(['fa6-solid', 'fa6-regular', 'fa6-brands']);
		expect([...HOPS_ICON_PREFIXES]).toEqual(['mdi', 'simple-icons', 'fa6-solid', 'fa6-regular', 'fa6-brands', 'iconoir']);
		// One list: the sets HOPS sends are the sets an icon name may come from (the server's iconsets.Prefixes).
		expect([...HOPS_ICON_PREFIXES]).toEqual([...ICON_NAME_SETS]);
		expect(isFontAwesome('fa6-brands:github')).toBe(true);
		expect(isFontAwesome('mdi:server')).toBe(false);
		expect(isFontAwesome('fa6-solid')).toBe(false);
	});

	it('asks HOPS (never the internet) for the icons, in batches, and merges the answers', async () => {
		const names = Array.from({ length: 150 }, (_, i) => `icon-${i}`);
		const fetcher = vi.fn(async (url: string) => {
			expect(url.startsWith('/api/icons/iconify/fa6-solid.json?icons=')).toBe(true);
			const asked = new URL(url, 'http://h').searchParams.get('icons')!.split(',');
			return new Response(JSON.stringify({ prefix: 'fa6-solid', icons: Object.fromEntries(asked.map((n) => [n, { body: '<path/>' }])), height: 512 }));
		});
		const out = await loadHopsIcons(names, 'fa6-solid', fetcher);
		expect(fetcher).toHaveBeenCalledTimes(2);
		expect(Object.keys(out.icons)).toHaveLength(150);
		expect(out.height).toBe(512);
		expect(hopsIconsUrl('fa6-brands', ['github', 'gitlab'])).toBe('/api/icons/iconify/fa6-brands.json?icons=github,gitlab');
	});

	it('Material Design and Simple Icons come from HOPS too (Task 171)', async () => {
		const asked: string[] = [];
		const fetcher = vi.fn(async (url: string) => {
			asked.push(url);
			const prefix = /\/api\/icons\/iconify\/([a-z0-9-]+)\.json/.exec(url)![1];
			return new Response(JSON.stringify({ prefix, icons: { x: { body: '<path/>' } } }));
		});
		await loadHopsIcons(['x'], 'mdi', fetcher);
		await loadHopsIcons(['x'], 'simple-icons', fetcher);
		expect(asked).toEqual(['/api/icons/iconify/mdi.json?icons=x', '/api/icons/iconify/simple-icons.json?icons=x']);
	});

	it('a failed answer is an error, never an empty set', async () => {
		const fetcher = vi.fn(async () => new Response('no', { status: 500 }));
		await expect(loadHopsIcons(['github'], 'fa6-brands', fetcher)).rejects.toThrow(/couldn't send/);
	});

	it('an icon HOPS could not send is marked, and a tile shows the plain icon for it (review M5)', async () => {
		failedIcons.set(new Set());
		const down = vi.fn(async () => new Response('no', { status: 503 }));
		expect(await hopsIconsLoader(['github'], 'fa6-brands', down)).toBeNull();
		const partly = vi.fn(async () => new Response(JSON.stringify({ prefix: 'fa6-solid', icons: { house: { body: '<path/>' } }, not_found: ['nope'] })));
		await hopsIconsLoader(['house', 'nope'], 'fa6-solid', partly);
		// Task 171: a Material Design name HOPS's route couldn't send is marked the same way.
		await hopsIconsLoader(['server-network-off'], 'mdi', down);
		expect([...get(failedIcons)].sort()).toEqual(['fa6-brands:github', 'fa6-solid:nope', 'mdi:server-network-off']);
		// Not failed (and never loaded here): nothing drawn yet. Failed: the plain icon (bundled offline).
		expect(render(ColoredIcon, { props: { icon: 'fa6-solid:house' } }).container.querySelector('svg')).toBeNull();
		for (const icon of ['fa6-brands:github', 'mdi:server-network-off']) {
			const { container } = render(ColoredIcon, { props: { icon } });
			expect(container.querySelector('svg')).not.toBeNull();
		}
		failedIcons.set(new Set());
	});

	// Task R3.6c-IC (owner, 2026-12-09): an Iconoir icon is drawn from HOPS's own answer; nothing is asked of the
	// internet (the only request is HOPS's own address).
	it('draws an Iconoir icon from HOPS, asking nothing of the internet', async () => {
		const asked: string[] = [];
		const spy = vi.spyOn(globalThis, 'fetch').mockImplementation((async (u: string | URL | Request) => {
			const url = String(u);
			asked.push(url);
			return new Response(JSON.stringify({ prefix: 'iconoir', icons: { internet: { body: '<path d="M1 1h2"/>' } }, width: 24, height: 24 }));
		}) as typeof fetch);
		try {
			registerHopsIcons();
			const { container } = render(ColoredIcon, { props: { icon: 'iconoir:internet' } });
			await waitFor(() => expect(container.querySelector('svg')).not.toBeNull());
			// Earlier tests' icons may still be asked for here; every request is HOPS's own address.
			expect(asked).toContain('/api/icons/iconify/iconoir.json?icons=internet');
			for (const u of asked) expect(u.startsWith('/api/icons/iconify/')).toBe(true);
		} finally {
			spy.mockRestore();
		}
	});
});
