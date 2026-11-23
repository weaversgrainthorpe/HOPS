import { describe, it, expect, vi } from 'vitest';
import { FA_PREFIXES, isFontAwesome, fontAwesomeUrl, loadFontAwesome } from './fontAwesome';

describe('Font Awesome (built in, served by HOPS)', () => {
	it('knows its three sets', () => {
		expect([...FA_PREFIXES]).toEqual(['fa6-solid', 'fa6-regular', 'fa6-brands']);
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
		const out = await loadFontAwesome(names, 'fa6-solid', fetcher);
		expect(fetcher).toHaveBeenCalledTimes(2);
		expect(Object.keys(out.icons)).toHaveLength(150);
		expect(out.height).toBe(512);
		expect(fontAwesomeUrl('fa6-brands', ['github', 'gitlab'])).toBe('/api/icons/iconify/fa6-brands.json?icons=github,gitlab');
	});

	it('a failed answer is an error, never an empty set', async () => {
		const fetcher = vi.fn(async () => new Response('no', { status: 500 }));
		await expect(loadFontAwesome(['github'], 'fa6-brands', fetcher)).rejects.toThrow(/couldn't send/);
	});
});
