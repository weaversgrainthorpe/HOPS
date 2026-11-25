import { describe, it, expect } from 'vitest';
import { isHopsPicture, isWebPictureAddress } from './hopsPicture';
import { notCopiedLede } from '$lib/backgrounds/backgroundManage';
import { isDrawableBackground, isSafeBackgroundUrl } from '$lib/components/background/backgroundUrl';

// Task 166 (owner, NE17): only HOPS's own pictures are ever drawn.
describe('isHopsPicture', () => {
	it('is a path on HOPS or a picture inside the page', () => {
		for (const u of ['/icons/a.png', '/api/icons/dashboard/x.svg', '/backgrounds/b.jpg', '/presets/p.jpg', 'data:image/png;base64,AA', ' /icons/a.png ']) {
			expect(isHopsPicture(u)).toBe(true);
		}
	});
	it('is never another site', () => {
		for (const u of ['https://example.com/a.png', 'http://192.0.2.1/a.png', '//example.com/a.png', '/\\example.com/a.png', '/\t/evil.example/x.png', '/\n/evil.example/x.png', '\r//evil.example/x.png', 'data:text/html,x', 'javascript:x', 'icons/a.png', '', null, undefined, 3]) {
			expect(isHopsPicture(u)).toBe(false);
		}
		expect(isWebPictureAddress(' HTTPS://example.com/a.png')).toBe(true);
		expect(isWebPictureAddress('/icons/a.png')).toBe(false);
	});
	it('a web-address background is safe to keep (for Retry) but never drawn', () => {
		expect(isSafeBackgroundUrl('https://example.com/a.jpg')).toBe(true);
		expect(isDrawableBackground('https://example.com/a.jpg')).toBe(false);
		expect(isDrawableBackground('/backgrounds/a.jpg')).toBe(true);
	});
});

// The "Not copied into HOPS yet" lists on Settings › Icons and Settings › Backgrounds say what shows
// instead, never that the picture is shown from the other site.
describe('notCopiedLede', () => {
	it('says HOPS never shows a picture from another site, and what shows instead', () => {
		const one = notCopiedLede('icon', 1);
		const many = notCopiedLede('background', 3);
		expect(one).toBe(
			"HOPS keeps its own copy of every icon you add and never loads one from another site. HOPS couldn't copy this one, so it shows HOPS's generic icon until a copy works. The web address is kept only so Retry can try again. Each says why it isn't copied yet."
		);
		expect(many).toContain("HOPS couldn't copy these 3, so the places that use them show only their colour until a copy works.");
		for (const s of [one, many]) expect(s).not.toMatch(/shown from|still a web address/);
	});
});
