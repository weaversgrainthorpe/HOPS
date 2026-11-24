import { describe, it, expect, vi } from 'vitest';
import { drawnIconName, guardIconifyFetch, iconifyRequestSet, iconSetIncluded } from './iconSets';

// Task 166 (owner, 2026-11-24): only Material Design Icons and Simple Icons are ever fetched from
// Iconify; Font Awesome comes from HOPS; any other set is refused and never fetched.
describe('iconSetIncluded', () => {
	it('is the sets HOPS includes', () => {
		for (const n of ['', 'mdi:server', 'simple-icons:github', 'fa6-solid:gauge-high', 'fa6-regular:file', 'fa6-brands:docker']) {
			expect(iconSetIncluded(n)).toBe(true);
		}
		for (const n of ['logos:docker', 'twemoji:rocket', 'iconoir:internet', 'mdi-server', 'server', 'mdi:', ':x', 'fa:home']) {
			expect(iconSetIncluded(n)).toBe(false);
		}
		expect(drawnIconName('logos:docker')).toBe('mdi:application');
		expect(drawnIconName('mdi:server')).toBe('mdi:server');
	});
});

describe('guardIconifyFetch', () => {
	it('fetches only Material Design Icons and Simple Icons; anything else is "not found" without a request', async () => {
		const base = vi.fn(async () => new Response('{}', { status: 200 }));
		const guarded = guardIconifyFetch(base as unknown as typeof fetch);
		await guarded('https://api.iconify.design/mdi.json?icons=server');
		await guarded('https://api.simplesvg.com/simple-icons.json?icons=github');
		expect(base).toHaveBeenCalledTimes(2);
		for (const u of ['https://api.iconify.design/logos.json?icons=docker', 'https://api.iconify.design/twemoji.json?icons=rocket', 'https://api.iconify.design/search?query=x', 'not a url']) {
			const r = await guarded(u);
			expect(r.status).toBe(404);
		}
		expect(base).toHaveBeenCalledTimes(2);
		expect(iconifyRequestSet('https://api.unisvg.com/fa6-solid.json?icons=a')).toBe('fa6-solid');
	});
});
